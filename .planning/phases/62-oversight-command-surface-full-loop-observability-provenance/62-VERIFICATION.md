---
phase: 62-oversight-command-surface-full-loop-observability-provenance
verified: 2026-08-07T17:20:52Z
status: passed
human_verification_result:
  completed: 2026-08-07T19:40:00Z
  outcome: pass
  note: "Operator delegated the one human item ('You can perform this test'); executed live as 62-HUMAN-UAT.md Test 5 on a fresh tide-test kind cluster at HEAD, $0 spend — stock-install surface reachable on chart RBAC alone, open-panel breach updated live with no reload (sentinel-proven). Evidence: 62-uat-test5-stock-install/RESULT.md + 3 screenshots."
score: 18/18 must-haves verified
overrides_applied: 0
head: "84739991 — docs(62): record pre-existing boundary-push test-flake todo surfaced by gap-wave gates"
re_verification:
  previous_status: human_needed
  previous_score: 10/10
  previous_verified: 2026-08-07T14:28:40Z
  uat_outcome: "62-HUMAN-UAT.md status `diagnosed` — 3 passed, 1 issue (1 BLOCKER + 1 MINOR gap)"
  closing_commits:
    - "2950b278 / 07d38f0c / b5c3abb4 — 62-17 dashboard-RBAC BLOCKER root fix"
    - "34e75b5f / 3e32d665 — 62-18 open-panel staleness MINOR root fix"
    - "6de137fd..a6c02cd6 — review fix round WR-01..WR-05"
  gaps_closed:
    - "Dashboard node detail surface works against the shipped chart (planning DAG, node panels, envelope meters, oversight buttons reachable on a fresh dashboard.enabled=true install)"
    - "An open node detail panel refreshes its envelope figures and blocking conditions as they change"
  human_items_closed:
    - "Dashboard oversight rendering (dimmed culled subtree / envelope gauge colour flips / supersede copy) — UAT Test 1 verified all three live in a real browser"
    - "Copy-command affordance round-trip — UAT Test 2 pass, every button's clipboard payload run against the shipped CLI"
    - "`tide.oversight.verb:resume` live Phoenix leg — UAT Test 3 pass, exactly one manager-emitted oversight.resume span returned"
    - "Operator sign-off on the 62-14/62-15 live-proof evidence — UAT Test 4 pass, operator signed off 2026-08-07"
  gaps_remaining: []
  regressions: []
human_verification:
  - test: "On a live cluster with a stock `dashboard.enabled=true` chart install and NO hand-applied RBAC, open the dashboard, select a node with a budget envelope, leave the panel open, then run `tide budget set` to force a breach. Watch the open panel."
    expected: "The oversight surface (planning DAG, node panels, envelope meter, copy-command buttons) is reachable with no hand-applied ClusterRole; and with the panel still open the envelope figures move and the BudgetExhausted badge appears WITHOUT a page reload or node re-click."
    why_human: "62-18's own plan reserves this leg (D-62-18f: \"the next UAT re-lap of Test 1 re-checks the rendered panel against a live budget breach\"), and the 62-18 SUMMARY carries a \"Human Leg (Deferred)\" section. The data path is deterministically pinned by vitest and the render derivation traced in code, but a fetch-count assertion is a different observation than an operator seeing the meter move. Separately, the prior UAT verified rendering only behind a UAT-only `uat-dashboard-jobs-read` grant on a throwaway cluster; the shipped-chart grant is now proven live at the endpoint layer (my own `make test-e2e-kind` run at HEAD) but the stock-install operator flow has never been observed end to end in one sitting. Both checks fit one browser session."
---

# Phase 62: Oversight Command Surface + Full-Loop Observability Provenance — Verification Report

**Phase Goal:** The human's three Oversight functions — culling, goal revision, budget allocation — get first-class verbs at the boundaries that already exist, as declarative spec edits with CLI/dashboard sugar (evidence informs, the human decides; no adaptive gate machinery), and every loop/fan-out shape shipped this milestone is Phoenix-queryable on the existing loop-native conventions.

**Verified:** 2026-08-07T17:20:52Z at HEAD `84739991`
**Status:** human_needed
**Re-verification:** Yes — third pass. Initial `gaps_found` (8/10) → `human_needed` (10/10) → HUMAN-UAT found 1 BLOCKER + 1 MINOR → this pass verifies the two gap-closure plans (62-17, 62-18) and the WR-01..WR-05 fix round.

## Re-verification Summary

Nothing in this report is taken from a SUMMARY, a RESULT.md, or the orchestrator's supplied evidence. Every gate below was re-run in this session at HEAD, and the one piece of live evidence that had gone stale was re-generated rather than accepted.

**The staleness I went looking for, and closed.** The 62-17 live kind proof (`62-17-detail-surface-proof/RESULT.md`) was recorded at commit `b5c3abb4`. The WR-01 fix at `6de137fd` then *changed the very production path that proof exercised* — moving the spend-index Jobs List off the cache-backed client onto `mgr.GetAPIReader()` — and WR-04 at `a9da53d2` rewrote the spec's assertions. The supplied evidence for this session lists no e2e re-run. That is precisely the failure mode the previous pass named in its own closing lesson ("gate sweeps belong after the *last* commit of a phase, not after the last plan"), so I re-ran `make test-e2e-kind` myself at HEAD:

