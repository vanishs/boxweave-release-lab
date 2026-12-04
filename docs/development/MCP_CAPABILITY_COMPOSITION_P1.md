# P1 — Existing SDK input capability exposure

Status: **P1 research complete at input feasibility and design scope**; not implementation or product acceptance. Baseline 2d2def562a14b5710a69a9f3338b2aeb696dd485, Go 1.26.10, Incus SDK v7.7.0, MCP Go SDK v1.8.0. [P0 actual schema and tool matrix](MCP_CAPABILITY_COMPOSITION_P0.md), [exploratory Go probes](MCP_CAPABILITY_COMPOSITION_P1_PROBES.md). No additional tool names. No routine CI.

## Results and priority

The greatest low-effort gains are typed metadata, resource tuning, and configurable graceful stop. A native field is not automatically a viable MCP input: there must be a coherent durable intent and verification path. A simple field should not become a new general configuration framework. Proposed public names and limits below are research recommendations, not fixed implementation instructions.

| Proposal | Recommendation | Evidence / expected implementation effort |
|---|---|---|
| Box description on create, clone, import, update | High priority; pointer string on shared create/update inputs, explicit empty clears | Actual SDK update/clear verified on native 6.0; Go schema and canonical intent prototype pass; C/N/D/recovery edits, small–medium |
| Graceful stop timeout_seconds | High priority; optional positive seconds; omission stays 30 | Pinned native server proves meaning; schema prototype pass; live positive stop not verified; small–medium |
| Ordinary CPU allowance/priority, process limit, memory enforcement/swap | Prioritize selected useful typed fields, not raw config | Actual native stopped config readback and pinned validator; runtime enforcement still untested; medium |
| Boot order/delay | Optional useful extension for multi-Box setups, not mandatory | Native config readback; actual daemon restart sequencing untested; small–medium |
| Image publish description, expires_at, compression_algorithm | High priority for private owned publish; do not equate JSON publication with upload/import | Real native 6.0 API metadata/expiry/gzip accepted; v7.7 server/client confirms JSON path; import needs separate handling |
| Volume description | High priority for create/copy, consider existing apply metadata update mode | Actual SDK create/read/clear accepted; new typed intent and readback, small–medium |
| Volume readonly attach | Useful, keep single attachment initially | Actual SDK device config accepted, not actual mount read-only proof; ledger/device verification and lifecycle work, medium; P4 |
| File create direct UTF-8 text | High priority, control-only conversion into existing bytes path | Source mapping and existing file intent tests; P6 full workflow; small |
| Snapshot/backup expiry | Already exposed; no duplicate option | Actual stopped native snapshot/backup expiry readback; expiry update would be a new mode/method |
| Backup compression beyond gzip, volume snapshots, restart | Conditional, not plain field exposure | Portable format/parser, resource lifecycle and positive native proof needed; P4/P6 |
| Interactive Exec, arbitrary config/source/profile/device, native force/stateful/ephemeral, remote targets | Deprioritize | Changes durable semantics, data scope or ownership; no simple safe value to expose |

Evidence codes: S = BoxWeave Go source at baseline; U = pinned upstream SDK/server source; G = focused exact baseline Go tests; P = exploratory Go schema/intent prototype; N6 = real disposable Incus 6.0 independent native API; no N7 installed candidate acceptance claimed. All rankings are subject to P8 synthesis.

## Actual field inventory and mapping

### Shared Box creation/update

C = internal/control, N = internal/native, D = internal/state. The existing createBoxInput embeds InstanceOptions and is embedded by cloneBoxInput/importBoxInput; createEnvironmentBox applies defaults CPU 1, memory 1024 MiB, root disk 10 GiB, start true, internet true for ordinary create and false for clone/import. Current bounds: CPU 1–64, memory 128–262144 MiB, disk 2–2048 GiB. The 13 existing typed dotted options are not new work. Omitted boot.autostart becomes true for final Create; explicit false preserved; Update does not materialize defaults. Current native quarantine forces Start=false, Internet=false, boot.autostart=false before scoped identity/NIC commit. Preserve actual final requested shape. Current nested permission and typed option checks are already implemented; do not reopen raw security settings as general inputs.

