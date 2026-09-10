# Phase 56: Shared Fan-Out + Reduce Primitive + Cost/OOM Rails - Research

**Researched:** 2026-07-23
**Domain:** Kubernetes controller-runtime dispatch primitive — global DAG readiness, reservation accounting, git branch integration
**Confidence:** HIGH (all findings grounded in direct code reads of this repository; no external library research needed — this phase is entirely internal mechanism design)

<user_constraints>
## User Constraints (from CONTEXT.md)

### Locked Decisions

**Shape declaration surface**
- **D-01: Shape source is BOTH config and planner.** Per-seam config declares shapes through the house precedence chain (chart → Project spec → per-level, the `ResolveProvider`/`ResolveLoopPolicy` pattern); planners may ALSO emit an optional fan-out block per child CRD. Controller-initiated consumers (Phase 57 shadow-pair) use the same internal mechanism with literal N=2. All sources are bounded by the FAN-02 rails (see D-10).
- **D-02: Siblings are real child CRs, same Kind as the work being fanned** (e.g. N Task siblings under a Plan). No new CRD Kind. Materialized like planner children — waves re-derived over them, so this is materialization, not runtime DAG mutation. A label/field marks tidepool membership (group ID + sibling index) for the reducer, provenance, and dashboard.
- **D-03: The reduce step is itself a DAG node** — one more same-Kind CR with `dependsOn` = all N siblings. The global indegree map handles convergence for free: siblings land in wave W, reduce in W+1; waves stay derived by construction; resumption needs nothing new. Parent succession gates on the reduce CR completing — this IS the `ChildCount` generalization (SC2).