```
Phase 4 Dashboard E2E answers the detail endpoint on the shipped chart's RBAC (Phase 62-17)
  detail endpoint response body: {"name":"dashboard-smoke","namespace":"tide-e2e-dashboard",...,
    "traceId":"528aa588909b4ad58c8dd719a621d744","milestones":[],"phases":[],"plans":[]}
  STEP: asserting neither the RBAC denial nor the degrade path fired in the dashboard's logs
Ran 7 of 7 Specs in 229.097 seconds
SUCCESS! -- 7 Passed | 0 Failed | 0 Pending | 0 Skipped
MAKE_EXIT=0
```

`grep -nE '^--- FAIL|^FAIL\s|\[FAILED\]'` returns nothing. `kind get clusters` was empty before and after (AfterSuite tore the cluster down). Spend `$0.00` — `kindApplyChart` pins `subagent.defaults.image` at the kind-loaded stub.

That run is load-bearing beyond "the endpoint answers 200": `SubtreeSpendIndex` Lists Jobs unconditionally before returning, so an RBAC denial would have produced the repo-owned degrade line `build subtree spend index failed` and failed the spec. The spec passed with that assertion active, which proves the `batch/jobs` LIST **succeeded through the direct APIReader against the shipped chart's ClusterRole** — the exact read the UAT blocker was missing.

**The RBAC floor gate, adversarially probed.** I did not accept "the gate is load-bearing" from the SUMMARY's single negative test. I rendered the real chart and constructed four independent regressions:

| Mutation | Gate result |
|---|---|
| baseline (shipped render) | exit 0 — `PASS: dashboard RBAC is read-only` |
| batch rule stripped from the bound role | exit 1 — `batch/jobs: missing verbs=['get','list','watch']` |
| batch rule moved to a second, **unbound** `dashboard`-named ClusterRole (WR-05a hole) | exit 1 — floor correctly credits only the bound role |
| batch rule narrowed with `resourceNames` (WR-05b hole) | exit 1 — `missing verbs=['list','watch']` |
| ClusterRoleBinding deleted entirely | exit 1 — `no ClusterRoleBinding binds the dashboard ServiceAccount` |

All four bite. The WR-05 binding-resolution fix is real, not decorative.

**Tooling correction worth recording.** My first anti-pattern sweep over the `.tsx` files silently returned nothing: BSD `grep` classifies these UTF-8 (em-dash-bearing) sources as binary and suppresses matches while still exiting 1. I caught this when `grep "projectDetail" App.tsx` reported no match against a diff that plainly contains 16 occurrences, and re-ran the entire scan with `grep -a`. Any verifier greping this repo's frontend without `-a` will read absence into a file that is full of matches.

**Regression scope.** The gap wave touches 15 non-planning files (dashboard, budget, chart template, RBAC gate script, e2e spec, frontend). `SubtreeSpendIndex`'s signature changed, so I checked its blast radius directly: `grep -rn "SubtreeSpendIndex"` finds exactly one production caller (`cmd/dashboard/api/projects.go:349`) — the manager never calls it. `SubtreeReservedFromJobs` (used by `cmd/tide`) is unchanged. `cmd/dashboard` now contains **zero** `batchv1` references outside tests, confirming WR-01's "no Jobs informer ever starts" claim structurally. Layer B kind specs install with `dashboard.enabled=false`, and the chart change is gated behind `{{- if .Values.dashboard.enabled }}`, so the oversight kind specs are genuinely unaffected — I nonetheless re-ran the 25 cluster-free helm-template contract tests in that package (all PASS) because CLAUDE.md records that a red plain go-test in this package fails `make test-int` behind a green Ginkgo summary.

## Goal Achievement

### Observable Truths

Six ROADMAP Success Criteria + four carried plan truths + eight gap-wave plan truths.

