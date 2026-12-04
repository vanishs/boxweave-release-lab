#!/usr/bin/env python3
"""Advisory portable MCP suite on the already-installed disposable N2 runner."""
from __future__ import annotations

import argparse
import hashlib
import json
import os
from pathlib import Path
from datetime import datetime, timedelta, timezone
import re
import socket
import subprocess
import sys
import time
import uuid
from xml.etree import ElementTree as ET

from mcp_suite import read_json
from mcp_suite_batch import exclusive_json, run_many
from mcp_suite_profiles import LIVE, cases_for
from mcp_testkit import MCPError, token_receipt_id
from n2_installed_lifecycle import token

RUN = "${run_id}"


def mutation(step, tool, args, capture=None):
    result = {"id": step, "tool": tool,
              "args": dict(args, idempotency_key=RUN + "-" + step, work_ref=RUN),
              "wait": {"state": "SUCCEEDED", "timeout_seconds": 150},
              "assert": [{"path": "/operation/state", "equals": "SUCCEEDED"}],
              "coverage": ["ci-fixture-" + step]}
    if capture:
        result["capture"] = capture
    return result


def fixture_count(cases):
    keys = {k for case in cases for k in case.get("inputs", [])}
    if keys - {"box", "box_a", "box_b", "host_port", "snapshot_expiry"}:
        raise ValueError("unsupported hosted fixture input")
    if "host_port" in keys and not {"box_a", "box_b"} <= keys:
        raise ValueError("forward fixture requires two Boxes")
    return 2 if "box_b" in keys else 1 if keys & {"box", "box_a"} else 0


def setup_case(count, *, require_network=False):
    steps = []
    for name in ("a", "b")[:count]:
        steps.append(mutation("create-" + name, "box_create",
                     {"name": RUN + "-" + name, "cpu": 1, "memory_mib": 768,
                      "disk_gib": 4,
                      "internet": False, "start": True},
                     capture={name: "/operation/box_id"}))
        steps.append(mutation("ready-" + name, "box_wait_ready",
                     {"box_id": "$" + "{" + name + "}", "checks": ["running", "exec", "ipv4", "ipv6"],
                      "timeout_seconds": 90}))
        if require_network:
            probe = mutation("network-prerequisites-" + name, "box_exec",
                             {"box_id": "$" + "{" + name + "}",
                              "argv": ["sh", "-c", "command -v python3 >/dev/null && command -v curl >/dev/null && command -v ip >/dev/null"]})
            probe["assert"].append({"path": "/diagnostic/guest_exit_code", "equals": 0})
            steps.append(probe)
    return {"schema_version": 1, "id": "ci-fixture-setup", "steps": steps}


def fixture_ids(report, count):
    ids = []
    for name in ("a", "b")[:count]:
        rows = [r for r in report["records"] if r["step"] == "create-" + name]
        if len(rows) != 1 or rows[0]["verdict"] != "PASS":
            raise ValueError("missing successful fixture receipt")
        receipt = rows[0]["receipt"]
        box = receipt.get("box_id") or receipt.get("box_uuid")
        if (receipt.get("state") != "SUCCEEDED" or not isinstance(box, str)
                or str(uuid.UUID(box)) != box or box in ids
                or receipt.get("box_id", box) != box or receipt.get("box_uuid", box) != box):
            raise ValueError("invalid or ambiguous fixture UUID")
        ids.append(box)
    return ids


def input_map(cases, ids, host_port=None):
    values = dict(zip(("box_a", "box_b"), ids))
    if ids:
        values["box"] = ids[0]
    if host_port is not None:
        values["host_port"] = host_port
    if any("snapshot_expiry" in c.get("inputs", []) for c in cases):
        values["snapshot_expiry"] = (datetime.now(timezone.utc) + timedelta(days=2)).replace(microsecond=0).isoformat().replace("+00:00", "Z")
    return {c["id"]: {key: values[key] for key in c.get("inputs", [])} for c in cases}


