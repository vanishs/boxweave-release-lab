# MCP acceptance with an Agent

Use this guide when an Agent already has an authenticated BoxWeave MCP connection and the owner requests coverage testing. It is an optional execution route, not an additional release gate. For a controller-local Python run, see [Python acceptance](MCP_PYTHON_ACCEPTANCE.md). Both routes share the [scenario definitions](../../tests/mcp/README.md).

## Start here

1. Identify the exact authorized endpoint/connector and target controller. Call host_status and discover its current tools. Record version, commit, binary SHA-256, schema, Project, native readiness, and relevant capacity; a cached connector name is not installed identity. Do not read or request credentials in chat.
2. Select the profile: smoke for read-only Project review, affected for named cases/tags, full for the 19 portable cases, or specialist for the existing native evidence lanes. Read the matching manifests, not the entire history. The Python offline plan is an optional way to list all cases and required inputs; the Agent can read the files directly.
3. Obtain the applicable owner authorization for mutations and use fresh disposable owned fixtures, not an existing application Box. Full and affected mutation cases use one or two shared running fixtures as declared, with self-contained cases creating their own resources. Record their exact Create originals, UUIDs and names; wait for readiness. Network cases require Python 3, curl and ip inside the disposable guests, and a free authorized host loopback port for the Forward. Do not infer host packet reachability from a guest-only result.
4. Execute each JSON step's actual tool, resolved arguments, wait and assertions. Keep exact captured values and typed JSON values. Use a unique run identity for each scenario, and use its derived idempotency keys and work_ref. A capture is available only after the step passes. For a wait, follow the original receipt, record terminal state and separate native/guest evidence. Do not equate dispatch, operation success and guest exit success.
5. Check every declared assertion against the actual response. An expected refusal passes only for the documented typed error and admission semantics; a generic error is not sufficient. If a connector exposes only text or loses fields needed for an assertion, record the limitation. Never manufacture a receipt, infer an unobserved field or claim raw MCP ResourceLink envelope coverage from a rendered connector result.
6. Reconcile uncertain originals and preserve their journals; do not replay or delete uncertain dependencies. Continue genuinely independent work when its prerequisites are intact. After passing dependent cases, stop/delete only verified test fixtures and verify exact absence. Never delete pre-existing Boxes to tidy the Project.

## Choose scenarios

| Scope | Canonical source |
| --- | --- |
| Read-only review | [p5-readonly.json](../../tests/mcp/p5-readonly.json) |
| Seven representative P3 cases | [v1.json](../../tests/mcp/v1.json) |
| Seven deeper P4 cases | [p4.json](../../tests/mcp/p4.json) |
| P7 inventory, staged Artifact, fixture observations and Snapshot expiry | [p7.json](../../tests/mcp/p7.json) |
| Native fault/recovery/quota specialists | [p5-specialists.json](../../tests/mcp/p5-specialists.json) (evidence index, not a portable executable) |

Use the [suite README](../../tests/mcp/README.md) for per-case fixture requirements and specialized wire probes. Do not run fault injection, physical quota tests or CLI/root maintenance through a shared production Project simply to reproduce historical evidence.

## Record and report

Record the scenario revision, candidate identity, executor (Agent), environment, case/step ID, resolved sanitized arguments or hash, original IDs, wait/guest result, assertions and verdict, elapsed time, cleanup, and remaining uncertainty. Keep PASS, FAIL, BLOCKED and SKIP distinct. A successful expected refusal is not a successful mutation. If using a modified semantic probe, identify the difference rather than marking the exact JSON as executed.

Summarize planned versus passed tools, coverage labels, cases, steps and assertions with their denominators. A 37/37 representative catalog is not 100% of actions, parameter boundaries, fault modes or the product release contract. Attach exact receipts and safe observations; raw tokens and arbitrary guest contents do not belong in evidence. See [coverage and stable-release audit](MCP_RELEASE_COVERAGE_AUDIT.md) and [current acceptance](ACCEPTANCE.md) for required native/release checks and [development record](../development/MCP_ACCEPTANCE_SUITE_RESEARCH_AND_PLAN.md) for scoped historical evidence.

A typical owner request is: "Run the BoxWeave MCP smoke profile on this authorized connector, report the candidate identity and all four scenario steps, and do not mutate resources." Select full explicitly when disposable resource creation and deletion are intended.
