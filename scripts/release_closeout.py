"""Post-publication stable distribution metadata, separate from publication.

All external effects use the original durable intent and ordinary protected PR.
A metadata failure never changes the PUBLISHED state or republishes assets.
"""
from __future__ import annotations

import release_intent as intents
import release_publication as publication
import release_version_plan as policy
from release_repository import PRODUCTION, Repository

SELECTOR = "V1_PUBLISHED_RELEASE"
CURRENT = "CURRENT_STABLE_RELEASE.md"
STAGES = ("BRANCH_PENDING", "PR_PENDING", "MERGE_PENDING", "COMPLETE")


def target(api):
    repo=getattr(api,"repository",PRODUCTION)
    return repo if isinstance(repo,Repository) else PRODUCTION


def render(row, *, repository=PRODUCTION):
    value = publication.validate_capsule(row,repository=repository)
    receipt = row["publication_receipt"]
    policy.require(row["state"] == "PUBLISHED"
                   and receipt["publication"] == "PUBLISHED_EXACT_READBACK"
                   and receipt["tag"] == value["tag"]
                   and receipt["source"] == value["source"]
                   and receipt["seal_sha256"] == value["seal_sha256"]
                   and receipt["original_artifact_id"] == value["original_artifact_id"]
                   and {k: {x: v[x] for x in ("size", "sha256")} for k,v in receipt["assets"].items()} == value["files"],
                   "published receipt mismatch")
    tag = value["tag"]
    _,rc = policy.parse_tag(tag)
    policy.require(not rc, "RC cannot change stable metadata")
    url = "https://github.com/"+repository.name
    lines = ["# Current stable distribution", "",
             f"Verified public release: [{tag}]({url}/releases/tag/{tag}).",
             f"Release ID: {receipt['release_id']}.",
             f"Exact released source: [`{value['source']}`]({url}/commit/{value['source']}).",
             f"Default selector: [V1_PUBLISHED_RELEASE]({SELECTOR}).",
             "", "The stable selector and released binary version are distinct from the planned VERSION.",
             "Publication and selector promotion do not certify any installed host.",
             "Use the matching release installation and forward-only upgrade instructions.",
             "", "## Verified release files", "",
             "| Asset | SHA-256 |", "| --- | --- |"]
    for name,asset in sorted(receipt["assets"].items()):
        lines.append(f"| [{name}]({url}/releases/download/{tag}/{name}) | `{asset['sha256']}` |")
    lines += ["", f"Original candidate artifact: {receipt['original_artifact_id']}.",
              f"Publication intent: `{row['intent_id']}`.",
              "", "For current installation eligibility and limitations, see [installation](docs/getting-started/MANUAL_INSTALL.md).",
              "For versioning and historical evidence, see [versioning](docs/process/VERSIONING.md) and [status](docs/STATUS.md).", ""]
    if repository.isolated:
        lines[0] = "# Isolated release acceptance fixture — not a production distribution"
        lines.insert(2,"Test evidence only. Do not install this fixture as a production release.")
    return {SELECTOR: tag+"\n", CURRENT: "\n".join(lines)}


def selector_ok(old, tag):
    policy.require(isinstance(old,str) and old.endswith("\n"),"invalid stable selector")
    if old == "UNPUBLISHED\n":
        return
    before,rc = policy.parse_tag(old[:-1])
    after,new_rc = policy.parse_tag(tag)
    policy.require(not rc and not new_rc and before <= after,"selector would downgrade or select RC")


def metadata(row, api, base, generation):
    files = render(row,repository=target(api))
    tag = row["publication"]["tag"]
    policy.require(api.latest_id() == row["publication_receipt"]["release_id"],
                   "stable release is not current Latest; review closeout")
    policy.require(api.is_ancestor(row["merged_source"],base),"released source not ancestor of metadata base")
    old = api.read_files(base)
    selector_ok(old[SELECTOR],tag)
    key = policy.fingerprint({"intent":row["intent_id"],"base":base,"generation":generation,"files":files})
    return {"format":1,"base":base,"generation":generation,"branch":"release-intent/"+key,
            "key":key,"files":files,"before":old}


def begin(store, api, row):
    policy.require(store.get(row["intent_id"]) == row and row["state"] == "PUBLISHED"
                   and "closeout" not in row,"invalid original closeout admission")
    api.verify_publication(row)
    _,rc = policy.parse_tag(row["publication"]["tag"])
    if rc:
        return intents.transition(store,row,"PUBLISHED",closeout={"format":1,"stage":"COMPLETE","scope":"RC_NO_STABLE_MUTATION"})
    base = api.protected_head()
    spec = metadata(row,api,base,1)
    return intents.transition(store,row,"PUBLISHED",closeout={**spec,"stage":"BRANCH_PENDING"})


def pending(row):
    return row["state"] == "PUBLISHED" and row.get("closeout",{}).get("stage") != "COMPLETE"


