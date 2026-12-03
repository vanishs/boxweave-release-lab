"""Remote journal model using non-force Git ref updates.

A dedicated journal branch must be provisioned in an approved repository and
all writers serialized by the trusted orchestration workflow. CAS alone cannot
serialize external effects between readers of the same pending revision.
No remote branch is initialized by this module.
"""
from __future__ import annotations

import base64
import copy
import json

import release_intent as intent
import release_version_plan as policy
from release_intent_github import require_sha
from release_repository import PRODUCTION, Repository, require_plan

REF = "refs/heads/release-intent-journal"
REF_PATH = "git/ref/heads/release-intent-journal"
MAX_JOURNAL = 4 * 1024 * 1024


def validate_journal(data):
    policy.require(isinstance(data, dict) and data.get("format") == 1
                   and isinstance(data.get("intents"), dict), "invalid remote journal")
    seen = set()
    for key, row in data["intents"].items():
        intent.validate_intent(row)
        policy.require(key == row["intent_id"], "journal identity mismatch")
        tag = row["plan"].get("tag")
        if tag is not None and row["state"]!="RETIRED":
            policy.require(tag not in seen, "duplicate tag reservation")
            seen.add(tag)
        lineage=row["plan"].get("retired_predecessors",[])
        policy.require(isinstance(lineage,list) and lineage==sorted(set(lineage)),
                       "invalid retired lineage")
        for predecessor in lineage:
            older=data["intents"].get(predecessor)
            policy.require(predecessor!=key and older is not None and older["state"]=="RETIRED"
                           and older["plan"].get("tag")==tag,
                           "retired predecessor missing or changed")
    return data


class RemoteStore:
    """GitHub adapter protocol; caller supplies transport and exclusive writer.

    The branch holds exactly journal.json. Read back commits and do not force
    push. Lost reply to a write is reconciled by reading the original journal
    before any new advance. If competing writers exist, stop and investigate.
    """
    def __init__(self, transport, *, repository=PRODUCTION):
        policy.require(isinstance(repository,Repository),"invalid journal repository")
        actual=getattr(transport,"repository",None)
        policy.require(not isinstance(actual,Repository) or actual==repository,"journal transport repository mismatch")
        self.repository=repository
        self.http = transport

    def checked(self,data):
        validate_journal(data)
        for row in data["intents"].values():
            require_plan(row["plan"],self.repository)
        return data

    def read(self):
        ref = self.http.get(REF_PATH)
        policy.require(ref.get("ref") == REF and ref.get("object", {}).get("type") == "commit",
                       "invalid journal ref")
        head = require_sha(ref["object"]["sha"])
        commit = self.http.get("git/commits/"+head)
        policy.require(commit.get("sha") == head, "wrong journal commit")
        tree_sha = require_sha(commit["tree"]["sha"])
        tree = self.http.get("git/trees/"+tree_sha)
        policy.require(tree.get("sha") == tree_sha and tree.get("truncated") is False
                       and len(tree.get("tree", [])) == 1, "invalid journal tree")
        entry = tree["tree"][0]
        policy.require(entry.get("path") == "journal.json" and entry.get("mode") == "100644"
                       and entry.get("type") == "blob", "invalid journal entry")
        sha = require_sha(entry["sha"])
        blob = self.http.get("git/blobs/"+sha)
        policy.require(blob.get("sha") == sha and blob.get("encoding") == "base64"
                       and type(blob.get("size")) is int and 0 < blob["size"] <= MAX_JOURNAL,
                       "invalid journal blob")
        raw = base64.b64decode("".join(blob["content"].split()), validate=True)
        policy.require(len(raw) == blob["size"], "journal size mismatch")
        from release_plan import load_json
        return head, self.checked(load_json(raw))

    def replace(self, parent, data):
        self.checked(data)
        raw = policy.json_bytes(data)
        policy.require(len(raw) <= MAX_JOURNAL, "journal size limit reached; archive explicitly")
        # Fast-forward update: sibling updates from the same parent cannot both win.
        blob = self.http.post("git/blobs", {"content": raw.decode("utf-8"), "encoding": "utf-8"})
        tree = self.http.post("git/trees", {"tree": [{"path": "journal.json", "mode": "100644",
                    "type": "blob", "sha": require_sha(blob["sha"])}]})
        commit = self.http.post("git/commits", {"message": "Record BoxWeave release intent",
                    "tree": require_sha(tree["sha"]), "parents": [require_sha(parent)]})
        sha = require_sha(commit["sha"])
        self.http.patch("git/refs/heads/release-intent-journal", {"sha": sha, "force": False})
        observed, current = self.read()
        policy.require(observed == sha and policy.json_bytes(current) == raw,
                       "journal write readback mismatch")

    def get(self, key):
        return self.read()[1]["intents"].get(key)

    def reserved_tags(self):
        return sorted(row["plan"]["tag"] for row in self.read()[1]["intents"].values()
                      if "tag" in row["plan"] and row["state"]!="RETIRED")

    def create_or_get(self, row):
        intent.validate_intent(row)
        require_plan(row["plan"],self.repository)
        parent, data = self.read()
        key, tag = row["intent_id"], row["plan"].get("tag")
        for old in data["intents"].values():
            if old["intent_id"] == key or (tag is not None and old["plan"].get("tag") == tag and old["state"]!="RETIRED"):
                return old
        predecessors=sorted((x for x in data["intents"].values()
                             if x["state"]=="RETIRED" and x["plan"].get("tag")==tag),
                            key=lambda x:x["intent_id"])
        policy.require(row["plan"].get("retired_predecessors",[])==
                       [x["intent_id"] for x in predecessors],"retired reservation lineage missing")
        updated = copy.deepcopy(data)
        updated["intents"][key] = row
        self.replace(parent, updated)
        return row

    def cas(self, key, revision, row):
        intent.validate_intent(row)
        policy.require(row["intent_id"] == key and row["revision"] == revision+1, "invalid journal transition")
        parent, data = self.read()
        old = data["intents"].get(key)
        policy.require(old is not None and old["revision"] == revision, "stale revision")
        intent.validate_successor(old,row)
        updated = copy.deepcopy(data)
        updated["intents"][key] = row
        self.replace(parent, updated)
