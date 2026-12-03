#!/usr/bin/env python3
"""Durable release-intent and protected version PR controller.

No release upload, tag publication or branch-protection changes. A storage
adapter must implement compare-and-swap; the GitHub adapter is a later boundary.
"""
from __future__ import annotations

import copy
import hashlib

import release_version_plan as policy
from release_repository import PRODUCTION, Repository, require_plan

FORMAT = 1
STATES = ("PLANNED", "BRANCH_PENDING", "BRANCH_READY", "PR_PENDING", "PR_READY",
          "MERGE_PENDING", "SOURCE_READY", "NO_RELEASE", "BLOCKED", "PUBLISHING", "PUBLISHED", "RETIRED")
CHECK_APP = 15368
# Journal events are append-only; identities cannot be redefined by facts.
FACTS = {"branch_sha","pr_number","merged_source","reason","blocked_from",
         "candidate_build","candidate_seal_sha256","publication","publication_sha256",
         "publication_stage","release_id","publication_receipt","closeout","retirement"}
IMMUTABLE_FACTS = FACTS - {"reason","blocked_from","publication_stage","closeout"}
EDGES = {
    "PLANNED":{"BRANCH_PENDING","SOURCE_READY","BLOCKED"},
    "BRANCH_PENDING":{"BRANCH_READY","BLOCKED"},
    "BRANCH_READY":{"PR_PENDING","BLOCKED"},
    "PR_PENDING":{"PR_READY","BLOCKED"},
    "PR_READY":{"MERGE_PENDING","BLOCKED"},
    "MERGE_PENDING":{"SOURCE_READY","BLOCKED"},
    "SOURCE_READY":{"SOURCE_READY","PUBLISHING"},
    "PUBLISHING":{"PUBLISHING","PUBLISHED"},
    "PUBLISHED":{"PUBLISHED"},
    "BLOCKED":{"PR_READY"},
    "NO_RELEASE":set(),
    "RETIRED":set(),
}
for _state in ("PLANNED","BRANCH_PENDING","BRANCH_READY","PR_PENDING","PR_READY","MERGE_PENDING","SOURCE_READY","BLOCKED"):
    EDGES[_state].add("RETIRED")
PUBLICATION_STAGES = ("TAG_PENDING","DRAFT_PENDING","UPLOAD_PENDING","VISIBILITY_PENDING","PUBLISHED")


def digest(value):
    return hashlib.sha256(policy.json_bytes(value)).hexdigest()


def new_intent(plan, *, run_id, actor):
    policy.require(type(run_id) is int and run_id > 0 and isinstance(actor, str) and actor,
                   "missing invocation identity")
    policy.require(plan.get("status") in ("proposed", "no_release")
                   and plan.get("inventory_scope") == "authenticated", "not an actionable plan")
    if "repository_identity" in plan:
        r=plan["repository_identity"]
        policy.require(r==Repository(r["name"],r["id"],r["isolated"]).plan_identity(),
                       "invalid plan repository identity")
    source = plan.get("candidate_source", "")
    policy.require(policy.SHA.fullmatch(source), "invalid source")
    intent = {"format": FORMAT, "run_id": run_id, "actor": actor,
              "source": source, "plan": copy.deepcopy(plan), "plan_sha256": digest(plan)}
    if plan["status"] == "no_release":
        state = "NO_RELEASE"
        key = digest({"source": source, "status": "no_release", "plan_sha256": intent["plan_sha256"]})
    else:
        tag = plan.get("tag")
        core, rc = policy.parse_tag(tag)
        policy.require(plan.get("version") == policy.core_tag(core)[1:]
                       and plan.get("channel") == ("rc" if rc else "stable")
                       and plan.get("binary_version") == tag[1:], "inconsistent version plan")
        policy.require(type(plan.get("version_change")) is bool, "missing version-change decision")
        spec = plan.get("version_pr")
        if plan["version_change"]:
            policy.require(spec == {"base": "v1", "expected_base_sha": source,
                                    "files": {"VERSION": plan["version"] + "\n"}}, "unexpected version PR files")
        else:
            policy.require(spec is None, "unexpected version PR")
        state = "PLANNED"
        key = digest({"source": source, "tag": tag, "plan_sha256": intent["plan_sha256"]})
    return {**intent, "intent_id": key, "state": state, "revision": 0,
            "branch": "release-intent/" + key, "history": []}


