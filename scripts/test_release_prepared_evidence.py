"""Synthetic complete 30-lane evidence consumer, not native acceptance."""
import copy
import json
from datetime import datetime, timedelta, timezone
from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock, patch
import zipfile

import release_acceptance as a
import release_artifact_fetch as f
import release_build_claim as b
import release_candidate as c
import release_prepared_evidence as n
import test_pr191_s2_witness_map as w
import test_release_candidate as fixture

SOURCE=w.SOURCE
DISPATCH="c"*40


def good_step(name):
    return {"name":name,"status":"completed","conclusion":"success"}


class PreparedEvidenceTests(unittest.TestCase):
    def setUp(self):
        x=fixture.CandidateTests()
        x.setUp()
        self.addCleanup(x.doCleanups)
        self.x=x
        self.claim={"format":1,"intent_id":"d"*64,"plan_sha256":"e"*64,"tag":x.tag,
                    "source":SOURCE,"dispatch_source":DISPATCH,"run_id":11,"attempt":1}
        self.seal={"format":1,"intent_id":self.claim["intent_id"],"build_claim":self.claim,
                   "assets":c.asset_identity(x.assets,x.tag,SOURCE,fixture.ROOT),
                   "original":{"artifact_id":13},"architecture_origins":{}}
        for arch in ("amd64","arm64"):
            self.seal["architecture_origins"][arch]={"binary":self.seal["assets"]["files"][f"boxweave-{x.tag}-linux-{arch}"]}
        self.run={"id":21,"run_attempt":1,"head_sha":DISPATCH,"path":n.WORKFLOW,
                  "workflow_id":12345,"event":"workflow_dispatch","head_branch":"v1",
                  "repository":{"id":c.REPO_ID},"head_repository":{"id":c.REPO_ID}}
        self.jobs=[]
        self.arts=[]
        self.archives={}
        self.receipts={}
        now=datetime.now(timezone.utc)
        self.start=(now-timedelta(minutes=3)).isoformat()
        self.end=(now-timedelta(seconds=5)).isoformat()
        self.created=(now-timedelta(minutes=1)).isoformat()
        self.expires=(now+timedelta(days=7)).isoformat()
        for i,lane in enumerate(n.required_lanes(),1):
            job="prepared-s25" if lane=="s25" else "prepared-n2"
            env={"GITHUB_JOB":job,"GITHUB_RUN_ID":"21","GITHUB_RUN_ATTEMPT":"1","GITHUB_SHA":DISPATCH}
            digest=self.seal["assets"]["files"][f"boxweave-{x.tag}-linux-amd64"]["sha256"]
            raw=("\n".join(w.fixture(lane)).replace(w.BINARY,digest)+"\n").encode()
            with patch("release_native_input.prepared_tag",return_value=x.tag):
                receipt=n.make_receipt(raw,lane,self.claim,self.seal,env)
            self.receipts[lane]=receipt
            steps=["Acquire exact prepared candidate","Retain exact native receipt",
                   "Require original S25 assertions" if lane=="s25" else "Require original installed lane assertions"]
            self.jobs.append({"name":"prepared-native-s25" if lane=="s25" else f"prepared-native-n2-{lane}",
                              "id":100+i,"run_id":21,"run_attempt":1,"head_sha":DISPATCH,
                              "status":"completed","conclusion":"success","started_at":self.start,
                              "completed_at":self.end,"steps":[good_step(s) for s in steps]})
            self.add_receipt(lane,i)
        self.api=Mock()
        self.api.get.side_effect=self.get
        self.api.archive.side_effect=lambda aid,path:path.write_bytes(self.archives[aid].read_bytes())

    def add_receipt(self,lane,i):
        path=self.x.d/f"native-{i}.zip"
        with zipfile.ZipFile(path,"w") as z:
            z.writestr("native.json",json.dumps(self.receipts[lane],sort_keys=True))
        aid=200+i
        self.archives[aid]=path
        meta={"id":aid,"name":n.native_name(self.claim,lane,21,1),"expired":False,
              "size_in_bytes":path.stat().st_size,"digest":"sha256:"+c.sha(path.read_bytes()),
              "created_at":self.created,"expires_at":self.expires,
              "workflow_run":{"id":21,"head_sha":DISPATCH,"repository_id":c.REPO_ID,"head_repository_id":c.REPO_ID}}
        if len(self.arts)>=i:
            self.arts[i-1]=meta
        else:
            self.arts.append(meta)

    def get(self,path):
        if path=="actions/runs/21/attempts/1":
            return self.run
        if path=="actions/runs/21/attempts/1/jobs?per_page=100":
            return {"total_count":len(self.jobs),"jobs":self.jobs}
        if path=="actions/runs/21/artifacts?per_page=100":
            return {"total_count":len(self.arts),"artifacts":self.arts}
        if path.startswith("actions/artifacts/"):
            return next(x for x in self.arts if str(x["id"])==path.rsplit("/",1)[1])
        raise AssertionError(path)

    def collect(self):
        return n.collect(self.api,self.claim,self.seal,21,1,DISPATCH)

    def test_complete_original_lanes_and_report(self):
        result=self.collect()
        self.assertEqual(len(result["lanes"]),30)
        report=a.report(self.claim,self.seal,result,{"source":SOURCE,"app_id":15368,"check_id":1,"conclusion":"success"})
        self.assertEqual(report["state"],"CANDIDATE_CORE_ACCEPTANCE_PASS")
        self.assertFalse(report["publication_authorized"])
        self.assertEqual(report["coverage"]["native_arm64_lifecycle"],"NOT_RUN")

    def test_missing_failed_or_wrong_digest(self):
        last=self.jobs.pop()
        with self.assertRaisesRegex(ValueError,"missing or ambiguous"):
            self.collect()
        self.jobs.append(last)
        self.jobs[-1]["conclusion"]="failure"
        with self.assertRaises(ValueError):
            self.collect()
        self.jobs[-1]["conclusion"]="success"
        lane=n.required_lanes()[-1]
        self.receipts[lane]["report"]["candidate_sha256"]="f"*64
        self.add_receipt(lane,30)
        with self.assertRaisesRegex(ValueError,"receipt binding mismatch"):
            self.collect()

    def test_wrong_step_and_expired(self):
        self.jobs[0]["steps"].pop()
        with self.assertRaisesRegex(ValueError,"missing successful"):
            self.collect()
        self.jobs[0]["steps"].append(good_step("Require original S25 assertions" if n.required_lanes()[0]=="s25" else "Require original installed lane assertions"))
        self.arts[0]["expired"]=True
        with self.assertRaisesRegex(ValueError,"expired"):
            self.collect()

    def test_report_refuses_incomplete_or_replaced_proof(self):
        result=self.collect()
        quality={"source":SOURCE,"app_id":15368,"check_id":1,"conclusion":"success"}
        bad=copy.deepcopy(result)
        bad["lanes"].pop()
        with self.assertRaises(ValueError):
            a.report(self.claim,self.seal,bad,quality)
        bad=copy.deepcopy(result)
        bad["lanes"][0]["receipt"]["report"]["candidate_sha256"]="f"*64
        with self.assertRaises(ValueError):
            a.report(self.claim,self.seal,bad,quality)
        with self.assertRaises(ValueError):
            a.report(self.claim,self.seal,result,{**quality,"source":DISPATCH})

    def test_quality_check_exact_app(self):
        check={"name":"quality-gate","head_sha":SOURCE,"app":{"id":15368},"id":1,
               "status":"completed","conclusion":"success"}
        self.assertEqual(a.quality_check([check],SOURCE)["check_id"],1)
        with self.assertRaises(ValueError):
            a.quality_check([{**check,"app":{"id":999}}],SOURCE)
        with self.assertRaises(ValueError):
            a.quality_check([check,{**check,"id":2,"status":"in_progress","conclusion":None}],SOURCE)

    def test_history_only_same_tree_and_known_step(self):
        run={**self.run,"path":a.REGRESSION_WORKFLOW,"status":"completed","conclusion":"success"}
        job={**self.jobs[0],"name":a.REGRESSION_JOB,"steps":[good_step(a.REGRESSION_STEP)]}
        with patch.object(a.policy,"git",return_value=b"f"*40):
            proof=a.reuse_source_regression(fixture.ROOT,SOURCE,run,job,a.REGRESSION_STEP)
            self.assertIn("native_lanes",proof["does_not_satisfy"])
            with self.assertRaises(ValueError):
                a.reuse_source_regression(fixture.ROOT,SOURCE,run,job,"other")
        with patch.object(a.policy,"git",side_effect=[b"e"*40,b"f"*40]):
            with self.assertRaisesRegex(ValueError,"source inputs changed"):
                a.reuse_source_regression(fixture.ROOT,SOURCE,run,job,a.REGRESSION_STEP)


if __name__=="__main__":
    unittest.main()