def update(store,row,**facts):
    return intents.transition(store,row,"PUBLISHED",closeout={**row["closeout"],**facts})


def advance(store, api, row):
    policy.require(store.get(row["intent_id"]) == row and row["state"] == "PUBLISHED","stale closeout record")
    spec = row["closeout"]
    stage = spec["stage"]
    policy.require(stage in STAGES,"invalid closeout stage")
    if stage == "COMPLETE":
        return row
    api.verify_publication(row)
    policy.require(spec["files"] == render(row,repository=target(api)) and spec["key"] == policy.fingerprint(
        {"intent":row["intent_id"],"base":spec["base"],"generation":spec["generation"],"files":spec["files"]})
        and spec["branch"] == "release-intent/"+spec["key"],"metadata intent changed")
    policy.require(api.latest_id() == row["publication_receipt"]["release_id"],"stable Latest changed")
    head = api.protected_head()
    pr = api.read_pr(spec["branch"])
    if pr is not None:
        policy.require(pr["head_ref"]==spec["branch"] and pr["base_ref"]=="v1"
                       and pr["intent_id"]==spec["key"] and pr["repository"]==target(api).name,
                       "foreign metadata PR identity")
    # A completed merge can be reconciled even after the branch has advanced.
    if pr is not None and pr["merged"]:
        policy.require(stage == "MERGE_PENDING" and pr["number"] == spec["pr_number"]
                       and pr["head_sha"] == spec["branch_sha"],"unexpected metadata merge")
        merge = pr["merge_commit_sha"]
        policy.require(api.verify_commit(spec["base"],merge,spec["files"],spec["branch_sha"])
                       and api.is_ancestor(merge,head) and api.read_files(head) == spec["files"]
                       and api.public_files() == spec["files"],"metadata merge/public readback mismatch")
        return update(store,row,stage="COMPLETE",merged_source=merge,observed_head=head)
    if pr is not None and pr["state"]=="closed" and not pr["merged"]:
        policy.require(stage in ("PR_PENDING","MERGE_PENDING")
                       and pr["head_sha"]==spec["branch_sha"]
                       and (stage=="PR_PENDING" or pr["number"]==spec["pr_number"])
                       and api.verify_commit(spec["base"],spec["branch_sha"],spec["files"]),
                       "closed original metadata PR identity changed")
        newer=metadata(row,api,head,spec["generation"]+1)
        return intents.transition(store,row,"PUBLISHED",closeout={**newer,"stage":"BRANCH_PENDING"})
    if head != spec["base"]:
        # An unsubmitted branch can be superseded after authoritative PR
        # absence; once a PR exists, require its confirmed closed state.
        if pr is None and stage in ("BRANCH_PENDING","PR_PENDING"):
            observed = api.read_branch(spec["branch"])
            policy.require(observed is None or api.verify_commit(spec["base"],observed,spec["files"]),
                           "foreign original metadata branch")
            newer = metadata(row,api,head,spec["generation"]+1)
            return intents.transition(store,row,"PUBLISHED",closeout={**newer,"stage":"BRANCH_PENDING"})
        raise ValueError("protected head advanced; close original unmerged metadata PR before reviewed retry")
    if spec["before"] == spec["files"]:
        policy.require(api.public_files() == spec["files"],"public metadata not yet visible")
        return update(store,row,stage="COMPLETE",observed_head=head)
    if stage == "BRANCH_PENDING":
        branch = api.read_branch(spec["branch"])
        if branch is None:
            api.create_branch(spec)
            branch = api.read_branch(spec["branch"])
        policy.require(api.verify_commit(spec["base"],branch,spec["files"]),"foreign metadata branch")
        return update(store,row,stage="PR_PENDING",branch_sha=branch)
    if stage == "PR_PENDING":
        if pr is None:
            api.create_pr(spec)
            pr = api.read_pr(spec["branch"])
        policy.require(pr["state"]=="open" and not pr["merged"] and pr["head_sha"]==spec["branch_sha"]
                       and pr["base_sha"]==spec["base"],"foreign metadata PR")
        return update(store,row,stage="MERGE_PENDING",pr_number=pr["number"])
    policy.require(pr is not None and pr["number"]==spec["pr_number"] and pr["state"]=="open"
                   and pr["head_sha"]==spec["branch_sha"] and pr["base_sha"]==spec["base"]
                   and api.verify_commit(spec["base"],spec["branch_sha"],spec["files"]),"metadata PR changed")
    gate = intents.check_quality(api.check_runs(spec["branch_sha"]),spec["branch_sha"])
    policy.require(gate != "failed","metadata quality gate failed")
    if gate != "passed" or pr["mergeable"] is not True or pr["merge_state"] != "clean":
        return row
    policy.require(api.protected_head()==spec["base"],"metadata base changed before merge")
    api.merge_pr(pr["number"],expected_head=spec["branch_sha"])
    # Read back original merge on a subsequent advance; no replay on lost reply.
    return row
