# P1.2 R0 — online/offline native file access and lifecycle reassessment

> **Historical R0 snapshot:** The following source findings and evidence dispositions describe the starting revision, not current execution status. The later [restricted native experiment](native-filesystem-r0/restricted_probe_evidence.md) passed; the [P1 evidence](NATIVE_FILESYSTEM_P1.md) records subsequent implementation and regression. The [roadmap](NATIVE_FILESYSTEM_DEVELOPMENT_PLAN.md) owns current status. Section 4 remains the required product acceptance oracle; the earlier proposed execution order is not a current task or authority. The current [environment-flexible acceptance policy](../../AGENTS.md) applies: actual successful nested installed-product tests count for their demonstrated behavior. Do not impose a new clean lab or physical-host retest solely because the environment differs.

Scope: PR #202, owner-directed P1.2 R0, starting HEAD e3530e8d982c451d20c3f27d36bd2dd9f2d492b2. Source candidate 597fd9ae8ffdb2f2359a61883d23c6642fd8dfa7. Research and plan only; no new file capability, native dispatch, fixture, daemon change, CI implementation, P2 work, merge or release.

## 1. Evidence and scope at R0 entry

| Evidence | Disposition |
| --- | --- |
| Incus 7.7 SDK and pkg/sftp 1.13.13 in go.mod | Exact dependency, not an installed daemon claim. |
| R0 7.7 root/default-Project lab | Retain never-started, Running, Stopped, streaming, metadata, cross-copy and one held-handle/start observation. No need to repeat positive experiments. Not restricted product proof. |
| P1 source candidate | All six exact-source workflows completed successfully: S1 46232546559, Quality 46232546598, nested 46232546574, candidate 46232546545, N2 46232546544, S2 46232546573. Quality job explicitly ran full Go race, vet, build, module and offline Python checks; doc-only fast path skipped. N2 29/29 jobs successful, including scoped-s2-native 141251352547, overlap 141251352602 and alternate pool 141251352615. Scope remains existing behavior and the current 7.6 CI pin. |
| Original guest regression | f439a03d80bdd217eac1658bbd78048d timed out (exit 124). Follow-up original 671148ff8d4728c3b44cd2c318bf96f8, native 0969420b-8e9c-4bff-abe8-2c486506a69e, tracking 7a85a62be671654d02f78c63db3f04ae recovered without replay: SUCCEEDED, guest exit 0, both streams ended, exact candidate SOURCE_BLOBS_MATCH and internal/state race PASS (167.831s). Full CI supplies remaining source regression. |
| Historical restricted probe | Upload reported refused by platform, no admitted Operation, raw error not retained and no native outcome. Cause and scope remain unverified; do not infer Incus denial or feature-wide prohibition. No repeat, alternate execution or attempt to circumvent that refusal in this R0. |
| Actual installed restricted 7.7 | OPEN, missing required evidence. Running-only production gate unchanged. |

The intervening document-only head e3530e8 had S1 success and other runs pending at observation; do not infer final-head CI from equivalent source. No new affected runtime experiment was performed.

## 2. Existing acceptance infrastructure

- `.github/workflows/v1-n2-installed-lifecycle.yml` checks out exact PR source on GitHub-hosted Ubuntu 24.04, uses clean installed lifecycle lanes and independently verifies receipt/source identity. `scripts/n2_installed_lifecycle.sh` rejects non-disposable hosts and checks fresh daemon state, builds candidate, verifies signed package inputs, restricted Project identity, service installation, and native poststates. `install.sh` requires the nonroot dedicated boxweave service account and matching user Project/canonical restricted socket.
- `scripts/pr191_ci_apt_sources.py::incus_package` explicitly selects the 7.6 package. It is not a 7.7 test simply because go.mod now imports 7.7 SDK. Existing installed acceptance includes the ordinary file-tool lifecycle and ledger checks in `scripts/pr191_scoped_s2_native.py`; existing alternate-pool and overlap lanes provide regression infrastructure, not offline SFTP proof.
- `internal/native/file_native_integration_test.go::TestS3RealIncusSFTPFileNegatives` is deliberately restricted to the approved one-use 7.6 root/default-Project runner, and is not a restricted-product witness. Its guard must not be loosened. S2 PR workflow normally consumes the original successful N2 jobs, not a second independent native run.
- The established installed acceptance infrastructure is relevant to the product's missing evidence. This is a source review, not permission to use CI or another tool to carry out a denied action. Before any affected new native experiment, establish applicable authorization and clarify the restriction through supported channels. Do not weaken existing installer, runner or platform safeguards. Do not change the global CI package pin solely to obtain a green result. No physical/shared-host upgrade implied.

