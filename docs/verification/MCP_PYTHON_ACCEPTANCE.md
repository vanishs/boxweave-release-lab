# MCP acceptance with Python

The optional one-command entry is [scripts/mcp_acceptance.py](../../scripts/mcp_acceptance.py). Run it on the Linux controller itself, from a complete source checkout or source archive matching the installed release. It uses Python 3.10+ standard library and the existing loopback MCP client, scenario runner and reports; no pip installation is required. The script is not currently installed by the binary installer and this PR is not a published release. See [Agent acceptance](MCP_AGENT_ACCEPTANCE.md) for a connected remote Agent.

## Quick start

Use an already installed and ready BoxWeave controller. From the matching source root:

```sh
python3 scripts/mcp_acceptance.py --plan full
```

Planning is offline. It creates no credentials or resources and does not establish installed PASS.

For an ordinary authorized local operator with an existing credential in BOXWEAVE_MCP_TOKEN or an owner-only token file:

```sh
python3 scripts/mcp_acceptance.py
```

If no credential is supplied, the installed service account or an authorized root operator can let the script obtain its own short-lived credential through the documented local CLI. For example, an operator who already has the applicable sudo authority can explicitly run:

```sh
sudo python3 scripts/mcp_acceptance.py
```

The script does not invoke sudo or request passwords itself. It does not read the controller database, extract another client's credential, or use remote OAuth. The default is a four-step read-only Project review (21 assertions), although issuing and revoking a temporary Actor changes credential state.

For the complete portable suite on an authorized disposable test target:

```sh
sudo python3 scripts/mcp_acceptance.py --full
```

With a supplied credential, root is not needed for the MCP runner. The explicit full or affected option selects the test effects; no manual fixture JSON or output directory is needed. Full includes 19 cases, 273 planned steps and 579 assertions plus two typed expected errors. It can create/stop/delete Boxes, images, backups, snapshots, volumes, forwards and temporary artifacts. Do not run concurrent mutation suites against the same shared Project. Use sufficient free disk, capacity and time. The configured default image must be available or retrievable via the normal BoxWeave image policy; network probes need Python 3, curl and ip in the test image. Missing prerequisites are non-PASS, not automatically installed by the runner.

| Selection | Meaning |
| --- | --- |
| No selection | Read-only smoke |
| --full | All portable cases, including mutation |
| --affected --case exec-idempotency | One selected case |
| --affected --tag file | Cases matching a tag; combining case/tag intersects selection |
| --plan contract / smoke / affected / full / specialist | Offline plan/index only; affected requires a selector |
| --inspect-run PATH | Offline inspection of a previous run's original journals |

Use --output-dir for a new explicit output directory, --expected-head to require a particular installed source SHA, and --token-file or --token-env to select an existing authorized credential. The latter expects an environment variable name, not a token string. --url accepts only the existing client's supported loopback endpoint; automatic issuance is restricted to the default endpoint. For fixture control, advanced manifests, individual calls and ResourceLink probes, see the [suite README](../../tests/mcp/README.md).

## Credential and resource lifecycle

The local CLI uses the installed boxweave service account's Project. Automatic issuance is attempted once, with a 30-minute TTL. The secret remains in process memory and is not printed, passed as a command argument, or written into reports. The private run directory records an issuance intent before calling the CLI and, when available, the exact credential ID and expiry. The runner checks the authenticated Project, installed identity and observed capacity before scenario effects and after successful cleanup. It revokes only its own known temporary credential on normal exit, error or handled interruption; supplied credentials are never revoked. A failed or uncertain issuance/revocation is reported, not retried blindly. A hard kill or host crash can prevent finalization; the TTL is a backstop, not proof of revocation. If needed, the authorized operator uses the installed credential-management CLI to review and revoke the exact recorded ID. If no ID was returned, review the issuance intent and existing CLI state; do not guess or revoke unrelated credentials.

Shared fixture setup uses the normal BoxWeave Create, readiness and exact returned UUIDs. The runner selects a candidate free loopback port when required (normal native admission still decides ownership/conflict). A/B are reused sequentially only within this run. Self-contained scenarios manage their own resources. After all selected cases PASS, the runner stops/deletes its exact shared fixtures and checks absence; it does not sweep the Project. On failed, blocked, interrupted or uncertain setup/body, it conservatively retains test resources and original journals for review. No new-key replay or inferred cleanup is attempted.

## Reports and interruption

The default run directory is printed at startup, mode 0700 and owned by the invoking account (root when explicitly run under sudo). Read index.json and junit.xml first; the top-level verdict includes temporary credential finalization. The suite subdirectory contains stage indexes, batch.json, per-case JSON/JSONL and JUnit. Each batch writes coverage-audit.json with primary-selector and selected-boundary denominators and separate expected-negative outcomes. Setup/teardown are separate from planned product coverage. A missing index or an incomplete journal never proves success or absence of effects.

```sh
python3 scripts/mcp_acceptance.py --inspect-run PATH_TO_RUN
python3 scripts/mcp_lab.py recover-journal PATH_TO_CASE_JSONL
```

Inspect recorded originals, work_ref and uncertain steps, then use an authorized operator's ordinary recovery/inspection path to reconcile actual state. A revoked Actor may require the documented reviewed offline CLI recovery. Never resume by submitting the same uncertain operation under a new key. Do not remove existing resources or a disputed original. For exact procedures see [UNKNOWN recovery](../process/UNKNOWN_MANUAL_RECOVERY.md) and [Doctor/Recover](../process/DOCTOR_RECOVER.md).

Exit 0 means executed PASS or an explicitly offline successful plan/inspection; 1 means executed non-PASS; 2 means invalid selection or failure before a run directory/report can be completed; 130 means a recorded interruption. Inspect report scope, not just the exit code. For the explicit coverage plan, run `python3 scripts/mcp_coverage.py`; see the [coverage and stable-release audit](MCP_RELEASE_COVERAGE_AUDIT.md). No full portable run establishes all release requirements. Specialist evidence, public OAuth/SDK behavior, physical storage/quota and final exact-source release gates remain separate; see [acceptance](ACCEPTANCE.md) and [P6/P7 development record](../development/MCP_ACCEPTANCE_SUITE_RESEARCH_AND_PLAN.md).