| Pinned request field | Current mapping | Proposed disposition |
|---|---|---|
| InstancesPost.Name, Type, InstanceType | managed name, container; legacy InstanceType not needed | existing; no VM/legacy type mapping |
| InstancesPost.Start | MCP start expressed as scoped create then separately verified start | preserve, do not pass native Start=true to quarantined create |
| InstancePut.Description | unused | optional description across create/clone/import/update; pointer differentiates clear from omission |
| InstancePut.Architecture | selected by resolved image/server | output first; arbitrary architecture not useful without image/host support |
| InstancePut.Config | typed resource/security keys, owned markers, NIC policy | selected ordinary keys below; not arbitrary map |
| InstancePut.Devices, Profiles | owned root/NIC, default profile, managed forward/volume paths | explicit related workflow modes only; no raw devices or profiles |
| InstancePut.Ephemeral | false | not compatible with durable independent Box lifecycle as simple option |
| InstancePut.Restore, DiskOnly, Stateful | archive snapshot restore with disk_only true; other lifecycle paths fixed | keep typed archive mode; stateful restore needs independent evidence |
| InstanceSource.Type, Alias, Fingerprint, Server, Protocol, BaseImage | resolved allowed local/catalog or independently owned image; clone/import publishes private intermediate image | preserve explicit image/image_id semantics |
| InstanceSource.Properties, Certificate, Secret, Project, Mode, Operation, Websockets, Source, Live, InstanceOnly, Refresh, RefreshExcludeOlder, AllowInconsistent | not caller inputs | alternative source/migration/refresh semantics, not same-call expansion |
| InstanceRebuildPost.Source | existing pinned alias/image_id | already mapped; no general source struct |

Description path: C/createBoxInput and updateBoxInput → createEnvironmentBox → admitScopedCreate → D/ScopedCreateIntent → N/InstanceAction → InstancesPost.InstancePut.Description. Update C/box_tools.go → native.InstanceChanges → safeJSON durable intent/replay → N/UpdateBox (existing InstancePut, same ETag) → InstanceChangesMatch. Add actual observed description to BoxState or a narrowly typed readback shared with exactCreateNativeShape and recovery/service.go; do not claim verification based only on dispatch success. Scoped create's canonical intent parser in D/network_scoped_create.go and root verification/recovery must understand the new field; adding the MCP field alone is insufficient. Check canonicalization and original input preservation; an optional field need not introduce a new table or general schema migration. Description max size is a product choice, not a new mandatory gate. Existing safeJSON has 4096-byte budget; 512 repeated '<' bytes encoded in one representative create intent as 3293 bytes, not proof all combinations fit. Validate actual encoded payload, bound arbitrary metadata and retain explicit empty. Do not copy old description on clone/import unless explicitly requested.

### Resource config candidates

Pinned upstream v7.7.0 internal/instance/config.go directly confirms these keys/validators; they use InstancePut.Config, not new SDK methods. N6 stopped readback on a disposable fixture confirmed seven exact values below. Unit and presence handling should follow existing typed options without turning every Incus key into a public field.

| Key | Upstream type / candidate | N6 readback | Notes |
|---|---|---|---|
| limits.cpu.allowance | validated percent or quota syntax; start with percent-oriented typed option | 50% | CPU quota vs count; do not promise exact performance |
| limits.cpu.priority | IsPriority | 5 | relative scheduling weight, not reserved CPU |
| limits.processes | optional int64 | 128 | process count; clarify unlimited/reset, avoid accidental 0 |
| limits.memory.enforce | soft/hard | hard | existing memory size; soft can exceed configured size |
| limits.memory.swap | bool or size in 7.7 | false | bool initially or explicitly typed size later; runtime depends on host/cgroup |
| boot.autostart.delay | optional int64 | 5 | seconds; affects daemon-managed boot, not wait_ready |
| boot.autostart.priority | optional int64 | 10 | order; distinct from startup readiness |
| boot.stop.priority, boot.host_shutdown_timeout | optional int64 | not tested | low priority, daemon shutdown behavior |
| limits.disk.priority, limits.memory.swap.priority | IsPriority | not tested | compare actual driver/cgroup capability before promising |
| disk device limits.read/write/max and I/O modes | device config, not InstancePut.Config generic fields | not tested | defer detailed pool/driver and unit research to P4/P7; not a host-path option |

Keep nil/false/0/clear distinctions and native effective readback. Existing config map clone/ETag update path is sufficient for selected ordinary fields; do not assume live-update support because stopped PUT accepted. Resource config stored/read back is not proof of enforced throttling or quota. Use P7 for reusing observation without extra calls.

### Lifecycle and Exec

