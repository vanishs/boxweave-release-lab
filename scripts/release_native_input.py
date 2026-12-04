#!/usr/bin/env python3
"""Copy the exact accepted release input to a native fixture, never build it."""
from __future__ import annotations

import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess

import release_candidate as candidate
import release_version_plan as policy
from v1_stable_gate import obj, read_regular


def prepared_tag(root,env):
    from release_build_claim import validate
    from release_plan import load_json
    claim=validate(load_json(env.get("BW_BUILD_CLAIM","")))
    if env.get("GITHUB_REPOSITORY")=="vanishs/boxweave-release-lab":
        # Lab-only read-only context adapter. Production checks below unchanged.
        from release_isolated_native import context, CLAIM, SOURCE, SEAL
        context(env,{"prepared-n2","prepared-s25"})
        policy.require(env.get("RUNNER_ENVIRONMENT")=="github-hosted"
                       and claim==CLAIM and env.get("BW_CANDIDATE_SEAL_SHA256")==SEAL
                       and policy.git(root,"rev-parse","HEAD").decode().strip()==SOURCE,
                       "wrong original isolated native input")
        return claim["tag"]
    policy.require(env.get("GITHUB_ACTIONS")=="true"
                   and env.get("RUNNER_ENVIRONMENT")=="github-hosted"
                   and env.get("GITHUB_REPOSITORY")=="vanishs/boxweave"
                   and env.get("GITHUB_EVENT_NAME")=="workflow_dispatch"
                   and env.get("GITHUB_REF")=="refs/heads/v1"
                   and env.get("GITHUB_REF_PROTECTED")=="true"
                   and env.get("GITHUB_WORKFLOW_REF")=="vanishs/boxweave/.github/workflows/v1-release-orchestration.yml@refs/heads/v1"
                   and env.get("GITHUB_JOB") in ("prepared-n2","prepared-s25")
                   and policy.git(root,"rev-parse","HEAD").decode().strip()==claim["source"],
                   "not an authorized prepared native job")
    return claim["tag"]


def stage(directory, seal_path, root, tag, source, destination):
    seal = obj(read_regular(seal_path, candidate.MAX_METADATA))
    policy.require(seal.get("format") == 1 and policy.DIGEST.fullmatch(seal.get("intent_id", "")),
                   "invalid candidate seal")
    policy.require(policy.git(root,"rev-parse","HEAD").decode().strip() == source, "native checkout mismatch")
    assets = candidate.asset_identity(directory, tag, source, root)
    policy.require(assets == seal.get("assets"), "native input differs from sealed candidate")
    original = seal.get("original", {})
    policy.require(original.get("source") == source and candidate.positive(original.get("artifact_id"))
                   and policy.DIGEST.fullmatch(original.get("archive_sha256", "")), "invalid original artifact identity")
    if os.environ.get("BW_BUILD_CLAIM") or os.environ.get("BW_CANDIDATE_SEAL_SHA256"):
        policy.require("build_claim" in seal,"prepared native input lacks original claim")
    if "build_claim" in seal:
        from release_build_claim import validate
        from release_plan import load_json
        from release_seal_journal import verify
        verify(seal,os.environ.get("BW_CANDIDATE_SEAL_SHA256"))
        claim=validate(seal["build_claim"])
        policy.require(claim==validate(load_json(os.environ.get("BW_BUILD_CLAIM","")))
                       and claim["source"]==source and claim["tag"]==tag
                       and seal["intent_id"]==claim["intent_id"],"prepared input claim mismatch")
    name = "boxweave-"+tag+"-linux-amd64"
    source_file = directory/name
    with source_file.open("rb") as src, destination.open("xb") as dst:
        shutil.copyfileobj(src,dst,1024*1024)
    destination.chmod(0o700)
    digest = candidate.file_hash(destination,candidate.MAX_BINARY)
    policy.require(digest == assets["files"][name]["sha256"], "staged native digest mismatch")
    info = json.loads(subprocess.check_output([str(destination.resolve()),"build-info"],timeout=30))
    policy.require(info.get("version") == tag[1:] and info.get("commit") == source,
                   "staged native build-info mismatch")
    return digest


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--prepared-tag",action="store_true")
    p.add_argument("--directory",type=Path)
    p.add_argument("--seal",type=Path)
    p.add_argument("--root",type=Path,default=Path("."))
    p.add_argument("--tag")
    p.add_argument("--source")
    p.add_argument("--destination",type=Path)
    a=p.parse_args()
    try:
        if a.prepared_tag:
            print(prepared_tag(a.root,os.environ))
        else:
            policy.require(all((a.directory,a.seal,a.tag,a.source,a.destination)),"missing exact native input")
            print(stage(a.directory,a.seal,a.root,a.tag,a.source,a.destination))
    except (ValueError,OSError,KeyError,TypeError,subprocess.SubprocessError) as exc:
        raise SystemExit(str(exc))


if __name__=="__main__":
    main()
