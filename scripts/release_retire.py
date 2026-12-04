"""Reviewed pre-publication retirement; never delete a remote resource.

Keep the original journal and build claim. Only release the tag reservation
after authoritative absence and settled original effects. A future proposal
binds all retired predecessors and gets a different intent identity.
"""
from __future__ import annotations

import argparse
import json
import os

import release_intent as intent
import release_version_plan as policy
import release_plan as planner
import release_artifact_fetch as fetch
import release_publication_http as pub
from release_intent_github import GithubIntentAPI
from release_intent_http import Transport
from release_intent_remote_store import RemoteStore

WORKFLOW="vanishs/boxweave/.github/workflows/v1-release-orchestration.yml@refs/heads/v1"
REASONS={"STALE_SOURCE","ORIGINAL_CANDIDATE_UNAVAILABLE","REVIEWED_ABANDONMENT"}


def review(raw):
    policy.require(isinstance(raw,str) and 0<len(raw.encode())<=16000,"missing retirement review")
    value=planner.load_json(raw)
    policy.require(isinstance(value,dict) and set(value)=={"intent_id","revision","reason","reviewed_by","evidence"}
                   and policy.DIGEST.fullmatch(value["intent_id"])
                   and type(value["revision"]) is int and value["revision"]>=0
                   and value["reason"] in REASONS
                   and isinstance(value["reviewed_by"],str) and 0<len(value["reviewed_by"])<=100
                   and isinstance(value["evidence"],str) and 0<len(value["evidence"])<=1000,
                   "invalid retirement review")
    return value