| # | Truth | Status | Evidence (re-checked at HEAD `84739991`) |
|---|-------|--------|------------------------------------------|
| 1 | **SC1** — `tide cull <node>` marks a subtree superseded via a declarative spec field: transitive dependents eagerly Culled, in-flight pods killed, siblings/non-dependents keep flowing, allocated-minus-spent refunds to the parent envelope | ✓ VERIFIED | `cull_cascade.go` (689 lines), `cull_refund.go` (617), `cull_controller.go` (193) all present and substantive. `CullReconciler` registered at `cmd/manager/main.go:799`. 64 oversight controller tests PASS, 0 FAIL (`-run 'TestCullCascade\|TestCullRefund\|TestOversightHolds\|TestRescope\|TestEmitBudgetResumeSpan\|TestSetBudgetExhausted\|TestOversight' -v`). Untouched by the gap wave; live evidence 62-14 §1 (ancestor envelope 200000 → 249900 = `200000 + (50000 − 100)`) stands, and UAT Test 2 re-ran `cull --force` verbatim from the dashboard clipboard with the same exact 49900 refund. |
| 2 | **SC2** — `tide rescope <node>` pairs a goal-text edit with a human-named blast radius: dispatch holds under the node, that level's planner re-runs, re-planned artifacts park at the descent gate unconditionally, everything outside the radius never notices | ✓ VERIFIED | `rescope_hold.go` (515), `rescope_supersede.go` (216) present and substantive. `rescopeForcesApprovalPark` wired at all four planner-completion hooks. Included in the 64/0 controller run above. Live: 62-14 §2b + 62-15 §2c–2f; UAT Test 2 confirmed the anchor survived a clipboard-pasted `approve` — the 62-15 fix holds live. |
| 3 | **SC3** — Optional per-Milestone/Phase budget envelopes enforce at dispatch; breach parks exactly that subtree while siblings flow; `tide budget set`/`move` reallocate; unset children draw from the nearest ancestor's residual | ✓ VERIFIED | `budget_envelope.go` (228), `oversight_holds.go` (334) present. `go run ./cmd/tide budget --help` lists `set`/`unset`/`move` in the shipped binary. Live: 62-14 §3, and UAT Test 3 re-ran the full breach → `budget set 100000` → `resume` sequence on a live cluster. |
| 4 | **SC4** — `LoopPolicy.Autonomy` and `LoopPolicy.EvaluatorRef` are removed (Go↔Python envelope golden co-bumped); autonomy stays derived from gate + escalation config | ✓ VERIFIED | Repo-wide `grep -ran "EvaluatorRef\|evaluatorRef\|evaluator_ref"` across `*.go`/`*.py`/`*.json` → **0 hits** outside `.planning/`. `grep -ran "\bAutonomy\b" --include="*.go"` → **0 hits**. Re-run this session, not carried. |
| 5 | **SC5** — All three verbs proven on a live cluster: a mid-flight cull that kills and refunds, a rescope whose re-plan parks for approval, an envelope breach that parks only its subtree | ✓ VERIFIED | Four live-proof artifacts present and substantive: `62-14-oversight-live-proof/RESULT.md` (574 lines), `62-15-rescope-supersede-relap/RESULT.md` (296), `62-uat-live-check/RESULT.md` (149), `62-17-detail-surface-proof/RESULT.md` (141). The self-approval bar 62-14 set for itself is now cleared: **UAT Test 4 records an operator sign-off dated 2026-08-07** on the 62-14/62-15 evidence. |
| 6 | **SC6** — System-loop promotions, fan-out sibling groups, and Oversight command decisions are queryable in Phoenix on the existing `loop.*`/`evaluation.*` conventions with no bespoke instrumentation | ✓ VERIFIED | `synthesizeOversightSpan` called from **5** production edges (`budget_envelope.go:199`, `cull_refund.go:549`, `oversight_resume_span.go:131`, `rescope_hold.go:290`, `rescope_supersede.go:149`); `synthesizePromotionSpan` from **2** (`promotion.go:264/282`). `docs/observability.md` §OBS-06 (line 361+) carries the `attribute=key:value` recipes for `cull`/`rescope`/`budget`/`resume`/`promote`/`rollback` and `tide.tidepool.group`. **The one outstanding leg from the previous pass is closed:** UAT Test 3 ran the documented resume query live and got exactly one manager-emitted `oversight.resume` span (`node phase/phase-d-sib`, `human_intervention=true`, `reason SubtreeBudgetExhausted`). OBS-06 now meets D-15's "deterministic span tests **plus** one live leg" standard for all four verbs. |
| 7 | Oversight vocabulary exists as named API constants the dashboard mirrors; CEL immutability on the declarative markers; no stored decision log | ✓ VERIFIED | `api/v1alpha3/oversight_types.go` (132 lines) present. 25 cluster-free helm-template contract tests PASS, covering CRD/chart render parity. `git status --porcelain -- charts/ config/ api/` clean — no generated drift. |
| 8 | The dashboard exposes node-scoped oversight state read-only — blocking conditions + envelope on the existing wire shape, bounded List calls, zero new routes, zero non-GET methods | ✓ VERIFIED | `go test ./cmd/dashboard/...` ok (incl. the DASH-05 GET-only router invariant). Now additionally proven **reachable** on a stock chart install — see truth 11. |
| 9 | The committed SPA bundle matches the source — `make verify-dashboard-freshness` passes inside this phase, not at release pre-flight | ✓ VERIFIED | `rm -rf dashboard/web/dist && make verify-dashboard-freshness` → **exit 0**, both `PASS:` lines (`matches a fresh SPA build`, `contains telemetry marker (panel-cache-efficiency)`), **396/396 vitest across 38 files inside the gate**. Committed tree read from the git object holds exactly three files (`index-DZTckpnm.js`, `index-D_3eXiPc.css`, `index.html`); `index.html` repoints to both, and the prior `index-DTPXMJYb.js` is removed from the tree, not orphaned beside it. |
| 10 | Every ci.yaml-only gate is green inside this phase, not deferred to release pre-flight | ✓ VERIFIED | Re-run **after the last commit** (`84739991`), which is the discipline the previous pass identified as missing: `make lint` → `0 issues` (incl. DAG-05 / SUB-01 import firewalls); `TestExamplesSubagentImagePinsMatchChartAppVersion` → PASS; `make verify-dashboard-freshness` → exit 0; `make helm-assert helm-lint-validate` → exit 0 with all 11 `PASS:` lines; `go build ./...` clean. |
| 11 | **62-17** — On a fresh `dashboard.enabled=true` install of the shipped chart, `GET /api/v1/projects/{name}` answers 200 with the full planning hierarchy — the oversight surface is reachable | ✓ VERIFIED | **Re-proven live at HEAD by this verifier**, because the recorded proof predated WR-01's change to the production Jobs-read path. `make test-e2e-kind`: `MAKE_EXIT=0`, 7/7 specs, zero `--- FAIL`/`[FAILED]`, response body captured with `name: dashboard-smoke` + `milestones`/`phases`/`plans`, both negative log assertions passing, cluster torn down, `$0.00`. |
| 12 | **62-17** — The dashboard SA can read `batch/jobs`, and the chart render gate fails if that rule (or any other rule the binary depends on) is ever dropped | ✓ VERIFIED | Rule present at `charts/tide/templates/dashboard-rbac.yaml:72-79` with verbs `⊆{get,list,watch}`. `make helm-rbac-assert` exit 0. Four independently constructed negative renders (missing rule / unbound role / `resourceNames`-narrowed / missing binding) each fail the gate — see the table in the Re-verification Summary. |
| 13 | **62-17** — When the Jobs read cannot complete, the detail handler degrades to envelopes-omitted within a bounded time instead of hanging | ✓ VERIFIED | Two defenses, each independently tested. Second line: `SpendIndexTimeout` (default 5s, `spendIndexTimeout()` accessor) bounds the build — `TestGetProjectDetail_JobsInformerStalled_DegradesToEnvelopesOmitted` and `…_ReturnsWithinBudget` both leave `JobsReader` nil to exercise the cache-fallback stall path. First line (WR-01): the Jobs List rides `h.JobsReader` = `mgr.GetAPIReader()`, so an RBAC regression is a fast Forbidden, not a cache-sync block — `TestGetProjectDetail_JobsReaderBypassesStalledInformerCache` proves envelopes are still PRESENT with a permanently stalled cache client. `go test ./cmd/dashboard/... ./internal/budget/...` → all ok. |
| 14 | **62-17** — The dashboard's Job informer caches only dispatch Jobs carrying the reserved-cost label, not every Job in the cluster | ✓ VERIFIED (superseded, stronger) | The literal artifact this truth named — the `cache.Options.ByObject` selector in `cmd/dashboard/main.go` — is **gone**, removed by WR-01. Its intent (T-62-17-03: bound the memory and blast radius of a cluster-wide Jobs grant) is met more completely: `grep -rn "batchv1\|JobList" cmd/dashboard/ --include="*.go"` excluding tests returns **nothing**, so the dashboard caches **zero** Jobs, not merely the labelled subset. `main.go:103-115` documents the invariant explicitly ("No code may List Jobs through `mgr.GetClient()`"). Counted as verified because the threat is eliminated rather than mitigated; the residual `ReservedCostJobSelector` export is recorded under Anti-Patterns. |
| 15 | **62-18** — With a node detail panel open, a budget-envelope spec change and a controller-set BudgetExhausted condition appear without a page reload or a node re-click | ✓ VERIFIED (data path) — rendered leg → human item 1 | Full chain traced in source, not inferred: `PlanningDAGView.tsx:307-313` fires `onPlanningRefreshRef.current?.()` from inside the existing 250ms debounce timeout → `App.tsx:500-507` `onPlanningRefresh` (stable `useCallback`, empty deps) bumps `detailRefreshKey` → `App.tsx:432-467` `projectDetail` effect re-runs on it → `App.tsx:767-774` `nodeRef` is derived **at render time** from `projectDetail` (`refs?.find(...)`, never captured at click) → consumed by `BudgetEnvelopeSection envelope=`, `blockingConditions=`, `OversightSection`, and `ApproveStrip rescopePark=`. Pinned by vitest: a `phase.update` SSE event produces a second `namespace=default` detail call after the debounce. The rendered-pixel observation is the plan's own deferred human leg (D-62-18f). |
| 16 | **62-18** — A burst of planning events collapses into ONE detail refetch — the fix reuses the existing 250ms debounce and never fetches per event | ✓ VERIFIED | Four `dag-views.test.tsx` cases assert exactly this: not called on mount; single event → exactly once; burst inside one window → exactly once; `kind: "Task"` event → never. `PLANNING_KINDS` and `REFETCH_DEBOUNCE_MS` unchanged. |
| 17 | **62-18** — The refresh callback's identity can never re-trigger PlanningDAGView's own fetch (no render loop) | ✓ VERIFIED | Ref-held on the child (`onPlanningRefreshRef`, the `lib/sse.ts` `onMessageRef` idiom), absent from `runFetch`'s `useCallback` dep array, and stable on the parent (`useCallback` with `[]`). Two independent guards. |
| 18 | **62-18** — The committed embed bundle carries the fix — a fresh SPA build diffs clean against `cmd/dashboard/embed/dist` | ✓ VERIFIED | Same gate as truth 9, run from a deliberately cleared `dashboard/web/dist` so the diff is built from scratch. This is stronger than grepping the minified bundle for identifiers a bundler may rename: `diff -rq` between a from-scratch build of HEAD source and the committed tree passing *means* the committed bundle is HEAD's source. |

