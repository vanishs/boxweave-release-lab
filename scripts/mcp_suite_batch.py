"""Optional batch execution, read-only journal inspection and JUnit export."""
from __future__ import annotations

import hashlib
import json
import re
import time
import uuid
from pathlib import Path
from xml.etree import ElementTree as ET

from mcp_suite import ID, OID, Journal, canonical, read_json, run, unique_object, validate


def select_cases(manifest_path, *, case_ids=(), tags=()):
    path = Path(manifest_path).resolve()
    root = path.parent
    manifest = read_json(path)
    if (not isinstance(manifest, dict) or type(manifest.get("schema_version")) is not int
            or manifest["schema_version"] != 1 or not isinstance(manifest.get("scenarios"), list)):
        raise ValueError("invalid manifest")
    ids, selected = set(), []
    wanted_ids, wanted_tags = set(case_ids), set(tags)
    all_tags = set()
    for entry in manifest["scenarios"]:
        if not isinstance(entry, dict) or set(entry) != {"id", "path", "tags"}:
            raise ValueError("invalid manifest entry")
        name, relative, labels = entry["id"], entry["path"], entry["tags"]
        if not isinstance(name, str) or not ID.fullmatch(name) or name in ids:
            raise ValueError("invalid or duplicate case ID")
        if (not isinstance(relative, str) or Path(relative).is_absolute()
                or not isinstance(labels, list) or not all(isinstance(t, str) for t in labels)):
            raise ValueError("invalid manifest path or tags")
        ids.add(name)
        all_tags.update(labels)
        candidate = (root / relative).resolve()
        if not candidate.is_relative_to(root) or candidate.suffix != ".json":
            raise ValueError("manifest path outside suite root")
        if (not wanted_ids or name in wanted_ids) and (not wanted_tags or wanted_tags & set(labels)):
            case = validate(read_json(candidate))
            if case["id"] != name or set(case.get("tags", [])) != set(labels):
                raise ValueError("manifest and case metadata disagree")
            selected.append(case)
    if wanted_ids - ids or wanted_tags - all_tags or not selected:
        raise ValueError("unknown or empty case selection")
    return selected


def exclusive_json(path, value):
    with Path(path).open("x", encoding="utf-8") as out:
        out.write(canonical(value).decode("utf-8") + "\n")


def junit_report(reports, path):
    root = ET.Element("testsuites")
    for report in reports:
        records = report["records"]
        failures = sum(r["verdict"] == "FAIL" for r in records)
        skipped = sum(r["verdict"] not in ("PASS", "FAIL") for r in records)
        group = ET.SubElement(root, "testsuite", name=report["suite"], tests=str(len(records)),
                              failures=str(failures), skipped=str(skipped),
                              time=str(report.get("elapsed_seconds", 0)))
        for row in records:
            case = ET.SubElement(group, "testcase", classname=report["suite"], name=row["step"])
            if row["verdict"] == "FAIL":
                ET.SubElement(case, "failure", message="Scenario assertion or step failed")
            elif row["verdict"] != "PASS":
                ET.SubElement(case, "skipped", message=row["verdict"])
    with Path(path).open("xb") as out:
        ET.ElementTree(root).write(out, encoding="utf-8", xml_declaration=True)


def run_many(cases, client, *, inputs, output_dir, batch_id=None, evidence_kind="LOOPBACK_MCP"):
    """Sequential cases. Do not assume an uncertain/shared fixture is independent."""
    names = [c["id"] for c in cases]
    if not names or len(names) != len(set(names)) or not isinstance(inputs, dict) or set(inputs) != set(names):
        raise ValueError("exact per-case inputs required")
    for case in cases:
        validate(case)
        value = inputs[case["id"]]
        if not isinstance(value, dict) or set(value) != set(case.get("inputs", [])):
            raise ValueError("case inputs mismatch")
        canonical(value)
    batch_id = batch_id or uuid.uuid4().hex
    if not isinstance(batch_id, str) or not ID.fullmatch(batch_id) or not 16 <= len(batch_id) <= 48:
        raise ValueError("batch ID must be 16..48 safe characters")
    root = Path(output_dir)
    root.mkdir(mode=0o700, parents=False, exist_ok=False)
    reports, stopped = [], False
    start = time.monotonic()
    for case in cases:
        name = case["id"]
        run_id = batch_id + "-" + hashlib.sha256(name.encode()).hexdigest()[:12]
        if stopped:
            # Skipped cases have no connection, observations or candidate.
            # Keep a schema-valid stub without inventing execution metadata.
            report = {"schema_version": 1, "suite": name, "verdict": "SKIP",
                      "evidence_kind": evidence_kind, "reason": "DEPENDENCY_NOT_PASSED",
                      "coverage": [], "records": [
                          {"step": s["id"], "tool": s["tool"], "verdict": "SKIP",
                           "checks": [], "coverage": []} for s in case["steps"]]}
        else:
            with Journal(root / (name + ".jsonl")) as journal:
                report = run(case, client, inputs=inputs[name], run_id=run_id, journal=journal,
                             evidence_kind=evidence_kind)
            if report["verdict"] != "PASS":
                stopped = True
        exclusive_json(root / (name + ".json"), report)
        reports.append(report)
    planned = {label for case in cases for s in case["steps"] for label in s.get("coverage", [])}
    covered = {label for report in reports for label in report["coverage"]}
    passed_tools = {tool for report in reports for tool in report.get("passed_tools", [])}
    catalog_tools = {tool for report in reports for tool in report.get("catalog_tools", [])}
    planned_tools = {s["tool"] for case in cases for s in case["steps"]}
    if any("wait" in s for case in cases for s in case["steps"]):
        planned_tools.add("operation_get")
    summary = {"schema_version": 1, "batch_id": batch_id, "evidence_kind": evidence_kind,
               "verdict": next((r["verdict"] for r in reports if r["verdict"] != "PASS"), "PASS"),
               "cases": [{"id": r["suite"], "verdict": r["verdict"]} for r in reports],
               "coverage": sorted(covered), "planned_coverage": sorted(planned),
               "uncovered": sorted(planned - covered),
               "passed_tools": sorted(passed_tools), "planned_tools": sorted(planned_tools),
               "uncovered_planned_tools": sorted(planned_tools - passed_tools),
               "catalog_tools": sorted(catalog_tools), "uncovered_catalog_tools": sorted(catalog_tools - passed_tools),
               "tool_calls": sum(r.get("tool_calls", 0) for r in reports),
               "elapsed_seconds": round(time.monotonic() - start, 3)}
    exclusive_json(root / "batch.json", summary)
    junit_report(reports, root / "junit.xml")
    from mcp_coverage import audit
    exclusive_json(root / "coverage-audit.json", audit(cases, {r["suite"]: r for r in reports}))
    return summary


