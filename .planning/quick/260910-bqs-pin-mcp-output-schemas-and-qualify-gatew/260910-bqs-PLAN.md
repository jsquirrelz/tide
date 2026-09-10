---
id: 260910-bqs
status: complete
mode: quick-validate-inline
production_gate: BLOCKED
---

# Pinned MCP results, protocol qualification and finite enforcement

Authorized sequence from e3425728: implement pinned output schemas and qualify the actual adopted gateway, then implement the Kubernetes ledger and narrow ExtMCP adapter. Production remains BLOCKED; no cloud/account operations, paid calls or private deployment information. Preserve sandbox, Git/evidence isolation, fresh Job candidates and the fixed chart values contract. User-owned `.playwright-mcp/` is untouched.

## Task 1 — Pin and validate output schemas

- Files: `pkg/dispatch/mcp.go`, `internal/mcp/catalog.go`, Go/Python MCP tests and shared Go-emitted golden, `verifier/mcp_client.py`, grant/client documentation.
- Action: optional paired `outputSchema`/`outputSchemaDigest`; validate bounded object schemas and include them in grant identity. Compare presence and structure at every discovery. Require and validate structured results when pinned; return the validated JSON representation to the model, retaining existing text-only behavior for unpinned tools. Fail on unpinned structured results and unsupported content. Align Go/Python schema keyword restrictions. Record newly confirmed defects.
- Verify: regression RED before the keyword fix; Go-emitted golden consumed in both languages; changed/missing/added schemas, missing/invalid/unpinned/oversized structured content, poisoned text and retry refusal via actual SDK fixtures. Run `make lint-fix`, `make test`, full Python suite.
- Done: both languages carry the same contract, tests pass, atomic implementation commit.

## Task 2 — Qualify both protocol legs

- Files: bounded local gateway compatibility runner under `hack/probe-mcp-enforcement`, anonymous reports/docs.
- Action: pinned agentgateway v1.5.0 against the selected public documentation server and deterministic legacy SDK fixtures; measure actual initialization/discovery, filtered tool list, unchanged schemas, structured results, and one fixed public query. Preserve upstream header replacement and explicit byte/deadline/retry limits. No synthetic handshake counts as runtime proof. Only adopt an additional protocol version if actual evidence and the locked SDK demonstrate it; document any remaining compatibility blocker.
- Verify: disposable owned Docker resources or fresh dedicated Kind/kubeconfig, production MCPBridge/SDK, exact negotiated versions and negative scope calls. Preserve captures outside Git. Remove only owned resources.
- Done: reproducible runtime evidence and bounded claims committed; no production promotion.

## Task 3 — Implement finite ledger and authenticated adapter

- Files: CLI-scaffolded API and generated artifacts, `internal/mcp` enforcement implementation/tests, `cmd/mcp-policy` executable, trusted admission seam, explicit sample deployment/RBAC and docs (no chart values edits).
- Action: immutable registered snapshot and absolute validity, monotone spent/revoked status, manager-only registration before signing, conditional commit-before-pass with bounded retries and no refunds. Authenticate gateway service and validate dedicated JWT against registered identity; validate unmuxed tool/arguments with the Go schema engine. Pass contains no mutations or metadata. Unknown methods/fields, missing registrations, invalid claims, outages, expiry/revocation and uncertainty deny. Add finite retention and recovery fencing instructions; no generic store abstraction or TIDE MCP server.
- Verify: generated CRD CEL/envtest, separate RBAC, contention and failure injection, registration/Create retries and credential invariants, actual gRPC gateway integration with captured upstream calls. Required Go/Python checks and isolated cluster probes. Combined M0–M3 gates remain open unless demonstrated.
- Done: production source and integration tests committed with precise remaining deployment/acceptance limitations.

## Plan validation

Coverage checked inline against the reviewed proposal and user sequence. No new product choices require clarification. Public metadata is evidence only. Schema digests do not attest upstream behavior. Gateway timeout bounds active requests, not remote execution. The initial store is Kubernetes only. Adapter request checks do not promise dynamic response limits. Complete and commit each slice before advancing; update this plan on evidence-driven changes.

Task 1 completed in `83bfa1be`. Task 2 completed in `6a6f33dd`: actual TLS gateway compatibility passed and the negotiated `2025-06-18` was explicitly added after observation. The shared golden exposed a further opaque-identity mismatch, fixed in `61236c04`. Task 3 completed in `0e1b4956`: production source, generated API/charts and actual two-policy Kind integration passed. Production remains BLOCKED. See SUMMARY and VERIFICATION for evidence and remaining M0–M3 gates.
