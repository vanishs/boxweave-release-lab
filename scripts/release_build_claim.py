"""Reserve the original prepared-source build before any build job is enabled."""
from __future__ import annotations

import json
import os
from pathlib import Path

import release_intent as intent
import release_version_plan as policy
from release_repository import PRODUCTION, Repository


def validate(claim):
    fields = {"format", "intent_id", "plan_sha256", "tag", "source", "dispatch_source",
              "run_id", "attempt"}
    policy.require(isinstance(claim, dict) and set(claim) == fields
                   and type(claim["format"]) is int and claim["format"] == 1,
                   "invalid build claim shape")
    for key in ("intent_id", "plan_sha256"):
        policy.require(isinstance(claim[key], str) and policy.DIGEST.fullmatch(claim[key]),
                       "invalid claim digest")
    for key in ("source", "dispatch_source"):
        policy.require(isinstance(claim[key], str) and policy.SHA.fullmatch(claim[key]),
                       "invalid claim source")
    policy.parse_tag(claim["tag"])
    policy.require(all(type(claim[k]) is int and claim[k] > 0 for k in ("run_id", "attempt")),
                   "invalid claim run identity")
    return claim


def bind(store, result, run_id, attempt, dispatch_source):
    """Persist once, before any candidate build. Recovery never grants rebuild."""
    policy.require(result.get("state") == "SOURCE_READY", "intent source not prepared")
    row = store.get(result["intent_id"])
    intent.validate_intent(row)
    policy.require(row["state"] == "SOURCE_READY"
                   and row["intent_id"] == result["intent_id"]
                   and row["plan_sha256"] == result["plan_sha256"]
                   and row["merged_source"] == result["prepared_source"]
                   and row["plan"]["tag"] == result["tag"], "prepared intent changed")
    old = row.get("candidate_build")
    proposed = validate({"format":1,"intent_id":row["intent_id"],"plan_sha256":row["plan_sha256"],
                         "tag":row["plan"]["tag"],"source":row["merged_source"],
                         "dispatch_source":dispatch_source,"run_id":run_id,"attempt":attempt})
    if old is not None:
        validate(old)
        policy.require(all(old[k] == proposed[k] for k in ("intent_id","plan_sha256","tag","source")),
                       "original build claim mismatch")
        return old, False
    updated = intent.transition(store,row,"SOURCE_READY",candidate_build=proposed)
    policy.require(store.get(row["intent_id"]) == updated, "build claim readback mismatch")
    return proposed, True


def artifact_name(claim, arch=None):
    validate(claim)
    policy.require(arch in (None,"amd64","arm64"),"invalid architecture")
    prefix = "v1-prepared-candidate" if arch is None else "v1-prepared-bin-"+arch
    return f"{prefix}-{claim['intent_id']}-{claim['run_id']}-{claim['attempt']}"


def build_context(claim, env, *, repository=PRODUCTION):
    validate(claim)
    policy.require(isinstance(repository, Repository), "invalid build repository")
    if repository.isolated:
        policy.require(env.get("GITHUB_REPOSITORY_ID") == str(repository.id)
                       and env.get("GITHUB_WORKFLOW_REF") == repository.name + "/.github/workflows/isolated-prepared-candidate.yml@refs/heads/v1",
                       "wrong isolated build workflow or repository ID")
    policy.require(env.get("GITHUB_ACTIONS") == "true"
                   and env.get("GITHUB_EVENT_NAME") == "workflow_dispatch"
                   and env.get("GITHUB_REPOSITORY") == repository.name
                   and env.get("GITHUB_REF") == "refs/heads/v1"
                   and env.get("GITHUB_REF_PROTECTED") == "true"
                   and env.get("GITHUB_SHA") == claim["dispatch_source"]
                   and env.get("GITHUB_RUN_ID") == str(claim["run_id"])
                   and env.get("GITHUB_RUN_ATTEMPT") == str(claim["attempt"]),
                   "not the original reserved build invocation")


def write_outputs(result, claim=None, new=False):
    path = os.environ.get("GITHUB_OUTPUT")
    if not path:
        return
    state = result.get("state")
    policy.require(state in ("SOURCE_READY","NO_RELEASE","REVIEW","BLOCKED",
                             "PLANNED","BRANCH_PENDING","BRANCH_READY","PR_PENDING","PR_READY","MERGE_PENDING"),
                   "invalid preparation output")
    values = {"state":state}
    if claim is not None:
        validate(claim)
        values.update(claim=json.dumps(claim,sort_keys=True,separators=(",",":")),
                      build_new="true" if new else "false",
                      source=claim["source"],tag=claim["tag"],
                      artifact_name=artifact_name(claim),
                      amd64_name=artifact_name(claim,"amd64"),
                      arm64_name=artifact_name(claim,"arm64"))
    with Path(path).open("a",encoding="utf-8") as f:
        for name,value in values.items():
            policy.require("\n" not in value and "\r" not in value,"invalid output value")
            f.write(name+"="+value+"\n")
