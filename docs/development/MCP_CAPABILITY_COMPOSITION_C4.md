# PR #208 C4 — Files and independent Artifact streaming

Implemented-scope development and installed native acceptance: PASS
(2026-12-01). Exact-head GitHub CI and integrated C7 remain separate.
37 Tools, Schema 8, existing exclusive publication and claims retained.

## Delivered scope

- Single/batch exclusive create accepts UTF-8 text or base64; identical
  decoded bytes and permission intent replay the original. Explicit empty
  files supported, optional regular-file permission bits 0..0777 verified
  through the SFTP handle and readback. No replace/delete or special bits.
- Search relative-path include/exclude globs, metadata type and size
  filters before content reads, skipped/coverage counters and inline
  canonical file URIs. Byte reads optionally return exact UTF-8 or base64
  fallback for invalid/split UTF-8. Legacy modes retained.
- artifact_apply from_file creates independent sealed opaque file artifacts;
  box_file_transfer from_artifact exclusively publishes them. Both claim
  exact owned resources, stream bounded bytes and verify whole digest.
  Archive import remains limited to archive kinds.
- Begin negotiates chunk_bytes and max_range_attempts; defaults retained.
  File stages require the pinned quantum except final remainder; archive
  stages retain variable-sized contiguous ranges up to negotiated maximum.
  Progress exposes attempts versus verified ranges, pending/final links
  and blocked reasons. Startup reconciles only independently proven
  complete or absent private artifact ranges; ambiguous bytes stay UNKNOWN.
- Reused bounded export writer, stage inode/range/digest verification;
  no unified state machine or larger unproved guest transfer limit.

## Development verification

L0 development Box 08e95578-f550-4f7a-be7e-4d0041eb720b, Go 1.26.10.
C3 base 7e369a91422df8af7560384c89ad7b034a2aaf5d (all seven CI runs green).
Full Go regression 11 packages exit 0, original
6d8ce7641fdc9a84cb9ee673794b2ea1. Formatting, vet and 515 Python tests
exit 0, original 019fc3b54cafca758e2dfc0308e1c8df.
Additional closed-mode wire tests exit 0, original
640108422bd6f75f7dcb6fc84d13e071. State recovery tests cover full, absent,
partial, corrupt prefix and corrupt range; only exact proof settles.

## Installed evidence

Independent nested Box ea4f94e3-ade8-47fc-bfd5-7527a71b6e21,
Incus 7.7 signed package 1:7.7-ubuntu24.04-202612010031.
Fresh installation original 539eea87453fa896d3bf643e16b795d5 exit 0.
Candidate 1.0.0-dev.pr208-c4.1, binary SHA256
408738b8daee8cbfd862712a57523f3bfceae0351fe649426cc8311361b546ae.
This pre-commit working-tree build embeds the C3 base SHA, not the
eventual C4 commit SHA; installed evidence is bound to this binary and
the unchanged C4 product sources, not an exact-head release artifact.

- Authenticated native MCP acceptance 9cfe35a69e9d426e740fb6a6c427d6dd,
  exit 0 (66.7 s including provision and cleanup), 37 tools.
  Unicode, empty/binary, modes, replay, filtering, split UTF-8,
  collision refusal, negotiated stages, wrong offset/digest/kind refusal,
  exact 64 MiB direct round trip and 64 MiB + 1 refusal, artifact
  survival after source deletion. Both disposable guest Boxes and
  artifacts removed using normal MCP originals.
- Resume original 95c09aebd9fdfde7859912f2cd4e7fae exit 0 (20.6 s):
  actual service restart with both open stages, verified prefix and
  same-key replay, resumed ranges and verified final bytes, stopped
  guest export, cleanup. Service-wide cgroup peak before restart
  96,354,304 bytes; not isolated per-transfer memory or throughput.
- Public L1 upgrade blocked by inherited LXC NoNewPrivileges mismatch;
  no protection modification or upgrade bypass. Local authenticated
  installed MCP evidence is not new public OAuth acceptance.
  Partial-write interruption recovery is covered by Go/SQLite tests,
  not forced installed SFTP interruption. Larger guest streaming deferred.

Retained local installed probes: scripts/pr208_c4_accept.py and
scripts/pr208_c4_resume.py (run only on an authorized disposable lab).
