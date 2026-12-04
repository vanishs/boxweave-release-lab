#!/usr/bin/env python3
"""Read-only acquisition of an original Actions candidate by artifact ID.

No dispatch, rebuild, tag creation or publication. Never pass a GitHub token
to the signed archive URL. A missing or expired original is a blocked gate.
"""
from __future__ import annotations

import argparse
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import re
import stat
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
import zipfile

import release_candidate as candidate
import release_version_plan as policy
from release_plan import NoRedirect, load_json
from release_repository import PRODUCTION, Repository


def positive_id(value):
    policy.require(type(value) is int and value > 0, "invalid Actions ID")
    return str(value)


class Actions:
    def __init__(self, token, *, repository=PRODUCTION):
        policy.require(isinstance(repository, Repository), "invalid Actions repository")
        self.repository = repository
        policy.require(isinstance(token, str) and token and not any(c.isspace() for c in token),
                       "missing Actions read credential")
        self._token = token
        self._opener = urllib.request.build_opener(NoRedirect)

    def request(self, path):
        policy.require(re.fullmatch(
            r"actions/(?:runs/[1-9][0-9]*(?:/attempts/[1-9][0-9]*(?:/jobs(?:\?per_page=100)?)?|/artifacts(?:\?per_page=100)?)?"
            r"|workflows/[1-9][0-9]*/runs\?event=push&head_sha=[a-f0-9]{40}&per_page=100"
            r"|artifacts/[1-9][0-9]*(?:/zip)?)|commits/[a-f0-9]{40}/check-runs\?filter=all&per_page=100", path), "unsupported Actions read endpoint")
        return urllib.request.Request(self.repository.api + path, headers={
            "Authorization": "Bearer " + self._token,
            "Accept": "application/vnd.github+json",
            "X-GitHub-Api-Version": "2022-11-28",
            "User-Agent": "boxweave-release-candidate",
        })

    def get(self, path):
        try:
            with self._opener.open(self.request(path), timeout=45) as response:
                raw = response.read(16 * 1024 * 1024 + 1)
            policy.require(len(raw) <= 16 * 1024 * 1024, "oversized Actions response")
            return load_json(raw)
        except (urllib.error.URLError, OSError):
            raise RuntimeError("Actions metadata read failed") from None

    def archive(self, artifact_id, target):
        req = self.request("actions/artifacts/" + positive_id(artifact_id) + "/zip")
        try:
            try:
                response = self._opener.open(req, timeout=120)
            except urllib.error.HTTPError as error:
                if error.code not in (302, 303, 307, 308):
                    raise
                location = error.headers.get("Location", "")
                error.close()
                parsed = urllib.parse.urlsplit(location)
                policy.require(parsed.scheme == "https" and parsed.hostname
                               and not parsed.username and not parsed.password,
                               "invalid artifact download redirect")
                # No auth, cookie or GitHub-specific headers on the redirected URL.
                response = self._opener.open(urllib.request.Request(location), timeout=120)
            with response, target.open("xb") as out:
                remaining = candidate.MAX_ARCHIVE
                while True:
                    block = response.read(min(1024 * 1024, remaining + 1))
                    if not block:
                        break
                    remaining -= len(block)
                    policy.require(remaining >= 0, "artifact exceeds size limit")
                    out.write(block)
        except (urllib.error.URLError, OSError):
            raise RuntimeError("original artifact download failed") from None


def rows(payload, key):
    values = payload.get(key)
    policy.require(isinstance(values, list) and type(payload.get("total_count")) is int
                   and payload["total_count"] == len(values), "incomplete Actions inventory")
    return values


def rc_run(api, source, tag):
    runs = rows(api.get("actions/workflows/417231961/runs?event=push&head_sha="
                        + source + "&per_page=100"), "workflow_runs")
    matches = [run for run in runs if run.get("head_sha") == source
               and run.get("head_branch") == "release/" + tag
               and run.get("event") == "push" and run.get("workflow_id") == 417231961
               and run.get("repository", {}).get("id") == candidate.REPO_ID
               and run.get("head_repository", {}).get("id") == candidate.REPO_ID]
    policy.require(len(matches) <= 1, "ambiguous original RC candidate runs")
    return matches[0] if matches else None


