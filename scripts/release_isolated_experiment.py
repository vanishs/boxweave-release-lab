"""Dedicated isolated preparation experiment; no production publication.

Use only inside the owner-designated disposable fixture's protected workflow.
The same durable controller creates a VERSION-only normal PR, observes its
required check and merges normally. A resume uses the original journal.
"""
import argparse
import json
import os
from pathlib import Path
import time

import release_intent as intent
import release_version_plan as policy
from release_plan import load_json
from release_repository import isolated_config, require_plan
from release_intent_http import Transport
from release_intent_github import GithubIntentAPI
from release_intent_remote_store import RemoteStore


def context(target,env,root):
    policy.require(env.get("GITHUB_ACTIONS")=="true" and env.get("GITHUB_EVENT_NAME")=="workflow_dispatch"
                   and env.get("GITHUB_REPOSITORY")==target.name and env.get("GITHUB_REPOSITORY_ID")==str(target.id)
                   and env.get("GITHUB_REF")=="refs/heads/v1" and env.get("GITHUB_REF_PROTECTED")=="true"
                   and env.get("GITHUB_WORKFLOW_REF")==target.name+"/.github/workflows/isolated-release-preparation.yml@refs/heads/v1"
                   and env.get("GITHUB_JOB")=="experiment"
                   and policy.git(root,"rev-parse","HEAD").decode().strip()==env.get("GITHUB_SHA"),
                   "isolated experiment context not established")


def exercise(store,api,target,source,run_id,actor,resume_id="",budget=900):
    _,data=store.read()
    rows=list(data["intents"].values())
    if resume_id:
        policy.require(policy.DIGEST.fullmatch(resume_id),"invalid original experiment ID")
        row=store.get(resume_id)
        policy.require(row is not None,"original experiment missing")
        require_plan(row["plan"],target)
        policy.require(row["plan"].get("isolated_experiment") is True,"not an isolated experiment")
    else:
        matches=[x for x in rows if x["run_id"]==run_id]
        policy.require(len(matches)<=1,"ambiguous original experiment")
        if matches:
            row=matches[0]
            policy.require(row["plan"].get("isolated_experiment") is True,"not an isolated experiment")
        else:
            policy.require(not rows,"use a fresh isolated fixture journal or resume the original experiment")
            policy.require(api.protected_head()==source,"isolated protected source changed")
            current=api.read_version(source)
            core,rc=policy.parse_tag("v"+current)
            policy.require(not rc,"fixture VERSION invalid")
            version=policy.core_tag((core[0],core[1],core[2]+1))[1:]
            plan={"status":"proposed","inventory_scope":"authenticated","candidate_source":source,
                  "tag":"v"+version,"version":version,"binary_version":version,"channel":"stable",
                  "version_change":True,"version_pr":{"base":"v1","expected_base_sha":source,
                                                      "files":{"VERSION":version+"\n"}},
                  "repository_identity":target.plan_identity(),"isolated_experiment":True}
            row=intent.admit(store,plan,run_id=run_id,actor=actor)
    policy.require(row["state"] not in ("PUBLISHING","PUBLISHED","RETIRED","NO_RELEASE"),
                   "unexpected isolated experiment state")
    deadline=time.monotonic()+budget
    while row["state"] not in ("SOURCE_READY","BLOCKED"):
        revision=row["revision"]
        row=intent.advance(store,api,row)
        if row["revision"]==revision:
            if time.monotonic()>=deadline:
                break
            time.sleep(min(15,max(0,deadline-time.monotonic())))
    return {"scope":"ISOLATED_VERSION_PR_EXPERIMENT","repository":target.plan_identity(),
            "intent_id":row["intent_id"],"state":row["state"],"revision":row["revision"],
            "source":row["source"],"branch_sha":row.get("branch_sha"),"pr_number":row.get("pr_number"),
            "merged_source":row.get("merged_source"),"publication":"NOT_SUPPORTED",
            "owner_must_verify_actual_app_attribution_and_rules":True}


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--config",type=Path,required=True)
    p.add_argument("--resume",default="")
    a=p.parse_args()
    raw=a.config.read_bytes()
    policy.require(len(raw)<=16384,"oversized isolated config")
    target=isolated_config(load_json(raw))
    env=os.environ
    context(target,env,Path.cwd())
    t=Transport(env["GH_TOKEN"],repository=target)
    t.require_write_access()
    result=exercise(RemoteStore(t,repository=target),GithubIntentAPI(t,repository=target),target,
                    env["GITHUB_SHA"],int(env["GITHUB_RUN_ID"]),env["GITHUB_ACTOR"],a.resume)
    print(json.dumps(result,sort_keys=True))
    return 0 if result["state"]=="SOURCE_READY" else 2


if __name__=="__main__":
    try:
        raise SystemExit(main())
    except (ValueError,KeyError,TypeError,OSError,RuntimeError) as exc:
        raise SystemExit("ISOLATED_EXPERIMENT_BLOCKED: "+(str(exc)[:200] if isinstance(exc,ValueError) else type(exc).__name__)) from None