def teardown_case(ids, setup_run_id):
    steps = []
    for name, box in zip(("a", "b"), ids):
        steps += [mutation("stop-" + name, "box_stop", {"box_id": box}),
                  mutation("delete-" + name, "box_delete", {"box_id": box}),
                  {"id": "absent-" + name, "tool": "box_list",
                   "args": {"name": setup_run_id + "-" + name},
                   "assert": [{"path": "/boxes", "equals": []}],
                   "coverage": ["ci-fixture-absent-" + name]}]
    return {"schema_version": 1, "id": "ci-fixture-teardown", "steps": steps}


def free_port():
    # Candidate only; normal forward admission still checks for conflicts.
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def verify_status(status, head, binary=None):
    if (status.get("commit") != head or status.get("ready") is not True
            or status.get("mcp_ready") is not True or status.get("native", {}).get("ready") is not True
            or (binary is not None and status.get("binary_sha256") != binary)
            or status.get("project_capacity", {}).get("owned") != 0
            or status.get("project_capacity", {}).get("pending_creates") != 0
            or status.get("scoped_peer_capacity", {}).get("active_directions") != 0):
        raise ValueError("exact healthy empty installed fixture required")


def write_index(root, index):
    exclusive_json(root / "index.json", index)
    suite = ET.Element("testsuite", name="portable-mcp", tests="1",
                       failures=str(int(index["verdict"] != "PASS")))
    case = ET.SubElement(suite, "testcase", name=index["profile"],
                         time=str(index["elapsed_seconds"]))
    if index["verdict"] != "PASS":
        ET.SubElement(case, "failure", message=index["verdict"])
    with (root / "junit.xml").open("xb") as output:
        ET.ElementTree(suite).write(output, encoding="utf-8", xml_declaration=True)


def execute(client, cases, root, *, profile, head, binary=None, native_empty=None,
            status_check=None, evidence_kind="INSTALLED_HOSTED_MCP", progress=None):
    root.mkdir(mode=0o700, parents=False, exist_ok=False)
    index = {"schema_version": 1, "profile": profile, "source_commit": head,
             "evidence_kind": evidence_kind, "verdict": "ERROR",
             "stages": [], "selected_cases": [c["id"] for c in cases]}
    start = time.monotonic()
    batch = "bw-" + uuid.uuid4().hex[:16]
    check = status_check or (lambda status: verify_status(status, head, binary))

    def stage(name, selected, inputs):
        if progress is not None:
            progress(name)
        index["stages"].append({"id": name, "verdict": "RUNNING"})
        result = run_many(selected, client, inputs=inputs, output_dir=root / name,
                          batch_id=batch + "-" + name, evidence_kind=evidence_kind)
        index["stages"][-1].update(verdict=result["verdict"],
                                  elapsed_seconds=result["elapsed_seconds"],
                                  tool_calls=result["tool_calls"])
        return result["verdict"]

    try:
        check(client.host_status())
        if native_empty is not None and not native_empty():
            raise ValueError("native inventory is not empty")
        count = fixture_count(cases)
        ids, report = [], None
        if count:
            setup = setup_case(count, require_network=any("network" in c.get("tags", []) for c in cases))
            result = stage("setup", [setup], {setup["id"]: {}})
            if result != "PASS":
                index["verdict"] = result
                return index
            report = read_json(root / "setup" / (setup["id"] + ".json"))
            ids = fixture_ids(report, count)
            index["fixture_ids"] = ids
        port = free_port() if any("host_port" in c.get("inputs", []) for c in cases) else None
        result = stage("cases", cases, input_map(cases, ids, port))
        if result != "PASS":
            # Never infer safe cleanup of uncertain or failed dependencies.
            index["verdict"] = result
            return index
        if ids:
            cleanup = teardown_case(ids, report["run_id"])
            result = stage("teardown", [cleanup], {cleanup["id"]: {}})
            if result != "PASS":
                index["verdict"] = result
                return index
        check(client.host_status())
        if native_empty is not None and not native_empty():
            raise ValueError("native inventory is not empty after teardown")
        index["verdict"] = "PASS"
        return index
    except KeyboardInterrupt:
        index["verdict"] = "INTERRUPTED"
        if index["stages"] and index["stages"][-1]["verdict"] == "RUNNING":
            index["stages"][-1]["verdict"] = "INTERRUPTED"
        return index
    except (MCPError, ValueError, KeyError, TypeError, OSError, subprocess.SubprocessError) as exc:
        index["error_type"] = type(exc).__name__
        if index["stages"] and index["stages"][-1]["verdict"] == "RUNNING":
            index["stages"][-1]["verdict"] = "ERROR"
        return index
    finally:
        index["elapsed_seconds"] = round(time.monotonic() - start, 3)
        write_index(root, index)


