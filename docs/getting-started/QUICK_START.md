# Quick start — from Linux host to your first Box

[Back to README](../../README.md) · [Detailed installation](MANUAL_INSTALL.md) · [Usage guide](USE_BOXWEAVE.md)

This guide uses the published v1.0.0-rc.19 prerelease. It assumes you control an approved Linux host and have a compatible initialized Incus daemon. If you have not set up Incus yet, start with the [host preparation guide](MANUAL_INSTALL.md#1-prepare-the-host). Existing controllers must use the matching maintenance procedure, not fresh installation.

## 1. Download and verify

Run on the Linux host in a new directory. You need Python 3, systemd, compatible Incus and the native prerequisites described in the installation guide.

```sh
RELEASE=v1.0.0-rc.19
mkdir "boxweave-${RELEASE}"
cd "boxweave-${RELEASE}"
BASE="https://github.com/vanishs/boxweave/releases/download/${RELEASE}"
curl -fL "$BASE/install.sh" -o install.sh
curl -fL "$BASE/SHA256SUMS" -o SHA256SUMS
sha256sum --ignore-missing -c SHA256SUMS
```

Proceed only if the checksum check reports install.sh OK. Release checksums check integrity against the published manifest; they are not an independent signature. Do not pipe a remote installer directly into a root shell.

## 2. Preview and install

```sh
sudo sh install.sh --plan --version "$RELEASE"
sudo sh install.sh --interactive --version "$RELEASE"
```

Read the actual plan before approving changes. The guided installer selects the reviewed restricted Project and native scope; missing or conflicting prerequisites must be resolved rather than bypassed. It can also guide optional OAuth configuration. For a compatible existing Incus daemon, unrelated Projects and workloads need not be removed. See [host preparation and troubleshooting](MANUAL_INSTALL.md).

## 3. Connect a client

Choose one connection method.

**Local client:** the default MCP endpoint is `http://127.0.0.1:18650/mcp`. Use a client that supports Streamable HTTP and a Bearer authorization header. Issue a separate credential in a private operator terminal, using the actual Project reported by installation:

```sh
PROJECT="user-$(id -u boxweave)"
sudo runuser -u boxweave -- /usr/local/bin/boxweave token-create -project "$PROJECT"
```

Use the token in the client's credential configuration, not in an agent prompt.

**Remote OAuth client:** operate your own HTTPS reverse proxy or tunnel to the local endpoint. If OAuth was deferred during installation, follow [OAuth setup](MANUAL_INSTALL.md#connect-a-remote-oauth-client). In an OAuth-capable client, add a remote MCP server with the exact configured HTTPS origin followed by `/mcp`, then complete browser authorization. A temporary Cloudflare Quick Tunnel is an option for testing; stable deployments need a suitable stable endpoint. BoxWeave does not operate the tunnel itself.

For example, a compatible Codex CLI supports registering a remote HTTP MCP URL:

```sh
codex mcp add boxweave --url https://your-host.example/mcp
codex mcp list
```

Replace the example hostname with the configured origin and complete the client's OAuth flow. See the [Codex CLI HTTP MCP configuration example](https://developers.openai.com/learn/docs-mcp). This demonstrates client configuration syntax; it is not a new BoxWeave/Codex compatibility certification. In other OAuth-capable clients, use their custom remote MCP server settings.

A remote client cannot reach the host's loopback URL directly. Do not expose the Incus socket or disable authentication.

## 4. Create your first Box

Ask your connected agent:

> Call host_status and box_list. Create a Box named hello-box, wait for readiness, run uname -a, and report the original command output and exit code. Keep the Box.

The usual sequence is `host_status` → `box_list` → `box_create` → `operation_get` → `box_wait_ready` → `box_exec` → `operation_output_get` (follow the original operations to completion). The installed schemas determine the exact arguments. A successful operation receipt is not itself a successful guest command.

## 5. Where next?

Try [development, storage and multi-Box workflows](USE_BOXWEAVE.md). If a request is interrupted, find its original receipt rather than submitting it again with a different key.

If installation or connection fails, start with the [verification steps](MANUAL_INSTALL.md#4-verify-installation) and [Doctor/Recover](../process/DOCTOR_RECOVER.md). An anonymous HTTP 401 proves authentication is required, not that your client is authorized.
