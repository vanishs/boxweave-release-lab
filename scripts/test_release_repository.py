"""Isolated repository boundary tests, using only fixture transports."""
import json
import unittest
from unittest.mock import Mock

from release_repository import PRODUCTION, isolated_config
from release_intent_http import Transport
from release_intent_github import GithubIntentAPI
from release_intent_remote_store import RemoteStore
import release_intent as intent
import release_publication as pub
from test_release_intent import plan
from test_release_intent_http import Response
from test_release_intent_remote_store import GitFixture


def config(**changes):
    return {"format":1,"repository":"example/boxweave-fixture","repository_id":1234567,
            "reviewed_by":"fixture","purpose":"ISOLATED_RELEASE_ACCEPTANCE",**changes}


class RepositoryTests(unittest.TestCase):
    def test_never_alias_production_or_arbitrary_url(self):
        for bad in (config(repository="vanishs/boxweave"),config(repository="VANISHS/BOXWEAVE"),
                    config(repository_id=PRODUCTION.id),config(repository="https://example.com/a"),
                    config(repository="example/../other"),config(repository_id=True)):
            with self.assertRaises(ValueError):
                isolated_config(bad)

    def test_isolated_transport_binds_verified_id_before_write(self):
        target=isolated_config(config())
        t=Transport("fixture",repository=target)
        t._opener=Mock()
        with self.assertRaisesRegex(ValueError,"scoped write"):
            t.post("git/blobs",{"content":"fixture"})
        t._opener.open.assert_not_called()
        t._opener.open.return_value=Response(json.dumps({"full_name":target.name,"id":999,"permissions":{"push":True}}).encode())
        with self.assertRaises(ValueError):
            t.require_write_access()
        import hashlib
        repo={"full_name":target.name,"id":target.id,"permissions":{"push":False}}
        raw=b'{"format":1,"intents":{}}\n'
        sha=hashlib.sha1(b"blob "+str(len(raw)).encode()+b"\0"+raw).hexdigest()
        t._opener.open.side_effect=[Response(json.dumps(repo).encode()),
            Response(json.dumps({"total_count":1,"repositories":[repo]}).encode()),
            Response(json.dumps({"sha":sha}).encode())]
        t.require_write_access()
        t._opener.open.side_effect=None
        t._opener.open.return_value=Response(b'{"sha":"fixture"}')
        t.post("git/blobs",{"content":"fixture"})
        self.assertEqual(t._opener.open.call_args.args[0].full_url,target.api+"git/blobs")
        with self.assertRaisesRegex(ValueError,"transport repository mismatch"):
            GithubIntentAPI(t)

    def test_same_controller_isolated_pr_and_lost_merge(self):
        from release_isolated_experiment import exercise
        from test_release_intent import Api,A,B,C,good_check
        target=isolated_config(config())
        g=GitFixture()
        store=RemoteStore(g,repository=target)
        api=Api()
        api.repository=target
        api.read_version=lambda sha:"1.0.0"
        original=api.create_pr
        def create(*args):
            original(*args)
            api.pr["repository"]=target.name
        api.create_pr=create
        result=exercise(store,api,target,A,11,"fixture",budget=0)
        self.assertEqual(result["state"],"PR_READY")
        api.checks=[good_check()]
        api.fail_after="merge"
        with self.assertRaises(ConnectionError):
            exercise(store,api,target,A,11,"fixture",budget=0)
        result=exercise(RemoteStore(g,repository=target),api,target,C,22,"fixture",
                        resume_id=result["intent_id"],budget=0)
        self.assertEqual(result["state"],"SOURCE_READY")
        self.assertEqual(api.calls,["branch","pr","merge"])
        self.assertEqual(result["publication"],"NOT_SUPPORTED")

    def test_journal_cannot_cross_target_or_publish(self):
        target=isolated_config(config())
        g=GitFixture()
        s=RemoteStore(g,repository=target)
        with self.assertRaisesRegex(ValueError,"repository identity"):
            intent.admit(s,plan(),run_id=1,actor="fixture")
        p={**plan(),"repository_identity":target.plan_identity()}
        row=intent.admit(s,p,run_id=1,actor="fixture")
        with self.assertRaisesRegex(ValueError,"repository identity"):
            RemoteStore(g).read()
        with self.assertRaisesRegex(ValueError,"repository identity"):
            pub.checked_report(row,{})
        self.assertEqual(s.get(row["intent_id"]),row)


if __name__=="__main__":
    unittest.main()
