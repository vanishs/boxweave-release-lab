# PR #208 C2 — Operation and resource navigation

C2 implemented-scope acceptance: PASS (2026-12-01). Integrated C7 and full
exact-head CI remain separate. Existing 37 MCP tool names and Schema 8 retained.
No schema/index change in C2; the scoped action-specific UNION predicates do
not claim that the P9 50,000-row index experiment has been implemented.

## Candidate identity and verification

- Public OAuth L1: L0 Box `2452304d-42d5-4d2d-9a7d-e327824b6983`,
  installed `1.0.0-dev.pr208-c2.1`, commit
  `66bb66560d4939efe6059e707e053c46ec20a188`, Incus 7.7, Schema 8.
  Binary SHA-256 `4d6355b70039c35f5bc54787e0289ad209a7df164115e9a48397937e87cdcc97`.
  Real authenticated connector host_status tracking
  `2f14dc0c4eb466afb3a492badfff5d7f`. The owner configured OAuth and the
  Quick Tunnel; no credential or public origin is retained in this document.
- Final product code: `b442e70edbb61736a96f0cf1a99d398787709096`,
  tree `2ee06768285f79aa8231ca1942f6c246dea69dbe`.
  Full Go regression (11 packages), Go vet, format, shell syntax, targeted
  C2 and S25 regression, and 515 Python tests passed in development Box
  `08e95578-f550-4f7a-be7e-4d0041eb720b`; original full-test operation
  `f154dcc8268a6b9896dc6c4a5c176388`, observed guest exit 0.
  The committed tree exactly matches the tested local tree.
- Final fresh private installed candidate: L0 Box
  `78bda791-3d5d-402e-a043-c4c2dc0595cb`, version
  `1.0.0-dev.pr208-c2.2`, commit above, binary SHA-256
  `949e1866044f4d762a1b2125b471dd448731df9909097d1591573043f0afa9bf`,
  Incus 7.7 package `1:7.7-ubuntu24.04-202612010031`.
  Native preparation, reviewed fresh installer, all three systemd units,
  authenticated host_status and actual 37-tool discovery passed. Original
  L0 installation and acceptance Exec
  `126a9df4fe65ed8b6591ff95deb15c11`, observed guest exit 0.

## Public OAuth installed evidence

All IDs below are actual originals from the independent public L1, using
work_ref `PR208-C2-OAUTH` except the separately identified auth test.
The connector was authenticated by the owner and real HTTP calls were made
to the installed candidate. Created resource IDs were exposed only on verified
success; pending/failed receipts did not invent created IDs.

| Coverage | Original(s) and observation |
| --- | --- |
| Box creation and readiness | `a119bfa9284793e3340df9365440a143`, `173c7a0304ae890ee31fd808cd7e68ad`: created/affected refs, exact UUID, real readiness. |
| Exec and pagination | `f7e47c64cd78de03025bbe873d363c1d`: Operation SUCCEEDED, guest exit 7, next_action stream both. stdout offset 2 returned llo-; stderr offset 0 returned base64 /wBBQg== with PAGE_NOT_VALID_UTF8. Tail 2 returned ut and AB, whole_stream. Box/resource filters returned five distinct ordered originals through cursor pages with precise nanosecond strings; same-key replay returned the original and duplicate=true after stop. |
| Batch, sections, authorization | Found plus missing/other-Layer IDs returned FOUND and indistinguishable NOT_FOUND_OR_NOT_AUTHORIZED. Receipt-only omitted diagnostic; readiness section returned actual readiness. Duplicate IDs rejected. Separate temporary token public HTTP witness `b61ab7f35d9885369d85a5635770e541`: accepted 16, refused 17, invalid section, changed-filter cursor, conflicting tail offset; anonymous and revoked-token HTTP 401. No public OAuth grant revoked. |
| Snapshot | `fe7a34e8e86d6beddde2eebe01116ee7` create and `bd37942a5df8ffd8b48f22b09070a74d` delete: exact Box and Snapshot refs/filter. |
| Volume | `b1d6f842a2d8450e60562577129aeb90` create, `fc5a0fac4e8a1042dc1fd7c8f63537ec` attach, `c870963c1259561e3a01194085641860` detach, `268b5241d78ff55cb266bad7eba9b317` delete: historical resource and paired Box/Volume filter. |
| Backup and Artifact | `36d7a678e6986b9968e460a7de4a150a` create, `bb489d6aa5f37fbbe70805e76ccfc585` export, `f225052fc0f1881163ceed23b8af607b` backup delete, `d4421a2229b17d3cfa38f6c5a1753383` artifact delete: source, created, affected refs. |
| Transfer | `d68ba234a0773e6aeb2cca39f9cbbb54` begin, `1ba6c748e59239713835e6d2bb2d4c01` chunk, `c57717de82ab0a89334d136c3bab5801` commit. Three exact history matches; verified prefix 5, COMMITTED, stage released and final original. Missing file refs on this build prompted the final fix below. |
| Image | `6cbc4e24b2d336a0f9c4c3b9672191dd` publish, `01c2dc192eea7bb1360e97fbff91c699` create from image, `48a079710d80fa73b95cfb2f36b448cc` delete: image history selects publish and consumer, source/created/affected roles. |
| Peer | `f17f39079254c51d333a575f943c96ad` grant and `de8ba033a7221e917deea45a4045df0b` revoke; source and target Box IDs retained directionally and target filter selects original. |
| Forward | Stopped-target attempt `86d889c4b3bc6b7dd08f99577741db9a` failed safely with no created Forward ID; after start/readiness, `2474fc0db6a48d4c668dc341b9011906` created loopback-only Forward and `53b9d18d510eede28695ef636d8b4a87` deleted it. Resource filter returned both. |
| Deleted Box/archive | `bcf6cdd13919bcd2bf8d4858939d425c` deleted source; original Exec still found, dual-stream tail returned identical ut/AB with source archive and exit 7. Test child deleted via `54c6cf886c6510fa69bc5197c45ce64b`. |

