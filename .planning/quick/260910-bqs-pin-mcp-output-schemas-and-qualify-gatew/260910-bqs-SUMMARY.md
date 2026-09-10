---
id: 260910-bqs
status: complete
verification: passed
production_gate: BLOCKED
date: 2026-09-10
commits: [83bfa1be, 6a6f33dd, 61236c04, 0e1b4956]
---

# Pinned output schemas, actual protocol qualification and finite enforcement

The authorized sequence is implemented and locally qualified. Production remains
BLOCKED; this quick task does not complete M0–M3 or durable memory.

## Delivered

- `83bfa1be`: optional pinned output-schema/digest pair in the Go grant/catalog,
  shared Go-emitted golden, exact discovery matching and bounded structured
  result validation in the official Python SDK bridge. The model receives the
  validated JSON; companion text cannot replace it. Go/Python keyword restrictions
  match, including regex and header-mapping rejection.
- `6a6f33dd`: actual pinned TLS agentgateway → public documentation server
  qualification using production GatewayTransport/MCPBridge and locked SDK.
  Both legs negotiated `2025-06-18`; explicit support retains exact-version
  validation. Filtered discovery, ten validated search results and denial of an
  ungranted tool passed. No synthetic translation or silent fallback.
- `61236c04`: Python opaque identities now match Go's existing colon/253-character
  contract. A Go-emitted `revision:1` grant reproduced the mismatch before fixing it.
- `0e1b4956`: CLI-scaffolded MCPGrant API; immutable snapshot/window and monotone
  spent/revoked status; trusted registration before signing; separate authenticated
  ExtMCP service and finite Kubernetes debit; bounded expiry collector and RBAC.
  Exact upstream wire stubs are pinned and checksummed, without importing unrelated
  API-module dependencies. Source image and deployment prerequisites are included;
  chart values remain unchanged and the service is disabled by default.

## Verification

- Required generation, `make lint-fix`, full `make test` including real envtest
  CEL/contention tests, and the chart reproducibility commit hook passed.
- All 550 Python tests passed. Schema/identity regression failures were observed
  before fixes. Exact adopted file hashes, Python syntax, diff and privacy checks passed.
- Actual public gateway/SDK probe passed four compatibility observations using
  one fixed anonymous query. It used a 128 KiB response class and returned 19,522
  bytes of validated JSON. This did not qualify a production catalog or image.
- Production ledger/adapter probe: 22 passing checks, plus one intentionally false
  production-enablement record. Separate registrar/policy/collector RBAC, real mTLS
  missing/wrong-peer denial, invalid arguments and missing grants, exactly two
  admissions among 32 concurrent raw calls across two policy paths, no refill
  on repeated exhausted-grant calls, revocation and outage denial all passed.
  Correction from quick 260910-gsp (F-58): the restart selector matched no
  Deployments; this run did not prove process replacement. The follow-up requires
  explicit Deployment names and changed Pod UIDs before asserting persistence.
  Exactly four approved calls reached the capturing upstream, with no worker
  bearer, cookies or caller-selected scope headers.

Private temporary evidence basenames: `tide-mcp-protocol-rl14pjf5` and
`tide-mcp-production-gghbqttw`. The latter used the normal policy image with ID
`sha256:89d4c2a3808b87c758d5affd5d3a31894d9a0c9bba7e189f75c61f769087541e`.
All owned clusters/containers/networks were removed, including failed attempts.
The temporary diagnostic policy image was removed. Local normal build images
remain available; no images were published.

## Findings and adjustments

F-51/F-52 cover the reproduced cross-language mismatches. F-53 records the
Kubebuilder entrypoint and upstream API-module dependency footguns. F-54 records
new-CRD object-count quota initialization: hard limits can precede usage status,
and registration correctly denies until accounting initializes. The fixture
shortens quota resync and waits for both fields without bypassing admission.
F-55 records ignored custom JWT `requiredClaims` names. F-56 records the actual
gateway stripping the bearer before ExtMCP: `preserveToken: true` is required
alongside full upstream header replacement. The final normal-image probe covers
both the stripped-token negative case and upstream credential isolation.

## Remaining work

Combine the policy/ledger with a running manager, actual executor Job and approved
third-party server under the deployment CNI/proxy boundaries. Qualify HTTP/2 and
resource ceilings, controller load, expiry, trust rotation and etcd restore
fencing together. Preserve the five-minute lifetime, mandatory sandbox and Git/
evidence boundaries. M2 memory and M3 workload/live inference remain independent
gates. No paid calls or cloud/account operations occurred. Public planning stays
anonymous; `.playwright-mcp/` was untouched.

See [full qualification](../../../docs/mcp-qualification.md),
[deployment inputs](../../../config/mcp/README.md) and
[verification](260910-bqs-VERIFICATION.md).