**Reduce step model**
- **D-04: Reduce strategy is pluggable with two execution classes.** Deterministic strategies (quorum/dominance/collect) run in-controller — the reduce CR completes without dispatching a billable Job. LLM strategies (merge/judge) dispatch a normal subagent Job through the existing envelope seam. Strategy is a named field on the shape.
- **D-05: Phase 56 ships one strategy of each class** — one deterministic (e.g. quorum-vote over sibling verdicts) + one LLM (merge/judge dispatch). The minimum that proves both execution classes live. Phase 58/59/61's specific policies are NOT pre-built (grow-per-consumer).
- **D-06: Sibling outputs flow through existing channels per the size×locality rule.** Small structured outputs (verdicts, envelope summaries) via the existing envelope/CR path; large artifacts stay where the work lands them (git refs recorded in the sibling's envelope; PVC for same-ns bulk). The reducer receives refs, never blobs — nothing new in etcd.
- **D-07: Branch-per-sibling isolation for committing work.** Each fanned sibling commits to its own git ref (sibling-suffixed branch); the reduce selects/merges and only the winner's ref integrates into the node's real output line. Matches the two-tier git model; gives shadow-pair/tournament comparison artifacts for free.

**Sibling failure semantics**
- **D-08: Fan-out group edges are a DISTINCT edge class — all-terminal + minSuccess.** The reduce dispatches when ALL siblings are terminal (Succeeded or Failed) AND successes ≥ the shape's `minSuccess`. Below threshold → the group fails → the parent node fails normally. Ordinary `dependsOn` edges keep the sacred wave-boundary contract untouched (the OVR-01 "new shape, not an amendment" precedent). Shadow-pair sets minSuccess=N; quorum panels tolerate losses.
- **D-09: Infra-retry only; no top-up; group outcome drives halts; stragglers run to completion.**
  - Each sibling keeps standard infra-retry (eviction/transient rerun); a genuinely failed sibling is NOT replaced — N is fixed at materialization, minSuccess absorbs losses, cost stays pre-computable.
  - Under `FailureProfile: conservative`, only GROUP failure (below-minSuccess or failed reduce) raises `ConditionFailureHalt`; tolerated sibling deaths are absorbed (still get conditions/events for visibility).
  - No short-circuit/early-cancel this phase — the reduce always waits for all-terminal; pod-kill machinery belongs to OVR-01 (Phase 62). Short-circuit noted as deferred cost optimization.

**Rails config + breach behavior**
- **D-10: NO CLAMPING, ANYWHERE.** (User reframe: "clamping will prevent a plan from being implemented — this is a verification fail/retry scenario.") Three breach behaviors by source/rail:
  - **Planner-emitted shape over the per-shape rail** → fail-closed validation REJECT of the emission, routed through the existing plan-level loop as evaluator feedback ("fan-out requested N=8, ceiling is 5 — re-emit within bounds"); the planner re-emits; `onExhaustion: requireApproval` backstops. The artifact stays planner-authored, never controller-rewritten.
  - **Config-declared shape over the rails** → benign PARK with a loud condition + event (the D-06/`UnsupportedVendor` pattern from Phase 54: operator-recoverable, re-resolves on edit, never silent, never sticky-Failed).
  - **Per-wave aggregate cap breach** → HOLD the whole group with a visible condition until wave capacity frees. Capacity backpressure, not an authoring error — no re-plan, never clamp (clamping to residual capacity would be order-dependent and arbitrary).
- **D-11: The planner IS told the per-shape ceiling.** Planner templates render orchestrator-side with resolved rails in scope — inject the ceiling into the prompt with explicit per-emission scope ("any fan-out block you emit must request N ≤ {maxShape}"), per the Opus-4.8 literal-instruction guidance. Rejection is the backstop, not the norm. The aggregate cap is NOT promised to the planner (it depends on what else shares the derived wave) — it is enforced at dispatch admission regardless of source.
- **D-12: The per-wave aggregate cap counts total fanned sibling Jobs a wave may contain** (admission at group-dispatch time — the hold rail). The Phase-32 `executorConcurrency` pool semaphore remains the independent pod-memory rail beneath it. Two rails, two resources: the cap bounds wave fan-out content (queue depth, etcd churn, cost blowup); the pool bounds simultaneous pods (memory).
- **D-13: Reservation is whole-shape up-front.** At group materialization, reserve N × estimate + reduce in one atomic reservation; settle per sibling as each completes; refund the residual at group close. An over-budget shape is refused before any spend. FAN-05's "precomputed and reserved up front" posture inherits this for free.
- **D-14: Live proof is two-pronged (SC4 + the live-billable-proof rule).**
  1. **Ceiling load prong:** stub subagent image drives a wave to the configured aggregate cap on single-node kind — no OOM, holds engage, deterministic quorum reduce proven — zero API spend.
  2. **Billable prong:** a small real committing generate shape — N=3 siblings each doing real (small) authoring work, committing branch-per-sibling on a fixture repo, converging on an LLM reduce that selects/integrates the winner's ref. Exercises the full write path (branch isolation, winner integration, LLM reduce dispatch, reservation settle) so branch-per-sibling ships proven, not "wired but never ran".
  Note: no kind clusters are currently up (tide-test and dogfood both torn down); stand up fresh per the constrained-VM recipe.

**Vocabulary & dashboard**
- **D-15: The fan-out group is a `tidepool`.** Reuses the spec's existing vocabulary ("Tidepool = sub-DAG developed in parallel isolation") — CRD surface like `tidepool`/`tidepoolRef` fields, log lines "tidepool 3/5 siblings terminal". The reduce step is plain **`reduce`** (matches FAN-01 wording and map-reduce vocabulary): `reduce.strategy`, `reduce.minSuccess` under the tidepool block.
- **D-16: Dashboard gets group-badged nodes this phase.** Siblings render as the ordinary nodes they are (free, since they're real CRs), plus a lightweight tidepool affordance driven by the group label: shared visual grouping (hull/tint) + a badge on the reduce node (strategy, minSuccess, sibling tally). No collapsible super-node this phase. The live proof's screenshots double as documentation.

### Claude's Discretion
- Exact CRD field names/layout for the tidepool block, group-membership label keys, and condition/reason strings (follow house patterns; tidepool + reduce vocabulary per D-15).
- Config surface details: chart value names, default ceilings, per-level override shape (mirror the existing `subagent.defaults`/`subagent.levels` block), CEL validation on shape fields.
- Which deterministic and which LLM strategy ship as the one-of-each (D-05), and the reduce CR's spec/prompt synthesis.
- Billable-proof logistics: cluster naming, fixture repo, model tier for cost control (constrained-VM recipe + one-heavy-run-at-a-time discipline apply).
- ci.yaml-only gates (`make lint`, `verify-dashboard-freshness`, kind pin tests) must be wired into this phase's verification per the standing v1.0.8/v1.0.9 lesson.

### Deferred Ideas (OUT OF SCOPE)
- **Short-circuit + straggler cancellation** — early reduce decision (quorum mathematically reached) killing in-flight siblings and refunding unspent reservation. Deferred: pod-kill + refund machinery is OVR-01 territory (Phase 62); revisit as a cost optimization once cull exists.
- **Collapsible tidepool super-node in the dashboard** — expandable group rendering for large N; a UI-phase-worthy effort if wide shapes become common.
- **Top-up/replacement siblings** — re-dispatching to restore N after a genuine failure; rejected this phase (runtime shape growth, open-ended cost) but could pair with future adaptive shapes.
- **Per-sibling Task-loop iteration inside a tidepool** — running the full verification-driven repair loop per sibling before it counts as failed; cost multiplies iterations × N, needs its own budget story.
- Not in phase boundary: FAN-03 quorum config, FAN-04 runner-up salvage, FAN-05 bracket math, the sounding classifier/judge-subagent/ML tiers, OBS-06 Phoenix provenance queries (Phase 62), pod-kill/short-circuit machinery (OVR-01, Phase 62).
</user_constraints>

<phase_requirements>
## Phase Requirements

| ID | Description | Research Support |
|----|-------------|------------------|
| FAN-01 | A shared N-way fan-out + reduce primitive exists — one logical node dispatches N sibling Jobs with a reduce/aggregation step, generalizing the existing `ChildCount` succession-gating; waves stay derived, no runtime DAG mutation; the MIG-04 shadow-pair is its degenerate N=2 consumer. | §Architecture Patterns "Materialize-then-rederive for tidepools"; §Code Touchpoints #1–#3 (ChildCount generalization, depgraph/computeGlobalIndegree, MaterializeChildCRDs); §Common Pitfalls 1–3 (Succeeded-only satisfaction, branch-integration losers-included, BoundaryDetected all-Succeeded requirement). |
| FAN-02 | Cost/OOM rails land in the SAME phase as the first fan-out shape — per-shape `maxShape` bounds + a per-wave aggregate cap + reservation accounting for every fanned Job, proven under load on kind (run-2b OOM precedent) before any second shape ships. | §Code Touchpoints #3–#4 (ReservationStore whole-shape reservation, checkDispatchHolds hold-site precedent, config chain precedent); §Common Pitfalls (etcd size, requeue storms); §Environment Availability (constrained-VM kind recipe); §Code Examples (UnsupportedVendor benign-park pattern, ConfigMapPlannerConcurrency kind precedent for the ceiling-load live proof). |
</phase_requirements>

## Summary

Phase 56 is a pure internal-mechanism build: no new external library, no new CRD Kind, no new npm/pip/cargo package. Everything the phase needs already has a structural precedent somewhere in this codebase — the work is disciplined generalization, not invention. Three existing subsystems collide at this phase's center: (1) the `ChildCount`-gated succession pattern uniform across all four planner-tier reconcilers (`milestone_controller.go`, `phase_controller.go`, `plan_controller.go`), which D-03 generalizes from "count children" to "reduce CR terminal"; (2) the Phase 24/25 global execution DAG resolver (`internal/controller/depgraph.go` + `task_controller.go`'s `computeGlobalIndegree`), which today satisfies a `dependsOn` edge ONLY when the predecessor's `Status.Phase == Succeeded` — this is the single most important divergence point, because D-08's "all-terminal + minSuccess" edge class cannot reuse this function verbatim without breaking the sacred wave-boundary contract for every other consumer; and (3) the reservation/budget accounting in `internal/budget/reservation.go`, which today reserves per-task-UID one at a time and has no concept of an atomic multi-Job group reservation.

Two pre-existing mechanisms turn out to be closer to "done" than the phase description suggests. First, branch-per-sibling git isolation (D-07) is **already fully implemented** at the Task level — every Task commits to its own branch (`pkg/git.TaskBranchName(taskUID)` → `tide/wt-<taskUID>`) via `AddWorktree`, entirely independent of any fan-out work. The genuinely new piece is the opposite: today's cumulative wave-boundary integration (`succeededTaskBranches` in `internal/controller/git_writer.go`) merges **every** Succeeded task's branch into the run branch unconditionally — for a tidepool this would merge every sibling's branch (losers included), directly violating D-07's "only the winner's ref integrates." This requires a new exclusion filter, not new branch-creation machinery. Second, the "benign PARK with a loud condition" behavior D-10 specifies for config-declared over-rail shapes has an exact, recent, line-for-line precedent: Phase 54's `unsupported_vendor.go` (`vendorGateCheck`) — same shape, same idempotent set/clear/event/30s-requeue contract, ready to be copied.

**Primary recommendation:** Do not reuse `computeGlobalIndegree`/`buildScopeResolver` for the reduce→siblings edge. Introduce a structurally separate readiness path (new label-driven tidepool membership, a distinct `TidepoolSpec`/`ReduceSpec` field pair, and a new `computeTidepoolReadiness`-style function) that lives alongside — never inside — the existing Succeeded-only DependsOn walk, and mark the reduce CR `Failed` directly (through the existing `LevelPhaseFailed` stamp, which then naturally denies `BoundaryDetected`/`gates.BoundaryDetected` at the parent, exactly mirroring how an ordinary Task failure today prevents Plan succession with zero extra code).

## Architectural Responsibility Map

| Capability | Primary Tier | Secondary Tier | Rationale |
|------------|-------------|----------------|-----------|
| Sibling materialization (N same-Kind CRs) | API / Backend (K8s controller) | — | `MaterializeChildCRDs`/`reporter.MaterializeChildCRDs` already server-side-creates child CRDs; the tidepool block is additive data on the same path. |
| Wave placement of siblings + reduce | API / Backend (`pkg/dag.ComputeWaves`) | — | Pure structural Kahn layering — reduce's `dependsOn` = all N siblings places it one layer later automatically; no new algorithm. |
| Fan-out group readiness (all-terminal + minSuccess) | API / Backend (new controller logic) | — | Must NOT reuse `computeGlobalIndegree` (Succeeded-only semantics) — a structurally distinct check consulted only for reduce CRs. |
| Cost/OOM rails (maxShape, aggregate cap, reservation) | API / Backend (controller + in-process store) | Database/Storage (none — reservations are explicitly never persisted, PERSIST-02) | Extends `budget.ReservationStore` and the `checkDispatchHolds` hold-site list; the pool semaphore (`internal/pool`) is untouched and orthogonal. |
| Shape/rails config resolution | API / Backend (dispatch_helpers.go resolvers) | CDN/Static (chart values.yaml) | Mirrors `ResolveProvider`/`ResolveLoopPolicy`'s three-tier precedence chain (authored CR → Project spec → chart default). |
| Planner ceiling awareness + fan-out emission | Backend (planner subagent process, orchestrator-rendered template) | — | Templates render orchestrator-side (Go `text/template`), never Python — same doctrine as the read-only verifier. |
| Branch-per-sibling git isolation | Backend (executor pod + git-writer Jobs) | — | Sibling commit path already exists (`AddWorktree`/`TaskBranchName`); only the SELECTIVE-merge-at-integration piece is new. |
| Dashboard tidepool badge/hull | Browser / Client (React Flow) | API / Backend (dashboard read-only Go handler) | `GlobalExecutionDAGView.tsx` + `cmd/dashboard/api/execution_dag.go` — additive fields on the existing task-card JSON shape. |

## Standard Stack

No new external packages this phase. Every mechanism (K8s CRD fields, controller-runtime reconcile logic, Go `text/template` planner prompts, React Flow dashboard components) reuses libraries already pinned in `research/STACK.md` and `charts/tide/values.yaml`. See `## Package Legitimacy Audit` below — it is explicitly empty.

### Core (existing, reused)
| Library | Version | Purpose | Why Standard |
|---------|---------|---------|--------------|
| sigs.k8s.io/controller-runtime | v0.24.x (pinned repo-wide) | Reconciler framework the new tidepool readiness/reservation logic lives inside | Already the whole codebase's controller substrate |
| stdlib `text/template` | Go 1.26 stdlib | Planner template ceiling-injection + optional fan-out emission block | Matches the existing compiled-in `.tmpl` doctrine (CLAUDE.md "Don't vendor GSD Markdown") |
| @xyflow/react | v12 (pinned) | Dashboard tidepool hull/badge rendering | Already renders `GlobalExecutionDAGView`'s wave bands via the identical `ViewportPortal` pattern |

### Supporting
| Library | Version | Purpose | When to Use |
|---------|---------|---------|-------------|
| k8s.io/apimachinery `meta.SetStatusCondition` | pinned via controller-runtime | Tidepool/rail condition set/clear (park, hold) | Every new condition (e.g. `TidepoolShapeParked`, `TidepoolWaveCapHeld`) follows the existing `budget_blocked.go`/`unsupported_vendor.go` idiom |

### Alternatives Considered
| Instead of | Could Use | Tradeoff |
|------------|-----------|----------|
| Reusing `computeGlobalIndegree` for the reduce edge | A brand-new `TidepoolResolver` type parallel to `scopeResolver` | The existing resolver's Succeeded-only satisfaction is load-bearing for every OTHER edge in the DAG; bending it to also accept "terminal" would silently change semantics for ordinary dependents. A parallel, narrowly-scoped function is safer and is what D-08's own text implies ("Ordinary dependsOn edges keep the sacred wave-boundary contract untouched"). |
| A new CRD Kind for "TidepoolGroup" | Label/field on existing same-Kind CRs (D-02, locked) | Locked by CONTEXT.md — a new Kind would be runtime DAG mutation in spirit even if technically additive; the whole point of D-02/D-03 is zero new Kinds. |

**Installation:** None — no new dependency to add to `go.mod`, `package.json`, or the chart's image references.

**Version verification:** N/A — no new package versions to verify.

## Package Legitimacy Audit

No external packages are introduced by this phase. The Package Legitimacy Gate protocol was reviewed against the phase's touchpoints (controller Go code, CRD schema, Go templates, React/TypeScript dashboard component) and none require a new dependency — every mechanism composes existing, already-vetted libraries pinned in `go.mod`/`package.json`.

**Packages removed due to slopcheck [SLOP] verdict:** none (no packages evaluated — none proposed).
**Packages flagged as suspicious [SUS]:** none.

## Architecture Patterns

### System Architecture Diagram

```
Planner dispatch (Plan-level, e.g.)
        │
        │  EnvelopeOut.ChildCRDs[] (existing seam, pkg/dispatch/childcrd.go)
        │  + optional NEW fan-out block per child (D-01)
        ▼
MaterializeChildCRDs (internal/reporter/materialize.go)
        │  1. Kind allowlist check (unchanged)
        │  2. NEW: maxShape rail check per fan-out block
        │       ├─ over rail, planner-emitted  → REJECT, synthesize Finding,
        │       │                                 route through plan-check
        │       │                                 re-plan loop (D-10 leg 1)
        │       └─ over rail, config-declared  → PARK with condition+event
        │                                         (D-10 leg 2, mirrors
        │                                         UnsupportedVendor D-06)
        │  3. Create N sibling CRs (same Kind) + 1 reduce CR, all same Kind,
        │     reduce.dependsOn = [sibling1 ... siblingN]  (D-02, D-03)
        │  4. Stamp tidepool group-ID + sibling-index labels (D-02)
        ▼
pkg/dag.ComputeWaves (UNCHANGED — pure structural Kahn layering)
        │  siblings land in wave W; reduce lands in wave W+1 (dependsOn edges)
        ▼
Dispatch admission (TaskReconciler / equivalent for the fanned level)
        │  Existing holds first: checkDispatchHolds (BillingHalt → FailureHalt
        │  → VerifyHalt → BudgetBlocked → ImportPending)
        │  NEW: per-wave aggregate cap check (D-12) — HOLD whole group if
        │       breached (mirrors checkDispatchHolds shape, new hold type)
        │  NEW: whole-shape reservation (D-13) — atomic N×estimate + reduce
        │       reserved at materialization, refused before any spend
        ▼
N sibling Jobs dispatch in parallel (existing per-Task dispatch, unchanged)
        │  Each commits to its OWN branch: pkg/git.TaskBranchName(taskUID)
        │  (ALREADY EXISTS — AddWorktree, unrelated to fan-out)
        ▼
NEW: Tidepool readiness check (structurally separate from
     computeGlobalIndegree — D-08's distinct edge class)
        │  ALL siblings terminal (Succeeded OR Failed)?
        │    NO  → not ready, requeue (ordinary wave-wait)
        │    YES → count successes
        │           successes >= minSuccess?
        │             YES → reduce CR becomes dispatch-ready
        │             NO  → reduce CR marked Failed directly (no dispatch);
        │                   parent succession naturally denied via
        │                   gates.BoundaryDetected (D-08/D-09 — mirrors
        │                   today's ordinary-task-failure-blocks-Plan-
        │                   succession behavior with ZERO new code)
        ▼
Reduce CR dispatch (only on ready path)
        │  Deterministic strategy (quorum/dominance/collect, D-04 class 1):
        │    controller computes verdict in-process from sibling envelopes/
        │    verdicts — reduce CR completes WITHOUT a Job (D-04)
        │  LLM strategy (merge/judge, D-04 class 2):
        │    normal subagent Job dispatch through existing envelope seam
        │    (EnvelopeIn/EnvelopeOut, pkg/dispatch.Subagent) — reads
        │    sibling refs (D-06), never blobs
        ▼
NEW: Winner-only branch integration (D-07)
        │  Existing succeededTaskBranches() is UNCONDITIONAL — includes
        │  every Succeeded sibling's branch (losers included). Must be
        │  filtered: only the reduce-selected winner's branch (or the
        │  reduce CR's OWN consolidated branch) enters the cumulative
        │  set consumed by IntegrateTaskBranches at the wave boundary.
        ▼
Existing wave-boundary integration (reconcileWaveBoundary, UNCHANGED
     structurally — just fed a filtered branch list)
        ▼
Parent succession (ChildCount-gated, generalized per D-03): parent gates
     on the reduce CR's terminal Status.Phase, exactly as it gates on any
     other child today (gates.BoundaryDetected requires ALL children
     Succeeded — the reduce CR IS one of those children now).
```

### Recommended Project Structure

No new top-level packages. Additive files inside existing packages, following the codebase's one-concern-per-file convention (mirrors `budget_blocked.go`, `unsupported_vendor.go`, `failure_halt.go` as siblings in `internal/controller/`):

```
api/v1alpha3/
├── shared_types.go       # + TidepoolSpec, ReduceSpec, tidepool condition/reason consts (additive, no version bump)
├── task_types.go         # + Tidepool *TidepoolSpec field on TaskSpec (or shared_types embed reused by Plan/Phase/etc if the fanned Kind varies)
internal/controller/
├── tidepool.go           # NEW — group readiness check (all-terminal+minSuccess), parallel to failure_halt.go's shape, never imports/mutates computeGlobalIndegree
├── tidepool_rails.go     # NEW — maxShape/aggregate-cap gate + reservation, mirrors budget_blocked.go/unsupported_vendor.go shape
internal/budget/
├── reservation.go        # + group-reservation helpers (whole-shape atomic reserve/settle/refund), additive methods on ReservationStore
internal/reporter/
├── materialize.go        # + tidepool fan-out block parsing/validation before MaterializeChildCRDs' existing Kind-allowlist loop
internal/controller/
├── git_writer.go          # succeededTaskBranches() gains a tidepool-non-winner exclusion filter
internal/subagent/common/templates/
├── plan_planner.tmpl      # (or whichever level(s) fan out) + ceiling injection + optional fan-out emission directive
dashboard/web/src/components/
├── GlobalExecutionDAGView.tsx  # + tidepool hull/badge rendering, mirrors computeBands/WaveBackground
cmd/dashboard/api/
├── execution_dag.go       # + tidepool group fields on planTaskCard JSON
charts/tide/
├── values.yaml             # + fanout: {defaults: {maxShape, aggregateCap}, levels: {...}} block, mirrors subagent:/verify: shape
cmd/manager/
├── env.go                  # + TIDE_FANOUT_MAXSHAPE_* / TIDE_FANOUT_AGGREGATE_CAP env resolution, mirrors resolvePerLevelModels
```

### Pattern 1: Materialize-then-rederive for tidepools (extends the existing pattern)
**What:** Siblings + reduce are created via the EXISTING `MaterializeChildCRDs` path (same Kind allowlist, same idempotent `AlreadyExists`-is-success semantics, same parent-ref stamping). `pkg/dag.ComputeWaves` is called EVERY reconcile exactly as today — no caching, no special-casing for tidepool nodes. The reduce CR's `dependsOn` list simply contains N names instead of 1.
**When to use:** Every tidepool materialization, whether planner-emitted or config-declared/controller-initiated (Phase 57 shadow-pair, literal N=2).
**Example:**
```go
// Source: pkg/dag/kahn.go:46 (unmodified — this is why the pattern is free)
// ComputeWaves treats a reduce CR with 3 DependsOn entries no differently
// than an ordinary Task with 3 DependsOn entries — indegree=3, resolves to
// wave W+1 once all three predecessors are counted as members of wave W.
layers, err := dag.ComputeWaves(nodes, edges)
```

### Pattern 2: Distinct edge-class readiness check, NEVER folded into computeGlobalIndegree
**What:** `computeGlobalIndegree` (`internal/controller/task_controller.go:2014`) is the dispatch-readiness authority for ORDINARY `dependsOn` edges, and its satisfaction rule is `statusByName[member] != tideprojectv1alpha3.LevelPhaseSucceeded → indegree++` — i.e. a Failed predecessor is PERMANENTLY unsatisfied (by design: this is what makes "dependents in later waves never dispatch" true after a failure). The reduce CR's group-readiness rule is different on purpose (all-terminal, not all-Succeeded) — reusing the same function would either (a) make ordinary dependents wrongly treat a Failed predecessor as satisfied, or (b) require a per-edge type tag threaded through the entire `buildGlobalEdges`/`scopeResolver` machinery for one new caller. Keep them structurally separate.
**When to use:** Any reduce CR's dispatch-readiness check.
**Example:**
```go
// NEW function shape (not yet in codebase) — sibling to computeGlobalIndegree,
// consulted ONLY when task.Spec.Tidepool.Reduce != nil:
func (r *TaskReconciler) computeTidepoolReadiness(siblings []tideprojectv1alpha3.Task, minSuccess int) (ready bool, groupFailed bool) {
	terminal, succeeded := 0, 0
	for _, s := range siblings {
		switch s.Status.Phase {
		case tideprojectv1alpha3.LevelPhaseSucceeded:
			terminal++
			succeeded++
		case tideprojectv1alpha3.LevelPhaseFailed:
			terminal++
		}
	}
	if terminal < len(siblings) {
		return false, false // not all terminal yet — ordinary requeue
	}
	return succeeded >= minSuccess, succeeded < minSuccess
}
```

### Pattern 3: Group failure rides the EXISTING Failed-blocks-succession behavior (no new propagation code)
**What:** There is no explicit "mark Plan Failed because a Task failed" code path in this codebase today — `gates.BoundaryDetected` (`internal/gates/boundary.go:66`) simply never returns `true` while any child's `Status.Phase != Succeeded`, so a Plan with one Failed Task just never reaches `patchPlanSucceeded`. This is the ENTIRE mechanism behind "dependents in later waves never dispatch" and it requires zero new code for D-08's "below threshold → the group fails → the parent node fails normally": stamp the reduce CR `Status.Phase = LevelPhaseFailed` (exactly like any ordinary Task failure) when `groupFailed` is true, and the parent's existing `gates.BoundaryDetected(ctx, r.Client, plan, "Task")` call already denies succession forever, matching today's behavior for a genuine task failure byte-for-byte.
**When to use:** The reduce CR's dispatch-gate hook, the moment `computeTidepoolReadiness` returns `groupFailed=true`.
**Anti-pattern to avoid:** Inventing a NEW "group failure propagates specially to the parent" mechanism — there is nothing to build; the existing all-Succeeded boundary check already does this for free.

### Pattern 4: Config-breach benign PARK — copy `unsupported_vendor.go` verbatim in shape
**What:** D-10's "config-declared shape over the rails → benign PARK with a loud condition + event... never silent, never sticky-Failed" is EXACTLY Phase 54's `vendorGateCheck` shape: idempotent `set.../clear...Condition` helpers operating on a `*[]metav1.Condition` pointer, a `parked bool` return that short-circuits before any Job/envelope is built, a `30 * time.Second` requeue, and a `record.EventRecorder` Warning event (nil-safe).
**When to use:** The rails gate for config-declared (not planner-emitted) shapes.
**Example:**
```go
// Source: internal/controller/unsupported_vendor.go:132-167 (copy this shape verbatim,
// substituting the condition Type/Reason and the maxShape/aggregate-cap check)
func vendorGateCheck(ctx context.Context, c client.Client, recorder record.EventRecorder,
	obj client.Object, conditions *[]metav1.Condition, vendor, level string,
) (parked bool, res ctrl.Result, err error) {
	if !vendorGate(vendor) {
		// ... stamp condition, patch, emit Warning event, return parked=true, RequeueAfter 30s
	}
	// ... clear stale condition if present, return parked=false
}
```

### Pattern 5: Whole-shape atomic reservation extends ReservationStore, doesn't replace it
**What:** `budget.ReservationStore` (`internal/budget/reservation.go`) is a `sync.Map` keyed by task UID, one `Reserve(taskUID, cents)` call per dispatch. D-13's "reserve N × estimate + reduce in one atomic reservation" needs a NEW entry point that reserves all N+1 slots in a single call (before any sibling Job exists), keyed however is cleanest (e.g. one call per sibling UID plus one for the reduce UID, all performed in the SAME materialization reconcile before any Job dispatches — "atomic" here means "no intervening reconcile can observe a partial reservation," which a single Go function body already guarantees given the in-process `sync.Map`). Settle/refund per sibling as it completes (existing `Settle`/`Release` per-UID calls, unchanged); refund the residual (reduce's own headroom, if the deterministic strategy never dispatches a Job) at group close.
**When to use:** Tidepool group materialization (reserve) and each sibling/reduce completion (settle/release).
**Example:**
```go
// Source: internal/budget/reservation.go:79 (existing, per-UID) — call once per
// sibling UID + once for the reduce UID, ALL in the same materialization pass,
// before HasHeadroom is re-checked for the NEXT dispatch (this IS the atomicity):
for _, siblingUID := range siblingUIDs {
	reservations.Reserve(siblingUID, perSiblingEstimateCents)
}
reservations.Reserve(reduceUID, reduceEstimateCents) // 0 for deterministic strategy
```

