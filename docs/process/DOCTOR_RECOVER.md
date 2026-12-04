# Doctor and Recover: operator guide

This guide covers Scoped v2 recovery, SQLite schema 8 and the existing
37-tool MCP catalog, including candidate PR #213 additions. Use the
installed build's help and manifest to determine available capabilities;
candidate evidence is not a release announcement.
PR #177 introduced the historical Doctor/Recover implementation. D0–D5
passed exact-head CI and merged on 2026-11-24. See [current status](../STATUS.md).

## Choose the recovery path

Start with `host_status` and the original Operation in MCP when the controller is available. Use local `boxweave build-info` and `boxweave doctor --summary` when diagnosing the installation itself; `doctor --maintenance --summary` adds lifecycle observations. Doctor is read-only. Its `diagnostic.issues` may include historical failures that are not active blockers. A healthy local MCP observation alone is not an authenticated remote-client test.

| Situation | Recommended path |
| --- | --- |
| Lost response or UNKNOWN original | `operation_get`, then `operation_recover` inspect/reconcile where supported; use the existing original and review evidence. |
| Fixed Project capability drift | MCP project_repair_plan/apply; local recover --project-repair for offline repair. |
| Abandon eligible UNKNOWN plain Create | MCP discard_create_plan/apply; local recover --discard-create. |
| Retained Exec GC hold | MCP gc_release_plan/apply; local gc-inspect/challenge/release when stopped. |
| Remote reviewed attempt with unavailable/revoked Actor | Local stopped-controller recover --reviewed-resolve with the reviewed-attempt ID. An authorized live Actor can resume its own exact reviewed request. |
| Partial fresh installation with original intent | Local recover --install-stage; use the verified rescue executable if the installed one is unavailable. |
| Staged but not activated | Local install-status and install-activate after verified Stage. |
| Interrupted forward upgrade | Local upgrade-status, exact upgrade-resume or eligible pre-activation cancellation. |
| Interrupted retirement | Matching uninstaller --scoped --resume-plan/--resume; eligible pre-admission drain cancellation below. |
| Missing native dependencies or unsupported evidence | Diagnose the actual package/service/identity problem with native-plan and the matching installation guide. Use a supported original recovery path if one exists. |

The CLI and MCP share scoped user-level recovery where implemented; neither needs a new project-document approval layer. Root-local lifecycle repair is separate because it may run before or without the controller. Review/apply checks are product requirements, not repeated approval of ordinary authorized development steps.

## Current Scoped observations

The current runtime supports Scoped v2. A verified Legacy architecture is
reported as `UNSUPPORTED_LEGACY`; mixed and incomplete evidence is not healthy.
Supported older Scoped installation evidence can be recognized by the reviewed
historical preparation path; recognition does not activate an older writer. The compatibility `ready` field requires the exact
current installed scope, runtime, active guard/lifecycle, schema, read-only
ledger and local HTTP observation. It is still not authenticated MCP,
packet or retirement proof. Root-only observations remain separate:
a restricted observer can report SQLite-only scoped capacity and explicit
coverage limits without claiming Root journal or kernel evidence.
Foreign ledger rows are counted without exposing their identities.
Maintenance retains historical artifact and pinned-observer evidence but
does not certify current Scoped coverage from legacy/mixed state. Keep
original receipts and use the matching reviewed lifecycle; no automatic
migration, restart, deletion or replay.

### Current reviewed recovery boundary

