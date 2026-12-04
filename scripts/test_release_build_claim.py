import unittest

import release_build_claim as b
import release_intent as i
from test_release_intent_remote_store import GitFixture
from release_intent_remote_store import RemoteStore
from test_release_intent import Api, A, B, C, plan


class BuildClaimTests(unittest.TestCase):
    def ready(self):
        self.git = GitFixture()
        self.store = RemoteStore(self.git)
        row = i.admit(self.store,plan(change=False),run_id=7,actor="fixture")
        row = i.advance(self.store,Api(),row)
        self.result={"state":"SOURCE_READY","intent_id":row["intent_id"],
                     "plan_sha256":row["plan_sha256"],"prepared_source":row["merged_source"],
                     "tag":row["plan"]["tag"]}

    def test_claim_once_and_resume(self):
        self.ready()
        old,new=b.bind(self.store,self.result,7,1,A)
        self.assertTrue(new)
        self.assertEqual(b.bind(RemoteStore(self.git),self.result,8,1,C),(old,False))
        self.assertEqual(b.bind(RemoteStore(self.git),self.result,7,2,A),(old,False))
        self.assertTrue(b.artifact_name(old,"amd64").endswith("-7-1"))

    def test_lost_claim_response_never_builds_again(self):
        self.ready()
        self.git.lost=True
        with self.assertRaises(ConnectionError):
            b.bind(self.store,self.result,7,1,A)
        claim,new=b.bind(RemoteStore(self.git),self.result,8,1,A)
        self.assertFalse(new)
        self.assertEqual(claim["run_id"],7)

    def test_original_attempt_required(self):
        self.ready()
        claim,_=b.bind(self.store,self.result,7,1,A)
        env={"GITHUB_ACTIONS":"true","GITHUB_EVENT_NAME":"workflow_dispatch",
             "GITHUB_REPOSITORY":"vanishs/boxweave","GITHUB_REF":"refs/heads/v1",
             "GITHUB_REF_PROTECTED":"true","GITHUB_SHA":A,"GITHUB_RUN_ID":"7","GITHUB_RUN_ATTEMPT":"1"}
        b.build_context(claim,env)
        for key,value in [("GITHUB_RUN_ATTEMPT","2"),("GITHUB_RUN_ID","8"),("GITHUB_SHA",B)]:
            with self.assertRaises(ValueError):
                b.build_context(claim,{**env,key:value})

    def test_mismatched_prepared_source(self):
        self.ready()
        with self.assertRaises(ValueError):
            b.bind(self.store,{**self.result,"prepared_source":C},7,1,A)


if __name__=="__main__":
    unittest.main()
