# Native Filesystem — development roadmap

Status: P0, P1, P2 and P3 authorized for PR #202; base v1 at 82f0d4fdb0be1bd0e0681f39df70f6bcc13a4f3b. The owner approved all six architecture decisions and subsequently authorized the complete P0 block. See the [authoritative P0 contracts](NATIVE_FILESYSTEM_P0_CONTRACT.md) and [independent redo evidence](NATIVE_FILESYSTEM_P0_REDO.md) for its scope and evidence.

## 1. Reading and authority

- [Owner decisions](NATIVE_FILESYSTEM_OWNER_DECISIONS.md): binding design-level choices D01–D06.
- [Architecture walkthrough](NATIVE_FILESYSTEM_ARCHITECTURE.md): concepts, examples and relationship diagrams.
- [P0 contract](NATIVE_FILESYSTEM_P0_CONTRACT.md): single implementation authority for shared contracts. [Design](NATIVE_FILESYSTEM_DESIGN.md) and [historical R0 candidate](NATIVE_FILESYSTEM_R0_CONTRACT.md) provide context, not competing specifications.
- [Initial R0 lab](NATIVE_FILESYSTEM_R0_LAB.md): measured evidence, original receipts, exact source and retained failures.
- This roadmap is the canonical execution order and progress checklist for the filesystem workstream; it supersedes older coarse P0–P6 scheduling descriptions, not product boundaries or evidence. P3 candidate registers 24 Tools and retains Schema 7. Future authorized target is 25 Tools and Schema 8, fresh-only.

## 2. Execution model: P blocks, substages, R rounds

A P block is a coherent delivery area. P0.1, P0.2, etc. are independently scoped substages. Each substage has its own R0 research and R1–R5 delivery cycle. R0 is not implementation: inspect exact source and upstream tags, learn from proven examples, run the smallest necessary isolated probes when authorized, identify reusable code, risks, inputs/outputs and exit evidence, and revise the substage before implementation. Previous valid R0 evidence can satisfy a research question; do not repeat it just to produce another log.

| Round | Purpose | Exit artifact / evidence |
| --- | --- | --- |
| R0 | Research and replan | Current revision, existing evidence, specific unresolved questions, small probe or documented fallback, minimal implementation path, dependencies and acceptance oracle. |
| R1 | Freeze local contract and test plan | Scope, interfaces/invariants, compatibility, named tests and failure expectations; record exact target and authority. Reuse approved decisions, do not ask the owner to approve them again. |
| R2 | Implement smallest coherent slice | Focused production change and deterministic tests in existing packages, preserve legacy behavior. |
| R3 | Integrate, exercise, correct | Actual applicable source/native tests and failures; fix concrete causes, run independent lanes during long jobs. No false PASS from an admitted Operation. |
| R4 | Consolidate and candidate validation | Reconcile source and evidence, documentation, regressions and applicable CI; no duplicated workflows or speculative cleanup. |
| R5 | Substage acceptance | Check R1 oracle against actual results and exact revision; accepted, scoped-deferred or blocked with cause and next safe action. P6 includes independent overall review. |

Round commands: `P1.2 R0`, `P1.2 R1`, `P1.2 R2/R3` and `P1.2 R5`. User may authorize an entire substage or P block; do not require a new message for each trivial step if the requested scope already authorizes it. Aim for one to three coherent work passes per round, not a guarantee of a fixed number of tool calls or completion under a blocker. R1/R2 or R3/R4 may be grouped when their gates are actually met; never skip the research or acceptance criteria. R0 can conclude with a bounded fallback, not an invented solution. For blocker diagnosis, authority and safe continuation, follow AGENTS.md. Keep missing acceptance evidence distinct from a failed historical method; continue independent authorized work and do not promote unverified features.

## 3. Delivery blocks and dependencies

