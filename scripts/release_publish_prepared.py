"""Controlled publication of a verified prepared candidate; disabled by default.

Only the protected publication job may invoke this entry point. The dedicated
environment must supply reviewed approval for the exact acceptance digest.
No production enablement is performed by this code.
"""
from __future__ import annotations

import argparse
import json
import os
from pathlib import Path
import tempfile

import release_artifact_fetch as fetch
import release_candidate as candidate
import release_intent as intents
import release_publication as publication
import release_publication_http as http
import release_version_plan as policy
from release_intent_http import Transport
from release_intent_remote_store import RemoteStore
from release_plan import load_json

WORKFLOW="vanishs/boxweave/.github/workflows/v1-release-orchestration.yml@refs/heads/v1"


def context(env):
    policy.require(env.get("GITHUB_ACTIONS")=="true"
                   and env.get("GITHUB_EVENT_NAME")=="workflow_dispatch"
                   and env.get("GITHUB_REPOSITORY")=="vanishs/boxweave"
                   and env.get("GITHUB_REF")=="refs/heads/v1"
                   and env.get("GITHUB_REF_PROTECTED")=="true"
                   and env.get("GITHUB_WORKFLOW_REF")==WORKFLOW
                   and env.get("GITHUB_JOB")=="publish-prepared"
                   and env.get("BOXWEAVE_RELEASE_ROUTE")=="unified"
                   and env.get("BOXWEAVE_RELEASE_PUBLICATION_ENABLED")=="true",
                   "protected publication environment not enabled")


def approval_from_env(env):
    raw=env.get("BOXWEAVE_RELEASE_APPROVAL_JSON","")
    if not raw:
        return None
    policy.require(len(raw.encode())<=16000,"approval exceeds bound")
    a=load_json(raw)
    common={"intent_id","plan_sha256","additional_gates_verified","evidence","approved_by",
            "acceptance_run_id","acceptance_attempt","acceptance_dispatch_source"}
    exact=common|{"acceptance_sha256"}
    pre=common|{"format","source","candidate_seal_sha256"}
    policy.require(isinstance(a,dict) and (set(a)==exact or set(a)==pre),
                   "reviewed environment approval is invalid")
    if set(a)==pre:
        policy.require(a["format"]=="PREAPPROVED_EXACT_CANDIDATE_V1"
                       and isinstance(a["source"],str) and policy.SHA.fullmatch(a["source"])
                       and isinstance(a["candidate_seal_sha256"],str) and policy.DIGEST.fullmatch(a["candidate_seal_sha256"]),
                       "invalid exact candidate preapproval")
    else:
        policy.require(isinstance(a["acceptance_sha256"],str) and policy.DIGEST.fullmatch(a["acceptance_sha256"]),
                       "invalid acceptance digest")
    policy.require(all(isinstance(a[k],str) and policy.DIGEST.fullmatch(a[k])
                           for k in ("intent_id","plan_sha256"))
                   and candidate.positive(a["acceptance_run_id"]) and candidate.positive(a["acceptance_attempt"])
                   and isinstance(a["acceptance_dispatch_source"],str) and policy.SHA.fullmatch(a["acceptance_dispatch_source"])
                   and a["additional_gates_verified"] is True
                   and isinstance(a["approved_by"],str) and 0<len(a["approved_by"])<=100
                   and isinstance(a["evidence"],list) and 0<len(a["evidence"])<=50
                   and all(isinstance(x,str) and 0<len(x)<=500 and
                           x.startswith("https://github.com/vanishs/boxweave/")
                           and "?" not in x and "#" not in x and not any(c.isspace() for c in x)
                           for x in a["evidence"]),
                   "reviewed environment approval is invalid")
    return a


def bind_approval(approval,row,*,seal_sha256,acceptance_sha256):
    """Normalize a reviewed exact candidate preapproval to the original report.

    The caller has independently verified the complete current core report,
    or is reconciling an already bound publication capsule. Never creates a
    PASS for an additional gate, and never changes the original authorization.
    """
    policy.require(approval and approval["intent_id"]==row["intent_id"]
                   and approval["plan_sha256"]==row["plan_sha256"],"approval does not bind original intent")
    if approval.get("format")=="PREAPPROVED_EXACT_CANDIDATE_V1":
        policy.require(approval["source"]==row["merged_source"]
                       and approval["candidate_seal_sha256"]==seal_sha256
                       and row.get("candidate_seal_sha256")==seal_sha256,
                       "preapproval candidate identity changed")
        result={k:v for k,v in approval.items() if k not in ("format","source","candidate_seal_sha256")}
        result["acceptance_sha256"]=acceptance_sha256
        return result
    policy.require(approval.get("acceptance_sha256")==acceptance_sha256,
                   "approval acceptance identity changed")
    return approval


def exact_report(api,claim,root,directory,run_id,attempt,dispatch_source):
    from release_evidence_reuse import exact_report as recover
    return recover(api,claim,root,directory,run_id,attempt,dispatch_source)


