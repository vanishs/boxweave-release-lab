# Current development and acceptance plan

Use [current status](../STATUS.md) for exact source, published version and installed identity. S1–S5 and S2.5 milestone cards are historical; do not restart completed phases from old handoffs. Scoped Peer N1–N5, Doctor/Recover D0–D5, installation incident closure, scoped retirement and clean reinstall have merged. Prior results retain exact evidence scope.

## Merged consolidation, acceptance still open

[PR #191](https://github.com/vanishs/boxweave/pull/191) integrated the
fresh-only schema-7 architecture into v1. See the actual current
[status and CI evidence](../STATUS.md). The former draft plan and
[progress](../development/CONSOLIDATION_PROGRESS.md) preserve historical
development decisions, not current merge state. The
[acceptance ledger](../development/CONSOLIDATION_ACCEPTANCE.md) retains
all mandatory obligations. Previous H/C01/C04/C11 and independent acceptance results are revision-bound. The two old Install tests were replaced on PR #198; exact-head verification remains outstanding. Do not treat source integration as a waiver. Formal publication [#170](https://github.com/vanishs/boxweave/pull/170)
must be reconciled with the current fresh-only architecture.

## Next authorized work after candidate acceptance

Use the [version policy](VERSIONING.md) for release preparation: classify MCP contract differences as Minor, unchanged-contract improvements as Patch, and use ordered RC iterations. The planned catalog comparison is a release-tooling improvement, not another development phase or mandatory precondition for unrelated work.

- Verify the exact authorized candidate and its immutable release assets; only then perform separately authorized Host recreation/deployment. Preserve unresolved native originals and dependencies.
- For defects or owner-approved features, open a bounded PR, inspect existing evidence, reproduce in authorized disposable Box/CI, implement/test/fix/retest, record exact receipts and limitations, and pass applicable CI before merge.
- Before stable v1 reconcile [acceptance](../verification/ACCEPTANCE.md), [risks](../verification/OPEN_RISKS.md), current installed/native evidence and [versioning](VERSIONING.md). Prior bounded substitutions remain scoped; do not infer physical acceptance.

See [phase protocol](../development/PHASE_EXECUTION_PROTOCOL.md), [workflow](../development/AGENT_WORKFLOW.md), [quality](QUALITY_GATES.md) and [historical phase cards](../history/development/phases/README.md).
