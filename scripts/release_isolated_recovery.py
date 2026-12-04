"""Lab-only, process-separated lost-result acceptance of the original controller.

Each phase permits exactly one new remote effect (or none in finish).
After the effect returns from GitHub, discard its result before the
controller can commit the next state. Subsequent processes must reconcile
the original effect without replay. This is an induced lost result, not
a real GitHub transport outage or publication test.
"""
import argparse
import json
import os
from pathlib import Path
import time

import release_intent as intent
import release_version_plan as policy
from release_plan import load_json
from release_repository import isolated_config, require_plan
from release_intent_http import Transport
from release_intent_github import GithubIntentAPI
from release_intent_remote_store import RemoteStore
from release_isolated_experiment import context

PRIOR = "4c2f3fadcb598d842b2d6541545e9b75f4e3c6d3644c0fe546c2a95835f283d8"
PRIOR_SOURCE = "071f143cdf57a4ce0502f36dc603fb510bb240a4"
PHASES = {
    "branch": ("PLANNED", 0, "BRANCH_PENDING", 1),
    "pr": ("BRANCH_PENDING", 1, "PR_PENDING", 3),
    "merge": ("PR_PENDING", 3, "MERGE_PENDING", 5),
    "finish": ("MERGE_PENDING", 5, "SOURCE_READY", 6),
}
HISTORY = ["BRANCH_PENDING", "BRANCH_READY", "PR_PENDING",
           "PR_READY", "MERGE_PENDING", "SOURCE_READY"]


class LostResult(RuntimeError):
    pass


class EffectGuard:
    def __init__(self, api, phase):
        self.api = api
        self.phase = phase
        self.calls = []

    def __getattr__(self, name):
        return getattr(self.api, name)

    def effect(self, phase, method, *args, **kwargs):
        policy.require(phase == self.phase and not self.calls,
                       "unexpected mutation or replay in recovery phase")
        self.calls.append(phase)
        getattr(self.api, method)(*args, **kwargs)
        # The real operation has returned. The controller never sees its
        # result or advances its pending durable state in this process.
        raise LostResult(phase)

    def create_version_branch(self, *args, **kwargs):
        self.effect("branch", "create_version_branch", *args, **kwargs)

    def create_pr(self, *args, **kwargs):
        self.effect("pr", "create_pr", *args, **kwargs)

    def merge_pr(self, *args, **kwargs):
        self.effect("merge", "merge_pr", *args, **kwargs)


