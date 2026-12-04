# P2 — Existing SDK output capability exposure

Status: **P2 research complete** at comparative output-design scope, not product implementation or acceptance. Baseline 2d2def562a14b5710a69a9f3338b2aeb696dd485; Go 1.26.10; Incus Go SDK 7.7.0; MCP SDK 1.8.0. [P0 survey](MCP_CAPABILITY_COMPOSITION_P0.md), [actual baseline discovery](MCP_CAPABILITY_COMPOSITION_P0_DISCOVERY.json), [P1 input research](MCP_CAPABILITY_COMPOSITION_P1.md), [P2 Go prototypes](MCP_CAPABILITY_COMPOSITION_P2_PROBES.md). The product remains 37 Tools; choose changes after P8.

## Executive findings

Most useful output expansion does not require an additional Incus resource read: existing exact reads already obtain rich typed objects, then project or discard them. Prefer small safe projections over full native objects by default. Preserve the existing explicitly requested InstanceFull detail behavior, but do not turn it into default output for routine list/metrics/workflows. Use provenance and coverage to distinguish actual observations from ledger intent, historical receipts and unavailable data.

| Opportunity | Existing path / incremental read cost | Value / effort |
|---|---|---|
| Box description, architecture, native status_code, created_at, last_used_at | observedBoxState already receives api.Instance from GetInstance or GetInstanceFull; no new SDK resource read | High / small; coordinate P1 description and P5 field selection |
| Owned Image metadata and catalog metadata | resolveOwnedImage returns validated api.Image but VerifyOwnedImage discards it; catalog already fetches GetImages and aliases | High / small–medium |
| Volume description/content_type, observed attachment state and explicit usage coverage | ObserveVolume already reads exact Volume and verifies attachment; usage is existing optional extra GetStoragePoolVolumeState | High / small–medium |
| Managed Snapshot/Backup observed expiry, size when supported, native flags | readArchiveChild already reads exact typed Snapshot/Backup but returns only created timestamp | High / small–medium |
| Metrics clarity and selective sections | existing exact GetInstanceFull and boxMetrics; no new SDK call for fields already present | High / small; actual CPU rates require multiple samples |
| Native operation proof summary, output source/retention and per-stream navigation | durable evidence, native observation only when requested; don't silently add calls to every poll | High / medium; P3 |
| File and log typed coverage, text/byte metadata | existing bounded readers/SFTP; no fabricated whole digest or length | Medium–high / small–medium; P5/P6 |
| Host feature capability projection | existing server/extension observations where accessible; no raw server config | Medium / small |

Evidence codes: S = exact BoxWeave baseline source; U = pinned upstream SDK types; G = exact baseline Go test; P = temporary Go prototype; L = actual older L1 BoxWeave runtime (Incus 7.6); N6 = independent real nested Incus 6.0 REST observations. No installed exact baseline candidate acceptance, no measured end-to-end performance gains.

## Output survey: existing vs omitted native fields

### Box list/get and state

C = internal/control, N = internal/native, D = internal/state. N/box.go observedBoxState constructs BoxState from already-read Instance: Name, UUID, Project, normalized NativeState, GuestReady, CPU, Memory, RootDiskSize, Nesting, Internet and audited NativeOptions. CPU/memory from ExpandedConfig; effective root/NIC from ExpandedDevices. Ready is normalized to Running for existing power semantics while guest readiness is separately derived from native guest-originated evidence, not inferred from Running. C/listBoxes returns a page of exact owned BoxState; basic get uses readOwned then GetExactBox (duplicate read researched in P7). C/box_detail.go exact ledger identity → GetExactBoxFull → recheck ledger/incarnation → privateReadReply token check. GetInstanceFull requires instance_get_full, with no SDK fallback across name-only reads. One full read is a point observation, not an atomic snapshot.

