# C5 Image and archive conversion

Implementation: pinned catalog promotion, verified bounded image export,
unified gzip and native split SquashFS conversion, typed Artifact create
and import, original recovery and provenance. No new tool or schema.

## Evidence

Development base 118a8c80cda781e6712de6675377622f42962c26.
All 11 Go packages and go vet passed (524107708be5029b596aaa0e24b9629e,
guest exit 0). Dedicated tests cover split bounds/magic/digest, original
promotion recovery, foreign scope and sealed source kind in Root create.

Public authorized L1 pr208 candidate 1.0.0-dev.pr208-c5.2, SHA256
1a8f2d32e64e38e270bd78dbebac007e74307afe65519ea11852404a207d854c.
This is a working-tree binary with the base commit embedded. Official
upgrade completed (1de054d1fa6d1ee0aa0ab1de4270d847); existing running
c2-smoke preserved. The nested LXC generated service-wide overlay had
overridden NoNewPrivileges. A service-specific drop-in restored true;
the actual controller ran as uid 1001, zero capabilities, NoNewPrivs 1.
No global LXC policy changed. Existing public OAuth host_status passed.

Authenticated local MCP split roundtrip 71f72b4b00eb126037157e60b774886f
exit 0: promotion 793ca0501d87406271c241ed64da0647, export Artifact
a8c6369aff08de644968a0026ad80845 (142131473 bytes), deletion of source
Image, independent reimport c5b335bb10e25e33734ba3d850c4cd55,
typed box_create ee45a0fbb6df82747125d3f969004e44, readiness and
guest Exec passed. Original catalog alias/fingerprint unchanged.

Earlier independent lab original 8643dcac5cd347b860023d169cb06c32
remains UNKNOWN: Root source-kind check rejected image Artifact before
ACL exchange. Fixed and covered in C5.2; original preserved, not
replayed. That older lab cannot upgrade while the original is unsettled.
The public L1 roundtrip was an independent test on a different Project.

Unified and backup local authenticated MCP roundtrip
c4c8cc4acb35bcc041c45e71f35bd679 exited 0 on the same public L1
candidate. Unified export cba7f4cfba9714c4df03e6b4c7b4d09a
(186215512 bytes) has exact source fingerprint equal to artifact SHA256.
Source image deleted, reimport f39a3eba79a9fc46e3d5fb519b4c763c,
box_import eca0052d4e4e0d1c318d028e0b7ce187, readiness and guest
marker/UID 1234/GID 2345 verified. Root-only backup creation
84a01fe73f9baa4218672f784c276ee6, export b1299dacb9fc34c7e74fa95dfebdd94a,
import 4b6f5cacb94da7f3270b504c4061548e, readiness and same marker/UID/GID
passed. Existing test resources retained for integrated testing.
Final CI is separate from this installed evidence. No merge or release
claimed. Arbitrary caller-uploaded split envelopes and template-driven
guest behavior are intentionally not supported.
