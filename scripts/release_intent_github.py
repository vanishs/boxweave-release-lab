"""GitHub data/PR adapter for the release intent controller.

The caller supplies an authenticated transport and an exclusive writer session.
Do not wire to a production workflow until isolated permission/trigger tests pass.
Only normal PR merge is supported. No release or rule mutation is implemented.
"""
from __future__ import annotations

import base64

import release_version_plan as policy
from release_repository import PRODUCTION, Repository

REPO = "vanishs/boxweave"


def require_sha(value):
    policy.require(isinstance(value, str) and policy.SHA.fullmatch(value), "invalid Git object SHA")
    return value


def branch_name(value):
    policy.require(isinstance(value, str) and value.startswith("release-intent/")
                   and policy.DIGEST.fullmatch(value.removeprefix("release-intent/")),
                   "invalid intent branch")
    return value


class GithubIntentAPI:
    """Transport: get(path),
    pages(path, **query), post(path, json), put(path, json).
    All paths relative to the one repository. Errors propagate unchanged.
    """

    def __init__(self, transport, *, repository=PRODUCTION):
        policy.require(isinstance(repository,Repository),"invalid repository adapter")
        actual=getattr(transport,"repository",None)
        policy.require(not isinstance(actual,Repository) or actual==repository,"transport repository mismatch")
        self.repository=repository
        self.http = transport

    def protected_head(self):
        b = self.http.get("branches/v1")
        policy.require(b.get("name") == "v1" and b.get("protected") is True,
                       "v1 protection not established")
        return require_sha(b["commit"]["sha"])

    def read_branch(self, branch):
        branch_name(branch)
        # Successful complete matching-ref inventory establishes absence,
        # not a 404 which may also hide authorization failures.
        refs=self.http.pages("git/matching-refs/heads/"+branch)
        matches=[r for r in refs if r.get("ref")=="refs/heads/"+branch]
        policy.require(len(matches)<=1,"ambiguous intent ref")
        if not matches:
            return None
        ref=matches[0]
        policy.require(ref.get("ref") == "refs/heads/" + branch
                       and ref.get("object", {}).get("type") == "commit", "invalid intent ref")
        return require_sha(ref["object"]["sha"])

    def commit(self, sha):
        c = self.http.get("git/commits/" + require_sha(sha))
        policy.require(c.get("sha") == sha, "wrong commit identity")
        require_sha(c["tree"]["sha"])
        return c

    def tree(self, sha):
        t = self.http.get("git/trees/" + require_sha(sha))
        policy.require(t.get("sha") == sha and t.get("truncated") is False
                       and isinstance(t.get("tree"), list), "incomplete Git tree")
        rows = {}
        for e in t["tree"]:
            key = e["path"]
            policy.require(key and "/" not in key and key not in rows, "invalid tree entry")
            rows[key] = (e["mode"], e["type"], require_sha(e["sha"]))
        return rows

    def read_version(self, sha):
        entry = self.tree(self.commit(sha)["tree"]["sha"]).get("VERSION")
        policy.require(entry is not None and entry[:2] == ("100644", "blob"), "invalid VERSION entry")
        b = self.http.get("git/blobs/" + entry[2])
        policy.require(b.get("sha") == entry[2] and b.get("encoding") == "base64"
                       and type(b.get("size")) is int and 0 < b["size"] < 128, "invalid VERSION blob")
        raw = base64.b64decode("".join(b["content"].split()), validate=True)
        policy.require(len(raw) == b["size"], "invalid VERSION size")
        value = raw.decode("ascii").removesuffix("\n")
        core, rc = policy.parse_tag("v" + value)
        policy.require(not rc and raw == (policy.core_tag(core)[1:]+"\n").encode(),
                       "invalid VERSION contents")
        return value

    def verify_version_commit(self, base, candidate, version, *, branch=None):
        c = self.commit(candidate)
        parents = c.get("parents", [])
        if [p.get("sha") for p in parents] != ([base] if branch is None else [base,branch]):
            return False
        old = self.tree(self.commit(base)["tree"]["sha"])
        new = self.tree(c["tree"]["sha"])
        if old.get("VERSION", ())[:2] != ("100644", "blob") or new.get("VERSION", ())[:2] != ("100644", "blob"):
            return False
        old.pop("VERSION")
        new.pop("VERSION")
        return old == new and self.read_version(candidate) == version

    def create_version_branch(self, branch, source, version):
        branch_name(branch)
        core, rc = policy.parse_tag("v"+version)
        policy.require(not rc and self.protected_head() == source and self.read_branch(branch) is None,
                       "stale source or existing intent branch")
        base = self.commit(source)
        policy.require(self.tree(base["tree"]["sha"]).get("VERSION", ())[:2] == ("100644", "blob"),
                       "invalid base VERSION")
        blob = self.http.post("git/blobs", {"content": version+"\n", "encoding": "utf-8"})
        tree = self.http.post("git/trees", {"base_tree": base["tree"]["sha"], "tree": [
            {"path": "VERSION", "mode": "100644", "type": "blob", "sha": require_sha(blob["sha"])}]})
        commit = self.http.post("git/commits", {"message": "chore: prepare BoxWeave " + version,
                    "tree": require_sha(tree["sha"]), "parents": [source]})
        sha = require_sha(commit["sha"])
        policy.require(self.verify_version_commit(source, sha, version)
                       and self.protected_head() == source, "candidate version commit mismatch")
        self.http.post("git/refs", {"ref": "refs/heads/" + branch, "sha": sha})

    def read_pr(self, branch):
        branch_name(branch)
        found = self.http.pages("pulls", state="all", head=self.repository.name.split("/")[0]+":"+branch, base="v1")
        policy.require(len(found) <= 1, "ambiguous original version PR")
        if not found:
            return None
        number = found[0]["number"]
        policy.require(type(number) is int and number > 0, "invalid PR identity")
        p = self.http.get(f"pulls/{number}")
        head, base = p["head"], p["base"]
        key = branch.removeprefix("release-intent/")
        marker = "BoxWeave release intent: " + key
        policy.require(p.get("number") == number and p.get("body") == marker
                       and head["repo"]["full_name"] == self.repository.name and base["repo"]["full_name"] == self.repository.name,
                       "foreign version PR")
        return {"number": number, "head_ref": head["ref"], "head_sha": require_sha(head["sha"]),
                "base_ref": base["ref"], "base_sha": require_sha(base["sha"]), "repository": self.repository.name,
                "intent_id": key, "state": p["state"], "merged": p["merged"],
                "mergeable": p.get("mergeable"), "merge_state": p.get("mergeable_state"),
                "merge_commit_sha": p.get("merge_commit_sha")}

    def create_pr(self, branch, head, intent_id):
        branch_name(branch)
        policy.require(branch == "release-intent/" + intent_id and self.read_branch(branch) == head
                       and self.read_pr(branch) is None, "changed or existing version PR")
        self.http.post("pulls", {"title": "Prepare BoxWeave release version", "head": branch,
                                "base": "v1", "body": "BoxWeave release intent: "+intent_id,
                                "draft": False})

    def check_runs(self, head):
        return self.http.pages("commits/" + require_sha(head) + "/check-runs", collection="check_runs",
                               filter="all")

    def merge_pr(self, number, *, expected_head):
        policy.require(type(number) is int and number > 0, "invalid PR number")
        self.http.put(f"pulls/{number}/merge", {"sha": require_sha(expected_head), "merge_method": "merge"})