def original_rc(api, source, tag, run_id=None, seconds=1500):
    policy.require(policy.SHA.fullmatch(source) and policy.parse_tag(tag)[1], "invalid RC identity")
    deadline = time.monotonic() + seconds
    while True:
        run = rc_run(api, source, tag)
        if run:
            policy.require(run_id is None or run["id"] == run_id, "wrong original candidate run")
            # No implicit selection of newly built bytes after re-run. A failed
            # original build requires reviewed recovery, not another candidate.
            policy.require(run.get("run_attempt") == 1, "original candidate attempt changed; reconcile")
            prefix = "actions/runs/" + positive_id(run["id"])
            jobs = rows(api.get(prefix + "/attempts/1/jobs?per_page=100"), "jobs")
            selected = [j for j in jobs if j.get("name") == "v1-exact-source-two-arch-manifest"]
            policy.require(len(selected) <= 1, "ambiguous candidate producer job")
            if selected and selected[0].get("status") == "completed":
                job = selected[0]
                policy.require(job.get("conclusion") == "success", "original candidate producer failed")
                arts = rows(api.get(prefix + "/artifacts?per_page=100"), "artifacts")
                matches = [a for a in arts if a.get("name") == "v1-release-candidate-manifest"]
                policy.require(len(matches) <= 1, "ambiguous original candidate artifact")
                if matches:
                    meta = api.get("actions/artifacts/" + positive_id(matches[0]["id"]))
                    policy.require(all(meta.get(k)==matches[0].get(k) for k in
                                       ("id","name","digest","size_in_bytes","created_at","expires_at","expired","workflow_run")),
                                   "artifact metadata drift")
                    candidate.artifact_identity(meta, run, 1, job, source, datetime.now(timezone.utc))
                    return meta, run, job
            policy.require(run.get("status") != "completed", "completed run lacks original candidate")
        policy.require(time.monotonic() < deadline, "original candidate not available in observation budget")
        time.sleep(min(15, max(0, deadline-time.monotonic())))


def extract_verified(archive, identity, directory, tag, *, names=None):
    policy.require(archive.lstat().st_size == identity["archive_size"]
                   and candidate.file_hash(archive, candidate.MAX_ARCHIVE) == identity["archive_sha256"],
                   "original archive digest/size mismatch")
    names = candidate.candidate_files(tag) if names is None else names
    directory.mkdir(mode=0o700)
    with zipfile.ZipFile(archive) as z:
        entries = z.infolist()
        policy.require(len(entries) == len(names) and {e.filename for e in entries} == set(names),
                       "unexpected archive inventory")
        for e in entries:
            mode = (e.external_attr >> 16) & 0xffff
            policy.require(not e.is_dir() and stat.S_IFMT(mode) in (0, stat.S_IFREG)
                           and 0 < e.file_size <= names[e.filename], "invalid archive member")
            with z.open(e) as src, (directory/e.filename).open("xb") as dst:
                remaining = e.file_size
                while remaining:
                    block = src.read(min(remaining, 1024*1024))
                    policy.require(bool(block), "truncated archive member")
                    remaining -= len(block)
                    dst.write(block)
                policy.require(not src.read(1), "oversized archive member")


def acquire_rc(api, source, tag, root, output, run_id=None, seconds=1500):
    meta, run, job = original_rc(api, source, tag, run_id, seconds)
    original = candidate.artifact_identity(meta, run, 1, job, source, datetime.now(timezone.utc))
    # Legacy RC branch is an explicit one-shot intent, not the P2 journal.
    intent = policy.fingerprint({"legacy_rc_ref": "refs/heads/release/"+tag, "source": source})
    with tempfile.TemporaryDirectory(prefix="boxweave-rc-artifact-") as temp:
        archive = Path(temp)/"original.zip"
        api.archive(original["artifact_id"], archive)
        extract_verified(archive, original, output, tag)
        seal = candidate.seal(output, tag, source, root, archive, meta, run, 1, job, intent)
    return seal


def prepared_metadata(api,claim,arch=None,*,repository=PRODUCTION):
    policy.require(isinstance(repository, Repository), "invalid prepared repository")
    if repository.isolated or isinstance(getattr(api, "repository", None), Repository):
        policy.require(api.repository == repository, "Actions repository mismatch")
    from release_build_claim import validate,artifact_name
    validate(claim)
    base = "actions/runs/"+positive_id(claim["run_id"])
    prefix = base+"/attempts/"+positive_id(claim["attempt"])
    run = api.get(prefix)
    jobs = rows(api.get(prefix+"/jobs?per_page=100"),"jobs")
    name = "prepared-candidate-package" if arch is None else "prepared-candidate-build-"+arch
    selected=[j for j in jobs if j.get("name")==name]
    policy.require(len(selected)==1,"missing or ambiguous original prepared producer")
    artifacts=rows(api.get(base+"/artifacts?per_page=100"),"artifacts")
    matches=[a for a in artifacts if a.get("name")==artifact_name(claim,arch)]
    policy.require(len(matches)==1,"missing or ambiguous reserved artifact; reconcile original build")
    meta=api.get("actions/artifacts/"+positive_id(matches[0]["id"]))
    policy.require(all(meta.get(k)==matches[0].get(k) for k in
                       ("id","name","digest","size_in_bytes","created_at","expires_at","expired","workflow_run")),
                   "artifact metadata drift")
    original=candidate.prepared_artifact_identity(meta,run,selected[0],claim,datetime.now(timezone.utc),arch,repository=repository)
    return original


