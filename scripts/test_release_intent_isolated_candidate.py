"""Explicit lab identity and original archive regressions."""
import unittest

import release_artifact_fetch as fetch
import release_build_claim as claims
import release_candidate as candidate
from release_isolated_candidate import TARGET, WORKFLOW
from release_repository import PRODUCTION
from test_release_prepared_artifacts import PreparedArtifactTests
from test_release_candidate import SOURCE, ROOT


class IsolatedCandidateTests(unittest.TestCase):
    def setUp(self):
        x = PreparedArtifactTests()
        x.setUp()
        self.addCleanup(x.doCleanups)
        self.x = x
        x.api.repository = TARGET
        x.run.update(path=".github/workflows/isolated-prepared-candidate.yml",
                     repository={"id": TARGET.id}, head_repository={"id": TARGET.id})
        for art in x.artifacts:
            art["workflow_run"].update(repository_id=TARGET.id, head_repository_id=TARGET.id)
        claim = x.claim
        self.env = {"GITHUB_ACTIONS": "true", "GITHUB_EVENT_NAME": "workflow_dispatch",
                    "GITHUB_REPOSITORY": TARGET.name, "GITHUB_REPOSITORY_ID": str(TARGET.id),
                    "GITHUB_WORKFLOW_REF": WORKFLOW, "GITHUB_REF": "refs/heads/v1",
                    "GITHUB_REF_PROTECTED": "true", "GITHUB_SHA": claim["dispatch_source"],
                    "GITHUB_RUN_ID": str(claim["run_id"]), "GITHUB_RUN_ATTEMPT": str(claim["attempt"])}

    def test_original_isolated_claim_and_archive_seal(self):
        x = self.x
        claims.build_context(x.claim, self.env, repository=TARGET)
        seal = fetch.acquire_prepared(x.api, x.claim, ROOT, x.x.d / "isolated", repository=TARGET)
        self.assertEqual(seal["original"]["repository_identity"], TARGET.plan_identity())
        self.assertEqual(seal["assets"]["source"], SOURCE)
        for origin in seal["architecture_origins"].values():
            self.assertEqual(origin["repository_identity"], TARGET.plan_identity())
        self.assertEqual(x.api.archive.call_count, 3)

    def test_isolated_claim_rejects_wrong_workflow_id_or_attempt(self):
        for field, value in (("GITHUB_WORKFLOW_REF", WORKFLOW.replace("isolated-prepared-candidate", "v1-release-orchestration")),
                             ("GITHUB_REPOSITORY_ID", str(PRODUCTION.id)),
                             ("GITHUB_RUN_ATTEMPT", "2"),
                             ("GITHUB_REPOSITORY", PRODUCTION.name)):
            with self.subTest(field=field), self.assertRaises(ValueError):
                claims.build_context(self.x.claim, {**self.env, field: value}, repository=TARGET)
        with self.assertRaises(ValueError):
            claims.build_context(self.x.claim, self.env)

    def test_default_production_rejects_isolated_actions(self):
        with self.assertRaisesRegex(ValueError, "Actions repository mismatch"):
            fetch.acquire_prepared(self.x.api, self.x.claim, ROOT, self.x.x.d / "foreign")
        self.x.api.archive.assert_not_called()

    def test_foreign_repository_artifact_rejected_before_download(self):
        self.x.artifacts[-1]["workflow_run"]["repository_id"] = PRODUCTION.id
        with self.assertRaisesRegex(ValueError, "artifact run/source mismatch"):
            fetch.acquire_prepared(self.x.api, self.x.claim, ROOT,
                                   self.x.x.d / "foreign", repository=TARGET)
        self.x.api.archive.assert_not_called()

    def test_wrong_workflow_rejected_before_download(self):
        self.x.run["path"] = ".github/workflows/v1-release-orchestration.yml"
        with self.assertRaisesRegex(ValueError, "wrong prepared producer context"):
            fetch.acquire_prepared(self.x.api, self.x.claim, ROOT,
                                   self.x.x.d / "foreign", repository=TARGET)
        self.x.api.archive.assert_not_called()

    def test_read_transport_uses_exact_isolated_api(self):
        client = fetch.Actions("fixture-token", repository=TARGET)
        req = client.request("actions/runs/11/attempts/1")
        self.assertEqual(req.full_url, TARGET.api + "actions/runs/11/attempts/1")
        with self.assertRaises(ValueError):
            client.request("releases")


if __name__ == "__main__":
    unittest.main()
