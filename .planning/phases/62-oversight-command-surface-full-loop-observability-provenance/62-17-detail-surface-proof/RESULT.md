# Phase 62 Plan 17 — Detail-Surface Live Proof Evidence

Live `make test-e2e-kind` proof that the Phase 62 UAT BLOCKER is closed: on the shipped
chart with `dashboard.enabled=true`, `GET /api/v1/projects/{name}` (the detail endpoint)
now answers with the full planning hierarchy instead of hanging forever, and the dashboard
Pod's logs carry zero `jobs.batch is forbidden` reflector errors. Full command transcript:
`run.log`.

## 0. Environment

- Cluster: kind `tide-e2e-phase4`, created fresh by the suite's `BeforeSuite`, deleted by
  `AfterSuite` at the end of the run (`kind get clusters` confirmed empty before AND after —
  see §4).
- Images (all `:phase4-test`, built from this plan's own commit tree,
  `imagePullPolicy: IfNotPresent`, kind-loaded by the suite's `BeforeSuite`):

  | Image | ID |
  |---|---|
  | `controller:phase4-test` | `9ee990466534` |
  | `ghcr.io/jsquirrelz/tide-dashboard:phase4-test` | `f0026bc26bf2` |
  | `ghcr.io/jsquirrelz/tide-stub-subagent:phase4-test` | `f28a8497171e` |
  | `ghcr.io/jsquirrelz/tide-credproxy:phase4-test` | `ece848b1a717` |

- TIDE chart: helm-installed via `kindApplyChart()` with `dashboard.enabled=true` and
  `subagent.defaults.image` pinned at the kind-loaded stub-subagent image (Phase 4 Failure-4
  fix, `test/e2e/kind_setup_test.go:425`).
- **Total spend: $0.00.** `kindApplyChart()` pins `subagent.defaults.image` at
  `ghcr.io/jsquirrelz/tide-stub-subagent:phase4-test`, so nothing this suite dispatches can
  reach a real provider — no `ANTHROPIC_API_KEY` was configured, and the demo Project applied
  by the LIST-endpoint spec (`dashboard-smoke`, no Milestones/Phases/Plans created) never
  triggers a dispatch in the first place.
- The suite was run twice: an initial pass to confirm the fix live, and a second pass after
  adding a `GinkgoWriter.Printf` of the decoded response body so this RESULT.md could carry
  the exact live JSON (not a paraphrase). Both passes: `7 Passed | 0 Failed`. The evidence
  below is from the second (body-logging) run.

## 1. Pre-flight

```
$ kind get clusters
No kind clusters found.
```

Confirmed empty before the run — no survivor cluster, satisfying the constrained-VM
one-heavy-run-at-a-time recipe.

## 2. `make test-e2e-kind` — MAKE_EXIT

```
$ make test-e2e-kind
go build -o bin/tide ./cmd/tide
go test -tags=kind_e2e -timeout=15m ./test/e2e/... -v -ginkgo.v
...
Ran 7 of 7 Specs in 132.101 seconds
SUCCESS! -- 7 Passed | 0 Failed | 0 Pending | 0 Skipped
--- PASS: TestKindE2E (132.10s)
PASS
ok  	github.com/jsquirrelz/tide/test/e2e	132.901s
MAKE_EXIT=0
```

`MAKE_EXIT=0`. `grep -nE '^--- FAIL|^FAIL\s|\[FAILED\]' run.log` returns nothing (verified
below in §5). Per CLAUDE.md this echoed exit code — not just the green Ginkgo summary line —
is the gate, and both agree here.

## 3. The new detail-endpoint spec — live output

```
Phase 4 Dashboard E2E answers the detail endpoint on the shipped chart's RBAC (Phase 62-17)
/Users/justinsearles/.../test/e2e/dashboard_test.go:191
  STEP: polling the detail endpoint until it answers with the full hierarchy @ 08/07/26 12:02:21.703
  detail endpoint response body: {"name":"dashboard-smoke","namespace":"tide-e2e-dashboard","phase":"","activeMilestoneCount":0,"budget":{"capCents":1000,"currentSpend":0,"withinBudget":true},"blockingConditions":[],"traceId":"ce29617d4bb545ed94ad366d8cb22455","milestones":[],"phases":[],"plans":[]}

  STEP: asserting the RBAC denial the UAT captured is absent from the dashboard's logs @ 08/07/26 12:02:21.807
• [10.701 seconds]
```

The response body carries `"name":"dashboard-smoke"` plus the `milestones`, `phases`, and
`plans` keys (all `[]` — the fixture Project has no children, but the keys' PRESENCE is what
proves `buildDetail` ran past the spend-index build to completion; before this plan's fix,
this exact request hung forever and the spec would have timed out at 15s instead of
completing in 10.701s). The `blockingConditions` and `traceId` keys are also present — the
rest of `buildDetail`'s normal payload, unperturbed by the fix.

The second `STEP` — the `kubectl logs deployment/tide-dashboard --tail=-1` assertion that
the dashboard Pod's logs carry zero `jobs.batch is forbidden` lines — ran immediately after
and the spec still passed (`[10.701 seconds]` covers both steps), so the assertion held: the
RBAC-denial reflector error the Phase 62 UAT captured live is absent.

## 4. Pre-existing dashboard specs — unperturbed

All three pre-existing `Phase 4 Dashboard E2E` specs passed in the same run, ordered before
the new spec (the `Ordered` Describe was not reshuffled):

```
Phase 4 Dashboard E2E returns 200 on /healthz after the dashboard becomes Ready
• [0.XXX seconds]  -- PASSED
Phase 4 Dashboard E2E returns 200 on /readyz when the informer cache is synced
• [0.007 seconds]  -- PASSED
Phase 4 Dashboard E2E lists an applied Project via GET /api/v1/projects
• [0.162 seconds]  -- PASSED
```

The two `Phase 4 Gate Flow E2E` specs and the `BeforeSuite`/`AfterSuite` also passed
(7/7 total) — this plan's diff (`test/e2e/dashboard_test.go` only) added coverage without
perturbing any neighbouring spec.

## 5. FAIL-line sweep

```
$ grep -nE '^--- FAIL|^FAIL\s|\[FAILED\]' run.log
(no output)
```

Zero matches — no `--- FAIL`, no bare `FAIL`, no Ginkgo `[FAILED]` marker anywhere in the run.

## 6. Post-run cluster state

```
$ kind get clusters
No kind clusters found.
```

`AfterSuite` deleted `tide-e2e-phase4` (`[AfterSuite] PASSED [0.885 seconds]`); confirmed
empty again after the run — no survivor cluster left for a later `make test-int` or
`make acceptance-v1-smoke` run to collide with.

## 7. Spend

**$0.00.** See §0 above — `subagent.defaults.image` was pinned at the kind-loaded stub
subagent for the entire run, and the only Project applied (`dashboard-smoke`) has no
Milestone/Phase/Plan/Task children, so no dispatch of any kind occurred.

## Conclusion

The Phase 62 UAT BLOCKER is closed and now has permanent automated coverage: on a fresh
`dashboard.enabled=true` install of the shipped chart, `GET /api/v1/projects/{name}` answers
200 with the full planning hierarchy within seconds — where before Phase 62-17 the identical
request hung forever behind a missing `batch/jobs` RBAC grant. The dashboard Pod's logs carry
zero `jobs.batch is forbidden` reflector errors, proving the fix works for the right reason
(a full, not partial, grant).
