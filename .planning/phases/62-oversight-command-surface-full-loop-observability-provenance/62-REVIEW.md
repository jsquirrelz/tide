---
phase: 62-oversight-command-surface-full-loop-observability-provenance
reviewed: 2026-08-07T16:21:26Z
depth: standard
files_reviewed: 12
files_reviewed_list:
  - charts/tide/templates/dashboard-rbac.yaml
  - cmd/dashboard/api/projects.go
  - cmd/dashboard/api/projects_test.go
  - cmd/dashboard/main.go
  - dashboard/web/src/App.test.tsx
  - dashboard/web/src/App.tsx
  - dashboard/web/src/components/PlanningDAGView.tsx
  - dashboard/web/src/components/__tests__/dag-views.test.tsx
  - hack/helm/assert-dashboard-rbac.py
  - internal/budget/reservation.go
  - internal/budget/subtree_test.go
  - test/e2e/dashboard_test.go
findings:
  critical: 0
  warning: 5
  info: 7
  total: 12
status: issues_found
---

# Phase 62: Code Review Report (Gap-Closure Wave 62-17 / 62-18)

**Reviewed:** 2026-08-07T16:21:26Z
**Depth:** standard
**Files Reviewed:** 12
**Status:** issues_found

## Summary

Reviewed the 12-file gap-closure diff (`c8ae5fd9..HEAD`): the 62-17 dashboard-RBAC root fix (chart `batch/jobs` rule, `assert-dashboard-rbac.py` floor gate, bounded spend-index build, label-scoped Job informer, e2e detail spec) and the 62-18 SSE-driven refetch of the open node panel's `projectDetail`.

Cross-file claims verified against the codebase before accepting them: `SubtreeSpendIndex` does List Jobs with `client.HasLabels{reservedCostLabel}` (subtree.go:344), so the `ByObject` cache scope in `cmd/dashboard/main.go` is behavior-preserving as claimed; `ReservedCostJobSelector` matches that filter exactly (pinned by `TestReservedCostJobSelectorMatchesLabelFilter`); `REQUIRED_RULES` in the floor script matches every resource the dashboard binary actually reads (six CRDs incl. Waves via `tasks.go`/`plans.go`/`execution_dag.go`, pods, pods/log, secrets, batch/jobs — no missing pairs found); `make helm-assert` (which runs `helm-rbac-assert` with `--set dashboard.enabled=true`) is wired into ci.yaml's helm-lint job; the regenerated embed bundle carries the new code (`onPlanningRefresh` present in `index-DzhVeENt.js`); the render-loop protections in the 62-18 wiring (stable `useCallback` in App + ref-held callback in PlanningDAGView) are sound — no infinite refetch loop exists.

No Critical findings. Five Warnings: the bounded-degradation guarantee at the center of 62-17 does not hold at the pod level (the unsyncable Jobs informer flips the cache-sync-gated liveness/readiness probes), the 62-18 panel refresh covers only one of the two payloads feeding the open panel, the SSE-driven refetch now clears the open panel on any transient fetch failure, the e2e detail spec's primary assertion can no longer fail on the regression it documents itself as guarding, and the RBAC floor gate can be satisfied by rules in an unbound role.

## Warnings

### WR-01: 62-17's "bounded degradation" does not hold at the pod level — an unsyncable Jobs informer flips the cache-sync-gated liveness/readiness probes

**File:** `cmd/dashboard/main.go:243-250` (with `cmd/dashboard/api/projects.go:333-339`)
**Issue:** The per-request `SpendIndexTimeout` bound correctly converts the hung detail request into an envelopes-omitted 200. But in the exact scenario it defends against (a future `batch/jobs` read-permission regression), the first detail request lazily starts the Jobs informer via the cache-backed List; the timeout cancels only the *wait for sync* — the informer itself stays registered under the manager's context and never syncs. `cacheSyncHealthz` (registered on BOTH `AddHealthzCheck` and `AddReadyzCheck`, main.go:243-250) then fails its 2s `WaitForCacheSync` on every probe. The chart's readinessProbe (`:8081/readyz`) pulls the pod from Service endpoints, and its livenessProbe (`:8081/healthz`, `dashboard-deployment.yaml:105-110`) restarts the container after failureThreshold — a restart cycle triggered by browsing to any project detail page, taking down the *entire* dashboard (list view, SSE, logs), not just envelopes. The request-level degrade the tests pin (`TestGetProjectDetail_JobsInformerStalled_*` uses a fake client and structurally cannot see the probe interaction) is real but transient; the steady state under the defended-against failure is a crash-restarting dashboard, contradicting the "degrades to envelopes-omitted" contract stated in buildDetail's doc comment and the plan summary. Pre-fix behavior in this scenario was strictly worse (hang + same probe flip), so this is an incomplete root fix, not a regression.
**Fix:** Take the Jobs read off the informer path entirely for the dashboard: pass a direct reader for the Jobs List (e.g. give `ProjectsHandler` an optional `client.Reader` wired to `mgr.GetAPIReader()` and have `SubtreeSpendIndex` accept it for the Job List, or a split client). A label-filtered direct LIST per detail request is cheap, honors the timeout naturally, never couples to `WaitForCacheSync`, and removes the need for the `ByObject` label scoping. Alternatively, eagerly `mgr.GetCache().GetInformer(ctx, &batchv1.Job{})` at startup so a bad grant fails the rollout loudly at deploy time instead of wedging on first click — but that trades away the graceful-degrade goal; the direct-reader shape preserves it.

