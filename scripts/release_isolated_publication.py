"""Execute only the original reviewed isolated candidate publication and closeout.

Production entrypoints and the immutable preparation plan are not changed.
The protected fixture environment must separately approve the exact original
native acceptance SHA; the read-only CI token cannot perform remote writes.
"""
from __future__ import annotations
import argparse
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import tempfile

import release_acceptance as acceptance
import release_artifact_fetch as fetch
import release_candidate as candidate
import release_closeout as closeout
import release_closeout_ci as closeout_ci
from release_closeout_github import CloseoutAPI
import release_intent as intent
from release_intent_http import Transport
from release_intent_remote_store import RemoteStore
import release_isolated_native as lab
import release_publication as publication
import release_publication_http as http
import release_version_plan as policy
from release_plan import load_json
from release_repository import require_plan

TARGET=lab.TARGET
RUN=47263934893
HARNESS="bba3cd21212aae2c9cd31e7d41f1f73f3ca76ef3"
REPORT_SHA="db3de4e4d70ca8be1a5e04d9ded208b58aee600f51b6ae70ffa997db92faf3a3"
ARTIFACT=15807174738
ARCHIVE_SHA="f7676d7b75a7a63df3250c1f8869e4634546a208c35ffee295c1b997ca4da199"
CROSSWALK_JOB=144812370992
MAX_REPORT=2*1024*1024
EVIDENCE=[f"https://github.com/{TARGET.name}/actions/runs/{RUN}",
          f"https://github.com/{TARGET.name}/actions/runs/{lab.ORIGINAL_RUN}"]


def check_row(row):
    intent.validate_intent(row)
    require_plan(row["plan"],TARGET)
    policy.require(row["intent_id"]==lab.KEY and row["candidate_build"]==lab.CLAIM
                   and row["candidate_seal_sha256"]==lab.SEAL
                   and row["plan"].get("isolated_prepared_candidate") is True
                   and row["plan"].get("publication_authorized") is False,
                   "not the original isolated preparation record")


def validate_approval(row,approval,repository):
    check_row(row)
    policy.require(repository==TARGET and approval.get("scope")=="ISOLATED_FIRST_RELEASE_ONLY"
                   and approval.get("intent_id")==lab.KEY
                   and approval.get("plan_sha256")==lab.CLAIM["plan_sha256"]
                   and approval.get("original_report_sha256")==REPORT_SHA
                   and approval.get("seal_sha256")==lab.SEAL
                   and approval.get("acceptance_run_id")==RUN
                   and approval.get("acceptance_attempt")==1
                   and approval.get("acceptance_dispatch_source")==HARNESS
                   and approval.get("additional_gates_verified") is True
                   and approval.get("evidence")==EVIDENCE
                   and approval.get("approved_by")=="vanishs"
                   and policy.DIGEST.fullmatch(approval.get("acceptance_sha256","")),
                   "separate exact isolated publication approval required")


def notes_for(row,seal,repository):
    check_row(row)
    policy.require(repository==TARGET and seal["build_claim"]==lab.CLAIM,
                   "isolated notes candidate mismatch")
    lines=["# Isolated release acceptance fixture — NOT for installation",
           "", "This release verifies the release automation in a disposable lab.",
           "It is not a production BoxWeave release; do not install or distribute it as one.",
           "", "Exact candidate source: "+lab.SOURCE, "Candidate seal: "+lab.SEAL,
           "Original native acceptance: "+EVIDENCE[0], "", "## Exact asset SHA-256"]
    lines += [f"- `{v['sha256']}`  `{k}`" for k,v in sorted(seal["assets"]["files"].items())]
    lines += ["", "Original intent: "+row["intent_id"],""]
    return "\n".join(lines)


def approval_for(row,report,env):
    policy.require(env.get("BOXWEAVE_FIXTURE_PUBLICATION_APPROVAL")==REPORT_SHA,
                   "protected environment must authorize exact original report")
    value={"scope":"ISOLATED_FIRST_RELEASE_ONLY","intent_id":lab.KEY,
           "plan_sha256":lab.CLAIM["plan_sha256"],"original_report_sha256":REPORT_SHA,
           "seal_sha256":lab.SEAL,"acceptance_sha256":policy.fingerprint(report),
           "acceptance_run_id":RUN,"acceptance_attempt":1,"acceptance_dispatch_source":HARNESS,
           "additional_gates_verified":True,"approved_by":"vanishs","evidence":EVIDENCE}
    validate_approval(row,value,TARGET)
    return value