```mermaid
flowchart TD
  P0["P0 Baseline and contracts"] --> P1["P1 Native filesystem core"]
  P0 --> E["P3.3 Alternative editing research"]
  P1 --> P2["P2 MCP Resources"]
  P1 --> P3["P3 Agent file workflows"]
  P1 --> P4["P4 Native transfer and recovery"]
  E -.-> G{"Separate owner approval"}
  G -.-> P3
  P0 -.-> P5["P5 Experimental Files research"]
  P2 --> P6["P6 Combined acceptance"]
  P3 --> P6
  P4 --> P6
  P2 -.-> P5
  P4 -.-> P5
  P5 -.-> P6
```

Solid edges are baseline dependencies; dashed edges are optional research/conditional integration. P2, P3 and P4 may proceed in parallel once the required shared core contract is stable and changes have disjoint ownership. P4 schema planning and P5 draft research can begin earlier without enabling new runtime behavior. P3.3 can be researched independently; no existing-file edit implementation without separate owner approval. P5 cannot block baseline acceptance. R0 research for later substages can run while earlier authorized CI or native work runs, but feature enablement and R5 acceptance require their actual prerequisites. No new CI workflow per substage.

### P0 — Technical baseline and contract freeze

Goal: isolate dependency changes from new features and settle shared contracts. No implicit host upgrade.

| Substage | R0 research (first) | R1–R4 delivery scope | R5 acceptance / dependencies |
| --- | --- | --- | --- |
| P0.1 Dependency baseline | Reuse exact-source 7.7/SFTP/Go and MCP 1.8/1.9 comparisons; inspect exact resolved modules, upstream behavior changes, indirect dependencies, supported installed daemon/API range and existing installer gates. | Select exact tested versions; isolated dependency-only changes; source build, vet, full applicable tests and native compatibility plan. | Exact go.mod/go.sum, build identity and relevant regression evidence; prerelease allowed only if accepted, stable fallback recorded. No deployed upgrade. |
| P0.2 Public contract and capability matrix | Compare current strict Tool schemas/annotations and owner-approved 25-tool target; examine compatibility, mode ambiguity, resources URI shape, error/coverage vocabulary, actual client constraints. | Freeze shared types/modes, legacy defaults, read vs mutate boundaries, capability and error contract; contract tests before registering new tools. | Five-file-tool contract, other 20 unchanged, deterministic schema and compatibility oracles. No premature advertisement of unimplemented modes. Depends on approved D01. |
| P0.3 Schema 8 and recovery design | Inspect Schema 7 exact DDL, Operation claims, startup/retirement/GC, installer and state compatibility; reuse local recovery proof; decide minimal metadata and private stage lifecycle, failure windows and quota rules. | Design reviewed DDL/associations, compatibility matrix, stage ownership and cleanup, fixture/test plan; actual schema implementation reserved for P4.2. | Schema 8 fresh-only contract; no automatic migration/reset/deletion, original receipts retained; state/installer/recovery/retirement test obligations enumerated. Depends on approved D02. |

P0 redo source/dependency and design gates are evaluated separately from the unresolved restricted 7.7 installed gate. This is conditional development readiness, not unconditional P0/native acceptance; preserve the mandatory witness for P1.2/P6.1. No later block starts without applicable instruction.

### P1 — Unified native filesystem core

Goal: one bounded official Incus SFTP path for Tools, Resources and Transfer. No guest service, host filesystem access or silent Exec substitution.

