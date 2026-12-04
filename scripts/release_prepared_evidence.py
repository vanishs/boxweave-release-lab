"""Candidate-bound native receipt and read-only original CI crosswalk."""
from __future__ import annotations

import argparse
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import tempfile
import zipfile

import release_artifact_fetch as fetch
import release_build_claim as claims
import release_candidate as candidate
import release_version_plan as policy
from release_plan import Github, load_json
from release_repository import PRODUCTION, Repository
from pr191_s2_ci_gate import UNMAPPED_N2
from pr191_s2_witness_map import evaluate, load_map, requirements
from pr191_n2_evidence_identity import evaluate as n2_identity

MAX_RECEIPT = 65536
WORKFLOW = ".github/workflows/v1-release-orchestration.yml"


def required_lanes():
    mapped={lane for row in load_map() for lane in row["requires"]}
    lanes=mapped | UNMAPPED_N2
    policy.require(len(lanes)==30 and "s25" in lanes,"mandatory native lane set changed")
    return sorted(lanes)


def native_name(claim,lane,run_id,attempt):
    claims.validate(claim)
    policy.require(lane in required_lanes() and candidate.positive(run_id)
                   and candidate.positive(attempt),"invalid native producer identity")
    return f"prepared-native-{lane}-{claim['intent_id']}-{run_id}-{attempt}"


def read_seal(path,claim):
    seal=load_json(path.read_bytes())
    policy.require(seal.get("format")==1 and seal.get("build_claim")==claim
                   and seal.get("intent_id")==claim["intent_id"]
                   and seal["assets"]["tag"]==claim["tag"]
                   and seal["assets"]["source"]==claim["source"],"wrong candidate seal")
    return seal


def make_receipt(raw,lane,claim,seal,env):
    policy.require(lane in required_lanes(),"unknown mandatory lane")
    from release_native_input import prepared_tag
    policy.require(prepared_tag(Path.cwd(),env)==claim["tag"],"invalid native context")
    job="prepared-s25" if lane=="s25" else "prepared-n2"
    policy.require(env["GITHUB_JOB"]==job,"wrong native job")
    source=claim["source"]
    if lane in UNMAPPED_N2:
        report={"lane":lane,**n2_identity(raw,source)}
        policy.require([line for line in raw.decode().splitlines()
                        if line.startswith("N2_EVIDENCE_LANE=")]==["N2_EVIDENCE_LANE="+lane],
                       "unmapped lane identity mismatch")
    else:
        report=evaluate(raw,source,lane)
    expected=seal["assets"]["files"][f"boxweave-{claim['tag']}-linux-amd64"]["sha256"]
    policy.require(report["candidate_sha256"]==expected,"native candidate digest mismatch")
    return {"format":1,"claim":claim,"seal_sha256":policy.fingerprint(seal),"report":report,
            "ci":{"run_id":int(env["GITHUB_RUN_ID"]),"attempt":int(env["GITHUB_RUN_ATTEMPT"]),
                  "dispatch_source":env["GITHUB_SHA"],"job":job}}


def validate_receipt(receipt,claim,seal,lane,run,attempt):
    ci=receipt["ci"]
    report=receipt["report"]
    digest=seal["assets"]["files"][f"boxweave-{claim['tag']}-linux-amd64"]["sha256"]
    policy.require(receipt.get("format")==1 and receipt.get("claim")==claim
                   and receipt.get("seal_sha256")==policy.fingerprint(seal)
                   and ci=={"run_id":run["id"],"attempt":attempt,"dispatch_source":run["head_sha"],
                           "job":"prepared-s25" if lane=="s25" else "prepared-n2"}
                   and report.get("source")==claim["source"] and report.get("lane")==lane
                   and report.get("candidate_sha256")==digest
                   and policy.DIGEST.fullmatch(report.get("transcript_sha256","")),
                   "native receipt binding mismatch")
    if lane in UNMAPPED_N2:
        policy.require(set(report)=={"lane","source","candidate_sha256","transcript_sha256"},
                       "unexpected identity-only lane report")
    else:
        policy.require(report.get("requirements_observed")==len(requirements(load_map(),lane))
                       and report.get("scope")=="LANE_LOG_CHECK_ONLY"
                       and report.get("acceptance")=="INDEPENDENT_REVIEW_REQUIRED",
                       "missing original crosswalk assertions")


