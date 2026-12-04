"""Cross-stage adversarial regression for the P0-P7 integration audit."""
import copy
from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock,patch

import release_intent as i
import release_prepare as p
import release_version_plan as policy
import release_artifact_fetch as fetch
import release_native_input as native
import release_publication as pub
import release_closeout as closeout
from release_intent_remote_store import RemoteStore
from release_intent_store import SQLiteStore
from test_release_intent_remote_store import GitFixture
from test_release_intent import A,B,C,Api,plan,good_check
import test_release_prepared_artifacts as artifact
import test_release_intent_github as github
import test_release_publication as publication
import test_release_closeout as metadata


class JournalTests(unittest.TestCase):
    def test_history_and_fact_rewrite_rejected_in_both_stores(self):
        with tempfile.TemporaryDirectory() as tmp:
            local=SQLiteStore(Path(tmp)/"journal.db")
            self.addCleanup(local.close)
            for store in (local,RemoteStore(GitFixture())):
                row=i.admit(store,plan(),run_id=1,actor="fixture")
                ready=i.advance(store,Api(),row)
                next_row=i.apply_event(ready,"BRANCH_READY",{"branch_sha":B})
                for key,value in (("actor","foreign"),("branch_sha",C)):
                    bad={**next_row,key:value}
                    with self.assertRaises(ValueError):
                        store.cas(row["intent_id"],ready["revision"],bad)
                self.assertEqual(store.get(row["intent_id"]),ready)
                with self.assertRaises(ValueError):
                    i.transition(store,ready,"SOURCE_READY",merged_source=B)
                self.assertEqual(store.get(row["intent_id"]),ready)

    def test_no_release_key_binds_exact_plan(self):
        x={"status":"no_release","inventory_scope":"authenticated","candidate_source":A}
        self.assertNotEqual(i.new_intent(x,run_id=1,actor="x")["intent_id"],
                            i.new_intent({**x,"reason":"different"},run_id=2,actor="x")["intent_id"])

    def test_failed_quality_recovery_and_no_competing_admission(self):
        store=RemoteStore(GitFixture())
        api=Api()
        with patch.object(p,"plan_from_bundle",return_value=plan()):
            result=p.prepare(Path("."),A,1,"fixture","stable",store,api,Mock(),{},wait_seconds=0)
        key=result["intent_id"]
        api.checks=[good_check(conclusion="failure")]
        blocked=p.prepare(Path("."),A,1,"fixture","stable",store,api,Mock(),wait_seconds=0)
        self.assertEqual(blocked["state"],"BLOCKED")
        with self.assertRaisesRegex(ValueError,"another intent"):
            p.original(store,2,"","rc")
        # Explicit resume may recover the same PR after a genuine new PASS.
        api.checks.append(good_check(2))
        recovered=p.prepare(Path("."),A,2,"fixture","stable",store,api,Mock(),resume_id=key,wait_seconds=0)
        self.assertEqual(recovered["state"],"SOURCE_READY")
        self.assertEqual(api.calls,["branch","pr","merge"])

    def test_exact_merge_parents(self):
        f=github.GithubTests()
        f.setUp()
        f.data["git/commits/"+B]["parents"]=[{"sha":A},{"sha":C}]
        self.assertFalse(f.api.verify_version_commit(A,B,"1.0.1"))
        self.assertFalse(f.api.verify_version_commit(A,B,"1.0.1",branch="d"*40))
        self.assertTrue(f.api.verify_version_commit(A,B,"1.0.1",branch=C))


class CandidateTests(unittest.TestCase):
    def test_native_reuses_bound_seal_one_download_and_rejects_metadata_drift(self):
        f=artifact.PreparedArtifactTests()
        f.setUp()
        self.addCleanup(f.doCleanups)
        seal=f.acquire()
        digest=policy.fingerprint(seal)
        f.api.archive.reset_mock()
        result=fetch.acquire_prepared(f.api,f.claim,artifact.fixture.ROOT,f.x.d/"native",bound_digest=digest)
        self.assertEqual(result,seal)
        f.api.archive.assert_called_once()
        self.assertEqual(f.api.archive.call_args.args[0],203)
        f.artifacts[0]["digest"]="sha256:"+"f"*64
        with self.assertRaisesRegex(ValueError,"seal changed"):
            fetch.acquire_prepared(f.api,f.claim,artifact.fixture.ROOT,f.x.d/"foreign",bound_digest=digest)

    def test_native_missing_prepared_claim_does_not_fall_back(self):
        from test_release_artifact_fetch import AcquisitionTests
        import json
        f=AcquisitionTests()
        f.setUp()
        self.addCleanup(f.doCleanups)
        x=f.fixture
        output=x.d/"input"
        seal=fetch.acquire_rc(f.api,artifact.fixture.SOURCE,x.tag,artifact.fixture.ROOT,output,11,0)
        sp=x.d/"seal.json"
        sp.write_text(json.dumps(seal))
        with patch.dict(native.os.environ,{"BW_BUILD_CLAIM":"{}"},clear=True),patch.object(native.subprocess,"check_output") as execute:
            with self.assertRaisesRegex(ValueError,"lacks original claim"):
                native.stage(output,sp,artifact.fixture.ROOT,x.tag,artifact.fixture.SOURCE,x.d/"staged")
            execute.assert_not_called()


class CloseoutTests(unittest.TestCase):
    def test_closed_pr_after_lost_creation_reply_can_replan(self):
        f=publication.PublicationTests()
        f.setUp()
        self.addCleanup(f.doCleanups)
        f.test_stable_latest_policy()
        api=metadata.API(f.row)
        row=closeout.begin(f.store,api,f.row)
        row=closeout.advance(f.store,api,row)
        api.lost="pr"
        with self.assertRaises(ConnectionError):
            closeout.advance(f.store,api,row)
        api.prs[row["closeout"]["branch"]]["state"]="closed"
        row=closeout.advance(f.store,api,row)
        self.assertEqual(row["closeout"]["generation"],2)
        for _ in range(4):
            row=closeout.advance(f.store,api,row)
        self.assertFalse(closeout.pending(row))
        self.assertEqual(api.calls,["branch","pr","branch","pr","merge"])
        with self.assertRaisesRegex(ValueError,"completed closeout"):
            i.transition(f.store,row,"PUBLISHED",closeout={**row["closeout"],"stage":"BRANCH_PENDING"})


if __name__=="__main__":
    unittest.main()
