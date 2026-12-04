"""Trusted release preparation: separate capture from remote write authority.

This stage stops at the exact prepared source. It cannot publish or upload
release assets. The enabling configuration must remain disabled until isolated
GitHub authorization and cancellation/merge tests have passed.
"""
from __future__ import annotations

import argparse
import json
import os
from pathlib import Path
import subprocess
import time

import release_intent as intent
import release_closeout as closeout
import release_build_claim as build_claim
import release_plan as planner
import release_version_plan as policy
from release_intent_github import GithubIntentAPI
from release_intent_http import Transport, RequestFailed
from release_intent_remote_store import RemoteStore

MAX_BUNDLE = 64 * 1024 * 1024
TERMINAL = {"SOURCE_READY", "NO_RELEASE", "BLOCKED", "PUBLISHING", "PUBLISHED", "RETIRED"}


def bounded_json(path):
    with path.open("rb") as f:
        raw = f.read(MAX_BUNDLE + 1)
    policy.require(len(raw) <= MAX_BUNDLE, "oversized preparation input")
    return planner.load_json(raw)


def workflow_context(env, root):
    policy.require(env.get("GITHUB_ACTIONS") == "true"
                   and env.get("GITHUB_EVENT_NAME") == "workflow_dispatch"
                   and env.get("GITHUB_REPOSITORY") == planner.REPO
                   and env.get("GITHUB_REF") == "refs/heads/v1"
                   and env.get("GITHUB_REF_PROTECTED") == "true",
                   "requires explicit protected v1 workflow dispatch")
    source = env.get("GITHUB_SHA", "")
    policy.require(policy.SHA.fullmatch(source)
                   and planner.run_git(root, "rev-parse", "HEAD") == source,
                   "workflow checkout identity mismatch")
    run_id = env.get("GITHUB_RUN_ID", "")
    actor = env.get("GITHUB_ACTOR", "")
    policy.require(run_id.isdecimal() and int(run_id) > 0 and bool(actor), "missing workflow invocation")
    return source, int(run_id), actor


def capture_bundle(root, source, run_id, channel, reviews):
    records = {}
    audit = planner.plan(root, source, planner.Github(), [], channel, reviews,
                         public_audit=True, capture_record=records)
    return {"format": 1, "run_id": run_id, "source": source, "channel": channel,
            "captures": records, "audit": audit, "reviews": reviews}


def plan_from_bundle(root, source, run_id, channel, bundle, api, reservations):
    policy.require(bundle.get("format") == 1 and bundle.get("run_id") == run_id
                   and bundle.get("source") == source and bundle.get("channel") == channel,
                   "capture bundle invocation mismatch")
    captures = bundle.get("captures")
    policy.require(isinstance(captures, dict), "missing source capture bundle")

    def existing_capture(_root, sha):
        policy.require(sha in captures, "authenticated baseline differs from capture; replan")
        return captures[sha]

    # The public audit verdict is never used as authority. Re-evaluate using
    # actual draft-visible inventory, exact refs, manifests, path delta and reviews.
    return planner.plan(root, source, api, reservations, channel,
                        bundle.get("reviews"), capture_source=existing_capture)


def original(store, run_id, resume_id, channel):
    _, data = store.read()
    rows = list(data["intents"].values())
    pending = [row for row in rows if row["state"] not in {"NO_RELEASE","BLOCKED","PUBLISHED","RETIRED"}
               or closeout.pending(row)
               or (row["state"]=="BLOCKED" and row.get("blocked_from")!="PLANNED")]
    if resume_id:
        policy.require(policy.DIGEST.fullmatch(resume_id), "invalid resume identity")
        row = data["intents"].get(resume_id)
        policy.require(row is not None, "unknown original intent")
        policy.require(not any(x["intent_id"]!=resume_id for x in pending),"another intent is pending; resume its original identity")
        return row
    matches = [row for row in rows if row["run_id"] == run_id]
    policy.require(len(matches) <= 1, "ambiguous original invocation")
    if matches:
        policy.require(not any(x["intent_id"]!=matches[0]["intent_id"] for x in pending),"another intent is pending; resume its original identity")
        return matches[0]
    # SOURCE_READY remains a live release reservation until P4 records
    # final publication or an explicitly reviewed retirement.
    # One active preparation across channels: do not admit a competing intent.
    policy.require(not pending, "another intent is pending; resume its original identity")
    return None


