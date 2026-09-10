---
status: complete
date: 2026-09-10
scope: bounded client implementation and local gateway qualification experiment
production_gate: BLOCKED
commits: [6ce90e74, 44feedd3]
---

# Bounded MCP client and gateway qualification

Implemented the official SDK bridge and completed the local qualification experiment. **Production remains blocked** by missing independent gateway argument validation and shared dispatch quotas. This does not complete M0/M1, qualify a production image or implement memory.

## Changes

- `6ce90e74`: strict grant/schema validation, exact HTTPS transport with connection-time private-address checks, raw wire bounds before SDK parsing, absolute discovery/call deadlines, serialized call budget, no continuations/redirects/ambient proxy/cache, bounded metadata receipts, and planner/executor/verifier integration. Reducers stay tool-free. Added pinned/hash-locked SDK/transport/validator dependencies, shared Go-issued grant golden, Docker COPY/import guard and meaningful regressions.
- `44feedd3`: anonymous fixture credentials produced by the real Go issuer, reusable production-policy qualification mode, actual executor Job using the real entrypoint and deterministic model, TLS/Cilium/Squid evidence, replicas, grant revocation and old-key trust rejection. Local scripts do not access cloud accounts, paid models or real deployment configuration.

The client permits a deliberately narrow schema/content/transport subset. Digests are opaque Go-issued identities; live schemas compare pinned structures. Text-only results and finite HTTP response bodies are supported. Backtracking regex schemas, header mappings, output schemas and references are rejected. Command sandboxing and declared-output/deterministic-commit behavior remain mandatory. Detailed contract: `docs/mcp-client.md`.

## Verification observed

- `make lint-fix`: 0 issues.
- `make test`: exit 0, including controller envtest (77.256 seconds) and shared MCP golden. This is the repository's required Go tier, not every optional integration suite.
- `make test-langgraph-verifier`: **530 passed in 17.99 seconds**, up from 484 before this task.
- `make verify-langgraph-pins`, shell/Python syntax checks and final diff checks passed. No generated API/CRD/RBAC/chart changes; fixed chart values untouched.
- Final fresh Kind/Cilium qualification: **84 records, 81 passing checks, three failed enabling-gate observations**. An actual executor Job read the approved gateway tool result, used it to create a declared file, committed it and recorded a successful receipt. Real Bubblewrap probes denied evidence/Git mutation and cleared the MCP token from command children.
- Tested local runtime image ID: `sha256:b4b1be4db735a0ba256684089fd005a8d99c9ee97ae24592df658438eea93ce6`. This is experimental evidence, not an operator-qualified production image.
- Revision revocation after rollout: 2.51 seconds. Old signing-key rejection after trust replacement: 2.54 seconds. These are single local observations, not SLOs, concurrent rotation guarantees or proof of in-flight upstream cancellation.
- All four clusters created by this task were removed. Existing user resources and `.playwright-mcp/` were untouched. No cloud operations, paid model calls or pushes.

Evidence remains in private local temporary output (`/tmp/tide-mcp-client-*.log`, `/tmp/tide-mcp-qualification-final.log` and the final runner's printed private directory). Credentials/manifests were not copied into the repository; the only public fixture extracted is the Go-issued credential-free grant golden.

## Failed gates and findings

1. An authorized raw call with `key: 42` reached a server advertising a string. v1.5.0 MCP RBAC rebuilds an identity-only CEL context; a strict argument predicate also rejected valid calls (HTTP 400). This confirms F-25 and adds the precise F-30 integration limitation.
2. Three raw calls succeeded for a grant with `maxCalls: 2` (F-31). The client limit is not independent gateway enforcement. Native per-replica refill limits do not establish a shared dispatch ledger.
3. F-32 records prevented SDK redirect/continuation and synchronous-regex footguns. F-33 records the missing Docker COPY/import guard caught by the first actual Job and fixed before commit. F-34 records a harness readiness blind spot: Ready Pods were followed by a client connection refusal; a positive Service-path readiness probe now precedes assertions.

Earlier qualification attempts exposed the missing COPY, a test-policy CEL syntax error, and the readiness race. Those attempts were not counted as passing evidence. The final corrected fresh run completed, explicitly reporting `gate_decision: BLOCKED` for production.

## Next work

Evaluate an adopted implementation of agentgateway's supported `mcpGuardrails` processor interface plus shared quotas; otherwise reconsider the conditional gateway choice. Do not fork the gateway or build a TIDE MCP server. Then qualify a real approved read-only third-party server through the actual manager admission/Job path, with remaining upstream restart/cancellation and network cases. Microsoft Learn is a public documentation candidate, not a tested integration. Memory remains an independent M2 service/lifecycle, followed by M3 and live inference gates under explicit spend authorization.
