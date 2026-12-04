# Release operations and migration

**Delivery status:** implementation under acceptance in [PR #220](https://github.com/vanishs/boxweave/pull/220). Production unified release is disabled. Offline fixture tests and real historical binary smoke are not live GitHub write authorization or full native acceptance.

## Operator entrypoint

After the migration acceptance below, use [v1 release orchestration](https://github.com/vanishs/boxweave/actions/workflows/v1-release-orchestration.yml), Run workflow, branch v1, and channel stable (default) or rc. Do not choose a routine version number or build/upload assets yourself. The workflow compares the prior stable and relevant RC catalog and reviewed semantic delta, proposes the numeric core/RC sequence, prepares an exact VERSION-only PR when required, and reserves original native-architecture candidates. Major transitions and unresolved behavior require review. See [versioning](VERSIONING.md).

The equivalent CLI invocation by an authorized repository operator, only after acceptance and migration, is:

```sh
gh workflow run v1-release-orchestration.yml --repo vanishs/boxweave --ref v1 -f channel=stable
```

For RC use channel=rc. An Agent may use a supported authenticated workflow-dispatch capability with the same inputs and explicit owner authorization; if unavailable, the owner can use the Actions UI or authenticated CLI. Do not ask for tokens in chat or store credentials in a Box. A dispatch receipt is not release success. Inspect the exact original Actions run, its job conclusions, and artifacts. After the initial full three-archive seal is durably bound, each native lane retrieves only the original complete package and reconstructs the same seal using independently read architecture producer metadata. A changed, missing or expired producer still blocks. The final acceptance and publication re-acquire all original architecture archives.

The owner can review the additional applicable gates during native acceptance instead of manually copying the final acceptance digest afterward. The prepared-candidate-review artifact contains an exact source/plan/seal/run-bound preapproval template; the prepared-review-template artifact contains the final report-bound alternative. Both templates are deliberately unapproved. The authorized reviewer must independently review the applicable evidence and configure BOXWEAVE_RELEASE_APPROVAL_JSON in the protected publication environment. PREAPPROVED_EXACT_CANDIDATE_V1 is converted to the exact report-bound approval only after independently verified complete core acceptance; the original report digest is persisted. Candidate/source/plan/run drift or failed required gates block. This removes a repeated manual identity-binding step, not additional-gate review or environment authorization. Do not populate approval from synthetic evidence or dispatch inputs. The current read-only capture can be used while the unified writer stages remain disabled; it is advisory, not a release request.

## Results and recovery

| State or observation | Operator action |
| --- | --- |
| CAPTURE_ONLY | Advisory audit only; no preparation or release authority. |
| NO_RELEASE | No distributable change established. Stop, no candidate or tag. |
| REVIEW / BLOCKED | Inspect the exact reason and original intent, source, inventory and behavioral review. Do not skip a reserved version or waive a failed gate. An explicit original preparation resume can recover the same blocked version PR after its latest exact quality-gate passes; original source, head and PR identity must still match. A blocked intent with possible external effects blocks competing admissions until reviewed reconciliation. For a stale source or unavailable original candidate, use reviewed pre-publication retirement below; no automatic replacement is supported. |
| Version PR pending | Inspect original PR and exact required quality-gate. Resume the same preparation intent, never manually create a duplicate. |
| SOURCE_READY / original candidate unavailable | Reconcile original build claim. Missing, canceled or expired original artifacts block; do not rebuild under the old claim. |
| Accepted / awaiting approval | Review applicable additional gates and bind the original acceptance digest and exact run/attempt. |
| PUBLISHING | Reconcile original tag/draft/asset/visibility state before any further effect; never overwrite public assets. |
| PUBLISHED / metadata pending | Release is public; resume original publication reconciliation and metadata-only closeout, not a fresh build or publication. |
| RETIRED | Original pre-publication intent terminal; evidence retained. A fresh plan may reserve its unoccupied tag with distinct predecessor-bound identity. |
| PUBLISHED_METADATA_COMPLETE | Read recorded delivery artifact and exact public release/selector evidence. No physical installation or host certification implied. |

For a known original preparation intent, use the same channel and input resume=<intent ID>. For an accepted, publishing or published intent, use resume_publication=<intent ID>, leaving resume empty. For example, after migration:

```sh
gh workflow run v1-release-orchestration.yml --repo vanishs/boxweave --ref v1 -f channel=stable -f resume_publication="$INTENT_ID"
```

Inspect the original journal before selecting a resume route. Keep v1 unchanged while a new prepared candidate is being accepted and published. A successful public result can be read back after v1 advances; a failed metadata merge must not roll back publication. See [closeout](RELEASE_CLOSEOUT.md).

Use diagnose_intent=<original intent ID> with the other action inputs empty for read-only journal diagnostics, even while the route is paused. The retained report distinguishes recorded state from fresh remote verification, provides original IDs and next action, and omits approval text.

Retained output includes preparation plan/intent, original architecture and package artifact identities, candidate seal, native crosswalk and acceptance digest, publication receipt, and prepared-release-delivery JSON with tag, source, public URL, original artifact ID, acceptance run/attempt and digest, asset digests, recorded selector and metadata PR/merge state. The latter is a recorded delivery summary, not a fresh public check. Missing output is not PASS; consult original journal and actual remote readback. For publication recovery the original successful crosswalk report archive is verified by its exact metadata, job, run, attempt and digest. All 30 original native producer identities, expiry and current required quality-gate are re-read. Its embedded lane receipts can then be reused without downloading the same 30 ZIPs again. Both architecture archives and the package are still reverified. No cross-source, cross-candidate or expired proof reuse.

## Retire a stale pre-publication intent

Use the read-only diagnostics first. Only after draining competing work, confirming all original runs have settled, and normal closure or exact merge of the original version PR, configure the protected preparation environment variable BOXWEAVE_RELEASE_RETIREMENT_JSON with exactly intent_id, revision, reason, reviewed_by, evidence. The reason is STALE_SOURCE, ORIGINAL_CANDIDATE_UNAVAILABLE, or REVIEWED_ABANDONMENT. Evidence records the reviewed rationale (not secrets). The first two reasons require observed stale head or authoritative unavailable original candidate evidence. Use retire_intent=<original intent ID> with resume, resume_publication and diagnose_intent empty. This requires the unified preparation route and the normal protected environment.

The job only writes the terminal retirement journal event; it does not cancel jobs, close PRs, delete refs/assets or reset VERSION. Existing public or draft release, tag or legacy release branch, open original PR, ambiguous read or any PUBLISHING/PUBLISHED intent blocks retirement. If a release has started, reconcile its original publication instead. After a verified retirement, a fresh plan may reserve the same tag if the normal live inventory proves it unoccupied; the new plan binds all retired predecessors, producing a distinct intent, branch, claim and artifacts. All old records remain. Retired intents cannot be resumed as preparation/publication. An uncertain retirement reply is read back using the original review.

## Isolated version PR permission experiment

The owner designates a disposable repository distinct in both name and numeric ID from production, with an appropriate protected v1 branch, a fresh dedicated journal, equivalent required quality-gate and no bypass. The exact reviewed configuration file isolated-repository.json contains format=1, repository, repository_id, reviewed_by and purpose=ISOLATED_RELEASE_ACCEPTANCE. No credentials in the file. Run release_isolated_preflight.py --config isolated-repository.json using a scoped installation token in the approved fixture to inspect the repository and journal without writes. This does not prove the effective required checks or permission to merge.

Copy the maintained scripts and the [isolated workflow template](../../scripts/release_fixtures/isolated-release-preparation.yml.example) into only the designated fixture at .github/workflows/isolated-release-preparation.yml. Configure its isolated-release-preparation protected environment, BOXWEAVE_FIXTURE_APP_ID and BOXWEAVE_FIXTURE_APP_PRIVATE_KEY there, using a fixture-only installation. The experiment uses the same preparation controller, scoped REST adapter and journal to perform a normal VERSION-only PR with an isolated plan. Resume with the original intent ID. Inspect original App-attributed PR events, exact required check, normal merge and interrupted-run recovery; neither the template nor a recorded SOURCE_READY alone establishes those external proofs. The fixture adapter rejects a production name/ID, mismatched transport and cross-repository journal. This covers the isolated version PR experiment only. The full hosted isolated publication/native pipeline is not implemented or authorized by the fixture; production release publication intentionally refuses isolated plans.

## One-time migration checklist

These are owner-operated prerequisites, not instructions to activate an unverified workflow now.

1. Obtain a designated isolated repository and explicitly authorized repository-scoped GitHub App. Use the explicit isolated preparation adapter and experiment below; production entrypoints remain fixed to production repository identity. Prove ordinary PR/check event attribution, required exact quality-gate, strict freshness, and normal merge with no protection bypass. Complete P0.2 and P2/P3/P4/P5/P6 live acceptance. Preserve the original evidence. Verify final exact PR HEAD CI before merging #220.
2. Provision the dedicated release-intent-journal branch with only journal.json, initial content {"format":1,"intents":{}} if no journal exists. Do not replace an existing journal. Restrict updates to the designated serialized writer, prevent deletion and force updates; retain Git history, monitor the bounded journal size, and review archival before the limit. Verify actual access and branch rules in the isolated environment. Never copy private tokens into the journal.
3. Configure protected environments boxweave-release-preparation, boxweave-release-publication and boxweave-release-closeout with only protected v1 access. App ID variable BOXWEAVE_RELEASE_APP_ID and private key secret BOXWEAVE_RELEASE_APP_PRIVATE_KEY; scope the installation to the repository. Preparation/closeout request Contents write, Pull requests write and Checks read; seal binding/publication request Contents write. Read-only producer jobs use Actions/Contents read, and Checks read where required. Verify App event behavior and permissions rather than granting admin, checks-write, protection bypass or a broad personal token. An installation token may report permissions.push=false even when Contents write is granted. The protected writer checks the exact repository name and numeric ID, a single-repository installation inventory, and a successful content-addressed initial-journal blob POST with exact SHA before allowing journal/ref writes. This proof is scoped to the same in-memory token; it does not change refs or prove PR merge permission. The isolated read-only preflight checks installation scope without the blob POST. Preserve exact approval evidence via BOXWEAVE_RELEASE_APPROVAL_JSON in the protected publication environment. Configure reviewer controls as appropriate; separate environment approval prompts can still be necessary.
4. Reconcile existing #218/#219 via their normal protected PR review. Check the current public selector and actual stable asset identity. Keep historical v1.0.0 unchanged; do not republish or fabricate an automation receipt. Migrate their version-pinned entrypoint examples to the central [current stable record](../../CURRENT_STABLE_RELEASE.md) and verified selector, after those PRs merge. This migration remains pending until their actual merge and readback.
5. Drain all queued/running legacy release workflows (including old release-branch pushes and old revisions), reconcile their actual tags/drafts/releases and any active journal intent, and stop legacy dispatches and release-branch pushes. Only then select the new route and enable the verified stages. The normal PR CI must remain enabled. Do not use a real next version as the migration test.

## Exclusive release routes and rollback

| BOXWEAVE_RELEASE_ROUTE | Legacy publication | Unified write stages |
| --- | --- | --- |
| unset or legacy | Existing explicit legacy behavior | Disabled |
| unified | Disabled by new workflow guards | Only separately enabled and authorized stages |
| any other value (for example paused) | Disabled | Disabled |

The unified preparation, seal writer, publication and closeout require the unified route independently in their job/entrypoint guards. Stage variables BOXWEAVE_RELEASE_PREPARATION_ENABLED, BOXWEAVE_RELEASE_PUBLICATION_ENABLED and BOXWEAVE_RELEASE_CLOSEOUT_ENABLED must each explicitly equal true for their respective stage. Old Stable workflow and old RC publication job share the unified concurrency group, without serializing normal PR checks or the RC native producers. GitHub concurrency is not a FIFO queue; it can replace a pending run. Never assume a queued dispatch will execute, never start competing releases. Old workflow revisions and external/manual API writers are not retroactively controlled by new YAML guards.

Before switching modes, drain and reconcile original operations. To pause after migration use the paused route and disabled stage variables for future runs; already running jobs must be independently inspected and settled, since changing variables is not cancellation. Keep the original journal, reservations, artifacts, evidence and public releases. Restore unified mode only after reviewed recovery. Legacy mode is a compatibility route, not a recovery mechanism for an active unified intent; return to it only after all original effects are reconciled and owner-reviewed. Never downgrade a selector, force a ref, disable required checks, replace a published asset or replay a release to recover metadata. Do not delete old workflow files or historic evidence until live cutover is signed off.

## Current acceptance limits

Local end-to-end fixture tests and two offline rehearsals using actual historical Stable/RC binaries passed. No live App/journal provisioning, actual prepared hosted build/native crosswalk, isolated write fault injection or first production unified publication has been signed off. Additional gate review is not fully automated. The legacy paths remain necessary compatibility wrappers until those gates pass; the new route selector does not establish actual live GitHub exclusivity for older workflow revisions. The first next public release is a separate explicit authorization after the migration acceptance, not part of this PR.
