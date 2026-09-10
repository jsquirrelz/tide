---
status: complete
production_gate: BLOCKED
date: 2026-09-10
commit: 3050a3f2
scope: adopted-component evaluation and proposed enforcement contract
---

# Enforcement spike complete

Retain agentgateway conditionally. Evaluated OPA, Kyverno Authz, AxonFlow, Envoy RLS, Limitador and ContextForge/CPEX; no evaluated drop-in combination establishes TIDE's full approved-schema and finite-dispatch-budget contract. The concrete next slice is a narrow external ExtMCP adapter using the existing Go schema validator, manager-only immutable-grant registration, and a PostgreSQL conditional-debit ledger. The service is not implemented or enabled.

## Delivered

- `docs/mcp-enforcement-spike.md`: evidence, source pins, alternatives, trusted registration and debit semantics, crash/restore limits, scaling and next acceptance matrix.
- `hack/probe-mcp-enforcement/`: pinned local OPA/Envoy/Valkey experiments plus an isolated PostgreSQL SQL primitive. No production module, dependency lock, API, generated manifest, chart or memory-backend changes.
- Findings F-35–F-41 distinguish source-confirmed paths, runtime incompatibilities and missing integration. Updated client/grant/gateway/memory documents to point to the next implementation rather than repeat the completed evaluation.

## Evidence

- Component runner: 27 expected observations, exit 0; several observations are incompatibilities and its final production gate remains BLOCKED.
- OPA: simple schema checks pass; 2020-12 `unevaluatedProperties` negative input is accepted; ExtMCP RPC returns `UNIMPLEMENTED`.
- Envoy RLS: two processes share exhaustion; 16 concurrent calls admit exactly two; limiter restart preserves counts. Same-dispatch window reset, unknown descriptors and deliberate nonpersistent-store loss demonstrate unsuitable hard-budget semantics.
- SQL runner: 15 checks, exit 0. Exactly two admissions among 16 sessions, wrong/missing/expired/revoked grants denied, direct registration/refill privileges absent, committed exhaustion survives a forced server crash, deleted registration cannot be recreated by charging.
- Python/YAML syntax and diff checks passed. Production suites were not rerun because production Go/Python and dependencies did not change.
- Labeled-container/network/volume listing was empty after both runners. No Kubernetes clusters were created or accessed.

Local execution logs: `/tmp/tide-mcp-enforcement-run.log`, `/tmp/tide-mcp-ledger-run.log`. The final runners print private temporary evidence directories. Receipts and component logs remain outside the repository; public image/source pins and deterministic fixtures are committed.

## Deviations and limits

- OPA's selected image has no native ARM64 manifest; used explicit AMD64 emulation. No performance conclusions.
- Initial GitHub latest-release lookup chose Envoy RLS 1.4.0 (2020); upstream documents current commit-tag publishing. Final evidence uses `8fe6ea42` and its digest.
- Local Docker internal bridges did not publish requested host ports. Component services use a dedicated bridge and loopback ports; no outbound-network enforcement claim. PostgreSQL has networking disabled.
- Docker reassigns the selected ephemeral host port after restart on this host; the runner rediscovers it. Storage-loss probing reconnects the limiter before assessing recovered quota, since stale pooled connections can initially fail.
- Added the SQL primitive after adopted-component evidence ruled out a complete off-the-shelf fit. It proves a database operation, not a policy service, live gateway, manager admission, synchronized replica failover or rollback-restore safety.
- Generated Python bytecode was removed from the local commit and ignored before closeout; only source artifacts remain tracked.

No account/cloud operations, paid calls, third-party MCP calls or production deployment occurred. No private deployment associations were written. `.playwright-mcp/` remains untouched.

## Next

Implement trusted idempotent registration plus a pass/deny-only ExtMCP adapter; validate complete grant identity, schema parity, bounded resource use and durable debits. Test through two real gateway/policy replicas with observed upstream counts, outage/restart/revocation and admission retries. Then full manager/Job/third-party M0–M1 evidence, independent memory M2 and workload/live inference M3 under appropriate authorization.
