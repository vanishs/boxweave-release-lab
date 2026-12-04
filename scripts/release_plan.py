#!/usr/bin/env python3
"""Read-only release planning against exact source and live GitHub inventory.

Public audit mode cannot see drafts, and never returns an actionable proposal.
The authenticated path requires the trusted workflow to provide its own scoped
token; this script does not obtain credentials, reserve tags or mutate GitHub.
"""
from __future__ import annotations

import argparse
import json
import os
from pathlib import Path
import subprocess
import tempfile
import urllib.request

import release_version_plan as policy

REPO = "vanishs/boxweave"
REMOTE = "https://github.com/" + REPO + ".git"
API = "https://api.github.com/repos/" + REPO + "/"
FIXTURE = Path(__file__).resolve().parent / "release_fixtures/catalog_capture_test.go.txt"
MAX_RESPONSE = 16 * 1024 * 1024


def load_json(raw):
    def pairs(items):
        out = {}
        for key, value in items:
            policy.require(key not in out, "duplicate JSON key")
            out[key] = value
        return out
    def invalid(value):
        raise ValueError("invalid JSON constant")
    return json.loads(raw, object_pairs_hook=pairs, parse_constant=invalid)


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


class Github:
    def __init__(self, token=None, *, installation_proof=None):
        self.token = token
        self.installation_proof = installation_proof
        self.opener = urllib.request.build_opener(NoRedirect)

    def request(self, path):
        # Only fixed repository GET paths assembled below. No arbitrary URL.
        policy.require(not path.startswith("/") and "://" not in path, "invalid API path")
        headers = {"Accept": "application/vnd.github+json", "X-GitHub-Api-Version": "2022-11-28",
                   "User-Agent": "boxweave-release-planner"}
        if self.token:
            headers["Authorization"] = "Bearer " + self.token
        req = urllib.request.Request(API + path if path else API.rstrip("/"), headers=headers, method="GET")
        with self.opener.open(req, timeout=30) as response:
            raw = response.read(MAX_RESPONSE + 1)
            policy.require(len(raw) <= MAX_RESPONSE, "oversized API response")
        return load_json(raw)

    def require_draft_access(self):
        if self.installation_proof is not None:
            from release_intent_http import Transport
            from release_repository import PRODUCTION
            proof=self.installation_proof
            policy.require(isinstance(proof,Transport) and proof.repository==PRODUCTION
                           and proof._token==self.token,"draft inventory credential mismatch")
            proof.require_installation_proof()
            return
        repo = self.request("")
        policy.require(isinstance(repo, dict) and repo.get("full_name") == REPO
                       and repo.get("permissions", {}).get("push") is True,
                       "cannot establish draft-list visibility; use public audit or authorized workflow")

    def require_protected_head(self, candidate):
        branch = self.request("branches/v1")
        policy.require(isinstance(branch, dict) and branch.get("name") == "v1"
                       and branch.get("protected") is True
                       and branch.get("commit", {}).get("sha") == candidate,
                       "candidate is not current protected v1 head")

    def pages(self, path):
        result = []
        for page in range(1, 101):
            part = self.request(f"{path}?per_page=100&page={page}")
            policy.require(type(part) is list and len(part) <= 100, "invalid inventory page")
            result.extend(part)
            if len(part) < 100:
                return result
        raise ValueError("inventory pagination incomplete")

    def manifest(self, tag):
        policy.parse_tag(tag)
        # Public release manifest only: never send API token to asset redirects.
        url = f"https://github.com/{REPO}/releases/download/{tag}/release.json"
        with urllib.request.urlopen(url, timeout=30) as response:
            raw = response.read(256 * 1024 + 1)
        policy.require(len(raw) <= 256 * 1024, "oversized manifest")
        return raw


def remote_refs():
    raw = subprocess.check_output(["git", "-c", "credential.helper=", "ls-remote",
                                   "--refs", REMOTE, "refs/tags/v1.*",
                                   "refs/heads/release/v1.*"], timeout=60, text=True)
    refs = {}
    for line in raw.splitlines():
        sha, ref = line.split("\t")
        policy.require(policy.SHA.fullmatch(sha) and ref not in refs, "invalid remote refs")
        refs[ref] = sha
    return refs


