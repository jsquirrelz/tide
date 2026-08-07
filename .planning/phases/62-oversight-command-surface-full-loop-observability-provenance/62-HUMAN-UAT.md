---
status: testing
phase: 62-oversight-command-surface-full-loop-observability-provenance
source: [62-VERIFICATION.md]
started: 2026-08-07T14:30:00Z
updated: 2026-08-07T15:10:00Z
---

## Current Test

number: 4
name: Operator sign-off on the OVR-05/OBS-06 evidence
expected: |
  Operator reviews `62-14-oversight-live-proof/RESULT.md` (three-verb live proof, $0 spend, per-leg evidence + the recorded gaps-to-close-first verdict now closed by 62-15/62-16), `62-15-rescope-supersede-relap/RESULT.md` (re-lap sparing the anchor), and the new `62-uat-live-check/RESULT.md` (Tests 1–3 run live: rendering verified, copy-commands round-tripped, resume span live — plus the dashboard-RBAC blocker found), and records approval. 62-14's plan forbids self-approval; the orchestrator applied your standing decisions to route gap closure but the final sign-off is yours.
awaiting: user response

## Tests

### 1. Dashboard oversight rendering (live browser check)
expected: On a cluster with oversight state, the culled subtree renders dimmed (opacity treatment, Culled badge distinct from Failed on all three axes), the budget envelope meter shows settled/reserved segments and flips colour at the 80% threshold and on breach, and the ApproveStrip shows the supersede-consequence copy variant for a rescope park (the regenerated bundle at `42805e44` carries this logic for the first time).
result: issue
reported: "All three renderings verified live in a real browser (evidence + screenshots in 62-uat-live-check/RESULT.md): 5 culled shells at computed opacity 0.6 with data-culled=true and no border-left; Culled (CircleOff/gray) vs a live Failed task (CircleX/red) distinct on all three axes in one viewport; envelope meter green 50% → amber at 89% (≥80% flip) → halt-purple + breach row on breach, settled solid + reserved 50%-alpha segments correct; ApproveStrip shows the supersede-consequence copy on the rescope park (WR-06 fix live). BUT the test surfaced a blocker first: on the shipped chart the entire detail surface is dead — GET /api/v1/projects/{name} hangs and dies because the dashboard SA has no batch/jobs RBAC while the Phase-62 spend index lists Jobs through the cached client. Rendering was verified behind a documented UAT-only RBAC grant on the throwaway cluster. Secondary minor issue: an open node panel goes stale on envelope/condition changes until reload."
severity: blocker

### 2. Copy-command round-trip
expected: Clicking any oversight copy-command button (Cull incl. `--force`, Rescope, Budget set/move, Resume) puts a command on the clipboard that runs as pasted against the shipped CLI — no flag errors. 62-14 cross-checked command *shape* only; the paste-and-run leg was never performed.
result: pass
reported: "Every button's exact clipboard payload captured from the rendered page and run against the shipped CLI with zero flag errors: cull --force (verbatim; full cascade + exact 49900 refund), rescope --goal-file (placeholder substituted per the button's own description), budget set --amount (placeholder substituted; sticky per D-12a), resume (verbatim, both placements), approve (verbatim; anchor survived — 62-15 fix holds live). reject captured, not run (mutually exclusive with approve). Note: no 'Budget move' button exists — budget move is CLI-only; the UAT text overstated the surface."