Pinned api.InstanceStatePut = Action, Timeout int, Force, Stateful. N/SetPower currently accepts start/stop, makes two exact reads close to dispatch, checks start NIC policy, calls UpdateInstanceState with Timeout=30, and returns original native ID; C/operateBoxPower verifies lifecycle pin, target state, and rechecks pin. Source of truth for timeout is pinned incusd/cmd/instance_state.go (actual repo path cmd/incusd/instance_state.go): default missing timeout -1, negative converted to 600 sec, zero or Force becomes immediate forced stop, positive seconds call Shutdown(timeout); Start ignores timeout; Restart uses Restart(timeout). This is not MCP poll wait_ms, operation worker deadline, or Exec timeout_ms. Recommend positive graceful timeout_seconds on box_stop only, omission 30; choose a sensible upper bound from actual worker budget and native behavior during implementation. Do not accidentally map omitted pointer to zero. C/operateBoxInput is shared by start/stop/delete, so a stop-specific input and one shared internal intent builder avoids exposing unused timeout on delete/start. Persist timeout in both replay and admission, use optional omitempty for omitted historical intent, and keep internal root lifecycle stops/deletion cleanup on their own explicit policy. Native effect and original operation verification remain existing semantics. Explicit 0 is not graceful and negative is not unlimited in the pinned server; do not expose these as innocuous defaults.

Restart is technically an existing SDK action but current box_start no-ops if already Running. A new action/mode within an existing tool must not treat Running→Running as sufficient proof of restart; record actual native operation and verify lifecycle, handle stop succeeded/start failed if composition uses two effects. Freeze/unfreeze/stateful/force need separate product value/evidence, not general Action string. N6 start failed on nested ID mapping/cgroup BPF delegation, so native restart/positive stop were not executed. The source result is reliable for design; runtime lifecycle acceptance remains P4/C.

api.InstanceExecPost currently maps Command, Cwd, User, Group, Environment, RecordOutput=true, WaitForWS=false, Interactive=false; timeout_ms is a BoxWeave guest command wrapper, not native state timeout. Width, Height, Interactive, WaitForWS and disabling RecordOutput require a different stream/exit/recovery model. InstanceExecArgs Stdin, Stdout, Stderr, Control, DataDone/DataErr are not current recorded-output path. No major simple missing parameter. Keep existing validation, typed uid/gid/cwd and byte bounds. Exec output/next_action usability belongs P3, not raw websocket exposure.

### Image, snapshot and backup

| Method/request fields | Existing path | Proposal / reason |
|---|---|---|
| CreateImage JSON publish: ImagePut.Properties, ExpiresAt; ImagesPost.CompressionAlgorithm | stopped exact owned instance/snapshot; private marker; default compression | typed description property, RFC3339 expiry, selected compression only after actual support; protect mandatory publication marker; N6 expiry/description/gzip passed |
| ImagePut.Public, AutoUpdate, Profiles; ImagesPost.Filename, Format, Aliases | private owned publication, managed alias; profile/format controlled | no public publication, automatic external refresh or arbitrary profiles; filename/format not needed for normal local publish; native aliases are not controller aliases |
| ImagesPost.Source (embedded ImageSource plus Mode, Type, URL, Name, Fingerprint, Secret, Project) | instance/snapshot source derived from ledger | keep private exact source, no raw URL/project/credentials |
| CreateImage with ImageCreateArgs (MetaFile/Name, RootfsFile/Name, ProgressHandler, Type) | portable backup root image upload | metadata and format must be constructed inside portable projector; see important distinction below |
| GetImageFile ImageFileRequest (writers, progress, canceler, delta, max unpacked size) | not current local export | P4/P6; internal transfer controls, not literal caller callbacks or paths |
| InstanceSnapshotsPost.Name, ExpiresAt, Stateful | generated native name, display name already accepted, expiry already normalized, false stateful | no duplicate input; updating expiry uses new UpdateInstanceSnapshot(InstanceSnapshotPut.ExpiresAt, ETag) mode if retention benefit |
| InstanceBackupsPost.Name, ExpiresAt, InstanceOnly, RootOnly, OptimizedStorage, CompressionAlgorithm, Target | display name + expiry already accepted; true/true/false/gzip; nil external target | gzip stays portable baseline; more algorithms need parser/format changes; data coverage/restore semantics P4/P6; Target carries external S3 credentials, not a simple owned archive field |
| GetInstanceBackupFile BackupFileRequest writer, progress, canceler | controller writes private artifact and verifies | internal progress/cancellation design P6, not raw writer or target URL |

