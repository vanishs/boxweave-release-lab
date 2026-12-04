"""Offline regression for the optional scenario runner and real-result replay."""
import contextlib
import copy
import io
import os
import json
import tempfile
import threading
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from types import SimpleNamespace
from unittest import mock

from mcp_lab import main

from mcp_suite import Journal, equal, pointer, read_json, resolve, run, validate
from mcp_testkit import LoopbackMCP, MCPTransportError, MCPToolError, _admission_diagnostic

ROOT = Path(__file__).resolve().parents[1]
CAPTURE = ROOT / "docs/verification/evidence/RC21_MCP_SUITE_RESEARCH_CAPTURE.json"


class Replay:
    def __init__(self, records, mode="normal"):
        self.records = records
        self.mode = mode
        self.pos = 0
        self.current = None
        self.polls = 0
        self.wait_budgets = []
        self.calls = 0

    def all_tools(self):
        return {n: {"name": n, "inputSchema": {"type": "object"},
                    "annotations": {"readOnlyHint": n in ("box_file_read", "artifact_read", "operation_get")}}
                for n in sorted({r["tool"] for r in self.records} | {"operation_get"})}

    def call(self, name, args):
        if name == "operation_get":
            assert self.current and args["operation_id"] == self.current["reply"]["operation_id"]
            self.polls += 1
            self.wait_budgets.append(args["wait_ms"])
            assert 0 <= args["wait_ms"] <= 2000
            val = copy.deepcopy(self.current["result"])
            if self.mode == "unknown":
                val["operation"]["state"] = "UNKNOWN"
            elif self.mode == "wrong_original":
                val["operation"]["operation_id"] = "0" * 32
            elif self.polls == 1:
                val = {"operation": self.current["reply"]}
            return SimpleNamespace(structured=val)
        assert self.pos < len(self.records)
        record = self.records[self.pos]
        assert (name, args) == (record["tool"], record["args"]), name
        self.calls += 1
        self.pos += 1
        self.current = record
        self.polls = 0
        if self.mode == "lost":
            raise MCPTransportError("sensitive raw error")
        if self.mode == "busy":
            raise MCPToolError("busy", diagnostic={"code": "RESOURCE_BUSY", "category": "NORMAL_WAIT",
                                                     "admission": "NOT_ADMITTED"})
        val = copy.deepcopy(record["reply"])
        if self.mode == "bad_hash" and record["step"] == "artifact_detail":
            val["artifacts"][0]["sha256"] = "wrong"
        return SimpleNamespace(structured=val)


def captured():
    evidence = read_json(CAPTURE)
    suite = copy.deepcopy(evidence["suite"])
    run_id = suite["variables"].pop("run_id")
    return suite, run_id, evidence["records"]


