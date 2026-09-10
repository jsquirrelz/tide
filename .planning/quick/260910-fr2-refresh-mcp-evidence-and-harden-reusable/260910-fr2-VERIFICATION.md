---
id: 260910-fr2
status: passed
scope: documentation and configuration/lifecycle prerequisite
production_gate: BLOCKED
date: 2026-09-10
---

# Verification

| Required outcome | Evidence | Result |
| --- | --- | --- |
| Accurate claims and references | Findings statuses, enforcement diagram/direct registration, historical store/cache assertions and current inference/MCP roadmap reconciled; relative links/anchors checked | PASS |
| Reusable checked configuration | Gateway policy and policy/collector JSON are byte-pinned; runner validates the same rendered artifacts before applying; unknown fields and unsafe mutation subcases reject | PASS |
| Narrow contract | Exact scopes, tool/backend, JWT time mitigation, preserved bearer plus full upstream header replacement, final request-only mTLS ExtMCP, disabled retries and finite resources; no new policy language/compiler | PASS |
| Actual readiness | Real quota hard/used initialization and authenticated single-tool discovery through both gateways before raw admission assertions | PASS |
| Separate identities | Nine real Kubernetes privilege checks; wrong service URI denied and absent client certificate fails TLS | PASS |
| Finite ledger preserved | Exactly two of 32 concurrent raw calls; repeated exhausted grant denies; remaining capacity succeeds; revocation/outage deny. Correction F-58: the restart selector matched no Deployments, so this run did not prove process replacement | PASS for admission; restart evidence withdrawn |
| Upstream contents/count | Four expected calls, exact approved argument set, worker bearer/cookies/scope absent and fixed trusted headers retained | PASS |
| Scheduled cleanup | Real CronJob under collector account completed and logged one deletion; old expired sentinel removed, recent expiry retained, all existing specs/statuses preserved | PASS |
| Resource lifecycle | Two one-replica gateway/policy paths with Recreate; finite CronJob start/run deadlines, zero retries, history/TTL and CPU/memory limits; mutation checks reject deviations | PASS within fixture scope |
| Regression/CI | Nine new configuration test groups and three existing acceptance-tool tests; Python syntax/CI wiring; chart reproducibility and commit hook pass | PASS |
| Ownership/privacy | Dedicated kubeconfig and fresh Kind removed; private evidence outside Git; no cloud/paid calls; user-owned untracked directory untouched | PASS |

Actual run: 27 expected checks passed, plus the intentional false production
record. See [summary](260910-fr2-SUMMARY.md) for evidence/image identity.

This task does not prove frontend HTTP/2 overload behavior, a physical remote-work
bound, production replica enforcement, HA, etcd rollback fencing, overlapping trust
rotation, representative controller load or the combined manager/Job/Cilium/
third-party route. Memory remains independently unimplemented. Full Go/550 Python
results are prior evidence, not new executions in this configuration-only slice.
The GSD prerequisite passes; production and M0–M3 remain BLOCKED.