def validate_intent(record):
    policy.require(record.get("format") == FORMAT and record.get("state") in STATES
                   and type(record.get("revision")) is int and record["revision"] >= 0,
                   "invalid intent state")
    original = new_intent(record["plan"], run_id=record["run_id"], actor=record["actor"])
    for key in ("source", "plan_sha256", "intent_id", "branch"):
        policy.require(record.get(key) == original[key], "intent identity mismatch")
    history = record.get("history")
    policy.require(isinstance(history, list) and len(history) == record["revision"],
                   "invalid intent history")
    replay = original
    for event in history:
        policy.require(isinstance(event,dict) and event.get("revision")==replay["revision"]+1,
                       "invalid intent history revision")
        facts = {k:v for k,v in event.items() if k not in ("revision","state")}
        replay = apply_event(replay,event.get("state"),facts)
    policy.require(replay==record,"intent history does not reconstruct record")
    return record


def apply_event(record,state,facts):
    policy.require(state in EDGES[record["state"]] and set(facts)<=FACTS,
                   "invalid intent transition or facts")
    for key in IMMUTABLE_FACTS & facts.keys() & record.keys():
        policy.require(facts[key]==record[key],"immutable intent fact changed: "+key)
    updated={**record,**facts,"state":state,"revision":record["revision"]+1}
    if state=="RETIRED":
        r=facts.get("retirement",{})
        policy.require(set(facts)=={"retirement"} and "publication" not in record
                       and r.get("intent_id")==record["intent_id"]
                       and r.get("prior_revision")==record["revision"]
                       and r.get("tag")==record["plan"]["tag"]
                       and r.get("no_tag_or_release") is True
                       and r.get("original_run_settled") is True
                       and r.get("original_pr_settled") is True
                       and policy.SHA.fullmatch(r.get("observed_head",""))
                       and policy.DIGEST.fullmatch(r.get("review_sha256",""))
                       and digest(r.get("review"))==r["review_sha256"]
                       and r["review"].get("intent_id")==record["intent_id"]
                       and r["review"].get("revision")==record["revision"],
                       "invalid reviewed retirement")
    else:
        policy.require("retirement" not in facts,"retirement requires terminal state")
    if state=="SOURCE_READY":
        policy.require(policy.SHA.fullmatch(updated.get("merged_source","")),"missing prepared source")
        if record["state"]=="PLANNED":
            policy.require(not record["plan"]["version_change"] and updated["merged_source"]==record["source"],
                           "version PR cannot be skipped")
    if "branch_sha" in updated:
        policy.require(policy.SHA.fullmatch(updated["branch_sha"]),"invalid original branch SHA")
    if "pr_number" in updated:
        policy.require(type(updated["pr_number"]) is int and updated["pr_number"]>0,"invalid original PR identity")
    if "candidate_build" in updated:
        from release_build_claim import validate
        claim=validate(updated["candidate_build"])
        policy.require(claim["intent_id"]==updated["intent_id"] and claim["plan_sha256"]==updated["plan_sha256"]
                       and claim["source"]==updated["merged_source"] and claim["tag"]==updated["plan"]["tag"],
                       "candidate build identity changed")
    if "candidate_seal_sha256" in updated:
        policy.require("candidate_build" in updated and policy.DIGEST.fullmatch(updated["candidate_seal_sha256"]),
                       "invalid candidate seal binding")
    if state in ("PUBLISHING","PUBLISHED"):
        stage=updated.get("publication_stage")
        old=record.get("publication_stage")
        policy.require(stage in PUBLICATION_STAGES and
                       (stage=="TAG_PENDING" if old is None else
                        PUBLICATION_STAGES.index(stage) in (PUBLICATION_STAGES.index(old),PUBLICATION_STAGES.index(old)+1)),
                       "invalid publication stage transition")
        policy.require((state=="PUBLISHED")== (stage=="PUBLISHED"),"publication state/stage mismatch")
        value=updated.get("publication")
        policy.require(isinstance(value,dict) and digest(value)==updated.get("publication_sha256")
                       and value.get("intent_id")==updated["intent_id"]
                       and value.get("source")==updated["merged_source"] and value.get("tag")==updated["plan"]["tag"],
                       "publication identity mismatch")
        if "candidate_seal_sha256" in updated:
            policy.require(value.get("seal_sha256")==updated["candidate_seal_sha256"],"publication seal changed")
        if PUBLICATION_STAGES.index(stage)>=PUBLICATION_STAGES.index("UPLOAD_PENDING"):
            policy.require(type(updated.get("release_id")) is int and updated["release_id"]>0,"missing original release ID")
        if state=="PUBLISHED":
            policy.require(updated.get("publication_receipt",{}).get("release_id")==updated.get("release_id"),
                           "published receipt identity mismatch")
    if "closeout" in facts:
        policy.require(state=="PUBLISHED","metadata cannot precede publication")
        prior=record.get("closeout")
        current=facts["closeout"]
        policy.require(current.get("stage") in ("BRANCH_PENDING","PR_PENDING","MERGE_PENDING","COMPLETE"),
                       "invalid closeout stage")
        if prior:
            policy.require(prior["stage"]!="COMPLETE","completed closeout is immutable")
            if current.get("generation")==prior.get("generation"):
                policy.require(all(current.get(k)==prior.get(k) for k in ("base","branch","key","files","before")),
                               "metadata generation identity changed")
                for key in ("branch_sha","pr_number","merged_source"):
                    if key in prior:
                        policy.require(current.get(key)==prior[key],"original closeout identity changed")
                valid={"BRANCH_PENDING":{"PR_PENDING","COMPLETE"},
                       "PR_PENDING":{"MERGE_PENDING","COMPLETE"},
                       "MERGE_PENDING":{"COMPLETE"}}
                policy.require(current["stage"] in valid[prior["stage"]],"invalid closeout transition")
            else:
                policy.require(current.get("generation")==prior.get("generation",0)+1
                               and current["stage"]=="BRANCH_PENDING","invalid closeout generation")
    updated["history"]=[*record["history"],{"revision":updated["revision"],"state":state,**facts}]
    return updated