The original generic issue-based reviewed apply leaf supports
`MCP_SETTLE_ORIGINAL_NO_REPLAY` on proved current Scoped originals
(start/stop/update/Exec/peer/Forward). Scoped Create/Delete settlement
uses the existing MCP route, not the local reviewed leaf. Historical
bind/pin repair is not a local reviewed apply option. An unavailable,
mixed, foreign or stale installation/ledger cannot authorize a plan.
Original receipt links and historical read-only navigation remain
available; they are not authority or a reason to replay. Exec GC review is a
separate, stream-specific user-level recovery. PR #213 supports authenticated
MCP review/apply and root-local offline CLI review/apply through the same
settlement core; see [Exec GC coordination hold](#exec-gc-coordination-hold).
PR #211 also adds the separate fixed Project repair, explicit abandoned
Create discard and stopped-controller reviewed-attempt settlement routes
described below; those are not generic issue-based apply leaves.

## Diagnose without modifying the installation

Use the exact confined Project, normally user-UID for the dedicated
boxweave service user. Prefer MCP for ordinary managed-Box work.

- On reconnect, use `operation_list` or `box_activity_get` to find the
  original Operation, then `operation_get` and, for Exec, the original
  `operation_output_get` exit code. Do not retry UNKNOWN as a new action.
- `boxweave doctor -project user-UID` reports JSON with independent
  source coverage, installed architecture, ledger and native observations,
  typed issues and stable issue IDs. Run locally as root for Root-only
  evidence; a restricted service-user report is intentionally incomplete
  for scoped Root authority. Keep the report private.
- A healthy service or a successful native config observation is not a
  packet, listener, authenticated OAuth, tunnel or storage quota witness.
  A bounded or moving inventory is not an atomic all-source snapshot.
  Historical failures and retained tombstones are not necessarily blockers.

For an UNKNOWN original, inspect the existing MCP `operation_recover`
with mode `inspect`. Its independently authorized reconcile route is
preferred when supported. Host-local repair requires the appropriate
local authority; do not give the Agent general Host access.

## Candidate PR #213: interrupted Stage and activation

If Doctor reports `STAGE_CONTROLLER_UNIT_MISSING`, the exact staged manifest and original native setup may prove that only the final controller unit is missing. For STAGE_MANIFEST_AND_UNIT_MISSING, a newer installation may also have the original root-owned pre-dispatch install intent, allowing recovery of the missing manifest and final unit. Use the verified rescue-capable executable (this is not yet a released feature); it can be run outside the installed binary path if the original installation cannot run:

```sh
sudo boxweave recover --install-stage --plan -project "$project"
sudo boxweave recover --install-stage --guided -project "$project"
# If the installed executable is missing or cannot enter recovery:
sudo /absolute/path/to/verified-rescue recover --install-stage --plan \
  -project "$project" --source-binary /absolute/path/to/original-candidate
```

The root-local recovery leaf can reconcile the ordered fresh-native prefix before publishing the exact missing local Stage artifacts. Supply the immutable original candidate with `--source-binary /absolute/path/to/original-candidate` when the binary has not yet been installed. The original root-owned install intent and exact native evidence are required; the review identifies the next action, including a missing guard intent, absent Guard, missing Guard receipt, quarantine intent/preimage, ACL, Project, Profile, or final quarantine receipt. A verified persistent effect is not repeated. If the kernel Guard table is positively absent after a reboot while all original receipts and exact empty native scope remain valid, a separate guard-restore review can recreate only the original Guard policy. A present conflicting table is never flushed or adopted. A positively observed absent effect may be completed only after a separate local approval of that exact review, using exclusive creation or the currently reviewed native ETag. Each native step returns a new review; review and approve it separately before the next step. `SETTLE_VERIFIED_NATIVE_QUARANTINE_RECEIPT` publishes only the final missing receipt after full independent native verification. Local Stage publication is a separate approval; activation remains explicit. A conflicting artifact, stale review, existing ledger, active service, nonempty native scope, unverified guard, or missing/damaged original evidence blocks this path; it never resets or adopts arbitrary native state. If the plan returns `STAGED`, the existing staged installation needs explicit activation:

```sh
sudo boxweave install-activate -project "$project" -approve-local
sudo boxweave doctor --summary -project "$project"
```

`NOT_INITIALIZED` ledger is expected before verified first activation; it is not a healthy controller yet. Native dependency bootstrap failures before an immutable Stage intent exists, malformed original records, and unsupported non-prefix native states require separate diagnosis; this leaf does not reconstruct missing authority. See [actual installed evidence](../development/PR213_LIFECYCLE_NATIVE_FOLLOWUP.md).

## Review one issue and apply only a supported plan

From a local operator terminal, replace the variables with the actual
installed Project, stable issue ID, reviewer and separately chosen durable
recovery key. Preserve the private exact plan:

```sh
umask 077
sudo boxweave doctor -project "$project" > doctor.json
sudo boxweave recover --plan --issue "$issue" -project "$project" > plan.json
```

Inspect the full JSON, even if the command returns nonzero. A root plan
must be version 2, REVIEW_READY, apply_available=true, with the exact
scope, original, leaf, fresh evidence and review_sha256. The plan is not
approval. It expires after two minutes for a new effect; obtain and
review a fresh plan if the evidence changes or it expires. Never apply a
historical or blocked plan. After explicit local approval, substitute the
reviewed digest, not a recomputed digest of altered JSON:

```sh
sudo boxweave recover --apply --issue "$issue" -project "$project" \
  --approve-local --reviewer "$reviewer" --recovery-key "$key" \
  --confirm-review-sha256 "$review_sha" < plan.json
```

The exact committed key and review can recover the durable receipt after
a lost response, including after expiry; a different key cannot reuse
stale evidence. The command never redispatches the original native
action. An identity binding is not settlement of UNKNOWN. Review the
receipt and durable postcheck, then run doctor again and independently
inspect the same original through MCP Operation and Activity. Native
postcheck is NOT_REPROBED_AFTER_LEDGER_COMMIT: verify current native
state or actual packet paths separately if required.

## Handling blocked or incomplete recovery

A blocked plan applies to that reviewed effect, not the entire recovery
workflow. Preserve the original claims and evidence, inspect the reason,
and resolve ordinary input, availability or evidence gaps where possible.
Obtain a fresh supported review when the evidence changes. Continue
independent authorized diagnosis and repairs without adding project-level
approval steps. Required caller authority, scope and durable-effect checks
remain applicable; do not force settlement through SQL edits, blind native
replay, blanket unlock or unrelated changes.
Current compatible Scoped installations support reviewed forward-only upgrade;
BoxWeave downgrade is out of scope. Pre-activation cancellation preserves the
original installed version and is not a downgrade. PR #182 introduced full-only scoped retirement/resume after MCP cleanup, requiring the original fresh native preimage. The #191 candidate retains the #188 exact normal owned drain through existing originals before restoration, and separately reviewed offline retirement; see the manual installation guide. Older installations without the preimage must retain their original evidence.
Historical Legacy guided retirement/resume applies only to its matching artifacts; it is not a current #191 recovery path. The current installer now emits phase labels and separates optional OAuth configuration from installed service health. Current full retirement consults a fixed read-only native preparation observation before approval and effects, without treating it as permission to delete. Use the matching installed binary/uninstaller and original archive; a STARTED audit is navigation to --resume-plan, not a new uninstall. See [install/uninstall incident closure](../history/development/V1_INSTALL_UNINSTALL_INCIDENT_CLOSURE_2026-11-24.md).

See [the D4 execution contract](../history/development/V1_PR177_D4_REVIEWED_RECOVERY_2026-11-23.md)
and [the D5 acceptance record](../history/development/V1_PR177_D5_DELIVERY_2026-11-24.md).

## H3B operator summary and guided review

Run `sudo boxweave doctor --summary` for the fixed installed scope. JSON remains on stdout; the concise summary is on stderr. A restricted observer may have expected coverage limits; repeat as root for root-only evidence. Healthy runtime does not authorize removal. Run `sudo boxweave doctor --maintenance --summary` for observation-side maintenance blockers; use the appropriate install/uninstall plan for full effects and approval.

Run `sudo boxweave recover --guided --issue ISSUE_ID` to review an exact supported original. Confirm the displayed digest only if it matches the intended effect. Save the original review envelope and recovery key for the machine apply/replay interface. Decline, stale evidence, unsupported recovery and absent issues must not dispatch an effect. Historical UNKNOWN remains protected. Service/helper restoration requires separate local installed-contract review, not an automatic restart.

## Candidate H4/H5: MCP navigation and capacity

In the #188 candidate, tool errors are typed, redacted, and distinguish
caller input, pre-admission refusal, normal wait, capacity and an uncertain
effect. Follow the exact original ID in next_action; do not change an
idempotency key after a lost receipt. Scope visibility never grants effect
authority. No new MCP tool or universal repair capability.

Doctor and authenticated host_status report the same bounded capacity
budgets. LOW means at most 20% remaining; exhausted capacity does not
mean a failed controller. Retained addresses and history must not be
manually cleared. The Root history projection is independent of the
SQLite projection. See [H5 integrated acceptance](../development/PR188_H5_DELIVERY.md)
and [network capacity](../design/NETWORK.md). These are candidate features
until a matching release is published.


## Controller service protection

Root-local Doctor also reports controller_protection, separating effective
systemd configuration from the running process. A repairable
CONTROLLER_PROTECTION_DRIFT routes to the reviewed local installer
protection plan/apply, not an MCP mutation. For an existing installation,
a reviewed new candidate can restore the exact required service protection
before the old installed CLI's normal upgrade plan. See
[Controller service protection](../getting-started/MANUAL_INSTALL.md#controller-service-protection-in-containers).
A configured match with a stopped controller is not runtime acceptance.

## Current Project repair and explicit UNKNOWN Create abandonment

Use root-local `doctor --summary` to inspect current required Project settings. A repairable capability difference is reviewed with `sudo boxweave recover --project-repair --plan -project PROJECT`; use `--guided` instead of `--plan` for terminal approval. Noninteractive apply requires `--apply --approve-local --confirm-review-sha256 DIGEST`. The repair changes only the reported capability keys in the dedicated Project; scope/network topology differences are not automatically repaired.

For an explicitly abandoned pre-lifecycle UNKNOWN Create, run `sudo boxweave recover --discard-create --plan --operation ORIGINAL_ID -project PROJECT`. This is not ordinary reconcile. Review the native presence and observed UUID, then use `--guided` or `--apply --approve-local --reviewer REVIEWER --recovery-key KEY --confirm-review-sha256 DIGEST` with the same operation and Project. A verified stopped, never-started quarantine instance may be deleted; independently proven absence needs no native delete. Partial/completed lifecycle journals, clone/import side effects, mismatching identity, native activity or uncertain dependencies refuse the discard. Preserve the exact original review digest, reviewer and key after interruption; repeat that same reviewed request, not the original Create. Root journals retain approval and native absence proof; ledger settlement is atomic. If the prior native delete is unresolved and the instance is still present, inspect the original; no automatic replay. Successful discard records the original as FAILED with `CREATE_DISCARDED_BY_LOCAL_REVIEW`, retains native ACK and audit, and releases live claim/slot protection while retaining address and known UUID history permanently.


### MCP reviewed recovery

With the installed controller available, use `operation_recover` mode `project_repair_plan` with an empty operation_id, or `discard_create_plan` with the exact UNKNOWN Create ID. Review the proposed settings or native presence. Explicitly request `project_repair_apply` or `discard_create_apply` with the same target, exact review_sha256 and a distinct idempotency_key. Abandonment may delete the exact verified stopped quarantine instance; inspection and ordinary reconcile never authorize that deletion. Apply returns a separate `reviewed_attempt` operation receipt. Read that ID using operation_get; the initial receipt does not prove completion. For a temporarily unavailable HTTP endpoint during the exclusive maintenance gate, retry only the read. If the reviewed attempt remains UNKNOWN, use the identical reviewed apply request and original key to resume evidence/settlement, not a new key or original native effect. A terminal refusal requires a new review if further repair is appropriate. Keep the original Create receipt separate from the reviewed attempt. Project repair success establishes that the fixed policy matches; it does not settle an unrelated original Create. Local CLI plan/apply also supports an already stopped controller, using the same reviewed settings or exact stopped quarantine instance. It does not start or stop services. The installed Incus daemon and Guard must remain active, the controller startup lock must be available, and an exclusive cold SQLite snapshot must be verifiable. Keep the same local review and recovery key for an interrupted discard. For an interrupted remote reviewed attempt, including a revoked actor, use local root with the controller already stopped: `boxweave recover --reviewed-resolve --operation <reviewed-attempt-ID> --plan -project <project>`. Apply only the exact new review digest with `--apply --approve-local --confirm-review-sha256 <digest>` (optional `--reviewer <local-operator>`). This uses the reviewed recovery receipt ID, not the original Create ID. It can settle a proven completed effect or prove that no native dispatch occurred; it never dispatches a native mutation, impersonates a revoked actor, or releases an unproved original. A pending discard intent with a still-present instance or ambiguous journal remains blocked for exact manual review. The controller remains stopped; read the same receipt after it returns to service.


### Automatic evidence-based settlement

The controller makes a bounded read-only reconciliation attempt after eligible ordinary native workers finish and periodically scans older UNKNOWN receipts. Only an exact verified completion is settled using the same original ID and claim checks as explicit reconcile, with a separate automatic recovery receipt and controller audit attribution. A native receipt may expire, so absence of proof is not proof of failure. Unsupported or ambiguous results remain UNKNOWN without new failure receipts. No automatic discard, policy repair, native replay, or release of an unverified original occurs. Read the original again before issuing a manual recovery; it may already have been settled.


### Exec GC coordination hold

For example, use the following MCP arguments for a read-only review of stdout
(the actual original ID is returned by operation_get):

```json
{"mode":"gc_release_plan","operation_id":"ORIGINAL_EXEC_ID","stream":"stdout"}
```

After reviewing the returned evidence, the authorized apply uses:

```json
{"mode":"gc_release_apply","operation_id":"ORIGINAL_EXEC_ID","stream":"stdout","review_sha256":"EXACT_REVIEW_DIGEST","idempotency_key":"caller-chosen-unique-key"}
```

If a successful Exec has a recorded GC hold after an uncertain native DELETE, use the normal authenticated MCP `operation_recover` mode `gc_release_plan` to review the exact original and stdout/stderr stream. The review reports independent native observation and an Actor-bound digest. An explicitly authorized `gc_release_apply` uses the exact original, stream, review digest and idempotency key. No additional host-local approval or root shell is required for this supported MCP user-level repair. Read the separate recovery receipt; after a lost reply, follow the original receipt and the documented identical-request recovery contract. This releases the exact coordination hold without retrying the prior native DELETE or asserting physical expiry.

The root-local `gc-inspect`, `gc-challenge`, `gc-release` CLI is the offline counterpart when the controller is stopped, using the same final state transition with local authority. Host-administrative recovery remains a separate CLI capability. Neither entrypoint is a prerequisite for the other.

Distinguish a BoxWeave validation or authorization error, a transport failure, a pending client approval, an explicit client/platform refusal and a missing response. Use the actual error and original receipt to determine the affected operation and evidence; a historical client failure alone is not a BoxWeave capability restriction. Client-side approval and platform controls are external to this guide. The repository adds no extra approval workflow to an already authorized supported repair. Record incomplete acceptance accurately and continue independent authorized work.

For historical install preparation, use the exact newer candidate's root-local `recover --project-repair --prepare-upgrade --plan -project PROJECT -source-binary PATH -expect-sha256 SHA` only after stopping the controller. Review and apply with the same source, digest and explicit local approval; the original historical Project preimage must prove the supported older capability transform. This is host-level upgrade preparation, not a remote user repair or arbitrary downgrade authorization.


### Upgrade interruption before candidate publication

The newer coordinator persists the exact approved DRAINING receipt before publishing the candidate. If `upgrade-status` reports `staged_candidate=MISSING` and `recovery_hint=RESUME_WITH_EXACT_ORIGINAL_CANDIDATE_OR_CANCEL`, no replacement of the installed source has been authorized by this checkpoint. Keep the original review. Use the exact original target bytes and SHA256, not a newly downloaded different build:

```sh
sudo /absolute/path/to/original-candidate upgrade-resume -project PROJECT \
  -source-binary /absolute/path/to/original-candidate -expect-sha256 ORIGINAL_TARGET_SHA256 \
  -upgrade-review-sha256 ORIGINAL_REVIEW_SHA256 -approve-local
```

Alternatively, use the original coordinator's existing `upgrade-cancel-before-activation` with that review. Restaging is only supported in DRAINING with unchanged verified installed source and original target digest; an existing conflicting or untrusted candidate is not overwritten. SEALED, ACTIVATING and STARTING do not authorize replacement candidate flags. This is forward recovery, not permission to run an older writer. The status fields are derived observations, not additional persisted receipt fields or approval.

A fresh Stage interrupted by a reboot can also lose the volatile forward coordination gate in /run. After verifying the original native scope, inactive services and persistent Stage files, reviewed Stage recovery recreates only an absent gate using the normal root-owned coordination inode contract. It never replaces a present untrusted gate or clears an upgrade fence. If the installed executable cannot enter recovery because the gate is absent, use the verified rescue candidate outside the installed binary path.

## Retirement interruption and historical compatibility

Use the verified uninstaller for the installed contract and review the exact
retirement scope. Normal resume uses the original receipt:

```sh
sudo sh uninstall.sh --scoped --resume-plan
sudo sh uninstall.sh --scoped --resume
```

If an old drain is stuck before its first admission, PR #213 also supports
reviewed cancellation without replacing the old installed executable:

```sh
sudo sh uninstall.sh --scoped --cancel-drain-plan --project "$project"
sudo sh uninstall.sh --scoped --cancel-drain --project "$project"
sudo sh uninstall.sh --scoped --cancel-drain-status --project "$project" \
  --cancel-review-sha256 EXACT_CANCELLATION_DIGEST
```

This is cancellation of a proved pre-dispatch drain, not general takeover of
an already dispatched drain. Preserve the original archived receipt. When
normal retirement completes, reinstall is a separate fresh installation;
purge of completed archives is optional and separately reviewed. A verified
older Scoped preimage can be preserved through historical preparation,
forward upgrade and retirement (actual RC17 roundtrip); arbitrary older
schemas, Legacy adoption, and older writers against newer state remain
unsupported. See [C7 acceptance and limitations](../development/PR213_C7_ACCEPTANCE.md).
