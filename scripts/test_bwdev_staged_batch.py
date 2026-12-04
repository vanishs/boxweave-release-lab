"""Staged batch and compact append export regression."""
import contextlib
import hashlib
import io
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "dev"))
import staged_batch as batch


class StagedBatchTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.home = Path(tmp.name)
        self.root = self.home / "repo"
        self.root.mkdir()
        self.git("init", "-q")
        self.doc = sorted(batch.APPEND_DOCS)[0]
        self.write(self.doc, "base " * 200 + "\n")
        self.git("add", ".")
        self.git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
                 "commit", "-qm", "base")
        self.parent = self.git("rev-parse", "HEAD").decode().strip()
        self.write(self.doc, "base " * 200 + "\nnew\n")
        self.git("add", self.doc)

    def git(self, *args):
        return batch.git(self.root, *args)

    def write(self, name, text):
        p = self.root / name
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(text)

    def test_append_exact_and_smaller(self):
        parent, tree = batch.snapshot(self.root)
        full = batch.export(self.root, parent, tree, compact=False)
        small = batch.export(self.root, parent, tree)
        row = small["rows"][0]
        self.assertEqual(row["append"], "new\n")
        old = self.git("cat-file", "blob", row["base_blob"]).decode()
        self.assertEqual(old + row["append"], full["rows"][0]["content"])
        self.assertLess(len(batch.encoded(small)), len(batch.encoded(full)))

    def test_framed_export_exact_reconstruction_and_selective_reads(self):
        for i in range(8):
            self.write("file-%02d.txt" % i, "unicode: " + chr(0x6c34) * 80)
        self.git("add", ".")
        payload = batch.export(self.root, *batch.snapshot(self.root))
        raw = batch.framed_export(payload, 3, 2200)
        self.assertEqual(raw, batch.framed_export(payload, 3, 2200))
        header, body = raw.split(b"\n", 1)
        index = json.loads(header)
        self.assertEqual(index["body_bytes"], len(body))
        self.assertEqual(index["rows"], len(payload["rows"]))
        rebuilt, end = [], 0
        for number, frame in enumerate(index["frames"], 1):
            self.assertEqual(frame["number"], number)
            self.assertEqual(frame["offset"], end)
            self.assertLessEqual(frame["rows"], 3)
            self.assertLessEqual(frame["bytes"], 2200)
            part = body[end:end+frame["bytes"]]
            self.assertEqual(hashlib.sha256(part).hexdigest(), frame["sha256"])
            parsed = json.loads(part)
            for key in ("parent", "base", "tree"):
                self.assertEqual(parsed[key], payload[key])
            self.assertEqual(len(parsed["rows"]), frame["rows"])
            rebuilt.extend(parsed["rows"])
            end += frame["bytes"]
        self.assertEqual(end, len(body))
        result = dict(payload, rows=rebuilt)
        self.assertEqual(result, payload)
        self.assertEqual(hashlib.sha256(batch.encoded(result)).hexdigest(),
                         index["payload_sha256"])
        last = index["frames"][-1]
        offset = len(header)+1+last["offset"]
        self.assertEqual(raw[offset:offset+last["bytes"]], body[last["offset"]:])
        self.assertLess(last["bytes"], len(raw))

    def test_frame_bounds_and_duplicate_refusal(self):
        payload = batch.export(self.root, *batch.snapshot(self.root))
        for rows, size in ((0, 65536), (101, 65536), (1, 1023), (1, batch.MAX_EXPORT+1)):
            with self.assertRaises(batch.BatchError):
                batch.framed_export(payload, rows, size)
        with self.assertRaises(batch.BatchError):
            batch.framed_export(dict(payload, rows=payload["rows"]*2))
        self.write("large.txt", "x"*2000)
        self.git("add", "large.txt")
        with self.assertRaisesRegex(batch.BatchError, "Single row"):
            batch.framed_export(batch.export(self.root, *batch.snapshot(self.root)), 1, 1024)

    def test_impossible_frame_preserves_verification_and_ordinary_export(self):
        self.write("large.txt", "x" * 2000)
        self.git("add", "large.txt")
        parent, tree = batch.snapshot(self.root)
        directory = self.home / "impossible-frame"
        argv = ["staged_batch", "--parent", parent, "--tree", tree,
                "--evidence", str(directory), "--framed-export", "--frame-bytes", "1024"]
        output = io.StringIO()
        with patch.dict(batch.CHECKS, {"format": ("python", "-c", "print('checked')")}), \
             patch.object(Path, "cwd", return_value=self.root), \
             patch.object(sys, "argv", argv), contextlib.redirect_stdout(output):
            self.assertEqual(batch.main(), 3)
        result = json.loads(output.getvalue())
        self.assertEqual(result["status"], "LOCAL_STAGED_PASS")
        self.assertEqual(result["delivery"]["status"], "ORDINARY_EXPORT_FALLBACK")
        self.assertEqual(result["export"]["tree"], tree)
        self.assertEqual(json.loads((directory / "record.json").read_text())["status"],
                         "LOCAL_STAGED_PASS")
        self.assertIn("checked", (directory / "format.log").read_text())

    def test_unsupported_text_export_does_not_block_verification(self):
        (self.root / self.doc).unlink()
        self.git("add", "-u", self.doc)
        parent, tree = batch.snapshot(self.root)
        directory = self.home / "delete"
        with patch.dict(batch.CHECKS, {"format": ("python", "-c", "print('checked')")}):
            result, code = batch.run(self.root, parent, tree, directory, [], [], 10)
        self.assertEqual(code, 3)
        self.assertEqual(result["status"], "LOCAL_STAGED_PASS")
        self.assertEqual(result["delivery"]["status"], "UNAVAILABLE")
        self.assertNotIn("export", result)
        self.assertTrue(all(row["status"] == "PASS" for row in result["checks"]))
        self.assertEqual(json.loads((directory / "record.json").read_text())["tree"], tree)

    def test_nonappend_full_and_deletion_refusal(self):
        self.write(self.doc, "replacement")
        self.git("add", self.doc)
        p, t = batch.snapshot(self.root)
        self.assertEqual(batch.export(self.root, p, t)["rows"][0]["content"], "replacement")
        (self.root / self.doc).unlink()
        self.git("add", "-u", self.doc)
        with self.assertRaises(batch.BatchError):
            batch.export(self.root, *batch.snapshot(self.root))

    def test_dirty_and_wrong_tree_refused(self):
        p, t = batch.snapshot(self.root)
        self.write("untracked", "keep me")
        with self.assertRaises(batch.BatchError):
            batch.snapshot(self.root)
        (self.root / "untracked").unlink()
        with self.assertRaises(batch.BatchError):
            batch.run(self.root, p, "0" * 40, self.home / "wrong", [], [], 10)
        self.assertFalse((self.home / "wrong").exists())

    def test_go_scope_required(self):
        self.write("internal/state/x.go", "package state\n")
        self.git("add", "internal/state/x.go")
        payload = batch.export(self.root, *batch.snapshot(self.root))
        with self.assertRaises(batch.BatchError):
            batch.commands(self.root, payload, [], [])
        with self.assertRaises(batch.BatchError):
            batch.commands(self.root, payload, ["./internal/../state"], [])
        names = [x[0] for x in batch.commands(self.root, payload, ["./internal/state"], [])]
        self.assertEqual(names, ["diff-check", "go-test", "go-vet", "format"])


    def test_batch_pass_and_exclusive_evidence(self):
        p, t = batch.snapshot(self.root)
        directory = self.home / "proof"
        with patch.dict(batch.CHECKS, {"format": ("python", "-c", "print('fixture')")}):
            result, code = batch.run(self.root, p, t, directory, [], [], 10)
            self.assertEqual(code, 0)
            self.assertEqual(result["export"]["tree"], t)
            self.assertEqual(result["native_ci"], "NOT_ESTABLISHED")
            self.assertEqual(json.loads((directory / "record.json").read_text())["status"], "LOCAL_STAGED_PASS")
            with self.assertRaises(FileExistsError):
                batch.run(self.root, p, t, directory, [], [], 10)

    def test_failure_no_export(self):
        p, t = batch.snapshot(self.root)
        with patch.dict(batch.CHECKS, {"format": ("python", "-c", "raise SystemExit(7)")}):
            result, code = batch.run(self.root, p, t, self.home / "failure", [], [], 10)
        self.assertEqual(code, 1)
        self.assertEqual(result["checks"][-1]["exit_code"], 7)
        self.assertNotIn("export", result)

    def test_mid_check_source_change_refused(self):
        p, t = batch.snapshot(self.root)
        with patch.dict(batch.CHECKS, {"format": ("python", "-c", "open('unexpected','w').write('x')")}):
            result, code = batch.run(self.root, p, t, self.home / "drift", [], [], 10)
        self.assertEqual(code, 1)
        self.assertEqual(result["checks"][-1]["status"], "SOURCE_CHANGED")
        self.assertNotIn("export", result)
        self.assertEqual((self.root / "unexpected").read_text(), "x")

    def commit(self, message):
        self.git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
                 "commit", "-qm", message)
        return self.git("rev-parse", "HEAD").decode().strip()

    def committed_range(self):
        first = self.commit("first")
        self.write("docs/second.md", "second change\n")
        self.git("add", "docs/second.md")
        second = self.commit("second")
        head, tree = batch.snapshot(self.root)
        self.assertEqual(head, second)
        return first, second, tree

    def test_committed_batch_two_local_commits_exact_export(self):
        first, head, tree = self.committed_range()
        with patch.dict(batch.CHECKS, {"format": ("python", "-c", "print('fixture')")}):
            result, code = batch.run(self.root, self.parent, tree, self.home / "committed",
                                     [], [], 10, head)
        self.assertEqual(code, 0)
        self.assertEqual(result["status"], "LOCAL_COMMITTED_PASS")
        self.assertEqual(result["local_commits"], [first, head])
        self.assertEqual(result["binding"], "LOCAL_COMMIT_RANGE")
        self.assertEqual(result["export"]["parent"], self.parent)
        self.assertEqual(result["export"]["tree"], tree)
        self.assertEqual(result["checks"][0]["argv"], ["git", "diff", "--check", self.parent, head])
        self.assertEqual({r["path"] for r in result["export"]["rows"]}, {self.doc, "docs/second.md"})
        self.assertEqual(result["native_ci"], "NOT_ESTABLISHED")
        framed = batch.framed_export(result["export"], 1, 65536)
        header, body = framed.split(b"\n", 1)
        index = json.loads(header)
        self.assertEqual(index["tree"], tree)
        rows = []
        for frame in index["frames"]:
            raw = body[frame["offset"]:frame["offset"]+frame["bytes"]]
            self.assertEqual(hashlib.sha256(raw).hexdigest(), frame["sha256"])
            rows.extend(json.loads(raw)["rows"])
        self.assertEqual(rows, result["export"]["rows"])

    def test_committed_batch_refuses_dirty_stale_and_divergent(self):
        first, head, tree = self.committed_range()
        for parent, candidate, expected_tree in ((self.parent, first, tree),
                                                  (self.parent, head, "0"*40),
                                                  (head, head, tree)):
            with self.assertRaises(batch.BatchError):
                batch.committed_snapshot(self.root, parent, candidate, expected_tree)
        self.write("staged.txt", "do not lose")
        self.git("add", "staged.txt")
        with self.assertRaises(batch.BatchError):
            batch.committed_snapshot(self.root, self.parent, head, tree)

    def test_committed_batch_refuses_divergent_parent(self):
        first, head, tree = self.committed_range()
        self.git("checkout", "-q", "--detach", self.parent)
        self.write("divergence", "other history")
        self.git("add", "divergence")
        divergent = self.commit("divergent")
        self.git("checkout", "-q", "--detach", head)
        with self.assertRaises(batch.BatchError):
            batch.committed_snapshot(self.root, divergent, head, tree)

    def test_committed_batch_source_drift_and_failure_no_export(self):
        _, head, tree = self.committed_range()
        with patch.dict(batch.CHECKS, {"format": ("python", "-c", "raise SystemExit(7)")}):
            result, code = batch.run(self.root, self.parent, tree, self.home / "failed",
                                     [], [], 10, head)
        self.assertEqual(code, 1)
        self.assertNotIn("export", result)
        with patch.dict(batch.CHECKS, {"format": ("python", "-c", "open('drift','w').write('keep')")}):
            result, code = batch.run(self.root, self.parent, tree, self.home / "drift",
                                     [], [], 10, head)
        self.assertEqual(code, 1)
        self.assertEqual(result["checks"][-1]["status"], "SOURCE_CHANGED")
        self.assertNotIn("export", result)
        self.assertEqual((self.root / "drift").read_text(), "keep")

    def test_manifest_exact_metadata_only(self):
        for i in range(3):
            self.write("probe-%02d.txt" % i, "x" * 4096)
        executable = self.root / "probe-01.txt"
        executable.chmod(0o755)
        self.git("add", ".")
        parent, tree = batch.snapshot(self.root)
        result = batch.manifest(self.root, parent, tree)
        self.assertEqual(result["status"], "MANIFEST_ONLY")
        self.assertEqual(result["verification"], "NOT_PERFORMED")
        self.assertEqual(result["native_ci"], "NOT_ESTABLISHED")
        self.assertEqual(len(result["rows"]), 4)
        for row in result["rows"]:
            self.assertEqual(set(row), {"path", "mode", "type", "sha"})
            entry = self.git("ls-tree", "-z", tree, "--", row["path"])
            self.assertEqual(entry.split(b"\t")[0].decode(),
                             row["mode"] + " blob " + row["sha"])
        self.assertEqual(next(r["mode"] for r in result["rows"]
                              if r["path"] == "probe-01.txt"), "100755")

    def test_manifest_ignores_worktree_and_index_drift(self):
        parent, tree = batch.snapshot(self.root)
        expected = batch.manifest(self.root, parent, tree)
        self.write("untracked", "preserve")
        self.write(self.doc, "unrelated unstaged change")
        self.write("other-staged", "preserve staged work")
        self.git("add", "other-staged")
        before = self.git("status", "--porcelain=v1", "-z")
        index = (self.root / ".git/index").read_bytes()
        with patch.object(batch, "snapshot", side_effect=AssertionError("worktree check")):
            self.assertEqual(batch.manifest(self.root, parent, tree), expected)
        self.assertEqual((self.root / ".git/index").read_bytes(), index)
        self.assertEqual(self.git("status", "--porcelain=v1", "-z"), before)
        self.assertEqual((self.root / "untracked").read_text(), "preserve")

    def test_manifest_deleted_renamed_and_special_entries(self):
        self.git("mv", self.doc, "renamed.md")
        (self.root / "link").symlink_to("renamed.md")
        self.git("add", "link")
        self.git("update-index", "--add", "--cacheinfo",
                 "160000," + self.parent + ",submodule")
        tree = self.git("write-tree").decode().strip()
        rows = {r["path"]: r for r in batch.manifest(self.root, self.parent, tree)["rows"]}
        self.assertEqual(rows[self.doc], dict(path=self.doc, mode="100644", type="blob", sha=None))
        for path, mode, kind in (("renamed.md", "100644", "blob"),
                                 ("link", "120000", "blob"),
                                 ("submodule", "160000", "commit")):
            entry = self.git("ls-tree", "-z", tree, "--", path).split(b"\t")[0].decode()
            self.assertEqual(entry, mode + " " + kind + " " + rows[path]["sha"])
            self.assertEqual(rows[path]["mode"], mode)
            self.assertEqual(rows[path]["type"], kind)
        self.assertEqual(set(rows), {self.doc, "renamed.md", "link", "submodule"})

    def test_manifest_merged_and_divergent_history(self):
        first = self.commit("first")
        self.git("checkout", "-q", "--detach", self.parent)
        self.write("divergent.txt", "other history")
        self.git("add", "divergent.txt")
        divergent = self.commit("divergent")
        self.git("checkout", "-q", "--detach", first)
        tree = self.git("rev-parse", first + "^{tree}").decode().strip()
        self.assertEqual(batch.manifest(self.root, divergent, tree, first)["local_head"], first)
        self.git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
                 "merge", "--no-ff", "-qm", "merge", divergent)
        merged, merged_tree = batch.snapshot(self.root)
        self.git("checkout", "-q", "--detach", first)
        result = batch.manifest(self.root, self.parent, merged_tree, merged)
        self.assertEqual(result["local_head"], merged)
        self.assertEqual({r["path"] for r in result["rows"]}, {self.doc, "divergent.txt"})
        with self.assertRaises(batch.BatchError):
            batch.manifest(self.root, self.parent, merged_tree, first)
        with self.assertRaises(batch.BatchError):
            batch.manifest(self.root, self.parent, first)
        self.assertEqual(batch.manifest(self.root, first, tree, first)["rows"], [])

    def test_manifest_cli_does_not_run_checks_or_export(self):
        parent, tree = batch.snapshot(self.root)
        argv = ["staged_batch", "--parent", parent, "--tree", tree, "--manifest-only"]
        output = io.StringIO()
        with patch.object(Path, "cwd", return_value=self.root), \
             patch.object(sys, "argv", argv), \
             patch.object(batch, "run", side_effect=AssertionError("check called")), \
             patch.object(batch, "export", side_effect=AssertionError("export called")), \
             contextlib.redirect_stdout(output):
            self.assertEqual(batch.main(), 0)
        self.assertEqual(json.loads(output.getvalue())["status"], "MANIFEST_ONLY")
