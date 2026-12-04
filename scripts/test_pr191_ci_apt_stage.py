"""Run the actual CI wrapper with fake APT; no system package mutations."""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parent.parent


class AptStage(unittest.TestCase):
    def run_stage(self, behavior, expected):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            sudo = root / "sudo"
            sudo.write_text('#!/bin/sh\nexec "$@"\n')
            apt = root / "apt-get"
            apt.write_text('#!/bin/sh\nset -eu\nprintf "%s\\n" "$*" >> "$APT_CALLS"\n'
                           'test "$DEBIAN_FRONTEND" = noninteractive\n'
                           'echo fake-package-output\n' + behavior + '\n')
            for path in (sudo, apt):
                path.chmod(0o700)
            calls = root / "calls"
            env = dict(os.environ, PATH=d + ":" + os.environ["PATH"], APT_CALLS=str(calls))
            proc = subprocess.run(
                ["sh", "-ec", ". scripts/pr191_ci_apt_stage.sh; ci_apt_stage fixture 1 update"],
                cwd=ROOT, env=env, capture_output=True, text=True, timeout=5)
            self.assertEqual(proc.returncode, expected, proc.stderr)
            self.assertIn("N2_APT_STAGE_BEGIN=fixture budget_s=1", proc.stdout)
            self.assertIn("fake-package-output", proc.stdout)
            args = calls.read_text().splitlines()
            self.assertEqual(len(args), 1)
            for flag in ("APT::Update::Error-Mode=any", "Acquire::Retries=2",
                         "Acquire::http::Timeout=30", "Acquire::https::Timeout=30",
                         "DPkg::Lock::Timeout=60"):
                self.assertIn(flag, args[0])
            if expected:
                self.assertIn(f"N2_APT_STAGE_FAILED=fixture rc={expected}", proc.stderr)
                self.assertNotIn("N2_APT_STAGE_END=", proc.stdout)
            else:
                self.assertIn("N2_APT_STAGE_END=fixture", proc.stdout)

    def test_success_and_output(self):
        self.run_stage("exit 0", 0)

    def test_error_not_retried(self):
        self.run_stage("exit 100", 100)

    def test_actual_deadline(self):
        self.run_stage("sleep 10", 124)


if __name__ == "__main__":
    unittest.main()