**Score:** 18/18 truths verified

### Required Artifacts

| Artifact | Expected | Status | Details |
|----------|----------|--------|---------|
| `charts/tide/templates/dashboard-rbac.yaml` | `batch/jobs` get,list,watch on the dashboard ClusterRole | ✓ VERIFIED | Rule at lines 72-79 with a 17-line rationale comment naming the read it backs, the UAT finding, and the WR-01 move off the informer path |
| `hack/helm/assert-dashboard-rbac.py` | `REQUIRED_RULES` floor beside the read-only ceiling | ✓ VERIFIED | 189 lines; binding resolution (WR-05a) + `RESOURCE_NAMES_INEFFECTIVE_VERBS` (WR-05b); 10 required pairs; fail-closed on missing SA, missing binding, and dangling roleRef |
| `cmd/dashboard/api/projects.go` | bounded, fail-open spend-index build | ✓ VERIFIED | `SpendIndexTimeout` + `defaultSpendIndexTimeout` (5s) + `spendIndexTimeout()`; `context.WithTimeout` at :347; `JobsReader` field at :66 |
| `cmd/dashboard/router.go` / `main.go` | JobsReader wired from `mgr.GetAPIReader()` | ✓ VERIFIED | `Dependencies.JobsReader` → `ProjectsHandler.JobsReader`; `main.go:173` passes `mgr.GetAPIReader()` |
| `internal/budget/subtree.go` | split-reader `SubtreeSpendIndex` | ✓ VERIFIED | Signature `(ctx, c client.Reader, jobsReader client.Reader, ns)`; nil `jobsReader` falls back to `c`; Job List at :356 rides `jobsReader` |
| `internal/budget/reservation.go` | `ReservedCostJobSelector` | ⚠️ ORPHANED (test-only) | Exists, correct, pinned by `TestReservedCostJobSelectorMatchesLabelFilter`; no production consumer since WR-01 removed the informer. Honestly documented in-file. See Anti-Patterns |
| `test/e2e/dashboard_test.go` | live detail-endpoint spec on the real chart | ✓ VERIFIED | New `It` at :191 with a 10s client timeout (so a hang is an attributable failure, not a suite timeout), two negative log assertions, corrected WR-04 comment. Ran green at HEAD |
| `dashboard/web/src/components/PlanningDAGView.tsx` | ref-held `onPlanningRefresh` from the debounced SSE path | ✓ VERIFIED | Prop documented in the `onConnectionStateChange` voice; ref assigned each render; invoked at :311 inside the debounce timeout |
| `dashboard/web/src/App.tsx` | SSE-driven refetch of the namespace-qualified `projectDetail` | ✓ VERIFIED | `detailRefreshKey` in both the `projectDetail` and (WR-02) `planCheckDetail` dep arrays; WR-03 `projectDetailForRef` last-good retention |
| `dashboard/web/src/App.test.tsx` | regressions for the refresh path | ✓ VERIFIED | Tests 5/6/7 present; Test 7 explicitly flushes the rejected fetch before asserting to avoid the IN-04 always-pass trap |
| `cmd/dashboard/embed/dist` | bundle matches source | ✓ VERIFIED | Freshness gate exit 0 from a cleared dist; committed tree holds exactly 3 files with `index.html` repointed |
| Core oversight Go artifacts (13 files) | present + substantive | ✓ VERIFIED | `cull_cascade.go` 689, `cull_refund.go` 617, `rescope_hold.go` 515, `oversight_holds.go` 334, `budget_envelope.go` 228, `rescope_supersede.go` 216, `cull_controller.go` 193, `oversight_span.go` 139, `oversight_resume_span.go` 138, `promotion_span.go` 249, `subtree.go` 454, `reachability.go` 70, `oversight_types.go` 132 |
| CLI verbs (`cull.go` 517, `rescope.go` 466, `budget.go` 373, `kindname.go` 147) | three verbs + shared addressing | ✓ VERIFIED | `go run ./cmd/tide --help` lists `cull`, `rescope`, `budget`, `resume`, `approve`; `budget --help` lists `set`/`unset`/`move` |
| `test/integration/kind/oversight_verbs_test.go` | Layer B real-pod assertions | ✓ VERIFIED | 1091 lines, four `TestOversight*` specs. Untouched by the gap wave; unaffected by the chart change (Layer B installs `dashboard.enabled=false`) |
| Live-proof evidence (4 RESULT.md) | OVR-05 + OBS-06 + gap-closure evidence | ✓ VERIFIED | 574 / 296 / 149 / 141 lines |