def validate_successor(old,updated):
    validate_intent(old)
    validate_intent(updated)
    policy.require(updated["revision"]==old["revision"]+1
                   and updated["history"][:-1]==old["history"]
                   and all(updated[k]==old[k] for k in ("intent_id","source","plan","plan_sha256","run_id","actor","branch")),
                   "journal transition changed original history")
    return updated


def transition(store, record, state, **facts):
    updated=apply_event(record,state,facts)
    store.cas(record["intent_id"],record["revision"],updated)
    return updated


def admit(store, plan, *, run_id, actor):
    """An atomic store must reserve the tag across distinct intents."""
    proposed = new_intent(plan, run_id=run_id, actor=actor)
    existing = store.create_or_get(proposed)
    validate_intent(existing)
    policy.require(existing["intent_id"] == proposed["intent_id"], "another intent owns the tag")
    return existing


def check_quality(checks, head):
    """Only genuine completed exact-head GitHub Actions required check."""
    policy.require(isinstance(checks, list), "missing required check inventory")
    matches = [c for c in checks if c.get("name") == "quality-gate"
               and c.get("head_sha") == head and c.get("app", {}).get("id") == CHECK_APP]
    if not matches:
        return "waiting"
    # Do not select an older successful retry while a later check is running.
    policy.require(all(type(c.get("id")) is int for c in matches), "invalid check identity")
    newest = max(matches, key=lambda c: c["id"])
    if newest.get("status") != "completed":
        return "waiting"
    return "passed" if newest.get("conclusion") == "success" else "failed"


def check_pr(pr, record, head):
    policy.require(isinstance(pr, dict) and type(pr.get("number")) is int
                   and pr["number"] > 0 and pr.get("head_ref") == record["branch"]
                   and pr.get("head_sha") == head and pr.get("base_ref") == "v1"
                   and pr.get("repository") == record["plan"].get("repository_identity",PRODUCTION.plan_identity())["name"]
                   and pr.get("intent_id") == record["intent_id"],
                   "foreign or changed version PR")
    return pr


def exact_merge(api, record, pr):
    merge = pr.get("merge_commit_sha")
    policy.require(pr.get("merged") is True and isinstance(merge, str) and policy.SHA.fullmatch(merge),
                   "merge result unverified")
    policy.require(api.protected_head() == merge, "v1 advanced after merge; replan required")
    policy.require(api.verify_version_commit(record["source"], merge, record["plan"]["version"], branch=record["branch_sha"]),
                   "merged source contains unexpected changes")
    return merge


