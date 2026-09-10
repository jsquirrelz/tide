---
status: complete
date: 2026-09-10
implementation_commit: 2ee90579
scope: gateway compatibility spike
---

# Adopted MCP gateway spike

Conditionally selected agentgateway v1.5.0 for the cluster data plane. Added a reproducible standalone Deployment experiment under `hack/probe-mcp-gateway/`, without changing production CRDs, controller/runtime behavior, Helm values or production dependency locks.

The pinned gateway and official MCP Python SDK 2.2.0 passed 361 checks in isolated Kind Kubernetes 1.33.7 with Cilium 1.20.1. A fresh execution of `run.sh` passed the same 361 checks and automatically removed its cluster. The exploratory cluster was also removed. Coverage includes two independently authenticated upstreams with overlapping tool names, two Project namespaces, signed scope denial, filtered tools/resources/prompts, legacy/current HTTP protocols and SSE, TLS, raw/Squid bypass denial, two stateless replicas, restarts, invalid upstream credentials and operator grant revocation after rollout. Python compilation, Bash syntax and diff/privacy checks passed.

Confirmed findings:

- F-24: gateway JWT validation accepted future nbf despite requiring its presence. An explicit CEL time-bound allow condition was verified to reject it while preserving valid access. Strict JWT mode must be explicit.
- F-25: selected gateway authorization policies passed an integer argument to a tool advertising a string argument. Both client validation and qualified gateway schema enforcement remain necessary.
- F-26: a failed upstream blocked discovery for another Project sharing the catalog under failClosed; federation also intersects protocol support. Separate permission/failure domains and assert negotiated versions.

The spike's adoption decision and limits are in `docs/mcp-gateway-spike.md`; implementation design and development findings point to that record. The current SDK's independent same-origin redirect handling was noted from installed source, but redirect conformance was not tested.

Next: production M0 grant resolver/issuer, immutable dispatch snapshot, and bounded SDK bridge; then M1 real read-only third-party server plus actual executor Job/evidence proof. Revocation propagation, distributed quotas, gateway schema/redirect enforcement, stateful affinity, in-flight draining and performance remain unqualified. M2 memory, M3 workloads and live inference qualification follow. The gateway controller/chart and its CRDs were not adopted or tested; standalone configuration avoids making those an initial dependency.

No cloud/account operations, paid model calls, pushes, private deployment references or changes to `.playwright-mcp/` occurred. Rendered ephemeral Secrets and detailed run receipts stayed in temporary local storage. Historical milestone completion remains separate from production MCP/memory readiness.
