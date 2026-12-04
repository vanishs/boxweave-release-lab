"""Durable exact-release publication controller (adapter boundary).

No production transport or workflow enablement here. Caller must be a trusted,
exclusive authorized writer and independently verify all additional applicable
product gates. A candidate core report alone never authorizes publication.
"""
from __future__ import annotations

import copy

import release_acceptance as acceptance
import release_candidate as candidate
import release_intent as intents
import release_notes
import release_version_plan as policy
from release_repository import PRODUCTION, Repository, require_plan

STAGES=("TAG_PENDING","DRAFT_PENDING","UPLOAD_PENDING","VISIBILITY_PENDING","PUBLISHED")


def checked_report(row, report, *, repository=PRODUCTION):
    require_plan(row["plan"],repository)
    claim=row.get("candidate_build")
    policy.require(claim is not None and report.get("claim")==claim,"wrong accepted candidate")
    rebuilt=acceptance.report(claim,report["candidate"],report["native"],report["quality"])
    policy.require(rebuilt==report,"candidate acceptance report differs from verified core")
    policy.require(row["merged_source"]==claim["source"] and row["plan"]["tag"]==claim["tag"],
                   "wrong prepared source")
    from release_seal_journal import verify
    verify(report["candidate"],row.get("candidate_seal_sha256"))
    return report["candidate"]


def capsule(row, report, pull_requests, approval, latest, *, repository=PRODUCTION):
    seal=checked_report(row,report,repository=repository)
    # Approval is supplied only by a separately trusted authorization adapter,
    # not by a dispatch input or the candidate report. It binds all extra gates.
    policy.require(approval.get("intent_id")==row["intent_id"]
                   and approval.get("acceptance_sha256")==policy.fingerprint(report)
                   and approval.get("plan_sha256")==row["plan_sha256"]
                   and approval.get("additional_gates_verified") is True
                   and isinstance(approval.get("evidence"),list) and bool(approval["evidence"])
                   and all(isinstance(s,str) and s.strip() for s in approval["evidence"])
                   and isinstance(approval.get("approved_by"),str) and approval["approved_by"],
                   "separate publication approval required")
    tag=seal["assets"]["tag"]
    _,rc=policy.parse_tag(tag)
    if repository.isolated:
        from release_isolated_publication import validate_approval, notes_for
        validate_approval(row,approval,repository)
        policy.require(type(latest) is int and latest==0 and not rc,
                       "isolated first stable release requires empty published inventory")
        notes=notes_for(row,seal,repository)
    else:
        policy.require(type(latest) is int and latest>0 and latest==row["plan"]["stable_baseline"]["id"],
                       "stable Latest differs from planned baseline; reconcile")
        notes=release_notes.render(row,seal,pull_requests)
    return {"format":1,"intent_id":row["intent_id"],"source":seal["assets"]["source"],
            "tag":tag,"prerelease":bool(rc),"previous_latest_id":latest,
            "plan_sha256":row["plan_sha256"],"acceptance_sha256":policy.fingerprint(report),
            "seal_sha256":policy.fingerprint(seal),"files":copy.deepcopy(seal["assets"]["files"]),
            "original_artifact_id":seal["original"]["artifact_id"],
            "manifest_sha256":seal["assets"]["manifest_sha256"],
            "checksums_sha256":seal["assets"]["checksums_sha256"],
            "notes":notes,"notes_sha256":candidate.sha(notes.encode()),
            "approval_sha256":policy.fingerprint(approval),"approval":copy.deepcopy(approval)}


def validate_capsule(row, *, repository=PRODUCTION):
    require_plan(row["plan"],repository)
    value=row["publication"]
    policy.require(value.get("format")==1 and value["intent_id"]==row["intent_id"]
                   and value["source"]==row["merged_source"] and value["tag"]==row["plan"]["tag"]
                   and value["plan_sha256"]==row["plan_sha256"]
                   and candidate.sha(value["notes"].encode())==value["notes_sha256"]
                   and policy.fingerprint(value)==row["publication_sha256"]
                   and policy.fingerprint(value["approval"])==value["approval_sha256"],"publication intent changed")
    if repository.isolated:
        from release_isolated_publication import validate_approval
        validate_approval(row,value["approval"],repository)
        policy.require(value["previous_latest_id"]==0,"isolated baseline changed")
    _,rc=policy.parse_tag(value["tag"])
    policy.require(value["prerelease"] is bool(rc)
                   and set(value["files"])==set(candidate.candidate_files(value["tag"]))
                   and candidate.positive(value["original_artifact_id"])
                   and value["files"]["release.json"]["sha256"]==value["manifest_sha256"]
                   and value["files"]["SHA256SUMS"]["sha256"]==value["checksums_sha256"],
                   "publication asset identity mismatch")
    for name,limit in candidate.candidate_files(value["tag"]).items():
        entry=value["files"][name]
        policy.require(candidate.positive(entry["size"]) and entry["size"]<=limit
                       and policy.DIGEST.fullmatch(entry["sha256"]),"invalid publication asset identity")
    policy.require(row["publication_stage"] in STAGES,"invalid publication stage")
    return value


