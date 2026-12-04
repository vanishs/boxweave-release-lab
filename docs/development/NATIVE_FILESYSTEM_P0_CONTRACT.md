# Native Filesystem P0 — authoritative development contract (independent re-derivation)

Scope: PR #202; exact v1 baseline 82f0d4fdb0be1bd0e0681f39df70f6bcc13a4f3b, preceding P0 checkpoint 3376624f0485a305d3fd7d39a47c976e6754cdc0. Owner authorized a complete independent P0 redo, not a patch-only review. This document replaces earlier proposed wire/schema details for future implementation. [D01–D06](NATIVE_FILESYSTEM_OWNER_DECISIONS.md) remain binding; [roadmap](NATIVE_FILESYSTEM_DEVELOPMENT_PLAN.md) owns scheduling, [architecture](NATIVE_FILESYSTEM_ARCHITECTURE.md) explains concepts, [R0 lab](NATIVE_FILESYSTEM_R0_LAB.md) preserves observations. Current implemented product is still 23 Tools, Schema 7, Running-only file Tools. This is not permission to begin another P block, merge, publish, upgrade a deployed host, or reset existing state. [Independent P0 evidence and disposition](NATIVE_FILESYSTEM_P0_REDO.md) distinguishes passed and open gates.

## 1. P0.1 — dependency and native compatibility

