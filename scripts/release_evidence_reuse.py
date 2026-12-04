"""Recover original successful crosswalk artifact and revalidate every producer.

Only same candidate seal, source, native invocation and original archive are
eligible. The authoritative crosswalk job had already verified each lane ZIP.
Re-read all current immutable metadata, but do not re-download the 30 ZIPs.
An expired or changed original is not a PASS.
"""
from datetime import datetime,timezone
from pathlib import Path
import tempfile

import release_acceptance as accept
import release_artifact_fetch as fetch
import release_candidate as candidate
import release_prepared_evidence as native
import release_version_plan as policy
from release_plan import load_json

MAX_REPORT=2*1024*1024


def original_report(api,claim,run_id,attempt,dispatch_source):
    prefix=f"actions/runs/{run_id}/attempts/{attempt}"
    jobs=fetch.rows(api.get(prefix+"/jobs?per_page=100"),"jobs")
    matching=[j for j in jobs if j.get("name")=="prepared-exact-native-crosswalk"]
    policy.require(len(matching)==1 and matching[0].get("status")=="completed"
                   and matching[0].get("conclusion")=="success"
                   and matching[0].get("run_id")==run_id
                   and matching[0].get("run_attempt")==attempt
                   and matching[0].get("head_sha")==dispatch_source,
                   "original successful crosswalk job not established")
    job=matching[0]
    run=api.get(prefix)
    policy.require(run.get("id")==run_id and run.get("run_attempt")==attempt
                   and run.get("head_sha")==dispatch_source and run.get("event")=="workflow_dispatch"
                   and run.get("head_branch")=="v1" and run.get("path","").split("@",1)[0]==native.WORKFLOW,
                   "wrong original crosswalk run")
    for step in ("Reacquire immutable candidate and collect original CI evidence","Retain verified acceptance report"):
        policy.require(sum(x.get("name")==step and x.get("status")=="completed"
                           and x.get("conclusion")=="success" for x in job.get("steps",[]))==1,
                       "original crosswalk assertion or upload not verified")
    arts=fetch.rows(api.get(f"actions/runs/{run_id}/artifacts?per_page=100"),"artifacts")
    name=f"prepared-native-crosswalk-{run_id}-{attempt}"
    matches=[a for a in arts if a.get("name")==name]
    policy.require(len(matches)==1,"missing or ambiguous original crosswalk artifact")
    meta=api.get("actions/artifacts/"+fetch.positive_id(matches[0]["id"]))
    policy.require(all(meta.get(k)==matches[0].get(k) for k in
                       ("id","name","digest","size_in_bytes","created_at","expires_at","expired","workflow_run")),
                   "crosswalk artifact metadata drift")
    original=candidate.archive_identity(meta,run,attempt,job,claim["source"],datetime.now(timezone.utc),
                                       dispatch_source=dispatch_source,max_archive=MAX_REPORT)
    with tempfile.TemporaryDirectory(prefix="boxweave-original-crosswalk-") as tmp:
        archive=Path(tmp)/"original.zip"
        api.archive(original["artifact_id"],archive)
        fetch.extract_verified(archive,original,Path(tmp)/"data",claim["tag"],
                               names={"native-crosswalk.json":MAX_REPORT})
        report=load_json((Path(tmp)/"data/native-crosswalk.json").read_bytes())
    policy.require(report["claim"]==claim and accept.report(claim,report["candidate"],report["native"],report["quality"])==report,
                   "original crosswalk report changed")
    return report


def exact_report(api,claim,root,directory,run_id,attempt,dispatch_source):
    retained=original_report(api,claim,run_id,attempt,dispatch_source)
    seal=fetch.acquire_prepared(api,claim,root,directory)
    policy.require(seal==retained["candidate"],"original crosswalk candidate seal differs")
    crosswalk=native.collect(api,claim,seal,run_id,attempt,dispatch_source,cached=retained["native"])
    checks=fetch.rows(api.get("commits/"+claim["source"]+"/check-runs?filter=all&per_page=100"),"check_runs")
    return accept.report(claim,seal,crosswalk,accept.quality_check(checks,claim["source"]))
