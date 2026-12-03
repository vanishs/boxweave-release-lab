import copy
import unittest
from unittest.mock import Mock

import release_intent as ri

A, B, C = "a"*40, "b"*40, "c"*40


def plan(source=A, tag="v1.0.1", change=True):
    version = tag[1:].split("-")[0]
    p = {"status": "proposed", "inventory_scope": "authenticated", "candidate_source": source,
         "tag": tag, "version": version, "binary_version": tag[1:],
         "channel": "rc" if "-rc." in tag else "stable", "version_change": change}
    if change:
        p["version_pr"] = {"base": "v1", "expected_base_sha": source, "files": {"VERSION": version+"\n"}}
    return p


class Store:
    def __init__(self):
        self.rows = {}
        self.tags = {}

    def create_or_get(self, row):
        tag = row["plan"].get("tag")
        old = self.tags.get(tag) if tag else None
        if old:
            return copy.deepcopy(self.rows[old])
        key = row["intent_id"]
        self.rows.setdefault(key, copy.deepcopy(row))
        if tag:
            self.tags[tag] = key
        return copy.deepcopy(self.rows[key])

    def cas(self, key, revision, row):
        if self.rows[key]["revision"] != revision:
            raise ValueError("stale revision")
        self.rows[key] = copy.deepcopy(row)


class Api:
    def __init__(self):
        self.head = A
        self.branch = None
        self.pr = None
        self.calls = []
        self.checks = []
        self.fail_after = None

    def protected_head(self):
        return self.head

    def read_version(self, source):
        return "1.0.1"

    def read_branch(self, branch):
        return self.branch

    def verify_version_commit(self, source, commit, version, *, branch=None):
        return source == A and ((commit==B and branch is None) or (commit==C and branch==B)) and version == "1.0.1"

    def effect(self, name):
        self.calls.append(name)
        if self.fail_after == name:
            self.fail_after = None
            raise ConnectionError("lost reply")

    def create_version_branch(self, branch, source, version):
        self.branch = B
        self.effect("branch")

    def read_pr(self, branch):
        return copy.deepcopy(self.pr)

    def create_pr(self, branch, head, intent_id):
        self.pr = {"number": 42, "head_ref": branch, "head_sha": head,
                   "base_ref": "v1", "base_sha": A, "repository": "vanishs/boxweave",
                   "intent_id": intent_id, "state": "open", "merged": False,
                   "mergeable": True, "merge_state": "clean"}
        self.effect("pr")

    def check_runs(self, head):
        return self.checks

    def merge_pr(self, number, expected_head):
        assert number == 42 and expected_head == B
        self.head = C
        self.pr.update(merged=True, state="closed", merge_commit_sha=C)
        self.effect("merge")


def good_check(identity=1, status="completed", conclusion="success"):
    return {"id": identity, "name": "quality-gate", "head_sha": B,
            "app": {"id": 15368}, "status": status, "conclusion": conclusion}


class IntentTests(unittest.TestCase):
    def setUp(self):
        self.store, self.api = Store(), Api()
        self.record = ri.admit(self.store, plan(), run_id=1, actor="fixture")

    def step(self):
        self.record = ri.advance(self.store, self.api, self.record)
        return self.record["state"]

    def until(self, state):
        for _ in range(10):
            if self.record["state"] == state:
                return
            self.step()
        self.fail("did not reach " + state)

    def test_success_wait_and_normal_merge(self):
        self.until("PR_READY")
        self.assertEqual(self.step(), "PR_READY")
        self.api.checks = [good_check()]
        self.until("SOURCE_READY")
        self.assertEqual(self.record["merged_source"], C)
        self.assertEqual(self.api.calls, ["branch", "pr", "merge"])

    def test_duplicate_and_conflict(self):
        again = ri.admit(self.store, plan(), run_id=2, actor="other")
        self.assertEqual(again, self.record)
        with self.assertRaisesRegex(ValueError, "owns the tag"):
            ri.admit(self.store, plan(source=C), run_id=3, actor="other")

    def test_audit_never_admitted(self):
        p = plan()
        p["inventory_scope"] = "public_only"
        with self.assertRaises(ValueError):
            ri.admit(self.store, p, run_id=2, actor="fixture")

    def test_unexpected_pr_files(self):
        p = plan()
        p["version_pr"]["files"]["install.sh"] = "changed"
        with self.assertRaises(ValueError):
            ri.new_intent(p, run_id=2, actor="fixture")

    def test_head_drift(self):
        self.api.head = C
        self.assertEqual(self.step(), "BLOCKED")
        self.assertEqual(self.api.calls, [])

    def test_check_origin_and_retry(self):
        self.until("PR_READY")
        foreign = {**good_check(), "app": {"id": 9}}
        self.api.checks = [foreign, good_check(), good_check(2, "in_progress", None)]
        self.assertEqual(self.step(), "PR_READY")
        self.api.checks[-1] = good_check(2, conclusion="failure")
        self.assertEqual(self.step(), "BLOCKED")
        self.assertNotIn("merge", self.api.calls)

    def test_lost_effects_reconcile(self):
        for pending, effect, ready in (("BRANCH_PENDING", "branch", "BRANCH_READY"),
                                       ("PR_PENDING", "pr", "PR_READY"),
                                       ("MERGE_PENDING", "merge", "SOURCE_READY")):
            self.api.checks = [good_check()]
            self.until(pending)
            self.api.fail_after = effect
            with self.assertRaises(ConnectionError):
                self.step()
            # Reload original durable record; do not repeat a completed effect.
            self.record = copy.deepcopy(self.store.rows[self.record["intent_id"]])
            self.assertEqual(self.step(), ready)
        self.assertEqual(self.api.calls, ["branch", "pr", "merge"])

    def test_permission_denial_no_success(self):
        self.until("BRANCH_PENDING")
        self.api.create_version_branch = Mock(side_effect=PermissionError("forbidden"))
        with self.assertRaises(PermissionError):
            self.step()
        self.assertEqual(self.record["state"], "BRANCH_PENDING")

    def test_already_versioned(self):
        self.store = Store()
        self.record = ri.admit(self.store, plan(change=False), run_id=2, actor="fixture")
        self.assertEqual(self.step(), "SOURCE_READY")
        self.assertEqual(self.record["merged_source"], A)
        self.assertEqual(self.api.calls, [])

    def test_no_release(self):
        p = {"status": "no_release", "inventory_scope": "authenticated", "candidate_source": A}
        self.record = ri.admit(Store(), p, run_id=2, actor="fixture")
        self.assertEqual(self.step(), "NO_RELEASE")

    def test_tampered_plan(self):
        self.record["plan"]["version"] = "1.0.2"
        with self.assertRaises(ValueError):
            self.step()

    def test_stale_cas(self):
        stale = copy.deepcopy(self.record)
        self.step()
        with self.assertRaisesRegex(ValueError, "stale revision"):
            ri.advance(self.store, self.api, stale)

    def test_pr_drift(self):
        self.until("PR_READY")
        self.api.pr["head_sha"] = C
        self.api.checks = [good_check()]
        with self.assertRaises(ValueError):
            self.step()
        self.assertNotIn("merge", self.api.calls)


if __name__ == "__main__":
    unittest.main()
