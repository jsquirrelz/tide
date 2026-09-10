---
status: passed
gate_decision: APPROVED
scope: isolated gateway spike only; production M0–M3 remain open
date: 2026-09-10
---

# Gateway spike verification

The bounded experiment is complete. Conditional adoption of the pinned agentgateway data plane is supported; this is not production deployment approval or completion of the TIDE MCP integration.

| Planned result | Evidence | Verdict |
| --- | --- | --- |
| Inspect and pin adopted gateway | v1.5.0 schema/source inspected; image index digest pinned; binary reports Git fe6732474a96a0363dfb9822859af4e9bab360fa. Standalone config validated by the binary and applied in Kind. | PASS |
| Two independently authenticated upstreams and scoped callers | SDK/client wire fixtures; Project/namespace/role/dispatch/grant denials, wrong signature/issuer/audience/time, filtered catalogs, denied calls/resources/prompts, and deliberate upstream-key failure. | PASS |
| TLS and enforced service boundaries | Real Cilium 1.20.1 on pinned Kind/Kubernetes 1.33.7. Both namespaces can reach the gateway; raw upstream TCP times out and Squid denies upstream CONNECT. | PASS |
| Protocol/recovery/replica evidence | 2025-11-25 and 2026-07-28, SSE, timeout/recovery, two stateless replicas, gateway/upstream restarts, fail-closed outage and rollout-based grant revocation. | PASS, within fixture scope |
| Reproducible clean run | `bash hack/probe-mcp-gateway/run.sh` exit 0. 361/361 checks, matching the earlier exploratory lifecycle pass. Fresh cluster removed automatically; earlier owned cluster also removed. | PASS |
| Honest findings and next slice | nbf defect and tested CEL mitigation, schema enforcement gap, catalog availability/protocol coupling, redirect and production integration limits recorded in docs/mcp-gateway-spike.md and findings F-24–F-26. | PASS |
| Source hygiene | Python compilation, Bash syntax and git diff checks pass. Task-owned source/docs privacy scan passes; user-owned browser files untouched. | PASS |

The 361 checks comprise 44 per Project across four lifecycle states (352) plus nine lifecycle/mount assertions. An additional diagnostic observation confirms schema-invalid arguments were accepted by the selected gateway policies. The initial JWT-only negative test returned 200 for future nbf; explicit CEL time checks subsequently returned 403 while valid callers succeeded. None of these fixtures makes a model call.

Local evidence: `/tmp/tide-mcp-spike-lifecycle.log`, `/tmp/tide-mcp-spike-clean-run.log`, build logs and the runner's private temporary receipts directory. Rendered Secrets and raw private configuration are not committed. The fresh runner observed grant revocation after rollout in 6.67 seconds; this is a single local measurement, not an SLO.

Required remaining acceptance: actual TIDE grant resolver/issuer and dispatch snapshot, bounded client/schema/result validation, gateway schema enforcement, explicit redirects/destination checks, real third-party server plus executor Job, real evidence isolation, measured revocation and distributed quotas. Stateful affinity, active-stream draining, HA/performance and gateway-controller CRD upgrades were not tested. Memory and live inference gates remain independent. No production code or generated chart/manifests changed, so the full production Go/Python suites were not rerun for this spike-only addition.