| Substage | R0 research (first) | R1–R4 delivery scope | R5 acceptance / dependencies |
| --- | --- | --- | --- |
| P1.1 Identity, path and connection lifecycle | Reuse current native path policy and 7.7 lifecycle evidence; examine exact UUID/incarnation/Project checks, handle lifetime, cancellation and claim integration, supervised-guest limits. | Shared native session/path helpers and authorization/identity checks; close handles, bounded deadlines, no global sessions or transitional state reuse. | Legacy read/create compatibility, deterministic invalid-path/state/identity negatives, bounded cleanup. Depends P0.1/P0.2. |
| P1.2 Online/offline access and lifecycle | Reuse never-started/Running/Stopped and 32 MiB persistence witnesses; identify rootfs vs runtime mounts, restricted nonroot/alternate storage and transition evidence gaps. | Implement proven state support and lifecycle coordination, exact native revalidation, state refusal/capability handling; separate tests and safe installed witness. | Authorized installed-product proof of the proposed stopped behavior before certification; lifecycle races and cleanup tested; unsupported states fail closed. Native feasibility evidence is already available. Acceptance is about actual product behavior, not replay of a historical probe. Depends P1.1. |
| P1.3 Bounds, metadata and streaming primitives | Reuse 32 KiB partial-list failure, offset EOF and UTF-8/mode/mtime probes; study eager ReadDir, scan budgets, special files and stream cancellation. | Shared bounded read/stat/enumeration, observed digest, streaming buffers, explicit incomplete coverage, limit accounting and metadata representation. | Bounds and malformed/partial input oracles; aggregate budget, no silent truncation, no snapshot or power-loss claim. Depends P1.1; can prepare while P1.2 installed acceptance is open. |

A source-ready P1 slice may be recorded without declaring its restricted installed-runtime gate passed. Other source-only or synthetic research can continue against reviewed contracts; do not enable offline/new native behavior without actual required evidence.

### P2 — MCP-native Resources

Goal: native MCP resources and Tools fallback on one read core; no per-file global registry.

| Substage | R0 research (first) | R1–R4 delivery scope | R5 acceptance / dependencies |
| --- | --- | --- | --- |
| P2.1 URI and Resource discovery | Reuse SDK core tests; examine RFC6570 matching/roundtrip, canonical encoding, generic template discovery, identity and old/new protocol behavior. | Canonical URI/parser and static templates; typed ResourceLink generation, strict rejection of ambiguous paths, no private name enumeration. | Exact path/incarnation roundtrip, malformed URI and unauthorized discovery negatives, no extra Tools. Depends P0.2 and P1.1. |
| P2.2 Bounded Resources read and client compatibility | Study actual product request principal, resource cache hints, text/blob and response budgets, real client availability and legacy Tools fallback; reuse 1 MiB loopback and 4 MiB request evidence only in their scope. | Shared read core, per-request auth/revalidation, private zero TTL, bounded JSON response, fallback and resource error behavior. | Product HTTP auth/revocation/legacy-current and bounded binary/text tests; real client witness or explicitly scoped unsupported-client fallback, no claim that references bypass model bytes. Depends P2.1/P1.3; native enabling follows P1.2. |

Subscription/notification support is not baseline; research only if actual negotiated client support justifies it.

### P3 — Agent file workflows

Goal: reduce repetitive file calls without hiding unsupported editing semantics.

| Substage | R0 research (first) | R1–R4 delivery scope | R5 acceptance / dependencies |
| --- | --- | --- | --- |
| P3.1 Browse and search | Study existing list/cursor, bounded tree/stat, RE2/literal matching, line limits and large-repo behavior; compare native round trips with realistic Agent tasks. | Extend box_file_list; implement box_file_search with filename/text/regex and explicit coverage; share limits and links when P2 ready. | Strict modes and legacy list compatibility, partial scan/zero-match honesty, deterministic bounds/regex errors. Introduce search only when supported (intermediate catalog 24), final 25 after transfer. Depends P0.2/P1.3. |
| P3.2 Text, lines, batch and new-file apply | Reuse UTF-8/CRLF/EOF/metadata evidence; study aggregate response and batch ordering, exclusive mkdir/create and existing collision semantics. | Extend box_file_read (bytes/text/lines/head/tail/batch/digest); enhance box_file_apply only with proven new-file/directory modes and ordered results. | Legacy defaults unchanged, byte-exact reads, aggregate cap, collision and partial batch evidence, correct read/mutation classification. Depends P1.1/P1.3. |
| P3.3 Editing semantics research and approval gate | Inspect exact native append failure, existing CAS counterexample, rename/hardlink semantics and proven external agent editing patterns. Compare read-only preview and explicitly labeled alternatives; identify guarantees, concurrency/failure/recovery limits and actual utility. | R1 produces decision memo and bounded preview contract. R2–R4 may implement read-only preview only if separately authorized by the current development instruction; do not implement any new existing-file mutation mode before explicit owner review of the alternative contract. If approval not given, defer it and retain UNSUPPORTED. | Preview does not mutate or create mutation Operations; record owner decision or deferred scope. Strict CAS and append remain unsupported absent proof and applicable approval. Independent research can start after P0.2; preview implementation uses P1.3. |