def inventory(api, refs, reservations):
    """Release and exact remote tag/legacy branch occupancy; no implicit skipping."""
    policy.require(isinstance(reservations, list) and all(policy.TAG.fullmatch(t) for t in reservations),
                   "invalid durable reservation list")
    releases, occupied, seen_tags, seen_ids = [], set(reservations), set(), set()
    for ref, sha in refs.items():
        if ref.startswith("refs/tags/v1."):
            tag = ref.removeprefix("refs/tags/")
        elif ref.startswith("refs/heads/release/v1."):
            tag = ref.removeprefix("refs/heads/release/")
        else:
            raise ValueError("unexpected ref namespace")
        policy.parse_tag(tag)
        occupied.add(tag)
    for r in api.pages("releases"):
        tag = r.get("tag_name")
        if not isinstance(tag, str) or not tag.startswith("v1."):
            continue
        core, seq = policy.parse_tag(tag)
        identity = r.get("id")
        policy.require(type(identity) is int and identity > 0 and identity not in seen_ids
                       and tag not in seen_tags and type(r.get("draft")) is bool, "duplicate or invalid release")
        seen_ids.add(identity)
        seen_tags.add(tag)
        occupied.add(tag)
        if r["draft"]:
            continue
        source = refs.get("refs/tags/" + tag)
        assets = [a for a in r.get("assets", []) if a.get("name") == "release.json"]
        policy.require(len(assets) == 1 and assets[0].get("state") == "uploaded", "missing published manifest")
        digest = assets[0].get("digest", "")
        policy.require(isinstance(digest, str) and digest.startswith("sha256:"), "missing manifest digest")
        record = {"tag": tag, "id": identity, "draft": False, "prerelease": r.get("prerelease"),
                  "source": source or "", "manifest_sha256": digest[7:]}
        policy.release_identity(record)
        releases.append(record)
    return sorted(releases, key=lambda r: policy.parse_tag(r["tag"])), sorted(occupied)


def run_git(root, *args):
    return policy.git(root, *args).decode().strip()


def capture(root, source):
    """Compile the same maintained raw-wire probe against the requested exact tree.

    A detached Git worktree avoids dirty checkout/build inputs. The only added file is a
    test-only probe using the existing authenticated loopback fixture.
    """
    policy.require(policy.SHA.fullmatch(source), "invalid capture source")
    policy.require(run_git(root, "rev-parse", source + "^{commit}") == source, "unknown capture source")
    with tempfile.TemporaryDirectory(prefix="boxweave-catalog-") as tmp:
        d = Path(tmp)
        # git worktree gives exact tracked contents; clean up on all exits.
        tree = d / "source"
        subprocess.run(["git", "-C", str(root), "worktree", "add", "--detach", "--quiet", str(tree), source],
                       check=True, timeout=90)
        try:
            target = tree / "internal/control/release_catalog_capture_test.go"
            policy.require(not target.exists(), "capture fixture path collision")
            target.write_bytes(FIXTURE.read_bytes())
            output = d / "catalog.json"
            # Run the source fixture without workflow credentials or arbitrary
            # GOFLAGS/GOENV hooks. P2 must isolate this job from write authority.
            keep = ("PATH", "HOME", "TMPDIR", "LANG", "LC_ALL", "GOPATH", "GOCACHE",
                    "GOMODCACHE", "SSL_CERT_FILE", "SSL_CERT_DIR", "SYSTEMROOT")
            env = {k: os.environ[k] for k in keep if k in os.environ}
            env.update(BOXWEAVE_RELEASE_CAPTURE=str(output), GOWORK="off", GOENV="off",
                       GOTOOLCHAIN="auto", CGO_ENABLED="1")
            result = subprocess.run(["go", "test", "./internal/control", "-count=1",
                                     "-run", "^TestReleaseCatalogCapture$"], cwd=tree, env=env,
                                    stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=600)
            policy.require(result.returncode == 0 and output.is_file(), "authenticated source capture failed")
            raw = output.read_bytes()
            policy.require(len(raw) <= MAX_RESPONSE, "oversized capture")
            snap = load_json(raw)
            snap.update(source=source, complete=True, credential_scope="owned-actor")
            policy.canonical_catalog(snap)
            return snap
        finally:
            subprocess.run(["git", "-C", str(root), "worktree", "remove", "--force", str(tree)],
                           check=True, timeout=90)


def verify_baseline(root, api, record):
    tag, source = record["tag"], record["source"]
    # Fetch into a private temporary ref, then verify exact object and tag identity.
    # Existing local tag must match; do not force-update anything.
    subprocess.run(["git", "-C", str(root), "-c", "credential.helper=", "fetch", "--quiet",
                    "--depth", "1", "--no-tags", REMOTE, f"refs/tags/{tag}:refs/tags/{tag}"], check=True, timeout=120)
    raw = api.manifest(tag)
    policy.verify_release_manifest(root, record, raw)
    policy.require(run_git(root, "rev-parse", f"refs/tags/{tag}") == source,
                   "unsupported annotated or moved release tag")


