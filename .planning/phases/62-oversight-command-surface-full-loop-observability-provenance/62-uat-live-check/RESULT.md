# Phase 62 HUMAN-UAT — Live Check Evidence (Tests 1–3)

Operator delegated Tests 1–3 to the orchestrator ("You can determine this").
Fresh `tide-test` kind cluster, all `:test` images built from HEAD `d5922228`
(carries the 62-16 resume-span emitter and the regenerated dashboard bundle
from `42805e44`), stub subagents only, Phoenix 10.0.1 self-hosted —
the exact 62-14 recipe (its scripts + fixtures were reused verbatim from the
surviving session scratchpad). **Total spend: $0.00.** Test 4 (operator
sign-off) remains with the operator.

Browser automation: Chrome DevTools MCP driving the real rendered SPA at the
port-forwarded dashboard — closing the "no browser toolset" gap 62-14
RESULT.md §5 recorded. Clipboard capture: `navigator.clipboard.writeText`
instrumented in-page; every payload below is the exact string the button wrote.

## Test 1 — Dashboard oversight rendering: RENDERING VERIFIED, ONE BLOCKER FOUND

### Blocker found first: shipped chart kills the whole detail surface

On the freshly installed chart, `GET /api/v1/projects/{name}` returned an
EMPTY REPLY (connection dies) and the planning DAG + node panels never
rendered. Dashboard pod logs showed the informer cache looping on:

```
failed to list *v1.Job: jobs.batch is forbidden: User
"system:serviceaccount:tide-system:tide-dashboard" cannot list resource
"jobs" ... at the cluster scope
```

Root cause: `charts/tide/templates/dashboard-rbac.yaml` grants the six CRDs +
pods + pods/log + secrets(get) — no `batch/jobs`. Phase 62's envelope work
made the detail handler (`cmd/dashboard/api/projects.go:300`) build
`budget.SubtreeSpendIndex` per request; `SubtreeReservedFromJobs` lists Jobs
through the dashboard's cache-backed client, the forbidden Jobs informer never
syncs, and the handler hangs → the ENTIRE oversight surface (planning DAG,
node panels, envelope meters, oversight buttons, ApproveStrip) is dead on a
fresh `dashboard.enabled=true` install. 62-14 only curl-checked `/` and
`/api/v1/config`, so this never surfaced. Recorded as a blocker gap in
62-HUMAN-UAT.md.

**UAT-only workaround applied to keep testing** (documented, not a repo edit):
a supplementary `uat-dashboard-jobs-read` ClusterRole/Binding granting
`batch/jobs {get,list,watch}` to the dashboard SA on the throwaway cluster +
dashboard pod restart. All rendering evidence below is behind that workaround.

### Rendering evidence (all three sub-items VERIFIED)

**Culled subtree dimmed + badge distinctness** (after culling `phase-a1` via
the dashboard-copied command — see Test 2): 5 culled node shells
(milestone-b, phase-a1, phase-b1, plan-a1, plan-b1) all rendered
`data-culled="true"`, class `opacity-60`, computed `opacity: 0.6`, NO
border-left; non-culled shells opacity 1. Live badge DOM, both on screen in
the same viewport (screenshot 05):

| axis | Culled | Failed (live `task-fail-t1`) |
|---|---|---|
| label | `Culled` | `Failed` |
| glyph | `CircleOff` | `CircleX` |
| color | `--color-status-pending` → rgb(139,148,158) gray | `--color-status-error` → rgb(248,81,73) red |

**Budget envelope meter** (`phase-d-sib`, settled seeded to 150¢ on the
Succeeded task via status patch — same fixture-seeding precedent as 62-14's
ProjectTraceSpanID seed; reserved 100¢ = the running task's real dispatch
reservation):

| envelope | committed | segments (settled solid / reserved 50%-alpha) | fill token | screenshot |
|---|---|---|---|---|
| $5.00 | 50% | 30% / 20% | success → rgb(63,185,80) green | 02 |
| $2.80 | 89% | 53.57% / 35.71% | warning → rgb(210,153,34) amber (≥80% flip) | 03 |
| $1.50 | breach | 100% capped | blocked → rgb(163,113,247) halt-purple (never error-red) | 04 |

Breach state also rendered the `budget-envelope-breach-row`: "Budget
exhausted" ConditionBadge + primary Resume button, and the DAG node itself
carried the "blocked: Budget exhausted" chip with the full remediation text.

