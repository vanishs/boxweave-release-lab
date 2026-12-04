"""Protected lab-only prepared build using the shared release controllers.

This experiment reserves a single real original build, builds on both native
runner architectures, packages original archives, verifies them independently,
and persists the exact seal. It does not authorize release publication.
"""
import argparse
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time

import release_artifact_fetch as fetch
import release_build_claim as claims
import release_candidate as candidate
import release_intent as intent
import release_prepared_build as prepared
import release_seal_journal as seals
import release_version_plan as policy
from release_intent_github import GithubIntentAPI
from release_intent_http import Transport
from release_intent_remote_store import RemoteStore
from release_plan import load_json
from release_repository import Repository, isolated_config, require_plan
from v1_release_manifest import assemble

TARGET = Repository("vanishs/boxweave-release-lab", 1482746081, True)
UPSTREAM = "611bc787dc12c184593ff0b3392a5ee5b0e269ff"
PRIOR = {
    "4c2f3fadcb598d842b2d6541545e9b75f4e3c6d3644c0fe546c2a95835f283d8": "1.0.1",
    "35dc4c8fa34427a70c1d65b1c0f197a7eb7344c0a943435ff43cc8e55f0f29eb": "1.0.2",
}
WORKFLOW = TARGET.name + "/.github/workflows/isolated-prepared-candidate.yml@refs/heads/v1"
TAG = "v1.0.3"
JOBS = {"prepare": "prepare", "build": "candidate-build", "package": "candidate-package",
        "verify": "candidate-recover", "bind": "candidate-bind"}


def context(stage, root, env):
    policy.require(isolated_config(load_json((root / "isolated-repository.json").read_bytes())) == TARGET,
                   "not the designated lab")
    policy.require(env.get("GITHUB_ACTIONS") == "true"
                   and env.get("GITHUB_EVENT_NAME") == "workflow_dispatch"
                   and env.get("GITHUB_REPOSITORY") == TARGET.name
                   and env.get("GITHUB_REPOSITORY_ID") == str(TARGET.id)
                   and env.get("GITHUB_REF") == "refs/heads/v1"
                   and env.get("GITHUB_REF_PROTECTED") == "true"
                   and env.get("GITHUB_WORKFLOW_REF") == WORKFLOW
                   and env.get("GITHUB_JOB") == JOBS[stage]
                   and env.get("GITHUB_RUN_ATTEMPT") == "1",
                   "original protected lab invocation required")
    marker = load_json((root / "ISOLATED_PRODUCT_SOURCE.json").read_bytes())
    policy.require(marker.get("scope") == "ISOLATED_PRODUCT_SOURCE_IMPORT_ONLY"
                   and marker.get("upstream_commit") == UPSTREAM
                   and marker.get("imported_files") == 1853
                   and marker.get("publication") == "NOT_AUTHORIZED",
                   "verified imported product baseline required")


def prior_rows(data, *, fresh):
    rows = data["intents"]
    policy.require(set(PRIOR) <= set(rows) and len(rows) == len(PRIOR) + (0 if fresh else 1),
                   "unexpected original journal inventory; reconcile, never re-admit")
    for key, version in PRIOR.items():
        row = rows[key]
        intent.validate_intent(row)
        policy.require(row["state"] == "SOURCE_READY" and row["revision"] == 6
                       and row["plan"]["version"] == version,
                       "original preparation evidence changed")
    return {key: rows[key] for key in PRIOR}


def connection(token, *, write=False):
    transport = Transport(token, repository=TARGET)
    TARGET.verify(transport.get(""))
    if write:
        transport.require_write_access()
    return RemoteStore(transport, repository=TARGET), GithubIntentAPI(transport, repository=TARGET)


def prepare_candidate(store, api, root, env, budget=900):
    source = env["GITHUB_SHA"]
    policy.require(policy.git(root, "rev-parse", "HEAD").decode().strip() == source
                   and api.protected_head() == source
                   and api.read_version(source) == "1.0.2",
                   "fixture source or version changed")
    _, data = store.read()
    prior = prior_rows(data, fresh=True)
    version = TAG[1:]
    plan = {"status": "proposed", "inventory_scope": "authenticated",
            "candidate_source": source, "tag": TAG, "version": version,
            "binary_version": version, "channel": "stable", "version_change": True,
            "version_pr": {"base": "v1", "expected_base_sha": source,
                           "files": {"VERSION": version + "\n"}},
            "repository_identity": TARGET.plan_identity(),
            "isolated_prepared_candidate": True,
            "publication_authorized": False}
    row = intent.admit(store, plan, run_id=int(env["GITHUB_RUN_ID"]), actor=env["GITHUB_ACTOR"])
    deadline = time.monotonic() + budget
    while row["state"] != "SOURCE_READY":
        old = row
        row = intent.advance(store, api, row)
        policy.require(row["state"] != "BLOCKED", "original preparation blocked")
        if row == old:
            policy.require(time.monotonic() < deadline, "required check observation timed out")
            time.sleep(min(10, max(0, deadline - time.monotonic())))
    policy.require(api.protected_head() == row["merged_source"], "prepared head drifted")
    result = {"state": row["state"], "intent_id": row["intent_id"],
              "plan_sha256": row["plan_sha256"], "prepared_source": row["merged_source"],
              "tag": row["plan"]["tag"]}
    claim, new = claims.bind(store, result, int(env["GITHUB_RUN_ID"]), 1, source)
    policy.require(new and all(store.get(k) == v for k, v in prior.items()),
                   "build claim not newly reserved or original evidence changed")
    claims.write_outputs(result, claim, new)
    print(json.dumps({"scope": "ISOLATED_PREPARED_BUILD_RESERVED",
                      "claim": claim, "pr_number": row["pr_number"],
                      "repository": TARGET.plan_identity(), "publication": "NOT_AUTHORIZED"}, sort_keys=True))


