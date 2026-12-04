# BoxWeave documentation

Choose a guide based on what you want to do. Historical engineering records are retained separately from current instructions.

## Use BoxWeave

| Goal | Guide |
| --- | --- |
| Understand what BoxWeave does | [README](../README.md), [product definition](product/PRODUCT.md) |
| Install and create a first Box | [Quick start](getting-started/QUICK_START.md) |
| Prepare a host or configure OAuth | [Detailed installation](getting-started/MANUAL_INSTALL.md) |
| Build, test, manage files, connect Boxes | [Usage guide](getting-started/USE_BOXWEAVE.md) |
| Upgrade or retire a controller | [Existing installations](getting-started/MANUAL_INSTALL.md#existing-installations) |
| Diagnose or recover interrupted work | [Doctor/Recover](process/DOCTOR_RECOVER.md), [UNKNOWN recovery](process/UNKNOWN_MANUAL_RECOVERY.md) |
| Check release availability or version changes | [Current stable distribution](../CURRENT_STABLE_RELEASE.md), [Status](STATUS.md), [Releases](https://github.com/vanishs/boxweave/releases), [versioning and client refresh](process/VERSIONING.md) |
| Test an installed controller | [Python acceptance](verification/MCP_PYTHON_ACCEPTANCE.md), [Agent acceptance](verification/MCP_AGENT_ACCEPTANCE.md) |
| Understand terminology | [Glossary](GLOSSARY.md) |

## API and design reference

| Topic | Reference |
| --- | --- |
| MCP | [Tool catalog](design/MCP_TOOLS.md), [contracts](design/MCP_TOOL_CONTRACTS.md), [binding](design/MCP_BINDING.md) |
| Product boundary | [Scope](product/SCOPE.md), [requirements](product/REQUIREMENTS.md), [boundary](decisions/PRODUCT_BOUNDARY.md), [defaults](decisions/DEFAULTS.md), [decisions](decisions/DECISIONS.md), [operational policies](decisions/P0_OPERATIONAL_POLICIES.md) |
| Runtime | [Architecture](design/ARCHITECTURE.md), [Incus integration](design/INCUS_INTEGRATION.md), [technology](design/TECH_STACK.md), [guest management](design/GUEST_MANAGEMENT.md), [security](design/SECURITY.md), [nesting](design/NESTING.md) |
| Network | [Network design](design/NETWORK.md) |
| Durable work | [Operations](design/OPERATIONS.md), [tracking](design/TRACKING_CONTEXT.md), [continuity](design/AGENT_OPERATION_CONTINUITY.md), [development loop](product/DEVELOPMENT_LOOP.md) |
| Maintenance | [Dependency lifecycle](process/DEPENDENCY_LIFECYCLE.md) |

## Develop and verify

| Topic | Reference |
| --- | --- |
| Contribute | [Contributing](../CONTRIBUTING.md), [agent instructions](../AGENTS.md), [workflow](development/AGENT_WORKFLOW.md), [implementation plan](process/IMPLEMENTATION_PLAN.md) |
| Recent delivered work | [Deployment lifecycle](development/UNIVERSAL_DEPLOYMENT_LIFECYCLE_PLAN.md), [capability composition](development/MCP_CAPABILITY_COMPOSITION_C11.md), [Project repair and recovery](development/DOCTOR_PROJECT_REPAIR_UNKNOWN_DISCARD.md) |
| Verification | [Quality gates](process/QUALITY_GATES.md), [acceptance ledger](development/CONSOLIDATION_ACCEPTANCE.md), [acceptance](verification/ACCEPTANCE.md), [continuity](verification/CONTINUITY_ACCEPTANCE.md), [risks](verification/OPEN_RISKS.md), [versioning](process/VERSIONING.md) |
| Stable release preparation | [Active #170 plan](development/V1_STABLE_PUBLICATION_PLAN_2026-11-21.md), [draft release notes](development/V1_0_0_RELEASE_NOTES_DRAFT.md) |
| Release automation | [Operator guide and migration](process/RELEASE_OPERATIONS.md), [One-click RC and stable release plan](development/ONE_CLICK_RELEASE_AUTOMATION_PLAN.md), [publication and metadata closeout](process/RELEASE_CLOSEOUT.md) |
| Optional MCP coverage suite | [Agent guide](verification/MCP_AGENT_ACCEPTANCE.md), [Python guide](verification/MCP_PYTHON_ACCEPTANCE.md), [scenario reference](../tests/mcp/README.md), [coverage and release audit](verification/MCP_RELEASE_COVERAGE_AUDIT.md), [development/evidence](development/MCP_ACCEPTANCE_SUITE_RESEARCH_AND_PLAN.md) |
| Optional developer tools | [Toolbox](../dev/README.md), [asset index](../dev/INDEX.md) |
| Historical records | [Archive](history/README.md), [consolidation](development/CONSOLIDATION_PLAN.md), [BDH plan](development/BDH_DEVELOPMENT_PLAN.md), [upstream references](research/REFERENCES.md) |

This is a navigation map, not a required reading sequence. Current source, the installed tool schemas and matching release contracts determine behavior. Dated reports describe their original evidence; publication and native acceptance are separate.