## Corrected exact file references

The actual persisted Transfer original encodes OwnedBox.UUID as box_id, not
uuid. The first public candidate therefore omitted the exact file refs.
Final code reads the correct key and requires agreement with the request Box ID
and a valid recorded incarnation. Regression uses marshalled transferOriginal
and OwnedBox rather than a guessed JSON shape.

The final fresh private candidate verified real begin/chunk/commit
(`e70f2e6414ef0748c7daf470da54103c`, `6e3c6c1ed56e794332336d718b408089`,
`95c94c127d14df1979be7b4c7eb89ea5`) and cross-Box copy
`8b424544ad60dcdaa2090e55caaf57e6`. Both source/target history filters found
the same copy. Exact file IDs were canonical boxweave URIs with UUID,
incarnation and percent-encoded space. The destination URI was consumed by
box_file_read: text hello, size/coverage 5, complete=true, whole_file=true,
SHA-256 `2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824`.
After both exact Boxes were deleted, the historical file reference remained
identical. The test printed C2_FILE_REF_COPY_FILTER_PASS and
C2_HISTORICAL_FILE_URI_AFTER_DELETE_PASS, exit 0. URI identifies historical
identity, not permission or present availability.

## CI and scope

Prior exact `66bb665` CI passed quality, source, release-candidate artifact,
Forward policy and all 29 N2 jobs. S25 job 142503269955 also proved real lost
reply, two-Agent recovery, original receipt preservation, controller restart
and revocation denial before failing inner bootstrap immediately after signed
APT index refresh. Source showed a second hardcoded Incus 7.6 selector in
s25_inner_setup.sh. Final patch stages the shared selector and key verifier
with SHA-256 binding from outer to inner, retaining signed APT and exact
package installation. Its Python regression and Go Agent build passed.
Final-code CI is separately tracked: quality, S1 and Forward already passed
when this evidence was recorded; S25, S2, N2 and artifact jobs were not all
finished. Do not infer final whole-CI PASS.

No forced UNKNOWN replay or production protection changes. Foreign same-store
rows, invalid inputs and pending creation IDs are covered by source-level
HTTP/SQLite fixtures; original native fault/reconnect coverage is retained
from N2/S25 evidence. No extra fault injection into the public OAuth service.
Large bounded-prefix and archive retention limits are covered by focused
native/control regression; the installed tail proof above uses small complete
streams, not an elapsed seven-day expiry or physical scale witness.
Peer relations are directional Box refs, not a separate peer resource type;
file URIs are historical refs, not operation_list file filter keys.
Full C7 integration and potential coordinated query indexes remain separate.
The public L1 remains installed at c2.1 with its OAuth connection untouched;
the final c2.2 file-ref correction was proven on the independent private lab,
not deployed over the public L1. Both newly created test Boxes and their
test children/volumes/backups/artifacts/images/forwards were cleaned within
their own controllers; retain L0 lab Boxes for subsequent development.
