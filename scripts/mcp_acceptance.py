#!/usr/bin/env python3
"""Optional one-command local MCP acceptance on an authorized installation."""
from __future__ import annotations

import argparse
import json
import os
from pathlib import Path
import pwd
import re
import signal
import subprocess
import sys
import time
import uuid

from mcp_suite_batch import exclusive_json, inspect_journal
from mcp_suite_ci import execute, verify_status, write_index
from mcp_suite_profiles import READONLY_CASES, cases_for, plan
from mcp_testkit import LoopbackMCP, MCPError, token_from_env, token_from_file

ENDPOINT = "http://127.0.0.1:18650/mcp"
BIN = "/usr/local/bin/boxweave"


class LocalLease:
    """Use only ordinary installed CLI authority; no password or sudo automation."""
    def __init__(self, root):
        self.root = root
        self.actor_id = None
        self.state = "NOT_STARTED"
        account = pwd.getpwnam("boxweave")
        self.project = "user-" + str(account.pw_uid)
        if os.geteuid() == account.pw_uid:
            self.prefix = [BIN]
        elif os.geteuid() == 0:
            self.prefix = ["/usr/sbin/runuser", "-u", "boxweave", "--", BIN]
        else:
            raise ValueError("local CLI authority required")
        if not Path(BIN).is_file():
            raise ValueError("installed CLI unavailable")

    def command(self, *args):
        return subprocess.run(self.prefix + list(args), capture_output=True,
                              text=True, timeout=30, check=False)

    def acquire(self):
        # No plaintext receipt is ever written. A missing receipt is uncertain.
        exclusive_json(self.root / "credential-intent.json",
                       {"project": self.project, "ttl": "30m", "action": "token-create"})
        self.state = "ISSUANCE_UNCERTAIN"
        result = self.command("token-create", "-project", self.project, "-ttl", "30m")
        lines = result.stdout.splitlines()
        match = re.fullmatch(r"id=([0-9a-f]{32}) expires=(\S+)", lines[0]) if lines else None
        if match:
            self.actor_id = match[1]
            self.state = "ISSUED"
            exclusive_json(self.root / "credential-id.json",
                           {"project": self.project, "id": self.actor_id, "expires": match[2]})
        if result.returncode or not match or len(lines) != 2 or not lines[1].startswith("token="):
            raise ValueError("invalid CLI issuance receipt")
        value = lines[1][6:]
        if not value or len(value) > 8192 or any(ch in value for ch in "\r\n\x00"):
            raise ValueError("invalid credential")
        return value

    def release(self):
        if self.actor_id is None:
            return self.state
        self.state = "REVOCATION_UNCERTAIN"
        result = self.command("token-revoke", "-project", self.project, "-id", self.actor_id)
        if result.returncode == 0:
            self.state = "REVOKED"
        return self.state


def status_identity(status):
    if not all(v is True for v in (status.get("ready"), status.get("mcp_ready"),
                                   status.get("native", {}).get("ready"))):
        raise ValueError("installed MCP not ready")
    identity = {key: status.get(key) for key in ("commit", "version", "binary_sha256", "schema_version")}
    if (not isinstance(identity["commit"], str) or not re.fullmatch("[0-9a-f]{40}", identity["commit"])
            or not isinstance(identity["binary_sha256"], str)
            or not re.fullmatch("[0-9a-f]{64}", identity["binary_sha256"])
            or not isinstance(identity["version"], str) or not identity["version"]
            or type(identity["schema_version"]) is not int):
        raise ValueError("missing installed identity")
    identity["project"] = status["native"]["project"]
    if not isinstance(identity["project"], str) or not identity["project"]:
        raise ValueError("missing installed project")
    for key, value in (("owned", status["project_capacity"]["owned"]),
                       ("pending_creates", status["project_capacity"]["pending_creates"]),
                       ("active_directions", status["scoped_peer_capacity"]["active_directions"])):
        if type(value) is not int or value < 0:
            raise ValueError("invalid observed capacity")
        identity[key] = value
    return identity


def inspect_run(root):
    """Offline only: never resume mutations, revoke a guessed ID, or delete resources."""
    suite = root / "suite"
    paths = sorted(p for stage in ("setup", "cases", "teardown")
                   for p in (suite / stage).glob("*.jsonl"))
    result = {"scope": "OFFLINE_INSPECTION_ONLY", "journals": []}
    for path in paths:
        try:
            value = inspect_journal(path)
        except (ValueError, OSError, KeyError, TypeError):
            value = {"journal_complete": False, "error": "INVALID_OR_PARTIAL_JOURNAL"}
        result["journals"].append({"path": str(path.relative_to(root)), "inspection": value})
    result["credential_intent_present"] = (root / "credential-intent.json").is_file()
    result["credential_id_present"] = (root / "credential-id.json").is_file()
    result["final_index_present"] = (root / "index.json").is_file()
    return result


