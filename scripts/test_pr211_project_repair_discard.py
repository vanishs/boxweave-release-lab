import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock, patch
from pr211_project_repair_discard import rows, wait_reviewed_attempt
from pr211_fault_fixture import PROJECT, DISCARD, make_overlay, project_source, discard_source

class TestReadOnlyFixtureConnection(unittest.TestCase):
    def test_rows_always_closes(self):
        for fail in (False, True):
            with self.subTest(fail=fail):
                db = Mock()
                if fail:
                    db.execute.side_effect = RuntimeError("query failed")
                else:
                    db.execute.return_value.fetchall.return_value = [(17,)]
                with patch("pr211_project_repair_discard.sqlite3.connect", return_value=db):
                    if fail:
                        with self.assertRaises(RuntimeError):
                            rows("SELECT example")
                    else:
                        self.assertEqual(rows("SELECT example"), [(17,)])
                    db.close.assert_called_once_with()

class TestReviewedClientReconnect(unittest.TestCase):
    def test_reconnect_only_reads_original(self):
        c = Mock()
        c.operation_get.return_value = {"state": "SUCCEEDED", "tracking_id": "fixture"}
        with patch("pr211_project_repair_discard.rows", return_value=[("SUCCEEDED",)]):
            final = wait_reviewed_attempt(c, "original", "SUCCEEDED", reconnect=True)
        self.assertEqual(final["tracking_id"], "fixture")
        self.assertEqual([x[0] for x in c.method_calls], ["close", "connect", "operation_get"])
        c.operation_get.assert_called_once_with("original")
        c.call.assert_not_called()

class TestFaultBuildIsolation(unittest.TestCase):
    def test_only_two_build_copies_changed(self):
        root = Path(__file__).resolve().parents[1]
        originals = {name: (root / name).read_bytes() for name in (PROJECT, DISCARD)}
        with tempfile.TemporaryDirectory() as work:
            out = make_overlay(root, Path(work) / "overlay")
            mapping = json.loads(out.read_text())["Replace"]
            self.assertEqual(set(mapping), {str(root / name) for name in originals})
            for name, before in originals.items():
                source = (root / name).read_bytes()
                self.assertEqual(source, before)
                self.assertNotIn(b"PR211_FIXTURE_VERIFIED_", source)
                changed = Path(mapping[str(root / name)]).read_bytes()
                self.assertIn(b"PR211_FIXTURE_VERIFIED_", changed)
                self.assertIn(b"completeReviewed", changed)
            with self.assertRaises(FileExistsError):
                make_overlay(root, Path(work) / "overlay")

    def test_changed_completion_anchors_refuse_build(self):
        for rewrite in (project_source, discard_source):
            with self.assertRaisesRegex(ValueError, "anchor changed"):
                rewrite("package install\n")


if __name__ == "__main__":
    unittest.main()