class RunnerTests(unittest.TestCase):
    def execute(self, suite, client, run_id):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "evidence.jsonl"
            with Journal(path) as journal:
                report = run(suite, client, inputs={}, run_id=run_id, journal=journal,
                             evidence_kind="RECORDED_REPLAY", interval=0)
            events = [json.loads(line) for line in path.read_text().splitlines()]
            self.assertEqual(events[0]["event"], "start")
            self.assertEqual(events[0]["verdict"], "RUNNING")
            self.assertEqual(events[-1]["event"], "finish")
            self.assertEqual(events[-1]["verdict"], report["verdict"])
            self.assertNotIn("sensitive raw error", path.read_text())
            self.assertNotIn("suite-research-marker", path.read_text())
            with self.assertRaises(FileExistsError):
                with Journal(path):
                    pass
            return report, events

    def test_types_and_pointer(self):
        var = "$" + "{n}"
        self.assertIs(resolve(var, {"n": False}), False)
        self.assertEqual(resolve(var, {"n": 7}), 7)
        self.assertFalse(equal({"v": [True]}, {"v": [1]}))
        self.assertEqual(pointer({"a/b": {"~": [42]}}, "/a~1b/~0/0"), 42)
        with self.assertRaises(KeyError):
            pointer([1], "/-1")
        with self.assertRaises(ValueError):
            resolve("prefix-" + var, {"n": 7})
        with self.assertRaises(KeyError):
            resolve(var, {})

    def test_scenarios_and_bad_schema(self):
        for path in (ROOT / "tests/mcp/scenarios").glob("*.json"):
            self.assertIsInstance(validate(read_json(path)), dict)
        suite, _, _ = captured()
        validate(suite)
        for change in ("duplicate", "forward", "operator", "unknown_wait"):
            bad = copy.deepcopy(suite)
            if change == "duplicate":
                bad["steps"].append(bad["steps"][0])
            elif change == "forward":
                bad["steps"][0]["args"]["x"] = "$" + "{later}"
            elif change == "operator":
                bad["steps"][0]["assert"][0]["bad"] = True
            else:
                bad["steps"][0]["wait"]["state"] = "UNKNOWN"
            with self.assertRaises(ValueError):
                validate(bad)

    def test_replay_and_failures(self):
        suite, run_id, records = captured()
        for mode, verdict, calls in (("normal", "PASS", 8), ("bad_hash", "FAIL", 4),
                                    ("unknown", "BLOCKED_UNKNOWN", 1),
                                    ("wrong_original", "BLOCKED_UNCERTAIN", 1),
                                    ("lost", "BLOCKED_UNCERTAIN", 1), ("busy", "BLOCKED_BUSY", 1)):
            with self.subTest(mode=mode):
                replay = Replay(records, mode)
                report, events = self.execute(suite, replay, run_id)
                self.assertEqual(report["verdict"], verdict)
                self.assertEqual(replay.calls, calls)
                self.assertEqual(events[1]["event"], "intent")
                self.assertIn("idempotency_key", events[1])
                if mode == "normal":
                    self.assertEqual(len([r for r in report["records"] if r["verdict"] == "PASS"]), 8)
                    self.assertTrue(replay.wait_budgets and max(replay.wait_budgets) <= 2000)
                elif mode != "bad_hash":
                    self.assertTrue(all(r["verdict"] == "SKIP" for r in report["records"][1:]))

    def test_normal_artifact_delete_accounting(self):
        suite, run_id, records = captured()
        artifact = records[-1]["args"]["artifact_id"]
        self.assertFalse(suite["steps"][-1].get("cleanup", False))
        for variant in ("normal", "wrong_affected_id", "missing_action", "failed"):
            with self.subTest(variant=variant):
                modified = copy.deepcopy(records)
                op = modified[-1]["result"]["operation"]
                if variant == "wrong_affected_id":
                    op["resources"][0]["id"] = "f" * 32
                elif variant == "missing_action":
                    op.pop("action")
                elif variant == "failed":
                    op["state"] = "FAILED"
                report, _ = self.execute(suite, Replay(modified), run_id)
                self.assertEqual(report["remaining_created_artifacts"],
                                 [] if variant == "normal" else [artifact])
                self.assertEqual(report["verdict"], "FAIL" if variant == "failed" else "PASS")

    def test_typed_error_and_no_untrusted_error(self):
        body = {"code": "IDEMPOTENCY_CONFLICT", "category": "CALLER_INPUT", "admission": "NOT_ADMITTED"}
        wire = {"_meta": {"io.boxweave.error": body},
                "content": [{"type": "text", "text": json.dumps(body)}]}
        self.assertEqual(_admission_diagnostic(wire), body)
        forged = copy.deepcopy(wire)
        forged["content"][0]["text"] = "{}"
        self.assertEqual(_admission_diagnostic(forged), {})
        suite = {"schema_version": 1, "id": "negative", "steps": [
            {"id": "conflict", "tool": "box_exec", "args": {"idempotency_key": "negative-run-12345-conflict", "work_ref": "negative-run-12345"}, "expect_error": body}]}

        class Negative:
            def all_tools(self):
                return {"box_exec": {}}

            def call(self, name, args):
                raise MCPToolError("redacted", diagnostic=body)

        report, _ = self.execute(suite, Negative(), "negative-run-12345")
        self.assertEqual(report["verdict"], "PASS")
        self.assertEqual(report["records"][0]["diagnostic"], body)

    def test_real_loopback_replay(self):
        suite, run_id, records = captured()
        replay = Replay(records)

        class Handler(BaseHTTPRequestHandler):
            def log_message(self, *args):
                pass

            def do_POST(self):
                q = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
                method, params = q["method"], q.get("params", {})
                if method == "notifications/initialized":
                    self.send_response(202)
                    self.end_headers()
                    return
                if method == "initialize":
                    result = {"protocolVersion": "2025-11-25", "serverInfo": {"name": "replay", "version": "1"},
                              "capabilities": {"tools": {}}}
                elif method == "tools/list":
                    result = {"tools": list(replay.all_tools().values())}
                elif method == "tools/call":
                    val = replay.call(params["name"], params["arguments"]).structured
                    result = {"structuredContent": val, "content": [{"type": "text", "text": json.dumps(val)}]}
                else:
                    raise AssertionError(method)
                data = json.dumps({"jsonrpc": "2.0", "id": q["id"], "result": result}).encode()
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(data)))
                self.end_headers()
                self.wfile.write(data)

        server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            with LoopbackMCP("http://127.0.0.1:%d/mcp" % server.server_port,
                             token="fixture-only-not-real-credential", allow_mutations=True) as client:
                report, _ = self.execute(suite, client, run_id)
            self.assertEqual(report["verdict"], "PASS")
            self.assertEqual(replay.calls, 8)
            replay = Replay(records)
            with tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp)
                case = root / "scenario.json"
                case.write_text(json.dumps(suite), encoding="utf-8")
                result = root / "report.json"
                journal = root / "run.jsonl"
                cli = ["--url", "http://127.0.0.1:%d/mcp" % server.server_port,
                       "--allow-mutations", "--ack-disposable", "--report", str(result),
                       "run", str(case), "--run-id", run_id, "--journal", str(journal)]
                with mock.patch.dict(os.environ, {"BOXWEAVE_MCP_TOKEN": "fixture-only-not-real-credential"}):
                    with contextlib.redirect_stdout(io.StringIO()) as output:
                        self.assertEqual(main(cli), 0)
                    self.assertEqual(json.loads(output.getvalue())["verdict"], "PASS")
                    self.assertEqual(read_json(result)["verdict"], "PASS")
                    self.assertEqual(replay.calls, 8)
                    with contextlib.redirect_stderr(io.StringIO()):
                        self.assertEqual(main(cli), 1)
                    self.assertEqual(replay.calls, 8)
        finally:
            server.shutdown()
            server.server_close()
            thread.join()


if __name__ == "__main__":
    unittest.main()
