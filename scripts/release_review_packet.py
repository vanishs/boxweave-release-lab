"""Prepare an exact approval template, never grant publication authority."""
import argparse
import json
import os
from pathlib import Path

import release_version_plan as policy
from release_build_claim import validate
from release_plan import load_json


def packet(report):
    claim=report["claim"]
    policy.require(report["state"]=="CANDIDATE_CORE_ACCEPTANCE_PASS"
                   and report["publication_authorized"] is False,
                   "candidate review packet requires core report")
    observations={(x["original"]["run_id"],x["original"]["attempt"],x["receipt"]["ci"]["dispatch_source"])
                  for x in report["native"]["lanes"]}
    policy.require(len(observations)==1,"review requires one original native acceptance")
    run,attempt,dispatch=next(iter(observations))
    url="https://github.com/vanishs/boxweave/actions/runs/"
    template={"intent_id":claim["intent_id"],"plan_sha256":claim["plan_sha256"],
              "acceptance_sha256":policy.fingerprint(report),"acceptance_run_id":run,
              "acceptance_attempt":attempt,"acceptance_dispatch_source":dispatch,
              "additional_gates_verified":False,"evidence":[],"approved_by":""}
    return {"scope":"PREPARED_REVIEW_NOT_AUTHORIZATION","source":claim["source"],"tag":claim["tag"],
            "candidate_seal_sha256":report["candidate_sha256"],
            "core_coverage":report["coverage"],"original_native_run":url+str(run),
            "original_candidate_run":url+str(claim["run_id"]),
            "review_required":["Applicable additional product gates and behavioral delta",
                               "Separate public WAN C04 evidence or reviewed applicability",
                               "Arm64 lifecycle scope and release limitations",
                               "Owner authorization and protected environment"],
            "approval_template":template}

def preapproval_template(seal,run,attempt,dispatch):
    claim=validate(seal["build_claim"])
    policy.require(seal["intent_id"]==claim["intent_id"] and seal["assets"]["source"]==claim["source"]
                   and type(run) is int and run>0 and type(attempt) is int and attempt>0
                   and policy.SHA.fullmatch(dispatch),"invalid candidate review identity")
    return {"scope":"CANDIDATE_PREAPPROVAL_TEMPLATE_NOT_AUTHORIZATION",
            "approval_template":{"format":"PREAPPROVED_EXACT_CANDIDATE_V1",
                "intent_id":claim["intent_id"],"plan_sha256":claim["plan_sha256"],
                "source":claim["source"],"candidate_seal_sha256":policy.fingerprint(seal),
                "acceptance_run_id":run,"acceptance_attempt":attempt,"acceptance_dispatch_source":dispatch,
                "additional_gates_verified":False,"evidence":[],"approved_by":""},
            "core_acceptance":"PENDING","publication_authorized":False,
            "review_required":["Review additional applicable product gates independently.",
                               "Approval must be configured only by the authorized protected environment reviewer.",
                               "Full original core acceptance is still mandatory."]}


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--seal",type=Path,required=True)
    p.add_argument("--output",type=Path,required=True)
    a=p.parse_args()
    seal=load_json(a.seal.read_bytes())
    result=preapproval_template(seal,int(os.environ["GITHUB_RUN_ID"]),int(os.environ["GITHUB_RUN_ATTEMPT"]),os.environ["GITHUB_SHA"])
    with a.output.open("x",encoding="utf-8") as out:
        json.dump(result,out,sort_keys=True,indent=2)


if __name__=="__main__":
    main()