def main(argv=None):
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--profile", choices=LIVE, required=True)
    p.add_argument("--case", action="append", default=[])
    p.add_argument("--tag", action="append", default=[])
    p.add_argument("--receipt", type=Path, required=True)
    p.add_argument("--output-dir", type=Path, required=True)
    p.add_argument("--expected-head", required=True)
    args = p.parse_args(argv)
    # Reuse the existing hosted N2 fixture, never initialize credentials here.
    try:
        if (os.environ.get("GITHUB_ACTIONS") != "true" or os.environ.get("RUNNER_ENVIRONMENT") != "github-hosted"
                or os.geteuid() == 0 or not re.fullmatch("[0-9a-f]{40}", args.expected_head)
                or os.environ.get("N2_EXACT_HEAD") != args.expected_head
                or os.environ.get("N2_EVIDENCE_LANE") != "scoped-pr211-automatic"):
            raise ValueError("unsupported hosted lane")
        path = args.receipt
        if (path != path.resolve() or path.name != "actor.receipt"
                or path.parent.parent != Path("/tmp") or not path.parent.name.startswith("bw-n2-installed.")):
            raise ValueError("unexpected receipt path")
        token_receipt_id(path)
        candidate = path.parent / "candidate-a"
        binary = hashlib.sha256(candidate.read_bytes()).hexdigest()
        cases = cases_for(args.profile, case_ids=args.case, tags=args.tag)
        def native_empty():
            value = subprocess.run(["sudo", "-n", "incus", "list", "--all-projects", "-c", "n", "-f", "csv"],
                                   capture_output=True, text=True, timeout=30, check=False)
            return value.returncode == 0 and not value.stdout.strip()

        # Exercise the same operator entry-point orchestration using the
        # already-issued, authorized hosted test credential. Keep exact native
        # identity and independent inventory checks; do not issue a new token.
        from mcp_acceptance import ENDPOINT, run_local
        local_args = argparse.Namespace(profile=args.profile, token_file=None, token_env=None,
                                        url=ENDPOINT, expected_head=args.expected_head)
        result = run_local(local_args, cases, args.output_dir, supplied_token=token(path),
                           expected_binary=binary, native_empty=native_empty,
                           evidence_kind="INSTALLED_HOSTED_MCP")
        print("MCP_PORTABLE_PROFILE=" + result["verdict"], flush=True)
        return 0 if result["verdict"] == "PASS" else 1
    except (MCPError, ValueError, KeyError, TypeError, OSError, subprocess.SubprocessError) as exc:
        print("MCP_PORTABLE_PROFILE=ERROR", file=sys.stderr, flush=True)
        # Retain sanitized failure evidence even if no connection was made.
        try:
            args.output_dir.mkdir(mode=0o700, parents=False, exist_ok=False)
            write_index(args.output_dir, {"schema_version": 1, "profile": args.profile,
                        "evidence_kind": "HOSTED_MCP_PRECONDITION_NOT_MET",
                        "verdict": "ERROR", "error_type": type(exc).__name__,
                        "elapsed_seconds": 0, "stages": []})
        except OSError:
            pass
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
