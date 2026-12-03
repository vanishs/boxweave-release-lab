"""Faithful Git object and non-force-ref fixture, not live GitHub proof."""
import base64
import hashlib
import json
import unittest

import release_intent as ri
from release_intent_remote_store import RemoteStore, REF, REF_PATH
from test_release_intent import Api, plan, C, good_check


class GitFixture:
    def __init__(self):
        self.objects = {}
        self.calls = []
        self.lost = False
        self.head = None
        self.seed()

    def seed(self):
        b = self.post("git/blobs", {"content": '{"format":1,"intents":{}}', "encoding": "utf-8"})
        t = self.post("git/trees", {"tree": [{"path": "journal.json", "mode": "100644", "type": "blob", "sha": b["sha"]}]})
        self.head = self.post("git/commits", {"message": "seed", "tree": t["sha"], "parents": []})["sha"]
        self.calls.clear()

    def post(self, path, data):
        sha = hashlib.sha1(json.dumps([path, data], sort_keys=True).encode()).hexdigest()
        if path == "git/blobs":
            raw = data["content"].encode()
            row = {"sha": sha, "size": len(raw), "encoding": "base64", "content": base64.b64encode(raw).decode()}
        elif path == "git/trees":
            row = {"sha": sha, "truncated": False, "tree": data["tree"]}
        elif path == "git/commits":
            row = {"sha": sha, "tree": {"sha": data["tree"]},
                   "parents": [{"sha": s} for s in data["parents"]]}
        else:
            raise AssertionError(path)
        self.objects[path+"/"+sha] = row
        return {"sha": sha}

    def get(self, path):
        if path == REF_PATH:
            return {"ref": REF, "object": {"type": "commit", "sha": self.head}}
        return self.objects[path]

    def patch(self, path, data):
        assert path == "git/refs/heads/release-intent-journal" and data["force"] is False
        parent = self.objects["git/commits/"+data["sha"]]["parents"][0]["sha"]
        if parent != self.head:
            raise ValueError("non-fast-forward rejected")
        self.head = data["sha"]
        self.calls.append(data)
        if self.lost:
            self.lost = False
            raise ConnectionError("lost journal reply")


class RemoteStoreTests(unittest.TestCase):
    def test_lost_admission_reply_and_resume(self):
        g = GitFixture()
        s = RemoteStore(g)
        g.lost = True
        with self.assertRaises(ConnectionError):
            ri.admit(s, plan(), run_id=1, actor="fixture")
        s = RemoteStore(g)
        row = ri.admit(s, plan(), run_id=2, actor="other")
        self.assertEqual(row["run_id"], 1)
        self.assertEqual(len(g.calls), 1)
        self.assertEqual(s.reserved_tags(), ["v1.0.1"])
        with self.assertRaisesRegex(ValueError, "owns the tag"):
            ri.admit(s, plan(source=C), run_id=3, actor="other")
        row = ri.advance(s, Api(), row)
        self.assertEqual(s.get(row["intent_id"])["state"], "BRANCH_PENDING")

    def test_full_remote_restart_after_merge(self):
        g = GitFixture()
        api = Api()
        row = ri.admit(RemoteStore(g), plan(), run_id=1, actor="fixture")
        key = row["intent_id"]
        api.checks = [good_check()]
        for _ in range(10):
            s = RemoteStore(g)
            row = s.get(key)
            if row["state"] == "MERGE_PENDING":
                break
            ri.advance(s, api, row)
        self.assertEqual(row["state"], "MERGE_PENDING")
        api.fail_after = "merge"
        with self.assertRaises(ConnectionError):
            ri.advance(RemoteStore(g), api, row)
        s = RemoteStore(g)
        result = ri.advance(s, api, s.get(key))
        self.assertEqual(result["state"], "SOURCE_READY")
        self.assertEqual(result["merged_source"], C)
        self.assertEqual(api.calls, ["branch", "pr", "merge"])

    def test_stale_parent_and_nonforce(self):
        g = GitFixture()
        s = RemoteStore(g)
        parent, data = s.read()
        ri.admit(s, plan(), run_id=1, actor="fixture")
        with self.assertRaisesRegex(ValueError, "non-fast-forward"):
            s.replace(parent, data)
        self.assertTrue(all(c["force"] is False for c in g.calls))

    def test_lost_transition_reply(self):
        g = GitFixture()
        s = RemoteStore(g)
        row = ri.admit(s, plan(), run_id=1, actor="fixture")
        g.lost = True
        with self.assertRaises(ConnectionError):
            ri.advance(s, Api(), row)
        original = RemoteStore(g).get(row["intent_id"])
        self.assertEqual(original["state"], "BRANCH_PENDING")
        api = Api()
        result = ri.advance(RemoteStore(g), api, original)
        self.assertEqual(result["state"], "BRANCH_READY")
        self.assertEqual(api.calls, ["branch"])


if __name__ == "__main__":
    unittest.main()
