"""Fixture-only regression of the isolated first-release path, no remote writes."""
import copy
import unittest
from unittest.mock import Mock, patch

import release_acceptance as acceptance
import release_candidate as candidate
import release_closeout as closeout
import release_intent as intent
import release_isolated_native as lab
import release_isolated_publication as isolated
import release_publication as pub
import release_publication_http as http
import release_version_plan as policy
from release_intent_remote_store import RemoteStore
from release_seal_journal import bind
from test_release_intent_remote_store import GitFixture
import test_release_publication as fixture
import test_release_closeout as metadata_fixture
from v1_release_manifest import assemble


class IsolatedPublicationTests(unittest.TestCase):
    def test_exact_first_stable_publication_and_closeout(self):
        f=fixture.PublicationTests()
        f.setUp()
        self.addCleanup(f.doCleanups)
        tag=f.tag.split("-rc.")[0]
        for arch in ("amd64","arm64"):
            (f.directory/f"boxweave-{f.tag}-linux-{arch}").rename(f.directory/f"boxweave-{tag}-linux-{arch}")
        for name in ("release.json","SHA256SUMS","install.sh","uninstall.sh"):
            (f.directory/name).unlink()
        assemble(f.directory,tag,f.source,f.root/"install.sh")
        store=RemoteStore(GitFixture(),repository=lab.TARGET)
        plan={"status":"proposed","inventory_scope":"authenticated","candidate_source":f.source,
              "tag":tag,"version":tag[1:],"channel":"stable","binary_version":tag[1:],
              "version_change":False,"repository_identity":lab.TARGET.plan_identity(),
              "isolated_prepared_candidate":True,"publication_authorized":False}
        row=intent.admit(store,plan,run_id=11,actor="fixture")
        claim={**f.row["candidate_build"],"intent_id":row["intent_id"],
               "plan_sha256":row["plan_sha256"],"tag":tag}
        row=intent.transition(store,row,"SOURCE_READY",merged_source=f.source,candidate_build=claim)
        seal=copy.deepcopy(f.report["candidate"])
        seal.update(build_claim=claim,intent_id=row["intent_id"],
                    assets=candidate.asset_identity(f.directory,tag,f.source,f.root))
        for arch in ("amd64","arm64"):
            seal["architecture_origins"][arch]["binary"]=seal["assets"]["files"][f"boxweave-{tag}-linux-{arch}"]
        cross=copy.deepcopy(f.report["native"])
        cross.update(claim=claim,seal_sha256=policy.fingerprint(seal))
        for x in cross["lanes"]:
            x["receipt"].update(claim=claim,seal_sha256=policy.fingerprint(seal))
        row=bind(store,claim,policy.fingerprint(seal))
        report=acceptance.report(claim,seal,cross,f.report["quality"])
        api=fixture.API(f.source,seal["assets"]["files"])
        api.repository=lab.TARGET
        api.latest=0
        with patch.multiple(lab,KEY=row["intent_id"],CLAIM=claim,SEAL=policy.fingerprint(seal),SOURCE=f.source):
            with self.assertRaises(ValueError):
                isolated.approval_for(row,report,{})
            approval=isolated.approval_for(row,report,{"BOXWEAVE_FIXTURE_PUBLICATION_APPROVAL":isolated.REPORT_SHA})
            with self.assertRaises(ValueError):
                pub.capsule(row,report,[],approval,0)
            with self.assertRaises(ValueError):
                pub.capsule(row,report,[],approval,99,repository=lab.TARGET)
            row=pub.begin(store,api,row,report,[],approval,f.directory,f.root)
            self.assertIn("NOT for installation",row["publication"]["notes"])
            self.assertFalse(row["plan"]["publication_authorized"])
            for _ in range(16):
                if row["publication_stage"]=="VISIBILITY_PENDING":
                    break
                row=pub.advance(store,api,row,f.directory,f.root,approval)
            self.assertEqual(row["publication_stage"],"VISIBILITY_PENDING")
            api.lost="publish"
            with self.assertRaises(ConnectionError):
                pub.advance(store,api,row,f.directory,f.root,approval)
            row=pub.reconcile(store,api,store.get(lab.KEY))
            self.assertEqual(api.calls,["tag","draft",*["upload"]*6,"publish"])
            self.assertEqual(row["state"],"PUBLISHED")
            class Metadata(metadata_fixture.API):
                def create_pr(self,spec):
                    super().create_pr(spec)
                    self.prs[spec["branch"]]["repository"]=lab.TARGET.name
            meta=Metadata(row)
            meta.repository=lab.TARGET
            row=closeout.begin(store,meta,row)
            for _ in range(4):
                row=closeout.advance(store,meta,row)
            self.assertFalse(closeout.pending(row))
            self.assertEqual(meta.calls,["branch","pr","merge"])
            self.assertEqual(meta.files[closeout.SELECTOR],tag+"\n")
            self.assertIn("not a production distribution",meta.files[closeout.CURRENT])
            self.assertIn("https://github.com/"+lab.TARGET.name+"/releases/",meta.files[closeout.CURRENT])

    def test_first_release_absence_requires_two_complete_inventories(self):
        transport=Mock()
        transport.repository=lab.TARGET
        p=http.Publisher(transport,None,None,repository=lab.TARGET)
        transport.pages.side_effect=[[],[]]
        self.assertEqual(p.latest_id(),0)
        transport.pages.side_effect=[[{"draft":False,"id":3}],[]]
        transport.json.side_effect=[{"id":3},{"id":4}]
        with self.assertRaises(ValueError):
            p.latest_id()


if __name__=="__main__":
    unittest.main()
