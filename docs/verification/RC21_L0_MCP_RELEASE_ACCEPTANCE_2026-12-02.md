# RC21 L0 MCP release acceptance — 2026-12-02

Status: **interface-level native acceptance complete; release-specialty acceptance remains open.**

This is an observed test record, not a release authorization. No RC18 or RC20.1 results count toward this baseline. The test was conducted through the actual L0 MCP connector (its display name still contained rc18), not through mocks or direct host mutations. Times cross midnight UTC: approximately 2026-12-02 17:23–17:32 PST / 2026-12-03 01:23–01:32 UTC.

## 1. Baseline and outcome

| Item | Observed value |
| --- | --- |
| Installed version | 1.0.0-rc.21 |
| Build commit | 32bb92b5460313d53e1288cf03b59c53355af745 |
| Environment | L0, Incus 7.7, Btrfs, dedicated scoped Project |
| Work reference | rc21-final-1202 |
| Catalog | 37 distinct MCP tools |
| Coverage | 37/37 called and exercised in at least one appropriate scenario |
| Durable operations | 67 unique originals; four pages (limit 20), no remaining cursor |
| Terminal outcomes | 65 SUCCEEDED; 2 expected FAILED; 0 UNKNOWN, 0 nonterminal |
| Native inventory | 18 owned / 18 native before and after |
| Pending Creates | 0 before and after |

Evidence companion: [selected durable Operation receipts](evidence/RC21_L0_MCP_OPERATIONS_2026-12-02.json). It is a fresh paginated operation_list collection of the exact work_ref after the run, not a complete MCP wire capture. Read-only calls, pre-admission refusals, guest exit codes, and independent observations are recorded in this report, not counted as separate durable operations unless actually admitted.

Host status reported ready; required Project settings matched. Native quota enforcement remained unattested (STORAGE_QUOTA_UNVERIFIED), and the default image was on demand. These warnings do not establish physical quota enforcement or default-image offline availability.

## 2. Test approach and replay procedure

Use a fresh work_ref and fresh disposable resource names for a new run. Record exact installed version/build, catalog, native inventory and pending work first. Reuse an identical idempotency key only for an exact repeat of the same logical intent. For each admitted operation, retrieve the original via operation_get until a terminal observation, check the relevant actual poststate, and inspect guest exit/output separately for Exec. A receipt is not completion. If a fixture or operation is uncertain, record the original and use supported diagnosis; do not replay an ambiguous effect. This is a reproducibility outline of the performed run, not a new mandatory project-wide process.

The four fixtures in this run:

| Box | UUID | Origin |
| --- | --- | --- |
| rc21-final-a-1202 | e53392da-3099-40c1-8cf0-9c9fc2e7bfb5 | fresh Create |
| rc21-final-b-1202 | de3b4760-f299-4bc3-bd37-bbf3813d2fdb | fresh Create |
| rc21-final-clone-1202 | 75951db0-2dbc-494f-a3aa-1bdd991e9223 | snapshot Clone |
| rc21-final-import-1202 | d16b377f-e411-4993-9294-16ebb595ceb9 | backup Import |

A and B were created with 1 CPU, 512 MiB memory, 4 GiB root disk, Internet disabled. A was updated to 2 CPU, 768 MiB and an explicit description. Only the new fixtures and their resources were changed. No host configuration or production Box was modified. The actual sequence interleaved independent operations while native archive work completed.

### A. Lifecycle, observation, operation semantics

- host_status, box_activity_get(native_network), box_list by exact name and box_get; Create A and B, confirm owned UUIDs and Running. A Create receipt 654050f49ad9ec00a6790d3c7c714c3a; B 44e0f58c9bf3b4e1a20756781dca292f.
- Update A (c4d578aa9fc8a196170775437ca73fa7); independently read description, CPU and memory. Wait Ready (a2b97858b707c81a25e7397d33a296fc) verified running, IPv4, IPv6 and guest Exec exit 0.
- Exec 11e0c7435d9bab6a0fc23c1b23a1136e created a persistent test marker, emitted stdout and stderr and intentionally exited 7. operation_output_get returned both streams, exit_code=7 and command_success=false even though the operation was SUCCEEDED. This is expected.
- Replay original Create A with identical parameters/key returned duplicate=true, identical original ID and UUID; no new Create.
- box_get requested all eight sections (backups, forwards, metrics, operations, peers, readiness, snapshots, volumes). Coverage reported explicitly; peers was LEDGER_ONLY, not independent packet evidence. Read native log list and lxc.log (valid empty text).
- operation_list paginated exact work_ref. Cancel a completed Exec; cancel 2a95b31710379a4da2f5df6d472a4c28 FAILED as expected with ORIGINAL_ALREADY_DISPATCHED_CANCEL_UNSUPPORTED. No positive cancellation claimed.
- operation_recover inspect on terminal Exec returned NOT_REQUIRED / ORIGINAL_TERMINAL, native_retried=false. project_repair_plan returned MATCH for all nine checked settings, repairable=false. Actual repair/apply not exercised.