### Anti-Patterns to Avoid
- **Bending `computeGlobalIndegree` to accept "terminal" instead of "Succeeded":** breaks the wave-boundary contract for every ordinary dependent in the system. Keep the reduce-readiness check structurally separate (Pattern 2).
- **Clamping N to the ceiling anywhere in the controller:** explicitly rejected by D-10 ("clamping will prevent a plan from being implemented"). Reject/park/hold only — never silently rewrite the planner-authored shape.
- **Merging every sibling's branch at the wave boundary without a winner filter:** `succeededTaskBranches` (`internal/controller/git_writer.go:54`) is unconditional today — extending it without a tidepool-exclusion label directly contradicts D-07.
- **A new CRD Kind for the tidepool group:** locked out by D-02; siblings/reduce are same-Kind CRs with additive fields/labels only.
- **Following `sounding-dynamic-orchestration-design.md`'s "clamp to maxShape/maxDepth, write-once" language (line 144 of that note):** that note is precedent-only (per STATE.md and CONTEXT.md's canonical_refs) and its clamp posture is EXACTLY what D-10 overrides. Do not carry that phrase's semantics forward.

## Don't Hand-Roll

| Problem | Don't Build | Use Instead | Why |
|---------|-------------|-------------|-----|
| Wave placement of siblings + reduce | A custom "fan-out scheduler" or sub-DAG engine | `pkg/dag.ComputeWaves` (unmodified) fed the reduce's ordinary `dependsOn` list | Already O(V+E), already re-derived every reconcile, already proven — this is precisely why D-03 calls the reduce "one more DAG node" |
| Child-CRD creation, idempotency, owner-ref, project-label stamping | A parallel materialization path for tidepool members | `MaterializeChildCRDs`/`reporter.MaterializeChildCRDs` (extend with a pre-check, don't fork) | Handles `AlreadyExists`-is-success, parent-ref stamping (defect #17 fix), project-label stamping, and the Kind allowlist (T-308 mitigation) already |
| Per-sibling git isolation | A new git-branching scheme for "fan-out siblings" | `pkg/git.TaskBranchName(taskUID)` + `AddWorktree` (already runs for every Task) | D-07 itself says this "matches the two-tier git model" — it is not new machinery, only the selective-merge-at-integration step is |
| Config-breach benign park | A new condition-lifecycle abstraction | `unsupported_vendor.go`'s exact set/clear/idempotent/event shape | Byte-for-byte precedent from the SAME milestone's Phase 54, reviewed and shipped |
| Reservation headroom checks | A second, independent budget ledger for tidepools | `budget.ReservationStore` (extend with group-reserve helpers) | `internal/systemloop/eval_budget.go`'s explicit doctrine (T-55-21: "the two pools must never commingle") shows the cost of a parallel ledger; tidepool reservations must stay in the ONE production `ReservationStore`, never a second pool |

**Key insight:** Every "new" mechanism this phase needs has an existing sibling mechanism in the codebase built for a structurally identical problem (materialize-then-rederive, benign-park, per-UID reservation, per-Task git branch). The engineering risk is not "how do we build fan-out" — it's "which existing function must NOT be touched because its current, narrower semantics are load-bearing for the rest of the system" (`computeGlobalIndegree` and `succeededTaskBranches` are the two concrete examples found in this research).

## Common Pitfalls

### Pitfall 1: `computeGlobalIndegree`'s Succeeded-only satisfaction silently breaks D-08 if reused
**What goes wrong:** If the reduce CR's `dependsOn` list is fed through the existing `computeGlobalIndegree`/`buildScopeResolver` path unmodified, a Failed sibling makes that dependency PERMANENTLY unsatisfied (line `statusByName[member] != tideprojectv1alpha3.LevelPhaseSucceeded → indegree++`, `internal/controller/task_controller.go:2044`). The reduce would then never dispatch even when `minSuccess` is comfortably met by the other siblings.
**Why it happens:** `computeGlobalIndegree` was built (Phase 24/25) for the ordinary wave-boundary contract, where a Failed predecessor MUST permanently block a true dependent — that is the intended, tested behavior for 100% of today's callers.
**How to avoid:** Introduce the separate, tidepool-specific readiness function (Pattern 2 above); never route reduce-CR readiness through `computeGlobalIndegree`.
**Warning signs:** A reduce CR that never dispatches despite `minSuccess` siblings having Succeeded, and a requeue loop that never converges — this is the signature of "reused the wrong resolver."

### Pitfall 2: `succeededTaskBranches` merges losers unless explicitly filtered
**What goes wrong:** `internal/controller/git_writer.go:54` lists EVERY Task project-wide with `Status.Phase == Succeeded` (filtered only by not-wave-paused) and returns `pkg git.TaskBranchName(t.UID)` for every one. `reconcileWaveBoundary` feeds this list unconditionally into `triggerWaveIntegrationJob`/`IntegrateTaskBranches`. Without a new filter, EVERY sibling that happened to Succeed (not just the reduce's chosen winner) gets merged into the run branch — directly violating D-07.
**Why it happens:** This function predates fan-out entirely (Phase 34) and was correct for its single assumption: every Succeeded Task's work belongs in the run branch. Tidepool siblings break that assumption for the first time (losers' work is deliberately NOT meant to land).
**How to avoid:** Stamp a label on non-winning sibling Tasks once the reduce step resolves (or, simpler, EXCLUDE all tidepool-sibling Tasks from `succeededTaskBranches` by default and have the reduce CR's OWN branch carry the winner's integrated changes — the reduce CR becomes the thing that merges into the run branch, not the raw siblings). Either design closes the gap; picking one is a Claude's-Discretion item this phase but MUST be resolved before D-14's billable live-proof, or the proof will silently integrate loser branches.
**Warning signs:** The billable live-proof's git log shows more than one sibling's commits merged into the fixture repo's default branch.

### Pitfall 3: `BoundaryDetected`'s "matched > 0" childless guard interacts with `ChildCount` timing for tidepools
**What goes wrong:** `gates.BoundaryDetected` (`internal/gates/boundary.go:58`) deliberately returns `(false, nil)` — never `true` — on an empty child set, to prevent a vacuous "no children yet" boundary from firing prematurely. The existing `ChildCount`-gated succession (`plan_controller.go:933-961`) already handles the "materializing" race for ordinary children via `observed < expected → requeue`. A tidepool materialization batch (N siblings + 1 reduce, created together) must be observed atomically by this same counting logic, or a reconcile that lands between "3 of 5 siblings created" and "5 of 5 + reduce created" could misfire.
**Why it happens:** `MaterializeChildCRDs` iterates and `Create`s children one at a time in a loop (`internal/reporter/materialize.go:215-303`) — a crash or requeue mid-loop leaves a partial batch visible to any concurrent reconcile.
**How to avoid:** Reuse the EXISTING `expected := out.ChildCount; observed := r.countChildTasks(...); if observed < expected { requeue }` pattern unchanged — it already tolerates partial materialization for planner children; a tidepool's N+1 children are just a larger `ChildCount` value. No new mechanism needed here, but explicitly verify (in a Wave-0 test) that `ChildCount` for a tidepool-bearing planner envelope counts ALL of (siblings + reduce), not just the logical "1 fan-out node" the planner conceptually authored.
**Warning signs:** A Plan flickering between `Running` and premature `Succeeded` during tidepool materialization under concurrent reconciles.

### Pitfall 4: etcd size budget for N siblings sharing a `SharedContext` blob
**What goes wrong:** `MaterializeChildCRDs` already enforces `maxSharedContextBytes = 64 * 1024` (`internal/reporter/materialize.go:54`) per child, specifically because a wave-scoped blob gets "stamped onto N sibling child CRDs" (the comment already anticipates this). A tidepool with a wide N (say 8-16) multiplies this per-object cost by N — still individually bounded, but the AGGREGATE etcd write volume for one tidepool materialization batch is N× a single child's, on top of whatever the per-shape `maxShape` rail already caps.
**Why it happens:** etcd's real limit is ~1.5 MiB PER OBJECT, not per-batch, so this is not a hard ceiling violation — but a wide, frequent-reconcile tidepool (e.g. under `RequeueAfter: 5s` polling) is real write amplification the existing single-child comment did not anticipate at fan-out scale.
**How to avoid:** No code change required if `maxShape` stays in the single-digit-to-low-double-digit range (as the sounding note's cost table implies for realistic shapes) — but flag this explicitly in the ceiling-load kind proof (D-14.1) so the aggregate etcd write rate is OBSERVED, not assumed safe.
**Warning signs:** kind apiserver CPU/memory climbing disproportionately during the ceiling-load live-proof relative to the same N ordinary (non-fan-out) Tasks.

### Pitfall 5: Requeue storms from `globalDependentsMapper`'s Task watch during wide fan-out materialization
**What goes wrong:** `task_controller.go`'s `globalDependentsMapper` (line 3272) re-enqueues every dependent Task project-wide on any Task status change. A tidepool materializing N siblings at once, each of which triggers a status-condition patch on create, can produce N× the reconcile fan-out this watch already causes for an ordinary single-Task creation — worth checking against the WR-05 "low-frequency safety resync" note in `wave_controller.go:213` and the existing `co_occurring_holds_test.go`/`dispatch_concurrency_cap_test.go` coverage.
**Why it happens:** The watch predicate is Task-kind-wide by design (DISP-01 cross-plan readiness); it has no fan-out-aware batching.
**How to avoid:** No new mechanism is strictly required (the existing predicate already exists and is tested for ordinary multi-Task waves), but the ceiling-load live-proof (D-14.1) IS the correct place to observe reconcile-loop request volume under a wide tidepool, given this is exactly the class of problem dogfood run-2b's OOM traces from (per STATE.md's "Cost/concurrency is the biggest multiplier yet" note).
**Warning signs:** Reconcile queue depth or manager CPU climbing non-linearly with N during the kind ceiling-load proof.

### Pitfall 6: `make manifests` zero-diff discipline for additive CRD fields
**What goes wrong:** Adding `TidepoolSpec`/`ReduceSpec` fields to `api/v1alpha3` types requires running `controller-gen` (`make manifests`) to regenerate `config/crd/bases/*.yaml` and the Helm chart's CRD templates; a hand-edited CRD YAML without a matching Go-struct change (or vice versa) is the exact class of defect `verify-dashboard-freshness`-style gates exist to catch, just for CRDs instead of the dashboard SPA.
**Why it happens:** `zz_generated.deepcopy.go` and the CRD OpenAPI schema are both generated artifacts; a manual field addition without regeneration compiles but produces a stale/incorrect CRD schema at `helm install` time.
**How to avoid:** Always run `make manifests generate` after any `api/v1alpha3` struct change, and diff the result into the same commit — never a follow-up commit (mirrors the "chart-first" and "zero-diff" disciplines already documented in CLAUDE.md).
**Warning signs:** `git status` showing `config/crd/bases/` or `charts/tide/crds/` as modified AFTER a claimed-complete task — the regeneration step was skipped.

### Pitfall 7: ci.yaml-only gates never run inside GSD phase verification (standing v1.0.8/v1.0.9 lesson)
**What goes wrong:** Per STATE.md's carried lesson, GSD phase verification has historically never invoked `make lint`, `make verify-dashboard-freshness`, or the kind `examples_image_pin_test.go`-style pin tests — these only run in `ci.yaml` at PR time, so defects introduced by this phase (e.g. a dashboard component that renders in dev but fails the frozen-embed freshness check, or a new Go file that fails `golangci-lint`'s gosec/errcheck/staticcheck set) surface only at release pre-flight, not phase verification.
**Why it happens:** The GSD verifier template set was not originally scoped to invoke `ci.yaml`'s Make targets explicitly.
**How to avoid:** Per CONTEXT.md's Claude's Discretion item, explicitly wire `make lint`, `make verify-dashboard-freshness`, and the relevant kind pin test(s) into this phase's own verification steps — do not defer to release pre-flight.
**Warning signs:** A phase VERIFICATION.md that only runs `make test-int`/Ginkgo and never touches `make lint` or the dashboard freshness gate.

