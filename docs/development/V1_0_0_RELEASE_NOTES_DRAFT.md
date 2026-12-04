# BoxWeave v1.0.0 — draft release notes

**DRAFT — NOT PUBLISHED OR STABLE ACCEPTED.** Finalize after exact candidate and supported-scope review in [#170](https://github.com/vanishs/boxweave/pull/170). This is the first proposed stable release, not a claim of every host/feature verification.

BoxWeave provides a focused MCP and local operator interface for managing owned Incus Boxes and development environments. The current RC21 product has 37 public MCP tools, schema 8 and native Scoped Peer v2. Candidate preparation after RC21 adds the optional coverage suite and evidence, not a new public MCP contract.

## Highlights

- Owned Box create/update/start/stop/restart/delete and readiness, guest Exec with separate original Operation and guest exit, durable idempotency, bounded logs and metrics.
- File list/search/read and exclusive create, staged transfer, private sealed artifacts; opt-in ResourceLink for compatible clients. Conditional replace/delete remain unsupported where safe native compare-and-swap is not established.
- Private images, snapshot/restore, clone, backup export/import, independent volumes and volume snapshots, verified exact identities and cleanup. Archive/import semantics are root-only where documented.
- Per-Box scoped ACL, default-deny directional Peer, independent internet policy, TCP/UDP native forwards with explicit external exposure rules.
- Local Doctor/Recover and authorized MCP Project repair, reviewed eligible UNKNOWN Create abandonment and GC release; no blind replay of uncertain operations. Local installation, reviewed forward upgrade and retirement/reinstall.
- Optional Agent/Python acceptance scenarios and CI reports from #215; no new compulsory test gate. Actual installed Full 19 cases, 273 steps and 579 assertions, registered primary outcomes 117/117 across distinct evidence scopes (not exhaustive parameters or target certification).

## Installation and compatibility

Linux amd64 and arm64, systemd, Python 3 and compatible initialized Incus with required extensions and supported native configuration. Ubuntu LTS is the initial tested baseline; RC21 live observations include Incus 7.6 and 7.7. See [quick start](../getting-started/QUICK_START.md) and [manual install](../getting-started/MANUAL_INSTALL.md). Download only exact published tag assets and verify SHA256SUMS; release URL and hashes to be filled from real verified publication. Default image may be fetched on demand. Verify actual installed build, readiness and authenticated MCP discovery; anonymous HTTP 401 is not authentication success.

Existing eligible scoped-v2-schema8-forward-v2 installations may use the documented reviewed forward-only upgrade with exact root-owned target binary, digest, local review and approval; inspect blockers and original operation continuity before applying. Version alone does not establish eligibility. No legacy shared-ACL/schema migration, downgrade/rollback or silent reset. Do not run fresh installer over existing controller. Retire/recreate only using matching documented workflows and reviewed backups/retained originals. Rediscover MCP catalog if needed after RC-to-stable upgrade; preserve existing valid credentials.

## Scope and known limitations

Conditional trusted nesting, not hostile multi-tenant arbitrary-depth isolation (#150). No assertion of quota enforcement on every backend: actual target attestation and truthful unverified diagnostics matter. Physical/public network proof must be described at the scope actually accepted; loopback and simulated IPv6 are not public/LAN tests. Scoped retired addresses/identities and directional/root history have finite budgets; no safe automatic reclaim or compaction in this release. File and Artifact/transfer sizes, output and diagnostic budgets remain bounded. Long-running capacity and usability/performance research is deferred to #216/#217, including no commitment to 2 TiB Artifact support. Old v0.x operational #121/#123 remain separate legacy reconciliation, not defects in the stable implementation.

Final evidence, compatibility delta, actual release tag/source, binary/manifest hashes, exact build/test runs, accepted physical/public scope and residual risks: **PENDING**. Do not remove this draft label until the actual release decision.
