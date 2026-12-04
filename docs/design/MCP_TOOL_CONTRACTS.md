# MCP tool contracts

**Current integrated candidate including PR #213:** 37 registered Tools, current Scoped v2, SQLite schema 8; fresh installation and compatible reviewed forward upgrades. Historical schema 6/7 and Legacy runtime are not supported by this candidate; no in-place migration or adoption. Dated S4/S5 records are historical requirements and evidence, not current installed signoff. The installed build identity and tools/list remain authoritative; see [current status](../INDEX.md) and [Doctor/Recover](../process/DOCTOR_RECOVER.md).

Current contracts: live tools/list is authoritative for the installed build. Each logical mutation requires a caller-generated reusable idempotency key of 16..128 UTF-8 bytes. Recovery inspect does not require a key; reconciliation does. Activity and recovery are bounded original-operation interfaces, not a task engine or remote Host repair. See [catalog](MCP_TOOLS.md), [operations](OPERATIONS.md) and [Doctor/Recover](../process/DOCTOR_RECOVER.md).

## H4A typed refusals and recovery navigation (candidate)

The 37-tool catalog adds P1 log reads, four P2 environment Tools, two P3 volume Tools and five P4 archive Tools to the prior 25-tool catalog; legacy successful structured responses are preserved. An MCP tool error has `isError: true`, one redacted JSON text content item, and the same object in `_meta["io.boxweave.error"]`. Fields: `code`, `category`, `admission`, `message`, optional `original_state` and safe `field` for field-specific input errors, and `next_action`. Do not interpret an error as a successful mutation receipt. SDK schema failures are redacted.

- `INVALID_IDEMPOTENCY_KEY` / `INVALID_INPUT`: correct the request.
- `RESOURCE_BUSY` / `NORMAL_WAIT`: poll the authorized exact original; the refused request was not admitted. A missing response never permits a new key.
- `UNKNOWN_BLOCKER`: inspect the exact original through `operation_recover` before considering reconciliation. No implicit replay or release.
- Capacity, name conflicts, dependency review and native preconditions have distinct or conservatively bounded codes. Missing or foreign identities remain non-enumerating.
- `host_status.peer_mode` reports the installed architecture; the current candidate supports only Scoped v2. Readiness and attention are bounded observations; historical modes require their matching installed contract, not a current fallback. `operation_get.diagnostic` and `recovery_navigation` preserve original IDs. SAFE_RECOVER can point to evidence-bound reconciliation; local approval and unsupported paths do not become remote effects.

The handler checks UTF-8 byte length before admission, in addition to advertised schema character bounds. See [H4A acceptance](../development/PR188_H4A_BOX_ACCEPTANCE.md).

## `operation_recover` — reviewed recovery (PR #211 and #213)

Exec GC: `gc_release_plan` accepts the original successful Exec `operation_id` and exact `stream` (stdout or stderr). It is read-only, re-observes the native instance/stream and returns `gc_release.review_sha256` bound to the authenticated Actor and the exact original GC claim. Explicitly approve `gc_release_apply` with those same original fields, the exact `review_sha256`, and a new `idempotency_key`. A successful response is a separate durable terminal recovery receipt (`GC_RELEASED`), not a successful native DELETE or verified expiry. Repeating the identical approved request returns that receipt; a changed observation, foreign Actor/Project, stale review or different use of the same key is refused. No automatic approval or retry of the original effect. The claim transition and audit commit atomically with the recovery receipt; the local CLI's challenge-based release uses the same final transaction. The sibling stream and original Exec receipt are untouched.


All modes use the existing authenticated management Actor and its owned Project.
The Tool count stays at 37; an accepted request is not a native completion.

| Mode | operation_id | Additional input | Result |
| --- | --- | --- | --- |
| `inspect` | Exact original | Optional Exec stream | Read-only evidence |
| `reconcile` | Exact original | Separate idempotency_key; optional stream | Durable reconciliation result |
| `project_repair_plan` | Empty string | No key, stream or review digest | project_policy |
| `project_repair_apply` | Empty string | Exact review_sha256 and separate idempotency_key | reviewed_attempt |
| `discard_create_plan` | Exact UNKNOWN Create | No key, stream or review digest | discard_create |
| `discard_create_apply` | Same original Create | Exact review_sha256 and separate idempotency_key | reviewed_attempt |
| `gc_release_plan` | Exact successful Exec | Exact stdout or stderr stream; no key or review digest | gc_release review |
| `gc_release_apply` | Same original Exec | Same stream, exact review_sha256 and separate idempotency_key | Separate durable GC recovery receipt |

