#!/usr/bin/env python3
"""Real installed project policy drift and explicit abandoned Create recovery."""
from contextlib import closing
import hashlib
import json
import os
from pathlib import Path
import sqlite3
import subprocess
import sys
import tempfile
import time
from mcp_testkit import LoopbackMCP, MCPToolError, MCPTransportError, token_receipt_id
from n2_installed_lifecycle import op, token, tty_run

BIN = "/usr/local/bin/boxweave"
DB = "file:/var/lib/boxweave/ledger.sqlite?mode=ro"
ROOT = Path("/var/lib/boxweave-scoped-peer-v2")


def command(*args, ok=True):
    p = subprocess.run(args, capture_output=True, text=True, timeout=120)
    if (p.returncode == 0) != ok:
        raise AssertionError((args[:4], p.returncode, p.stdout, p.stderr))
    return p


def cli(project, *args, ok=True):
    p = command(BIN, *args, "-project", project, ok=ok)
    return json.loads(p.stdout) if p.stdout.strip() else None


def rows(sql, args=()):
    # sqlite3.Connection.__exit__ ends a transaction, not the connection.
    # Release the fixture's reader before stopped-controller cold capture.
    with closing(sqlite3.connect(DB, uri=True)) as db:
        return db.execute(sql, args).fetchall()


def native(project, name):
    return json.loads(command("incus", "query", "/1.0/instances/" + name + "?project=" + project).stdout)


def project_config(project):
    return json.loads(command("incus", "query", "/1.0/projects/" + project).stdout)["config"]


