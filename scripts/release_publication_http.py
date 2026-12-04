"""Bounded, repository-scoped publication transport.

No automatic retry of writes, no public edits, no force updates.
The caller owns the durable journal, exclusive writer and approval boundary.
"""
from __future__ import annotations

import re
import subprocess
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

import release_candidate as candidate
import release_publication as publication
import release_version_plan as policy
from release_plan import API, REPO, MAX_RESPONSE, NoRedirect, load_json
from release_repository import PRODUCTION, Repository

NUMBER = r"[1-9][0-9]*"
TAG = r"v1\.[0-9]+\.[0-9]+(?:-rc\.[1-9][0-9]*)?"
SHA = r"[a-f0-9]{40}"
READ = re.compile(r"(?:branches/v1|releases(?:/latest|/tags/"+TAG+r"|/"+NUMBER+r"|/assets/"+NUMBER+r")?|git/matching-refs/tags/"+TAG+r"|git/ref/tags/"+TAG+r"|commits/"+SHA+r"/pulls|pulls/"+NUMBER+r")")
REDIRECT_HOSTS = {"release-assets.githubusercontent.com", "objects.githubusercontent.com",
                  "github-releases.githubusercontent.com", "github.com"}
UPLOAD = "https://uploads.github.com/repos/"+REPO+"/releases/"


class HttpFailure(RuntimeError):
    def __init__(self, method, status):
        self.status = status
        super().__init__(f"Release {method} HTTP {status}; outcome not assumed")