### Key Link Verification

| From | To | Via | Status | Details |
|------|----|-----|--------|---------|
| `charts/tide/templates/dashboard-rbac.yaml` | `internal/budget.SubtreeSpendIndex` | `batch/jobs` read granted for the Job LIST | ✓ WIRED | Proven live: the e2e spec's `build subtree spend index failed` negative assertion passed, so the LIST succeeded under the shipped role |
| `hack/helm/assert-dashboard-rbac.py` | ClusterRoleBinding → ServiceAccount | binding resolution (WR-05a) | ✓ WIRED | Unbound-role negative render correctly fails |
| `cmd/dashboard/main.go` | `ProjectsHandler.JobsReader` | `mgr.GetAPIReader()` through `Dependencies` | ✓ WIRED | main.go:173 → router.go:164 → projects.go:349 |
| `cmd/dashboard/main.go` | `budget.ReservedCostJobSelector` | `cache.Options.ByObject` | ✗ REMOVED (intentional, WR-01) | Superseded — no Jobs informer exists. Truth 14 |
| `test/e2e/dashboard_test.go` | `cmd/dashboard/api/projects.go buildDetail` | live GET against the helm-installed chart | ✓ WIRED | Ran green at HEAD |
| `PlanningDAGView.tsx` | `App.tsx` | `onPlanningRefresh` inside the 250ms debounce | ✓ WIRED | :311, ref-held |
| `App.tsx` | `/api/v1/projects/{name}?namespace={ns}` | `projectDetail` effect re-running on `detailRefreshKey` | ✓ WIRED | :467 dep array |
| `App.tsx` | `/api/v1/plans/{name}` | `planCheckDetail` effect on `detailRefreshKey` (WR-02) | ✓ WIRED | :331 dep array |
| `projectDetail` | `BudgetEnvelopeSection` / `OversightSection` / `ApproveStrip` | `nodeRef` derived at render time | ✓ WIRED | :774 `refs?.find(...)`, consumed at :840-866 |
| `synthesizeOversightSpan` | 5 oversight edges | direct call | ✓ WIRED | cull refund, rescope hold, rescope supersede, budget breach, resume |
| `synthesizePromotionSpan` | `promotion.go` | terminal edge | ✓ WIRED | :264 rollback, :282 promote |
| `cmd/manager/main.go` | `CullReconciler` | SetupWithManager | ✓ WIRED | :799 |