| Native response fields | Current basic/list | Recommended output |
|---|---|---|
| Instance.Name, Project, Config volatile.uuid | mapped to owned name/project/box_id | retain; no new native-name dependency |
| Instance.Status and StatusCode | normalized NativeState only | native_status_code and, if useful, exact raw native_status separate from normalized state; do not break Running/Ready consumers |
| InstancePut.Description, Architecture; Instance.CreatedAt, LastUsedAt, Type | dropped from basic, already in detail | typed metadata summary, no extra resource read. LastUsedAt is native last-start semantics, not last command/activity. Empty description is a legitimate value |
| InstancePut.Ephemeral, Stateful | raw detail only | low value in normal Box policy; optional explicit native flags for diagnostic if useful |
| Config, ExpandedConfig, Devices, ExpandedDevices, Profiles | existing narrow resource/option/NIC fields; full raw detail only on request | keep audit projection; P1 typed options; no broad default raw config or host path expansion |
| Location | raw detail only | defer; cluster placement/host names may be sensitive and not needed |
| Full.State, Snapshots, Backups | detail raw JSON, metrics bounded, managed child views separately | distinguish raw native children vs ledger-owned IDs; selective sections and bounded counts P5 |

Possible implementation: enrich observedBoxState or return a compact optional typed metadata projection from the same observation. List defaults should remain economical; decide if five or six useful scalar fields are always returned versus opt-in. Preserve existing top-level result contract, include observation time when it describes the actual native read. No per-row additional native detail calls merely to get Description/Architecture/CreatedAt. P7 separately measures repeated connection setup and basic get duplication. P5 decides actual include/field selection syntax and default list payload; P2 prototype shows optional nested typed object works with official SDK schema.

### Metrics, OS information and native state

C/box_metrics.go already maps one api.InstanceFull.State to source=INCUS_INSTANCE_FULL, kind=POINT_SAMPLE, coverage; Disk usage/total/io_counters (64 sorted keys max), CPU cumulative nanoseconds and allocated nanoseconds/sec, Memory usage/peak/total/swap, Processes, StartedAt, all eight native network counters (64 sorted keys max). Do not redesign already mapped fields. Missing state -> UNAVAILABLE; stopped/nonrunning -> PARTIAL and suppress synthetic CPU, memory and processes; stopped disk can still be reported. Running/Ready/Frozen path emits OBSERVED_AVAILABLE_FIELDS, not guaranteed complete. Native counter values are cumulative; CPU percentage or transfer rate is derived from multiple comparable samples and elapsed monotonic time, not this one result.

- InstanceState.StatusCode is a useful exact native code, independently of normalized BoxState. Pid is host-facing; do not add to routine projection.
- State.OSInfo is nullable, extension instances_state_os_info. Useful typed os/os_version/kernel_version if available; hostname/FQDN can be optional guest-specific metadata rather than default. Actual L1 running sample had os_info null. No fallback invention from catalog aliases. State.TPM is not relevant to normal container telemetry; no broad key material exposure.
- Network interface State, Type, Mtu and authorized guest addresses/family/scope may be useful for readiness/diagnostics, not the raw host-side HostName/Hwaddr by default. Use existing exact NIC/readiness evidence where address proof matters; do not advertise public reachability. Counters already include errors/drops. Bound interface selection by count and encoded byte budget, not only array length.
- InstanceStateDisk.Counters is nullable; usage sentinel negative is unavailable; total >0 current condition. Memory peak 0 currently omitted; CPU usage >=0 currently emitted on running. An upstream typed Go struct with nonpointer scalar cannot distinguish absent from explicit zero if native response omitted the property. Do not invent stronger certainty: use feature/field evidence or explicitly label native-reported/unknown. No blanket conversion of all zeros to null.
- Native time.Time can be zero (year 0001), Unix epoch (observed native last_used_at for never-started instance) or valid timestamp. Normalize only field-specific confirmed sentinel semantics in selected projection; keep raw detail intact. Image expiry/no-expiry is not the same semantics as last start. Distinguish observed zero, unknown, not requested, unsupported, and partial without turning each field into verbose wrapper objects.
- G/P prototype tested large exact integer 9007199254740993 in Go marshaling; nativeFullJSON uses json.Decoder.UseNumber, preserves native null slices/maps and nil State. This is serialization fidelity, not a promise JavaScript/client parsers preserve >2^53. Exact nanosecond/counter use cases may warrant explicit string representation or documented safe parsing while retaining existing numeric fields. Do not convert raw native JSON through float64 in Go.