def revoked_review_attempt(project, args):
    # This independently revocable actor is used only for the faulted
    # reviewed request. The original fixture actor remains untouched.
    with tempfile.TemporaryDirectory(prefix="bw-pr211-revoke-") as work:
        receipt = Path(work) / "actor.receipt"
        fd = os.open(receipt, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(fd, "w") as f:
            subprocess.run(["runuser", "-u", "boxweave", "--", BIN, "token-create",
                            "-project", project, "-ttl", "30m"], check=True, stdout=f)
        try:
            with LoopbackMCP(token=token(receipt), allow_mutations=True, timeout=60) as remote:
                attempt = remote.call("operation_recover", args).structured["reviewed_attempt"]
                wait_reviewed_attempt(remote, attempt["operation_id"], "UNKNOWN")
        finally:
            subprocess.run(["runuser", "-u", "boxweave", "--", BIN, "token-revoke", "-project", project,
                            "-id", token_receipt_id(receipt)], check=True, stdout=subprocess.DEVNULL)
        assert rows("SELECT revoked FROM credentials WHERE id=?", (token_receipt_id(receipt),)) == [(1,)]
        return attempt


def settle_revoked_offline(c, project, rid, outcome):
    before = rows("SELECT tracking_id,actor_id,token_id,key_digest,intent_digest FROM operations WHERE id=?", (rid,))
    c.close()
    command("systemctl", "stop", "boxweave.service")
    try:
        args = ["recover", "--reviewed-resolve", "--operation", rid]
        plan = cli(project, *args, "--plan")
        assert plan["state"] == "REVIEW_READY" and plan["outcome"] == outcome, plan
        cli(project, *args, "--apply", "--confirm-review-sha256", plan["review_sha256"], ok=False)
        cli(project, *args, "--apply", "--approve-local", "--confirm-review-sha256", "a"*64, ok=False)
        result = cli(project, *args, "--apply", "--approve-local", "--reviewer", "pr211-local-takeover",
                     "--confirm-review-sha256", plan["review_sha256"])
        assert result["operation_id"] == rid and result["state"] == "SUCCEEDED", result
        assert rows("SELECT tracking_id,actor_id,token_id,key_digest,intent_digest FROM operations WHERE id=?", (rid,)) == before
        assert rows("SELECT reviewer,decision FROM recovery_audit WHERE operation_id=?", (rid,)) == [("host-local:pr211-local-takeover", "LOCAL_REVIEWED_SETTLEMENT")]
        assert command("systemctl", "show", "-p", "MainPID", "--value", "boxweave.service").stdout.strip() == "0"
        print("PR211_REVOKED_ACTOR_OFFLINE_" + outcome + "=PASS", flush=True)
    finally:
        command("systemctl", "start", "boxweave.service")
        deadline = time.monotonic() + 15
        while True:
            try:
                c.connect()
                break
            except MCPTransportError:
                if time.monotonic() >= deadline:
                    raise
                c.close()
                time.sleep(0.2)
    assert c.operation_get(rid)["state"] == "SUCCEEDED"


def repair(c, project, guided, remote_apply=False, suffix="local", local_resolve=False, interrupt=False):
    plan = cli(project, "recover", "--project-repair", "--plan")
    before_review = project_config(project)
    remote = c.call("operation_recover", {"operation_id": "", "mode": "project_repair_plan"}).structured
    assert remote["project_policy"] == plan, remote
    assert project_config(project) == before_review
    print("PR211_MCP_PROJECT_POLICY_REVIEW=PASS", flush=True)
    assert plan["state"] == "DRIFT" and plan["repairable"], plan
    changes = {x["key"] for x in plan["settings"] if x["repairable"]}
    assert changes == {"restricted.snapshots", "restricted.backups"}, plan
    before = project_config(project)
    args = ["recover", "--project-repair", "--apply", "--confirm-review-sha256", plan["review_sha256"]]
    cli(project, *args, ok=False)
    assert project_config(project) == before
    command("incus", "project", "set", project, "user.pr211-stale-review=fixture")
    cli(project, *args, "--approve-local", ok=False)
    assert project_config(project).get("restricted.snapshots") != "allow"
    if remote_apply:
        stale = c.call("operation_recover", {"operation_id": "", "mode": "project_repair_apply",
                       "review_sha256": plan["review_sha256"],
                       "idempotency_key": "pr211-stale-project-review-" + suffix}).structured["reviewed_attempt"]
        wait_reviewed_attempt(c, stale["operation_id"], "FAILED")
        assert not (ROOT / ("discard-" + stale["operation_id"] + "-project-repair-intent.json")).exists()
        assert project_config(project).get("restricted.snapshots") != "allow"
        print("PR211_MCP_PROJECT_STALE_REVIEW=PASS", flush=True)
    command("incus", "project", "unset", project, "user.pr211-stale-review")
    before = project_config(project)
    plan = cli(project, "recover", "--project-repair", "--plan")
    if remote_apply and interrupt:
        remote_args = {"operation_id": "", "mode": "project_repair_apply",
                       "review_sha256": plan["review_sha256"],
                       "idempotency_key": "pr211-mcp-project-repair-" + suffix}
        # The separately compiled hosted fault candidate omits only the
        # first reply after the native effect and durable proof are verified.
        # The installed ledger is never edited by this fault apparatus.
        attempt = revoked_review_attempt(project, remote_args) if local_resolve else c.call("operation_recover", remote_args).structured["reviewed_attempt"]
        rid = attempt["operation_id"]
        wait_reviewed_attempt(c, rid, "UNKNOWN")
        stages = [ROOT / ("discard-" + rid + "-project-repair-" + stage + ".json")
                  for stage in ("intent", "dispatch", "verified")]
        assert all(p.is_file() for p in stages), stages
        original_witnesses = [(p.read_bytes(), p.stat().st_ino) for p in stages]
        original_identity = rows("SELECT tracking_id,actor_id,token_id,key_digest,intent_digest FROM operations WHERE id=?", (rid,))
        assert project_config(project) == dict(before, **{"restricted.snapshots": "allow", "restricted.backups": "allow"})
        assert rows("SELECT decision FROM recovery_audit WHERE operation_id=?", (rid,)) == []
        print("PR211_PROJECT_VERIFIED_BEFORE_SETTLEMENT=PASS", flush=True)
        if local_resolve:
            settle_revoked_offline(c, project, rid, "PROJECT_POLICY_REPAIRED")
        else:
            # The approved intent is independent of the controller PID once
            # dispatched. Reconnect explicitly; never issue a fresh repair key.
            c.close()
            command("systemctl", "restart", "boxweave.service")
            deadline = time.monotonic() + 15
            while True:
                try:
                    c.connect()
                    break
                except MCPTransportError:
                    if time.monotonic() >= deadline:
                        raise
                    c.close()
                    time.sleep(0.2)
            resumed = c.call("operation_recover", remote_args).structured["reviewed_attempt"]
            assert resumed["operation_id"] == rid and resumed["duplicate"], resumed
            wait_reviewed_attempt(c, rid, "SUCCEEDED")
            replay = c.call("operation_recover", remote_args).structured["reviewed_attempt"]
            assert replay["operation_id"] == rid and replay["state"] == "SUCCEEDED" and replay["duplicate"], replay
        assert [(p.read_bytes(), p.stat().st_ino) for p in stages] == original_witnesses
        assert rows("SELECT tracking_id,actor_id,token_id,key_digest,intent_digest FROM operations WHERE id=?", (rid,)) == original_identity
        if not local_resolve:
            print("PR211_MCP_PROJECT_REPAIR_RESTART_RESUME=PASS", flush=True)
    elif remote_apply:
        remote_args = {"operation_id": "", "mode": "project_repair_apply",
                       "review_sha256": plan["review_sha256"],
                       "idempotency_key": "pr211-mcp-project-repair-" + suffix}
        attempt = c.call("operation_recover", remote_args).structured["reviewed_attempt"]
        rid = attempt["operation_id"]
        final = wait_reviewed_attempt(c, rid, "SUCCEEDED", reconnect=True)
        assert final["tracking_id"] == attempt["tracking_id"], final
        stages = [ROOT / ("discard-" + rid + "-project-repair-" + stage + ".json")
                  for stage in ("intent", "dispatch", "verified")]
        assert all(p.is_file() for p in stages), stages
        witnesses = [(p.read_bytes(), p.stat().st_ino) for p in stages]
        replay = c.call("operation_recover", remote_args).structured["reviewed_attempt"]
        assert replay["operation_id"] == rid and replay["tracking_id"] == attempt["tracking_id"]
        assert replay["state"] == "SUCCEEDED" and replay["duplicate"], replay
        assert [(p.read_bytes(), p.stat().st_ino) for p in stages] == witnesses
        print("PR211_MCP_PROJECT_CLIENT_RECONNECT=PASS", flush=True)
        print("PR211_MCP_PROJECT_REPAIR_APPLY=PASS", flush=True)
    elif guided:
        tty_run([BIN, "recover", "--project-repair", "--guided", "-project", project],
                [(("Type RECOVER " + plan["review_sha256"]).encode(), "RECOVER " + plan["review_sha256"])])
    else:
        assert cli(project, "recover", "--project-repair", "--apply", "--approve-local",
                   "--confirm-review-sha256", plan["review_sha256"])["state"] == "MATCH"
    expected = dict(before, **{"restricted.snapshots": "allow", "restricted.backups": "allow"})
    assert project_config(project) == expected
    assert cli(project, "recover", "--project-repair", "--plan")["state"] == "MATCH"
    print("PR211_PROJECT_REPAIR=PASS", flush=True)


def wait_reviewed_attempt(c, recovery_id, expected, reconnect=False):
    # Independent SQLite evidence avoids holding a shared HTTP long-poll
    # against the Root helper's exclusive request byte during maintenance.
    # An admitted receipt can be read in a new client session; this is
    # client-session continuity, not a controller/settlement fault injection.
    if reconnect:
        c.close()
    deadline = time.monotonic() + 120
    while time.monotonic() < deadline:
        state = rows("SELECT state FROM operations WHERE id=?", (recovery_id,))
        if state == [(expected,)]:
            try:
                if reconnect:
                    c.connect()
                    reconnect = False
                return c.operation_get(recovery_id)
            except MCPTransportError:
                if c.last_status != 503:
                    raise
                if reconnect:
                    c.close()
                # The restricted worker may have committed while Root is
                # still releasing its exclusive gate. Retry only the read.
                time.sleep(0.2)
                continue
        if state and state[0][0] in ("FAILED", "CANCELLED", "TIMED_OUT"):
            raise AssertionError((recovery_id, state, expected))
        time.sleep(0.2)
    detail = rows("SELECT state,error_class FROM operations WHERE id=?", (recovery_id,))
    raise AssertionError((recovery_id, detail, expected))


def scenario(c, project, suffix, absent, remote_apply=False, offline=False, local_resolve=False, independent=None, interrupt=False):
    assert not local_resolve or (remote_apply and interrupt)
    name = "pr211-abandoned-" + suffix
    base = c.host_status()
    for key in ("restricted.snapshots", "restricted.backups"):
        command("incus", "project", "unset", project, key)
    rec = c.call("box_create", {"name": name, "cpu": 1, "memory_mib": 256, "disk_gib": 2,
                               "image": "local:boxweave-ubuntu-24.04", "start": False, "internet": False,
                               "boot.autostart": False, "idempotency_key": "pr211-create-" + suffix,
                               "work_ref": "pr211-native-discard"}).structured
    oid = rec["operation_id"]
    original = c.poll_operation(oid, seconds=120)
    assert original["state"] == "UNKNOWN" and original["native_operation_id"], original
    inst = native(project, name)
    assert inst["status"] == "Stopped" and inst["config"]["user.boxweave.create_operation"] == oid
    uuid = inst["config"]["volatile.uuid"]
    assert not (ROOT / ("op-" + oid)).exists()
    claims = rows("SELECT layer,resource_key FROM operation_resource_claims WHERE operation_id=? ORDER BY resource_key", (oid,))
    assert len(claims) == 5, claims
    if absent:
        command("incus", "delete", name, "--project", project)
    doctor = subprocess.run([BIN, "doctor", "-project", project], capture_output=True, text=True, timeout=60)
    assert doctor.returncode in (0, 1), doctor.stderr
    d = json.loads(doctor.stdout)["diagnostic"]
    assert d["project_policy"]["state"] == "DRIFT", d["project_policy"]
    assert any(x["code"] == "CURRENT_PROJECT_POLICY_DRIFT" for x in d["issues"])
    if offline:
        c.close()
        command("systemctl", "stop", "boxweave.service")
        try:
            before = project_config(project)
            plan = cli(project, "recover", "--project-repair", "--plan")
            assert plan["state"] == "DRIFT" and plan["repairable"], plan
            assert cli(project, "recover", "--project-repair", "--apply", "--approve-local",
                       "--confirm-review-sha256", plan["review_sha256"])["state"] == "MATCH"
            assert project_config(project) == dict(before, **{"restricted.snapshots": "allow", "restricted.backups": "allow"})
            assert command("systemctl", "show", "-p", "MainPID", "--value", "boxweave.service").stdout.strip() == "0"
            plan = cli(project, "recover", "--discard-create", "--plan", "--operation", oid)
            assert plan["state"] == "REVIEW_READY" and plan["native_presence"] == ("ABSENT" if absent else "PRESENT"), plan
            args = ["recover", "--discard-create", "--apply", "--operation", oid, "--reviewer", "pr211-offline-ci",
                    "--recovery-key", "pr211-offline-discard-" + suffix, "--confirm-review-sha256", plan["review_sha256"], "--approve-local"]
            result = cli(project, *args)
            assert result["disposition"] == "DISCARDED", result
            replay = cli(project, *args)
            assert replay["operation"]["operation_id"] == result["operation"]["operation_id"] and replay["operation"]["duplicate"], replay
            assert command("systemctl", "show", "-p", "MainPID", "--value", "boxweave.service").stdout.strip() == "0"
            ledger = Path("/var/lib/boxweave/ledger.sqlite")
            owner = ledger.parent.stat().st_uid
            for path in [ledger, Path(str(ledger) + "-wal"), Path(str(ledger) + "-shm"), Path(str(ledger) + ".serve.lock")]:
                if path.exists():
                    assert path.stat().st_uid == owner, path
            print("PR211_OFFLINE_PROJECT_REPAIR_AND_DISCARD=PASS", flush=True)
        finally:
            command("systemctl", "start", "boxweave.service")
            deadline = time.monotonic() + 15
            while True:
                try:
                    c.connect()
                    break
                except MCPTransportError:
                    if time.monotonic() >= deadline:
                        raise
                    c.close()
                    time.sleep(0.2)
    else:
        repair(c, project, guided=not absent, remote_apply=remote_apply, suffix=suffix, local_resolve=local_resolve, interrupt=interrupt)
        if independent is not None:
            independent(oid, name, uuid)
        plan = cli(project, "recover", "--discard-create", "--plan", "--operation", oid)
        assert plan["state"] == "REVIEW_READY" and plan["native_presence"] == ("ABSENT" if absent else "PRESENT"), plan
        if not absent:
            assert plan["observed_uuid"] == uuid
            # Refuse a replaced marker on this exact disposable native fixture.
            command("incus", "config", "set", name, "user.boxweave.create_operation=" + "f"*32, "--project", project)
            cli(project, "recover", "--discard-create", "--plan", "--operation", oid, ok=False)
            command("incus", "config", "set", name, "user.boxweave.create_operation=" + oid, "--project", project)
            plan = cli(project, "recover", "--discard-create", "--plan", "--operation", oid)
        remote = c.call("operation_recover", {"operation_id": oid, "mode": "discard_create_plan"}).structured
        assert remote["discard_create"] == plan, remote
        assert c.operation_get(oid)["state"] == "UNKNOWN"
        assert rows("SELECT layer,resource_key FROM operation_resource_claims WHERE operation_id=? ORDER BY resource_key", (oid,)) == claims
        assert not (ROOT / ("discard-" + oid + "-intent.json")).exists()
        print("PR211_MCP_DISCARD_REVIEW_" + suffix.upper() + "=PASS", flush=True)
        args = ["recover", "--discard-create", "--apply", "--operation", oid, "--reviewer", "pr211-ci",
                "--recovery-key", "pr211-discard-original-" + suffix, "--confirm-review-sha256", plan["review_sha256"]]
        cli(project, *args, ok=False)
        assert not (ROOT / ("discard-" + oid + "-intent.json")).exists()
        remote_args = {"mode": "discard_create_apply", "operation_id": oid,
                       "review_sha256": plan["review_sha256"],
                       "idempotency_key": "pr211-mcp-discard-" + suffix}
        recovery_id = None
        if not absent and interrupt:
            # Native effect and every journal stage must exist before the
            # fixture's deliberate first settlement refusal is accepted.
            assert len(oid) == 32 and all(ch in "0123456789abcdef" for ch in oid)
            if remote_apply:
                attempt = revoked_review_attempt(project, remote_args) if local_resolve else c.call("operation_recover", remote_args).structured["reviewed_attempt"]
                recovery_id = attempt["operation_id"]
                assert attempt["state"] == "DISPATCHING" and recovery_id != oid, attempt
                pending = wait_reviewed_attempt(c, recovery_id, "UNKNOWN")
                assert pending["tracking_id"] == attempt["tracking_id"]
                recovery_identity = rows("SELECT tracking_id,actor_id,token_id,key_digest,intent_digest FROM operations WHERE id=?", (recovery_id,))
            else:
                failed = command(BIN, *args, "--approve-local", "-project", project, ok=False)
                assert "PR211_FIXTURE_VERIFIED_DISCARD_SETTLEMENT_UNAVAILABLE" in failed.stderr, failed.stderr
                print("PR211_DISCARD_FAULT_CLI_RESULT", failed.stderr.strip(), flush=True)
            stage_paths = [ROOT / ("discard-" + oid + "-" + stage + ".json")
                           for stage in ("intent", "delete-dispatch", "delete-native", "verified")]
            assert all(p.is_file() for p in stage_paths), stage_paths
            original_witnesses = [(p.read_bytes(), p.stat().st_ino) for p in stage_paths]
            command("incus", "query", "/1.0/instances/" + name + "?project=" + project, ok=False)
            assert c.operation_get(oid)["state"] == "UNKNOWN"
            assert rows("SELECT decision FROM recovery_audit WHERE operation_id=?", (oid,)) == []
            assert rows("SELECT layer,resource_key FROM operation_resource_claims WHERE operation_id=? ORDER BY resource_key", (oid,)) == claims
            print("PR211_DISCARD_INTERRUPTED_COMMIT=PASS", flush=True)
        if local_resolve:
            assert recovery_id
            dispatch = ROOT / ("discard-" + oid + "-delete-dispatch.json")
            before_dispatch = dispatch.read_bytes(), dispatch.stat().st_ino
            settle_revoked_offline(c, project, recovery_id, "DISCARDED")
            assert (dispatch.read_bytes(), dispatch.stat().st_ino) == before_dispatch
        elif remote_apply:
            attempt = c.call("operation_recover", remote_args).structured["reviewed_attempt"]
            if recovery_id is not None:
                assert attempt["operation_id"] == recovery_id and attempt["duplicate"], attempt
            recovery_id = attempt["operation_id"]
            final_recovery = wait_reviewed_attempt(c, recovery_id, "SUCCEEDED", reconnect=not interrupt)
            assert final_recovery["state"] == "SUCCEEDED" and final_recovery["tracking_id"] == attempt["tracking_id"]
            stages = ["intent", "verified"] + ([] if absent else ["delete-dispatch", "delete-native"])
            paths = [ROOT / ("discard-" + oid + "-" + stage + ".json") for stage in stages]
            witnesses = [(p.read_bytes(), p.stat().st_ino) for p in paths]
            replay = c.call("operation_recover", remote_args).structured["reviewed_attempt"]
            assert replay["operation_id"] == recovery_id and replay["duplicate"] and replay["state"] == "SUCCEEDED", replay
            assert replay["tracking_id"] == attempt["tracking_id"]
            assert [(p.read_bytes(), p.stat().st_ino) for p in paths] == witnesses
            if not interrupt:
                print("PR211_MCP_DISCARD_CLIENT_RECONNECT=PASS", flush=True)
            print("PR211_MCP_DISCARD_APPLY_" + suffix.upper() + "=PASS", flush=True)
        else:
            result = cli(project, *args, "--approve-local")
            assert result["disposition"] == "DISCARDED", result
            replay = cli(project, *args, "--approve-local")
            assert replay["operation"]["operation_id"] == result["operation"]["operation_id"] and replay["operation"]["duplicate"], replay
    if interrupt:
        assert [(p.read_bytes(), p.stat().st_ino) for p in stage_paths] == original_witnesses
        if remote_apply:
            assert rows("SELECT tracking_id,actor_id,token_id,key_digest,intent_digest FROM operations WHERE id=?", (recovery_id,)) == recovery_identity
    assert (ROOT / ("discard-" + oid + "-verified.json")).is_file()
    assert (ROOT / ("discard-" + oid + "-delete-dispatch.json")).exists() != absent
    assert (ROOT / ("discard-" + oid + "-delete-native.json")).exists() != absent
    command("incus", "query", "/1.0/instances/" + name + "?project=" + project, ok=False)
    final = c.operation_get(oid)
    assert final["state"] == "FAILED" and final["error_class"] == "CREATE_DISCARDED_BY_LOCAL_REVIEW", final
    assert final["native_operation_id"] == original["native_operation_id"] and final["tracking_id"] == original["tracking_id"]
    assert rows("SELECT layer,resource_key FROM operation_resource_claims WHERE operation_id=? ORDER BY resource_key", (oid,)) == claims
    assert rows("SELECT decision FROM recovery_audit WHERE operation_id=?", (oid,)) == [("RECOVERY_DISCARDED",)]
    now = c.host_status()
    assert now["project_capacity"]["pending_creates"] == base["project_capacity"]["pending_creates"]
    assert now["project_capacity"]["owned"] == base["project_capacity"]["owned"]
    assert now["scoped_identity_capacity"]["discarded_creates"] == base["scoped_identity_capacity"].get("discarded_creates", 0)+1
    assert now["scoped_identity_capacity"]["remaining_new_identities"] == base["scoped_identity_capacity"]["remaining_new_identities"]-1
    print("PR211_DISCARD_" + suffix.upper() + "=PASS", oid, flush=True)


def automatic_exec(c, project, box):
    # Fail only the original's final commit, not the later independent
    # UNKNOWN settlement. The real worker must recover exactly one effect.
    with sqlite3.connect("/var/lib/boxweave/ledger.sqlite", timeout=30) as db:
        db.execute("CREATE TRIGGER pr211_auto_exec_fault BEFORE UPDATE OF state ON operations "
                   "WHEN OLD.action='box_exec' AND OLD.work_ref='pr211-auto-exec' "
                   "AND OLD.state='VERIFYING' AND NEW.state='SUCCEEDED' "
                   "BEGIN SELECT RAISE(ABORT,'PR211_AUTO_EXEC_FINALIZATION_FAULT'); END")
    try:
        attempt = c.call("box_exec", {"box_id": box,
                         "argv": ["/bin/sh", "-c", "printf 'once\\n' >> /var/tmp/pr211-auto-exec; printf pr211-auto-output"],
                         "idempotency_key": "pr211-auto-exec-original", "work_ref": "pr211-auto-exec"}).structured
        oid = attempt["operation_id"]
        final = wait_reviewed_attempt(c, oid, "SUCCEEDED")
        assert final["tracking_id"] == attempt["tracking_id"] and final["native_operation_id"]
        assert rows("SELECT count(*) FROM operation_events WHERE operation_id=? AND state='UNKNOWN'", (oid,)) == [(1,)]
        assert rows("SELECT reviewer,decision FROM recovery_audit WHERE operation_id=?", (oid,)) == [
            ("controller:auto-reconcile", "RECOVERY_SETTLED")]
        receipts = rows("SELECT id,state,native_operation_id FROM operations WHERE layer=? AND actor_id='controller:auto-reconcile' AND resource_key=?", (project, "recovery:"+oid))
        assert len(receipts) == 1 and receipts[0][0] != oid and receipts[0][1:] == ("SUCCEEDED", "")
        assert command("incus", "exec", "pr211-after-repair", "--project", project,
                       "--", "/bin/cat", "/var/tmp/pr211-auto-exec").stdout == "once\n"
        output = c.call("operation_output_get", {"operation_id": oid, "stream": "stdout", "format": "text"}).structured
        assert output["text"] == "pr211-auto-output" and output["exit_code"] == 0, output
        print("PR211_AUTOMATIC_EXEC_NO_REPLAY=PASS", oid, flush=True)
    finally:
        with sqlite3.connect("/var/lib/boxweave/ledger.sqlite", timeout=30) as db:
            db.execute("DROP TRIGGER pr211_auto_exec_fault")


def independent_operations(c, project):
    # Seed independently owned resources before inducing UNKNOWN Create.
    box = op(c, "box_create", {"name": "pr211-independent", "cpu": 1,
             "memory_mib": 256, "disk_gib": 2, "image": "local:boxweave-ubuntu-24.04",
             "internet": False, "start": True}, "pr211-independent-create")["box_uuid"]
    volume = op(c, "volume_apply", {"action": "create", "name": "pr211-independent-data",
                "size_gib": 1}, "pr211-independent-volume")["volume_id"]
    def check(oid, name, uuid):
        def original():
            return (
                rows("SELECT * FROM operations WHERE id=?", (oid,)),
                rows("SELECT * FROM operation_resource_claims WHERE operation_id=? ORDER BY resource_key", (oid,)),
                rows("SELECT * FROM operation_events WHERE operation_id=? ORDER BY seq", (oid,)),
                rows("SELECT * FROM recovery_audit WHERE operation_id=? ORDER BY seq", (oid,)),
                native(project, name),
            )
        saved = original()
        assert saved[0][0][0] == oid and saved[4]["config"]["volatile.uuid"] == uuid
        pin = native(project, "pr211-independent")["expanded_devices"]["eth0"]
        def unchanged():
            assert original() == saved, "independent operation changed UNKNOWN evidence"
            assert native(project, "pr211-independent")["expanded_devices"]["eth0"] == pin
        op(c, "box_wait_ready", {"box_id": box, "checks": ["running", "exec"],
           "timeout_seconds": 60}, "pr211-independent-ready")
        unchanged()
        op(c, "box_update", {"box_id": box, "description": "independent fixture"},
           "pr211-independent-description")
        assert native(project, "pr211-independent")["description"] == "independent fixture"
        unchanged()
        op(c, "volume_apply", {"action": "attach", "volume_id": volume, "box_id": box,
           "path": "/mnt/pr211-independent"}, "pr211-independent-attach")
        devices = native(project, "pr211-independent")["expanded_devices"]
        assert any(d.get("type") == "disk" and d.get("path") == "/mnt/pr211-independent"
                   for d in devices.values()), devices
        unchanged()
        op(c, "volume_apply", {"action": "detach", "volume_id": volume, "box_id": box},
           "pr211-independent-detach")
        assert not any(d.get("path") == "/mnt/pr211-independent"
                       for d in native(project, "pr211-independent")["expanded_devices"].values())
        unchanged()
        key = "pr211-independent-shared-create-denied"
        try:
            c.call("box_create", {"name": "pr211-must-not-create", "start": False,
                   "cpu": 1, "memory_mib": 256, "disk_gib": 2,
                   "image": "local:boxweave-ubuntu-24.04",
                   "internet": False, "idempotency_key": key, "work_ref": key})
        except MCPToolError as exc:
            assert exc.diagnostic == {
                "code": "UNKNOWN_BLOCKER", "category": "EFFECT_UNVERIFIED",
                "admission": "NOT_ADMITTED", "original_state": "UNKNOWN",
                "next_action": {"kind": "INSPECT_RECOVERY", "tool": "operation_recover",
                                "operation_id": oid, "mode": "inspect"}}, exc.diagnostic
        else:
            raise AssertionError("shared Create escaped unresolved original")
        assert not rows("SELECT id FROM operations WHERE work_ref=?", (key,))
        unchanged()
        print("PR211_INDEPENDENT_MCP_OPERATIONS=PASS", flush=True)
    scenario(c, project, "independent", False, independent=check)
    op(c, "volume_apply", {"action": "delete", "volume_id": volume}, "pr211-independent-volume-delete")
    op(c, "box_stop", {"box_id": box}, "pr211-independent-stop")
    op(c, "box_delete", {"box_id": box}, "pr211-independent-delete")


def upgrade_original_evidence(oid):
    return (
        rows("SELECT * FROM operations WHERE id=?", (oid,)),
        rows("SELECT * FROM operation_resource_claims WHERE operation_id=? ORDER BY resource_key", (oid,)),
        rows("SELECT * FROM operation_events WHERE operation_id=? ORDER BY seq", (oid,)),
        rows("SELECT * FROM recovery_audit WHERE operation_id=? ORDER BY seq", (oid,)),
    )


def prepare_upgrade_unknown_create(c, project):
    # Reproduce the actual RC18 incident on the disposable native fixture:
    # a Create reaches Incus but its Root lifecycle never starts.
    name = "pr212-retained-create"
    keys = ("restricted.snapshots", "restricted.backups")
    assert all(project_config(project)[key] == "allow" for key in keys)
    for key in keys:
        command("incus", "project", "unset", project, key)
    try:
        rec = c.call("box_create", {"name": name, "cpu": 1, "memory_mib": 256, "disk_gib": 2,
                                   "image": "local:boxweave-ubuntu-24.04", "start": False, "internet": False,
                                   "boot.autostart": False, "idempotency_key": "pr212-upgrade-unknown-create"}).structured
        oid = rec["operation_id"]
        original = c.poll_operation(oid, seconds=120)
        assert original["state"] == "UNKNOWN" and original["native_operation_id"]
        inst = native(project, name)
        assert inst["status"] == "Stopped" and inst["config"]["user.boxweave.create_operation"] == oid
        assert not (ROOT / ("op-" + oid)).exists()
    finally:
        for key in keys:
            command("incus", "project", "set", project, key, "allow")
    return oid, name


def activate_fault_fixture(c, project, candidate, sha, retain_create=False):
    assert os.environ.get("GITHUB_ACTIONS") == "true" and os.environ.get("RUNNER_ENVIRONMENT") == "github-hosted"
    assert len(sha) == 64 and all(ch in "0123456789abcdef" for ch in sha)
    source = c.host_status()
    assert source["ready"] and source["version"] == "1.0.0-dev.n2-a"
    raw = Path(candidate).read_bytes()
    assert hashlib.sha256(raw).hexdigest() == sha and sha != source["binary_sha256"]
    # No concurrent original remains: the ordinary upgrade gate rechecks
    # this itself. Use a root-owned private copy and the normal CLI.
    assert not rows("SELECT id FROM operations WHERE state IN ('ADMITTED','DISPATCHING','RUNNING','VERIFYING','UNKNOWN','OBSERVING')")
    with tempfile.TemporaryDirectory(prefix="bw-pr211-fault-build-") as work:
        target = Path(work) / "candidate"
        with target.open("xb") as f:
            f.write(raw)
        target.chmod(0o700)
        args = ["-source-binary", str(target), "-expect-sha256", sha]
        coordinator = BIN
        if retain_create:
            oid, name = prepare_upgrade_unknown_create(c, project)
            saved = upgrade_original_evidence(oid)
            assert len(saved[1]) == 5 and not saved[3]
            blocked = command(BIN, "upgrade-plan", *args, "-project", project, ok=False)
            assert any("UPGRADE_UNSETTLED_ORIGINALS" in v for v in json.loads(blocked.stdout)["blockers"])
            # Even the new coordinator must refuse a present native instance.
            coordinator = str(target)
            blocked = command(coordinator, "upgrade-plan", *args, "-project", project, ok=False)
            assert not json.loads(blocked.stdout)["ready"]
            assert not Path("/var/lib/boxweave-forward-upgrade-v1.json").exists()
            assert upgrade_original_evidence(oid) == saved
            # Test-only native removal of the exact disposable quarantine.
            # The real product never deletes as part of forward activation.
            command("incus", "delete", name, "--project", project)
            assert upgrade_original_evidence(oid) == saved
            reviewed = json.loads(command(coordinator, "upgrade-plan", *args, "-project", project).stdout)
            assert reviewed["retained_create_id"] == oid and reviewed["pending_originals"] == 1
            assert len(reviewed["retained_create_sha256"]) == 64
            # A wrong review cannot create a durable fence or change the ledger.
            command(coordinator, "upgrade-apply", *args, "-project", project,
                    "-upgrade-review-sha256", "0"*64, "-approve-local", ok=False)
            assert not Path("/var/lib/boxweave-forward-upgrade-v1.json").exists()
            assert upgrade_original_evidence(oid) == saved
            print("PR212_FORWARD_RETAINED_CREATE_REVIEW=PASS", flush=True)
        else:
            reviewed = cli(project, "upgrade-plan", *args)
        assert reviewed["ready"] and reviewed["target"]["build"]["version"] == "1.0.0-dev.n2-fault"
        assert reviewed["source"]["sha256"] == source["binary_sha256"]
        assert reviewed["target"]["build"]["commit"] == source["commit"]
        c.close()
        # The retained-original coordinator can spend the normal five-minute
        # CLI budget independently of the shorter generic recovery helper.
        process = subprocess.run([coordinator, "upgrade-apply", *args, "-project", project,
                                  "-upgrade-review-sha256", reviewed["review_sha256"], "-approve-local"],
                                 capture_output=True, text=True, timeout=320)
        assert process.returncode == 0, process.stderr
        result = json.loads(process.stdout)
        assert result["phase"] == "COMPLETE", result
        if retain_create:
            assert result["review"]["retained_create_id"] == oid
            assert upgrade_original_evidence(oid) == saved
        assert result["native_before"] == result["native_after"], result
    deadline = time.monotonic() + 30
    while True:
        try:
            c.connect()
            status = c.host_status()
            break
        except MCPTransportError:
            if time.monotonic() >= deadline:
                raise
            c.close()
            time.sleep(0.2)
    assert status["ready"] and status["binary_sha256"] == sha and status["version"] == "1.0.0-dev.n2-fault"
    print("PR211_FAULT_CANDIDATE_ACTIVE=PASS", flush=True)
    if retain_create:
        assert c.operation_get(oid)["state"] == "UNKNOWN"
        assert upgrade_original_evidence(oid) == saved
        print("PR212_FORWARD_RETAINED_CREATE_CONTINUITY=PASS", flush=True)
        plan = cli(project, "recover", "--discard-create", "--plan", "--operation", oid)
        assert plan["state"] == "REVIEW_READY" and plan["native_presence"] == "ABSENT", plan
        result = cli(project, "recover", "--discard-create", "--apply", "--operation", oid,
                     "--reviewer", "pr212-forward-ci", "--recovery-key", "pr212-after-upgrade-discard",
                     "--confirm-review-sha256", plan["review_sha256"], "--approve-local")
        assert result["disposition"] == "DISCARDED", result
        original = c.operation_get(oid)
        assert original["state"] == "FAILED" and original["error_class"] == "CREATE_DISCARDED_BY_LOCAL_REVIEW"
        print("PR212_FORWARD_RETAINED_CREATE_DISCARD=PASS", flush=True)


def main(project, suite="all", fault_candidate="", fault_sha=""):
    assert suite in ("all", "local", "mcp", "automatic"), suite
    assert os.environ.get("GITHUB_ACTIONS") == "true" and os.environ.get("RUNNER_ENVIRONMENT") == "github-hosted"
    with tempfile.TemporaryDirectory(prefix="bw-pr211-") as work:
        receipt = Path(work) / "actor.receipt"
        fd = os.open(receipt, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(fd, "w") as f:
            subprocess.run(["runuser", "-u", "boxweave", "--", BIN, "token-create",
                            "-project", project, "-ttl", "30m"], check=True, stdout=f)
        try:
            with LoopbackMCP(token=token(receipt), allow_mutations=True, timeout=60) as c:
                assert c.host_status()["ready"]
                assert cli(project, "recover", "--project-repair", "--plan")["state"] == "MATCH"
                if suite in ("all", "local"):
                    scenario(c, project, "present", False)
                    scenario(c, project, "absent", True)
                    scenario(c, project, "offline-present", False, offline=True)
                    scenario(c, project, "offline-absent", True, offline=True)
                    print("PR211_LOCAL_BASELINE=PASS", flush=True)
                if suite in ("all", "mcp"):
                    scenario(c, project, "mcp-present", False, remote_apply=True)
                    scenario(c, project, "mcp-absent", True, remote_apply=True)
                    print("PR211_MCP_BASELINE=PASS", flush=True)
                if suite in ("all", "automatic"):
                    box = op(c, "box_create", {"name": "pr211-after-repair", "cpu": 1, "memory_mib": 256,
                                               "disk_gib": 2, "image": "local:boxweave-ubuntu-24.04",
                                               "internet": False, "start": True}, "pr211-after-repair")["box_uuid"]
                    automatic_exec(c, project, box)
                    op(c, "box_stop", {"box_id": box}, "pr211-after-stop")
                    op(c, "box_delete", {"box_id": box}, "pr211-after-delete")
                    independent_operations(c, project)
                    print("PR211_SUITE_AUTOMATIC=PASS", flush=True)
                # Prove new native admission after any discard in this suite.
                box = op(c, "box_create", {"name": "pr211-final-create", "cpu": 1, "memory_mib": 256,
                                           "disk_gib": 2, "image": "local:boxweave-ubuntu-24.04",
                                           "internet": False, "start": False}, "pr211-final-create")["box_uuid"]
                op(c, "box_delete", {"box_id": box}, "pr211-final-delete")
                print("PR211_NEW_CREATE_AFTER_DISCARD=PASS", flush=True)
                # The normal installed paths must finish independently of
                # interruption coverage. Do not mark the complete local/MCP
                # suite as passed before the original fault assertions pass.
                if suite in ("all", "local", "mcp"):
                    assert fault_candidate and fault_sha
                    activate_fault_fixture(c, project, fault_candidate, fault_sha, retain_create=suite in ("all", "local"))
                if suite in ("all", "local"):
                    scenario(c, project, "local-interruption", False, interrupt=True)
                    print("PR211_SUITE_LOCAL=PASS", flush=True)
                if suite in ("all", "mcp"):
                    scenario(c, project, "mcp-interruption", False, remote_apply=True, interrupt=True)
                    scenario(c, project, "local-takeover", False, remote_apply=True, local_resolve=True, interrupt=True)
                    print("PR211_SUITE_MCP=PASS", flush=True)
        finally:
            subprocess.run(["runuser", "-u", "boxweave", "--", BIN, "token-revoke", "-project", project,
                            "-id", token_receipt_id(receipt)], check=True, stdout=subprocess.DEVNULL)


if __name__ == "__main__":
    main(*sys.argv[1:])
