# P1.2 — Restricted Incus 7.7 native SFTP execution evidence

PR #202; probe source revision `93e42b67d0e69de5af1af9fda76cf79bc3f92ee3`.
Observed on 2026-11-29 UTC (2026-11-28 Pacific).

## Exact environment and provenance

- Existing isolated Box: `native-fs-r0-incus77`, UUID `0784a712-72fa-442e-8a04-188174990203`.
- Incus client/server 7.7; SDK module `github.com/lxc/incus/v7 v7.7.0`; nested storage driver `dir`.
- Source: `restricted_probe.go.txt` in this directory; Git blob `ead24fd76ab79f9fb39159836639e522c409c26e`, independently matched by guest git hash-object after native upload.
- Uploaded path: `/root/native-fs-r0-restricted-probe.go`.
- Compiled binary: `/tmp/bw-p1-probe.pfiSUyl2/probe`.
- Dedicated nested lab user `bw-p1-probe`, UID/GID 1001, supplementary group incus (not incus-admin).
- Automatically provisioned nested Project `user-1001`, observed `restricted=true`; standard per-user Unix socket `/var/lib/incus/unix.socket.user`.
- Fixture `fs-r0-restricted-fixture`, native UUID `8412e9a6-2bda-4282-9a8f-1ad2b921265d`, initialized and never started, observed STOPPED.
- Imported existing lab image `cc502b34b06f1ff24ff09a39bcc99dfc18737913ab3fb4fbf1e0ebc166e983d3` locally. No network listener change or shared host change.

## Original operations and outcomes

| Step | BoxWeave operation ID | Observed outcome |
| --- | --- | --- |
| Native 7.7 environment | 18926140c9e0c1ce223e4f7e4edb3a8e | exit 0 |
| Lab fixture/storage inventory | a12bb50e37793ea71f9a5ce11df571a2 | exit 0, dir |
| Exclusive native source upload | 36ab4d898bcabd076df2953ebb0275b8 | SUCCEEDED, terminal |
| Source hash and environment preflight | 2fca587cfc9fd7c74d435f6cb94cdb10 | exit 0, hash matched |
| SDK compilation | 96409fb2f99034c59085ca4efa5fbee5 | exit 0 |
| Dedicated user and restricted project | 0182005742e5352db1ed247fe481cd74 | exit 0 |
| Initial image copy | 46858bff3b82b0c8b97f8a664958d358 | exit 1: source server not listening on network |
| Local image export | af826e3bbc0a147b81b77966855398a6 | exit 0 |
| Image import and initial init | 1e4caa123c318da45a7f5892907b91c5 | import succeeded; init exit 1: image alias not found |
| Read-only image/fixture inventory | 23dfcab84604f7cf8e99d4ea5712a08b | exit 0; image present, fixture absent |
| Explicit-project fixture initialization | f7575b60ea4284386302f762dde8ca84 | exit 0, exact fixture STOPPED |
| Original restricted probe execution | 5206832c6ece9d4f9f0f6ba2575a2f64 | exit 0; stdout complete; stderr empty |

Upload tracking ID: `efe8fe48cd7c728588da8848d158af74`.
Probe execution tracking ID: `d6f3d4975d240bd2e58c90338baa5a87`.

## Exact probe stdout

```text
PASS nonroot uid=1001 project=user-1001 native=7.7 stopped SFTP bytes=106496 SHA256=6d502490ebccef7c20c1bb2a2b47d9417c30d90be7d2f3f2da369c6a6fb63fb6
PASS cross-project connection denied: User does not have permission for project "default"
SCOPE normal Incus per-user Project socket; not actual BoxWeave auth, hostile isolation or full installation
fs-r0-restricted-fixture,STOPPED
```

Observed guest exit code: 0. Both output streams available, ended; stderr empty.

## Disposition

PASS for this exact restricted Incus 7.7 native experiment: nonroot stopped-instance SFTP exclusive creation, complete readback of 106496 bytes, exact native identity/state recheck, and refusal of a connection to the synthetic default-project fixture. This supersedes the earlier absence of evidence for this specific probe, not the remaining product acceptance requirements.

Not established: BoxWeave stopped-state implementation, installed product end-to-end authorization, stopped-again lifecycle coverage, other storage backends, or adversarial isolation. No offline feature enablement, CI result claim, or overall P1 completion is implied. The nested fixture, test account, image and generated files were retained for subsequent authorized experiments; no cleanup was performed.
