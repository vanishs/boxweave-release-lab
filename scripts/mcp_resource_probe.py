#!/usr/bin/env python3
"""Read-only P4 check of actual ResourceLink envelopes, not Agent attachments."""
from __future__ import annotations

import argparse
import hashlib
import json
from pathlib import Path
import re
import sys
from urllib.parse import quote

from mcp_suite import equal
from mcp_testkit import LoopbackMCP, MCPError, ProbeReport, token_from_file

MARKER = "alpha\nbeta\ngamma\n"
UUID = re.compile(r"[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}")


def wire_result(report, name, reply, expected_uri=None):
    """Reject missing structured data, mismatching legacy JSON or link shape."""
    raw = reply.raw
    structured = raw.get("structuredContent")
    report.check(name + "-structured", isinstance(structured, dict)
                 and equal(structured, reply.structured))
    content = raw.get("content")
    report.check(name + "-content", isinstance(content, list)
                 and all(isinstance(item, dict) for item in content))
    expected_types = ["text"] if expected_uri is None else ["text", "resource_link"]
    report.check(name + "-types", [item.get("type") for item in content] == expected_types)
    try:
        legacy = json.loads(content[0]["text"])
    except (ValueError, KeyError, TypeError):
        legacy = None
    report.check(name + "-legacy", equal(legacy, structured))
    if expected_uri is not None:
        link = content[1]
        report.check(name + "-link", link.get("uri") == expected_uri
                     and link.get("name") == "lines.txt"
                     and type(link.get("size")) is int and link["size"] == len(MARKER))
    # Tracking IDs are request-specific; all other inline fields must agree.
    return {k: v for k, v in structured.items() if k != "tracking_id"}


def probe(client, report, box, directory):
    if not UUID.fullmatch(box) or not re.fullmatch(r"/root/[a-zA-Z0-9_-]{1,80}", directory):
        raise ValueError("exact disposable Box UUID and synthetic fixture directory required")
    path = directory + "/lines.txt"
    cases = [
        ("read", "box_file_read", {"mode": "text", "path": path}),
        ("stat", "box_file_list", {"mode": "stat", "path": path}),
        ("search", "box_file_search", {"mode": "filename", "path": directory,
                                      "query": "lines.txt", "depth": 1}),
    ]
    incarnation = None
    for name, tool, args in cases:
        args = {"box_id": box, **args}
        base = wire_result(report, name + "-omitted", client.call(tool, args))
        inc = base.get("incarnation")
        report.check(name + "-identity", base.get("box_id") == box
                     and isinstance(inc, str) and UUID.fullmatch(inc) is not None
                     and (incarnation is None or inc == incarnation))
        incarnation = inc
        uri = f"boxweave://boxes/{box}/{incarnation}/fs" + quote(path, safe="/-._~")
        report.check(name + "-complete", base.get("complete") is True)
        if name == "read":
            report.check("read-marker", base.get("whole_file") is True
                         and base.get("text") == MARKER
                         and base.get("page_sha256") == hashlib.sha256(MARKER.encode()).hexdigest())
        elif name == "stat":
            meta = base.get("metadata", {})
            report.check("stat-marker", meta.get("type") == "file" and meta.get("size") == len(MARKER))
        else:
            matches = base.get("matches", [])
            report.check("search-marker", isinstance(matches, list) and len(matches) == 1
                         and matches[0].get("path") == "lines.txt"
                         and matches[0].get("uri") == uri
                         and matches[0].get("metadata", {}).get("size") == len(MARKER))
        for flag in (False, True):
            label = name + ("-true" if flag else "-false")
            observed = wire_result(report, label,
                                   client.call(tool, {**args, "include_resource_links": flag}),
                                   uri if flag else None)
            report.check(label + "-inline-parity", equal(base, observed))


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--box", required=True)
    ap.add_argument("--directory", required=True, help="existing synthetic filesystem-deep fixture directory")
    ap.add_argument("--token-file", type=Path)
    ap.add_argument("--report", type=Path)
    args = ap.parse_args()
    report = ProbeReport("p4-resource-link-wire")
    rc = 1
    try:
        with LoopbackMCP(token=token_from_file(args.token_file) if args.token_file else None) as client:
            probe(client, report, args.box, args.directory)
        rc = 0
    except (MCPError, AssertionError, ValueError, OSError, TypeError, KeyError):
        # Never print raw payload, credentials or an unexpected exception body.
        print("ResourceLink probe failed or blocked; inspect sanitized checks.", file=sys.stderr)
    result = report.as_dict()
    result["verdict"] = "PASS" if rc == 0 else ("FAIL" if result["failed"] else "BLOCKED")
    print(json.dumps(result, indent=2))
    if args.report:
        with args.report.open("x", encoding="utf-8") as stream:
            json.dump(result, stream, indent=2)
            stream.write("\n")
    return rc


if __name__ == "__main__":
    raise SystemExit(main())