### WR-02: 62-18 refreshes only one of the two payloads feeding the open node panel — the plan-check mirror still goes stale

**File:** `dashboard/web/src/App.tsx:302-318`
**Issue:** The UAT class being closed is "open panel goes stale until reload + re-click." The fix re-runs the `projectDetail` fetch on `detailRefreshKey`, but the open plan-node panel is also fed by `planCheckDetail` (the `fetchPlan` effect at lines 302-318, deps `[selectedNode, selectedNamespace]` only). With a plan node's panel open, the "Plan check: iteration N of M · decision" mirror (lines 773-803) never updates on SSE events — a verify-loop iteration or a recorded `loopDecision` stays frozen until the operator re-clicks the node, while the envelope/conditions sections of the same panel now live-update. Same staleness class, half-fixed, and the inconsistency (some panel sections live, one frozen) is arguably more misleading than uniformly stale.
**Fix:** Add `detailRefreshKey` to the `planCheckDetail` effect's dependency array:
```tsx
}, [selectedNode, selectedNamespace, detailRefreshKey]);
```
(The refetch is already cancelled-guarded and idempotent; plan nodes are the only kind that runs it.)

### WR-03: SSE-driven refetch now blanks the open panel (and unmounts ApproveStrip) on any transient fetch failure

**File:** `dashboard/web/src/App.tsx:428-431`
**Issue:** The `projectDetail` effect's catch sets `setProjectDetail(null)`. Before 62-18 this fetch ran once per project selection, so a transient failure was rare and self-explaining. Now it runs on every settled planning-event debounce — during an active run that is many fetches per minute — so a single dropped request (port-forward flap, dashboard rollout, a WR-01-style restart) nulls `projectDetail` mid-session: the open panel's envelope gauge and oversight section empty out, `gateParked` derives false, and `ApproveStrip` unmounts under an operator who may be mid-approval, until the next planning event happens to restore it. The inline comment acknowledges the behavior as "pre-existing," but the trigger frequency — and therefore the exposure — is new in this diff.
**Fix:** Retain last-good data on a *refresh* failure and clear only on selection change:
```tsx
.catch(() => {
  // Keep the last-good detail on a transient SSE-driven refresh failure;
  // only a project/namespace change should clear the panel.
  if (!cancelled && detailRefreshKey === 0) setProjectDetail(null);
});
```
or track the previous `selectedProject`/`selectedNamespace` and null only when they changed.

### WR-04: e2e detail spec's primary assertion can no longer fail on the RBAC regression it documents itself as guarding

**File:** `test/e2e/dashboard_test.go:228-247`
**Issue:** The comment at lines 229-231 ("These three keys only exist if buildDetail ran past the spend-index build to completion — precisely the step that hung before Phase 62-17") is false *after* the 62-17 degrade fix: with the `batch/jobs` grant removed, `buildDetail` now always completes (envelopes omitted after the 5s bound) and returns 200 with `milestones`/`phases`/`plans` present — the `Eventually` passes. The entire regression-guard weight rests on the single negative log assertion `NotTo(ContainSubstring("jobs.batch is forbidden"))`, which depends on client-go's reflector message wording (third-party text that can be reworded across the pinned-by-controller-runtime client-go version) and on klog routing to the pod's stderr. If that string drifts, the spec silently loses all regression value while staying green.
**Fix:** Add a second, repo-owned negative assertion on the dashboard's own degrade log line, which fires in exactly the failure being guarded (`projects.go:337`):
```go
Expect(string(logs)).NotTo(ContainSubstring("build subtree spend index failed"),
    "dashboard degraded the detail response — spend-index build failed, envelopes were omitted")
```
and correct the stale comment (the hierarchy keys no longer discriminate; the log assertions do).

### WR-05: RBAC floor gate aggregates grants across every "dashboard"-named ClusterRole and ignores resourceNames — two drift holes in a gate built to catch drift

