---
id: 260909-srx
status: complete
completed: 2026-09-10
scope: preparation-and-design
---

# Endpoint preparation and context design

Completed the preparation slice after the committed release baseline. This record does not claim named endpoint dispatch, MCP production support, durable memory implementation, live model conformance or cloud deployment.

## Delivered

- `d9ce780a`: malformed credential-proxy overrides now fail closed. Parser/Handler reject invalid or duplicate/unknown routes and ambiguous URLs, including unkeyed routes, without echoing private configuration.
- `ddb2896d`: credential sidecar uses the selected forward proxy, with loopback-only bypass. Pod tests cover executor/planner/verifier and disabled egress. A subprocess test exercises the real Go default outbound transport. Source chart comments and generated templates agree.
- `2cb11545`: opt-in inference protocol probe, example profiles, SDK HTTP fixtures and a separate in-process MCP compatibility probe. Production Python dependency pins remain unchanged.
- [Inference/hosting guidance](../../../docs/inference-endpoints.md): endpoint contract, local/OpenRouter/AWS sequence, cloud alternatives, cost model and explicit missing gates.
- [MCP/memory design](../../../docs/mcp-memory-design.md): current protocol research, SDK feasibility, scoped context service, private memory store, provenance, recovery/deletion, staged delivery and acceptance cases.
- [Learning review](../../../docs/agent-learning-review.md): source-grounded deductions from the two requested articles and the local audit, including corrected premises and unmeasured outcomes. No private source prose or identifiers copied.
- [Findings](../../../docs/development-findings.md): fixed proxy configuration/network wiring; open workspace-boundary issue and SDK/serving footguns distinguished from demonstrated runtime exploits.

## Verification

| Check | Result / limit |
| --- | --- |
| `make lint-fix` | Passed, zero issues. An initial cyclomatic-complexity failure prompted extraction of the sidecar environment helper before the passing run. |
| `make test` | Passed; controller package 73.049s, credproxy 0.966s, podjob 14.399s. |
| Focused proxy/Job packages | Passed, including default-transport subprocess routing. This fixture uses HTTP and does not establish TLS CONNECT or enforcing-CNI behavior. |
| `make test-langgraph-verifier` | Passed: 453 tests, including real local SDK HTTP tool/result/stream traffic and a missing-usage failure. No remote model call. |
| MCP bridge probe | Passed in a temporary environment: mcp 2.2.0 with existing direct LangChain/core/LangGraph/Pydantic pins. Discovery → StructuredTool → in-process call/result. No HTTP/auth or legacy protocol proof. |
| `make helm`, Helm lint/render, dashboard RBAC assertion | Passed; commit hook also passed chart reproducibility. Chart defaults unchanged. |
| `make lint-config` | Passed with pinned tool access. The restricted attempt failed downloading the tool; it was rerun with approved network/cache access, not reported as a code failure. |
| `git diff --check`, local research links and privacy patterns | Passed before committing research artifacts. User-owned untracked browser artifacts excluded. |

Prior baseline verification, including fast integration tests and repeated race-focused suites, is in [260909-sd1](../260909-sd1-align-release-documentation-repair-bound/260909-sd1-SUMMARY.md). It is not re-labelled as a new live endpoint test.

## Continue from here

1. Implement named endpoint resolution across API, envelope, Job, SDK, network and accounting before widening provider selection.
2. Implement context M0–M2: protect writable-worktree/evidence boundaries, add read-only MCP grants/bridge and separate private memory with recovery/deletion.
3. Run isolated-container/enforcing-CNI tests and actual planner/executor/verifier conformance with explicit model, provider, credential binding and spend/capacity bounds. Then run paired held-out workload experiments (M3).
4. Promote only on evidence and explicit deployment authorization for an independently selected environment. No cloud control-plane actions, billable model calls, model downloads, publication or remote CI settings changes occurred in this slice.

The design research is complete; the above implementation and live evidence remain open. This separation is intentional scope accounting, not a deployment-ready verdict.
