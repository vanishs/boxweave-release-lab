# MCP acceptance suite: research and implementation plan

PR #215 follow-up, 2026-12-02. This document proposes a reusable suite for Agent, Python and CI. Research evidence is preserved separately. No production changes or release approval in this phase.

## Owner direction: an optional coverage aid, not a development gate

The owner clarified two priorities: keep development guidance flexible so work can proceed, and treat the deliverables as auxiliary coverage-test tools and data, not as a mechanism that blocks development.

- The suite, JSON cases, schemas, reports, coverage numbers and runner are optional developer aids. They are reusable examples and executable checks, not a source of product requirements, a new approval process, or a prerequisite for changing, building, testing, merging or releasing BoxWeave. A stale case, unsupported environment, missing test data, unavailable runner or incomplete coverage is a diagnostic finding, not an automatic development veto.
- Agents may use the whole suite, select a subset, adapt parameters/fixtures, write a direct MCP probe, use Python or existing native/CLI tests, or develop new combinations outside the suite. Record useful results and update the shared data when practical. No mandatory sequence, document traversal, report format, test-data migration, or coverage threshold for unrelated development.
- The phases below are a suggested implementation roadmap. Combine, reorder or advance independent work when useful; record gaps, investigate alternatives, and continue. Prefer small working increments over elaborate schema, workflow engines, checkpoint machinery or ceremony. Start with what helps actual testing; add features when evidence shows value.
- CI integration is optional and selectable. Initially provide a manually dispatched or advisory test lane and artifacts, or reuse existing test jobs where appropriate. A selected test run may accurately fail and report its own result; do not turn this new helper or its coverage statistics into a required check, branch-protection rule, automatic merge/release gate or a second compulsory test pipeline. Existing CI/release policy is unchanged unless the owner separately decides otherwise.
- Preserve truthful test results, exact operation semantics and existing ownership/authorization boundaries. Flexibility means adapting the testing approach, not reporting unexecuted tests as PASS or repeating uncertain native effects. There is no new product restriction, mandatory test service, or runtime dependency.

## 1. Goal and external research

Prefer one reusable, versioned, machine-readable test specification shared by Agent, Python and CI; existing direct probes remain useful. Combine compatible operations to reduce expensive fixture setup and archive work, while retaining independently verifiable assertions, negative cases and explicit cleanup. Coverage means capabilities and behavior, not merely invocation of 37 tool names.

