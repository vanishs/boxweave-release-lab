# Native file compatibility follow-up

Base: RC16 / 086d650d4c9f9d6c8d36b3dde5779ee276100944. Owner reported STOPPED list/read refusal on Incus 7.7/Btrfs after an upgrade from 7.6.

## Evidence and scope
- Authenticated RC16 host status reported Incus 7.7, Btrfs default pool, ready controller. Disposable rc16-smoke remained Stopped. Native instance had one owned root disk and NIC.
- Running file list/read succeeded; the same stopped file and unrelated /etc/hostname, stat and list returned SAFE_NATIVE_PREFLIGHT_DENIED. Search returned incomplete directory_unavailable.
- Owner independently ran read-only Incus CLI as the restricted boxweave OS user: file list rc16-smoke/var/tmp succeeded, file pull returned RC16_INCUS77_OFFLINE_OK, and instance stayed STOPPED. This establishes native list/read, not installed candidate write/transfer or all driver/version combinations.
- Original PR #202 restricted installed witness covered 7.7/dir. Do not reinterpret that historical evidence as a permanent version/driver requirement.

## Implemented candidate
Use the shared CompatibleIncusVersion baseline (7.5+) and observed exact ready root pool with nonempty driver. Actual bounded, confined native SFTP admission remains required. Compare observed server version and pool driver across session rechecks as well as power/start/pool. No new endpoint, permission, schema or tool. Maintain rootfs-only ordinary container checks, identity, project confinement, original mutation claims, exclusive create and existing unsupported unsafe replacement/deletion.

## Related restrictions review and next acceptance
- Patch/minor versions and storage driver allowlists: same hard-coded predicate covered by this change. Unit eligibility is not native certification.
- Additional disks, custom raw.lxc, saved state, ephemeral instances, privileged instances and non-NIC devices: retain for now; stopped runtime mounts may differ from rootfs and isolation/semantics require separate investigation. Do not broaden from one rootfs witness.
- File payload, scan/depth, wire/time budgets: retain explicit bounded coverage and transfer workflows; assess measured usability rather than abolishing bounds. A search incomplete result must not imply absence. Generic native error labels should expose safe actionable reason where possible; separate follow-up.
- Storage quota verification: do not infer enforcement from a successful file read; not a compatibility whitelist for these operations.
- Historical purge 1 MiB receipt bound (#206) and noisy maintenance preview (#205) are separate deferred defects; do not combine destructive maintenance changes with this file candidate.

Acceptance before merge: run focused/full regression and actual restricted installed tests on 7.7/Btrfs (never-started and stopped-again list/stat/read/search, exclusive write with collision and readback, copy/transfer, power/ownership rechecks) and retain 7.7/dir regression. Exercise available supported 7.6 and patch-version candidates without asserting untested backend support. Keep unrelated drivers as eligible for native attempt, not certified. If a native operation fails, preserve original evidence and diagnose the specific backend; no implicit Box start, privilege change or host storage migration.

## Cross-product compatibility audit (follow-up)

The owner clarified that compatibility should not be restricted solely because the exact environment has not appeared in the test matrix. AGENTS.md and QUALITY_GATES.md now distinguish ordinary native eligibility from acceptance evidence. The current product boundary is aligned with the stopped-file candidate.

Source review covered native status, storage, image selection, profile and project capabilities, instance options, forwarding, Exec and file workflows; installer existing-daemon discovery, package metadata, scoped native preparation, fresh IPv4, upgrade and maintenance observation. Findings:

| Finding | Disposition |
| --- | --- |
| Stopped files use exact 7.7 and dir | Replaced in the initial candidate by the shared baseline and actual ready root pool / SFTP eligibility. |
| Existing native service discovery matches a CSV line prefix and a YAML substring | Replaced with JSON exact identity and restricted flag; native migration consumer uses the same structured inventory predicate. Tests cover representation changes and foreign/extra/unrestricted Projects. No relaxation of confinement. |
| Existing pool driver and quota | Ready pool is already driver-neutral; quota evidence is reported independently. Do not turn missing Btrfs/ext4/XFS quota certification into a general storage admission denial. |
| New daemon initialization and automatic bridge enlargement | Empty/exclusive inventory is relevant to changes with shared impact; ordinary existing-daemon reuse does not require an empty host. Keep actual ownership and mutation preconditions, not lab topology. |
| Explicit native daemon package migration | Exact package set, versions and maintenance scope protect a shared-daemon change; separate from ordinary controller use. Existing extra-Project prohibition on this maintenance path is not removed without a shared-impact design and acceptance. |
| Profile raw.idmap, low-level config, privilege, Project membership, peer/forward confinement | These affect isolation or authority. Keep exact required semantics. Review representation-only assumptions separately using native parser evidence, not broader permissions. |
| Nested LXC maintenance policy fingerprint / systemd effective-unit proof | Existing special adapter covers one known configuration. A semantic generalization needs effective-unit and lifecycle evidence; do not disregard inherited unit policy. |
| Host filesystem statfs and quota witness helpers | Advisory observation scope differs from permission to use an existing pool. Review consumers before changing bounds. |
| Image remote and local alias resolution | Current source boundary prevents arbitrary remote selection; any expansion belongs to the Image API design, not compatibility alone. |
| Archive receipt 1 MiB and maintenance output | Concrete independent issues #206 and #205 remain deferred per owner, not resolved here. |
| Other stopped instance shapes and operational budgets | Require targeted rootfs semantics / measured failure analysis. Do not equate a missing test with incompatibility or remove ownership/path/lifecycle guarantees. |

This is a targeted source audit, not an exhaustive proof across every repository file. No new host mutation, unsupported-storage claim or release acceptance follows. Follow-up acceptance must exercise the candidate on actual Btrfs and dir, and verify the structured project discovery through the real restricted Incus client.

## Maintenance follow-up included by owner request

Issues #205 and #206 are now in this PR. The original completed RC15 retirement and failed purge on the owner Host (5,989 files, 151 directories, 113M) showed a receipt-byte-limit mismatch. The candidate uses a dedicated 64 MiB purge receipt budget consistently at construction, durable write, resume read and final unlink. Other protected-manifest caps, exact archive/host/Project identity, inventory limits and original prefix checks remain unchanged. Regression covers a realistic >1 MiB receipt roundtrip/resume and existing exact cleanup tests; actual large-archive native acceptance and purge throughput still need measurement. This is a finite capacity improvement, not a claim of unlimited archive support.

Scoped and purge operator previews now provide compact terminal summaries (including blockers, review digest, effects/retained scope and counts); full JSON remains available with --details and remains the default for redirected machine output. --summary explicitly selects compact output. Approval and underlying receipts are unchanged. No existing Host archive has been deleted, and an active RC16 install is not eligible for completed-retirement purge.
