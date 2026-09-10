---
id: 260910-hvk
status: in-progress
mode: quick-validate-inline
production_gate: BLOCKED
---

# Qualify manager-dispatched MCP Jobs under Cilium

Continue from `ac80ad32`. Execute inline under the GSD Codex adapter. Use an
owned disposable Kind cluster and private kubeconfig/evidence directory. No
cloud/account access, paid inference, private deployment references or chart
values edits. Leave `.playwright-mcp/` untouched. Serialize commits and tests.

## Task 1 — Build a reproducible combined fixture

Run the shipped manager, credential proxy and LangGraph runtime. A deterministic
HTTPS OpenAI-compatible fixture drives the real SDK; do not override model
construction or manually manufacture a dispatch envelope. The manager must
resolve the named endpoint and MCP catalog, register the durable grant and create
the executor Job. Load immutable runtime image references into the owned cluster.
Use the adopted gateway, authenticated policy adapter, shared Kubernetes ledger,
and Cilium boundaries. Seed an anonymous repository and declarative work with
independent result checks. Preserve sandbox/Git/evidence protections.

Files: a bounded `hack/probe-mcp-combined/` runner and fixtures; reuse checked
component helpers where their exact contracts apply. Changes to production
code require a reproducing regression and root-cause fix.

Runtime finding F-65: the legacy controller mtime scan walks the entire Project
PVC, so reporter/sibling/Git writes fail an otherwise valid executor. Retire that
Phase-2 fallback: the shipped executor's complete committed/uncommitted Git
delta check is the declared-output enforcement owner. Preserve its sandbox and
protected evidence controls. Verify the real emitted failure at the controller,
shared-artifact isolation at the runtime, and the fresh combined cluster path.

## Task 2 — Exercise M0–M1 integration and recovery

Start with local deterministic MCP fixtures, then the selected anonymous public
read-only documentation server using an explicitly qualified schema/protocol.
Check live discovery/calls, result use, overlapping aliases and upstream
credentials, scope denials, raw/proxy bypass, argument/call/resource limits,
errors/restarts and manager registration/Job retry behavior. Include stale
registrar fencing and cold trust replacement on the combined path. Correlate
Job identity, ledger debit, upstream attempt and accepted artifact separately.
Do not substitute component test success for combined evidence.

## Task 3 — Verify and record

Run meaningful fixture regressions and required Go lint/full tests after Go
changes. Inspect actual manager logs and Kubernetes state before diagnosing
runtime failures. Require concrete independent receipts and owned-cluster
cleanup. Record defects separately from hypotheses, update qualification and
STATE accurately, and commit in reviewable units. Leave any unexecuted matrix
items open rather than treating this task as a production promotion.

## Inline plan validation

PASS: this advances the missing combined path directly using production entry
points. Fixture services replace billable inference and provide controlled
negative cases; one actual third-party tool is still required for M1. Existing
component pins are preserved or replaced by an explicitly reviewed combined
profile with tests. M2 memory, representative M3 comparisons and authorized live
inference remain subsequent requirements of the active goal.