### B. Files, Artifact, ResourceLink

- box_file_apply create /root/rc21-test.txt on B with exact 29 bytes: `rc21-file-marker\nsecond line\n` (47251eb9e7f88b6e7824a17acb57a76a).
- List regular-file stat, list, tree and batch_stat; search filename, literal text and regex; read text and bytes. Depth-limited searches/tree correctly reported incomplete coverage; positive matches were found. An anchored regex without accounting for the retained newline returned no matches; an unanchored regex found the two expected files. No false claim of a complete directory scan.
- Artifact from_file cf8e71ca6a7f39e78879c772eb6e8286; detail SEALED, 29 verified bytes. Range read returned the same bytes. Transfer from_artifact to A (5cc954fe726d33abbb578087ec87d9e3). Source, artifact, destination all SHA-256 b45890e816317e6edc44c6dafbee7be4039b8d0651d12b736bc8e80104b68c51.
- Staged upload begin/chunk/commit 9d8ccceff70643b747159a265400559c / 04f94e7d38c9659f868318de8e540146 / bf4b9fd486c7beb6267c092de59d7f71; verified exact hash at destination. Direct cross-Box copy bb9cac26d2f635f7ea4d83d33d65a260 same hash. Copy to existing target cf1ce16a8b9f3bb2d64da8cd32e548ce FAILED with SFTP_EXCLUSIVE_TARGET_EXISTS as intended.
- RC21 catalog descriptions advertise inline browse/search by default, opt-in include_resource_links. Actual default/false browse, stat, tree, batch stat, filename/text/regex and file read calls did not produce an observed attachment-materialization interruption in this run. This is a client observation, not a capture proving absence of every typed ResourceLink on the wire. Explicit true was deliberately not tested in this uninterrupted run; verify separately.
- Usability finding: stat on a deliberately absent file after Rebuild returned CONTROLLER_OR_NATIVE_UNVERIFIED / EVIDENCE_UNAVAILABLE rather than an actionable file-missing classification. Independent complete /root listing confirmed expected absence. Consider a typed not-found result for verified owned paths, retaining non-enumerating ownership/auth failures.

### C. Networking

- Start a test HTTP listener on B's private IPv4 using port 18083; local request confirmed the fixture. A -> B before grant: Exec 4ca8867951385e942fc91ef9b1b22cd1 exit 28 (timeout).
- Grant A -> B (eb561804f3f201813a502c10c46fccc0); independent HTTP request e196fe57c691c205a87f73eccf038b4d exit 0, body `rc21-peer-proof\n`. Revoke e4304da2296154bb0942c0d3cc2428b8; subsequent request 2adf3ad06cc2865b16ff0bf9baa0dc08 exit 28. This is real IPv4 packet-path evidence, not just an ACL receipt.
- TCP Forward 46834ed372b53acb8787be5e575dfeb8 bound host loopback port 48183 to guest loopback port 18083. port_forward_list CONFIRMED / native_verified=true. Delete df686a96df4d551bcfbd90721822b5ca succeeded. No external exposure requested. The HTTP listener used private IPv4, not guest loopback; no request through the Forward was performed. Do not claim forwarded packet reachability from this test.

### D. Volume

- Create 1 GiB independent volume 9e6a9db33b6dc6b356f438d863cf1faf. Attach to B at /mnt/rc21-proof; verify mountpoint and write persistent marker (Exec 3c2b8d209ef98fbf31844ea598dc179a exit 0). volume_list independently showed attached, available, readonly=false.
- Detach; create snapshot 8f44e8195c055442cecddffa396350e7, restore 30bbf3349c71b8e822a4a2f52c9fbca5. Attach read-only to A; Exec d5533c9e2efcca298e25643052e31982 verified marker and failed write with overall exit 0. Detach, delete snapshot and volume. This verifies restore operation and persistent data, but no mutation between snapshot and restore was injected; rollback of changed volume content remains a stronger follow-up.
- Configured size is not proof of physical qgroup enforcement.

