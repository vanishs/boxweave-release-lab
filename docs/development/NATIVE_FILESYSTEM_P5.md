# P5 — Experimental MCP Files research and next correction batch

Date: 2026-11-29. Reviewed BoxWeave commit `a136634c050ad26b091a3fa7785acb143d2d35a0`. Owner requested sequential P5.1/P5.2 research, isolated experiments where useful, and one consolidated recommendation for the next task. This is research and design, not product implementation, feature advertisement, or a new acceptance gate.

**Recommendation:** complete both research slices; defer production Files integration under D05. Keep the supported 25-Tool catalog, existing Resources, Schema 8, Tools-only transfer and official Go SDK. Prepare only justified shared-core corrections; no speculative extension router, additional database, public file API, vendored SDK patch, client-specific shim or new service. P5 does not block P6.

## P5.1 — Standard, SDK and actual client capability

- Exact upstream draft: [experimental-ext-file-uploads at 8a859b8f268926fe4beb84d78565e7cc6f9fa617](https://github.com/modelcontextprotocol/experimental-ext-file-uploads/blob/8a859b8f268926fe4beb84d78565e7cc6f9fa617/specification/draft/file-uploads.md), commit 2026-11-09 08:52:35 -08:00, file SHA256 `36702c5b5c3e2cf5466b3d554a7e3728370f7ed09515b04cddc3102efa1ebb20`. Both ls-remote and cloned HEAD matched. The draft is experimental, not an accepted SEP; the proposed extension identifier is io.modelcontextprotocol/files, protocol 2026-07-28+. The [working-group blog](https://blog.modelcontextprotocol.io/posts/exploring-file-uploads-and-downloads-in-mcp/) explains the motivation; the pinned draft, not examples or older SEP shapes, governs this comparison.
- Upload design: typed file argument and declared size, optional whole-file digest, inline or separate HTTP transfer, then a retry of the original logical tool call with opaque requestState. Download proposal uses result metadata, not resources/read streaming. The draft's unresolved areas include finalize, generic tool executors/gateways, resources, target authorization, cancellation/failure signaling and download representation. Both the host and intervening gateways must actually implement the flow; extension capability metadata alone is insufficient.
- Go SDK baseline v1.8.0 is the current go.mod dependency. v1.9.0-pre.1 (upstream commit a6e937f87440453759a4f21604ee9640372d350d) was examined in an independent Go module; neither exact module includes a Files-specific implementation in the inspected mcp package. [Official SDK releases](https://github.com/modelcontextprotocol/go-sdk/releases) also distinguish general transport/protocol support from individual extension support. The research did not change product dependency versions.
- Synthetic real SDK HTTP client/server loopback, original `aca036d1a465f9a9f0ff265ad3697845`, guest exit 0, Go 1.26.10, both SDK versions. Source: [SDK probe](native-filesystem-p5/sdk-probe.go.txt). Generic request capability false/true correctly distinguished, custom schema keyword survived tools/list, result metadata survived. Both versions' typed CallToolResult JSON roundtrip silently discarded the upload targets; NeedsInput was false for upload_required. This is a negative result for the ordinary typed tool-result path, not proof that no future official extension API can support it. A static schema was also visible to the client without Files; a capable future implementation needs deliberate per-request compatibility handling. Do not substitute core input_required or invent a successful upload result to hide the gap.
- No observed actual ChatGPT/Codex/Claude/other production host negotiation or transfer. [OpenAI plugin file handling](https://developers.openai.com/plugins/reference) describes separate vendor file input/UI conventions, not evidence of support for the pinned MCP Files draft. A synthetic SDK client and visible Tools-only MCP connector are not an end-to-end external client witness. No public exposure or OAuth changes were made.

| Capability | v1.8.0 | v1.9.0-pre.1 | Meaning |
| --- | --- | --- | --- |
| Generic per-request extension declaration | observed | observed | Building block only |
| Custom file schema keyword roundtrip | observed | observed | Does not make a client populate file objects |
| Result metadata roundtrip | observed | observed | Does not prove downloaded bytes |
| Draft upload_required targets preserved by ordinary typed result | no | no | Integration deferred |
| Real host/gateway Files upload and download | unverified | unverified | No product advertisement |

R0 research complete. Recommended R1 disposition: DEFERRED, with the current baseline unchanged. No need to upgrade the SDK for P5 merely because its prerelease is available.

## P5.2 — Reuse of P4 transfer core and P2 read core

Reviewed `internal/control/file_transfer_tools.go`, `file_workflow.go`, `server.go`, `file_resources.go`, `operation_tools.go`, and State/native transfer implementation at the exact reviewed commit. P4 already provides a durable begin/chunk/commit/abort lifecycle, same-layer independent Actor continuation, SHA256, bounded private stage, quota, claims, original replay and settlement, recovery and release; P2 provides authenticated exact-incarnation file reads. Existing read and mutation entry points must remain independent of this optional transport. There is no current general streaming download stage.

### Isolated reuse experiment

Box `994ff9bd-ba1e-45ca-b78c-404b2c51082f`, research checkout /root/p5-research at the reviewed head. Standalone temporary test file (no production code edits), `go test -race -count=1 -v ./internal/state -run '^TestP5Research'`. Original `a20997e20ebc28538ee46ce2c0082403`, guest exit 0; two tests passed. [State witness](native-filesystem-p5/state-probe.go.txt).

- 180000 synthetic bytes passed directly from io.Reader to existing State admissions/workers in three bounded ranges. Repeated input observed all original range receipt IDs, no duplicate range writes. The existing commit verified the full stage; test publish callback observed correct length/digest/bytes exactly once. This establishes local transport-neutral feasibility, not actual HTTP upload or native destination publication in this new probe. Prior P4 native witness remains separately valid.
- With one admitted pending range, progress correctly omits next_range and carries the original range ID. It lacks the bounded blocked reason that the approved P0 contract explicitly requires. Observed JSON state OPEN, prefix 0, pending offset 0 length 7, next_range absent. This is a concrete contract gap, not a failure of the existing durable stage.

### Recommended architecture, only if a future negotiated witness justifies it

```mermaid
flowchart LR
  A[Existing MCP Tools] --> B[Shared typed transfer admission]
  F[Future negotiated Files adapter] -.-> B
  B --> S[Existing private stage and operation ledger]
  S --> N[Existing verified exclusive native publication]
  R[Existing bounded reads and Resources] --> C[Shared native read core]
  F -.-> D[Future verified download preparation]
  D -.-> C
```

Reuse the existing authorization, exact identity, replay, quota, stage and Operation semantics. A future adapter translates wire representation to typed admission and observes original receipts, rather than reentering MCP recursively, performing native writes directly, or adding a parallel journal. P4's SHA256 is required at begin; a draft client may supply only size, so first compatible prototype should require a verified whole-file digest and pinned bounds. Do not silently allocate unbounded extra staging or weaken digest requirements. Input digest representation can be normalized at the wire boundary. A raw Reader can feed the existing sequential ranges, with bounded chunk memory and exact original key/offset/length/digest associations. HTTP success would mean the staging transfer is actually verified, not guest publication. Final logical call needs durable association with the original commit and safe replay semantics. Whole-body retries after partial/unknown writes, token rotation/revocation, expiry, requestState binding/consumption and lost final responses need explicit design and tests; this probe does not implement them.

If someday implemented, target handling must be limited to the approved application origin/path, authenticated principal, exact stage and expiry, with current authorization and retirement fences, bounded body/time/quota, no uncontrolled redirects/credential forwarding, no arbitrary URL/path fetch, and redacted logs. The present HTTP handler sends non-/mcp paths to its OAuth router; an actual adapter would require a deliberately reviewed route rather than a catch-all. Require no new host exposure for experiments. The draft also includes gateway and multipart requirements; a client or intermediary unable to implement the negotiated behavior is not a supported Files client.

Download is a separate research lane: a mutable guest-file URL cannot promise a fixed digest and length. Study a bounded, independently verified private immutable byte observation before advertising a download, including reserve/release, expiry, range integrity and current authorization; existing Resources remain bounded JSON and must not be reinterpreted as raw downloads. Do not implement a new download Tool or change read/mutation annotations without an approved contract. Keep read observation distinct from durable storage allocation.

## Next consolidated correction work (proposed, not automatic authorization)

| Priority | Finding / proposed change | Verification |
| --- | --- | --- |
| 1 | Confirmed P0 gap: add bounded reason to blocked transfer progress, distinguishing pending/unknown, stale identity, mismatch, expiry, released/terminal, attempts and complete-but-not-committed as applicable. Preserve original state and optional next_range; no secrets or invented next actions. | Table-driven State and existing operation_get contract tests, plus the pending-range witness. |
| 2 | Keep transport-independent typed admission focused. Extract shared application-level request preparation only when a second supported caller actually needs it; remove unnecessary dependency on raw MCP request objects from reusable internal paths where useful. No generic plugin framework, second journal, extra Tool, new schema or SDK fork. | Existing strict JSON modes, Actor/token/ownership tests, same original IDs and legacy behavior; repeat local Reader witness if affected. |
| 3 | Review fixed 64 KiB range policy versus client-negotiated smaller ranges under P0/D06. The current SQL stores chunk size/attempt budget but begin pins constants. Do not expose speculative wire options; first measure an actual client limit and prove total ranges fit the accepted budget. | Boundary/zero-size/remainder/range-budget tests if implemented. Existing clients retain defaults. |
| 4 | Review commit authorization timing: Claim checks the token before marking DISPATCHING; stage full-hash verification precedes native open. P0 calls for reauthentication before native dispatch. Determine the exact supported fence and demonstrate revoke/expiry before native effect vs already-dispatched effect; never retroactively cancel a native effect or loosen ownership checks. | Controlled deterministic boundary test and existing revoke tests; this is a source-derived review item, not a demonstrated exploit or failed native witness. |
| 5 | Review restart proof scope: existing recovery verifies inode, length, pending range digest and sync; previous verified prefix is ledger evidence, not a fresh full byte scan. Full commit independently hashes the entire stage. Consider targeted prefix corruption/storage error tests and improve evidence semantics only if material; do not add a whole-file scan to every normal chunk/status query. | Existing full/partial/no-effect tests; targeted isolated corruption/final hash test if needed. |
| 6 | Reconcile stale roadmap P3/P4 statuses against exact existing evidence and CI before P6; preserve actual scope (320 KiB stopped transfer, isolated ENOSPC, actual SIGKILL). Do not repeat accepted native tests because of unrelated BDH/docs changes. | Prior P4 product head f22b4b0 six CI workflows already passed; current docs/BDH head has separate applicable checks. |
| Deferred | Files-specific wire negotiation, upload and download routes, requestState/target lifecycle, actual host/gateway integration and real external bytes. | Revisit pinned upstream version and official SDK support, then one isolated end-to-end supported-client test with fallback/auth/bounds/failure evidence. |

No production implementation or speculative framework was added in this research task. P5.2 R0 complete, adapter implementation deferred. Next task can implement confirmed baseline fixes and choose only useful shared-core refactoring; preserve P5 as optional. Do not use this note as a new universal workflow gate. Historical lab residues and previously refused supplemental P4 actions were not touched.

## Reproducibility and limitations

Upstream/SDK inventory original `21da89e272aeb2f2550b83721fec6957` exit 0. First draft/SDK scan `a16ebcba5929a696cadf5c237241dd67` exited 2 because the SDK root had no extensions directory; corrected inspection `a92066ff89a54594756872ee6539f4ae` exited 0. Exact draft/route review `6e5db2a4fd7e4b361859b1df60f4fc90` exit 0. Go experiments and sources above are isolated evidence, not new installed-native acceptance or proof of model-token savings. No arbitrary host networking, real external connector configuration, database migration, or published extension. The next task must judge any proposed correction against its actual current code; research recommendations are not binding new product requirements.

## Consolidated correction and acceptance

All six owner-authorized follow-ups addressed together, without enabling Files or changing Schema 8, the 25-tool catalog, wire modes or SDK dependencies.

| Group | Disposition |
| --- | --- |
| Transfer contract and core | Optional bounded blocked_reason; typed submitFileTransfer uses verified principal and bounded decoded bytes, independent of MCP parameters. Preserve original replay, schema, digest and ownership fences. |
| Chunk plan | Validate total/chunk/attempt feasibility before reserve and on persisted plan read. Smaller pinned policy and exhaustion tested. Keep 64 KiB wire quantum pending actual external client evidence; 64 MiB requires 1024 ranges at 64 KiB or 4096 at 16 KiB. |
| Authorization | Original Actor/token and exact owned identity rechecked after stage verification and at native exclusive open. Refusal before open settles no effect; revocation after dispatch does not undo it. Not an atomic SQLite/Incus transaction. |
| Recovery | Startup interrupted pending-range recovery re-reads previous verified prefix against persisted hashes using one bounded buffer. Corruption retains UNKNOWN/reservation. No normal status/chunk disk scan; full commit still verifies digest. |
| Documentation | P3 be15a84 and P4 f22b4b0 six-workflow PASS reconciled. Preview and native scope caveats retained. |

Focused State 55dba62be5feb7ed91d6b4732f412d55 and 35d983ff8aee9b9975d106732993966b exit 0: bounds, blocked reason, stale identity, exhausted attempts, intact/corrupt/no-effect prefix, revoke/expiry before and after dispatch. SDK HTTP/SQLite original progress, replay and invalid bytes refusal 156c6a1d1302dffee44670b55a9c292c exit 0. Real SFTP protocol authorization refusal without target creation, exclusive publication and failure 832ce9769a40f2f218975750218f93b0 exit 0. Full Go race-short 11 packages, vet, build, tidy-diff, module verify, format/diff check 67daa693634d1ba2836d3eb8817b2ab3 exit 0 (State 174.366s, Control 41.582s, Native 1.570s). Timing and corruption cases are isolated fixture evidence, not an actual live revoke race.

### Actual restricted Incus candidate acceptance

Reused authorized lab 994ff9bd-ba1e-45ca-b78c-404b2c51082f, restricted user-1001 Project and exact stopped P4 fixtures. No new Box, public exposure or prior denied 8 MiB copy/cleanup retry. Source build tree 1bcbd0af90eddacff0ca103063c4239fff47741d, binary SHA256 092887f5fea9b2672e02d65f39b307c76448edc2562f12dcb1fd1731a2486a87; build original 4c2c30f9c259e7a900eeeefcbe82609e exit 0. Temporary runtime-only systemd override retained service confinement and ledger; original executable restored and temporary credential revoked. First attempt 3d5c3fd9f3f9998901c2d296dd1264d1 exit 1: local group name mismatch before token/service changes, corrected using service primary GID.

Official MCP client/native SDK witness 65be9220d2026c00d7cc1ed6908df9a0 exit 0, [source](native-filesystem-p5/correction-native-witness.go.txt). Exact candidate identity, Schema 8, 25 Tools; begin 89b7fa1143969ea8907b9cf282a0b18e, chunks 542f27fd2a8ace2c8a10230306d3084f and 5495a034d0cc5c914c587ea146ceec89 (65536+8 bytes, same-key replay), AWAITING_COMMIT, commit 16d147cf5d41b437d81c625e4bd3748c, cross-Box copy 4a775820caa80a4d24e8ae792d2bc3f0 all SUCCEEDED. Independent native readbacks both 65544 bytes, SHA256 bd5bf27ff7e3bb41fb953f72d8326dc60307fde2f15f32c6d3ab2897d6551c59. Original service restored; witness files retained. Changed-scope native PASS, not a new fresh install, physical disk test or live revocation race.

Disposition: six correction items source/functional acceptance PASS within scope. New exact publication-head CI remains separate. No actual external Files negotiation, adapter, merge or release. P6 remains user-directed.
