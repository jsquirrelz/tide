---
id: 260909-tp5
status: complete
completed: 2026-09-10
scope: design-correction
---

# Third-party MCP gateway scope corrected

Commit `5c090281` revises the [design](../../../docs/mcp-memory-design.md) to the user's intended direction: TIDE Jobs are MCP clients of an adopted shared cluster gateway that connects third-party servers. Exposing TIDE orchestration as MCP tools is outside scope. Memory has an independent service/store and scaling lifecycle.

Compared primary documentation for agentgateway, ContextForge, Docker MCP Gateway and AgentCore Gateway. agentgateway leads the compatibility spike, with no release or deployment claimed as verified. Platform operators own gateway installation and cluster-wide APIs; TIDE resolves namespace-local Project/role grants and uses a small client bridge. Require separate authentication proof on both network legs, per-principal discovery and call authorization, upstream credential isolation, bypass denial and replica/session tests.

The earlier in-process SDK server is explicitly a client fixture; it does not establish gateway or third-party integration. M1 now requires an actual executor Job discovering/calling a real approved third-party server through the gateway. F-15 records catalog/identity/egress boundary risks, including the limit of HTTPS hostname filtering.

Validation: local documentation links, absence of obsolete combined-service configuration, corrected data-flow/acceptance wording, privacy-pattern scan and `git diff --check` passed. Documentation-only change; no runtime tests rerun, no dependencies changed, no gateway deployed, no cloud or model calls made. The prior preparation summary remains historical; this correction supersedes its combined context-service recommendation.

Next: pin and exercise the gateway in an isolated environment, then implement TIDE's client/configuration binding and the independent memory path. All runtime adoption gates remain pending.
