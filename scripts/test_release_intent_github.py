import base64
import unittest
from unittest.mock import Mock

from release_intent_github import GithubIntentAPI
from test_release_intent import A, B, C

D, E, F = "d"*40, "e"*40, "f"*40
KEY = "1"*64
BRANCH = "release-intent/"+KEY


def tree(sha, version_blob, other=C):
    return {"sha": sha, "truncated": False, "tree": [
        {"path": "VERSION", "mode": "100644", "type": "blob", "sha": version_blob},
        {"path": "internal", "mode": "040000", "type": "tree", "sha": other}]}


class GithubTests(unittest.TestCase):
    def setUp(self):
        self.http = Mock()
        self.api = GithubIntentAPI(self.http)
        self.data = {
            "branches/v1": {"name": "v1", "protected": True, "commit": {"sha": A}},
            "git/commits/"+A: {"sha": A, "tree": {"sha": D}},
            "git/commits/"+B: {"sha": B, "tree": {"sha": E}, "parents": [{"sha": A}]},
            "git/trees/"+D: tree(D, A),
            "git/trees/"+E: tree(E, F),
            "git/blobs/"+F: {"sha": F, "encoding": "base64", "size": 6,
                             "content": base64.b64encode(b"1.0.1\n").decode()},
        }
        self.http.get.side_effect = lambda path: self.data[path]
        self.http.pages.return_value = []

    def test_exact_tree_and_version(self):
        self.assertTrue(self.api.verify_version_commit(A, B, "1.0.1"))
        self.data["git/trees/"+E] = tree(E, F, other=B)
        self.assertFalse(self.api.verify_version_commit(A, B, "1.0.1"))

    def test_create_branch_only_version(self):
        self.http.post.side_effect = [{"sha": F}, {"sha": E}, {"sha": B}, {}]
        self.api.create_version_branch(BRANCH, A, "1.0.1")
        calls = self.http.post.call_args_list
        self.assertEqual(calls[1].args[1]["tree"], [
            {"path": "VERSION", "mode": "100644", "type": "blob", "sha": F}])
        self.assertEqual(calls[-1].args, ("git/refs", {"ref": "refs/heads/"+BRANCH, "sha": B}))

    def test_protection_and_tree_truncation(self):
        self.data["branches/v1"]["protected"] = False
        with self.assertRaises(ValueError):
            self.api.protected_head()
        self.data["git/trees/"+D]["truncated"] = True
        with self.assertRaises(ValueError):
            self.api.verify_version_commit(A, B, "1.0.1")

    def test_merge_expected_head(self):
        self.api.merge_pr(42, expected_head=B)
        self.http.put.assert_called_once_with("pulls/42/merge", {"sha": B, "merge_method": "merge"})

    def test_pr_exact_marker(self):
        self.http.pages.return_value = [{"number": 42}]
        self.data["pulls/42"] = {"number": 42, "body": "BoxWeave release intent: "+KEY,
            "head": {"ref": BRANCH, "sha": B, "repo": {"full_name": "vanishs/boxweave"}},
            "base": {"ref": "v1", "sha": A, "repo": {"full_name": "vanishs/boxweave"}},
            "state": "open", "merged": False, "mergeable": True, "mergeable_state": "clean"}
        self.assertEqual(self.api.read_pr(BRANCH)["intent_id"], KEY)
        self.data["pulls/42"]["body"] = "other"
        with self.assertRaises(ValueError):
            self.api.read_pr(BRANCH)

    def test_create_pr_with_exact_branch(self):
        self.http.pages.side_effect = [[{"ref": "refs/heads/"+BRANCH, "object": {"type": "commit", "sha": B}}], []]
        self.api.create_pr(BRANCH, B, KEY)
        self.http.post.assert_called_once()
        self.assertEqual(self.http.post.call_args.args[1]["base"], "v1")
        self.assertFalse(self.http.post.call_args.args[1]["draft"])

    def test_conflicting_or_foreign_branch(self):
        with self.assertRaises(ValueError):
            self.api.create_version_branch("v1", A, "1.0.1")
        self.http.pages.side_effect = [[{"ref": "refs/heads/"+BRANCH, "object": {"type": "commit", "sha": B}}], []]
        with self.assertRaises(ValueError):
            self.api.create_version_branch(BRANCH, A, "1.0.1")
        self.http.post.assert_not_called()


if __name__ == "__main__":
    unittest.main()