class HTTP:
    def __init__(self, token=None, *, repository=PRODUCTION):
        policy.require(isinstance(repository,Repository),"invalid publication repository")
        self.repository=repository
        self.api=repository.api
        self.upload_base="https://uploads.github.com/repos/"+repository.name+"/releases/"
        policy.require(token is None or (isinstance(token,str) and token and not any(c.isspace() for c in token)),
                       "invalid publication credential")
        self.token=token
        self.opener=urllib.request.build_opener(NoRedirect)

    def _read(self, url, method, payload, auth, limit, accept, redirect, content_type):
        headers={"Accept":accept,"User-Agent":"boxweave-release-publication","X-GitHub-Api-Version":"2022-11-28"}
        if auth:
            policy.require(bool(self.token),"write/read credential unavailable")
            headers["Authorization"]="Bearer "+self.token
        if payload is not None:
            headers["Content-Type"]=content_type
        req=urllib.request.Request(url,data=payload,headers=headers,method=method)
        try:
            # Only GET requests may wait and retry a confirmed rate limit.
            # A generic 403 is never retried or interpreted as absence.
            hops=0
            retries=0
            deadline=time.monotonic()+180
            while hops<4:
                try:
                    with self.opener.open(req,timeout=120) as response:
                        raw=response.read(limit+1)
                    policy.require(len(raw)<=limit,"release response exceeds bound")
                    return raw
                except urllib.error.HTTPError as error:
                    status=error.code
                    response_headers=error.headers or {}
                    target=response_headers.get("Location","")
                    remaining=response_headers.get("X-RateLimit-Remaining","")
                    reset=response_headers.get("X-RateLimit-Reset","")
                    retry_after=response_headers.get("Retry-After","")
                    error.close()
                    if status in (403,429):
                        # Numeric response headers only; never log tokens, body or signed URLs.
                        safe=lambda x: x if isinstance(x,str) and x.isascii() and x.isdecimal() and len(x)<=12 else "unknown"
                        print("RELEASE_API_LIMIT", "status="+str(status),
                              "authenticated="+str(auth), "remaining="+safe(remaining),
                              "reset="+safe(reset), "retry_after="+safe(retry_after),flush=True)
                        delay=None
                        if safe(retry_after)!="unknown":
                            delay=max(1,int(retry_after))
                        if remaining=="0" and safe(reset)!="unknown":
                            until_reset=max(1,int(reset)-int(time.time())+2)
                            delay=max(delay or 0,until_reset)
                        if status==429 and delay is None:
                            delay=60
                        if (method=="GET" and req.get_method()=="GET" and
                                urllib.parse.urlsplit(req.full_url).hostname=="api.github.com"
                                and retries<2 and delay is not None
                                and delay<=deadline-time.monotonic()):
                            retries+=1
                            print("RELEASE_READ_RATE_LIMIT_WAIT",delay,flush=True)
                            time.sleep(delay)
                            continue
                    if not (redirect and method=="GET" and status in (301,302,303,307,308)):
                        raise HttpFailure(method,status) from None
                    hops+=1
                    parsed=urllib.parse.urlsplit(target)
                    policy.require(parsed.scheme=="https" and parsed.hostname in REDIRECT_HOSTS
                                   and parsed.port in (None,443) and not parsed.username and not parsed.password,
                                   "unexpected asset download redirect")
                    # Signed download: no credentials or API headers are forwarded.
                    req=urllib.request.Request(target,headers={"User-Agent":"boxweave-release-publication"},method="GET")
            raise ValueError("too many asset redirects")
        except (urllib.error.URLError, OSError):
            raise RuntimeError("release transport outcome unverified") from None

    def json(self,path,method="GET",data=None,query=None,public=False):
        allowed=(method=="GET" and (path=="" or READ.fullmatch(path)) or
                 method=="POST" and path in ("git/refs","releases") or
                 method=="PATCH" and re.fullmatch(r"releases/"+NUMBER,path) or
                 method=="DELETE" and re.fullmatch(r"releases/assets/"+NUMBER,path))
        policy.require(allowed and (not public or method=="GET"),"unsupported release endpoint")
        url=self.api+path if path else self.api.rstrip("/")
        if query:
            url+="?"+urllib.parse.urlencode(query)
        payload=None if data is None else policy.json_bytes(data)
        policy.require(payload is None or len(payload)<=MAX_RESPONSE,"oversized release request")
        raw=self._read(url,method,payload,not public,MAX_RESPONSE,"application/vnd.github+json",False,"application/json")
        if method=="DELETE":
            policy.require(raw==b"","unexpected delete response")
            return None
        return load_json(raw)

    def pages(self,path,public=False):
        result=[]
        for page in range(1,101):
            rows=self.json(path,query={"per_page":100,"page":page},public=public)
            policy.require(type(rows) is list and len(rows)<=100,"invalid release page")
            result.extend(rows)
            if len(rows)<100:
                return result
        raise ValueError("incomplete release inventory")

    def asset(self,aid,limit):
        policy.require(candidate.positive(aid) and candidate.positive(limit) and limit<=candidate.MAX_BINARY,
                       "invalid asset read")
        return self._read(self.api+f"releases/assets/{aid}","GET",None,True,limit,
                          "application/octet-stream",True,"application/octet-stream")

    def public_asset(self,tag,name):
        policy.parse_tag(tag)
        limit=candidate.candidate_files(tag).get(name)
        policy.require(limit is not None,"unexpected public asset")
        url=f"https://github.com/{self.repository.name}/releases/download/{tag}/{name}"
        return self._read(url,"GET",None,False,limit,"application/octet-stream",True,"application/octet-stream")

    def upload(self,rid,path,limit):
        policy.require(candidate.positive(rid),"invalid draft release ID")
        candidate.file_hash(path,limit)
        raw=path.read_bytes()
        policy.require(0<len(raw)<=limit,"invalid upload bytes")
        url=self.upload_base+str(rid)+"/assets?"+urllib.parse.urlencode({"name":path.name})
        reply=self._read(url,"POST",raw,True,MAX_RESPONSE,"application/vnd.github+json",False,"application/octet-stream")
        return load_json(reply)