### Data-Flow Trace (Level 4)

| Artifact | Data Variable | Source | Produces Real Data | Status |
|----------|---------------|--------|--------------------|--------|
| `projects.go childRef.Envelope` | `spendIdx` | `budget.SubtreeSpendIndex(ctx, h.Client, h.JobsReader, ns)` — real Lists over Phases/Plans/Tasks + a direct label-filtered Job LIST | Yes — the live e2e proves the Job LIST completes against shipped RBAC | ✓ FLOWING |
| `projects.go childRef.BlockingConditions` | `m/ph/pl.Status.Conditions` | live CR status | Yes | ✓ FLOWING |
| `App.tsx nodeRef` | `projectDetail` | `fetchProject(selectedProject, selectedNamespace)`, re-run on `detailRefreshKey` | Yes — derived per render, never captured at click | ✓ FLOWING |
| `BudgetEnvelopeSection` meter | `nodeRef.envelope` | ↑ | Yes | ✓ FLOWING |
| `ApproveStrip rescopePark` | `nodeRef.blockingConditions` | ↑ | Yes | ✓ FLOWING |
| `planCheckDetail` mirror | `fetchPlan` | re-run on `detailRefreshKey` (WR-02) | Yes | ✓ FLOWING |
| `oversight_resume_span.go` span | `resumedAt` annotation + condition absence | real CLI-written annotation | Yes — **now live-observed** (UAT Test 3), no longer tests-only | ✓ FLOWING |

### Behavioral Spot-Checks

All run in this session at HEAD `84739991`.

