"""Structural guard for preparation-only workflow, not live Actions proof."""
from pathlib import Path
import unittest
import re


class PreparationWorkflowTests(unittest.TestCase):
    def test_manual_default_and_boundary(self):
        root = Path(__file__).resolve().parent.parent
        text = (root/".github/workflows/v1-release-orchestration.yml").read_text()
        capture, tail = text.split("\n  prepare:\n", 1)
        prepare, downstream = tail.split("\n  candidate-build:\n",1)
        self.assertIn("workflow_dispatch:", text)
        self.assertNotIn("\n  push:", text)
        self.assertNotIn("\n  pull_request:", text)
        self.assertIn("default: stable", text)
        self.assertIn("contents: read", capture)
        self.assertNotIn(": write", capture)
        self.assertNotIn("secrets.", capture)
        self.assertIn("persist-credentials: false", text)
        self.assertIn("GITHUB_REF_PROTECTED", capture)
        self.assertIn("release_prepare.py capture", capture)
        self.assertIn("BOXWEAVE_RELEASE_PREPARATION_ENABLED == 'true'", prepare)
        self.assertIn("environment: boxweave-release-preparation", prepare)
        self.assertIn("permission-contents: write", prepare)
        self.assertIn("permission-pull-requests: write", prepare)
        self.assertIn("permission-checks: read", prepare)
        self.assertNotIn("permission-administration", prepare)
        self.assertNotIn("permission-checks: write", prepare)
        self.assertNotIn("actions/setup-go", prepare)
        self.assertIn("release_prepare.py prepare", prepare)
        self.assertNotIn("gh release", text)
        self.assertNotIn("STABLE_PUBLISH_AUTHORIZED", text)
        self.assertNotIn("git push", text)
        self.assertIn("cancel-in-progress: false", text)
        self.assertIn("GITHUB_RUN_ID", text)
        self.assertIn("GITHUB_RUN_ATTEMPT", text)
        self.assertIn("needs.capture.outputs.bundle_name", prepare)
        self.assertIn("needs.prepare.outputs.build_new == 'true'", downstream)
        self.assertIn("release_prepared_build.py build",downstream)
        self.assertIn("release_prepared_build.py package",downstream)
        self.assertIn("release_artifact_fetch.py --prepared",downstream)
        build_and_accept, publication = downstream.split("\n  publish-prepared:\n",1)
        build, rest = build_and_accept.split("\n  candidate-bind:\n",1)
        binding, native = rest.split("\n  prepared-n2:\n",1)
        self.assertNotIn("secrets.",build)
        self.assertNotIn("secrets.",native)
        self.assertIn("environment: boxweave-release-preparation",binding)
        self.assertIn("release_seal_journal.py",binding)
        self.assertIn("BW_CANDIDATE_SEAL_SHA256",native)
        self.assertIn("BOXWEAVE_RELEASE_PUBLICATION_ENABLED == 'true'",publication)
        self.assertIn("environment: boxweave-release-publication",publication)
        self.assertIn("release_publish_prepared.py",publication)
        self.assertIn("inputs.resume_publication",publication)
        self.assertIn("BOXWEAVE_RELEASE_APPROVAL_JSON",publication)
        self.assertNotIn("go build",publication)
        _, closeout = publication.split("\n  closeout:\n",1)
        self.assertIn("BOXWEAVE_RELEASE_CLOSEOUT_ENABLED == 'true'",closeout)
        self.assertIn("environment: boxweave-release-closeout",closeout)
        self.assertIn("release_closeout_ci.py",closeout)
        self.assertIn("needs.publish-prepared.result == 'success'",closeout)
        self.assertNotIn("release_publish_prepared.py",closeout)
        self.assertNotIn("overwrite: true",downstream)
        self.assertIn("inputs.review_json", capture)

    def test_diagnose_retire_and_publication_routes_exclusive(self):
        root=Path(__file__).resolve().parent.parent
        workflow=(root/".github/workflows/v1-release-orchestration.yml").read_text()
        capture=workflow.split("\n  capture:\n",1)[1].split("\n  prepare:\n",1)[0]
        publish=workflow.split("\n  publish-prepared:\n",1)[1].split("\n  closeout:\n",1)[0]
        retire=workflow.split("\n  retire-intent:\n",1)[1].split("\n  diagnose-intent:\n",1)[0]
        diagnose=workflow.split("\n  diagnose-intent:\n",1)[1]
        for section in (capture,publish):
            self.assertIn("inputs.diagnose_intent == ''",section)
            self.assertIn("inputs.retire_intent == ''",section)
        self.assertIn("inputs.diagnose_intent == ''",retire)
        self.assertIn("inputs.retire_intent == ''",diagnose)
        for section in (retire,diagnose):
            self.assertIn("inputs.resume == ''",section)
            self.assertIn("inputs.resume_publication == ''",section)
        self.assertNotIn("secrets.",diagnose)
        self.assertNotIn(": write",diagnose)
        self.assertIn("BOXWEAVE_RELEASE_RETIREMENT_JSON",retire)
        self.assertIn("release_diagnostics.py",diagnose)

    def test_native_lane_and_env_parity(self):
        root=Path(__file__).resolve().parent.parent
        new=(root/".github/workflows/v1-release-orchestration.yml").read_text()
        old=(root/".github/workflows/v1-n2-installed-lifecycle.yml").read_text()
        n2=new.split("\n  prepared-n2:\n",1)[1].split("\n  prepared-s25:\n",1)[0]
        self.assertEqual(re.search(r"^        mode: \[(.+)\]$",old,re.M)[1],
                         re.search(r"^        mode: \[(.+)\]$",n2,re.M)[1])
        for line in old.splitlines():
            if re.match(r"      (P1B_|P2_R3_|PR178_|PR182_)",line):
                self.assertIn(line,n2)
        self.assertIn("Require original installed lane assertions",n2)
        self.assertIn("Require original S25 assertions",new)
        self.assertIn("scripts/release_acceptance.py --output",new)
        self.assertNotIn("go build",n2)


if __name__ == "__main__":
    unittest.main()
