"""Build/package only the exact prepared source, within the reserved attempt.

The original build helper provides native architecture, CGO and SQLite smoke.
This entrypoint has no write credentials or publication API.
"""
from __future__ import annotations

import argparse
import os
from pathlib import Path
import subprocess

import release_build_claim as claims
import release_artifact_fetch as fetch
import release_version_plan as policy
from release_plan import Github, load_json
from release_repository import PRODUCTION
from ci_candidate_build import build
from v1_release_manifest import assemble
from v1_stable_gate import verify_candidate_assets


def validate_checkout(claim,root,env,*,repository=PRODUCTION):
    claims.build_context(claim,env,repository=repository)
    policy.require(policy.git(root,"rev-parse","HEAD").decode().strip()==claim["source"],
                   "prepared build checkout mismatch")
    core,_=policy.parse_tag(claim["tag"])
    policy.require((root/"VERSION").read_text().strip()==policy.core_tag(core)[1:],
                   "prepared VERSION mismatch")


def refuse_existing(api,claim,arch):
    arts=fetch.rows(api.get(f"actions/runs/{claim['run_id']}/artifacts?per_page=100"),"artifacts")
    policy.require(not any(a.get("name")==claims.artifact_name(claim,arch) for a in arts),
                   "original artifact already exists; acquire instead of rebuilding")


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("stage",choices=("build","package"))
    p.add_argument("--arch",choices=("amd64","arm64"))
    p.add_argument("--directory",type=Path,required=True)
    a=p.parse_args()
    try:
        root=Path.cwd()
        claim=claims.validate(load_json(os.environ.get("BW_BUILD_CLAIM","")))
        validate_checkout(claim,root,os.environ)
        token=os.environ.get("GH_TOKEN")
        Github(token).require_protected_head(claim["source"])
        api=fetch.Actions(token)
        refuse_existing(api,claim,a.arch)
        a.directory.mkdir(mode=0o700)
        if a.stage=="build":
            policy.require(a.arch,"missing build architecture")
            name=f"boxweave-{claim['tag']}-linux-{a.arch}"
            # Do not expose the API credential to Go or test subprocesses.
            os.environ.pop("GH_TOKEN",None)
            os.environ.pop("GITHUB_TOKEN",None)
            build(claim["tag"][1:],claim["source"],a.arch,a.directory/name,
                  Path(os.environ["RUNNER_TEMP"]).resolve())
            subprocess.run(["go","test","-count=1","./..."],check=True)
        else:
            policy.require(a.arch is None,"package has no architecture option")
            import tempfile
            with tempfile.TemporaryDirectory(prefix="boxweave-arch-inputs-") as tmp:
                for arch in ("amd64","arm64"):
                    d=Path(tmp)/arch
                    original=fetch.acquire_arch(api,claim,arch,d)
                    name=f"boxweave-{claim['tag']}-linux-{arch}"
                    (a.directory/name).write_bytes((d/name).read_bytes())
                    policy.require(fetch.candidate.file_hash(a.directory/name,fetch.candidate.MAX_BINARY)
                                   ==original["binary"]["sha256"],"package copy differs from original")
            assemble(a.directory,claim["tag"],claim["source"],root/"install.sh")
            verify_candidate_assets(a.directory,claim["tag"],claim["source"],root)
        print("PREPARED_CANDIDATE",a.stage,claim["source"],claim["tag"])
    except (ValueError,OSError,RuntimeError,KeyError,TypeError,subprocess.SubprocessError) as exc:
        raise SystemExit(str(exc))


if __name__=="__main__":
    main()
