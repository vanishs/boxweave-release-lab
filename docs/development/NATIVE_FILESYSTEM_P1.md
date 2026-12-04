# P1 — unified native filesystem core

> **Evidence history:** Sections below retain their original source revisions, outcomes and handoff decisions. The [current roadmap](NATIVE_FILESYSTEM_DEVELOPMENT_PLAN.md#5-efficient-execution-and-next-entry) owns live status and next work. Restricted native feasibility passed at 801c70c; the stopped candidate source at 44d98db passed all six CI workflows (S1 46238535498, quality 46238535470, nested 46238535465, artifacts 46238535499, N2 46238535467, S2 46238535456). The earlier missing-probe and pending-CI statements are historical, not current blockers. Actual installed stopped-product acceptance remains open; the production certification constant remains false. No overall P1 PASS is claimed.

Scope: owner authorized P1 only, PR #202; exact starting revision 4063d3f1aa7ff841ab30c260afd10e78a591fdb0. Existing SDK guest 45457608-4b9d-4ee9-a81b-f3a388c3b1ef (user-1001), checkout /root/pr202-p1. No new Box, no host modification, no new MCP modes, no schema change, no merge/release.

## R0 and R1: research and local contract

Reuse P0 contract and exact 7.7 SDK/7.6 installed evidence. Inspected source native/file.go, control/file_tools.go, state/file_create.go, state/lifecycle.go and official SDK GetInstanceFileSFTPConn, GetInstanceFileSFTP and pkg/sftp ReadDirContext. The old connection obtained identity on a different handle; cancellation began after protocol construction. ReadDirContext eagerly buffers and may return an observed prefix on error. Existing exclusive-create durable claim/finalization remains authoritative. No new claim subsystem or unproved CAS. Existing wire limits, list pagination, offsets, output fields and Tool count preserved. Internal scan/digest accept remaining per-call budgets; later multi-file callers must debit aggregate budgets and share elapsed context. A supervised guest remains required; metadata comparison does not prove snapshot or resistance to adversarial parent rename.

## R2–R4: source candidate

- P1.1: same confined SDK handle for initial exact identity and endpoint; state and identity checked again before file requests, exclusive create dispatch and return. Context deadlines, raw connection cancellation through SFTP handshake, idempotent cleanup; reusable component Lstat verification. Active ledger incarnation and private token checked at list/read return. Existing create claim and UNKNOWN classification preserved.
- P1.2: Running (including normalized Ready) only. Refuse Stopped and transitional states; no implicit start, Exec substitute or new offline capability. The historical restricted 7.7 probe was not executed; see R0 lab evidence. Existing lifecycle claim serializes mutations; read-only operations use repeated exact observation, not a native snapshot or a guarantee against undetected intervening lifecycle changes.
- P1.3: internal bounded metadata/stat, directory observation with explicit partial coverage (wire, entry, malformed metadata), and streaming SHA256 of observed prefix/full bytes with a 128 KiB buffer and <=32 MiB byte limit. Legacy list still refuses incomplete wire/entry scans, and existing pagination fields remain. Digest verifies metadata before/after and exact identity; not a durability guarantee. New public interfaces reserved for later blocks.

## Evidence and R5 status

- Prior P0 final head 4063d3f1aa7ff841ab30c260afd10e78a591fdb0: six current CI workflows completed successfully; not evidence for this changed source.
- Initial session edits: original operation b8b9c45d99c84c69f84778051b503c4b, native 3fafa2b2-d31c-458f-a1e5-78bfabd5c24a, guest exit 0: native/control short tests passed.
- Shared digest, scan and stat incremental native tests exit 0: 22c3edac169e19a7371d40da0ace1e08, 050743918654cdf6248a416d9ff4eebd, 1b7b6be7e93587ed76a7a5b177f6987d.
- Focused native race tests (TestP1 and TestS3), operation 4df4a916d710f52c47cfe7c402e47cde, native 267921be-6672-4dc1-bf8f-053068baf4c3, guest exit 0. Actual Incus-only tests require their existing approved runner and are not claimed from this fixture. New oracles exercise path/alias/missing ancestor, state refusal/cancellation, partial directory and invalid metadata, digest prefix/zero/EOF/limits.
- Final source regression original f439a03d80bdd217eac1658bbd78048d, native 9f3f95c1-3aa8-4672-b98f-f29cacf5a3e9, tracking 7feedf27a116117d63b763a29ea015ff: git diff --check, go mod verify, go vet ./..., go test -race -count=1 -short ./... launched; last observed VERIFYING. Do not infer guest exit or PASS from receipt. Inspect original output on completion. Final source candidate exported directly from guest, no overwrite of other work.
- One earlier oversized/invalid script admission rejected; read-only inspection verified its target absent before corrected distinct edits. A later concurrent inspection received RESOURCE_BUSY/not admitted, original regression retained.

P1.1/P1.3 source candidate awaiting exact final regression and CI; P1.2 OPEN pending required restricted installed 7.7 evidence; the historical probe upload was reported refused before native admission. No offline enablement, no unconditional P1 R5 PASS. The existing public contract remains 23 Tools / Schema 7. No P2 work started. Next safe action: settle original regression, verify exact candidate CI, retain the restricted gate and evaluate standard installed-product acceptance under AGENTS.md; report any actual unresolved restriction.

## Follow-up evidence and P1.2 R0

See [P1.2 R0 reassessment](NATIVE_FILESYSTEM_P1_2_R0.md). Final guest regression follow-up recovered with exit 0 and exact source blobs matched; all six CI workflows for 597fd9a passed, including full Go race. The original 180s timeout remains recorded. P1.2 R0 research/replanning is complete; restricted installed 7.7 evidence remains missing, and new offline access is not enabled. The historical R5 status above is superseded only for source regression, not native acceptance.

## P1.2 R1–R5 continuation: source contract, lifecycle and connection hardening

Owner authorized the remaining P1 work. Exact input 7125e713e3e7437ae422ab4add1b5c81a873db38; isolated guest worktree /root/pr202-p1-closeout in existing SDK Box 45457608-4b9d-4ee9-a81b-f3a388c3b1ef, original P1 workspace retained. No new Box, shared Host change, affected restricted experiment, CI lane, new Tool/mode, schema, P2 work, merge or release.

### R1 — contract (complete for source scope)

- Current supported access: normalized Running/Ready only, same authorized exact native Box and canonical Guest paths; unsupported states fail closed. Proposed stopped access is rootfs-only on stable never-started/stopped-again fixtures and only for proven backends, no runtime mount or implicit start/Exec. Actual restricted installed 7.7 evidence is mandatory before feature enablement. No approval or evidence for offline enablement was inferred from the documentation cleanup.
- Reuse original mutation claims for create and lifecycle, preserve exclusive-create/no-effect/UNKNOWN dispositions. Reads use an optimistic read-only observation fence over the existing journal, not a long-held Box lock, invented mutation Operation or SQLite schema. Compare same Box incarnation and lifecycle event stamp before/after the SFTP session; unresolved start/stop/delete/update or intervening events invalidate the result. Keep token and exact native state checks. This detects known BoxWeave journal changes, not external Incus actions, filesystem snapshots or all native ABA races.
- Keep the same configured scoped official SDK endpoint. Bound SFTP dial, upgrade, handshake and stream using the session context; close failed or cancelled connections, restore private SDK transport before further calls. Ordinary SDK identity preflight and OS lookups are not a proved universal end-to-end hard deadline.
- Legacy wire shapes and bounds remain. Restricted native oracles and storage caveats in [P1.2 R0](NATIVE_FILESYSTEM_P1_2_R0.md) remain requirements, not proof.

### R2–R4 — source candidate and regression

Exact SDK v7.7.0 source review (original bf3a1c229c64033b6484446b04bbbfc7, c0aa4f47d516d84319e031a2e47eaed4, c7bfe31704468625817e3c691e9a8672 and 4ab04ee0081d3a1519b93da17f4d7333, exit 0) confirmed GetInstanceFileSFTPConn delegates to rawConn, which dials with Background, writes upgrade request and reads HTTP response before handing the connection to caller. The default Unix dialer ignores context. Some upgrade errors return without closing the socket.

- `internal/native/file_connection.go`: check exact SDK-reported configured socket and Project; clone the private transport only during the existing SDK upgrade; use a context-aware dial to that same path and watch the raw connection from acquisition, including failed HTTP upgrade. Restore the original transport. No new endpoint, protocol, privilege or permission check relaxation.
- `internal/state/file_lifecycle.go` and `internal/control/file_tools.go`: exact owned Box lifecycle journal stamp before list/read and after native session closure. Existing scoped actions use the same box:name resource key and exact UUID/incarnation. Unresolved states, including UNKNOWN, reject; subsequent terminal event changes stamp even if the Box power state returns to the same value. Unrelated Exec/other Box not rejected by this fence. No read-side durable effect or schema/index changes. Conservative refusal can occur even when an admitted lifecycle request was cancelled without effect. Not native serialization; external mutations are outside the journal.
- `internal/native/file_connection_test.go`, `file_sdk_upgrade_test.go`: in-memory connection and temporary synthetic Unix listener only. Actual SDK HTTP upgrade success, cancellation before response, refused upgrade, context propagation, restoration, close and wrong socket/Project rejection. No real daemon/permission test.
- `internal/state/file_lifecycle_test.go`: real temporary SQLite, ordinary admission/cancel/claim/UNKNOWN, event-stamp change, other Box/Exec isolation and stale incarnation. The existing Running-only state test remains unchanged; no stopped branch enabled.

| Local evidence | Actual result |
| --- | --- |
| 06d0f6b6cbaccc7e7cb53651391672c1, 0c57ab3ce51836c34cc50e028655a0d7 | Intermediate native source tests exit 0 |
| 5987fa5af9ff090e78f9d983f374fbfc | Native P1 race, exit 0 |
| 13ba9f1c55c42c53a3f53c9071fc5dba | Existing MCP file Tool schema/description checks, exit 0 |
| f3a876e0bd806c70ea903434bbf26171 | SQLite lifecycle and original file create race, exit 0 |
| 00ce17e5caa878b66ca6826879aff9ee | Actual SDK on synthetic listener, race, exit 0 |
| b2afc8cab696bdc26360d31dbc2582c6 | Final expanded focused native/state race and review, exit 0 |
| 171963a264142f45b4bbda3527a87d0b, native 61e8bdf0-453d-4ce5-80c8-db375e9bfd5b | Final diff check, modules verified, go vet ./..., complete short race native (1.142s) and control (29.909s), exit 0; seven source blob hashes verified on export |
| 3f4c7be9fb4da3755d2c12274a8edd56, tracking 389f432fcb8c82cb700e5e7fb8345b32 | Full state race submitted; recover original result, do not infer PASS from receipt |

Prior exact head 7125e71 six workflows PASS (46233963850, 46233963864, 46233963866, 46233963877, 46233963870, 46233963899). Superseded e3530e8 S2 run 46233667566 failed its exact producer PR association check because PR HEAD advanced to 7125e71; latest same-source successor passed. No gate changed. New code requires its own CI, not prior green evidence.

### R5 disposition

P1.1/P1.3: earlier candidate passed all six CI, final focused/native/control source regression passed; exact changed candidate full regression and CI must settle. P1.2: R1 source contract and independent source hardening delivered, focused/synthetic tests passed. Actual stopped-state implementation/enablement and restricted installed 7.7 lifecycle/storage acceptance remain OPEN. Historical upload refusal raw details absent; current scope not independently clarified. No replay or alternate execution of refused work. Required native evidence is not waived, no overall P1 R5 PASS. Existing Running-only behavior and 23 Tools/Schema 7 retained. Next permitted work: settle exact original regression and current CI; obtain clarification of applicable restriction through supported channels and legitimate required product witness before affected native work/enablement. Do not claim native support from the synthetic test or the 7.6 CI baseline.

## P1.2 stopped-state candidate continuation after native evidence

Input 801c70ceb73c2d401331fed0b6958413ef5693ff; prior exact code 93e42b6 and evidence-only 801c70c each have six successful CI workflows. Independent review comment 7252436918 accepted P1.1/P1.3 current source scope and the actual restricted 7.7 native experiment. Accept the original experiment as witnessed, without repeating it; its scope is a nonroot never-started dir-backed stopped container, not installed BoxWeave authorization, stopped-again lifecycle or other backends.

Source work in new detached worktree /root/pr202-p1-offline, existing SDK guest 45457608-4b9d-4ee9-a81b-f3a388c3b1ef. No experiment fixture changes, native probe rerun, new CI lane or installed runtime changes.

- `internal/native/file_state.go`: candidate admission and observation contract. Normalized Running/Ready preserved; proposed Stopped scope requires exact stopped status/code, ordinary container with no saved-state/ephemeral/privileged/custom raw.lxc config, exactly one root disk, no additional disk/device except NICs, matching ready dir pool and exact observed daemon version 7.7. Conservative scope intentionally excludes unverified configurations; no compatibility claim for other versions/backends. Production certification remains false, no runtime argument, environment or alternate endpoint to override it.
- `file.go`, `file_directory.go`, `file_observation.go`: each existing official SDK SFTP session captures its initial power state, observed last-start timestamp and selected stopped root pool. Carry the verifier through listing, read, exclusive create, scan, stat and digest. Recheck exact confined UUID/Project and compare state/start/pool before access, before create dispatch and at existing readback/response boundaries. Retain existing deadlines, closure, durable original create claim, no-effect versus UNKNOWN and read journal checks. No native snapshot, lock or proof against all external ABA races. This is candidate source plumbing, not a claim that stopped calls can currently succeed.
- `file_state_test.go`: pure synthetic API fixtures for candidate state selection, transition/mount/type/saved-state/privilege exclusions, version/pool refusal, state and last-start/pool mismatch, and unchanged closed product gate. No actual new restricted native action.

| Evidence | Result |
| --- | --- |
| 05482ab63527266c855da7e65e382a32 / 56bcaaedea098137a6bbe4dc21a2cb01 | Exact checkout and API field inspection exit 0 |
| bec409d6890c687a5fc50a5c1a7cf91e / 47652917b7291ec646b731c5f7fffd49 | Source changes, focused native tests exit 0 |
| 0c8f31ec2ae9abdfc2d953d4591e0c49 | Test fixture compile failure: nonexistent api.Device type; corrected to map[string]string |
| 9993899f503a099125c62f33e7070947 | Corrected focused P1 race exit 0 |
| 2b056364ff3f8b801782416b765f1401 (native ea19b3e5-42c1-4202-aa85-c89719a35c95) | Final git diff check, module verification, go vet ./..., native/control complete short race (1.143s/29.933s), exit 0; five source blob hashes matched on export |

Initial oversized script returned CALLER_INPUT/INVALID_INPUT, admission unverified. Original work-ref list and source directory inspection found no new admitted receipt or changed files before correcting the input size. This was an ordinary input error, not evidence of a new safety refusal.

Disposition: native feasibility PASS; independent source candidate and affected-package local tests PASS; exact new CI pending. Product stopped access remains unavailable under the existing installed-product acceptance prerequisite. This turn did not perform a distinct installed 7.7 candidate acceptance or establish its applicable execution conditions. The ordinary N2 baseline still selects 7.6; its green results cannot attest stopped product behavior on 7.7. Do not rerun the earlier probe or treat its missing historical error as a permanent feature-wide ban. Require actual applicable authorized installed product evidence (exact revision/digest, service identity, owned Box, never-started/stopped-again file operations and independent readback, lifecycle and cleanup, current authorization and existing regression) before final offline certification. P1 R5 not complete. No new public Tool, schema, host change, P2, merge or release.

## P1.2 installed witness and source certification (2026-11-29)

The earlier checkpoints above are historical. The owner accepts successful actual nested Box evidence within its demonstrated scope. Existing P1.1/P1.3 source signoff remains valid. The independent clean lab `048f5b87-7e04-439e-8c76-0d9f4441e6b3` (pr202-p1-clean-incus77) installed the candidate derived from `bed68701` with only the stopped certification bit changed for testing (installed SHA256 `94b1f5021dedf0ecce3dadce91460da1ecff8de945189fa19675ba5b93c96860`). Signed Incus 7.7 package `1:7.7-ubuntu24.04-202611270613`, nonroot boxweave, restricted user-1001, dir pool and exact owned child `bedb74b9-eb62-4b96-b688-68b6b1c128c7`. Installer/three service activation original `f90d2be7f18e39d24d94f3c64b2ea530`, exit 0; foreign Project denied. Full actual authenticated 23-tool MCP, no parent socket or implicit start.

| Witness | Result |
| --- | --- |
| Stable states `7b0f8eae2382d5dd18d1c7c4a6b84dc7` exit 0 | Never-started, Running and stopped-again list/read/exclusive create, page digest and independent native readback; collision preserves original, replay and refusal, restart persistence. Initial `80e91fa1836561b71d5b82bf2188e398` exit 2 was a client test limit 100 exceeding max 50; corrected and original create reconciled. |
| Actual overlap/cancellation `0925ce01833d8eef0b6c1741296b0f7d` exit 0 | 12 correctly refused reads during each start/stop, both original lifecycle effects SUCCEEDED. Six client-side deadlines cancelled; subsequent list/read/native readback successful. Client deadlines alone do not prove all requests reached the native upgrade; existing deterministic SDK cancellation/connection-close tests supply that distinct source proof. |
| Exclusive write/lifecycle `e4874e82ba1260d8853d95baeb7cec7a` exit 0 | 65536-byte create original `d08b93ae8ebb447a5382437b754b7ea0` DISPATCHING; start returned RESOURCE_BUSY/NOT_ADMITTED pointing to original. Create SUCCEEDED, then start and stop SUCCEEDED; independent native bytes and MCP SHA match. Initial compile typo before effect corrected. |
| Scope and cleanup `9457885ed2a6e9189cb76f518edd0838` exit 0 | Unsafe file delete, invalid paths and limit 51 refused; valid list/read succeeded; owned disposable fixture delete original `4995ae672196bd406e50b60a6defa19f` SUCCEEDED, native inventory empty, stale UUID get/list/read refused. Outer lab and original records retained. |
| Source certification `556a6d1fc0c466832395dd890c6aac8ab9c22d96` | Same tested behavior; enable only the existing exact version/state/pool checks; no broadened scope, tool count or schema change. Updated real observation-branch synthetic fixtures for exact version/pool/driver/refusal and existing cancellation tests. Focused native and state Race, module verify, go vet, diff check original `a27a9e28c0908f9225842dc0242cb7ad` exit 0; all four source blobs independently matched after upload. |

See [original evidence and source locations](https://github.com/vanishs/boxweave/pull/202#issuecomment-7258832491). This proves supervised stable rootfs and observed lifecycle coordination, not hostile concurrent parent rename safety, all external ABA races, snapshots, alternate backend/version support, physical quota or recursive isolation. The existing UNKNOWN mutation and SDK cancellation tests retain their original meaning. Actual client cancellation is not proof of every native connection entering the handshake. No release or merge.

P1.2 scoped installed/native acceptance PASS; source certification delivered. At this checkpoint overall P1 R5 awaited final broad regression and exact candidate CI. The following closure supersedes that pending status.

## P1 R5 final acceptance

**PASS** for the supported P1 scope on exact candidate `6363cd01998c97653e082c6e48c541a99fa0b791` (runtime certification commit `556a6d1fc0c466832395dd890c6aac8ab9c22d96`). Original broad regression `8192d02f64be53409c35ebadf4b0084c` exited 0: native/control/state short Race, full build and diff check passed. [Regression report](https://github.com/vanishs/boxweave/pull/202#issuecomment-7258911153).

All six exact-head GitHub workflows completed successfully: [S1](https://github.com/vanishs/boxweave/actions/runs/46283950040), [quality](https://github.com/vanishs/boxweave/actions/runs/46283950078), [candidate artifacts](https://github.com/vanishs/boxweave/actions/runs/46283950050), [N2](https://github.com/vanishs/boxweave/actions/runs/46283950096) (29/29 successful jobs), [S25](https://github.com/vanishs/boxweave/actions/runs/46283950122), [S2](https://github.com/vanishs/boxweave/actions/runs/46283950044). Candidate artifact workflow had five successful and three release-only skipped jobs; no publication claimed. The installed nested 7.7/dir witness above supplies new-behavior evidence; CI's existing 7.6 baseline does not independently prove 7.7 stopped access. No broader storage/version, physical or hostile isolation claims. P1.1/P1.2/P1.3 and overall R5 accepted for this candidate; no merge, release or P2 authorization follows.
