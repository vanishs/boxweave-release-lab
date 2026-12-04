#!/usr/bin/env python3
"""Optional unified profile selection for the existing portable MCP runner."""
from __future__ import annotations

import argparse
import json
from pathlib import Path
import sys

from mcp_suite import read_json
from mcp_suite_batch import run_many, select_cases
from mcp_testkit import LoopbackMCP, MCPError, token_from_env, token_from_file

ROOT = Path(__file__).resolve().parents[1] / "tests/mcp"
MANIFESTS = ("v1.json", "p4.json", "p5-readonly.json", "p7.json")
READONLY_CASES = frozenset({"project-review-clean", "inventory-readonly"})
LIVE = ("smoke", "affected", "full")
PROFILES = ("contract", *LIVE, "specialist")


def cases_for(profile, *, case_ids=(), tags=()):
    if profile not in ("contract", *LIVE):
        raise ValueError("profile is not portable")
    manifests = ("p5-readonly.json",) if profile == "smoke" else MANIFESTS
    cases = [case for name in manifests for case in select_cases(ROOT / name)]
    ids = [case["id"] for case in cases]
    if len(set(ids)) != len(ids):
        raise ValueError("duplicate case across manifests")
    if profile != "affected":
        if case_ids or tags:
            raise ValueError("selectors require affected profile")
        return cases
    wanted, labels = set(case_ids), set(tags)
    known_tags = {tag for case in cases for tag in case.get("tags", [])}
    if not (wanted or labels) or wanted - set(ids) or labels - known_tags:
        raise ValueError("missing or unknown affected selector")
    selected = [c for c in cases if (not wanted or c["id"] in wanted)
                and (not labels or labels.intersection(c.get("tags", [])))]
    if not selected:
        raise ValueError("empty affected selection")
    return selected


def plan(profile, *, case_ids=(), tags=()):
    if profile == "specialist":
        if case_ids or tags:
            raise ValueError("specialist uses original job names, not portable selectors")
        lanes = read_json(ROOT / "p5-specialists.json")["lanes"]
        ids = [lane["id"] for lane in lanes]
        if len(ids) != len(set(ids)) or any(not lane["requirements"] for lane in lanes):
            raise ValueError("invalid specialist index")
        return {"profile": profile, "scope": "INDEX_ONLY_NOT_EXECUTED",
                "lanes": [{"id": l["id"], "job_name": l["job_name"],
                           "kind": l["kind"], "required_markers": len(l["requirements"])}
                          for l in lanes]}
    cases = cases_for(profile, case_ids=case_ids, tags=tags)
    return {"profile": profile, "scope": "OFFLINE_VALIDATED_NOT_NATIVE",
            "cases": [{"id": c["id"], "inputs": c.get("inputs", []),
                       "steps": len(c["steps"]), "tags": c.get("tags", [])} for c in cases],
            "steps": sum(len(c["steps"]) for c in cases),
            "assertions": sum(len(s.get("assert", [])) for c in cases for s in c["steps"]),
            "expected_errors": sum("expect_error" in s for c in cases for s in c["steps"])}


def main(argv=None):
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("action", choices=("plan", "run"))
    p.add_argument("profile", choices=PROFILES)
    p.add_argument("--case", action="append", default=[])
    p.add_argument("--tag", action="append", default=[])
    p.add_argument("--inputs", type=Path)
    p.add_argument("--output-dir", type=Path)
    p.add_argument("--url", default="http://127.0.0.1:18650/mcp")
    creds = p.add_mutually_exclusive_group()
    creds.add_argument("--token-file", type=Path)
    creds.add_argument("--token-env", default="BOXWEAVE_MCP_TOKEN")
    p.add_argument("--allow-mutations", action="store_true")
    p.add_argument("--ack-disposable", action="store_true")
    args = p.parse_args(argv)
    try:
        if args.action == "plan":
            if args.inputs or args.output_dir or args.allow_mutations or args.ack_disposable:
                raise ValueError("plan is offline")
            result = plan(args.profile, case_ids=args.case, tags=args.tag)
        else:
            if args.profile not in LIVE or not args.inputs or not args.output_dir:
                raise ValueError("live profile requires inputs and new output directory")
            cases = cases_for(args.profile, case_ids=args.case, tags=args.tag)
            mutate = any(c["id"] not in READONLY_CASES for c in cases)
            if args.allow_mutations != mutate or args.ack_disposable != mutate:
                raise ValueError("mutation flags must match selected case scope")
            inputs = read_json(args.inputs)
            token = token_from_file(args.token_file) if args.token_file else token_from_env(args.token_env)
            with LoopbackMCP(args.url, token=token, timeout=60, allow_mutations=mutate) as client:
                result = run_many(cases, client, inputs=inputs, output_dir=args.output_dir)
        print(json.dumps(result, indent=2, sort_keys=True))
        return 0 if args.action == "plan" or result["verdict"] == "PASS" else 1
    except (MCPError, ValueError, TypeError, KeyError, OSError):
        print("ERROR: invalid profile, prerequisites or MCP response (details omitted)", file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
