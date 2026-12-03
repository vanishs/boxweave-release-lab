#!/usr/bin/env python3
"""Read-only v1 release policy primitives. No GitHub mutation or release authority."""
from __future__ import annotations

import hashlib
import json
import re
import subprocess
from pathlib import Path

TAG = re.compile(r"v(1)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-rc\.([1-9][0-9]*))?")
SHA = re.compile(r"[0-9a-f]{40}")
DIGEST = re.compile(r"[0-9a-f]{64}")


def require(ok, reason):
    if not ok:
        raise ValueError(reason)


def parse_tag(tag):
    match = TAG.fullmatch(tag) if isinstance(tag, str) else None
    require(match is not None, "invalid v1 release tag")
    return tuple(map(int, match.groups()[:3])), int(match[4] or 0)


def core_tag(core):
    return "v" + ".".join(map(str, core))


def json_bytes(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":"), ensure_ascii=False,
                      allow_nan=False).encode("utf-8")


def fingerprint(value):
    return hashlib.sha256(json_bytes(value)).hexdigest()


def ordered_entries(entries, identity):
    require(isinstance(entries, list), "missing discovery collection")
    result = {}
    for entry in entries:
        require(isinstance(entry, dict) and isinstance(entry.get(identity), str)
                and entry[identity] and entry[identity] not in result,
                "missing or duplicate discovery identity")
        result[entry[identity]] = entry
    return [result[key] for key in sorted(result)]


def canonical_catalog(snapshot):
    """Preserve all discovered metadata except the server build-version stamp.

    Concrete resources are runtime inventory. Static resource templates are contract.
    Collection order is immaterial; schema arrays are not normalized.
    """
    require(isinstance(snapshot, dict) and snapshot.get("complete") is True,
            "incomplete discovery snapshot")
    require(SHA.fullmatch(snapshot.get("source", "")) is not None
            and snapshot.get("credential_scope") == "owned-actor",
            "unbound discovery source or credential scope")
    init = snapshot.get("initialize")
    require(isinstance(init, dict) and isinstance(init.get("protocolVersion"), str)
            and bool(init["protocolVersion"]) and isinstance(init.get("capabilities"), dict)
            and isinstance(init.get("serverInfo"), dict), "incomplete initialize response")
    require(init["serverInfo"].get("name") == "boxweave", "wrong server identity")
    caps = init["capabilities"]
    require("tools" in caps, "tools capability missing")
    init = dict(init)
    init["serverInfo"] = {k: v for k, v in init["serverInfo"].items() if k != "version"}
    tools = ordered_entries(snapshot.get("tools"), "name")
    require(bool(tools) and all(isinstance(t.get("inputSchema"), dict) for t in tools),
            "empty or incomplete tool schemas")
    templates = ordered_entries(snapshot.get("resourceTemplates"), "uriTemplate")
    require("resources" in caps or not templates, "unexpected resource templates")
    result = {"initialize": init, "tools": tools, "resourceTemplates": templates}
    if "prompts" in caps:
        result["prompts"] = ordered_entries(snapshot.get("prompts"), "name")
    return result


def compare_catalogs(before, after):
    a, b = canonical_catalog(before), canonical_catalog(after)
    require(a["initialize"]["protocolVersion"] == b["initialize"]["protocolVersion"]
            and before["credential_scope"] == after["credential_scope"],
            "incomparable protocol or credential scope")
    differences = []
    for field in ("tools", "resourceTemplates", "prompts"):
        key = "uriTemplate" if field == "resourceTemplates" else "name"
        old = {x[key]: x for x in a.get(field, [])}
        new = {x[key]: x for x in b.get(field, [])}
        for name in sorted(old.keys() | new.keys()):
            if name not in old or name not in new:
                differences.append({"collection": field, "identity": name,
                                    "change": "added" if name not in old else "removed"})
            elif json_bytes(old[name]) != json_bytes(new[name]):
                fields = sorted(k for k in old[name].keys() | new[name].keys()
                                if k not in old[name] or k not in new[name]
                                or json_bytes(old[name][k]) != json_bytes(new[name][k]))
                differences.append({"collection": field, "identity": name,
                                    "change": "modified", "fields": fields})
    for k in sorted(a["initialize"].keys() | b["initialize"].keys()):
        if k not in a["initialize"] or k not in b["initialize"] or json_bytes(a["initialize"][k]) != json_bytes(b["initialize"][k]):
            differences.append({"collection": "initialize", "identity": k, "change": "modified"})
    return {"baseline_source": before["source"], "candidate_source": after["source"],
            "baseline_fingerprint": fingerprint(a), "candidate_fingerprint": fingerprint(b),
            "differences": differences}