### Image list and native publication metadata

N/environment_images.go ListLocalImageCatalog reads GetImageAliases + GetImages, filters container type, valid fingerprint, no publication marker, valid alias and paginates. It currently returns alias/fingerprint/size_bytes/architecture. Same native image object already has all relevant scalar metadata. Owned path C/listEnvironmentImages uses D/OwnedImage (image_id, project, source_box_id/source_snapshot_id/source_artifact_id, fingerprint, native_operation_id, original_state, alias) then N/VerifyOwnedImage. resolveOwnedImage checks private project, GetImage(fingerprint), matches identity marker/fingerprint; VerifyOwnedImage discards the returned api.Image. Use a typed observation helper preserving exact checks and return metadata from the same read. Do not perform second GetImage only to expand output. Available is still conditioned on ledger original state; unavailable native counterpart must not return fresh metadata. Catalog alias is not ownership; owned image_id is publication original, not native fingerprint.

| api.Image / ImagePut fields | Current | Candidate |
|---|---|---|
| Fingerprint, Architecture, Size, Type | catalog fingerprint/arch/size, owned fingerprint only | owned arch/size_bytes/type; catalog type if useful |
| CreatedAt, UploadedAt, LastUsedAt, ExpiresAt | dropped both modes | typed timestamps, distinguish native no-expiry/unknown/never-used sentinels, observed availability separate |
| Properties | only ownership marker used internally | allowlisted description and selected distro/release/version fields with bounded string lengths; do not copy arbitrary user/remote properties or marker to new default output |
| Aliases, ImageAliasesEntry.Description | catalog alias, owned controller-local alias | distinguish native aliases vs controller alias, optional catalog alias description; no alias adoption |
| Cached, AutoUpdate, Public | dropped | optional native metadata where meaningful; public=false can verify private publication, no public exposure request |
| Profiles, Filename, UpdateSource, Project, Locations | project in ledger; otherwise dropped | no raw source/server/certificate/secret, arbitrary profile details or cluster locations. Project already explicit |

P1 found upload and JSON publish differ. P2 observed expires_at and description on actual published image; native fields are not proof of imported artifact coverage or declared intended expiry. Expired native object may disappear; retain ledger/history but mark unavailable. Do not imply catalog image or native fingerprint is independently owned.

### Volume list/detail/attachments/usage

N/volumes.go ObserveVolume reads exact Volume, validates created-at/marker/project/pool/type, then volumeAttachmentMatches checks UsedBy and derived exact device on owned Box. It returns available, configured_size from v.Config["size"], usage_status not_requested/unavailable/native_reported, optional *api.StorageVolumeStateUsage. D/OwnedVolume gives volume_id/name/project/pool/native_created_at and optional attachment (box_id/path). C/listVolumes clears stale attachment when native identity/dependency mismatch, usage_status identity_or_attachment_unverified. Preserve this distinction; a missing attachment field does not always mean verified detached.

