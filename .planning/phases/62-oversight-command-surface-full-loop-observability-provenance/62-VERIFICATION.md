---
phase: 62-oversight-command-surface-full-loop-observability-provenance
verified: 2026-08-07T14:28:40Z
status: human_needed
score: 10/10 must-haves verified
overrides_applied: 0
re_verification:
  previous_status: gaps_found
  previous_score: 8/10
  closing_commit: "42805e44 — fix(62-review): WR-06 follow-up — consume the TS6133 dead param and regenerate the stale embed bundle"
  gaps_closed:
    - "The committed SPA bundle matches the source — `make verify-dashboard-freshness` passes inside this phase"
    - "Every ci.yaml-only gate is green inside this phase, not deferred to release pre-flight"
  gaps_remaining: []
  regressions: []
human_verification:
  - test: "Open the dashboard against a project with a Culled subtree, a Milestone/Phase carrying a budget envelope, and a rescope-parked node. Confirm the culled subtree renders dimmed (opacity-60, no failed/blocked border), the envelope meter fill flips colour at 80% and at breach, and the ApproveStrip on the rescope-parked node shows \"Approving replaces the old subtree\"."
    expected: "Dimmed culled region, two-segment meter with the 80%/breach colour flip, destructive supersede copy on the rescope-parked ApproveStrip."
    why_human: "Visual rendering. The 62-14 proof session had no browser/screenshot tooling and explicitly recorded these three checks as skipped (RESULT.md §5 honesty note); the operator verdict routed them to HUMAN-UAT. Now unblocked — the regenerated bundle at `42805e44` carries the WR-06 ApproveStrip wiring, so the supersede copy is renderable for the first time."
  - test: "Click a per-node Oversight copy-command button in the dashboard, paste the copied string into a terminal against a live cluster, and confirm it runs as pasted."
    expected: "The pasted `tide cull|rescope|budget set|resume <kind>/<name> ...` command executes without editing."
    why_human: "62-14-PLAN acceptance criterion \"RESULT.md records the dashboard captures and confirms a copied command ran as pasted\" was NOT met — RESULT.md §5 confirms only that the command SHAPE matches `tide budget set --help`, never that a literally-copied command was pasted and run."
  - test: "On a live cluster with Phoenix attached, park a Phase on its budget envelope, raise the envelope, run `tide resume phase/<name>`, wait one reconcile, then query `GET /v1/projects/<id>/spans?limit=1000&attribute=tide.oversight.verb:resume`."
    expected: "Exactly one `oversight.resume` span carrying human_intervention=true and tide.oversight.node=phase/<name>."
    why_human: "The 62-14 live Phoenix leg observed this query return EMPTY (the defect 62-16 closed). 62-16 deliberately ran no live cluster leg (D-62-16e) — the resume recipe now rests on 7 deterministic in-memory-exporter tests only. D-15's acceptance shape is \"deterministic span tests + one live Phoenix leg\"; the live leg for this fourth verb has never been run."
  - test: "Operator reviews the 62-14 + 62-15 live-proof evidence and records an explicit verdict."
    expected: "An operator-supplied approval or a named gap list."
    why_human: "62-14's own plan forbids self-approval, and RESULT.md §Operator verdict states \"Verdict applied by the orchestrator from standing operator decisions; the operator sees the full evidence at phase verification.\" The 62-14 must_have \"The operator has reviewed the evidence and signed off\" is therefore still outstanding."
---

# Phase 62: Oversight Command Surface + Full-Loop Observability Provenance — Verification Report

**Phase Goal:** The human's three Oversight functions — culling, goal revision, budget allocation — get first-class verbs at the boundaries that already exist, as declarative spec edits with CLI/dashboard sugar (evidence informs, the human decides; no adaptive gate machinery), and every loop/fan-out shape shipped this milestone is Phoenix-queryable on the existing loop-native conventions.
**Verified:** 2026-08-07T14:28:40Z
**Status:** human_needed
**Re-verification:** Yes — after gap closure at `42805e44` (previous run: gaps_found, 8/10)

## Re-verification Summary

The initial pass found two BLOCKERs, both traced to a single root cause: the review-fix commit `a4eaae22` (WR-06) left an unused test-helper parameter that failed `tsc -b`, which made `make verify-dashboard-freshness` abort *before* it could catch the second half — a `cmd/dashboard/embed/dist` bundle that still carried the very dead-prop bug WR-06 fixed in source.

Commit `42805e44` closes both. Independently re-checked here (not taken from the commit message):