def acquire_arch(api,claim,arch,output,*,repository=PRODUCTION):
    original=prepared_metadata(api,claim,arch,repository=repository)
    name=f"boxweave-{claim['tag']}-linux-{arch}"
    with tempfile.TemporaryDirectory(prefix="boxweave-original-arch-") as tmp:
        archive=Path(tmp)/"original.zip"
        api.archive(original["artifact_id"],archive)
        extract_verified(archive,original,output,claim["tag"],names={name:candidate.MAX_BINARY})
    from v1_release_manifest import validate_elf
    data=(output/name).read_bytes()
    validate_elf(data,arch)
    return {**original,"binary":{"sha256":candidate.sha(data),"size":len(data)}}


def acquire_prepared(api,claim,root,output,*,bound_digest=None,repository=PRODUCTION):
    from release_build_claim import validate
    validate(claim)
    tag,source=claim["tag"],claim["source"]
    policy.require(bound_digest is None or (isinstance(bound_digest,str) and policy.DIGEST.fullmatch(bound_digest)),
                   "invalid bound candidate seal digest")
    policy.require(policy.git(root,"rev-parse","HEAD").decode().strip()==source,"prepared checkout mismatch")
    original=prepared_metadata(api,claim,repository=repository)
    with tempfile.TemporaryDirectory(prefix="boxweave-prepared-artifact-") as tmp:
        d=Path(tmp)
        archive=d/"original.zip"
        api.archive(original["artifact_id"],archive)
        extract_verified(archive,original,output,tag)
        assets=candidate.asset_identity(output,tag,source,root)
        candidate.verify_archive(archive,original,assets)
        origins={}
        for arch in ("amd64","arm64"):
            if bound_digest is None:
                proof=acquire_arch(api,claim,arch,d/arch,repository=repository)
            else:
                # Only after a durable full seal: re-read original producer
                # metadata and reconstruct the exact same digest from verified
                # package bytes. No separate architecture ZIP download per lane.
                proof={**prepared_metadata(api,claim,arch,repository=repository),
                       "binary":assets["files"][f"boxweave-{tag}-linux-{arch}"]}
            policy.require(proof["binary"]==assets["files"][f"boxweave-{tag}-linux-{arch}"],
                           "packaged binary differs from original architecture producer")
            origins[arch]=proof
    policy.require(len({original["artifact_id"],*(o["artifact_id"] for o in origins.values())})==3
                   and len({original["job_id"],*(o["job_id"] for o in origins.values())})==3,
                   "reused architecture producer identity")
    seal={"format":1,"intent_id":claim["intent_id"],"assets":assets,"original":original,
          "build_claim":claim,"architecture_origins":origins}
    if bound_digest is not None:
        from release_seal_journal import verify
        verify(seal,bound_digest)
    return seal


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--source")
    p.add_argument("--tag")
    p.add_argument("--root", type=Path, default=Path("."))
    p.add_argument("--directory", type=Path, required=True)
    p.add_argument("--seal", type=Path, required=True)
    p.add_argument("--prepared",action="store_true",help="use reserved BW_BUILD_CLAIM JSON")
    p.add_argument("--arch",choices=("amd64","arm64"),help="only acquire original architecture input")
    p.add_argument("--run-id", type=int)
    p.add_argument("--wait-seconds", type=int, default=1500)
    a = p.parse_args()
    try:
        policy.require(0 <= a.wait_seconds <= 1800, "invalid wait budget")
        api=Actions(os.environ.get("GH_TOKEN"))
        if a.prepared:
            from release_build_claim import validate
            claim=validate(load_json(os.environ.get("BW_BUILD_CLAIM","")))
            policy.require(a.source in (None,claim["source"]) and a.tag in (None,claim["tag"]),
                           "claim/source/tag mismatch")
            if a.arch:
                seal=acquire_arch(api,claim,a.arch,a.directory)
            else:
                native_job=os.environ.get("GITHUB_JOB") in ("prepared-n2","prepared-s25")
                digest=os.environ.get("BW_CANDIDATE_SEAL_SHA256")
                if native_job:
                    policy.require(digest,"native job requires durable candidate seal")
                seal=acquire_prepared(api,claim,a.root,a.directory,
                                      bound_digest=digest if native_job else None)
                if digest:
                    from release_seal_journal import verify
                    verify(seal,digest)
        else:
            policy.require(a.source and a.tag and not a.arch,"explicit legacy RC source and tag required")
            seal=acquire_rc(api,a.source,a.tag,a.root,a.directory,a.run_id,a.wait_seconds)
        with a.seal.open("x", encoding="utf-8") as f:
            json.dump(seal, f, sort_keys=True)
        print("ORIGINAL_ARTIFACT_ACQUIRED",seal["artifact_id"] if a.arch else seal["original"]["artifact_id"])
    except (ValueError, OSError, RuntimeError, KeyError, TypeError, zipfile.BadZipFile) as exc:
        raise SystemExit(str(exc))


if __name__ == "__main__":
    main()
