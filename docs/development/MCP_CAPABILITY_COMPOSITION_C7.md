# PR #208 C7 — Integrated product acceptance and handoff

Date: 2026-12-01. **Implemented-scope C1–C7 acceptance passed on product commit `5bf64ac6a257a6ee33976221733da2179756b9e2`**. This closeout is documentation-only; CI on the documentation commit must be evaluated separately from the tested product revision. No merge, release or physical-host certification is implied. The owner-approved 37 public MCP Tools and Schema 8 are retained.

## Exact candidate and environment

- Development Box `08e95578-f550-4f7a-be7e-4d0041eb720b`, detached clean worktree `/root/pr208/c7-5bf64ac`, Go 1.26.10; product tree `9f7b2addb3716293b50c1f41b2684f772f67cff5`. Full tests on all 11 packages, vet, diff check, clean status: original `9df7acffd69c50d0456f317bdf7528e2`, exit 0. Build original `3c86b4f21874a179e1bc7eb492868511`, exit 0.
- Installed public L1 pr208, outer Box `2452304d-42d5-4d2d-9a7d-e327824b6983`, Incus 7.7, version `1.0.0-dev.pr208-c7.1`, SHA256 `0d9dc1d93bbd5257b4a7b83b322187f7508cf78808b0033b237bbf33dc768a4e`. Native exclusive copy `c1ae7ebf5d1f59cd140755b8a107dad1`; reviewed upgrade preflight `7702390338353f8aa412676a830e470d` ready, zero pending originals; official upgrade `478b8e23cc81c69df471eb3a444bccc8` phase COMPLETE, exit 0. Five existing Boxes, native structure and runtime digests unchanged; no host protection adjustment. Authenticated OAuth host_status tracking `8071813b59b9627c24af6c19e7128f94`.
- Final public host_status tracking `626095820bec083bb148bd02e6ab08f4` ready=true, bounded attention items empty (not proof of exhaustive absence). All five pre-existing Boxes observed Running; new integrated test Boxes and associated test resources cleaned. Public OAuth remained usable, temporary local test credentials revoked.

## Delivered scope and C7 evidence

Incremental records remain evidence of their own revisions: [C1 SDK inputs/outputs](MCP_CAPABILITY_COMPOSITION_C1.md), [C2 original/resource navigation](MCP_CAPABILITY_COMPOSITION_C2.md), [C3 observation and efficiency](MCP_CAPABILITY_COMPOSITION_C3.md), [C4 files and Artifact](MCP_CAPABILITY_COMPOSITION_C4.md), [C5 images and archives](MCP_CAPABILITY_COMPOSITION_C5.md), [C6 lifecycle and Volume](MCP_CAPABILITY_COMPOSITION_C6.md). The following final-candidate evidence supplements rather than rewrites them. All listed outer Exec acceptance originals had independently observed guest exit 0 unless specifically described otherwise.