| Check | Command / method | Result |
|-------|------------------|--------|
| Dead parameter removed | `git show HEAD -- dashboard/web/src/App.test.tsx` | `selectMilestoneAndReadStrip(milestoneName: string)` → `selectMilestoneAndReadStrip()`, both call sites updated. Legitimate fix: the two cases are distinguished by their `stubFetchOK` fixture, never by the parameter. |
| Typecheck | `cd dashboard/web && npx tsc -b` | `TSC_EXIT=0` |
| No TS errors anywhere in the gate | `grep -cE "error TS[0-9]+" /tmp/62-freshness-reverify.log` | `0` |
| Freshness gate | `rm -rf dashboard/web/dist && make verify-dashboard-freshness` (dist cleared first so the diff is built from scratch, not from a leftover tree) | `MAKE_EXIT=0`; `PASS: cmd/dashboard/embed/dist/ matches a fresh SPA build`; `PASS: embedded bundle contains telemetry marker (panel-cache-efficiency)`; vitest 38 files / 388 tests green inside the same gate |
| **Committed** bundle carries the WR-06 wiring | `git show HEAD:cmd/dashboard/embed/dist/assets/index-DTPXMJYb.js \| grep -c 'rescopePark:(.*blockingConditions.*RescopeHold'` | `1` — read from the git object, not the working tree |
| Dead call site gone from the committed bundle | same, grepping `jsx(PEe,{projectName:e??""})` | `0` |
| Entry point repointed, no orphan asset | `git show HEAD:cmd/dashboard/embed/dist/index.html` + `git ls-tree -r HEAD cmd/dashboard/embed/dist/` | `index.html` → `assets/index-DTPXMJYb.js`; tree holds exactly `index.html`, the CSS, and the new JS — the stale `index-BffNjJR2.js` is removed, not left beside it |

**Regression scope:** `42805e44` touches exactly three files — `dashboard/web/src/App.test.tsx` and the two regenerated `cmd/dashboard/embed/dist` artifacts. No Go, no CRD, no chart, no controller code. `go build ./...` re-confirmed clean; every Go-side truth from the initial pass carries forward unchanged, and the heavy suites were correctly not re-run.

**Other ci-only gates, unchanged and still green:** `make lint` → 0 issues; `TestExamplesSubagentImagePinsMatchChartAppVersion` → PASS. With the freshness gate now green, all three ci.yaml-only gates pass at HEAD.

## Goal Achievement

### Observable Truths

