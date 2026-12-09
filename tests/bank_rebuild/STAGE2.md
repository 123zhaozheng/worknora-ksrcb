# Stage 2 acceptance plan

All rows below are **planned** until observed on a separately pinned, immutable
candidate with synthetic roles/data. The existing Wave 1 plan and tests stay
unchanged. Keep the actual candidate evidence outside Git.

Generate ephemeral files with `python3 -B tests/bank_rebuild/stage2_fixtures.py
--output <fresh-scratch-directory-outside-this-checkout>`. Its fixture tests
only check bytes, file digests and scope separation; no app use is implied.

| ID | Normal product action | Required observable result |
| --- | --- | --- |
| S2-UP-01 | Author picks bounded uppercase TXT (UTF-8 BOM + CRLF) | One private draft; stored canonical UTF-8 looks right; provenance is file kind/name only. |
| S2-UP-02 | Author picks simple MD then MARKDOWN | Each supported extension leads to its own private draft; no raw download or independent published native import. Record separate screenshots when observable. |
| S2-UP-03 | Reader searches for the exact unsubmitted file body's canary | No result and no private content or title leaked. |
| S2-UP-04 | Author submits file-based draft | Pending; assigned distinct reviewer can see it, author cannot approve. |
| S2-UP-05 | Assigned reviewer returns it, author revises and submits again | Return reason, a distinct revision with provenance appropriate to that revision; nobody is counted as their own reviewer. One screenshot per operation. |
| S2-UP-06 | Reviewer approves, waits for native indexing, and reconciles | Approve marks pending indexing, not immediately released; require actual native completion and active pointer. |
| S2-UP-07 | Reader searches for the approved current body and opens derived view | Only the permitted pinned revision, correct text visible; no original file/download claim. |
| S2-UP-08 | Author selects exactly 65,536 UTF-8 raw bytes | Accepted privately if that version's verified contract uses this boundary; no automatic indexing of private data. |
| S2-UP-09 | Author selects a 65,537-byte file | Clear rejection without private draft/queue change. |
| S2-UP-10 | Author selects a simple file not decodable as UTF-8 | Clear rejection, no draft; no crafted payload or parser abuse. |
| S2-UP-11 | Author selects blank and empty text files | Each rejected without a draft. |
| S2-UP-12 | Author attempts an unsupported CSV via ordinary picker | Picker excludes it or application rejects it; don't treat an unattemptable selection as backend proof. |
| S2-SC-01 | Native Reader explicitly picks ordinary library A | Body-only literal matches only A; no B/outside/controlled results. |
| S2-SC-02 | Same Reader explicitly picks ordinary libraries A and B | Both real indexed matches, correctly identified as distinct; excludes ordinary C. |
| S2-SC-03 | Normal explicit selection combines A and known controlled library | No combined results or partial ordinary response; preserve the actual neutral status/diagnosis. |
| S2-SC-04 | Normal explicit A + unavailable existing synthetic fixture scope or selection stale since removal | Atomic no-data response; distinguish unknown, foreign and invalid syntactic input if separately exercised. |
| S2-SC-05 | Ordinary catalog/detail/viewer navigation after combined search | No regression in the native ordinary path and no broadened workspace. |
| S2-AU-01 | Explicit bank policy administrator opens authorized metadata/audit | Scoped current-tenant receipts only (outcome/since filters when offered); metadata may include verified opaque IDs, action/reason/outcome, revision and timestamp, never query, title, body, policy JSON or secrets. |
| S2-AU-02 | Native ordinary admin without bank-policy entitlement uses normal navigation | No protected names, rows, exports, or audit metadata disclosed. Require native authorization checks, not just hidden UI. |

For the policy admin's effective-scope view, distinguish an explicit policy-admin
grant from authorization to search or read content. Record separately whether
it displays only same-tenant verified KB identifiers/capability booleans.

Read-only native SQLite receipt or sanitized API metadata can corroborate the
role, state and absence assertions, but is not a browser screenshot. Use one
separate real image for each observable action, including safe visible failures.
Capture UTC, case ID, role alias, exact build/binary/frontend hashes, actual
browser/version/viewport, and PNG SHA-256. Missing/unimplemented paths remain
blocked/not run. No claim about Windows, production, real models, URL import,
arbitrary formats, or external bank systems.
