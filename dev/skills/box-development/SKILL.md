---
name: box-development
description: Choose an authorized development environment and preserve native ownership.
---

# Box development

## Reuse-first iteration
Reuse the existing suitable authorized workspace, including nested Boxes; local checkout, VM and CI are valid. Do not require a fresh Box, empty unrelated Project inventory or matching topology merely for functional testing. Observe versions, permissions and environment differences; accept the actual verified result within its scope. Investigate environmental differences when a test fails. Creating or reusing owned nested development Boxes is an ordinary choice when it serves the requested build, installation or acceptance. For an authorized L1/L2 remote-client test, an independently authenticated MCP endpoint and its supported temporary tunnel are part of the lab setup; no additional BDH approval is needed for steps already in scope. Actual product preconditions, parent-host boundaries and client/platform authorization remain binding.

## Bounded guest source transfer
Use supported guest file/exec mechanisms and preserve original receipts. Verify exact destination and content digest. Optional `python3 dev/transfer_plan.py --help` provides a local planner; it is not authorization.

For unusually large inputs or a proven input error, consult the actual installed tool contract or matching source. Use normal supported source delivery and output pagination when useful. Do not carry version-specific numeric limits or historical failures forward as general workflow requirements.

## Direct MCP orchestration
Use actual tool discovery and exact resource identities. Resolve an uncertain effect through the original Operation before further dependent work. Bound observations, avoid blind replay, and report unavailable capabilities.

If a restarted process is active but its endpoint is unavailable, check
endpoint readiness before reconnecting. Assess cleanup against the actual
task's requirements rather than automatically adding it to every witness.