def retained_report(actions,root,directory):
    prefix=f"actions/runs/{RUN}/attempts/1"
    run=actions.get(prefix)
    policy.require(run.get("status")=="completed" and run.get("conclusion")=="success"
                   and run.get("event")=="workflow_dispatch" and run.get("head_branch")==lab.BRANCH
                   and run.get("path","").split("@",1)[0]==lab.PATH,
                   "original isolated crosswalk invocation not established")
    jobs=fetch.rows(actions.get(prefix+"/jobs?per_page=100"),"jobs")
    found=[j for j in jobs if j.get("id")==CROSSWALK_JOB and j.get("name")=="isolated exact native crosswalk"]
    policy.require(len(found)==1,"missing original crosswalk producer")
    job=found[0]
    for step in ("Reacquire immutable candidate and collect all original native receipts",
                 "Retain isolated core acceptance (not publication authority)"):
        policy.require(sum(x.get("name")==step and x.get("conclusion")=="success"
                           and x.get("status")=="completed" for x in job.get("steps",[]))==1,
                       "crosswalk producer step not successful")
    meta=actions.get(f"actions/artifacts/{ARTIFACT}")
    original=candidate.archive_identity(meta,run,1,job,lab.SOURCE,datetime.now(timezone.utc),
                                         dispatch_source=HARNESS,max_archive=MAX_REPORT,repository=TARGET)
    policy.require(original["archive_sha256"]==ARCHIVE_SHA
                   and original["name"]==f"isolated-native-crosswalk-{RUN}-1",
                   "original crosswalk archive changed")
    with tempfile.TemporaryDirectory(prefix="isolated-original-report-") as tmp:
        path=Path(tmp)/"original.zip"
        actions.archive(ARTIFACT,path)
        fetch.extract_verified(path,original,Path(tmp)/"report",lab.CLAIM["tag"],
                               names={"isolated-native-crosswalk.json":MAX_REPORT})
        retained=load_json((Path(tmp)/"report/isolated-native-crosswalk.json").read_bytes())
    policy.require(policy.fingerprint(retained)==REPORT_SHA
                   and retained["publication_authorized"] is False
                   and retained["repository"]==TARGET.plan_identity()
                   and retained["product_source"]==lab.SOURCE
                   and retained["harness_sha"]==HARNESS,
                   "original isolated acceptance report changed")
    seal=fetch.acquire_prepared(actions,lab.CLAIM,root,directory,repository=TARGET)
    from release_seal_journal import verify
    verify(seal,lab.SEAL)
    crosswalk=lab.recover_crosswalk(actions,seal,RUN,1,HARNESS)
    checks=fetch.rows(actions.get("commits/"+lab.SOURCE+"/check-runs?filter=all&per_page=100"),"check_runs")
    report=acceptance.report(lab.CLAIM,seal,crosswalk,acceptance.quality_check(checks,lab.SOURCE))
    policy.require(report==retained["report"],"independently recovered report differs from original")
    return report


class LostVisibilityReply(RuntimeError):
    pass


class IsolatedPublisher(http.Publisher):
    def publish_draft(self,rid,make_latest):
        super().publish_draft(rid,make_latest)
        # Induce loss only after the actual original visibility write returned.
        # The durable intent still says VISIBILITY_PENDING. Never replay it.
        raise LostVisibilityReply("isolated post-visibility response loss")


