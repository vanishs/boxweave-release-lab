# PR #208 C3 — Observation and read efficiency

C3 implemented-scope development and native acceptance: PASS (2026-12-01).
Exact-head GitHub CI and integrated C7 remain separate. No additional Tool,
schema/index migration, mutation changes, global cache or atomic snapshot claim.

## Candidate and local verification

- Product candidate local commit 429054272f9a0a41744ca4c0287dff3084bf49f7,
  tree 8c4a5c71bcad465fe2faa543e7dbff20b305f538, based on C2
  2ca9c185a434c3d790e747f6b588f07dab16c6fa (all seven baseline CI workflows passed).
- Go 1.26.10 development Box 08e95578-f550-4f7a-be7e-4d0041eb720b.
  Final full Go regression (11 packages), vet, formatting, diff check and
  515 Python tests passed; original a3527db778b250dc49fd71015707e21a, exit 0.
- State query regression 81ed44e3f65622016d0d15d61982f550, exit 0:
  attachments, detach, exact-name pagination, peer direction and foreign layer.
- Real Go HTTP MCP/SQLite/pinned SDK synthetic Unix listener
  208188d93db5f36d840eaa46e1c3debe, exit 0: native identity replacement,
  missing IDs, partial/unsupported metrics, bounded batches and invalid
  combinations. No real daemon or Strict changes.

## Read efficiency and wire size

| Path | P7 baseline requests | C3 measured fixture requests |
| --- | ---: | ---: |
| Basic box_get | 20 | 10 |
| Two-row box_list | 20 | 11 |
| Eight empty aggregate sections | — | 11 |

Actual Go MCP/SDK counting fixture cdf8be7bec5de2887cfd9d40dbf5a439,
exit 0. Comparable fixture counts, not installed WAN latency or throughput.
Request-local scoped client reuse, identity rechecks retained; aggregate
forward devices use one exact observation. Archive children share scoped
client with exact parent/child reads. Volume identity and UsedBy remain independent.

Installed C2 discovery compact JSON 151390 bytes, 37 tools, original
c3a711a34677f8edffabc5cc3e163295; C3 discovery 154177 bytes, 37 tools.
C3 running Box basic 925 bytes, eight sections (limit 1) 5982 bytes,
native detail 16944 bytes: same-Box point samples, not fixed output sizes.

## Installed Incus 7.7 evidence

Independent L0 Box f55b14b9-8a5b-4a48-8a76-6037a62b3358
(pr208-c3-native), version 1.0.0-dev.pr208-c3.1, Schema 8.
Binary SHA256 990bd0855569dd5dd24a76bc1fc08a74174bf3e50fdd32c1c87b204c3e1e3ed1.
Signed package 1:7.7-ubuntu24.04-202612010031; native preparation
0d630303cbff2d692550f8c03d32f61b and reviewed fresh installer
9b5008c9171021d521ebd36eaf62d7a8, both exit 0, three active services.
Authenticated local HTTP MCP; actual 37-tool discovery. Existing public
OAuth L1 remains unchanged at C2.1; fresh-only installer not bypassed.

- Three owned Boxes de8ce54a-8892-4938-93b4-d21fcde7a46f,
  e630fd1c-84e5-4190-ade7-9f834932a5c7, 9d6a8b71-af5d-49be-8b19-6388a95c82fa.
  Name filtering before pagination; empty observed-status page with
  continuation; ordered mixed found/missing batch; stopped partial metrics;
  duplicate/over-bound IDs and invalid/mixed include modes passed.
- Two snapshots (c8e345554cd3e784a7a5a885e5e57915,
  fdfa32e0013ae69e0a334b4692bc1a7e) and two backups
  (e154ab4c78a67a27b56e2f6dd7d42214, 85d0d63ee167fb32e708f8cec63f26ed);
  independent limit-one pages match legacy views.
- Three volumes, two attached to distinct Boxes. Aggregate and filtered
  volume_list agreed, excluding unrelated/unattached volumes before pagination.
  Incoming and outgoing Peer grants a3ed923f5fc82ef2ac2c1d7e103720b4
  and ee87a74a2b58c10eecf6de9435433e2f returned on independent pages,
  LEDGER_ONLY coverage.
- First acceptance Exec cabba6a6464e56847e1625255bd62702 exit 1:
  above tests passed, then existing lifecycle admission refused start
  DEPENDENCY_REVIEW_REQUIRED (NOT_ADMITTED). No dispatched effect or
  query failure. No protection changes or uncertain replay.
- Resume: revoke test grants, detach test volume, then start
  65fa03bbeec4e25ef75c088c170c0e1d, readiness
  3cdce8cb3e6c82171ef6572897876fec, loopback forward create
  90857d7cd8c97ab29218c8dca7a3bb2c all SUCCEEDED. Actual running metrics,
  historical readiness original, exact native forward device,
  independent operations cursor matching legacy query, mixed running/stopped
  batch, eight aggregate sections passed. Resume original
  6eb375861406d53f269e70d5124af59e exit 0, C3_NATIVE_ACCEPTANCE_PASS.
- Cleanup original bfc702a57fc9cf219410067b416affdc exit 0: forward
  removed, Box stopped, readiness historical and stopped metrics PARTIAL,
  snapshots/backups/volumes/three Boxes deleted through normal MCP.
  Empty inventory, deleted/missing indistinguishable, original readiness
  still readable; anonymous and revoked temporary credentials HTTP 401.

Peer claims are not live ACL/packet evidence; Forward is device evidence,
not reachability; historical readiness is not present readiness.
Unsupported metrics and foreign/replaced native identity proved by Go
HTTP fixture; installed candidate proved stopped partial metrics,
missing IDs and real scoped resources. No global performance or quota
claim. Chose useful Volume filter rather than speculative Image/catalog
or generic query interfaces. No public C3 OAuth client acceptance claimed.
