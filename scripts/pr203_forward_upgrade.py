#!/usr/bin/env python3
"""Exact-source forward activation on the existing disposable hosted N2 VM.

Called only after the normal retirement/reinstall lane has verified its
originals and recreated its two owned, running network workloads.
"""
import base64
import fcntl
import hashlib
import json
import os
import pty
from contextlib import contextmanager
from pathlib import Path
import pwd
import socket
import subprocess
import tempfile
import threading
import time

from mcp_testkit import LoopbackMCP, token_receipt_id
from n2_installed_lifecycle import op, pid, token
from pr188_scoped_roundtrip import BIN, FORWARD, HTTP, guest, http_status
from pr178_n2_scoped_lifecycle import binding

FENCE = Path("/var/lib/boxweave-forward-upgrade-v1.json")
GATE = Path("/run/lock/boxweave-forward-v1.lock")
STAGED = Path("/var/lib/boxweave-forward-candidate-v1")


def run(*args):
    return subprocess.check_output(args, text=True, timeout=320).strip()


def cli(command, project, *args, success=True):
    p = subprocess.run([BIN, command, "-project", project, *args], text=True,
                       capture_output=True, timeout=320)
    if success:
        assert p.returncode == 0, (command, p.stderr, p.stdout)
        return json.loads(p.stdout)
    assert p.returncode != 0, (command, p.stdout)
    return p.stderr


@contextmanager
def held_native_shell(project, name):
    """A real, bounded interactive Exec outside BoxWeave's operation ledger."""
    def active():
        rows = json.loads(run("incus", "operation", "list", "--project", project, "--format", "json"))
        return {v["id"] for v in rows if v["class"] == "websocket" and v["status_code"] == 103}

    before = active()
    master, slave = pty.openpty()
    try:
        p = subprocess.Popen(["incus", "exec", "--project", project, name, "--mode=interactive",
                              "--", "/bin/sh", "-c", "read -r line"],
                             stdin=slave, stdout=slave, stderr=slave)
    finally:
        os.close(slave)
    try:
        deadline = time.monotonic() + 10
        while time.monotonic() < deadline:
            assert p.poll() is None, "interactive fixture exited before native admission"
            new = active() - before
            if len(new) == 1:
                operation = next(iter(new))
                break
            time.sleep(0.1)
        else:
            raise AssertionError("interactive fixture was not observed")
        yield lambda: p.poll() is None and operation in active()
        assert p.poll() is None and operation in active(), "upgrade canceled the interactive fixture"
    finally:
        # Close only our own session naturally; never cancel arbitrary native operations.
        try:
            if p.poll() is None:
                os.write(master, b"exit\n")
                p.wait(timeout=10)
        finally:
            os.close(master)
            if p.poll() is None:
                p.terminate()
                p.wait(timeout=10)
    deadline = time.monotonic() + 10
    while time.monotonic() < deadline:
        if operation not in active():
            break
        time.sleep(0.1)
    else:
        raise AssertionError("interactive fixture did not finish")


def exact_native(project, ids):
    rows = json.loads(run("incus", "list", "--project", project, "--format", "json"))
    assert {x["config"]["volatile.uuid"] for x in rows} == ids
    out = {}
    for row in rows:
        state = json.loads(run("incus", "query", "/1.0/instances/" + row["name"] + "/state?project=" + project))
        out[row["config"]["volatile.uuid"]] = (row["status"], state.get("pid"),
                                                row["config"], row["devices"], row["expanded_devices"])
    return out


def check_udp():
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as s:
        s.settimeout(3)
        s.sendto(b"p2-forward-udp", ("127.0.0.1", 18083))
        return s.recvfrom(128)[0] == b"p2-forward-udp"