def retire(store,api,publisher,actions,refs,key,approval,current_run):
    policy.require(isinstance(key,str) and policy.DIGEST.fullmatch(key) and approval["intent_id"]==key, "retirement intent mismatch")
    row=store.get(key)
    policy.require(row is not None,"original intent missing")
    intent.validate_intent(row)
    if row["state"]=="RETIRED":
        policy.require(row["retirement"]["review_sha256"]==policy.fingerprint(approval),
                       "retirement review differs from original")
        return row
    policy.require(approval["intent_id"]==key and approval["revision"]==row["revision"],
                   "retirement review is not bound to current revision")
    policy.require("RETIRED" in intent.EDGES[row["state"]] and "publication" not in row,
                   "publication has begun or intent is terminal; reconcile instead")
    tag=row["plan"]["tag"]
    # A settled run plus same serialized workflow and reviewed drain of older
    # invocations is required. Never cancel, delete or replay a remote effect.
    ids={row["run_id"]}
    if "candidate_build" in row:
        ids.add(row["candidate_build"]["run_id"])
    observations=[]
    for rid in sorted(ids):
        policy.require(rid!=current_run,"cannot retire current active run")
        run=actions.get("actions/runs/"+str(rid))
        policy.require(run.get("id")==rid and run.get("status")=="completed"
                       and run.get("repository",{}).get("id")==pub.candidate.REPO_ID
                       and run.get("head_repository",{}).get("id")==pub.candidate.REPO_ID
                       and run.get("event")=="workflow_dispatch" and run.get("head_branch")=="v1"
                       and run.get("path","").split("@",1)[0]==WORKFLOW.split("@",1)[0].removeprefix("vanishs/boxweave/"),
                       "original workflow not settled")
        observations.append({"run_id":rid,"attempt":run["run_attempt"],"conclusion":run.get("conclusion")})
    if approval["reason"]=="ORIGINAL_CANDIDATE_UNAVAILABLE":
        claim=row.get("candidate_build")
        if claim:
            from release_build_claim import artifact_name
            arts=fetch.rows(actions.get(f"actions/runs/{claim['run_id']}/artifacts?per_page=100"),"artifacts")
            missing=False
            from datetime import datetime,timezone
            for arch in ("amd64","arm64",None):
                matches=[x for x in arts if x.get("name")==artifact_name(claim,arch)]
                policy.require(len(matches)<=1,"ambiguous original candidate inventory")
                if not matches:
                    missing=True
                else:
                    x=matches[0]
                    policy.require(type(x.get("expired")) is bool,"original candidate availability unverified")
                    missing |= x["expired"] or pub.candidate.timestamp(x["expires_at"])<=datetime.now(timezone.utc)
            policy.require(missing,"original candidate appears available; use reviewed abandonment if intended")
        else:
            policy.require(any(x["conclusion"]!="success" for x in observations),
                           "candidate unavailability not established")
    head=api.protected_head()
    if approval["reason"]=="STALE_SOURCE":
        policy.require(head!=row.get("merged_source",row["source"]),"source is not stale")
    branch=api.read_branch(row["branch"])
    pr=api.read_pr(row["branch"])
    if branch is not None:
        policy.require(api.verify_version_commit(row["source"],branch,row["plan"]["version"])
                       and row.get("branch_sha",branch)==branch,"foreign original branch")
    if pr is not None:
        policy.require(branch is not None,"original PR lacks branch identity")
        intent.check_pr(pr,row,branch)
        policy.require(pr["state"]=="closed" and pr["number"]==row.get("pr_number",pr["number"]),
                       "close original PR through normal review before retirement")
        if pr["merged"]:
            merge=pr["merge_commit_sha"]
            policy.require(api.verify_version_commit(row["source"],merge,row["plan"]["version"],branch=branch),
                           "original merged version tree differs")
    else:
        policy.require("pr_number" not in row,"recorded original PR missing")
    observed_refs=refs()
    policy.require(publisher.find_release(tag) is None and publisher.read_tag(tag) is None
                   and "refs/tags/"+tag not in observed_refs and "refs/heads/release/"+tag not in observed_refs,
                   "tag, release or legacy release branch exists; reconcile instead")
    policy.require(api.protected_head()==head and store.get(key)==row,"retirement observations changed")
    receipt={"intent_id":key,"prior_revision":row["revision"],"tag":tag,
             "review_sha256":policy.fingerprint(approval),"review":approval,
             "observed_head":head,"original_run_settled":True,"original_pr_settled":True,
             "no_tag_or_release":True,"original_runs":observations,
             "original_branch":branch,"original_pr":pr}
    return intent.transition(store,row,"RETIRED",retirement=receipt)


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--intent",required=True)
    a=p.parse_args()
    e=os.environ
    policy.require(e.get("GITHUB_ACTIONS")=="true" and e.get("GITHUB_REPOSITORY")=="vanishs/boxweave"
                   and e.get("GITHUB_EVENT_NAME")=="workflow_dispatch" and e.get("GITHUB_REF")=="refs/heads/v1"
                   and e.get("GITHUB_REF_PROTECTED")=="true" and e.get("GITHUB_WORKFLOW_REF")==WORKFLOW
                   and e.get("GITHUB_JOB")=="retire-intent" and e.get("BOXWEAVE_RELEASE_ROUTE")=="unified"
                   and e.get("BOXWEAVE_RELEASE_PREPARATION_ENABLED")=="true","retirement context not enabled")
    approval=review(e.get("BOXWEAVE_RELEASE_RETIREMENT_JSON",""))
    token=e["GH_TOKEN"]
    t=Transport(token,installation=True)
    t.require_write_access()
    row=retire(RemoteStore(t),GithubIntentAPI(t),pub.Publisher(pub.HTTP(token),None,None),
               fetch.Actions(e["ACTIONS_READ_TOKEN"]),planner.remote_refs,a.intent,approval,int(e["GITHUB_RUN_ID"]))
    print(json.dumps({"state":row["state"],"intent_id":row["intent_id"],"revision":row["revision"],
                      "tag":row["plan"]["tag"],"review_sha256":row["retirement"]["review_sha256"]},sort_keys=True))


if __name__=="__main__":
    try:
        main()
    except (ValueError,KeyError,TypeError,OSError,RuntimeError) as exc:
        raise SystemExit("RETIREMENT_BLOCKED: "+(str(exc)[:240] if isinstance(exc,ValueError) else type(exc).__name__)) from None
