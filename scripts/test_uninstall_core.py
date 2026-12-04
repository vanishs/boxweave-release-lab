#!/usr/bin/env python3
"""Offline negative controls for host uninstaller: never touch a real host."""
import contextlib
import fcntl
import io
import json
from pathlib import Path
import sqlite3
import tempfile
import types
import unittest
from unittest import mock

import uninstall_core as u

REAL_NATIVE_INSTANCES = u.native_instances
REAL_REQUIRE_QUIET = u.require_quiescent_native


class FakeHost(unittest.TestCase):
    def setUp(self):
        self.t = tempfile.TemporaryDirectory()
        self.addCleanup(self.t.cleanup)
        root = Path(self.t.name)
        self.paths = {
            "STATE": root / "state",
            "UNIT": root / "units" / "boxweave.service",
            "CONTROLLER_PROTECTION": root / "units" / "boxweave.service.d" / "zzzz-boxweave-protection.conf",
            "BINARY": root / "bin" / "boxweave",
            "NATIVE": root / "native-prep.json",
            "SCRIPTLET": root / "scriptlet.json",
            "ROOT_UNIT": root / "units" / "boxweave-native-peer-root.service",
            "RETIREMENT_UNIT": root / "units" / "boxweave-ipv4-retirement.service",
            "RETIREMENT_SOCKET": root / "retirement.sock",
            "AUDIT": root / "uninstall-audit.json",
            "BACKUP": root / "installer-backup",
            "RETIRED": root / "retired",
            "SCOPED_FENCE": root / "scoped-fence",
            "SCOPED_DRAIN": root / "scoped-drain",
            "PURGE_FENCE": root / "purge-fence",
            "OFFLINE_FENCE": root / "offline-fence",
            "SCOPED_LOCK": root / "scoped-lock",
            "MAINTENANCE_LOCK": root / "maintenance-lock",
            "SCOPED_JOURNAL": root / "scoped-journal",
            "SCOPED_GUARD_UNIT": root / "scoped-guard",
            "SCOPED_LIFECYCLE_UNIT": root / "scoped-lifecycle",
            "SCOPED_INCUS_DROPIN": root / "scoped-dropin",
            "SCOPED_SOCKET": root / "scoped-socket",
        }
        for name, p in self.paths.items():
            patcher = mock.patch.object(u, name, p)
            patcher.start()
            self.addCleanup(patcher.stop)
        self.p = mock.patch.object(u.pwd, "getpwnam",
                                   return_value=types.SimpleNamespace(pw_uid=1001))
        self.p.start()
        self.addCleanup(self.p.stop)
        # GitHub Actions runner is intentionally nonroot; tests use a fake
        # filesystem fixture while real CLI main() requires host-root.
        self.owner_check = mock.patch.object(u, "require_root_owned")
        self.owner_check.start()
        self.addCleanup(self.owner_check.stop)
        self.host_state_check = mock.patch.object(u, "validate_state_dir",
                                                  side_effect=lambda path, uid: u.checked_file(path, "dir"))
        self.host_state_check.start()
        self.addCleanup(self.host_state_check.stop)
        self.lock_owner_check = mock.patch.object(u, "require_service_lock_owner")
        self.lock_owner_check.start()
        self.addCleanup(self.lock_owner_check.stop)
        self.lock_fd_owner_check = mock.patch.object(u, "require_serve_lock_fd_owner")
        self.lock_fd_owner_check.start()
        self.addCleanup(self.lock_fd_owner_check.stop)
        self.host = mock.patch.object(u, "machine_sha", return_value="a" * 64)
        self.host.start()
        self.addCleanup(self.host.stop)
        self.service = "inactive"
        self.sys = mock.patch.object(u, "systemd_status", side_effect=lambda: self.service)
        self.sys.start()
        self.addCleanup(self.sys.stop)
        self.native = []
        self.incus = mock.patch.object(u, "native_instances", side_effect=lambda _, guided=False: list(self.native))
        self.incus.start()
        self.addCleanup(self.incus.stop)
        self.cmds = []
        self.native_check_reason = "OBSERVED"
        self.native_check_digest = "d" * 64
        self.quiet = mock.patch.object(u, "require_quiescent_native")
        self.quiet.start()
        self.addCleanup(self.quiet.stop)
        self.command = mock.patch.object(u, "command", side_effect=self.fake_command)
        self.command.start()
        self.addCleanup(self.command.stop)
        self.paths["STATE"].mkdir()
        self.paths["UNIT"].parent.mkdir()
        self.paths["BINARY"].parent.mkdir()
        self.paths["UNIT"].write_text("[Service]\nExecStart=/usr/local/bin/boxweave\n")
        self.paths["BINARY"].write_bytes(b"boxweave-synthetic-binary")
        self.db = self.paths["STATE"] / "ledger.sqlite"
        db = sqlite3.connect(str(self.db))
        db.executescript("""
        CREATE TABLE schema_version(version INTEGER NOT NULL);
        INSERT INTO schema_version VALUES(5);
        CREATE TABLE operations(id TEXT,layer TEXT,box_uuid TEXT,state TEXT,native_operation_id TEXT,
                                action TEXT DEFAULT '', incarnation TEXT DEFAULT '');
        CREATE TABLE owned_boxes(uuid TEXT,project TEXT,name TEXT,state TEXT,deleted_at INTEGER,
                                 incarnation TEXT DEFAULT '', deleted_by_operation_id TEXT DEFAULT '');
        CREATE TABLE recovery_audit(seq INTEGER PRIMARY KEY, operation_id TEXT, decision TEXT, at INTEGER, evidence_digest TEXT);
        CREATE TABLE peer_grants(status TEXT);
        CREATE TABLE forward_claims(state TEXT);
        CREATE TABLE network_address_fences(state TEXT);
        CREATE TABLE exec_output_gc(state TEXT);
        """)
        db.commit()
        db.close()
        self.db.chmod(0o600)
        self.paths["STATE"].joinpath("install-manifest.json").write_text(json.dumps({
            "schema": 2,
            "native_project": "user-1001",
            "service_user": "boxweave",
            "binary_path": str(u.BINARY),
            "state_dir": str(u.STATE),
            "native_socket": "/var/lib/incus/unix.socket.user",
            "binary_sha256": u.file_fingerprint(u.BINARY)["sha256"],
            "unit_sha256": u.file_fingerprint(u.UNIT)["sha256"],
        }))
        self.paths["STATE"].joinpath("install-manifest.json").chmod(0o600)
        self.box = "11111111-2222-3333-4444-555555555555"

    def test_managed_controller_protection_exact_cleanup(self):
        path = u.CONTROLLER_PROTECTION
        path.parent.mkdir()
        path.write_bytes(u.CONTROLLER_PROTECTION_BODY)
        path.chmod(0o644)
        proof = u.controller_protection_fingerprint()
        self.assertIsNotNone(proof)
        plan = {"scoped_units": {str(path): proof}}
        foreign = path.parent / "local.conf"
        foreign.write_text("# independent local settings\n")
        with self.assertRaisesRegex(u.UninstallError, "CONTROLLER_PROTECTION_RETIREMENT_IDENTITY_DRIFT"):
            u.remove_controller_protection({"scoped_units": {}})
        self.assertTrue(path.exists())
        with mock.patch.object(u, "scoped_sync_dir"):
            u.remove_controller_protection(plan)
        self.assertFalse(path.exists())
        self.assertTrue(foreign.exists())
        self.assertIsNone(u.controller_protection_fingerprint())

    def test_managed_controller_protection_empty_parent_cleanup(self):
        path = u.CONTROLLER_PROTECTION
        path.parent.mkdir()
        path.write_bytes(u.CONTROLLER_PROTECTION_BODY)
        path.chmod(0o644)
        proof = u.controller_protection_fingerprint()
        with mock.patch.object(u, "scoped_sync_dir"):
            u.remove_controller_protection({"scoped_units": {str(path): proof}})
        self.assertFalse(path.parent.exists())

    def test_managed_controller_protection_effective_order(self):
        path = u.CONTROLLER_PROTECTION
        path.parent.mkdir()
        path.write_bytes(u.CONTROLLER_PROTECTION_BODY)
        path.chmod(0o644)
        proof = {"path": str(u.LXC_SERVICE_DROPIN), "kind": "EXACT_LXC255_SCOPED_RETIREMENT"}
        self.paths["UNIT"].chmod(0o644)
        original_checked = u.checked_file
        def checked(p, kind, max_size=None):
            if p == u.UNIT:
                return types.SimpleNamespace(st_uid=0, st_nlink=1, st_mode=0o100644)
            return original_checked(p, kind, max_size)
        values = {"FragmentPath": str(u.UNIT),
                  "DropInPaths": str(u.LXC_SERVICE_DROPIN) + " " + str(path),
                  "LoadState": "loaded", "NeedDaemonReload": "no",
                  "Type": "simple", "User": "boxweave", "Group": "",
                  "ExecStart": "{ path=/usr/local/bin/boxweave ; argv[]=/usr/local/bin/boxweave ; ignore_errors=no ; }",
                  "KillMode": "control-group", "UMask": "0077",
                  "RequiredBy": "", "BoundBy": "", "RequisiteOf": "", "ConsistsOf": "", "PropagatesStopTo": "",
                  "NoNewPrivileges": "yes", "ProtectSystem": "strict",
                  "ProtectHome": "yes", "PrivateTmp": "yes",
                  "CapabilityBoundingSet": "", "AmbientCapabilities": ""}
        with mock.patch.object(u, "checked_file", side_effect=checked), \
             mock.patch.object(u, "scoped_properties", side_effect=lambda unit, *keys: {k: values[k] for k in keys}), \
             mock.patch.object(u, "lxc_retirement_policy", return_value=proof):
            self.assertEqual(u.scoped_effective_review(u.UNIT, True), proof)
            values["NoNewPrivileges"] = "no"
            with self.assertRaisesRegex(u.UninstallError, "SCOPED_LXC_EFFECTIVE_POLICY_DRIFT"):
                u.scoped_effective_review(u.UNIT, True)
            values["NoNewPrivileges"] = "yes"
            values["DropInPaths"] += " /etc/unknown.conf"
            with self.assertRaisesRegex(u.UninstallError, "SCOPED_EFFECTIVE_DROPIN_UNREVIEWED"):
                u.scoped_effective_review(u.UNIT, True)
            values["DropInPaths"] = str(path)
            self.assertIsNone(u.scoped_effective_review(u.UNIT))

    def test_managed_controller_protection_changed_or_linked_refused(self):
        path = u.CONTROLLER_PROTECTION
        path.parent.mkdir()
        path.write_bytes(u.CONTROLLER_PROTECTION_BODY)
        path.chmod(0o644)
        proof = u.controller_protection_fingerprint()
        path.write_bytes(b"[Service]\nNoNewPrivileges=no\n")
        with self.assertRaisesRegex(u.UninstallError, "CONTROLLER_PROTECTION_ARTIFACT_UNVERIFIED"):
            u.remove_controller_protection({"scoped_units": {str(path): proof}})
        self.assertEqual(path.read_bytes(), b"[Service]\nNoNewPrivileges=no\n")

    def test_scoped_sqlite_refuses_old_schema_and_mixed_history(self):
        self.db.parent.chmod(0o700)
        for version in (5, 6, 7):
            with sqlite3.connect(str(self.db)) as db:
                db.execute("UPDATE schema_version SET version=?", (version,))
            for cold in (False, True):
                before = self.db.read_bytes()
                with self.assertRaisesRegex(u.UninstallError, "SCOPED_LEDGER_SCHEMA_UNVERIFIED"):
                    u.inspect_sqlite(self.db, guided=True, cold=cold, scoped=True)
                self.assertEqual(self.db.read_bytes(), before)
        with sqlite3.connect(str(self.db)) as db:
            db.execute("UPDATE schema_version SET version=8")
            db.execute("CREATE TABLE file_transfers(begin_operation_id TEXT,state TEXT,stage_released INTEGER,final_operation_id TEXT)")
            db.execute("CREATE TABLE file_transfer_ranges(begin_operation_id TEXT,operation_id TEXT,byte_offset INTEGER,byte_length INTEGER,sha256 TEXT,state TEXT)")
        tables = ("network_ipv4_retirements", "network_ipv4_retirement_queue",
                  "network_ipv4_compactions")
        for cold in (False, True):
            before = self.db.read_bytes()
            result = u.inspect_sqlite(self.db, guided=True, cold=cold, scoped=True)
            self.assertEqual(result["version"], 8)
            self.assertEqual(result["blockers"], [])
            with self.assertRaisesRegex(u.UninstallError, "SCOPED_LEDGER_REQUIRES_SCOPED_UNINSTALL"):
                u.inspect_sqlite(self.db, guided=True, cold=cold)
            self.assertEqual(self.db.read_bytes(), before)
            for table in tables:
                with self.subTest(cold=cold, table=table):
                    with sqlite3.connect(str(self.db)) as db:
                        db.execute("CREATE TABLE " + table + "(project TEXT)")
                    before = self.db.read_bytes()
                    with self.assertRaisesRegex(u.UninstallError, "SCOPED_LEGACY_RETIREMENT_PRESENT:" + table):
                        u.inspect_sqlite(self.db, guided=True, cold=cold, scoped=True)
                    self.assertEqual(self.db.read_bytes(), before)
                    with sqlite3.connect(str(self.db)) as db:
                        db.execute("DROP TABLE " + table)
        self.assertEqual(self.cmds, [])

    def test_scoped_journal_blocks_every_legacy_retirement_entry(self):
        plan = self.plan()
        u.SCOPED_JOURNAL.mkdir()
        with mock.patch.object(u.os, "geteuid", return_value=0):
            for argv in (
                ["--plan", "--scope", "service", "--project", "user-1001"],
                ["--plan", "--guided-full-plan", "--scope", "full", "--project", "user-1001"],
                ["--apply", "--scope", "service", "--project", "user-1001"],
                ["--full"],
                ["--resume-plan", "--project", "user-1001", "--retirement-archive", "/unused"],
                ["--resume", "--project", "user-1001", "--retirement-archive", "/unused"],
            ):
                with self.subTest(argv=argv), self.assertRaisesRegex(u.UninstallError, "scoped v2 retirement"):
                    u.main(argv)
        for invoke in (
            lambda: u.apply(plan),
            lambda: u.apply_with_serve_lock(plan),
            lambda: u.resume_interrupted_retirement(plan, "/unused"),
        ):
            with self.assertRaisesRegex(u.UninstallError, "scoped v2 retirement"):
                invoke()
        self.assertEqual(self.cmds, [])
        self.assertFalse(u.AUDIT.exists())
        self.assertTrue(u.SCOPED_JOURNAL.is_dir())

    def test_scoped_manifest_or_dangling_journal_never_falls_back_to_legacy(self):
        manifest_path = u.STATE / "install-manifest.json"
        manifest = json.loads(manifest_path.read_text())
        manifest["scoped_peer_mode"] = "scoped-v2"
        manifest_path.write_text(json.dumps(manifest))
        with self.assertRaisesRegex(u.UninstallError, "scoped v2 retirement"):
            self.plan()
        del manifest["scoped_peer_mode"]
        manifest_path.write_text(json.dumps(manifest))
        u.SCOPED_JOURNAL.symlink_to(u.SCOPED_JOURNAL.parent / "missing")
        with self.assertRaisesRegex(u.UninstallError, "scoped v2 retirement"):
            self.plan()
        self.assertEqual(self.cmds, [])
        self.assertFalse(u.AUDIT.exists())

    def test_scoped_residue_without_journal_refuses_legacy(self):
        for key in ("SCOPED_GUARD_UNIT", "SCOPED_LIFECYCLE_UNIT",
                    "SCOPED_INCUS_DROPIN", "SCOPED_SOCKET"):
            with self.subTest(key=key):
                path = self.paths[key]
                path.symlink_to(path.with_name("missing"))
                with self.assertRaisesRegex(u.UninstallError, "scoped v2 retirement"):
                    self.plan()
                path.unlink()
        self.assertEqual(self.cmds, [])
        self.assertFalse(u.AUDIT.exists())

    def fake_command(self, args, **kwargs):
        if args[:2] == ["systemctl", "show"]:
            return ("FragmentPath=" + str(u.UNIT) + "\nDropInPaths=", 0)
        if "native-prepare-retirement-check" in args:
            current = u.prepare_record()
            reason = self.native_check_reason
            return (json.dumps({"project": args[args.index("-project")+1],
                                "review_sha256": current["review_sha256"],
                                "journal_status": current["status"],
                                "observation_sha256": self.native_check_digest,
                                "ready": reason == "OBSERVED", "reason": reason}),
                    0 if reason == "OBSERVED" else 1)
        self.cmds.append(args)
        if args[:2] == ["systemctl", "stop"]:
            self.service = "inactive"
        if args[:2] == ["incus", "stop"]:
            self.native = [{**b, "state": "Stopped"} if b["name"] == args[2][6:] else b
                           for b in self.native]
        if args[:2] == ["incus", "delete"]:
            self.assertTrue(args[2].startswith("local:"))
            self.native = [b for b in self.native if b["name"] != args[2][6:]]
        if "native-prepare-rollback" in args:
            rec = json.loads(u.NATIVE.read_text())
            rec["Status"] = "ROLLED_BACK"
            u.NATIVE.write_text(json.dumps(rec))
        if "native-prepare-archive" in args:
            u.NATIVE.unlink()
        return ("", 0)

    def insert(self, sql, params=()):
        db = sqlite3.connect(str(self.db))
        db.execute(sql, params)
        db.commit()
        db.close()

    def plan(self, scope="service", boxes=(), digest=None):
        return u.inspect(scope, "user-1001", list(boxes), digest)

    def install_retirement_fixture(self):
        self.insert("UPDATE schema_version SET version=6")
        self.insert("CREATE TABLE network_ipv4_compactions (project TEXT, delete_operation_id TEXT)")
        bridge, acl, digest = "incusbr-1001", "bw-test-1001", "a"*64
        unit = u.retirement_unit_body("user-1001", bridge, acl)
        u.RETIREMENT_UNIT.write_bytes(unit)
        u.RETIREMENT_UNIT.chmod(0o644)
        manifest = u.STATE / "install-manifest.json"
        data = json.loads(manifest.read_text())
        data.update(retirement_unit_sha256=u.sha(unit), retirement_bridge=bridge,
                    retirement_acl=acl, retirement_native_review_sha256=digest)
        manifest.write_text(json.dumps(data))
        u.NATIVE.write_text(json.dumps({"schema": 1, "status": "APPLIED", "plan": {
            "target": {"project": "user-1001", "network": bridge, "acl": acl}, "review_sha256": digest}}))
        u.NATIVE.chmod(0o600)
        p = mock.patch.object(u, "retirement_service_state", return_value="inactive")
        p.start()
        self.addCleanup(p.stop)
        return digest

    def test_schema6_owned_retirement_full_cleanup(self):
        digest = self.install_retirement_fixture()
        plan = self.plan("full", digest=digest)
        self.assertTrue(plan["ready"], plan["blockers"])
        self.assertEqual(plan["sqlite"]["version"], 6)
        self.assertEqual(plan["retirement_verifier"]["state"], "inactive")
        out = u.apply(plan)
        self.assertEqual(out["outcome"], "COMPLETE")
        self.assertFalse(u.RETIREMENT_UNIT.exists())
        self.assertFalse(u.BINARY.exists())
        self.assertFalse(u.STATE.exists())
        self.assertIn(["systemctl", "disable", u.RETIREMENT_UNIT.name], self.cmds)

    def test_schema6_compaction_protects_all_uninstall_scopes(self):
        digest = self.install_retirement_fixture()
        self.insert("INSERT INTO network_ipv4_compactions VALUES(?,?)", ("user-1001", "b"*32))
        for scope in ("service", "controller", "full"):
            p = self.plan(scope, digest=digest if scope=="full" else None)
            self.assertFalse(p["ready"])
            self.assertIn("IPV4_COMPACTION_PROTECTED:1", p["blockers"])
        self.assertEqual(self.cmds, [])
        self.assertTrue(u.RETIREMENT_UNIT.exists())

    def test_schema6_retirement_unit_drift_and_orphan_refused(self):
        digest = self.install_retirement_fixture()
        plan = self.plan("full", digest=digest)
        u.RETIREMENT_UNIT.write_bytes(u.RETIREMENT_UNIT.read_bytes()+b"# altered")
        with self.assertRaisesRegex(u.UninstallError, "identity changed"):
            self.plan("full", digest=digest)
        with self.assertRaisesRegex(u.UninstallError, "not stopped or changed"):
            u.apply(plan)
        self.assertTrue(u.BINARY.exists())

    def test_native_drift_blocks_plan_before_any_effect(self):
        self.install_retirement_fixture()
        self.native_check_reason = "NATIVE_CONFIG_DRIFT"
        self.service = "active"
        with self.assertRaisesRegex(u.UninstallError, "NATIVE_CONFIG_DRIFT"):
            u.inspect("full", "user-1001", [], None, guided=True)
        self.assertEqual(self.cmds, [])
        self.assertFalse(u.AUDIT.exists())
        self.assertEqual(self.service, "active")

    def test_native_witness_change_after_approval_blocks_before_stop(self):
        self.install_retirement_fixture()
        self.service = "active"
        plan = u.inspect("full", "user-1001", [], None, guided=True)
        self.native_check_digest = "e" * 64
        with self.assertRaisesRegex(u.UninstallError, "NATIVE_CONFIG_DRIFT"):
            u.apply(plan)
        self.assertEqual(self.cmds, [])
        self.assertEqual(self.service, "active")

    def test_native_witness_unavailable_is_not_absence(self):
        self.install_retirement_fixture()
        self.native_check_reason = "NATIVE_RETIREMENT_CHECK_UNVERIFIED"
        with self.assertRaisesRegex(u.UninstallError, "NATIVE_RETIREMENT_CHECK_UNVERIFIED"):
            u.inspect("full", "user-1001", [], None, guided=True)
        self.assertEqual(self.cmds, [])


    def test_original_started_audit_navigation_without_complete_controller(self):
        u.audited_write({"status": "STARTED", "review_sha256": "a"*64})
        prior = u.AUDIT.read_bytes()
        u.BINARY.unlink()
        for argv in (["--plan", "--scope", "full", "--project", "user-1001"],
                     ["--full", "--project", "user-1001"],
                     ["--resume-plan", "--retirement-archive", "/unused"],
                     ["--resume", "--retirement-archive", "/unused"]):
            with self.subTest(argv=argv), self.assertRaisesRegex(
                    u.UninstallError, "LEGACY_RETIREMENT_UNSUPPORTED.*matching original artifact"):
                u.main(argv)
        self.assertEqual(prior, u.AUDIT.read_bytes())
        self.assertEqual(self.cmds, [])

    def test_legacy_selectors_refuse_before_any_host_observation(self):
        # Refusal is independent of any installed or missing historical
        # state. No read, native command or original approval is needed.
        before = {p: p.read_bytes() for p in Path(self.t.name).rglob("*") if p.is_file()}
        for flags in (["--plan"], ["--plan", "--guided-full-plan"],
                      ["--apply"], ["--full"], ["--resume-plan"], ["--resume"]):
            with self.subTest(flags=flags), \
                    mock.patch.object(u.os.path, "lexists", side_effect=AssertionError("host path read")), \
                    mock.patch.object(u, "inspect", side_effect=AssertionError("legacy inspect")), \
                    mock.patch.object(u, "inspect_interrupted_retirement", side_effect=AssertionError("legacy resume")):
                with self.assertRaisesRegex(u.UninstallError, "LEGACY_RETIREMENT_UNSUPPORTED"):
                    u.main(flags)
        self.assertEqual(before, {p: p.read_bytes() for p in Path(self.t.name).rglob("*") if p.is_file()})
        self.assertEqual(self.cmds, [])

    def test_help_default_is_read_only(self):
        with mock.patch("sys.stdout") as output:
            self.assertEqual(u.main([]), 0)
            self.assertTrue(output.write.called)
        self.assertEqual(self.cmds, [])
        self.assertTrue(u.BINARY.exists())

    def test_service_plan_pure_stable_and_no_secret(self):
        a = self.plan()
        b = self.plan()
        self.assertEqual(a["review_sha256"], b["review_sha256"])
        self.assertTrue(a["ready"])
        self.assertEqual(a["sqlite"]["version"], 5)
        self.assertEqual(a["scope"], "service")
        self.assertEqual(self.cmds, [])
        self.assertTrue(self.db.exists())


    def test_service_apply_requires_fresh_approval_and_keeps_state(self):
        self.service = "active"
        earlier = self.plan()
        self.service = "inactive"
        changed = self.plan()
        self.assertNotEqual(earlier["review_sha256"], changed["review_sha256"])
        # Even a matching historical approval no longer grants entry.
        before = self.db.read_bytes()
        for plan in (earlier, changed):
            with self.assertRaisesRegex(u.UninstallError, "LEGACY_RETIREMENT_UNSUPPORTED"):
                u.main(["--apply", "--scope", "service", "--project", "user-1001",
                        "--confirm-host-sha256", plan["host_machine_id_sha256"],
                        "--confirm-review-sha256", plan["review_sha256"]])
        self.assertFalse(u.AUDIT.exists())
        self.assertTrue(u.UNIT.exists())
        self.assertTrue(u.BINARY.exists())
        self.assertEqual(before, self.db.read_bytes())
        self.assertEqual(self.cmds, [])

    def test_apply_wrong_hash_and_nonroot_refused_before_audit(self):
        p = self.plan()
        args = ["--apply", "--scope", "service", "--project", "user-1001",
                "--confirm-host-sha256", p["host_machine_id_sha256"],
                "--confirm-review-sha256", "f" * 64]
        with mock.patch.object(u.os, "geteuid", return_value=0):
            with self.assertRaisesRegex(u.UninstallError, "LEGACY_RETIREMENT_UNSUPPORTED"):
                u.main(args)
        with mock.patch.object(u.os, "geteuid", return_value=1001):
            with self.assertRaisesRegex(u.UninstallError, "LEGACY_RETIREMENT_UNSUPPORTED"):
                u.main(args)
        self.assertFalse(u.AUDIT.exists())
        self.assertTrue(u.BINARY.exists())

    def test_controller_purge_removes_only_known_state(self):
        p = self.plan("controller")
        self.assertTrue(p["ready"])
        out = u.apply(p)
        self.assertEqual(out["scope"], "controller")
        self.assertFalse(u.STATE.exists())
        self.assertFalse(u.UNIT.exists())
        self.assertFalse(u.BINARY.exists())
        self.assertEqual(self.native, [])

    def test_unknown_operation_fails_closed_all_scopes(self):
        self.insert("INSERT INTO operations(id,layer,box_uuid,state,native_operation_id) VALUES(?,?,?,?,?)",
                    ("b" * 32, "user-1001", self.box, "UNKNOWN", "native1"))
        for scope in ("service", "controller", "full"):
            p = self.plan(scope)
            self.assertFalse(p["ready"])
            self.assertTrue(any("UNKNOWN:" in e for e in p["blockers"]))
        self.assertTrue(u.BINARY.exists())

    def test_foreign_manifest_and_symlink_rejected(self):
        path = u.STATE / "install-manifest.json"
        manifest = json.loads(path.read_text())
        manifest["native_project"] = "user-OTHER"
        path.write_text(json.dumps(manifest))
        with self.assertRaisesRegex(u.UninstallError, "provenance"):
            self.plan()
        path.write_text(json.dumps({**manifest, "native_project": "user-1001"}))
        u.UNIT.unlink()
        u.UNIT.symlink_to(self.db)
        with self.assertRaisesRegex(u.UninstallError, "unsafe path"):
            self.plan()

    def test_unmanaged_state_and_unrecognized_extra_file_refused(self):
        (u.STATE / "unexpected-secret").write_bytes(b"private")
        with self.assertRaisesRegex(u.UninstallError, "unrecognized owned state"):
            self.plan("controller")
        (u.STATE / "unexpected-secret").unlink()
        (u.STATE / "install-manifest.json").unlink()
        with self.assertRaisesRegex(u.UninstallError, "verified BoxWeave"):
            self.plan()

    def test_full_exact_box_uuid_allowlist_and_stopped_only(self):
        self.insert("INSERT INTO owned_boxes(uuid,project,name,state,deleted_at) VALUES(?,?,?,?,?)",
                    (self.box, "user-1001", "bw-example", "Stopped", 0))
        self.native = [{"uuid": self.box, "name": "bw-example", "state": "Stopped"}]
        self.assertFalse(self.plan("full")["ready"])
        p = self.plan("full", [self.box])
        self.assertTrue(p["ready"])
        out = u.apply(p)
        self.assertEqual(out["outcome"], "COMPLETE")
        self.assertFalse(u.STATE.exists())
        self.assertFalse(self.native)
        self.assertTrue(any(cmd[:2] == ["incus", "delete"] for cmd in self.cmds))

    def test_full_running_box_never_autostopped_or_forced(self):
        self.insert("INSERT INTO owned_boxes(uuid,project,name,state,deleted_at) VALUES(?,?,?,?,?)",
                    (self.box, "user-1001", "bw-example", "Running", 0))
        self.native = [{"uuid": self.box, "name": "bw-example", "state": "Running"}]
        plan = self.plan("full", [self.box])
        self.assertIn("NATIVE_BOX_NOT_STOPPED", plan["blockers"])
        self.assertFalse(plan["ready"])
        self.assertFalse(self.cmds)

    def test_native_rollback_order_uses_original_digest_and_retains_closed_audit(self):
        digest = "c" * 64
        u.NATIVE.write_text(json.dumps({"Schema": 1, "Status": "APPLIED",
                                         "Plan": {"ReviewSHA256": digest}}))
        u.NATIVE.chmod(0o600)
        self.assertFalse(self.plan("service")["ready"])
        self.assertFalse(self.plan("full")["ready"])
        p = self.plan("full", [], digest)
        self.assertTrue(p["ready"])
        u.apply(p)
        roll = next(i for i, a in enumerate(self.cmds) if "native-prepare-rollback" in a)
        arch = next(i for i, a in enumerate(self.cmds) if "native-prepare-archive" in a)
        disable = next(i for i, a in enumerate(self.cmds) if a[:2] == ["systemctl", "disable"])
        self.assertLess(roll, arch)
        self.assertLess(arch, disable)
        self.assertFalse(u.NATIVE.exists())
        self.assertFalse(u.BINARY.exists())

    def test_audit_replay_and_modified_unit_are_blocked(self):
        u.audited_write({"status": "STARTED"})
        with self.assertRaisesRegex(u.UninstallError, "previous uninstall interrupted"):
            u.audited_write({"status": "STARTED"})
        u.UNIT.write_text("malicious unit")
        with self.assertRaisesRegex(u.UninstallError, "modified"):
            self.plan()

    def test_staged_service_then_controller_requires_new_plan_and_retains_history(self):
        first = self.plan("service")
        u.audited_write({"status": "STARTED", "review_sha256": first["review_sha256"]})
        out = u.apply(first)
        u.audited_complete(first["review_sha256"], out)
        self.assertEqual(u.audit_status()["status"], "COMPLETE")
        next_plan = self.plan("controller")
        self.assertTrue(next_plan["ready"])
        self.assertNotEqual(first["review_sha256"], next_plan["review_sha256"])
        u.audited_write({"status": "STARTED", "review_sha256": next_plan["review_sha256"]})
        self.assertEqual(len(u.read_json(u.AUDIT)["history"]), 1)
        out2 = u.apply(next_plan)
        u.audited_complete(next_plan["review_sha256"], out2)
        self.assertFalse(u.STATE.exists())
        audit = u.read_json(u.AUDIT)
        self.assertEqual(audit["status"], "COMPLETE")
        self.assertEqual(audit["result"]["scope"], "controller")
        self.assertEqual(audit["history"][0]["result"]["scope"], "service")

    def test_interrupted_audit_blocks_plan_and_apply(self):
        first = self.plan()
        u.audited_write({"review_sha256": first["review_sha256"]})
        blocked = self.plan()
        self.assertFalse(blocked["ready"])
        self.assertIn("PRIOR_UNINSTALL_INTERRUPTED_REVIEW_ORIGINAL_AUDIT", blocked["blockers"])
        with self.assertRaisesRegex(u.UninstallError, "interrupted"):
            u.audited_write({"review_sha256": first["review_sha256"]})

    def test_overridden_effective_systemd_unit_refused(self):
        with mock.patch.object(u, "effective_unit", return_value="/run/systemd/system/boxweave.service"):
            with self.assertRaisesRegex(u.UninstallError, "effective systemd unit"):
                self.plan()

    def test_untrusted_root_journal_permissions_fail_closed(self):
        u.NATIVE.write_text(json.dumps({"Schema": 1, "Status": "APPLIED",
                                         "Plan": {"ReviewSHA256": "b" * 64}}))
        u.NATIVE.chmod(0o644)
        with self.assertRaisesRegex(u.UninstallError, "untrusted root journal permission"):
            self.plan()
        u.NATIVE.unlink()
        u.SCRIPTLET.write_text(json.dumps({"Status": "ROLLED_BACK"}))
        u.SCRIPTLET.chmod(0o644)
        with self.assertRaisesRegex(u.UninstallError, "untrusted root journal permission"):
            self.plan("full")

    def make_serve_lock(self):
        path = u.STATE / u.SERVE_LOCK_NAME
        path.write_bytes(b"")
        path.chmod(0o600)
        return path

    def test_persistent_serve_lock_is_recognized_in_read_only_plan(self):
        lock = self.make_serve_lock()
        self.service = "active"
        original = lock.stat()
        plan = self.plan("full")
        self.assertTrue(plan["ready"])
        self.assertIn(u.SERVE_LOCK_NAME, [x["name"] for x in plan["state_files"]])
        self.assertEqual(lock.stat().st_ino, original.st_ino)
        self.assertEqual(self.cmds, [])
        self.assertEqual(u.STATE.joinpath("ledger.sqlite").stat().st_size > 0, True)

    def test_service_only_keeps_permanent_serve_lock_and_sqlite(self):
        lock = self.make_serve_lock()
        self.service = "active"
        p = self.plan("service")
        self.assertTrue(p["ready"])
        u.apply(p)
        self.assertTrue(lock.exists())
        self.assertTrue(self.db.exists())
        self.assertEqual(self.service, "inactive")
        self.assertFalse(u.BINARY.exists())

    def test_controller_removes_serve_lock_last_after_sqlite(self):
        lock = self.make_serve_lock()
        plan = self.plan("controller")
        seen = []
        original = u.exact_unlink
        def observe(path, proof):
            seen.append(path.name)
            return original(path, proof)
        with mock.patch.object(u, "exact_unlink", side_effect=observe):
            out = u.apply(plan)
        self.assertEqual(out["outcome"], "COMPLETE")
        self.assertFalse(lock.exists())
        self.assertFalse(u.STATE.exists())
        self.assertLess(seen.index("ledger.sqlite"), seen.index(u.SERVE_LOCK_NAME))
        self.assertEqual(seen[-1], u.SERVE_LOCK_NAME)

    def test_held_serve_lock_blocks_destructive_apply(self):
        lock = self.make_serve_lock()
        plan = self.plan("full")
        with lock.open("r+b") as held:
            fcntl.flock(held, fcntl.LOCK_EX | fcntl.LOCK_NB)
            with self.assertRaisesRegex(u.UninstallError, "serve lock held"):
                u.apply(plan)
        self.assertTrue(lock.exists())
        self.assertTrue(u.BINARY.exists())
        self.assertTrue(self.db.exists())
        self.assertFalse(any(x[:2] == ["systemctl", "disable"] for x in self.cmds))

    def test_replaced_or_new_serve_lock_refuses_apply(self):
        lock = self.make_serve_lock()
        planned = self.plan("controller")
        lock.unlink()
        lock = self.make_serve_lock()
        # Ensure inode drift even on filesystems that quickly recycle.
        lock.write_bytes(b"changed inode or content")
        with self.assertRaisesRegex(u.UninstallError, "serve lock inode changed"):
            u.apply(planned)
        lock.unlink()
        planned = self.plan("controller")
        self.make_serve_lock()
        with self.assertRaisesRegex(u.UninstallError, "serve lock appeared"):
            u.apply(planned)
        self.assertTrue(u.BINARY.exists())
        self.assertTrue(self.db.exists())

    def test_unsafe_serve_lock_symlink_hardlink_and_mode_refused(self):
        lock = self.make_serve_lock()
        lock.chmod(0o644)
        with self.assertRaisesRegex(u.UninstallError, "unsafe serve lock"):
            self.plan("full")
        lock.chmod(0o600)
        hardlink = u.STATE.parent / "another-serve-lock-reference"
        hardlink.hardlink_to(lock)
        with self.assertRaisesRegex(u.UninstallError, "unsafe serve lock"):
            self.plan("full")
        hardlink.unlink()
        lock.unlink()
        lock.symlink_to(self.db)
        with self.assertRaisesRegex(u.UninstallError, "unsafe path"):
            self.plan("full")

    def test_guided_retires_exact_running_box_and_archives(self):
        self.insert("INSERT INTO owned_boxes(uuid,project,name,state,deleted_at) VALUES(?,?,?,?,?)",
                    (self.box, "user-1001", "bw-example", "OWNED", 0))
        self.native = [{"uuid": self.box, "name": "bw-example", "state": "Running"}]
        plan = u.inspect("full", "user-1001", [], None, guided=True)
        self.assertTrue(plan["ready"])
        self.assertEqual(plan["allowlist"], [self.box])
        result = u.apply(plan)
        dest = Path(result["retirement_archive"])
        self.assertTrue((dest / "state-ledger.sqlite").is_file())
        self.assertTrue((dest / "boxweave.bin").is_file())
        self.assertFalse(self.native)
        self.assertLess(next(i for i,a in enumerate(self.cmds) if a[:2] == ["incus","stop"]),
                        next(i for i,a in enumerate(self.cmds) if a[:2] == ["incus","delete"]))

    def test_guided_exec_archive_preserves_contents_and_rejects_unknown_files(self):
        directory = u.STATE / u.EXEC_ARCHIVE_NAME
        directory.mkdir(mode=0o700)
        entry = directory / ("a" * 32 + ".stdout")
        entry.write_bytes(b"original")
        entry.chmod(0o600)
        with mock.patch.object(u.pwd, "getpwnam", return_value=types.SimpleNamespace(pw_uid=directory.stat().st_uid)):
            snapshot = u.inspect_exec_archive(directory.stat().st_uid)
            self.assertEqual(len(snapshot["files"]), 1)
            bad = directory / "unexpected"
            bad.write_text("no")
            with self.assertRaisesRegex(u.UninstallError, "unrecognized"):
                u.inspect_exec_archive(directory.stat().st_uid)
            bad.unlink()
        # Test the archive/retirement path against the validated proof without
        # changing real host ownership.
        real_inspect = u.inspect_exec_archive
        with mock.patch.object(u, "inspect_exec_archive",
                               side_effect=lambda uid: real_inspect(directory.stat().st_uid)):
            plan = u.inspect("full", "user-1001", [], None, guided=True)
            self.assertTrue(plan["ready"])
            result = u.apply(plan)
        self.assertEqual((Path(result["retirement_archive"]) / ("exec-" + entry.name)).read_bytes(), b"original")
        self.assertFalse(u.STATE.exists())

    def test_guided_history_requires_exact_released_exec_and_successful_delete(self):
        self.insert("INSERT INTO operations VALUES(?,?,?,?,?,?,?)",
                    ("e"*32, "user-1001", self.box, "UNKNOWN", "native1", "box_exec", self.box))
        self.insert("INSERT INTO operations VALUES(?,?,?,?,?,?,?)",
                    ("d"*32, "user-1001", self.box, "SUCCEEDED", "native2", "box_delete", self.box))
        self.insert("INSERT INTO owned_boxes VALUES(?,?,?,?,?,?,?)",
                    (self.box, "user-1001", "old", "DELETED", 20, self.box, "d"*32))
        self.assertFalse(u.inspect("full", "user-1001", [], None, guided=True)["ready"])
        self.insert("INSERT INTO recovery_audit VALUES(?,?,?,?,?)",
                    (1, "e"*32, "RELEASED", 10, "a"*64))
        plan = u.inspect("full", "user-1001", [], None, guided=True)
        self.assertTrue(plan["ready"])
        self.assertEqual(len(plan["sqlite"]["historical_released_exec"]), 1)
        self.assertFalse(self.plan("full")["ready"])
        self.insert("UPDATE operations SET state='FAILED' WHERE id=?", ("d"*32,))
        self.assertFalse(u.inspect("full", "user-1001", [], None, guided=True)["ready"])

    def test_guided_plan_reads_exec_archive_without_any_mutation(self):
        directory = u.STATE / u.EXEC_ARCHIVE_NAME
        directory.mkdir(mode=0o700)
        entry = directory / ("a" * 32 + ".stderr")
        entry.write_bytes(b"original-output")
        entry.chmod(0o600)
        original = u.inspect_exec_archive
        # CI synthetic user != host's dedicated uid; preserve all other checks.
        with mock.patch.object(u, "inspect_exec_archive",
                               side_effect=lambda uid: original(directory.stat().st_uid)), \
                mock.patch.object(u.os, "geteuid", return_value=0):
            data = u.inspect("full", "user-1001", [], None, guided=True)
            with self.assertRaisesRegex(u.UninstallError, "LEGACY_RETIREMENT_UNSUPPORTED"):
                u.main(["--plan", "--guided-full-plan", "--scope", "full",
                        "--project", "user-1001"])
        self.assertTrue(data["ready"])
        self.assertEqual(data["scope"], "full")
        self.assertTrue(data["guided"])
        self.assertEqual(len(data["exec_archive"]["files"]), 1)
        self.assertEqual(entry.read_bytes(), b"original-output")
        self.assertFalse(u.AUDIT.exists())
        self.assertEqual(self.cmds, [])

    def test_guided_terminal_timeout_and_released_historical_start(self):
        self.insert("INSERT INTO operations VALUES(?,?,?,?,?,?,?)",
                    ("s"*32, "user-1001", self.box, "UNKNOWN", "expired", "box_start", self.box))
        self.insert("INSERT INTO operations VALUES(?,?,?,?,?,?,?)",
                    ("w"*32, "user-1001", self.box, "TIMED_OUT", "", "box_wait_ready", self.box))
        self.insert("INSERT INTO operations VALUES(?,?,?,?,?,?,?)",
                    ("d"*32, "user-1001", self.box, "SUCCEEDED", "native", "box_delete", self.box))
        self.insert("INSERT INTO owned_boxes VALUES(?,?,?,?,?,?,?)",
                    (self.box, "user-1001", "retired", "DELETED", 20, self.box, "d"*32))
        # No RELEASED proof => fail closed even though native Box no longer exists.
        self.assertFalse(u.inspect("full", "user-1001", [], None, guided=True)["ready"])
        self.insert("INSERT INTO recovery_audit VALUES(?,?,?,?,?)",
                    (1, "s"*32, "RELEASED", 10, "a"*64))
        plan = u.inspect("full", "user-1001", [], None, guided=True)
        self.assertTrue(plan["ready"], plan["blockers"])
        self.assertEqual(plan["sqlite"]["unresolved_operations"], 0)
        self.assertEqual(len(plan["sqlite"]["historical_released_other"]), 1)
        self.assertFalse(self.plan("full")["ready"])
        self.insert("UPDATE operations SET state='FAILED' WHERE id=?", ("d"*32,))
        self.assertFalse(u.inspect("full", "user-1001", [], None, guided=True)["ready"])

    def test_guided_released_unknown_cannot_bypass_network_original(self):
        self.insert("INSERT INTO operations VALUES(?,?,?,?,?,?,?)",
                    ("p"*32, "user-1001", self.box, "UNKNOWN", "expired", "box_peer_set", self.box))
        self.insert("INSERT INTO operations VALUES(?,?,?,?,?,?,?)",
                    ("d"*32, "user-1001", self.box, "SUCCEEDED", "native", "box_delete", self.box))
        self.insert("INSERT INTO owned_boxes VALUES(?,?,?,?,?,?,?)",
                    (self.box, "user-1001", "retired", "DELETED", 20, self.box, "d"*32))
        self.insert("INSERT INTO recovery_audit VALUES(?,?,?,?,?)",
                    (1, "p"*32, "RELEASED", 10, "a"*64))
        self.assertFalse(u.inspect("full", "user-1001", [], None, guided=True)["ready"])

    def test_guided_archives_verified_prior_installer_backup(self):
        u.BACKUP.mkdir(mode=0o700)
        previous = {"schema": 2, "native_project": "user-1001",
                    "native_socket": "/var/lib/incus/unix.socket.user",
                    "service_user": "boxweave", "binary_path": str(u.BINARY),
                    "state_dir": str(u.STATE),
                    "binary_sha256": u.sha(b"prior-binary")}
        files = {"binary": b"prior-binary", "unit": b"prior-unit"}
        for name, body in files.items():
            (u.BACKUP / name).write_bytes(body)
            (u.BACKUP / name).chmod(0o600)
        receipt = {"Schema": 1, "Previous": previous,
                   "PreviousUnitSHA256": u.sha(files["unit"]),
                   "PreviousDBSHA256": "", "PreviousWALSHA256": "",
                   "PreviousSHMSHA256": ""}
        (u.BACKUP / "receipt.json").write_text(json.dumps(receipt))
        (u.BACKUP / "receipt.json").chmod(0o600)
        self.assertFalse(self.plan("full")["ready"])
        plan = u.inspect("full", "user-1001", [], None, guided=True)
        self.assertTrue(plan["ready"], plan["blockers"])
        self.assertEqual(len(plan["installer_backup"]["files"]), 3)
        result = u.apply(plan)
        saved = Path(result["retirement_archive"])
        for name, body in files.items():
            self.assertEqual((saved / ("installer-backup-" + name)).read_bytes(), body)
        self.assertTrue((saved / "installer-backup-receipt.json").is_file())
        self.assertFalse(u.BACKUP.exists())

    def test_guided_untrusted_backup_cannot_be_retired(self):
        u.BACKUP.mkdir(mode=0o700)
        (u.BACKUP / "unexpected").write_text("foreign")
        with self.assertRaises(u.UninstallError):
            u.inspect("full", "user-1001", [], None, guided=True)
        self.assertTrue((u.BACKUP / "unexpected").exists())

    def prepare_interrupted_native_retirement(self):
        self.install_retirement_fixture()
        plan = u.inspect("full", "user-1001", [], None, guided=True)
        self.assertTrue(plan["ready"], plan["blockers"])
        u.audited_write({"status": "STARTED", "scope": "full",
                         "host_sha256": plan["host_machine_id_sha256"],
                         "review_sha256": plan["review_sha256"],
                         "actions": plan["actions"],
                         "historical_released_exec": plan["sqlite"]["historical_released_exec"],
                         "historical_released_other": plan["sqlite"]["historical_released_other"]})
        archive = u.archive_controller(plan)
        self.assertEqual(u.audit_status()["status"], "STARTED")
        return plan, archive

    def test_interrupted_retirement_exact_archive_resume_and_audit(self):
        plan, archive = self.prepare_interrupted_native_retirement()
        receipt, old_plan = u.inspect_interrupted_retirement("user-1001", archive)
        self.assertTrue(receipt["ready"])
        self.assertEqual(receipt["phase"], "ARCHIVED_BEFORE_NATIVE_ROLLBACK")
        self.assertEqual(old_plan["review_sha256"], plan["review_sha256"])
        self.assertEqual(self.cmds, [])
        result = u.resume_interrupted_retirement(old_plan, archive)
        self.assertEqual(result["outcome"], "COMPLETE")
        self.assertEqual(result["retirement_archive"], archive)
        self.assertEqual(u.audit_status()["status"], "COMPLETE")
        self.assertFalse(u.STATE.exists())
        self.assertFalse(u.BINARY.exists())
        self.assertFalse(u.NATIVE.exists())
        self.assertEqual(len(list(u.RETIRED.glob("retired-*"))), 1)
        self.assertTrue((Path(archive) / "review.json").is_file())

    def test_interrupted_resume_rejects_archive_drift_without_effect(self):
        plan, archive = self.prepare_interrupted_native_retirement()
        (Path(archive) / "boxweave.bin").write_bytes(b"drift")
        with self.assertRaisesRegex(u.UninstallError, "copy changed"):
            u.inspect_interrupted_retirement("user-1001", archive)
        self.assertEqual(self.cmds, [])
        self.assertEqual(u.audit_status()["status"], "STARTED")
        self.assertTrue(u.NATIVE.exists())

    def test_interrupted_resume_rejects_original_audit_drift(self):
        plan, archive = self.prepare_interrupted_native_retirement()
        audit = json.loads(u.AUDIT.read_text())
        audit["review_sha256"] = "c" * 64
        u.AUDIT.write_text(json.dumps(audit))
        with self.assertRaisesRegex(u.UninstallError, "audit and archived plan disagree"):
            u.inspect_interrupted_retirement("user-1001", archive)
        self.assertEqual(self.cmds, [])
        self.assertTrue(u.BINARY.exists())

    def test_interrupted_resume_rejects_native_inflight(self):
        plan, archive = self.prepare_interrupted_native_retirement()
        native = json.loads(u.NATIVE.read_text())
        native["status"] = "ROLLBACK_IN_FLIGHT"
        u.NATIVE.write_text(json.dumps(native))
        with self.assertRaises(u.UninstallError):
            u.inspect_interrupted_retirement("user-1001", archive)
        self.assertEqual(self.cmds, [])
        self.assertEqual(u.audit_status()["status"], "STARTED")

    def test_guided_native_dependency_and_live_operation_refusals(self):
        entry = {"name": "bw-example", "type": "container", "status": "Running",
                 "config": {"volatile.uuid": self.box},
                 "expanded_devices": {"p": {"type": "proxy"}}}
        with mock.patch.object(u, "command", return_value=(json.dumps([entry]), 0)):
            with self.assertRaisesRegex(u.UninstallError, "native proxy"):
                REAL_NATIVE_INSTANCES("user-1001", guided=True)
        with mock.patch.object(u, "command", return_value=('[{"id":"active"}]', 0)):
            with self.assertRaisesRegex(u.UninstallError, "operation active or unverified"):
                REAL_REQUIRE_QUIET("user-1001")

    def test_guided_denial_and_drift_do_not_mutate(self):
        # Current full-only Scoped coordinator retains decline and stale
        # review refusal. No native or file effect is allowed.
        from contextlib import nullcontext
        initial = {"ready": True, "mode": u.SCOPED_MODE, "project": "user-1001"}
        changed = {**initial, "ready": False}
        for answer, plans, reason in (
                ("NO", [initial], "not approved"),
                ("REMOVE SCOPED user-1001", [initial, changed], "evidence changed")):
            with self.subTest(answer=answer), \
                    mock.patch.object(u.os, "geteuid", return_value=0), \
                    mock.patch.object(u, "scoped_plan", side_effect=plans), \
                    mock.patch.object(u, "scoped_incus_active"), \
                    mock.patch.object(u, "native_instances", return_value=[]), \
                    mock.patch.object(u, "scoped_lock", side_effect=lambda path: nullcontext()), \
                    mock.patch("builtins.open", side_effect=[io.StringIO(answer+"\n"), io.StringIO()]), \
                    contextlib.redirect_stdout(io.StringIO()):
                with self.assertRaisesRegex(u.UninstallError, reason):
                    u.main(["--scoped", "--full", "--project", "user-1001"])
            self.assertFalse(u.AUDIT.exists())
            self.assertFalse(u.SCOPED_FENCE.exists())
            self.assertTrue(u.BINARY.exists())
            self.assertEqual(self.cmds, [])

    def test_separate_root_peer_or_active_scriptlet_blocks(self):
        u.ROOT_UNIT.write_text("peer root helper")
        with self.assertRaisesRegex(u.UninstallError, "separate root"):
            self.plan()
        u.ROOT_UNIT.unlink()
        u.SCRIPTLET.write_text(json.dumps({"Status": "APPLIED"}))
        u.SCRIPTLET.chmod(0o600)
        with self.assertRaisesRegex(u.UninstallError, "global Scriptlet"):
            self.plan("full")

    def test_scoped_copy_accepts_copytree_string_paths_and_refuses_links(self):
        source = Path(self.t.name) / "copy-source"
        target = Path(self.t.name) / "copy-target"
        source.write_bytes(b"exact original")
        source.chmod(0o600)
        with mock.patch.object(u, "scoped_private_file", side_effect=lambda p, cap=None: u.file_fingerprint(p)):
            u.scoped_copy(str(source), str(target))
            self.assertEqual(source.read_bytes(), target.read_bytes())
            link = Path(self.t.name) / "linked-source"
            link.symlink_to(source)
            with self.assertRaises(u.UninstallError):
                u.scoped_copy(str(link), str(target) + "-other")

    def test_scoped_denial_creates_no_fence_or_audit(self):
        plan = {"ready": True, "mode": u.SCOPED_MODE, "project": "user-1001"}
        with mock.patch.object(u.os, "geteuid", return_value=0), \
                mock.patch.object(u, "scoped_plan", return_value=plan), \
                mock.patch.object(u, "scoped_incus_active", return_value="1234"), \
                mock.patch.object(u, "native_instances", return_value=[]), \
                mock.patch("builtins.open", side_effect=[io.StringIO("NO\n"), io.StringIO()]), \
                contextlib.redirect_stdout(io.StringIO()):
            with self.assertRaisesRegex(u.UninstallError, "not approved"):
                u.main(["--scoped", "--full", "--project", "user-1001"])
        self.assertFalse(u.AUDIT.exists())
        self.assertFalse(u.SCOPED_FENCE.exists())

    def test_scoped_native_quiescence_retained_terminal_only(self):
        terminal = {"id": "11111111-1111-4111-8111-111111111111",
                    "status": "Success", "status_code": 200, "may_cancel": False}
        for items in ([], [terminal], [{**terminal, "status": "Failure", "status_code": 400}],
                      [{**terminal, "status": "Cancelled", "status_code": 401}]):
            with mock.patch.object(u, "command", return_value=(json.dumps(items), 0)):
                u.require_quiescent_scoped_native("user-1001")
        for items in ([{**terminal, "status": "Running", "status_code": 103}],
                      [{**terminal, "status": "Running"}], [{**terminal, "may_cancel": True}],
                      [{**terminal, "id": "unknown"}], [terminal, terminal], {"operations": []},
                      [{**terminal, "status_code": 999}], [{"id": terminal["id"]}]):
            with mock.patch.object(u, "command", return_value=(json.dumps(items), 0)):
                with self.assertRaises(u.UninstallError):
                    u.require_quiescent_scoped_native("user-1001")
        with mock.patch.object(u, "command", return_value=(json.dumps([terminal]), 0)):
            REAL_REQUIRE_QUIET("user-1001")

    def test_offline_cli_uses_current_scoped_coordinator_only(self):
        for flag, attribute in (("--offline-plan", "plan"), ("--offline-full", "full"),
                                ("--offline-resume-plan", "resume_plan"), ("--offline-resume", "resume")):
            with self.subTest(flag=flag), mock.patch.object(u, "scoped_main", return_value=0) as scoped, \
                    mock.patch.object(u, "offline_main") as legacy, mock.patch.object(u, "offline_resume_main") as old_resume:
                self.assertEqual(u.main([flag, "--project", "user-1001"]), 0)
                self.assertTrue(getattr(scoped.call_args.args[0], attribute))
                self.assertEqual(scoped.call_args.kwargs, {"offline": True})
                legacy.assert_not_called()
                old_resume.assert_not_called()

    def test_offline_historical_fence_blocks_new_and_resume_without_effect(self):
        u.OFFLINE_FENCE.write_text("preserve exact original")
        before = u.OFFLINE_FENCE.read_bytes()
        with mock.patch.object(u, "scoped_main") as scoped:
            for flag in ("--offline-plan", "--offline-full", "--offline-resume-plan", "--offline-resume"):
                with self.subTest(flag=flag), self.assertRaisesRegex(u.UninstallError, "historical offline receipt"):
                    u.main([flag, "--project", "user-1001"])
            scoped.assert_not_called()
        self.assertEqual(u.OFFLINE_FENCE.read_bytes(), before)
        self.assertEqual(self.cmds, [])

    def test_offline_empty_preview_uses_cold_scoped_review(self):
        with mock.patch.object(u.os, "geteuid", return_value=0), \
                mock.patch.object(u, "scoped_inactive") as inactive, \
                mock.patch.object(u, "scoped_incus_active"), \
                mock.patch.object(u, "scoped_plan", return_value={"ready": True, "offline_entry": True}) as plan, \
                mock.patch.object(u, "scoped_drain_plan") as drain, contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(u.main(["--offline-plan", "--project", "user-1001"]), 0)
            plan.assert_called_once_with("user-1001", offline=True)
            inactive.assert_called_once_with(u.UNIT.name)
            drain.assert_not_called()
        self.assertFalse(u.AUDIT.exists())
        self.assertFalse(u.SCOPED_FENCE.exists())

    def test_settled_retirement_reader_mode_is_explicit_for_every_phase(self):
        report = {"project": "user-1001", "review_sha256": "a" * 64,
                  "table": "bw_pg_" + "b" * 16, "phase": "INSTALLED", "retired": 0}
        for offline in (False, True):
            for action in ("plan", "resume-plan", "restore", "guard"):
                with self.subTest(offline=offline, action=action), \
                        mock.patch.object(u, "file_fingerprint", return_value={"sha256": "c"}), \
                        mock.patch.object(u, "require_root_owned"), \
                        mock.patch.object(u, "command", return_value=(json.dumps(report), 0)) as call:
                    plan = {"project": "user-1001", "binary": {"sha256": "c"},
                            "scoped_native": report, "offline_entry": offline}
                    self.assertEqual(u.scoped_native(plan, action), report)
                    argv = call.call_args.args[0]
                    self.assertEqual(argv[:4], [str(u.BINARY), "native-scoped-retirement-" + action,
                                               "-project", "user-1001"])
                    self.assertEqual("-retirement-cold" in argv, offline)
                    self.assertEqual("-approve-local" in argv, action in ("restore", "guard"))
                    self.assertEqual(call.call_count, 1)

    def test_offline_unknown_route_never_normal_drain_approve(self):
        self.native = [{"uuid": "12345678-1234-1234-1234-123456789012"}]
        blocked = {"ready": False, "blockers": ["DRAIN_UNSETTLED_ORIGINALS"]}
        with mock.patch.object(u.os, "geteuid", return_value=0), \
                mock.patch.object(u, "scoped_inactive"), mock.patch.object(u, "scoped_incus_active"), \
                mock.patch.object(u, "scoped_drain_plan", return_value=blocked), \
                mock.patch.object(u, "scoped_drain_approve") as drain, \
                mock.patch.object(u, "scoped_plan", return_value={"ready": False}) as plan, \
                contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(u.main(["--offline-plan", "--project", "user-1001"]), 2)
            plan.assert_called_once_with("user-1001", offline=True, exceptional=True)
            drain.assert_not_called()
        self.assertFalse(u.AUDIT.exists())

    def test_offline_prefix_steps_require_exact_advance(self):
        initial = {"completed": 0, "total": 2, "next": "VERIFY_ONLY"}
        one = {"completed": 1, "total": 2, "next": "DISPATCH"}
        done = {"completed": 2, "total": 2, "next": "COMPLETE"}
        with mock.patch.object(u, "scoped_offline_progress", side_effect=[initial, one, done]) as step, \
                mock.patch.object(u, "scoped_offline_effect_proof", return_value={"proof": "a"}) as proof:
            self.assertEqual(u.scoped_offline_complete_prefix({}, u.RETIRED), {"proof": "a"})
            self.assertEqual(step.call_args_list, [mock.call({}), mock.call({}, effect=True), mock.call({}, effect=True)])
            proof.assert_called_once()
        with mock.patch.object(u, "scoped_offline_progress", side_effect=[initial, done]) as step, \
                mock.patch.object(u, "scoped_offline_effect_proof") as proof:
            with self.assertRaisesRegex(u.UninstallError, "advance exactly once"):
                u.scoped_offline_complete_prefix({}, u.RETIRED)
            self.assertEqual(step.call_count, 2)
            proof.assert_not_called()

    def test_offline_effect_archive_requires_exact_receipts(self):
        d = Path(self.t.name)
        target = "12345678-1234-1234-1234-123456789012"
        review = "a" * 64
        plan = {"offline_archive": {"targets": [{"uuid": target}], "review_sha256": review}}
        for i in range(2):
            for status in ("INTENT", "VERIFIED"):
                path = d / f"offline-effect-{i:04d}-{status.lower()}.json"
                path.write_text(json.dumps({"Schema": 1, "Review": review, "Index": i,
                                            "Kind": "ACL" if i else "INSTANCE", "UUID": target,
                                            "Status": status, "NativeID": ""}))
                path.chmod(0o600)
        with mock.patch.object(u, "scoped_private_file", side_effect=lambda p, cap: u.file_fingerprint(p)):
            self.assertEqual(len(u.scoped_offline_effect_proof(d, plan)), 4)
            extra = d / "offline-effect-0002-intent.json"
            extra.write_text("{}")
            with self.assertRaisesRegex(u.UninstallError, "unexpected archived"):
                u.scoped_offline_effect_proof(d, plan)
            extra.unlink()
            (d / "offline-effect-0000-verified.json").write_text("{}")
            with self.assertRaisesRegex(u.UninstallError, "identity changed"):
                u.scoped_offline_effect_proof(d, plan)

    def test_scoped_full_only_refuses_legacy_apply(self):
        with mock.patch.object(u.os, "geteuid", return_value=0):
            with self.assertRaisesRegex(u.UninstallError, "full-only"):
                u.main(["--scoped", "--apply", "--scope", "full", "--project", "user-1001"])
        self.assertFalse(u.SCOPED_FENCE.exists())

    def purge_fixture(self):
        plan = u.inspect("full", "user-1001", [], None, guided=True)
        self.assertTrue(plan["ready"])
        u.audited_write({"status": "STARTED", "scope": "full", "host_sha256": "a" * 64,
                         "review_sha256": plan["review_sha256"]})
        result = u.apply(plan)
        u.audited_complete(plan["review_sha256"], result)
        return Path(result["retirement_archive"])

    def test_large_purge_receipt_roundtrip_and_resume(self):
        # Realistic 6,000-entry fingerprint inventory reproduces the former
        # 1 MiB cap; existing tests exercise actual deletion and prefix checks.
        files = {str(u.AUDIT): {"sha256": "a" * 64, "size": 12}}
        for i in range(6000):
            name = str(u.RETIRED / "retired-12345678" / ("exec-output-%08d-stdout" % i))
            files[name] = {"sha256": "b" * 64, "device": 123, "inode": i + 1,
                           "mode": 384, "size": 12}
        plan = {"schema": 1, "project": "user-1001", "host_sha256": u.machine_sha(),
                "files": files, "directories": {}, "native_postflight_sha256": "e" * 64}
        with mock.patch.object(u, "purge_inventory", return_value=plan), \
                mock.patch.object(u, "purge_remaining") as remaining, \
                mock.patch.object(u, "purge_prefix") as prefix, \
                mock.patch.object(u, "scoped_private_file", side_effect=lambda path, cap=None: u.file_fingerprint(path)):
            receipt = u.purge_review("user-1001")
            self.assertGreater(len(u.canonical(receipt)), 1024 * 1024)
            u.scoped_write_json(u.PURGE_FENCE, receipt)
            self.assertEqual(u.purge_review("user-1001"), receipt)
            remaining.assert_called_once_with(plan)
            prefix.assert_called_once_with(plan)
            with self.assertRaises(u.UninstallError):
                u.scoped_write_json(u.SCOPED_FENCE, receipt)
            with mock.patch.object(u, "PURGE_RECEIPT_CAP", 1024):
                with self.assertRaises(u.UninstallError):
                    u.scoped_write_json(u.PURGE_FENCE, receipt)
            self.assertEqual(u.read_json(u.PURGE_FENCE, u.PURGE_RECEIPT_CAP), receipt)

    def test_review_summary_preserves_blockers_and_full_redirected_details(self):
        review = {"ready": False, "project": "user-1001", "review_sha256": "a" * 64,
                  "blockers": ["original unavailable"], "files": ["file-%d" % i for i in range(6000)],
                  "directories": ["archive"], "retained": ["Incus"], "irreversible": True}
        args = types.SimpleNamespace(summary=True, details=False)
        with contextlib.redirect_stdout(io.StringIO()) as out:
            u.emit_review(args, review)
        summary = json.loads(out.getvalue())
        self.assertEqual(summary["blockers"], review["blockers"])
        self.assertEqual(summary["files_count"], 6000)
        self.assertNotIn("files", summary)
        self.assertTrue(summary["irreversible"])
        for args in (types.SimpleNamespace(summary=False, details=False),
                     types.SimpleNamespace(summary=False, details=True)):
            with contextlib.redirect_stdout(io.StringIO()) as out:
                u.emit_review(args, review)
            self.assertEqual(json.loads(out.getvalue()), review)

    def test_purge_completed_archive_and_interrupted_prefix(self):
        archive = self.purge_fixture()
        with mock.patch.object(u, "purge_absent"), mock.patch.object(u, "purge_native_empty", return_value="e"*64), \
                mock.patch.object(u, "scoped_private_dir"), \
                mock.patch.object(u, "scoped_private_file", side_effect=lambda path, cap=None: u.file_fingerprint(path)):
            receipt = u.purge_review("user-1001")
            self.assertIn(str(archive / "state-ledger.sqlite"), receipt["plan"]["files"])
            self.assertTrue(u.AUDIT.exists())
            u.scoped_write_json(u.PURGE_FENCE, receipt)
            u.purge_order(receipt["plan"])[0].unlink()
            self.assertEqual(u.purge_review("user-1001"), receipt)
            # A new or changed file is not part of the approved prefix.
            stray = archive / "unreviewed"
            stray.write_bytes(b"untouched")
            with self.assertRaisesRegex(u.UninstallError, "unreviewed entry"):
                u.purge_review("user-1001")
            stray.unlink()
            self.assertEqual(u.purge_review("user-1001"), receipt)
            args = types.SimpleNamespace(project="user-1001", scoped=False, scope=None,
                retirement_archive=None, guided_full_plan=False, box_uuid=[], native_prepare_sha256=None,
                confirm_host_sha256=None, confirm_review_sha256=None, purge_plan=False)
            from contextlib import nullcontext
            with mock.patch.object(u.os, "geteuid", return_value=0), \
                    mock.patch.object(u, "scoped_lock", side_effect=lambda path: nullcontext()), \
                    mock.patch("builtins.open", side_effect=[io.StringIO("PURGE user-1001\n"), io.StringIO()]), \
                    contextlib.redirect_stdout(io.StringIO()):
                self.assertEqual(u.purge_main(args), 0)
            self.assertFalse(u.AUDIT.exists())
            self.assertFalse(u.RETIRED.exists())
            self.assertFalse(u.PURGE_FENCE.exists())

    def test_h2c_purge_archive_drift_and_nonprefix(self):
        archive = self.purge_fixture()
        with mock.patch.object(u, "purge_absent"), mock.patch.object(u, "purge_native_empty", return_value="e"*64), \
                mock.patch.object(u, "scoped_private_dir"), \
                mock.patch.object(u, "scoped_private_file", side_effect=lambda path, cap=None: u.file_fingerprint(path)):
            ledger = archive / "state-ledger.sqlite"
            original = ledger.read_bytes()
            ledger.write_bytes(original + b"drift")
            with self.assertRaisesRegex(u.UninstallError, "content receipt mismatch"):
                u.purge_review("user-1001")
            ledger.write_bytes(original)
            receipt = u.purge_review("user-1001")
            self.assertEqual(receipt["schema"], 2)
            u.scoped_write_json(u.PURGE_FENCE, receipt)
            u.purge_order(receipt["plan"])[-1].unlink()
            with self.assertRaisesRegex(u.UninstallError, "NON_PREFIX"):
                u.purge_review("user-1001")
            self.assertTrue(u.PURGE_FENCE.exists())
            self.assertTrue(archive.exists())

    def test_h2c_purge_repeat_resume_at_every_boundary(self):
        archive = self.purge_fixture()
        with mock.patch.object(u, "purge_absent"), mock.patch.object(u, "purge_native_empty", return_value="e"*64), \
                mock.patch.object(u, "scoped_private_dir"), \
                mock.patch.object(u, "scoped_private_file", side_effect=lambda path, cap=None: u.file_fingerprint(path)):
            receipt = u.purge_review("user-1001")
            u.scoped_write_json(u.PURGE_FENCE, receipt)
            foreign = archive.parent.parent / "foreign"
            foreign.write_text("retain")
            order = u.purge_order(receipt["plan"])
            for index, path in enumerate(order):
                self.assertEqual(u.purge_review("user-1001"), receipt)
                self.assertEqual(u.purge_review("user-1001"), receipt)
                self.assertEqual(u.purge_prefix(receipt["plan"]), index)
                if str(path) in receipt["plan"]["directories"]:
                    path.rmdir()
                else:
                    u.exact_unlink(path, receipt["plan"]["files"][str(path)])
                u.scoped_sync_dir(path.parent)
                self.assertTrue(u.PURGE_FENCE.exists())
            self.assertEqual(u.purge_review("user-1001"), receipt)
            u.purge_execute(receipt)
            self.assertFalse(u.PURGE_FENCE.exists())
            self.assertEqual(foreign.read_text(), "retain")

    def test_h2c_purge_mount_and_foreign_receipt_refused(self):
        archive = self.purge_fixture()
        with mock.patch.object(u, "purge_absent"), mock.patch.object(u, "purge_native_empty", return_value="e"*64), \
                mock.patch.object(u, "scoped_private_dir"), \
                mock.patch.object(u, "scoped_private_file", side_effect=lambda path, cap=None: u.file_fingerprint(path)):
            with mock.patch.object(u, "maintenance_mounts", return_value=[str(archive / "state-ledger.sqlite")]):
                with self.assertRaisesRegex(u.UninstallError, "PURGE_MOUNTED"):
                    u.purge_review("user-1001")
            receipt = u.purge_review("user-1001")
            foreign = archive.parent.parent / "foreign"
            foreign.write_text("retain")
            receipt["plan"]["files"][str(foreign)] = u.file_fingerprint(foreign)
            receipt["review_sha256"] = u.sha(u.canonical(receipt["plan"]))
            u.scoped_write_json(u.PURGE_FENCE, receipt)
            with self.assertRaisesRegex(u.UninstallError, "foreign path"):
                u.purge_review("user-1001")
            self.assertEqual(foreign.read_text(), "retain")

    def test_h2c_offline_postnative_cleanup_repeated_interruption(self):
        lock = u.STATE / u.SERVE_LOCK_NAME
        lock.write_bytes(b"")
        lock.chmod(0o600)
        plan = u.inspect("full", "user-1001", [], None, guided=True)
        self.assertTrue(plan["ready"])
        plan.update(mode=u.OFFLINE_MODE, offline_originals=[])
        plan["review_sha256"] = u.sha(u.canonical({k:v for k,v in plan.items()
                                                    if k not in ("review_sha256","ready","actions","retained")}))
        archive = Path(u.archive_controller(plan))
        content = u.legacy_archive_content(archive, plan, historical=True)
        fence = {"schema":1,"project":"user-1001","review_sha256":plan["review_sha256"]}
        u.audited_write({"status":"STARTED","mode":u.OFFLINE_MODE,"scope":"full",
                         "phase":"NATIVE_RESTORED","host_sha256":plan["host_machine_id_sha256"],
                         "review_sha256":plan["review_sha256"],"offline_plan":plan,
                         "archive":str(archive),"archive_content_sha256":content,
                         "verified_deleted":[],"unresolved_originals":[]})
        u.scoped_write_json(u.OFFLINE_FENCE, fence)
        def unit_props(name,*props):
            path = next(x for x in (u.UNIT,u.RETIREMENT_UNIT,u.ROOT_UNIT) if x.name==name)
            values = {"LoadState":"loaded" if path.exists() else "not-found",
                      "FragmentPath":str(path) if path.exists() else "", "DropInPaths":"",
                      "ActiveState":"inactive","MainPID":"0","UnitFileState":"disabled" if path.exists() else ""}
            return {k:values[k] for k in props}
        def absent(**kw):
            self.assertFalse(any(x.exists() for x in (u.STATE,u.UNIT,u.BINARY,u.NATIVE)))
        with mock.patch.object(u,"scoped_private_dir"), \
                mock.patch.object(u,"scoped_private_file",side_effect=lambda path,cap=None:u.file_fingerprint(path)), \
                mock.patch.object(u,"offline_restored_native",return_value="e"*64), \
                mock.patch.object(u,"scoped_properties",side_effect=unit_props), \
                mock.patch.object(u,"purge_absent",side_effect=absent):
            record = u.read_json(u.AUDIT)
            record["phase"]="BOX_DELETED"
            u._replace_audit(record)
            with self.assertRaisesRegex(u.UninstallError,"NATIVE_PREFIX_UNPROVEN"):
                u.offline_resume_preview("user-1001")
            record["phase"]="NATIVE_RESTORED"
            u._replace_audit(record)
            original_unlink = u.exact_unlink
            for _ in range(5):
                preview = u.offline_resume_preview("user-1001")
                self.assertEqual(preview, u.offline_resume_preview("user-1001"))
                if not preview["remaining_files"]:
                    break
                def interrupt(path,proof):
                    original_unlink(path,proof)
                    raise InterruptedError("fixture crash after exact unlink")
                with mock.patch.object(u,"exact_unlink",side_effect=interrupt), self.assertRaises(InterruptedError):
                    u.offline_cleanup_files(u.read_json(u.AUDIT))
                self.assertTrue(u.OFFLINE_FENCE.exists())
                self.assertEqual(u.read_json(u.AUDIT)["status"],"STARTED")
            result=u.offline_cleanup_files(u.read_json(u.AUDIT))
            self.assertEqual(result["archive_content_sha256"],content)
            u.audited_complete(plan["review_sha256"],result)
            self.assertEqual(u.offline_resume_preview("user-1001")["status"],"COMPLETE")
            self.assertEqual(u.offline_resume_preview("user-1001")["remaining_files"],{})
            self.assertEqual(u.read_json(u.OFFLINE_FENCE),fence)
            self.assertTrue(archive.exists())

    def test_purge_refuses_incomplete_audit_and_unreferenced_archive(self):
        archive = self.purge_fixture()
        with mock.patch.object(u, "purge_absent"), mock.patch.object(u, "purge_native_empty", return_value="e"*64), \
                mock.patch.object(u, "scoped_private_dir"), \
                mock.patch.object(u, "scoped_private_file", side_effect=lambda path, cap=None: u.file_fingerprint(path)):
            stray = archive.parent / "retired-orphan00"
            stray.mkdir()
            with self.assertRaisesRegex(u.UninstallError, "unreferenced"):
                u.purge_review("user-1001")
            stray.rmdir()
            audit = u.read_json(u.AUDIT)
            audit["status"] = "STARTED"
            u._replace_audit(audit)
            with self.assertRaisesRegex(u.UninstallError, "COMPLETE"):
                u.purge_review("user-1001")
            self.assertTrue(archive.exists())
            self.assertFalse(u.PURGE_FENCE.exists())

