# MCP capability expansion and composition — research-first development plan

Status: **P0–P9 research and implemented-scope C1–C11 verification complete.** [C7 integrated acceptance and remaining limits](MCP_CAPABILITY_COMPOSITION_C7.md). [P0 survey and evidence](MCP_CAPABILITY_COMPOSITION_P0.md) · [P1 SDK input research and experiments](MCP_CAPABILITY_COMPOSITION_P1.md) · [P2 SDK output research and experiments](MCP_CAPABILITY_COMPOSITION_P2.md) · [P3 operation composition research](MCP_CAPABILITY_COMPOSITION_P3.md) · [P4 conversion and lifecycle research](MCP_CAPABILITY_COMPOSITION_P4.md) · [P5 observation aggregation research](MCP_CAPABILITY_COMPOSITION_P5.md) · [P6 transfer and file research](MCP_CAPABILITY_COMPOSITION_P6.md) · [P7 native call efficiency research](MCP_CAPABILITY_COMPOSITION_P7.md) · [P8 integrated synthesis and C1–C7 plan](MCP_CAPABILITY_COMPOSITION_P8.md) · [P9 independent cross-layer review](MCP_CAPABILITY_COMPOSITION_P9.md). The linked P-stage documents are historical research; the C7 record identifies the tested product revision, actual evidence, deferred work and separate final-head CI status.
Baseline: v1 at 2d2def562a14b5710a69a9f3338b2aeb696dd485 (37 public MCP Tools; Incus SDK v7.7.0; MCP Go SDK v1.8.0). Refresh baseline and live discovery during P0.
Owner direction: retain the 37-tool catalog; broaden the capabilities of existing Tools, particularly by exposing more useful input and output fields from the Incus SDK calls that are already used. Combine this with the full earlier composition, resource conversion, shared implementation and efficiency proposals. Research and experiment first; determine the actual implementation plan only after the research.

## Owner authorization for this work

The owner explicitly authorizes the ordinary development and testing work needed for this PR, including creating, starting, stopping, rebuilding and removing owned disposable development/test Boxes; reusing suitable owned development Boxes; nested BoxWeave/Incus lab deployments, including further nested test layers; building, installing, upgrading and testing candidates within those labs; scoped peer and forward operations between authorized test resources; creating, using and cleaning up owned test images, snapshots, backups, volumes, artifacts and files; installing test dependencies; running scripts, native SDK/API probes, MCP calls, fault/recovery experiments on disposable fixtures and CI; and authenticated remote-client tests of scoped development endpoints when useful. The owner authorizes the routine development actions needed to complete these experiments and the eventual implementation and acceptance within this scope. There is no need for repeated project-document approval of ordinary in-scope lab steps. Existing actual platform authorization, resource ownership and isolation boundaries apply; this authorization is not authority over unrelated resources or the parent/shared host.

## Method and sequencing

P0 is the overall research. P1–P8 are research and exploratory testing, not preassigned product implementation phases. Start from the actual BoxWeave Go source and choose the simplest useful experiment for each question. Speed matters, but the experiment should answer the relevant question about the real implementation rather than a different, simplified system.

Use whichever approach fits the question: static source/SDK analysis, short Python or other scripts for independent Incus/API behavior and MCP client calls, small Go probes using the pinned SDK and reproducing the relevant BoxWeave code path, focused tests invoking existing BoxWeave packages, or temporary Go changes and a candidate build exercised through actual BoxWeave MCP in an owned development Box. A script can establish native API feasibility; it does not by itself establish that BoxWeave's schema, Control, State/Worker, Native, authorization, recovery or output path behaves the same way. For questions depending on these layers, ground findings in the actual Go implementation and choose a suitable way to exercise the relevant path. Existing tests, small prototypes and observed behavior may be sufficient; there is no mandatory language, test environment, experiment ladder or full-build requirement for every topic.

