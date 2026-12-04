"""Profile selection and hosted fixture orchestration: offline/replay only."""
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
from xml.etree import ElementTree as ET

from mcp_suite import validate
from mcp_suite_profiles import cases_for, plan
from mcp_suite_ci import execute, fixture_count, fixture_ids, input_map, setup_case, teardown_case

HEAD = "a" * 40
A = "11111111-1111-4111-8111-111111111111"
B = "22222222-2222-4222-8222-222222222222"


class Client:
    def host_status(self):
        return {"commit": HEAD, "ready": True, "mcp_ready": True, "native": {"ready": True},
                "project_capacity": {"owned": 0, "pending_creates": 0},
                "scoped_peer_capacity": {"active_directions": 0}}


class ProfilesTests(unittest.TestCase):
    def test_profiles(self):
        full = plan("full")
        self.assertEqual(len(full["cases"]), 19)
        self.assertEqual(full["steps"], 273)
        self.assertEqual(full["assertions"], 579)
        self.assertEqual(full["expected_errors"], 2)
        self.assertEqual(plan("contract"), dict(full, profile="contract"))
        self.assertEqual(plan("smoke")["steps"], 4)
        self.assertEqual(len(plan("specialist")["lanes"]), 22)
        self.assertEqual([c["id"] for c in cases_for("affected", case_ids=["exec-idempotency"])],
                         ["exec-idempotency"])
        self.assertTrue(all("file" in c["tags"] for c in cases_for("affected", tags=["file"])))
        for profile, ids, tags in [("full", ["exec-idempotency"], []), ("affected", [], []),
                                  ("affected", ["absent"], []), ("affected", [], ["absent"]),
                                  ("affected", ["exec-idempotency"], ["volume"])]:
            with self.assertRaises(ValueError):
                cases_for(profile, case_ids=ids, tags=tags)

    def test_fixture_dependencies(self):
        self.assertEqual(fixture_count(cases_for("smoke")), 0)
        self.assertEqual(fixture_count(cases_for("full")), 2)
        cases = cases_for("affected", case_ids=["exec-idempotency"])
        self.assertEqual(fixture_count(cases), 1)
        self.assertEqual(input_map(cases, [A]), {"exec-idempotency": {"box": A}})
        self.assertEqual(input_map(cases_for("smoke"), []), {"project-review-clean": {}})
        expiry = cases_for("affected", case_ids=["snapshot-expiry"])
        self.assertEqual(fixture_count(expiry), 1)
        values = input_map(expiry, [A])["snapshot-expiry"]
        self.assertEqual(values["box"], A)
        self.assertRegex(values["snapshot_expiry"], r"^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$")
        validate(setup_case(1))
        validate(setup_case(2))
        net = validate(setup_case(2, require_network=True))
        self.assertEqual(len(net["steps"]), 6)
        self.assertNotIn("image", net["steps"][0]["args"])
        self.assertEqual(net["steps"][2]["assert"][-1]["path"], "/diagnostic/guest_exit_code")
        validate(teardown_case([A, B], "ci-fixture-run-123456"))
        with self.assertRaises(ValueError):
            fixture_count([{"inputs": ["unknown"]}])

    def test_receipt_identity(self):
        record = {"step": "create-a", "verdict": "PASS",
                  "receipt": {"state": "SUCCEEDED", "box_id": A, "box_uuid": A}}
        self.assertEqual(fixture_ids({"records": [record]}, 1), [A])
        record["receipt"]["box_uuid"] = B
        with self.assertRaises(ValueError):
            fixture_ids({"records": [record]}, 1)

    def test_hosted_smoke_and_fail_closed(self):
        with tempfile.TemporaryDirectory() as tmp:
            def run(cases, client, *, inputs, output_dir, **kw):
                output_dir.mkdir()
                return {"verdict": "PASS", "elapsed_seconds": 1, "tool_calls": 5}
            with patch("mcp_suite_ci.run_many", side_effect=run) as call:
                root = Path(tmp) / "smoke"
                result = execute(Client(), cases_for("smoke"), root, profile="smoke", head=HEAD)
                self.assertEqual(result["verdict"], "PASS")
                self.assertEqual(call.call_count, 1)
                self.assertEqual(ET.parse(root / "junit.xml").getroot().get("failures"), "0")
                result = execute(Client(), cases_for("smoke"), Path(tmp) / "bad",
                                 profile="smoke", head="b" * 40)
                self.assertEqual(result["verdict"], "ERROR")
                self.assertEqual(call.call_count, 1)

    def test_hosted_setup_body_teardown_or_hold(self):
        for verdict in ("PASS", "BLOCKED_UNKNOWN", "FAIL"):
            with self.subTest(verdict=verdict), tempfile.TemporaryDirectory() as tmp:
                def run(cases, client, *, inputs, output_dir, **kw):
                    output_dir.mkdir()
                    if output_dir.name == "setup":
                        data = {"run_id": "ci-fixture-123456", "records": [
                            {"step": "create-a", "verdict": "PASS",
                             "receipt": {"state": "SUCCEEDED", "box_id": A}}]}
                        (output_dir / "ci-fixture-setup.json").write_text(json.dumps(data))
                    if output_dir.name == "cases":
                        self.assertEqual(inputs, {"exec-idempotency": {"box": A}})
                    return {"verdict": verdict if output_dir.name == "cases" else "PASS",
                            "elapsed_seconds": 1, "tool_calls": 3}
                with patch("mcp_suite_ci.run_many", side_effect=run) as call:
                    root = Path(tmp) / "run"
                    result = execute(Client(), cases_for("affected", case_ids=["exec-idempotency"]),
                                     root, profile="affected", head=HEAD)
                    self.assertEqual(result["verdict"], verdict)
                    self.assertEqual(call.call_count, 3 if verdict == "PASS" else 2)
                    self.assertEqual((root / "teardown").exists(), verdict == "PASS")
                    self.assertEqual(json.loads((root / "index.json").read_text())["verdict"], verdict)
                    self.assertEqual(ET.parse(root / "junit.xml").getroot().get("failures"),
                                     "0" if verdict == "PASS" else "1")


if __name__ == "__main__":
    unittest.main()
