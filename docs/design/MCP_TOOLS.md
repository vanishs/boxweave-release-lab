# Public MCP tool catalog — v1

Current v1 source registers 37 public Tools, including Activity and Recovery. This count is checked by the MCP discovery test in internal/control/server_test.go. The installed server's tools/list and build identity are authoritative. Changes to this public MCP contract, including tool descriptions and observable behavior, determine the Minor (X) release increment; unchanged-contract improvements use Patch (Y). See [versioning](../process/VERSIONING.md). See [current source and release status](../STATUS.md). For practical examples, start with the [usage guide](../getting-started/USE_BOXWEAVE.md). All admitted mutations require reusable idempotency keys and durable original receipts. RC19 adds reviewed Project repair and eligible UNKNOWN Create abandonment to existing operation_recover modes, not a new tool or general host administration API.

**Continuity enhancement to existing Tools, not extra Tools:** [single design](AGENT_OPERATION_CONTINUITY.md) and [TC tests](../verification/CONTINUITY_ACCEPTANCE.md) extend S2 receipts and `operation_list/get/output_get` with authorized optional work/Agent correlation, structured evidence and safe next reads. Authenticated principal and untrusted label must never be confused.

**Git / Task Checkpoint scope:** MCP `tools/list` can expose `box_exec` and the generic `operation_*` Tools. An Agent must choose and call guest `git` commands through `box_exec` (or use its own external terminal), then interpret their output itself. BoxWeave does **not** advertise a Git-specific Tool, auto-detect Git commands, persist parsed Git HEAD/branch/dirty state, or write a Task Checkpoint. [The external client-owned Checkpoint contract](../development/TASK_CHECKPOINT_CONTRACT.md) records derived Git state only when an Agent/workflow explicitly collects and saves it; merely connecting to MCP does not restore such a file.

## Public catalog — 37 tools