| Reference | Relevant proven design | Decision for BoxWeave |
| --- | --- | --- |
| [Hurl captures](https://hurl.dev/docs/capturing-response.html) and [assertions](https://hurl.dev/docs/asserting-response.html) | Extract values from one response, substitute into subsequent requests, explicitly assert response properties. | Use named typed captures and declarative assertions in JSON. |
| [Step CI workflow syntax](https://docs.stepci.com/reference/workflow-syntax), [organising workflows](https://docs.stepci.com/guides/organising-workflows.html) | Ordered checks/captures and modular reusable test definitions. | Separate scenarios, named dependencies, selection by tags; no need to build an extensive new language. |
| [pytest fixtures](https://docs.pytest.org/en/stable/how-to/fixtures.html) and [parametrization](https://docs.pytest.org/en/7.1.x/how-to/parametrize.html) | Reusable fixtures, scoped setup and teardown, parameter variation, explicit cleanup. | Share disposable resources when dependencies allow; independently register each created resource and its cleanup; parameter cases supplement business chains. |
| [Official MCP Inspector](https://github.com/modelcontextprotocol/inspector), [CLI reference](https://github.com/modelcontextprotocol/inspector/blob/main/clients/cli/README.md) | Protocol discovery and direct calls, independent of an Agent. | Use existing local Python client for suite execution, keep official SDK/Inspector as independent protocol reference. A collection-style MCP testing capability is also discussed in [Inspector roadmap](https://github.com/modelcontextprotocol/inspector/blob/main/docs/inspector-roadmap-2026-h2.md); a roadmap is not shipped-functionality evidence. |
| [GitHub Actions matrices](https://docs.github.com/en/actions/how-tos/write-workflows/choose-what-workflows-do/run-job-variations), [workflow artifacts](https://docs.github.com/en/actions/tutorials/store-and-share-data) | Environment-specific jobs and persisted result artifacts. | CI uses the same Python runner and JSON, selecting profiles and storing JSON/JUnit results. |

These frameworks are design references, not required dependencies. Generic HTTP request testing alone cannot establish the semantics of asynchronous BoxWeave operations, durable idempotency, native postconditions or reviewed recovery. Do not copy a generic retry-on-failure policy for mutations. The suggested minimal JSON format is preferable to a separate DSL or forcing Agent execution through Python.

## 2. Existing code inspection

- [scripts/mcp_testkit.py](../../scripts/mcp_testkit.py): 576 lines at the inspected v1 revision. LoopbackMCP supports Streamable HTTP, initialization, paginated tool discovery, structured/raw content, bounded reads, exact original polling, activity/history walking, work_ref recovery, FaultInjectingMCP and ProbeReport. Existing SDK/native integration and isolated fault scripts use this library. The existing client rejects redirects and remote targets, uses an environment variable or protected credential file, and avoids automatic mutation retries.
- [scripts/mcp_lab.py](../../scripts/mcp_lab.py): existing CLI for inspect/smoke/call/recover, read-only by default and opt-in mutations for disposable fixtures. Extend this entry point instead of duplicating transport or building a third runner.
- Gaps for this project: pinned 2025-11-25 protocol, historical static MUTATIONS set, limited typed error extraction (RESOURCE_BUSY and UNKNOWN_BLOCKER), helpers that return only operation receipt, existing report deliberately omits arbitrary argument values, and no shared scenario loader, typed captures, assertions, dependency graph, checkpoint or capability coverage model. Keep backwards-compatible helper APIs used by existing tests; use full structuredContent for diagnostics/readiness/output and raw Content for protocol assertions. Validate against actual advertised schemas; expand typed error normalization without leaking private data.
- The repository already has substantial native acceptance and fault tests; inventory them before moving any checks. Ordinary suites and protocol/host-local faults require different environments. No replacement of existing CI tests until their semantic coverage is demonstrated equivalent, and no new production MCP tool.

## 3. Research experiments (actual evidence)

### R0.1 native Agent/connector chain

Installed L0 1.0.0-rc.21, build 32bb92b5460313d53e1288cf03b59c53355af745. Fresh disposable Box suite-research-1202, UUID 9228df0d-d29e-4b24-a5df-94bdcb9646b1, Create 67777ecbab8a023ff14a33c8879c9261. 2 CPU, 1024 MiB, 6 GiB; Python 3.12.3 installed in guest. No Python MCP service was installed inside this fixture. Source transport copied from v1 to test against a loopback replay fixture. Work ref suite-research-1202.

Use a simple prototype JSON specification (see [capture](../verification/evidence/RC21_MCP_SUITE_RESEARCH_CAPTURE.json), containing suite and per-step resolved parameters/replies/assertions). Execute its tool names/args directly using actual L0 MCP, resolving prior captures.

| Step | Tool and significant parameters | Expected | Actual |
| --- | --- | --- | --- |
| create | box_file_apply create /root/suite-research-proof.txt, content_text=research marker | SUCCEEDED | 29cc5a99e04e368a2fb029e283c28084 SUCCEEDED |
| read | box_file_read text, same file | exact marker; whole_file | true; capture page_sha256 |
| artifact | artifact_apply from_file, same path | SEALED resource created after terminal operation | 43e3e7e4cb55f5a611ededab18ca5e2a SUCCEEDED |
| artifact_detail | artifact_read detail, captured artifact ID | SEALED and exact source digest | matched |
| transfer | box_file_transfer from_artifact, destination /root/suite-research-copy.txt | SUCCEEDED | 80ca7f10afe599cc6d6fc8ea92278bc8 SUCCEEDED |
| verify | box_file_read text, destination | same SHA-256 and text | matched |
| refuse_existing | identical transfer destination, distinct new intent/key | FAILED, SFTP_EXCLUSIVE_TARGET_EXISTS | 57d5df7d87892bdaec067b8b5d6d73cc FAILED as expected |
| cleanup | artifact_apply delete, captured artifact ID | SUCCEEDED | b57c9a80f34bc9f358040d3bb0f50a56 SUCCEEDED |

8/8 steps, 12/12 assertions, actual digest d7b027c79107e60c11c98239ec4f21f0bb752f09fcfcf6086227d7b753a311c8. Exact args, dynamic references and expected vs observed values are in the capture. Data is a synthetic harmless file, not credentials. First attempted chain received RESOURCE_BUSY / NOT_ADMITTED while an unrelated Delete (1cdffc907cb18bf1de28589f6cf74b48) was VERIFYING. Read the exact original and operation_list; it had completed and no research mutation had been admitted. Then reissued the refused intended call, not a new-key replay of an uncertain effect. This is evidence that a runner must handle concurrent Project activity and distinguish admission from effect.

### R0.2 Python in Box: real results over controlled loopback replay

Copied existing mcp_testkit.py into the owned research Box, wrote a small proof-of-concept using standard-library Python and a loopback HTTP replay server. It reuses the real recorded request arguments and responses, calls the existing LoopbackMCP client over JSON-RPC, and checks the same scenario in three modes. This is replay of real results, not an independent live Python-to-Incus acceptance. Source [prototype](../verification/evidence/RC21_MCP_SUITE_RESEARCH_PROTOTYPE.py.txt), [report](../verification/evidence/RC21_MCP_SUITE_RESEARCH_REPLAY.json).

| Replay mode | Required outcome | Observed |
| --- | --- | --- |
| normal | all 8 steps pass; poll by original receipt | PASS, 8 steps, 12 assertions |
| bad_hash | fail on artifact digest, skip dependent mutations | ASSERTION_FAILED after 3 completed steps, 4 tool calls |
| unknown | no subsequent mutation after uncertain original | BLOCKED_UNKNOWN, 1 tool call, 0 completed steps |

Additional assertions: full-variable substitution preserves integer/boolean type, bool vs integer is not equal, absent variable rejected. Python guest Exec 7277a391e5b028779ec3df68bb138a20, exit 0. No extra third-party Python libraries installed. Proof-of-concept uses bounded small poll attempts for replay, not production time/deadline or checkpoint semantics; it is research evidence, not the final runner. It does not prove live Python transport parity, fault injection against native service, crash/resume, arbitrary schemas or explicit ResourceLink.

Evidence captured before cleanup. Artifact delete succeeded; Box stop 3938885224c474e5c7fbac7e15c30caa and delete 432bf33fde253d3a0134c9905267093b SUCCEEDED. Final L0 inventory 18 native / 18 owned, zero unowned native, orphan bindings/fences and unsettled operations. Other parallel work changed total inventory during research; only the exact owned research fixture and artifact were cleaned by this run.


### R0.3 deeper native probes and execution topology (2026-12-02)

All four connected Agent MCP endpoints responded with RC21, commit `32bb92b5460313d53e1288cf03b59c53355af745`, identical binary digest `b4e25d3f3ace60a35e26b9731bf69afa81ca9e30b766b70cc030df743044ca20`, schema 8. Endpoint labels are not version identifiers.

| Endpoint | Incus / storage | Initial owned Boxes | Suggested use (not an allowlist) |
| --- | --- | ---: | --- |
| L0 rc18 connector | 7.7 / btrfs | 18 | Representative native/storage comparison; preserve existing resources |
| L1 test1 | 7.6 / dir | 4 | Compatibility comparison |
| L1 test2 | 7.7 / dir | 0 | Disposable execution and operation cases |
| L1 test3 | 7.7 / dir | 0 | Independent disposable file and protocol cases |

All reported quota unverified, default image on demand, trusted-client approval unavailable, and no items in the bounded attention sample. These are observations, not proof of native inventory or absence of blockers. A dir pool is not grounds to reject ordinary tests, and Btrfs alone does not prove physical quota. Prefer independent Projects for parallel chains; avoid concurrent writes within one Project unless testing contention deliberately. No need to provision a new controller merely for normal MCP cases.

Actual calls on test2/test3 used 1 CPU, 512 MiB, 4 GiB, internet=false; work_ref and key prefix respectively `pr215-p0-deep-1202-test2` and `pr215-p0-deep-1202-test3`. Only these new Boxes were mutated.

| Probe | Exact evidence / observed result | Runner implication |
| --- | --- | --- |
| test2 Create | original 22cc9cc526c6a761e79931c461f1e0c5; Box 175b6492-f1ea-4bc7-af16-d907e372a618; SUCCEEDED in 9.46 s from exact decimal ns | Capture created identity from verified terminal receipt, not admission |
| test3 Create | original 3373916a9525cbd4215998888644f08b; Box a0f2fdb3-fca3-4013-a1be-a019bd63d414; intermediate VERIFYING/WAIT_BUDGET_EXPIRED; SUCCEEDED in 23.49 s | A read wait budget expiration is not a failed operation; continue bounded observation |
| test2 Exec | original 27bea7d9743f7383a42a1afc35299939; argv sh -c "printf 'p0-stdout'; printf 'p0-stderr' >&2; exit 7"; SUCCEEDED, diagnostic.guest_exit_code=7, guest_outcome=EXIT_NONZERO | Assert receipt state and command exit separately; expected nonzero can be a passing negative case |
| Same key / same intent | Exact same Exec request returned duplicate=true and the same original ID | No new native mutation; compare exact IDs |
| Same key / different intent | Changed argv to ["true"] with same key; connector exposed IDEMPOTENCY_CONFLICT / CALLER_INPUT / NOT_ADMITTED and READ_ORIGINALS | Assert typed product error, not wrapper INVALID_ARGUMENT; do not issue another key to circumvent conflict |
| Exec output | both, format=text, limit=4: two streams each "p0-s", next_offset=4; stdout_offset=4/stderr_offset=4, limit=32: "tdout"/"tderr", both ended=true, next_offset=9, command_success=false, exit_code=7 | Iterate each stream independently; top-level next_offset=0 and ended=false even on last per-stream page are not useful completion oracles |
| operation_list | work_ref=test2 prefix, limit=1: returned Create and nonempty next_cursor (only first page inspected) | Cursor is opaque and filter-bound; do not infer newest-first or completeness from first page |
| test3 UTF-8 file | Exec original 4b06dc2fd2bb9e058ba15cf91c900910, exit 0; argv sh -c "printf 'a\\303\\251z' > /root/p0-215-marker; printf 'marker-ready'"; read mode=text offset=0 length=4: aéz, size=4, whole_file=true, consistent_snapshot=false, SHA256 6f10f83208426d7f8e44f28a2e85fcb73b7418b07fa4793d6e09fdcc8aaf93ec | Byte length differs from character count; whole-file does not imply atomic snapshot |
| UTF-8 invalid boundary | mode=text offset=1 length=1; FILE_TEXT_INVALID / CALLER_INPUT / NOT_ADMITTED | Test exact negative; choose bytes mode or a valid boundary |
| ResourceLink default/false | Same full text read with omitted and explicit include_resource_links=false yielded identical data/digest (different tracking IDs) | Structured data parity confirmed only; raw Content and true opt-in not tested in this probe |
| test2 cleanup | Stop 5640f480191967fbdacf24b8dbe13fed; Delete 3a84fede225f68ab3c16c10e99f36f61, both SUCCEEDED | Scoped cleanup by exact UUID |
| test3 cleanup | Stop b23839464eebf8750007e64558fdeaf4; Delete ff5b51a4a9546678bd1788b4dd637029, both SUCCEEDED | Scoped cleanup by exact UUID |

Post-cleanup host_status: both L1s owned=0, pending_creates=0, attention.items=[], retired=1, blocked_ipv4=durable_held_ipv4=1, native_only_blocked_ipv4=0. Retained historical address/identity is expected under SCOPED_RETAIN_IDENTITIES, not a leaked live Box. Cleanup comparisons should distinguish live resources, historical receipts/retirement and unresolved claims. This probe did not independently enumerate native inventory or verify output after deletion.

### R0.4 code and existing CI integration findings

Source review of scripts/mcp_testkit.py at the PR revision confirms: MUTATIONS lists only 12 older tool names; call() also blocks missing/non-read-only annotations unless explicitly opted in, so stale names alone do not establish an actual bypass. Mixed-mode operation_recover needs action-specific safety classification; read-only hints are not sufficient to infer all mode semantics. Keep the existing loopback-only endpoint validator; use a local installed native fixture for Python parity, or a separately authorized authenticated remote-client adapter with explicit target selection. Do not weaken local transport restrictions merely to reuse Agent endpoints. Agent connectors expose structured replies and text-wrapped errors, not necessarily the raw MCP envelope; use distinct adapters with a common normalized result and preserve raw evidence when available. Python operation_get helper discards top-level diagnostic/readiness/recovery by returning only ["operation"]; use full call().structured for suite assertions. Existing poll_operation returns a nonterminal receipt when its budget ends; preserve that distinction. Existing operation_output helper rejects both; extend compatibly or use direct call. The diagnostic extractor validates only RESOURCE_BUSY and UNKNOWN_BLOCKER; add targeted typed errors such as IDEMPOTENCY_CONFLICT and FILE_TEXT_INVALID without treating arbitrary text as trusted admission. Keep nanosecond strings exact; JSON consumers must not round them through floating point.

The actual RC21 push workflow runs were inspected, without launching CI:

- [Required quality gate 47005728236](https://github.com/vanishs/boxweave/actions/runs/47005728236): offline Python regression, bounded 1024 SQLite/native model acceptance (not physical scale), Go vet/race/build, formatting and documentation-only scope. P1/P2 offline regression belongs with existing Python tests where appropriate; no new required workflow.
- [N2 clean installed lifecycle 47006086030](https://github.com/vanishs/boxweave/actions/runs/47006086030): 29 installed lanes including scoped-sdk-compat, scoped-physical-quota, scoped-noquota, scoped-altpool, scoped-retirement, scoped-auth-races, scoped-overlap, scoped-exec-retention, scoped-malformed-exec, scoped-offline-original/empty/settled and Create/Delete/Exec/Update WAL/ack/crash/transport cases. Map specialist test cases to these existing lanes and their exact assertions rather than reproduce host faults via remote MCP. Reuse evidence only within its demonstrated scope; lane names are not proof of each new suite assertion. Keep release-only exact-head jobs unchanged.
- Controlled prerelease candidate artifact runs 47006086100 and 47005728214 also succeeded; artifact build is not functional coverage.

The four connectors expose the same 37 tool names (connector catalog, not raw tools/list wire schema). Suggested primary ownership for a capability inventory, with cross-chain reuse:

| Chain | Tool names and high-value mode distinctions |
| --- | --- |
| T00 | host_status; box_list (filter, IDs, metrics, cursor); box_get (default, detail, views, include and independent section cursors) |
| T01 | box_create (default/image/image_id/artifact_id, explicit false); box_update (presence, invalid bounds); box_start (start/restart); box_stop; box_wait_ready (running/exec/ipv4/ipv6); box_exec (exit, argv limits); box_log_read (list, instance, console) |
| T02 | box_file_apply (create/mkdir/batch_create/unsupported replace/delete); box_file_list (legacy/list/stat/tree/batch_stat); box_file_read (legacy/bytes/text/lines/head/tail/batch/digest/preview); box_file_search (name/text/RE2/globs/limits); box_file_transfer (copy/from_artifact/begin/chunk/commit/abort); artifact_apply (from_file/begin/chunk/commit/abort/delete); artifact_read (list/detail/read) |
| T03 | box_peer_set (directional grant/revoke); port_forward_create/delete/list (TCP/UDP, local bind, independent packet witness) |
| T04 | volume_apply (create/copy/resize/update/attach/detach/delete/snapshot_create/restore/delete/update); volume_list (list/detail/attachments/usage/snapshots) |
| T05 | box_snapshot_apply (create/delete/restore/update); box_clone (Box/snapshot); box_rebuild (image/alias); box_backup_apply (create/export/delete); box_import (backup/unified/split); image_apply (publish/import/promote/export/delete/alias); image_list (catalog/owned/detail) |
| T06 | operation_get (single/batch/sections); operation_list (filters/cursor); operation_output_get (streams, pagination, text/base64, tail, retention); operation_cancel (queued and dispatched) |
| T07 | operation_recover (inspect/reconcile/gc_release_plan/apply/project_repair_plan/apply/discard_create_plan/apply; separate attempt receipt and original) |
| T09 | box_delete; box_activity_get (overview/issues/evidence/native_network) |

This is a 37-name starting inventory from actual tool descriptions, not completed suboperation coverage. P1 can add stable capability IDs by increment rather than delay the first runnable case. Raw schema discovery and drift checks remain a P1/P2 live-client task; source-level mapping of individual existing fault-script assertions remains incremental.

### R0.5 recommended first vertical slice

Use the earlier 8-step file/artifact chain and the new Exec negative/idempotency example as two reference scenarios. Build the smallest common representation and run one end-to-end case before designing a universal schema. A practical adapter returns admission/error, original receipt, full structured result, optional raw Content, and observations; keep expected and actual separate. Poll only steps returning an original operation; synchronous reads assert directly. Capture created IDs after verified success. For reviewed recovery, capture the exact review hash and distinguish an attempt from terminal success; use a separate specialist probe rather than forcing it into the first runner.

Start with typed variable substitution, JSON Pointer, equality/existence, exact IDs, per-stream pages and a small result report. Add checkpoint/resume, multi-resource cleanup scheduling, JUnit and extra operators after the first real Python and Agent runs; do not require a generic dependency engine. For bulk scenarios, reuse a disposable A/B pair across compatible chains; use independent fixture groups for destructive archive/rebuild and Project-wide recovery/faults. Retired identities and address budget mean repeated fixture creation has a lasting cost. Measure actual native operation counts and elapsed time by scenario; the two Create observations above are examples, not a performance benchmark. Never introduce new mandatory gates or production tools for the suite.

Remaining research limits: no live Python-to-installed MCP parity, explicit ResourceLink wire opt-in, full individual CI assertion mapping, positive queued cancellation, recovery apply, quota/packet witness, or fault injection was newly verified here. These remain selectable implementation/specialist work rather than a reason to block P1. No CI run, production code, existing Box modification, host permissions or controller configuration change was made.


## 4. Proposed data contract

Start with ordinary UTF-8 JSON and a small versioned schema. Keep the runner simple; use ordinary maintained test code for cases not conveniently expressible in data. JSON Pointer (RFC 6901) is a simple unambiguous path format; capture and comparison semantics should be documented and tested. Make the shared cases usable by connected Agent and local Python; allow environment-specific adapters, subsets and direct probes for specialist scenarios. Store plan and results separately, never overwrite a previous run. The plan contains deterministic input values and variable references; the report contains resolved arguments and expected/actual evidence, with credential-sensitive fields redacted or replaced by content length/hash when necessary.

Suggested layout (confirm against repo conventions during P1):

- tests/mcp/schema.json and report-schema.json: versioned contracts.
- tests/mcp/v1.json: manifest, scenario references, capability inventory and execution profiles.
- tests/mcp/scenarios/*.json: ordered chains, parameter cases, requires/provides, fixtures and cleanup.
- scripts/mcp_testkit.py: transport, tool metadata, typed errors, polling.
- scripts/mcp_suite.py: thin deterministic scenario executor/validator; scripts/mcp_lab.py run/list/validate entry points.
- docs/verification/: dated run reports and evidence; CI artifacts contain full sanitized JSON and optional JUnit XML. No credentials in source, plan or report.

A useful step can contain id, tool, args, expected admission/result, and optional wait, capture, assert, coverage IDs and evidence kind. Keep the minimal executable case small; add metadata progressively. Single exact variable references preserve JSON type; interpolated strings are deliberately string-only. Missing captures, wrong type, unknown operators or duplicate IDs are validation failures. Use literal JSON values and a small operator set (equals/not_equals, exists/absent, contains, length, comparison, digest/identity equality), plus bounded iteration for pagination or a named maintained probe when needed. Avoid unrestricted host commands in data. Guest Exec is an ordinary explicitly scoped tool step; privileged setup/faults use separate fixture adapters only in isolated test environments.

Example (excerpt; actual capture evidence is linked above):
```json
{
  "schema_version": 1,
  "id": "filesystem-artifact-roundtrip",
  "tags": ["native", "filesystem", "artifact"],
  "requires": ["fixture.box_a"],
  "steps": [
    {
      "id": "read-source",
      "tool": "box_file_read",
      "args": {
        "mode": "text",
        "box_id": "${box_a}",
        "path": "/root/suite-marker.txt"
      },
      "capture": {"source_hash": "/page_sha256"},
      "assert": [{"path": "/whole_file", "equals": true}]
    },
    {
      "id": "verify-copy",
      "tool": "box_file_read",
      "args": {
        "mode": "text",
        "box_id": "${box_b}",
        "path": "/root/suite-copy.txt"
      },
      "assert": [{"path": "/page_sha256", "equals": "${source_hash}"}]
    }
  ]
}
```
This illustrates read verification only, not a complete executable roundtrip. Complete reusable chains can include the intervening create/transfer/cleanup steps or refer to an existing fixture. Partial scenarios are also useful. New fixture identities and logical idempotency keys derive from stable run/scenario/step identifiers, not from a fresh random key on each attempt. For automated resumable runs, persist the intended arguments and key before dispatch, the exact receipt after admission, and the useful captures/evidence after checks. Ordinary direct probes do not require a checkpoint framework. A resume reconciles that same logical step and operation; do not restart already-dispatched effects with new keys. A typed NOT_ADMITTED / RESOURCE_BUSY can wait for its exact blocker then reattempt the same refused intent. UNKNOWN stops dependent mutation steps and records recovery evidence. Continue independent authorized chains; record SKIP/BLOCKED separately from PASS. Cleanup must use exact successfully created identities and dependencies; report uncertain cleanup rather than inventing successful cleanup. Dependency closure when selecting a profile includes all required setup and cleanup. Durability and resume behavior need explicit tests.

Report metadata: suite revision/hash, candidate version/build, actual tool catalog/schema digest, executor type, protocol/environment and fixture capabilities; run ID and timestamps. Per step: resolved sanitized args, tool name/mode, intended and actual admission, receipt/original IDs, native and guest observations, expected/actual assertions, elapsed time, verdict, evidence kind, cleanup status. Distinguish PASS, FAIL, BLOCKED, SKIP, unsupported and expected negative PASS. Report coverage for tool names, suboperations/capability IDs, scenario outcomes, assertion counts and required profiles; neither skipped nor blocked capabilities count as passed. Protocol-level and Agent-specific behavior are separate evidence lanes.

## 5. Combination strategy

Share fixtures for compatible positive chains; keep negative mutations on owned disposable fixtures and isolate faults that could fence an entire Project. Do not test every Cartesian product by repeating expensive full archive creation. Use representative combinations plus targeted boundary/negative cases and parameter matrices for typed fields. Keep each assertion linked to a stable capability ID and actual postcondition. Reuse existing prior acceptance scripts where their checks are stronger, including native independent witnesses.

| Chain | Shared workflow and coverage additions |
| --- | --- |
| T00 baseline | discover, exact version, schemas, permissions, initial inventory and work_ref; independent prerequisites |
| T01 lifecycle | Create A/B, Update, Ready, Exec, stop/start, config and metrics; same-key repeat/conflicting intent; stopped/running and invalid options |
| T02 files | mkdir/create/batch, stat/list/tree/search, text/bytes/batch/digest/preview, transfer copy/from_artifact/staged begin/chunk/commit/abort, exclusive-target and unsupported cases, Artifact seal/ranges, pagination and content boundary variants |
| T03 network | listener on private IPv4/IPv6; default deny, directional grant/revoke, HTTP/UDP where supported; separate guest loopback listener and authorized Host-side packet witness for Forward; dependency cleanup |
| T04 storage | write marker, detach/snapshot, attach and change data, detach/restore, read original bytes, copy/resize/update, readonly attach/write rejection; physical quota is separate native capability |
| T05 archives | persistent marker; snapshot/restore/update/delete, Clone source and snapshot, Rebuild exact UUID/old-data removal, Backup export/Import, Image publish/alias/export/import/new boot; format negatives |
| T06 operations | idempotency, concurrent admission, positive queued cancellation with deterministic fixture, already-dispatched refusal, pagination, Exec nonzero/streams/offsets, recovery inspect and errors |
| T07 recovery | isolated known original Create/peer/other supported faults, Project drift, discard present/absent, GC review/apply, interruption and stale-review cases; verify original, native state and exact claims. Reuse existing fault fixtures, not arbitrary injection into live L0 |
| T08 protocol | actual negotiated catalog, raw structuredContent/content, ResourceLink omitted/false/true, version negotiation and authorization boundaries; Agent approval behavior as separate client-specific lane |
| T09 cleanup | exact tracked objects in dependency order; compare final inventory, original terminal states and bindings/fences; scoped to run |

These are development targets, not PASS claims. The actual 37-tool baseline remains [RC21 report](../verification/RC21_L0_MCP_RELEASE_ACCEPTANCE_2026-12-02.md). All existing historical tests can be mined for inputs and assertions; when prior exact parameters/results cannot be recovered, rerun and record them rather than invent. Where reusable, add new cases to the shared data and save distinct result records. Exploratory and one-off probes need not be converted before further development.

## 6. Development plan (suggested phases; independently useful increments)

| Phase | Work | Suggested verification |
| --- | --- | --- |
| P0 research | External reference survey, existing client/CI/fault-script audit, prototype real MCP chain and in-Box Python replay. | Research above establishes viability, not live Python parity. R0.3–R0.5 add native edge cases, a 37-name mode inventory, existing CI lane mapping and a small first vertical slice; refine individual capability IDs and raw schemas incrementally. |
| P1 specification | Start with minimal JSON cases and report shape, typed captures, waits and assertions for the file/artifact and Exec examples; validate and refine schema/manifest, capabilities and cleanup metadata alongside a working P2 slice. | Schema validates good and rejects bad examples; no arbitrary code eval; documented Agent procedure and clear expected/actual semantics. |
| P2 executor | Extend existing TestKit/CLI; first run the minimal vertical slice on a real installed loopback endpoint and Agent. Preserve full diagnostics, typed errors, read-only polling and guest evidence; then add bounded pagination, checkpoint/resume, cleanup tracking and JSON/JUnit as useful. | Local unit/replay tests including missing/wrong type, expected error, transport loss, busy, UNKNOWN, dependency skip and cleanup; deterministic run selection; no new product tools. |
| P3 native baseline | Convert prior 37-tool RC21 test into portable T00–T06/T09; exact params, assertion IDs, fixtures, evidence, negative outcomes. Rerun absent/missing prior evidence. Execute same suite through connected MCP Agent and local Python against real installed disposable/native target. | 37/37 representative capabilities executed; equivalent semantic assertions, report IDs and final scoped cleanup; compare calls/elapsed times; distinguish environment-dependent observations. |
| P4 deepen combinations | Complete files, network packet and IPv6, volumes (changed-data rollback), archive variants and image boot, lifecycle/operation boundaries; actual parameter combinations. Add explicit opt-in ResourceLink wire checks. | Capability-level coverage matrix; independent packet/guest/native evidence, no expected failure counted as positive success. |
| P5 specialist lanes | Actual positive cancel, reviewed recovery apply and fault/interruption cases, quota enforcement, protocol/client-specific and authorization fixtures. Integrate existing CLI/root-local fault helpers where necessary; no need to expose host-only capabilities via MCP. | Isolated real native proof for supported cases; separate CLI/native vs MCP coverage; if capability or approval unavailable report exact gap, not PASS. |
| P6 CI and consolidation | Reuse same Python runner in existing native CI lanes; profile selection, dependencies, JSON/JUnit artifacts, explicit exit statuses, compare old tests before deduplication. Document Agent/Python/CI runbook and release procedure. | Optional fast smoke/contract, affected scenario, full native and specialist profiles; advisory or manually selected CI runs initially; avoid concurrent conflict on shared Project and use isolated job fixtures. Existing necessary SDK and fault tests remain until proven equivalently covered. |

CI should reuse build/install and existing native fixture jobs where feasible. First measure cost and identify redundant historical tests; avoid imposing a second full suite on every change. Profiles can select scenarios by tags with appropriate fixture dependencies. Partial and exploratory runs remain valid, with skipped cases reported accurately. Current CI and release policy remain unchanged; no new mandatory CI or release gate is authorized by this plan. Full CI is not needed merely to record research. Report actual timings and count of tool calls/native operations to evaluate efficiency, not an unmeasured speed claim.

Final target: one maintained suite, Agent and Python executors, CI invoking Python, uniform results, repeatable baseline and capability-level coverage. The next agent can start with P1 and P2 in a small usable increment, combine or reorder subsequent work as appropriate, and continue independent tasks when a particular case is blocked. The user authorized research followed by a plan; this commit does not implement the production runner, change CI or mark outstanding release-specialty work completed.

## 7. P1/P2 first working increment (2026-12-02)

Implemented the first optional vertical slice on PR #215. No product tools, CI gates or service configuration were changed.

- `scripts/mcp_suite.py`: dependency-free scenario validation, JSON Pointer, typed nonrecursive substitution, exact assertions, bounded original-operation polling, explicit typed negative outcomes, coverage labels, append-only private journal and sanitized result report.
- `scripts/mcp_lab.py`: offline `validate` and loopback `run` commands. Existing inspect/smoke/call/recover remain available; mutations retain the existing explicit disposable-fixture opt-in.
- `scripts/mcp_testkit.py`: expanded mutation classification, mode-aware recovery protection, verified typed IDEMPOTENCY_CONFLICT and FILE_TEXT_INVALID diagnostics; existing busy/UNKNOWN validation preserved.
- `tests/mcp/`: versioned manifest, structural scenario/report schemas, two portable scenario files. See [usage](../../tests/mcp/README.md).

### Evidence

RC21 (32bb92b5460313d53e1288cf03b59c53355af745), L1 test2, Incus 7.7/dir. Disposable Box `19ce2ff7-daae-442e-b83d-31abdc93aa28`, Create `40f27612b7164cec36bc40b527932850` SUCCEEDED. Code and fixtures copied into the owned guest. Python regression (no extra packages) used real historical MCP response replay over local HTTP, not the live controller. Initial new tests and both CLI validations: Exec `2fe279464f4f2f8ee8a5ad46bef9d1fd`, guest exit 0. Final new and old TestKit regression, including actual CLI run/report and journal reuse refusal: Exec `6c033a709d86db678c115d5ed61ebe75`, guest exit 0, 24/24 tests (5 new test methods, 19 existing), 3.375 s. Replay variants: normal, bad hash, UNKNOWN, wrong original, lost response, typed BUSY; no automatic replay. JSON Schema third-party validator was unavailable in the guest; built-in structural/semantic validator and both scenarios passed. External schema validation remains unverified.

Agent executed the same portable scenario definitions directly through the actual connected L1 MCP (not Python transport):

| Scenario / step | Original / evidence | Verdict |
| --- | --- | --- |
| Exec nonzero | 064bfc206d3260aa4a9a1091ec51635e; SUCCEEDED, guest exit 7 | PASS |
| Exact duplicate | same original, duplicate=true | PASS |
| Conflict | same key/different argv; IDEMPOTENCY_CONFLICT / CALLER_INPUT / NOT_ADMITTED | PASS |
| Both streams first/last | independent offsets 4 and 9, stdout p0-stdout, stderr p0-stderr, exit 7 | PASS |
| File create/read | 0d3721f6225fe6ce10a5d177fb1daf43; marker and whole file | PASS |
| Artifact seal/detail | eff857e67821825dff7ceddf0881d4f0; SEALED, digest d7b027c79107e60c11c98239ec4f21f0bb752f09fcfcf6086227d7b753a311c8 | PASS |
| Transfer/read | 587216370abd8d822fc0383d515ab884; same marker/digest | PASS |
| Exclusive target | 149b1ee8e5ac3f81e35f1f7d9219f292; FAILED / SFTP_EXCLUSIVE_TARGET_EXISTS | PASS (expected negative) |
| Artifact delete | 1d335e5d2c039d3b380bf7db09096ea8 SUCCEEDED | PASS |

Total 13/13 scenario steps, 32/32 declarative assertions plus typed admission-error check; native Agent evidence is distinct from Python replay. Work refs `pr215-p12-agent-exec-1202` and `pr215-p12-agent-files-1202`. Stop `4e7636d2291a7e952477afe3c1adc1fb` and Delete `7703667c31a2b4d93d43e0920253e9bd` SUCCEEDED. Final L1 status owned=0, pending_creates=0, attention sample empty; retained identities increased from 1 to 2 as expected. No independent full native inventory was taken.

### Status and next useful work

P1 first data contract and P2 first runner increment are implemented and verified within the evidence above, not final P2 or release signoff. Remaining: Python live installed endpoint parity (exact authorized loopback endpoint and a dedicated credential required; no credentials were retrieved or existing controller modified); broader advertised argument-schema checks; optional safe cleanup/dependency handling, busy re-observation/resume, JUnit and selectable multi-scenario execution. Current runner stops remaining dependent steps on any failure or uncertain outcome, records exact known receipt/intent coordinates, and leaves cleanup/recovery to an authorized operator if the explicit cleanup step cannot execute. It does not automatically resume/retry. The journal saves hashes of resolved input/argument values, not arbitrary raw values; keep the original synthetic scenario and fixture inputs separately. No new mandatory test or workflow gate. P3 cases can be developed in parallel with these improvements.

## 8. P1/P2 second increment — installed Python parity (2026-12-02)

Implemented selected batch execution, JUnit XML, planned/covered/uncovered labels, local and live read-only journal inspection, and optional exact run-created Artifact cleanup following settled failures. Fixed the false blocked result for output reads that reference an original operation ID but are not new mutation receipts. A batch stops after a failed or blocked shared-fixture case; independent cases may be selected separately. No automatic replay, general recovery mutation or new release gate.

Regression was run in disposable L1 test2 Box `939752fe-fc1a-4a34-a2bf-06c2b9a817ec` (Create `f6939740513ca9826f252f675555c9da`). The first 29-test run identified an incomplete fixture catalog in the cleanup regression. After fixing the fixture, original Exec `459919601a89100a26c60eda27c37bd8` exited 0: **29/29 tests**, including the existing 19 TestKit tests, and offline manifest listing passed. The new tests cover the real Exec response shape, batch/JUnit, interrupted journal and guarded cleanup. Failure-triggered cleanup is verified in replay, not newly fault-injected on the installed controller.

### Installed Python native evidence

An independent nested controller was created under L0 solely for this acceptance. Outer Box `d38ef8e2-e882-4428-9b70-a6f2d724488c`, original Create `b93a50e88500806a639f315bebb58c70`. Verified published RC21 binary and installer SHA-256 against the release assets; signed Incus package source and exact reviewed native bootstrap/install plans. Incus 7.7 bootstrap `9c2ba8f7e3bfd56c2257d9f5823aa53c` and installation `634979f32d54beb8231faabd094638b9` exited 0; service active, anonymous MCP HTTP 401. No existing controller, credential or parent host configuration was changed. A dedicated short-lived credential was issued privately inside the new lab and revoked after testing.

Actual Python client connected to the installed loopback MCP service, discovered 37 tools, created and readied inner Box `79602ef0-b8a6-4827-bbb8-0ccffaeddeec` (Create `51a5f54d724cb90881d80718710f54e0`, Ready `e472fbca055e27b05327e2c87045afd6`). Native batch Exec `219dc42c562a7a5b305bff8d81d8772c` exited 0. See [complete sanitized case reports and exact receipts](../verification/evidence/RC21_MCP_SUITE_P12_NATIVE_PYTHON.json).

| Case | Steps | Declarative assertions | Observed |
| --- | --- | --- | --- |
| File/Artifact roundtrip | 8/8 | 12/12 | PASS including exclusive-target negative and Artifact deletion |
| Exec/idempotency | 5/5 | 20/20 | PASS including separate typed admission-error check |
| Combined batch | 13/13 | 32/32 plus typed error | PASS, 13/13 selected coverage labels, 31 scenario tool calls, 4.904 s |

Read-only live journal observation matched all six distinct original operation IDs and their work refs; the expected failed transfer stayed FAILED, the original Exec had guest exit 7, and duplicate Exec returned its original receipt. The batch produced per-case JSON, journals and JUnit; these 13 labels are not 37-tool product coverage.

Inner Stop `2112cf13bc57688f2bdcfab7a8e270bc` and Delete `5befb43032fc4c5ff7a45e22a461f841` succeeded. Independent all-project native instance inventory was empty. The exact created Artifact deletion succeeded and the report has no remaining tracked Artifact. The test credential was revoked. Third-party jsonschema 4.10.3 checked both schemas, both scenario files and both actual case reports in Exec `8cde6f80ec05838b3c2ae2cd981c8479`, exit 0. Outer L0 Stop `dfa1d0dca35551baaa0259ab5ccbe81f` and Delete `7c7d9b447984b2e8c3ccec5d08cdf289`, L1 regression Stop `c1f41aee3425cf6de54173b366ff0bd0` and Delete `728dc176b4663cf897b05cf8f4284158` all SUCCEEDED. Final host_status L0 owned=18, L1 test2 owned=0, both pending_creates=0 and bounded attention samples empty. Historical retained identities are expected.

### Status

P1 data contract and P2 core runner now have working Agent and installed Python parity for the first two cases; the previously missing installed Python evidence and external scenario/report schema validation are complete. P3 expansion can proceed. The optional batch runner does not yet validate every resolved argument against every advertised live inputSchema, automatically resume arbitrary interrupted mutations, or schedule general multi-resource cleanup; it provides safe read-only recovery coordinates and one explicitly guarded Artifact cleanup path. These remain incremental enhancements, not prerequisites for adding cases. No full CI or release certification was performed in this increment.

## 9. P3 first increment — lifecycle, files, network, volumes (2026-12-02)

Four new portable cases were added to the manifest, alongside the two P1/P2 cases. Tool-name coverage now reports selected and advertised catalog denominators separately, including an independently checked original-operation wait as operation_get coverage. Read-only operation_recover modes are classified explicitly even when the tool has a mixed-mode annotation; the existing transport opt-in is unchanged.

RC21 commit 32bb92b5460313d53e1288cf03b59c53355af745, L1 test2/test3 (Incus 7.7/dir). Fresh Agent native runs:

| Case | Steps | Evidence |
| --- | ---: | --- |
| lifecycle-observation | 23/23 | L1 test3, pr215-p3-life-1202; create, update, IPv4/IPv6/exec readiness, guest exit 0, all eight sections, log list/read, completed-original cancellation expected FAILED, recover inspect NOT_REQUIRED, two operation history pages, scoped activity, stop/start/delete and empty exact-name listing |
| filesystem-browse | 10/10 | L1 test2, pr215-p3-browse-1202; 22/22 assertions, stat/list/tree, filename/text/regex and exact text/base64/digest |
| filesystem-artifact-roundtrip | 8/8 | L1 test2, pr215-p3-artifact-1202; 12/12 assertions, seal/transfer/expected exclusive-target failure/delete |
| volume-baseline | 15/15 | L1 test2, pr215-p3-vol-1202; create, detached/read-write/readonly detail, guest mountpoint and marker write/read, snapshot list/restore, readonly write refusal and exact teardown |
| peer-forward-baseline | 15/15 | L1 test2, pr215-p3-network-1202; B readiness/IP and verified local HTTP, A default deny exit 28, grant and HTTP marker exit 0, revoke and deny exit 28, loopback Forward native verification and exact deletion |

Lifecycle was split at the connector call budget; the cancellation original was recovered from operation_list, not submitted again. File search exploration initially supplied invalid mode/parameter names; corrected to filename/depth after schema refusal before admission. The directory-scoped portable case verifies actual complete small-tree responses; the exploratory /root depth-limited result was not treated as complete. The 71 fresh passing case steps cover 30/37 distinct names (81.1%); no release or exhaustive mode coverage implied. The retained exec-idempotency case has P1/P2 installed-native evidence, but was not separately rerun in this increment. Six registered cases total 76 declarative steps, counting those five existing steps.

### Original and independent observations

- [Exact durable receipts for all eight work refs and final capacity observations](../verification/evidence/RC21_P3_AGENT_BASELINE_OPERATIONS.json): 45 distinct originals including setup, teardown, exploratory file and regression Exec; 43 SUCCEEDED and two expected FAILED (terminal cancellation and exclusive-target transfer); no UNKNOWN or pending original.
- [File browse exact args/assertions](../verification/evidence/RC21_P3_AGENT_FILESYSTEM_BROWSE.json) and [Artifact rerun exact args/assertions](../verification/evidence/RC21_P3_AGENT_ARTIFACT.json).
- Lifecycle Box 5719ffa2-5563-4f98-9086-328e8c0697de, Create 914d2a6da56093770d10a6e9d17430e2, Exec 846ef1deadf7197839959649bcea2faf guest exit 0, cancel 9a339c17d0251db43148a143a9b3bef3 FAILED ORIGINAL_ALREADY_DISPATCHED_CANCEL_UNSUPPORTED, Delete 5c822100c770ccc375ff2b362aaa9f5d SUCCEEDED; exact-name listing empty.
- Shared A a7060ea2-32c5-48e4-aca8-6d2be8cdcf54, B eb9fe33c-c429-4136-abb2-bfacbcc9c778. Volume 5db89b4f71d0bbf0cf506bf116aafa46; snapshot e88f9bee74cdfda971914a1ca4291454; mount marker write 1a645463a8b015811b0a1363c59318b6 exit 0; read-only check c7401de2b433fc6267a3ea7fa38a1b6f exit 0; deletion 4624c06850149e4639a5ec9622aa4f34 SUCCEEDED; volume list empty. Restore was not preceded by changed data (P4).
- Network original c9d56badc895c611975b2f6de3b7618b exit 28; grant fa41bf7bba209401ec25172c62eab5df; request 0162087ec523b6cb774b9c59817aab97 exit 0, stdout p3-peer-marker newline; revoke 335f22caa3770c4ed299a641cfab655c; original 8d5b468742222a418b4f5ae9a88d097c exit 28. Forward 332ecf705c40f8aba71ab71ecdab5b54 CONFIRMED/native_verified true, host bind 127.0.0.1; delete ee781bc2550e3e8d969a502919504cfa SUCCEEDED and list empty. No Host-side forwarded packet test or external exposure. A/B stop and delete succeeded, all fixtures removed. Final L1 test2/test3 owned=0, pending_creates=0, bounded attention samples empty. Historical retained identities increased as expected; not independent full native inventory.
- Full Python regression in A, original 66991c6ae386bf2098bd5ca204d2efb2, guest exit 0: 30/30 including the new recovery classification test, six scenario definitions and manifest listing verified. This was offline/replay validation of the new cases, not new installed Python native execution. No full CI.

### Next increment

Seven uncovered names are the archive chain: box_snapshot_apply, box_clone, box_rebuild, box_backup_apply, box_import, image_apply, image_list. Implement and rerun their portable baseline next, then run all selected cases against a disposable installed Python controller and compare exact Agent/Python results. P3 remains in progress; positive queued cancellation and reviewed mutation recovery belong to specialist lanes, and deeper file transfer/range, volume rollback and packet witness combinations remain follow-up. No new required gate or production changes.

## 10. P3 formal acceptance — representative native baseline PASS (2026-12-02)

P3 is signed off for the representative RC21 37-tool baseline, not exhaustive tool modes or release certification. Seven registered portable cases; 121 scenario steps, 226 declarative assertions plus one typed admission-error check, 119 unique coverage labels. Agent and installed Python both have positive representative evidence for all 37 names (including the correctly refused terminal cancellation).

### Archive chain and Agent evidence

Added archive-baseline: snapshot/clone, changed-file rebuild, portable backup export/import, guest execution of imported data, changed-file snapshot restore, private image publication and alias, exact resource cleanup. [Archive Agent original receipts and read observations](../verification/evidence/RC21_P3_AGENT_ARCHIVE_OPERATIONS.json): L1 test2 work_ref pr215-p35-agent-1202; 30 distinct successful originals, original marker SHA-256 894a8ceb18243991a362fb6c2c9e07973b823593d4da6f6a0e3eaae2e8e42b68 and changed marker SHA-256 7f8b1dfc466b6249f06cbe55c9174df2578e7754da793fded244ef5cba2a38f1. Clone, Rebuild, Import and restored source matched original content. Backup sealed at 186319204 bytes, SHA-256 3f60bc695f5fd04edafe91787f3037e78e2a96251292f01df019842681fe8e94. Imported guest exit 0. All three Boxes, three private Images, snapshot, backup and Artifact deleted; scoped inventory empty, owned=0/pending=0. Agent archive original elapsed span 497.159 s (includes gaps between calls), sum of original-operation elapsed durations 214.387 s; the Agent executed the developing scenario in segments and did not record an exhaustive tool-call count. One additional explicit changed-byte read on the clone and exact-name absence checks were added to the final portable case after the direct Agent sequence; the Agent verified change via guest exit and restored bytes and empty overall inventory, while Python ran every final assertion. Agent parity is representative semantic coverage, not a claim that the final JSON was replayed identically in both transports. Agent exec-idempotency evidence from P1/P2 remains applicable to the same RC21 build.

### Installed Python acceptance

Independent outer L0 Box 61f69aeb-bad9-4788-a2f0-e843cf76f2bf; native bootstrap with verified signed package source and pinned reviewed plan, installed verified release binary RC21 commit 32bb92b5460313d53e1288cf03b59c53355af745 / schema 8 / Incus 7.7. No existing controller modified. Original first batch Exec 574d750a7cbd3139258066251ca04195 exited 1: the wire operation_cancel response contains a separate cancel_operation envelope. Runner conservatively stopped BLOCKED_UNCERTAIN. Read-only history inspection Exec 52e0f597cc3d7dcf3568642bf9a882c5 recovered exact cancel 9243a3df05a6a917dcc797e6cf22a992, terminal FAILED ORIGINAL_ALREADY_DISPATCHED_CANCEL_UNSUPPORTED. No replay of the original; fix 995bae58d9f9efc4a65e2fb2cc8ecfbbc6d71ebf follows the cancellation attempt rather than its target; regression a2c214766af4142269eb9d1e583993d850a67f5a asserts exact attempt selection and conflict rejection. All five first lifecycle originals were settled before exact cleanup and fresh batch ID.

Final batch pr215-p3-fixed-1202, Exec aac0768ac369413166bdea2aa710d3e8 SUCCEEDED, guest exit 0. All cases and actual PASS reports validated against JSON Schema, regression 31/31 in 3.979 s. [Six full case reports and first Cancel regression evidence](../verification/evidence/RC21_P3_PYTHON_BASELINE_CASES.json); [complete archive report, batch summary, JUnit and final native Exec output](../verification/evidence/RC21_P3_PYTHON_ARCHIVE_AND_BATCH.json).

| Case | Steps passed | Assertions passed | Tool calls | Seconds |
| --- | ---: | ---: | ---: | ---: |
| filesystem-artifact-roundtrip | 8/8 | 12/12 | 22 | 3.702 |
| exec-idempotency | 5/5 | 20/20 + typed error | 9 | 1.231 |
| lifecycle-observation | 23/23 | 53/53 | 114 | 23.876 |
| filesystem-browse | 10/10 | 22/22 | 16 | 4.001 |
| volume-baseline | 15/15 | 25/25 | 49 | 7.066 |
| peer-forward-baseline | 15/15 | 29/29 | 81 | 16.519 |
| archive-baseline | 45/45 | 65/65 | 925 | 227.979 |
| Total | 121/121 | 226/226 + typed error | 1216 | 284.753 batch wall |

37/37 advertised names, 119/119 labels, no uncovered planned or catalog names. Across case reports 68 distinct terminal receipt IDs (66 SUCCEEDED, two expected FAILED); reads and duplicate receipt IDs are not counted as additional originals. Tool-call count includes frequent read-only polls (excludes discovery transport overhead and fixture setup/teardown); archive compression dominates the elapsed time. Prefer bounded server-side waits in later optimization rather than claiming the present runner is efficient. Agent/Python timing is not a controlled same-environment benchmark.

### Cleanup and boundary

Exact first lifecycle Box cleanup and final shared A/B cleanup succeeded. Inner scoped inventory: no Boxes, Images, Volumes, Forwards or Artifacts. Dedicated test credential revoked and independent all-project Incus instance inventory empty. Outer Stop 2c249343d51a2c272dd294aab52c8f21 and Delete 61215ad99e4b9a3cb0492eed5b1fa5b5 SUCCEEDED; exact lab name listing empty; L0 owned=18, pending_creates=0, bounded attention sample empty. [Outer original receipts and final observation](../verification/evidence/RC21_P3_PYTHON_LAB_OPERATIONS.json). L1 test2/test3 disposable fixtures removed as recorded above.

**P3 PASS.** Proceed to P4. Remaining work deliberately belongs to P4/P5/P6: deeper parameter combinations, changed-data Volume rollback, host-forward packet witness, image export/import/boot variants, ResourceLink wire checks, positive queued cancel, reviewed recovery apply, fault and quota lanes, CI consolidation and polling efficiency. No full CI run or production release signoff claimed. No new mandatory gate, product behavior or parent-host protection changes.

## 11. P4 deep combinations — Agent native evidence complete for the exercised chains; Python/wire pending

Candidate: installed RC21, commit `32bb92b5460313d53e1288cf03b59c53355af745`, schema 8, Incus 7.7/dir, L1 test2. The exact parent is the existing authorized L0-owned nested controller `pr208-c114-native` (UUID `67498cd4-e5da-4d43-a5ac-e269fe7234db`); bridge, binary SHA-256 and child UUID were independently matched. No controller upgrade, physical parent host modification, public listener or credential changes were made.

### Portable case inventory and capability-level evidence

The separate [P4 manifest](../../tests/mcp/p4.json) registers seven cases. The following counts are the **planned declarative** denominator, not a claim that both transports replayed every step of the final JSON. Agent execution used direct evolving probes and saved original receipts/observations; several final assertions were added when turning those probes into portable cases.

| Case | Steps / labels | Assertions | Agent native semantic evidence |
| --- | ---: | ---: | --- |
| volume-deep | 35 | 53 | PASS: real RW data change, snapshot restore including removed/new files, RO write refusal, resize metadata, independent copy, deletion; [originals](../verification/evidence/RC21_P4_VOLUME_OPERATIONS.json) and RC21_P4_VOLUME_AGENT_01 through _05 |
| filesystem-deep | 10 | 23 + typed negative | PASS: batch create, line windows, byte ranges, digest, batch read, preview without mutation, invalid UTF-8 refusal; [observations](../verification/evidence/RC21_P4_FILE_AGENT_READ.json) |
| filesystem-staged-transfer | 16 | 36 | PASS: two ranges, verified prefix 0/3/6, commit and stage release, exact bytes, abort and absent destination, native copy; [commit](../verification/evidence/RC21_P4_FILE_AGENT_TRANSFER.json), [abort/copy](../verification/evidence/RC21_P4_FILE_AGENT_ABORT_COPY.json) |
| peer-ipv6-packet | 10 | 18 | PASS: global guest IPv6 capture, local listener, default denial exit 28, directional grant and exact HTTP response, revoke and denial exit 28; [address](../verification/evidence/RC21_P4_IPV6_AGENT_ADDRESS.json), [initial](../verification/evidence/RC21_P4_IPV6_AGENT_01.json), [grant/revoke](../verification/evidence/RC21_P4_IPV6_AGENT_02.json) |
| operation-restart-streams | 10 | 27 | PASS: separate guest exit 7, independent stdout/stderr offsets, tail, binary base64 fallback, restart/readiness/persistent marker; [streams](../verification/evidence/RC21_P4_OPERATION_AGENT_STREAMS.json), [restart](../verification/evidence/RC21_P4_OPERATION_AGENT_RESTART.json) |
| image-portable-boot | 22 | 51 | PASS: persistent source marker, private publish, unified gzip export and range/EOF reads, import and boot, exact content/digest, teardown; [seed](../verification/evidence/RC21_P4_IMAGE_PERSIST_AGENT_01.json), [boot](../verification/evidence/RC21_P4_IMAGE_PERSIST_AGENT_02.json), [cleanup](../verification/evidence/RC21_P4_IMAGE_PERSIST_AGENT_03.json) |
| filesystem-cross-box-copy | 7 | 16 | PASS: 5 binary bytes across distinct Boxes, digest parity, same-key duplicate original, new-key exclusive-target FAILED, unchanged bytes; [evidence](../verification/evidence/RC21_P4_FILE_AGENT_CROSS_BOX.json) |
| **Total** | **110** | **224 + one typed negative** | **110 planned labels; 18 distinct planned tool names including operation_get** |

The seven capability chains have representative Agent native PASS evidence. The 18/37 (48.6%) figure is **P4 manifest planned tool-name scope**, not a reduction in P3's separately demonstrated 37/37 representative baseline, nor a percentage of all product modes. At this Agent checkpoint, the exact final P4 JSON batch had not yet run against a live Python MCP client. The subsequent installed-native results and final sign-off are recorded in section 12.

Additional independent P4 checks, outside the seven portable cases:

- TCP Forward: native confirmed, actual controller-local HTTP response, exact deletion, no remaining Forward and connection refusal exit 7. [TCP evidence](../verification/evidence/RC21_P4_FORWARD_AGENT_TCP.json).
- UDP Forward: independent guest listener response, free loopback port, native confirmed, controller-local datagram marker, deletion, empty Forward list and no response after deletion (witness exit 0). [UDP evidence](../verification/evidence/RC21_P4_FORWARD_AGENT_UDP.json). Both packet witnesses ran in the exact nested controller guest, not the outer physical host. No external exposure.
- ResourceLink Agent lane: omitted/false structured parity across read/stat/search; explicit true for read returned inline data and an observed attachment. [Agent observations](../verification/evidence/RC21_P4_RESOURCE_LINK_AGENT.json). This does **not** establish the exact raw content array or explicit list/search opt-in.
- Added `scripts/mcp_resource_probe.py`: read-only wire preference checks against an already authorized loopback client, for omitted/false/true on read/stat/search, strict structuredContent and legacy JSON parity, expected type sequence and exact URI/name/size, with sanitized checks. Three offline unit tests exercise missing/unexpected links, wrong URI/size, and missing or mismatching structured/legacy data. No credential initialization is performed by the probe.

### Corrections and regression

The initial Image chain successfully exported/imported/booted, but a temporary `/tmp` marker was absent after boot (guest exit 3); no content-persistence PASS was inferred. [Initial observations](../verification/evidence/RC21_P4_IMAGE_AGENT_INITIAL.json) and [cleanup](../verification/evidence/RC21_P4_IMAGE_AGENT_INITIAL_CLEANUP.json) retained. The second run used an exact persistent 27-byte root marker, SHA-256 `e2adb5336872ac95f84c5b9a2fe5e21333b2f6936fb95cb35495340c2d91a97b`, and passed after import/boot. Export size 186304077 bytes; first/next/last range and exact EOF observed, not a complete independently streamed archive digest.

Git was not installed in the nested test controller; exact GitHub source files were staged without package changes. The first offline regression lacked the historical replay fixture; adding the fixed-revision fixture restored the test setup. The final regression at source commit `4b367813e5ad2e90042cb473c24e60dd09bf3166` ran 34/34 tests, all 14 scenario definitions validated structurally, and seven P4 cases listed. Native outer Exec `ea84dac5b9a9f3e0fb6ddf30487f74ce`, guest exit 0, 4.090 s for regression. [Full evidence](../verification/evidence/RC21_P4_PYTHON_REGRESSION.json). Offline/replay evidence is not native Python acceptance. Third-party schema validation of the final P4 files and full CI were not rerun.

### Exact cleanup and outstanding verification

Before cleanup, both remaining disposable Box histories were fully paged: A 38 SUCCEEDED / 1 FAILED, B 8 SUCCEEDED / 1 FAILED, no unresolved originals (the failures remain durable observations, including the expected exclusive-target negative). Exact Stop/Delete: A `ecce317f8429b52b49ab747bdb8e096c` / `3138568b1c16f287a32f83b55c558ca7`; B `587a0b88618d9a1e439a444c944b954a` / `8c9854b9a602856d7ceb3e5b8632b525`; all SUCCEEDED. Final scoped lists empty for Boxes, Volumes, owned Images, Artifacts and Forwards; owned=0, pending_creates=0, active peer directions=0, bounded attention sample empty. [Cleanup receipts](../verification/evidence/RC21_P4_AGENT_CLEANUP.json). Independent restricted native instance inventory empty and exact staged test-source directory removed in outer Exec `536c4d1904262efa27d9d1236e082f0a`, exit 0; [native evidence](../verification/evidence/RC21_P4_NATIVE_CLEANUP.json). Existing nested controller preserved; historical identity/address reservations are not live resource leaks.

**Historical P4 Agent checkpoint: PARTIAL / pending installed Python and raw wire evidence (superseded by section 12).** The prior platform safety refusal blocked the attempted dedicated test credential initialization. No alternate credential acquisition or retry of the refused action was attempted. The remaining permitted validation is a normal owner-authorized local execution using an already valid dedicated test credential, fresh disposable fixtures, the P4 manifest and the read-only wire probe. Record actual batch/JUnit results, all 110 planned labels/assertions and the nine raw tool responses' checks; settle originals and clean up those fresh fixtures. No need to change controller or refresh the public MCP catalog. Specialist queued cancel, reviewed recovery/faults and physical quota remain P5, not newly signed off here.

## 12. P4 formal sign-off — installed Python and ResourceLink wire PASS

**P4: PASS (selected deeper capability cases; not full-release certification).** All remaining P4 native Python and raw-wire checks completed on 2026-12-02 (Pacific time) / 2026-12-03 UTC against the existing installed L1 test2 RC21 controller, commit `32bb92b5460313d53e1288cf03b59c53355af745`, schema 8, Incus 7.7/dir. The owner configured an authorized temporary local credential in the exact nested controller; no credential content was retrieved into the conversation or committed. The earlier platform refusal to initialize a credential was not retried. No product binary, controller configuration, host protection or MCP catalog was changed.

### Installed batch

Suite revision `a9e0dd6d3fc81375f089d602342d9cb60969a666`, batch `pr215-p4-py-live-1202`. Two fresh fixtures: A `13bd864d-d402-41c8-a28d-92f99f4a00d0`, B `b5013fa2-36bf-44c5-aad3-357662a4d177`. Exact fixture setup and staged-source blob hashes: [preparation](../verification/evidence/RC21_P4_PYTHON_LIVE_PREPARATION.json). Authorized real loopback smoke passed 7/7, including 37-tool discovery and schema 8.

| Case | Passed steps | Passed declared assertions | MCP calls | Seconds |
| --- | ---: | ---: | ---: | ---: |
| volume-deep | 35/35 | 53/53 | 124 | 21.583 |
| filesystem-deep | 10/10 | 23/23 + typed negative | 18 | 4.854 |
| filesystem-staged-transfer | 16/16 | 36/36 | 37 | 5.831 |
| peer-ipv6-packet | 10/10 | 18/18 | 68 | 15.250 |
| operation-restart-streams | 10/10 | 27/27 | 40 | 8.159 |
| image-portable-boot | 22/22 | 51/51 | 464 | 114.663 |
| filesystem-cross-box-copy | 7/7 | 16/16 | 18 | 3.793 |
| **Total** | **110/110** | **224/224 + typed negative** | **769** | **174.482 batch wall** |

Coverage: 110/110 planned capability labels, 18/18 planned tool names, 37 catalog tools, no uncovered planned items. The other 19 names are outside this P4 manifest; P3 separately verified the 37/37 representative baseline. This is not a percentage of all product modes.

Original outer Exec `51d50e0176766dcc5aaff0c1144208f7`, SUCCEEDED, guest exit 0. All seven reports, batch summary, JUnit (110 tests, zero failures/skips) and report hashes preserved: [cases 1–2](../verification/evidence/RC21_P4_PYTHON_LIVE_CASES_01.json), [cases 3–5](../verification/evidence/RC21_P4_PYTHON_LIVE_CASES_02.json), [cases 6–7 and batch/JUnit](../verification/evidence/RC21_P4_PYTHON_LIVE_CASES_03.json). The 65 unique referenced durable originals were independently reread: 64 SUCCEEDED, one expected FAILED / SFTP_EXCLUSIVE_TARGET_EXISTS (`73dc15654736cd582140c4fcb5107486`); no UNKNOWN or pending original. The separate typed refusal is NOT_ADMITTED. [Originals](../verification/evidence/RC21_P4_PYTHON_LIVE_ORIGINALS.json).

### ResourceLink wire and accounting correction

Using the same authorized client and existing synthetic fixture, the raw response probe executed nine real MCP tool calls (read/stat/search × omitted/false/true) and passed 54/54 checks in 2.492 seconds. Verified structuredContent, legacy text JSON equality, exact content type sequence, omission/false with no ResourceLink, true with the expected URI/name/size, and unchanged inline data. Original outer Exec `9a16a79b5e18bfeffa692b8b278977d7`, exit 0. [Smoke and wire report](../verification/evidence/RC21_P4_PYTHON_LIVE_WIRE.json). This is the installed opt-in envelope scope, not OAuth-browser, arbitrary resource retrieval, revocation, or every protocol-version mode.

Report audit exposed a runner-only accounting defect: the successful ordinary (non-special-cleanup) Artifact Delete did not remove its ID from remaining_created_artifacts. Preserve the original report unchanged. Exact delete original `848a078757a4eb95cc19645e77bf323a` is SUCCEEDED with action artifact_delete and affected Artifact `73f458e461f128df1b62a4a082ccc446`; independent inventory was empty. The actual 110-step verdict remains PASS. Fix `feec089b4f9f2f2c6d709754eb32f7692c86a221` only releases the tracked ID on an exact successful matching delete observation, preserving conservative accounting for wrong/missing identity or failed deletion; regression `761595cd7af6cb8da246d9222183fb2e0a78f7f8`. Full offline/replay regression after fix: 35/35, outer Exec `180b8dccefc60004c8c1ce4cb70ac4f1`, guest exit 0, 4.807 seconds. No repeat of the long native batch after this reporting-only fix. The original native reports and independent live reconciliation remain the evidence, not a fabricated corrected historical report.

### Cleanup and disposition

A Stop/Delete `f7239afec891ff4285bf0290162a9217` / `fa9224398d9b4de3c87b2b4bc3cde9fb`; B Stop/Delete `390b92f84c6c1ffd7bb01b63e6d73c84` / `fda35bffb62ff4a82fce103bfea8f51c`; all SUCCEEDED. Final scoped lists empty for Boxes, Volumes, owned Images, Artifacts and Forwards; owned=0, pending_creates=0, active peer directions=0, bounded attention sample empty. [Cleanup](../verification/evidence/RC21_P4_PYTHON_LIVE_CLEANUP.json). Independently confirmed restricted native instance inventory empty; all seven journals complete with no steps requiring review, exact journal SHA-256 values recorded. Removed the temporary local credential file without displaying its contents and removed the exact staging directory. Existing nested controller preserved. Outer cleanup Exec `e6b8e8fb90b3d7ab5ac47b52a8467fce`, guest exit 0. [Audit, regression and closeout](../verification/evidence/RC21_P4_PYTHON_LIVE_CLOSEOUT.json). The owner-issued credential was requested with 45-minute lifetime; exact credential ID was not supplied, so explicit server-side revocation is not claimed.

All P4 planned cases, independent TCP/UDP packet witnesses, and explicit ResourceLink wire checks are complete. External jsonschema was not installed on this controller; built-in scenario validation, report assertion counts and JUnit audit passed, but third-party schema validation of these final P4 reports was not run. Full CI was not run. Specialist queued cancellation, reviewed recovery/faults, physical quota, and authorization/version-specific protocol cases remain P5/P6 work. **P4 signed off within the above scope. Proceed to P5.**
## 13. P5 specialist acceptance — selected native matrix PASS (2026-12-02 Pacific)

P5 integrates the existing native N2 fault and protocol helpers rather than duplicating them in the portable Python runner. Product tools, host protection, the original native oracles and release gates are unchanged. [Specialist index](../../tests/mcp/p5-specialists.json) maps 22 named jobs to 102 required outcome markers; the four RC21_P5_SPECIALIST_MARKERS files and RC21_P5_SPECIALIST_RUN_IDENTITIES.json preserve the original exact timestamps and job identities. All 102 indexed markers and 22 identities were cross-checked without missing evidence. Nineteen jobs are from the exact released RC21 source 32bb92b5460313d53e1288cf03b59c53355af745 ([native run 47006086030](https://github.com/vanishs/boxweave/actions/runs/47006086030)); the other three initially came from earlier PR211 source a07eae3. They now also have fresh exact PR-head native evidence at e4bbd229f38e574820cca84d4c2f3131296e8b78 ([N2 run 47040958989](https://github.com/vanishs/boxweave/actions/runs/47040958989)), with all 21 required recovery markers verified in decoded logs. All 22 indexed job names in that new run had successful individual job conclusions, regardless of the enclosing workflow's completion status. [New original job/marker evidence and fresh Agent check](../verification/evidence/RC21_P5_CLOSEOUT.json).

| Specialist | Disposition and demonstrated scope |
| --- | --- |
| P5.1 queued cancellation | PASS: exact RC21 scoped-s2-native, positive undispatched cancel with no native effect, dispatched Exec cancellation refusal, cancelled long poll read-only. |
| P5.2 reviewed recovery / Project repair / GC | PASS for selected supported recovery leaves: fresh exact PR-head CLI/MCP/automatic jobs prove stale review, Project repair apply, reconnect, discard, restart resume, revoked-Actor offline takeover and no replay. Three installed RC21 Agent targets have read-only clean Project review parity (4 steps/21 assertions each, 12 steps/63 assertions total); test1 retained its four owned Boxes. GC: fresh exact PR-head scoped-exec-retention native CLI job verifies actual retention, lost acknowledgment, exact review release without DELETE replay, audit and independent physical cleanup (13 selected markers). Prior [C6 authenticated MCP GC positive apply](https://github.com/vanishs/boxweave/pull/213#issuecomment-7362292195) retains receipt 4f5c293cd241451ef5ff0992017da39a and exact original 8464b4008c899892644a8198b3f28c3c, with no native retry; this is prior-source evidence, not a new RC21 MCP GC apply. Recovery-related control/state source did not change in the comparison from installed C6 4fdbc2b to RC21; unrelated file-control and install/CLI changes did. |
| P5.3 interruption and faults | PASS: overlap, Exec crash, Create/Delete/Exec before/after WAL cuts, Update acknowledgment WAL cuts, transport faults, Stop lost acknowledgment, malformed Exec and original offline retirement; actual native ledger/poststate checks, no blind replay. |
| P5.4 physical quota | PASS in the exact RC21 hosted quota fixture: real kernel EDQUOT, near-limit mount, typed output behavior, original receipt and guest exit, independent removal; separate no-quota fixture verifies truthful warning. This does not attest physical quota on the current dir-backed L1 or L0. |
| P5.5 protocol and authorization | PASS for selected cases: real previous official SDK 1.6.1, legacy protocol catalog and native lifecycle, installed OAuth refresh/revocation and one effect, authorization/expiry races and stalled-client disconnect, plus P4 raw ResourceLink evidence. No new external-browser/OAuth or Agent approval-control certification. |
| P5.6 reusable entry and evidence reconciliation | PASS: separate read-only scenario manifest, specialist crosswalk and exact existing workflow entry documented in the suite README; independent source/quality workflow for e4bbd22 passed, including the complete offline Python regression. Fresh Agent run in test1 verified exact scenario assertions, not a Python transport run. |

No new mutation, credential initialization, host fault injection or modification of existing Boxes was performed for this closeout. The native fault jobs use their existing isolated hosted fixtures; historical results are retained and not represented as newly dispatched Operations. P5 is signed off for the selected documented specialist matrix using current and explicitly scoped prior evidence. Not performed: a fresh installed Python execution of the P5 read-only case, fresh RC21 authenticated MCP GC apply, exhaustive recovery/fault or protocol matrix, physical quota attestation on the live controllers, and full release certification. These are evidence limits, not new mandatory gates. P6 can consolidate the runner and CI entry points without replacing or weakening the native fault oracles.

## 14. P6 — CI integration and consolidation (2026-12-02 Pacific)

**Implementation and offline acceptance PASS; first installed hosted execution pending.** [Exact source/replay evidence](../verification/evidence/RC21_P6_INTEGRATION.json). The optional suite now has one profile selector and the existing Python execution core, shared by local operators and an advisory installed-native CI step. No product code, release gate, tool catalog or native oracle is changed.

| Profile | Scope |
| --- | --- |
| contract | Offline validation of all 15 portable scenarios: 235 steps, 471 assertions and two typed expected errors. Does not contact a controller. |
| smoke | Four-step, 21-assertion clean Project review, read-only; no disposable Box required. |
| affected | Explicit case IDs and/or tags across P3/P4/P5 manifests; exact selected inputs required, no implicit unrelated scenarios. |
| full | All 15 portable scenarios, using the original step/wait/error contracts. |
| specialist | 22 original installed-native jobs and 102 indexed witness requirements; index/locator only, never simulated PASS. The original isolated SDK, kernel, CLI and fault fixtures remain the execution authority. |

### Installed CI integration

The existing N2 PR-only scoped-pr211-automatic job first runs its unchanged install/recovery helpers, original lane assertions and crosswalk. After these pass, the optional portable step reuses the same exact installed candidate and the job's already-issued local credential. Default smoke performs only read-only calls. Repository variables can opt in to affected or full. The hosted adapter checks the exact installed source and binary, healthy empty owned capacity and independent native instance inventory; creates at most two shared disposable Boxes only when the selected cases declare those inputs; supplies exact captured UUIDs and a candidate loopback port; runs the same sequential Python scenario runner; and tears down only those verified setup identities after all selected cases pass. A failed, blocked or uncertain setup/body does not trigger a new-key replay or inferred cleanup. It retains original journals on the disposable VM; VM retirement is not a product cleanup PASS.

JSON, append-only sanitized journals, per-batch JUnit and an overall index/JUnit summary are uploaded as a separate advisory artifact. Non-PASS results retain explicit nonzero exit codes even though the advisory step and its upload do not alter the original CI gate. Dependency-skipped cases now have a distinct schema-valid minimal report shape (no fabricated candidate or execution evidence), with SKIP steps in JUnit. Existing executed report structure is retained. Full/affected are selectable rather than adding a second installation/job to every change; the existing 30-minute job/credential budgets apply and a timeout or expiry is not PASS.

### Regression and deduplication decisions

On the existing owned development Box, source d066e89 and final implementation c4a5844 each passed 40/40 focused Python tests (4.823 s and 4.914 s respectively, guest exit 0); the latter original Exec bf6066e413ea6b05e1e1a5687b104628 also passed Shell and YAML checks. Tests cover selection, declared fixture dependencies, exact receipt identity, advisory preflight, staged orchestration, failed/UNKNOWN dependency holds, and report/JUnit disposition. The underlying runner's HTTP replay and negative tests remain. A third-party JSON Schema validator was not installed in this Box; the new skipped report branch was checked by the regression shape assertions, not external schema validation.

No historical tests are removed. P3/P4 portable representative coverage overlaps some native SDK file/lifecycle/operation cases, but the existing real official SDK wire, authorization, independent native inventory, packet, kernel quota, crash/WAL and reviewed recovery witnesses establish stronger or different properties. The new portable runner is supplemental until equivalent exact-source evidence justifies any individual deduplication. Prior measured batch wall times (P3 284.753 s; P4 174.482 s) are different workloads and environments, not evidence of a CI speedup; the 4.914 s offline test run is not native performance. No extra mandatory gate or universal test whitelist is introduced.

See [profile and release runbook](../../tests/mcp/README.md#p6-profiles-and-ci-runbook). P0–P6 developer implementation is complete within the selected scope. A fresh hosted advisory artifact and final exact-head repository CI are not yet observed; do not treat their pending state, the prior native P3/P4/P5 evidence, or the offline regressions as a new full release certification. Keep the draft PR unmerged until the applicable original gates and owner release decision are satisfied.

## 15. P7 usability and coverage-audit follow-up

Owner requested P7.1-P7.6 first. P7.7-P7.9 (coverage denominator audit, release gap closure and independent installed one-command final acceptance/efficiency) remain separate. No change to product MCP contracts or required release gates.

| Phase | Delivery |
| --- | --- |
| P7.1 | Remove the new workflow-wide continue-on-error conflict; keep the original fatal gate and witness tests unchanged, log advisory portable exit explicitly after them. |
| P7.2 | Optional controller-local mcp_acceptance.py; read-only smoke by default, explicit full/affected, offline plan and previous-run inspection. |
| P7.3 | Ordinary authorized installed CLI issuance, private in-memory credential, exact receipt ID, 30-minute TTL, finally revocation; supplied credential remains untouched; uncertain issuance is not replayed. |
| P7.4 | Share existing fixture orchestration, configured default image, readiness and network prerequisite assertions, exact fixture IDs/port and sequential case execution, verified cleanup after PASS; retain partial journals and resources on non-PASS. |
| P7.5 | Independent [Agent execution guide](../verification/MCP_AGENT_ACCEPTANCE.md). |
| P7.6 | Independent [Python operator guide](../verification/MCP_PYTHON_ACCEPTANCE.md), source-root README, docs and developer registry, acceptance map and advanced suite references. |

The one-command local route uses the existing portable runner and hosted fixture helpers without requiring an empty Project. It observes initial and final identity/capacity and does not certify independent physical inventory. Full is portable scope, not every product mode. It never automatically installs packages, provisions an independent controller, performs specialist fault injection or changes host security policy. Temporary token issuance is a credential-state mutation even during read-only smoke. A hard interruption may require operator review of the recorded original and credential ID. The new wrapper is source tooling, not yet a release installer asset.

### P7.1-P7.6 implementation verification (2026-12-02 Pacific)

The initial P6 exact-head quality, S25 and S2 runs failed the existing witness assertion against workflow continue-on-error. The assertion was not changed. P7 source revision `6ea328f51f5bdccd9c4b3c1680bd62e6d256cd36` removes the conflict and explicitly records an advisory non-PASS after the original gates. Reused owned L0 development Box `08e95578-f550-4f7a-be7e-4d0041eb720b`, staged source directory `/root/pr215-p7-8a0113c`. First focused regression Exec `fc4b92bbd75f9d9e0aa02fc4252633ee` guest exit 0, 45 MCP Python tests and 15 original S2 witness tests. Final updated-source Exec `82bca3ca4d661d6769d3d9b980fd854c` guest exit 0, 45/45 in 4.920 seconds and 15/15 in 0.159 seconds, offline full plan 15 cases/235 steps/471 assertions, workflow YAML parsed. All 13 changed files passed UTF-8/LF/final newline/whitespace review; all 12 distinct relative targets in the two new guides resolved at the candidate revision. The L1 read-only host_status verified real RC21 field names and the on-demand default image observation; no shared controller mutation or new live credential issuance occurred.

P7.1-P7.6 implementation and focused offline/replay checks PASS at this source scope. New hosted exact-head CI, actual local CLI-issued temporary credential lifecycle and installed one-command full execution are not signed off by these tests; preserve them for independent P7.9 evidence. P7.7 and P7.8 coverage denominator/release gap audit remain open. The initial incomplete workspace inspection found an unstaged witness test (guest exit 2) and was resolved by staging the actual source/dependencies; original evidence was retained. No merge, product binary release or stable signoff.

## 16. P7.7-P7.9 coverage audit, gap closure and operator verification

See the [canonical coverage and stable release audit](../verification/MCP_RELEASE_COVERAGE_AUDIT.md) and [original evidence](../verification/evidence/RC21_P7_7_9_AUDIT.json). The expanded full plan has 18 cases, 265 steps, 565 assertions, two typed errors and 263 unique labels. P7.7 defines and computes 37 tool names, 117 reviewed primary selectors and 46 named boundaries; 106/117 selectors exercised and 105/117 intended outcomes planned, 34/46 selected boundaries planned, not newly executed percentages. P7.8 adds three portable cases and scoped live Agent witnesses, and reconciles all C01-C12 mandatory obligations, preserving specialist original evidence and open exact stable/physical requirements. P7.9 corrects the observed 4b48b0d installed advisory smoke failure (MCPUnsafeMutation on a read-only mixed Recovery mode), invokes shared operator orchestration in hosted CI with existing authorized fixture credential, and introduces bounded server waits, stage progress and actual public CLI HTTP-replay regression. Final source 457f10c, development Box Exec 8858e050ac47ddbd2384313db520df88 guest exit 0, 51/51 focused MCP and 15/15 original witness tests; prior 4b48b0d six workflows and 32/32 original PR N2 jobs complete success, advisory report independently FAIL. New exact-head CI and actual installed one-command full/temporary credential lifecycle remain open, as do identified stable release gaps. No release, merge, new live credential issuance or weakening of required native gates.

### P7.8-P7.9 follow-up (2026-12-02 Pacific)

Exact 07b69b4 N2 32/32 original jobs PASS; real hosted operator smoke 4/4 steps, 21/21 assertions, total 1.672 s, supplied authorized test credential, [artifact 15691443427](https://github.com/vanishs/boxweave/actions/runs/47049762863/artifacts/15691443427). Fresh exact specialist markers reconcile UDP, raw file CAS denial, queued cancellation, MCP reconcile, project repair/discard and physical quota within their native scopes. L1 disposable snapshot-expiry update/readback and connector refused replace/delete/unchanged synthetic file PASS, fixture cleaned and initial owned count restored. New snapshot-expiry portable case makes plan 19 cases/273 steps/579 assertions/2 typed errors, 107/117 primary selectors invoked and 106/117 required outcomes planned, 35/47 selected boundaries. Local Box regressions 51/51 + 15/15 at bb8998c, original Exec 6f9efde3b46531537abfba6159b19c23 guest exit 0. Temporary PR215-only full advisory CI selection enables the remaining installed full run; remove before merge. New exact full report pending, actual auto-issued credential lifecycle not signed off. Local catalog empty on observed controllers; Image promote and fresh RC21 MCP GC apply remain outstanding, physical target and formal stable release dispositions remain separate. [Follow-up evidence](../verification/evidence/RC21_P7_8_9_FOLLOWUP.json) and [audit](../verification/MCP_RELEASE_COVERAGE_AUDIT.md).

### P7.8-P7.9 installed Full and promotion closeout checkpoint

Exact `d1349786a482569e2e85c4bbb87c1061a66839c2` all 6 workflows and 32/32 original N2 jobs passed. Downloaded Full artifact 15693168163 confirms 19/19 cases, 273/273 steps, 579/579 assertions, 2/2 typed expected errors, 271/271 labels; 335.888s operator wall, 519 case tool calls, setup/teardown PASS. 107/117 actual portable selectors exercised and 106/117 required outcomes passed. Fresh RC21 L1 test2 catalog promote -> independent private fingerprint -> new Box boot/readiness -> exact cleanup and original cache preservation PASS. Nine extra registered expected outcomes map to explicit separate current native/Agent evidence, yielding 115/117 across scopes, not a single-run coverage or release verdict. PR-only supplemental installed GC plan/apply witness now implemented using a separate Box incarnation, exact reviewed digest, original and recovery IDs, independent physical/ledger oracle and retained original CLI test; compiled both probes and passed syntax/format + 15 original witness-map checks on development Box Exec 2d62f02e004625bb5adbb2cc25f6d3f8 (interface-compatible f0f9bc91 base), exact new CI pending. Temporary PR215 Full selection removed; default smoke restored. Remaining fresh native GC result, real operator automatic credential lifecycle, and independent stable physical/release dispositions are not signed off. No need to repeat the passed Full on unchanged portable/product source. [Evidence](../verification/evidence/RC21_P7_FULL_AND_PROMOTE.json) and [canonical audit](../verification/MCP_RELEASE_COVERAGE_AUDIT.md).

### P7.8 formal scoped sign-off / P7.9 final operator witness

Exact `df2c604242558dc88c93544249a42b11278d837a`: all six CI workflows and 32/32 N2 PR jobs PASS. [Retention job 144075961723](https://github.com/vanishs/boxweave/actions/runs/47054973953/job/144075961723) now proves authenticated official-SDK MCP GC plan/apply with a fresh separate Box incarnation, exact original `7b5b35cf749466baabd20058ada9f7be`, native ID `4b4fef56-33a9-4053-9acc-7272e9a74516`, recovery `351619107e3c95d1bb13ef8e8fb73dcf`, no retry, independent durable audit, sibling preservation and exact fixture cleanup. Original CLI native oracle also passes. **P7.8 PASS** for the scoped registered primary-mode matrix: 106 portable required outcomes + 11 distinct mapped native/Agent outcomes = 117/117 across recorded source identities; not exhaustive parameter, physical-target or stable release coverage. Restored default installed Smoke also PASS (4/4 steps, 21/21 assertions, 1.327 s, supplied credential). **P7.9 remains open only for the actual automatic LocalLease credential issuance/revocation witness** within the operator suite scope. The authorized empty RC21 L1 test2 controller has the exact smoke subset staged and offline validated; owner runs the normal documented local entry and shares no credentials. [Closeout evidence](../verification/evidence/RC21_P7_8_GC_CLOSEOUT.json). Stable release conditions remain separate; no merge, release or live credential issuance in this checkpoint.

### P7.9 final operator sign-off

**P7.9 PASS.** Owner-authorized actual automatic-credential Smoke on RC21 L1 test2, source runner df2c604, installed 32bb92b5, Project user-1001, schema 8: 4/4 steps, 21/21 assertions, 4/4 labels, wrapper 2.900 s, five case calls, credential REVOKED. Independent original outer Exec 778af6d291b7742e2c8a2e0d26cbc99d SUCCEEDED, guest exit 0: verified exact run directory 0700, issuance intent, original report hashes, and exactly one matching durable credential row with revoked=1; no secret read or exposed. Final live capacity owned/pending/active directions all zero. Prior installed Full and native GC results retained unchanged. P7.7-P7.9 scoped sign-off complete; formal stable target acceptance remains separate. [Final operator evidence](../verification/evidence/RC21_P7_9_OPERATOR_CLOSEOUT.json) and [canonical audit](../verification/MCP_RELEASE_COVERAGE_AUDIT.md). No merge or publication.
