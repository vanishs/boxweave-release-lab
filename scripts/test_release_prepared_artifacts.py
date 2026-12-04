"""Exercise original architecture ZIPs, package recovery and source drift."""
from datetime import datetime,timedelta,timezone
from pathlib import Path
import unittest
from unittest.mock import Mock,patch
import zipfile

import release_artifact_fetch as f
import release_build_claim as b
import release_candidate as c
import release_prepared_build as build
import test_release_candidate as fixture


class PreparedArtifactTests(unittest.TestCase):
    def setUp(self):
        x=fixture.CandidateTests()
        x.setUp()
        self.addCleanup(x.doCleanups)
        self.x=x
        self.claim={"format":1,"intent_id":"d"*64,"plan_sha256":"e"*64,
                    "tag":x.tag,"source":fixture.SOURCE,"dispatch_source":"c"*40,
                    "run_id":11,"attempt":1}
        self.run={"id":11,"run_attempt":1,"head_sha":"c"*40,"workflow_id":12345,
                  "path":".github/workflows/v1-release-orchestration.yml","event":"workflow_dispatch",
                  "head_branch":"v1","repository":{"id":c.REPO_ID},"head_repository":{"id":c.REPO_ID}}
        self.jobs=[]
        self.artifacts=[]
        self.archives={}
        for i,arch in enumerate(("amd64","arm64",None),1):
            name="prepared-candidate-package" if arch is None else "prepared-candidate-build-"+arch
            path=x.d/f"prepared-{i}.zip"
            with zipfile.ZipFile(path,"w") as z:
                for file in x.assets.iterdir():
                    if arch is None or file.name==f"boxweave-{x.tag}-linux-{arch}":
                        z.write(file,file.name)
            self.add(i,arch,path,name)
        self.api=Mock()
        self.api.get.side_effect=self.get
        self.api.archive.side_effect=lambda aid,path:path.write_bytes(self.archives[aid].read_bytes())

    def add(self,i,arch,path,name):
        now=datetime.now(timezone.utc)
        self.jobs.append({"name":name,"id":100+i,"run_id":11,"run_attempt":1,"head_sha":"c"*40,
                          "status":"completed","conclusion":"success",
                          "started_at":(now-timedelta(minutes=2)).isoformat(),
                          "completed_at":(now-timedelta(seconds=5)).isoformat(),
                          "steps":[{"name":"Package exact prepared candidate" if arch is None else "Build original prepared candidate",
                                    "status":"completed","conclusion":"success"}]})
        self.archives[200+i]=path
        self.artifacts.append({"id":200+i,"name":b.artifact_name(self.claim,arch),
                               "size_in_bytes":path.stat().st_size,"digest":"sha256:"+c.sha(path.read_bytes()),
                               "expired":False,"created_at":(now-timedelta(minutes=1)).isoformat(),
                               "expires_at":(now+timedelta(days=7)).isoformat(),
                               "workflow_run":{"id":11,"head_sha":"c"*40,
                                               "repository_id":c.REPO_ID,"head_repository_id":c.REPO_ID}})

    def get(self,path):
        if path=="actions/runs/11/attempts/1":
            return self.run
        if path=="actions/runs/11/attempts/1/jobs?per_page=100":
            return {"total_count":len(self.jobs),"jobs":self.jobs}
        if path=="actions/runs/11/artifacts?per_page=100":
            return {"total_count":len(self.artifacts),"artifacts":self.artifacts}
        if path.startswith("actions/artifacts/"):
            return next(x for x in self.artifacts if str(x["id"])==path.rsplit("/",1)[1])
        raise AssertionError(path)

    def acquire(self,name="acquired"):
        return f.acquire_prepared(self.api,self.claim,fixture.ROOT,self.x.d/name)

    def test_exact_two_archives_and_recovery(self):
        first=self.acquire()
        second=self.acquire("resume")
        self.assertEqual(first,second)
        self.assertEqual(first["original"]["artifact_id"],203)
        self.assertEqual(first["architecture_origins"]["amd64"]["artifact_id"],201)
        self.assertEqual(first["architecture_origins"]["arm64"]["artifact_id"],202)
        self.assertEqual(first["original"]["dispatch_source"],"c"*40)
        self.assertEqual(first["assets"]["source"],fixture.SOURCE)

    def test_refuse_build_if_original_exists(self):
        for arch in ("amd64","arm64",None):
            with self.assertRaisesRegex(ValueError,"original artifact already exists"):
                build.refuse_existing(self.api,self.claim,arch)

    def test_architecture_bytes_not_substituted(self):
        path=self.archives[201]
        name=f"boxweave-{self.x.tag}-linux-amd64"
        data=(self.x.assets/name).read_bytes()+b"changed"
        with zipfile.ZipFile(path,"w") as z:
            z.writestr(name,data)
        self.artifacts[0].update(size_in_bytes=path.stat().st_size,digest="sha256:"+c.sha(path.read_bytes()))
        with self.assertRaisesRegex(ValueError,"differs from original architecture"):
            self.acquire()

    def test_wrong_producer_attempt_and_missing_arch(self):
        self.jobs[0]["run_attempt"]=2
        with self.assertRaises(ValueError):
            self.acquire()
        self.jobs[0]["run_attempt"]=1
        self.artifacts.pop(0)
        with self.assertRaisesRegex(ValueError,"missing or ambiguous reserved artifact"):
            self.acquire("other")

    def test_wrong_dispatch_sha(self):
        self.run["head_sha"]="b"*40
        with self.assertRaises(ValueError):
            self.acquire()


if __name__=="__main__":
    unittest.main()