| # | Truth | Status | Evidence |
|---|-------|--------|----------|
| 1 | **SC1** — `tide cull <node>` marks a subtree superseded via a declarative spec field: transitive dependents eagerly Culled, in-flight pods killed, siblings/non-dependents keep flowing, allocated-minus-spent refunds to the parent envelope | ✓ VERIFIED | `internal/controller/cull_cascade.go` implements the five-pass cascade (collect → task closure via `dag.ForwardReachable` → CR-level closure → roll-up → mark+kill+refund). `killSubtreeJobs` filters on terminal Job **conditions** (WR-01 fix), not `Active>0`. `cull_refund.go` computes `allocated − committed` floored at zero, with a two-phase `CullRefundKey` marker (WR-02) making the money movement retryable and exactly-once. `CullReconciler` is registered in `cmd/manager/main.go:799` with the manager's single production `ReservationStore`. Wave-boundary contract unamended — pass 4 only rolls up a node whose members are ALL culled (`TestCullCascade_PartialPlanNotRolledUp`). Live: 62-14 §1 — pod gone, sibling `Running`, cross-milestone dependent `Culled`, ancestor envelope 200000 → 249900 = exactly `200000 + (50000 − 100)`. Layer B `TestOversightCullKillsInFlightPod` PASS (80.6s) at HEAD. |
| 2 | **SC2** — `tide rescope <node>` pairs a goal-text edit with a human-named blast radius: dispatch holds under the node, that level's planner re-runs, re-planned artifacts park at the descent gate unconditionally, everything outside the radius never notices | ✓ VERIFIED | `rescope_hold.go:reconcileRescope` runs the 6-step idempotent sequence (hold → stamp superseded children → kill Jobs → push edited artifact → delete stale planner Job → bump iteration + stamp AppliedRevision last), wired at all four planner reconcilers. `rescopeForcesApprovalPark` overrides `gates.EvaluatePolicy` to `PolicyApprove` at all four planner-completion hooks — unconditional, never gate-config-dependent. `rescope_supersede.go:rescopeSupersedeOnApproval` culls the old subtree via `SupersedeSeeds` (62-15) with `RefundFn: cullRefund(store)` (CR-03) before releasing the hold. `checkOversightHolds` walks `chain[1:]` for the rescope leg (the 62-14 self-deadlock fix) and now includes a Project hop (CR-01). CR-02 re-stamps superseded children on revision change; CR-04 fails loudly on a re-plan name collision (`ErrSupersededNameCollision`). Live: 62-14 §2b (`AwaitingApproval` despite project `gates.phase: auto`) and 62-15 §2c–2f (anchor survives, fresh `stub-task-1` reaches `Succeeded`). Layer B `TestOversightRescopeHoldsDispatchUnderNode` (70.8s) + `TestOversightRescopeSupersedeSparesAnchor` (107.7s) PASS at HEAD. |
| 3 | **SC3** — Optional per-Milestone/Phase budget envelopes enforce at dispatch; breach parks exactly that subtree while siblings flow; `tide budget set`/`move` reallocate; unset children draw from the nearest ancestor's residual | ✓ VERIFIED | `budget_envelope.go:setBudgetExhaustedIfNeeded` stamps a node-scoped `ConditionBudgetExhausted` at the same `committed >= allocated` boundary `HasHeadroom` uses; sticky by construction (no clear path in the file) with a per-node resume time-fence. Called from `milestone_controller.go:223` and `phase_controller.go:213`. `checkOversightHolds` reads the condition across node + every ownership ancestor + Project, so an envelope-less child inherits the tightest set ancestor envelope. `tide budget set|unset|move` registered (`subcommands.go:49`); move is decrease-then-increase with a same-target reject and both patches optimistic-locked (WR-07). Live: 62-14 §3 — breach on `phase-d1` only, second Task never dispatched, sibling `Succeeded`, raise-alone stayed sticky, `tide resume` cleared it. Layer B `TestOversightBudgetEnvelopeParksSubtreeOnly` PASS (96.8s) at HEAD. |
| 4 | **SC4** — `LoopPolicy.Autonomy` and `LoopPolicy.EvaluatorRef` are removed (Go↔Python envelope golden co-bumped); autonomy stays derived from gate + escalation config | ✓ VERIFIED | Repo-wide `grep -rn "EvaluatorRef\|evaluatorRef"` → 0 hits; `grep -rn "Autonomy"` in non-test Go → 0 hits. `VerificationSpec.Evaluator` also deleted (commit `056fe0dd`), so no write-only evaluator selector survives. `pkg/dispatch.VerifyContext` carries no `evaluatorRef`; the Python side (`cmd/tide-langgraph-verifier/`) has zero `evaluator_ref` references. The `envelope_in_golden.json` needed no bump — it carries no `verify` block at all (`VerifyContext` is an omitempty pointer), so the pair stayed byte-consistent; `go test ./pkg/dispatch/...` green. CRD bases + both chart CRD templates regenerated; `make manifests generate helm-crds helm-controller` re-run at HEAD → zero diff. |
| 5 | **SC5** — All three verbs proven on a live cluster: a mid-flight cull that kills and refunds, a rescope whose re-plan parks for approval, an envelope breach that parks only its subtree | ✓ VERIFIED | `62-14-oversight-live-proof/RESULT.md` (fresh kind `tide-test`, stub-only, $0.00, torn down) proves cull (§1) and budget (§3) outright and rescope-parks-despite-auto (§2b); it honestly recorded SC3 as PARTIAL because the approve-then-resume half hit a real defect. `62-15-rescope-supersede-relap/RESULT.md` closes it on a second fresh cluster: anchor `Running` not `Culled` across a 20s `consistently` window, owning Milestone never Culled, fresh `stub-plan-1`/`stub-task-1` reach `Succeeded`, `TestOversightRescopeSupersedeSparesAnchor` PASS (140.95s), cluster torn down. Both runs credential-scanned clean. Three live-discovered defects were root-fixed (checkOversightHolds self-deadlock, applyCullRollUp supersede race, reporter `ChildrenAlreadyMaterialized` twin), each RED-first. |
| 6 | **SC6** — System-loop promotions, fan-out sibling groups, and Oversight command decisions are queryable in Phoenix on the existing `loop.*`/`evaluation.*` conventions with no bespoke instrumentation | ✓ VERIFIED | `pkg/otelai/attrs.go` adds `OversightEvent`/`TidepoolGroup` builders inside the existing `tide.*`/`loop.*` families and populates the previously-empty `HumanIntervention()`. `internal/systemloop/promotion_span.go` is that package's first span emitter, called from `promotion.go:264/282` (patch-then-emit after WR-05). `synthesizeOversightSpan` is called from all five oversight edges (cull refund, rescope hold, rescope supersede, budget breach, resume). `docs/observability.md` §OBS-06 carries three copy-pasteable recipes plus a live-verified correction (Phoenix's `filter_condition=` expression form is silently ignored on `GET /v1/projects/{id}/spans`; the working form is `attribute=key:value`). Live-observed in 62-14 §6: `verb:cull` (refund_cents 49900 matching the arithmetic exactly), `verb:rescope`, `verb:budget`, `verb:promote`, and `tide.tidepool.group` returning all three tournament siblings. **Caveat:** the fourth verb's `verb:resume` recipe was added by 62-16 after the live leg and rests on 7 deterministic tests only — routed to human verification item 3, not counted as a failure. |
| 7 | Cull/rescope/budget commands are declarative spec fields with apiserver-enforced immutability; the Culled terminal, RescopeHold and BudgetExhausted vocabulary exists as named API constants the dashboard mirrors byte-for-byte (62-01) | ✓ VERIFIED | `api/v1alpha3/oversight_types.go` declares `CullMarker`/`RescopeMarker`/`BudgetEnvelope`; `shared_types.go` declares `LevelPhaseCulled="Culled"`, `ConditionCulled`, `ConditionRescopeHold`, `ConditionBudgetExhausted`, `ReasonCulledByOperator`, `ReasonSupersededByRescope`, `ReasonCulledUpstream`, `ReasonSubtreeBudgetExhausted`, `AnnotationBudgetEnvelopeResumedAt`. CEL immutability rendered into all five CRD bases and all five chart CRD templates (base↔chart marker-count parity confirmed). `StatusBadge.tsx` STATUS_TABLE carries `Culled`; `ConditionBadge.tsx` carries `RescopeHold` and `BudgetExhausted`. No stored decision log — `oversightEvent` has no free-text field (D-16 / OVR-04 held). |
| 8 | The dashboard exposes node-scoped oversight state read-only — blocking conditions + envelope on the existing wire shape, bounded List calls, zero new routes and zero non-GET methods (62-11, D-13) | ✓ VERIFIED | `cmd/dashboard/api/projects.go` `childRef` gains `blockingConditions` + `envelope *envelopeSummary` (omitempty, so an envelope-less node carries no object), populated from one `budget.SubtreeSpendIndex` built per request (line 300) and queried per child — bounded regardless of child count. `nodeBlockingConditions` reuses the project-level `projectCondition` converter, not a second shape. `go test ./cmd/dashboard/...` green including the DASH-05 GET-only router invariant. |
| 9 | The committed SPA bundle matches the source — `make verify-dashboard-freshness` passes inside this phase, not at release pre-flight (62-12) | ✓ VERIFIED (was FAILED) | Closed by `42805e44`. Re-checked independently: `npx tsc -b` → exit 0; `rm -rf dashboard/web/dist && make verify-dashboard-freshness` → `MAKE_EXIT=0` with both `PASS:` lines (bundle matches a fresh build; telemetry marker present) and vitest 388/388 inside the gate. The **committed** bundle read straight from the git object now contains `rescopePark:(…blockingConditions…RescopeHold…)` and zero occurrences of the dead `jsx(PEe,{projectName:e??""})` call site; `index.html` repoints to `index-DTPXMJYb.js` and the stale `index-BffNjJR2.js` is removed from the tree rather than orphaned beside it. |
| 10 | Every ci.yaml-only gate is green inside this phase, not deferred to release pre-flight (62-14 / 62-CONTEXT carried decision) | ✓ VERIFIED (was FAILED) | All three green at HEAD: `make lint` → 0 issues (incl. the DAG-05 / SUB-01 import firewalls); `TestExamplesSubagentImagePinsMatchChartAppVersion` → PASS; `make verify-dashboard-freshness` → `MAKE_EXIT=0`. `.github/workflows/ci.yaml:133` runs the freshness gate, so `main` no longer carries a red required check. |

