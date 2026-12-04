"""Import an exact public product tree into the designated disposable lab.

Never run product code or handle credentials here. The fixture VERSION,
workflow files, and lab-specific source remain separate. This records a
source import, not a prepared build, native acceptance or publication.
"""
import hashlib
import json
import os
from pathlib import Path
import subprocess

UPSTREAM = "https://github.com/vanishs/boxweave.git"
SOURCE = "611bc787dc12c184593ff0b3392a5ee5b0e269ff"
LAB = "vanishs/boxweave-release-lab"
LAB_ID = "1482746081"
MARKER = "ISOLATED_PRODUCT_SOURCE.json"
BRANCH = "test/pr220-import-product-611bc78"
RESERVED = {"VERSION", "isolated-repository.json", MARKER,
            "scripts/release_isolated_recovery.py",
            "scripts/test_release_intent_isolated_recovery.py",
            "scripts/isolated_product_seed.py",
            "scripts/test_release_intent_isolated_product_seed.py"}


def require(condition, message):
    if not condition:
        raise ValueError(message)


def git(root, *args, input=None):
    return subprocess.run(["git", "-C", str(root), *args], input=input,
                          stdout=subprocess.PIPE, check=True).stdout


def tree_entries(root, revision):
    result = {}
    for record in git(root, "ls-tree", "-r", "-z", revision).split(b"\0"):
        if not record:
            continue
        meta, path = record.split(b"\t", 1)
        mode, kind, sha = meta.decode("ascii").split()
        path = path.decode("utf-8")
        require(path not in result and all(p not in ("", ".", "..", ".git")
                for p in path.split("/")), "unsupported tree path")
        result[path] = (mode, kind, sha)
    return result


def excluded(path):
    return path in RESERVED or path == ".github" or path.startswith(".github/")


def import_tree(root, source):
    require(not git(root, "status", "--porcelain", "--untracked-files=all"),
            "fixture checkout must be clean")
    base = git(root, "rev-parse", "HEAD").decode().strip()
    require(not (root / MARKER).exists(), "product fixture already seeded")
    original = tree_entries(root, base)
    upstream = tree_entries(root, source)
    include = {path: entry for path, entry in upstream.items() if not excluded(path)}
    require("install.sh" in include and "go.mod" in include
            and "scripts/release_prepared_build.py" in include,
            "product source is incomplete")
    require(all(mode in ("100644", "100755") and kind == "blob"
                for mode, kind, _ in include.values()),
            "unsupported upstream file mode; review before importing")
    require(not any(path in original and original[path][0] not in ("100644", "100755")
                    for path in include), "fixture file mode conflict")
    pathspec = b"".join(b":(literal)" + p.encode() + b"\0" for p in sorted(include))
    git(root, "checkout", source, "--pathspec-from-file=-", "--pathspec-file-nul", input=pathspec)
    staged = tree_entries(root, git(root, "write-tree").decode().strip())
    expected = {**original, **include}
    require(staged == expected, "imported tree differs from exact expected overlay")
    entries = [[path, *include[path]] for path in sorted(include)]
    encoded = json.dumps(entries, ensure_ascii=False, separators=(",", ":")).encode()
    marker = {"format": 1, "scope": "ISOLATED_PRODUCT_SOURCE_IMPORT_ONLY",
              "upstream": UPSTREAM, "upstream_commit": source,
              "upstream_tree": git(root, "rev-parse", source + "^{tree}").decode().strip(),
              "lab_base": base, "lab_version": (root / "VERSION").read_text().strip(),
              "imported_files": len(include), "imported_entries_sha256": hashlib.sha256(encoded).hexdigest(),
              "excluded_upstream_paths": sorted(set(upstream) - set(include)),
              "retained_lab_only_paths": sorted(set(original) - set(include)),
              "publication": "NOT_AUTHORIZED"}
    (root / MARKER).write_text(json.dumps(marker, indent=2, sort_keys=True) + "\n")
    git(root, "add", "--", MARKER)
    final = tree_entries(root, git(root, "write-tree").decode().strip())
    require(set(final) == set(expected) | {MARKER}
            and all(final[p] == entry for p, entry in expected.items()),
            "unexpected change after source marker")
    return marker


def main():
    env = os.environ
    root = Path.cwd()
    require(env.get("GITHUB_REPOSITORY") == LAB
            and env.get("GITHUB_REPOSITORY_ID") == LAB_ID
            and env.get("GITHUB_EVENT_NAME") == "workflow_dispatch"
            and env.get("GITHUB_REF") == "refs/heads/v1"
            and env.get("GITHUB_REF_PROTECTED") == "true"
            and env.get("GITHUB_WORKFLOW_REF") == LAB + "/.github/workflows/isolated-product-seed.yml@refs/heads/v1"
            and env.get("GITHUB_JOB") == "seed"
            and git(root, "rev-parse", "HEAD").decode().strip() == env.get("GITHUB_SHA"),
            "designated protected lab context required")
    config = json.loads((root / "isolated-repository.json").read_text())
    require(config["repository"] == LAB and str(config["repository_id"]) == LAB_ID
            and (root / "VERSION").read_text().strip() == "1.0.2", "wrong fixture baseline")
    require(git(root, "remote", "get-url", "origin").decode().strip().rstrip("/") in
            ("https://github.com/" + LAB, "https://github.com/" + LAB + ".git"),
            "wrong origin")
    git(root, "fetch", "--no-tags", "--depth=1", UPSTREAM, SOURCE)
    require(git(root, "rev-parse", "FETCH_HEAD").decode().strip() == SOURCE,
            "wrong fetched source")
    marker = import_tree(root, SOURCE)
    git(root, "switch", "-c", BRANCH)
    git(root, "-c", "user.name=BoxWeave isolated fixture",
        "-c", "user.email=boxweave-fixture@users.noreply.github.com",
        "commit", "-m", "test: seed exact public product source for isolated release acceptance")
    require(git(root, "rev-parse", "HEAD^").decode().strip() == env["GITHUB_SHA"]
            and not git(root, "status", "--porcelain", "--untracked-files=all"),
            "seed commit parent or worktree differs")
    print(json.dumps(marker, sort_keys=True))
    print("ISOLATED_SEED_COMMIT=" + git(root, "rev-parse", "HEAD").decode().strip())


if __name__ == "__main__":
    main()