### Pitfall 8: `HasHeadroom`'s "permissive when no cap configured" default vs. D-13's "refuse before any spend"
**What goes wrong:** `budget.ReservationStore.HasHeadroom` (`internal/budget/reservation.go:155`) returns `true` (permissive) when NO budget cap is configured on the Project at all — matching today's "unlimited by default" production posture. If a tidepool's whole-shape reservation call is gated purely by `HasHeadroom`, a Project with no budget cap configured would let an arbitrarily wide (but under-`maxShape`) tidepool reserve without ever being refused, which is fine per D-13 (rails are about the SHAPE ceiling, not budget) — but conflating "no headroom" (budget) with "over maxShape" (rail) in one check would misattribute a park's cause. Keep the two checks (maxShape/aggregate-cap rail vs. budget headroom) as clearly DISTINCT gates with distinct condition Reasons, mirroring how `checkBudgetBlocked` and `checkFailureHalt` are already two separate, independently-diagnosable holds in `checkDispatchHolds`.
**Why it happens:** Both checks return a similar "not enough X" shape, tempting a combined implementation.
**How to avoid:** Two distinct condition types/reasons (e.g. `TidepoolShapeParked`/`TidepoolWaveCapHeld` for rails vs. the existing `BudgetBlocked` for spend) — never one combined "tidepool blocked" condition that hides which rail actually tripped.
**Warning signs:** An operator unable to tell from `kubectl describe` whether a stuck tidepool is a shape-ceiling issue or a budget issue.