def git(root, *args):
    return subprocess.check_output(("git", "-C", str(root), *args), stderr=subprocess.PIPE)


def changed_paths(root, base, head):
    require(SHA.fullmatch(base) and SHA.fullmatch(head), "invalid source identity")
    for sha in (base, head):
        require(git(root, "rev-parse", sha + "^{commit}").decode().strip() == sha,
                "missing exact source")
    # Full tree delta, no rename heuristics or commit-message classification.
    raw = git(root, "diff", "--no-renames", "--name-only", "-z", base, head, "--")
    return sorted(p.decode("utf-8") for p in raw.split(b"\0") if p)


def definitely_nonproduct(path):
    if path.startswith(".github/"):
        return False
    return (path.lower().endswith((".md", ".markdown", ".mdx", ".rst", "_test.go"))
            or path.startswith("tests/")
            or bool(re.fullmatch(r"scripts/test_[^/]+\.py", path)))


def classify(comparison, paths, review=None):
    """Unknown product/semantic changes require source-bound reviewed evidence.

    The caller supplies behavioral evidence, not a self-certifying version override.
    A review is tied to both exact revisions, fingerprints and complete path delta.
    """
    paths = sorted(set(paths))
    change = comparison["baseline_fingerprint"] != comparison["candidate_fingerprint"]
    require(change == bool(comparison["differences"]), "inconsistent catalog comparison")
    if not change and all(definitely_nonproduct(p) for p in paths) and review is None:
        return {"kind": "none", "reason": "Only documentation/test paths; unchanged catalog"}
    if not isinstance(review, dict):
        return {"kind": "review", "reason": "Product or contract delta needs behavioral review"}
    bound = {k: comparison[k] for k in ("baseline_source", "candidate_source",
                                        "baseline_fingerprint", "candidate_fingerprint")}
    bound["paths_sha256"] = fingerprint(paths)
    require(all(review.get(k) == v for k, v in bound.items()), "stale behavioral review")
    require(isinstance(review.get("reason"), str) and review["reason"].strip()
            and isinstance(review.get("evidence"), list) and bool(review["evidence"])
            and all(isinstance(x, str) and x.strip() for x in review["evidence"]),
            "missing behavioral evidence")
    semantics, product = review.get("semantics"), review.get("product")
    require(semantics in ("unchanged", "contract", "major", "unknown")
            and product in ("changed", "unchanged", "unknown"), "invalid review decision")
    if semantics in ("major", "unknown") or product == "unknown":
        return {"kind": "review", "reason": review["reason"]}
    if change or semantics == "contract":
        require(product == "changed", "contract change cannot be nonproduct")
        kind = "minor"
    elif product == "changed":
        kind = "patch"
    else:
        kind = "none"
    return {"kind": kind, "reason": review["reason"], "evidence": review["evidence"]}


def release_identity(record):
    """Validate identity shape; live retrieval and digest proof belong to inventory adapter."""
    require(isinstance(record, dict), "invalid release record")
    core, rc = parse_tag(record.get("tag"))
    require(type(record.get("id")) is int and record["id"] > 0
            and record.get("draft") is False and record.get("prerelease") is bool(rc)
            and SHA.fullmatch(record.get("source", "")) is not None
            and DIGEST.fullmatch(record.get("manifest_sha256", "")) is not None,
            "incomplete published identity")
    return core, rc


def verify_release_manifest(root, record, raw):
    """Bind a retrieved manifest to its published digest and exact local tag."""
    core, seq = release_identity(record)
    from v1_stable_gate import obj
    require(isinstance(raw, bytes) and hashlib.sha256(raw).hexdigest() == record["manifest_sha256"],
            "release manifest digest mismatch")
    manifest = obj(raw)
    tag = record["tag"]
    require(manifest.get("format") == 1 and manifest.get("product") == "boxweave-v1"
            and manifest.get("tag") == tag and manifest.get("version") == tag[1:]
            and manifest.get("source") == record["source"], "release manifest identity mismatch")
    require(git(root, "rev-parse", "refs/tags/" + tag + "^{commit}").decode().strip()
            == record["source"], "release tag source mismatch")
    return manifest