def begin(store, api, row, report, pull_requests, approval, directory, root):
    """Reserve publication identity before the first tag mutation."""
    intents.validate_intent(row)
    policy.require(store.get(row["intent_id"])==row,"stale publication record")
    policy.require(row["state"]=="SOURCE_READY" and "publication" not in row,"publication already reserved")
    api.require_authorized(approval)
    repository=getattr(api,"repository",PRODUCTION)
    if not isinstance(repository,Repository):
        repository=PRODUCTION
    seal=checked_report(row,report,repository=repository)
    # The trusted adapter must reacquire the original archive and provenance;
    # self-consistent JSON alone is not evidence of actual CI acceptance.
    api.verify_accepted_candidate(report,directory,root)
    a=seal["assets"]
    policy.require(policy.git(root,"rev-parse","HEAD").decode().strip()==a["source"],
                   "publication source checkout mismatch")
    policy.require(candidate.asset_identity(directory,a["tag"],a["source"],root)==a,
                   "local accepted assets differ")
    policy.require(api.protected_head()==a["source"],"protected v1 advanced")
    policy.require(api.find_release(a["tag"]) is None and api.read_tag(a["tag"]) is None,
                   "foreign pre-existing tag or release; do not adopt")
    value=capsule(row,report,pull_requests,approval,api.latest_id(),repository=repository)
    return intents.transition(store,row,"PUBLISHING",publication=value,
                              publication_sha256=policy.fingerprint(value),
                              publication_stage="TAG_PENDING")


def inventory(release, value, *, draft, tag_source, known_id=None):
    # GitHub ignores target_commitish when the tag already exists. Source
    # authority is the independently resolved, direct tag, never that field.
    policy.require(tag_source==value["source"],"tag/source mismatch")
    policy.require(isinstance(release,dict) and candidate.positive(release.get("id")),
                   "missing release identity")
    for name,expected in (("tag_name",value["tag"]),("name","BoxWeave "+value["tag"]),
                          ("body",value["notes"])):
        policy.require(release.get(name)==expected,"foreign or changed release: "+name)
    policy.require(known_id is None or release["id"]==known_id,"foreign or changed release: id")
    policy.require(release.get("draft") is draft,"foreign or changed release: draft")
    policy.require(release.get("prerelease") is value["prerelease"],"foreign or changed release: prerelease")
    if release.get("target_commitish")!=value["source"]:
        print("RELEASE_TARGET_COMMITISH_INFORMATIONAL: exact direct tag independently verified")
    result={}
    ids=set()
    for asset in release["assets"]:
        name=asset["name"]
        aid=asset["id"]
        policy.require(name in value["files"] and name not in result
                       and candidate.positive(aid) and aid not in ids,"foreign or duplicate asset")
        ids.add(aid)
        result[name]=asset
    return result


def verify_assets(api, inv, value, *, public=False, allow_starter=False):
    starters=set()
    for name,asset in inv.items():
        expected=value["files"][name]
        if allow_starter and asset.get("state")=="starter" and asset.get("size")==0:
            starters.add(name)
            continue
        policy.require(asset.get("state")=="uploaded" and asset.get("size")==expected["size"]
                       and asset.get("digest") in (None,"sha256:"+expected["sha256"]),
                       "remote asset metadata mismatch: "+name)
        raw=(api.public_bytes(value["tag"],name) if public else api.asset_bytes(asset["id"]))
        policy.require(len(raw)==expected["size"] and candidate.sha(raw)==expected["sha256"],
                       "remote asset bytes mismatch: "+name)
    return starters


def readback(api, row, value, release):
    """Independent public readback; no current-head or local artifact dependency."""
    rid=row.get("release_id")
    policy.require(candidate.positive(rid) and release["id"]==rid,"unbound public release")
    policy.require(api.read_tag(value["tag"])==value["source"],"tag/source mismatch")
    auth=inventory(release,value,draft=False,known_id=rid,tag_source=api.read_tag(value["tag"]))
    policy.require(set(auth)==set(value["files"]),"incomplete published inventory")
    verify_assets(api,auth,value)
    public=api.public_release(value["tag"])
    pub=inventory(public,value,draft=False,known_id=rid,tag_source=api.public_tag(value["tag"]))
    policy.require(set(pub)==set(auth) and all(pub[k]["id"]==auth[k]["id"] for k in auth),
                   "independent public inventory differs")
    policy.require(api.public_tag(value["tag"])==value["source"],"public tag/source mismatch")
    verify_assets(api,pub,value,public=True)
    if row["state"]!="PUBLISHED":
        expected=value["previous_latest_id"] if value["prerelease"] else rid
        policy.require(api.latest_id()==expected,"Latest policy readback mismatch")
    return {"publication":"PUBLISHED_EXACT_READBACK","release_id":rid,
            "source":value["source"],"tag":value["tag"],"seal_sha256":value["seal_sha256"],
            "original_artifact_id":value["original_artifact_id"],
            "release_json_sha256":value["manifest_sha256"],"sha256sums_sha256":value["checksums_sha256"],
            "assets":{k:{"id":v["id"],**value["files"][k]} for k,v in sorted(pub.items())}}