Pin Go 1.26.10, Incus Go SDK 7.7.0, pkg/sftp 1.13.13, stable MCP Go SDK 1.8.0. Independently regenerate the exact graph from the pre-P0 base; retain identical module files, not a gratuitous second dependency diff. go-sqlite3 1.14.53 and transitive OIDC/JOSE, compression, YAML and x/* updates are resolved by that graph. Official MCP SDK 1.8 and 1.9-pre1 core Resources fixtures passed; there is no current prerelease-only requirement. D04 permits an accepted 1.9 prerelease candidate, not a requirement to use one. Reassess only when a concrete feature requires it and verify exact updated graph.

Distinguish the following evidence scopes:

| Environment | Disposition |
| --- | --- |
| Exact base with rederived new modules | Independent go mod verify, build, vet and focused Native/Control race tests passed. |
| Previous P0 exact head 3376624 | Full quality gate, S1, candidate amd64/arm64, N2 and S2/S2.5 source/native lanes passed. Original job logs identify daemon 7.6 and Schema 7. |
| Incus 7.7 default-Project disposable native lab | Offline file, streaming, metadata, copy and lifecycle evidence positive, with documented limitations; not installed restricted product proof. |
| Restricted nonroot Incus 7.7 native experiment | PASS for exact never-started stopped dir-backed container; exclusive create/readback and cross-project refusal. See [original evidence](native-filesystem-r0/restricted_probe_evidence.md). |
| Exact installed BoxWeave candidate on restricted Incus 7.7 | OPEN: actual product-level witness still missing; native experiment is not product acceptance. |

The existing runtime admission predicate and exact installer pin remain unchanged. The current minimum/version predicate is not proof of compatibility for every admitted daemon version; record evidence by tested version, including 7.5 only if actually claimed/tested. Preserve the 7.6 regression and require restricted installed 7.7 product evidence before certifying stopped access in P1.2 and final acceptance in P6.1. Native feasibility has passed; installed product acceptance is open. This is an acceptance requirement, not a prohibition on ordinary authorized candidate development and verification. A passing result must exercise the actual proposed product behavior; a build that rejects Stopped cannot prove that behavior. Record actual candidate SHA, binary hash, daemon package, service identity, Project and scoped poststates. Use normal applicable authorized product verification under AGENTS.md, retaining ownership, runner and platform safeguards. Current applicable refusals and unresolved original effects remain subject to their own handling. No requirement to repeat the historical probe, host upgrade or new public endpoint is implied.

## 2. P0.2 — public interface and bounded read contract

D01 approved five file Tools and 25 total, preserving the other 20. Implement only as their gates pass: 23 during P0/P1/P2, 24 when search is genuinely supported, 25 when transfer is genuinely supported. Resources are not Tools. No speculative tool advertisement. Existing strict schemas and annotations remain unchanged in P0; future tagged mode schemas must reject unknown/irrelevant fields and combinations before effects. Read-only List/Search/Read and mutating Apply/Transfer; no mode may contradict the Tool annotation. Preview, alternative existing-file editing, append, move and replace/delete remain deferred. P3.3 research and separate owner review precede new existing-file mutations. No silent Exec substitution.

Legacy omitted-mode list/read are backward compatible, including explicit zero limit/length mapping to their existing defaults (20 entries / 16384 bytes), cursor and offsets, error and output fields. Legacy apply requires create|replace|delete discriminator; only create has effects; known replace/delete return UNSUPPORTED before admission, not ordinary overwrite/delete. Omitted content_base64 means empty create. Preserve current idempotency key bounds (16–128 UTF-8 bytes), exact actor/intent replay and optional work_ref/agent_ref. Explicit new modes validate positive counts, bounded integers and strict fields; no nested mode combinations. Legacy path policy still applies; canonical Resource paths have additional UTF-8/encoding checks.

| Tool | Mode | Required mode fields | Optional mode fields |
| --- | --- | --- | --- |
| list | list | box_id, path | limit, cursor |
| list | stat | box_id, path | none |
| list | tree | box_id, path | depth, limit |
| list | batch_stat | box_id, paths | none |
| search | filename, text, regex | box_id, path, query | limit, depth |
| read | bytes, text | file reference | offset, length |
| read | digest | file reference | none |
| read | lines | file reference, first_line, line_count | none |
| read | head, tail | file reference, line_count | none |
| read | batch | items (single-file reads; no nested batch) | none |
| apply | create | box_id, path, idempotency_key | content_base64, work_ref, agent_ref |
| apply | mkdir | box_id, path, idempotency_key | work_ref, agent_ref |
| apply | batch_create | box_id, items, idempotency_key | work_ref, agent_ref |
| transfer | copy | source, destination, idempotency_key | work_ref, agent_ref |
| transfer | begin | destination, size, sha256, idempotency_key | work_ref, agent_ref |
| transfer | chunk | transfer_id, offset, content_base64, sha256, idempotency_key | work_ref, agent_ref |
| transfer | commit, abort | transfer_id, idempotency_key | work_ref, agent_ref |

File reference = exactly one of {box_id,path} or {uri}; URI is read-only. Source/destination are strict {box_id,path} objects with exact resolved UUID/incarnation persisted in intent. Batch-create items are ordered create/mkdir objects with path and applicable content; inherit Box and original receipt; no per-item nested mutation key, no atomic batch guarantee. Each effect/partial outcome must be journaled before continuing and ambiguous effects stop dependent actions. Transfer ID is the original begin Operation ID, not an opaque capability/token. Copy is one original Operation with ordered claims for both owned Boxes; no Guest peer grant or boot, and no controller stage requirement unless the proven publication contract needs one. Transfer begin/chunk/commit/abort are distinct original Operations. All mutations persist canonical secret-free intent and content digest, never raw file data. No separate job queue. Manifest and prepared download are not baseline modes; bounded single-file copy/upload and read retrieval first, revisit manifest only in P4 R0 without changing approved catalog. Preview is a future read mode if separately approved, never an apply mutation.

### 2.1 Bounds and truthful results

Use explicit coverage and compact metadata. Preserve original outputs for omitted modes; new modes include tracking_id, resolved box_id/incarnation, normalized path, observed type/size/mode/mtime when available, complete and covered_bytes/covered_entries as applicable. Batch preserves order with per-item results, one aggregate budget; no unauthorized details. Text is strict UTF-8, never silently replaces bytes; lines are 1-based, preserve CRLF and exact bytes. Byte offset is zero-based. Invalid boundary or text encoding is typed refusal or explicit incomplete view, not rewritten content. For digest, distinguish observed prefix/full bytes; do not present partial digest as whole-file hash or imply snapshot from metadata. Complete only after actual full bounded observation. Search filename is literal case-sensitive name matching, text literal line matching, regex Go RE2. Ordered relative paths, bounded excerpts/line numbers for text/regex, explicit incomplete when any subtree/line/byte/entry/depth/result/time budget prevents complete scan. No cursor promised for an incomplete search/tree until a safe continuation contract is separately proved; callers can narrow scope. Directory list keeps existing lexical cursor and non-snapshot semantics.

Initial envelopes (D06: measure and adjust in relevant R0, not persistent SQL constants): legacy list 20/50, native listing 4096 entries/512 KiB wire; tree depth <=16; batch <=16; new read/inline mutation aggregate <=64 KiB raw returned/received content, full encoded response <=512 KiB; native scan/digest/search independent <=32 MiB and bounded elapsed time, 4096 entries, depth16, 64 KiB per line, search 20/100 matches. Stream buffer 128–256 KiB. Do not derive external client limits from loopback. Transfer initial 64 MiB per stage, 256 MiB aggregate reserved, 16 stages, 64 KiB chunk quantum (may negotiate smaller), 4096 range attempts. Distinguish policy from integer representation, encoded wire cap from raw content, actual host quota from controller reservations. No unlimited I/O or stress of unverified physical quota. If actual client limit is lower, reduce negotiated chunk quantum and validate that range budget can accommodate the whole transfer before begin.

### 2.2 Resource URI and capability contract

Candidate canonical URI `boxweave://boxes/{box_id}/{incarnation}/fs/{+path}` uses canonical lowercase UUIDs, literal slash separators, uppercase percent escapes of UTF-8 bytes outside RFC3986 unreserved, no query/fragment/empty segments. Decode each segment once, require roundtrip equality, reject encoded slash, dot/traversal, NUL/control chars, invalid UTF-8, paths outside current safe path rules and wrong incarnation. P2.1 must test actual SDK RFC6570 matching/expansion and reject ambiguity; no raw arbitrary URLs or host files. Static generic template only; no private inventory registration. Resources/read reauthenticates current Actor, validates exact owned Project/UUID/incarnation and rechecks before returning data. Private zero TTL where negotiated. At most bounded 64 KiB raw text/blob; oversize refuses with safe read continuation or metadata/link where protocol permits, not silent truncation. Core JSON Resource is not streaming or assured model-byte bypass. Tools-only compatibility mandatory. Experimental Files/subscriptions are separate optional lanes; do not advertise until actual negotiated client evidence. Running is existing capability, stopped access remains gated.

### 2.3 Transfer progress on existing operation_get (F03)

No 26th Tool. Extend the existing read-only response additively **in P4.3**, not P0. Calling operation_get with the begin ID (transfer_id) yields existing original receipt/diagnostic plus an optional bounded transfer_progress object from a consistent SQLite snapshot; child's receipt can add transfer_id backlink. Original Operation state and wait_ms semantics do not change: a terminal SUCCEEDED begin means reservation/stage setup completed, not upload or commit completed. wait_ms still waits for the original Operation, never implicitly waits for the whole transfer. Read-only calls create no mutation Operations. Preserve existing safe next_action vocabulary; progress describes range availability, not permission or an instruction to mutate.

Illustrative projection on an active verified prefix (no data or filesystem paths):
```json
{
  "transfer_progress": {
    "transfer_id": "BEGIN_OPERATION_ID",
    "state": "OPEN",
    "total_bytes": 655360,
    "verified_prefix_bytes": 393216,
    "chunk_bytes": 65536,
    "next_range": {"offset": 393216, "length": 65536},
    "pending_range": null,
    "final": null,
    "stage_released": false,
    "range_attempts_remaining": 4090,
    "expires_at_ns": 1800000000000000000,
    "as_of_ns": 1795926000000000000,
    "source": "SQLITE_DURABLE",
    "snapshot_matches_operation": true
  }
}
```

Exactly one pending range maximum, with original operation_id, offset and length. A final link contains kind and original operation_id. Omit next_range while pending, FINALIZING, UNKNOWN, expired, released, invalidated, attempt-budget exhausted or terminal; when all bytes are verified report complete prefix, do not claim commit. Include known state and bounded reason on blocked transfer; no unbounded range list, no stage names/inodes, content, secrets or raw actor tokens. Calculate prefix from verified contiguous records within bounded accepted range attempts, or report unverified projection on invariant failure, not fabricated zero. Read metadata from one coherent DB snapshot; compare begin receipt state/updated_at to outer result, flag mismatch and omit actionable next_range. Recheck live token before response as existing operation_get does. Historical same-layer receipt evidence remains readable after target deletion under existing policy; no byte access or new effects for stale target. Projection is durable observation, not a native filesystem snapshot or permission. P4.3 tests include a 60%-complete transfer resumed in one status query and original terminal begin vs incomplete upload.

### 2.4 Same-layer Agent takeover (F06)

Use existing single-management-capability policy, not a new RBAC or transfer credential. A current authenticated Actor in the exact owning Layer may inspect original begin/chunk/commit metadata even if another Actor admitted them. Stable Actor across OAuth token refresh retains its own original key namespace; token liveness is checked independently. A distinct authorized Actor may continue an OPEN transfer at the verified next range, or commit/abort when permitted, using **its own** caller key and a new Operation with immutable attribution. Every fresh effect revalidates exact destination UUID/incarnation, current Project and claims; work_ref/agent_ref/transfer ID are not credentials. Do not borrow another Actor's key/receipt, substitute another file, or re-admit a pending/UNKNOWN range. Same key in a different Actor namespace is a different request, not an original replay; conflict if range already confirmed/pending. The original Actor's exact retry returns its original receipt before new-effect fences. No transfer-wide ownership token or automatic actor reassignment. Explicit same-layer management allows takeover, not foreign Layer/Box access; revocation prevents that credential's further dispatch/data return, not already dispatched effects. Unknown effects are reconciled using original evidence under current authorized recovery rules, never replayed by a new Actor. Concurrent actors serialize stage admission; one winner, others read original progress or receive conflict. A conclusive no-effect failure may permit a new admission at the same range only after original settled and durable stage evidence, not simply on timeout.

## 3. P0.3 — fresh Schema 8 and recovery design

The runtime remains Schema 7 until P4.2. Existing operations, events, claims, identity and review journal stay authoritative. Design minimal two tables and two partial indexes, no new generic job or journal. Store exact immutable destination and policy snapshot in secret-free original begin intent; no content in SQLite. SQL enforces structural representation, relationship and local state invariants; admission transactions enforce cross-row/domain rules. Do not hardcode the initial 64 MiB/64 KiB/4096 values into DDL. Persist selected chunk quantum and attempt budget per accepted transfer; global limits are checked at admission with overflow-safe accounting. D06 allows policy changes without changing exact schema fingerprint. A smaller future policy does not silently revoke existing reservations or reinterpret confirmed ranges; pause/refuse new effects with explicit policy reason if necessary, preserve evidence and allow reviewed cleanup.

```sql
CREATE TABLE file_transfers (
    begin_operation_id TEXT PRIMARY KEY NOT NULL REFERENCES operations(id),
    stage_id TEXT NOT NULL UNIQUE CHECK(length(stage_id)=32 AND stage_id NOT GLOB '*[^0-9a-f]*'),
    total_bytes INTEGER NOT NULL CHECK(typeof(total_bytes)='integer' AND total_bytes>=0),
    sha256 TEXT NOT NULL CHECK(length(sha256)=64 AND sha256 NOT GLOB '*[^0-9a-f]*'),
    chunk_bytes INTEGER NOT NULL CHECK(typeof(chunk_bytes)='integer' AND chunk_bytes>0),
    max_range_attempts INTEGER NOT NULL CHECK(typeof(max_range_attempts)='integer' AND max_range_attempts>0),
    expires_at INTEGER NOT NULL CHECK(typeof(expires_at)='integer' AND expires_at>0),
    state TEXT NOT NULL CHECK(state IN (
        'RESERVED','OPEN','FINALIZING','COMMITTED','ABORTED','EXPIRED','FAILED','UNKNOWN'
    )),
    final_operation_id TEXT UNIQUE REFERENCES operations(id),
    final_kind TEXT CHECK(final_kind IN ('commit','abort')),
    stage_device TEXT,
    stage_inode TEXT,
    stage_released INTEGER NOT NULL DEFAULT 0 CHECK(stage_released IN (0,1)),
    CHECK((stage_device IS NULL)=(stage_inode IS NULL)),
    CHECK(stage_device IS NULL OR (length(stage_device)>0 AND length(stage_inode)>0)),
    CHECK((final_operation_id IS NULL)=(final_kind IS NULL)),
    CHECK(final_operation_id IS NULL OR final_operation_id<>begin_operation_id),
    CHECK(state NOT IN ('RESERVED','OPEN','EXPIRED','FAILED') OR final_operation_id IS NULL),
    CHECK(state NOT IN ('FINALIZING','COMMITTED','ABORTED') OR final_operation_id IS NOT NULL),
    CHECK(state<>'COMMITTED' OR (final_kind IS NOT NULL AND final_kind='commit')),
    CHECK(state<>'ABORTED' OR (final_kind IS NOT NULL AND final_kind='abort')),
    CHECK(state NOT IN ('OPEN','FINALIZING','COMMITTED','ABORTED') OR stage_inode IS NOT NULL),
    CHECK(state NOT IN ('RESERVED','FAILED') OR stage_inode IS NULL),
    CHECK(stage_released=0 OR state IN ('COMMITTED','ABORTED','EXPIRED','FAILED'))
);
CREATE TABLE file_transfer_ranges (
    begin_operation_id TEXT NOT NULL REFERENCES file_transfers(begin_operation_id),
    operation_id TEXT PRIMARY KEY NOT NULL REFERENCES operations(id),
    byte_offset INTEGER NOT NULL CHECK(typeof(byte_offset)='integer' AND byte_offset>=0),
    byte_length INTEGER NOT NULL CHECK(typeof(byte_length)='integer' AND byte_length>0),
    sha256 TEXT NOT NULL CHECK(length(sha256)=64 AND sha256 NOT GLOB '*[^0-9a-f]*'),
    state TEXT NOT NULL CHECK(state IN ('PENDING','VERIFIED','FAILED_NO_EFFECT')),
    CHECK(operation_id<>begin_operation_id),
    CHECK(byte_offset<=9223372036854775807-byte_length)
);
CREATE UNIQUE INDEX file_transfer_live_offset
    ON file_transfer_ranges(begin_operation_id,byte_offset)
    WHERE state IN ('PENDING','VERIFIED');
CREATE UNIQUE INDEX file_transfer_one_pending
    ON file_transfer_ranges(begin_operation_id)
    WHERE state='PENDING';
CREATE INDEX file_transfer_ranges_by_begin
    ON file_transfer_ranges(begin_operation_id,byte_offset);
```

Use existing exact schema validation including indexes and foreign_keys. No new schema trigger subsystem. Use existing state admission/claims transaction (single serialized writer or verified atomic locking discipline). Before dispatch verify linked Operation action/mode, original intent, layer/owned destination, key scope and exclusive association across begin/range/final references. SQL FKs alone do not enforce these semantic associations or cross-row overlap. Every fresh range must be at verified contiguous prefix and of pinned chunk_bytes except exact final remainder. Check bounds with subtraction, not overflowing addition. Require ceil(total/chunk_bytes) <= accepted attempt budget, zero-size with empty-file digest and zero chunks, reserve aggregate bytes/stage count transactionally, count all attempts including FAILED_NO_EFFECT and unreleased UNKNOWN/terminal stages. One pending range at a time; failed historical rows remain. This sequential-prefix design intentionally drops unneeded out-of-order upload complexity; controlled native copy has its own streaming/recovery semantics. Exact duplicate returns original; overlap/new key for existing verified or pending offset fails. A failed-no-effect row can be superseded only by new authorized admission after conclusive settlement, never erased. Prefix must equal contiguous verified rows, each linked to an original succeeded Operation, otherwise block. Avoid a redundant mutable progress counter until measurements justify it. Transaction guards and tests must reject corrupt overlap, gap, wrong link/actor/incarnation, impossible counts and final transition without actual evidence. A final link must reference a matching settled original; COMMITTED additionally requires full verified contiguous coverage and independent whole-byte/destination proof. ABORTED requires verified abort disposition. FAILED is only for a begin proved not to have created a stage. A final link may be cleared on a conclusively failed-before-effect commit/abort returning to OPEN; original Operation and immutable intent remain retained. No reuse of a receipt for another transfer.

### 3.1 State and evidence lifecycle

```mermaid
flowchart TD
  R["RESERVED: begin intent + reservation"] --> O["OPEN: stage identity verified"]
  R --> F["FAILED: proven no effect"]
  O --> O
  O --> Z["FINALIZING: exact commit or abort receipt"]
  Z --> C["COMMITTED: verified native outcome"]
  Z --> A["ABORTED: verified abort disposition"]
  Z -->|Proven no effect, original settled| O
  O --> E["EXPIRED: no pending or ambiguous effects"]
  R -.-> U["UNKNOWN: preserve original and reservation"]
  O -.-> U
  Z -.-> U
  U -.->|Only independent reconciliation| O
  U -.->|Only independent reconciliation| C
  C --> G["Proven stage cleanup and release"]
  A --> G
  E --> G
  F --> G
```

Reserve stage and original begin receipt in one transaction before file creation. Generate private stage name under controller-owned directory, validate regular file and exact provenance; exclusive creation, sync stage file/directory before marking OPEN and saving identity. No automatic adoption of file present with unknown identity. Keep stage IO and SQLite write transactions separate. For a chunk persist range+Operation intent before I/O; write exact range, sync and independently read back; atomically settle verified range and original Operation only after evidence. If crash before acknowledgment, reconcile original pending range using exact stage identity/bytes and intent; partial/uncertain effects stay UNKNOWN, no blind replay. Stage claims serialize range/commit/abort/expiry, not long-held Box claims awaiting client requests. For commit verify full contiguous length/digest, acquire native Box claims, reauthenticate and revalidate destination before native dispatch; publish only proven no-clobber/exclusive-create semantics. Ordinary/Posix rename overwrite, hardlink candidate lacks integrated evidence, SFTP fsync not advertised. Native readback is not crash/power-loss durability or CAS. Unknown final path must never be adopted/deleted just because digest matches. Direct copy preserves both exact owned identities, claim ordering and observed-byte not snapshot guarantee. No invented native Operation ID for SFTP.

Stage lifecycle separate from final disposition: COMMITTED/ABORTED/EXPIRED/FAILED may still retain reservation until proven stage cleanup, directory sync and durable release. UNKNOWN never releases accounting; expiry time alone does not authorize deletion. Expire only OPEN or definitively no-stage RESERVED after proving no pending/unresolved effects and serialized maintenance; record explicit durable maintenance disposition under existing GC/audit discipline, never forge client Actor/key or create a native effect. Retain original operation/range metadata; before/after unlink crash reconciliation verifies exact original stage ownership and absence; unrelated or unproven orphan blocks adoption/removal. If provenance/effect ambiguous, preserve stage/reservation and surface blocker. Installer, service ownership, Doctor, startup, bounded retention, retirement and uninstall must agree. Preserve Schema 7 database and stages on startup refusal; no implicit migration/reset/purge. Explicitly distinguish candidate fresh install vs deployed-state compatibility.

## 4. Implementation acceptance map

P1.1–P1.3: exact native identity/path/state, bounded handle lifecycle, negative/partial enumeration and source tests. P1.2 requires restricted installed 7.7 product evidence before certifying stopped access; the separate restricted native feasibility witness has passed. P2.1/P2.2: SDK actual URI, read auth/revocation and fallback. P3.1/P3.2: mode, legacy defaults, read/mutate, aggregate bounds, ordered batch and error/coverage oracles. P3.3: research only for alternative existing-file write until separate owner decision. P4.1: native direct copy, source consistency, no-clobber/UNKNOWN. P4.2: actual fresh Schema 8 DDL/index and compatibility; SQL fixture is not product implementation. P4.3: strict transfer modes, exact replay, independent same-layer Actor takeover and original receipt status projection. P4.4: actual restart/failure windows, concurrency, expiry/cancel/revoke, quota/disk-full, cleanup and unresolved original retention. P5 optional experimental adapter only with negotiated witness. P6 full supported installed candidate, real Agent/BDH matched evaluation, independent review, exact CI. No P0 test can attest unimplemented future behavior.

P0 R5 uses independently regenerated modules and current source/CI evidence, explicit local contract probes, and the six findings disposition in the separate redo evidence record. No early PASS for restricted native installation, real external clients or integrated production recovery.
