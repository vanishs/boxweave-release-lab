import copy
import unittest

import release_version_plan as p

A, B, C = "a"*40, "b"*40, "c"*40


def snapshot(source=A):
    return {"source": source, "complete": True, "credential_scope": "owned-actor",
            "initialize": {"protocolVersion": "2025-11-25", "serverInfo": {"name": "boxweave", "version": "1.0.0"},
                           "capabilities": {"tools": {}, "resources": {}, "logging": {}}, "instructions": "contract"},
            "tools": [{"name": "b", "description": "second", "inputSchema": {"type": "object", "properties": {}}},
                      {"name": "a", "description": "first", "inputSchema": {"type": "object", "required": ["a", "b"]},
                       "outputSchema": {"type": "object"}, "annotations": {"readOnlyHint": True}}],
            "resourceTemplates": [{"uriTemplate": "box://{id}", "name": "box"}],
            "resources": []}


def release(tag="v1.0.0", source=A, identity=1):
    return {"tag": tag, "source": source, "id": identity, "draft": False,
            "prerelease": "-rc." in tag, "manifest_sha256": "1"*64}


class CatalogTests(unittest.TestCase):
    def test_order_version_inventory(self):
        a, b = snapshot(), snapshot(B)
        b["tools"].reverse()
        b["initialize"]["serverInfo"]["version"] = "different"
        b["resources"] = [{"uri": "box://random"}]
        self.assertEqual(p.compare_catalogs(a, b)["differences"], [])

    def test_contract_fields(self):
        for field, value in [("description", "changed"), ("inputSchema", {"type": "object"}),
                             ("outputSchema", {"type": "boolean"}), ("annotations", {"readOnlyHint": False}),
                             ("title", "Title")]:
            with self.subTest(field=field):
                a, b = snapshot(), snapshot(B)
                b["tools"][1][field] = value
                self.assertEqual(p.compare_catalogs(a, b)["differences"][0]["fields"], [field])

    def test_schema_arrays_preserved(self):
        b = snapshot(B)
        b["tools"][1]["inputSchema"]["required"].reverse()
        self.assertTrue(p.compare_catalogs(snapshot(), b)["differences"])

    def test_capability_and_instruction(self):
        b = snapshot(B)
        del b["initialize"]["capabilities"]["logging"]
        b["initialize"]["instructions"] = "new"
        self.assertEqual(len(p.compare_catalogs(snapshot(), b)["differences"]), 2)

    def test_template_added_removed(self):
        b = snapshot(B)
        b["resourceTemplates"] = [{"uriTemplate": "new://{id}"}]
        self.assertEqual(len(p.compare_catalogs(snapshot(), b)["differences"]), 2)

    def test_incomplete_and_duplicate(self):
        for mutate in (lambda x: x.update(complete=False),
                       lambda x: x["tools"].append(x["tools"][0]),
                       lambda x: x["tools"][0].pop("inputSchema"),
                       lambda x: x["initialize"]["capabilities"].update(prompts={})):
            b = snapshot(B)
            mutate(b)
            with self.assertRaises(ValueError):
                p.compare_catalogs(snapshot(), b)

    def test_json_types_not_equal(self):
        a, b = snapshot(), snapshot(B)
        b["tools"][1]["annotations"]["readOnlyHint"] = 1
        self.assertTrue(p.compare_catalogs(a, b)["differences"])

    def test_protocol_mismatch(self):
        b = snapshot(B)
        b["initialize"]["protocolVersion"] = "2025-03-26"
        with self.assertRaises(ValueError):
            p.compare_catalogs(snapshot(), b)