def main(project, source, first, candidate, target_sha):
    assert os.geteuid() == 0 and os.environ.get("GITHUB_ACTIONS") == "true"
    assert os.environ.get("RUNNER_ENVIRONMENT") == "github-hosted"
    assert run("git", "rev-parse", "HEAD") == os.environ["N2_EXACT_HEAD"]
    assert project == "user-" + str(pwd.getpwnam("boxweave").pw_uid)
    assert hashlib.sha256(Path(BIN).read_bytes()).hexdigest() == first
    assert hashlib.sha256(Path(source).read_bytes()).hexdigest() == first
    assert hashlib.sha256(Path(candidate).read_bytes()).hexdigest() == target_sha
    assert first != target_sha and not FENCE.exists() and not STAGED.exists()
    with tempfile.TemporaryDirectory(prefix="bw-n2-forward-") as tmp:
        root = Path(tmp)
        root.chmod(0o755)
        old = root / "source"
        new = root / "candidate"
        for src, dst in ((source, old), (candidate, new)):
            subprocess.run(["install", "-m", "0555", src, str(dst)], check=True)
        receipt = root / "actor.receipt"
        fd = os.open(receipt, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(fd, "w") as out:
            subprocess.run(["runuser", "-u", "boxweave", "--", BIN, "token-create",
                            "-project", project, "-ttl", "30m"], stdout=out, check=True)
        credential = token(receipt)
        with LoopbackMCP(token=credential, allow_mutations=True, timeout=60) as c:
            rows = {b["name"]: b["box_id"] for b in c.call("box_list").structured["boxes"]}
            assert set(rows) == {"scoped-retirement-live", "scoped-retirement-peer"}
            a, b = rows["scoped-retirement-live"], rows["scoped-retirement-peer"]
            stopped = op(c, "box_create", {"name": "p2-stopped", "cpu": 1, "memory_mib": 256,
                         "disk_gib": 2, "image": "local:boxweave-ubuntu-24.04",
                         "start": False, "internet": False}, "p2-stopped")["box_uuid"]
            udp = "import socket;s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM);s.bind(('0.0.0.0',18081))\nwhile True:\n d,a=s.recvfrom(128);s.sendto(d,a)"
            launch = "import subprocess,sys;subprocess.Popen([sys.executable,'-c',"+repr(udp)+"],stdin=subprocess.DEVNULL,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,start_new_session=True)"
            guest(c, a, launch, "p2-udp-server")
            op(c, "port_forward_create", {"box_id": a, "protocol": "udp", "host_bind": "127.0.0.1",
               "host_port": 18083, "guest_port": 18081}, "p2-udp-forward")
            deadline = time.monotonic()+15
            while True:
                try:
                    assert check_udp()
                    break
                except (OSError, AssertionError):
                    if time.monotonic() >= deadline:
                        raise
                    time.sleep(0.3)
            args = {"box_id": a, "argv": ["printf", "p2-original-output"]}
            original = op(c, "box_exec", args, "p2-original")["operation_id"]
            out = c.operation_output(original)
            assert out["exit_code"] == 0
            payload = b"p2-retained-transfer"
            digest = hashlib.sha256(payload).hexdigest()
            transfer = op(c, "box_file_transfer", {"mode": "begin",
                          "destination": {"box_id": a, "path": "/root/p2-forward-upload.txt"},
                          "size": len(payload), "sha256": digest}, "p2-transfer-begin")["operation_id"]
            op(c, "box_file_transfer", {"mode": "chunk", "transfer_id": transfer, "offset": 0,
               "content_base64": base64.b64encode(payload).decode(), "sha256": digest}, "p2-transfer-chunk")
        ids = {a, b, stopped}
        native = exact_native(project, ids)
        assert native[a][0] == native[b][0] == "Running" and native[stopped][0] == "Stopped"
        incus_pid = pid("incus.service")
        controller_pid = pid("boxweave.service")
        helper_pid = pid("boxweave-scoped-lifecycle.service")
        guard = run("systemctl", "show", "boxweave-scoped-guard.service", "-p", "ActiveEnterTimestampMonotonic")
        reviewed = cli("upgrade-plan", project, "-source-binary", str(new), "-expect-sha256", target_sha)
        assert reviewed["ready"] and reviewed["transition"] == "FORWARD", reviewed
        assert reviewed["owned_boxes"] == 3 and reviewed["pending_originals"] == 0
        review = reviewed["review_sha256"]
        noop = cli("upgrade-plan", project, "-source-binary", str(old), "-expect-sha256", first)
        assert noop["transition"] == "EXACT_NOOP" and noop["ready"]
        assert "UPGRADE_CANDIDATE_DIGEST" in cli("upgrade-plan", project, "-source-binary", str(new),
                                                 "-expect-sha256", first, success=False)
        stale = "0"*64
        assert "UPGRADE_REVIEW_CHANGED_OR_BLOCKED" in cli("upgrade-apply", project,
            "-source-binary", str(new), "-expect-sha256", target_sha, "-upgrade-review-sha256", stale,
            "-approve-local", success=False)
        assert not FENCE.exists() and not STAGED.exists()
        plan_args = ["-source-binary", str(new), "-expect-sha256", target_sha]
        apply_args = [*plan_args, "-upgrade-review-sha256", review, "-approve-local"]
        resume = ["-upgrade-review-sha256", review, "-approve-local"]
        with held_native_shell(project, "scoped-retirement-live") as shell_alive:
            blocked = subprocess.run([BIN, "upgrade-plan", "-project", project, *plan_args],
                                     capture_output=True, text=True, timeout=320)
            assert blocked.returncode != 0, blocked.stdout
            observation = json.loads(blocked.stdout)
            assert not observation["ready"] and observation["pending_originals"] == 0, observation
            assert observation["review_sha256"] == review
            assert any("UPGRADE_NATIVE_OPERATIONS_ACTIVE: count=1" in x for x in observation["blockers"]), observation
            refusal = cli("upgrade-apply", project, *apply_args, success=False)
            assert "UPGRADE_NATIVE_OPERATIONS_ACTIVE: count=1" in refusal, refusal
            assert not FENCE.exists() and not STAGED.exists() and shell_alive()
            assert pid("boxweave.service") == controller_pid and pid("incus.service") == incus_pid
        print("P210_FORWARD_NATIVE_PREFLIGHT=PASS", flush=True)

        # Hold the separate request byte lock so that a new native session
        # starts after the apply review and receipt, but before its first
        # fenced witness. POSIX locks conflict with the coordinator's OFD lock.
        with GATE.open("rb") as lock:
            fcntl.lockf(lock, fcntl.LOCK_SH, 1, 0, os.SEEK_SET)
            p = subprocess.Popen([BIN, "upgrade-apply", "-project", project, *apply_args],
                                 stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
            try:
                deadline = time.monotonic() + 20
                while not (FENCE.exists() and STAGED.exists()) and time.monotonic() < deadline:
                    assert p.poll() is None, "apply exited before the original was created"
                    time.sleep(0.05)
                assert FENCE.exists() and STAGED.exists(), "apply receipt and exact candidate were not observed"
                assert hashlib.sha256(STAGED.read_bytes()).hexdigest() == target_sha
                original_receipt = cli("upgrade-status", project)
                assert original_receipt["phase"] == "DRAINING" and "native_before" not in original_receipt
                with held_native_shell(project, "scoped-retirement-live") as shell_alive:
                    fcntl.lockf(lock, fcntl.LOCK_UN, 1, 0, os.SEEK_SET)
                    _, stderr = p.communicate(timeout=90)
                    assert p.returncode != 0 and "UPGRADE_NATIVE_OPERATIONS_ACTIVE: count=1" in stderr, stderr
                    assert cli("upgrade-status", project) == original_receipt and shell_alive()
                    assert hashlib.sha256(Path(BIN).read_bytes()).hexdigest() == first
                    assert pid("boxweave.service") == controller_pid and pid("incus.service") == incus_pid
            finally:
                if p.poll() is None:
                    p.terminate()
                    p.communicate(timeout=15)
        assert cli("upgrade-status", project) == original_receipt
        print("P210_FORWARD_NATIVE_LATE_BLOCKER=PASS", flush=True)
        stop = threading.Event()
        checks = []

        def traffic():
            while not stop.is_set():
                try:
                    checks.append(http_status(FORWARD) == 200 and check_udp())
                except (OSError, AssertionError):
                    checks.append(False)
                stop.wait(0.3)

        thread = threading.Thread(target=traffic, daemon=True)
        thread.start()
        try:
            # Hold a real lifetime writer lock to create a deterministic
            # preactivation interruption. Never fake a receipt or native effect.
            with GATE.open("rb") as lock:
                fcntl.flock(lock, fcntl.LOCK_SH)
                p = subprocess.Popen([BIN, "upgrade-resume", "-project", project, *resume], stdout=subprocess.PIPE,
                                     stderr=subprocess.PIPE, text=True)
                try:
                    deadline = time.monotonic() + 100
                    while time.monotonic() < deadline:
                        if p.poll() is not None:
                            raise AssertionError(("forward apply exited before interruption", p.communicate()))
                        if FENCE.exists():
                            original_receipt = cli("upgrade-status", project)
                            inactive = run("systemctl", "show", "boxweave.service", "-p", "MainPID", "--value") == "0"
                            helper_inactive = run("systemctl", "show", "boxweave-scoped-lifecycle.service", "-p", "MainPID", "--value") == "0"
                            if original_receipt["phase"] == "DRAINING" and original_receipt.get("native_before") and inactive and helper_inactive:
                                break
                        time.sleep(0.2)
                    else:
                        raise AssertionError("forward preactivation cut not observed")
                    p.terminate()
                    p.communicate(timeout=15)
                    assert p.returncode != 0
                finally:
                    if p.poll() is None:
                        p.terminate()
                        p.wait(timeout=15)
                assert cli("upgrade-status", project) == original_receipt
                assert hashlib.sha256(Path(BIN).read_bytes()).hexdigest() == first
                assert exact_native(project, ids) == native
                print("P2_FORWARD_PREACTIVATION_INTERRUPTION=PASS", flush=True)
            # Cut the same original again, this time after the exact target
            # binary and manifest have been activated, before final admission.
            p = subprocess.Popen([BIN, "upgrade-resume", "-project", project, *resume],
                                 stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
            try:
                deadline = time.monotonic() + 100
                while time.monotonic() < deadline:
                    if p.poll() is not None:
                        raise AssertionError(("forward resume exited before STARTING cut", p.communicate()))
                    try:
                        checkpoint = json.loads(FENCE.read_text())
                    except FileNotFoundError:
                        time.sleep(0.005)
                        continue
                    if checkpoint["phase"] == "STARTING":
                        p.kill()
                        p.communicate(timeout=15)
                        break
                    time.sleep(0.005)
                else:
                    raise AssertionError("forward postactivation cut not observed")
                assert p.returncode != 0
            finally:
                if p.poll() is None:
                    p.terminate()
                    p.communicate(timeout=15)
            observed = cli("upgrade-status", project)
            assert observed == checkpoint and observed["phase"] == "STARTING"
            assert observed["review"]["review_sha256"] == review
            assert hashlib.sha256(Path(BIN).read_bytes()).hexdigest() == target_sha
            assert hashlib.sha256(STAGED.read_bytes()).hexdigest() == target_sha
            manifest = json.loads(Path("/var/lib/boxweave/install-manifest.json").read_text())
            assert manifest["binary_sha256"] == target_sha
            assert manifest["version"] == reviewed["target"]["build"]["version"]
            assert "UPGRADE_ACTIVATION_STARTED" in cli("upgrade-cancel-before-activation", project,
                                                       *resume, success=False)
            assert cli("upgrade-status", project) == observed
            assert exact_native(project, ids) == native and pid("incus.service") == incus_pid
            print("P2_FORWARD_POSTACTIVATION_INTERRUPTION=PASS", flush=True)
            result = cli("upgrade-resume", project, *resume)
            assert result["phase"] == "COMPLETE" and result["review"]["review_sha256"] == review
            assert not FENCE.exists() and not STAGED.exists()
            assert hashlib.sha256(Path(BIN).read_bytes()).hexdigest() == target_sha
            assert pid("boxweave.service") != controller_pid and pid("boxweave-scoped-lifecycle.service") != helper_pid
            assert pid("incus.service") == incus_pid and exact_native(project, ids) == native
            assert run("systemctl", "show", "boxweave-scoped-guard.service", "-p", "ActiveEnterTimestampMonotonic") == guard
            print("P2_FORWARD_FORWARD_RESUME=PASS", flush=True)
            assert "UPGRADE_DOWNGRADE_UNSUPPORTED" in cli("upgrade-plan", project, "-source-binary", str(old),
                                                            "-expect-sha256", first, success=False)
            assert not FENCE.exists()
            print("P2_FORWARD_VERSION_NEGATIVE=PASS", flush=True)
        finally:
            stop.set()
            thread.join(timeout=20)
        assert checks and all(checks), checks
        assert http_status(FORWARD) == 200 and check_udp()
        print("P2_FORWARD_TRAFFIC_CONTINUITY=PASS", len(checks), flush=True)
        # The gate expects an exact standalone marker as well as the count.
        print("P2_FORWARD_TRAFFIC_CONTINUITY=PASS", flush=True)
        with LoopbackMCP(token=credential, allow_mutations=True, timeout=60) as c:
            status = c.host_status()
            assert status["ready"] and status["version"] == reviewed["target"]["build"]["version"]
            replay = op(c, "box_exec", args, "p2-original")
            assert replay["operation_id"] == original
            again = c.operation_output(original)
            assert again["exit_code"] == out["exit_code"] == 0
            assert again["content_base64"] == out["content_base64"]
            op(c, "box_file_transfer", {"mode": "commit", "transfer_id": transfer}, "p2-transfer-commit")
            guest(c, a, "from pathlib import Path;assert Path('/root/p2-forward-upload.txt').read_bytes()==b'p2-retained-transfer'", "p2-transfer-verify")
            guest(c, a, HTTP, "p2-peer-after", binding(b)["ipv4"])
            guest(c, b, HTTP, "p2-reverse-after", binding(a)["ipv4"], expected=7)
        subprocess.run(["runuser", "-u", "boxweave", "--", BIN, "token-revoke",
                        "-project", project, "-id", token_receipt_id(receipt)],
                       check=True, stdout=subprocess.DEVNULL)
        print("P2_FORWARD_STATE_CONTINUITY=PASS", flush=True)


if __name__ == "__main__":
    import sys
    main(*sys.argv[1:])