### E. Snapshot, Clone, Rebuild, Backup, Import, Image

- Stop A, snapshot 48349847b1bbb30a9b1fdc7404909912. Clone snapshot 79c16254cf34383af6534f2e2c9dd53c into a stopped new Box. Persistent /root/rc21-proof.txt matched before boot and after start (Exec 16f065b4266b7a722784de230fcfa3d0 exit 0). Marker hash 5ae8e392be8a6909c3fe6e3c1d28003837f7138f5fdad5f2270df0c6cefbf164; avoids /tmp boot cleanup ambiguity.
- Write clone-only file, stop clone, Rebuild from its owned intermediate image (1f14aab5fc38b6aedbfb903cfed4ac0a). Same UUID, retained original marker, complete /root listing excluded clone-only file.
- Create portable backup 28e868b42430f34a0324f914f994e76b. Export da01112aa01301980f985b21e6d0e8e1; sealed 186335799 bytes, SHA-256 074ed4ed5a1ce0f5ba03a7b3ecad66231076b918534dd25149958a85aa7d19be.
- Import backup 7174a1ad02107ea82e83e2c3b83add91 into independent stopped Box; verify persistent marker before boot. Start, verify both persistent marker and transferred file (Exec 69868a98a010591688ba1d7bb16dfe59 exit 0), stop. This verifies backup Import and guest data.
- Create post-snapshot-only file on A; restore snapshot 8a3144b0f1ec4aae0e16d2b603e5088c. Complete root listing confirmed original files remained and new file disappeared. Delete snapshot and backup.
- image_list owned verified clone intermediate image; image alias df43d612b4c5dfa8db081bc031a01e15 succeeded. Publish A image 7b74e65dc62193c2283eed0cfe721cbe; export affb84218060ee05ac0caa5e89df3218, SEALED unified gzip, 186305049 bytes, SHA-256 4993c867e8e6ac0382e6fc7626a38c2f03a5aed8fa179dab20ab977cc8342f00. Delete published image then import its sealed artifact (3af4c4ccee60111820e37ceb3f60f716), verified success. No Box boot from that re-imported image was performed.
- Delete clone/import/A/B via normal MCP Delete. While publish was VERIFYING, an attempted unrelated Delete correctly returned RESOURCE_BUSY / NOT_ADMITTED; after terminal evidence, Delete succeeded using the same refused intent. Cleanup all new intermediate images and artifacts.

## 3. Tool coverage matrix

PASS = tested representative behavior with actual native or structured evidence. NEGATIVE PASS = expected refusal only. DIAGNOSTIC PASS = nonmutating checks only. All rows are interface coverage, not exhaustive mode/parameter coverage.

| Tool | Tested behavior | Verdict |
| --- | --- | --- |
| artifact_apply | from_file, delete | PASS |
| artifact_read | detail, range read | PASS |
| box_activity_get | native_network inventory | PASS |
| box_backup_apply | create, export, delete | PASS |
| box_clone | snapshot to new stopped Box; verify bytes and boot | PASS |
| box_create | independent Creates; identical-key replay | PASS |
| box_delete | four owned test fixtures | PASS |
| box_exec | zero/nonzero guest exit and actual HTTP/file checks | PASS |
| box_file_apply | exclusive create | PASS |
| box_file_list | list, stat, batch_stat, tree | PASS |
| box_file_read | text, bytes, stopped and running Box | PASS |
| box_file_search | filename, literal text, regex | PASS |
| box_file_transfer | from_artifact, begin/chunk/commit, copy, existing-target denial | PASS |
| box_get | basic and eight requested sections | PASS |
| box_import | sealed backup, independent boot/data verification | PASS |
| box_list | exact name | PASS |
| box_log_read | list, instance text | PASS |
| box_peer_set | grant/revoke + independent IPv4 HTTP | PASS |
| box_rebuild | retained UUID, replaced data | PASS |
| box_snapshot_apply | create, restore, delete | PASS |
| box_start | cloned/imported fixture | PASS |
| box_stop | graceful stop | PASS |
| box_update | CPU, memory, description | PASS |
| box_wait_ready | running, exec, IPv4, IPv6 | PASS |
| host_status | version, capacity, readiness | PASS |
| image_apply | alias, publish, export, delete, import | PASS |
| image_list | owned image inventory | PASS |
| operation_cancel | completed original refused | NEGATIVE PASS |
| operation_get | exact original, batch, bounded wait | PASS |
| operation_list | exact work_ref, four pages | PASS |
| operation_output_get | stdout, stderr, both, exit code | PASS |
| operation_recover | inspect terminal, project_repair_plan MATCH | DIAGNOSTIC PASS |
| port_forward_create | loopback TCP native proxy | PASS (native device) |
| port_forward_delete | exact Forward | PASS |
| port_forward_list | CONFIRMED, native_verified | PASS |
| volume_apply | create, attach/detach, snapshot create/restore/delete, read-only attach, delete | PASS |
| volume_list | detail, final list | PASS |