### 3. `tide.oversight.verb:resume` live Phoenix query
expected: After a budget-breach park → `tide budget set` → `tide resume <kind>/<name>` sequence on a live cluster with Phoenix attached, the documented resume-span query returns the manager-emitted span. (Returned empty in the 62-14 leg; 62-16 root-fixed the emitter with 7 deterministic tests but ran no live leg — this rests below D-15's "tests plus one live leg" standard until run.)
result: pass
reported: "Exact sequence run live (breach → budget set 100000 → tide resume): the documented query returned exactly one manager-emitted oversight.resume span (node phase/phase-d-sib, human_intervention true, reason SubtreeBudgetExhausted); exactly-once marker budgetResumeSpanKey stamped. Cull/rescope/budget spans all present in the same session. 62-16 emitter now meets the D-15 tests-plus-one-live-leg standard."

### 4. Operator sign-off on the OVR-05/OBS-06 evidence
expected: Operator reviews `62-14-oversight-live-proof/RESULT.md` (three-verb live proof, $0 spend, per-leg evidence + the recorded gaps-to-close-first verdict now closed by 62-15/62-16) and `62-15-rescope-supersede-relap/RESULT.md` (re-lap sparing the anchor), and records approval. 62-14's plan forbids self-approval; the orchestrator applied your standing decisions to route gap closure but the final sign-off is yours.
result: [pending]

## Summary

total: 4
passed: 2
issues: 1
pending: 1
skipped: 0
blocked: 0

## Gaps

- truth: "Dashboard node detail surface works against the shipped chart (planning DAG, node panels, envelope meters, oversight buttons reachable on a fresh dashboard.enabled=true install)"
  status: failed
  reason: "GET /api/v1/projects/{name} returns an empty reply on the shipped chart: the dashboard SA lacks batch/v1 jobs read RBAC, the Phase-62 spend index (budget.SubtreeSpendIndex → SubtreeReservedFromJobs) lists Jobs through the dashboard's cache-backed client, the forbidden Jobs informer never syncs, and the handler hangs — the entire oversight/detail surface is dead on a fresh install. 62-14 only curl-checked / and /api/v1/config, so this never surfaced."
  severity: blocker
  test: 1
  root_cause: "charts/tide/templates/dashboard-rbac.yaml ClusterRole grants the six CRDs + pods + pods/log + secrets(get) but no batch/jobs rule; cmd/dashboard/api/projects.go:300 builds SubtreeSpendIndex on every detail request via the cached client, registering a Jobs informer the SA cannot start. Empirically confirmed live: reflector loop 'jobs.batch is forbidden' in dashboard logs; endpoint healthy immediately after granting batch/jobs {get,list,watch} to the SA and restarting the pod."
  artifacts:
    - path: "charts/tide/templates/dashboard-rbac.yaml"
      issue: "missing batch/v1 jobs get/list/watch rule for the spend index"
    - path: "cmd/dashboard/api/projects.go"
      issue: "detail handler hard-depends on the Jobs informer via budget.SubtreeSpendIndex; on RBAC denial it degrades to a dead endpoint instead of the intended envelopes-omitted fallback (the error branch at ~line 300 never fires because the cached List blocks on informer sync rather than erroring)"
  missing:
    - "Add batch/jobs {get,list,watch} to the dashboard ClusterRole (read-only invariant ⊆{get,list,watch} preserved; update make helm-rbac-assert expectations if it pins the rule set)"
    - "Regression: helm-template test asserting the jobs rule renders; plus a check that GET /api/v1/projects/{name} answers (envelope-omitted at worst) when the Jobs informer cannot start, so an RBAC regression degrades instead of killing the surface"
  debug_session: ".planning/phases/62-oversight-command-surface-full-loop-observability-provenance/62-uat-live-check/RESULT.md"
- truth: "An open node detail panel refreshes its envelope figures and blocking conditions as they change"
  status: failed
  reason: "With the phase-d-sib panel open, a tide budget set spec change and the controller-set BudgetExhausted condition never appeared until a full page reload + node re-click; the SSE connection stayed 'connected' and execution-pane task states kept live-updating throughout."
  severity: minor
  test: 1
  root_cause: "projectDetail refetch does not fire for child condition/spec-only changes while the panel is open (observed live; exact SSE trigger set not traced further)"
  artifacts:
    - path: "dashboard/web/src/App.tsx"
      issue: "open-panel staleness for envelope/condition changes"
  missing:
    - "Refetch projectDetail (or patch the open panel's nodeRef) on child condition/envelope SSE events"
  debug_session: ".planning/phases/62-oversight-command-surface-full-loop-observability-provenance/62-uat-live-check/RESULT.md"
