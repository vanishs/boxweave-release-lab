"""Bind the original verified package seal before native acceptance.

Only a trusted serialized journal writer can bind. All readers independently
verify the candidate and compare to the durable original digest.
"""
from __future__ import annotations

import os

import release_intent as intent
import release_build_claim as claims
import release_version_plan as policy


def bind(store, claim, digest):
    claims.validate(claim)
    policy.require(isinstance(digest,str) and policy.DIGEST.fullmatch(digest),"invalid original seal digest")
    row=store.get(claim["intent_id"])
    intent.validate_intent(row)
    policy.require(row["state"]=="SOURCE_READY" and row.get("candidate_build")==claim,
                   "seal journal claim mismatch")
    old=row.get("candidate_seal_sha256")
    if old is not None:
        policy.require(old==digest,"original journal candidate seal changed")
        return row
    result=intent.transition(store,row,"SOURCE_READY",candidate_seal_sha256=digest)
    policy.require(store.get(claim["intent_id"])==result,"seal journal readback mismatch")
    return result


def verify(seal,digest):
    policy.require(isinstance(digest,str) and policy.DIGEST.fullmatch(digest)
                   and policy.fingerprint(seal)==digest,"original journal candidate seal changed")


def main():
    from release_plan import load_json
    from release_intent_http import Transport
    from release_intent_remote_store import RemoteStore
    env=os.environ
    policy.require(env.get("GITHUB_ACTIONS")=="true"
                   and env.get("GITHUB_EVENT_NAME")=="workflow_dispatch"
                   and env.get("GITHUB_REPOSITORY")=="vanishs/boxweave"
                   and env.get("GITHUB_REF")=="refs/heads/v1"
                   and env.get("GITHUB_REF_PROTECTED")=="true"
                   and env.get("GITHUB_WORKFLOW_REF")=="vanishs/boxweave/.github/workflows/v1-release-orchestration.yml@refs/heads/v1"
                   and env.get("GITHUB_JOB")=="candidate-bind"
                   and env.get("BOXWEAVE_RELEASE_ROUTE")=="unified"
                   and env.get("BOXWEAVE_RELEASE_PREPARATION_ENABLED")=="true",
                   "protected seal writer not enabled")
    claim=claims.validate(load_json(env["BW_BUILD_CLAIM"]))
    transport=Transport(env["GH_TOKEN"],installation=True)
    transport.require_write_access()
    bind(RemoteStore(transport),claim,env["BW_CANDIDATE_SEAL_SHA256"])
    print("ORIGINAL_CANDIDATE_SEAL_BOUND",claim["intent_id"])


if __name__=="__main__":
    main()
