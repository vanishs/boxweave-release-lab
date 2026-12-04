---
name: verification
description: Select bounded source or native verification and report exact evidence.
---

# Verification and CI recovery

Use current code and actual CI configuration. Run applicable format and focused regressions, then any required broader acceptance. A source check cannot establish installed-native behavior. Do not weaken tests or bypass protection.

## Consolidated CI observation (BDH-L012 candidate refinement)
Check the exact repository, PR, head and expected workflow once; distinguish missing, pending, skipped, failed and successful checks. Poll only with a finite budget and new evidence.

## Bounded Operation observation (candidate)
Use the original receipt and bounded reads. A timeout is not cancellation or failure proof; do not retry uncertain mutations.

## Batch boundary
Verify the actual changed scope. Use the normal Git workflow available to the Agent. Batch related changes when useful, but preserve material work promptly; do not delay a needed checkpoint or force a particular publication mechanism just to reduce CI. Direct Git object publication should verify the actual base and object identity. Existing source and CI checks remain applicable.

## Staged source batch (candidate)
Optional helper: `python3 dev/staged_batch.py --help`. Local verification and optional text delivery are separate results. If a requested frame is unavailable, ordinary JSON export is returned when representable; if the exporter cannot represent the changes, use normal Git delivery. Exit 3 means local checks passed but the requested delivery did not complete as specified. Read the exact-tree verification record; do not rerun valid checks just to change delivery format. Exit 3 is not publication or product acceptance.

### Manifest-only delivery

Ordinary Git is sufficient. If useful, `python3 dev/staged_batch.py --parent
PARENT --tree TREE --manifest-only` compares immutable Git objects without
checking or changing the working tree. Deletions have null SHA; renames
appear as delete/add. An optional `--committed-head` checks the selected
commit's tree, not its ancestry. No source bytes, verification, or
publication authority; normal Git handles cases outside the helper.

When a test fails, investigate its actual prerequisites (for example,
an installer test requiring no existing installation).

## Go failure navigation (candidate)
Optional helper: `python3 dev/go_failure_index.py --help`. Inspect the first relevant failure and rerun the smallest appropriate regression after a fix.

### Committed local batch (candidate)
Verify a clean exact range if using the helper. Do not claim unrun or unobserved checks as PASS.