def checked_claim(store, api, root, env):
    claim = claims.validate(load_json(env["BW_BUILD_CLAIM"]))
    prepared.validate_checkout(claim, root, env, repository=TARGET)
    _, data = store.read()
    prior_rows(data, fresh=False)
    row = store.get(claim["intent_id"])
    intent.validate_intent(row)
    require_plan(row["plan"], TARGET)
    policy.require(row["state"] == "SOURCE_READY"
                   and row["plan"].get("isolated_prepared_candidate") is True
                   and row["plan"].get("publication_authorized") is False
                   and row["candidate_build"] == claim
                   and row["plan"]["tag"] == TAG
                   and claim["dispatch_source"] == row["source"]
                   and api.protected_head() == claim["source"],
                   "durable isolated claim/source mismatch")
    return claim


def build_or_package(stage, api, claim, directory, arch, root):
    prepared.refuse_existing(api, claim, arch)
    directory.mkdir(mode=0o700)
    if stage == "build":
        policy.require(arch in ("amd64", "arm64"), "missing native architecture")
        name = f"boxweave-{claim['tag']}-linux-{arch}"
        # Go and the binary under test never receive API credentials.
        os.environ.pop("GH_TOKEN", None)
        os.environ.pop("GITHUB_TOKEN", None)
        prepared.build(claim["tag"][1:], claim["source"], arch, directory / name,
                       Path(os.environ["RUNNER_TEMP"]).resolve())
        subprocess.run(["go", "test", "-count=1", "./..."], check=True)
    else:
        policy.require(arch is None, "package has no architecture option")
        with tempfile.TemporaryDirectory(prefix="isolated-original-arch-") as tmp:
            for architecture in ("amd64", "arm64"):
                d = Path(tmp) / architecture
                proof = fetch.acquire_arch(api, claim, architecture, d, repository=TARGET)
                name = f"boxweave-{claim['tag']}-linux-{architecture}"
                (directory / name).write_bytes((d / name).read_bytes())
                policy.require(candidate.file_hash(directory / name, candidate.MAX_BINARY)
                               == proof["binary"]["sha256"], "original architecture copy mismatch")
        assemble(directory, claim["tag"], claim["source"], root / "install.sh")
        candidate.asset_identity(directory, claim["tag"], claim["source"], root)
    print("ISOLATED_PREPARED_CANDIDATE", stage, claim["source"], claim["tag"], flush=True)


def verify_candidate(api, claim, root, directory, output):
    seal = fetch.acquire_prepared(api, claim, root, directory, repository=TARGET)
    digest = policy.fingerprint(seal)
    with output.open("x", encoding="utf-8") as f:
        json.dump(seal, f, sort_keys=True)
    with Path(os.environ["GITHUB_OUTPUT"]).open("a", encoding="utf-8") as f:
        f.write("sha256=" + digest + "\n")
    print(json.dumps({"scope": "ISOLATED_ORIGINAL_CANDIDATE_VERIFIED", "claim": claim,
                      "seal_sha256": digest, "artifact_id": seal["original"]["artifact_id"],
                      "architecture_artifact_ids": {arch: proof["artifact_id"]
                          for arch, proof in seal["architecture_origins"].items()},
                      "native_acceptance": "NOT_RUN", "publication": "NOT_AUTHORIZED"}, sort_keys=True))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("stage", choices=JOBS)
    parser.add_argument("--arch", choices=("amd64", "arm64"))
    parser.add_argument("--directory", type=Path)
    parser.add_argument("--seal", type=Path)
    args = parser.parse_args()
    env, root = os.environ, Path.cwd()
    context(args.stage, root, env)
    store, intent_api = connection(env["GH_TOKEN"], write=args.stage in ("prepare", "bind"))
    if args.stage == "prepare":
        prepare_candidate(store, intent_api, root, env)
        return
    claim = checked_claim(store, intent_api, root, env)
    if args.stage == "bind":
        row = seals.bind(store, claim, env["BW_CANDIDATE_SEAL_SHA256"])
        print(json.dumps({"scope": "ISOLATED_ORIGINAL_SEAL_BOUND", "intent_id": row["intent_id"],
                          "revision": row["revision"], "claim": row["candidate_build"],
                          "seal_sha256": row["candidate_seal_sha256"],
                          "native_acceptance": "NOT_RUN", "publication": "NOT_AUTHORIZED"}, sort_keys=True))
        return
    api = fetch.Actions(env["GH_TOKEN"], repository=TARGET)
    policy.require(args.directory is not None, "missing isolated output directory")
    if args.stage == "verify":
        policy.require(args.seal is not None, "missing seal output")
        verify_candidate(api, claim, root, args.directory, args.seal)
    else:
        build_or_package(args.stage, api, claim, args.directory, args.arch, root)


if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError, RuntimeError, KeyError, TypeError, subprocess.SubprocessError) as exc:
        raise SystemExit("ISOLATED_CANDIDATE_BLOCKED: " +
                         (str(exc)[:200] if isinstance(exc, ValueError) else type(exc).__name__)) from None
