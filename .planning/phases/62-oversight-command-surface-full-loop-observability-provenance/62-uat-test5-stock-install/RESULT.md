# Phase 62 HUMAN-UAT Test 5 — Stock-Install Oversight Surface + Live-Breach Panel Refresh

Operator delegated Test 5 to the orchestrator ("You can perform this test").
Fresh `tide-test` kind cluster, all `:test` images built from HEAD (post gap-wave
+ WR-01..05 fix round), stub subagents only, **no Phoenix** (not needed for this
leg). **Total spend: $0.00.** Cluster torn down after evidence capture.

## Verdict: PASS — both legs

### Leg 1 — stock install, NO hand-applied RBAC: surface reachable

Chart installed with `dashboard.enabled=true` and image-tag overrides only.
RBAC audit on the freshly installed cluster (before any fixture existed):

```
clusterrole.rbac.authorization.k8s.io/tide-dashboard-readonly     ← chart-rendered, the ONLY dashboard role
clusterrolebinding.rbac.authorization.k8s.io/tide-dashboard
kubectl auth can-i list jobs.batch --as=system:serviceaccount:tide-system:tide-dashboard → yes
```

No `uat-dashboard-jobs-read` or any other supplementary grant exists — the
`batch/jobs` read the prior UAT had to hand-apply now ships in the chart (62-17).

- `GET /api/v1/projects/{name}` (the endpoint that was DEAD at UAT time):
  **200 in 11ms** via port-forward, **200 in 7.6ms** via NodePort/socat.
- Real browser (Chrome DevTools MCP): planning DAG (14 nodes + edges),
  execution pane, node detail panel, budget envelope meter, oversight buttons
  (Rescope / Set budget / Cull) all rendered; SSE "connected".
- Dashboard pod logs: **zero** `forbidden` lines, **zero** spend-index degrade
  lines across the whole session.

### Leg 2 — live breach with the panel open: updates WITHOUT reload or re-click

Fixture: prior-UAT `oversight-hierarchy` (settled 150¢ seeded on Succeeded
`task-d-sib-t1`, real 100¢ dispatch reservation on running `task-d-sib-t2`).

Sequence, with the `phase-d-sib` panel open the entire time and a
`window.__uat5NoReloadSentinel` planted to detect any reload:

| step | server action | open panel (read in-page, no navigation) |
|---|---|---|
| baseline | `tide budget set --amount 280` (before open) | `spent $1.50 · reserved $1.00 · of $2.80 envelope` (amber) |
| breach @19:33:22Z | `tide budget set phase/phase-d-sib --amount 150` → controller sets `BudgetExhausted=True (SubtreeBudgetExhausted)` | within ~4s: `spent $1.50 · reserved $1.00 · of $1.50 envelope` + **"Budget exhausted"** badge ×2 (panel ConditionBadge + breach row) |
| sentinel | — | `planted-8090-9326.59…` intact → **no reload occurred** |

Network evidence (Chrome request log): the breach burst (spec change + condition
event) collapsed into exactly **one** detail refetch pair (`/api/v1/projects/
oversight-project` + `?namespace=oversight-live-proof`, both 200) — the 62-18
debounce contract, live. No per-event fetch storm.

## Screenshots

1. `01-stock-panel-baseline-500.png` — panel open on stock RBAC, $5.00 envelope, settled+reserved segments (first session)
2. `02-panel-open-280-amber.png` — $2.80 amber baseline, panel open, pre-breach
3. `03-live-breach-no-reload.png` — same un-reloaded page: $1.50 envelope + Budget exhausted badges

## Harness note (not a product finding)

The first browser session ran through `kubectl port-forward`, whose decaying
long-lived streams accumulated half-dead SSE connections until Chrome's
per-host connection pool starved and refetches sat `pending` client-side
(server logs prove they never arrived; curl stayed 5-11ms throughout). Re-ran
on a clean network path — `dashboard.service.type=NodePort` (first-class chart
knob) bridged by a socat container on the kind Docker network — and the
identical app code updated live in ~4s. Port-forward is a dev convenience, not
the chart's serving path; no repo change warranted.

## Environment / spend / credentials

- Spend $0.00 — all dispatches `tide-stub-subagent:test`; only dummy fixture keys.
- Cluster + socat bridge torn down after capture; no kind clusters remain.
