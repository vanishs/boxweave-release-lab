"""Compute explicit portable coverage denominators; never infer release signoff."""
from __future__ import annotations

import argparse
import json
from pathlib import Path

from mcp_suite import digest, read_json

ROOT = Path(__file__).resolve().parents[1] / "tests/mcp"
REGISTRY = ROOT / "coverage-registry.json"


def selector(step):
    tool, args = step["tool"], step["args"]
    if tool == "box_get":
        value = "detail" if args.get("detail") else "include" if "include" in args else args.get("view", "basic")
    elif tool == "box_list":
        value = "ids" if "box_ids" in args else "name" if "name" in args else "status" if "status" in args else "page"
    elif tool == "operation_get":
        value = "batch" if "operation_ids" in args else "single"
    elif tool == "box_peer_set":
        value = {True: "allow", False: "revoke"}.get(args.get("allow"), "unknown")
    elif tool == "port_forward_create":
        value = args.get("protocol", "unknown")
    elif tool == "operation_output_get":
        value = args.get("stream", "unknown")
    elif tool == "box_activity_get":
        value = args.get("view", "overview")
    else:
        default = {"box_start": "start", "box_file_list": "list",
                   "box_file_read": "bytes", "operation_recover": "inspect"}.get(tool, "default")
        value = args.get("action", args.get("mode", default))
        if tool == "box_file_read" and value == "batch_read":
            value = "batch"
    return tool + ":" + str(value)


def outcome(step):
    if "expect_error" in step or step.get("wait", {}).get("state") in ("FAILED", "CANCELLED"):
        return "expected_negative"
    return "positive"


def dimension(universe, planned, passed):
    return {"denominator": len(universe), "planned": len(planned & universe),
            "passed": None if passed is None else len(passed & universe),
            "not_planned": sorted(universe - planned),
            "not_passed": None if passed is None else sorted(universe - passed)}