| api.StorageVolume / State fields | Current | Candidate |
|---|---|---|
| Description, ContentType, Type | dropped | description, content_type=filesystem, type if useful; same verified volume read |
| CreatedAt | ledger native_created_at after exact check | retain; optionally observed_at for current sample, not duplicate confusing creation timestamps |
| Config | only size + internal marker/validation | keep configured size; typed effective byte capacity if parsed successfully, not raw config or host paths |
| UsedBy | native exact verification only | explicit attachment_state=detached/attached/unverified, mapped owned box_id/path and access mode when P1/P4 supports it; no raw UsedBy paths |
| Location/Project/Name | managed ledger name/project, raw location not needed | do not expose foreign placement |
| State.Usage Used, Total | existing native pointer when requested and returned | retain current usage fields; typed used_bytes/total_bytes only with clear native availability/zero semantics. Configured_size is not enforced quota |
| StorageVolumeFull.State, Backups, Snapshots | not existing read path | requires extra method and storage_volume_full extension; P4/P5 after managed lifecycle evidence, no automatic full volume listing |

Important exact pinned SDK behavior: StorageVolumeStateUsage.Used uint64 uses json:"used,omitempty"; Total int64 extension storage_volume_state_total. Go marshaling zero used produces {"total":1073741824}; actual L1 usage returned exactly this shape. The missing field may be a zero omitted by SDK or absent in native response; current typed value alone cannot distinguish. Don't assert measured 0 without field/driver evidence. Preserve usage_status and explicit field coverage, consider actual raw presence at SDK boundary only if necessary. N6 storage_volume_state extension was true but dir driver state request returned Not supported; extension alone isn't guarantee of usable data. No physical quota claim.

### Managed snapshots and backups

N/archive_children.go readArchiveChild invokes GetInstanceSnapshot or GetInstanceBackup after exact Box identity. Validates generated native name, snapshot stateless, backup instance_only and not optimized, nonzero and matching native CreatedAt. Returns only created timestamp. C/archive_child_tools.go managed list joins D/OwnedArchiveChild (id/box_id/kind/name/created_at/requested_expires_at) with Available and root_filesystem_only. Add a typed observation object from already-read native child; preserve exact native identity, managed ID and requested expiry versus observed expiry. Do not bypass validation by matching a display label in raw InstanceFull arrays.

| Native response | Existing | Candidate |
|---|---|---|
| Snapshot.CreatedAt, ExpiresAt | ledger created_at and requested_expires_at | native_expires_at / observed expiry, verify separate from original request |
| Snapshot.Size | dropped; native -1 observed | optional size_bytes only when available, size_status; extension snapshot_disk_usage and backend support, negative sentinel is not a byte count |
| Snapshot.Architecture, Description, LastUsedAt, Stateful, Ephemeral | full raw only | safe selected metadata; description may be absent/empty, stateful false verified; last-used optional |
| Snapshot.Config/ExpandedConfig/Devices/Profiles | raw full detail only | do not add to ordinary managed summary |
| Backup.CreatedAt, ExpiresAt, InstanceOnly, OptimizedStorage | created verified; requested expiry; flags only validated | observed expiry and verified flags in managed row |
| Backup size, compression, RootOnly | not in api.InstanceBackup response | compression/coverage may be recorded requested policy or verified archive manifest, not claim native observed compression/size from GetInstanceBackup. Actual artifact size/digest only after export |

Real L1 snapshot and backup were created with explicit expiry and exact managed views read. Full detail with native snapshot config was 13,022 compact characters; managed snapshot/backup views 1,075/1,062. Both raw native expiry values matched requested expiry; snapshot size -1. These show useful expansion without exposing full configs. Empty managed archive rows currently omitted (omitempty) while full raw nil collections are null. Prefer explicit [] or a clear coverage/section status in requested list modes, retain unrelated fields absent in nonrequested views. No universal claim that absence/null proves no unmanaged child.

### Operations, execution output, logs and readiness

api.Operation fields ID, Class, Description, CreatedAt, UpdatedAt, Status, StatusCode, Resources, Metadata, MayCancel, Err, Location are native observations. Existing worker/recovery uses ID and status, action-specific proof (e.g. Exec exit/recorded output paths, image fingerprint); C/operation_get returns durable receipt/diagnostic/recovery/readiness/transfer progress, not live operation. Many action-specific native operations no longer exist at query time; synchronous volume/file/controller effects may have no native operation ID.

