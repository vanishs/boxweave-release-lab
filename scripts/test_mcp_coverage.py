"""Offline coverage accounting checks, including absent/negative evidence."""
import copy
import unittest

from mcp_coverage import audit, selector
from mcp_suite import digest, read_json
from mcp_suite_profiles import cases_for
from mcp_coverage import REGISTRY


class CoverageTests(unittest.TestCase):
    def test_full_registry_and_no_unmapped(self):
        cases = cases_for("full")
        result = audit(cases)
        self.assertEqual(result["tools_any_outcome"]["denominator"], 37)
        self.assertEqual(result["tools_any_outcome"]["planned"], 37)
        self.assertEqual(result["unmapped_selectors"], [])
        self.assertEqual(result["steps"], {"planned": 273, "passed": None})
        self.assertEqual(result["assertions"]["planned"], 579)
        self.assertIsNone(result["primary_selectors_expected_outcome"]["passed"])
        self.assertIn("operation_cancel:default", result["primary_selectors_expected_outcome"]["not_planned"])
        refs = {c["id"] + "#" + s["id"] for c in cases for s in c["steps"]}
        for row in read_json(REGISTRY)["boundaries"]:
            self.assertTrue(set(row["witness_steps"]) <= refs, row["id"])

    def test_readonly_and_missing_reports(self):
        cases = cases_for("affected", case_ids=["inventory-readonly"])
        result = audit(cases, {})
        self.assertEqual(result["steps"]["passed"], 0)
        self.assertEqual(result["case_verdict_counts"], {"NOT_REPORTED": 1})
        self.assertEqual(result["release_verdict"], "NOT_ASSESSED")

    def test_negative_is_not_positive_and_digest_checked(self):
        case = {"id": "test", "steps": [{"id": "negative", "tool": "box_exec", "args": {},
                "expect_error": {"code": "IDEMPOTENCY_CONFLICT", "category": "CALLER_INPUT", "admission": "NOT_ADMITTED"}}]}
        report = {"suite": "test", "suite_sha256": digest(case), "verdict": "PASS", "evidence_kind": "RECORDED_REPLAY",
                  "records": [{"step": "negative", "tool": "box_exec", "verdict": "PASS", "checks": [],
                               "diagnostic": case["steps"][0]["expect_error"]}]}
        result = audit([case], {"test": report})
        self.assertEqual(result["expected_negative_selectors"], ["box_exec:default"])
        self.assertEqual(result["positive_selectors"], [])
        self.assertEqual(result["primary_selectors_expected_outcome"]["passed"], 0)
        self.assertEqual(result["typed_expected_errors"]["passed"], 1)
        bad = copy.deepcopy(report)
        bad["suite_sha256"] = "wrong"
        with self.assertRaises(ValueError):
            audit([case], {"test": bad})

    def test_selector_variants(self):
        self.assertEqual(selector({"tool": "box_list", "args": {"box_ids": []}}), "box_list:ids")
        self.assertEqual(selector({"tool": "box_get", "args": {"include": []}}), "box_get:include")
        self.assertEqual(selector({"tool": "operation_get", "args": {"operation_ids": []}}), "operation_get:batch")


if __name__ == "__main__":
    unittest.main()
