---
status: partial
gate_decision: BLOCKED
implementation_checks: passed
scope: MCP client and gateway qualification; not M0-M3 promotion
date: 2026-09-10
---

# Verification

The bounded-client implementation checks passed. The local gateway experiment completed and proved that enabling requirements remain unmet; its exit code is not a production approval.

| Required truth | Evidence / result |
| --- | --- |
| MCP capability is consumed explicitly | Strict envelope grant validation, role integration tests, real LangGraph/official SDK calls and shared Go-issued grant golden. Invalid grants fail before model construction. |
| Client operations have finite bounds | Raw JSON/SSE bounds before SDK parsing, exact route/method checks, compressed/redirect/error-response rejection, connection-time DNS tests, schema/tool/pagination checks, startup/call/queue deadline tests and failed-dispatch poisoning. |
| Identity and authority remain scoped | Production-issued JWT signature/issuer/audience/time/scope/grant/revision/tool checks against the actual gateway, across two Projects and two gateway replicas. No MCP reducer tools or implicit resource/prompt access. |
| Real executor uses the result | Actual Kind Job imports production entrypoint and client, reads tool result through TLS gateway, writes a declared file from that value, commits and emits a receipt. Deterministic model only; no model quality claim. |
| Network and command boundaries hold | Cilium denied direct upstream TCP, Squid denied upstream CONNECT and allowed gateway CONNECT; runtime verified CA/SNI. Bubblewrap denied evidence/Git mutation and removed the MCP token from command children. |
| Gateway validates arguments independently | **FAILED:** invalid integer argument reached string-schema upstream. Strict argument CEL also rejected a valid call; identity-only RBAC context confirmed in pinned source. |
| Gateway enforces dispatch quotas independently | **FAILED:** three raw calls succeeded for `maxCalls: 2`. No shared dispatch ledger is configured or claimed. |
| Lifecycle evidence exists | Revision revocation and old-key trust removal passed after explicit rollout. Single-node/two-replica observations only; full overlapping-key rotation, clock error and upstream cancellation remain unqualified. |
| Required checks pass | Go lint 0 issues; required Go suite exit 0; 530 Python tests; dependency pins and syntax/diff checks pass. |
| Real third-party / full admission / workload | **NOT RUN:** fixtures do not substitute for a third-party server, live manager admission or M2/M3/live inference gates. |

No production image promotion, private deployment/account data, cloud resource operation or paid inference occurred. All owned test clusters were removed. `.playwright-mcp/` remains user-owned and untracked.