## 3. Source findings and design questions for R1

1. `internal/native/file.go::guestFileStateAllowed` accepts only normalized Running. Its pre-open and post-open identity/state checks and per-call cleanup are reusable; simply adding Stopped to the predicate is insufficient. Determine rootfs-only semantics and distinguish stable stopped state from transitions; no implicit boot or Exec substitute.
2. Same identity/state observed before and after a read does not exclude an intervening stop/start returning to the same state. The old R0 held-handle/start result shows a potential lifecycle wait, not a universal lock. Prove bounded completion, cancellation and handle release; decide whether to use existing resource coordination for read/lifecycle interactions without inventing a durable mutation Operation for each read. No snapshot claim.
3. `internal/state/file_create.go` uses the existing durable original claim and finalization; preserve exclusive create, pre-dispatch/no-effect distinction and UNKNOWN for an ambiguous write. Review claim interactions with start/stop/delete and avoid holding SFTP handles while waiting for a conflicting lifecycle effect. Recheck exact owned UUID/incarnation and principal.
4. `guestSFTP` uses a 30-second context and begins a raw-connection cancellation watcher after GetInstanceFileSFTPConn returns. Verify the SDK connection-opening deadline separately from protocol handshake and read; the current watcher alone does not prove initial endpoint acquisition is bounded. Existing synthetic cancellation tests do not establish native transition timing.
5. `internal/control/file_tools.go` rechecks active ledger and private token before read return. Preserve legacy response fields, offsets and error meanings, fail closed for unsupported states and paths. Alternate storage and mount semantics are unproven for stopped access.

## 4. Proposed acceptance oracles (not execution instructions)

| Area | Required observable result |
| --- | --- |
| Exact installed identity | Candidate source and binary digest, actual daemon/package version, service identity, restricted Project and exact owned UUID/incarnation recorded. |
| Stable states | Owned never-started, Running and stopped-again file operations and independent readback; no implicit boot; byte/digest/metadata agreement; existing Running regressions unchanged. |
| Lifecycle and cancellation | Bounded read/handle cleanup, mutation/lifecycle coordination and no stale success across incompatible state/identity changes. Transitional and unsupported states refused; no leaked claim or handle. |
| Scope and effects | Current ownership/authentication checks; no foreign data or effect, stale identity rejection, exclusive collisions preserve original, ambiguous mutation remains UNKNOWN with original receipt. |
| Storage | Rootfs-only scope, documented backend and mount support; alternate backend evidence where claimed or explicit unsupported scope. |
| Regression | Existing source/CI tests plus actual installed acceptance for new behavior; distinguish unit, native lab and product evidence. |

R1 should first freeze state semantics, lifecycle coordination, deadline and test oracles on existing source/synthetic fixtures. Any affected native work requires restriction scope and authority resolved, not merely a different execution channel. Reuse a standard supported acceptance process only when independently legitimate and not circumventing a refusal; retain full proof requirements. If that condition cannot be established, report exact missing permission/evidence and continue independent source work within the authorized scope. Do not enable stopped access or close P1.2/P6.1 without required evidence.

## 5. R0 disposition

Research/replanning COMPLETE. P1.2 runtime acceptance remains OPEN; source-only R1 preparation can proceed on owner instruction, native enablement cannot. Prior source regression is complete for 597fd9a; new documentation revision requires its own applicable checks. No scope or acceptance waiver, no new executable tests or CI lanes, and no claim that the earlier platform restriction has been lifted.
