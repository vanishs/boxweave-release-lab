# Native Filesystem P2 — MCP Resources

Status: P2.1/P2.2 implementation and scoped source/native functional acceptance PASS; final exact PR-head CI remains to be observed. No new Tools, schema change, public listener, subscription, P3/P4 implementation or release.

## R0/R1 — evidence and contract

Base `a112b6c64fa16959f151c96e8e8f03fe1105f13e` (6/6 workflows PASS). P1 R5 already passed. The pinned official SDK v1.8.0 uses RFC6570 regexp template matching; matching is not validation. The existing HTTP bearer verifier supplies RequestExtra.TokenInfo for each request; the existing no-store writer and SDK private zero TTL apply to Resources. Keep the original read schema and text JSON fallback. Current clients may receive typed ResourceLinks; pre-2025-06-18 clients retain their original content format.

Canonical URI: `boxweave://boxes/{box_id}/{incarnation}/fs/{+path}`. The path expansion is relative to /fs/ and must be segmentwise canonical UTF-8 percent encoding (uppercase escapes; slash separators). A reserved expansion of a raw path is not necessarily canonical: prefer returned links. Strict roundtrip, lower-case UUIDs, no encoded slash, empty/dot/control/invalid UTF-8 segments, query or fragment. No private per-file registry. A link is a reference, not authority or a snapshot. Directory links only for valid regular-file entry names, without normalization.

## R2/R3 — implementation

- One static template and empty concrete resource list; authorize discovery/read, including response-time token liveness.
- Shared Tool/Resource page core checks owned Project/UUID/incarnation, native identity and lifecycle stamp before/after bounded read. No mutation Operation or secondary transport. Errors avoid revealing private native details.
- Whole file only, <=64 KiB raw and <=512 KiB serialized result. UTF-8 text (ordinary printable/control policy) or exact base64 blob; explicit empty blob; partial or oversized results refused with Tool paging guidance. HTTP cache no-store; SDK private TTL zero. No streaming or model-byte bypass claim.
- Additive typed links on modern protocol; legacy JSON text and existing structured output remain. Schema 7, 23 Tools unchanged. The existing SDK's uritemplate v3.0.2 dependency is directly imported by tests; no version or go.sum change.

## R4/R5 — evidence

Focused P2/S3/cache/revocation tests and vet: original `b9aa45a930a92a87e70d0d1aba9bb092` exit 0; full Control race-short and full build `1f59265071eb45b537436724e6e29bd2` exit 0 (31.423s). Final directory-link review fixed normalization of malformed entry names; focused tests, vet, tidy and diff check `61cab55efbbf2cf61bf6e1b1354a4ed6` exit 0. Final exact post-hardening full Control race-short (31.265s), all-package build, vet, module tidy-diff, diff check and fixture inventory/service restoration all passed: original `0285be51d9518a7c7a328c73322f8daa` exit 0. No weakened test oracle.

Restricted Incus 7.7 dir-pool nested lab outer `048f5b87-7e04-439e-8c76-0d9f4441e6b3`, service UID 1001, Project user-1001, localhost-only candidate against existing isolated installed ledger. Previous service restored. Initial witness `29115b2c85f841577d77bcc5363c37bb` passed stopped text/binary/empty and scope negatives, then failed because test CLI used -token-id rather than -id. Original tokens revoked and originals reconciled; resumed original `60ac00c011e121f8c49b0db117ab2d33` exit 0. No blind replay. Final exact post-hardening candidate SHA256 `464de0965fedbe3b2be37f87922d11554f7548bcfad07122576f256af1ae91af`; original `d18935a237d2bc80b15a7c9572a6a63d` exit 0, both streams observed. Final fixture UUID/incarnation `1876ce28-140f-47d2-9f6b-3fa3ee5a2f19`.

Final oracle: 23 Tools, one static template, empty resource inventory; actual typed links from read/list; 17-byte UTF-8 and reserved filename, 65536-byte binary, zero bytes exactly match independent native readback; never-started access did not boot; wrong incarnation, foreign and malformed denied; second live Actor revoked during test, primary still works; raw 2025-03-26 HTTP tools/call one JSON text item and exact bytes, no-store; Running/Stopped-again readback; 65537-byte refusal with Tool fallback; exact deletion and stale URI denied. Go SDK client and raw legacy client are real HTTP witnesses, not external ChatGPT/Claude connector support claims.

Final native originals (all SUCCEEDED; large fixture Exec exit 0 verified):
- Create 6ae09a93a0e01b18916df46a14eb77fe; three creates 37fc7836b6e80a06531f519d24fd8b7c, 21d586d8b57bbdfd730ffde3579ce234, 517680154a9555cfffe149e550c02f8d.
- Start 2ef659b13c3b41bf9b042bb8b50e37ef; large fixture Exec ef0eadabeb6a44525af22a15c0580d83; stop 3ab155cc1983c4209d47dac6e1abc453; delete 6c062789db756d47032faf3a470e9027.

Witness source: [witness.go.txt](native-filesystem-p2/witness.go.txt), SHA256 32b9682f3c983d95244ea462833f5831930f36c000f5f9e9b65c60c3d5c6c429. Lab-only assumptions: dedicated restricted service, prepared local image, exact isolated ledger, locally issued short-lived test tokens, candidate loopback endpoint and independent scoped native socket. Do not run against arbitrary shared installations. No raw tokens in repository.

External clients without Resources must use existing Tools; actual connector-specific rendering/support and model-mediated bytes are P6.2 measurements. Subscription, experimental Files, existing-file editing and transfer remain out of scope. P2 functional acceptance is not integrated release acceptance; final current-head required CI must pass before formal R5 closure.
