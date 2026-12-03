import io
import unittest
import urllib.error
from unittest.mock import Mock

from release_intent_http import Transport, RequestFailed


class Response(io.BytesIO):
    def __enter__(self):
        return self
    def __exit__(self, *args):
        self.close()


class TransportTests(unittest.TestCase):
    def setUp(self):
        self.t = Transport("test-token")
        self.t._opener = Mock()
        self.t._opener.open.return_value = Response(b'{"ok":true}')

    def test_expected_head_and_fixed_repo(self):
        self.assertEqual(self.t.put("pulls/42/merge", {"sha": "a"*40, "merge_method": "merge"}), {"ok": True})
        req = self.t._opener.open.call_args.args[0]
        self.assertEqual(req.full_url, "https://api.github.com/repos/vanishs/boxweave/pulls/42/merge")
        self.assertEqual(req.get_method(), "PUT")
        self.assertEqual(req.get_header("Authorization"), "Bearer test-token")

    def test_no_other_endpoints_or_force(self):
        for fn in (lambda: self.t.post("releases", {}), lambda: self.t.get("../other"),
                   lambda: self.t.patch("git/refs/heads/release-intent-journal", {"force": True}),
                   lambda: self.t.put("branches/v1/protection", {}),
                   lambda: self.t.post("git/refs", {"ref": "refs/heads/v1", "sha": "a"*40}),
                   lambda: self.t.post("pulls", {"base": "main", "head": "release-intent/"+"a"*64}),
                   lambda: self.t.put("pulls/42/merge", {"merge_method": "squash", "sha": "a"*40})):
            with self.assertRaises(ValueError):
                fn()
        self.t._opener.open.assert_not_called()

    def test_http_failure_is_not_retried(self):
        self.t._opener.open.side_effect = urllib.error.HTTPError("https://example.invalid", 403, "secret", {}, None)
        with self.assertRaisesRegex(RequestFailed, "HTTP 403"):
            self.t.post("pulls", {"base":"v1","head":"release-intent/"+"a"*64,"draft":False})
        self.assertEqual(self.t._opener.open.call_count, 1)

    def test_matching_refs_absence_requires_successful_inventory(self):
        path="git/matching-refs/heads/release-intent/"+"a"*64
        self.t._opener.open.return_value=Response(b'[]')
        self.assertEqual(self.t.pages(path),[])
        self.t._opener.open.side_effect=urllib.error.HTTPError("https://example.invalid",404,"not found",{},None)
        with self.assertRaisesRegex(RequestFailed,"HTTP 404"):
            self.t.pages(path)

    def test_check_pagination_and_total(self):
        self.t._opener.open.side_effect = [Response(b'{"total_count":1,"check_runs":[{}]}')]
        self.assertEqual(self.t.pages("commits/"+"a"*40+"/check-runs", collection="check_runs"), [{}])
        self.t._opener.open.side_effect = [Response(b'{"total_count":2,"check_runs":[{}]}')]
        with self.assertRaisesRegex(ValueError, "incomplete"):
            self.t.pages("commits/"+"a"*40+"/check-runs", collection="check_runs")



class IsolatedInstallationTests(unittest.TestCase):
    def make(self):
        from release_repository import Repository
        import json
        target=Repository("example/fixture",123456,True)
        t=Transport("fixture-token",repository=target)
        t._opener=Mock()
        repo={"full_name":target.name,"id":target.id}
        return t,repo,json

    def test_missing_push_requires_exact_single_installation_scope(self):
        t,repo,j=self.make()
        t._opener.open.side_effect=[Response(j.dumps(repo).encode()),
            Response(j.dumps({"total_count":1,"repositories":[repo]}).encode())]
        t.require_write_access()
        self.assertTrue(t._write_verified)
        self.assertEqual(t._opener.open.call_args.args[0].full_url,
                         "https://api.github.com/installation/repositories?per_page=100&page=1")

    def test_wrong_identity_or_explicit_denial_rejected(self):
        for record in ({"full_name":"example/other","id":123456},
                       {"full_name":"example/fixture","id":123456,"permissions":{"push":False}}):
            t,repo,j=self.make()
            t._opener.open.return_value=Response(j.dumps(record).encode())
            with self.assertRaises(ValueError):
                t.require_write_access()
            self.assertFalse(t._write_verified)
            t._opener.open.assert_called_once()

    def test_multi_repository_or_wrong_installation_rejected(self):
        for scope in ({"total_count":2,"repositories":[]},
                      {"total_count":1,"repositories":[{"full_name":"example/foreign","id":987}]}):
            t,repo,j=self.make()
            t._opener.open.side_effect=[Response(j.dumps(repo).encode()),Response(j.dumps(scope).encode())]
            with self.assertRaises(ValueError):
                t.require_write_access()
            self.assertFalse(t._write_verified)


if __name__ == "__main__":
    unittest.main()