Plan modes reject work_ref and agent_ref. Apply modes accept those optional
correlation labels, not arbitrary native settings or paths. Check the
Project repair plan's repairable flag or discard plan's REVIEW_READY state and exact native presence before approving. Abandonment
may delete an exact verified stopped, never-started quarantine instance; it
is not reconciliation and is never automatic. A proved absent instance needs
no native delete. Poll the returned reviewed_attempt ID with operation_get;
keep it distinct from the original Create. On lost response or UNKNOWN,
reuse the identical approved request and key, not a new original effect.
A pending reviewed attempt may require a stopped-controller local resolution
if its Actor has been revoked. See [operator guide](../process/DOCTOR_RECOVER.md#mcp-reviewed-recovery).

UNKNOWN records outcome uncertainty, not a resource state. Conflict protection
comes from the actual claims and supported independence proofs. Read-only
readiness need not dispatch native work, while Exec readiness retains its
native receipt and point-of-use checks. Bounded controller reconciliation
may settle eligible proved outcomes, but never replays an original or
automatically repairs policy, abandons a Create or releases unproved claims.

## H4B capacity budgets (candidate)

`host_status` and Doctor show live Box slots, IPv4 union upper bound (durable held plus native-only blocked), scoped identity retirement reserve, retained/active/revoked Peer directions, and grant-history upper bound after reserving future revokes. Low means at most 20% remaining; advisory, not a controller fault or allocation proof. Existing fields remain. No new MCP tool or automatic Scoped release. See [capacity and reclamation proposal](../development/PR188_H4B_RECLAMATION_DESIGN.md).

## `box_file_apply`

Input: exact owned `box_id`, safe guest path, `mode=create|replace|delete`. **No patch mode**.

PR #202 P1 candidate: `box_file_list`, `box_file_read` and exclusive `box_file_apply` create support stable never-started and stopped-again rootfs access for an exact owned ordinary restricted container on Incus 7.7 with a ready dir pool, one root disk and no saved state, ephemeral/privileged/custom raw.lxc or extra devices except NICs. Running/Ready support is unchanged. Unsupported stopped configurations and incompatible lifecycle observations fail closed; no implicit boot, native snapshot, mount or external-concurrent-writer guarantee. Existing response shapes, max list limit 50 (default 20), max read/create payload 64 KiB and original durable create rules remain. The installed nested witness and evidence limits are in [P1](../development/NATIVE_FILESYSTEM_P1.md). This is candidate behavior, not a release announcement.

**Actual official Incus v7.6.0 SDK test:** [final P0 contract evidence](../history/verification/P0_SDK_LAST_GATE_RESULTS_2026-11-08.md) proved SFTP `O_CREATE|O_EXCL` rejects existing files, and directly demonstrated the dangerous `read ALPHA → other writer BETA → ordinary overwrite GAMMA` and `read GAMMA → other writer DELTA → ordinary delete` sequences. Neither `CreateInstanceFile` nor `DeleteInstanceFile` accepts a conditional revision/ETag. **Retain the wire modes**, but `replace/delete` must fail `UNSUPPORTED` when native atomic same-file condition cannot be enforced; the current tested Incus API has no such guarantee. Never fake CAS by pre-reading a hash. Concurrent exclusive-create/symlink/hardlink/race tests are still required at implementation. Do not add a guest patch daemon or custom Incus REST wrapper.

- `create`: fail if path already exists; create only a verified regular file within size limit. Official SDK SFTP `GetInstanceFileSFTP` + `O_CREATE|O_EXCL` **passed one real existing-file refusal**, preserving original bytes. Plain `CreateInstanceFile` overwrite mode uses `O_CREATE|O_TRUNC` and is **forbidden** for exclusive create. Guest path, inode type, symlink/hardlink and simultaneous-create isolation must still pass negative tests before v1 feature acceptance.
- `replace`: accept complete new content with required observed original hash/revision. Check the exact native target and compare immediately before the write; never claim atomic compare-and-swap if guest concurrent writers can defeat it. Fail UNSUPPORTED when safe point-of-use guarantees are unavailable.
- `delete`: delete exactly one verified regular guest file only with required original revision/hash. No recursive delete, special files, symlink/hardlink/host-path access, or uncontrolled race.

Report native post-state, observed SHA/hash coverage and errors; do not invent success for a partial write. File list/read are bounded/paginated and must not claim a verified full-file SHA from an inconsistent partial read. Complex code patching is done via an authorized guest Git or shell invocation under `box_exec`, **not** an independent in-controller patch engine.

A staging-file rename by itself only guarantees whole-file visibility, **not** compare-and-swap against a concurrent guest writer. Do not weaken the existing conditional `replace/delete` contract based on an upstream example; return `UNSUPPORTED` when native point-of-use safety cannot be proven. An Incus file response identifying a symlink or directory is not ordinary regular-file bytes.

## `box_file_transfer` (P4 candidate)

Each call is a separate durable Operation with its own idempotency key. Copy takes source and destination objects (box_id, path), exclusive new regular file. Begin takes destination, size and lowercase full sha256; its operation ID is transfer_id. Chunk takes transfer_id, offset, content_base64 and chunk sha256. Commit/abort take transfer_id. Poll the original begin through operation_get.transfer_progress. Limits: 128 MiB/file, up to 1 MiB/chunk except final remainder, 256 MiB reserved, 16 unreleased stages, 4096 range attempts, one-hour expiry. Only contiguous verified prefix accepted. Exact same Layer/Box incarnation; another authorized Actor can continue with its own keys. Commit verifies whole digest. No overwrite, guest deletion, atomic visibility or native fsync guarantee. Ambiguous native result remains UNKNOWN; no silent replay. Startup reconciles interrupted ranges only after re-observing the verified prefix and exact pending bytes in the private stage. Copy and commit recheck the original Actor credential immediately before native exclusive open; revocation after dispatch cannot undo an effect. Progress reports optional bounded blocked_reason when no next range is available (including pending, unknown, expired, stale identity, exhausted attempts and awaiting commit). The verified prefix is durable ledger evidence, not a live file snapshot. The default wire chunk quantum remains 64 KiB; C4/C9 begin may negotiate a quantum of 1..1048576 bytes and attempt budget. The 64 KiB default is retained for historical plans and omitted inputs. Bulk guest-file sessions are bounded at two minutes; other file sessions keep the 30-second limit. Persisted plans must fit the attempt budget. Downloads use box_file_read. Fresh Schema 8 only.

## `box_activity_get`

Activity is one of the current 37 public Tools; the historical S4 count is superseded.

Typed input: `box_activity_get(view?: "overview"|"issues"|"evidence", box_id?, operation_id?, work_ref?, agent_ref?, limit?:1..50, cursor?)`. Omitted `view` defaults to `overview`; `operation_id` is mandatory for `evidence` and forbidden on other views. `box_id` filters an exact UUID, including a historical/deleted UUID, without granting access to any foreign Project. Optional correlation labels only narrow the authenticated Layer. `cursor` paginates `overview` and `issues`, and is HMAC-bound to token, Layer, view and filters. A changed filter or forged cursor fails closed; no arbitrary SQL or caller-provided Project.

Public result is `{tracking_id, activity:{source,scope,as_of_ns,coverage,truncated,attention_complete,next_cursor?,operations?,issues?,evidence?}}`. `overview` lists newest authorized originals. `issues` unifies effective unresolved Operations, Project-wide Peer barrier, Exec-output-GC blockers, active and unresolved Peer grants, address fences and forward claims. `evidence` includes the exact authorized original, ordered events, reviewer **decisions only**, resource claims, bounded Exec/GC metadata and current verified Peer backlink; raw review proofs, guest command/streams, host-root journal, native effect and external Git/task state are not exposed. Inspect `operation_get`, `operation_output_get` and, where appropriate, `box_get` for independent follow-up.

**The result is a bounded read-only SQLite snapshot per invocation, never proof of current kernel/network or guest completion.** `attention_complete=false` is intentional; even an empty page cannot certify no unseen native/Host/unknown work. `truncated` with `next_cursor` enables another bounded page; mutable network rows can change between pages, so this cursor is not a long-lived whole-database snapshot. A Token revoked while the query is running must not receive a result; OAuth grant/Actor labels are never substitute credentials. An original UNKNOWN or uncertain native reply must never trigger a new idempotency key or replay.

[Source implementation, official SDK and SQLite acceptance](../history/development/V1_ACTIVITY_PUBLIC_MCP_P0_IMPLEMENTATION_2026-11-19.md) · [Schema v5 adoption/rebuild warning](../history/development/V1_ACTIVITY_LINEAGE_IMPLEMENTATION_AND_REBUILD_NOTICE_2026-11-19.md).

## Correlation and recovery results

[Agent Operation Continuity](AGENT_OPERATION_CONTINUITY.md) adds optional bounded `work_ref`/`agent_ref` from SDK-native `_meta` or supported existing Tool arguments, never a new Agent API. Authenticated actor remains independent. Original labels are immutable on same idempotency key, and the same work label doesn't grant permissions. Existing `operation_list` gains authorization-first indexed actor/work/agent/state/time filters; `operation_get` and output retain original permissions/IDs. Typed `next_action` hints contain only safe reads/host-local review, never speculative mutations. [TC-001–TC-010](../verification/CONTINUITY_ACCEPTANCE.md) are additive to original S2 tests.

## `box_exec` and operation tools

`box_exec(box_id,argv,cwd?,guest_uid?,guest_gid?,env?,timeout_ms?,output_limit?,idempotency_key)` uses nonempty typed argv, guest-root UID 0 by default, bounded guest cwd/environment/time/output and no implicit host shell. A caller may explicitly invoke a shell **inside the owned Box**. It is a durable async mutation, with original exit/status/output obtained via `operation_get` and paginated `operation_output_get`. Nonzero observed exit is a completed failed command, not native UNKNOWN.

`operation_get(operation_id,wait_ms=0)` supports a capped 20000-ms read-only long poll; cancellation or timeout of the wait does not cancel the operation. Include a **small redacted diagnostic summary** (phase, failure classification, coverage/post-state evidence, original Tracking ID) in this result; no `diagnostic_get` tool or general host-log reader.

`operation_cancel` is a separately journaled and authorized cancellation request. Prove queued/undispatched cancellation transactionally; for active Exec attempt native stop only when supported and confirmed. Do not treat attempted cancellation as rollback or resolve UNKNOWN without evidence.

For `box_exec`, report separately: observed zero exit, observed nonzero exit, and unproven/missing exit metadata. Never default absent exit data to 0, retry arbitrary commands from PID-error text, or mask a native/transport failure behind an output-cap warning. Continued native execution/output/exit observation must survive an MCP caller disconnect; `operation_get` is a read of the durable original, not a new execution.

**Native Exec cancellation/output findings:** With `RecordOutput:true` and **no** stdout/stderr writers, the official SDK returned an Operation ID before a delayed command finished, recorded native stdout/stderr paths and preserved nonzero exit metadata. A **new SDK client connection** obtained original output via native `/logs/exec-output` using SDK `DoHTTP` (**HTTP 200**). For a detached Exec, `op.Cancel()` returned **not cancellable** and the command still ran; when a live SDK `Control` WebSocket was retained, `InstanceExecControl{Command:"signal",Signal:15}` terminated the guest command with exit **143**. Thus active Exec cancel is supported **only when the owned control connection exists and termination is independently observed**; otherwise report unsupported/not confirmed, not cancellation success. The caller's HTTP disconnect and process restart are separate from native command lifecycle. See [real probe](../history/verification/P0_SDK_LAST_GATE_RESULTS_2026-11-08.md).

## Delete lifecycle and remote failure visibility

`box_delete` confirms deletion of the **exact owned Box UUID** and all its **owned** dependent native TCP/UDP forwards and private peer grants. The backend must lock these claims against concurrent edits, journal each native cleanup phase, verify owned dependent removal and native Box absence before committing a terminal tombstone. It must never silently delete foreign network state, free uncertain UNKNOWN locks, or claim all-or-nothing atomicity across SQLite and Incus. On partial failure, keep the original operation record and expose verified remaining Box/forward state through existing read tools. Known incomplete operations finish as `FAILED` with `partial_effects=true`; ambiguous native completion remains `UNKNOWN`. For P0 the forward is an **instance-owned `proxy` device** and cannot survive as a separate native network-forward object after instance deletion; retire only verified stale local ownership claims. An orphan *network-forward object* deletion capability is conditional on a separately approved future backend; do not require it for P0.

`operation_get` returns a small, structured and redacted causal summary: current/failed step, safe native error category, observed Box/owned forward status, missing evidence and safe recovery hint, alongside version/build and original IDs. It is not arbitrary host diagnostics. Local operator doctor/journal remains an out-of-band escalation if the error cannot be safely localized from MCP. A duplicate `box_delete` with the same idempotency key **only queries the original receipt**, never re-dispatches another destructive call.

`host_status` identifies installed controller VERSION/build SHA and observed Incus version/API features. `box_get` and `port_forward_list` reflect observed native state and known stale/partial records honestly; a mere HTTP or SQLite success is not a verified live-service state.

## `box_peer_set` and native forwards

- `box_peer_set(source_box_id,target_box_id,allow,idempotency_key)` changes **only** the directional private access state of two verified owned Box UUID/incarnations. On Bridge, native ACL group selectors are unsupported, so test NIC-attached rules against **current IP bindings plus anti-spoof**; address change, reuse, absent IPv6 proof or partial rule change must fail closed. It has no CIDR/IP/port/protocol expression parameters. Native bridge/OVN/NIC safety must be proven; current effective grants are read in `box_get`. Deny foreign identities, address reuse, unsupported network enforcement and host-global ACL manipulation.
- `port_forward_create(box_id,guest_port,protocol,host_port,host_bind?,idempotency_key)` selects only TCP/UDP and verified Box targets. **LAN reachability requires explicit host LAN-IP binding and a probe from another LAN machine; host loopback defaults cannot provide it.** Host listener default is loopback when suitable; explicit public/wildcard bind requires administrator action and collision check. Use an **instance-owned Incus proxy device** as the P0 host-port backend. Network-forward objects are separate network-scoped resources, not a silent fallback; adding them requires a new, explicit topology and orphan-cleanup decision. `port_forward_list/delete` show/remove owned native claims only; never provide custom reverse proxy/URL forwarding or arbitrary target IP.
- Native private Box isolation remains default fail-closed. Native port forwarding creates an **explicitly exposed** service and must not silently broaden rights to other Boxes.

## Auth and source visibility

One approved full-management capability per independently revocable Actor credential (manual Bearer or OAuth Grant); **no** admin/viewer roles and **no** application OAuth permission Scope. All reads, mutations and guest-root Exec require live authentication and exact Layer/owned-UUID protection. Same-Layer original Operation evidence is visible to another approved Actor for recovery, but original Actor idempotency and credential liveness cannot be borrowed.

Pre-dispatch Token revocation blocks new/queued-undispatched mutations, not proved-dispatched work. On unsafe/incapable native operation, fail closed with Tracking ID and classified error; logs remain local. No Caddy, HTTP-route, generic ACL or dedicated diagnostic API.

## Tagged-SDK execution nuances

- An authenticated typed MCP handler receives the actor in **`req.Extra.TokenInfo`**, while `auth.TokenInfoFromContext` is for HTTP handlers; authorize each invocation and reject missing/revoked metadata.
- For an immediate async `box_exec` receipt, avoid `RecordOutput=true` combined with non-nil output writers until proved safe: Incus's official SDK can synchronously wait and delete native recorded logs in that path. Prefer SDK stream + bounded worker retention.
- Default read-only `operation_get(wait_ms)` to bounded native `GetOperation` polling until `GetOperationWait`'s shared HTTP transport timeout side effect is tested.
- These choices follow [source-level second-pass review](../history/research/SDK_GAP_CLOSURE_2026-11-07.md), not a private Incus REST implementation.

## Required native black-box checks

Verify the whole Agent create/read/file/async recovery/fix/retest cycle, file race/symlink/hardlink refusals, anonymous/expired/revoked or forged Token denial, authenticated peer-Actor positive takeover plus distinct idempotency, A-to-B directional peer grant/revoke, TCP/UDP port behavior, foreign Project/Box refusal, UNKNOWN no-replay, nested L1/L2 boundaries and exact native proof.


### Readiness source contract (2026-11-20)

`box_wait_ready(box_id,idempotency_key,checks?,timeout_seconds?,work_ref?,agent_ref?)` admits a bounded OBSERVING original without holding the ordinary Box lock; checks running/exec/ipv4/ipv6, default running+exec, 1..600 seconds (default 300). Poll `operation_get.readiness`. Per-check status, deadline, observed guest exit and explicit ready only after proof. Fixed native timeout-bounded Exec, no recorded streams/user argv. UNKNOWN if probe receipt uncertain, TIMED_OUT on elapsed deadline without uncertain effect. No automatic replay. See current S4-C checkpoint.

## MCP-native file Resources (P2)

The static template `boxweave://boxes/{box_id}/{incarnation}/fs/{+path}` exposes bounded regular-file reads, not a private inventory. All box_file_list, box_file_search and box_file_read modes return inline JSON text and structured content by default. Set `include_resource_links=true` to additionally advertise eligible typed ResourceLinks on negotiated protocols 2025-06-18 or newer. Omitted or false emits no typed links; the preference is a top-level boolean (including batch calls). Canonical URI strings, metadata, row selection and coverage remain independent of link emission. Links advertise a separate whole-file retrieval, not the requested page or digest. Client authorization/approval for separately retrieving or materializing a Resource is unchanged. Follow canonical percent-encoded links; exact owned UUID, incarnation, active credential, and lifecycle/native state are revalidated for each read. A link is not authority or a snapshot. Whole-file reads are limited to 64 KiB raw / 512 KiB encoded result; text or base64 blob, no partial success. For larger files or Tools-only clients use existing `box_file_read` pages. Responses are private, no-store, zero TTL; no streaming, subscriptions, extra Tools or existing-file editing is introduced. See [P2 scope and evidence](../development/NATIVE_FILESYSTEM_P2.md).

## P3 browse/search and new targets

Strict list/stat/tree/batch_stat and filename/literal text/RE2 search report bounded coverage; incomplete scans are not proof of absence. Legacy list and read remain compatible. New directory and ordered batch creates are exclusive; one original records attempts and outcomes, with a verified prefix on collision and UNKNOWN for ambiguous effects. Batch limit 16 items / 64 KiB aggregate, existing 4096-byte safe-intent cap; credential revalidation before subsequent items. No snapshot, atomic batch, overwrite or rollback guarantee. Read modes bytes/text, lines (first_line; start_line alias), head/tail and digest accept exactly one canonical URI or box_id/path reference. Batch items support ordered mixed modes and exact owned Box references under one 64 KiB return / 32 MiB scan budget; same-Box paths and batch_read aliases remain. Partial scans and prefix digests are explicitly labelled; line coverage excludes native buffer read-ahead, which is separately charged to the scan budget. Read-only literal preview returns base/proposed digests and applied:false, not an editing receipt. No actual existing-file mutation or CAS enabled; preview retention remains separately reviewable. See [P3 evidence and open gates](../development/NATIVE_FILESYSTEM_P3.md).

## P1 observability

`box_get` accepts optional `view=metrics`, mutually exclusive with `detail=true`; omitted view preserves the basic and detail contracts. The result contains `metrics` and `observed_at` from exact InstanceFull, without native configuration. CPU usage is nanoseconds (cumulative), allocated time is nanoseconds per second, memory and disk sizes are bytes, and network fields are native cumulative counters. No instantaneous rates, host PID, addresses or history. Stopped runtime counters are omitted, while observed disk usage can remain. Unavailable state is explicit. At most 64 disks and network interfaces each; truncation is reported.

`box_log_read` takes `box_id`, `mode` (`list`, `instance`, `console`), optional `offset`, `limit`, and `log_name` only for instance. `list` defaults to 64 names, max 128; data defaults to 32 KiB, max 64 KiB; offsets are entry indices or raw byte positions, max 8 MiB. Data is base64. `log` includes next_offset, eof, coverage and observed_at; independently observed pages may rotate or change; `OFFSET_LIMIT_REACHED` is not EOF. Empty successful console output is not an invented log. Native unsupported/error is reported through standard tool errors. No host paths, log removal, or Exec output passthrough. Exact ledger and native identity checks before/after the read and final token recheck apply.

### Environment source contract (P2/P4)

- image_list(mode=catalog/owned/detail, cursor/limit or image_id) separates operator local aliases from private publication records. Image ID is the publication original ID. image_apply(action=publish, source_box_id, idempotency_key) publishes stopped root data; delete takes image_id. Active/unresolved consumer claims block deletion. Image ownership survives source deletion.
- box_create(image_id=...) is mutually exclusive with image. box_clone(source_box_id, name, resource overrides, start, internet, idempotency_key) copies root data, not source native config or grants. Internet defaults false. The clone's original action is box_create; its operation ID also identifies its retained private intermediate image. Guest identity and nested credentials are copied as data, not rewritten. No attached volumes or snapshots are duplicated.
- box_rebuild(box_id, image=local:alias or image_id, idempotency_key) replaces root data of a stopped exact Box without changing UUID, pins or current policy. No automatic snapshot deletion, start or product rollback. Old readiness and execution evidence is historical. Preserve UNKNOWN if the exact effect cannot be proved.

Owned aliases are controller-local metadata: image_apply(action=alias, image_id, alias, idempotency_key) atomically sets a unique alias (empty clears); image_list(mode=detail, alias=...) resolves it. Native effects select immutable image_id. Alias mutations have no native receipt. P4 adds artifact import and snapshot-source selection (see below). Ordinary catalog selection for Box creation is supported; C5 also supports explicit pinned catalog promotion into an independent private image (not adoption of the original). Installed P2 acceptance passed on product source 31c6760cd31fa803dad36e7b9778e8905c4f314f (N2 job 142041924110). See the development plan for exact scope and remaining P4 variants.

### Independent filesystem volumes (P3)

volume_list(mode=list/detail/attachments/usage, volume_id or cursor/limit) projects independently owned resources from durable originals and verifies exact native volume identity and attachment. volume_apply(action=create/copy/resize/attach/detach/delete) uses the canonical original ID as new volume ID, a unique label name, native selected pool, and controller-derived device/name. Create defaults to 1 GiB; resize grows only. Copy preserves detached filesystem contents and configured size with a fresh identity, excludes snapshots. Attach uses a guest mount path, no host source; one attachment at a time, native supported hotplug or stopped attach. Optional `readonly=true` is verified against the native disk device and recorded in the original and attachment view; omitted or false keeps the writable default. Detach preserves data. Copy/resize/delete require detached; deletion refuses snapshots. Box deletion retains independently attached volume. Sync create/resize/delete acknowledge the native synchronous response and verify poststate, without inventing native IDs. Async copy and attachment retain actual native IDs. Report native usage availability separately from configured size; configured quota is not proof of enforcement. UNKNOWN retains the original claim. Installed native lifecycle acceptance passed at product source 1231bf6d6ec8ff3e1800f99e131980f007571772 (N2 job 142071020743); source-level original recovery tests passed, dedicated installed fault injection remains unproven.

### Explicit lifecycle and Volume composition (C6)

Use the existing create, clone or import entry point with `start=false` and
`boot.autostart=false`, then wait for its original to succeed before attaching
owned volumes. Poll each original via `operation_get`, start the Box only
after its required attachments settle, and use `box_wait_ready` for fresh
readiness. If needed, set the final autostart choice separately with
`box_update` after attachments. Each effect has an independent idempotency
key and receipt; a later failure leaves the earlier successful resource
available. There is no implicit rollback or single-request initialization.

`box_start(mode=restart)` is a separate durable `box_restart` action for an
already running owned Box. Success requires the exact successful native
restart task as well as the verified Running state and lifecycle pins.
Original recovery does not reissue the restart. Readiness does not carry
over from the previous boot.

`volume_apply` supports `snapshot_create` (exact detached `volume_id`),
`snapshot_restore` and `snapshot_delete` (exact detached `volume_id` and
managed `snapshot_id`). Restore replaces detached volume data. It refuses a
non-latest or same-time ambiguous target or a configuration that could prune siblings. Effective Volume-over-pool zfs.remove_snapshots, linstor.remove_snapshots and truenas.remove_snapshots must be false or empty; qcow2 restore is refused. These checks do not alter native configuration. Incus
returns a synchronous restore acknowledgement and no async operation ID.
Create and delete keep native async receipts and verify detached parent and
snapshot poststate. `volume_list(mode=snapshots, volume_id=..., cursor=..., limit=...)`
lists managed snapshots only. Use `operation_list(resource_type=volume_snapshot,
resource_id=...)` to navigate related originals. Volume copy still excludes
snapshot history. Missing or replaced native snapshot identity is not
adopted. There is no implicit snapshot deletion on volume delete.

### Root snapshots, backups, import and independent artifacts (P4)

- `box_snapshot_apply(action=create/delete/restore, box_id, snapshot_id, name, expires_at)`: create uses a stopped, stateless detached-root source; name and RFC3339 expiry are optional create-only inputs. Successful create original is snapshot_id. Delete/restore identify the exact owned child; disk-only restore retains current Box UUID and policy. No attached independent volumes or stateful restore. `box_get(view=snapshots, box_id, cursor, limit)` lists managed children, observed availability and root-only coverage; detail=true is not combined with this view.
- `box_backup_apply(action=create/export/delete, box_id, backup_id, name, expires_at)`: create a portable gzip root-only instance backup; successful create original is backup_id. Export produces an independent sealed artifact whose ID is the export original; it survives backup and source deletion. No source snapshots or independent volume data. `box_get(view=backups)` lists managed children as above. Native snapshot/backup mutations retain native receipts; export is a verified synchronous stream, not a fabricated native operation ID.
- `artifact_apply(action=begin/chunk/commit/abort/delete)`: begin declares kind (instance_backup or image), size in bytes and full lowercase SHA-256; the original ID is artifact_id. Chunk takes artifact_id, exact next offset, size, SHA-256 and canonical content_base64. Commit verifies complete digest; abort removes open staging; delete removes sealed bytes. Every mutation requires an idempotency key. Seal is not native archive-format validation. Limits: 2 GiB per artifact, 8 GiB reserved per layer, 16 objects, 8192 ranges, 1 MiB per upload chunk. Controller accounting is not physical quota enforcement.
- `artifact_read(mode=list/detail/read, artifact_id, cursor, limit, offset, length)`: list is paginated; detail reports size, verified prefix, digest, state and available export lineage. Only sealed artifacts expose bytes. Read pages default to and are capped at 128 KiB raw; range includes offset, next_offset, eof, SHA-256 and inline content_base64. No MCP file attachment or guest-file path. Limits are returned explicitly.
- `box_import(artifact_id, ...box_create settings)` accepts a sealed portable gzip instance_backup or an eligible image artifact as described in C5, projects only validated root data to a private image, then uses scoped create. It does not replay source native configuration, devices, permissions, snapshots or independent volumes. New UUID/network identity, Internet false by default; intermediate owned image remains under the original operation_id. Shifted native backup header owners are normalized only with validated consistent maps and complete owner coverage; no source idmap is applied to target.
- `image_apply(action=import, artifact_id)` accepts sealed portable instance_backup, unified gzip image (metadata.yaml/rootfs, safe ordinary templates checked and ignored), or verified controller-produced split image as described in C5; owned image survives artifact deletion. `image_apply(action=publish, source_box_id, snapshot_id)` and `box_clone(source_box_id, snapshot_id, ...)` optionally select an exact owned snapshot. No adoption of the original catalog image, arbitrary host path or inherited peer grants. Preserve UNKNOWN originals; no blind replay.

Exact P4 product source ebc9cad16462bc22d01ab49314d13885cabcd78a passed N2 installed native and independent nested authenticated MCP import witnesses, including root and non-root file ownership. See [integrated development evidence](../development/V1_ENVIRONMENT_VOLUME_OBSERVABILITY_PLAN.md). Installed discovery has 37 Tools; Schema 8 remains unchanged.
\n
## MCP usability refinements (PR #204)

Exec accepts 1..64 nonempty arguments, at most 64 KiB UTF-8 bytes per argument and 256 KiB total argv bytes; existing environment limits remain (32 entries, 64-byte keys, 4096-byte values). Timeout is 0 or 1000..900000 ms. The advertised schema includes expressible bounds, while the shared admission/native validator enforces actual byte limits and supplies safe field-specific input errors. Larger programs use existing exclusive guest upload tools.

operation_output_get and box_log_read accept optional format=text or base64. Omission preserves the original base64 wire contract. Text is emitted only for an exact valid UTF-8 byte page (including empty text); invalid or split UTF-8 returns base64 with format_fallback=PAGE_NOT_VALID_UTF8. Offsets, EOF/ended, availability and retention remain byte-based. Format does not apply to log-name listing.

Successful original creation receipts expose explicit box_id, image_id, volume_id, snapshot_id, backup_id or artifact_id as applicable. They identify the historical created resource, not proof of current existence or readiness. Non-successful originals and non-creation actions do not synthesize IDs. The durable operation_id, action, existing box_uuid, ledger and authorization are unchanged. For clone/import, the new Box ID is explicit and the documented intermediate image retains the original Operation ID. No extra Tool or SQLite schema change.

### SDK metadata and resource controls (C1)

- `box_create`, `box_clone`, `box_import`, and `box_update` accept optional `description` (at most 512 UTF-8 bytes; empty clears on update). Shared resource settings: `limits.cpu.allowance_percent` (1–100), `limits.cpu.priority` (0–10), `limits.processes` (positive), `limits.memory.enforce` (`hard` or `soft`), `limits.memory.swap` (boolean), `boot.autostart.delay` and `boot.autostart.priority` (nonnegative). Omission preserves the existing behavior; explicit zero/false where valid is not omission. Observed native settings are configuration, not proof of enforced performance.
- `box_stop` accepts optional `timeout_seconds` (1–600, default 30), recorded in the original intent. This is a graceful shutdown timeout, not the overall Operation deadline. No new force mode.
- `image_apply` publish accepts `description`, `expires_at` (RFC3339 whole seconds), and `compression_algorithm` (`gzip` or omitted native default). Compression requires the native extension. Metadata is verified against the owned image; compression selection is a request, not a returned proof of archive encoding. Import/upload format changes are outside C1.
- `volume_apply` create/copy accepts `description` (at most 512 UTF-8 bytes); omission preserves previous native defaults. Explicit empty is valid. Readback must match before ownership is recorded.
- Box reads expose observed description, architecture, native status code and known timestamps. Image and volume reads expose verified native metadata; snapshot/backup children expose observed expiry and available native flags, and snapshot size only when supported. Unavailable native values are omitted, not invented. Host status reports selected optional extensions without treating them as readiness gates. Metrics include selected OS information when native state provides it.
- The existing 37 MCP tools and ledger schema are unchanged. Box create/update use the existing 65536-byte durable encoded-intent limit; unrelated action limits remain unchanged. Existing omitted fields retain their historical canonical JSON.

C1 native permission detail: explicit memory swap (including false) requires the existing restricted Project low-level permission on Incus 7.5+. Autostart delay requires that permission on Incus 7.7+; 7.5/7.6 allow it under the ordinary restricted policy. The controller checks before native create/update and before clone/import image publication. A denied option is a typed pre-dispatch PROJECT_LOWLEVEL_DENIED; no Project permission is changed.

### Operation navigation and output (C2)

- Historical operation reads expose typed `resources` with source, target, affected or created roles when supported by the recorded action and intent. Created IDs require a successful original. References are historical, not current availability or authorization. Exact file references include the Box incarnation and path; canonical resource URIs do not grant access.
- `operation_list` accepts optional `box_id` and the pair `resource_type` / `resource_id`; these narrow the authorized historical query and compose with existing filters and opaque cursors. Resource types: box, image, snapshot, backup, volume, volume_snapshot, artifact, transfer, forward. Decimal-string `created_at_ns` and `updated_at_ns` preserve nanosecond precision on historical reads.
- `operation_get` accepts one `operation_id` or up to 16 distinct `operation_ids`. Optional `sections` selects receipt, diagnostic, recovery, readiness and transfer; omission retains the original full view. Batch items retain request order and distinguish found from not-found-or-not-authorized; no cross-layer disclosure. Exec read navigation specifies `stream=both`.
- `operation_output_get` accepts `stream=both` with independent `stdout_offset` and `stderr_offset`; limit is per stream (maximum 65536 bytes). The result includes separate pages in `streams`. Single-stream requests retain their existing result shape. `tail=true` is mutually exclusive with nonzero offset / independent offsets and reports the verified whole stream or explicitly bounded prefix, never assumes the archived prefix is the true end. Live vs archive source, byte offsets, fallback encoding, truncation and guest exit remain distinct.

## C3 selectable observations and scoped batch lists (PR #208)

The 37-tool catalog and default response shapes remain unchanged.

- `box_get(include=[...], section_limit?, section_cursors?)` selects distinct sections: metrics, snapshots, backups, volumes, peers, forwards, operations, readiness. Include is mutually exclusive with detail, view and legacy cursor/limit. Each section reports source, coverage and observation time; list sections have an independent cursor (default 10, max 20). A next_cursor is a continuation, not evidence of completeness; PARTIAL, UNAVAILABLE and UNSUPPORTED are explicit. The result is not an atomic multi-source snapshot.
- Metrics are native point observations; stopped metrics remain partial. Snapshot/backup children use managed ledger IDs and exact native names/creation times. Volume observations independently verify owned volume identity and attachment; only attached volumes are selected before pagination. Peer directions are current ledger claims, not live ACL/packet proof. Forward native_verified is exact local/expanded proxy-device evidence, not connectivity. Operation pages preserve the C2 scoped cursor. Readiness combines the native guest-ready signal and most recent historical readiness original, not an implicit new readiness probe.
- `box_list(name?, status?, box_ids?, metrics?, limit?, cursor?)` defaults to 20 records and permits up to 100 per page. Exact name filters the owned ledger before pagination. Status filters an observed bounded ledger page; even an empty matching page can carry a continuation. Explicit box_ids accepts up to 16 distinct UUIDs in input order, incompatible with name/status/limit/cursor. Opt-in items expose OBSERVED, NOT_FOUND_OR_NOT_OWNED or UNAVAILABLE/UNSUPPORTED, with per-item sample and metrics coverage. Missing metrics alone do not establish a missing instance. The legacy boxes array includes only independently observed matching Boxes. One scoped SDK session is reused per request, not globally cached.
- `volume_list(mode=list,box_id=...)` filters verified owned attachments before pagination. The selector requires an exact owned Box; other volume modes reject box_id. Existing volume identity/UsedBy checks remain separate from the Box observation.

Authorization, exact resource identity and final token recheck remain required.
No change to mutation admission, fresh dispatch/verification or schema 8.

## C4 file and Artifact composition (PR #208)

Exclusive regular-file create (including batch items) accepts either
content_text or content_base64, not both. Omission or empty content creates
an empty file. Optional permissions is an integer 0..511, verified after
handle chmod; no special permission bits. Same decoded bytes and permissions
produce the same durable intent.

Search accepts up to 16 include/exclude relative-path globs each, type
(file/directory/symlink/special), and min_size/max_size byte bounds. It
filters before reading content; skipped_entries and partial coverage are
explicit. File hits include canonical uri. Byte read mode accepts format
text/base64; invalid or split UTF-8 preserves exact bytes with fallback_reason.

artifact_apply action=from_file takes source_box_id and source_path and seals
a file-kind artifact (0..128 MiB). box_file_transfer mode=from_artifact takes
artifact_id and destination (box_id,path); only sealed file kind is eligible.
No base64 relay, overwrite or archive-kind promotion. Original receipts link
the resource IDs. Artifacts survive source deletion.

File and archive begin accept optional chunk_bytes and max_range_attempts,
bounded by their respective maxima (file max 1 MiB; archive max unchanged). Archive range length may be shorter than
its negotiated maximum; file ranges use the pinned quantum except final
remainder. Progress exposes pending range, final original, verified prefix
and remaining attempts; file progress also reports remaining_ranges. Exact private-stage range recovery is readback
based; ambiguous ranges remain UNKNOWN. See
[installed C4 evidence](../development/MCP_CAPABILITY_COMPOSITION_C4.md).

## C5 Image conversion (PR #208)

- image_apply action=promote takes catalog_alias and the exact full
  source_fingerprint from image_list(mode=catalog). It creates an
  independent private Image, not an alias or adoption of the original.
  The publication marker is a fresh Operation ID. Expired or changed
  catalog sources are refused; duplicate original keys do not republish.
- image_apply action=export takes image_id. The original produces a
  sealed kind=image Artifact with source_image_id, source_fingerprint,
  format and independent sha256. Source deletion does not delete it.
  The controller bounds aggregate native download and Artifact size to
  2 GiB, checks the native digest, and seals only synced verified bytes.
- Unified gzip exports retain exact native bytes. Native split SquashFS
  exports use incus_split_squashfs_v1: 40-byte header (8 bytes BWISPL1
  plus LF, two big-endian uint64 lengths, 16-byte NUL-padded canonical
  architecture), then metadata archive bytes and SquashFS root bytes.
  Source fingerprint hashes the two original native parts; Artifact SHA
  also covers the header. Only verified controller-produced split
  exports are eligible for split import; arbitrary uploaded split
  envelopes are not supported. Native rootfs data is passed to Incus,
  never extracted into the controller's filesystem.
- image_apply import and box_import accept sealed image or root-only
  instance_backup Artifacts. box_create also accepts artifact_id,
  mutually exclusive with image/image_id. The existing scoped-create
  workflow verifies the private intermediate Image and its source
  claim. The intermediate Image remains under the create original ID.
  Normal unified archive templates are checked for safe ordinary
  entries but ignored; fresh metadata is generated, not copied or
  executed. Template-driven guest behavior is not reproduced.
  Independent attached Volume contents are not included.

The existing 37 Tools and Schema 8 remain unchanged.

See [C7 integrated acceptance](../development/MCP_CAPABILITY_COMPOSITION_C7.md) for exact-revision source, installed MCP and CI evidence, including remaining conditional native coverage.

## C10 — Managed volume and snapshot metadata

The existing catalog remains 37 Tools. `volume_apply(action=update)` changes
the description of an exact detached owned Volume; description is required,
and an explicit empty string clears it. The configuration and identity are
preserved. `volume_apply(action=snapshot_create)` accepts an optional future
`expires_at`. `volume_apply(action=snapshot_update)` takes the exact
`volume_id` and `snapshot_id` with at least one of description or expires_at.
Omission preserves that field; an explicit empty description clears it.
Expiry accepts an RFC3339 timestamp at whole-second precision, normalized
to UTC; the requested expiry must be in the future when dispatched.
There is no implicit expiry removal. Applicable Incus snapshot extensions
and existing restricted Project capability checks remain required.

Volume snapshot listings expose optional observed description, expiry and
configured size, not guessed values or physical usage. Metadata updates
use a synchronous native ACK and independently compare an expected-state
digest recorded before ETag-conditioned dispatch. Recovery requires both
that original ACK and exact identity/poststate, with no replay. Existing
Volume snapshot restore/copy/attachment semantics are unchanged.

`box_snapshot_apply(action=update)` accepts the exact owned Box and snapshot
ID and a future whole-second RFC3339 expires_at. This changes expiry only
via Incus snapshot_expiry and verifies native terminal success, exact
snapshot creation identity and observed expiry. requested_expires_at on
the original snapshot remains the immutable create request, not the latest
observed expiry. Uncertain archive updates retain their original claims and
the existing archive recovery boundary. Operation resource relations include
the updated Volume or snapshot and its parent.

## C11 same-call fields and request-local observations (PR #208)

Mutation admission and exact original replay expose decimal-string
created_at_ns/updated_at_ns and authorized historical resource relationships
when available from existing durable intent. Created resources require
verified original completion; historical references are not ownership
or availability evidence. Original numeric timestamps remain for compatibility.

Typed instance options add boot.stop.priority (0..1000) and
boot.host_shutdown_timeout (1..600 seconds) to create/update/clone/import.
Omission preserves defaults/current values; explicit zero priority is valid.
The host shutdown timeout is distinct from box_stop timeout. Incus 7.7+
requires existing Project lowlevel permission for host shutdown timeout
and autostart delay; the controller never expands that permission.
box_clone does not accept artifact_id; box_create/box_import are the archive routes.

Existing native observations also expose Box type/ephemeral/stateful,
Image public/auto_update/cached, Snapshot architecture/last_used_at/ephemeral,
and Volume type/configured_size_bytes/attachment_state where verified.
Configured size is not used capacity. False values remain explicit; absent
native timestamps/metadata are not manufactured.

Request-local native sessions share already verified Project/Server data
for scoped observations. Image and Volume lists retain per-resource identity
and volume attachment verification. Volume snapshot batches verify the parent
before and after child observations. Matching InstanceFull archive/forward
data may be projected at the same point; absent full data retains direct
observation paths. Copy completion shares the exact terminal target
observation and only performs a corrective description PUT when needed,
using ETag and an independent post-write read. Snapshot expiry is verified
from the existing completion poststate. No observation is reused across
mutation dispatch phases or separate requests.

operation_output_get shares scoped transport for native stdout/stderr reads,
keeping per-stream retention, raw byte offsets, limit, encoding, tail scope,
availability and archive fallback. Native bytes require an exact final Box
identity and authorized ledger check before response. port_forward_list
groups confirmed claims by owned Box incarnation and retains two exact
instance observations and exact local/expanded device comparison.
Native_verified remains configuration evidence, not packet proof.
Final token recheck remains independent. No Tool count or Schema 8 change.
