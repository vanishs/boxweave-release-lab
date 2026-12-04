"""Metadata closeout fault-injection tests; no live GitHub writes."""
import copy
import unittest
from unittest.mock import Mock, patch
from pathlib import Path

import release_closeout as c
import release_closeout_github as g
import release_intent as i
import release_version_plan as p
import release_publication as pub
import test_release_publication as fixture
from release_intent_remote_store import RemoteStore

A,B,C,D="a"*40,"b"*40,"c"*40,"d"*40


class API:
    def __init__(self,row):
        self.head=row["merged_source"]
        self.latest=row["publication_receipt"]["release_id"]
        self.files={c.SELECTOR:"UNPUBLISHED\n",c.CURRENT:None}
        self.branches={}
        self.prs={}
        self.commits={}
        self.calls=[]
        self.lost=None
        self.public_stale=False
        self.quality="success"

    def effect(self,name):
        self.calls.append(name)
        if self.lost==name:
            self.lost=None
            raise ConnectionError("lost response")

    def verify_publication(self,row):
        assert row["state"]=="PUBLISHED"

    def latest_id(self): return self.latest
    def protected_head(self): return self.head
    def is_ancestor(self,base,head): return True
    def read_files(self,sha): return copy.deepcopy(self.files)
    def public_files(self):
        return {} if self.public_stale else copy.deepcopy(self.files)
    def read_branch(self,branch): return self.branches.get(branch)
    def read_pr(self,branch): return copy.deepcopy(self.prs.get(branch))
    def create_branch(self,spec):
        sha=str(len(self.branches)+1)*40
        self.branches[spec["branch"]]=sha
        self.commits[sha]=(spec["base"],spec["files"],None)
        self.effect("branch")
    def verify_commit(self,base,sha,files,branch=None):
        return self.commits.get(sha)==(base,files,branch)
    def create_pr(self,spec):
        self.prs[spec["branch"]]={"number":len(self.prs)+1,"head_sha":spec["branch_sha"],
                                  "head_ref":spec["branch"],"base_ref":"v1","intent_id":spec["key"],
                                  "repository":"vanishs/boxweave",
                                  "base_sha":spec["base"],"state":"open","merged":False,
                                  "mergeable":True,"merge_state":"clean"}
        self.effect("pr")
    def check_runs(self,head):
        return [{"id":1,"head_sha":head,"name":"quality-gate","app":{"id":15368},
                 "status":"completed","conclusion":self.quality}]
    def merge_pr(self,number,expected_head):
        pr=next(x for x in self.prs.values() if x["number"]==number)
        assert pr["head_sha"]==expected_head and pr["base_sha"]==self.head
        base,files,_=self.commits[expected_head]
        self.commits[D]=(base,files,expected_head)
        self.head=D
        self.files=copy.deepcopy(files)
        pr.update(state="closed",merged=True,merge_commit_sha=D)
        self.effect("merge")