Research prototypes may modify the Go code or build and deploy experimental candidates before C1 when that helps establish feasibility. Keep useful experiments and findings; distinguish exploratory evidence from finished product implementation. If an experiment is blocked, choose another useful approach, record the limitation and continue independent work rather than turning that limitation into a new general restriction.

The phase topics below are a flexible research map, not a predetermined implementation order or an exhaustive checklist. Merge, split, reorder or parallelize related research as useful. Reuse evidence, make proportionate experiments, favor small high-return changes and avoid adding standing process rules, new BDH gates or mandatory intermediate deliverables. The purpose is enough reliable understanding to make a good C-phase plan, not compliance with a research procedure.

During P0–P8, prefer local or lab builds, focused Go tests, scripts and actual MCP/native experiments over repository-wide CI. Do not routinely dispatch CI, rerun workflows or wait for CI results merely to advance research. Use the repository/platform-supported skip-CI mechanism for research-only commits where applicable; if automatic checks still run, continue research without waiting for them. Run CI during C-phase product development and acceptance, or earlier only when it directly answers a material research question that is impractical to resolve otherwise. This is a time-saving preference, not an additional research gate. Existing merge and release checks remain unchanged.

## P0 — Overall survey and opportunity matrix

Inventory the actual tools/list schema and all 37 registered Tools, including resource links and relevant SDK extensions. For each Tool, follow MCP schema -> Control handler -> State/Worker/ledger -> Native -> exact Incus SDK call(s), including subsidiary calls, SFTP and controller-only tools where applicable. Inspect pinned SDK source, request and response types, native API docs, and actual runtime capabilities. Distinguish fields already exposed, fields currently hard-coded, derived or dropped, safely exposable input/output, fields needing additional orchestration, and unsupported or inappropriate fields. Use box_create/box_update InstanceOptions and box_get detail=true/InstanceFull as existing patterns, not as blanket permission for raw passthrough.

Produce a tool-to-SDK matrix with columns: Tool/mode; code path; SDK method/type; current inputs/defaults; unexposed candidate inputs; current output; useful omitted native output; related Tools/resources; capability and verification notes; estimated effort and benefit; research phase/evidence reference. Include all 37 Tools even when no Incus call exists. Identify common functions and shared paths before proposing refactors. Establish a representative baseline of MCP call counts, native calls, payload sizes and real workflows where helpful.

## P1 — Existing SDK input capability exposure

For every existing SDK call in P0, compare the complete request structures and supported native options with what the MCP caller can currently express. Prioritize typed optional fields with minimal changes to the existing call sequence. Research pointer/omission versus false/zero, units, defaults, API extensions, parameter interactions, durable intent/replay and postcondition verification. Check create/update/clone/import shared options; power controls (including configurable stop timeout and restart feasibility); Exec request options; image, snapshot, backup and volume requests (names, expiry, relevant metadata, mount modes, volume snapshot feasibility); file creation metadata and applicable request limits. Investigate additional useful fields rather than treating examples as an exhaustive list. Examine actual Incus acceptance, behavior and errors with suitable probes; use the relevant BoxWeave Go path or a small candidate experiment when the mapping depends on it. Separate straightforward mappings from fields that alter ownership, isolation, resource claims or operation semantics; do not treat those as trivial passthrough.

## P2 — Existing SDK output capability exposure

Compare full native response structs with returned MCP fields, including values read only for verification and then discarded. Research opt-in native detail/field selection and bounded typed projections for Box get/list, state and metrics, images/catalog, volumes/usage/attachments, snapshots, backups, native operations, Exec results and log metadata. Preserve useful native nulls and semantics, provenance, timestamps, completeness and distinguish historical receipts from live observations. Evaluate output size and sensitive/foreign data implications; include only data belonging to the authorized resource, with appropriate projections. Investigate common byte/text formats and tail windows for logs, output and files. Compare actual responses with the current MCP results; identify cheap additional fields, not only new read calls.

## P3 — Resource references, operation continuity and cross-tool composition

