"""Exact release-candidate asset and original artifact identity; no publication.

The archive receipt is read from trusted GitHub Actions metadata. This module
does not obtain tokens, build source, modify refs or accept arbitrary evidence.
"""
from __future__ import annotations

import argparse
from datetime import datetime, timezone
import hashlib
import json
from pathlib import Path
import stat
import zipfile

import release_version_plan as policy
from release_repository import PRODUCTION, Repository
from v1_stable_gate import verify_candidate_assets, read_regular, obj
from v1_release_manifest import MACHINES, MAX_SCRIPT_ASSET_BYTES

MAX_BINARY = 100 * 1024 * 1024
MAX_METADATA = 256 * 1024
MAX_ARCHIVE = 210 * 1024 * 1024
REPO_ID = 1428014084


def positive(value):
    return type(value) is int and value > 0


def timestamp(value):
    policy.require(isinstance(value, str), "missing artifact expiration")
    d = datetime.fromisoformat(value.replace("Z", "+00:00"))
    policy.require(d.tzinfo is not None, "artifact timestamp needs offset")
    return d


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def file_hash(path, limit):
    info = path.lstat()
    policy.require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1
                   and 0 < info.st_size <= limit, "invalid candidate file")
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def candidate_files(tag):
    policy.parse_tag(tag)
    names = {f"boxweave-{tag}-linux-{a}": MAX_BINARY for a in MACHINES}
    names.update({"install.sh": MAX_SCRIPT_ASSET_BYTES, "uninstall.sh": MAX_SCRIPT_ASSET_BYTES,
                  "release.json": MAX_METADATA, "SHA256SUMS": MAX_METADATA})
    return names


def asset_identity(directory, tag, source, root):
    manifest_sha, sums_sha = verify_candidate_assets(directory, tag, source, root)
    files = {name: {"sha256": file_hash(directory/name, limit), "size": (directory/name).stat().st_size}
             for name, limit in sorted(candidate_files(tag).items())}
    return {"tag": tag, "source": source, "manifest_sha256": manifest_sha,
            "checksums_sha256": sums_sha, "files": files}


def archive_identity(meta, run, attempt, producer_job, source, now, *, dispatch_source=None,
                     max_archive=MAX_ARCHIVE, repository=PRODUCTION):
    policy.require(isinstance(repository, Repository), "invalid archive repository")
    event_source = dispatch_source or source
    policy.require(all(positive(x) for x in (run.get("id"), attempt, producer_job.get("id"), meta.get("id")))
                   and run.get("head_sha") == event_source and run.get("run_attempt") == attempt
                   and run.get("repository", {}).get("id") == repository.id
                   and run.get("head_repository", {}).get("id") == repository.id,
                   "invalid original run identity")
    policy.require(producer_job.get("run_id") == run["id"]
                   and producer_job.get("run_attempt") == attempt
                   and producer_job.get("head_sha") == event_source
                   and producer_job.get("status") == "completed"
                   and producer_job.get("conclusion") == "success",
                   "original producer job not verified")
    owner = meta.get("workflow_run")
    policy.require(isinstance(owner, dict) and owner.get("id") == run["id"]
                   and owner.get("head_sha") == event_source and owner.get("repository_id") == repository.id
                   and owner.get("head_repository_id") == repository.id, "artifact run/source mismatch")
    policy.require(meta.get("expired") is False and timestamp(meta.get("expires_at")) > now,
                   "original artifact expired")
    digest = meta.get("digest", "")
    policy.require(isinstance(digest, str) and digest.startswith("sha256:")
                   and policy.DIGEST.fullmatch(digest[7:]), "missing artifact archive digest")
    size = meta.get("size_in_bytes")
    policy.require(positive(size) and size <= max_archive, "artifact size invalid")
    created = timestamp(meta.get("created_at"))
    policy.require(timestamp(producer_job.get("started_at")) <= created
                   <= timestamp(producer_job.get("completed_at"))
                   and created <= now, "artifact not created by original job window")
    policy.require(positive(run.get("workflow_id")) and isinstance(meta.get("name"),str) and meta["name"],
                   "missing producer workflow or artifact name")
    return {"workflow_id":run["workflow_id"],"run_id":run["id"],"attempt":attempt,
            "job_id":producer_job["id"],"artifact_id":meta["id"],"name":meta["name"],
            "source":source,"archive_sha256":digest[7:],"archive_size":size,
            "created_at":meta["created_at"],"expires_at":meta["expires_at"]}


def artifact_identity(meta, run, attempt, producer_job, source, now):
    original = archive_identity(meta,run,attempt,producer_job,source,now)
    producers = {
        425578314: ("workflow_dispatch", "stable-candidate-package", "v1-stable-assets"),
        417231961: ("push", "v1-exact-source-two-arch-manifest", "v1-release-candidate-manifest"),
    }
    policy.require(run.get("workflow_id") in producers, "unrecognized candidate producer workflow")
    event, job_name, artifact_name = producers[run["workflow_id"]]
    policy.require(run.get("event") == event and producer_job.get("name") == job_name
                   and meta.get("name") == artifact_name, "wrong candidate producer")
    return original