## Code Examples

Verified patterns from this codebase (all HIGH confidence — read directly, line numbers current as of 2026-07-23):

### ChildCount-gated succession (the pattern D-03 generalizes)
```go
// Source: internal/controller/plan_controller.go:933-961
// Plan 09-08 Defect B fix: uniform ChildCount-gated succession replaces the
// prior reporterSpawned early-return. Gate:
//   expected == 0            → clear Running immediately (genuine leaf: no Tasks)
//   observed < expected      → requeue 5s (reporter still materializing Tasks)
//   observed >= expected     → clear Running, let Wave path take over
if envReadOK {
	expected := out.ChildCount
	if expected > 0 {
		observed := r.countChildTasks(ctx, plan)
		if observed < expected {
			return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
		}
	}
}
```

### BoundaryDetected — the all-Succeeded succession gate every parent already uses
```go
// Source: internal/gates/boundary.go:66-150 (excerpted, Task case)
// Childless contract: returns (false, nil) when the filtered child set is
// empty — a vacuous boundary is NOT a real boundary.
for i := range list.Items {
	child := &list.Items[i]
	if !metav1.IsControlledBy(child, parent) {
		continue
	}
	matched++
	if child.Status.Phase != phaseSucceeded {
		return false, nil
	}
}
return matched > 0, nil
```

