# Universal deployment — P1 implementation and acceptance

Status: CORE IMPLEMENTATION AND HOSTED GATES PASS; R5 OPEN for remaining shared-host boot/foreign-workload scope. Not a release or full P1 PASS.
PR [#203](https://github.com/vanishs/boxweave/pull/203). P2 not started.

## R0–R4 implementation

- [4f76d67](https://github.com/vanishs/boxweave/commit/4f76d6702a840c2a0ab204cba4062b48c3eb2ae8): separate optional exclusive fresh-daemon resizing from existing-daemon owned-scope admission. Use exact target Project and reserved ACL inventory, privileged global conflict observations, identity/UUID and bridge/route/address checks. Align Create/Delete, Peer provenance, fresh postflight and offline/final retirement/drain. Foreign resources are not adopted or mutation targets.
- [f82915c](https://github.com/vanishs/boxweave/commit/f82915c422e4acb7ab66f9642e4b9e885586dcc8): review actual Incus version/extensions and selected root-profile pool, bind pool evidence into review, report storage driver, improve install diagnostics and guide. Preserve quota-unverified warnings; non-default pool names are supported without forcing storage reprovisioning.
- [2fbf405](https://github.com/vanishs/boxweave/commit/2fbf405e3895dbf60846296146eb52aa2edf8f91): formatting correction and targeted uninstall tests.
- [b80f638](https://github.com/vanishs/boxweave/commit/b80f638cbf86ce2d31638a20dd1ad9b29c3fdb83): update older drain regression for the exact-scope contract, including foreign UUID/bridge collision, reserved ACL collision, incomplete inventory and missing owned member refusal. The earlier quality failure was an obsolete test/fixture assumption, not an accepted relaxation of ownership checks.

Schema 8 and the 25-tool public API are retained. No old-data migration, version rollback, additional persistent service, implicit shared Incus upgrade, or change to boot guard enforcement. Retain mandatory Guard dependency until independent safe scope-specific failure containment is proven; shared-daemon startup may be blocked by Guard startup failure. This limitation is disclosed in the installer and manual, not certified as unrelated-workload boot resilience.

## Native fixture and exact artifact

Existing authorized disposable research Box native-fs-r0-incus77, UUID 0784a712-72fa-442e-8a04-188174990203; inner Ubuntu 24.04.5, systemd 255, Incus 7.7, amd64. Outer L0 RC15 is a different runtime; no changes to outer controller. Inner target user-1002, bridge incusbr-1002, separately prepared dir pool pr203-pool. Other projects default and user-1001 contain three pre-existing stopped guests; additionally created disposable running foreign workload pr203-foreign-live and unrelated ACL pr203-foreign-acl. No deletion of pre-existing resources. Local test image was exported and imported into the target Project without exposing the Incus daemon to the network.

Installed candidate source 2fbf405e3895dbf60846296146eb52aa2edf8f91, version 0.0.0-pr203-p1, Go 1.26.10, binary SHA256 77969fb62e230a160c967a28e5afc8172fa795a342757760a3df5aec57810a54. Later b80f638 is test-only; do not claim installed exact final PR head.

| Lane | Evidence and disposition |
| --- | --- |
| Full Go test suite | 4f76d67: 11 packages passed, guest exit 0, Operation 5fe627ab32878a8fa05fbe8e5dc949da. |
| Focused Go/Python | f82915c: install/native/cmd Go tests and 66 uninstall tests passed, Operation c11079235f38d0f17fff8d2c500c36d9. |
| Format and focused regression | 2fbf405: 1516 tracked files checked, targeted Python test passed, Operation 2e1abdd68096baa694848c06f35dbdf2. |
| Real populated plan | Same Operation, exit 0. Reviewed Incus 7.7, selected pr203-pool dir, three Projects, running/stopped foreign inventory, exact target initially empty. |
| Real install | Operation 80f601f1f0d58d30f418e5856b1453e4, native eb4b1494-1f70-4d71-b879-19bc73754aaa; command exit 0. Exact reviewed stage/activate, active manifest, restricted Doctor ready. Incus PID 5197 and foreign guest PID 32472 unchanged; before/after foreign inventory/config/ACL/profile snapshot equal; live sentinel 11/11 checks. This is normal installation continuity, not reboot or packet-forwarding proof. |
| Authenticated MCP | Operation b4d987294178dabc94c1b81691d71556, exit 0: 25 discovered tools, host ready, empty owned list despite foreign guests. |
| Real owned Create/start | Operation 4938c7a4400cd8ae8234bfc0cb41f428, guest exit 0: originals 6d0b82851f96a811e7a0e9e5322d7693 and 8e8945afba213e138095e36bdfebb181 SUCCEEDED. UUIDs 4333cbd8-247d-4a4d-ae25-339241f99574 and 44086312-bd9a-446a-867e-2af4deee6b61, both Running; list showed exactly these two target Boxes. |
| Storage quota | UNVERIFIED. dir pool admission and actual owned Create passed; not a quota witness, nor Btrfs/ZFS/LVM validation. |
| CI | 2fbf405 S1 [46351587920](https://github.com/vanishs/boxweave/actions/runs/46351587920) and amd64/arm64 candidate build [46351588026](https://github.com/vanishs/boxweave/actions/runs/46351588026) succeeded. Quality [46351588061](https://github.com/vanishs/boxweave/actions/runs/46351588061) failed at old scoped drain test; b80f638 corrects it. Exact-head quality and native results still require reconciliation. |

Private fixture workspace /root/pr203-p1 contains native-install.log, foreign-before.json, foreign-after-install.json and candidate evidence. A pre-install test sentinel under /tmp disappeared during guest boot; independently verified no installed state existed before using a persistent test sentinel. Initial cross-project image copy refused because local daemon was not listening on the network; no listener was enabled, and local image export/import provided the fixture dependency.

## Remaining R5 acceptance

- Populated-host directional Peer grant/revoke and the bounded ICMP isolation lane now PASS (see follow-up below). Established TCP/UDP flows, full cross-Project isolation, deletion, reviewed ordinary/offline retirement and purge ownership postflight remain open. The earlier combined native MCP lifecycle invocation was blocked by platform safety checks; retain that historical refusal. The later owner-directed witness exercised independently authorized Peer operations, not the denied combined invocation. Preserve the two running test Boxes, existing foreign workloads and original installation evidence.
- Fresh-daemon native, guard reboot/failure behavior, alternate storage backends and arm64 native (as distinct from artifact build) remain to be verified or explicitly bounded. Do not weaken Guard ordering for test success.
- Full quality/CI for corrected head remains open. Offline regression Operation ba81698eb999eedd7c0f88517e177298 admitted at b80f638; inspect its original receipt and command exit rather than reissuing it.
- No P2 work, merge, or release. R5 should reconcile these lanes with valid current source/native evidence before sign-off.

## Owner-directed populated Peer follow-up (2026-11-30 UTC)

The owner requested technical verification before optional process review. Reused the same authorized nested Incus 7.7 fixture with three Projects and the installed binary identified above. Compared installed source 2fbf405 with PR head 81e92643: no product source difference; later changes are test/docs only. This is not exact-head installed evidence. Authenticated MCP listed exactly the two owned Boxes. Grant original 30639c8a10f12af959b65c952b4528ec and revoke original e6443550a8d0dc36fe5324e18c5f49e4 both SUCCEEDED. No direct ACL or ledger mutation.

| ICMP direction | Before | Granted A to B | Revoked |
| --- | --- | --- | --- |
| A to B IPv4 | blocked | reachable | blocked |
| A to B IPv6 | blocked | reachable | blocked |
| B to A IPv4 | blocked | blocked | blocked |
| B to A IPv6 | blocked | blocked | blocked |
| default Project foreign fixture to B IPv4 | blocked | blocked | blocked |

15 packet observations matched the expected matrix. Outer Exec original 94f400ff16426b73d03d6bfd4b8c65a9, guest exit 0; log-read original cc13ac063bc251250770ebf30ed4bd52, guest exit 1 due only to the subsequent credential cleanup command. All three running fixtures remained Running. Private original probe and log: /root/pr203-peer-acceptance/probe.py and probe.log, SHA256 f8c68a69a4374306b388140700d9714a341be56f12df7f6ca380bafc6c3e5415 and 16ad2caf031b52083e7ccfb478c93ab0073e596252eddfee66288eb50cc7b1a7 respectively. Original outer concurrent read refusal RESOURCE_BUSY / NORMAL_WAIT / NOT_ADMITTED pointed to the running Exec; polling that original then reading output succeeded. Initial token-revoke returned "boxweave: operation not found" because the ID extraction included the expiry field; exact ID cleanup succeeded in 45c26950796e8f22e9524d0a65b2e20c (exit 0). No credential in committed evidence.

Process follow-up: explicitly preserve owner-selected technical-first order in entry/workflow/BDH guidance and clarify the context helper's required field. The loopback test helper now preserves only validated RESOURCE_BUSY recovery coordinates while retaining error redaction and no automatic retry; exact private token-receipt ID parsing avoids the observed cleanup mistake. These changes do not modify product admission, authority, or release gates. No assertion of established-flow or comprehensive cross-Project acceptance.

Focused helper checks: MCP loopback regression 18/18 PASS (3c4532c873bdaeb69b0fefa46a02ff86), BDH regression 157/157 PASS (b885e6fc1446d71490b7e2e7b1045229), actual private receipt ID parsing PASS (0ec50cb34fa0fbae50490f05d0ea388e). All observed guest exit codes zero. Full source/CI gates remain separate.

## R5 retirement acceptance contract correction

The independently recovered populated-host ICMP original supports the bounded Peer matrix above. At 81e9264, full quality, S1, S2 crosswalk, nested lifecycle and artifact jobs passed; N2 was 27/29 because two older native tests treated any unrelated default-Project ACL as a mandatory refusal. The revised ordinary and exceptional offline test lanes distinguish a real unclaimed reserved `bw-` ACL from an unrelated ACL. They require the original negative no-effect checks, exact approved owned effect set, preserved foreign Project/ACL snapshots across native retirement, interruption/resume and completed-data purge, and explicit new preservation markers in the existing N2 gate. No product permission, native effect, Guard policy or acceptance oracle is removed. These new assertions are not a PASS until the current native jobs finish. Historical refusal markers now denote the reserved ownership collision, not all operator ACLs. Preserve the live populated lab and prior operation receipts; this is a correction to the existing disposable CI fixture, not a replay of a blocked live operation.

## P3 evidence reconciliation

At 94028fc all six workflows and 29 N2 jobs passed, including corrected ordinary and offline retirement/foreign ACL preservation, real kernel quota and independent S2 Project isolation. See [P3](UNIVERSAL_DEPLOYMENT_LIFECYCLE_P3.md) for exact job receipts and fixture limits. Shared-host boot failure containment is not verified. Historical statements above describe their original checkpoints.