def run(store,publisher,actions,row,root,env,approval):
    intents.validate_intent(row)
    policy.require(row["state"] in ("SOURCE_READY","PUBLISHING","PUBLISHED"),"intent not prepared for publication")
    if row["state"]!="SOURCE_READY":
        value=publication.validate_capsule(row)
        release=publisher.find_release(value["tag"])
        if release is not None and release.get("draft") is False:
            return publication.reconcile(store,publisher,row)
        policy.require(row["state"]=="PUBLISHING","published release missing")
        # Missing/expired candidate can never cause a rebuild. Current source
        # must still match for any further mutation.
        publisher.require_authorized(approval)
        approval=bind_approval(approval,row,seal_sha256=value["seal_sha256"],
                               acceptance_sha256=value["acceptance_sha256"])
        policy.require(approval==value["approval"],"original approval changed")
        publisher.approval=approval
    claim=row["candidate_build"]
    policy.require(policy.git(root,"rev-parse","HEAD").decode().strip()==claim["source"]
                   and publisher.protected_head()==claim["source"],"prepared source changed")
    with tempfile.TemporaryDirectory(prefix="boxweave-publish-") as tmp:
        directory=Path(tmp)/"assets"
        if row["state"]=="SOURCE_READY":
            publisher.require_authorized(approval)
            policy.require(approval and approval["intent_id"]==row["intent_id"]
                           and approval["plan_sha256"]==row["plan_sha256"],"approval does not bind original intent")
            run_id,attempt,dispatch=(approval["acceptance_run_id"],approval["acceptance_attempt"],
                                     approval["acceptance_dispatch_source"])
            if not env.get("BW_PUBLICATION_RESUME"):
                policy.require((run_id,attempt,dispatch)==(int(env["GITHUB_RUN_ID"]),int(env["GITHUB_RUN_ATTEMPT"]),env["GITHUB_SHA"]),
                               "approval must refer to this original acceptance")
            report=exact_report(actions,claim,root,directory,run_id,attempt,dispatch)
            from release_seal_journal import verify
            verify(report["candidate"],row.get("candidate_seal_sha256"))
            approval=bind_approval(approval,row,seal_sha256=policy.fingerprint(report["candidate"]),
                                   acceptance_sha256=policy.fingerprint(report))
            publisher.approval=approval
            # Callback is limited to the report just re-evaluated above in this
            # invocation; no caller-supplied external PASS record.
            def verify(r,d,p):
                policy.require(r==report and d==directory and p==root,
                               "publication report was not independently verified")
            publisher.verify_candidate=verify
            prs=http.verified_pr_delta(publisher.http,root,row["plan"]["stable_baseline"]["source"],claim["source"])
            row=publication.begin(store,publisher,row,report,prs,approval,directory,root)
        else:
            seal=fetch.acquire_prepared(actions,claim,root,directory)
            policy.require(policy.fingerprint(seal)==row["publication"]["seal_sha256"],
                           "original accepted candidate differs")
        # At most one observed effect per advance, bounded; no internal retries.
        # A lost reply exits and leaves durable original intent for next dispatch.
        for _ in range(20):
            if row["state"]=="PUBLISHED":
                return row
            publisher.bind(row["publication"],row.get("release_id"))
            row=publication.advance(store,publisher,row,directory,root,approval)
        raise ValueError("publication observation budget exhausted; reconcile original")


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--output",required=True,type=Path)
    a=p.parse_args()
    env=os.environ
    context(env)
    resume=env.get("BW_PUBLICATION_RESUME","")
    claim_raw=env.get("BW_BUILD_CLAIM","")
    if resume:
        policy.require(policy.DIGEST.fullmatch(resume),"invalid original publication identity")
        key=resume
    else:
        from release_build_claim import validate
        key=validate(load_json(claim_raw))["intent_id"]
    approval=approval_from_env(env)
    token=env.get("GH_TOKEN")
    transport=Transport(token,installation=True)
    transport.require_write_access()
    store=RemoteStore(transport)
    row=store.get(key)
    policy.require(row is not None,"original intent not found")
    if resume:
        policy.require(row["state"] in ("SOURCE_READY","PUBLISHING","PUBLISHED"),"original intent is not source-ready")
    publisher=http.Publisher(http.HTTP(token),approval,None,installation_proof=transport)
    result=run(store,publisher,fetch.Actions(env.get("ACTIONS_READ_TOKEN")),row,Path.cwd(),env,approval)
    with a.output.open("x",encoding="utf-8") as out:
        json.dump(result["publication_receipt"],out,sort_keys=True)
    print("PUBLISHED_EXACT_READBACK",result["publication_receipt"]["tag"],result["publication_receipt"]["release_id"])


if __name__=="__main__":
    try:
        main()
    except (ValueError,KeyError,TypeError,OSError,RuntimeError) as exc:
        # No raw response, signed URL or credential in logs.
        raise SystemExit("PUBLICATION_BLOCKED: "+(str(exc)[:240] if isinstance(exc,(ValueError,http.HttpFailure)) else type(exc).__name__)) from None
