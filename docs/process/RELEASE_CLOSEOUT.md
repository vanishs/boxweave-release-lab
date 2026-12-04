# Publication and distribution closeout

[Current stable distribution](../../CURRENT_STABLE_RELEASE.md) is the release record. [V1_PUBLISHED_RELEASE](../../V1_PUBLISHED_RELEASE) is the actual default installer selector; [VERSION](../../VERSION) is the planned numeric core. Do not infer one from another. [Versioning](VERSIONING.md) defines release classifications.

## Current and historical identities

[R3.0 original marker review](https://github.com/vanishs/boxweave/pull/170#issuecomment-7373015983) and [R4 public-byte readback](https://github.com/vanishs/boxweave/pull/170#issuecomment-7373681243) establish the historical v1.0.0 context. The documentation PR [#218](https://github.com/vanishs/boxweave/pull/218) and selector PR [#219](https://github.com/vanishs/boxweave/pull/219) are the original reconciliation route; do not create another migration campaign or invent an intent for this already published release.

| Identity or marker | Meaning and disposition |
| --- | --- |
| VERSION | Planned numeric core, not publication or installation eligibility. |
| V1_PUBLISHED_RELEASE | Actual stable distribution selector. UNPUBLISHED fails closed; an RC is not a valid selector. Promote only after exact public stable byte verification through protected PR. |
| GitHub Latest | Stable release presentation; not the installer's selector. RC publication must preserve stable Latest. |
| STABLE_PUBLISH_AUTHORIZED | Existing legacy publisher's actual scoped explicit job authority. Retain until that workflow is retired through the migration plan. |
| PUBLISHED_EXACT_READBACK | Machine result from exact remote public release/byte verification. Never manually declare it from a draft or a candidate. |
| PUBLISHED_METADATA_COMPLETE | Original published intent's verified closeout; separate from publication and installed readiness. |
| HOST_GO, HOST_POSTFLIGHT, HOST_NO_GO | Target-specific historical or actual host readiness/eligibility. Publication is not host certification. Keep native prerequisites, postflight and owner approval. |
| LAB_PASS, PILOT_DEPLOY_GO, ROUND1/2, S1–S5/S2.5 | Original phase-specific evidence, not a second release queue. Retain historical witnesses and still-applicable safety assertions. |
| ready, mcp_ready, native.ready, HEALTHY_OBSERVED | Live target observations, not release switches. Preserve operation-vs-guest-exit semantics. |
| STORAGE_QUOTA_UNVERIFIED, network/forward/public IPv6 warnings, UNKNOWN | Real proof limitations or operation continuity states. Preserve all current safety behavior and test assertions. |

No executable public-go switch named PUBLIC_GO or PUBLIC_RELEASE_GO was found in the tracked source audit. Two stale HOST_GO references in executable output are informational; their replacement preserves the safety meaning without requiring a historical signoff label. The old S5 wrappers and unique historical acceptance records remain intact.

## New automation (development; not enabled)

See [release operations and migration](RELEASE_OPERATIONS.md) for exclusive route selection, operator entrypoints and one-time setup.

After independently verified P4 publication, the same orchestration workflow can perform a metadata-only closeout in a separate protected environment. RC records complete without changing the stable selector or stable distribution record. Stable creates a normal protected PR containing only V1_PUBLISHED_RELEASE and CURRENT_STABLE_RELEASE.md, derived from the original journal receipt. Required exact quality-gate and normal merge apply; public raw-file readback is required before completion.

A failure here leaves the original release PUBLISHED. Resume the same original intent using the workflow's resume_publication input; do not publish again or build another candidate. A changed base before PR creation can be replanned; if an original PR exists, close it unmerged before a reviewed new generation. The controller never force-updates the branch. If the original merge succeeded but the response was lost or public raw-file propagation lags, reconcile that merge and retry readback only. A newer stable Latest or selector downgrade is refused. Pending metadata blocks new automated release admissions.

The separate closeout environment requires its explicit enable variable, repository-scoped App with Contents and Pull requests write and Checks read, and the same serialized workflow. Keep it disabled until isolated real protected-PR and recovery acceptance. No publication or metadata authority follows from fixture tests. See the [automation plan](../development/ONE_CLICK_RELEASE_AUTOMATION_PLAN.md).
