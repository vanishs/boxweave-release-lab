"""Regression of the narrow native lab adapter, not native PASS evidence."""
import os
from pathlib import Path
import subprocess
import unittest
from unittest.mock import patch

import release_isolated_native as lab
import release_native_input as native_input
import release_prepared_evidence as native
import test_release_prepared_evidence as fixture


class IsolatedNativeTests(unittest.TestCase):
    def env(self):
        import json
        return {"GITHUB_ACTIONS":"true","RUNNER_ENVIRONMENT":"github-hosted",
                "GITHUB_EVENT_NAME":"workflow_dispatch","GITHUB_REPOSITORY":lab.TARGET.name,
                "GITHUB_REPOSITORY_ID":str(lab.TARGET.id),"GITHUB_REF":"refs/heads/"+lab.BRANCH,
                "GITHUB_WORKFLOW_REF":lab.TARGET.name+"/"+lab.PATH+"@refs/heads/"+lab.BRANCH,
                "GITHUB_JOB":"prepared-n2","GITHUB_SHA":"a"*40,
                "BW_BUILD_CLAIM":json.dumps(lab.CLAIM),"BW_CANDIDATE_SEAL_SHA256":lab.SEAL}

    def test_exact_native_context(self):
        env=self.env()
        with patch.object(native_input.policy,"git",return_value=lab.SOURCE.encode()):
            self.assertEqual(native_input.prepared_tag(Path.cwd(),env),lab.CLAIM["tag"])
            for key,value in (("GITHUB_REPOSITORY_ID","1428014084"),
                              ("GITHUB_REF","refs/heads/v1"),("GITHUB_JOB","prepare"),
                              ("BW_CANDIDATE_SEAL_SHA256","a"*64)):
                with self.assertRaises(ValueError):
                    native_input.prepared_tag(Path.cwd(),{**env,key:value})
        with patch.object(native_input.policy,"git",return_value=b"b"*40):
            with self.assertRaises(ValueError):
                native_input.prepared_tag(Path.cwd(),env)

    def test_original_lanes_explicit_lab_repository(self):
        x=fixture.PreparedEvidenceTests()
        x.setUp()
        self.addCleanup(x.doCleanups)
        x.api.repository=lab.TARGET
        x.run.update(path=lab.PATH,head_branch=lab.BRANCH,
                     repository={"id":lab.TARGET.id},head_repository={"id":lab.TARGET.id})
        for art in x.arts:
            art["workflow_run"].update(repository_id=lab.TARGET.id,head_repository_id=lab.TARGET.id)
        def collect():
            return native.collect(x.api,x.claim,x.seal,21,1,fixture.DISPATCH,
                                  repository=lab.TARGET,workflow=lab.PATH,head_branch=lab.BRANCH)
        self.assertEqual(len(collect()["lanes"]),30)
        with self.assertRaises(ValueError):
            native.collect(x.api,x.claim,x.seal,21,1,fixture.DISPATCH)
        x.arts[-1]["workflow_run"]["repository_id"]=1428014084
        with self.assertRaises(ValueError):
            collect()

    def test_recovery_collects_exact_original_subset(self):
        x=fixture.PreparedEvidenceTests()
        x.setUp()
        self.addCleanup(x.doCleanups)
        x.api.repository=lab.TARGET
        x.run.update(path=lab.PATH,head_branch=lab.BRANCH,
                     repository={"id":lab.TARGET.id},head_repository={"id":lab.TARGET.id})
        for art in x.arts:
            art["workflow_run"].update(repository_id=lab.TARGET.id,head_repository_id=lab.TARGET.id)
        options={"repository":lab.TARGET,"workflow":lab.PATH,"head_branch":lab.BRANCH}
        others=[lane for lane in native.required_lanes() if lane!=lab.REPAIR_LANE]
        before=native.collect(x.api,x.claim,x.seal,21,1,fixture.DISPATCH,lanes=others,**options)
        repaired=native.collect(x.api,x.claim,x.seal,21,1,fixture.DISPATCH,lanes=[lab.REPAIR_LANE],**options)
        self.assertEqual(len(before),29)
        self.assertEqual(len(repaired),1)
        self.assertEqual(len(native.complete_crosswalk(x.claim,x.seal,before+repaired)["lanes"]),30)
        with self.assertRaises(ValueError):
            native.complete_crosswalk(x.claim,x.seal,before)
        with self.assertRaises(ValueError):
            native.complete_crosswalk(x.claim,x.seal,before+[before[0]])
        with self.assertRaises(ValueError):
            native.collect(x.api,x.claim,x.seal,21,1,fixture.DISPATCH,lanes=others)

    def test_launcher_delegates_other_scripts(self):
        launcher=Path(__file__).resolve().parent/"lab-native-bin/python3"
        env={**os.environ,**self.env(),"BW_ORIGINAL_PYTHON":"/usr/bin/python3"}
        subprocess.run(["sh","-n",str(launcher)],check=True)
        result=subprocess.check_output(["sh",str(launcher),"-c","print('unchanged')"],env=env,text=True)
        self.assertEqual(result,"unchanged\n")


if __name__=="__main__":
    unittest.main()
