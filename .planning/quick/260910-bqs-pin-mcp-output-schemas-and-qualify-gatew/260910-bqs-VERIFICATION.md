---
id: 260910-bqs
status: passed
scope: authorized implementation and component qualification
production_gate: BLOCKED
date: 2026-09-10
---

# Verification

| Required outcome | Evidence | Result |
| --- | --- | --- |
| Pinned output schema through Go and Python | Shared Go-emitted output golden; discovery presence/structure checks; structured-result validation, missing/invalid/unpinned/oversized results and poisoned companion-text regressions | PASS |
| Explicit actual gateway protocol qualification | Pinned v1.5.0 TLS gateway, production transport/bridge, locked official SDK and public documentation endpoint; initialization, filtered discovery, validated structured result and ungranted-tool denial | PASS |
| Immutable finite ledger | CLI-scaffolded MCPGrant CRD; generated CEL rejects spec changes, status removal/refill, spent over limit and reversed revocation; real envtest API admits exactly two of 32 competing calls | PASS |
| Registration before credentials/Job | Every admission role checks stored digest and original JWT validity; registration/Create failure and retry-candidate tests; actual registrar account creates entries before runtime starts | PASS |
| Independent request enforcement | Actual gRPC adapter requires gateway mTLS plus independently verified JWT, registered snapshot/native tool/schema and committed conditional status update; bare Pass has no mutation or metadata | PASS |
| Separate privileges | Nine actual Kubernetes allow/deny checks for registrar, policy, collector and unprivileged worker account | PASS |
| Shared budget and restart | Two gateway paths target separate policy Deployments; 32 raw requests with reused RPC ID yield exactly two forwards. Correction F-58: the restart selector matched no Deployments; process replacement was not established | PASS for budget; restart evidence withdrawn |
| Fail-closed invocation | Invalid type/extra arguments, absent registration, absent policy bearer, wrong/missing client identity, revoked grant and policy outage deny | PASS |
| Uncertainty/expiry/retention | Tests for lost acknowledgment after commit, expiry after commit, bounded conflicts, revoked/expired/mismatched entries, collection and expired registration replay | PASS |
| Actual upstream boundary | Exactly four approved calls; fixed expected arguments and headers; worker token/cookies/unlisted scope absent | PASS |
| Build and regression gates | `make manifests generate`, `make lint-fix`, full `make test`, all 550 Python tests, `make helm` and chart reproducibility commit hook | PASS |
| Generation and confidentiality | Exact adopted ExtMCP hashes/license; unchanged chart values; changed-file privacy/diff checks; private captures and temporary credentials outside Git | PASS |
| Owned environment cleanup | Every created Kind cluster removed; public protocol Docker resources and temporary debug image removed; user-owned files untouched | PASS |

The task used the existing GSD quick workflow with inline plan validation and
verification. No additional external reviewer or model call was used. The
three-way review from the preceding task remained the design contract.

Production remains BLOCKED. This task did not run the ledger in the complete
manager → executor Job → gateway → third-party route under Cilium, prove etcd
rollback recovery or overlapping trust rotation, stress frontend HTTP/2 limits,
or measure representative TIDE controller load. The public SDK and raw policy
experiments are separate evidence. No production runtime/catalog was promoted;
memory remains unimplemented. These limits are explicit in the report, default
installation and next steps.

Local logs: `tide-bqs-complete-go.log`, `tide-bqs-ledger-last-lint.log`,
`tide-bqs-final-python.log`, `tide-bqs-ledger-commit.log` and
`tide-bqs-production-final.log`. Private runtime evidence basenames are recorded
in SUMMARY; no private deployment associations are stored here.
