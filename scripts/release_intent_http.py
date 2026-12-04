"""Bounded repository-specific GitHub REST transport for release preparation.

Tokens come from a trusted job, never command arguments or persisted records.
Do not follow redirects, retry writes or interpret an ambiguous error as absence.
"""
from __future__ import annotations

import hashlib
import re
import urllib.error
import urllib.parse
import urllib.request

from release_plan import MAX_RESPONSE, NoRedirect, load_json
import release_version_plan as policy
from release_repository import PRODUCTION, Repository

SHA = r"[0-9a-f]{40}"
KEY = r"[0-9a-f]{64}"
REF = r"release-intent/(?:" + KEY + r")"
READ = re.compile(r"(?:branches/v1|git/commits/" + SHA + r"|git/trees/" + SHA
                  + r"|git/blobs/" + SHA + r"|git/matching-refs/heads/" + REF + r"|git/ref/heads/(?:release-intent-journal|" + REF
                  + r")|pulls(?:/[1-9][0-9]*)?|commits/" + SHA + r"/check-runs|compare/" + SHA + r"\.\.\." + SHA + r")")
POST = {"git/blobs", "git/trees", "git/commits", "git/refs", "pulls"}
PUT = re.compile(r"pulls/[1-9][0-9]*/merge")


class RequestFailed(RuntimeError):
    def __init__(self, method, status):
        self.status = status
        super().__init__(f"GitHub {method} failed (HTTP {status})")


class Transport:
    def __init__(self, token, *, repository=PRODUCTION, installation=False):
        policy.require(isinstance(token, str) and bool(token) and not any(c.isspace() for c in token),
                       "missing scoped GitHub credential")
        policy.require(isinstance(repository,Repository),"invalid repository adapter")
        self.repository=repository
        self.installation=repository.isolated or installation is True
        self._write_verified=False
        self._token = token
        self._opener = urllib.request.build_opener(NoRedirect)

    def _request(self, method, path, data=None, query=None):
        allowed = ((method == "GET" and (path == "" or READ.fullmatch(path) or (self.installation and path == "@installation/repositories")))
                   or (method == "POST" and path in POST)
                   or (method == "PUT" and PUT.fullmatch(path))
                   or (method == "PATCH" and path == "git/refs/heads/release-intent-journal"))
        policy.require(allowed, "unsupported release preparation endpoint")
        if method!="GET" and self.installation:
            policy.require(self._write_verified,"installation scoped write access not established")
        url = ("https://api.github.com/installation/repositories" if path == "@installation/repositories"
               else self.repository.api + path if path else self.repository.api.rstrip("/"))
        if query:
            url += "?" + urllib.parse.urlencode(query)
        raw = None if data is None else policy.json_bytes(data)
        policy.require(raw is None or len(raw) <= MAX_RESPONSE, "oversized request")
        headers = {"Accept": "application/vnd.github+json", "X-GitHub-Api-Version": "2022-11-28",
                   "Content-Type": "application/json", "User-Agent": "boxweave-release-preparation",
                   "Authorization": "Bearer " + self._token}
        request = urllib.request.Request(url, data=raw, headers=headers, method=method)
        try:
            with self._opener.open(request, timeout=30) as response:
                body = response.read(MAX_RESPONSE + 1)
                policy.require(len(body) <= MAX_RESPONSE, "oversized GitHub response")
            return load_json(body)
        except urllib.error.HTTPError as exc:
            # Do not propagate response bodies, URL query or credentials.
            raise RequestFailed(method, exc.code) from None
        except (urllib.error.URLError, TimeoutError, OSError):
            raise RuntimeError(f"GitHub {method} transport outcome unverified") from None

    def get(self, path):
        return self._request("GET", path)

    def verify_installation_scope(self):
        policy.require(self.installation,"installation scope only")
        repo=self.get("")
        self.repository.verify(repo)
        permissions=repo.get("permissions",{})
        policy.require(isinstance(permissions,dict),"invalid repository permissions metadata")
        print("APP_REPO_PREFLIGHT identity_matches=True",
              "push_field="+("absent" if "push" not in permissions else str(permissions["push"] is True)))
        scope=self._request("GET","@installation/repositories",query={"per_page":100,"page":1})
        repos=scope.get("repositories")
        policy.require(scope.get("total_count")==1 and isinstance(repos,list) and len(repos)==1,
                       "installation token must be scoped to exactly one repository")
        self.repository.verify(repos[0])
        print("APP_INSTALLATION_SCOPE_VERIFIED")

    def require_write_access(self):
        self._write_verified=False
        if not self.installation:
            self.repository.verify(self.get(""),write=True)
        else:
            # Generic repository permissions.push describes a different
            # authorization model. The installed App's scoped Contents
            # permission must be proven by GitHub itself. Re-create the
            # initial journal blob by content address, with no ref changes.
            self.verify_installation_scope()
            content='{"format":1,"intents":{}}\n'
            raw=content.encode()
            expected=hashlib.sha1(b"blob "+str(len(raw)).encode()+b"\0"+raw).hexdigest()
            self._write_verified=True
            try:
                result=self.post("git/blobs",{"content":content,"encoding":"utf-8"})
                policy.require(result.get("sha")==expected,"installation Contents write proof mismatch")
            finally:
                self._write_verified=False
            print("APP_CONTENTS_WRITE_VERIFIED; PR authorization still to be tested")
        self._write_verified=True

    def require_installation_proof(self):
        policy.require(self.installation and self._write_verified,
                       "scoped installation Contents write proof unavailable")

    def pages(self, path, collection=None, **query):
        result = []
        for page in range(1, 101):
            response = self._request("GET", path, query={**query, "per_page": 100, "page": page})
            part = response.get(collection) if collection and isinstance(response, dict) else response
            policy.require(isinstance(part, list) and len(part) <= 100, "invalid paginated response")
            result.extend(part)
            if len(part) < 100:
                if collection:
                    policy.require(type(response.get("total_count")) is int
                                   and response["total_count"] == len(result), "incomplete check inventory")
                return result
        raise ValueError("pagination incomplete")

    def post(self, path, data):
        if path == "git/refs":
            policy.require(re.fullmatch(r"refs/heads/" + REF, data.get("ref", ""))
                           and re.fullmatch(SHA, data.get("sha", "")), "only intent branch creation allowed")
        if path == "pulls":
            policy.require(data.get("base") == "v1" and re.fullmatch(REF, data.get("head", ""))
                           and data.get("draft") is False, "only normal version PR creation allowed")
        return self._request("POST", path, data)

    def put(self, path, data):
        policy.require(data.get("merge_method") == "merge" and re.fullmatch(SHA, data.get("sha", "")),
                       "normal merge with exact head required")
        return self._request("PUT", path, data)

    def patch(self, path, data):
        policy.require(data.get("force") is False, "force ref updates prohibited")
        return self._request("PATCH", path, data)
