"""Recorded-state diagnostics must not expose approval or assert fresh PASS."""
import json
import unittest

import release_diagnostics as d
import release_intent as i
from release_intent_remote_store import RemoteStore
from test_release_intent import plan,Api
from test_release_intent_remote_store import GitFixture


class DiagnosticsTests(unittest.TestCase):
    def test_recorded_state_no_fresh_pass_and_no_review_content(self):
        store=RemoteStore(GitFixture())
        row=i.admit(store,plan(change=False),run_id=11,actor="fixture-private")
        row=i.advance(store,Api(),row)
        result=d.describe(row)
        self.assertEqual(result["state"],"SOURCE_READY")
        self.assertIn("original candidate",result["next_action"])
        self.assertFalse(result["fresh_remote_verification"])
        self.assertNotIn("fixture-private",json.dumps(result))
        self.assertEqual(store.get(row["intent_id"]),row)

    def test_all_states_have_recovery_guidance(self):
        self.assertEqual(set(d.ACTIONS),set(i.STATES))


if __name__=="__main__":
    unittest.main()