Critical distinction found in pinned client/incus_images.go CreateImage: args==nil sends full ImagesPost JSON. For args!=nil (unified octet stream or multipart upload) SDK forwards selected headers: public, filename, properties, profiles, aliases; **ExpiresAt is not sent by that upload path, nor does CompressionAlgorithm recompress the uploaded bytes**. Even though it checks image_compression_algorithm before branching, setting that field is not enough. In pinned cmd/incusd/images.go publication calls c.Export with req.Properties and req.ExpiresAt; uploaded archive expiry comes from image metadata. Therefore implement description/expiry first for publication, and separately carry expiry through portable projector metadata or verified owned UpdateImage where necessary; do not advertise identical support on import until proven. Image publication ID remains independent of fingerprint; use explicit allowlisted user metadata not unrestricted property map. Expiry can auto-delete native image, so read/ledger availability and recovery must describe it accurately; cannot claim owned bytes persist indefinitely.

Snapshot/backup expiration already parsed/normalized in C/archive_child_tools and D/ArchiveChildIntent. Current backup importer uses gzip.NewReader and gzip writer, so changing compression is not simply passing a string: test export/portable projection/import roundtrip and reject wrong format explicitly. Native 6.0 backup test had no dependent volumes, instance_only true and gzip; does not prove newer root_only flag behavior or BoxWeave portability. Pinned SDK extension backup_compression_algorithm, image_compression_algorithm, snapshot_expiry_creation, container_backup; verify actual server extension/field semantics where used.

### Volume and file inputs

N/volumes.go creates custom filesystem only, storage identity marker and size; CopyVolume clones selected safe config into independent target and deliberately sets VolumeOnly true. StorageVolumesPost includes Name, Type, Source, ContentType, StorageVolumePut.Config/Description/Restore. Use typed description (create/copy; optional metadata mode if useful); preserve marker, size, content type and source independence. Copy currently fixes description to 'BoxWeave independent filesystem volume'; explicit new description should replace only that field and be verified. StorageVolumeSource includes Name/Type/Pool/Certificate/Mode/Operation/Websockets/VolumeOnly/Refresh/RefreshExcludeOlder/Project/Location/Backup; native target and pool remain derived. SDK StoragePoolVolumeCopyArgs Name, Mode, VolumeOnly, Refresh, RefreshExcludeOlder: current fresh copy should not silently become refresh/overwrite. Refresh and snapshot copying modify destination/history semantics; volume snapshots need IDs/claims/recovery and P4 analysis. No cross-project source, host paths, block devices, or backup URL as raw fields.

Readonly attach can be represented by a typed bool and native disk device readonly=true. N6 verified device config accepted; no actual read-only mount proof due nested start failure. Existing native/state VolumeAttachment has BoxID/Name/Path, volumeDisk creates exact device map, volumeAttachmentMatches compares UsedBy and device; Prepare/Change/VerifyVolumeAttachment and recovery all use those values. Add access mode to intent/ledger/expected exact device, test detach and recovery; keep one attachment initially, multiple readers is a separate ledger policy decision. Do not confuse readonly attachment with immutable volume or read-only host filesystem.

File creation is SFTP, not Incus CreateInstanceFile. C/file_tools/file_apply_workflow decode strict base64 and bound total bytes; state file creation intent records expected digest and exact owned path. Direct content_text pointer can convert UTF-8 to the same byte path; mutually exclusive content representations (explicit empty is valid), use byte rather than rune bound and same digest/replay semantics. P6 to test single/batch, UTF-8 and equivalent payload replay. Existing SFTP OpenFile(O_WRONLY|O_CREATE|O_EXCL) does not accept mode at create; pkg/sftp v1.13.13 File.Chmod and File.Chown exist as handle methods; client path-based Chmod/Chown/Chtimes also exist. Research handle-based metadata immediately after exclusive open, verification by readback and uncertain partial metadata effects, not a path-following generic chmod. Start with useful ordinary file permission bits only if actual SFTP server supports/handles them; no arbitrary ownership/security escalation or replace/delete. Existing regular file native CreateInstanceFile args Content/UID/GID/Mode/Type/WriteMode do not map directly to the current SFTP implementation. File transfer/artifact internal staging handles size/offset/hash already; P6 for negotiate/progress/format, no literal native callback or cancellation object.

### Remaining 37-tool coverage

The following closes the input survey for tools not discussed as direct mutation request fields. Existing SDK GET methods typically take only names/project-scoped handles; public input expansion here is chiefly controller query ergonomics or orchestration, not unexposed native request fields.

