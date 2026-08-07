---
phase: 62-oversight-command-surface-full-loop-observability-provenance
plan: 17
subsystem: infra
tags: [rbac, helm, dashboard, budget, kind-e2e, gap-closure]

# Dependency graph
requires:
  - phase: 62 (plans 62-11 through 62-14)
    provides: the OVR-03 dashboard envelope figures (budget.SubtreeSpendIndex), the oversight
      command surface, and the live UAT that surfaced this blocker
provides:
  - "dashboard ServiceAccount batch/jobs RBAC grant + a chart-render gate FLOOR (not just
    the pre-existing read-only ceiling) so the chart can never again drift behind the
    dashboard binary's read surface"
  - "bounded fail-open budget.SubtreeSpendIndex build (ProjectsHandler.SpendIndexTimeout,
    default 5s) so a future informer-sync failure degrades the detail response to
    envelopes-omitted instead of hanging the whole endpoint"
  - "label-scoped Jobs informer in cmd/dashboard/main.go (budget.ReservedCostJobSelector)
    so the new cluster-wide batch/jobs grant only caches labeled TIDE dispatch Jobs"
  - "permanent live regression coverage for the dashboard's detail endpoint against the
    real chart's RBAC, in test/e2e/dashboard_test.go (the only suite that installs the
    dashboard with dashboard.enabled=true)"
affects: [oversight-dashboard, budget-envelopes, helm-chart-rbac]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Chart-render RBAC gates carry BOTH a ceiling (verbs ⊆ {get,list,watch}) and a floor
      (REQUIRED_RULES: every read the binary performs must be granted) in the same
      assert-dashboard-rbac.py invocation, so a single run names every problem."
    - "A cache-backed controller-runtime client List against an informer that cannot sync
      blocks on cache-sync rather than erroring — any handler doing a per-request List
      through such a client needs an explicit context.WithTimeout to keep its own error
      branch reachable."
    - "controller-runtime cache.Options.ByObject label selectors narrow an out-of-process
      reader's informer to the exact set its own read-time client.HasLabels filter already
      selects — export the label predicate as a labels.Selector so the two channels
      cannot drift."

key-files:
  created:
    - .planning/phases/62-oversight-command-surface-full-loop-observability-provenance/62-17-detail-surface-proof/RESULT.md
    - .planning/phases/62-oversight-command-surface-full-loop-observability-provenance/62-17-detail-surface-proof/run.log
  modified:
    - hack/helm/assert-dashboard-rbac.py
    - charts/tide/templates/dashboard-rbac.yaml
    - cmd/dashboard/api/projects.go
    - cmd/dashboard/api/projects_test.go
    - cmd/dashboard/main.go
    - internal/budget/reservation.go
    - internal/budget/subtree_test.go
    - test/e2e/dashboard_test.go

key-decisions:
  - "Fixed BOTH halves (chart grant + bounded fail-open handler), not just the RBAC grant
    alone — a bare grant would leave a handler that still hangs on any future informer
    that cannot start for any other reason (D-62-17a)."
  - "REQUIRED_RULES floor lives beside the existing ALLOWED_VERBS ceiling in the same
    assert-dashboard-rbac.py script and Makefile target — one invocation, two invariants
    (D-62-17b)."
  - "Bounded the spend-index build with a request-scoped context.WithTimeout rather than a
    sticky failure-latch — the per-request cost only materializes on an already-misconfigured
    cluster, and the chart fix means that is not the shipped state (D-62-17c)."
  - "Scoped the new Jobs informer with a controller-runtime cache label selector
    (budget.ReservedCostJobSelector) rather than leaving it cluster-wide-cached — RBAC
    cannot express a label filter, so the cache layer is the correct place (D-62-17d)."
  - "The live regression lands in the existing test/e2e/dashboard_test.go Ordered Describe,
    not a new suite — it's the only suite that builds Dockerfile.dashboard, kind-loads it,
    and helm-installs with dashboard.enabled=true (D-62-17e)."