def collect(api,claim,seal,run_id,attempt,dispatch_source,*,cached=None,repository=PRODUCTION,workflow=WORKFLOW,head_branch="v1",lanes=None):
    selected=required_lanes() if lanes is None else sorted(lanes)
    policy.require(bool(selected) and len(set(selected))==len(selected) and set(selected)<=set(required_lanes()),"invalid native lane subset")
    policy.require(lanes is None or (repository.isolated and cached is None),"partial collection restricted to isolated recovery")
    policy.require(isinstance(repository,Repository),"invalid native repository")
    if repository.isolated:
        policy.require(api.repository==repository,"native Actions repository mismatch")
    else:
        policy.require(workflow==WORKFLOW and head_branch=="v1","production native workflow mismatch")
    prefix=f"actions/runs/{run_id}/attempts/{attempt}"
    run=api.get(prefix)
    policy.require(run.get("id")==run_id and run.get("run_attempt")==attempt
                   and run.get("head_sha")==dispatch_source
                   and run.get("path","").split("@",1)[0]==workflow
                   and run.get("event")=="workflow_dispatch" and run.get("head_branch")==head_branch
                   and run.get("repository",{}).get("id")==repository.id
                   and run.get("head_repository",{}).get("id")==repository.id,
                   "wrong original native run")
    jobs=fetch.rows(api.get(prefix+"/jobs?per_page=100"),"jobs")
    arts=fetch.rows(api.get(f"actions/runs/{run_id}/artifacts?per_page=100"),"artifacts")
    proofs=[]
    if cached is not None:
        policy.require(isinstance(cached,dict) and sorted(p["lane"] for p in cached["lanes"])==required_lanes(),
                       "cached original lane set incomplete")
        retained={p["lane"]:p for p in cached["lanes"]}
    for lane in selected:
        name="prepared-native-s25" if lane=="s25" else f"prepared-native-n2-{lane}"
        matching=[j for j in jobs if j.get("name")==name]
        policy.require(len(matching)==1,"missing or ambiguous original native job: "+lane)
        job=matching[0]
        required=("Acquire exact prepared candidate","Require original S25 assertions","Retain exact native receipt") if lane=="s25" else (
            "Acquire exact prepared candidate","Require original installed lane assertions","Retain exact native receipt")
        for step in required:
            policy.require(sum(x.get("name")==step and x.get("status")=="completed"
                               and x.get("conclusion")=="success" for x in job.get("steps",[]))==1,
                           "missing successful original assertion: "+lane)
        expected=native_name(claim,lane,run_id,attempt)
        matching=[a for a in arts if a.get("name")==expected]
        policy.require(len(matching)==1,"missing original native receipt: "+lane)
        meta=api.get("actions/artifacts/"+fetch.positive_id(matching[0]["id"]))
        policy.require(all(meta.get(k)==matching[0].get(k) for k in
                           ("id","name","digest","size_in_bytes","created_at","expires_at","expired","workflow_run")),
                       "native receipt metadata drift")
        original=candidate.archive_identity(meta,run,attempt,job,claim["source"],datetime.now(timezone.utc),
                                             dispatch_source=dispatch_source,max_archive=MAX_RECEIPT,repository=repository)
        if cached is None:
            with tempfile.TemporaryDirectory(prefix="boxweave-native-receipt-") as tmp:
                archive=Path(tmp)/"receipt.zip"
                api.archive(original["artifact_id"],archive)
                fetch.extract_verified(archive,original,Path(tmp)/"receipt",claim["tag"],
                                       names={"native.json":MAX_RECEIPT})
                receipt=load_json((Path(tmp)/"receipt/native.json").read_bytes())
        else:
            entry=retained[lane]
            policy.require(entry["original"]==original,"retained native producer identity changed: "+lane)
            receipt=entry["receipt"]
        validate_receipt(receipt,claim,seal,lane,run,attempt)
        proofs.append({"lane":lane,"original":original,"receipt":receipt})
    if lanes is not None:
        return proofs
    return complete_crosswalk(claim,seal,proofs,cached=cached)


def complete_crosswalk(claim,seal,proofs,*,cached=None):
    proofs=sorted(proofs,key=lambda p:p["lane"])
    policy.require([p["lane"] for p in proofs]==required_lanes(),"mandatory native lane set incomplete")
    for key in ("artifact_id","job_id"):
        policy.require(len({p["original"][key] for p in proofs})==30,"reused native "+key)
    policy.require(len({p["receipt"]["report"]["transcript_sha256"] for p in proofs})==30,
                   "reused native transcript")
    result={"format":1,"state":"EXACT_NATIVE_CROSSWALK_PASS","claim":claim,
            "seal_sha256":policy.fingerprint(seal),"lanes":proofs,"mapped_markers":72,
            "scope":"EXACT_AMD64_CANDIDATE_NATIVE_ONLY","public_wan":"SEPARATE_C04_GATE_NOT_INFERRED"}
    if cached is not None:
        policy.require(result==cached,"retained native crosswalk differs from original")
    return result


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("stage",choices=("receipt","collect"))
    p.add_argument("--seal",type=Path,required=True)
    p.add_argument("--log",type=Path)
    p.add_argument("--lane")
    p.add_argument("--output",type=Path,required=True)
    a=p.parse_args()
    claim=claims.validate(load_json(os.environ["BW_BUILD_CLAIM"]))
    seal=read_seal(a.seal,claim)
    if a.stage=="receipt":
        result=make_receipt(a.log.read_bytes(),a.lane,claim,seal,os.environ)
    else:
        token=os.environ["GH_TOKEN"]
        Github(token).require_protected_head(claim["source"])
        result=collect(fetch.Actions(token),claim,seal,int(os.environ["GITHUB_RUN_ID"]),
                       int(os.environ["GITHUB_RUN_ATTEMPT"]),os.environ["GITHUB_SHA"])
    with a.output.open("x",encoding="utf-8") as out:
        json.dump(result,out,sort_keys=True)
    print(result.get("state","NATIVE_RECEIPT_RETAINED"))


if __name__=="__main__":
    main()