- P3 should consider a small opt-in evidence summary with source/time and verified native status code/class, action-specific safe values and observed native ID; differentiate original vs recovery and live vs historical. Don't add automatic native call to every operation_get poll. Native Err/Metadata/Resources may contain paths, internal references, migration secrets or untrusted text; keep typed classifications and authorized mapped resource IDs. MayCancel is not permission or guarantee of safe native cancel; no change to queued-only cancellation semantics.
- withResourceIDs in baseline C/mcp_ux.go already emits typed historical IDs on SUCCEEDED box_create, image publish/import, volume create/copy, snapshot/backup create, backup export/artifact begin. They are not current availability. Older L1 observed receipt may only show operation_id/box_uuid. P3 unify next_action argument completeness, resource references, optional include/both-stream, no new Tool. Current Exec next_action lacks mandatory stream (live witness again below).
- operation_output_get already returns format/text/fallback in baseline, original stream, raw byte offsets, ended/truncated, availability/unavailable_reason, exit_code/command_success. Source path live while exact Box exists vs separate private archive prefix after deletion; retention 7 days, 16 MiB live cap, 1 MiB archive cap; no assumed whole length. Add observed source (live native vs archived prefix), bytes_returned, explicit expiry derived from immutable recorded time, verified stream link(s) and available length only if known. An empty byte page, ended=true, truncated=true and unavailable are different. Preserve separate guest exit versus Operation status. Tail/both streams require bounded implementation and offset semantics; P3/P6.
- box_log_read already exposes mode/log_name/names, bytes, offsets, EOF, coverage, consistency LIVE_MAY_ROTATE, observed_at; exact GetInstance before/after. SDK log read returns io.ReadCloser not total length/time, list returns names. Do not infer size or stable pagination from stream; add source/explicit observed digest or tail coverage only if useful and bounded. Native console Args empty, no hidden metadata. Baseline outputEncoding returns exact valid UTF-8 text, else base64 with PAGE_NOT_VALID_UTF8 including split UTF-8 pages; keep raw-byte offsets and no lossy substitution. Older L1 only base64; exact baseline tests verified text behavior.
- box_wait_ready durable sample already has running/exec_ready/ipv4_assigned/ipv6_assigned, checked_at_ns, guest_exit, checks, started/deadline, ready and last error. Native ReadyObservation addresses (family/address/bridge) and Started are internal; optional authorized guest addresses/observed start source may be useful but do not claim reachability or current readiness from an old sample. Distinguish native LastUsedAt fallback from State.StartedAt. P5 reuse per-request observations without replacing lifecycle checks.

### File, artifact, network, host and mutation receipts: remaining coverage

