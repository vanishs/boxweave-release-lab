"""Exact two-file metadata PR adapter for post-publication closeout."""
from __future__ import annotations

import base64
import urllib.request

import release_closeout as closeout
import release_publication as publication
import release_publication_http as http
import release_version_plan as policy
from release_intent_github import GithubIntentAPI, branch_name, require_sha
from release_plan import NoRedirect
from release_repository import PRODUCTION, Repository


class CloseoutAPI(GithubIntentAPI):
    def __init__(self, transport, publisher, *, repository=PRODUCTION):
        super().__init__(transport,repository=repository)
        actual=getattr(publisher,"repository",None)
        policy.require(not isinstance(actual,Repository) or actual==repository,"closeout publisher repository mismatch")
        self.publisher = publisher
        self.verified_receipt = None

    def verify_publication(self,row):
        value=publication.validate_capsule(row,repository=self.repository)
        identity=policy.fingerprint(row["publication_receipt"])
        if self.verified_receipt==identity:
            return
        release=self.publisher.find_release(value["tag"])
        policy.require(release is not None and release.get("draft") is False,"published release absent")
        policy.require(publication.readback(self.publisher,row,value,release)==row["publication_receipt"],
                       "published bytes no longer match original receipt")
        self.verified_receipt=identity

    def latest_id(self):
        return self.publisher.latest_id()

    def is_ancestor(self,base,head):
        require_sha(base)
        require_sha(head)
        result=self.http.get("compare/"+base+"..."+head)
        return (result.get("status") in ("ahead","identical")
                and result.get("merge_base_commit",{}).get("sha")==base
                and result.get("base_commit",{}).get("sha")==base)

    def read_files(self,sha):
        entries=self.tree(self.commit(sha)["tree"]["sha"])
        result={}
        for name in (closeout.SELECTOR,closeout.CURRENT):
            entry=entries.get(name)
            if entry is None:
                policy.require(name==closeout.CURRENT,"missing selector")
                result[name]=None
                continue
            policy.require(entry[:2]==("100644","blob"),"metadata is not a regular file")
            b=self.http.get("git/blobs/"+entry[2])
            policy.require(b.get("sha")==entry[2] and b.get("encoding")=="base64"
                           and type(b.get("size")) is int and 0<b["size"]<=65536,"invalid metadata blob")
            raw=base64.b64decode("".join(b["content"].split()),validate=True)
            policy.require(len(raw)==b["size"],"metadata blob size mismatch")
            result[name]=raw.decode("utf-8")
        return result

    def public_files(self):
        result={}
        opener=urllib.request.build_opener(NoRedirect)
        for name in (closeout.SELECTOR,closeout.CURRENT):
            request=urllib.request.Request("https://raw.githubusercontent.com/"+self.repository.name+"/v1/"+name,
                                           headers={"Cache-Control":"no-cache","User-Agent":"boxweave-release-closeout"})
            with opener.open(request,timeout=30) as response:
                raw=response.read(65537)
            policy.require(0<len(raw)<=65536,"public metadata outside bound")
            result[name]=raw.decode("utf-8")
        return result

    def verify_commit(self,base,sha,files,branch=None):
        require_sha(base)
        require_sha(sha)
        c=self.commit(sha)
        parents=[p["sha"] for p in c.get("parents",[])]
        if parents!=([base] if branch is None else [base,branch]):
            return False
        before=self.tree(self.commit(base)["tree"]["sha"])
        after=self.tree(c["tree"]["sha"])
        for name in (closeout.SELECTOR,closeout.CURRENT):
            before.pop(name,None)
            after.pop(name,None)
        return before==after and self.read_files(sha)==files

    def create_branch(self,spec):
        branch=branch_name(spec["branch"])
        base=require_sha(spec["base"])
        policy.require(self.protected_head()==base and self.read_branch(branch) is None,
                       "metadata base changed or branch exists")
        policy.require(set(spec["files"])=={closeout.SELECTOR,closeout.CURRENT},"invalid metadata file set")
        changes=[]
        for name,data in sorted(spec["files"].items()):
            policy.require(isinstance(data,str) and 0<len(data.encode())<=65536,"invalid metadata contents")
            blob=self.http.post("git/blobs",{"content":data,"encoding":"utf-8"})
            changes.append({"path":name,"mode":"100644","type":"blob","sha":require_sha(blob["sha"])})
        tree=self.http.post("git/trees",{"base_tree":self.commit(base)["tree"]["sha"],"tree":changes})
        c=self.http.post("git/commits",{"message":"docs: reconcile verified stable distribution",
                                        "tree":require_sha(tree["sha"]),"parents":[base]})
        sha=require_sha(c["sha"])
        policy.require(self.verify_commit(base,sha,spec["files"]) and self.protected_head()==base,
                       "metadata branch differs from exact plan")
        self.http.post("git/refs",{"ref":"refs/heads/"+branch,"sha":sha})

    def create_pr(self,spec):
        branch=branch_name(spec["branch"])
        policy.require(self.protected_head()==spec["base"] and self.read_branch(branch)==spec["branch_sha"]
                       and self.read_pr(branch) is None and self.verify_commit(spec["base"],spec["branch_sha"],spec["files"]),
                       "metadata PR precondition changed")
        self.http.post("pulls",{"title":"Reconcile verified stable distribution metadata",
                                "head":branch,"base":"v1","body":"BoxWeave release intent: "+spec["key"],"draft":False})