### The existing per-Task branch (D-07's "already exists" mechanism)
```go
// Source: pkg/git/worktree.go:30-32
func TaskBranchName(taskUID string) string {
	return "tide/wt-" + taskUID
}
```

### Cumulative wave-boundary branch integration (the function D-07 requires filtering)
```go
// Source: internal/controller/git_writer.go:54-85
// Unconditional today: every project-wide Succeeded Task's branch is included.
for i := range tasks.Items {
	t := &tasks.Items[i]
	if t.Status.Phase != tideprojectv1alpha3.LevelPhaseSucceeded || pausedPlans[t.Spec.PlanRef] {
		continue
	}
	branches = append(branches, pkggit.TaskBranchName(string(t.UID)))
}
```

### Precedence-chain resolver pattern (mirrors the shape/rails config chain to build)
```go
// Source: internal/controller/dispatch_helpers.go:417-464 (ResolveProvider, abbreviated)
// Levels.<overrideKey>.Model → Spec.Subagent.Model → helmDefaults.Models[key] → ""
func ResolveProvider(project *tideprojectv1alpha3.Project, level string, helmDefaults ProviderDefaults) pkgdispatch.ProviderSpec {
	key := levelOverrideKey(level)
	// ... walk levelCfg → project.Spec.Subagent → helmDefaults, level wins on conflict
}
```

### Benign config-breach park (copy this shape for the config-declared-over-rail leg of D-10)
```go
// Source: internal/controller/unsupported_vendor.go:132-155 (vendorGateCheck, abbreviated)
if !vendorGate(vendor) {
	// stamp condition (idempotent), Status().Patch, emit Warning event if recorder != nil
	return true, ctrl.Result{RequeueAfter: 30 * time.Second}, nil
}
// clear stale condition if present; return parked=false
```

### Whole-shape reservation building block (extend, don't replace)
```go
// Source: internal/budget/reservation.go:79-134
func (s *ReservationStore) Reserve(taskUID string, estimatedCents int64) { s.m.Store(taskUID, estimatedCents) }
func (s *ReservationStore) Settle(taskUID string)  { s.m.Delete(taskUID) }
func (s *ReservationStore) Release(taskUID string) { s.m.Delete(taskUID) }
```

### Planner template's existing repair-feedback rendering (the seam D-10's reject/retry rides)
```
{{/* Source: internal/subagent/common/templates/plan_planner.tmpl:99-103 */}}
{{- if .RepairFindings}}
A prior plan-check attempt was rejected — this is your one re-plan attempt.
Address EVERY finding below in the fresh plan, not just the first one:
{{range .RepairFindings}}  - [{{.Severity}}/{{.Confidence}}] {{.Summary}}
{{end}}{{end}}
```
This is fed by `setReplanFindingsAnnotation`/`decodeReplanFindings` (`internal/controller/plan_controller.go:1656-1696`), which today is populated ONLY from a real verifier's `out.Verdict.Findings`. D-10's planner-over-ceiling rejection is a CONTROLLER-SYNTHESIZED finding (no verifier ran) — the planner must decide whether to (a) construct a synthetic `pkgdispatch.Finding{Dimension: "fanOutShape", Severity: "blocker", Evidence: "requested N=8, ceiling=5"}` and drive it through this SAME annotation + `repairOrHaltPlan` iteration-counting path, or (b) build a narrower, dedicated rejection path that does not consume a `LoopPolicy.MaxIterations` slot. This exact question is captured in Open Questions below — it directly affects whether `repairOrHaltPlan` (`plan_controller.go:1736`) needs a new call site or a new sibling function.

## State of the Art

| Old Approach | Current Approach | When Changed | Impact |
|--------------|------------------|---------------|--------|
| 1 CRD = 1 Job, `ChildCount` gates on raw child count | `ChildCount` generalizes to "reduce CR terminal" — the reduce CR IS one of the counted children | This phase (D-03) | Parent succession logic (`plan_controller.go`, `phase_controller.go`, `milestone_controller.go`) needs ZERO changes — it already gates on "all owned children Succeeded," and the reduce CR simply becomes one more child in that set |
| `plannerConcurrency`/`executorConcurrency` as the sole pod-count rail | A second, orthogonal rail: per-wave aggregate fan-out cap (queue depth / etcd churn), independent of the pod-memory pool | Phase 32 (executorConcurrency) → this phase (D-12 adds the second rail) | Two distinct resources bounded by two distinct mechanisms — don't conflate them in one condition/config key |
| Dogfood run-2b: concurrency caps landed AFTER the OOM incident (retrofitted) | Rails land in the SAME phase as the first fan-out shape (FAN-02, never retrofitted) | This phase, by explicit milestone mandate | Directly named in STATE.md as the binding lesson driving this phase's structure |

**Deprecated/outdated:**
- The `sounding-dynamic-orchestration-design.md` note's "settles... aggregate (vote/median/highest-confidence) + **clamp to `maxShape`/`maxDepth`**, write `resolved` write-once" framing (line 144) — superseded by D-10's explicit no-clamping mandate. The note remains valid precedent for the shape-grammar VOCABULARY (generate/verify/merge archetypes) but NOT for this specific breach-behavior detail.

## Assumptions Log

| # | Claim | Section | Risk if Wrong |
|---|-------|---------|---------------|
| A1 | The reduce CR's group-failure ("below minSuccess") should be surfaced by stamping `Status.Phase = LevelPhaseFailed` directly on the reduce CR, relying on the existing `gates.BoundaryDetected` all-Succeeded check to deny parent succession — rather than inventing a new explicit "propagate group failure to parent" code path. | Architecture Patterns, Pattern 3 | If this reading of D-08/D-09 ("the parent node fails normally") is wrong and the user actually wants an EXPLICIT new Failed-transition trigger fired eagerly (rather than the current "just never succeeds" pattern that governs ordinary task failures today), the planner would need to build genuinely new failure-propagation machinery instead of reusing the existing implicit one. Recommend confirming with the user during plan-check: "does 'the parent node fails normally' mean it should ALSO reach an explicit Failed status the same way, or does it currently just never-succeed and that's acceptable?" — this is really a question about EXISTING system behavior (see Open Question 1), not a new design choice. |
| A2 | Winner-only branch integration (D-07) is best implemented by having the reduce CR itself become the thing that merges into the run branch (i.e., only the reduce CR's branch enters `succeededTaskBranches`'s candidate set, with siblings excluded by default), rather than tagging non-winning siblings with an exclusion label after the fact. | Common Pitfalls, Pitfall 2 | Both designs satisfy D-07's outcome; the first is simpler (one exclusion rule: "tidepool sibling Tasks never contribute a branch to `succeededTaskBranches`; only the reduce CR does") but requires the reduce step (even the deterministic in-controller strategy) to always produce SOME branch/ref, which may need a small git operation the deterministic class doesn't otherwise need. This is a Claude's-Discretion item per CONTEXT.md, but the specific mechanism affects whether the deterministic reduce strategy needs any git-writing capability at all — worth resolving explicitly at plan-time. |
| A3 | The per-wave aggregate cap counts sibling+reduce Jobs the same way `executorConcurrency` counts ordinary Jobs — i.e. as a live-Job count at admission time, not a static per-shape sum precomputed at materialization. | Architecture Patterns; Don't Hand-Roll | If the aggregate cap is meant to be checked ONLY once (at materialization, like the whole-shape reservation) rather than continuously (at each Job's dispatch admission), the HOLD semantics (D-10 leg 3) would need to attach to the GROUP rather than to individual Job dispatch — this changes where the new hold-check code lives (materialization-time vs. per-Job dispatch-time). |

## Open Questions