patterns-established:
  - "Pattern: chart-render RBAC assertion scripts should assert a REQUIRED_RULES floor
    alongside any ALLOWED_VERBS ceiling, so a binary gaining a new read without a matching
    chart rule fails CI instead of shipping a silently-broken surface."

requirements-completed: [OVR-03, OVR-04, OVR-05]

# Metrics
duration: ~29min
completed: 2026-08-07
---

# Phase 62 Plan 17: Dashboard RBAC Gap Closure Summary

**Root-fixed the Phase 62 UAT BLOCKER — added the dashboard's missing `batch/jobs` RBAC grant, a chart-render gate FLOOR that stops the chart drifting behind the binary again, a bounded fail-open spend-index build, and a label-scoped Jobs informer, all proven live on a fresh kind cluster with `dashboard.enabled=true`.**

## Performance

- **Duration:** ~29 min
- **Started:** 2026-08-07T15:36:00Z (approx, worktree spawn)
- **Completed:** 2026-08-07T16:05:01Z
- **Tasks:** 3
- **Files modified:** 8 (plus 2 new evidence files)

## Accomplishments

- `charts/tide/templates/dashboard-rbac.yaml` now grants `batch/jobs` get/list/watch, and
  `hack/helm/assert-dashboard-rbac.py` gained a `REQUIRED_RULES` floor check that fails CI
  the moment the chart drifts behind any read the dashboard binary performs (proven with a
  negative test: surgically stripping the batch rule from a rendered chart makes the
  assertion fail — the floor is load-bearing, not decorative).
- `cmd/dashboard/api/projects.go`'s `buildDetail` now bounds its `budget.SubtreeSpendIndex`
  call with a `SpendIndexTimeout` (default 5s), making the pre-existing `spendIdx = nil`
  degraded-response branch reachable for the first time — an informer that cannot sync now
  costs one request's envelope figures instead of killing the whole detail endpoint.