| Existing tools | Input disposition |
|---|---|
| box_list, box_get | GetInstance/GetInstanceFull/GetInstanceSnapshot/GetInstanceBackup fixed exact names; selection, filters, include, page modes P2/P5; new GetInstancesWithFilter has api_filtering, not a drop-in for ownership |
| image_list, volume_list | GetImages/GetImage/GetImageAliases/GetStoragePoolVolume/GetStoragePoolVolumeState; current mode/id/page; typed filter/include P2/P5 rather than caller SDK pool/project |
| box_log_read | GetInstanceLogfiles, GetInstanceLogfile, GetInstanceConsoleLog(empty Args); no extra console options; head/tail P2/P5 |
| box_delete | DeleteInstance(name) no extra request struct; dependent cleanup/retention plan P3/P4; no broad delete flag |
| box_wait_ready | existing fixed ExecInstance/GetInstance observation; checks/timeout already typed; composition P4/P5 |
| box_peer_set | internal dedicated scoped GetNetworkACL/UpdateNetworkACL(NetworkACLPut description/egress/ingress/config) and policy compiler; caller source/target/allow sufficient, not generic ACL DSL |
| port_forward_create/delete/list | existing managed proxy device merge via UpdateInstance ETag; protocol/port/bind/exposure inputs; no arbitrary endpoint/device settings; list filter/navigation P5/P7 |
| box_file_list/read/search | bounded SFTP path/URI, range and query; no hidden SDK request metadata, typed selectors P5/P6 |
| box_file_transfer, artifact_apply, artifact_read | state/stage and SFTP, current inputs hash/offset/mode; composition/format/size negotiation P4/P6 |
| operation_get/list/output_get/cancel/recover, box_activity_get | mostly ledger and typed recovery; stream/offset/format already present, no general native operation controls; filter/continuity/aggregation P3/P5; cancel is currently queued-only |
| host_status | empty input, safe capability sections P2/P5 |

Together with box_create/update/clone/import/start/stop/exec/rebuild, image_apply, box_snapshot_apply, box_backup_apply, volume_apply and box_file_apply sections above, all 37 tools have an input disposition.

## Actual experiments and receipts

### Baseline Go regression (G)

Reused dedicated P0 Box 08e95578-f550-4f7a-be7e-4d0041eb720b, HEAD 2d2def5. Operation 00029f8ea3c609673df4aeddf55c0f33, guest exit 0 and full stdout read. 18 top-level tests passed across three packages:
- Native 10: TestBackupRootImageProjection, TestPortableImageArtifactProjection, TestEnvironmentPinnedChoice, TestEnvironmentRebuildPolicyDigest, TestExecInputByteBounds, TestBH019DottedOptionAdmissionFailsClosed, TestBH019PresenceAndNoRawPassthrough, TestBH019BPFDependenciesAndProjectGate, TestBH019AllowlistedLowlevelOnly, TestPR178CreateAutostartDefaultPreservesExplicitChoice.
- Control 2: TestP3BatchAggregateAndIntent, TestMCPUXExecBoundsAndRedaction (expected rejected input errors).
- State 6: TestOwnedImageAliasAndRecovery, TestS3FileCreateAtomicTerminalAndOriginalIdempotency, TestPR178ScopedCreateAtomicACLExchange, TestP1ScopedCreateCompletedRecoveryAtomic, TestAdmissionIdempotencyAndRevocation, TestP3VolumeLedgerLifecycleAndRecovery.

### Go presence prototype (P)

Operation 7bea9ac3122e4aaf5ccd9678bdf1bfd2, guest exit 0, TestPR208P1Presence passed (19 total top-level tests including this prototype). Source retained in [P1 probes](MCP_CAPABILITY_COMPOSITION_P1_PROBES.md). Embedded current actual createBoxInput/updateBoxInput/operateBoxInput and actual D/ScopedCreateIntent / native.InstanceChanges, using same jsonschema.ForType and safeJSON. Tested optional pointer description and timeout_seconds schema properties plus original idempotency key; nil versus empty versus explicit zero; omitted new fields keep old canonical serialized bytes; explicit empty distinct and roundtrips; 512 '<' test serialized 3293 bytes. Raw JSON unmarshal treats null as nil; actual MCP schema null validation not tested by this prototype. Existing production schema and store replay tests pass, but this is not a modified candidate MCP handler/admission test. Product code unchanged. Use this result to avoid unnecessary schema redesign, not to skip real C-phase verification.

### Independent native lab (N6) and pinned Go SDK