def audit(cases, reports=None, registry=None):
    registry = registry or read_json(REGISTRY)
    tools = set(registry["tools"])
    modes = {tool + ":" + mode for tool, values in registry["tools"].items() for mode in values}
    boundary_ids = {x["id"] for x in registry["boundaries"]}
    expected_negative_only = set(registry["negative_only"])
    if not expected_negative_only <= modes:
        raise ValueError("invalid negative-only mode registry")
    refs = {}
    planned, passed = set(), set()
    planned_modes, positive_modes, negative_modes = set(), set(), set()
    passed_positive, passed_negative, passed_tools = set(), set(), set()
    labels, passed_labels, unmapped = set(), set(), set()
    assertions, passed_assertions, negative_checks, passed_negative_checks = 0, 0, 0, 0
    counts = {}
    candidate_digests, evidence_kinds = set(), set()
    if reports is not None and set(reports) - {c["id"] for c in cases}:
        raise ValueError("report outside selected cases")
    for case in cases:
        name = case["id"]
        report = reports.get(name) if reports is not None else None
        rows = []
        if report is not None:
            if report.get("suite") != name:
                raise ValueError("report suite mismatch")
            rows = report.get("records", [])
            if report.get("verdict") == "SKIP" and any(row.get("verdict") != "SKIP" for row in rows):
                raise ValueError("skipped report contains executed steps")
            if report.get("verdict") != "SKIP":
                if report.get("suite_sha256") != digest(case):
                    raise ValueError("scenario digest mismatch")
                candidate_digests.add(digest(report.get("candidate", {})))
            evidence_kinds.add(report.get("evidence_kind", "UNSPECIFIED"))
            if len(rows) != len(case["steps"]):
                raise ValueError("report step count mismatch")
            counts[report["verdict"]] = counts.get(report["verdict"], 0) + 1
        elif reports is not None:
            counts["NOT_REPORTED"] = counts.get("NOT_REPORTED", 0) + 1
        for i, step in enumerate(case["steps"]):
            ref = name + "#" + step["id"]
            if ref in refs:
                raise ValueError("duplicate scenario step")
            refs[ref] = step
            planned.add(ref)
            mode = selector(step)
            planned_modes.add(mode)
            if mode not in modes:
                unmapped.add(mode)
            negative = outcome(step) == "expected_negative"
            (negative_modes if negative else positive_modes).add(mode)
            labels.update(step.get("coverage", []))
            assertions += len(step.get("assert", []))
            negative_checks += int("expect_error" in step)
            if "wait" in step:
                planned_modes.add("operation_get:single")
                positive_modes.add("operation_get:single")
            if report is None:
                continue
            row = rows[i]
            if row.get("step") != step["id"] or row.get("tool") != step["tool"]:
                raise ValueError("report step identity mismatch")
            if row.get("verdict") != "PASS":
                continue
            checks = row.get("checks", [])
            if ([c.get("path") for c in checks] != [a["path"] for a in step.get("assert", [])]
                    or any(c.get("passed") is not True for c in checks)):
                raise ValueError("passing step assertion evidence mismatch")
            if "expect_error" in step:
                if any(row.get("diagnostic", {}).get(k) != v for k, v in step["expect_error"].items()):
                    raise ValueError("expected error evidence mismatch")
                passed_negative_checks += 1
            if "wait" in step:
                if row.get("receipt", {}).get("state") != step["wait"]["state"]:
                    raise ValueError("wait receipt evidence mismatch")
                passed_positive.add("operation_get:single")
                passed_tools.add("operation_get")
            passed.add(ref)
            passed_assertions += len(checks)
            passed_labels.update(step.get("coverage", []))
            (passed_negative if negative else passed_positive).add(mode)
            passed_tools.add(step["tool"])
    planned_tools = {m.split(":", 1)[0] for m in planned_modes}
    planned_bounds = {x["id"] for x in registry["boundaries"] if set(x["witness_steps"]) & planned}
    passed_bounds = {x["id"] for x in registry["boundaries"] if set(x["witness_steps"]) & passed}
    # A negative-only contract is satisfied by a verified expected refusal.
    planned_satisfied = (positive_modes - expected_negative_only) | (negative_modes & expected_negative_only)
    passed_satisfied = (passed_positive - expected_negative_only) | (passed_negative & expected_negative_only)
    observed = reports is not None
    return {"schema_version": 1, "scope": registry["scope"], "registry_sha256": digest(registry),
            "evidence_scope": "REPORT_ACCOUNTING_NOT_AUTHENTICATION" if observed else "OFFLINE_PLAN_NOT_EXECUTED",
            "evidence_kinds": sorted(evidence_kinds), "candidate_identity_count": len(candidate_digests),
            "case_verdict_counts": counts, "cases": len(cases),
            "steps": {"planned": len(planned), "passed": len(passed) if observed else None},
            "assertions": {"planned": assertions, "passed_in_passing_steps": passed_assertions if observed else None},
            "typed_expected_errors": {"planned": negative_checks, "passed": passed_negative_checks if observed else None},
            "labels": dimension(labels, labels, passed_labels if observed else None),
            "tools_any_outcome": dimension(tools, planned_tools, passed_tools if observed else None),
            "primary_selectors_exercised": dimension(modes, planned_modes, (passed_positive | passed_negative) if observed else None),
            "primary_selectors_expected_outcome": dimension(modes, planned_satisfied, passed_satisfied if observed else None),
            "positive_selectors": sorted(passed_positive if observed else positive_modes),
            "expected_negative_selectors": sorted(passed_negative if observed else negative_modes),
            "selected_boundaries": dimension(boundary_ids, planned_bounds, passed_bounds if observed else None),
            "unmapped_selectors": sorted(unmapped), "release_verdict": "NOT_ASSESSED"}


def main(argv=None):
    from mcp_suite_profiles import cases_for
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--profile", choices=("smoke", "affected", "full"), default="full")
    p.add_argument("--case", action="append", default=[])
    p.add_argument("--tag", action="append", default=[])
    p.add_argument("--batch-dir", type=Path)
    args = p.parse_args(argv)
    cases = cases_for(args.profile, case_ids=args.case, tags=args.tag)
    reports = None
    if args.batch_dir:
        reports = {c["id"]: read_json(args.batch_dir / (c["id"] + ".json")) for c in cases
                   if (args.batch_dir / (c["id"] + ".json")).is_file()}
    print(json.dumps(audit(cases, reports), indent=2, sort_keys=True))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
