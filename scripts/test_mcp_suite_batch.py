"""Regression for the second optional scenario-runner increment."""
import copy
import json
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace
from xml.etree import ElementTree as ET

from mcp_suite import Journal, canonical, resolve, run, is_mutation, mutation_receipt
from mcp_suite_batch import inspect_journal, observe_journal, run_many, select_cases
from mcp_testkit import MCPToolError
from test_mcp_suite import ROOT, captured, Replay

RUN = "exec-regression-12345"
ORIGINAL = "a" * 32
BOX = "12345678-1234-1234-1234-123456789abc"


class ExecFixture:
    """Synthetic protocol-shaped responses matching the observed RC21 contract."""
    def __init__(self):
        self.calls = []

    def all_tools(self):
        return {n: {"annotations": {"readOnlyHint": n != "box_exec"}} for n in
                ("box_exec", "operation_get", "operation_output_get")}

    def call(self, tool, args):
        self.calls.append((tool, args))
        if tool == "box_exec":
            if args["argv"] == ["true"]:
                raise MCPToolError("redacted", diagnostic={"code": "IDEMPOTENCY_CONFLICT",
                    "category": "CALLER_INPUT", "admission": "NOT_ADMITTED"})
            value = {"operation_id": ORIGINAL, "state": "SUCCEEDED", "duplicate": len(self.calls) > 2}
        elif tool == "operation_get":
            value = {"operation": {"operation_id": ORIGINAL, "state": "SUCCEEDED"},
                     "diagnostic": {"guest_exit_code": 7, "guest_outcome": "EXIT_NONZERO"}}
        elif tool == "operation_output_get":
            last = args.get("stdout_offset") == 4
            if last:
                assert args["stderr_offset"] == 4
            value = {"operation_id": ORIGINAL, "exit_code": 7, "command_success": False,
                     "next_offset": 0, "ended": False,
                     "streams": [{"stream": "stdout", "text": "tdout" if last else "p0-s",
                                  "ended": last, "next_offset": 9 if last else 4},
                                 {"stream": "stderr", "text": "tderr" if last else "p0-s",
                                  "ended": last, "next_offset": 9 if last else 4}]}
        else:
            raise AssertionError(tool)
        return SimpleNamespace(structured=value)