| Tools | Current output / source | Useful incremental output / follow-up |
|---|---|---|
| box_file_list/read/search | SFTP GuestFileMetadata name/type/size/mode/mtime, bounded listing/lines/digest/search and Resource links, generic map schema for mode-dependent results | P5/P6 typed per-mode coverage, exact path/URI, byte counts, known mtime/mode, optional verified UID/GID if SFTP metadata supports it; no claim of whole hash when partial, no symlink traversal or unnecessary raw Sys object |
| box_file_apply, box_file_transfer | durable original receipt, batch item outcomes, transfer progress | P3/P6 explicit verified bytes/range/hash, partial item evidence, related target resource; do not imply atomic visibility or fsync |
| artifact_read/apply | ledger declared kind, size, sha256, verified prefix, sealed state, source refs; read range digest/offset/EOF, max byte/range caps | P6 provenance/format validation separate from seal, range links, typed text only for suitable content; no unverified archive parsing |
| port_forward_list/create/delete | durable claim and native_verified derived from exact device; receipt | typed forward_id, observed time/status, authorized endpoint; native_verified is not packet/LAN/public reachability. P3/P5 |
| box_peer_set, box_activity_get | scoped root grant/revoke receipts, activity ledger evidence, native_network audit | directional owned refs and bounded observation source/coverage, no raw ACL/lease/global inventory; explicit unknown/partial, P3/P5 |
| host_status | build/version/schema, native version, required extensions, selected storage and capacity/readiness/attention | safe feature availability for relevant optional APIs (instance_get_full, instances_state_os_info, snapshot_disk_usage, storage_volume_state/_total, storage_volume_full, logs); label unsupported/not observed/available, not actual backend acceptance. No raw Server.Environment/Config/credentials, host pid/certificate/addresses, global cluster names |
| box_create/clone/import/update/start/stop/delete/rebuild/exec, image_apply, volume_apply, box_snapshot_apply, box_backup_apply | common durable receipts + existing operation query and owned resource read paths | include typed affected resource ID, verified postcondition summary if already captured, reason/coverage; historical evidence not fresh observation, don't embed full native objects or add repeated native reads in mutation response. P3/P4/P7 |
| operation_list/get/output_get/cancel/recover | covered above; scoped receipt/page/recovery/stream | P3 resource links/filter/provenance and bounded include; no new native cancellation claims |

Together with box_list/get/log_read/wait_ready, image_list and volume_list covered above, all 37 Tools have an output disposition. Raw native server, operation, image, device, ACL and snapshot structs can expose internal or untrusted data. Default typed projections should include only owned data relevant to task; current raw detail remains explicit. Retain existing identity and token rechecks. Scope aggregation in P5 and operation composition in P3, rather than preassigning a universal serializer or refactor.

## Actual observations

### L1 runtime comparison (L, older build)

host_status 91761004c6cbee459918617b1ecf0675: version 1.0.0-dev.pr204-p4, commit e6da45b861c4ce2d17abcfcac594b57f9d620828, native Incus 7.6. All L1 samples below are older runtime, not exact baseline. Compact JSON character counts of returned connector objects; not network bytes, token costs or latency. No raw configs/log contents retained.

Existing stopped P4 Box read-only (4a4dcf14-2631-4fae-8158-ffd4f61ef8f0): box_list 338 chars, basic 781, full 7044, metrics 1007, snapshots/backups 781 each (no managed rows). Full fields included status_code=102, architecture=x86_64, description="", type=container, actual created_at/last_used_at; null arrays. Metrics PARTIAL, stopped root total 4294967296, no synthetic CPU. Catalog empty response 50 chars (catalog omitted), owned image 375 chars (available fingerprint/source artifact but no size/arch/times); detail same 375. Volume list initially [] (63 chars), artifact list 499 chars with sealed size/hash/provenance, operation_list three rows 1531 chars, log names 303 chars with observed_at and LIVE_MAY_ROTATE. These confirm source inventory; existing P4 resources left unchanged.

Created independent L1 Box pr208-p2-output-lab (8e091cfb-9cd4-4f1b-864f-0610c8f90306, 1 CPU/512 MiB/4 GiB, no internet, no autostart), from existing verified owned image without mutating it. Create original 4e9807afda6fbac8ea23ae2d585eba19 SUCCEEDED. Independent volume create original 42fca1275b5e1337f68e8017e4030026 SUCCEEDED, 1 GiB detached. Both tagged PR208-P2. The Box was actually Running and stopped after the test.

| Current output | Compact chars | Tracking / evidence |
|---|---:|---|
| Running basic | 777 | 55325a0f4ccc740361e6715ed075ac88 |
| Running full | 8066 (instance_full alone 7225) | 9340b9ba4710ea679141ac8b09c50765 |
| Six fields selected from same full object (description, architecture, created_at, last_used_at, status_code, type) | 173 (section only) | same full sample; not an implemented summary result |
| Running metrics | 1648 | 212b6c64c58f57698cccd4fbe6b77dd4 |
| Volume detail | 308 | 63791d642e5b4a7d2a99324dadcfa489 |
| Volume attachments | 308 | ff11ab34fd699d9178feda35c7ce5f95 |
| Volume usage | 339 | bfc2a1cc3b74de2510b43dbc27934e3b |
| Managed snapshot view after creation | 1075 | c66d5b17389c555ce5845a918d080da7 |
| Managed backup view after creation | 1062 | c7bb200c43eae84cab3edc99004096f2 |
| Full detail with one snapshot and backup | 13022 | aa4523fc253f963e9fdb8742209da40f |