def prepared_artifact_identity(meta,run,job,claim,now,arch=None,*,repository=PRODUCTION):
    from release_build_claim import validate,artifact_name
    validate(claim)
    policy.require(isinstance(repository, Repository), "invalid prepared repository")
    workflow = ".github/workflows/isolated-prepared-candidate.yml" if repository.isolated else ".github/workflows/v1-release-orchestration.yml"
    policy.require(run.get("id")==claim["run_id"]
                   and run.get("path","").split("@",1)[0]==workflow
                   and run.get("event")=="workflow_dispatch" and run.get("head_branch")=="v1",
                   "wrong prepared producer context")
    expected_job = "prepared-candidate-package" if arch is None else "prepared-candidate-build-"+arch
    required_step = "Package exact prepared candidate" if arch is None else "Build original prepared candidate"
    policy.require(job.get("name")==expected_job and meta.get("name")==artifact_name(claim,arch)
                   and sum(step.get("name")==required_step and step.get("status")=="completed"
                           and step.get("conclusion")=="success" for step in job.get("steps",[]))==1,
                   "missing exact prepared producer step")
    original=archive_identity(meta,run,claim["attempt"],job,claim["source"],now,
                              dispatch_source=claim["dispatch_source"],
                              max_archive=MAX_ARCHIVE if arch is None else MAX_BINARY+1024*1024,
                              repository=repository)
    receipt = {**original,"dispatch_source":claim["dispatch_source"]}
    if repository.isolated:
        receipt["repository_identity"] = repository.plan_identity()
    return receipt


def verify_archive(path, identity, assets):
    policy.require(path.lstat().st_size == identity["archive_size"]
                   and file_hash(path, MAX_ARCHIVE) == identity["archive_sha256"],
                   "original artifact archive mismatch")
    names = candidate_files(assets["tag"])
    with zipfile.ZipFile(path) as z:
        entries = z.infolist()
        policy.require(len(entries) == len(names) and {e.filename for e in entries} == set(names),
                       "archive asset inventory mismatch")
        for entry in entries:
            name = entry.filename
            mode = (entry.external_attr >> 16) & 0xffff
            policy.require(not entry.is_dir() and stat.S_IFMT(mode) in (0, stat.S_IFREG)
                           and 0 < entry.file_size <= names[name]
                           and entry.file_size == assets["files"][name]["size"], "invalid archive member")
            with z.open(entry) as f:
                actual = hashlib.file_digest(f, "sha256").hexdigest()
            policy.require(actual == assets["files"][name]["sha256"], "archive member digest mismatch")


def seal(directory, tag, source, root, archive, meta, run, attempt, job, intent_id, now=None):
    now = now or datetime.now(timezone.utc)
    policy.require(policy.DIGEST.fullmatch(intent_id), "invalid release intent")
    policy.require(policy.SHA.fullmatch(source), "invalid source")
    core, rc = policy.parse_tag(tag)
    policy.require(policy.git(root, "rev-parse", "HEAD").decode().strip() == source,
                   "candidate source checkout mismatch")
    if run.get("workflow_id") == 425578314:
        policy.require(not rc and run.get("head_branch") == "v1", "wrong stable producer context")
    elif run.get("workflow_id") == 417231961:
        policy.require(rc and run.get("head_branch") == "release/"+tag, "wrong RC producer context")
    assets = asset_identity(directory, tag, source, root)
    original = artifact_identity(meta, run, attempt, job, source, now)
    verify_archive(archive, original, assets)
    return {"format": 1, "intent_id": intent_id, "assets": assets, "original": original}


def reverify(sealed, directory, root, archive, meta, run, attempt, job, now=None):
    policy.require(sealed.get("format") == 1, "invalid candidate seal")
    a = sealed["assets"]
    current = seal(directory, a["tag"], a["source"], root, archive, meta, run, attempt,
                   job, sealed["intent_id"], now)
    policy.require(current == sealed, "candidate identity changed; new acceptance required")
    return current


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--directory", type=Path, required=True)
    p.add_argument("--root", type=Path, required=True)
    p.add_argument("--tag", required=True)
    p.add_argument("--source", required=True)
    p.add_argument("--archive", type=Path, required=True)
    p.add_argument("--metadata", type=Path, required=True, help="trusted original artifact, run and job API records")
    p.add_argument("--intent", required=True)
    p.add_argument("--original-seal", type=Path)
    args = p.parse_args()
    try:
        md = obj(read_regular(args.metadata, MAX_METADATA))
        result = seal(args.directory, args.tag, args.source, args.root, args.archive, md["artifact"],
                      md["run"], md["attempt"], md["job"], args.intent)
        if args.original_seal:
            policy.require(result == obj(read_regular(args.original_seal, MAX_METADATA)),
                           "candidate identity changed; new acceptance required")
        print(json.dumps(result, sort_keys=True))
    except (ValueError, OSError, KeyError, TypeError, zipfile.BadZipFile) as exc:
        raise SystemExit(str(exc))


if __name__ == "__main__":
    main()
