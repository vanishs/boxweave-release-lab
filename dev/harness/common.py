"""Bounded Git observation and output."""
import json
import os
import subprocess
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


class HarnessError(Exception):
    """Actionable validation error."""


def local_error_result(exc):
    """Describe a caught local helper failure, not a remote admission verdict."""
    if isinstance(exc, HarnessError):
        kind = "LOCAL_VALIDATION"
    elif isinstance(exc, PermissionError):
        kind = "LOCAL_PERMISSION"
    elif isinstance(exc, FileNotFoundError):
        kind = "LOCAL_NOT_FOUND"
    elif isinstance(exc, FileExistsError):
        kind = "LOCAL_ALREADY_EXISTS"
    elif isinstance(exc, UnicodeError):
        kind = "LOCAL_ENCODING"
    elif isinstance(exc, OSError):
        kind = "LOCAL_IO"
    else:
        raise TypeError("Unsupported local helper exception")
    return {
        "status": "ERROR",
        "error": str(exc),
        "error_kind": kind,
        "error_scope": "LOCAL_BDH",
        "note": "Local helper failure only; remote admission, platform decisions and effect state are not established.",
    }


def git(root, *args):
    try:
        result = subprocess.run(
            ["git", "-C", str(root), *args], capture_output=True,
            text=True, encoding="utf-8", errors="replace", timeout=15,
            check=False, env=dict(os.environ, GIT_OPTIONAL_LOCKS="0"),
        )
    except (OSError, subprocess.TimeoutExpired):
        return None
    return result.stdout.rstrip("\n") if result.returncode == 0 else None


def observe(root):
    top = git(root, "rev-parse", "--show-toplevel")
    if top is None or Path(top).resolve() != root.resolve():
        return {"commit": None, "branch": None, "worktree": "unknown", "base_commit": None}
    status = git(root, "status", "--porcelain=v1", "--untracked-files=normal")
    return {
        "commit": git(root, "rev-parse", "--verify", "HEAD"),
        "branch": git(root, "symbolic-ref", "--quiet", "--short", "HEAD"),
        "worktree": "unknown" if status is None else ("dirty" if status else "clean"),
        "base_commit": git(root, "rev-parse", "--verify", "refs/remotes/origin/v1"),
    }


def repo_path(root, path):
    if not isinstance(path, str) or not path or Path(path).is_absolute():
        raise HarnessError("Expected repository-relative path")
    candidate = (root / path).resolve()
    if not candidate.is_relative_to(root.resolve()):
        raise HarnessError("Path leaves repository")
    return candidate


def emit(data, as_json):
    if as_json:
        print(json.dumps(data, ensure_ascii=True, sort_keys=True, indent=2))
    else:
        for key, value in data.items():
            print(f"{key}: {json.dumps(value, ensure_ascii=True, sort_keys=True)}")
