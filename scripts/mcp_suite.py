#!/usr/bin/env python3
"""Optional deterministic MCP scenario runner; no automatic mutation replay."""
from __future__ import annotations

import copy
import hashlib
import json
import os
import re
import time
from datetime import datetime, timezone
from pathlib import Path

from mcp_testkit import FINAL_STATES, MUTATIONS, RECOVERY_READ_MODES, MCPError, MCPToolError, MCPUnsafeMutation

NAME = re.compile(r"[a-zA-Z_][a-zA-Z0-9_]*")
ID = re.compile(r"[a-zA-Z0-9][a-zA-Z0-9_-]{0,79}")
VAR = re.compile(r"[$][{]([a-zA-Z_][a-zA-Z0-9_]*)[}]")
OID = re.compile(r"[0-9a-f]{32}")
TERMINAL = FINAL_STATES - {"UNKNOWN"}


def canonical(value):
    return json.dumps(value, sort_keys=True, ensure_ascii=False, allow_nan=False,
                      separators=(",", ":")).encode("utf-8")


def digest(value):
    return hashlib.sha256(canonical(value)).hexdigest()


def unique_object(pairs):
    out = {}
    for key, value in pairs:
        if key in out:
            raise ValueError("duplicate JSON key")
        out[key] = value
    return out


def read_json(path):
    value = json.loads(Path(path).read_text(encoding="utf-8"),
                       object_pairs_hook=unique_object)
    canonical(value)
    return value


def pointer(value, path):
    if not isinstance(path, str) or (path and not path.startswith("/")):
        raise ValueError("invalid JSON Pointer")
    if not path:
        return value
    for token in path[1:].split("/"):
        if re.search(r"~(?![01])", token):
            raise ValueError("invalid JSON Pointer escape")
        key = token.replace("~1", "/").replace("~0", "~")
        if isinstance(value, list):
            if not re.fullmatch(r"0|[1-9][0-9]*", key):
                raise KeyError(key)
            try:
                value = value[int(key)]
            except IndexError as exc:
                raise KeyError(key) from exc
        elif isinstance(value, dict):
            value = value[key]
        else:
            raise KeyError(key)
    return value


def resolve(value, env):
    if isinstance(value, str):
        match = VAR.fullmatch(value)
        if match:
            return copy.deepcopy(env[match.group(1)])
        def substitute(m):
            item = env[m.group(1)]
            if type(item) is not str:
                raise ValueError("interpolation requires string")
            return item
        result = VAR.sub(substitute, value)
        # Inspect the template, not captured data; never recursively interpret data.
        if "$" + "{" in VAR.sub("", value):
            raise ValueError("invalid variable reference")
        return result
    if isinstance(value, list):
        return [resolve(item, env) for item in value]
    if isinstance(value, dict):
        return {key: resolve(item, env) for key, item in value.items()}
    return value


def equal(a, b):
    if type(a) is not type(b):
        return False
    if isinstance(a, list):
        return len(a) == len(b) and all(equal(x, y) for x, y in zip(a, b))
    if isinstance(a, dict):
        return a.keys() == b.keys() and all(equal(a[k], b[k]) for k in a)
    return a == b


def check_path(path):
    if not isinstance(path, str) or (path and not path.startswith("/")) or re.search(r"~(?![01])", path):
        raise ValueError("invalid JSON Pointer")


def references(value):
    if isinstance(value, str):
        if "$" + "{" in VAR.sub("", value):
            raise ValueError("invalid variable reference")
        return set(VAR.findall(value))
    if isinstance(value, (list, dict)):
        parts = value.values() if isinstance(value, dict) else value
        return set().union(*(references(x) for x in parts))
    return set()


