# PR #213 — C7 integrated lifecycle acceptance

Date: 2026-12-02. Source and installed acceptance baseline: `495429f2e8f76c1dd3b6da14d544c1f12f472650`. Last product-code commit: `a07eae3a2074f7ab70eadc62bf1c7757adf0147f`. The intervening five commits change only four Markdown files (GitHub exact comparison); the C7 documentation update does not change the executable. **PASS for the implemented, documented scoped lifecycle acceptance matrix.** Exact final-head CI and any owner decision to merge/release remain separate. This is not exhaustive fault coverage.

## Fresh source regression and build

Owned development Box pr208-p0-go-survey (08e95578-f550-4f7a-be7e-4d0041eb720b), clean detached exact checkout, Go 1.26.10:
- `go test -p 2 ./...`: all 11 packages PASS, guest exit 0, original operation fcaa13f30bd7d2e2a8414561f234e9f5. State package 162.540s; control, install, recovery, diagnostic and CLI packages all passed.
- `git diff --check b6d804a..HEAD`, exact candidate build and `python3 -m unittest discover -s scripts -p 'test_*.py'`: 530 tests, 96.093s, OK, guest exit 0, operation 4372ab4bd734dbd882ac017adef4b9d0. Candidate version 1.0.0-rc.21.dev.pr213-zzzzc7 (test build only), SHA256 d5ed34c96fb251c44668f81e715945db72ad3df95191952de9a08a2c0883f66d.
- Full local logs retained in /root/pr213-c7-evidence. Initial parallel inspection was NOT_ADMITTED/RESOURCE_BUSY while Go tests ran; original tests were not replayed.

## Installed and interruption evidence