**Score:** 10/10 truths verified

### Required Artifacts

| Artifact | Expected | Status | Details |
|----------|----------|--------|---------|
| `api/v1alpha3/oversight_types.go` | CullMarker/RescopeMarker/BudgetEnvelope + status idempotency keys | ✓ VERIFIED | Types present; CEL immutability propagated to CRD bases + chart templates |
| `api/v1alpha3/shared_types.go` | Culled terminal + three conditions + reasons + resume annotation | ✓ VERIFIED | All eight constants present, lines 684–781 |
| `internal/owner/label.go` | `LabelSupersededByRescope` | ✓ VERIFIED | Consumed by stamp pass, supersede seed selection, reporter guard |
| `pkg/dag/reachability.go` | `ForwardReachable` transitive closure, k8s-free | ✓ VERIFIED | Used at `cull_cascade.go:324` (task closure) and `:368` (CR closure); package tests green |
| `internal/budget/reservation.go` | `TotalReservedFor` against the SAME store | ✓ VERIFIED | Sums per-UID `ReservedFor` with dedupe (line 175); no second ledger |
| `pkg/otelai/attrs.go` | `OversightEvent` + `TidepoolGroup` builders | ✓ VERIFIED | Lines 582/607; `HumanIntervention()` at 559 now populated |
| `api/v1alpha3/loop_types.go` | LoopPolicy shrunk (Autonomy/EvaluatorRef gone) | ✓ VERIFIED | Repo-wide grep → 0 hits for either identifier |
| `pkg/dispatch/envelope.go` | VerifyContext without evaluatorRef | ✓ VERIFIED | Fields: GateCommand/Commands/RequiredArtifacts/EvidencePacketPath/Lens only |
| `internal/controller/cull_cascade.go` | Five-pass cascade + supersede exclusion | ✓ VERIFIED | 690 lines; `SupersedeSeeds`, `applyCullRollUp` exclusion, condition-based Job kill |
| `internal/controller/cull_controller.go` | Project-scoped CullReconciler | ✓ VERIFIED | Wires `RefundFn: cullRefund(r.ReservationStore)`; registered in main.go:799 |
| `internal/controller/cull_refund.go` | `cullRefund` RefundFn | ✓ VERIFIED | 617 lines; two-phase absolute-target plan marker, nearest-ancestor walk |
| `internal/controller/oversight_span.go` | `synthesizeOversightSpan` | ✓ VERIFIED | Composes `otelai.OversightEvent` + `HumanIntervention` + `SessionID`; 5 production callers |
| `internal/systemloop/promotion_span.go` | First span emission in systemloop | ✓ VERIFIED | `synthesizePromotionSpan` called from `promotion.go:264` (rollback) and `:282` (promote) |
| `docs/observability.md` | Three Phoenix recipes | ✓ VERIFIED | §OBS-06, lines 360–480, incl. the live-verified filter-syntax correction |
| `cmd/tide/kindname.go` | Shared `ParseKindName` | ✓ VERIFIED | DNS-1123 subdomain validation (IN-07); shared by all three verbs |
| `cmd/tide/cull.go` | cull verb: preview/force/patch/echo | ✓ VERIFIED | `--dry-run`, `--force`, `--reason`, `--wait`; confirmed via `go run ./cmd/tide cull --help` |
| `cmd/tide/rescope.go` | rescope verb: goal-file + marker in one call | ✓ VERIFIED | `--goal-file` (required, 250 KB cap), `--pvc`, `--writer-timeout` (IN-04) |
| `cmd/tide/budget.go` | budget set/unset/move | ✓ VERIFIED | Move rejects same-target, shrinks `--from` first, both patches optimistic-locked |
| `internal/budget/subtree.go` | Per-node accounting + `SubtreeSpendIndex` | ✓ VERIFIED | `DescendantTaskUIDs`/`SubtreeSettledCents`/`SubtreeCommittedCents`/`SubtreeReservedFromJobs`/`SubtreeSpendIndex`; derived at read time, never cached |
| `internal/controller/rescope_hold.go` | hold/kill/stamp/re-dispatch | ✓ VERIFIED | 6-step idempotent sequence, AppliedRevision stamped last |
| `internal/controller/rescope_supersede.go` | supersede-on-approval | ✓ VERIFIED | `SupersedeSeeds` + `RefundFn: cullRefund(store)` + post-cascade re-Get |
| `internal/controller/budget_envelope.go` | Fourth halt class, node-scoped + sticky | ✓ VERIFIED | No clear path in-file; resume time-fence; called from both level reconcilers |
| `internal/controller/oversight_holds.go` | `checkOversightHolds` at four sites | ✓ VERIFIED | Culled → rescope (ancestors-only) → budget; Project hop appended outside the ownership walk |
| `internal/controller/oversight_resume_span.go` | Manager-side resume-edge emitter | ✓ VERIFIED | Mark-then-emit under `RetryOnConflict`; no OTel in `cmd/tide` |
| `cmd/dashboard/api/projects.go` | blockingConditions + envelope, GET-only | ✓ VERIFIED | Bounded via one `SubtreeSpendIndex` per request |
| `dashboard/web/src/components/BudgetEnvelopeSection.tsx` | Two-segment meter | ✓ VERIFIED | `role="meter"`, `aria-valuenow`, 0.8 threshold |
| `dashboard/web/src/components/OversightSection.tsx` | Per-node copy-command affordances | ✓ VERIFIED | Four `ClipboardCopyAction`s: rescope / resume / budget set / cull --force |
| `cmd/dashboard/embed/dist` | Bundle matches source | ✓ VERIFIED (was STALE) | Regenerated at `42805e44`; git-object grep confirms the WR-06 `rescopePark` branch is in the committed JS and the dead call site is gone; freshness gate green |
| `test/integration/kind/oversight_verbs_test.go` | Layer B real-pod assertions | ✓ VERIFIED | Four `TestOversight*` specs, all PASS at HEAD |
| `62-14-oversight-live-proof/RESULT.md` | OVR-05 + OBS-06 evidence | ✓ VERIFIED | 575 lines, quoted cluster output, honest PARTIAL verdicts, $0.00 spend, teardown confirmed |
| `62-15-rescope-supersede-relap/RESULT.md` | Gap-closure re-lap evidence | ✓ VERIFIED | 297 lines, live re-lap, second defect found + root-fixed, teardown confirmed |