| Tool | Kind | Contract |
|---|---|---|
| `box_create` | Mutation | Create owned Ubuntu-LTS-default agentless Linux Box from the supported image selector, owned image_id or sealed portable archive artifact_id (at most one). Typed resource tuning and description; start=true and boot.autostart=true by default; internet=true for ordinary image creation and false for artifact import; explicit false preserved. Readiness is a separate observation. |
| `volume_list` | Read | List or inspect exact independent custom filesystem volumes, attachments, native usage and observed managed volume snapshot metadata; optional Box attachment filter. |
| `volume_apply` | Mutation | Create, copy, grow, update description, attach (optionally read-only), detach or delete owned volumes; create, update metadata, restore or delete managed snapshots on detached volumes. |
| `image_list` | Read | Scoped local catalog or owned private images, bounded pages and observed availability. |
| `image_apply` | Mutation | Publish an exact stopped Box or owned snapshot privately, promote a pinned local catalog image, export to a sealed Artifact, import an eligible sealed portable archive, delete an owned image, or set/clear a controller-local alias. |
| `box_clone` | Mutation | Copy stopped source or owned snapshot root data via private image into an independently owned Box with fresh network identity. |
| `box_snapshot_apply` | Mutation | Create/delete owned root snapshots or update their expiry; disk-only restore retains current Box UUID and policy. |
| `box_backup_apply` | Mutation | Create/delete portable root-only backups or export one as an independently sealed artifact. |
| `box_import` | Mutation | Import an eligible sealed instance backup, unified gzip image or verified controller-produced split image as a new independent Box with fresh native identity/policy. |
| `artifact_read` | Read | List/inspect independent image, backup or exported file artifacts; read sealed bytes inline as base64 with digest, up to 128 KiB per page. |
| `artifact_apply` | Mutation | Begin/chunk/commit/abort/delete archive staging or from_file sealed opaque file export; ordered verified ranges and full digest. |
| `box_rebuild` | Mutation | Replace stopped Box root data from pinned local alias or owned image ID, retaining verified identity and policy. |
| `box_list` | Read | Paginated owned Box identities and current states, exact-name/status filters and explicit-ID batch with optional metrics. |
| `box_get` | Read | One exact owned Box's state/readiness/resources and effective directional private-peer grants; optional `detail=true` for a live authenticated management Actor returns native `InstanceFull` (State/Snapshots/Backups, potentially sensitive config) and `observed_at`; requires single-request native extension. Optional `include` selects independently bounded observation sections. Optional `view=metrics` returns a scoped point sample without native configuration; `view=snapshots` or `view=backups` lists owned archive children with pagination and observed availability. |
| `box_log_read` | Read | List bounded native instance log names; read bounded base64 bytes of an exact named instance log or console log. Current-stream offsets, explicit EOF/coverage, no deletion or Exec output. |
| `box_update` | Mutation | Allowlisted CPU, RAM, safe disk growth, typed resource and boot options, description, supported nesting options and per-Box internet toggle. Never raw Incus configs or disk shrink. |
| `box_start` | Mutation | Start exact owned Box, or restart a running Box with `mode=restart`; call `box_wait_ready` separately. |
| `box_stop` | Mutation | Gracefully stop exact owned Box (timeout_seconds 1–600, default 30); verify native state. |
| `box_delete` | Mutation | Delete an exact owned Box; without confirmed dependencies it must already be stopped. With confirmed owned forwards/peers the original cleans those dependencies before stopping and deleting; journal per-step cleanup, preserve PARTIAL/UNKNOWN and verify no orphan exposure; no inner-controller discovery. |
| `box_exec` | Mutation | Durable async guest Exec, guest root by default, typed argv/cwd/bounded env, timeout and output; no host shell. |
| `box_wait_ready` | Observation (authenticated management Actor) | Asynchronous bounded wait for verified Running, fixed native Guest Exec and optional owned-NIC IPv4/IPv6; durable result through existing `operation_get`, not a guest-ready guess. |
| `box_file_list` | Read | Bounded list, stat, tree and batch_stat of guest entries with explicit coverage. Inline by default; optional include_resource_links. |
| `box_file_search` | Read | Bounded filename, literal text and RE2 search with metadata filters, coverage and canonical file links. Inline by default; optional include_resource_links. |
| `box_file_read` | Read | Bounded bytes/text, lines/head/tail, digest and ordered batch; canonical URI or owned Box/path. Inline by default, optional include_resource_links. Read-only literal preview, truthful partial coverage and no mutation. |
| `box_file_apply` | Mutation | Exclusive new-file `create`, `mkdir`, ordered `batch_create`; 64 KiB total raw create payload, text or base64; **native SFTP `O_EXCL` exclusive create PASSED**, but **conditional `replace/delete` must return `UNSUPPORTED` until atomic point-of-use hash/inode safeguards are actually established**. Never silently substitute ordinary overwrite/delete; no patch engine or recursive delete. |
| `box_file_transfer` | Mutation | Exact owned copy, from_artifact or durable staged upload (begin/chunk/commit/abort); bounded streaming, exclusive new file, up to 128 MiB with negotiated chunks up to 1 MiB. |
| `operation_get` | Read | Single or bounded batch original receipts with decimal-string nanosecond timestamps and typed historical resource relations, selectable sections and scoped async status with optional bounded wait_ms and structured **failing phase, sanitized native error, last observed Box/dependent resources, evidence gaps, safe recovery hint and controller build identity**. |
| `operation_list` | Read | Paginated owned operations, including UNKNOWN, with Box and typed historical resource filters. |
| `box_activity_get` | Read | `overview/issues/evidence`: Layer-authenticated bounded SQLite original/evidence readback; issues distinguish blockers and history; native_network adds bounded read-only same-Project native comparison; signed cursors; no native effects or task checkpoint. |
| `operation_output_get` | Read | Bounded/paginated guest Exec output, optional combined streams and tail, observed exit and source/retention details after reconnect. |
| `operation_cancel` | Mutation | Cancel only a proven queued-undispatched original; detached running Exec/native work is not cancelable through the verified SDK path. No speculative undo or UNKNOWN resolution. |
| `operation_recover` | Read diagnose / reviewed mutation | Inspect/reconcile exact originals; fixed installed Project repair and explicit abandoned UNKNOWN Create plan/apply; separate durable recovery receipt. No original replay, legacy adoption or blanket release. |
| `port_forward_list` | Read | List only native BoxWeave-owned TCP/UDP forwards and host binds. |
| `port_forward_create` | Mutation | Native Incus host listener protocol/address/port -> verified owned Box UUID (native status Running or Ready, not guest readiness)/guest port; default loopback is not LAN-reachable, explicit LAN/public bind authorized, native device verification and external reachability are separate. |
| `port_forward_delete` | Mutation | Remove verified owned native forwarding only. |
| `box_peer_set` | Mutation | Allow or revoke directional private access from exact owned source Box UUID to target Box UUID; no CIDR/IP/port/protocol policy DSL. Current Scoped candidate supports routine authenticated MCP grant/revoke; historical Legacy workflows are not current fallback. |
| `host_status` | Read | Read-only this-layer controller **VERSION/build SHA**, Incus version/API capabilities and bounded readiness, attention and Scoped capacity with no foreign host inventory. |

