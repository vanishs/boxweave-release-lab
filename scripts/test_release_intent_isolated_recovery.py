"""Regression of the lab fault guard with the existing intent test doubles."""
import copy
import unittest

import release_intent as intent
from release_isolated_recovery import EffectGuard, run_phase
from test_release_intent import Api, Store, plan, good_check, B, C


class ReadbackStore(Store):
    def get(self, key):
        return copy.deepcopy(self.rows.get(key))


class RecoveryExperimentTests(unittest.TestCase):
    def setUp(self):
        self.api = Api()
        self.store = ReadbackStore()
        self.row = intent.admit(self.store, plan(), run_id=1, actor="fixture")

    def phase(self, name):
        original_id = self.row["intent_id"]
        receipt = run_phase(self.store, self.api, self.store.get(original_id), name, budget=0)
        self.assertEqual(receipt["intent_id"], original_id)
        self.row = self.store.get(original_id)
        return receipt

    def test_three_lost_results_and_terminal_readback(self):
        branch = self.phase("branch")
        self.assertEqual((branch["revision"], branch["branch_sha"], branch["effect_calls"]),
                         (1, B, ["branch"]))
        pr = self.phase("pr")
        self.assertEqual((pr["revision"], pr["pr_number"], pr["effect_calls"]), (3, 42, ["pr"]))
        self.api.checks = [good_check()]
        merge = self.phase("merge")
        self.assertEqual((merge["revision"], merge["merged_source"], merge["effect_calls"]),
                         (5, C, ["merge"]))
        final = self.phase("finish")
        self.assertEqual((final["revision"], final["merged_source"], final["effect_calls"]), (6, C, []))
        self.assertEqual(self.api.calls, ["branch", "pr", "merge"])

    def test_unexpected_effect_blocked_before_mutation(self):
        guard = EffectGuard(self.api, "finish")
        with self.assertRaisesRegex(ValueError, "unexpected mutation"):
            guard.create_version_branch("unused", "unused", "unused")
        self.assertEqual(self.api.calls, [])

    def test_unexpected_start_revision_fails_closed(self):
        self.phase("branch")
        with self.assertRaisesRegex(ValueError, "unexpected original phase"):
            self.phase("branch")
        self.assertEqual(self.api.calls, ["branch"])

    def test_missing_original_branch_not_replayed(self):
        self.phase("branch")
        self.api.branch = None
        with self.assertRaisesRegex(ValueError, "unexpected mutation"):
            self.phase("pr")
        self.assertEqual(self.api.calls, ["branch"])

    def test_failed_native_call_is_not_induced_lost_result(self):
        self.api.fail_after = "branch"
        with self.assertRaises(ConnectionError):
            self.phase("branch")
        self.assertEqual(self.store.get(self.row["intent_id"])["state"], "BRANCH_PENDING")


if __name__ == "__main__":
    unittest.main()
