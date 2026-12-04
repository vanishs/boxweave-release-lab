"""P6 end-to-end deterministic rehearsal, never real release authorization.

Use the real planner/controller/seal/acceptance/publication/closeout functions.
Only GitHub/CI producers and side effects are represented by fixture adapters.
"""
import copy
from pathlib import Path
import unittest
from unittest.mock import Mock,patch

import release_intent as intent
import release_prepare as prep
import release_build_claim as build
import release_seal_journal as journal
import release_artifact_fetch as fetch
import release_acceptance as accept
import release_publication as pub
import release_closeout as closeout
import release_version_plan as policy
import test_release_prepared_artifacts as artifact_fixture
import test_release_prepared_evidence as native_fixture
import test_release_publication as publication_fixture
import test_release_closeout as closeout_fixture
from release_intent_remote_store import RemoteStore
from test_release_intent_remote_store import GitFixture
from test_release_intent import Api, good_check
from test_release_version_plan import snapshot, release


class IntegrationTests(unittest.TestCase):
    def setUp(self):
        self.a=artifact_fixture.PreparedArtifactTests()
        self.a.setUp()
        self.addCleanup(self.a.doCleanups)
        self.n=native_fixture.PreparedEvidenceTests()
        self.n.setUp()
        self.addCleanup(self.n.doCleanups)
        self.git=GitFixture()
        self.store=RemoteStore(self.git)
        self.source=self.a.claim["source"]
        self.tag=self.a.x.tag
        self.root=artifact_fixture.fixture.ROOT
        self.version_api=Api()
        self.version_api.head=self.source
        self.version_api.read_version=lambda sha:self.tag[1:].split("-rc.")[0]
        base="b"*40
        # Actual version planning and catalog comparison, synthetic snapshots.
        before,after=snapshot(base),snapshot(self.source)
        after["tools"][0]["description"]="changed contract"
        cmp=policy.compare_catalogs(before,after)
        # Fixture assets are at current repo VERSION. Choose the previous
        # minor baseline only if possible, otherwise a patch-compatible
        # v1.0.0 core rehearsal uses a prepared proposal fixture.
        core,_=policy.parse_tag(self.tag)
        baseline=release("v1.0.0",base,21)
        if core[1]>0:
            baseline=release(f"v1.{core[1]-1}.0",base,21)
        paths=["internal/control/box_tools.go"]
        review={k:cmp[k] for k in ("baseline_source","candidate_source","baseline_fingerprint","candidate_fingerprint")}
        review.update(paths_sha256=policy.fingerprint(paths),reason="fixture-only reviewed delta",
                      evidence=["synthetic"],product="changed",semantics="contract")
        classification=policy.classify(cmp,paths,review)
        self.plan=policy.propose([baseline],[],self.tag[1:].split("-rc.")[0],"rc",classification,cmp)
        # Current repository VERSION is 1.0.0; there is no earlier v1 core.
        # Use a separate actual planner positive version-bump test below.
        if self.plan.get("tag")!=self.tag:
            self.plan.update(status="proposed",tag=self.tag,version=self.tag[1:].split("-rc.")[0],
                             binary_version=self.tag[1:],channel="rc",version_change=False,
                             refresh="recommended",compatibility="fixture-only contract change")
        self.plan.update(inventory_scope="authenticated",paths=paths,paths_sha256=policy.fingerprint(paths))

    def prepare(self):
        with patch.object(prep,"plan_from_bundle",return_value=self.plan):
            result=prep.prepare(self.root,self.source,11,"fixture","rc",self.store,self.version_api,Mock(),{},wait_seconds=0)
        self.assertEqual(result["state"],"SOURCE_READY")
        self.claim,new=build.bind(self.store,result,11,1,self.a.claim["dispatch_source"])
        self.assertTrue(new)
        self.key=result["intent_id"]
        # Rebind the synthetic producer artifact names to the actual claim.
        self.a.claim=self.claim
        for arch,meta in zip(("amd64","arm64",None),self.a.artifacts):
            meta["name"]=build.artifact_name(self.claim,arch)

    def recover(self,name):
        return fetch.acquire_prepared(self.a.api,self.claim,self.root,self.a.x.d/name)

    def acceptance(self,seal):
        self.n.claim=self.claim
        self.n.seal=seal
        for idx,lane in enumerate(native_fixture.n.required_lanes(),1):
            receipt=self.n.receipts[lane]
            receipt.update(claim=self.claim,seal_sha256=policy.fingerprint(seal))
            self.n.add_receipt(lane,idx)
        cross=self.n.collect()
        return accept.report(self.claim,seal,cross,{"source":self.source,"app_id":15368,"check_id":1,"conclusion":"success"})

    def reload(self):
        self.store=RemoteStore(self.git)
        return self.store.get(self.key)

    def test_complete_rc_recovery_and_closeout(self):
        self.prepare()
        original=self.recover("first")
        self.git.lost=True
        with self.assertRaises(ConnectionError):
            journal.bind(self.store,self.claim,policy.fingerprint(original))
        row=self.reload()
        journal.bind(self.store,self.claim,policy.fingerprint(original))
        self.assertEqual(row["candidate_seal_sha256"],policy.fingerprint(original))
        result={"state":"SOURCE_READY","intent_id":self.key,"plan_sha256":row["plan_sha256"],
                "prepared_source":self.source,"tag":self.tag}
        self.assertEqual(build.bind(self.store,result,22,1,self.source),(self.claim,False))
        journal.verify(self.recover("resume"),row["candidate_seal_sha256"])
        report=self.acceptance(original)
        approval={"intent_id":self.key,"plan_sha256":row["plan_sha256"],
                  "acceptance_sha256":policy.fingerprint(report),"additional_gates_verified":True,
                  "evidence":["fixture-only"],"approved_by":"fixture"}
        api=publication_fixture.API(self.source,original["assets"]["files"])
        directory=self.a.x.d/"first"
        row=pub.begin(self.store,api,row,report,[],approval,directory,self.root)
        for stage,effect in (("TAG_PENDING","tag"),("DRAFT_PENDING","draft"),("UPLOAD_PENDING","upload"),("VISIBILITY_PENDING","publish")):
            for _ in range(20):
                if row["publication_stage"]==stage:
                    break
                row=pub.advance(self.store,api,row,directory,self.root,approval)
            self.assertEqual(row["publication_stage"],stage)
            api.lost=effect
            with self.assertRaises(ConnectionError):
                pub.advance(self.store,api,row,directory,self.root,approval)
            row=self.reload()
            row=pub.advance(self.store,api,row,directory,self.root,approval)
        self.assertEqual(row["state"],"PUBLISHED")
        self.assertEqual(api.calls,["tag","draft",*["upload"]*6,"publish"])
        metadata=closeout_fixture.API(row)
        row=closeout.begin(self.store,metadata,row)
        self.assertEqual(row["closeout"]["scope"],"RC_NO_STABLE_MUTATION")
        self.assertFalse(closeout.pending(row))
        self.assertEqual(metadata.calls,[])

    def test_original_binding_conflicting_invocation_expiry(self):
        self.prepare()
        original=self.recover("first")
        digest=policy.fingerprint(original)
        journal.bind(self.store,self.claim,digest)
        with self.assertRaisesRegex(ValueError,"another intent"):
            prep.original(self.store,22,"","stable")
        with self.assertRaisesRegex(ValueError,"seal changed"):
            journal.bind(self.store,self.claim,"f"*64)
        self.a.artifacts[0]["expired"]=True
        with self.assertRaisesRegex(ValueError,"expired"):
            self.recover("expired")
        self.assertEqual(self.reload()["candidate_seal_sha256"],digest)

    def test_actual_version_planner_and_lost_merge(self):
        a,b="a"*40,"b"*40
        before,after=snapshot(a),snapshot(b)
        cmp=policy.compare_catalogs(before,after)
        paths=["internal/a.go"]
        review={k:cmp[k] for k in ("baseline_source","candidate_source","baseline_fingerprint","candidate_fingerprint")}
        review.update(paths_sha256=policy.fingerprint(paths),reason="fixture reviewed patch",
                      evidence=["fixture"],product="changed",semantics="unchanged")
        classification=policy.classify(cmp,paths,review)
        plan=policy.propose([release()],[],"1.0.0","stable",classification,cmp)
        self.assertEqual(plan["tag"],"v1.0.1")
        plan.update(inventory_scope="authenticated",version_pr={"base":"v1","expected_base_sha":b,
                    "files":{"VERSION":"1.0.1\n"}})
        api=Api()
        api.head=b
        api.verify_version_commit=lambda source,commit,version,**kwargs:source==b and version=="1.0.1"
        create_pr=api.create_pr
        def create_exact_pr(*args):
            create_pr(*args)
            api.pr["base_sha"]=b
        api.create_pr=create_exact_pr
        with patch.object(prep,"plan_from_bundle",return_value=plan):
            result=prep.prepare(self.root,b,31,"fixture","stable",self.store,api,Mock(),{},wait_seconds=0)
        key=result["intent_id"]
        self.assertEqual(result["state"],"PR_READY")
        api.pr["base_sha"]=b
        api.checks=[good_check()]
        api.fail_after="merge"
        with self.assertRaises(ConnectionError):
            prep.prepare(self.root,b,31,"fixture","stable",self.store,api,Mock(),wait_seconds=0)
        recovered=prep.prepare(self.root,api.head,32,"fixture","stable",RemoteStore(self.git),api,Mock(),resume_id=key,wait_seconds=0)
        self.assertEqual(recovered["state"],"SOURCE_READY")
        self.assertEqual(api.calls,["branch","pr","merge"])


if __name__=="__main__":
    unittest.main()