def verified_pr_delta(http,root,base,source):
    """Use actual first-parent commits, not title regexes or guessed PR numbers."""
    policy.require(policy.SHA.fullmatch(base) and policy.SHA.fullmatch(source),"invalid PR delta source")
    policy.require(subprocess.run(["git","-C",str(root),"merge-base","--is-ancestor",base,source],
                                  capture_output=True,timeout=30).returncode==0,"stable baseline not ancestor")
    commits=policy.git(root,"rev-list","--first-parent",base+".."+source).decode().splitlines()
    policy.require(len(commits)<=1000 and all(policy.SHA.fullmatch(x) for x in commits),"PR delta too large; review explicitly")
    result={}
    for sha in commits:
        for pr in http.pages("commits/"+sha+"/pulls"):
            if pr.get("merge_commit_sha")!=sha or not pr.get("merged_at"):
                continue
            number=pr.get("number")
            policy.require(candidate.positive(number),"invalid associated PR")
            detail=http.json("pulls/"+str(number))
            policy.require(detail.get("number")==number and detail.get("merged") is True
                           and detail.get("merge_commit_sha")==sha and detail.get("base",{}).get("ref")=="v1"
                           and detail["base"].get("repo",{}).get("full_name")==REPO,
                           "associated PR provenance mismatch")
            result[number]={"number":number,"title":detail["title"],"base_ref":"v1",
                            "merged":True,"merge_commit_sha":sha}
    policy.require(len(result)<=200,"too many PR notes; review explicitly")
    return sorted(result.values(),key=lambda x:x["number"])


