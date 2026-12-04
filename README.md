# BoxWeave

**Give your AI agent a Linux workspace of its own — or an entire set of connected workspaces.**

BoxWeave is a self-hosted MCP server for creating and managing Linux containers with [Incus](https://linuxcontainers.org/incus/). Connect an MCP-capable AI client to your own server, describe what you want to build, and let it work inside isolated, persistent environments called Boxes.

No guest agent or SSH setup is required. Your AI client can run commands, work with files, build software and retrieve results directly through MCP. You keep control of the host and decide which clients may manage your Boxes.

[Quick start](docs/getting-started/QUICK_START.md) · [Download RC19](https://github.com/vanishs/boxweave/releases/tag/v1.0.0-rc.19) · [What you can do](#what-you-can-do) · [Documentation](docs/INDEX.md)

## Why BoxWeave?

- **Real development environments:** install packages, clone repositories, compile code, run tests and keep the workspace for another session.
- **More than one sandbox:** separate your application, database, build worker and test environment into independently managed Boxes. Connect only the workloads that need to talk.
- **Keep working after a disconnect:** recover the original operation, command output and exit status instead of starting from scratch. Output retention is bounded.
- **Reuse your work:** clone environments, create root filesystem snapshots, publish private images, export backups and attach independent storage volumes.
- **Your own infrastructure:** run on a compatible Linux server you control; the AI client can run elsewhere. No general host shell or Incus administrator credentials are exposed through MCP.

![BoxWeave architecture: AI client, MCP controller, restricted Incus Project and Boxes](docs/assets/boxweave-architecture.svg)

## Get started

You need a Linux amd64 or arm64 host with systemd and a compatible initialized Incus installation. Ubuntu LTS is the tested starting point; actual host capabilities determine eligibility. Use a dedicated or approved host.

1. **Install BoxWeave.** Follow the [quick start](docs/getting-started/QUICK_START.md) to download and verify a release, preview installation and run the guided installer. No local Go compiler is needed.
2. **Connect your AI client.** Use the local MCP endpoint with a Bearer credential, or configure OAuth with your own HTTPS endpoint for a remote client.
3. **Try your first Box.** Ask your client to check host status, create a Linux Box, wait for readiness and run a small command.

> Create a Box called hello-box. Wait until it is ready, run uname -a inside it, and show me the command output and exit code. Keep the Box for later.

That is the basic workflow. You do not need to memorize the MCP tool schemas to start; your client discovers them from the installed server.

### Already have a compatible Incus host?

In a new working directory on that host, download the matching release installer and checksum manifest:

```sh
RELEASE=v1.0.0-rc.19
BASE="https://github.com/vanishs/boxweave/releases/download/$RELEASE"
curl -fL "$BASE/install.sh" -o install.sh
curl -fL "$BASE/SHA256SUMS" -o SHA256SUMS
sha256sum --ignore-missing -c SHA256SUMS
```

After verifying that install.sh reports OK, preview and run the reviewed guided installation:

```sh
sudo sh install.sh --plan --version "$RELEASE"
sudo sh install.sh --interactive --version "$RELEASE"
```

For prerequisites, OAuth setup and troubleshooting, see the [quick start](docs/getting-started/QUICK_START.md). Existing BoxWeave installations require their matching maintenance procedure, not fresh installation.

Once an operator-managed HTTPS endpoint and OAuth are configured, a remote MCP client can connect using its full URL. For example, Codex CLI supports:

```sh
codex mcp add boxweave --url https://your-host.example/mcp
codex mcp list
```

Use your actual configured origin, complete authorization in the client, and verify discovery. See [client setup](docs/getting-started/QUICK_START.md#3-connect-a-client).

## What you can do

| I want to… | Ask the agent to… |
| --- | --- |
| Develop or test software | Create a Box, clone my repository, install dependencies, run tests and fix failures. |
| Test an integration | Create separate app and database Boxes; allow only the needed app-to-database connection. |
| Reuse an environment | Stop a Box and clone it, or publish a private image and create a new Box from it. |
| Preserve data separately | Create an independent volume and attach it at the required guest path. |
| Inspect a service | Read guest logs, inspect resource metrics and check the original command output. |
| Reach a running application | Create a native TCP/UDP forward on an approved host bind and verify the application from the intended client. |
| Resume interrupted work | Find the original operation and retrieve its status and output without blindly replaying it. |

See the [usage guide](docs/getting-started/USE_BOXWEAVE.md) for practical workflows and the [MCP reference](docs/design/MCP_TOOLS.md) for the current 37-tool catalog.

## How it works

One BoxWeave controller manages only its own Incus Project and registered Boxes. Private Box-to-Box connectivity is denied by default; ordinary newly created Boxes have outbound internet enabled unless explicitly disabled. Directional peer grants and native port forwards are explicit.

An authorized MCP credential provides full management of this controller's owned resources, including guest-root commands. It is not a per-Box permission or a host-admin account. Keep credentials private and authorize only clients you trust. Independent nested installations are possible where the host supports nesting; each has its own credentials and ownership.

BoxWeave is not a general-purpose host administration service, Kubernetes replacement, managed website proxy or multi-host orchestrator. Read [product boundaries](docs/decisions/PRODUCT_BOUNDARY.md) for details.

## Release status and documentation

v1 is currently a prerelease. [RC19](https://github.com/vanishs/boxweave/releases/tag/v1.0.0-rc.19) is published; a stable v1 release is not yet published. Match the installer, binary and documentation to the exact release. BoxWeave uses `1.X.Y`: X changes when the public MCP contract changes (rediscover tools after upgrading); Y changes for improvements that preserve that contract. `-rc.N` identifies a release candidate. See [versioning and publication](docs/process/VERSIONING.md) and [status](docs/STATUS.md) for evidence and limitations.

| Start here | For reference |
| --- | --- |
| [Quick start](docs/getting-started/QUICK_START.md) | [MCP tool catalog](docs/design/MCP_TOOLS.md) |
| [Installation and host preparation](docs/getting-started/MANUAL_INSTALL.md) | [Architecture](docs/design/ARCHITECTURE.md) |
| [Connect and use BoxWeave](docs/getting-started/USE_BOXWEAVE.md) | [Doctor and Recover](docs/process/DOCTOR_RECOVER.md) |
| [Test your installation with Python](docs/verification/MCP_PYTHON_ACCEPTANCE.md) | [Agent coverage testing](docs/verification/MCP_AGENT_ACCEPTANCE.md) |
| [Documentation map](docs/INDEX.md) | [Contributing](CONTRIBUTING.md) |