**ApproveStrip supersede-consequence variant** (after rescoping `phase-c1`
via the dashboard-copied command): the rescope-parked node's sticky strip
rendered the destructive-supersede copy verbatim — "Re-plan parked — review
the re-planned artifact above. Approving replaces the old subtree: it will be
culled and its unspent budget refunded." — with Approve/Reject copy buttons
(screenshot 06). This is the WR-06 fix (`App.tsx` deriving `rescopePark` from
the RescopeHold condition) proven live in the regenerated bundle for the
first time.

**Secondary observation (minor gap, recorded):** with the panel open, a
`tide budget set` spec change and the controller-set `BudgetExhausted`
condition did NOT appear until a full page reload + node re-click — SSE
stayed connected and execution-pane task states kept updating. Condition/
envelope changes don't refresh an open panel.

## Test 2 — Copy-command round-trip: PASSED

Every payload below is the exact clipboard string captured from the rendered
button, then run against the shipped CLI (`bin/tide` on PATH, kubeconfig
context namespace = fixture ns, matching how the buttons omit `-n`):

| button | captured payload | run | result |
|---|---|---|---|
| Cull (phase-a1 panel) | `tide cull phase/phase-a1 --force` | verbatim | full cascade: 2 phases + 2 plans + 2 tasks + milestone-b; refund exact (200000→249900, retired to 100) |
| Rescope (phase-c1 panel) | `tide rescope phase/phase-c1 --goal-file <edited.md>` | `<edited.md>` → real file per button description | 507 bytes landed, park in ~6s, in-flight pod killed |
| Set budget (phase-d-sib) | `tide budget set phase/phase-d-sib --amount <cents>` | `<cents>` → amount per button description | envelope set; raise-alone stayed sticky (D-12a) |
| Resume (breach row AND oversight section) | `tide resume phase/phase-d-sib` | verbatim | BudgetExhausted cleared |
| Approve (ApproveStrip) | `tide approve oversight-project` | verbatim | old subtree Culled, anchor phase-c1 → Running (62-15 fix holds live), milestone-a untouched |
| Reject (ApproveStrip) | `tide reject oversight-project` | captured, NOT run (mutually exclusive with approve; identical shape) | — |

Zero flag errors across all runs. Note: the UAT item says "Budget set/move" —
there is NO "Budget move" button; `tide budget move` is a CLI-only verb. The
dashboard surface is Cull / Rescope / Set budget / Resume / Approve / Reject,
and all of it round-trips.

## Test 3 — `tide.oversight.verb:resume` live Phoenix query: PASSED

Sequence run live on this cluster: breach park (`BudgetExhausted=True`) →
`tide budget set phase/phase-d-sib --amount 100000` → `tide resume
phase/phase-d-sib` → documented query:

```
GET /v1/projects/UHJvamVjdDox/spans?limit=1000&attribute=tide.oversight.verb:resume
→ count: 1
  {"name":"oversight.resume","attributes":{"human_intervention":true,
   "tide.oversight.node":"phase/phase-d-sib",
   "tide.oversight.reason":"SubtreeBudgetExhausted", ...}}
```

The same query that returned `{"data":[]}` in the 62-14 leg now returns the
manager-emitted span — the 62-16 emitter's first live leg, meeting D-15's
"tests plus one live leg" standard. Exactly-once marker stamped:
`phase-d-sib .status.budgetResumeSpanKey = d2f98d71-…-2026-08-07T15:04:02Z`.
The other three verbs returned their spans in the same session (cull ×2 incl.
`refund_cents: 49900` matching the observed refund exactly, rescope ×2,
budget ×1).

## Environment / spend / credentials

- Spend $0.00 — every dispatch resolved to `tide-stub-subagent:test`; the only
  `ANTHROPIC_API_KEY` in the cluster is the dummy fixture value.
- Credential scan of this directory (`ANTHROPIC|Bearer |signedToken|TIDE_SIGNING_KEY=`): clean.
- Cluster left UP for operator inspection pending Test 4 sign-off
  (`kubectl port-forward -n tide-system svc/tide-dashboard 8080:80`, Phoenix on
  6006). Teardown: `kind delete cluster --name tide-test`.

## Screenshots

1. `01-baseline.png` — fixture loaded, execution pane (incl. Failed badge)
2. `02-envelope-green.png` — settled+reserved segments, success fill
3. `03-envelope-warning.png` — ≥80% warning flip
4. `04-envelope-breach.png` — halt-purple meter, breach row, oversight buttons
5. `05-culled-subtree-dimmed.png` — dimmed culled subtree, Culled vs Failed
6. `06-rescope-approve-strip.png` — supersede-consequence ApproveStrip