1. **Does "the parent node fails normally" (D-08/D-09) require a new explicit Failed-propagation mechanism, or does it ride the existing implicit "never reaches BoundaryDetected=true" behavior? (RESOLVED)**
   - **RESOLUTION (plan 56-06):** rides the existing implicit never-succeeds behavior — the reduce CR is stamped `Status.Phase = LevelPhaseFailed` (with `ReasonTidepoolGroupFailed` condition + Warning event for visibility) and `gates.BoundaryDetected` denies parent succession with zero new propagation code; 56-06 carries a `git diff internal/gates/`-is-empty acceptance criterion pinning this.
   - What we know: today, an ordinary Task failure under `FailureProfile: strict` does NOT explicitly mark the owning Plan `Failed` — `gates.BoundaryDetected` simply never returns `true` while any child is non-Succeeded, so the Plan stays `Running` indefinitely (dependents blocked forever via `computeGlobalIndegree`, non-dependents in later waves still dispatch). There is no grep-able "mark Plan Failed because a Task failed" code path in `plan_controller.go`/`phase_controller.go`/`milestone_controller.go` outside of the planner-false-leaf and cycle-detection cases.
   - What's unclear: whether this implicit "never succeeds" behavior is considered by the user to already satisfy "the parent node fails normally," or whether the user expects the reduce CR's group failure to surface MORE visibly/explicitly than an ordinary task failure does today (e.g. an explicit condition on the Plan itself, not just "it never reaches Succeeded").
   - Recommendation: confirm this reading explicitly during plan-check — it changes whether Phase 56 needs any NEW parent-level failure-surfacing code at all, or can rely entirely on Pattern 3 (stamp the reduce CR Failed, let the existing boundary check do the rest).

2. **Where does the reduce CR's `strategy`/`minSuccess` field live structurally — a new top-level `TidepoolSpec` on every fannable Kind, or a narrower embed only on the fanned Kind's `Spec`? (RESOLVED)**
   - **RESOLUTION (plan 56-01):** TaskSpec only — grow-per-consumer per the `loop_types.go` D-06 doctrine; Phase 57's shadow-pair and both D-14 live-proof shapes are Task-level. No tidepool fields on Plan/Phase/Milestone/Wave specs this phase.
   - What we know: D-02 says "a label/field marks tidepool membership"; D-15 says CRD surface "like `tidepool`/`tidepoolRef` fields" and `reduce.strategy`, `reduce.minSuccess` "under the tidepool block." Since siblings are same-Kind CRs (Task, Plan, Phase, or Milestone depending on which level fans out), the tidepool block likely needs to be addable to MULTIPLE `*Spec` types (at minimum `TaskSpec` for Phase 57's shadow-pair Task-level N=2 case; possibly `PlanSpec`/`PhaseSpec` for future FAN-03/04/05 consumers).
   - What's unclear: whether Phase 56 should add the tidepool block to ALL FIVE `*Spec` types now (future-proofing) or ONLY to the one Kind this phase's two live-proof strategies actually exercise (grow-per-consumer, per the D-06 doctrine already established in this milestone for `LoopPolicy`).
   - Recommendation: given the "grow per consumer, never ship a speculative superset" doctrine explicitly stated in `loop_types.go`'s own doc comments (D-06) and reinforced by CONTEXT.md's Claude's-Discretion framing, add the tidepool block ONLY to the Kind(s) the two Phase-56 live-proof strategies need (almost certainly `TaskSpec`, since Phase 57's shadow-pair is Task-level N=2 and is the very next consumer) — not to all five Kinds preemptively.

3. **Does the planner-over-ceiling REJECT (D-10 leg 1) consume a `LoopPolicy.MaxIterations` slot on the SAME counter as an ordinary plan-check REPAIRABLE verdict, or does it need its own counter? (RESOLVED)**
   - **RESOLUTION (plan 56-04):** shared counter — the synthetic `fanOutShape` blocker finding drives `setReplanFindingsAnnotation` → `repairOrHaltPlan` on the same `LoopStatus.Iteration` budget, with `onExhaustion: requireApproval` as the backstop; 56-04's envtest pins the increment-by-exactly-1 behavior. Revisit only if the live proof shows double-consumption starving real repairs.
   - What we know: `repairOrHaltPlan` (`plan_controller.go:1736`) checks `plan.Status.LoopStatus.Iteration >= policy.MaxIterations` using ONE shared iteration counter, fed today only by real verifier verdicts.
   - What's unclear: whether a controller-synthesized "fan-out shape rejected" re-plan should share that same budget (risk: a planner that both gets a real REPAIRABLE verdict AND over-requests a fan-out shape burns its ONE re-plan attempt on whichever happens first) or get an independent, additive allowance.
   - Recommendation: default to sharing the SAME counter (simplest, matches "one plan-level loop, not a parallel bespoke system" — the same principle SYS-02 states for the System loop) unless the live-proof reveals this double-consumes attempts in a way that makes the reject/retry ineffective in practice.

## Environment Availability

