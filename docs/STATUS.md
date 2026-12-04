# Current source and release status

Verified on 2026-12-03 UTC. Publication, source integration, installed version and native acceptance are separate observations.

| Identity | Verified observation |
| --- | --- |
| Stable v1 | Not published; [stable selector](../V1_PUBLISHED_RELEASE) is UNPUBLISHED. |
| Published prerelease | [v1.0.0-rc.21](https://github.com/vanishs/boxweave/releases/tag/v1.0.0-rc.21), published 2026-12-03 at 00:59 UTC. |
| RC21 product baseline | [32bb92b5](https://github.com/vanishs/boxweave/commit/32bb92b5460313d53e1288cf03b59c53355af745), schema 8 and 37 public MCP tools. |
| Latest integrated source at inspection | [2b7ed999](https://github.com/vanishs/boxweave/commit/2b7ed999504db6df5cb739cc4fa8ee95468847aa), #215 test/coverage tooling; no product runtime changes since RC21. |
| Release assets | Linux amd64/arm64 binaries, install.sh, uninstall.sh, release.json and SHA256SUMS; GitHub metadata lists six assets and their digests. Asset bytes were not independently downloaded or verified for this documentation update. |
| Installed host | Query the actual build with host_status or local build-info; no host installation or native acceptance is inferred from publication. |

## What changed since the old RC14 status

- [PR #203](https://github.com/vanishs/boxweave/pull/203): compatible existing Incus environments and reviewed forward-only upgrade baseline; no version rollback or historical-schema migration.
- [PR #204](https://github.com/vanishs/boxweave/pull/204): owned images, clones, snapshots, backups/import, independent volumes and log/metrics capabilities.
- [PR #208](https://github.com/vanishs/boxweave/pull/208): capability composition across the 37-tool surface, with expanded lifecycle, observations, transfers and continuity. See [delivery evidence](development/MCP_CAPABILITY_COMPOSITION_C11.md).
- [PR #211](https://github.com/vanishs/boxweave/pull/211): reviewed Project repair, eligible UNKNOWN Create abandonment, automatic reconciliation, offline takeover and controller service protection. See [recovery acceptance](development/DOCTOR_PROJECT_REPAIR_UNKNOWN_DISCARD.md).

## Readiness and limitations

RC21 is a development candidate, not stable S5 or HOST_GO qualification. RC21 release N2 29/29 and release workflow 8/8 passed; #215 adds portable/specialist and local credential evidence. Physical quota, public/physical network, target compatibility and exact final stable acceptance remain separate. See [active #170 release preparation](development/V1_STABLE_PUBLICATION_PLAN_2026-11-21.md) for current dispositions. No stable publication is asserted.

The previous status snapshot, including the RC14-era failures, branch-protection observations and older release evidence, is preserved at [the pre-refresh revision](https://github.com/vanishs/boxweave/blob/45183c28059a03d56deb575d609e0411cc79826e/docs/STATUS.md). It describes its original observations, not current readiness. At the 2026-12-03 inspection, ruleset 26842628 was active with strict quality-gate, PR and no bypass. The current stable workflow no longer implements the historical dual-signature ceremony; see the active plan.

Start with [quick start](getting-started/QUICK_START.md), [installation](getting-started/MANUAL_INSTALL.md), [usage](getting-started/USE_BOXWEAVE.md) or [release evidence](verification/ACCEPTANCE.md).
