"""Read-only candidate acceptance report and conservative historical reuse.

Historical source evidence cannot satisfy candidate-bound native or smoke
requirements. Only explicit, independently verified source regression scope
with identical declared inputs is eligible for reuse.
"""
from __future__ import annotations

import argparse
from datetime import datetime, timezone
import json
import os
from pathlib import Path

import release_artifact_fetch as fetch
import release_build_claim as claims
import release_candidate as candidate
import release_prepared_evidence as native
import release_version_plan as policy
from release_plan import Github, load_json
from release_intent import check_quality

# A source-regression witness may be reused only with an unchanged complete
# tree, or a reviewed exact input closure. This initial implementation has
# one intentionally narrow scope: the release tooling's Python test suite.
# No general Go/native closure inference, no blanket docs-only exception.
REGRESSION_SCOPE = "complete-offline-python-regression"
REGRESSION_STEP = "Complete offline Python regression (clean runner)"
REGRESSION_JOB = "quality-gate"
REGRESSION_WORKFLOW = ".github/workflows/quality-gate.yml"


def unchanged_tree(root, base, source):
    policy.require(policy.SHA.fullmatch(base) and policy.SHA.fullmatch(source),
                   "invalid historical source")
    return policy.git(root,"rev-parse",base+"^{tree}")==policy.git(root,"rev-parse",source+"^{tree}")


def reuse_source_regression(root,source,old_run,job,verified_step):
    """Caller supplies original API run/job records, never a user PASS label."""
    base=old_run.get("head_sha","")
    policy.require(old_run.get("path","").split("@",1)[0]==REGRESSION_WORKFLOW
                   and old_run.get("repository",{}).get("id")==candidate.REPO_ID
                   and old_run.get("head_repository",{}).get("id")==candidate.REPO_ID
                   and old_run.get("event") in ("push","pull_request","workflow_dispatch")
                   and job.get("run_id")==old_run.get("id")
                   and job.get("run_attempt")==old_run.get("run_attempt")
                   and job.get("head_sha")==base
                   and job.get("name")==REGRESSION_JOB
                   and job.get("status")=="completed" and job.get("conclusion")=="success"
                   and old_run.get("status")=="completed" and old_run.get("conclusion")=="success"
                   and verified_step==REGRESSION_STEP
                   and sum(s.get("name")==verified_step and s.get("status")=="completed"
                           and s.get("conclusion")=="success" for s in job.get("steps",[]))==1,
                   "historical source regression provenance not verified")
    policy.require(unchanged_tree(root,base,source),"source inputs changed; rerun regression")
    return {"status":"REUSED_SOURCE_REGRESSION_ONLY","scope":REGRESSION_SCOPE,
            "source":source,"original_source":base,"run_id":old_run["id"],
            "attempt":old_run["run_attempt"],"job_id":job["id"],"step":verified_step,
            "tree_sha":policy.git(root,"rev-parse",source+"^{tree}").decode().strip(),
            "does_not_satisfy":["exact_candidate_smoke","native_lanes","required_quality_gate"]}


def quality_check(checks,source):
    policy.require(check_quality(checks,source)=="passed","required exact-source quality-gate not passed")
    rows=[x for x in checks if x.get("name")=="quality-gate" and x.get("head_sha")==source
          and x.get("app",{}).get("id")==15368]
    newest=max(rows,key=lambda x:x["id"])
    return {"check_id":newest["id"],"app_id":15368,"source":source,"conclusion":"success"}