Running sample: native state Running, status_code 103, guest_ready null (no guest-originated readiness), os_info null, CPU cumulative 1346289000 ns and allocated 1000000000 ns/sec, memory 29790208 of 536870912, swap usage 0, processes 12, eth0/lo counters, root total 4294967296. No derived rate, no fake OS, no proof of readiness. Distinct reads are not atomic; exact values can change. 173-char selected section is about 2.4% of 7225-char raw full section; not a promise of whole response reduction. Volume usage total 1073741824, used omitted and usage_status native_reported. Actual mount/physical quota enforcement not inferred.

Exec e570f99dc12768963a63ae90e6fd8b46 returned Operation SUCCEEDED with guest exit 7, guest_outcome EXIT_NONZERO; stdout 8 bytes text, stderr 2 bytes invalid UTF-8 (base64 /wE=), both available/ended, truncated=false, command_success=false. Output tracking bc2bdac04fdfadd8493935c1f707085f and 1a7aaf990156c58cf388489dee0d7bba. Diagnostic and recovery still gave READ_OUTPUT without stream. This is actual live witness, not baseline text mode (older connector lacks it). Stop original 609b86c2fa6986331a3ab6b8d66bd671 SUCCEEDED. Snapshot original 6dcc53ac8b5a6164647504500350d69d and backup original fe90b4e55c5025c4105bb9e9af947ef8 both SUCCEEDED. Both explicitly requested 2026-12-02T03:45:00Z and native full read confirmed exact expiry. Snapshot size=-1, stateful=false, description=""; backup flags instance_only=true, optimized_storage=false. Managed view exposes requested expiry and available, not native observed expiry or flags. Independent L1 Box left stopped with short expiry children; volume detached and retained for P3/P4. No other existing resources modified.

### Native independent output readback (N6)

Reused P1 nested Incus 6.0 lab 35d0cd35-c105-4e4b-84e0-9199c2430bd2; read only existing p1-stopped, p1-sdk-expiry, p1-gzip, two published images and p1-volume. Operation 2f477d685e70305cdf4fda27ea626b14 guest exit 0, full stdout read. Native 6.0 below BoxWeave minimum; use this as independent field/absence evidence, not product contract acceptance. Compact UTF-8 JSON of parsed native metadata vs selected subset (not HTTP wire):
| Native object | Full bytes | Selected bytes | Findings |
|---|---:|---:|---|
| Instance | 2599 | 182 | stopped status 102, architecture, description, created_at, last_used_at=1970 epoch (never started) |
| InstanceFull | 5097 | 38 (status/code only) | full state, backups, snapshots |
| Snapshot | 2140 | 171 | expiry observed, size=-1, stateful=false, last_used_at=year 0001; description absent in 6.0 |
| Backup | 137 | 120 | expiry, flags |
| Two images | 523 / 511 | 243 each | size 185498204 / 185499305, expiry, arch, private, created/uploaded, last_used_at year 0001 |
| Volume | 628 | 108 | description empty, created_at, filesystem/custom |
| Volume state | unavailable | — | Not supported despite storage_volume_state=true |

Pinned SDK identifies snapshot size extension as snapshot_disk_usage (not the experimental snapshot_size string queried in N6; no claim of that extension check). Source type docs identify storage_volume_state_total and instances_state_os_info. Native 6.0's os_info/storage_volume_full not supported in sampled extension list; actual support on exact 7.7 server needs targeted testing, not guessed from SDK version.