**File:** `hack/helm/assert-dashboard-rbac.py:63-95`
**Issue:** (a) `granted` accumulates verbs across *all* ClusterRoles whose name contains "dashboard" (lines 65-84). If the chart ever renders a second dashboard-named role (e.g. a `dashboard-metrics` role, mirroring the chart's existing multi-role patterns) that is not bound to the dashboard ServiceAccount, its rules can satisfy the floor while the actually-bound role misses them — reproducing the exact silent-drift failure (unsyncable informer at runtime, green gate in CI) this script was extended to prevent. (b) A rule carrying `resourceNames` fully satisfies the floor (verbs are credited at line 84 regardless), but Kubernetes does not authorize `list`/`watch` through resourceNames-scoped rules — a future PR "narrowing" the batch/jobs rule with resourceNames would pass the gate and still wedge the informer.
**Fix:** Resolve the audited role through the binding: find the ClusterRoleBinding whose subject is the `-dashboard` ServiceAccount, and run both ceiling and floor against that `roleRef` only. Skip (or fail) rules that carry `resourceNames` when crediting `list`/`watch` toward the floor:
```python
if rule.get("resourceNames") and ({"list", "watch"} & set(verbs)):
    continue  # list/watch are ineffective under resourceNames — do not credit
```

## Info

### IN-01: `PASS` message understates what the gate now asserts

**File:** `hack/helm/assert-dashboard-rbac.py:116`
**Issue:** After a run that enforces both the read-only ceiling and the completeness floor, the success line still prints only `PASS: dashboard RBAC is read-only` — a CI-log reader auditing the floor sees no evidence it ran.
**Fix:** `print("PASS: dashboard RBAC is read-only and floor-complete")`.

### IN-02: Timeout bound generalized to only one of the lazily-triggered cache reads

**File:** `cmd/dashboard/api/projects.go:320,344,376,409`
**Issue:** The stall class fixed here ("cache-backed List against an informer that cannot sync blocks forever") is bounded only around `SubtreeSpendIndex`. The other Lists in `buildDetail`/`List` and the `PodList` in `logs_sse.go:289` ride the unbounded request ctx. Today those informers are eagerly started by the informer bridge and gated by readyz (and the floor gate guards their grants), so no live path hangs — but the next lazily-started informer read added to this package reinstates the hang. If WR-01's direct-reader fix is adopted, note the pattern for future reads.
**Fix:** Document the constraint at the `ProjectsHandler.Client` field ("any read against a lazily-started informer must be timeout-bounded or use the APIReader"), or bound `buildDetail` as a whole.

### IN-03: Render-phase ref write in the onPlanningRefresh ref-copy

**File:** `dashboard/web/src/components/PlanningDAGView.tsx:266-269`
**Issue:** `onPlanningRefreshRef.current = onPlanningRefresh` executes during render. It does match the cited `lib/sse.ts` idiom (sse.ts:178,183 do the same), and App's callback is identity-stable, so there is no live defect — but render-phase ref writes are unsafe under React concurrent rendering (a discarded render can leave the ref holding a closure from a commit that never happened). The React-endorsed shape assigns in an effect.
**Fix:** `useEffect(() => { onPlanningRefreshRef.current = onPlanningRefresh; });` — or leave as-is consciously since it matches the codebase-wide idiom; if changed, change sse.ts in the same pass so the idiom stays singular.

### IN-04: "exactly one detail call" test resolves as soon as the count reaches 1 — a duplicate later call passes

**File:** `dashboard/web/src/App.test.tsx:455-465`
**Issue:** `waitFor(() => expect(urls.filter(...).length).toBe(1))` succeeds the first instant the count is 1; a spurious second namespace-qualified fetch arriving a tick later (the regression this test names — an unstable callback re-triggering the effect) would not fail it.
**Fix:** After the `waitFor`, flush timers/microtasks and re-assert the count is still 1 (the fake-timers pattern the sibling test already uses).

### IN-05: SSE-driven panel refresh silently stops in Telemetry view while the panel stays visible

**File:** `dashboard/web/src/App.tsx:552-558,871-880`
**Issue:** `NodeDetailPanel` renders outside `body`, so an open panel persists when the operator switches to the Telemetry tab — but PlanningDAGView (the sole SSE subscriber driving `onPlanningRefresh`) unmounts with the DAGs view, so the 62-18 refresh stops for exactly as long as Telemetry is active. Pre-62-18 the panel was equally stale, so no regression; recording it because the new freshness guarantee has an undocumented mode where it does not apply.
**Fix:** Either close the node panel on view switch, or note the limitation in the 62-18 comment block.

### IN-06: Test name reads as a budget assertion, not a latency bound

**File:** `cmd/dashboard/api/projects_test.go:1335`
**Issue:** `TestGetProjectDetail_JobsInformerStalled_ReturnsWithinBudget` asserts the request returns within the 2s *time* budget; in a package saturated with `withinBudget` (the money predicate), the name misleads a grep-driven reader.
**Fix:** Rename to `TestGetProjectDetail_JobsInformerStalled_ReturnsWithinTimeBound`.

### IN-07: Cluster-wide batch/jobs read is broader than the exercised surface, and the cache-layer narrowing is not a security boundary

**File:** `charts/tide/templates/dashboard-rbac.yaml:69-76`
**Issue:** The grant lets the dashboard SA get/list/watch *all* Jobs cluster-wide — including pod-template env of non-TIDE Jobs — while the exercised read is only label-scoped at the informer, which constrains the binary, not a compromised SA credential. The chart comment discloses this honestly, and the role already reads all pods cluster-wide (similar exposure), so this is consistent with the role's established posture — recorded so the posture decision is visible in review, not only in the template comment.
**Fix:** None required for this wave; if the posture ever tightens, aggregated per-namespace Roles over TIDE-labeled namespaces is the shape.

---

_Reviewed: 2026-08-07T16:21:26Z_
_Reviewer: Claude (gsd-code-reviewer)_
_Depth: standard_

## Fix Round 1

Scope: Critical + Warning (WR-01..WR-05). All five fixed at root; the 7 Info findings were deliberately left untouched. Every fix landed RED-first where a test could express it; suites green (`go test ./cmd/dashboard/... ./internal/budget/...`, 396/396 vitest, `make helm-rbac-assert`, `make verify-dashboard-freshness`, golangci-lint 0 issues on touched packages).

- **WR-01: fixed** (`fix(62)` — direct-reader shape). The spend-index Jobs List now rides `ProjectsHandler.JobsReader` = `mgr.GetAPIReader()` (a label-filtered direct LIST per detail request) instead of the cache-backed client, so no Jobs informer ever starts and an RBAC regression can never flip the cache-sync-gated `:8081` probes — it costs the budget figures (fast Forbidden → envelopes-omitted degrade), never the surface. The `Cache.ByObject` Jobs scoping in `cmd/dashboard/main.go` is removed (nothing reads Jobs through the cache anymore); the `SpendIndexTimeout` bound stays as second-line defense. Pinned by `TestGetProjectDetail_JobsReaderBypassesStalledInformerCache` (envelopes PRESENT with a stalled cache client + working JobsReader) and `TestSubtreeSpendIndex_JobsListedViaJobsReader` (primary reader fails any JobList; reserved figures must come from the jobs reader).
- **WR-02: fixed** (`fix(62)`, shared commit with WR-03 — same files). `detailRefreshKey` added to the `planCheckDetail` effect's deps, so the open plan panel's "Plan check: iteration N of M · decision" mirror refreshes on the same settled planning-event debounce as the envelope/conditions sections. RED-first: App.test.tsx Test 6 (second `/api/v1/plans/` fetch after an SSE event).
- **WR-03: fixed** (`fix(62)`, shared commit with WR-02). The `projectDetail` catch now retains last-good data on a transient refresh failure and clears only when the held payload belongs to a different project/namespace selection (tracked via `projectDetailForRef`), so a dropped request can no longer blank the open panel or unmount ApproveStrip mid-approval — while stale cross-project data still never survives a selection change. RED-first: Test 7 (ApproveStrip survives a failed SSE-driven refetch; assertion flushes the rejected fetch before checking, avoiding the IN-04 always-pass trap). Embed bundle regenerated (`chore(62)`), `make verify-dashboard-freshness` PASS.
- **WR-04: fixed** (`test(62)`). The e2e detail spec gains a second, repo-owned negative log assertion on `"build subtree spend index failed"` (the exact degrade line `buildDetail` emits under the guarded batch/jobs regression, post-WR-01), so the guard no longer rests solely on client-go's reword-able reflector message; the stale hierarchy-keys comment is corrected (those keys no longer discriminate — the log assertions carry the weight).
- **WR-05: fixed** (`fix(62)`). `assert-dashboard-rbac.py` now resolves the audited ClusterRoles THROUGH the ClusterRoleBinding whose subject is the dashboard ServiceAccount (unbound dashboard-named roles can no longer satisfy the floor — fail-closed on missing SA/binding/dangling roleRef), and resourceNames-scoped rules no longer credit `list`/`watch`. Both holes were reproduced RED against the old script (fixtures passed) and fail against the new one; the real chart still passes. Chart-template + Makefile comments aligned (`chore(62)`).

_Fixed: 2026-08-07_
_Fixer: Claude (gsd-code-fixer)_