Trace real workflows and discover where a response cannot directly feed the next Tool. Research consistent typed resource IDs and links, exact source/target references, operation_list box_id/resource_id/resource_type filters, bounded multi-operation reads and include options in operation_get, complete machine-callable next_action arguments (e.g. stream for Exec output), stdout/stderr batch/tail options, and related resource navigation. Examine recovery and partial results, signed cursors, correlation and reconnect behavior. Compare a small set of realistic agent workflows before and after proposed interfaces. Reuse existing Operation model; assess the cost and benefit of any new ledger fields.

## P4 — Resource conversion, lifecycle and initialization composition

Explore a closed useful Box / Image / Snapshot / Backup / Artifact / Guest File / Volume graph. Existing paths include backup export -> artifact -> image or Box import, and clone through an intermediate image. Research image export, local catalog promotion to an independently owned image, guest file -> artifact and artifact -> guest file without client-side base64 relaying, and other high-value missing conversions. Check format, integrity, ownership and portable data coverage (root-only versus independent volumes), intermediate image lifetime and recovery. Research shared create/clone/import source and options model, optional volume attachment/initialization and readiness checks; consider start/stop/rebuild/snapshot restore composition. Test sequences and partial outcomes rather than assuming atomic multi-step work. Investigate resource-specific combinations such as volume snapshots and read-only attachments where native support is useful.

## P5 — Observation aggregation and query ergonomics

Research box_get include selections for metrics, volumes, peers, forwards, snapshots, backups, operations and readiness; evaluate bounded per-section pagination and observation metadata, and reuse native InstanceFull where it is applicable. Explore box_list filters, batch metrics and partial per-item results. Examine consistent list/detail modes, stable references, cursor/budget handling and file search include/exclude/size filters. Compare separate calls with aggregation using suitable MCP probes against actual BoxWeave or a focused Go prototype where needed. Prefer data already available from the current call chain; measure the additional cost of genuinely new reads.

## P6 — Transfer and file capability composition

Compare file-transfer and artifact staging (begin/chunk/commit/abort), range and digest verification, limits, progress, interrupted transfer, cleanup and final publication. Determine which existing helpers can be reused or extracted into a small common transfer core without losing separate ownership, lifecycle and recovery semantics. Explore direct internal streaming between owned resources, chunk negotiation, progress consistency and bounded memory, text file creation and supported metadata, and file read/search/browse result interoperability. Test interruption, duplicate chunks, digest mismatch and representative larger payloads; distinguish existing exclusive-create guarantees from unproven conditional replacement/deletion. Keep results reproducible and proportionate.

## P7 — Native mutation, shared implementation and call efficiency

Trace UpdateInstance paths for Box configuration, volume attachment, forwards and snapshot restore; compare shared exact-identity reads, ETag and policy checks, typed patch construction, native acknowledgement and verification. Research small common helpers rather than a universal config writer. Compare shared lifecycle, resource, transfer, observation, mutation and operation responsibilities as possible seams, not mandatory new packages. Measure repeated read-only calls (for example box_get readOwned plus GetExactBox), SDK connection setup, fan-out, serialization, payload and caching opportunities; distinguish safely reusable request-local observations from necessary fresh checks at dispatch. Use focused probes and measurements to justify changes; avoid speculative refactoring.

## P8 — Integrated research synthesis and experimental validation

Combine P0–P7 results into an actionable evidence-backed opportunity inventory. Test representative combined workflows: provisioning and readiness with volume data, snapshot/image/backup reuse, portable artifact movement, cross-tool resource references, monitoring and troubleshooting, reconnect and partial/failure handling. Use actual applicable BoxWeave Go paths and native SDK/MCP behavior for representative integrated experiments; distinguish standalone native feasibility from BoxWeave evidence and mark untested candidates as such. Rank candidates by benefit, implementation effort, native feasibility, reliability, compatibility and maintenance cost. Classify as simple existing-input/output exposure, composition, additional native capability, internal optimization, deferred or rejected. Reconcile overlaps and propose the smallest coherent set of product changes.

## P9 — Independent cross-layer review

