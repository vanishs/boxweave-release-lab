from datetime import datetime, timezone
import copy
import struct
import tempfile
import unittest
from unittest.mock import patch
import warnings
from pathlib import Path
import zipfile

import release_candidate as c
import v1_release_manifest as manifest
from test_v1_stable_gate import ROOT, SOURCE

NOW = datetime(2026, 12, 3, tzinfo=timezone.utc)
INTENT = "a"*64


class CandidateTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.d = Path(self.temp.name)
        self.assets = self.d/"assets"
        self.assets.mkdir()
        self.tag = "v"+(ROOT/"VERSION").read_text().strip()+"-rc.1"
        for arch, machine in manifest.MACHINES.items():
            data = bytearray(64)
            data[:6] = b"\x7fELF\x02\x01"
            struct.pack_into("<H", data, 18, machine)
            (self.assets/f"boxweave-{self.tag}-linux-{arch}").write_bytes(data)
        manifest.assemble(self.assets, self.tag, SOURCE, ROOT/"install.sh")
        self.archive = self.d/"candidate.zip"
        self.pack()
        git = patch.object(c.policy, "git", return_value=SOURCE.encode())
        git.start()
        self.addCleanup(git.stop)
        self.run = {"id": 11, "run_attempt": 1, "head_sha": SOURCE,
                    "repository": {"id": c.REPO_ID}, "head_repository": {"id": c.REPO_ID},
                    "workflow_id": 417231961, "event": "push", "head_branch": "release/"+self.tag}
        self.job = {"id": 12, "run_id": 11, "run_attempt": 1, "head_sha": SOURCE,
                    "name": "v1-exact-source-two-arch-manifest",
                    "status": "completed", "conclusion": "success",
                    "started_at": "2026-12-02T00:00:00Z", "completed_at": "2026-12-02T00:02:00Z"}
        self.meta = {"id": 13, "name": "v1-release-candidate-manifest", "workflow_run": {"id": 11, "head_sha": SOURCE, "repository_id": c.REPO_ID, "head_repository_id": c.REPO_ID},
                     "expired": False, "expires_at": "2027-01-01T00:00:00Z",
                     "created_at": "2026-12-02T00:01:00Z"}
        self.update_digest()

    def pack(self):
        with zipfile.ZipFile(self.archive, "w") as z:
            for f in self.assets.iterdir():
                z.write(f, f.name)

    def update_digest(self):
        self.meta.update(size_in_bytes=self.archive.stat().st_size,
                         digest="sha256:"+c.sha(self.archive.read_bytes()))

    def seal(self):
        return c.seal(self.assets, self.tag, SOURCE, ROOT, self.archive, self.meta, self.run, 1,
                      self.job, INTENT, NOW)

    def test_exact_rc_and_reverify(self):
        s = self.seal()
        self.assertEqual(s["original"]["artifact_id"], 13)
        self.assertEqual(len(s["assets"]["files"]), 6)
        self.assertEqual(c.reverify(s,self.assets,ROOT,self.archive,self.meta,self.run,1,self.job,NOW),s)

    def test_wrong_attempt_job_and_source(self):
        for obj, key, wrong in [(self.run,"run_attempt",2),(self.job,"conclusion","failure"),
                                (self.job,"head_sha","b"*40),(self.job,"run_attempt",2),
                                (self.meta,"workflow_run",{"id":99,"head_sha":SOURCE})]:
            old = obj[key]
            obj[key] = wrong
            with self.subTest(key=key), self.assertRaises(ValueError):
                self.seal()
            obj[key] = old

    def test_wrong_workflow_job_or_repository(self):
        for row,key,value in [(self.run,"workflow_id",999),(self.run,"head_branch","v1"),
                              (self.job,"name","unrelated-green-job"),
                              (self.meta,"name","foreign-candidate"),
                              (self.run,"repository",{"id":1})]:
            old = row[key]
            row[key] = value
            with self.assertRaises(ValueError):
                self.seal()
            row[key] = old

    def test_wrong_checkout(self):
        with patch.object(c.policy,"git",return_value=b"b"*40):
            with self.assertRaisesRegex(ValueError,"checkout mismatch"):
                self.seal()

    def test_expired_and_wrong_creation_window(self):
        for key, value in [("expired",True),("expires_at","2026-12-02T00:00:00Z"),
                           ("created_at","2026-12-01T00:00:00Z")]:
            old = self.meta[key]
            self.meta[key] = value
            with self.assertRaises(ValueError):
                self.seal()
            self.meta[key] = old

    def test_modified_asset_and_archive(self):
        f = self.assets/"install.sh"
        old = f.read_bytes()
        f.write_bytes(old+b"x")
        with self.assertRaises(ValueError):
            self.seal()
        f.write_bytes(old)
        with self.archive.open("ab") as out:
            out.write(b"x")
        with self.assertRaises(ValueError):
            self.seal()

    def test_repack_same_files_not_original(self):
        original = self.seal()
        self.meta["id"] = 14
        with self.assertRaisesRegex(ValueError,"identity changed"):
            c.reverify(original,self.assets,ROOT,self.archive,self.meta,self.run,1,self.job,NOW)

    def test_archive_extra_path_and_wrong_member(self):
        for name in ("../foreign", "install.sh"):
            self.pack()
            with warnings.catch_warnings(), zipfile.ZipFile(self.archive,"a") as z:
                warnings.simplefilter("ignore", UserWarning)
                z.writestr(name,b"x")
            self.update_digest()
            with self.assertRaises(ValueError):
                self.seal()


if __name__ == "__main__":
    unittest.main()