class BatchTests(unittest.TestCase):
    def test_wire_cancel_receipt(self):
        cancel_id = "b" * 32
        case = {"schema_version": 1, "id": "cancel", "steps": [
            {"id": "cancel", "tool": "operation_cancel",
             "args": {"target_operation_id": ORIGINAL, "idempotency_key": RUN + "-cancel", "work_ref": RUN},
             "wait": {"state": "FAILED", "timeout_seconds": 5},
             "assert": [{"path": "/operation/error_class", "equals": "ORIGINAL_ALREADY_DISPATCHED_CANCEL_UNSUPPORTED"}],
             "coverage": ["cancel-refusal"]}]}

        class Client:
            def all_tools(self):
                return {"operation_cancel": {"annotations": {"readOnlyHint": False}}, "operation_get": {}}

            def call(self, tool, args):
                if tool == "operation_cancel":
                    return SimpleNamespace(structured={"cancel_operation": {"operation_id": cancel_id, "state": "FAILED"},
                                                       "target_operation": {"operation_id": ORIGINAL, "state": "SUCCEEDED"}})
                self.oid = args["operation_id"]
                return SimpleNamespace(structured={"operation": {"operation_id": cancel_id, "state": "FAILED",
                                  "error_class": "ORIGINAL_ALREADY_DISPATCHED_CANCEL_UNSUPPORTED"}})

        client = Client()
        with tempfile.TemporaryDirectory() as tmp:
            with Journal(Path(tmp) / "cancel.jsonl") as journal:
                result = run(case, client, inputs={}, run_id=RUN, journal=journal, interval=0)
        self.assertEqual(result["verdict"], "PASS")
        self.assertEqual(client.oid, cancel_id)
        self.assertEqual(result["records"][0]["receipt"]["operation_id"], cancel_id)
        with self.assertRaises(ValueError):
            mutation_receipt("operation_cancel", {"operation_id": ORIGINAL, "cancel_operation": {"operation_id": cancel_id}})

    def test_recovery_mode_classification(self):
        metadata = {"annotations": {"readOnlyHint": False}}
        self.assertFalse(is_mutation("operation_recover", {"mode": "inspect"}, metadata))
        self.assertFalse(is_mutation("operation_recover", {"mode": "project_repair_plan"}, metadata))
        self.assertTrue(is_mutation("operation_recover", {"mode": "project_repair_apply"}, metadata))
        self.assertTrue(is_mutation("operation_recover", {"mode": "unknown"}, metadata))

    def test_exec_read_receipt_and_journal(self):
        cases = select_cases(ROOT / "tests/mcp/v1.json", tags=["exec"])
        client = ExecFixture()
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "run.jsonl"
            with Journal(path) as journal:
                result = run(cases[0], client, inputs={"box": BOX}, run_id=RUN, journal=journal, interval=0)
            self.assertEqual(result["verdict"], "PASS")
            self.assertEqual(len(result["coverage"]), 5)
            self.assertEqual(len(client.calls), 6)
            report = inspect_journal(path)
            self.assertTrue(report["journal_complete"])
            self.assertEqual(report["known_originals"], [ORIGINAL])
            self.assertEqual(report["steps_requiring_review"], [])

    def test_manifest_batch_junit(self):
        manifest = ROOT / "tests/mcp/v1.json"
        self.assertGreaterEqual(len(select_cases(manifest)), 6)
        with self.assertRaises(ValueError):
            select_cases(manifest, case_ids=["no-such-case"])
        case = select_cases(manifest, tags=["exec"])[0]
        client = ExecFixture()
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp) / "batch"
            result = run_many([case], client, inputs={case["id"]: {"box": BOX}},
                              output_dir=root, batch_id="batch-test-123456")
            self.assertEqual(result["verdict"], "PASS")
            self.assertEqual(result["uncovered"], [])
            self.assertEqual(result["passed_tools"], ["box_exec", "operation_get", "operation_output_get"])
            self.assertEqual(result["uncovered_catalog_tools"], [])
            self.assertEqual(len(ET.parse(root / "junit.xml").findall(".//testcase")), 5)
            with self.assertRaises(FileExistsError):
                run_many([case], client, inputs={case["id"]: {"box": BOX}}, output_dir=root,
                         batch_id="batch-test-123456")
            self.assertEqual(len(client.calls), 6)

    def test_batch_stops_on_failed_shared_case(self):
        first = {"schema_version": 1, "id": "first", "steps": [
            {"id": "read", "tool": "host_status", "args": {}, "assert": [{"path": "/ready", "equals": True}],
             "coverage": ["first-ready"]}]}
        second = copy.deepcopy(first)
        second["id"] = "second"
        second["steps"][0]["coverage"] = ["second-ready"]

        class Client:
            def __init__(self):
                self.calls = 0

            def all_tools(self):
                return {"host_status": {"annotations": {"readOnlyHint": True}}}

            def call(self, tool, args):
                self.calls += 1
                return SimpleNamespace(structured={"ready": False})

        client = Client()
        with tempfile.TemporaryDirectory() as tmp:
            summary = run_many([first, second], client, inputs={"first": {}, "second": {}},
                               output_dir=Path(tmp) / "batch")
            self.assertEqual(summary["verdict"], "FAIL")
            self.assertEqual(summary["cases"][1]["verdict"], "SKIP")
            skipped = json.loads((Path(tmp) / "batch" / "second.json").read_text())
            self.assertEqual(skipped["schema_version"], 1)
            self.assertEqual(skipped["reason"], "DEPENDENCY_NOT_PASSED")
            self.assertEqual(skipped["records"][0]["tool"], "host_status")
            self.assertEqual(skipped["records"][0]["checks"], [])
            self.assertNotIn("candidate", skipped)
            self.assertEqual(summary["uncovered"], ["first-ready", "second-ready"])
            self.assertEqual(client.calls, 2)

    def test_interrupted_journal_no_replay(self):
        class Client:
            def recover_work(self, ref):
                return {"work_ref": ref, "safe_to_retry_unknown": False}

            def operation_get(self, oid):
                return {"operation_id": oid, "state": "UNKNOWN", "work_ref": RUN}

        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "run.jsonl"
            with Journal(path) as journal:
                journal.append({"event": "start", "run_id": RUN, "suite": "example"})
                journal.append({"event": "intent", "step": "create", "tool": "box_create", "mutation": True,
                                "idempotency_key": RUN + "-create", "work_ref": RUN})
                journal.append({"event": "receipt", "step": "create", "operation_id": ORIGINAL, "state": "ADMITTED"})
                journal.append({"event": "intent", "step": "other", "tool": "box_create", "mutation": True,
                                "idempotency_key": RUN + "-other", "work_ref": RUN})
            with path.open("ab") as file:
                file.write(b'{"event":')
            result = observe_journal(path, Client())
            self.assertFalse(result["journal_complete"])
            self.assertTrue(result["trailing_partial_event"])
            self.assertEqual(result["steps_requiring_review"], ["create", "other"])
            self.assertFalse(result["safe_to_retry_unknown"])
            self.assertEqual(result["known_observations"][0]["state"], "UNKNOWN")

    def test_cleanup_only_after_settled_failure(self):
        suite, run_id, records = captured()
        suite["steps"][-1]["cleanup"] = True
        # After artifact-detail mismatch, no transfer; exact created artifact cleanup is allowed.
        filtered = records[:4] + records[-1:]

        class CleanupReplay(Replay):
            def all_tools(self):
                return Replay(records).all_tools()

        with tempfile.TemporaryDirectory() as tmp:
            with Journal(Path(tmp) / "settled.jsonl") as journal:
                result = run(suite, CleanupReplay(filtered, "bad_hash"), inputs={}, run_id=run_id, journal=journal,
                             interval=0)
            self.assertEqual(result["verdict"], "FAIL")
            self.assertEqual(result["records"][-1]["verdict"], "PASS")
            self.assertEqual(result["remaining_created_artifacts"], [])
            with Journal(Path(tmp) / "unknown.jsonl") as journal:
                result = run(suite, Replay(records, "unknown"), inputs={}, run_id=run_id, journal=journal,
                             interval=0)
            self.assertEqual(result["verdict"], "BLOCKED_UNKNOWN")
            self.assertEqual(result["records"][-1]["verdict"], "SKIP")