def select_baselines(releases):
    """Select by numeric tag, not list order or GitHub Latest."""
    require(isinstance(releases, list), "missing inventory")
    seen, ids, stable, rc = set(), set(), [], []
    for record in releases:
        core, seq = release_identity(record)
        require(record["tag"] not in seen and record["id"] not in ids,
                "duplicate release identity")
        seen.add(record["tag"])
        ids.add(record["id"])
        (rc if seq else stable).append((core, seq, record))
    require(bool(stable), "missing stable baseline; explicit bootstrap required")
    stable.sort(key=lambda x: x[:2])
    latest = stable[-1]
    open_rc = [r for r in rc if r[0] > latest[0]]
    open_rc.sort(key=lambda x: x[:2])
    return latest[2], open_rc[-1][2] if open_rc else None


def propose(releases, occupied_tags, version, channel, classification, comparison,
            rc_classification=None):
    """Pure proposal, not authority to create/merge a PR or publish.

    Input inventory must be complete and verified by the caller; occupied tags include
    drafts, tag-only refs, and unresolved reservations. Never skip a collision blindly.
    """
    require(channel in ("stable", "rc"), "invalid channel")
    require(isinstance(occupied_tags, list) and all(isinstance(x, str) for x in occupied_tags),
            "missing occupied tag inventory")
    stable, active = select_baselines(releases)
    stable_core, _ = release_identity(stable)
    require(comparison["baseline_source"] == stable["source"], "wrong stable comparison baseline")
    current, suffix = parse_tag("v" + version)
    require(not suffix, "VERSION must be numeric core")
    kind = classification["kind"]
    require(kind in ("none", "patch", "minor", "review"), "unknown classification")
    require(SHA.fullmatch(comparison.get("candidate_source", "")), "invalid candidate source")
    require(not comparison["differences"] or kind in ("minor", "review"),
            "catalog change contradicts classification")
    result = {"status": "review", "classification": kind, "stable_baseline": stable,
              "rc_baseline": active, "candidate_source": comparison["candidate_source"],
              "contract_changes": comparison["differences"],
              "baseline_fingerprint": comparison["baseline_fingerprint"],
              "candidate_fingerprint": comparison["candidate_fingerprint"],
              "reason": classification["reason"]}
    if kind == "review":
        return result
    if kind == "none":
        if active is not None or current != stable_core:
            result["reason"] = "Unresolved planned version or RC; reconcile before no-op"
            return result
        return {**result, "status": "no_release", "version_change": False}
    a, b, c = stable_core
    target = (a, b + 1, 0) if kind == "minor" else (a, b, c + 1)
    active_core, active_seq = release_identity(active) if active else (None, 0)
    if active_core and active_core > target:
        return {**result, "reason": "Active RC target exceeds planned target; reconcile"}
    permitted = {stable_core, target}
    if active_core:
        permitted.add(active_core)
    if current not in permitted:
        return {**result, "reason": "VERSION conflicts with baseline and planned target"}
    if active is not None and active_core == target:
        if comparison["candidate_source"] == active["source"]:
            rc_kind = "none"
        else:
            if not isinstance(rc_classification, dict) or rc_classification.get("baseline_source") != active["source"] or rc_classification.get("candidate_source") != comparison["candidate_source"]:
                return {**result, "reason": "Missing exact previous RC delta"}
            rc_kind = rc_classification.get("kind")
            require(rc_kind in ("none", "patch", "minor", "review"), "invalid RC classification")
        if rc_kind == "review":
            return {**result, "reason": "Previous RC delta needs review"}
        if rc_kind == "minor" and kind == "patch":
            return {**result, "reason": "RC contract delta conflicts with stable Patch classification"}
        if channel == "rc" and rc_kind == "none":
            return {**result, "status": "no_release", "reason": "No distributable change since RC",
                    "version_change": False}
    else:
        rc_kind = None
    tag = core_tag(target)
    if channel == "rc":
        tag += "-rc." + str(active_seq + 1 if active_core == target else 1)
    if tag in set(occupied_tags) | {r["tag"] for r in releases}:
        return {**result, "reason": "Tag or reservation exists; reconcile original intent", "tag": tag}
    return {**result, "status": "proposed", "tag": tag, "version": core_tag(target)[1:],
            "binary_version": tag[1:], "channel": channel,
            "version_change": current != target,
            "refresh": "recommended" if kind == "minor" or rc_kind == "minor" else "normally unnecessary",
            "compatibility": "MCP changes may break integrations" if kind == "minor" else
                             "Installation eligibility remains separately verified"}
