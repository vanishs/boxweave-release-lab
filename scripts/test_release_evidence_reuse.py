"""Authenticate original crosswalk archive, not arbitrary cached receipts."""
import copy
import json
from pathlib import Path
from unittest import TestCase,main
from unittest.mock import patch
import zipfile

import release_acceptance as a
import release_candidate as c
import release_evidence_reuse as reuse
import release_prepared_evidence as n
import release_review_packet as review
import release_publish_prepared as publish
import release_version_plan as policy
import test_release_prepared_evidence as fixture


class ReuseTests(TestCase):
    def setUp(self):
        self.f=fixture.PreparedEvidenceTests()
        self.f.setUp()
        self.addCleanup(self.f.doCleanups)
        f=self.f
        self.report=a.report(f.claim,f.seal,f.collect(),{"source":fixture.SOURCE,"app_id":15368,"check_id":1,"conclusion":"success"})
        f.jobs.append({"name":"prepared-exact-native-crosswalk","id":999,"run_id":21,
                       "run_attempt":1,"head_sha":fixture.DISPATCH,"status":"completed",
                       "conclusion":"success","started_at":f.start,"completed_at":f.end,
                       "steps":[fixture.good_step(x) for x in ("Reacquire immutable candidate and collect original CI evidence","Retain verified acceptance report")]})
        self.write_report()
        f.api.archive.reset_mock()

    def write_report(self):
        f=self.f
        path=f.x.d/"crosswalk.zip"
        with zipfile.ZipFile(path,"w") as z:
            z.writestr("native-crosswalk.json",json.dumps(self.report,sort_keys=True))
        f.archives[999]=path
        meta={"id":999,"name":"prepared-native-crosswalk-21-1","expired":False,
              "size_in_bytes":path.stat().st_size,"digest":"sha256:"+c.sha(path.read_bytes()),
              "created_at":f.created,"expires_at":f.expires,
              "workflow_run":{"id":21,"head_sha":fixture.DISPATCH,"repository_id":c.REPO_ID,"head_repository_id":c.REPO_ID}}
        if len(f.arts)==30:
            f.arts.append(meta)
        else:
            f.arts[-1]=meta

    def recover(self):
        f=self.f
        return reuse.original_report(f.api,f.claim,21,1,fixture.DISPATCH)

    def test_original_report_and_30_producer_readbacks_one_download(self):
        f=self.f
        retained=self.recover()
        self.assertEqual(retained,self.report)
        result=n.collect(f.api,f.claim,f.seal,21,1,fixture.DISPATCH,cached=retained["native"])
        self.assertEqual(result,self.report["native"])
        self.assertEqual(f.api.archive.call_count,1)
        self.assertEqual(f.api.archive.call_args.args[0],999)

    def test_drift_expiry_and_wrong_seal_not_reused(self):
        f=self.f
        retained=self.recover()
        f.arts[0]["digest"]="sha256:"+"f"*64
        with self.assertRaisesRegex(ValueError,"producer identity changed"):
            n.collect(f.api,f.claim,f.seal,21,1,fixture.DISPATCH,cached=retained["native"])
        f.arts[0]["expired"]=True
        with self.assertRaisesRegex(ValueError,"expired"):
            n.collect(f.api,f.claim,f.seal,21,1,fixture.DISPATCH,cached=retained["native"])
        f.jobs[-1]["steps"].pop()
        with self.assertRaisesRegex(ValueError,"assertion or upload"):
            self.recover()

    def test_corrupt_archive_and_foreign_report_refused(self):
        f=self.f
        f.archives[999].write_bytes(b"corrupt")
        with self.assertRaisesRegex(ValueError,"digest/size mismatch"):
            self.recover()
        self.report["claim"]["intent_id"]="f"*64
        self.write_report()
        with self.assertRaises(ValueError):
            self.recover()

    def test_preapproval_binds_candidate_and_independently_verified_report(self):
        f=self.f
        packet=review.preapproval_template(f.seal,21,1,fixture.DISPATCH)
        template=packet["approval_template"]
        with self.assertRaises(ValueError):
            publish.approval_from_env({"BOXWEAVE_RELEASE_APPROVAL_JSON":json.dumps(template)})
        value={**template,"additional_gates_verified":True,"approved_by":"fixture",
               "evidence":["https://github.com/vanishs/boxweave/actions/runs/21"]}
        approval=publish.approval_from_env({"BOXWEAVE_RELEASE_APPROVAL_JSON":json.dumps(value)})
        row={"intent_id":f.claim["intent_id"],"plan_sha256":f.claim["plan_sha256"],
             "merged_source":f.claim["source"],"candidate_seal_sha256":policy.fingerprint(f.seal)}
        digest=policy.fingerprint(self.report)
        exact=publish.bind_approval(approval,row,seal_sha256=row["candidate_seal_sha256"],acceptance_sha256=digest)
        self.assertEqual(exact["acceptance_sha256"],digest)
        self.assertNotIn("format",exact)
        with self.assertRaisesRegex(ValueError,"candidate identity"):
            publish.bind_approval(approval,row,seal_sha256="0"*64,acceptance_sha256=digest)
        with self.assertRaisesRegex(ValueError,"acceptance identity"):
            publish.bind_approval(exact,row,seal_sha256=row["candidate_seal_sha256"],acceptance_sha256="0"*64)

    def test_review_template_is_exact_but_not_approval(self):
        packet=review.packet(self.report)
        template=packet["approval_template"]
        self.assertEqual(template["acceptance_sha256"],policy.fingerprint(self.report))
        self.assertEqual(template["acceptance_run_id"],21)
        self.assertFalse(template["additional_gates_verified"])
        with self.assertRaises(ValueError):
            publish.approval_from_env({"BOXWEAVE_RELEASE_APPROVAL_JSON":json.dumps(template)})
        approved={**template,"additional_gates_verified":True,"approved_by":"fixture",
                  "evidence":["https://github.com/vanishs/boxweave/actions/runs/21"]}
        self.assertEqual(publish.approval_from_env({"BOXWEAVE_RELEASE_APPROVAL_JSON":json.dumps(approved)}),approved)
        bad=copy.deepcopy(self.report)
        bad["native"]["lanes"][0]["original"]["run_id"]=99
        with self.assertRaises(ValueError):
            review.packet(bad)


if __name__=="__main__":
    main()