| Scope | Positive installed evidence | Limits |
| --- | --- | --- |
| C1: terminal readiness and multiple blockers | Actual RC18 -> RC20.1 and subsequent L1 live upgrade with retained TIMED_OUT and active work correctly reported; [native follow-up](PR213_LIFECYCLE_NATIVE_FOLLOWUP.md#c1-follow-up-shared-persistent-work-preflight-and-installed-multi-blocker-acceptance). | No universal repair of unproved claims. |
| C2/C3: broken/partial/staged installation | Actual noninstalled read-only diagnosis; final unit and missing manifest real process cuts; missing final native quarantine receipt [6304566 sign-off](https://github.com/vanishs/boxweave/pull/213#issuecomment-7360767625); actual early Stage cut, nine ordered reviewed native steps, real reboot, exact Guard and volatile coordination gate restoration and activation [a07eae3 sign-off](https://github.com/vanishs/boxweave/pull/213#issuecomment-7361406074). | Original intent, candidate and supported native/local evidence required; not arbitrary dependency bootstrap or a new fault injection at every write. |
| C4: upgrade | Actual DRAINING pre-activation cancellation and STARTING resume; exact missing candidate restoration with two workloads [aefd16e sign-off](https://github.com/vanishs/boxweave/pull/213#issuecomment-7360214376); fresh C7 exact candidate upgrade below. | Forward-only; owner explicitly excluded BoxWeave downgrade. Negative downgrade evidence remains valid. |
| C5: uninstall / retirement / reinstall | Actual live drain, NATIVE_RESTORED process cut and resume; reviewed cancellation before first admission; official RC17 historical preimage preparation -> current forward upgrade -> retirement -> reinstall with archived byte-identical preimage [31efdac sign-off](https://github.com/vanishs/boxweave/pull/213#issuecomment-7358996071). | General unproved post-dispatch old-coordinator takeover and all later cleanup cuts not certified. |
| C6: live and offline scoped recovery | Prior signed shared-core tests and installed GC release, Project policy repair, ordinary original settlement and discard; [C6 sign-off](https://github.com/vanishs/boxweave/pull/213#issuecomment-7362402782). | Only implemented proof-bound leaves; no blanket recovery of arbitrary resources. |

Earlier process-cut receipts are reused within their exact demonstrated behavior. C7 did not repeat the previously signed fault injections or the already accepted C6 apply calls.

### Fresh C7 native forward continuity

Owned isolated L1 pr208-c2-final-native (78bda791-3d5d-402e-a043-c4c2dc0595cb), Incus 7.7; installed aefd16e to exact 495429f test candidate.
- Candidate copy 51b4bd64d5d54f1a20fedadd2ba51477 SUCCEEDED, independently verified SHA256. Root-local review 33a78281f9bf6310025826f4a0d25232 guest exit 0: ready=true, blockers=[], owned=2, pending=0, transition=FORWARD, review 2c9b84203ff64cfe79f2eb1a3bc560fc54bba5e33471ddc7dbcbdeb5ea7b0661.
- Actual reviewed upgrade 5c4c5358bd17070d3874dc92932049d9 guest exit 0, phase COMPLETE. All before/after native witness fields equal (boot, structure, runtime, boot_power_matches); sealed logical ledger and external-file digest present. Exact installed binary SHA256 and build-info verified. Independent complete Project/Profile YAML, Incus systemd MainPID and workload name/power-state comparisons equal. pr213-retirement-fixture remains RUNNING; pr213-timeout-fixture remains STOPPED. Doctor ready/native.ready/mcp_ready=true, no active issues, HEALTHY_OBSERVED. Evidence retained in /root/pr213-c7-evidence.
- Initial plan harness used a nonexistent Incus PID file; corrected to actual incus.service MainPID before any upgrade was admitted. No product defect or retry of a dispatched upgrade.

### Fresh post-repair read-only checks

All four independently owned L1 controllers were observed HEALTHY_OBSERVED with ready/native.ready/mcp_ready=true, using their actual installed versions:
- C3 early-native lab 3db6155: fc8023993c8615776aa41dd44ba4779a, guest exit 0, empty Project and issues=[].
- C3 final-receipt/Project CLI lab 6304566: a404fb8259ec3be034b00a1df74bd1f6, exit 0, empty Project and issues=[].
- C4 lab aefd16e before C7 upgrade: 18173980614070ab74e0f59dafbabb9e, exit 0, one running and one stopped Box.
- C114 4fdbc2b: 334c0228dabf3fa523f51da09a8fac8f, exit 0, both previously signed C6 Boxes running; five prior issues correctly classified HISTORICAL/NOT_APPLICABLE and retained. Earlier inspection harness errors (unsupported version subcommand, wrong JSON issue path, mistakenly expecting zero historical issues) corrected with read-only checks; no product mutation or failure inferred.
- Physical storage quota, packet paths, remote tunnel and authenticated remote MCP are not inferred from these Doctor checks. Existing native CI and C6 authenticated evidence remain distinct.

## Current CLI/MCP recovery matrix

| Implemented effect | CLI | MCP | Evidence / scope |
| --- | --- | --- | --- |
| Proved ordinary original settlement | recover --plan/--guided/--apply --issue for supported leaves | inspect/reconcile | Shared Service observation and Store settlement; existing PR211 and full source regressions. MCP also handles supported Create/Delete settlement outside generic local reviewed leaf. |
| Fixed Project repair | recover --project-repair | project_repair_plan/apply | C6 positive both, shared native review/apply core, distinct local/Actor admission and receipt. |
| Explicit abandoned pre-lifecycle UNKNOWN Create | recover --discard-create | discard_create_plan/apply | Shared exact install proof and restricted worker; PR211 native tests, L0 actual MCP abandonment after matching CLI plan. |
| Exec GC coordination hold release | gc-inspect, gc-challenge, gc-release | gc_release_plan/apply | Shared final state transaction, exact stream; C6 positive both, MCP durable replay receipt; local challenge remains local. |
| Offline settlement of remote reviewed attempt | recover --reviewed-resolve with controller stopped | Identical reviewed request for still-authorized Actor | Offline/revoked-Actor takeover is deliberately local; no impersonation. |
| Installation, package/native bootstrap, Stage, service activation, upgrade, retirement | Reviewed local CLI/wrapper paths | Read-only diagnostics/navigation when available | System-level only. |
| Other review-only/unsupported operation domains | Diagnostic observation where available | inspect where available | No new generic unlock or causal settlement inferred from current matching state. |

The C6 parity requirement applies to every implemented CLI user-level repair. It does not turn a review-only or unsupported domain into an implemented recovery leaf. See the updated operator guide and tool contract for exact modes, receipt semantics and examples.

## CI provenance and release status

On the last product-code commit a07eae3, all six remote workflows completed successfully:
- [quality](https://github.com/vanishs/boxweave/actions/runs/46989982993), [S1](https://github.com/vanishs/boxweave/actions/runs/46989983002), [candidate artifacts](https://github.com/vanishs/boxweave/actions/runs/46989983062), [P1b nested lifecycle](https://github.com/vanishs/boxweave/actions/runs/46989983288), [N2 installed lifecycle](https://github.com/vanishs/boxweave/actions/runs/46989983293), [S2 native](https://github.com/vanishs/boxweave/actions/runs/46989982952). N2 included successful scoped-s2-native, scoped-physical-quota, scoped-pr211-local/MCP/automatic and other installed jobs. Earlier APT dependency and provenance failures are superseded by these exact-code successes, not weakened checks.
- At 495429f inspection, quality, S1 and P1b had completed successfully; candidate artifacts/S2 were running and N2 pending. No latest-head CI PASS claim. Final documentation commit requires its own repository CI observation before merge/release; do not substitute earlier run IDs as exact final-head provenance.

C7 integration and documentation sign-off is for this supported matrix. Remaining unsupported cases are described above. Production L0 installation and unrelated resources were not changed; no downgrade, release or merge performed.
