import copy
from datetime import datetime, timedelta, timezone
import io
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock, patch
import urllib.error
import zipfile

import release_artifact_fetch as f
import release_candidate as c
import release_native_input as n
import test_release_candidate as fixture
from test_release_candidate import SOURCE, ROOT


def page(key, values):
    return {"total_count": len(values), key: values}


class AcquisitionTests(unittest.TestCase):
    def setUp(self):
        # Reuse the existing exact six-file and original metadata fixture.
        self.fixture = fixture.CandidateTests()
        self.fixture.setUp()
        self.addCleanup(self.fixture.doCleanups)
        x = self.fixture
        now = datetime.now(timezone.utc)
        x.job.update(started_at=(now-timedelta(minutes=2)).isoformat(),
                     completed_at=(now-timedelta(seconds=10)).isoformat())
        x.meta.update(created_at=(now-timedelta(minutes=1)).isoformat(),
                      expires_at=(now+timedelta(days=7)).isoformat())
        x.run["status"] = "in_progress"
        self.api = Mock()
        self.results = {
            "actions/workflows/417231961/runs?event=push&head_sha="+SOURCE+"&per_page=100":
                page("workflow_runs", [x.run]),
            "actions/runs/11/attempts/1/jobs?per_page=100": page("jobs", [x.job]),
            "actions/runs/11/artifacts?per_page=100": page("artifacts", [x.meta]),
            "actions/artifacts/13": x.meta,
        }
        self.api.get.side_effect = lambda path: copy.deepcopy(self.results[path])
        self.api.archive.side_effect = lambda aid, dest: dest.write_bytes(x.archive.read_bytes())

    def test_acquire_original_and_stage(self):
        x = self.fixture
        output = x.d/"acquired"
        seal = f.acquire_rc(self.api,SOURCE,x.tag,ROOT,output,11,0)
        self.assertEqual(seal["original"]["artifact_id"],13)
        self.api.archive.assert_called_once()
        self.assertEqual(self.api.archive.call_args.args[0],13)
        sp = x.d/"seal.json"
        sp.write_text(json.dumps(seal))
        staged = x.d/"candidate"
        with patch.object(n.subprocess,"check_output",return_value=json.dumps({"version":x.tag[1:],"commit":SOURCE}).encode()):
            digest = n.stage(output,sp,ROOT,x.tag,SOURCE,staged)
        self.assertEqual(digest,seal["assets"]["files"][f"boxweave-{x.tag}-linux-amd64"]["sha256"])
        self.assertEqual(staged.read_bytes(),(x.assets/f"boxweave-{x.tag}-linux-amd64").read_bytes())

    def test_expired_or_wrong_run_or_attempt(self):
        x = self.fixture
        for key,value,other in [("run_attempt",2,False),("expired",True,True),
                                ("conclusion","failure",None)]:
            row = x.meta if other else x.run if other is False else x.job
            old = row[key]
            row[key] = value
            with self.assertRaises(ValueError):
                f.original_rc(self.api,SOURCE,x.tag,11,0)
            row[key] = old
        with self.assertRaisesRegex(ValueError,"wrong original"):
            f.original_rc(self.api,SOURCE,x.tag,99,0)
        self.api.archive.assert_not_called()

    def test_ambiguous_run_and_incomplete_inventory(self):
        x = self.fixture
        key = next(iter(self.results))
        self.results[key] = page("workflow_runs",[x.run,{**x.run,"id":99}])
        with self.assertRaisesRegex(ValueError,"ambiguous"):
            f.original_rc(self.api,SOURCE,x.tag,seconds=0)
        self.results[key] = {"total_count":2,"workflow_runs":[x.run]}
        with self.assertRaisesRegex(ValueError,"incomplete"):
            f.original_rc(self.api,SOURCE,x.tag,seconds=0)

    def test_archive_corruption_stops_before_stage(self):
        x = self.fixture
        self.api.archive.side_effect = lambda aid,dest: dest.write_bytes(b"not the original")
        with self.assertRaisesRegex(ValueError,"digest/size mismatch"):
            f.acquire_rc(self.api,SOURCE,x.tag,ROOT,x.d/"acquired",11,0)
        self.assertFalse((x.d/"acquired").exists())

    def test_stage_rejects_tamper_and_foreign_identity(self):
        x = self.fixture
        output = x.d/"acquired"
        seal = f.acquire_rc(self.api,SOURCE,x.tag,ROOT,output,11,0)
        sp=x.d/"seal.json"
        sp.write_text(json.dumps(seal))
        (output/"install.sh").write_bytes(b"foreign")
        with patch.object(n.subprocess,"check_output") as execute:
            with self.assertRaises(ValueError):
                n.stage(output,sp,ROOT,x.tag,SOURCE,x.d/"candidate")
            execute.assert_not_called()


class RedirectTests(unittest.TestCase):
    def test_archive_redirect_uses_no_token(self):
        client=f.Actions("test-token")
        client._opener=Mock()
        first=urllib.error.HTTPError("https://api.github.com",302,"redirect",
                    {"Location":"https://artifact.example.invalid/signed?key=fixture"},None)
        client._opener.open.side_effect=[first,io.BytesIO(b"zip")]
        with tempfile.TemporaryDirectory() as d:
            path=Path(d)/"a.zip"
            client.archive(13,path)
            self.assertEqual(path.read_bytes(),b"zip")
        calls=client._opener.open.call_args_list
        self.assertEqual(calls[0].args[0].get_header("Authorization"),"Bearer test-token")
        self.assertIsNone(calls[1].args[0].get_header("Authorization"))
        self.assertEqual(calls[1].args[0].full_url,"https://artifact.example.invalid/signed?key=fixture")

    def test_no_write_endpoint(self):
        client=f.Actions("test-token")
        with self.assertRaises(ValueError):
            client.request("releases")


if __name__=="__main__":
    unittest.main()
