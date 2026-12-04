#!/usr/bin/env python3
"""Offline release transaction rehearsal using existing real candidate bytes.

This is intentionally a test harness. It never imports a real write adapter,
mints credentials or contacts GitHub. Fixture CI metadata and approval are
NOT native evidence, release authorization or an actual hosted dry-run.
"""
from __future__ import annotations

import argparse
import json
import os
from pathlib import Path
import tempfile
from unittest.mock import Mock,patch
import zipfile

import release_acceptance as acceptance
import release_build_claim as builds
import release_candidate as candidate
import release_closeout as closeout
import release_intent as intent
import release_prepare as preparation
import release_publication as publication
import release_seal_journal as journal
import release_version_plan as policy
from ci_candidate_build import smoke
from release_intent_remote_store import RemoteStore
from test_release_intent_remote_store import GitFixture
from test_release_intent import Api
import test_release_publication as publication_fixture
import test_release_closeout as closeout_fixture
import test_release_prepared_evidence as evidence_fixture
import test_pr191_s2_witness_map as witnesses


def run(root,directory,tag,source,expected_manifest,expected_sums):
    # Existing real bytes, not a new build or a claim about their native lanes.
    policy.require(policy.git(root,"rev-parse","HEAD").decode().strip()==source,
                   "historical checkout mismatch")
    assets=candidate.asset_identity(directory,tag,source,root)
    policy.require(assets["manifest_sha256"]==expected_manifest
                   and assets["checksums_sha256"]==expected_sums,
                   "retained public asset identity mismatch")
    _,rc=policy.parse_tag(tag)
    channel="rc" if rc else "stable"
    with tempfile.TemporaryDirectory(prefix="boxweave-release-dry-run-") as temp:
        work=Path(temp)
        # Exact retained archive bytes are independently checked; a local
        # repackage is explicitly NOT the original hosted Actions ZIP.
        archive=work/"local-rehearsal.zip"
        with zipfile.ZipFile(archive,"w",compression=zipfile.ZIP_STORED) as z:
            for name in sorted(assets["files"]):
                z.write(directory/name,name)
        local_zip={"archive_size":archive.stat().st_size,
                   "archive_sha256":candidate.file_hash(archive,candidate.MAX_ARCHIVE)}
        candidate.verify_archive(archive,local_zip,assets)
        binary=work/"boxweave"
        binary.write_bytes((directory/f"boxweave-{tag}-linux-amd64").read_bytes())
        binary.chmod(0o700)
        smoke(binary,tag[1:],source,work)
        # Fixture proposal uses actual existing tag/source; it is not a new
        # planning decision for production. Pure planner tests cover real bump.
        baseline={"id":21,"tag":"v1.0.0","draft":False,"prerelease":False,
                  "source":"b"*40,"manifest_sha256":"f"*64}
        plan={"status":"proposed","inventory_scope":"authenticated","candidate_source":source,
              "tag":tag,"version":tag[1:].split("-rc.")[0],"channel":channel,
              "binary_version":tag[1:],"version_change":False,"classification":"patch",
              "reason":"Historical candidate offline rehearsal only","paths":["internal/fixture.go"],
              "stable_baseline":baseline,"rc_baseline":None,"contract_changes":[],
              "compatibility":"fixture only","refresh":"normally unnecessary"}
        plan["paths_sha256"]=policy.fingerprint(plan["paths"])
        git=GitFixture()
        store=RemoteStore(git)
        version=Api()
        version.head=source
        version.read_version=lambda sha:plan["version"]
        with patch.object(preparation,"plan_from_bundle",return_value=plan):
            prepared=preparation.prepare(root,source,11,"offline-fixture",channel,store,version,Mock(),{},wait_seconds=0)
        claim,new=builds.bind(store,prepared,11,1,source)
        policy.require(new,"original dry-run build reservation missing")
        key=claim["intent_id"]
        # No actual producer operation: the retained binaries stand in for
        # build outputs and local synthetic receipts stand in for hosted CI.
        seal={"format":1,"intent_id":key,"build_claim":claim,"assets":assets,
              "original":{"artifact_id":13,"source":source,**local_zip},
              "architecture_origins":{arch:{"binary":assets["files"][f"boxweave-{tag}-linux-{arch}"]}
                                      for arch in ("amd64","arm64")}}
        row=journal.bind(store,claim,policy.fingerprint(seal))
        # Generate synthetic receipt files with the actual candidate digest;
        # use original lane parser/crosswalk consumer, never native scripts.
        fixture=evidence_fixture.PreparedEvidenceTests()
        fixture.setUp()
        try:
            fixture.claim=claim
            fixture.seal=seal
            digest=assets["files"][f"boxweave-{tag}-linux-amd64"]["sha256"]
            for i,lane in enumerate(evidence_fixture.n.required_lanes(),1):
                env={"GITHUB_JOB":"prepared-s25" if lane=="s25" else "prepared-n2",
                     "GITHUB_RUN_ID":"21","GITHUB_RUN_ATTEMPT":"1","GITHUB_SHA":evidence_fixture.DISPATCH}
                raw=("\n".join(witnesses.fixture(lane)).replace(witnesses.SOURCE,source).replace(witnesses.BINARY,digest)+"\n").encode()
                with patch("release_native_input.prepared_tag",return_value=tag):
                    fixture.receipts[lane]=evidence_fixture.n.make_receipt(raw,lane,claim,seal,env)
                fixture.add_receipt(lane,i)
            cross=fixture.collect()
        finally:
            fixture.doCleanups()
        report=acceptance.report(claim,seal,cross,{"source":source,"app_id":15368,"check_id":1,"conclusion":"success"})
        policy.require(report["publication_authorized"] is False,"fixture unexpectedly authorized")
        approval={"intent_id":key,"plan_sha256":row["plan_sha256"],
                  "acceptance_sha256":policy.fingerprint(report),"additional_gates_verified":True,
                  "evidence":["OFFLINE_FIXTURE_ONLY"],"approved_by":"offline-fixture"}
        # Strictly in-memory remote state and fake IDs; no real Publisher or HTTP.
        api=publication_fixture.API(source,assets["files"])
        row=publication.begin(store,api,row,report,[],approval,directory,root)
        # Force lost visibility response, then reconcile original bytes after
        # source advancement without requiring the retained candidate files.
        for _ in range(20):
            if row["publication_stage"]=="VISIBILITY_PENDING":
                break
            row=publication.advance(store,api,row,directory,root,approval)
        api.lost="publish"
        try:
            publication.advance(store,api,row,directory,root,approval)
        except ConnectionError:
            store=RemoteStore(git)
            row=store.get(key)
        else:
            raise AssertionError("expected fixture visibility response loss")
        row=publication.reconcile(store,api,row)
        policy.require(api.calls==["tag","draft",*["upload"]*6,"publish"],"unexpected fixture effects")
        metadata=closeout_fixture.API(row)
        row=closeout.begin(store,metadata,row)
        for _ in range(6):
            if not closeout.pending(row):
                break
            row=closeout.advance(store,metadata,row)
        policy.require(not closeout.pending(row),"metadata fixture incomplete")
        policy.require(metadata.calls==([] if rc else ["branch","pr","merge"]),"unexpected metadata effects")
        return {"scope":"OFFLINE_REAL_BYTES_SYNTHETIC_CI_AND_REMOTE_EFFECTS",
                "tag":tag,"source":source,"asset_identity":assets,"local_zip":local_zip,
                "amd64_smoke":"PASS","arm64_lifecycle":"NOT_RUN",
                "native_receipts":"30_SYNTHETIC_ONLY","publication_authorized":False,
                "real_remote_writes":0,"builds_performed":0,
                "fixture_publication_effects":api.calls,
                "fixture_metadata_effects":metadata.calls,"fixture_final_state":row["state"],
                "fixture_closeout_stage":row["closeout"]["stage"]}


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--root",type=Path,required=True)
    p.add_argument("--directory",type=Path,required=True)
    p.add_argument("--tag",required=True)
    p.add_argument("--source",required=True)
    p.add_argument("--manifest-sha256",required=True)
    p.add_argument("--checksums-sha256",required=True)
    p.add_argument("--output",type=Path,required=True)
    a=p.parse_args()
    policy.require(not os.environ.get("GH_TOKEN") and not os.environ.get("GITHUB_TOKEN"),
                   "offline rehearsal must not receive GitHub credentials")
    result=run(a.root,a.directory,a.tag,a.source,a.manifest_sha256,a.checksums_sha256)
    with a.output.open("x",encoding="utf-8") as out:
        json.dump(result,out,sort_keys=True)
    print(json.dumps(result,sort_keys=True))


if __name__=="__main__":
    main()
