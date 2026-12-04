# C6 Lifecycle and Volume composition

This candidate implements the explicit stopped-create → attach → start →
readiness flow using existing Tools. Each step has its own original; no
implicit rollback, cross-step worker claim, or operation replay. Read-only
attach persists mode in the original and compares the exact native device
on dispatch, readback and recovery. Detached Volume snapshot create,
restore and delete use one managed parent and an immutable child ID.
Restore uses Incus' synchronous acknowledgement and does not prune
newer snapshots. Explicit restart uses a distinct durable original with
the exact native restart task and Running poststate; readiness is separate.

The installed MCP witness extends the existing volume lane: a rejected
attachment leaves the stopped Box available, volume copy retains independent
data, snapshot restore brings back the original marker, native read-only
mount and write refusal are checked, and restart must replace PID 1.
The marker `PR208_C6_MCP_LIFECYCLE_VOLUME=PASS` refers only to an executed,
successful installed test. Source tests cover read-only recovery and
snapshot identity, exact-parent admission and original settlement.
No tool count or SQLite schema change. No merge or release implied.

Deferred: optional single-request initialization, history-inclusive copy,
root archives with external volumes attached, snapshot expiry modification,
and backend variants not demonstrated by this witness. Root archive
preconditions are unchanged. C7 integrated acceptance remains separate.

## Installed acceptance — 2026-12-01

Exact source: `612aad9f18c561b666e42297265af728c7d856c3`. The development Box built
`1.0.0-dev.pr208-c6.1` with SHA256
`2e07c21c9efec23251cd4b1acccda879000a5cc93e314e693442d618310e9633`.
All 11 Go packages passed `go test ./...`; `go vet ./...` and build
completed (original `e223805bbe702b093707b51111529a5e`, guest exit 0).
The official forward upgrade completed
(`a1b8042c16191ab8427b7e8692405a83`, guest exit 0).
All five existing Boxes were retained; native before/after structure and
runtime hashes matched. Authenticated public MCP reported the expected
build and readiness. Native storage driver: dir.

The installed authenticated MCP program
`9bde5553c574d9d08c805988ba590208` completed with guest exit 0.
On the exact test Box and independently owned Volume:

- Stopped-create → attach → start → readiness → guest write was witnessed
  with originals `879f4dfdd2be47f14429c362bd0d164f`,
  `7bd331ce7b148e961ab3a1e6239740aa`,
  `87d95d0144897c6828de32dcfa28ffc6`,
  `b5dbe079873fe9f8e98e886ad2a8f112` and
  `065964fbf94a4e39a1c4b7897611c7d1` on the preceding installed build.
- Snapshot create/list `5882d20bd306a0e384bd9b66c8b225cb`,
  actual guest data mutation `50522808cd6b61116e5ac654c46dfe0e`,
  synchronous restore `4b3ac4b35af4edbb9a5f6ef28fe5d747`,
  restored digest `5bb45ceb1887a667ea6c7aa2ffe0d787`, deletion
  `2cb799860ae04d7aa250e885449f48cd` and empty listing passed.
  Original and restored SHA256:
  `e8bc801af5c631921d74fb8c0cb782c82503bdbb9bd29b045547057358449d80`.
- Read-only attach `cd72ee4b5f5cbf020369b4e0144496e5`;
  ledger/native readback reported readonly=true. Guest mount reported ro,
  write attempt failed and no file appeared
  (`b4482dfafb0cf0786608012f36b48e39`, guest exit 0).
- Restart `75ff095eaf6aa9f09eb191fcb96ae8bb` succeeded with exact native
  restart ID `f0e20818-6c84-4426-ad09-4063bdc2137f`. Guest PID 1 start
  tick changed 90060337 → 90060881; readiness original
  `7e5919f00e3fb06764a63e2335c6a72c` succeeded.
- After client schema refresh, public OAuth MCP snapshot creation
  `cef79dac68e2b25d05be85e1d5b42864` succeeded and listing confirmed
  availability. Public MCP Volume copy
  `faf9f92486094c7fdbcae891cf701fe5` had a distinct identity and no
  copied managed snapshots. Its initial marker matched the source;
  modification `664247c5eca31c6a4dcb7f608b0b32a0` produced SHA256
  `489dfe8d3654eae03d21ace6504546c1d1796b06426960ffe2fb8deac9ff4eb6`.
  The original retained its initial SHA256 on independent remount
  (`04d2a71e3e2f8c2ae578b3ef79a1f4da`, guest exit 0).
  Test Box stopped and both Volumes detached; fixtures retained for C7.

Exact-head installed CI job [scoped-s2-native](https://github.com/vanishs/boxweave/actions/runs/46706336779/job/142853392645)
also succeeded and emitted `PR208_C6_MCP_LIFECYCLE_VOLUME=PASS`, including
the rejected attachment and copy witness. This independently covers the
installed test lane. Five of seven exact-head workflows passed. N2's
scoped-physical-quota job reported native used bytes 2147487744 versus
limit 2147483648 (4096 bytes above the limit after 12 reads); S2's crosswalk
failed solely on that required job. This is a remaining CI issue, not
evidence of C6 failure or a reason to relax the quota test. No all-CI PASS
or backend-general acceptance claimed.

Submission reconciliation: this record is additive to the already
implemented C6 at the exact PR head. An earlier parallel working tree
was not merged or substituted: the accepted source already implements
the same lifecycle, durable snapshot identity/recovery, readonly and
restart contracts, with strict wire tests and a newer-sibling restore
guard. No source or existing acceptance contract is replaced here.

## Recovered restore-policy guard — 2026-12-01

The PR #208 worktree audit against `92051b1` found an omitted portion
of the earlier parallel C6 restore implementation in the owned
`pr208-p0-go-survey` Box (`/root/pr208/c6`). Recover only that portion
on top of the accepted implementation: before a custom Volume snapshot
restore, read the exact storage pool and check the effective
`zfs.remove_snapshots`, `linstor.remove_snapshots` and
`truenas.remove_snapshots` settings. Match Incus v7.7.0
`Volume.ExpandedConfig` (explicit Volume config takes precedence over
the pool's `volume.*` default) and `util.IsFalseOrEmpty` semantics;
reject enabled or unknown values. Do not modify any pool or Volume
configuration. Retain the existing qcow2, ETag, ownership, detached
Volume, exact snapshot identity and newer/same-time sibling checks,
and the restore-only native request with nil config.

The new `TestC6SnapshotRestoreNoImplicitDeletion` covers each of the
three keys, direct and inherited values, explicit false overrides,
and invalid or whitespace values. Focused C6 tests, all 11 Go packages
(`go test ./...`), and `go vet ./...` passed in the isolated audit
worktree (original `a061093ca14c4d4e8bc884ba4c1487db`, guest exit 0).
`git diff --check` passed. A separate opt-in C3 synthetic lab test did
not reach native requests: its nonroot guest account lacks the Incus
user group (`e45fdf9033af7c23c4bf0fa5e2d0a1de`,
`INCUS_USER_GROUP_REQUIRED`). No permission changes or test bypasses
were made. This is source and unit-test evidence, not installed
ZFS/LINSTOR/TrueNAS acceptance; the previously recorded dir-driver
witness remains scoped to its original revision. Backend-specific
native regression coverage and fresh CI remain outstanding.