def validate(suite):
    canonical(suite)
    if not isinstance(suite, dict) or set(suite) - {"schema_version", "id", "variables", "inputs", "tags", "steps"}:
        raise ValueError("invalid suite fields")
    if type(suite.get("schema_version")) is not int or suite["schema_version"] != 1:
        raise ValueError("unsupported schema version")
    if not isinstance(suite.get("id"), str) or not ID.fullmatch(suite["id"]):
        raise ValueError("invalid suite id")
    variables, inputs = suite.get("variables", {}), suite.get("inputs", [])
    if not isinstance(variables, dict) or not isinstance(inputs, list):
        raise ValueError("invalid variables or inputs")
    names = list(variables) + inputs + ["run_id"]
    if not all(isinstance(n, str) and NAME.fullmatch(n) for n in names) or len(set(names)) != len(names):
        raise ValueError("invalid or duplicate variable name")
    tags = suite.get("tags", [])
    if not isinstance(tags, list) or not all(isinstance(t, str) for t in tags):
        raise ValueError("invalid tags")
    available = set(names)
    steps = suite.get("steps")
    if not isinstance(steps, list) or not steps or len(steps) > 256:
        raise ValueError("invalid step count")
    seen = set()
    cleanup_started = False
    for step in steps:
        if not isinstance(step, dict) or set(step) - {"id", "tool", "args", "wait", "expect_error", "capture", "assert", "coverage", "cleanup"}:
            raise ValueError("invalid step fields")
        sid, tool = step.get("id"), step.get("tool")
        if not isinstance(sid, str) or not ID.fullmatch(sid) or sid in seen:
            raise ValueError("invalid or duplicate step id")
        seen.add(sid)
        if not isinstance(tool, str) or not NAME.fullmatch(tool) or not isinstance(step.get("args"), dict):
            raise ValueError("invalid tool or args")
        cleanup = step.get("cleanup", False)
        if type(cleanup) is not bool:
            raise ValueError("cleanup must be boolean")
        if cleanup:
            cleanup_started = True
            if (tool != "artifact_apply" or step["args"].get("action") != "delete"
                    or not isinstance(step["args"].get("artifact_id"), str)
                    or not VAR.fullmatch(step["args"]["artifact_id"])
                    or step.get("wait", {}).get("state") != "SUCCEEDED"
                    or "expect_error" in step or step.get("capture")):
                raise ValueError("cleanup currently supports only captured artifact deletion")
        elif cleanup_started:
            raise ValueError("cleanup steps must be last")
        if not references(step["args"]) <= available:
            raise ValueError("undefined argument variable")
        wait = step.get("wait")
        if "wait" in step:
            if not isinstance(wait, dict) or set(wait) != {"state", "timeout_seconds"} or wait["state"] not in TERMINAL:
                raise ValueError("invalid wait")
            seconds = wait["timeout_seconds"]
            if type(seconds) is not int or not 1 <= seconds <= 3600:
                raise ValueError("invalid wait budget")
        if "expect_error" in step:
            err = step["expect_error"]
            if not isinstance(err, dict) or set(err) != {"code", "category", "admission"} or err["admission"] != "NOT_ADMITTED" or not all(isinstance(v, str) and v for v in err.values()) or "wait" in step or step.get("capture"):
                raise ValueError("invalid expected error")
        captures, checks = step.get("capture", {}), step.get("assert", [])
        if not isinstance(captures, dict) or not isinstance(checks, list):
            raise ValueError("invalid capture or assert")
        if not checks and "wait" not in step and "expect_error" not in step:
            raise ValueError("step has no oracle")
        for check in checks:
            if not isinstance(check, dict) or set(check) not in ({"path", "equals"}, {"path", "exists"}):
                raise ValueError("invalid assertion")
            check_path(check["path"])
            if "exists" in check and type(check["exists"]) is not bool:
                raise ValueError("invalid exists assertion")
            if not references(check.get("equals")) <= available:
                raise ValueError("undefined assertion variable")
        for name, path in captures.items():
            if not NAME.fullmatch(name) or name in available:
                raise ValueError("duplicate or invalid capture")
            check_path(path)
        available.update(captures)
        coverage = step.get("coverage", [])
        if not isinstance(coverage, list) or not all(isinstance(x, str) and ID.fullmatch(x) for x in coverage):
            raise ValueError("invalid coverage ids")
    return suite