| Behavior | Command | Result | Status |
|----------|---------|--------|--------|
| Whole repo compiles | `go build ./...` | exit 0 | ✓ PASS |
| Dashboard + budget suites | `go test ./cmd/dashboard/... ./internal/budget/... -count=1` | exit 0, all `ok` | ✓ PASS |
| Oversight controller regression | `go test ./internal/controller/ -v -run 'TestCullCascade\|TestCullRefund\|TestOversightHolds\|TestRescope\|TestEmitBudgetResumeSpan\|TestSetBudgetExhausted\|TestOversight'` | 64 PASS / 0 FAIL | ✓ PASS |
| CLI verb regression | `go test ./cmd/tide/ -v -run 'TestCull\|TestRescope\|TestBudget\|TestResume\|TestParseKindName\|TestDescribeBudget'` | 72 PASS / 0 FAIL | ✓ PASS |
| Cluster-free kind contract tests | `go test ./test/integration/kind/ -v -run 'TestHelm\|TestConfigMap\|TestFanout\|TestProjectsPVC\|TestSigningKey\|TestExamples'` | 25 PASS / 0 FAIL | ✓ PASS |
| Frontend suite (inside the freshness gate) | `make verify-dashboard-freshness` | 38 files / **396 tests** passed | ✓ PASS |
| Dashboard freshness (from cleared dist) | `rm -rf dashboard/web/dist && make verify-dashboard-freshness` | exit 0, both `PASS:` lines | ✓ PASS |
| RBAC gate | `make helm-rbac-assert` | exit 0 | ✓ PASS |
| RBAC gate bites (4 negative renders) | mutated renders vs `assert-dashboard-rbac.py` | 4/4 exit 1 with correct diagnostics | ✓ PASS |
| Helm render gates | `make helm-assert helm-lint-validate` | exit 0, 11 `PASS:` lines | ✓ PASS |
| ci-only gate: lint | `make lint` | `0 issues` | ✓ PASS |
| ci-only gate: image pins | `go test ./test/integration/kind/ -run TestExamplesSubagentImagePinsMatchChartAppVersion` | 1 PASS | ✓ PASS |
| CLI verbs registered | `go run ./cmd/tide --help`, `budget --help` | `cull`/`rescope`/`budget`/`resume`; `set`/`unset`/`move` | ✓ PASS |
| SC4 removal | `grep -ran "EvaluatorRef\|evaluatorRef\|evaluator_ref\|\bAutonomy\b"` | 0 hits outside `.planning/` | ✓ PASS |
| Generated-artifact drift | `git status --porcelain -- cmd/dashboard/embed/dist charts/ config/ api/` | empty | ✓ PASS |
| **Live kind e2e at HEAD** | `make test-e2e-kind` | `MAKE_EXIT=0`, 7/7, zero FAIL, cluster torn down, `$0.00` | ✓ PASS |

**Not re-run:** the full `make test` / `make test-int` sweep. Per the session's known-flake note, `make test` on this machine trips one pre-existing, load-sensitive envtest flake (`project_boundary_push_test.go:685`, debug-#13b Test 9), proven code-independent at the pre-gap base `c8ae5fd9` with a pinned seed and documented at `.planning/todos/pending/2026-08-07-boundary-push-test9-flake.md`. I verified Go behaviour through the targeted package suites above instead, and confirmed the todo file exists and states the pre-existing finding honestly rather than dismissing it.

### Probe Execution

No `scripts/*/tests/probe-*.sh` exist in this repository and no PLAN or SUMMARY declares a probe path. This project's equivalent contract is the `MAKE_EXIT` + `^--- FAIL|^FAIL\s` form, which I executed directly on `make test-e2e-kind` (above) rather than reading from a log.

| Probe | Command | Result | Status |
|-------|---------|--------|--------|
| n/a — no probe convention in this repo | — | — | SKIPPED (none declared or discoverable) |

### Requirements Coverage

Union of the `requirements:` frontmatter across all **18** plans = `{OVR-01, OVR-02, OVR-03, OVR-04, OVR-05, OBS-06}`, exactly matching REQUIREMENTS.md's Phase 62 mapping.

| Requirement | Source Plans | Status | Evidence |
|-------------|--------------|--------|----------|
| OVR-01 | 62-01,02,04,06,07,10,11,12,13 | ✓ SATISFIED | Truth 1 |
| OVR-02 | 62-08,09,10,11,12,15 | ✓ SATISFIED | Truth 2 |
| OVR-03 | 62-01,02,07,09,10,11,12,16,17,18 | ✓ SATISFIED | Truths 3, 11, 13, 15 |
| OVR-04 | 62-01,03,06,09,17,18 | ✓ SATISFIED | Truths 4, 7 |
| OVR-05 | 62-13,14,15,17 | ✓ SATISFIED | Truths 5, 11 — operator sign-off recorded in UAT Test 4 |
| OBS-06 | 62-02,05,14,16 | ✓ SATISFIED | Truth 6 — the resume live leg, previously the one outstanding item, closed by UAT Test 3 |

**Orphans:** none.

**Bookkeeping inconsistency (Info, not a gap):** REQUIREMENTS.md's own status table still lists OVR-01, OVR-02, OVR-05 and OBS-06 as `Pending` with unchecked boxes (lines 36-40, 100-111), while OVR-03/OVR-04 are marked Complete. The implementation evidence supports Complete for all six. This is a tracker lag in the planning artifact, not a code gap — but it will read as incomplete coverage at milestone audit if left.

### Anti-Patterns Found

Scanned all 127 non-planning files changed across the whole phase (`1aaa5bd3~1..HEAD`), re-run with `grep -a` after discovering the UTF-8/binary suppression described above.

