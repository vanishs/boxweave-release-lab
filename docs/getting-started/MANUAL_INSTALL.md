# Install BoxWeave

For a new deployment, start with the [quick start](QUICK_START.md). This page is the detailed operator reference: host preparation, verified fresh installation, OAuth, and maintenance. RC19 is a published development candidate; stable v1 remains unpublished. Use the documentation, wrapper and binary from the exact matching release. See [current status](../STATUS.md).

**Already running BoxWeave?** Go directly to [existing installations](#existing-installations) or [forward-only upgrade](#forward-only-controller-upgrade-new-baseline), not the fresh installer.

## 1. Prepare the Host

Use a dedicated or explicitly approved Linux amd64/arm64 host (Ubuntu LTS is the initial tested baseline), systemd, Python 3 and a compatible Incus server with required native extensions (7.5+, tested 7.6). Incus must already be installed and initialized with an existing storage pool and managed bridge. See the [Incus installation guide](https://linuxcontainers.org/incus/docs/main/installing/). Do not reinitialize a live daemon, pool or bridge.

Inspect the host locally:

```sh
uname -m
incus version
sudo incus storage list
sudo incus network list
sudo incus list --all-projects
sudo test -S /var/lib/incus/unix.socket.user
```

The BoxWeave service identity must be nonroot and confined to its own Incus per-user Project. If absent, create the dedicated account on an approved host:

```sh
getent group incus
getent passwd boxweave || sudo useradd --create-home --gid incus --shell /usr/sbin/nologin boxweave
id boxweave
PROJECT="user-$(id -u boxweave)"
sudo runuser -u boxweave -- incus project list
sudo incus project show "$PROJECT"
sudo incus profile show default --project "$PROJECT"
```

Do not add this user to incus-admin or sudo, or use the privileged Incus socket. If the confined Project or private bridge is missing, resolve native multi-user setup before installation. Never adopt unrelated resources or reuse an unknown BoxWeave ledger.

## 2. Download verified installer

The consolidated current source supports one fresh Scoped installation
contract with Schema 8 and an independent ACL per Box. Shared-ACL
execution, Legacy installation, adoption, historical-schema upgrades and
version rollback are unsupported. Forward-only upgrade is limited to the new
explicit baseline described below. Use an
exact matching verified published Release when available, or an independently
verified local candidate in an authorized test environment. Historical
releases require their own matching wrapper and documentation.

Download the exact tag's install.sh and SHA256SUMS from
[Releases](https://github.com/vanishs/boxweave/releases); verify the installer
digest. Release checksums are not an independent signature. Do not pipe a
remote script directly into a root shell.

## 3. Reviewed fresh installation

On the approved fresh host, use a trusted local terminal. Set RELEASE to the
verified matching tag, or CANDIDATE to the absolute verified local binary and
SHA256 to its reviewed digest.

```sh
sudo sh install.sh --plan --version "$RELEASE"
sudo sh install.sh --interactive --version "$RELEASE"
```

For a local candidate:

```sh
sudo sh install.sh --plan --local-binary "$CANDIDATE" --sha256 "$SHA256"
sudo sh install.sh --interactive --local-binary "$CANDIDATE" --sha256 "$SHA256"
```

The native scope is derived from the dedicated restricted identity and
compatible existing Incus; arbitrary pool/network/ACL selection is refused.
The retained scoped flag is an explicit compatibility spelling, not a
second mode. Review the actual candidate, host, Project, native scope and
capacity before approval. The root-local plan is read-only, never approval.
Explicit apply also requires exact reviewed host and Scoped native digests
and Project. Missing prerequisites, stale/declined or existing/mixed
installation evidence must refuse.

Missing root readers (ip, bridge, nft and conntrack) require local operator
review; the wrapper does not install those packages.

**Existing Incus environments:** a fresh controller requires an empty exact dedicated
BoxWeave Project, its exclusive managed bridge and unused eligible profile, not an
empty host. Other Projects and unrelated native instances/ACLs may remain.
Root-local preflight checks the all-Project inventory for actual scope, UUID,
address, route, lease, bridge-consumer or reserved `bw-` ACL conflicts. Never
delete unrelated resources to satisfy installation. The stricter all-empty
inventory remains limited to optional IPv4 enlargement during new-daemon
bootstrap; an existing bridge is never resized by controller installation.

The plan identifies the selected existing root storage pool and driver and
checks the actual Incus version and required API extensions. A Created pool
does not prove quota enforcement. The initial certified host baseline remains
Ubuntu LTS/systemd amd64 (arm64 candidate build verified, native arm64 not
certified); other configurations require evidence. Existing
compatible Incus does not need a package upgrade for BoxWeave installation.
The matching release guide governs older builds.

**Shared-host boot availability:** the scoped network Guard remains a required
Incus boot dependency. When a cold boot cannot verify later Peer history but
can independently verify the original scoped no-grant policy, the candidate
may allow Incus startup only after that restrictive policy is installed and
read back exactly. BoxWeave mutation admission remains fenced; previously
granted peer traffic may be unavailable. Failure of the controller coordination
inode alone does not prevent a verified network Guard from starting Incus.
If original scope, exclusive table absence, or kernel verification is
unavailable, Incus startup is still blocked to preserve isolation. Do not
remove the Guard, degraded marker or original journals to force availability.
The candidate's degraded boot path requires native acceptance; this is not
a guarantee against all shared-host boot failures.

Both install paths verify the installed Scoped manifest, candidate digest,
identity, active service and restricted Doctor readiness. Interactive
installation additionally offers optional OAuth continuation and preserves
an existing password. OAuth deferral or a configuration error (exit 2)
is separate from the already completed installation. Continue with the
printed OAuth commands, not a reinstall. On INSTALL_PHASE_UNVERIFIED preserve the original
files and journals; inspect install-status and Doctor, do not reinstall
blindly. Configuration readiness is not packet, quota, remote authorization
or release acceptance.

Normal full retirement uses the matching verified uninstaller and original
native preimage. Reviewed exceptional offline Scoped retirement has bounded candidate CI evidence; final exact-head and target-specific acceptance remain separate. Never substitute Legacy execution.

## 4. Verify installation

```sh
sudo systemctl is-active boxweave
sudo /usr/local/bin/boxweave install-status -project "$PROJECT"
sudo runuser -u boxweave -- /usr/local/bin/boxweave doctor -project "$PROJECT"
curl -sS -o /dev/null -w 'HTTP %{http_code}
' -X POST http://127.0.0.1:18650/mcp
```

An active service and anonymous HTTP 401 establish listener/denial, not authenticated client or workload readiness. Verify installed version and commit; a doctor configuration result does not prove packet reachability, physical storage quota or every native Root path. In current v1 source, the expanded read-only Doctor and reviewed Recover are documented in the [operator guide](../process/DOCTOR_RECOVER.md).

## Connect a remote OAuth client

For temporary development and acceptance deployments, an operator-managed
[Cloudflare Quick Tunnel](https://developers.cloudflare.com/tunnel/get-started/quick-tunnels/)
is a normal BoxWeave remote-access option, including an independently
installed nested controller on an eligible, authorized target. BoxWeave
uses stateless Streamable HTTP with JSON responses (`Stateless: true`,
`JSONResponse: true`); its ordinary tool workflow does not require SSE.
The Quick Tunnel SSE limitation is therefore not by itself a BoxWeave
compatibility blocker. Actual client compatibility, OAuth authorization,
unauthenticated refusal and exact installed tool discovery must still be
verified for each target. A random hostname is not authentication. Keep
BoxWeave authentication and the loopback-only listener; never expose
native administration sockets or share credentials. Quick Tunnels are
temporary, with changing hostnames and no uptime guarantee. Use a stable
operator-managed HTTPS endpoint for long-lived deployments where needed.
A tunnel does not prove child guest internet access or recursive isolation.

Skip for local-only Bearer clients. BoxWeave's MCP listener stays on loopback. Operate your own HTTPS reverse proxy or tunnel forwarding to http://127.0.0.1:18650; BoxWeave does not manage DNS, certificates or tunnels. Use a trusted operator terminal to inspect oauth-status first. Current candidates report PasswordConfigured independently of Enabled; do not reset a configured password just to fix an origin. The guided installer accepts one trailing slash on an otherwise valid HTTPS DNS origin, rejects userinfo, ports, paths, queries and fragments, and permits bounded correction or deferral without reinstalling. Direct oauth-set-origin still requires the canonical origin without a slash or /mcp. If no password is configured, use oauth-setup once (at least 16 characters):

```sh
sudo runuser -u boxweave -- /usr/local/bin/boxweave oauth-status -project "$PROJECT"
# Only if a password is not already configured:
sudo runuser -u boxweave -- /usr/local/bin/boxweave oauth-setup -project "$PROJECT"
PUBLIC_ORIGIN="https://your-approved-host.example"
sudo runuser -u boxweave -- /usr/local/bin/boxweave oauth-set-origin -project "$PROJECT" -public-origin "$PUBLIC_ORIGIN"
sudo runuser -u boxweave -- /usr/local/bin/boxweave oauth-status
```

Connect the OAuth-capable MCP client to the actual origin followed by /mcp. Confirm consent only for the intended client; credentials grant full management of owned resources. Verify authenticated host_status and box_list. For a changed tunnel origin update oauth-set-origin; stop the public proxy/tunnel and use oauth-disable when ending access. Do not expose passwords or tokens to chat, logs or source control. Use the [usage guide](USE_BOXWEAVE.md) to create the first Box.

## Existing installations

Do not use the fresh installer on any existing or incompletely retired
controller. Preserve original manifests, receipts and journals. Historical
Legacy installations require the exact matching historical artifact and
[upgrade contract](../history/development/V1_GUIDED_UPGRADE_2026-11-21.md)
or [retirement contract](../history/development/V1_UNINSTALL_SH_OPERATOR_CONTRACT_2026-11-19.md);
neither is a current Scoped upgrade or repair path.
The current wrapper refuses non-Scoped plan/apply/full/resume actions
before Host observation. An older interrupted retirement must keep its
original evidence and use its exact matching historical artifact. Completed
historical archive validation and separately reviewed purge remain supported;
this is not permission to execute an older installation's retirement.

If installation or maintenance fails, retain the original manifest, journal and evidence. Do not blindly reinstall, erase the ledger, weaken confinement or reset unrelated native resources.

The [historical detailed RC3–RC13 guide](https://github.com/vanishs/boxweave/blob/3165f8eedfad514ee4e5c733e7807d19ddbec2ee/docs/getting-started/MANUAL_INSTALL.md) is retained as historical reference, not a current recipe. [Developer documentation](../INDEX.md).

### Scoped retirement (requires #182)

Use the matching verified release/candidate wrapper and installed binary. Stop/delete all owned Boxes and revoke Peer/Forward claims through normal MCP operations first; settle outstanding originals using the supported recovery workflow. The original #182 retirement plan refuses live or unsettled work. The #188 candidate can instead review a complete exact owned drain (normal Peer/Forward, stop and Delete originals) before retirement; it refuses UNKNOWN, incomplete or foreign native inventory and missing original Project/Profile preimage. Review all destructive effects and preserve required backups first.

```sh
sudo sh uninstall.sh --scoped --plan
sudo sh uninstall.sh --scoped --full
```

Interactive retirement reviews default to a compact summary; use the same read-only plan with `--details` for the full exact JSON, or `--summary` for compact redirected output. Redirected output retains full JSON by default. Review the exact plan and enter the displayed confirmation only if you intend to retire this controller. The controller and its scoped Root lifecycle service stop, original evidence is archived privately, the original native Project/Profile is restored, the owned quarantine ACL and exact guard are removed, and the owned controller files are retired. Incus, its bridge and unrelated native resources are retained. Never delete the original journal or bypass the guard manually.

If interrupted, inspect the exact original audit and use `--scoped --resume-plan` then `--scoped --resume` instead of starting a new retirement. An unverifiable phase refuses and preserves the original evidence. No old scoped preimage reconstruction or migration is provided. Installed acceptance passed in [PR #182](https://github.com/vanishs/boxweave/pull/182).

### Completely erase retired controller data before a fresh install

A successful full retirement removes active controller state and owned Boxes, but deliberately leaves private retirement archives (including SQLite, historical command output and credential material). On a trusted local terminal, using the matching verified newer uninstaller containing this feature, separately review irreversible erasure:

```sh
sudo sh uninstall.sh --purge-plan
sudo sh uninstall.sh --purge
```

The erasure plan (full inventory with `--details`) lists only recognized, reviewed completed retirement archives, closed native preparation journals and the completed audit. It refuses active or unverified native/controller artifacts, nonempty owned Project inventory, unknown archive entries, symlinks and incomplete retirements. If interrupted, repeat the read-only purge plan and approve the same original purge; installation is blocked while the durable purge receipt survives. Do not treat a purge as a way to release outstanding operations or to bypass an installation safety check. It is ordinary file removal, not a guarantee of forensic erasure of disks, snapshots or independent backups.

For RC13, obtain the matching verified RC13 uninstaller for the original legacy retirement. Do not use the RC14 purge wrapper for that initial retirement. Clean up owned Boxes, Peer and Forward via MCP and let native retirement operations settle. A separately staged legacy Peer Root unit or its journals, if present, needs exact local original review; the current generic purge intentionally refuses these residuals rather than deleting an unverified root capability. Retain evidence if the original retirement refuses. Do not substitute the new reader on an old installed binary. Run the new purge only after verified full retirement. No automatic migration, arbitrary native cleanup, removal of Incus itself, dedicated OS account, images or external tunnel is performed. The next Scoped install requires its own fresh native preview and explicit approval; the existing bridge address range is preserved and actual foreign-resource scope conflicts or customized topology may block admission. The original RC13 Host may still use a /24 bridge rather than the /21 provisioned by a new Incus bootstrap.

### Current #191 candidate: maintenance preview and exceptional offline retirement

The unified observation-side preview is separate from executable approval.
For the matching verified candidate wrapper and local installed scope:

```sh
sudo boxweave doctor --maintenance --summary
sudo sh uninstall.sh --maintenance-plan --project "$PROJECT" --retention retain
```

Select erase only to review that retention intent; the preview never
authorizes erasure. Use the exact maintenance-recheck digest interface
shown by the matching wrapper to check freshness. It is not a full-retirement
approval. Normal Scoped retirement uses its own full plan and confirmation.

The historical stopped Legacy route is not the current Scoped contract.
Current Scoped builds containing the #191 implementation have separate offline plan/full and original resume
plan/resume actions for a stopped Scoped installation. Exact reviewed
scope, original evidence, retained claims and native preimage are required;
active, foreign, incomplete or unverified installations refuse. Normal
full retirement and completed-data purge remain separate contracts.
P2 verified empty, settled and exact-original offline lanes, including
interrupted continuation; R1's exact N2 retained all 29 lanes. Do not
substitute a historical procedure or treat these fixture results as
authority for a particular Host. See [consolidation acceptance](../development/CONSOLIDATION_ACCEPTANCE.md)
and [historical H5](../development/PR188_H5_DELIVERY.md).

### Nested lifecycle compatibility (candidate)

For the exact reviewed Ubuntu 24.04/systemd 255 unprivileged LXC generated
service.d policy, Scoped full retirement supports empty and running owned
Box sets. Doctor reports LXC_SCOPED_RETIREMENT_REVIEW_REQUIRED; the local
uninstaller verifies the actual unit body, manager state, policy identity,
exact scope and original claims, and rechecks them during approved
retirement. Unknown or additional overrides remain blocked. No inherited
policy is removed or masked. The profile is a retirement compatibility
contract, NOT a runtime-hardening attestation or Legacy activation
exception. The existing LXC policy overrides NoNewPrivileges; that
remains a separate security observation.

Before installation, KNOWN_LXC255_POLICY_BYTES_REVIEW_REQUIRED means
only that the single recognized global policy's bytes were observed.
It is not proof of an effective unit, mapped container identity, runtime
hardening, or retirement readiness. Unknown/additional global overrides
receive the conservative warning. Local candidates must use the absolute
path to the actual regular binary and its exact digest (not a symlink).

Use the normal reviewed Scoped full plan and terminal approval; purge
remains separate. See [nested roundtrip evidence](../development/PR188_NESTED_ROUNDTRIP.md)
and [live retirement follow-up](../development/PR188_LXC_LIVE_RETIREMENT.md).

### Controller service protection in containers

BoxWeave requires effective NoNewPrivileges protection for its controller,
including the running process (NoNewPrivs=1). An inherited distribution
compatibility drop-in can override the service fragment. Fresh activation
restores the required setting only for the BoxWeave controller when the
observed ordered configuration supports that restoration. It verifies the
actual final value before starting the controller and verifies the process
after startup. The distribution generator and its global file are not
modified. If the effective configuration already meets the contract, no
extra file is needed. An unknown or conflicting setting is reported rather
than silently overwritten.

For an existing installation diagnosed with controller protection drift, use
the reviewed new candidate CLI (including before replacing the old binary).
Run its local root command `install-protection-plan -project PROJECT`.
It reports the effective configuration and runtime state separately. A
repairable configuration produces an exact review digest. During a local
maintenance window, stop the controller normally after ensuring its work is
settled, keep Incus and the Guard running, and repeat the plan. With the
same approved digest, use the candidate's `install-protection-apply`
command with `-project PROJECT -protection-review-sha256 DIGEST -approve-local`.
The operation writes only its fixed service-specific file, reloads systemd
and verifies the approved final configuration; it leaves the controller
stopped. Start the controller normally, then repeat the plan to verify
both configuration and actual running process. Use the normal installed
`upgrade-plan` and reviewed upgrade only after the protection is restored.
Do not remove inherited policy, change permissions to bypass a refusal, or
substitute a running service's healthy MCP response for actual protection.

The fixed managed drop-in is archived and removed with the exact reviewed
Scoped retirement; independently owned local files are retained. Use the
updated retirement implementation for installations containing this artifact.

### Forward-only controller upgrade (new baseline)

A recovery-capable target can review a narrowly scoped forward upgrade with
one retained pre-lifecycle UNKNOWN Create, if the original native instance,
root volume, leases, references and lifecycle/discard journals are independently
verified absent and the original claims remain protected. No original is
settled, replayed or deleted during upgrade. Invoke the verified **target
binary itself** for both plan and apply, with the usual project, source-binary,
candidate checksum and approved review digest. The plan identifies the exact
retained original and binds its proof; the same evidence must remain unchanged
through fenced activation and postflight. After successful upgrade, inspect the
original and explicitly review discard separately if it is no longer wanted.
Other unresolved originals and unverified native effects still block.

For compatible installations prepared before RC18 introduced explicit snapshot
and backup capabilities, the forward witness recognizes the exact older
Project preparation record without rewriting it. The live Project must
still match the full current capability policy and all original scope,
profile, bridge, ACL and inventory checks. Unrelated drift is not accepted.
This observation-only compatibility does not change retirement approval.


The new clean-install lineage is `scoped-v2-schema8-forward-v2`. Older prereleases, including the earlier unpublished forward-v1 lineage with Schema 8, are not valid upgrade sources. An existing incomplete original must be preserved, not converted or reset. No version downgrade, rollback or historical schema migration is provided. Use a reviewed root-owned regular candidate file and its independently verified SHA256. Do not use the fresh install wrapper to upgrade an existing controller.

The local `boxweave upgrade-plan` command is read-only; pass the exact project, candidate path (`-source-binary`) and digest (`-expect-sha256`). Review all blockers and the printed review SHA. The matching `upgrade-apply` also requires `-upgrade-review-sha256` and `-approve-local`. The coordinator fences MCP and local writers, stops only the controller and its Root lifecycle helper, retains the active Guard and Incus, and activates the exact newer binary. Ordinary upgrades have control-plane downtime, not an intended guest restart. After successful activation, verify the running build and the authenticated MCP client. A new X in `1.X.Y` indicates MCP contract changes; rediscover tools as needed, whereas a Y-only change normally preserves the catalog. Candidate iterations can change the contract even with the same numeric core. Follow [versioning and client refresh](../process/VERSIONING.md#mcp-client-refresh-after-upgrade); the version number alone does not establish forward eligibility. Review `upgrade-status -project ...` after interruption; `upgrade-resume` requires the same project, original review SHA and explicit local approval. It resumes the same forward target from the protected staged candidate. Never remove the original receipt or substitute a candidate to make progress. A blocked pre-activation original can be explicitly cancelled with `upgrade-cancel-before-activation` and the same reviewed identity only if no artifact activation has begun. No cancellation returns a replaced version to an older build.

A forward review reports active native operations even if no BoxWeave original is pending. For `UPGRADE_NATIVE_OPERATIONS_ACTIVE`, inspect `sudo incus operation list --project <reviewed-project>` and the exact operation with `incus operation show`. A disconnected interactive shell may still be running. Finish the session or, only after verifying its purpose and obtaining local authority, cancel that exact native operation. Do not automatically cancel sessions or expose operation metadata, environment or WebSocket credentials. If no upgrade receipt exists, obtain a fresh plan; if an original remains in DRAINING or a later phase, preserve it and use its reviewed `upgrade-resume` only after resolving the blocker. A successful plan is an observation, not a reservation; fenced checks still refuse new activity or unverified continuity.

This implementation is present in the RC19 development candidate; do not infer stable release readiness. Unsettled originals, unstable or oversized diagnostic captures, unverified effective service overrides or changed native state can block. The current Guard dependency and ordinary upgrade availability are separate contracts. The candidate now distinguishes verified boot epochs from durable native structure. A different boot epoch can permit exact-original continuation only after independent identity, guard, ACL, Forward, ledger, external-state and expected boot-power verification. Same-boot runtime drift remains a refusal. COMPLETE reports both original and final native witnesses, so a reboot is not described as uninterrupted runtime. Consult the exact-source acceptance record for the scope of interruption verification. Preserve the original receipt and seek exact local diagnosis, not a downgrade. See the [integrated candidate evidence](../development/UNIVERSAL_DEPLOYMENT_LIFECYCLE_P3.md).