## Exact baseline Go verification

Source inventory operations 2fd0876425717b8c223bae2a5524bda8 and ffbbf1a08608458e09abdc8e6e54d75a, guest exit 0, pinned SDK types and production projections verified. Baseline regressions ran on P0 lab 08e95578-f550-4f7a-be7e-4d0041eb720b, original b6cfbf3deff9a6f5e474fe4f1310e5b2 guest exit 0, full logs retrieved. 21 top-level tests passed:
- Control 9: TestS4CDetailOptInWireShape, TestBoxMetricsStoppedAndRunning, TestExecArchiveCapacityRefusesCaptureWithoutLosingExitIdentity, TestExecArchiveMissingDeletedBoxIsStructuredAndForeignScopeDenied, TestExecArchiveSurvivesDeletedBoxAndExpiresOverRealMCP, TestP3ReadPageAndPreviewCoverage, TestMCPUXResourceIDs, TestMCPUXOutputLossless, TestN3NetworkNativeAuditTypedScopeAndNoAdoption.
- Native 8: TestS4CExactFullInstanceObservation, TestS4CFullReadFailsClosedWithoutExtensionAndOnNativeError, TestExactBoxLogPages, TestExactBoxLogRejectsInvalidOrReplaced, TestS2NativeGuestReadinessOnlyGuestDeclaredAndCurrent, TestP1DirectoryCoverage, TestP1DigestCoverage, TestS4CReadinessNativeAddressAndExitProof.
- State 4: TestActivityIssuesSameTimestampKeysetAndScope, TestOwnedImageAliasAndRecovery, TestS4CReadinessAdmissionFenceReplayRecovery, TestP3VolumeLedgerLifecycleAndRecovery.

Two additional P2 exploratory tests passed (23 top-level total), retained source [P2 probes](MCP_CAPABILITY_COMPOSITION_P2_PROBES.md), commit 7053b2a408b835b8c7a5418fbbfce30566ac1131. They are temporary source-grounded prototypes, not installed product changes.

1. TestPR208P2Projection operation 2de6a2375a2dd3564d1a4bcc2c42ccb4 exit 0: invokes actual nativeFullJSON and boxMetrics with real pinned SDK InstanceFull types, compares five-field typed summary. Synthetic full 25,642 bytes, summary 116, metrics 11,541 (65 interfaces with 64 bounded). Confirms exact Go serialization of 9007199254740993, unknown time normalization in prototype, explicit empty description, no synthetic secret/config in summary, no host PID/interface names or MAC in metrics (interface keys retained, host-side names not), truncated flag, stopped/nil state coverage. Actual upstream zero Used serializes as {"total":1073741824}. Synthetic size is deliberately stress case, not normal production response.
2. TestPR208P2OptionalWire operation eb014df7c90e47566b65177b8cb2086c exit 0: uses actual addStrictTool, official MCP in-memory server/client, typed optional summary. SDK structured output 162 bytes without summary, 271 with summary and explicit null LastUsedAt. Temporary test-only tool p2_probe is not a product Tool. Verifies schema compatibility/optional shape, not a new native endpoint. First combined probe argv was refused INVALID_INPUT; shorter separate valid test operations succeeded. No refusal treated as test pass.

## Handoff and limits

P2 research sufficient to start P3. High-priority low-read-cost metadata projections, per-field unknown/zero handling and observed-vs-requested distinctions are recorded above. Actual typed projection code should be grouped with P1 input/readback, P3 receipts, P5 includes/coverage, P6 file transfer and P7 reuse as appropriate after P8. Full exact-baseline installed native end-to-end behavior, all backend-specific metrics, optional live native operation observations, aggregate payload/latency and snapshot actual measured size remain unproven, not marked PASS. No product code modified; temporary tests and prototypes retained as research docs. No routine CI dispatched or awaited. No additional process constraints.