No editing approval is implied by the approved 25-tool catalog. Do not block discovery/read/new-file delivery on P3.3's unresolved mutation alternatives.

### P4 — Direct transfer, persistent staging and recovery

Goal: one transfer core, original Operation receipts, bounded private staging, no model-byte relay for direct Box-to-Box copy. Transfer metadata uses approved Schema 8; payload bytes stay outside SQLite.

| Substage | R0 research (first) | R1–R4 delivery scope | R5 acceptance / dependencies |
| --- | --- | --- | --- |
| P4.1 Native direct copy and publication | Reuse stopped-to-stopped 8 MiB copy/reconnect, 32 MiB stream, overwrite/Hardlink and missing fsync observations. Research exact source consistency, two-Box claims, no-clobber and ambiguous effect semantics. | Internal bounded same/across-owned-Box copy, source/target revalidation, verified digest, honest exclusive create/publication contract. No production hardlink publication without separate proof. | Source/target identity, collision, interrupted copy and claim ordering; no unproved CAS/atomic visibility/durability. Depends P1; source work can use reviewed primitives while P1.2 native gate open. |
| P4.2 Schema 8, stage reservation and startup | Revisit approved P0.3 design against actual implementation; examine strict schema validation, filesystem/database sync ordering, service identity, stage path, accounting and restart/retirement. | Implement fresh-only Schema 8 and minimal transfer/range associations, private stage allocation and bounded reservations, original Operation intent/claims, integration with installer/startup/retirement. | Fresh database and exact schema pass; Schema 7 preserved/refused; no implicit reset; durable reservation and stage identity, quota/retirement oracles. Depends P0.3; can parallel P4.1 with disjoint files. |
| P4.3 Transfer Tool and bounded client upload/download | Research current/prerelease MCP wire sizes and actual connector limits, manifest validation, chunk idempotency/overlap, status/read vs mutate, stage/commit claims and typed recovery. | Add box_file_transfer with proven copy/staging actions, integrate begin/chunk/commit/abort; bounded status/read retrieval via existing read surfaces; manifest if proved within scope; no fake direct external transport. | Final 25-tool discovery, backward compatibility, duplicate/conflict/range/whole digest tests, no long-held Box claim while waiting for client. Depends P4.1/P4.2 and P3.1 for final catalog count; tool can be developed independently but no unsupported advertisement. |
| P4.4 Durable failure recovery, limits and cleanup | Inspect actual write-before-ack, publication uncertainty, restart, expiry, cancellation/revocation and disk-full windows; distinguish prior local process exit from product/SFTP durability. Identify bounded safe fault fixtures and no native fsync claim. | Integrate recovery into existing original Operation system; verify exact stage provenance and range, preserve UNKNOWN, bounded cleanup/GC and retirement, no blind replay/adoption. | Actual controlled restart/failure evidence for supported claims; disk-full/limits/cancel/expiry, revoke, ambiguous final target and cleanup tests. No power-loss or host quota claim without proof. Depends P4.2/P4.3. |

P4.1/P4.2 may be implemented in parallel after their own gates. Do not publish a partially implemented transfer interface as completed just to reach a tool count. If resume cannot be proven, disclose the restricted copy/create subset and defer the stronger capability, subject to scope review.

### P5 — Optional experimental MCP Files adapter (parallel lane)

Goal: standard-negotiated client byte transport without a separate filesystem implementation or mandatory external client dependency. This block may be deferred without blocking supported baseline release.