No `http_route_*`, `acl_rule_*`, `diagnostic_get`, Caddy API, generic host shell/file/Incus management or additional management transport. Read-only failures return Tracking ID + safe classified error; admitted Operation failures include diagnostic summary in `operation_get`. Detailed logs remain host-local.

## Exact native SDK mapping

Native-facing baseline tools map to tagged upstream APIs in [the original 20/20 mapping](../history/research/SDK_TOOLS_NATIVE_MAPPING_2026-11-07.md). The Go MCP SDK already supplies typed `mcp.AddTool`, Bearer auth middleware, Schema validation and tool-error handling. Incus `GetInstancePortForwardConn` is **not** persistent port publishing; `CreateNetworkPeer` is **not** a Box-to-Box ACL. Use native instance `proxy` devices and NIC-level ACL instead. Unproven native file CAS must remain UNSUPPORTED rather than simulated.

**Last pre-development SDK P0 gate actually executed:** [2026-11-08 native Incus + real HTTP MCP results](../history/verification/P0_SDK_LAST_GATE_RESULTS_2026-11-08.md). Real SDK v1.8.0 Streamable HTTP discovery (new and legacy), auth, concurrent Token isolation, body cap and request-cancel handling **PASSED**. Native Incus v7.6.0 Exec/recorded output retrieval after SDK reconnect and live control-socket SIGTERM **PASSED with limitations**; native API did **not** supply atomic file conditional replace/delete. P0 SDK research is complete, **not** a claim that the v1 runtime and all 20 tools passed.

## Shared semantics

- Each authorized Actor uses its own independently revocable management credential (manual Bearer or OAuth grant with stable Actor across refresh); **no application Scope or admin/viewer roles**. Valid credentials can read/mutate only exact Layer-owned resources, including guest-root Exec. MCP authentication still rejects anonymous, forged, expired and revoked Tokens; no per-Box Token delegation or tool-level RBAC. Operation evidence within the same Layer may be read by a different authenticated Actor for safe takeover, never to reuse another Actor's original idempotency identity.
- Every mutation requires nonempty client-generated reusable `idempotency_key`. Exact same key+intent+actor returns the same original Tracking/Operation IDs; conflicting reuse is denied before effect.
- Every native change is journaled, scoped by actual Incus Box UUID, independently checked, and accurately classified UNKNOWN if observation fails. Reader disconnect does not cancel original async work.
- Guest-root `box_exec` inherently permits modifying that guest's files; don't pretend restricting file tools restricts guest Exec. Safe guest file writes require native point-of-use guarantees; otherwise UNSUPPORTED.
- Native port forwards and peer grants must not modify host foreign Incus/network resources, expose arbitrary upstream or weaken mandatory default isolation.
- Repeat the minimal full Agent loop inside a supported nested Box; never build a parent-controller-management API.

See [permanent product boundary](../decisions/PRODUCT_BOUNDARY.md), [detailed tool contracts](MCP_TOOL_CONTRACTS.md), [operation model](OPERATIONS.md), [networking](NETWORK.md) and [Agent loop](../product/DEVELOPMENT_LOOP.md).


## MCP usability refinements (PR #204)

Exec accepts 1..64 nonempty arguments, at most 64 KiB UTF-8 bytes per argument and 256 KiB total argv bytes; existing environment limits remain (32 entries, 64-byte keys, 4096-byte values). Timeout is 0 or 1000..900000 ms. The advertised schema includes expressible bounds, while the shared admission/native validator enforces actual byte limits and supplies safe field-specific input errors. Larger programs use existing exclusive guest upload tools.

operation_output_get and box_log_read accept optional format=text or base64. Omission preserves the original base64 wire contract. Text is emitted only for an exact valid UTF-8 byte page (including empty text); invalid or split UTF-8 returns base64 with format_fallback=PAGE_NOT_VALID_UTF8. Offsets, EOF/ended, availability and retention remain byte-based. Format does not apply to log-name listing.

Successful original creation receipts expose explicit box_id, image_id, volume_id, snapshot_id, backup_id or artifact_id as applicable. They identify the historical created resource, not proof of current existence or readiness. Non-successful originals and non-creation actions do not synthesize IDs. The durable operation_id, action, existing box_uuid, ledger and authorization are unchanged. For clone/import, the new Box ID is explicit and the documented intermediate image retains the original Operation ID. No extra Tool or SQLite schema change.

PR #208: see [C1–C11 detailed contracts](MCP_TOOL_CONTRACTS.md) and [C7 integrated acceptance](../development/MCP_CAPABILITY_COMPOSITION_C7.md). The 37-tool catalog and Schema 8 remain unchanged.