| Stage | Result and exact evidence |
| --- | --- |
| C7.1 | Pinned PR head, existing C1–C6 evidence and independent development/runtime labs inspected. |
| C7.2 | Full Go suite, vet, candidate build, digest check, reviewed upgrade and public OAuth health passed as above. |
| C7.3 | `155bb0ae28f3e568e2930a72ce560e9f`: actual authenticated HTTP discovery 37 names, P0 input property sets retained and no newly mandatory top-level fields, Box metadata/resource settings native readback, zero CPU priority, explicit internet=false, omitted start/autostart, empty description update, stop timeout bounds and explicit/default stop, replay after stop; cleanup. C1's other metadata/conditional permission evidence remains scoped to the incremental record. |
| C7.4 | Public OAuth original `20b8be46cba4730794abd4b65042f832`: guest exit 7 vs Operation SUCCEEDED, both streams and tail out/err, same-key original, batch found/missing; after actual controller restart the original streams remained readable. Eight-section aggregate tracking `725da99885a23ac5c52b140940e7740c`; two Operation pages matched separate query (tracking `e9ffc0bfab60dbce9af9ccecc50e3b04`, `08348588b583bc7707b778ac10473305`, `235c5b2bbf5305e0b6a68107228d3452`); mixed explicit IDs metrics `3fa65dec1e8753b9e4e2f24243267f87`; page limit 100 accepted, 101 refused. |
| C7.4 efficiency | Exact-source C3_COUNT_LAB Go MCP/SDK synthetic Unix listener `ede4af9598c599ee70e1645e36fc2f7c`: basic 10 vs historical 20 requests, two-row list 11 vs 20, eight sections 11; identity/unsupported/invalid paths passed. Initial root invocation refused; corrected by using existing nonroot Incus-group test account, no bypass. Installed point sample sizes (not fixed limits): basic 933 B, aggregate 5271 B, detail 8536 B, same Box. No WAN benchmark claim. |
| C7.5 | `850dc951f191d8ae2dc4bb2fe4439867`: UTF-8, empty/binary, permissions, search filters, exact decoded intent, exclusive collisions, negotiated ranges, incorrect offset/digest/kind denial, 64 MiB exact direct roundtrip and 64 MiB+1 refusal, independent file Artifact after source deletion. `9ef5cbc017b9a3979866f7b41ef69aab`: real service restart with two open stages, verified prefix, same-key replay, resumed file and Artifact, exact bytes, stopped guest export and cleanup. |
| C7.6 | `b9422b88ca742276ce711feba03ec511`: split catalog promotion/export/delete/reimport, unchanged original catalog, Artifact-to-Box boot; unified gzip export SHA equals native source fingerprint, import boot, root-only backup export/import boot and clone boot; marker content and UID 1234/GID 2345 retained, independent Box identity, cleanup. Source regression `0cacd0cce26f4ee8dad53c643be0a3a6` (native/state selected tests). |
| C7.7 | `cb7d10c0b662a436446d9ed28d4be6e2` marker C7_7_RESTORE_GUARD_READONLY_RESTART_PASS: stopped-create/attach/start/readiness; old snapshot restore refused while newer sibling exists (`11fd6b1e830bf2332a748a164331c309`, FAILED SAFE_NATIVE_PREFLIGHT_DENIED, no native operation ID), both snapshots and changed bytes preserved; actual read-only mount/write refusal; restart `6712521411f91979bf72305e03823dc1` changes PID1 start tick; delete newer then restore original bytes, snapshot/Volume cleanup. C6 native/control tests `e46798c114da8a6ef0c2300e04c3d6a1`. Exact-head N2 job 142965055207 also emitted PR208_C6_MCP_LIFECYCLE_VOLUME=PASS, including independent Volume copy. |
| C7.8 | Same integrated original `cb7d10c0b662a436446d9ed28d4be6e2` marker C7_8_CROSS_FAILURE_RECOVERY_PASS: file replay, conflicting same-key intent denied, batch collision `14229c646825041b876705a8bc13697c` FAILED SFTP_BATCH_STOPPED_AT_NO_EFFECT_ITEM (first retained, existing unchanged, last absent), wrong-kind image import denied, Artifact digest after Box deletion. Race-enabled selected control/state/native regression `25d35dbee5e6243ae17165f8b7f4581a` exit 0. Independent installed CI crash/auth/transport and dual-Agent evidence below. |
| C7.9 | No new product defect found in integrated tests. Corrected oversized script submission by using compact C7.3 probe; successful retry of the corrected test, not of an uncertain native mutation. Temporary resource cleanup and final live health verified. Local evidence checkpoint `daa37a03a17a4cb5939ccc0e74d33ff3`, exit 0. |
| C7.10 | Reconcile historical plan status, current catalog/contracts and this record in one documentation-only submission. Product tree tested without changes; no additional speculative feature or constraint. |

## Exact-product CI

All seven workflows completed successfully on `5bf64ac6a257a6ee33976221733da2179756b9e2`:
[quality](https://github.com/vanishs/boxweave/actions/runs/46737439850),
[source](https://github.com/vanishs/boxweave/actions/runs/46737439974),
[Forward defaults](https://github.com/vanishs/boxweave/actions/runs/46737439860),
[candidate artifacts](https://github.com/vanishs/boxweave/actions/runs/46737439816),
[independent nested startup/lifecycle](https://github.com/vanishs/boxweave/actions/runs/46737439945),
[S2 native](https://github.com/vanishs/boxweave/actions/runs/46737439998),
[N2 installed lifecycle](https://github.com/vanishs/boxweave/actions/runs/46737439884).
N2's 29 jobs all succeeded, including previously failing physical quota. Reviewed logs: crash job 142965055220 proves original effect exactly once and UNKNOWN replay denied; auth-race job 142965055021 proves revoke/expiry no-leak and cursor behavior; transport job 142965055551 proves ETag/ACK/postread failure handling and retained original; S25 job 142965049581 proves real nested dual-Agent recovery; installed native job 142965055207 proves C6 lifecycle and P4 archive conversion. These are independent exact-product-revision installed CI witnesses, not new fault injections against public L1.

## Explicit limits and deferred work

- C1 positive MCP swap on an already-permitted restricted Project remains conditional, not exercised end-to-end; restricted denial and source permission checks are established. OS information only when supplied natively. C1 metadata witnesses not all repeated in the integrated probe; C1 record retains their exact scope.
- C2/C3 no new 50,000-row index/schema change, global cache or atomic multi-source snapshot. Native request-count fixture is not production latency/throughput.
- C4 64 MiB direct guest file cap remains; forced partial SFTP writes not re-injected against installed L1. Exact partial range recovery is source/SQLite evidence. No unconditional existing-file overwrite/delete.
- C5 arbitrary caller-uploaded split envelopes and template-driven guest behavior are not supported. No OCI or unverified formats; root-only conversion does not carry external Volume data.
- C6 ZFS/LINSTOR/TrueNAS inherited restore safeguards are covered by source tests, not corresponding native backend restore. Native dir witness covers actual sibling guard/restore. No single-call initialization, history-inclusive Volume copy, attached-volume root archives or snapshot expiry modification. No permission expansion for testing.
- Preserve historical UNKNOWNs in independent labs; no blind replay or forced release. No new product code in C7; no global harness/process change.

The PR remains open for owner review; verify the actual final branch HEAD and its required checks before merge. No automatic merge/release.