| File | Line | Pattern | Severity | Impact |
|------|------|---------|----------|--------|
| — | — | `TBD` / `FIXME` / `XXX` | — | **0 occurrences** — the debt-marker BLOCKER gate is clean |
| `cmd/manager/main.go` | 280 | `TODO: wire TIDE_WORKSPACES_PVC_NAME through the chart` | ℹ️ Info | **Pre-existing, not this phase.** `git log -L 280,280` attributes it to `f3bb452a` (Phase 28, 2026-06-18). The file appears in the phase diff only because Phase 62 registered `CullReconciler` in it |
| — | — | "not yet implemented" / "coming soon" / "placeholder" | — | 0 occurrences |
| `internal/budget/reservation.go` | 68 | Exported function with no production consumer (`ReservedCostJobSelector`) | ℹ️ Info | WR-01 removed its only caller. Honestly documented in-file ("62 WR-01 replaced that informer with a direct APIReader List, so today the seam is pinned by `TestReservedCostJobSelectorMatchesLabelFilter` and stays available for the next out-of-process reader"). Mild tension with this project's grow-per-consumer rule; ~12 lines, correct, and pinned — deletion is a judgement call, not a defect |
| `hack/helm/assert-dashboard-rbac.py` | 183 | Success line reads `PASS: dashboard RBAC is read-only` though the run now also enforces the floor | ℹ️ Info | Review finding IN-01, deliberately left in the Info tier. A CI-log reader auditing the floor sees no evidence it ran |

**Review findings independently re-verified in the codebase (not accepted from `62-REVIEW.md`):** WR-01 (JobsReader wired end to end; zero `batchv1` references in non-test dashboard code), WR-02 (`detailRefreshKey` in the `planCheckDetail` deps), WR-03 (`projectDetailForRef` last-good retention with a selection-key discriminator), WR-04 (repo-owned `build subtree spend index failed` negative assertion present and passing live), WR-05 (all three holes reproduced and confirmed closed). The 7 Info findings were consciously deferred; none is a blocker.

**Known-and-tracked, verified honestly recorded:** the debug-#13b boundary-push Test 9 flake is documented at `.planning/todos/pending/2026-08-07-boundary-push-test9-flake.md` with its reproduction at the pre-gap base, its mechanism (`reconcileN` outside the `Eventually` poll window), and a fix shape — recorded as deferred, not silently closed.

### Human Verification Required

#### 1. Stock-install oversight surface + live open-panel refresh (one browser session)

**Test:** On a live cluster with a stock `dashboard.enabled=true` chart install and **no** hand-applied RBAC, open the dashboard and select a node carrying a budget envelope. Leave the panel open, then run `tide budget set` from a terminal to drive that subtree into breach.
**Expected:** (a) The oversight surface — planning DAG, node panels, envelope meter, copy-command buttons, ApproveStrip — is reachable with no hand-applied ClusterRole. (b) With the panel still open, the envelope figures move and the `BudgetExhausted` badge appears **without a page reload or node re-click**.
**Why human:** Plan 62-18 reserves leg (b) for exactly this observation (D-62-18f: "the next UAT re-lap of Test 1 re-checks the rendered panel against a live budget breach"), and the 62-18 SUMMARY carries a standing "Human Leg (Deferred)" section. The data path is deterministically pinned and I traced the render derivation through to the consuming components, but a fetch-count assertion is not the same observation as an operator watching the meter move. Leg (a) exists because the prior UAT verified rendering only behind a UAT-only `uat-dashboard-jobs-read` grant on a throwaway cluster; the shipped-chart grant is now proven live at the endpoint layer by my `make test-e2e-kind` run, but the stock-install operator flow has never been watched end to end. Both legs fit one sitting.

### Gaps Summary

**No gaps remain.** All 18 must-haves verify against the codebase: six ROADMAP Success Criteria, four truths carried from the previous pass, and eight from the two gap-closure plans.

Both UAT gaps are closed at the root, and I confirmed each independently rather than from its SUMMARY. The BLOCKER — a dead detail surface on the shipped chart — is closed on both halves the plan promised: the missing `batch/jobs` rule now ships, and the handler no longer depends on an informer at all (WR-01 moved the read to a direct `APIReader`, which is a better fix than the plan's original bounded-informer shape because it removes the cache-sync coupling that would otherwise have crash-restarted the whole dashboard on any future RBAC regression). The chart-render gate gained a floor that I probed with four constructed regressions, all of which it caught. The MINOR — a stale open panel — is closed at the data path with the refresh reaching both payloads that feed the panel (WR-02) and without the new refetch frequency turning a dropped request into a blanked panel (WR-03).

Two things are worth carrying past this phase. First, the live e2e evidence recorded for 62-17 was **stale by construction**: WR-01 changed the exact production path that proof exercised, four commits after the proof was written, and nothing re-ran it. It passes at HEAD — I re-ran it — but the pattern is the same one the previous verification flagged in its own closing lesson, and it has now recurred within a single phase. A phase's live proofs need re-running after the review fix round, not just its unit gates. Second, `grep` on this repo's frontend sources silently reports zero matches without `-a`; a scan that skips it will read a clean bill of health off files it never actually searched.

**Status is `human_needed`, not `passed`,** for one item: the plan's own deferred rendered-pixel leg, folded together with the stock-install operator flow into a single browser session. Everything reachable programmatically is verified.

---

_Verified: 2026-08-07T14:16:11Z (initial) · 2026-08-07T14:28:40Z (after 42805e44) · 2026-08-07T17:20:52Z (after the 62-17/62-18 gap wave + WR-01..WR-05 fix round, at HEAD 84739991)_
_Verifier: Claude (gsd-verifier)_
