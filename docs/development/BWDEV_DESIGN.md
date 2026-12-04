# bwdev: script-first development toolbox

**Historical design record:** The [merged BDH development plan](BDH_DEVELOPMENT_PLAN.md) documents #193. The version sections below describe earlier increments, not current tasks or rules. Current behavior comes from the checked-out CLI and [toolbox](../../dev/README.md); [AGENTS.md](../../AGENTS.md) defines stable boundaries. In particular, since #202 commit 45e50d4, `start` and `work plan` do not load learning history by default; use explicit `--inbox` for scoped review. Historical work-envelope requirements apply only when that protocol is selected.

Original status: v0.6 candidate in stacked PR #192; source-tree CLI, no runtime or service change.
Read [BDH design](DEVELOPMENT_HARNESS.md) for the approved full framework and
[developer entry](../../dev/README.md) for the currently usable subset.

## Decisions

- Box First (not Box Required): use an authorized reusable Box and isolated
  Git worktree when useful; Local/VM/CI remain supported.
- Script First: Python standard library and argparse; small Shell wrappers
  only where appropriate. Modify and test immediately, without a build or
  installation step. Evaluate a compiled tool only for a demonstrated
  performance, reliability, portability or deployment need. Product Go
  architecture is unchanged.
- Thin dispatcher and independent command modules: each module supplies a
  register/run interface. Reuse Git, existing Makefile, scripts, GitHub and
  MCP rather than duplicate them. No service, database, auto-update,
  scheduler, provider-specific model integration or third-party dependency
  is required. The checkout pins the tool version.
- Convention first, progressive disclosure, evidence first and small
  batches. Use JSON for structured output and Markdown for knowledge.
  Keep one canonical asset; discover rather than copy it. No arbitrary
  shell execution or automatic retries of a native mutation.
- External tools: experiment in authorized isolated Box, check license,
  versions, dependencies and outcomes before adoption; retain replaceable
  adapters and native alternatives. Evaluate with real tasks, not popularity.

## Engineering precedents and research

These are design inputs, not claims that their results transfer to BoxWeave.
Traditional engineering systems are long-established; agent studies and
newer tools are more recent, often benchmark-specific. No external code
or dependencies have been imported or tested in this increment.

