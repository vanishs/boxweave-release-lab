# Native Filesystem — owner architecture decisions

Status: explicit owner decisions recorded 2026-11-28 for PR #202. This record supersedes earlier *pending approval* language for all six approved design-level topics. It does not authorize formal implementation, product enablement, merge, publication, existing host upgrade, or database reset. Existing product contract remains authoritative until an approved implementation is verified. See [architecture walkthrough](NATIVE_FILESYSTEM_ARCHITECTURE.md), [design](NATIVE_FILESYSTEM_DESIGN.md), [R0 contract candidate](NATIVE_FILESYSTEM_R0_CONTRACT.md), and [lab evidence](NATIVE_FILESYSTEM_R0_LAB.md).

**Development execution roadmap:** [NATIVE_FILESYSTEM_DEVELOPMENT_PLAN.md](NATIVE_FILESYSTEM_DEVELOPMENT_PLAN.md) defines seven P blocks, twenty substages, a dedicated R0 research round for every substage, R1–R5 gates, parallel dependencies and initial progress. It supersedes earlier coarse scheduling text; approved decisions and measured evidence remain authoritative. The owner subsequently authorized P0, its independent redo and P1; later P blocks still require applicable instruction.

## 1. Approved decisions

| Topic | Owner decision | Consequence / limit |
| --- | --- | --- |
| D01 Public Tool organization | Approve workflow-oriented 25-tool target | Enhance existing list/read/apply and add search/transfer; retain the other 20 Tools. Resources are not counted as Tools. Exact schemas remain subject to review and acceptance. |
| D02 SQLite and compatibility | Approve Schema 8, retain fresh-install policy | Design minimal transfer metadata and range linkage in existing SQLite. No automatic migration, reset, purge or destruction of Schema 7, and no loss of unresolved originals. Installer, retirement and recovery must be reviewed and tested. |
| D03 Existing-file editing | Approve research into alternative edit semantics, separate review before implementation | Study useful explicitly bounded non-CAS semantics without claiming strict conditional update. Existing fail-closed replace/delete and append deferrals remain. Research approval does not approve an actual write mode. |
| D04 MCP Go SDK | Allow an accepted 1.9 prerelease into a release candidate | Exact version must pass applicable acceptance; stable 1.8 fallback remains available. No approval to publish a release or to upgrade a deployed host. |
| D05 MCP Files Extension | Parallel experiment, not required for release | Keep core Resources, Tools fallback and Transfer Core independent. No experimental capability advertised until actual negotiation and security/client evidence. |
| D06 Budgets | Authorize adjustment based on experiments | Choose bounded native, JSON, model-visible, staging and quota budgets from measured evidence, rather than freezing illustrative R0 values. No unlimited size/concurrency, unverified physical quota or shared-host stress authority. |

## 2. Approved owner decision: D01 public Tool organization

Following the earlier uncertain / revisit response, the owner explicitly approved the 25-tool workflow-oriented target and instructed that formal implementation must not start yet. The existing implemented catalog remains 23 Tools until an authorized implementation is verified. The approved future scope is 25, not a blanket authorization to register Tools now or redesign the whole catalog.

At exact current catalog ([MCP_TOOLS](../design/MCP_TOOLS.md)): 9 Box lifecycle/Exec/readiness Tools, 3 file Tools, 6 Operation/Activity Tools, 4 network Tools, 1 host_status. The 20 non-file Tools remain outside the proposed change.

Three candidates considered before selection (retained for rationale):

| Candidate | File Tools / total | Shape | Tradeoff |
| --- | --- | --- | --- |
| Compact | 3 / 23 | list includes search, read includes bounded retrieval/status, apply includes transfer mutation modes | Fewer named Tools; substantially larger and less coherent per-tool schemas, discovery descriptions, and mode combinations. |
| Workflow-oriented (approved) | 5 / 25 | list, search, read, apply, transfer | Search and multi-request/cross-Box transfer discoverable by intent; preserve three existing names, no whole-catalog redesign. |
| Fine-grained | 7 / 27 (illustrative) | list, search, read, apply, copy, upload, download | Simpler individual schemas and clearer read/mutate annotation separation for download; more names and potentially duplicated transfer lifecycle description. Evaluate only if five-tool schema proves too complex. |

Resources are a distinct MCP surface, not counted as Tools. They can carry references and bounded reads but do not replace a Tool-based search or durable transfer admission for clients without Resources. Tool count alone is not a measured token/call cost. Discovery schema size, ambiguous mode selection, errors, actual task success and calls matter more. No claimed efficiency comparison from these examples.

Approved 25-tool target: list = where/what; search = locate relevant content; read = retrieve bounded bytes/text/preview; apply = supported file changes; transfer = admitted data movement/staging/commit. Read-only preview (if separately approved) and bounded retrieval stay on read surfaces; transfer-status uses the existing operation_get projection, rather than mislabel a mixed mutation Tool as read-only. A transfer action that reserves staging or changes durable state remains a mutation; no long-lived Box lock while waiting for chunks. No claim of complete existing-file edit or direct external client upload availability.

Illustrative task: locate a code symbol, read relevant lines, create a new test, run existing Exec, copy a built artifact to another owned Box. All three catalog shapes could perform the task, but compact routing requires multiple unrelated modes under list/apply, while fine-grained routing may require more names and coordination. Exact invocation count is not guaranteed by tool count.

Proposed review criteria before wire freeze: strict mutually exclusive typed modes, bounded schemas, read/mutate classification, backwards compatibility with the three existing names/defaults, Tools-only client usability, truthful unsupported modes, and measured matched Agent tasks. Keep the approved 25-tool target. If subsequent schema design demonstrates a materially better organization, return to owner before changing that approved target.

## 3. Authority and remaining gates

Original decision record was documentation-only. The owner subsequently explicitly authorized P0, independent P0 redo and P1. All six decisions D01–D06 are approved at design level and do not substitute for stage acceptance. Required restricted nonroot Project evidence remains missing; actual external client support, integrated durable recovery, full native/CI and release acceptance remain unproved. Historical probe details belong to the R0 lab record, not owner architecture decisions. Apply AGENTS.md to current authority and restrictions. Preserve prior negative append and CAS evidence. These architecture decisions alone do not authorize runtime feature implementation, deployed changes, merge or publication. P0 authorization separately covers baseline dependency work and contract research; P1 authorization covers its defined implementation and verification scope.
