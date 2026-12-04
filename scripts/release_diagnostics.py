"""Read-only, redacted journal status and recommended next action.

A recorded result is not a fresh remote verification. This command never
advances an intent or supplies an approval decision.
"""
import argparse
import json
import os
from pathlib import Path

import release_intent as intent
import release_version_plan as policy
from release_intent_http import Transport
from release_intent_remote_store import RemoteStore

ACTIONS={
    "PLANNED":"Resume the original preparation.",
    "BRANCH_PENDING":"Reconcile original version branch; do not create another.",
    "BRANCH_READY":"Resume original version PR preparation.",
    "PR_PENDING":"Reconcile original version PR; inspect its actual state.",
    "PR_READY":"Inspect original required quality-gate and normal PR merge.",
    "MERGE_PENDING":"Read back original merge; do not replay an uncertain effect.",
    "SOURCE_READY":"Recover original candidate and acceptance; if unavailable, review pre-publication retirement.",
    "NO_RELEASE":"No release was planned; stop.",
    "BLOCKED":"Inspect original effects and required check. Resume or review retirement, not a competing intent.",
    "PUBLISHING":"Reconcile original publication tag/draft/assets/visibility; never retire.",
    "PUBLISHED":"Resume public readback and metadata closeout if incomplete.",
    "RETIRED":"Terminal retired intent; a fresh plan may use the released reservation if still unoccupied.",
}


def describe(row):
    intent.validate_intent(row)
    state=row["state"]
    claim=row.get("candidate_build",{})
    close=row.get("closeout",{})
    receipt=row.get("publication_receipt",{})
    pub=row.get("publication",{})
    next_action=ACTIONS[state]
    if state=="SOURCE_READY" and row.get("candidate_seal_sha256"):
        next_action="Recover exact original acceptance and reviewed approval; do not rebuild."
    if state=="PUBLISHED" and close.get("stage")=="COMPLETE":
        next_action="Recorded delivery complete; independently read public result when required."
    return {"scope":"JOURNAL_RECORDED_STATE_ONLY","intent_id":row["intent_id"],
            "revision":row["revision"],"state":state,"tag":row["plan"].get("tag"),
            "plan_sha256":row["plan_sha256"],"original_source":row["source"],
            "prepared_source":row.get("merged_source"),"original_run_id":row["run_id"],
            "version_pr":row.get("pr_number"),"build_run_id":claim.get("run_id"),
            "build_attempt":claim.get("attempt"),"candidate_seal_sha256":row.get("candidate_seal_sha256"),
            "publication_stage":row.get("publication_stage"),"release_id":row.get("release_id"),
            "acceptance_sha256":pub.get("acceptance_sha256"),"original_candidate_artifact_id":pub.get("original_artifact_id"),
            "publication_receipt_recorded":bool(receipt),"closeout_stage":close.get("stage"),
            "metadata_pr":close.get("pr_number"),
            "retired_predecessors":row["plan"].get("retired_predecessors",[]),
            "retirement_review_sha256":row.get("retirement",{}).get("review_sha256"),
            "blocked_from":row.get("blocked_from") if state=="BLOCKED" else None,
            "blocked_category":("QUALITY_GATE" if row.get("reason")=="Required quality-gate failed" else "REVIEW_ORIGINAL_EFFECTS") if state=="BLOCKED" else None,
            "next_action":next_action,"fresh_remote_verification":False,"host_deployment":"NOT_PERFORMED"}


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--intent",required=True)
    p.add_argument("--output",type=Path)
    args=p.parse_args()
    policy.require(policy.DIGEST.fullmatch(args.intent),"invalid intent identity")
    row=RemoteStore(Transport(os.environ["GH_TOKEN"])).get(args.intent)
    policy.require(row is not None,"original intent not found")
    result=describe(row)
    raw=json.dumps(result,sort_keys=True,indent=2)
    if args.output:
        with args.output.open("x",encoding="utf-8") as out:
            out.write(raw+"\n")
    print(raw)


if __name__=="__main__":
    try:
        main()
    except (ValueError,KeyError,TypeError,OSError,RuntimeError) as exc:
        raise SystemExit("DIAGNOSTIC_UNAVAILABLE: "+(str(exc)[:200] if isinstance(exc,ValueError) else type(exc).__name__)) from None