class PolicyTests(unittest.TestCase):
    def setUp(self):
        self.c = p.compare_catalogs(snapshot(), snapshot(B))
        self.stable = release()

    def reviewed(self, paths, product="changed", semantics="unchanged", comparison=None):
        comparison = comparison or self.c
        return {**{k: comparison[k] for k in ("baseline_source", "candidate_source",
                                                "baseline_fingerprint", "candidate_fingerprint")},
                "paths_sha256": p.fingerprint(sorted(set(paths))), "reason": "reviewed fixture",
                "evidence": ["test receipt"], "product": product, "semantics": semantics}

    def test_docs_tests_no_release(self):
        for paths in ([], ["README.md"], ["internal/a_test.go", "tests/mcp/a.json"]):
            self.assertEqual(p.classify(self.c, paths)["kind"], "none")

    def test_unknown_source_no_guess(self):
        for path in ("internal/control/a.go", ".github/workflows/a.yml", "install.sh", "scripts/a.py"):
            self.assertEqual(p.classify(self.c, [path])["kind"], "review")

    def test_behavior_and_mixed(self):
        paths = ["internal/a.go", "cmd/b.go"]
        for semantics, kind in [("unchanged", "patch"), ("contract", "minor"), ("major", "review"),
                                ("unknown", "review")]:
            self.assertEqual(p.classify(self.c, paths, self.reviewed(paths, semantics=semantics))["kind"], kind)
        b = snapshot(B)
        b["tools"][1]["description"] = "new"
        c = p.compare_catalogs(snapshot(), b)
        self.assertEqual(p.classify(c, paths, self.reviewed(paths, comparison=c))["kind"], "minor")

    def test_stale_review(self):
        paths = ["internal/a.go"]
        with self.assertRaises(ValueError):
            p.classify(self.c, paths+["internal/b.go"], self.reviewed(paths))

    def test_maintenance_review(self):
        paths = [".github/workflows/a.yml"]
        self.assertEqual(p.classify(self.c, paths, self.reviewed(paths, product="unchanged"))["kind"], "none")

    def plan(self, kind="patch", channel="stable", releases=None, version="1.0.0", occupied=(), rc=None):
        return p.propose(releases if releases is not None else [self.stable], list(occupied), version,
                         channel, {"kind": kind, "reason": "fixture"}, self.c, rc)

    def test_patch_minor_noop(self):
        self.assertEqual(self.plan()["tag"], "v1.0.1")
        self.assertEqual(self.plan("minor")["tag"], "v1.1.0")
        self.assertEqual(self.plan("none")["status"], "no_release")
        self.assertEqual(self.plan("review")["status"], "review")

    def test_first_rc_retired_line(self):
        old = release("v1.0.0-rc.21", C, 2)
        self.assertEqual(self.plan(channel="rc", releases=[old, self.stable])["tag"], "v1.0.1-rc.1")

    def test_rc_iteration_and_promotion(self):
        rc = release("v1.0.1-rc.2", C, 2)
        delta = {"baseline_source": C, "candidate_source": B, "kind": "patch"}
        self.assertEqual(self.plan(channel="rc", releases=[rc, self.stable], rc=delta)["tag"], "v1.0.1-rc.3")
        self.assertEqual(self.plan(releases=[rc, self.stable], rc=delta)["tag"], "v1.0.1")
        self.assertEqual(self.plan(channel="rc", releases=[rc, self.stable])["status"], "review")

    def test_same_rc_source(self):
        rc = release("v1.0.1-rc.1", B, 2)
        self.assertEqual(self.plan(channel="rc", releases=[rc, self.stable])["status"], "no_release")
        self.assertEqual(self.plan(releases=[rc, self.stable])["tag"], "v1.0.1")

    def test_rc_retarget(self):
        rc = release("v1.0.1-rc.2", C, 2)
        self.assertEqual(self.plan("minor", "rc", [rc, self.stable], version="1.0.1")["tag"], "v1.1.0-rc.1")
        self.assertEqual(self.plan("none", releases=[rc, self.stable])["status"], "review")

    def test_version_and_reserved_tag(self):
        self.assertFalse(self.plan(version="1.0.1")["version_change"])
        self.assertEqual(self.plan(version="1.4.0")["status"], "review")
        self.assertEqual(self.plan(occupied=["v1.0.1"])["status"], "review")
        self.assertEqual(self.plan(channel="rc", occupied=["v1.0.1-rc.1"])["status"], "review")

    def test_inventory_fail_closed(self):
        for releases in ([], [release("v1.0.1-rc.1")], [self.stable, self.stable],
                         [{**self.stable, "draft": True}], [{**self.stable, "manifest_sha256": "bad"}]):
            with self.assertRaises(ValueError):
                self.plan(releases=releases)

    def test_manifest_identity(self):
        import hashlib
        from unittest.mock import patch
        m = {"format": 1, "product": "boxweave-v1", "tag": "v1.0.0", "version": "1.0.0", "source": A}
        raw = p.json_bytes(m)
        r = {**self.stable, "manifest_sha256": hashlib.sha256(raw).hexdigest()}
        with patch.object(p, "git", return_value=A.encode()):
            self.assertEqual(p.verify_release_manifest(".", r, raw), m)
            with self.assertRaises(ValueError):
                p.verify_release_manifest(".", r, raw+b" ")
        with patch.object(p, "git", return_value=B.encode()):
            with self.assertRaisesRegex(ValueError, "tag source"):
                p.verify_release_manifest(".", r, raw)

    def test_numeric_order_not_latest(self):
        latest = release("v1.10.0", B, 4)
        older = release("v1.9.9", C, 3)
        self.assertEqual(p.select_baselines([latest, self.stable, older])[0], latest)


if __name__ == "__main__":
    unittest.main()