def run_local(args, cases, root, *, supplied_token=None, expected_binary=None,
              native_empty=None, evidence_kind="INSTALLED_LOCAL_MCP"):
    root.mkdir(mode=0o700, parents=False, exist_ok=False)
    start = time.monotonic()
    index = {"schema_version": 1, "profile": args.profile, "evidence_kind": evidence_kind,
             "verdict": "ERROR", "credential": "NOT_STARTED", "stages": [],
             "selected_cases": [c["id"] for c in cases]}
    lease = None
    try:
        mutate = any(c["id"] not in READONLY_CASES for c in cases)
        if supplied_token is not None:
            value = supplied_token
            index["credential"] = "SUPPLIED_NOT_REVOKED"
        elif args.token_file:
            value = token_from_file(args.token_file)
            index["credential"] = "SUPPLIED_NOT_REVOKED"
        elif args.token_env or os.environ.get("BOXWEAVE_MCP_TOKEN"):
            value = token_from_env(args.token_env or "BOXWEAVE_MCP_TOKEN")
            index["credential"] = "SUPPLIED_NOT_REVOKED"
        else:
            if args.url != ENDPOINT:
                raise ValueError("automatic CLI issuance supports only default loopback endpoint")
            lease = LocalLease(root)
            value = lease.acquire()
        with LoopbackMCP(args.url, token=value, allow_mutations=mutate, timeout=60) as client:
            baseline = status_identity(client.host_status())
            if lease is not None and baseline["project"] != lease.project:
                raise ValueError("local CLI and MCP project mismatch")
            if args.expected_head and baseline["commit"] != args.expected_head:
                raise ValueError("installed source mismatch")
            index["candidate"] = baseline

            def verify(status):
                if expected_binary is not None:
                    verify_status(status, args.expected_head, expected_binary)
                if status_identity(status) != baseline:
                    raise ValueError("installed identity or observed capacity changed")

            result = execute(client, cases, root / "suite", profile=args.profile,
                             head=baseline["commit"], status_check=verify, native_empty=native_empty,
                             evidence_kind=evidence_kind, progress=lambda name: print("MCP stage: " + name, file=sys.stderr, flush=True))
            index["verdict"] = result["verdict"]
            index["stages"] = result["stages"]
            index["suite_index"] = "suite/index.json"
            if "fixture_ids" in result:
                index["fixture_ids"] = result["fixture_ids"]
    except KeyboardInterrupt:
        index["verdict"] = "INTERRUPTED"
    except (MCPError, ValueError, TypeError, KeyError, OSError, subprocess.SubprocessError) as exc:
        index["error_type"] = type(exc).__name__
    finally:
        if lease is not None:
            try:
                index["credential"] = lease.release()
            except (OSError, ValueError, subprocess.SubprocessError, KeyboardInterrupt):
                index["credential"] = lease.state
            if index["credential"] != "REVOKED" and index["verdict"] == "PASS":
                index["verdict"] = "ERROR"
        index["elapsed_seconds"] = round(time.monotonic() - start, 3)
        write_index(root, index)
    return index


def main(argv=None):
    p = argparse.ArgumentParser(description=__doc__)
    selection = p.add_mutually_exclusive_group()
    selection.add_argument("--full", action="store_true", help="authorize mutating disposable-fixture suite")
    selection.add_argument("--affected", action="store_true", help="authorize selected disposable-fixture cases")
    selection.add_argument("--inspect-run", type=Path, help="offline inspect a previous run, never replay")
    selection.add_argument("--plan", choices=("contract", "smoke", "affected", "full", "specialist"))
    p.add_argument("--case", action="append", default=[])
    p.add_argument("--tag", action="append", default=[])
    p.add_argument("--output-dir", type=Path)
    p.add_argument("--url", default=ENDPOINT)
    p.add_argument("--expected-head")
    creds = p.add_mutually_exclusive_group()
    creds.add_argument("--token-file", type=Path)
    creds.add_argument("--token-env")
    args = p.parse_args(argv)
    try:
        if args.inspect_run or args.plan:
            if args.output_dir or args.token_file or args.token_env or args.expected_head or args.url != ENDPOINT:
                raise ValueError("offline selection does not accept live options")
            if args.inspect_run:
                if args.case or args.tag or not args.inspect_run.is_dir():
                    raise ValueError("invalid run directory")
                result = inspect_run(args.inspect_run)
            else:
                result = plan(args.plan, case_ids=args.case, tags=args.tag)
            print(json.dumps(result, indent=2, sort_keys=True))
            return 0
        args.profile = "full" if args.full else "affected" if args.affected else "smoke"
        cases = cases_for(args.profile, case_ids=args.case, tags=args.tag)
        if args.expected_head and not re.fullmatch("[0-9a-f]{40}", args.expected_head):
            raise ValueError("invalid expected source")
        root = args.output_dir or Path.cwd() / ("mcp-acceptance-" + uuid.uuid4().hex[:16])
        print("MCP acceptance: " + args.profile + "; report: " + str(root), flush=True)
        result = run_local(args, cases, root)
        print(json.dumps(result, indent=2, sort_keys=True))
        return 0 if result["verdict"] == "PASS" else 130 if result["verdict"] == "INTERRUPTED" else 1
    except (MCPError, ValueError, TypeError, KeyError, OSError):
        print("ERROR: invalid selection, output path or local prerequisites (details omitted)", file=sys.stderr)
        return 2


def terminate(_signum, _frame):
    raise KeyboardInterrupt


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, terminate)
    raise SystemExit(main())