class ScopedDrainInventory(unittest.TestCase):
    def test_foreign_resources_are_not_owned_but_real_conflicts_refuse(self):
        project = "user-1002"
        uuid = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
        scope = {"boxes": [{"name": "same", "uuid": uuid, "acl": "bw-owned"}]}
        acls = [{"name": name} for name in ("bw-peer-quarantine", "bw-owned", "operator-acl")]
        owned = {"project": project, "name": "same", "config": {"volatile.uuid": uuid},
                 "expanded_devices": {"eth0": {"type": "nic", "network": "incusbr-1002"}}}
        foreign = {"project": "default", "name": "same",
                   "config": {"volatile.uuid": "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"},
                   "expanded_devices": {"eth0": {"type": "nic", "network": "incusbr0"}}}

        def review(acl_list, instance_list):
            with mock.patch.object(u, "command",
                                   side_effect=[(json.dumps(acl_list), 0), (json.dumps(instance_list), 0)]):
                u.scoped_drain_global_inventory(project, scope)

        review(acls, [foreign, owned])
        for bad_acls, bad_instances in (
            (acls + [{"name": "bw-unclaimed"}], [foreign, owned]),
            (acls + [{"name": "operator-acl"}], [foreign, owned]),
            (acls, [foreign]),
            (acls, [foreign, owned, owned]),
            (acls, [owned, dict(foreign, config={"volatile.uuid": uuid})]),
            (acls, [owned, dict(foreign, expanded_devices={"eth0": {"type": "nic", "parent": "incusbr-1002"}})]),
        ):
            with self.subTest(acls=bad_acls, instances=bad_instances), self.assertRaises(u.UninstallError):
                review(bad_acls, bad_instances)


if __name__ == "__main__":
    unittest.main()
