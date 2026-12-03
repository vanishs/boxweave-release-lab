"""Read-only preflight for an owner-designated isolated GitHub fixture.

No journal initialization, protection changes, test PR creation or publication.
The adapter is ready for a separately authorized isolated preparation experiment.
"""
import argparse
import json
import os
from pathlib import Path

from release_repository import isolated_config
from release_intent_http import Transport
from release_intent_github import GithubIntentAPI
from release_intent_remote_store import RemoteStore
from release_plan import load_json
import release_version_plan as policy


def inspect(config,token):
    target=isolated_config(config)
    transport=Transport(token,repository=target)
    transport.verify_installation_scope()  # read-only; no Contents write proof
    api=GithubIntentAPI(transport,repository=target)
    head=api.protected_head()
    sha,data=RemoteStore(transport,repository=target).read()
    return {"scope":"ISOLATED_PREPARATION_READ_ONLY_PREFLIGHT",
            "repository":target.plan_identity(),"protected_head":head,"journal_head":sha,
            "intent_count":len(data["intents"]),"real_writes":0,
            "required_check_and_no_bypass":"NOT_VERIFIED",
            "app_event_attribution_and_merge":"NOT_RUN","publication":"NOT_SUPPORTED"}


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--config",type=Path,required=True)
    a=p.parse_args()
    raw=a.config.read_bytes()
    policy.require(len(raw)<=16384,"oversized isolated configuration")
    print(json.dumps(inspect(load_json(raw),os.environ["GH_TOKEN"]),sort_keys=True))


if __name__=="__main__":
    try:
        main()
    except (ValueError,KeyError,TypeError,OSError,RuntimeError) as exc:
        raise SystemExit("ISOLATED_PREFLIGHT_BLOCKED: "+(str(exc)[:200] if isinstance(exc,ValueError) else type(exc).__name__)) from None