Owner-requested second review of the proposed implementation: examine cross-layer intent and action handling, real client contracts, schema and upgrade implications, query scalability, crash boundaries, native lab readiness and maintainability. [P9 findings and evidence](MCP_CAPABILITY_COMPOSITION_P9.md) and [Go probes](MCP_CAPABILITY_COMPOSITION_P9_PROBES.md). The C1–C7 plan has been updated directly; P9 is complete, not a new process gate.

## C1–C7 — Evidence-backed product development

The research is complete. [P8 synthesis and implementation plan](MCP_CAPABILITY_COMPOSITION_P8.md) is the current detailed plan, with affected Tools, code paths, dependencies, priorities, verification and remaining technical questions.

| Phase | Grouped work |
|---|---|
| C1 | SDK input/output expansion and small common mutation helpers |
| C2 | Operation continuity, typed resource references and cross-Tool navigation |
| C3 | Selectable observations, batch queries and native call efficiency |
| C4 | File capabilities, Artifact and shared streaming/transfer primitives; [installed acceptance](MCP_CAPABILITY_COMPOSITION_C4.md) |
| C5 | Image import/export, catalog promotion and archive conversion |
| C6 | Lifecycle composition, initialization, Volume attachments and snapshots |
| C7 | Integrated candidate verification, real MCP/native acceptance and relevant CI |

Keep 37 Tools. Follow the owner authorization and flexible technical-first approach above. Combine or reorder related implementation work when useful; record actual unsupported features and proceed with independent work. The phase topics are not additional process gates. P8 records research evidence, not product acceptance.

## Initial source anchors (refresh in P0)

- docs/design/MCP_TOOLS.md and MCP_TOOL_CONTRACTS.md; internal/control/server.go and server_test.go.
- internal/control/box_tools.go, scoped_create.go, box_detail.go, box_metrics.go; internal/native/instance_options.go, box.go, box_detail.go.
- internal/control/environment_tools.go, archive_child_tools.go, volume_tools.go, artifact_tools.go; internal/native/environment_images.go, backup_image.go, archive_children.go, volumes.go.
- internal/control/file_tools.go, file_browse_search.go, file_read_workflow.go, file_transfer_tools.go; internal/native/file_connection.go, file_transfer_copy.go; internal/state/file_transfer_* and artifact_*.
- internal/control/operation_tools.go, operation_output_cancel.go, operation_recover.go, activity_tools.go; internal/state/operation_query.go and worker.go.
- internal/control/forward_tools.go, peer_tools.go, readiness.go, box_logs.go; internal/native/forward.go, readiness.go and box_logs.go.

Initial observations are hypotheses to verify: Create/Clone/Import already converge on admitScopedCreate; Box detail returns native InstanceFull; Start/Stop currently use UpdateInstanceState with a fixed 30-second timeout; resource updates, volume attachment and forwarding share UpdateInstance; file and artifact staging use comparable primitives; operation_list lacks a direct box_id filter; Exec next_action lacks its required stream argument; normal box_get repeats an exact native read. No implementation or test-pass claims are made by this document.

## Follow-up efficiency increment (C8)

After the C7 acceptance, the owner authorized the focused P3/P6/P7/P9 performance follow-up. See [C8 implementation, measured results and installed acceptance](MCP_CAPABILITY_COMPOSITION_C8.md). Implemented scope passes; final-head CI and merge remain separate. No new Tool or Schema change.

## Follow-up transfer increment (C9)

See [C9 implementation, measured larger file transfers and recovery](MCP_CAPABILITY_COMPOSITION_C9.md). Implemented scope passes on the exact installed candidate; final-head CI and merge remain separate. No new Tool or Schema change.

## Follow-up same-call field exposure and efficiency (C11)

The owner requested four implementation steps to close the 37-tool audit findings without expanding the Tool catalog. See [C11 plan and progress](MCP_CAPABILITY_COMPOSITION_C11.md). C10 installed acceptance and completed publication are recorded in [C10](MCP_CAPABILITY_COMPOSITION_C10.md).