### Key Link Verification

The `gsd-sdk query verify.key-links` verb reported 9 unverified links; **8 were tooling false negatives** (double-escaped regex patterns, directory-valued `from`/`to`, and one inverted-polarity check on a removal plan). Each was re-checked by hand.

| From | To | Via | Status | Details |
|------|----|-----|--------|---------|
| `api/v1alpha3/*_types.go` | `config/crd/bases/*.yaml` | controller-gen | ✓ WIRED | `culled` present in all four child CRD bases; `make manifests generate` at HEAD → zero diff |
| `config/crd/bases` | `charts/tide-crds/templates` | `make helm-crds` | ✓ WIRED | `budget` count 6/6 base↔chart for milestone and phase; `make helm-crds helm-controller` → zero diff |
| `internal/budget/reservation.go` | `ReservedFor` | TotalReservedFor sums the same sync.Map | ✓ WIRED | Line 186 `total += s.ReservedFor(uid)` (SDK regex was double-escaped) |
| `internal/controller/dispatch_helpers.go` | `ResolveLoopPolicy` | no longer sets EvaluatorRef | ✓ WIRED | "Pattern not found" IS the pass condition for a removal plan |
| `internal/controller/cull_cascade.go` | `pkg/dag.ForwardReachable` | transitive closure | ✓ WIRED | Lines 324, 368 |
| `internal/controller/cull_cascade.go` | `batchv1.JobList` | Delete with Background propagation | ✓ WIRED | `killSubtreeJobs`, line 652 |
| `cmd/manager/main.go` | `CullReconciler` | SetupWithManager | ✓ WIRED | Line 799, with the shared `reservationStore` |
| `internal/controller/oversight_span.go` | `pkg/otelai` | OversightEvent + HumanIntervention + SessionID | ✓ WIRED | Lines 117–119 |
| `internal/systemloop/experiment_completion.go` | `synthesizePromotionSpan` | call at the terminal edge | ✓ WIRED | Relocated to `promotion.go:264/282` by the WR-05 fix (patch-then-emit) |
| `internal/controller/rescope_supersede.go` | `cull_cascade.go` | `cullCascadeOpts.SupersedeSeeds` | ✓ WIRED | Line 96 `SupersedeSeeds: seeds` |
| `internal/controller/cull_cascade.go` | `applyCullRollUp` | supersededTaskNames exclusion | ✓ WIRED | Line 210 passes `supersededTaskNames`; exclusion at 403 |
| `cmd/tide/subcommands.go` | cull/rescope/budget | root.AddCommand | ✓ WIRED | Lines 47–49; confirmed live via `go run ./cmd/tide --help` |
| `task/plan/phase/milestone_controller.go` | `checkOversightHolds` | called after `checkDispatchHolds` | ✓ WIRED | All four sites (task:849, plan:427, phase:432, milestone:443) |
| `milestone/phase/plan/project_controller.go` | `rescopeForcesApprovalPark` | gate-policy override | ✓ WIRED | All four sites (ms:977, phase:916, plan:1109, project:2229) |
| `cmd/tide/resume.go` | `AnnotationBudgetEnvelopeResumedAt` | clear-then-fence, node-scoped | ✓ WIRED | resume.go:379 clear + :400 stamp, under `RetryOnConflict` (WR-08) |
| `phase/milestone_controller.go` | `emitBudgetResumeSpanIfNeeded` | step 4e | ✓ WIRED | Ordered before the dispatch chokepoint so a parked node still reaches it |
| `cmd/dashboard/api/projects.go` | `internal/budget.SubtreeSpendIndex` | one index per request | ✓ WIRED | Line 300 |
| `cmd/dashboard/embed/dist` | `dashboard/web/dist` | `verify-dashboard-freshness diff -rq` | ✓ WIRED (was NOT WIRED) | Gate green at HEAD after `42805e44`; committed bundle byte-matches a from-scratch build |