def inspect_journal(path):
    """Local diagnostic only. A missing receipt never proves non-admission."""
    path = Path(path)
    if path.stat().st_size > 64 * 1024 * 1024:
        raise ValueError("journal exceeds inspection limit")
    events, partial = [], False
    with path.open("rb") as stream:
        for line in stream:
            if not line.endswith(b"\n"):
                partial = True
                break
            event = json.loads(line, object_pairs_hook=unique_object)
            if not isinstance(event, dict):
                raise ValueError("invalid journal event")
            events.append(event)
    if not events or events[0].get("event") != "start":
        raise ValueError("missing journal start")
    start = events[0]
    ref = start.get("run_id")
    if not isinstance(ref, str) or not ID.fullmatch(ref):
        raise ValueError("invalid journal run ID")
    steps, finished = {}, None
    for event in events[1:]:
        kind = event.get("event")
        if finished is not None:
            raise ValueError("event after finish")
        if kind == "finish":
            finished = event.get("verdict")
            if not isinstance(finished, str):
                raise ValueError("invalid finish")
            continue
        step = event.get("step")
        if not isinstance(step, str) or not ID.fullmatch(step):
            raise ValueError("invalid journal step")
        row = steps.setdefault(step, {"step": step})
        if kind == "intent":
            if "intent" in row:
                raise ValueError("duplicate intent")
            row["intent"] = {k: event[k] for k in ("tool", "args_sha256", "mutation", "idempotency_key", "work_ref") if k in event}
        elif kind in ("receipt", "observation"):
            receipt = {k: event[k] for k in ("operation_id", "state", "native_operation_id", "artifact_id", "box_id", "box_uuid") if k in event}
            if "operation_id" in receipt and (not isinstance(receipt["operation_id"], str)
                                               or not OID.fullmatch(receipt["operation_id"])):
                raise ValueError("invalid receipt operation ID")
            row.setdefault("receipt", {}).update(receipt)
        elif kind == "step":
            row["verdict"] = event.get("verdict")
        else:
            raise ValueError("unknown journal event")
    originals, uncertain = set(), []
    for row in steps.values():
        intent = row.get("intent", {})
        if intent.get("mutation") is False or not intent.get("idempotency_key"):
            continue
        receipt = row.get("receipt", {})
        if receipt.get("operation_id"):
            originals.add(receipt["operation_id"])
        if ("verdict" not in row or str(row.get("verdict", "")).startswith("BLOCKED_")):
            uncertain.append(row["step"])
    return {"run_id": ref, "suite": start.get("suite"), "recorded_verdict": finished,
            "journal_complete": finished is not None and not partial,
            "trailing_partial_event": partial, "known_originals": sorted(originals),
            "steps_requiring_review": uncertain, "safe_to_retry_unknown": False,
            "steps": list(steps.values()),
            "coverage": "LOCAL_JOURNAL_ONLY_NOT_LIVE_ADMISSION_PROOF"}


def observe_journal(path, client):
    result = inspect_journal(path)
    result["work_observation"] = client.recover_work(result["run_id"])
    result["known_observations"] = []
    for original in result["known_originals"]:
        reply = client.operation_get(original)
        if reply.get("operation_id") != original:
            raise ValueError("original observation mismatch")
        result["known_observations"].append({"operation_id": original, "state": reply.get("state"),
                                             "work_ref_matches": reply.get("work_ref") == result["run_id"]})
    return result
