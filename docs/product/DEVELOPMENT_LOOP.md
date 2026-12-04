# Permanent core: sustainable Agent development loop

**2026-11-15 delivery/verification order (does not weaken the product):** [S3/S4/S5 reallocation](../history/development/S3_S4_S5_MINIMAL_REBALANCE_2026-11-15.md). S3 delivers safe File List/Read/exclusive Create plus a **supervised single-Agent** Guest Git test FAIL→fix→PASS without peer/forward and without unattended OAuth token refresh; unsafe file replace/delete remain typed UNSUPPORTED. S4 completes #148 stable OAuth actor, native Create/Delete recovery and network/peer/forward. S5 proves the **full** originally described two-Agent handoff/TC-015/016, #151 postrestart fate, hosted networking and release. The final full seven-step loop below is still the product acceptance target, not an S3-only delivery gate.


BoxWeave enables a coding Agent to create and manage an owned Linux container, develop and test code, recover outputs, fix problems and rerun acceptance. This must work in independent L0/L1/L2 installations when native Incus/kernel prerequisites permit. It does not require a resident Guest Agent, SSH server, general hosted Git service or a separate controller.

## Real minimum workflow

1. **Create** a reviewed Ubuntu LTS Box using `box_create` with configured resource defaults, optional `nesting=true` and default `start=true`. Receipt is async and contains original Tracking ID/operation ID. Do not call the Box ready until native state and guest Exec readiness are observed.
2. **Fetch source** using a guest `git clone` through typed `box_exec`, installing build tools *inside the guest* as needed. Do not add repository upload or Git credential services to BoxWeave. Private repo secrets must not appear in controller logs.
3. **Read/edit basic files** with bounded `box_file_list`, `box_file_search`, `box_file_read`, `box_file_apply(mode=create)` and staged `box_file_transfer`. Conditional replace/delete remain UNSUPPORTED without safe native point-of-use validation. For patches and larger refactors use guest Git/shell commands via `box_exec`; do not maintain a text-patch parser.
4. **Build/test** via guest-root async `box_exec` with typed argv, bounded guest cwd/env/timeout/stdout/stderr; no host shell. Use `operation_get(wait_ms)` for bounded read-only progress/phase/error summaries and `operation_output_get` for capped original output and exit status after reconnect.
5. **Fix/retest:** a nonzero guest test exit is a completed failed test, not a lost transport result. Correct the file and rerun. Use `operation_cancel` for proven queued-undispatched cancellation; active Exec cancellation is not supported by the verified path. Preserve UNKNOWN until native evidence resolves it; never duplicate a possibly dispatched action.
6. **Publish for testing when needed:** start a persistent Hello World/API server under the **guest's own normal service manager** (e.g. systemd) via bounded guest Exec; a command that exits does not itself guarantee a lasting service, and BoxWeave does not supervise guest processes. Native `port_forward_create` maps a chosen host TCP/UDP port to an owned Box port. Its loopback default is not LAN-accessible; explicitly bind an L0 LAN IP and test from a separate LAN machine (host firewall/routing may block it). If test service A must privately call B, `box_peer_set` temporarily allows directional A->B; revoke when done. There is **no Caddy**, managed domain, proxy or custom network ACL editor.
7. **Verify independently:** preserve source SHA, installed binary/module versions, exact Box UUID, idempotency key, original Tracking/Operation IDs, output/exit and native Box/forward/peer post-state. After a failed `box_delete`, read the original Operation stage, Box state and surviving/removed forward separately; do not blindly retry or erase the evidence. Repeat inside an appropriately nested Box to validate a candidate BoxWeave without altering the outer controller.

## Explicitly not necessary

Bounded file search/transfer, owned images, clones, root snapshots/backups and independent volumes extend the core workflow. See [the tool catalog](../design/MCP_TOOLS.md). A built-in patch engine, unbounded transfer, independent diagnostics service, special IDE, tenant/RBAC, per-Box Tokens, process supervisor, idle auto-wake, website manager, Caddy and general backup orchestration are outside current scope.

## Security and acceptance

Any independently revocable, explicitly approved management credential may Exec as guest root and therefore edit any guest files allowed by Incus confinement; another authorized Actor may also read managed guest files and output (sensitive). There is no viewer role or separate file/read Tool permission tier. Never grant host filesystem or foreign Project/Box/port/peer authority.

Test the complete create -> clone -> file read/change -> deliberate failing guest test -> inspect original output -> correct -> successful test -> demonstrate owned port forwarding and peer allow/revoke -> independently verify and delete owned test resources. Test native race/unsupported file semantics, unsupported isolation, client disconnect, lost native receipt, token revocation, nested L1/L2 behavior and real resource cleanup.

See [MCP catalog](../design/MCP_TOOLS.md), [native tool contracts](../design/MCP_TOOL_CONTRACTS.md), [operations](../design/OPERATIONS.md) and [permanent boundary](../decisions/PRODUCT_BOUNDARY.md).