| Source | Adopt or evaluate |
| --- | --- |
| [Chromium depot_tools](https://chromium.googlesource.com/chromium/tools/depot_tools) | Script toolbox, independent commands, Git wrappers; do not copy automatic updates |
| [Mozilla Mach](https://firefox-source-docs.mozilla.org/mach/index.html) | Lightweight Python dispatcher, command modules and shared conventions |
| [Android Repo](https://source.android.com/docs/setup/download/source-control-tools) | Reuse Git rather than replace it |
| [LLVM lit](https://llvm.org/docs/CommandGuide/lit.html) | Discover tests, focused reruns, retain mandatory full gates |
| [Bazel test encyclopedia](https://bazel.build/reference/test-encyclopedia) | Explicit prerequisites, isolation and reproducibility |
| [Google release engineering](https://sre.google/sre-book/release-engineering/) | Candidate identity, traceable evidence and controlled releases |
| [DORA small batches](https://dora.dev/capabilities/working-in-small-batches/) | Deliver each useful increment immediately |
| [pre-commit](https://pre-commit.com/), [Nox](https://nox.thea.codes/) | Register existing tools and composable test sessions; evaluate before adding dependencies |
| [Spec Kit](https://github.com/github/spec-kit), [OpenSpec](https://github.com/Fission-AI/OpenSpec), [Beads](https://github.com/gastownhall/beads) | Evaluate specifications, task dependencies and persistence only where existing Git/PR records are insufficient |
| [CLI Guidelines](https://clig.dev/) | Help, explicit failure codes, noninteractive and machine-readable results |
| [Parnas, modular decomposition (1972)](https://doi.org/10.1145/361598.361623) | Hide independent implementation decisions behind small modules |
| [Rothermel and Harrold, safe regression test selection (1997)](https://doi.org/10.1145/248233.248262) | Conservative selection; full independent acceptance remains authoritative |
| [SWE-agent](https://arxiv.org/abs/2405.15793), [Agentless](https://arxiv.org/abs/2407.01489) | Useful tool interfaces and bounded deterministic workflows can improve task execution |
| [SWE-bench](https://www.swebench.com/) | Frozen historical task inputs, independent tests and no answer leakage |
| [SkillsBench](https://arxiv.org/abs/2602.12670), [context-file evaluation](https://arxiv.org/abs/2602.11988) | Evaluate skill/context benefit rather than accumulate indiscriminately |
| [OpenAI harness engineering](https://openai.com/index/harness-engineering/), [Anthropic long-running harness](https://www.anthropic.com/research/effective-harnesses-for-long-running-agents) | Repository navigation, explicit checkpoints, continuous improvement |

## v0.1 contract

Run from a normal source checkout: `python3 dev/bwdev --help` or executable
`dev/bwdev` where supported. Python 3.10+ and Git for source observation;
no Python packages, Make or Go needed merely to use the CLI. The dispatcher
resolves its checkout from the script location, not the current directory.
The global `--json` flag precedes the command. Exit 0 means only that the
stated observation/capture succeeded; 1 means blocked or review required;
2 means invalid input or observation error (argparse syntax errors use its
normal stderr usage output). No exit code is product acceptance.

- `doctor [--require git|go|make|base]`: actual tool availability/version,
  Git commit, branch, worktree, origin/v1 availability; optional prerequisites
  become blockers only when required. No installs, native checks or network
  fetch; native readiness remains UNKNOWN. Go presence is not proof of the
  pinned toolchain or test readiness.
- `context --path internal/install --query recovery`: read the existing
  asset index, discover local skill headers, find nearby AGENTS.md and their
  linked assets, rank by explicit path conventions and literal tokens.
  Default limit eight recommendations; `--all` enumerates registry entries.
  Unindexed skills are Candidate, stale/deprecated/rejected entries are
  not recommended, duplicate or missing references in parsed registry rows and invalid skill headers fail closed.
  This is a small deterministic index, not full semantic retrieval or a
  substitute for reading applicable rules. Skill headers currently accept
  the simple name/description format used by this repo; richer YAML is
  deferred until justified.
- `checkpoint capture FILE ...` / `checkpoint check FILE`: explicit
  version-1 JSON, compatible field meanings with the existing client-owned
  checkpoint contract. Capture uses exclusive file creation (no overwrite);
  check validates basic fields and compares observed Git SHA and clean/dirty
  state. Box identity, original operations, dirty/unknown state and changed
  source require separate review. Never auto-resume, replay, claim ownership,
  validate evidence authenticity or mark acceptance. A crash during capture
  can leave a partial file; it must fail validation. Write to a fresh path
  and persist an approved copy outside the Box. A filename or successful
  check is not a lock, remote sync or proof of clean state at a later time.

The primary entry, task templates, manual learning inbox and verification
skill remain usable without this CLI. Existing CI discovers
`scripts/test_bwdev.py` with the offline Python suite; `make test-bwdev`
is a convenience for environments with Make. Direct Python invocation is
the equivalent focused test. No runtime/native test result is inferred.

## Rolling capability increments

| Increment | Usable scope and gate |
| --- | --- |
| v0.1 (this PR) | Dispatcher, doctor, deterministic context, initial checkpoint capture/check; offline regressions, Box command demo, separate-process handoff simulation |
| v0.2 (implemented local subset) | Task DAG, ready work, immutable local revisions and checkpoint references; remote reconciliation and distributed claims remain manual |
| v0.3 (implemented local subset) | Change-scope plan, fixed source-only registry, local evidence capture and identity comparison |
| v0.4 (implemented local subset) | Structured candidates, exact deduplication, reviewed lifecycle records, source/asset drift audit |
| v0.5 (implemented) | Composed start/resume/status/finish, prerequisite recipes, exact-head CI read adapter, learning feedback and deterministic Eval |
| v0.6+ | Comparative Agent evals, provisioning recipes and external integrations based on demonstrated need |

Each increment is useful on normal product work immediately. Version labels
are capability milestones, not a release schedule. Fix small tool problems
in the task that discovers them; larger changes receive separate PRs.
Keep compatibility where practical, update help and tests together,
and record learning dispositions at task boundaries. Do not wait for the
entire roadmap or claim an Agent productivity gain without comparative evals.

## v0.2 task continuity

Use the optional task subcommands with explicit JSON spec and local history directory. IDs and dependencies must form a bounded acyclic graph. A dependent task becomes ready only after its prerequisites are RECORDED. This state means a caller recorded a result, not that evidence has been independently verified. Reopen dependencies only after downstream active/recorded states are reconciled. Each transition requires the expected revision and a note; optional checkpoint references use the existing checkpoint contract. New revisions use a flushed temporary file and exclusive hard-link publication on a supporting local filesystem. A conflict rejects without overwriting. Local revision protection is not a distributed lock, power-loss durability proof or authorization. If initialization is interrupted, inspect the incomplete directory rather than overwrite or retry blindly. Save histories outside the Box via authorized Git/PR; compare divergent copies manually.

## v0.3 verification toolbox

Use verify plan to inspect local origin/v1 merge base and actual change paths including index and untracked files; reuse the CI docs-only classifier where available. Missing/unknown context means FULL_OR_UNKNOWN. This is planning only; the authoritative CI check is unchanged. verify run CHECK DIRECTORY explicitly executes one registered offline source check with a bounded timeout, no shell interpolation and no native mutations. Output is hashed, not persisted or exposed by default; execute the underlying registered script directly for diagnostic output. Capture observed HEAD/worktree before and after. Only two clean observations of the same SHA qualify for CLEAN_HEAD_OBSERVED; this is not a guarantee against intermediate concurrent edits or ignored file changes. Dirty or unknown state is UNBOUND. verify inspect compares the record to current clean HEAD, without authenticating the record or proving independent CI/native acceptance. Each evidence directory is immutable and locally published; reruns require a fresh directory. Full CI/release and applicable installed/native gates remain mandatory.

## v0.4 learning toolbox

Use learn capture/list/audit/review with an explicit local inbox. Each candidate is a separate immutable revision history. Capture requires a stable ID, work ref, observation, evidence reference, canonical/planned asset path, validation plan and L1-L5 change class. Never store secrets or raw private dialogue. Exact normalized observation plus canonical asset path is the deduplication fingerprint; semantic duplicates and concurrent captures under different IDs require review. Audit flags duplicate records, missing/changed reviewed asset bytes and changed/dirty/unavailable source. Dispositions are caller-recorded CANDIDATE, DEFERRED, VERIFIED, ACTIVE, STALE, DEPRECATED or REJECTED, with bounded transitions; verification and activation require explicit review and evidence refs, L4 independent review and L5 owner ref. Activation requires unchanged asset and same clean source as verification. The CLI does not authenticate references, change the asset/index, grant permission or promote automatically. Keep active histories outside the observed source checkout; record-only commits also change HEAD and may require a fresh review. Persist sanitized histories with existing Git/PR coordination, not a new database.

## v0.5 integrated workflow

Current optional workflow: start reports environment observations and context, and initializes local task history when explicitly requested even if the profile reports missing prerequisites. This does not establish native readiness. Historical learning review is opt-in. Resume/status summarize existing local history; a checkpoint is optional and known original effects still require reconciliation. Ordinary finish reports missing auxiliary records separately and returns SUMMARY_ONLY when no known issue remains, not product acceptance or structured closure. The historical v0.5/v0.6 structured closure remains available when explicitly selected; preserve its identity, evidence and feedback checks. Export of a local summary is optional and never publishes or authorizes effects. Task replan retains its record-integrity checks.

CI: supply --repo OWNER/REPO --sha EXACT_HEAD --pr NUMBER --base-sha EXACT_BASE --snapshot FILE, or explicit --live with an authorized gh installation. Snapshot schema 1: repository, head_sha and runs containing GitHub id, path, event, head_sha, status, conclusion and pull_requests with number/base.sha/head.sha. Only matching current PR runs qualify; cancelled, missing, ambiguous and pending are distinct from reported success. Check jobs/artifacts separately. Default full scope; quality-only requires actual policy review and never changes CI.

Verification explicitly rejects empty discovery, reserves a fresh evidence directory before running, and optionally retains a private local log (--retain-log) with digest checks. Old command records remain historical; registry argv changes require new evidence. Never publish raw logs blindly. Eval covers fixed behavior cases, not Agent productivity.

Self-evolution: learn next identifies candidates/stale assets; start surfaces related candidates. Implement the smallest useful improvement under existing authority, run targeted tests and eval, then learn attach with expected revision, implementation ref and validation evidence. This records the asset digest while keeping the candidate unpromoted. Audit detects drift; review through existing PR/change-class rules. No automatic code generation, promotion, scheduling or merge.

## v0.5.1 universal task entry and dual loops

The portable work plan/check/begin/boundary/resume/export commands share local immutable revisions with existing tools, but do not require a target checkout or impose development CI on support. Control source is not target identity. Guidance, operational, diagnosis, development, research, release and harness kinds select relevant contracts; small guidance need not create records. Boundary envelopes preserve work identity, scope, evidence and original Operations; require a learning disposition. UNKNOWN cannot be cleared by status changes. Export is local only; remote storage needs explicit authorized persistence. See [remote entry](../../dev/examples/REMOTE_ENTRY.md). Existing development gates are unchanged.

Learning adds optional domains/signals/task kinds, qualitative impact/effort, distinct observations and deferral reason/condition. learn next selects by path, tags, query and task kind; relevant deferred records reappear with match reasons, not automatic effects. Repeated exact evidence is refused, work refs are caller labels not independent recurrence. Attached implementations prompt review. Work plan and start use the same selection logic. The historical v0.5.1 finish accepted additional related candidates when the work ref was linked; v0.6 requires the exact structured association instead. Existing records remain readable. See [dual-loop plan](BDH_DUAL_LOOP_DELIVERY_PLAN.md).

## v0.6 reliable material feedback

See the [E1-E4 plan](BDH_V06_RELIABLE_EVOLVE_PLAN.md) and
[protocol usage](../../dev/README.md#material-feedback-protocol-v06-candidate).
New work histories start with feedback_protocol 1. Validate every revision
and transition; preserve original facts/evidence and original Operations.
Require feedback for listed materially used assets, resolve canonical IDs
or file paths, reject alias/evidence duplicates, and reconcile current
candidate links with exact observations. A corrected decision can replace
a current link without erasing its earlier revision. Legacy work is readable
and may be handed off, but cannot close without explicit protocol migration.
Unavailable/malformed inboxes and unresolved reviews cannot close work.
Explicit structured source finish additionally binds work identity, objective, checkpoint attempt,
repository and clean source SHA; existing task, checkpoint, evidence and CI
gates still apply. These are local caller-record consistency checks, not proof
of omitted facts, external persistence, independent recurrence or authority.

The Finish Gate candidate additionally reports CONTINUE_OR_RESOLVE for ready
or WORKING tasks and caller-reported unread required original outputs.
Use --operations-reviewed and repeat --pending-output ID as applicable.
Checkpoint original_operations may carry caller-reported output_review:
PENDING, CONSUMED, or NOT_REQUIRED. Omitted is unreviewed. Status/resume
exposes pending IDs; finish unions them with explicit pending flags.
This neither remotely validates an exit nor clears the independent
original Operation review requirement.
Known pending output and actual inconsistencies remain unresolved; HANDOFF_READY is advisory structured-protocol closure only. Ordinary SUMMARY_ONLY does not imply that omitted records or product checks passed.
It cannot enforce invocation on an external Agent surface.

For the v0.6 feedback candidate, learning read/mutation checks all local
revisions for valid capture identity, observation prefix and lifecycle
transitions. Linked duplicate captures require review. An implementation
digest mismatch blocks a current improvement claim but does not erase an
earlier observed reuse. These are caller-record consistency checks, not an
authenticated or distributed append-only ledger.

L4 review follow-up: work-bound implementation claims record the candidate
attachment event revision, originating work and attempt, exact clean source
commit and changed asset digest, implementation and distinct validation
references. Historical unbound attachment/reuse remains readable without
being a new improvement. A later same-work attempt needs explicit
handoff evidence. Read-time history checks bind the event revision and
reject relabeling of an unchanged attachment. Use separate local record
storage when verifying a clean source; commit sanitized evidence later,
with applicable exact-head CI/review. Exact recorded observations are
checked independently of the proposed disposition; current/represented-attempt
observations may not be omitted. Proposed link corrections require new
review evidence and preserve the earlier revision. Conflicting exact
recorded associations remain pending review; no deletion/rewrite mechanism
or proof of external evidence is introduced.