| Substage | R0 research (first) | R1–R4 delivery scope | R5 acceptance / dependencies |
| --- | --- | --- | --- |
| P5.1 Standards, SDK and real-client feasibility | Pin actual upstream draft/revision, inspect official SDK transport and capability negotiation, upload/download status, client support, same-origin/auth/expiry and actual data path. | Record capability matrix and isolated nonproduction fixture if authorized; R1 decision to prototype or defer, no unimplemented advertisement. | Actual evidence or explicit DEFERRED with reason, no speculative protocol assumptions. Research independent of P1–P4 implementation. |
| P5.2 Optional adapter integration | Revalidate P5.1 evidence against exact chosen SDK and actual Transfer Core; review size/redirect/auth/revocation and client compatibility, reuse staging and receipts. | Only if evidence justifies, minimal opt-in adapter over P4, no second public arbitrary file API or transport-specific journal. | Negotiated real client/server witness, auth/limits/failure tests, Tools fallback unchanged; otherwise defer and do not advertise. Depends P5.1/P2/P4. |

### P6 — Integrated acceptance and handoff

Goal: verify the supported installed product, not merely research probes; release remains a separate user decision.

| Substage | R0 research (first) | R1–R4 delivery scope | R5 acceptance / dependencies |
| --- | --- | --- | --- |
| P6.1 Source, CI, install and native product | Inspect current consolidated CI, exact candidate and required checks, actual installer/retirement contracts and unresolved native restrictions. Reuse valid evidence, avoid re-running unrelated historical workflows. | Full applicable regression, candidate build, fresh Schema 8 isolated install, actual restricted Project/native acceptance, lifecycle and retention/recovery checks. | Exact candidate/build identity, current required CI and installed native results; no release signoff if mandatory evidence blocked. Depends P0–P4 supported scope. |
| P6.2 Real Agent tasks and BDH comparison | Select matched reproducible source browse/search/read/new-file or approved edit/build/copy/recovery tasks; establish old baseline and measurement method, client capabilities and excluded metrics. | Run independent actual Agent workflows including Tools-only fallback and supported Resources; collect actual calls, model-mediated bytes where observable, wall time, failures/retries and intervention, preserve original receipt association. | Evidence-based functionality and efficiency assessment; no causal claim from unmatched historical BDH runs; retain existing helpers until replacement accepted. Depends P2–P4 supported scope; P5 only if enabled. |
| P6.3 Independent overall review and readiness | Reconcile actual PR diff, exact source/CI, all stage R5 records, owner approvals, unresolved blockers and claims. | Independent review, fix only material findings, revalidate affected scope; final documentation and release-readiness report. | Supported scope and explicit exclusions verified; no unauthorized merge, publication, host upgrade or database reset. Pending optional P5 or deferred existing-file mutations clearly separate. Depends P6.1/P6.2. |

## 4. Initial progress ledger

The broad exploratory R0 already produced reusable native/SDK evidence; it is not a completed R0 for every substage. Each substage must inspect its own evidence and remaining questions before R1. Owner-approved decisions are not implementation acceptance. Current status:

| Substage | State | Known reusable evidence / next decision |
| --- | --- | --- |
| P0.1 | Baseline/source, restricted 7.7 native feasibility and installed product witness PASS | Exact modules, prior 7.6 installed evidence; restricted 7.7 native probe at 801c70c and actual P1.2 installed witness below. Scope is verified 7.7/dir; integrated final candidate CI remains separate. |
| P0.2 | Independent contract R5 design gate PASS | Approved 25-tool target, exact mode/read-mutation/legacy contract and bounded operation_get transfer progress/Actor takeover. Supported runtime delivered through P1–P4; see current rows. |
| P0.3 | Independent schema R5 design gate PASS | Fresh-only Schema 8 DDL, state constraints, sequential-prefix transactional admission, dynamic policy bounds and original evidence. P4.2/P4.4 implemented and validated supported product. |
| P1.1 | PASS for reviewed source and existing supported behavior | Independent R5 review 7252436918; state/session follow-up in 44d98db passed all six CI workflows. |
| P1.2 | PASS | 556a6d1 certified only exact 7.7/dir scope; focused and broad Race/vet/module/build checks passed. Three stable states, real lifecycle overlaps, cancellation recovery, scope refusal and fixture cleanup verified. All six required workflows passed on 6363cd0. |
| P1.3 | PASS for reviewed internal primitives and existing supported behavior | Independent R5 review 7252436918; bounded metadata, scan coverage and digest primitives retained; 44d98db six CI workflows PASS. |
| P2.1 | R5 PASS | Exact P2 head 8192813c: six CI workflows and native/source acceptance passed; see [P3 evidence](NATIVE_FILESYSTEM_P3.md). |
| P2.2 | R5 PASS | Same exact-head six workflows passed; existing scoped client fallback retained. |
| P3.1 | R5 PASS (supported scope) | Prior exact browse/search witness retained; 24 Tools. [R5 evidence](NATIVE_FILESYSTEM_P3.md#p3-r5--independent-acceptance-contract-reconciliation-2026-11-29). |
| P3.2 | R5 PASS (supported scope) | All read modes, canonical URI, first_line, heterogeneous batch, shared budgets and final actual batch-create verified; see [R5 evidence](NATIVE_FILESYSTEM_P3.md). |
| P3.3 | Research complete; implemented read-only preview functional PASS; existing edits deferred | Preview no mutation or durable mutation receipt; no separate preview approval record found in PR, no actual existing-file edit approved or enabled. |
| P4.1 | R5 PASS (supported scope) | Actual native same/cross-Box exclusive copy and collision; [P4 evidence](NATIVE_FILESYSTEM_P4.md). |
| P4.2 | R5 PASS (supported scope) | Fresh Schema 8 and private staging; exact f22b4b0 six CI workflows PASS. |
| P4.3 | R5 functional/native and prior CI PASS | Actual 25 Tools, 320 KiB upload, 60% takeover; P5 follow-up corrects progress projection and application boundary. |
| P4.4 | R5 functional/native and prior CI PASS | Real SIGKILL, bounded tmpfs ENOSPC, installed restart/resume; P5 follow-up hardens dispatch and prefix recovery. |
| P5.1 | R0 research complete; adapter deferred (recommended) | Pinned draft and v1.8.0/v1.9.0-pre.1 loopback comparison: typed upload targets not preserved; actual host support unverified. [P5 research](NATIVE_FILESYSTEM_P5.md). |
| P5.2 | Research complete; shared-core correction functional PASS; adapter deferred | Actual changed-scope native witness, full source regression and [P5 correction](NATIVE_FILESYSTEM_P5.md#consolidated-correction-and-acceptance). New-head CI separate. |
| P6.1 | Not started | Integrated installed-product acceptance of the final candidate remains required; reuse applicable earlier evidence within its verified scope. |
| P6.2 | Not started | Historical BDH evidence not matched comparison. |
| P6.3 | Not started | Await combined evidence. |

States: R0 ready means research inputs exist, not R0 signed off. On authorized continuation update only material changed entries and exact evidence references; avoid duplicate progress docs or compulsory checkpoints. A stage cannot become PASS from CI running, SDK compile alone, a native receipt without actual outcome or an untested fallback.

## 5. Efficient execution and next entry

Use the current status table and [P0 contract](NATIVE_FILESYSTEM_P0_CONTRACT.md) to select the next authorized work. Historical R0/P0/P1 checkpoints preserve evidence; their old handoff instructions and missing-evidence statements are not current task assignments. Ordinary development, verification and error handling follow AGENTS.md; no BDH learning review is required for this workstream.

Current handoff: P1 R5 PASS for the supported 7.7/dir scope (6363cd0);
P2 R5 PASS (8192813c); P3.1/P3.2 R5 PASS (be15a84, all six workflows);
P3.3 read-only preview observed, existing-file mutation deferred and separate
preview approval remains reviewable. P4 supported functional/native and R5 CI
PASS (f22b4b0, all six workflows). See the respective evidence documents.
P5.1/P5.2 research complete; experimental Files integration deferred.
The [P5 correction record](NATIVE_FILESYSTEM_P5.md) distinguishes changed
scope verification from previously accepted evidence. P6 integrated
acceptance and release remain separate user-directed work.