def run_phase(store, api, row, phase, budget=900):
    start, rev, pending, pending_rev = PHASES[phase]
    policy.require((row["state"], row["revision"]) == (start, rev),
                   "unexpected original phase; diagnose/resume, do not replay")
    guard = EffectGuard(api, phase)
    deadline = time.monotonic() + budget
    while True:
        before = row
        try:
            row = intent.advance(store, guard, row)
        except LostResult as exc:
            policy.require(str(exc) == phase and guard.calls == [phase]
                           and (before["state"], before["revision"]) == (pending, pending_rev)
                           and store.get(before["intent_id"]) == before,
                           "lost result did not preserve the original pending revision")
            branch = api.read_branch(before["branch"])
            policy.require(isinstance(branch, str) and policy.SHA.fullmatch(branch)
                           and api.verify_version_commit(before["source"], branch,
                                                         before["plan"]["version"]),
                           "original branch poststate not proven")
            pr = None
            merged = None
            if phase != "branch":
                policy.require(branch == before["branch_sha"], "original branch changed")
                pr = intent.check_pr(api.read_pr(before["branch"]), before, branch)
                if phase == "pr":
                    policy.require(pr["state"] == "open" and not pr["merged"]
                                   and pr["base_sha"] == before["source"],
                                   "original PR poststate not proven")
                else:
                    policy.require(pr["number"] == before["pr_number"],
                                   "original merge PR changed")
                    merged = intent.exact_merge(api, before, pr)
            return {"phase": phase, "outcome": "INDUCED_LOST_RESULT",
                    "intent_id": before["intent_id"], "state": before["state"],
                    "revision": before["revision"], "branch_sha": branch,
                    "pr_number": pr["number"] if pr else None, "merged_source": merged,
                    "effect_calls": guard.calls}
        if phase == "finish":
            policy.require((row["state"], row["revision"]) == ("SOURCE_READY", 6)
                           and [h["state"] for h in row["history"]] == HISTORY
                           and not guard.calls and store.get(row["intent_id"]) == row
                           and intent.advance(store, guard, row) == row
                           and store.get(row["intent_id"]) == row,
                           "terminal reconciliation not proven")
            return {"phase": phase, "outcome": "RECONCILED_WITHOUT_REPLAY",
                    "intent_id": row["intent_id"], "state": row["state"],
                    "revision": row["revision"], "branch_sha": row["branch_sha"],
                    "pr_number": row["pr_number"], "merged_source": row["merged_source"],
                    "effect_calls": guard.calls, "publication": "NOT_SUPPORTED"}
        policy.require(row["state"] != "BLOCKED" and row["revision"] <= pending_rev,
                       "unexpected phase advancement; no new fault proof")
        if row["revision"] == before["revision"]:
            policy.require(time.monotonic() < deadline, "required check observation timed out")
            time.sleep(min(10, max(0, deadline - time.monotonic())))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--phase", choices=PHASES, required=True)
    args = parser.parse_args()
    env = os.environ
    target = isolated_config(load_json(Path("isolated-repository.json").read_bytes()))
    policy.require(target.name == "vanishs/boxweave-release-lab"
                   and target.id == 1482746081 and target.isolated,
                   "not the designated recovery fixture")
    context(target, env, Path.cwd())
    transport = Transport(env["GH_TOKEN"], repository=target)
    transport.require_write_access()
    store = RemoteStore(transport, repository=target)
    api = GithubIntentAPI(transport, repository=target)
    _, data = store.read()
    rows = data["intents"]
    prior = rows.get(PRIOR, {})
    policy.require(prior.get("state") == "SOURCE_READY" and prior.get("revision") == 6
                   and prior.get("merged_source") == PRIOR_SOURCE
                   and prior.get("plan", {}).get("version") == "1.0.1",
                   "original preparation evidence must be retained")
    source, run_id = env["GITHUB_SHA"], int(env["GITHUB_RUN_ID"])
    if args.phase == "branch":
        policy.require(set(rows) == {PRIOR} and api.protected_head() == source
                       and api.read_version(source) == "1.0.1",
                       "fresh one-time recovery experiment required; use original resume if interrupted")
        version = "1.0.2"
        plan = {"status": "proposed", "inventory_scope": "authenticated",
                "candidate_source": source, "tag": "v" + version, "version": version,
                "binary_version": version, "channel": "stable", "version_change": True,
                "version_pr": {"base": "v1", "expected_base_sha": source,
                               "files": {"VERSION": version + "\n"}},
                "repository_identity": target.plan_identity(), "isolated_experiment": True,
                "isolated_recovery_experiment": True}
        row = intent.admit(store, plan, run_id=run_id, actor=env["GITHUB_ACTOR"])
    else:
        matches = [r for k, r in rows.items() if k != PRIOR]
        policy.require(len(matches) == 1 and len(rows) == 2, "ambiguous recovery intent")
        row = matches[0]
        require_plan(row["plan"], target)
        policy.require(row["run_id"] == run_id and row["source"] == source
                       and row["plan"].get("isolated_recovery_experiment") is True,
                       "different recovery invocation; use original resume")
    receipt = run_phase(store, api, row, args.phase)
    policy.require(store.get(PRIOR) == prior, "original preparation record changed")
    print(json.dumps(receipt, sort_keys=True))


if __name__ == "__main__":
    try:
        main()
    except (ValueError, KeyError, TypeError, OSError, RuntimeError) as exc:
        raise SystemExit("ISOLATED_RECOVERY_BLOCKED: " +
                         (str(exc)[:200] if isinstance(exc, ValueError) else type(exc).__name__)) from None