### Data-Flow Trace (Level 4)

| Artifact | Data Variable | Source | Produces Real Data | Status |
|----------|---------------|--------|--------------------|--------|
| `cmd/dashboard/api/projects.go` `childRef.Envelope` | `spendIdx` | `budget.SubtreeSpendIndex(ctx, h.Client, ns)` — real one-pass List over Tasks + Jobs | Yes | ✓ FLOWING |
| `cmd/dashboard/api/projects.go` `childRef.BlockingConditions` | `m/ph/pl.Status.Conditions` | live CR status | Yes | ✓ FLOWING |
| `BudgetEnvelopeSection.tsx` meter | `committedCents`/`allocatedCents` props | `api.ts` → `/api/v1/projects/{n}` envelope object | Yes | ✓ FLOWING |
| `ApproveStrip.tsx` `rescopePark` | `nodeRef.blockingConditions` | `App.tsx:815` derives it from the live condition array | Yes — **now also true of the shipped bundle** | ✓ FLOWING (was HOLLOW in the shipped bundle) |
| `OversightSection.tsx` copy buttons | `kind`/`name`/`parentName` props | selected node ref | Yes | ✓ FLOWING |
| `cull_refund.go` span `RefundCents` | `plan.MovedCents` | absolute-target plan derived from `SubtreeCommittedCents` | Yes — 49900 observed live matching the arithmetic | ✓ FLOWING |
| `oversight_resume_span.go` span | `resumedAt` annotation + condition absence | real CLI-written annotation | Yes (7 deterministic tests); never live-observed | ⚠️ untested live — human verification item 3 |

### Behavioral Spot-Checks