def advance(store, api, record):
    """Advance at most one durable stage. No replay of unobserved effects.

    API contracts: read_branch/read_pr return None only for authoritative absence.
    Mutations must return without implying success; all results read back. The
    store serializes each intent and reserves its tag across intents.
    """
    validate_intent(record)
    target=getattr(api,"repository",PRODUCTION)
    if isinstance(target,Repository):
        require_plan(record["plan"],target)
    state = record["state"]
    if state in ("NO_RELEASE", "SOURCE_READY", "BLOCKED", "PUBLISHING", "PUBLISHED", "RETIRED"):
        return record
    # An already merged PR must be reconciled before checking old base head.
    if state == "MERGE_PENDING":
        pr = check_pr(api.read_pr(record["branch"]), record, record["branch_sha"])
        policy.require(pr["number"] == record["pr_number"], "merge PR identity changed")
        if pr.get("merged") is True:
            return transition(store, record, "SOURCE_READY", merged_source=exact_merge(api, record, pr))
    if api.protected_head() != record["source"]:
        return transition(store, record, "BLOCKED", reason="Protected v1 head changed; review original effects", blocked_from=state)
    if state == "PLANNED":
        if not record["plan"]["version_change"]:
            policy.require(api.read_version(record["source"]) == record["plan"]["version"],
                           "VERSION does not match proposal")
            return transition(store, record, "SOURCE_READY", merged_source=record["source"])
        return transition(store, record, "BRANCH_PENDING")
    if state == "BRANCH_PENDING":
        observed = api.read_branch(record["branch"])
        if observed is None:
            api.create_version_branch(record["branch"], record["source"], record["plan"]["version"])
            observed = api.read_branch(record["branch"])
        policy.require(isinstance(observed, str) and policy.SHA.fullmatch(observed)
                       and api.verify_version_commit(record["source"], observed, record["plan"]["version"]),
                       "branch contains unexpected changes")
        return transition(store, record, "BRANCH_READY", branch_sha=observed)
    if state == "BRANCH_READY":
        return transition(store, record, "PR_PENDING")
    if state == "PR_PENDING":
        pr = api.read_pr(record["branch"])
        if pr is None:
            api.create_pr(record["branch"], record["branch_sha"], record["intent_id"])
            pr = api.read_pr(record["branch"])
        check_pr(pr, record, record["branch_sha"])
        policy.require(pr.get("state") == "open" and not pr.get("merged")
                       and pr.get("base_sha")==record["source"],"version PR not open or base changed")
        return transition(store, record, "PR_READY", pr_number=pr["number"])
    if state in ("PR_READY", "MERGE_PENDING"):
        policy.require(api.verify_version_commit(record["source"],record["branch_sha"],record["plan"]["version"]),
                       "version branch differs from original plan")
        pr = check_pr(api.read_pr(record["branch"]), record, record["branch_sha"])
        policy.require(pr.get("number") == record["pr_number"] and pr.get("state") == "open"
                       and pr.get("base_sha") == record["source"], "PR changed or base drifted")
        check = check_quality(api.check_runs(record["branch_sha"]), record["branch_sha"])
        if check == "failed":
            return transition(store, record, "BLOCKED", reason="Required quality-gate failed", blocked_from=state)
        if check != "passed" or pr.get("mergeable") is not True or pr.get("merge_state") != "clean":
            return record
        if state == "PR_READY":
            return transition(store, record, "MERGE_PENDING")
        # Normal protected merge with explicit expected head SHA, no bypass.
        policy.require(api.protected_head()==record["source"],"protected base changed before merge")
        api.merge_pr(record["pr_number"], expected_head=record["branch_sha"])
        pr = check_pr(api.read_pr(record["branch"]), record, record["branch_sha"])
        return transition(store, record, "SOURCE_READY", merged_source=exact_merge(api, record, pr))
    raise ValueError("unsupported intent state")

def recover_failed_check(store,api,row):
    validate_intent(row)
    policy.require(row["state"]=="BLOCKED" and row.get("reason")=="Required quality-gate failed",
                   "blocked intent requires reviewed recovery")
    policy.require(api.protected_head()==row["source"]
                   and api.verify_version_commit(row["source"],row["branch_sha"],row["plan"]["version"]),
                   "original version source changed")
    pr=check_pr(api.read_pr(row["branch"]),row,row["branch_sha"])
    policy.require(pr["number"]==row["pr_number"] and pr["state"]=="open" and not pr["merged"]
                   and pr["base_sha"]==row["source"],"original blocked PR changed")
    if check_quality(api.check_runs(row["branch_sha"]),row["branch_sha"])!="passed":
        return row
    return transition(store,row,"PR_READY")
