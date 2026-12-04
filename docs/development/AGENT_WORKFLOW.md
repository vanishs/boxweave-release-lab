# Agent development workflow

Use [AGENTS.md](../../AGENTS.md) for stable boundaries. This workflow is optional and proportional to the requested task.

## Start-of-task checklist
Confirm target/authority, current source and observable acceptance. Inspect relevant code and current contract; consult historical evidence only for a relevant question or original effect. BDH learning review is optional and separate from ordinary delivery. An owner-requested technical-first sequence does not require reading this workflow, starting BDH or reconciling historical plans before an authorized test. Review process constraints afterward only if requested. A historical refusal is evidence of that attempt, not permission to retry the denied action or a blanket prohibition on independently authorized work. Do not restart a historical phase or open unrelated tasks.

## Engineering standards
Use existing mechanisms, preserve ownership and original receipts, make focused changes, and test failure cases without weakening safety. For uncertain effects, reconcile the original before any retry.

## Fast development, strict acceptance
Run applicable format/source checks, then independently authorized installed-native checks if required by the change. Record exact source, binary, environment and observed result; source PASS is not native or release PASS. See [quality gates](../process/QUALITY_GATES.md).

## Development environment and Box lifecycle
Reuse a suitable authorized workspace, including an existing nested Box; local checkout, VM and CI are valid alternatives. A clean host, empty unrelated inventory or identical topology is not a general functional-test prerequisite. Record environment facts, run applicable tests within their supported scope, and accept demonstrated results. On failure, investigate concrete errors and environment differences as hypotheses, use comparisons where useful, and move to a clean environment only when needed for the specific test. Use BoxWeave-on-BoxWeave as a normal development and acceptance route when suitable: create or reuse authorized owned nested Boxes, install the candidate, configure independent MCP authentication and test L1/L2. An explicitly authorized remote-client test may include a supported authenticated temporary tunnel. Do not require duplicate project approvals for routine steps covered by that scope; do not provision or destroy resources merely because a workflow recommends it. Keep parent-host changes and platform approvals separate. The actual installer may refuse an occupied native inventory; record that as an installer result, not a reason to invalidate unrelated passing tests. Follow AGENTS.md and the matching product contract; no bypass of actual safeguards.

## Version, publication and handoff
Follow [versioning and publication](../process/VERSIONING.md): for v1, a public MCP contract change increments X and resets Y; unchanged-contract improvements increment Y. Classify a release delta, not each development commit. When changing the public catalog, schemas, defaults or behavior, keep documentation and focused SDK/wire tests aligned and note the expected version/refresh impact. At release preparation compare the actual prior published contract and candidate; the planned automated comparison is not yet a separate gate. Use ordered RC suffixes for iterations and exact commit/digest for evidence.

Report changes, checks, limitations and any unresolved original IDs. No automatic release, merge, new phase, learning task or indefinite wait. Preserve historical evidence; use [current status](../STATUS.md) for release readiness.