| Behavior | Command | Result | Status |
|----------|---------|--------|--------|
| Whole repo compiles | `go build ./...` | clean (re-run after `42805e44`) | ✓ PASS |
| Three verbs registered in the shipped CLI | `go run ./cmd/tide --help` | `budget`, `cull`, `rescope` all listed; `resume` help names the scoped budget park | ✓ PASS |
| Verb flags match the locked grammar | `go run ./cmd/tide {cull,budget,rescope} --help` | `--force`/`--dry-run`/`--reason`/`--wait`; `set\|unset\|move`; `--goal-file`/`--pvc`/`--writer-timeout` | ✓ PASS |
| Shared primitives | `go test ./pkg/dag/... ./internal/budget/... ./pkg/otelai/... ./api/v1alpha3/... ./pkg/dispatch/... ./internal/reporter/... ./internal/gates/...` | all ok | ✓ PASS |
| Oversight controller tests | `go test ./internal/controller/ -run 'TestCullCascade\|TestCullRefund\|TestOversightHolds\|TestRescope\|TestEmitBudgetResumeSpan\|TestSetBudgetExhausted\|TestOversight' -v` | 64 PASS, 0 FAIL | ✓ PASS |
| CLI verb tests | `go test ./cmd/tide/ -run 'TestCull\|TestRescope\|TestBudget\|TestResume\|TestParseKindName\|TestDescribeBudget' -v` | 90 PASS, 0 FAIL | ✓ PASS |
| Dashboard API + GET-only invariant | `go test ./cmd/dashboard/...` | all ok | ✓ PASS |
| Dashboard typecheck | `cd dashboard/web && npx tsc -b` | `TSC_EXIT=0` | ✓ PASS |
| Dashboard unit suite | `npx vitest run` | 38 files / 388 tests passed | ✓ PASS |
| Codegen discipline | `make manifests generate` then `make helm-crds helm-controller` | zero diff under `api/ config/ charts/` | ✓ PASS |
| ci-only gate: lint | `make lint` | 0 issues (incl. DAG-05 / SUB-01 import firewalls) | ✓ PASS |
| ci-only gate: example image pins | `go test ./test/integration/kind/ -run TestExamplesSubagentImagePinsMatchChartAppVersion` | PASS | ✓ PASS |
| ci-only gate: dashboard freshness | `rm -rf dashboard/web/dist && make verify-dashboard-freshness` | `MAKE_EXIT=0`; bundle-match PASS; telemetry-marker PASS | ✓ PASS (was FAIL) |
| Full suite (supplied evidence) | `make test-int` @ `/tmp/62-final-testint2.log` | `MAKE_EXIT=0`; `^--- FAIL\|^FAIL\s` count = 0; Layer A 56/56; Layer B 37/37; all four `TestOversight*` PASS | ✓ PASS (not re-run — `42805e44` touches no Go, no CRD, no chart) |

### Probe Execution

No `scripts/*/tests/probe-*.sh` exist in this repository, and no PLAN or SUMMARY declares a probe path. This project's equivalent contract is the `MAKE_EXIT` + `^--- FAIL|^FAIL\s` form on `make test-int`, which was supplied as current evidence and re-read (not re-run) above.

| Probe | Command | Result | Status |
|-------|---------|--------|--------|
| n/a — no probe convention in this repo | — | — | SKIPPED (no probes declared or discoverable) |

### Requirements Coverage

| Requirement | Source Plans | Description | Status | Evidence |
|-------------|--------------|-------------|--------|----------|
| OVR-01 | 62-01,02,04,06,07,10,11,12,13 | First-class cull verb: declarative marker, transitive Culled, kill, siblings flow, refund | ✓ SATISFIED | Truth 1 |
| OVR-02 | 62-08,09,10,11,12,15 | First-class rescope verb: named blast radius, hold, re-plan, unconditional park | ✓ SATISFIED | Truth 2 |
| OVR-03 | 62-01,02,07,09,10,11,12,16 | Sparse human-set envelopes enforced at dispatch; scoped park; set/move; nearest-ancestor residual | ✓ SATISFIED | Truth 3 |
| OVR-04 | 62-01,03,06,09 | Declarative command model, no stored decision log; Autonomy + EvaluatorRef removed | ✓ SATISFIED | Truths 4, 7 |
| OVR-05 | 62-13,14,15 | Command surface proven live | ✓ SATISFIED | Truth 5 |
| OBS-06 | 62-02,05,14,16 | Loop-native provenance for every new loop/fan-out shape, Phoenix-queryable | ✓ SATISFIED (with the `resume` live leg routed to human verification) | Truth 6 |

**Orphans:** none. REQUIREMENTS.md maps exactly OVR-01..05 + OBS-06 to Phase 62, and the union of all sixteen plans' `requirements` frontmatter covers all six with no unclaimed ID.

### Anti-Patterns Found

Scanned all non-planning source files changed across the whole phase (`1aaa5bd3~1..HEAD`, 120 files).

| File | Line | Pattern | Severity | Impact |
|------|------|---------|----------|--------|
| — | — | `TBD`/`FIXME`/`XXX` | — | **0 occurrences** — the debt-marker gate is clean |
| — | — | `TODO`/`HACK`/`PLACEHOLDER` | — | 0 occurrences |
| — | — | "not yet implemented" / "coming soon" / "placeholder" | — | 0 occurrences |
| `dashboard/web/src/App.test.tsx` | 373 | Unused function parameter (dead code) | ✓ RESOLVED | Was the 🛑 Blocker in the initial pass; removed at `42805e44`, `tsc -b` exit 0 |

Known-and-tracked, verified honestly recorded (not silently resolved):

