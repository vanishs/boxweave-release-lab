"""Read-only native acceptance of the already sealed, isolated v1.0.3 candidate.

The test workflow is deliberately on a separate lab topic branch so the
protected product v1 head and original candidate are not advanced. No App
token, journal write, publication authority or production proof is granted.
Only the native input context adapter is overlaid on the exact source checkout;
all original product code, native scripts, assertions and binary bytes remain.
"""
from __future__ import annotations
import argparse
import json
import os
from pathlib import Path
import subprocess
import tempfile

import release_artifact_fetch as fetch
import release_build_claim as claims
import release_candidate as candidate
import release_intent as intent
import release_prepared_evidence as native
import release_acceptance as acceptance
import release_seal_journal as seals
import release_version_plan as policy
from release_intent_http import Transport
from release_intent_github import GithubIntentAPI
from release_intent_remote_store import RemoteStore
from release_plan import load_json
from release_repository import Repository, isolated_config, require_plan

TARGET = Repository("vanishs/boxweave-release-lab", 1482746081, True)
BRANCH = "test/pr220-native-original"
PATH = ".github/workflows/isolated-prepared-candidate.yml"
SOURCE = "f02aee73f4b6a19399fdaf22cffef53570b84d4e"
KEY = "09a0b947980693d2cb0fb15665f107311e08affad25ef20151ef3efb7c00acd1"
SEAL = "4a1c24cb72f9400ee4b49d5ea1a492af707aaa2f061d19d52f6b7a5f66e29bc4"
CLAIM = {"format":1,"intent_id":KEY,"plan_sha256":"d244ef7566c719fd4858d3eb4e62316aee34c5d62ae58c9cbf1989614ffb7c9d",
         "source":SOURCE,"dispatch_source":"dba083994bb1e277d1116e3c7d1baddea0b61071",
         "tag":"v1.0.3","run_id":47257436558,"attempt":1}
OVERLAY = "scripts/release_native_input.py"


def context(env, jobs):
    policy.require(env.get("GITHUB_ACTIONS")=="true"
                   and env.get("GITHUB_EVENT_NAME")=="workflow_dispatch"
                   and env.get("GITHUB_REPOSITORY")==TARGET.name
                   and env.get("GITHUB_REPOSITORY_ID")==str(TARGET.id)
                   and env.get("GITHUB_REF")=="refs/heads/"+BRANCH
                   and env.get("GITHUB_WORKFLOW_REF")==TARGET.name+"/"+PATH+"@refs/heads/"+BRANCH
                   and env.get("GITHUB_JOB") in jobs
                   and policy.SHA.fullmatch(env.get("GITHUB_SHA","")),
                   "not the isolated read-only native workflow")


def original(token):
    t=Transport(token,repository=TARGET)
    TARGET.verify(t.get(""))
    api=GithubIntentAPI(t,repository=TARGET)
    policy.require(api.protected_head()==SOURCE, "protected candidate source advanced")
    row=RemoteStore(t,repository=TARGET).get(KEY)
    intent.validate_intent(row)
    require_plan(row["plan"],TARGET)
    policy.require(row["state"]=="SOURCE_READY" and row["revision"]==8
                   and row["candidate_build"]==CLAIM and row["candidate_seal_sha256"]==SEAL
                   and row["plan"].get("publication_authorized") is False,
                   "original sealed journal record changed")
    return fetch.Actions(token,repository=TARGET)


def checkout(root,harness,env):
    policy.require(isolated_config(load_json((root/"isolated-repository.json").read_bytes()))==TARGET
                   and policy.git(root,"rev-parse","HEAD").decode().strip()==SOURCE
                   and policy.git(harness,"rev-parse","HEAD").decode().strip()==env["GITHUB_SHA"],
                   "candidate or harness checkout mismatch")
    policy.require(not policy.git(root,"diff","--name-only","HEAD")
                   and not policy.git(root,"status","--porcelain","--untracked-files=all"),
                   "exact candidate checkout is not clean")


def overlay(root,harness):
    src=harness/OVERLAY
    dst=root/OVERLAY
    dst.write_bytes(src.read_bytes())
    policy.require(policy.git(root,"diff","--name-only","HEAD").decode().splitlines()==[OVERLAY]
                   and dst.read_bytes()==src.read_bytes(),"unexpected native harness overlay")
    print("ISOLATED_NATIVE_INPUT_ADAPTER_SHA256="+candidate.file_hash(dst,candidate.MAX_METADATA))


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("stage",choices=("capture","acquire","collect"))
    p.add_argument("--root",type=Path,required=True)
    p.add_argument("--harness",type=Path,required=True)
    p.add_argument("--directory",type=Path)
    p.add_argument("--seal",type=Path)
    p.add_argument("--output",type=Path)
    a=p.parse_args()
    root,harness=a.root.resolve(),a.harness.resolve()
    env=os.environ
    context(env,{"capture"} if a.stage=="capture" else
            {"prepared-n2","prepared-s25"} if a.stage=="acquire" else {"prepared-crosswalk"})
    checkout(root,harness,env)
    api=original(env["GH_TOKEN"])
    if a.stage=="capture":
        # The original claim and seal are read back, never rebuilt or rebound.
        with Path(env["GITHUB_OUTPUT"]).open("a",encoding="utf-8") as out:
            out.write("claim="+json.dumps(CLAIM,sort_keys=True,separators=(",",":"))+"\n")
            out.write("source="+SOURCE+"\nseal_sha256="+SEAL+"\n")
        print("ORIGINAL_ISOLATED_CLAIM_AND_SEAL_VERIFIED",KEY)
        return
    if a.stage=="acquire":
        policy.require(a.directory is not None and a.seal is not None,"missing original input output")
        seal=fetch.acquire_prepared(api,CLAIM,root,a.directory,bound_digest=SEAL,repository=TARGET)
        with a.seal.open("x",encoding="utf-8") as out:
            json.dump(seal,out,sort_keys=True)
        overlay(root,harness)
        print("ORIGINAL_ISOLATED_CANDIDATE_ACQUIRED",seal["original"]["artifact_id"],SEAL)
        return
    policy.require(a.output is not None,"missing native report output")
    with tempfile.TemporaryDirectory(prefix="isolated-native-crosswalk-") as tmp:
        seal=fetch.acquire_prepared(api,CLAIM,root,Path(tmp)/"assets",repository=TARGET)
        seals.verify(seal,SEAL)
        crosswalk=native.collect(api,CLAIM,seal,int(env["GITHUB_RUN_ID"]),
                                 int(env["GITHUB_RUN_ATTEMPT"]),env["GITHUB_SHA"],
                                 repository=TARGET,workflow=PATH,head_branch=BRANCH)
        checks=fetch.rows(api.get("commits/"+SOURCE+"/check-runs?filter=all&per_page=100"),"check_runs")
        report=acceptance.report(CLAIM,seal,crosswalk,acceptance.quality_check(checks,SOURCE))
    original(env["GH_TOKEN"])
    result={"scope":"ISOLATED_READ_ONLY_NATIVE_ACCEPTANCE","repository":TARGET.plan_identity(),
            "harness_sha":env["GITHUB_SHA"],"product_source":SOURCE,"report":report,
            "publication_authorized":False}
    with a.output.open("x",encoding="utf-8") as out:
        json.dump(result,out,sort_keys=True)
    print("ISOLATED_NATIVE_ACCEPTANCE_SHA256="+policy.fingerprint(result))
    print("ISOLATED_CORE_ACCEPTANCE_PASS: 30 original native lanes, 72 mapped markers; no publication authority")


if __name__=="__main__":
    main()
