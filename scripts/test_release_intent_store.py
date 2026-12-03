import tempfile
import unittest
from pathlib import Path

import release_intent as ri
from release_intent_store import SQLiteStore, resume
from test_release_intent import Api, plan, good_check, C


class StoreTests(unittest.TestCase):
    def test_restart_and_reservation(self):
        with tempfile.TemporaryDirectory() as d:
            path = Path(d)/"journal.db"
            api = Api()
            first = SQLiteStore(path)
            record = ri.admit(first, plan(), run_id=1, actor="fixture")
            key = record["intent_id"]
            self.assertEqual(resume(first, api, key)["state"], "BRANCH_PENDING")
            first.close()
            second = SQLiteStore(path)
            try:
                api.fail_after = "branch"
                with self.assertRaises(ConnectionError):
                    resume(second, api, key)
                self.assertEqual(second.get(key)["state"], "BRANCH_PENDING")
            finally:
                second.close()
            third = SQLiteStore(path)
            try:
                self.assertEqual(resume(third, api, key)["state"], "BRANCH_READY")
                self.assertEqual(api.calls, ["branch"])
                self.assertEqual(third.reserved_tags(), ["v1.0.1"])
                with self.assertRaisesRegex(ValueError, "owns the tag"):
                    ri.admit(third, plan(source=C), run_id=2, actor="fixture")
                api.checks = [good_check()]
                for _ in range(5):
                    row = resume(third, api, key)
                self.assertEqual(row["state"], "SOURCE_READY")
                self.assertEqual(api.calls, ["branch", "pr", "merge"])
            finally:
                third.close()

    def test_cas_and_unknown(self):
        with tempfile.TemporaryDirectory() as d:
            store = SQLiteStore(Path(d)/"journal.db")
            try:
                api = Api()
                record = ri.admit(store, plan(), run_id=1, actor="fixture")
                key = record["intent_id"]
                resume(store, api, key)
                with self.assertRaisesRegex(ValueError, "stale revision"):
                    ri.advance(store, api, record)
                with self.assertRaisesRegex(ValueError, "unknown intent"):
                    resume(store, api, "missing")
            finally:
                store.close()


if __name__ == "__main__":
    unittest.main()
