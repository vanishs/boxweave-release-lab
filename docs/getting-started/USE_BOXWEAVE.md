# Connect and use BoxWeave

[Quick start](QUICK_START.md) · [Installation](MANUAL_INSTALL.md) · [MCP tool reference](../design/MCP_TOOLS.md)

BoxWeave gives an authorized MCP client infrastructure tools, not a preprogrammed development workflow. Tell your agent what to accomplish; it discovers the installed tool schemas and combines them to do the work.

## Connect an MCP client

Use the local Streamable HTTP endpoint at `http://127.0.0.1:18650/mcp` with a Bearer credential, or your own HTTPS origin followed by `/mcp` with embedded OAuth. See [quick start](QUICK_START.md#3-connect-a-client) and [OAuth setup](MANUAL_INSTALL.md#connect-a-remote-oauth-client).

Each credential grants full management of the controller's owned resources and is independently revocable. Use a trusted client and never put passwords or tokens in prompts or source control. To revoke a local token, use the installed `token-revoke` command with its exact ID; use `oauth-list-grants` and `oauth-revoke-grant` for OAuth grants. Check installed command help.

After authorization, discover the installed tools and call `host_status` and `box_list`. The current source has 37 tools; actual discovery and version govern your calls.

After an upgrade, compare `host_status` with the target version and commit. In `1.X.Y`, a changed X indicates a changed MCP contract; refresh or rediscover tools as needed. A Y-only change normally does not require a refresh; a different RC can still change discovery or behavior. If the running build is correct but the client shows stale tool definitions, use its supported refresh/reconnect mechanism and verify the catalog again after normal propagation. Valid credentials do not automatically need replacement. See [versioning and client refresh](../process/VERSIONING.md#mcp-client-refresh-after-upgrade).

## Work with Boxes

| Goal | Useful tools |
| --- | --- |
| Create and inspect | `box_create`, `box_list`, `box_get`, `box_wait_ready` |
| Manage resources and power | `box_update`, `box_start`, `box_stop`, `box_delete` |
| Build and test | `box_exec`, `box_file_list`, `box_file_search`, `box_file_read`, `box_file_apply`, `box_file_transfer` |
| Observe | `box_log_read`, `box_get`, `host_status` |
| Reuse or preserve environments | `box_clone`, `box_snapshot_apply`, `box_backup_apply`, `box_import`, `box_rebuild`, `image_list`, `image_apply` |
| Manage storage and portable data | `volume_list`, `volume_apply`, `artifact_read`, `artifact_apply` |
| Connect workloads | `box_peer_set`, `port_forward_list`, `port_forward_create`, `port_forward_delete` |
| Follow or recover work | `operation_get`, `operation_list`, `operation_output_get`, `operation_cancel`, `box_activity_get`, `operation_recover` |

### Develop a project

> Create a development Box and a separate test Box. Clone my repository using an approved access method, install dependencies, run the tests and report the actual failures. Fix the code in the development Box and retest.

Use guest Git and Exec for ordinary code edits. Keep the reusable idempotency key and original Operation ID for each mutation. Use exact owned Box UUIDs for subsequent calls and wait for readiness before executing commands. Check the actual guest exit code separately from operation status.

### Reuse an environment or preserve data

> Stop my development Box and clone it into a new test Box. Keep the original. Create an independent volume for the test data and attach it to the new Box.

A clone has a fresh Box identity and network policy. Root snapshots and backups are not automatic copies of independent volumes. For root restore/rebuild, stop and inspect the target, review data replacement and follow the installed contract. For portable data, export a supported backup or image to a sealed Artifact, then import into a new Box where supported. See [tool contracts](../design/MCP_TOOL_CONTRACTS.md) for exact restrictions, attachment and staging rules.

### Inspect files and move data

Use file list/stat/tree and bounded filename, text or regex search; inspect completeness before assuming a file is absent. Read bytes, text, lines, head, tail or digest, including ordered batch reads. Use explicit coverage and partial reasons. Ordinary read and create content is bounded to 64 KiB per call; staged file transfer supports up to 128 MiB with negotiated chunks up to 1 MiB. Artifact reads have their own limits. Use the installed schemas rather than assuming one limit applies to everything.

Exclusive create, mkdir and ordered batch_create are supported; partial effects are recorded and not rolled back. Conditional replace/delete is unsupported, and literal preview is read-only. Use guest Git or Exec for normal edits. Stopped ordinary rootfs access depends on matching ready storage and actual confined native file admission; do not assume every backend or lifecycle state supports every file operation.

## Connect workloads

> Create an app Box and a database Box. Allow the app Box to reach the database Box privately, without granting the reverse direction. Test the actual application connection.

Peer grants are directional and apply only to owned Boxes. Private communication is denied by default; outbound internet for ordinary image creation is enabled unless explicitly disabled.

For access from outside the Box, a native TCP/UDP forward maps a host listener to a guest port. The default bind is loopback. LAN or public binds require explicit acknowledgement and operator-approved policy. Verify the service from the intended client: a native forward is not proof that the application is listening or reachable.

## If work is interrupted

Find the original Operation ID using `operation_list` or `box_activity_get`. Read its status with `operation_get` and original Exec output with `operation_output_get`. Output retention is bounded.

An UNKNOWN operation means its final effect could not yet be proved; it is not a Box power state. Let supported automatic reconciliation work, or inspect the exact original using `operation_recover`. Use supported reviewed recovery modes only for eligible operations and their original evidence. RC19 also provides fixed Project repair and explicit abandonment of an eligible UNKNOWN Create through reviewed MCP recovery and local CLI. Do not blindly replay, erase or adopt an uncertain effect. For installed-service, authorization or offline recovery issues, follow [Doctor and Recover](../process/DOCTOR_RECOVER.md).

## Optional MCP Resource reads

Clients supporting MCP Resources can follow typed file links returned by supported file tools. Links are reauthorized and resolve to whole files up to 64 KiB; they are not immutable snapshots or public download URLs. For unsupported clients or larger files, use bounded file reads or the matching transfer workflow.

## P3 bounded read workflows

For detailed version-specific read modes, batch behavior and coverage, see [MCP tool contracts](../design/MCP_TOOL_CONTRACTS.md) and the [original P3 evidence](../development/NATIVE_FILESYSTEM_P3.md).

## Clean up

Keep any data or artifacts you need. Review attachments, forwards and peers, stop the Box, and delete only the intended owned resource. The supported dependency-aware delete path can remove confirmed owned forwards and peers as part of its original operation; inspect its receipt and final state. Independent volumes, images and artifacts have their own lifecycles.