class Journal:
    """Exclusive append-only local evidence, not an automatic resume engine."""
    def __init__(self, path):
        self.path = Path(path)
        self.file = None

    def __enter__(self):
        self.file = os.fdopen(os.open(self.path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600),
                              "w", encoding="utf-8")
        return self

    def append(self, event):
        self.file.write(canonical(event).decode("utf-8") + "\n")
        self.file.flush()
        os.fsync(self.file.fileno())

    def __exit__(self, *exc):
        self.file.close()


def mutation_receipt(tool, value):
    """The wire Cancel envelope names a separate cancel attempt, not its target."""
    if tool == "operation_cancel" and "cancel_operation" in value:
        cancel = value["cancel_operation"]
        if not isinstance(cancel, dict):
            raise ValueError("invalid cancel operation envelope")
        if value.get("operation_id") not in (None, cancel.get("operation_id")):
            raise ValueError("conflicting cancel operation identity")
        return cancel
    return value


def summary_receipt(value):
    op = value.get("operation", value)
    if not isinstance(op, dict):
        raise ValueError("invalid operation envelope")
    out = {}
    for key in ("operation_id", "native_operation_id", "tracking_id", "box_id",
                "box_uuid", "artifact_id", "volume_id", "image_id", "snapshot_id",
                "backup_id", "created_at_ns", "updated_at_ns"):
        val = op.get(key)
        if isinstance(val, str) and re.fullmatch(r"[0-9a-f-]{16,64}|[0-9]{1,24}", val):
            out[key] = val
    state = op.get("state")
    if isinstance(state, str) and state in FINAL_STATES | {"ADMITTED", "DISPATCHING", "RUNNING", "VERIFYING", "OBSERVING"}:
        out["state"] = state
    if type(op.get("duplicate")) is bool:
        out["duplicate"] = op["duplicate"]
    diag = value.get("diagnostic", {})
    if isinstance(diag, dict) and type(diag.get("guest_exit_code")) is int:
        out["guest_exit_code"] = diag["guest_exit_code"]
    return out


def is_mutation(tool, args, metadata):
    if tool in MUTATIONS:
        return True
    if tool == "operation_recover":
        return args.get("mode", "inspect") not in RECOVERY_READ_MODES
    return (metadata.get("annotations") or {}).get("readOnlyHint") is not True