def plan(root, candidate, api, reservations, channel="stable", reviews=None, public_audit=False,
         capture_source=None, capture_record=None):
    reviews = reviews or {}
    if not public_audit:
        api.require_draft_access()
        api.require_protected_head(candidate)
    refs = remote_refs()
    releases, occupied = inventory(api, refs, reservations)
    stable, active = policy.select_baselines(releases)
    verify_baseline(root, api, stable)
    if active:
        verify_baseline(root, api, active)
    policy.require(run_git(root, "rev-parse", candidate + "^{commit}") == candidate, "unknown candidate")
    capture_source = capture if capture_source is None else capture_source

    def checked_capture(source):
        snap = capture_source(root, source)
        policy.require(snap.get("source") == source, "capture source mismatch")
        policy.canonical_catalog(snap)
        if capture_record is not None:
            capture_record[source] = snap
        return snap

    after = checked_capture(candidate)
    def delta(record):
        before = after if record["source"] == candidate else checked_capture(record["source"])
        comparison = policy.compare_catalogs(before, after)
        paths = policy.changed_paths(root, record["source"], candidate)
        # The selector is metadata only when it canonically selects the
        # independently verified stable release (never an arbitrary tag).
        effective_paths = paths
        if "V1_PUBLISHED_RELEASE" in paths:
            pointer = policy.git(root,"show",candidate+":V1_PUBLISHED_RELEASE")
            if pointer == (stable["tag"]+"\n").encode():
                effective_paths = [p for p in paths if p != "V1_PUBLISHED_RELEASE"]
        review = reviews.get(record["source"])
        # Explicit reviews remain bound to the entire original path delta.
        classification = policy.classify(comparison, paths if review is not None else effective_paths, review)
        return comparison, paths, classification
    comparison, paths, classification = delta(stable)
    rc = None
    if active and active["source"] != candidate:
        rc_comparison, rc_paths, rc_class = delta(active)
        rc = {**rc_comparison, **rc_class, "paths_sha256": policy.fingerprint(rc_paths)}
    version = run_git(root, "show", candidate + ":VERSION")
    result = policy.propose(releases, occupied, version, channel, classification, comparison, rc)
    # Re-read occupancy after slow captures. Mutation-side revalidation is still required.
    current_refs = remote_refs()
    policy.require(current_refs == refs and inventory(api, current_refs, reservations) == (releases, occupied),
                   "release inventory changed during planning")
    if not public_audit:
        api.require_protected_head(candidate)
    result.update(paths=paths, paths_sha256=policy.fingerprint(paths),
                  classification_evidence=classification.get("evidence", []),
                  published_count=len(releases), occupied_count=len(occupied),
                  previous_rc_delta=rc, inventory_scope="public_only" if public_audit else "authenticated")
    if result["status"] == "proposed" and result["version_change"]:
        result["version_pr"] = {"base": "v1", "expected_base_sha": candidate,
                                "files": {"VERSION": result["version"] + "\n"}}
    if public_audit:
        result["advisory_status"] = result["status"]
        result["status"] = "audit_only"
        result.pop("version_pr", None)
    return result


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--root", type=Path, default=Path(__file__).resolve().parent.parent)
    p.add_argument("--source", required=True)
    p.add_argument("--channel", choices=["stable", "rc"], default="stable")
    p.add_argument("--reviews", type=Path, help="source-keyed reviewed behavior evidence JSON")
    p.add_argument("--reservations", type=Path, help="trusted current durable reservation tag list")
    p.add_argument("--public-audit", action="store_true", help="advisory only, never actionable")
    a = p.parse_args()
    try:
        token = None if a.public_audit else os.environ.get("GH_TOKEN")
        policy.require(a.public_audit or (token and a.reservations), "authenticated inventory and reservation input required")
        policy.require(policy.SHA.fullmatch(a.source), "invalid candidate source")
        reviews = load_json(a.reviews.read_bytes()) if a.reviews else {}
        reservations = load_json(a.reservations.read_bytes()) if a.reservations else []
        result = plan(a.root.resolve(), a.source, Github(token), reservations, a.channel, reviews, a.public_audit)
        print(json.dumps(result, sort_keys=True))
        return 2 if result["status"] == "review" else 0
    except (ValueError, OSError, TypeError, KeyError, AttributeError, subprocess.SubprocessError) as e:
        # Do not print arbitrary API response bodies, commands or token-bearing headers.
        print(json.dumps({"status": "blocked", "reason": str(e)[:300] if isinstance(e, ValueError) else type(e).__name__}))
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