class CloseoutTests(unittest.TestCase):
    def setUp(self):
        self.f=fixture.PublicationTests()
        self.f.setUp()
        self.addCleanup(self.f.doCleanups)

    def published(self,stable=True):
        f=self.f
        if stable:
            # Reuse the stable-channel publication fixture, including exact
            # six asset verification and recovered visibility receipt.
            f.test_stable_latest_policy()
        else:
            f.begin()
            f.until("PUBLISHED")
        self.row=f.row
        self.store=f.store
        self.api=API(self.row)

    def begin(self): self.row=c.begin(self.store,self.api,self.row)
    def step(self): self.row=c.advance(self.store,self.api,self.row)
    def reload(self):
        self.store=RemoteStore(self.store.http)
        self.row=self.store.get(self.row["intent_id"])

    def test_stable_exact_metadata_and_no_republish(self):
        self.published()
        self.begin()
        self.assertTrue(c.pending(self.row))
        self.assertEqual(set(self.row["closeout"]["files"]),{c.SELECTOR,c.CURRENT})
        for _ in range(4): self.step()
        self.assertFalse(c.pending(self.row))
        self.assertEqual(self.row["state"],"PUBLISHED")
        self.assertEqual(self.api.calls,["branch","pr","merge"])
        self.assertEqual(self.api.files[c.SELECTOR],self.row["publication"]["tag"]+"\n")
        self.assertIn("Publication and selector promotion do not certify any installed host",self.api.files[c.CURRENT])

    def test_rc_does_not_read_or_write_selector(self):
        self.published(False)
        self.api.read_files=Mock(side_effect=AssertionError("RC selector read"))
        self.begin()
        self.assertFalse(c.pending(self.row))
        self.assertEqual(self.row["closeout"]["scope"],"RC_NO_STABLE_MUTATION")
        self.assertEqual(self.api.calls,[])

    def test_lost_branch_pr_merge_responses(self):
        self.published()
        self.begin()
        for effect in ("branch","pr","merge"):
            self.api.lost=effect
            with self.assertRaises(ConnectionError):
                self.step()
            self.reload()
            self.step()
        self.assertFalse(c.pending(self.row))
        self.assertEqual(self.api.calls,["branch","pr","merge"])

    def test_public_readback_delayed_and_head_advanced_after_merge(self):
        self.published()
        self.begin()
        self.step()
        self.step()
        self.step()
        self.api.head=C
        self.api.public_stale=True
        with self.assertRaisesRegex(ValueError,"public readback mismatch"):
            self.step()
        self.assertEqual(self.row["state"],"PUBLISHED")
        self.api.public_stale=False
        self.reload()
        self.step()
        self.assertFalse(c.pending(self.row))
        self.assertEqual(self.api.calls.count("merge"),1)

    def test_stale_base_requires_closed_original_then_new_round(self):
        self.published()
        self.begin()
        self.step()
        self.step()
        self.api.head=C
        with self.assertRaisesRegex(ValueError,"protected head advanced"):
            self.step()
        branch=self.row["closeout"]["branch"]
        self.api.prs[branch]["state"]="closed"
        self.step()
        self.assertEqual(self.row["closeout"]["generation"],2)
        self.assertNotEqual(self.row["closeout"]["branch"],branch)
        for _ in range(4): self.step()
        self.assertFalse(c.pending(self.row))
        self.assertEqual(self.api.calls,["branch","pr","branch","pr","merge"])

    def test_drift_before_pr_replans_without_force(self):
        self.published()
        self.begin()
        self.step()
        self.api.head=C
        self.step()
        self.assertEqual(self.row["closeout"]["generation"],2)
        for _ in range(4): self.step()
        self.assertFalse(c.pending(self.row))
        self.assertEqual(self.api.calls,["branch","branch","pr","merge"])

    def test_no_downgrade_or_prerelease_or_latest_drift(self):
        self.published()
        for old in ("v1.999.0\n","v1.0.0-rc.1\n","invalid"):
            self.api.files[c.SELECTOR]=old
            with self.assertRaises(ValueError): self.begin()
        self.api.files[c.SELECTOR]="UNPUBLISHED\n"
        self.api.latest=999
        with self.assertRaisesRegex(ValueError,"not current Latest"): self.begin()
        self.assertEqual(self.api.calls,[])

    def test_failed_gate_or_foreign_commit_never_merge(self):
        self.published()
        self.begin()
        self.step()
        self.step()
        self.api.quality="failure"
        with self.assertRaisesRegex(ValueError,"quality gate failed"): self.step()
        self.api.quality="success"
        self.api.commits[self.row["closeout"]["branch_sha"]]=(A,{},None)
        with self.assertRaisesRegex(ValueError,"metadata PR changed"): self.step()
        self.assertNotIn("merge",self.api.calls)


class AdapterTests(unittest.TestCase):
    def test_exact_two_file_tree_and_parents(self):
        api=g.CloseoutAPI(Mock(),Mock())
        api.commit=Mock(side_effect=lambda sha:{"tree":{"sha":sha},"parents":[{"sha":A}] if sha==B else [{"sha":A},{"sha":B}]})
        old={"VERSION":("100644","blob",A),c.SELECTOR:("100644","blob",A)}
        new={**old,c.SELECTOR:("100644","blob",B),c.CURRENT:("100644","blob",C)}
        api.tree=Mock(side_effect=lambda sha:copy.deepcopy(old if sha==A else new))
        files={c.SELECTOR:"v1.0.0\n",c.CURRENT:"record\n"}
        api.read_files=Mock(return_value=files)
        self.assertTrue(api.verify_commit(A,B,files))
        self.assertTrue(api.verify_commit(A,D,files,B))
        self.assertFalse(api.verify_commit(A,D,files,C))
        new["VERSION"]=("100644","blob",B)
        self.assertFalse(api.verify_commit(A,B,files))

    def test_ancestor_requires_exact_compare_base(self):
        api=g.CloseoutAPI(Mock(),Mock())
        api.http.get.return_value={"status":"ahead","merge_base_commit":{"sha":A},"base_commit":{"sha":A}}
        self.assertTrue(api.is_ancestor(A,B))
        api.http.get.return_value["merge_base_commit"]["sha"]=C
        self.assertFalse(api.is_ancestor(A,B))


if __name__=="__main__":
    unittest.main()