def run(suite, client, *, inputs, run_id, journal, evidence_kind="LOOPBACK_MCP",
        interval=0.25):
    validate(suite)
    if not isinstance(run_id, str) or not ID.fullmatch(run_id) or len(run_id) < 16:
        raise ValueError("run_id must be 16..80 safe characters")
    if not isinstance(inputs, dict) or set(inputs) != set(suite.get("inputs", [])):
        raise ValueError("exact declared inputs required")
    env = {**copy.deepcopy(suite.get("variables", {})), **copy.deepcopy(inputs), "run_id": run_id}
    canonical(env)
    catalog = client.all_tools()
    required = {s["tool"] for s in suite["steps"]}
    if any("wait" in s for s in suite["steps"]):
        required.add("operation_get")
    if not required <= catalog.keys():
        raise ValueError("required tools not advertised")
    start = time.monotonic()
    candidate = {}
    if "host_status" in catalog:
        status = client.call("host_status", {}).structured
        for field in ("version", "commit", "binary_sha256"):
            val = status.get(field)
            if isinstance(val, str) and re.fullmatch(r"[a-zA-Z0-9._+-]{1,128}", val):
                candidate[field] = val
        if type(status.get("schema_version")) is int:
            candidate["schema_version"] = status["schema_version"]
    report = {"schema_version": 1, "suite": suite["id"], "suite_sha256": digest(suite),
              "inputs_sha256": digest(inputs), "run_id": run_id,
              "evidence_kind": evidence_kind, "catalog_sha256": digest(catalog),
              "tool_count": len(catalog), "candidate": candidate,
              "started_at": datetime.now(timezone.utc).isoformat(), "records": [], "verdict": "PASS"}
    journal.append({"event": "start", **{k: v for k, v in report.items() if k not in ("records", "verdict")},
                    "verdict": "RUNNING"})
    blocked = False
    created_artifacts = set()
    calls = 1 if "host_status" in catalog else 0
    for step in suite["steps"]:
        cleanup = step.get("cleanup", False)
        can_cleanup = cleanup and report["verdict"] == "FAIL"
        skip = blocked and not can_cleanup
        record = {"step": step["id"], "tool": step["tool"], "verdict": "SKIP" if skip else "PASS",
                  "checks": [], "coverage": []}
        if cleanup:
            record["cleanup"] = True
        report["records"].append(record)
        if skip:
            journal.append({"event": "step", **record})
            continue
        dispatched = False
        mutation = False
        try:
            args = resolve(step["args"], env)
            if cleanup and args["artifact_id"] not in created_artifacts:
                raise ValueError("cleanup artifact was not verified as created by this run")
            key = args.get("idempotency_key")
            mutation = is_mutation(step["tool"], args, catalog[step["tool"]])
            if mutation and key is None:
                raise ValueError("mutation requires a key")
            if "wait" in step and not mutation:
                raise ValueError("wait requires a mutation receipt")
            if key is not None:
                if not isinstance(key, str) or not key.startswith(run_id + "-") or not 16 <= len(key.encode()) <= 128:
                    raise ValueError("mutation key must derive from run_id")
                if args.get("work_ref") != run_id:
                    raise ValueError("mutation work_ref must equal run_id")
            record["args_sha256"] = digest(args)
            intent = {"event": "intent", "step": step["id"], "tool": step["tool"],
                      "args_sha256": record["args_sha256"], "mutation": mutation}
            if key is not None:
                intent.update(idempotency_key=key, work_ref=run_id)
            journal.append(intent)
            dispatched = True
            calls += 1
            try:
                value = client.call(step["tool"], args).structured
            except MCPToolError as exc:
                diagnostic = exc.diagnostic
                record["diagnostic"] = {k: diagnostic[k] for k in ("code", "category", "admission")
                                        if isinstance(diagnostic.get(k), str) and re.fullmatch(r"[A-Z_]{1,80}", diagnostic[k])}
                action = diagnostic.get("next_action")
                if isinstance(action, dict) and isinstance(action.get("operation_id"), str) and OID.fullmatch(action["operation_id"]):
                    record["diagnostic"]["blocker_operation_id"] = action["operation_id"]
                wanted = step.get("expect_error")
                if wanted and all(diagnostic.get(k) == v for k, v in wanted.items()):
                    value = diagnostic
                else:
                    if diagnostic.get("code") == "RESOURCE_BUSY" and diagnostic.get("admission") == "NOT_ADMITTED":
                        record["verdict"] = "BLOCKED_BUSY"
                    elif diagnostic.get("code") == "UNKNOWN_BLOCKER" and diagnostic.get("admission") == "NOT_ADMITTED":
                        record["verdict"] = "BLOCKED_UNKNOWN"
                    else:
                        record["verdict"] = "FAIL" if diagnostic.get("admission") == "NOT_ADMITTED" else "BLOCKED_UNCERTAIN"
                    raise
            else:
                if "expect_error" in step:
                    record["receipt"] = summary_receipt(mutation_receipt(step["tool"], value) if mutation else value)
                    journal.append({"event": "receipt", "step": step["id"], **record["receipt"]})
                    record["verdict"] = "BLOCKED_UNSETTLED" if mutation and value.get("state") not in TERMINAL else "FAIL"
                    raise ValueError("expected typed error, got result")
            if mutation:
                value = mutation_receipt(step["tool"], value)
            record["receipt"] = summary_receipt(value)
            journal.append({"event": "receipt", "step": step["id"], **record["receipt"]})
            if "wait" in step:
                oid = value.get("operation_id")
                if not isinstance(oid, str) or not OID.fullmatch(oid):
                    raise ValueError("missing original receipt")
                deadline = time.monotonic() + step["wait"]["timeout_seconds"]
                while True:
                    calls += 1
                    remaining = max(0, deadline - time.monotonic())
                    wait_ms = min(2000, int(remaining * 1000))
                    value = client.call("operation_get", {"operation_id": oid, "wait_ms": wait_ms}).structured
                    op = value.get("operation", {})
                    if op.get("operation_id") != oid:
                        raise ValueError("original operation mismatch")
                    state = op.get("state")
                    record["receipt"].update(summary_receipt(value))
                    journal.append({"event": "observation", "step": step["id"], **record["receipt"]})
                    if state == "UNKNOWN":
                        record["verdict"] = "BLOCKED_UNKNOWN"
                        break
                    if state in TERMINAL:
                        if state == "SUCCEEDED":
                            for item in op.get("resources", []):
                                if (isinstance(item, dict) and item.get("type") == "artifact"
                                        and item.get("role") == "created"
                                        and isinstance(item.get("id"), str) and OID.fullmatch(item["id"])):
                                    created_artifacts.add(item["id"])
                            # Track normal ordered deletion as well as optional cleanup.
                            # Only an exact successful delete observation releases a known ID.
                            if (step["tool"] == "artifact_apply" and args.get("action") in ("delete", "abort")
                                    and op.get("action") == "artifact_" + args["action"]
                                    and args.get("artifact_id") in created_artifacts
                                    and any(isinstance(item, dict) and item.get("type") == "artifact"
                                            and item.get("role") == "affected"
                                            and item.get("id") == args["artifact_id"]
                                            for item in op.get("resources", []))):
                                created_artifacts.discard(args["artifact_id"])
                        if state != step["wait"]["state"]:
                            record["verdict"] = "FAIL"
                        break
                    remaining = deadline - time.monotonic()
                    if remaining <= 0:
                        record["verdict"] = "BLOCKED_TIMEOUT"
                        break
                    time.sleep(min(interval, remaining))
            elif mutation and value.get("state") not in TERMINAL and "expect_error" not in step:
                record["verdict"] = "BLOCKED_UNKNOWN" if value.get("state") == "UNKNOWN" else "BLOCKED_UNSETTLED"
            # Read replies can name an original ID without returning its state.
            if record["verdict"] == "PASS":
                for assertion in step.get("assert", []):
                    try:
                        actual = pointer(value, assertion["path"])
                        present = True
                    except KeyError:
                        actual, present = None, False
                    expected = resolve(assertion["equals"], env) if "equals" in assertion else assertion["exists"]
                    passed = (present and equal(actual, expected)) if "equals" in assertion else present is expected
                    record["checks"].append({"path": assertion["path"], "passed": passed,
                                             "expected_sha256": digest(expected),
                                             "actual_sha256": digest(actual) if present else None,
                                             "present": present})
                if not all(c["passed"] for c in record["checks"]):
                    record["verdict"] = "FAIL"
                else:
                    env.update({name: copy.deepcopy(pointer(value, path)) for name, path in step.get("capture", {}).items()})
                    record["coverage"] = step.get("coverage", [])
        except (MCPError, ValueError, KeyError, TypeError) as exc:
            if record["verdict"] == "PASS":
                record["verdict"] = "BLOCKED_UNCERTAIN" if dispatched and mutation and not isinstance(exc, MCPUnsafeMutation) else "FAIL"
            record["error_type"] = type(exc).__name__
        if record["verdict"] != "PASS":
            blocked = True
            if report["verdict"] == "PASS" or record["verdict"].startswith("BLOCKED_"):
                report["verdict"] = record["verdict"]
        journal.append({"event": "step", **record})
    report["remaining_created_artifacts"] = sorted(created_artifacts)
    report["finished_at"] = datetime.now(timezone.utc).isoformat()
    report["tool_calls"] = calls
    report["elapsed_seconds"] = round(time.monotonic() - start, 3)
    report["coverage"] = sorted({c for row in report["records"] for c in row["coverage"]})
    report["passed_tools"] = sorted({row["tool"] for row in report["records"] if row["verdict"] == "PASS"} |
                                    ({"operation_get"} if any("wait" in step and row["verdict"] == "PASS"
                                     for step, row in zip(suite["steps"], report["records"])) else set()))
    report["catalog_tools"] = sorted(catalog)
    journal.append({"event": "finish", "verdict": report["verdict"], "tool_calls": calls,
                    "elapsed_seconds": report["elapsed_seconds"], "finished_at": report["finished_at"]})
    return report