| Dependency | Required By | Available | Version | Fallback |
|------------|------------|-----------|---------|----------|
| Docker | kind cluster (both live-proof prongs) | not verified this session (no cluster currently up, per STATE.md) | — | Constrained-VM recipe (CLAUDE.md): delete → recreate → pre-warm a fresh kind cluster per heavy run, one heavy run at a time on the ~7.65 GiB dev VM |
| kind | Both D-14 live-proof prongs | pinned v0.31 per STACK section | v0.31 | — |
| helm | Chart install for both live-proof prongs | pinned "Helm 3" | 3.x | — |
| kubectl | Cluster observation during live proofs | assumed present (used throughout prior phases) | — | — |
| ANTHROPIC_API_KEY (real) | D-14.2 billable prong only (LLM reduce dispatch) | durably stored at `~/.tide/anthropic.key` outside the repo per MEMORY.md | — | Ceiling-load prong (D-14.1) needs NO key — stub subagent image only |
| golangci-lint | `make lint` (ci.yaml-only gate wired per Claude's Discretion) | confirmed working locally per MEMORY.md ("Local toolchain facts") — v2.11.4 | v2.11.4 | — |
| Node 22 (for `make verify-dashboard-freshness`) | Dashboard freshness gate if this phase touches `GlobalExecutionDAGView.tsx` | assumed present (chart's own multi-stage Dockerfile pins node:22-alpine) | 22 | — |

**Missing dependencies with no fallback:**
- None identified — every dependency this phase needs already has an established recipe in this codebase/session history.

**Missing dependencies with fallback:**
- No live kind cluster currently up (both `tide-test` and dogfood torn down per STATE.md) — stand up fresh per the constrained-VM recipe before either live-proof prong; this is a standard pre-phase step, not a blocking gap.

## Validation Architecture

### Test Framework
| Property | Value |
|----------|-------|
| Framework | Ginkgo v2.28 + Gomega (envtest, Layer A) + plain Go `testing` (Layer B kind, `test/integration/kind`) |
| Config file | `internal/controller/suite_test.go` (shared envtest `BeforeSuite`, single cold-start) |
| Quick run command | `go test ./internal/controller/... -run TestControllers -count=1` (envtest, fast feedback on tidepool readiness/reservation unit logic) |
| Full suite command | `make test-int` (Layer A envtest + Layer B kind — reads `MAKE_EXIT` and greps `^--- FAIL\|^FAIL\s`, per CLAUDE.md's documented pitfall: Ginkgo-green ≠ package-green when plain go-tests are bundled in) |

### Phase Requirements → Test Map
| Req ID | Behavior | Test Type | Automated Command | File Exists? |
|--------|----------|-----------|-------------------|-------------|
| FAN-01 | Sibling+reduce materialization, wave placement, ChildCount generalization | unit (envtest) | `go test ./internal/controller/... -run TestControllers` (new `tidepool_test.go` file) | ❌ Wave 0 — new test file needed |
| FAN-01 | Tidepool readiness (all-terminal + minSuccess), group-failure → reduce Failed → parent never succeeds | unit (envtest) | same as above | ❌ Wave 0 |
| FAN-01 | Winner-only branch integration | unit (envtest, `internal/controller/git_writer_test.go` extension) + Layer B kind (D-14.2 billable prong) | `go test ./internal/controller/... -run TestControllers` + `make test-int` (kind) | ❌ Wave 0 (unit) / new kind fixture |
| FAN-02 | maxShape/aggregate-cap reject/park/hold, whole-shape reservation | unit (envtest) | `go test ./internal/controller/... -run TestControllers` | ❌ Wave 0 |
| FAN-02 | Ceiling-load live proof (SC4, no OOM) | manual-only (kind, zero-spend) — justified: requires observing real pod/etcd/manager resource behavior under load, not expressible as a fast automated assertion | live kind run per D-14.1, screenshots/logs attached to VERIFICATION.md | ❌ Wave 0 — new kind test scenario/fixture |
| FAN-02 | Billable live proof (D-14.2) | manual-only (kind, real API spend) — justified: exercises real LLM reduce dispatch + branch integration end-to-end, human-approved per the standing live-billable-proof rule | live kind run per D-14.2, operator sign-off recorded | ❌ Wave 0 — new fixture repo + shape config |

### Sampling Rate
- **Per task commit:** `go test ./internal/controller/... -run TestControllers -count=1` (fast envtest feedback on tidepool logic)
- **Per wave merge:** `make test-int` (full Layer A + Layer B)
- **Phase gate:** Full suite green before `/gsd:verify-work`, PLUS both D-14 live-proof prongs attached to the phase's VERIFICATION.md (not deferred — this is a NEW loop-closing path per STATE.md's "wired but never ran" recurring-defect-class warning), PLUS `make lint` + `make verify-dashboard-freshness` + relevant kind image-pin test wired in per Claude's Discretion (Pitfall 7).

### Wave 0 Gaps
- [ ] `internal/controller/tidepool_test.go` — covers FAN-01 (materialization, readiness, ChildCount generalization)
- [ ] `internal/controller/tidepool_rails_test.go` — covers FAN-02 (maxShape reject, config-park, aggregate-cap hold, whole-shape reservation)
- [ ] `internal/controller/git_writer_test.go` extension — covers D-07 winner-only branch integration filter
- [ ] `test/integration/kind/` new fixture(s) — covers D-14.1 ceiling-load scenario (stub subagent, deterministic quorum reduce) and D-14.2 billable scenario (N=3 real generate + LLM reduce on a fixture repo)
- [ ] `api/v1alpha3/schema_test.go` extension — CEL validation coverage for the new tidepool/reduce fields (mirrors existing `dependsOn`/`VerificationSpec` XValidation test coverage)
- [ ] Dashboard: `dashboard/web/src/components/GlobalExecutionDAGView.tsx` test coverage for tidepool hull/badge rendering (mirrors existing `computeBands`/`WaveBackground` test patterns, if any exist — verify at plan-time)

## Security Domain

### Applicable ASVS Categories

| ASVS Category | Applies | Standard Control |
|---------------|---------|-----------------|
| V2 Authentication | no | No new auth surface — tidepool dispatch rides the existing per-Job HMAC-signed envelope token flow unchanged |
| V3 Session Management | no | Not applicable |
| V4 Access Control | yes | `ChildKindAllowlist` (`internal/reporter/materialize.go:64`) already gates which Kinds a planner-emitted `ChildCRDSpec` may materialize (T-308 mitigation) — the tidepool fan-out block rides the SAME allowlist check; a planner cannot use a fan-out block to materialize a non-allowlisted Kind |
| V5 Input Validation | yes | CEL (`x-kubernetes-validations`) bounds on the new `maxShape`/`minSuccess` fields at CRD admission (e.g. `minSuccess <= N`, `N >= 1`, both within `+kubebuilder:validation:Minimum`), mirroring the existing `dependsOn` self-reference CEL rule (`task_types.go:376`) and `VerificationSpec`'s immutability CEL rule (`task_types.go:90`) |
| V6 Cryptography | no | No new crypto surface — reduce-CR LLM dispatch reuses the existing HMAC-signed dispatch token / credproxy path unchanged |

### Known Threat Patterns for this stack

| Pattern | STRIDE | Standard Mitigation |
|---------|--------|---------------------|
| Planner requests an unbounded/malicious N to exhaust cluster resources (etcd churn, pod count, cost) | Denial of Service | D-10's REJECT-at-materialization (before any Job/CR is created for the over-ceiling entries) + the per-wave aggregate cap HOLD — both enforced server-side, never trusting the planner-emitted N; mirrors the existing `ChildKindAllowlist` "planner pod has zero K8s verbs" doctrine (the envelope is the ONLY channel from the subagent process into the cluster, and every value in it is validated before use) |
| A malicious/buggy planner emits a fan-out block targeting a non-allowlisted Kind to escalate beyond its sandbox | Elevation of Privilege | Existing `ChildKindAllowlist` check runs BEFORE any Create, unconditionally, for every child in the batch including fan-out-emitted ones — no new gate needed, just confirm the fan-out parsing path calls the SAME allowlist function rather than a parallel one |
| Reservation double-counting or leak across a partially-materialized tidepool batch (crash mid-`MaterializeChildCRDs` loop) | Tampering (budget integrity) | `RederiveReservations` (`internal/budget/reservation.go:195`) already rebuilds the store from live Job labels on manager restart — extend this rederivation to also recognize tidepool-group reservation labels, so a crash mid-batch does not leave phantom reserved headroom that never clears (or under-reserved headroom that lets a second tidepool overshoot budget) |
| Winner-selection bias / prompt injection influencing which sibling's branch integrates (LLM reduce strategy) | Tampering | Out of scope for THIS phase's security review depth (the underlying LLM-output-trust model is unchanged from every other subagent dispatch in this system — reduce is "a normal subagent Job dispatch through the existing envelope seam," D-04), but worth flagging for `/gsd:secure-phase` follow-up given STATE.md's standing note that no SECURITY.md exists for several recent phases |

## Sources

### Primary (HIGH confidence — direct code reads, this repository, 2026-07-23)
- `internal/controller/depgraph.go`, `task_controller.go` (computeGlobalIndegree, listProjectTasks, globalDependentsMapper) — global DAG resolver
- `internal/gates/boundary.go` (BoundaryDetected) — the all-Succeeded succession gate
- `internal/controller/plan_controller.go`, `phase_controller.go`, `milestone_controller.go` — ChildCount-gated succession, reconcileWaveBoundary, repairOrHaltPlan/setReplanFindingsAnnotation
- `internal/controller/wave_controller.go` — Wave observational roll-up (Succeeded-iff-ALL, Failed-iff-ANY)
- `pkg/dag/kahn.go` — ComputeWaves (unmodified, structural layering)
- `pkg/dispatch/childcrd.go`, `envelope.go` — ChildCRDSpec, EnvelopeOut.ChildCount, IsEnvelopeComplete
- `internal/reporter/materialize.go` — MaterializeChildCRDs, ChildKindAllowlist, maxSharedContextBytes
- `internal/controller/failure_halt.go`, `budget_blocked.go`, `unsupported_vendor.go` — the three existing hold/park condition precedents
- `internal/budget/reservation.go` — ReservationStore (Reserve/Settle/Release/HasHeadroom/RederiveReservations)
- `internal/systemloop/eval_budget.go` — the second-pool anti-commingling doctrine (T-55-21)
- `internal/pool/pool.go` — the independent pod-memory semaphore rail
- `internal/config/config.go`, `charts/tide/values.yaml`, `internal/controller/dispatch_helpers.go` (ResolveProvider, resolveVendor, levelOverrideKey, ProviderDefaults/VerifyDefaults) — the config-chain precedent
- `pkg/git/worktree.go`, `internal/controller/git_writer.go` (TaskBranchName, AddWorktree, succeededTaskBranches, IntegrateTaskBranches) — the existing branch-per-Task mechanism and the cumulative-merge function to filter
- `api/v1alpha3/task_types.go`, `plan_types.go`, `loop_types.go`, `shared_types.go`, `project_types.go` — DependsOn, LevelConfig/SubagentConfig, LoopPolicy, FailureProfileType, LevelPhase* constants, existing CEL validation examples
- `dashboard/web/src/components/GlobalExecutionDAGView.tsx`, `cmd/dashboard/api/execution_dag.go` — the dashboard rendering + backend JSON shape to extend
- `test/integration/kind/configmap_planner_concurrency_test.go` — the exact precedent for the dogfood run-2b OOM fix (plannerConcurrency 16→4), directly relevant to the ceiling-load live-proof design
- `.planning/notes/sounding-dynamic-orchestration-design.md` — precedent-only design note (explicitly NOT locked scope per CONTEXT.md); its clamp-to-maxShape framing is superseded by D-10

### Secondary (MEDIUM confidence)
- `.planning/STATE.md` §Accumulated Context — v1.0.10 binding constraints (rails-same-phase mandate, live-billable-proof rule, dogfood run-2b OOM precedent framing)
- `.planning/PROJECT.md` — Phase 55 close-out note confirming Phase 56 is next and the reservation/eval-budget precedent it inherits from

### Tertiary (LOW confidence)
- None — no WebSearch or external documentation was needed for this phase; it is entirely internal-mechanism research.

## Metadata

**Confidence breakdown:**
- Standard stack: HIGH — no new external dependency; every mechanism reuses already-pinned, already-read libraries
- Architecture: HIGH — every pattern grounded in direct reads of the specific functions it extends or must avoid touching
- Pitfalls: HIGH — all eight pitfalls are drawn from actual current code behavior (e.g. `succeededTaskBranches`'s unconditional merge, `computeGlobalIndegree`'s Succeeded-only satisfaction), not speculation

**Research date:** 2026-07-23
**Valid until:** 30 days (stable internal codebase; no fast-moving external dependency risk) — but re-verify line numbers if Phase 55's follow-on commits or any interim hotfix touches `internal/controller/plan_controller.go`, `task_controller.go`, or `git_writer.go` before Phase 56 planning begins