def reconcile(store, api, row):
    """Read-only remote reconciliation (journal receipt only); never publish."""
    value=validate_capsule(row,repository=getattr(api,"repository",PRODUCTION) if isinstance(getattr(api,"repository",PRODUCTION),Repository) else PRODUCTION)
    policy.require(store.get(row["intent_id"])==row,"stale publication record")
    release=api.find_release(value["tag"])
    policy.require(release is not None and release.get("draft") is False,"public result not established")
    policy.require(row["publication_stage"] in ("VISIBILITY_PENDING","PUBLISHED"),
                   "public release appeared before visibility intent")
    receipt=readback(api,row,value,release)
    if row["state"]=="PUBLISHED":
        policy.require(row["publication_receipt"]==receipt,"published receipt changed")
        return row
    return intents.transition(store,row,"PUBLISHED",publication_stage="PUBLISHED",publication_receipt=receipt)


def advance(store, api, row, directory, root, approval):
    """One stage/effect per call; observe original identity before retry.

    The adapter must serialize writers and establish authoritative absence.
    Writes are never retried by the transport. Re-read after uncertain results.
    """
    value=validate_capsule(row,repository=getattr(api,"repository",PRODUCTION) if isinstance(getattr(api,"repository",PRODUCTION),Repository) else PRODUCTION)
    policy.require(store.get(row["intent_id"])==row,"stale publication record")
    stage=row["publication_stage"]
    tag,source=value["tag"],value["source"]
    release=api.find_release(tag)
    if release is not None and release.get("draft") is False:
        return reconcile(store,api,row)
    policy.require(row["state"]=="PUBLISHING" and stage!="PUBLISHED","published result no longer available")
    api.require_authorized(approval)
    policy.require(policy.fingerprint(approval)==value["approval_sha256"],"publication approval changed")
    policy.require(api.protected_head()==source,"protected v1 advanced; no new publication effects")
    policy.require(policy.git(root,"rev-parse","HEAD").decode().strip()==source,
                   "publication source checkout mismatch")
    actual=candidate.asset_identity(directory,tag,source,root)
    policy.require(actual["files"]==value["files"],"accepted asset bytes changed")
    policy.require(api.latest_id()==value["previous_latest_id"],"stable Latest changed before visibility")
    ref=api.read_tag(tag)
    if stage=="TAG_PENDING":
        policy.require(release is None,"unexpected release before draft intent")
        if ref is None:
            api.create_tag(tag,source)
            ref=api.read_tag(tag)
        policy.require(ref==source,"tag/source mismatch")
        return intents.transition(store,row,"PUBLISHING",publication_stage="DRAFT_PENDING")
    policy.require(ref==source,"tag/source mismatch")
    if stage=="DRAFT_PENDING":
        if release is None:
            api.create_draft(tag,source,value["notes"],value["prerelease"])
            release=api.find_release(tag)
        inv=inventory(release,value,draft=True,tag_source=api.read_tag(tag))
        policy.require(not inv,"unexpected assets before upload intent")
        return intents.transition(store,row,"PUBLISHING",publication_stage="UPLOAD_PENDING",
                                  release_id=release["id"])
    inv=inventory(release,value,draft=True,known_id=row["release_id"],tag_source=ref)
    starters=verify_assets(api,inv,value,allow_starter=stage=="UPLOAD_PENDING")
    if stage=="UPLOAD_PENDING":
        if starters:
            name=sorted(starters)[0]
            api.delete_starter(row["release_id"],inv[name]["id"])
            observed=inventory(api.find_release(tag),value,draft=True,known_id=row["release_id"],tag_source=api.read_tag(tag))
            policy.require(name not in observed,"starter deletion not verified")
            return row
        missing=sorted(set(value["files"])-set(inv))
        if missing:
            name=missing[0]
            api.upload(row["release_id"],directory/name)
            observed=inventory(api.find_release(tag),value,draft=True,known_id=row["release_id"],tag_source=api.read_tag(tag))
            policy.require(name in observed,"upload not verified")
            verify_assets(api,{name:observed[name]},value)
            return row
        return intents.transition(store,row,"PUBLISHING",publication_stage="VISIBILITY_PENDING")
    policy.require(stage=="VISIBILITY_PENDING" and set(inv)==set(value["files"]),"incomplete final draft")
    # Revalidate the head immediately before the visibility transition.
    policy.require(api.protected_head()==source and api.read_tag(tag)==source
                   and api.latest_id()==value["previous_latest_id"],
                   "protected source or tag changed before visibility")
    api.publish_draft(row["release_id"],make_latest=not value["prerelease"])
    return reconcile(store,api,row)