L0 created dedicated pr208-p1-native-input-lab UUID 35d0cd35-c105-4e4b-84e0-9199c2430bd2, Create original 91cb5ffb91174949ddf0bcd7f4d43565 SUCCEEDED; 2 CPU, 3072 MiB, 15 GiB, nesting=true, internet=true, autostart=false. Ubuntu 24.04.5 apt installed Incus 6.0.0-1ubuntu0.3; incus admin init --minimal succeeded (0821218fa2cba8a9ecdb3bb400e5c623 exit 0). Native server/client both 6.0.0, **below BoxWeave 7.5 minimum**. Native 6 lab is independent API evidence, not installed BoxWeave acceptance. Existing #204 labs unchanged.

Created inner p1-guest from images:ubuntu/24.04 (fe9a38cec1f84799b4b5539bb2f102c8 exit 0). Built standalone Go probe in actual pinned baseline module with CGO_ENABLED=0, 22,101,559 bytes, SHA256 2e227245dfd0f875d51bcfc9eb46a5cb32a7742110d9f02d544f2fd5fdadc544. Build ff29ac1b6922679d80a55b0194dbe392 exit 0. Real BoxWeave file_transfer copy original fa2b4825ab8d01e846e23164de0fabd1 SUCCEEDED; destination SHA verified before running. The probe uses pinned SDK 7.7.0 against the actual nested native 6.0 daemon, not a fake. Exec 421f503ac7a391ef664db27a85be45e4 exit 0; inspect individual outcomes, not only exit code:

| Case | Observed |
|---|---|
| UpdateInstance description set and clear, exact UUID comparison | PASS |
| CreateStoragePoolVolume description, GetStoragePoolVolume, ETag update/clear/readback | PASS |
| UpdateInstance readonly disk device and readback | PASS config only |
| Start inner p1-guest | FAIL forkstart, native LXC logs newuidmap mapping denied and cgroup2 BPF denied |
| Restart and stop(timeout 5) | NOT RUN after start failed |
| Initial detach/snapshot/image tests on same previously failed-start instance | FAIL busy stop/freezing/cannot export running instance; not API incompatibility proof |

No host isolation settings changed to repair this. Separate stopped fixture p1-stopped created, CLI image publication succeeded with description and private flag. CLI snapshot command used unsupported -c flag; corrected with direct local native JSON request. Original 43333e5b7f357ae912fc645af9ac19e3 exit 0 with expected error in stderr; not an overall pass. Independent raw API retest original 2d0acbd1ba4a55098d888dc3f4be28e9 guest exit 0, stdout:
- Snapshot POST with stateful=false and expires_at: expected and observed 2026-12-01T05:37:26Z.
- Image publication POST JSON source=instance, properties description, public=false, compression_algorithm=gzip, expires_at: same expected and observed expiry, description P1 explicit expiry, public false.
- UpdateInstance PUT with ETag: read back limits.cpu.allowance=50%, limits.cpu.priority=5, limits.processes=128, limits.memory.enforce=hard, limits.memory.swap=false, boot.autostart.delay=5, boot.autostart.priority=10.
- Backup POST instance_only=true, optimized_storage=false, compression_algorithm=gzip, expires_at: returned expected expiry, instance_only true, optimized_storage false.
These are genuine native API readbacks; not runtime enforcement, product-owned ledger integration, or 7.7 server proof.

P1 source checks: corrected source index 21c8dbc589c82937d1d0626910f33475 (first shell brace expansion failed, no results used); pinned SDK field extraction e61a5c9f24f5c06484afc92ca871b7f6; config mapping dd4702f62f189243c882ab04fc77b9a7; timeout/client/parser anchors 839b94982a682a18444acc265fb35253; SFTP source e2ea1a0a2cbe8076263b8559c725d24c; all guest exit 0. An initial overlong probe argv was refused, corrected by smaller valid source; no native probe executed by the refused call. Research source retained in doc rather than product Go changes.

## Handoff

P1 is complete as comparative research and exploratory testing. Candidate implementation and exact-baseline installed native acceptance are not claimed. Positive stop/restart runtime, actual mounted readonly, live resource enforcement, newer native extension behavior, snapshot update and alternative portable compression remain targeted questions for P4/P6/P7 or C validation. The 6.0 nested startup issue is a concrete lab limitation, not a new development restriction. Keep the existing two independent labs available; they have no automatic start. No CI manually dispatched or awaited. No product source modified or committed; temporary Go tests are lab-only and documented. Next P2: use actual discovery and current returned projections to compare native output fields and select high-value additions.