- `cmd/dashboard/main.go` scopes the new cluster-wide Jobs informer to
  `budget.ReservedCostJobSelector()` (an exported label-Exists selector mirroring
  `SubtreeSpendIndex`'s own read-time filter), so the dashboard caches only TIDE dispatch
  Jobs, never every Job in the cluster.
- A new live regression, `test/e2e/dashboard_test.go`, hits the real detail endpoint on the
  shipped chart's RBAC and asserts the dashboard Pod's logs carry zero
  `jobs.batch is forbidden` lines — the only automated place this endpoint is exercised
  against real chart RBAC, closing the coverage gap the UAT found.

## Task Commits

Each task was committed atomically:

1. **Task 1: Required-rules floor in the chart-render gate (RED first), then the batch/jobs rule** - `2950b278` (fix)
2. **Task 2: Bounded fail-open spend index + label-scoped Job informer in the dashboard binary** - `07d38f0c` (fix, TDD)
3. **Task 3: Live detail-endpoint spec on the real chart + $0 kind proof** - `b5c3abb4` (test)

_Task 2 followed strict TDD: RED confirmed (`SpendIndexTimeout`/`spendIndexTimeout()`/`defaultSpendIndexTimeout` undefined, build failure) before implementing `projects.go`._

## Files Created/Modified

- `hack/helm/assert-dashboard-rbac.py` - Added `REQUIRED_RULES` floor check alongside the existing `ALLOWED_VERBS` ceiling
- `charts/tide/templates/dashboard-rbac.yaml` - Added `batch/jobs` get/list/watch rule with rationale comment
- `cmd/dashboard/api/projects.go` - Added `ProjectsHandler.SpendIndexTimeout` + `spendIndexTimeout()` accessor; bounded `buildDetail`'s spend-index build with `context.WithTimeout`
- `cmd/dashboard/api/projects_test.go` - Refactored `newHandler` into reusable `newFakeClientForProjects`/`newRouterFor`; added `stalledJobsListClient` interceptor helper + 3 new tests
- `cmd/dashboard/main.go` - Wired `cache.Options.ByObject` scoping the Jobs informer to `budget.ReservedCostJobSelector()`
- `internal/budget/reservation.go` - Exported `ReservedCostJobSelector() labels.Selector`
- `internal/budget/subtree_test.go` - Added `TestReservedCostJobSelectorMatchesLabelFilter`
- `test/e2e/dashboard_test.go` - Added the live detail-endpoint spec + extended the file-header "Smoke surface" comment
- `.planning/phases/62-.../62-17-detail-surface-proof/RESULT.md` (new) - Live evidence: response body, log-grep result, MAKE_EXIT, $0.00 spend, teardown confirmation
- `.planning/phases/62-.../62-17-detail-surface-proof/run.log` (new) - Full `make test-e2e-kind` transcript

## Decisions Made

See `key-decisions` in frontmatter (D-62-17a through D-62-17e) — all five decisions were specified in the plan itself and followed as written; no deviations from the plan's decision set.

## Deviations from Plan

None — plan executed exactly as written. One incidental fix was needed to keep the plan's own diff lint-clean:

### Auto-fixed Issues

**1. [Rule 3 - Blocking] Renamed a new test import to avoid shadowing an existing local variable**
- **Found during:** Task 2 (`make lint` after adding `TestReservedCostJobSelectorMatchesLabelFilter`)
- **Issue:** The new `"k8s.io/apimachinery/pkg/labels"` import in `internal/budget/subtree_test.go` shadowed the pre-existing local variable `labels` inside `makeReservedJob` (a helper used throughout the file), which `revive`'s import-shadowing check correctly flagged.
- **Fix:** Aliased the import as `k8slabels` in the new test's usages only; left `makeReservedJob`'s pre-existing local variable untouched.
- **Files modified:** internal/budget/subtree_test.go
- **Verification:** `make lint` → 0 issues; `go test ./internal/budget/... -count=1` green
- **Committed in:** `07d38f0c` (part of Task 2 commit)

---

**Total deviations:** 1 auto-fixed (blocking lint issue)
**Impact on plan:** Cosmetic import-naming fix only; no scope creep, no behavior change.

## Issues Encountered

- `go build ./...` initially failed on an unrelated pre-existing environmental gap: `cmd/tide-demo-init/main.go`'s `//go:embed all:fixture` directive requires `cmd/tide-demo-init/fixture/` to be materialized via `make demo-fixture` (gitignored source-of-truth lock, not committed). Ran `make demo-fixture` once at the start of Task 2 verification; unrelated to this plan's diff (confirmed via `git log` — no Phase 62-17 commit touches `cmd/tide-demo-init/`).
- The live `make test-e2e-kind` proof was run twice: an initial pass confirmed the fix live (7/7 passed), then a second pass after adding a `GinkgoWriter.Printf` of the decoded detail response body so `RESULT.md` could carry the exact live JSON rather than a paraphrase. Both passes were clean (7/7 passed, `MAKE_EXIT=0`); the evidence in `RESULT.md` is from the second (body-logging) run.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- The Phase 62 UAT BLOCKER is closed with permanent automated coverage; the oversight
  command surface (planning DAG, node panels, envelope meters, copy-command buttons,
  ApproveStrip) is now reachable on a fresh `dashboard.enabled=true` install without any
  hand-applied RBAC.
- No blockers for the remaining Phase 62 gap-closure plan (62-18, panel staleness) or for
  milestone close — this plan's diff is scoped entirely to the dashboard RBAC/spend-index
  surface and does not touch panel-refresh logic.

---
*Phase: 62-oversight-command-surface-full-loop-observability-provenance*
*Completed: 2026-08-07*

## Self-Check: PASSED

All 7 claimed files verified present (`hack/helm/assert-dashboard-rbac.py`,
`charts/tide/templates/dashboard-rbac.yaml`, `cmd/dashboard/api/projects.go`,
`cmd/dashboard/main.go`, `internal/budget/reservation.go`, `test/e2e/dashboard_test.go`,
`62-17-detail-surface-proof/RESULT.md`). All 3 task commit hashes (`2950b278`, `07d38f0c`,
`b5c3abb4`) verified present in `git log --oneline --all`.
