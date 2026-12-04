"""Protected metadata-only closeout; no release mutation entrypoint."""
from __future__ import annotations

import argparse
import json
import os
from pathlib import Path
import time

import release_closeout as closeout
import release_closeout_github as github
import release_publication_http as http
import release_version_plan as policy
from release_intent_http import Transport
from release_intent_remote_store import RemoteStore
from release_build_claim import validate
from release_plan import load_json


def context(env):
    policy.require(env.get("GITHUB_ACTIONS")=="true"
                   and env.get("GITHUB_EVENT_NAME")=="workflow_dispatch"
                   and env.get("GITHUB_REPOSITORY")=="vanishs/boxweave"
                   and env.get("GITHUB_REF")=="refs/heads/v1"
                   and env.get("GITHUB_REF_PROTECTED")=="true"
                   and env.get("GITHUB_WORKFLOW_REF")=="vanishs/boxweave/.github/workflows/v1-release-orchestration.yml@refs/heads/v1"
                   and env.get("GITHUB_JOB")=="closeout"
                   and env.get("BOXWEAVE_RELEASE_ROUTE")=="unified"
                   and env.get("BOXWEAVE_RELEASE_CLOSEOUT_ENABLED")=="true",
                   "protected closeout environment not enabled")


def run(store,api,key,budget=900):
    row=store.get(key)
    policy.require(row is not None and row["state"]=="PUBLISHED","original published intent not established")
    if "closeout" not in row:
        row=closeout.begin(store,api,row)
    deadline=time.monotonic()+budget
    while closeout.pending(row):
        old=row["revision"]
        row=closeout.advance(store,api,row)
        if row["revision"]==old:
            if time.monotonic()>=deadline:
                break
            time.sleep(min(15,max(0,deadline-time.monotonic())))
    return row


def delivery(row):
    """Summarize recorded evidence, not a fresh claim of installed readiness."""
    import release_publication as publication
    value=publication.validate_capsule(row)
    receipt=row["publication_receipt"]
    policy.require(row["state"]=="PUBLISHED"
                   and receipt["publication"]=="PUBLISHED_EXACT_READBACK"
                   and receipt["source"]==value["source"] and receipt["tag"]==value["tag"]
                   and receipt["seal_sha256"]==value["seal_sha256"]
                   and receipt["original_artifact_id"]==value["original_artifact_id"],
                   "publication receipt mismatch")
    status=row.get("closeout",{})
    return {"format":1,"intent_id":row["intent_id"],"tag":value["tag"],"source":value["source"],
            "release_id":receipt["release_id"],
            "public_url":"https://github.com/vanishs/boxweave/releases/tag/"+value["tag"],
            "publication":"PUBLISHED_EXACT_READBACK_RECORDED",
            "original_artifact_id":value["original_artifact_id"],"candidate_seal_sha256":value["seal_sha256"],
            "acceptance_sha256":value["acceptance_sha256"],
            "acceptance_run_id":value["approval"].get("acceptance_run_id"),
            "acceptance_attempt":value["approval"].get("acceptance_attempt"),
            "assets":receipt["assets"],
            "closeout_stage":status.get("stage","PENDING"),
            "stable_selector":"UNCHANGED_RC" if value["prerelease"] else
                ("PROMOTION_RECORDED" if status.get("stage")=="COMPLETE" else "NOT_CONFIRMED"),
            "metadata_pr":status.get("pr_number"),"metadata_merge":status.get("merged_source"),
            "host_deployment":"NOT_PERFORMED"}


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output",type=Path)
    args=parser.parse_args()
    context(os.environ)
    key=os.environ.get("BW_PUBLICATION_RESUME") or validate(load_json(os.environ["BW_BUILD_CLAIM"]))["intent_id"]
    policy.require(policy.DIGEST.fullmatch(key),"invalid closeout identity")
    token=os.environ["GH_TOKEN"]
    transport=Transport(token,installation=True)
    transport.require_write_access()
    publisher=http.Publisher(http.HTTP(token),None,None)
    row=run(RemoteStore(transport),github.CloseoutAPI(transport,publisher),key)
    result=delivery(row)
    if args.output:
        with args.output.open("x",encoding="utf-8") as out:
            json.dump(result,out,sort_keys=True)
    summary=os.environ.get("GITHUB_STEP_SUMMARY")
    if summary:
        with Path(summary).open("a",encoding="utf-8") as out:
            out.write("## Recorded release delivery\n\n"
                      f"Release: [{result['tag']}]({result['public_url']})\n\n"
                      f"Exact source: `{result['source']}`\n\n"
                      f"Original artifact ID: {result['original_artifact_id']}\n\n"
                      f"Acceptance SHA-256: `{result['acceptance_sha256']}`\n\n"
                      f"Metadata: {result['closeout_stage']}; selector: {result['stable_selector']}\n\n"
                      "No target host deployment or readiness claim.\n")
    if closeout.pending(row):
        raise SystemExit("PUBLISHED_METADATA_PENDING: resume original intent "+key)
    print("PUBLISHED_METADATA_COMPLETE",row["plan"]["tag"],key)


if __name__=="__main__":
    try:
        main()
    except (ValueError,KeyError,TypeError,OSError,RuntimeError) as exc:
        raise SystemExit("PUBLISHED_METADATA_NOT_CONFIRMED: "+(str(exc)[:240] if isinstance(exc,ValueError) else type(exc).__name__)) from None