def report(claim,seal,crosswalk,quality):
    claims.validate(claim)
    policy.require(seal.get("build_claim")==claim and seal.get("intent_id")==claim["intent_id"]
                   and seal["assets"]["tag"]==claim["tag"] and seal["assets"]["source"]==claim["source"],
                   "acceptance seal mismatch")
    policy.require(set(seal["architecture_origins"])=={"amd64","arm64"},"missing architecture provenance")
    for arch,proof in seal["architecture_origins"].items():
        policy.require(proof["binary"]==seal["assets"]["files"][f"boxweave-{claim['tag']}-linux-{arch}"],
                       "architecture proof digest mismatch")
    policy.require(crosswalk.get("state")=="EXACT_NATIVE_CROSSWALK_PASS"
                   and crosswalk.get("claim")==claim and crosswalk.get("seal_sha256")==policy.fingerprint(seal)
                   and crosswalk.get("mapped_markers")==72
                   and sorted(x["lane"] for x in crosswalk["lanes"])==native.required_lanes(),
                   "mandatory exact native proof incomplete")
    for entry in crosswalk["lanes"]:
        original=entry["original"]
        receipt=entry["receipt"]
        policy.require(original.get("source")==claim["source"],"native source mismatch")
        native.validate_receipt(receipt,claim,seal,entry["lane"],
                                {"id":original["run_id"],"head_sha":receipt["ci"]["dispatch_source"]},
                                original["attempt"])
    policy.require(len({x["receipt"]["report"]["transcript_sha256"] for x in crosswalk["lanes"]})==30,
                   "reused native transcript")
    for key in ("artifact_id","job_id"):
        policy.require(len({x["original"][key] for x in crosswalk["lanes"]})==30,
                       "reused native provenance")
    policy.require(quality.get("source")==claim["source"] and quality.get("conclusion")=="success"
                   and quality.get("app_id")==15368 and candidate.positive(quality.get("check_id")),
                   "missing required exact quality gate")
    return {"format":1,"state":"CANDIDATE_CORE_ACCEPTANCE_PASS",
            "claim":claim,"candidate":seal,"candidate_sha256":policy.fingerprint(seal),
            "quality":quality,"native":crosswalk,
            "coverage":{"native_exact_amd64_lanes":30,"mapped_original_markers":72,
                        "native_arm64_lifecycle":"NOT_RUN","arm64_build_and_sqlite_smoke":"PASS",
                        "public_wan":"SEPARATE_C04_GATE_NOT_INFERRED",
                        "additional_product_evidence":"REVIEW_APPLICABILITY_BEFORE_PUBLICATION",
                        "portable_mcp_suite":"ADVISORY_NOT_REQUIRED"},
            "publication_authorized":False}


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--output",type=Path,required=True)
    p.add_argument("--review-packet",type=Path)
    a=p.parse_args()
    claim=claims.validate(load_json(os.environ["BW_BUILD_CLAIM"]))
    token=os.environ["GH_TOKEN"]
    Github(token).require_protected_head(claim["source"])
    api=fetch.Actions(token)
    import tempfile
    with tempfile.TemporaryDirectory(prefix="boxweave-final-candidate-") as tmp:
        seal=fetch.acquire_prepared(api,claim,Path.cwd(),Path(tmp)/"candidate")
        from release_seal_journal import verify
        verify(seal,os.environ["BW_CANDIDATE_SEAL_SHA256"])
        crosswalk=native.collect(api,claim,seal,int(os.environ["GITHUB_RUN_ID"]),
                                 int(os.environ["GITHUB_RUN_ATTEMPT"]),os.environ["GITHUB_SHA"])
        checks=fetch.rows(api.get("commits/"+claim["source"]+"/check-runs?filter=all&per_page=100"),"check_runs")
        result=report(claim,seal,crosswalk,quality_check(checks,claim["source"]))
    Github(token).require_protected_head(claim["source"])
    with a.output.open("x",encoding="utf-8") as out:
        json.dump(result,out,sort_keys=True)
    if a.review_packet:
        from release_review_packet import packet
        with a.review_packet.open("x",encoding="utf-8") as out:
            json.dump(packet(result),out,sort_keys=True,indent=2)
    print("ACCEPTANCE_SHA256="+policy.fingerprint(result))
    print("CANDIDATE_CORE_ACCEPTANCE_PASS: 2 architecture producers, 30 native lanes, 72 mapped markers")
    summary=os.environ.get("GITHUB_STEP_SUMMARY")
    if summary:
        with Path(summary).open("a",encoding="utf-8") as out:
            out.write(f"## Candidate core acceptance\n\nTag: {claim['tag']}\n\nSource: `{claim['source']}`\n\nAcceptance SHA-256: `{policy.fingerprint(result)}`\n\n"
                      "Exact architecture build/SQLite smoke: 2/2. Exact amd64 native lanes: 30/30. "
                      "Original mapped markers: 72/72. Required quality-gate: PASS. "
                      "No arm64 lifecycle, separate public WAN or additional product proof inferred. "
                      "Publication is not authorized by this report.\n")


if __name__=="__main__":
    main()
