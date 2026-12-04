"""Small local Git fixtures for source import; no network or credentials."""
import json
from pathlib import Path
import tempfile
import unittest

from isolated_product_seed import MARKER, git, import_tree, tree_entries


def write(root, files):
    for name, content in files.items():
        p = root / name
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(content)


def commit(root, message):
    git(root, "add", "-A")
    git(root, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid",
        "commit", "-m", message)
    return git(root, "rev-parse", "HEAD").decode().strip()


class SourceImportTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        git(self.root, "init", "-b", "upstream")
        write(self.root, {"VERSION": "1.0.0\n", "install.sh": "#!/bin/sh\n",
                          "go.mod": "module fixture\n",
                          "scripts/release_prepared_build.py": "pass\n",
                          ".github/workflows/production.yml": "production-only\n",
                          "scripts/shared.py": "upstream\n",
                          "scripts/release_isolated_recovery.py": "not fixture\n",
                          "literal[1].txt": "literal file\n"})
        (self.root / "install.sh").chmod(0o755)
        self.source = commit(self.root, "source")
        git(self.root, "switch", "--orphan", "v1")
        write(self.root, {"VERSION": "1.0.2\n", "isolated-repository.json": "{}\n",
                          "scripts/shared.py": "old\n",
                          "scripts/release_isolated_recovery.py": "fixture\n",
                          ".github/workflows/quality-gate.yml": "fixture\n",
                          "lab-only.txt": "keep\n"})
        self.base = commit(self.root, "fixture")

    def test_exact_overlay_and_preserve_fixture(self):
        m = import_tree(self.root, self.source)
        self.assertEqual(m["upstream_commit"], self.source)
        self.assertEqual(m["lab_base"], self.base)
        self.assertEqual(m["lab_version"], "1.0.2")
        self.assertEqual(m["imported_files"], 5)
        self.assertEqual(json.loads((self.root / MARKER).read_text()), m)
        staged = tree_entries(self.root, git(self.root, "write-tree").decode().strip())
        source = tree_entries(self.root, self.source)
        for path in ("install.sh", "go.mod", "scripts/shared.py",
                     "scripts/release_prepared_build.py", "literal[1].txt"):
            self.assertEqual(staged[path], source[path])
        base = tree_entries(self.root, self.base)
        for path in ("VERSION", "isolated-repository.json", "lab-only.txt",
                     "scripts/release_isolated_recovery.py", ".github/workflows/quality-gate.yml"):
            self.assertEqual(staged[path], base[path])
        self.assertNotIn(".github/workflows/production.yml", staged)
        self.assertEqual(staged["install.sh"][0], "100755")

    def test_dirty_fixture_rejected(self):
        (self.root / "lab-only.txt").write_text("dirty")
        with self.assertRaisesRegex(ValueError, "clean"):
            import_tree(self.root, self.source)
        self.assertFalse((self.root / MARKER).exists())

    def test_repeated_import_rejected_after_commit(self):
        import_tree(self.root, self.source)
        commit(self.root, "seed")
        with self.assertRaisesRegex(ValueError, "already seeded"):
            import_tree(self.root, self.source)

    def test_missing_product_source_rejected(self):
        with self.assertRaisesRegex(ValueError, "incomplete"):
            import_tree(self.root, self.base)

    def test_symlink_mode_rejected(self):
        git(self.root, "switch", "upstream")
        (self.root / "unsafe-link").symlink_to("/tmp")
        source = commit(self.root, "unsupported mode")
        git(self.root, "switch", "v1")
        with self.assertRaisesRegex(ValueError, "unsupported upstream file mode"):
            import_tree(self.root, source)
        self.assertFalse((self.root / MARKER).exists())


if __name__ == "__main__":
    unittest.main()