def prepare(root, source, run_id, actor, channel, store, api, inventory_api,
            bundle=None, resume_id=None, wait_seconds=900):
    row = original(store, run_id, resume_id, channel)
    if row is None:
        policy.require(bundle is not None, "missing read-only capture bundle")
        plan = plan_from_bundle(root, source, run_id, channel, bundle, inventory_api,
                                store.reserved_tags())
        if plan.get("status") == "review":
            return {"state": "REVIEW", "plan": plan}
        if plan.get("tag"):
            _,data=store.read()
            predecessors=sorted(x["intent_id"] for x in data["intents"].values()
                                if x["state"]=="RETIRED" and x["plan"].get("tag")==plan["tag"])
            if predecessors:
                plan={**plan,"retired_predecessors":predecessors}
        row = intent.admit(store, plan, run_id=run_id, actor=actor)
    else:
        policy.require(row["state"] not in ("PUBLISHING","PUBLISHED","RETIRED"), "resume original publication via publication reconciliation")
        policy.require(row["plan"].get("channel", channel) == channel,
                       "resume channel does not match original intent")
    # Reconcile the original record after cancellation/lost replies. A completed
    # source must still match current v1 before downstream handoff.
    if resume_id and row["state"]=="BLOCKED" and row.get("reason")=="Required quality-gate failed":
        row=intent.recover_failed_check(store,api,row)
    deadline = time.monotonic() + wait_seconds
    while row["state"] not in TERMINAL:
        previous = row["revision"]
        row = intent.advance(store, api, row)
        if row["revision"] == previous:
            if time.monotonic() >= deadline:
                break
            time.sleep(min(15, max(0, deadline-time.monotonic())))
    if row["state"] == "SOURCE_READY":
        policy.require(api.protected_head() == row["merged_source"],
                       "prepared source no longer current; reconcile original")
    return {"state": row["state"], "intent_id": row["intent_id"],
            "revision": row["revision"], "source": row["source"],
            "prepared_source": row.get("merged_source"), "tag": row["plan"].get("tag"),
            "plan_sha256": row["plan_sha256"]}


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("stage", choices=("capture", "prepare"))
    p.add_argument("--root", type=Path, default=Path(__file__).resolve().parent.parent)
    p.add_argument("--channel", choices=("stable", "rc"), default="stable")
    p.add_argument("--bundle", type=Path, required=True)
    p.add_argument("--reviews", type=Path)
    p.add_argument("--resume", default="")
    args = p.parse_args()
    try:
        source, run_id, actor = workflow_context(os.environ, args.root)
        if args.stage == "capture":
            policy.require(not os.environ.get("GH_TOKEN") and not os.environ.get("GITHUB_TOKEN"),
                           "capture must not receive GitHub tokens")
            reviews = bounded_json(args.reviews) if args.reviews else {}
            bundle = capture_bundle(args.root, source, run_id, args.channel, reviews)
            raw = policy.json_bytes(bundle)
            policy.require(len(raw) <= MAX_BUNDLE, "capture bundle too large")
            args.bundle.write_bytes(raw)
            print("CAPTURE_ONLY", bundle["audit"]["advisory_status"])
            return 0
        policy.require(os.environ.get("BOXWEAVE_RELEASE_ROUTE") == "unified"
                       and os.environ.get("BOXWEAVE_RELEASE_PREPARATION_ENABLED") == "true",
                       "remote preparation not enabled")
        policy.require(os.environ.get("GITHUB_WORKFLOW_REF") ==
                       "vanishs/boxweave/.github/workflows/v1-release-orchestration.yml@refs/heads/v1"
                       and os.environ.get("GITHUB_JOB")=="prepare","not the protected preparation job")
        token = os.environ.get("GH_TOKEN")
        transport = Transport(token,installation=True)
        transport.require_write_access()
        store = RemoteStore(transport)
        result = prepare(args.root, source, run_id, actor, args.channel,
                         store, GithubIntentAPI(transport), planner.Github(token,installation_proof=transport),
                         bounded_json(args.bundle) if args.bundle.is_file() else None, args.resume)
        if result["state"] == "SOURCE_READY":
            attempt = os.environ.get("GITHUB_RUN_ATTEMPT","")
            policy.require(attempt.isdecimal() and int(attempt)>0,"missing run attempt")
            claim,new = build_claim.bind(store,result,run_id,int(attempt),source)
            build_claim.write_outputs(result,claim,new)
            result.update(build_claim=claim,build_new=new)
        else:
            build_claim.write_outputs(result)
        print(json.dumps(result, sort_keys=True))
        return 0 if result["state"] in ("SOURCE_READY", "NO_RELEASE") else 2
    except (ValueError, OSError, TypeError, KeyError, AttributeError, RuntimeError,
            subprocess.SubprocessError) as exc:
        # Never print arbitrary HTTP bodies, token values or captured source logs.
        print(json.dumps({"state": "BLOCKED", "reason": str(exc)[:200] if isinstance(exc, (ValueError, RequestFailed))
                          else type(exc).__name__}))
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