class Publisher:
    def __init__(self,http,approval,verify_candidate,*,installation_proof=None,repository=PRODUCTION):
        policy.require(isinstance(repository,Repository),"invalid publisher repository")
        policy.require(not isinstance(getattr(http,"repository",None),Repository) or http.repository==repository,
                       "publisher transport repository mismatch")
        self.repository=repository
        self.http=http
        self.approval=approval
        self.verify_candidate=verify_candidate
        self.installation_proof=installation_proof

    def require_authorized(self,approval):
        policy.require(self.approval is not None and approval==self.approval,"publication authorization missing or changed")
        if self.installation_proof is not None:
            from release_intent_http import Transport
            proof=self.installation_proof
            policy.require(isinstance(proof,Transport) and proof.repository==self.repository
                           and proof._token==self.http.token,"publication credential mismatch")
            proof.require_installation_proof()
            return
        policy.require(not self.repository.isolated,"isolated publication requires scoped installation proof")
        repo=self.http.json("")
        policy.require(repo.get("id")==candidate.REPO_ID and repo.get("full_name")==REPO
                       and repo.get("permissions",{}).get("push") is True,"publication repo write access unverified")

    def verify_accepted_candidate(self,report,directory,root):
        self.verify_candidate(report,directory,root)

    def protected_head(self):
        branch=self.http.json("branches/v1")
        sha=branch.get("commit",{}).get("sha","")
        policy.require(branch.get("name")=="v1" and branch.get("protected") is True and policy.SHA.fullmatch(sha),
                       "protected head not established")
        return sha

    def find_release(self,tag):
        policy.parse_tag(tag)
        matches=[r for r in self.http.pages("releases") if r.get("tag_name")==tag]
        policy.require(len(matches)<=1,"ambiguous release inventory")
        return matches[0] if matches else None

    def _tag(self,tag,public):
        policy.parse_tag(tag)
        rows=self.http.pages("git/matching-refs/tags/"+tag,public=public)
        # Prefix matches include RC variants; exact ref only.
        matches=[r for r in rows if r.get("ref")=="refs/tags/"+tag]
        policy.require(len(matches)<=1,"ambiguous tag ref")
        if not matches:
            return None
        obj=matches[0].get("object",{})
        policy.require(obj.get("type")=="commit" and policy.SHA.fullmatch(obj.get("sha","")),"non-direct release tag")
        return obj["sha"]

    def read_tag(self,tag): return self._tag(tag,False)
    def public_tag(self,tag): return self._tag(tag,True)

    def latest_id(self):
        if self.repository.isolated:
            # No invented historical release: establish absence through two complete inventories.
            auth_rows=self.http.pages("releases")
            public_rows=self.http.pages("releases",public=True)
            auth_visible=[r for r in auth_rows if r.get("draft") is False]
            if not auth_visible and not public_rows:
                policy.require(all(r.get("draft") is True for r in auth_rows),
                               "ambiguous isolated release inventory")
                return 0
        auth=self.http.json("releases/latest")
        pub=self.http.json("releases/latest",public=True)
        policy.require(candidate.positive(pub.get("id")) and pub.get("id")==auth.get("id")
                       and pub.get("draft") is False and pub.get("prerelease") is False,
                       "Latest readback disagreement")
        return pub["id"]

    def public_release(self,tag):
        policy.parse_tag(tag)
        return self.http.json("releases/tags/"+tag,public=True)

    def public_bytes(self,tag,name): return self.http.public_asset(tag,name)
    def asset_bytes(self,aid): return self.http.asset(aid,candidate.MAX_BINARY)

    def create_tag(self,tag,source):
        self.require_authorized(self.approval)
        policy.parse_tag(tag)
        policy.require(policy.SHA.fullmatch(source) and self.protected_head()==source
                       and self.find_release(tag) is None and self.read_tag(tag) is None,"tag creation precondition changed")
        self.http.json("git/refs","POST",{"ref":"refs/tags/"+tag,"sha":source})

    def create_draft(self,tag,source,body,prerelease):
        self.require_authorized(self.approval)
        _,rc=policy.parse_tag(tag)
        policy.require(prerelease is bool(rc) and self.protected_head()==source
                       and self.read_tag(tag)==source and self.find_release(tag) is None,"draft creation precondition changed")
        self.http.json("releases","POST",{"tag_name":tag,"target_commitish":source,"name":"BoxWeave "+tag,
                                         "body":body,"draft":True,"prerelease":prerelease,"make_latest":"false"})

    def bind(self,value,rid):
        self.value=value
        self.rid=rid

    def _draft(self,rid):
        self.require_authorized(self.approval)
        policy.require(rid==self.rid and candidate.positive(rid),"foreign draft ID")
        value=self.value
        policy.require(self.protected_head()==value["source"] and self.read_tag(value["tag"])==value["source"]
                       and self.latest_id()==value["previous_latest_id"],"draft mutation precondition changed")
        return publication.inventory(self.http.json("releases/"+str(rid)),value,draft=True,known_id=rid,
                                     tag_source=self.read_tag(value["tag"]))

    def delete_starter(self,rid,aid):
        inv=self._draft(rid)
        policy.require(sum(a["id"]==aid and a.get("state")=="starter" and a.get("size")==0 for a in inv.values())==1,
                       "not an exact empty starter")
        self.http.json("releases/assets/"+str(aid),"DELETE")

    def upload(self,rid,path):
        inv=self._draft(rid)
        value=self.value
        policy.require(path.name in value["files"] and path.name not in inv,"foreign or occupied upload")
        expected=value["files"][path.name]
        policy.require(path.stat().st_size==expected["size"] and candidate.file_hash(path,expected["size"])==expected["sha256"],
                       "upload bytes changed")
        self.http.upload(rid,path,expected["size"])

    def publish_draft(self,rid,make_latest):
        inv=self._draft(rid)
        policy.require(make_latest is (not self.value["prerelease"]) and set(inv)==set(self.value["files"]),
                       "visibility precondition changed")
        publication.verify_assets(self,inv,self.value)
        # Re-read after the potentially long byte downloads, before PATCH.
        latest=self._draft(rid)
        policy.require(latest==inv,"draft changed during final asset verification")
        self.http.json("releases/"+str(rid),"PATCH",{"draft":False,"make_latest":"true" if make_latest else "false"})