- **debug13b boundary-push CPU-contention flake** — recorded in `deferred-items.md` with two Phase-62 occurrences (Wave 1 post-merge, 62-03 Task 3) plus a sixth in the review pass, each git-archaeologied to Phase-41 code untouched by this phase and reproduced clean in isolation. `layer-a-envtest-flakes-pr9` class. Correctly recorded as deferred, not closed.
- **WR-03 budget-envelope scope boundary** — `deferred-items.md` records the documentation branch explicitly, with the rejected code branch and the shape of the real fix. The scope statement is present at all four surfaces claimed (`v1alpha3.BudgetEnvelope`, `budget.SubtreeSettledCents`, the `BudgetExhausted` condition message, `BudgetEnvelopeSection.tsx`).
- **Dashboard visual checks** — `62-14 RESULT.md` §5 states plainly that no browser tooling was available and that the "paste a copied command" criterion was NOT met; the operator verdict routes them to HUMAN-UAT. Carried forward as human verification items 1 and 2 rather than absorbed.

### Human Verification Required

#### 1. Dashboard oversight rendering (dimmed subtree / envelope gauge / supersede copy)

**Test:** Open the dashboard against a project with a Culled subtree, a Milestone or Phase carrying a budget envelope, and a rescope-parked node.
**Expected:** The culled subtree renders dimmed (`opacity-60`, `data-culled="true"`, no failed/blocked border-left); the envelope meter's fill colour flips at 80% and again at breach; the ApproveStrip on the rescope-parked node reads "Approving replaces the old subtree: it will be culled and its unspent budget refunded."
**Why human:** Visual rendering with no automation available in the proof session. Now unblocked — the regenerated bundle at `42805e44` carries the WR-06 wiring, so the supersede copy is renderable for the first time.

#### 2. Copy-command affordance round-trip

**Test:** Click a per-node Oversight copy button, paste the copied string into a terminal against a live cluster.
**Expected:** The command runs as pasted with no editing.
**Why human:** 62-14's own acceptance criterion required this and RESULT.md §5 records it as not performed — only the command *shape* was cross-checked against `tide budget set --help`.

#### 3. `tide.oversight.verb:resume` live Phoenix leg

**Test:** On a live cluster with Phoenix attached: park a Phase on its envelope, raise it, run `tide resume phase/<name>`, wait one reconcile, then `GET /v1/projects/<id>/spans?limit=1000&attribute=tide.oversight.verb:resume`.
**Expected:** Exactly one `oversight.resume` span with `human_intervention=true` and `tide.oversight.node=phase/<name>`.
**Why human:** This exact query returned empty during the 62-14 live leg (the defect 62-16 closed). 62-16 deliberately ran no live cluster leg (D-62-16e), so the fourth verb's recipe rests on deterministic in-memory-exporter tests only, while D-15's stated acceptance shape is "deterministic span tests **plus** one live Phoenix leg."

#### 4. Operator sign-off on the live-proof evidence

**Test:** Operator reads `62-14-oversight-live-proof/RESULT.md` and `62-15-rescope-supersede-relap/RESULT.md`, then records a verdict.
**Expected:** An operator-supplied "approved", or a named gap list.
**Why human:** 62-14's plan explicitly forbids self-approval, and RESULT.md §Operator verdict states the verdict was "applied by the orchestrator from standing operator decisions; the operator sees the full evidence at phase verification." That moment is now.

### Gaps Summary

**No gaps remain.** All ten must-haves are verified against the codebase: six ROADMAP success criteria plus four plan-frontmatter truths that added scope beyond them.

The two blockers from the initial pass shared one root cause and are both closed by `42805e44`. Independently re-checked rather than accepted: the dead helper parameter is gone with both call sites updated (a legitimate fix — the two cases were always distinguished by their `stubFetchOK` fixture, never by the parameter); `npx tsc -b` exits 0; `make verify-dashboard-freshness` exits 0 from a cleared `dashboard/web/dist` with both PASS lines; and the bundle read straight from the git object now carries the `rescopePark` branch with the dead `jsx(PEe,{projectName:e??""})` call site gone, `index.html` repointed, and the stale asset removed from the tree rather than orphaned. All three ci.yaml-only gates are green at HEAD, so `main` no longer carries a red required check.

The Oversight command surface itself was already strong on the first pass and is unchanged: 16 plans, three live-discovered defects root-fixed RED-first (the `checkOversightHolds` self-deadlock, the `applyCullRollUp` supersede race, and the reporter's `ChildrenAlreadyMaterialized` twin), a 20/20 code review with every Critical independently re-verified in the codebase here, 154 targeted unit tests green, four Layer B kind specs green at HEAD, and two zero-spend live proofs on fresh clusters that were honest about their own partial verdicts rather than claiming pass. `42805e44` touches no Go, no CRD, and no chart, so none of that evidence needed re-running.

**Status is `human_needed`, not `passed`,** because four items genuinely cannot be settled programmatically: three dashboard/Phoenix observations that the executors deliberately recorded as unperformed rather than claimed, and the operator sign-off that 62-14's own plan reserved for this moment.

One structural lesson worth carrying past this phase: the ci-only gate sweep originally ran at the 62-14 tree and was never re-run after the nine subsequent review-fix commits, which is exactly how a green gate went red unnoticed. Gate sweeps belong after the *last* commit of a phase, not after the last plan.

---

_Verified: 2026-08-07T14:16:11Z (initial), 2026-08-07T14:28:40Z (re-verification after gap closure)_
_Verifier: Claude (gsd-verifier)_
