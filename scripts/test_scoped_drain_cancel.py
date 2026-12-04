import contextlib
import copy
import json
import os
from pathlib import Path
import sqlite3
import tempfile
import unittest
from types import SimpleNamespace
from unittest import mock

import uninstall_core as u


class DrainCancelTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        self.stack = contextlib.ExitStack()
        self.addCleanup(self.stack.close)
        self.project = "user-1001"
        self.actor = "a" * 32
        self.witness = {"ledger": "b" * 64, "native": "c" * 64, "journal": {"sha256": "d"*64}, "operations": 1}
        self.record = {"phase": "DRAINING", "index": 0, "completed": [],
                       "steps": [{"action": "box_stop"}],
                       "project": self.project, "binary_sha256": "e"*64,
                       "review_sha256": "f"*64, "actor": {"id": self.actor},
                       "approved_plan": {"capture": {"witness": self.witness}},
                       "last_witness": self.witness,
                       "expected_ledger_sha256": self.witness["ledger"],
                       "expected_native_sha256": self.witness["native"]}
        for name in ("SCOPED_DRAIN", "SCOPED_FENCE", "OFFLINE_FENCE", "PURGE_FENCE",
                     "FORWARD_UPGRADE_FENCE", "SCOPED_DRAIN_CANCELLATIONS", "STATE"):
            self.stack.enter_context(mock.patch.object(u, name, self.root/name.lower()))
        u.STATE.mkdir(mode=0o700)
        lock = u.STATE/u.SERVE_LOCK_NAME
        lock.touch(mode=0o600)
        u.scoped_write_json(u.SCOPED_DRAIN, self.record)
        self.proof = {"operations": 1, "actor_operations": 0, "actor_oauth": 0}

    def patch_review(self):
        patches = {"scoped_drain_read": self.record, "audit_status": {"status": "COMPLETE"},
                   "scoped_inactive": None, "scoped_drain_verify": {"witness": self.witness},
                   "scoped_drain_cancel_actor_proof": self.proof, "machine_sha": "1"*64,
                   "maintenance_mounts": [], "verified_serve_lock": object()}
        for name, value in patches.items():
            self.stack.enter_context(mock.patch.object(u, name, return_value=value))
        self.stack.enter_context(mock.patch.object(u.pwd, "getpwnam", return_value=SimpleNamespace(pw_uid=1001)))
        self.stack.enter_context(mock.patch.object(u, "scoped_lock", side_effect=lambda _: contextlib.nullcontext()))
        self.stack.enter_context(mock.patch.object(u, "hold_stopped_serve_lock", side_effect=lambda _: contextlib.nullcontext()))

    @unittest.skipUnless(os.geteuid() == 0, "root-owned exact archive fixture")
    def test_cancel_retains_original_bytes_inode_and_recovers_lost_ack(self):
        self.patch_review()
        original = u.scoped_private_file(u.SCOPED_DRAIN)
        before = u.SCOPED_DRAIN.read_bytes()
        review = u.scoped_drain_cancel_plan(self.project)
        self.assertFalse(u.SCOPED_DRAIN_CANCELLATIONS.exists())
        self.assertEqual(original, u.scoped_private_file(u.SCOPED_DRAIN))
        # Failure just before the single atomic archive move: same approval
        # is discoverable, active fence still exact, no business effects.
        with mock.patch.object(u.os, "rename", side_effect=OSError("fixture before move")):
            with self.assertRaises(OSError):
                u.scoped_drain_cancel_apply(self.project, review)
        status = u.scoped_drain_cancel_status(self.project, review["review_sha256"])
        self.assertEqual(status["outcome"], "APPROVED_ORIGINAL_RETAINED")
        self.assertEqual(u.SCOPED_DRAIN.read_bytes(), before)
        result = u.scoped_drain_cancel_apply(self.project, review)
        self.assertEqual(result["outcome"], "CANCELLED_BEFORE_DISPATCH")
        self.assertFalse(u.SCOPED_DRAIN.exists())
        archived = Path(result["archive"])/"original-drain.json"
        self.assertEqual(archived.read_bytes(), before)
        self.assertEqual(u.scoped_private_file(archived), original)
        self.assertEqual(u.scoped_drain_cancel_status(self.project, review["review_sha256"]), result)
        self.assertFalse(result["controller_restart_performed"])
        self.assertFalse(result["business_operations_replayed"])

    @unittest.skipUnless(os.geteuid() == 0, "root-owned exact archive fixture")
    def test_review_drift_and_admitted_prefix_refuse_without_archive(self):
        self.patch_review()
        review = u.scoped_drain_cancel_plan(self.project)
        with mock.patch.object(u, "scoped_drain_cancel_plan", return_value={**review, "review_sha256": "2"*64}):
            with self.assertRaisesRegex(u.UninstallError, "REVIEW_CHANGED"):
                u.scoped_drain_cancel_apply(self.project, review)
        self.assertFalse(u.SCOPED_DRAIN_CANCELLATIONS.exists())
        self.assertTrue(u.SCOPED_DRAIN.exists())
        for change in ({"index": 1, "completed": [{"id":"1"*32}]},
                       {"phase": "DRAINED"}, {"expected_ledger_sha256":"2"*64}):
            with mock.patch.object(u, "scoped_drain_read", return_value={**self.record, **change}):
                with self.assertRaisesRegex(u.UninstallError, "NOT_BEFORE_FIRST_ADMISSION"):
                    u.scoped_drain_cancel_plan(self.project)
        with mock.patch.object(u, "scoped_drain_cancel_actor_proof",
                               side_effect=u.UninstallError("DRAIN_CANCEL_ADMISSION_OR_ACTOR_USE_PRESENT")):
            with self.assertRaisesRegex(u.UninstallError, "ADMISSION_OR_ACTOR_USE_PRESENT"):
                u.scoped_drain_cancel_plan(self.project)
        with mock.patch.object(u, "scoped_drain_verify",
                               side_effect=u.UninstallError("SCOPED_DRAIN_EXACT_WITNESS_DRIFT")):
            with self.assertRaisesRegex(u.UninstallError, "WITNESS_DRIFT"):
                u.scoped_drain_cancel_plan(self.project)
        u.SCOPED_FENCE.touch()
        with self.assertRaisesRegex(u.UninstallError, "OTHER_ORIGINAL_PRESENT"):
            u.scoped_drain_cancel_plan(self.project)
        self.assertTrue(u.SCOPED_DRAIN.exists())

    def test_cold_actor_proof_rejects_any_operation_or_oauth(self):
        self.stack.enter_context(mock.patch.object(u.pwd, "getpwnam", return_value=SimpleNamespace(pw_uid=os.geteuid())))
        db = u.STATE/"ledger.sqlite"
        with contextlib.closing(sqlite3.connect(db)) as c:
            c.executescript("CREATE TABLE schema_version(version INTEGER); INSERT INTO schema_version VALUES(8);"
                            "CREATE TABLE operations(actor_id TEXT,token_id TEXT);"
                            "CREATE TABLE oauth_access(token_id TEXT);"
                            "INSERT INTO operations VALUES('other','other');")
            c.commit()
        db.chmod(0o600)
        before = db.read_bytes()
        self.assertEqual(u.scoped_drain_cancel_actor_proof(self.actor), self.proof)
        self.assertEqual(db.read_bytes(), before)
        # Synthetic fixture only: exercise both columns and OAuth misuse.
        for sql, args, cleanup in (
            ("INSERT INTO operations VALUES(?, 'other')", (self.actor,), "DELETE FROM operations WHERE actor_id != 'other'"),
            ("INSERT INTO operations VALUES('other', ?)", (self.actor,), "DELETE FROM operations WHERE token_id != 'other'"),
            ("INSERT INTO oauth_access VALUES(?)", (self.actor,), "DELETE FROM oauth_access")):
            with contextlib.closing(sqlite3.connect(db)) as c:
                c.execute(sql, args); c.commit()
            with self.assertRaisesRegex(u.UninstallError, "ADMISSION_OR_ACTOR_USE_PRESENT"):
                u.scoped_drain_cancel_actor_proof(self.actor)
            with contextlib.closing(sqlite3.connect(db)) as c:
                c.execute(cleanup); c.commit()


if __name__ == "__main__":
    unittest.main()