## 4. Cleanup and final reconciliation

All four test Boxes were deleted (originals c8bdb0cb4f61a5c6a4932f995333429c, c20ddc31a140f2c65dd32947fd7ac833, 50ad8ee06678079e3b9dc8ec6a285a49, 98af94457108b53c96182b73e976bcc5). Test snapshot, backup, volume snapshot, volume, Forward, three intermediate/published/imported images plus the separately re-imported image, and file/backup/image artifacts have successful cleanup receipts. Final image list retained only the two pre-existing images; test volume was absent. Guest files and listener were contained in deleted fixtures. This is scoped to this run, not a cleanup of earlier agents' resources.

| Inventory | Before | After |
| --- | ---: | ---: |
| Owned / native Boxes | 18 / 18 | 18 / 18 |
| Unowned native | 0 | 0 |
| Orphan bindings | 0 | 0 |
| Orphan fences | 0 | 0 |
| Unsettled operations | 0 | 0 |
| Pending creates | 0 | 0 |

Final host attention items empty. Cross-source native inventory reports cross_source_atomic=false; it is a point observation, not an atomic proof for future state. 67 selected operation receipts contain exactly two expected failures, no remaining nonterminal original. Earlier resources were not removed.

## 5. Release-specialty gaps and suggested follow-up

These are proposed next acceptance tasks; do not count them as passed by this run. Check current existing CI/evidence first, avoid redundant tests, and use suitable isolated fixtures for deliberate faults rather than disturbing the live L0.

| Priority | Remaining scope | Evidence required |
| --- | --- | --- |
| P0 | Positive queued cancellation | Proven queued undispatched target, cancellation receipt and no native dispatch; concurrent dispatch boundary |
| P0 | Recover apply | Isolated fault injection; project repair and reviewed abandoned Create (present/absent); reconcile; GC release plan/apply; stale review, repeat request, interruption, ownership and claim settlement; preserve original history |
| P0 | Btrfs physical quota | Disposable Box actual enforced root quota and supported root attestation; report storage evidence, no global policy change |
| P1 | Network | Actual TCP Forward through authorized loopback listener, UDP where supported, IPv6 directional peer grant/revoke, dependency checks; external/LAN only in appropriate authorized fixture |
| P1 | ResourceLink explicit opt-in | Deliberate small-file include_resource_links=true, compare with default/false and wire-level tests; client approval remains client-controlled |
| P1 | File edge cases | Read-only missing-file classification, binary/UTF-8 boundaries, pagination, staged abort, larger negotiated chunks, exclusive targets, batch/preview coverage |
| P1 | Volume and archives | Snapshot restore after data change, copy/resize/update, snapshot update, image export/import boot, additional supported archive variants and negative formats |
| P1 | Lifecycle/authorization | Restart where supported, resource option boundaries and ownership/revocation tests, same-key conflicting intent, competing claims; do not equate one happy path with every parameter combination |

Not all modes of the 37 tools, fault cases or deployment configurations were exercised. The primary conclusion is **37/37 representative native interface coverage, no unexpected terminal operation failures in this run**. The formal v1.0.0 release decision should incorporate the remaining acceptance evidence and current CI, not only this coverage number.

## 6. Handoff

This PR initially records evidence and future work only. No product code changes, no release or merge requested. Later agents can append dated run reports and associated receipt files without rewriting this baseline. Use exact observed results, report blockers and distinguish expected refusals, tool admission, native completion and guest results.