def publish(store,publisher,actions,row,root,env):
    check_row(row)
    policy.require(row["state"] in ("SOURCE_READY","PUBLISHING","PUBLISHED"),"unexpected isolated state")
    if row["state"]!="SOURCE_READY":
        value=publication.validate_capsule(row,repository=TARGET)
        policy.require(env.get("BOXWEAVE_FIXTURE_PUBLICATION_APPROVAL")==REPORT_SHA,
                       "original isolated approval required")
        observed=publisher.find_release(value["tag"])
        if observed is not None and observed.get("draft") is False:
            return publication.reconcile(store,publisher,row)
        policy.require(row["state"]=="PUBLISHING","original published release absent")
    policy.require(publisher.protected_head()==lab.SOURCE,"candidate source advanced")
    with tempfile.TemporaryDirectory(prefix="isolated-original-assets-") as tmp:
        directory=Path(tmp)/"assets"
        report=retained_report(actions,root,directory)
        approval=approval_for(row,report,env)
        publisher.approval=approval
        def verified(r,d,p):
            policy.require(r==report and d==directory and p==root,"unverified isolated report")
        publisher.verify_candidate=verified
        if row["state"]=="SOURCE_READY":
            policy.require(publisher.http.pages("releases")==[] and publisher.http.pages("releases",public=True)==[],
                           "isolated repository must begin with empty release inventory")
            row=publication.begin(store,publisher,row,report,[],approval,directory,root)
        else:
            policy.require(row["publication"]["approval"]==approval,"original isolated approval changed")
        for _ in range(20):
            if row["state"]=="PUBLISHED":
                return row
            publisher.bind(row["publication"],row.get("release_id"))
            try:
                row=publication.advance(store,publisher,row,directory,root,approval)
            except LostVisibilityReply:
                current=store.get(lab.KEY)
                policy.require(current["publication_stage"]=="VISIBILITY_PENDING",
                               "unexpected visibility journal state")
                row=publication.reconcile(store,publisher,current)
                print("ISOLATED_VISIBILITY_REPLY_LOSS_RECONCILED",row["release_id"])
        raise ValueError("isolated publication budget exhausted; reconcile original intent")


class LostMergeReply(RuntimeError):
    pass


class IsolatedCloseout(CloseoutAPI):
    def merge_pr(self,number,*,expected_head):
        super().merge_pr(number,expected_head=expected_head)
        raise LostMergeReply("isolated post-merge response loss")


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--root",type=Path,required=True)
    p.add_argument("--harness",type=Path,required=True)
    p.add_argument("--output",type=Path,required=True)
    args=p.parse_args()
    env=os.environ
    lab.context(env,{"isolated-publish-closeout"})
    lab.checkout(args.root.resolve(),args.harness.resolve(),env)
    policy.require(env.get("BOXWEAVE_FIXTURE_PUBLICATION_APPROVAL")==REPORT_SHA,
                   "isolated publication environment not authorized")
    actions=fetch.Actions(env["BW_ACTIONS_READ_TOKEN"],repository=TARGET)
    transport=Transport(env["GH_TOKEN"],repository=TARGET)
    transport.require_write_access()
    store=RemoteStore(transport,repository=TARGET)
    publisher=IsolatedPublisher(http.HTTP(env["GH_TOKEN"],repository=TARGET),None,None,
                                installation_proof=transport,repository=TARGET)
    TARGET.verify(publisher.http.json("",public=True))
    row=publish(store,publisher,actions,store.get(lab.KEY),args.root.resolve(),env)
    print("ISOLATED_PUBLICATION_EXACT_READBACK",row["release_id"])
    api=IsolatedCloseout(transport,publisher,repository=TARGET)
    try:
        row=closeout_ci.run(store,api,lab.KEY)
    except LostMergeReply:
        print("ISOLATED_METADATA_MERGE_REPLY_LOST",store.get(lab.KEY)["closeout"]["pr_number"])
        row=closeout_ci.run(store,api,lab.KEY)
    policy.require(not closeout.pending(row),"published; original metadata closeout remains pending")
    result={"scope":"ISOLATED_PUBLICATION_AND_METADATA_ONLY","repository":TARGET.plan_identity(),
            "intent_id":lab.KEY,"source":lab.SOURCE,"tag":lab.CLAIM["tag"],
            "publication_receipt":row["publication_receipt"],"closeout":row["closeout"],
            "production_publication_authorized":False}
    with args.output.open("x",encoding="utf-8") as out:
        json.dump(result,out,sort_keys=True)
    print("ISOLATED_PUBLICATION_METADATA_COMPLETE",row["release_id"],row["closeout"].get("pr_number"))


if __name__=="__main__":
    main()
