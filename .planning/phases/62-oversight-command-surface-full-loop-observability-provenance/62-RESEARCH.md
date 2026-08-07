# Phase 62: Oversight Command Surface + Full-Loop Observability Provenance - Research

**Researched:** 2026-08-06
**Domain:** Kubernetes controller/CRD schema extension (declarative command verbs) + CLI verbs + OpenTelemetry span provenance, all within the existing TIDE Go codebase
**Confidence:** MEDIUM-HIGH (every mechanism below is grounded in code read directly from this repository; the NOVEL parts — transitive-dependent graph walk, subtree spend derivation, sibling-group span correlation — have zero prior implementation and are flagged LOW/ASSUMED where design judgment was required)

<user_constraints>
## User Constraints (from CONTEXT.md)

### Locked Decisions

**Rescope semantics**
- **D-01: Supersede on approval.** Old children under the rescoped node stay held (visible, inert) while the re-plan parks at the descent gate; APPROVING the re-planned artifact atomically marks the old subtree Culled (reusing the cull cascade + refund machinery internally) and materializes the new children. Nothing is destroyed before the human approves the replacement; rejecting/abandoning the re-plan leaves the old subtree intact (held). REJECTED: cull-at-rescope-time; planner-diffs-and-adopts.
- **D-02: Kill now.** In-flight pods under a rescoped node are killed immediately, same posture as cull. No `--drain` flag in v1.
- **D-03: Goal text lives in the ARTIFACT; the spec carries only a thin rescope marker.** Operator override of the requirement's letter ("think concepts, not words"): goal text at every level below Project already lives in the parent-authored artifact (MILESTONE.md section, phase brief, PLAN.md) that the re-run planner reads — a post-rescope spec text field would create a second source of truth. The spec gets a small declarative rescope field (revision/generation + human-named radius) that the controller watches to trigger hold → kill → re-plan → park.
- **D-04: The CLI carries the edit.** `tide rescope <node> --goal-file <edited.md>` (and/or opening $EDITOR on the current artifact section) writes the edited artifact through the existing staging/push path AND sets the spec marker in one verb invocation.
- **D-05: Rescopable levels = Project through Plan** (every planner-parent level). Tasks are NOT rescopable — a bad task spec is fixed by rescoping its Plan.

**Cull semantics**
- **D-06: Irreversible terminal.** Culled is terminal like Failed; marker removal once set is rejected (CEL immutability) or ignored by the controller. Wrong-cull recovery = rescope the parent.
- **D-07: All four child levels cullable** (Milestone/Phase/Plan/Task) — the depgraph cascade machinery is level-generic. Project-level cull stays `tide cancel` (delete), which already exists.
- **D-08: Succeeded nodes ARE cullable — retroactive supersede.** Refund is naturally ~0 for the node itself but real for never-dispatched dependents.
- **D-09: CLI addressing = kind/name argument for all three verbs**: `tide cull phase/23-foo`, `tide rescope milestone/7-bar`, `tide budget set phase/23-foo --amount ...`. kubectl-familiar; namespace via the existing -n/--namespace flag. No discovery magic, no bare-name kind inference.

**Budget envelopes**
- **D-10: Reserve/settle against the SAME ReservationStore.** Envelope enforcement at dispatch rides the existing reserve→settle discipline: a dispatch must fit settled + reserved within the subtree's envelope. One accounting mechanism, no second ledger; fan-out whole-shape reservations (Phase 56/61) compose for free. Settled-only comparison REJECTED.
- **D-11: `tide budget move` = decrease-then-increase ordered patches.** Envelopes are node-local spec fields on Milestone/Phase CRs (no central Project-spec map, no annotation intent-queue). Move validates remaining ≥ amount, shrinks `--from` first, then grows `--to`; a crash between patches leaves total allocation SMALLER.
- **D-12a: Breach park is sticky + explicit resume.** Raising the envelope is necessary but not sufficient — the human runs `tide resume` against the parked node to lift the scoped BudgetExhausted, mirroring BillingHalt/EvalBudgetHalt exactly (including the resume time-fence machinery). No auto-clear on headroom.
- **D-12b: Envelopes are independent CEILINGS; overcommit is fine.** Every dispatch checks the FULL chain (own envelope, each set ancestor's, project cap) and the tightest binds first. No cross-object sum validation.

**Dashboard + proof**
- **D-13: Dashboard = display + copy-command; mutations stay CLI-only.** The DASH-05 GET-only executable invariant (`cmd/dashboard/router_test.go`) is preserved.
- **D-14: OVR-05 proof = stub subagents on a live kind cluster.** Stub subagents give in-flight pods to kill and a planner re-run that parks. Operator explicitly chose full-stub over a billable rescope leg.
- **D-15: OBS-06 acceptance = deterministic span tests + one live Phoenix leg.** A documented Phoenix query recipe is verified once against a live Phoenix fed by the SAME kind cluster as the OVR-05 proof run. Note: `internal/systemloop` emits ZERO spans today.
- **D-16: Oversight decisions are recorded as SPANS, nothing else.** Each oversight event (cull reconciled, rescope triggered, breach parked, resume) emits a span on the project trace populating the defined-but-empty `human_intervention` attribute + loop.* context (node, verb, refund amount for cull). Nothing stored in etcd or the run branch.

**Carried decisions (locked upstream — do not re-litigate)**
- Declarative command model: spec fields + CLI patch-sugar, no stored decision log, no imperative verb queue (OVR-04, design note).
- Cull = eager cascade via the global execution DAG + kill-now + refund, a NEW terminal reason reusing the strict-profile failure contract's shape — wave-boundary contract untouched (OVR-01).
- Rescope re-plan parks at the descent gate UNCONDITIONALLY — never gate-config-dependent (OVR-02).
- Budget envelopes are sparse/optional per Milestone/Phase; breach parks only its subtree; unset children draw from nearest ancestor's residual; refund = allocated-minus-spent to parent envelope (OVR-03).
- `Autonomy` + `EvaluatorRef` removal with Go↔Python envelope golden co-bump, the practiced pattern (OVR-04).
- v1 verbs are exactly approve/cull/rescope/budget; freeze-thaw + protectedPaths stay seeded.
- Evidence informs, the human decides; no adaptive gate machinery ever.
- Iteration history in traces/artifacts, never CRD status; fail-closed everywhere; reject/park/hold never clamp.
- ci.yaml-only gates (`make lint`, `verify-dashboard-freshness`, kind image-pin tests) wired into this phase's verification; `make test-int` cited in MAKE_EXIT + `^--- FAIL|^FAIL\s` form, never Ginkgo-SUCCESS-only.
- Chart is the FIXED contract; `make manifests` zero-diff; goldens/ratchets co-bumped same commit; defect fixes land RED-first.

### Claude's Discretion
- Exact spec field names/shapes for the cull marker, rescope marker (revision + radius), and budget envelope; which CRD conditions/reasons carry the new states.
- Which controller owns envelope enforcement and cascade marking; how the eager cascade walks the depgraph (`globalDependentsMapper` exists but is a one-hop watch mapper, not a transitive walk — see Open Questions).
- Refund arithmetic edge cases (nodes with no envelope in the chain; partially-settled reservations at kill time).
- CLI flag details beyond the locked grammar (`--goal-file` vs `$EDITOR` ergonomics, confirmation prompts for destructive verbs).
- Span attribute naming within the existing `loop.*`/`evaluation.*`/`human_intervention` families; sibling-group provenance shape; promotion span placement in `internal/systemloop`.
- Units/currency representation for envelopes (project precedent: cents internally, USD display; `describe_budget` integration).
- Fixture design, cluster naming, stub-subagent wiring for the proof run.
- Whether rescope-of-Project (OutcomePrompt edit) shares the same marker mechanics or a Project-spec variant.

### Deferred Ideas (OUT OF SCOPE)
- **Freeze/thaw verb** (reversible dispatch hold) — seeded at `.planning/seeds/freeze-thaw-verb.md`. Read: the seed itself confirms it would reuse "the machinery that already parks for billing, failure, and verify (BillingHalt / FailureHalt / VerifyHalted / BudgetExhausted)" — i.e. this phase's own BudgetExhausted halt class is the precedent freeze/thaw would later extend. Do not build the reversible-hold verb itself.
- **protectedPaths rails** (approval-park on high-risk path globs) — seeded at `.planning/seeds/protected-paths-rails.md`.
- **Dashboard mutation actions** — land only with a dashboard auth story (D-13); the GET-only invariant stays.
- **Run-branch JSONL decision diary** — stays recorded-not-adopted; lands only with a real consumer (D-16).
- **Un-cull/resurrection machinery** — rejected for v1 (D-06); rescope-the-parent covers the recovery need.
- **Product loop** (external-signal ingestion) — Future Requirements, under its true name.
</user_constraints>

<phase_requirements>
## Phase Requirements

| ID | Description | Research Support |
|----|-------------|------------------|
| OVR-01 | `tide cull <node>` — declarative superseded marker; transitive dependents eagerly marked Culled (new terminal reason reusing strict-profile failure contract shape); in-flight pods killed; siblings/non-dependents flow; refund to parent envelope | §Architecture Patterns (Cull Cascade), §Code Examples (depgraph walk, halt-class pattern, Job-kill pattern), §Open Questions (transitive walk is net-new) |
| OVR-02 | `tide rescope <node>` — goal edit + human-named blast radius; dispatch holds; planner re-runs; re-planned artifacts park at descent gate unconditionally | §Architecture Patterns (Rescope Flow), §Code Examples (gates package, artifact staging path), §Open Questions (supersede-on-approval hook site) |
| OVR-03 | Sparse per-Milestone/Phase `spec.budget` envelopes enforced at dispatch time; scoped BudgetExhausted parks the subtree; `tide budget set`/`move` reallocate; unset children draw from nearest ancestor's residual | §Architecture Patterns (Budget Envelope Enforcement), §Code Examples (ReservationStore, checkDispatchHolds, BudgetConfig precedent), §Common Pitfalls (no existing per-node spend attribution — THE central novel-design finding) |
| OVR-04 | `LoopPolicy.Autonomy` + `LoopPolicy.EvaluatorRef` removed, Go↔Python envelope golden co-bumped | §Code Examples (OVR-04 Removal Checklist — exact file/line inventory), §Open Questions (VerificationSpec.Evaluator fate) |
| OVR-05 | All three verbs proven live on a kind cluster (stub subagents per D-14) | §Environment Availability, §Validation Architecture |
| OBS-06 | System-loop promotions, fan-out sibling groups, Oversight command decisions queryable in Phoenix on `loop.*`/`evaluation.*` conventions | §Architecture Patterns (Span Emission), §Code Examples (span_emission.go pattern), §Open Questions (sibling-group correlation is net-new) |
</phase_requirements>

## Summary

Every mechanism this phase needs already has a working precedent in the codebase EXCEPT three genuinely novel pieces: (1) a transitive-dependent graph walk (today's `globalDependentsMapper` is a one-hop K8s watch mapper, not a reachability BFS), (2) per-subtree spend derivation (TIDE has ONLY project-wide `Status.Budget.CostSpentCents` today — there is no per-Milestone/Phase/Task settled-cost storage anywhere, and `LoopStatus.CostCents` is a defined-but-never-populated field, same dead-schema class as `Autonomy`/`EvaluatorRef`), and (3) a fan-out sibling-group span correlator (spans carry `loop.run_id` per-attempt but no group identifier — the K8s label `LabelTidepoolGroup` exists on objects but nothing threads it onto spans). Everything else — halt-class conditions with sticky park + resume time-fence, the reserve/settle/release accounting discipline, deterministic Job naming for kill-by-delete, retroactive span synthesis, CLI annotation-patch verbs, and the CEL once-Locked-immutable pattern — is a direct copy-and-extend of an existing, tested pattern.

The single highest-risk unknown is OVR-03's budget envelope: PERSIST-02 ("no aggregate fields in status" — explicitly stated on `MilestoneStatus`) forbids caching a running per-Milestone/Phase spend tally the way `Project.Status.Budget` does. The only PERSIST-02-compliant design is to store the SETTLED actual cost on the LEAF (Task) CRD's own status (not an aggregate — one task's own value, the same class as `SystemExperiment.Status.CostCents`) and DERIVE subtree totals on demand by walking descendant Tasks via the existing `buildScopeResolver`. `LoopStatus.CostCents` is the natural, already-declared-but-unused field for this — wiring it is itself part of closing the "wired but never ran" defect class this project already tracks.

**Primary recommendation:** Model every new halt/park state as a fourth member of the existing halt-class trio (`BillingHalt`/`FailureHalt`/`VerifyHalt` → `BudgetExhausted`; a new `LevelPhaseCulled` terminal alongside `LevelPhaseFailed`); build ONE new `pkg/dag` reachability helper for the cull cascade and reuse it everywhere (rescope's cascade-at-approval, D-01); derive subtree spend at read-time from descendant Task actuals, never cache it; and follow the exact `checkDispatchHolds` / `synthesizePlannerSpan` / `ReservationStore` extension points that already gate every other cross-cutting concern in this codebase.

## Architectural Responsibility Map

| Capability | Primary Tier | Secondary Tier | Rationale |
|------------|-------------|----------------|-----------|
| Cull marker write (`tide cull`) | CLI (cmd/tide) | API/Backend (CRD spec patch) | Annotation/spec-patch verb pattern, same as `tide approve`/`tide cancel` |
| Cull cascade (transitive mark + kill + refund) | API/Backend (internal/controller reconciler) | Database/Storage (CRD status + in-process ReservationStore) | Reconcile-driven; re-derives from spec+status, never a stored schedule |
| Rescope marker + goal-file push | CLI (cmd/tide) | API/Backend (artifact staging path, `internal/controller/artifact_push.go`) | CLI writes both the artifact bytes (staging) and the spec marker atomically |
| Rescope hold → re-plan → park | API/Backend (reconciler + gate machinery) | — | Reuses `checkParentApproval`/gate-park primitives; no new tier |
| Budget envelope enforcement | API/Backend (dispatch-gate chokepoint) | Database/Storage (ReservationStore, derived subtree sum) | Same chokepoint family as BillingHalt/FailureHalt/BudgetBlocked |
| Budget CLI (`set`/`move`) | CLI (cmd/tide) | API/Backend (spec patch) | Ordered decrease-then-increase patch pair, CLI-orchestrated |
| Dashboard oversight display | Frontend Server/Dashboard (cmd/dashboard, GET-only) | — | D-13: read-only; no new mutation endpoints |
| Span emission (oversight events + System-loop promotions) | API/Backend (internal/controller, internal/systemloop) | CDN/Observability (OTLP → Phoenix) | Retroactive synthesis pattern (`span_emission.go`), not live-held spans |
| Phoenix query recipe | Observability (external, self-hosted Phoenix) | Docs (`docs/observability.md`) | TIDE never queries Phoenix at runtime; the recipe is operator-facing documentation + one live proof |

## Standard Stack

No new external dependencies. This phase is 100% additive Go/K8s controller code, CLI verbs, and CRD schema — the entire stack is already pinned and in use.

### Core (already in use, no version changes needed)
| Library | Version | Purpose | Why Standard |
|---------|---------|---------|--------------|
| `sigs.k8s.io/controller-runtime` | v0.24.x (per STACK) | Reconciler, client.Patch, optimistic-lock merges | Already the entire controller layer |
| `github.com/spf13/cobra` | pinned in go.mod | CLI verb registration (`cmd/tide/*.go`) | Every existing verb (`approve`, `cancel`, `resume`, `describe-budget`) uses it |
| `go.opentelemetry.io/otel` + `go.opentelemetry.io/otel/trace` | v1.43 (trace stable) | Retroactive span synthesis for oversight events | Same package already used by `internal/controller/span_emission.go` |
| `github.com/Arize-ai/openinference/go/openinference-semantic-conventions` | pinned | `loop.*`/`evaluation.*`/`human_intervention` attribute vocabulary | `pkg/otelai/attrs.go` already wraps it |
| `github.com/onsi/ginkgo/v2` + gomega | v2.28 | envtest specs for the new halt-class controllers | Matches `billing_halt_test.go`/`budget_blocked_test.go` precedent |

**Version verification:** `[VERIFIED: go.mod]` — confirmed present via direct read of `/Users/justinsearles/Projects/tide/go.mod` and grep of the pinned versions; no `npm view`/`pip index` equivalent needed since nothing new is being added.

**Installation:** None required — no `go get`, no `pip install`, no new chart dependency.

## Package Legitimacy Audit

**Not applicable.** This phase installs zero new external packages in any ecosystem (Go, Python, or otherwise). All work is additive code in the existing module (`github.com/jsquirrelz/tide`) and the existing `cmd/tide-langgraph-verifier` Python package, whose Pydantic/dataclass models already tolerate unknown/removed envelope fields (verified: `verifier/envelope.py`'s `EnvelopeIn.verify` field is an untyped dict passthrough, not a typed dataclass that would break on field removal). The Package Legitimacy Gate protocol is skipped — nothing to run `slopcheck`/`npm view`/`pip index` against.

**Packages removed due to slopcheck [SLOP] verdict:** none (N/A)
**Packages flagged as suspicious [SUS]:** none (N/A)

## Architecture Patterns

### System Architecture Diagram

```
tide cull phase/23-foo                    tide rescope milestone/7-bar --goal-file x.md         tide budget set phase/23-foo --amount N
        │                                            │                                                    │
        ▼                                            ▼                                                    ▼
  [CLI: cmd/tide]                            [CLI: cmd/tide]                                      [CLI: cmd/tide]
  parse kind/name (D-09)                     parse kind/name + stage goal-file                     parse kind/name + amount
  patch spec.culled{}                        push artifact via existing staging path (D-04)         patch spec.budget{}
  on target CRD                              patch spec.rescope{revision,radius} on target CRD       (decrease-then-increase for `move`, D-11)
        │                                            │                                                    │
        ▼                                            ▼                                                    ▼
  [Reconciler: owning level's controller — Milestone/Phase/Plan/Task]
        │                                            │                                                    │
        ▼                                            ▼                                                    ▼
  buildScopeResolver + buildGlobalEdges      hold dispatch under node                              dispatch-gate chokepoint
  (depgraph.go, existing)                    (mirrors checkParentApproval's                        (checkDispatchHolds family,
        │                                     AwaitingApproval/Verifying hold)                       existing)
        ▼                                            │                                                    │
  NEW: pkg/dag reachability walk                     ▼                                                    ▼
  (forward BFS over edges from                planner re-dispatches on new                         derive subtree spend:
  the culled node's member Tasks)             artifact text (same planner                          List descendant Tasks via
        │                                     dispatch path, unchanged)                             buildScopeResolver.resolveScope,
        ▼                                            │                                               sum LoopStatus.CostCents (NEW
  mark every transitively-dependent                  ▼                                               wiring) + query ReservationStore
  Milestone/Phase/Plan/Task Culled              re-planned artifacts land at                         for in-flight reserved
  (new LevelPhaseCulled terminal,                the SAME descent gate                                     │
  reuses strict-profile "Failed" shape)         (LevelPhaseAwaitingApproval,                               ▼
        │                                        UNCONDITIONAL — OVR-02)                             compare against envelope
        ▼                                            │                                               chain (own → ancestors →
  List + Delete in-flight Jobs                       ▼                                               project cap); tightest binds
  owned by culled subtree                      human runs `tide approve`                                   │
  (Background propagation kills pod)           (existing consumeApproveAndResume                     ┌─────┴─────┐
        │                                       path) → D-01: atomically culls               breach            headroom
        ▼                                       OLD subtree (reuses cull cascade              │                  │
  refund allocated-minus-spent to               above) + materializes NEW children             ▼                  ▼
  parent envelope (ReservationStore                                                     scoped BudgetExhausted   dispatch
  Release/Settle, D-10)                                                                 (4th halt-class member,  proceeds
        │                                                                               sticky + resume
        ▼                                                                               time-fence, D-12a)
  emit oversight-event span
  (retroactive synthesis, D-16:
  human_intervention + loop.* +
  node/verb/refund-amount)
        │
        ▼
  OTLP → self-hosted Phoenix (existing
  chart/wiring, docs/observability.md)
  — queried live once per D-15
```

### Recommended Project Structure

New files, following the existing halt-class file-triad convention (`billing_halt.go` + `_test.go` + `_regression_test.go`):

```
api/v1alpha3/
├── shared_types.go        # + ConditionBudgetExhausted, ReasonSubtreeBudgetExhausted,
│                           #   LevelPhaseCulled terminal-phase const, cull/rescope Reason consts
├── milestone_types.go      # + Spec.Culled, Spec.Rescope, Spec.Budget (additive, CEL-guarded)
├── phase_types.go          # + same three fields
├── plan_types.go           # + Spec.Culled, Spec.Rescope (no Budget — Budget is Milestone/Phase-only per OVR-03)
├── task_types.go           # + Spec.Culled only (D-05: Tasks are not rescopable, no budget envelope)
└── loop_types.go           # − Autonomy, AutonomyLevel type+consts, EvaluatorRef (OVR-04 removal)

internal/controller/
├── cull_cascade.go          # NEW — mirrors failure_halt.go's shape: checkX + setXIfNeeded style,
│                             #   but ALSO owns the transitive-mark + Job-kill + refund cascade
├── cull_cascade_test.go
├── cull_cascade_regression_test.go
├── rescope_hold.go          # NEW — hold-check (mirrors checkParentApproval) + re-plan trigger
├── rescope_hold_test.go
├── budget_envelope.go       # NEW — mirrors budget_blocked.go exactly: checkBudgetExhausted +
│                             #   setBudgetExhaustedIfNeeded, sticky + resume time-fence
├── budget_envelope_test.go
├── budget_envelope_regression_test.go
└── span_emission.go         # EXTEND — add synthesizeOversightSpan (cull/rescope/budget events)

pkg/dag/
├── reachability.go          # NEW — ForwardReachable(edges []Edge, seeds []NodeID) []NodeID,
│                             #   k8s-free (verify-dag-imports guard already enforces this)
└── reachability_test.go

internal/budget/
└── reservation.go           # EXTEND — no new file; add subtree-scoped headroom helper consuming
                              #   the existing ReservationStore + a caller-supplied UID set

internal/systemloop/
└── promotion_span.go        # NEW — the phase's OTHER net-new emission site (D-15: internal/systemloop
                              #   emits ZERO spans today); promotion decision → span

cmd/tide/
├── cull.go + cull_test.go
├── rescope.go + rescope_test.go
├── budget.go + budget_test.go   # `tide budget set` / `tide budget move` subcommands
└── kindname.go + kindname_test.go  # NEW shared kind/name parser (D-09), extends approveWaveRE's
                                     # validated-slash-parse precedent to a 4-way kind switch

docs/observability.md        # EXTEND — Oversight span query recipe + sibling-group query recipe
```

### Pattern 1: Halt-class dispatch gate (extend, don't reinvent)

**What:** Every project-wide hold (`BillingHalt`, `FailureHalt`, `VerifyHalt`, `BudgetBlocked`) follows the IDENTICAL shape: a `checkX(project) bool` nil-safe reader, a `setXIfNeeded(ctx, c, project, ...) error` idempotent writer with a resume time-fence, and a single shared call site (`checkDispatchHolds`) invoked from all five dispatch chokepoints (Milestone/Phase/Plan/Project/Task reconcilers).

**When to use:** OVR-03's scoped `BudgetExhausted` is the fourth member of this trio-now-quartet. It differs from the existing three only in SCOPE (per-node, not project-wide) — the state-machine shape (sticky, resume-time-fenced, idempotent set/clear) is identical.

**Example:**
```go
// Source: internal/controller/billing_halt.go (existing, verbatim shape to extend)
func checkBillingHalt(project *tideprojectv1alpha3.Project) bool {
	if project == nil {
		return false
	}
	return meta.IsStatusConditionTrue(project.Status.Conditions, tideprojectv1alpha3.ConditionBillingHalt)
}

func setBillingHaltIfNeeded(ctx context.Context, c client.Client, project *tideprojectv1alpha3.Project, reason string, jobStart time.Time) error {
	// ... resume-time-fence check against AnnotationBillingResumedAt ...
	// ... idempotent SetStatusCondition + Status().Patch ...
}
```
For `BudgetExhausted`, the condition lives on the NODE (Milestone/Phase), not the Project — so `checkBudgetExhausted(node client.Object) bool` and `setBudgetExhaustedIfNeeded` are node-typed, and the resume fence annotation (`AnnotationBudgetResumedAt`-equivalent) is stamped on the SAME node `tide resume phase/23-foo` targets, mirroring `resumeSystem`'s explicit-target (never-discovered) shape in `resume.go`.

### Pattern 2: Global execution-DAG resolution (reuse `buildScopeResolver` + `buildGlobalEdges`, add ONE new reachability primitive)

**What:** `internal/controller/depgraph.go` already resolves any scope name (Task/Plan/Phase/Milestone) to its member Task set (`buildScopeResolver.resolveScope`) and builds the full Task-level `[]dag.Edge` list (`buildGlobalEdges`) — this is exactly what `assembleProjectDepGraph` (project_controller.go:2589-2625) uses for wave derivation and what `computeGlobalIndegree`/`globalDependentsMapper` (task_controller.go) use for dispatch readiness and watch re-enqueue.

**What's missing:** None of these three existing consumers do a TRANSITIVE forward walk. `globalDependentsMapper` is a ONE-HOP watch mapper (finds Tasks whose `DependsOn` directly names the changed task or its immediate ancestor scopes) — it re-enqueues for readiness re-evaluation, it does not compute "every node downstream, transitively." `computeGlobalIndegree` counts unsatisfied predecessors of ONE task, not a forward closure. The cull cascade needs the latter: given a seed set of Task names (the culled node's members, via `resolveScope`), find every Task reachable by following edges FORWARD (successor direction) any number of hops.

**Recommended new primitive** (`pkg/dag`, k8s-free — matches the `verify-dag-imports` guard already enforcing `pkg/dag` has no k8s imports):
```go
// pkg/dag/reachability.go — NEW, no existing precedent
// ForwardReachable returns every NodeID reachable from any node in seeds by
// following edges in the From→To direction, any number of hops. seeds
// themselves are NOT included in the result (mirrors buildGlobalEdges's own
// From/To semantics: an Edge{From: A, To: B} means B depends on A, so
// "transitively dependent on A" = forward-reachable from A).
func ForwardReachable(edges []Edge, seeds []NodeID) []NodeID {
	adj := make(map[NodeID][]NodeID, len(edges))
	for _, e := range edges {
		adj[e.From] = append(adj[e.From], e.To)
	}
	visited := make(map[NodeID]struct{}, len(seeds))
	queue := append([]NodeID(nil), seeds...)
	for _, s := range seeds {
		visited[s] = struct{}{} // seeds excluded from output but excluded from re-visiting too
	}
	var out []NodeID
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		for _, next := range adj[n] {
			if _, seen := visited[next]; seen {
				continue
			}
			visited[next] = struct{}{}
			out = append(out, next)
			queue = append(queue, next)
		}
	}
	return out
}
```
The cull cascade controller then: (1) resolves the culled node's own Task-name set via `buildScopeResolver.resolveScope(nodeName)`, (2) builds the full edge set via `buildGlobalEdges` (exactly as `assembleProjectDepGraph` does), (3) calls `ForwardReachable` with the node's Task set as seeds, (4) maps each returned Task name back to its owning Plan/Phase/Milestone (via the SAME resolver's `tasksByPlan`/`planToPhase`/`phaseToMS` reverse lookups) to determine which higher-level CRs also need the Culled marker.

### Pattern 3: Deterministic Job naming + kill-by-delete (reuse, don't invent an `ActiveDeadlineSeconds` mechanism)

**What:** Every dispatch Job has a deterministic name — `tide-task-{taskUID}-{attempt}` (`internal/dispatch/podjob/names.go:JobName`) or `PlannerJobName(level, parentUID, attempt)`. `ActiveDeadlineSeconds` (used in `import_jobspec.go`) is a PASSIVE self-inflicted wall-clock timeout, not an operator-initiated kill mechanism — do not repurpose it for cull.

**Recommended pattern** (mirrors `resume.go:deleteStaleWaveJobs` and `cancel.go:cancelRun`'s own Delete call):
```go
// Source: cmd/tide/resume.go (existing pattern to mirror for cull's in-flight kill)
func deleteStaleWaveJobs(ctx context.Context, c client.Client, ns, planUID string, out io.Writer) error {
	var jobs batchv1.JobList
	if err := c.List(ctx, &jobs, client.InNamespace(ns)); err != nil { /* ... */ }
	prefix := fmt.Sprintf("tide-push-wave-%s-", planUID)
	policy := metav1.DeletePropagationBackground
	for i := range jobs.Items {
		job := &jobs.Items[i]
		if !strings.HasPrefix(job.Name, prefix) { continue }
		_ = c.Delete(ctx, job, &client.DeleteOptions{PropagationPolicy: &policy})
	}
	return nil
}
```
For cull, list all non-terminal Jobs labeled `owner.LabelProject: projectName`, filter to those whose owner-ref UID is a member of the culled subtree's Task/Plan/Phase/Milestone UID set (computed from the same `ForwardReachable` result), and `Delete` with `DeletePropagationBackground` — this SIGKILLs the pod, matching D-02's "kill now" posture exactly (`cancel.go` uses `DeletePropagationForeground` for the whole-Project cascade; a subtree kill should use `Background` like the wave-job precedent, since Foreground blocks on GC completion and cull needs to return promptly).

### Pattern 4: Reserve → Settle/Release accounting (extend `ReservationStore`, no second ledger — D-10)

**What:** `internal/budget/reservation.go`'s `ReservationStore` is a `sync.Map` keyed by task UID, with `Reserve`/`Settle`/`Release`/`ReservedFor`/`TotalReserved`/`HasHeadroom`. It is explicitly PERSIST-02-compliant: "reservations are NEVER persisted in CRD status... rederivable from in-flight Job labels... on manager restart" (`RederiveReservations`).

**Gap for subtree scoping:** `TotalReserved()` sums the WHOLE store; there is no `TotalReservedFor(taskUIDs []string)`. For envelope enforcement, the caller must sum `ReservedFor(uid)` across the specific descendant-Task UID set (computed once per dispatch-gate check via `buildScopeResolver.resolveScope`), not add a new store.

**Refund arithmetic (Claude's Discretion, D-16 needs a concrete number for the span):** `refund = envelope.AllocatedCents - (settled subtree spend + still-reserved subtree spend at kill time)`. Settled spend must be derived (see Pattern 5, the LoopStatus.CostCents gap) since there is no existing per-node settled-cost store; reserved spend at kill time is `sum(ReservedFor(uid) for uid in culled Task UIDs)` BEFORE calling `Release` on each (Release must fire for every culled in-flight Task so its held reservation doesn't strand). A durable "already refunded" marker on the culled node's status (mirroring `TidepoolWinnerSettledUID`'s exactly-once settlement pattern — see Common Pitfalls) prevents double-refund on a re-reconcile.

### Pattern 5: Retroactive span synthesis (extend `span_emission.go`'s shape for a NEW event class)

**What:** `internal/controller/span_emission.go`'s `synthesizePlannerSpan`/`synthesizeEvaluatorSpan` create AND close a span within a single call — never held open across a `Reconcile()` return. Both derive the deterministic `TraceID` from `Project.UID` (`otelai.TraceIDFromUID`) and reconstruct the parent `SpanContext` as `Remote:true` from a persisted status field (never a live in-memory span). `HumanIntervention()` and `EvaluationAttributes()` are ALREADY DEFINED in `pkg/otelai/attrs.go` but only the verifier-BLOCKED path calls `HumanIntervention()` today (`span_emission.go:408-410`).

**Example — the shape to copy for oversight events:**
```go
// Source: internal/controller/span_emission.go:327-453 (synthesizeEvaluatorSpan),
// the closest existing precedent for an event-triggered (not dispatch-triggered) span
traceID, err := otelai.TraceIDFromUID(string(project.UID))
sc := trace.NewSpanContext(trace.SpanContextConfig{TraceID: traceID, SpanID: parentSpanID, TraceFlags: trace.FlagsSampled, Remote: true})
ctx = trace.ContextWithSpanContext(ctx, sc)
tracer := otel.Tracer("tide.dispatch")
_, span := tracer.Start(ctx, spanName, trace.WithTimestamp(eventTime))
span.SetAttributes(otelai.HumanIntervention())            // D-16: EVERY oversight span
span.SetAttributes(otelai.LoopAttributes(kind, runID, parentRunID, iteration, candidateVersion, exitReason)...)
span.SetAttributes(otelai.SessionID(string(project.UID))) // groups under the same ProjectSession
span.End(trace.WithTimestamp(eventTime))
```
D-16 additionally wants node/verb/refund-amount on the span — these are NOT existing `otelai` helper outputs (no `keyOversightNode`/`keyOversightVerb` exist). Recommend a new `otelai.OversightEvent(node, verb, refundCents string/int)` helper following the exact `FailureDetail`/`EnvelopeDegraded` marker-attribute convention (tide.-prefixed, since these ARE TIDE-specific, unlike the shared `loop.*` family — see the doc comment at `attrs.go:85-109` explaining which keys get the `tide.` prefix and which don't).

**For `internal/systemloop` (zero spans today, D-15):** the promotion decision is recorded in `experiment_completion.go` (`exp.Status.CostCents = out.Usage.EstimatedCostCents` at line 223) — this is the natural hook site for a new promotion span, following the SAME retroactive-synthesis shape but keyed off `SystemExperiment` completion instead of a Job completion.

### Anti-Patterns to Avoid
- **Caching subtree spend in Milestone/Phase `.status`:** `MilestoneStatus`'s own doc comment says "PERSIST-02 enforced: NO aggregate fields." A running per-node spend tally is exactly the aggregate field this rule forbids. Derive it at read time from descendant Task actuals instead — same doctrine as wave re-derivation.
- **A second, disagreeing accounting mechanism:** D-10 explicitly rejects a "settled-only comparison" (bypassing `ReservationStore`) — reuse the SAME reserve/settle/release calls every other dispatch path already uses; do not build a parallel envelope-specific ledger.
- **Amending the wave-boundary contract for cull's terminal:** OVR-01 explicitly reuses the strict-profile Failed-shape (siblings continue, dependents never dispatch) — Culled is a NEW `Reason`/terminal `Phase` value, not new indegree-computation logic. Do not touch `computeGlobalIndegree`'s core semantics.
- **Using `ActiveDeadlineSeconds` for operator-initiated kill:** that field is a passive self-timeout (`import_jobspec.go`'s hung-copy guard); cull's kill is an active, immediate `client.Delete` (see Pattern 3).
- **Unlocked `client.MergeFrom` on a node that might be concurrently approved/resumed:** the project's own defect history (57-21's `nextAttempt` race, `level_status.go`'s `optimisticLock` doc comment) shows unlocked status patches discarding live concurrent writes. Cull/rescope/budget status writes on a node that `tide approve`/`tide resume` might ALSO be touching concurrently should use `client.MergeFromWithOptimisticLock{}`, mirroring the three existing `AwaitingApproval` park wrappers.

## Don't Hand-Roll

| Problem | Don't Build | Use Instead | Why |
|---------|-------------|-------------|-----|
| Transitive dependent discovery | An inline BFS duplicated in the cull controller AND the rescope controller AND anywhere else it's needed | ONE `pkg/dag.ForwardReachable` helper (Pattern 2), called from every consumer | Two independently-maintained walks is exactly the "computeGlobalIndegree must never be reused here" class of drift this codebase already had to document defensively (task_controller.go:1131) |
| kind/name CLI argument parsing | A bespoke ad hoc string-split without validation | Extend `approveWaveRE`'s validated-slash-parse pattern (`approve.go:66`) — regex shape check + `validation.IsDNS1123Label` on the name component | WR-07 already fixed exactly this bug once (a loose regex let invalid names reach the apiserver as a confusing 422); repeating the mistake for the new verbs is avoidable |
| Sticky halt + resume semantics | A bespoke "budget exhausted, needs explicit clear" flag | The exact `BillingHalt`/`FailureHalt` shape: `ConditionXHalt` + `AnnotationXResumedAt` time-fence, cleared only by an explicit `tide resume` write | Three working, tested precedents; D-12a explicitly says "mirroring BillingHalt/EvalBudgetHalt exactly (including the resume time-fence machinery)" |
| Job kill | A custom pod-eviction or SIGTERM-then-wait sequence | `client.Delete(job, DeletePropagationBackground)` — K8s Job controller handles pod termination | Every existing "kill this Job" call site in the codebase (`resume.go`, `project_controller.go`, `plan_controller.go`) already uses exactly this |
| Exactly-once settlement/refund | A boolean "refunded" flag (races on concurrent reconciles) | A durable per-attempt UID marker in `.status`, mirroring `TidepoolWinnerSettledUID`/`TidepoolWinnerCarriedUID`'s "{taskUID}-{attempt}" keyed idempotency | This exact double-fire class was found live in Phase 57 (async-judge budget/metrics double-count) and root-fixed with a durable marker — reuse the proven shape |

**Key insight:** This entire phase is an EXTENSION exercise, not a greenfield build. Every "Don't Hand-Roll" row above has a working, tested sibling already in the codebase; the risk is building a second, subtly-different version of a mechanism that already exists rather than reusing it.

## Common Pitfalls

### Pitfall 1: No existing per-node spend attribution (the phase's central novel-design risk)
**What goes wrong:** OVR-03 needs "subtree spend" for envelope enforcement AND refund arithmetic, but `Project.Status.Budget.CostSpentCents` is the ONLY settled-spend storage in the entire codebase, and it is project-wide. `LoopStatus.CostCents` (declared on every Task/Plan/Phase/Milestone/Project via the shared `LoopPolicy`/`LoopStatus` types) is NEVER assigned anywhere in production code — `[VERIFIED: grep of the full repo]` zero non-test call sites set it.
**Why it happens:** Budget accounting was built Project-scoped from Phase 2 forward; nothing since has needed sub-Project attribution until now.
**How to avoid:** Wire `LoopStatus.CostCents` at Task terminal-success (alongside the existing `RollUpUsage` call in `task_controller.go`) to carry the Task's OWN settled `EstimatedCostCents` — a single leaf value, not an aggregate (PERSIST-02-compliant, same class as `SystemExperiment.Status.CostCents`). Derive Milestone/Phase subtree totals by listing descendant Tasks via `buildScopeResolver.resolveScope` and summing their `LoopStatus.CostCents` at enforcement/refund time — never cache the sum.
**Warning signs:** Any PLAN.md task that assumes `Project.Status.Budget` or a new Milestone/Phase status aggregate field already reflects subtree spend is building on a fiction — verify with `grep -n "CostCents" api/v1alpha3/*.go internal/controller/*.go` before trusting any existing field.

### Pitfall 2: "Wired but never ran the shipped path" (this project's own recurring defect class)
**What goes wrong:** STATE.md's own binding constraint: "Every phase introducing a NEW loop-closing path... requires a live billable proof run attached to its verification record, not deferred to milestone close." `Autonomy`, `EvaluatorRef`, and `LoopStatus.CostCents` are three PRIOR instances of exactly this — schema declared, zero consumers, discovered only by grep, not by a failing test.
**Why it happens:** A CRD field or Go struct field compiles and passes envtest fine even with zero real call sites; nothing forces "declared implies consumed."
**How to avoid:** For every NEW field this phase adds (cull marker, rescope marker, budget envelope, span attributes), grep-verify a REAL consumer exists in the same commit, and D-14/D-15's live proof run must exercise the actual field, not a synthetic unit-test-only value.
**Warning signs:** A field with a doc comment but zero non-test `grep` hits outside its own defining file — exactly the signature `Autonomy`/`EvaluatorRef`/`LoopStatus.CostCents` all share today.

### Pitfall 3: Settlement/refund double-fire
**What goes wrong:** Phase 57's async-judge path double-counted budget/metrics on a re-reconcile before a durable `TidepoolWinnerSettledUID` marker was added. Cull's refund (fires once per culled subtree) and rescope's cull-at-approval (fires once per approval) are structurally the SAME risk — a reconciler can observe the "not yet refunded" state multiple times before its own status patch lands.
**Why it happens:** Reconcile loops are not exactly-once by construction; a status write can race with a re-reconcile triggered by an unrelated event.
**How to avoid:** Stamp a durable per-event marker (attempt-key or generation-key, mirroring `TidepoolWinnerSettledUID`) on the node BEFORE performing the refund/kill side effect, and make the cascade idempotent against re-observing an already-marked node.
**Warning signs:** A refund/kill function with no read-before-write guard against its own prior completion.

### Pitfall 4: Unlocked status patch discarding live state
**What goes wrong:** `level_status.go`'s own doc comment on `optimisticLock` describes exactly this: a plain `client.MergeFrom` (not `MergeFromWithOptimisticLock`) on an `AwaitingApproval` park can blind-merge over a concurrent approve's `Running`+`ApprovedByUser` write. The project's 57-21 incident (unlocked `ExceededAttempts` patch discarding a just-succeeded Job's status) is the same class.
**Why it happens:** `client.MergeFrom` without the optimistic-lock option succeeds even against a stale base, silently discarding whatever changed in between.
**How to avoid:** Any cull/rescope/budget status write on a node that `tide approve`/`tide resume`/the reconciler's own gate-park logic might ALSO write concurrently must use `client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})`.
**Warning signs:** A new status-patch call site using bare `client.MergeFrom` on a node whose `Status.Phase` can also transition via a human-triggered annotation-consume path.

### Pitfall 5: ci.yaml-only gates missing from phase verification
**What goes wrong:** STATE.md's carried lesson: "GSD per-phase verification never runs the ci.yaml-only gates (`make lint`, `verify-dashboard-freshness`, kind image-pin tests)" — these were only caught at release pre-flight in v1.0.8/v1.0.9, twice.
**Why it happens:** GSD's default verification runs `make test`/`make test-int`, not the full `ci.yaml` gate list.
**How to avoid:** Explicitly wire `make lint` (golangci-lint incl. gosec/errcheck/staticcheck), `make verify-dashboard-freshness` (only relevant if this phase touches dashboard display, per D-13), and the kind `examples_image_pin_test` into this phase's own verification record, per the locked carried decision.
**Warning signs:** A phase verification record that cites only `make test`/`make test-int` green, with no `make lint` line item.

### Pitfall 6: CEL immutability for the cull marker — the wrong shape silently permits un-culling
**What goes wrong:** D-06 requires the cull marker be irreversible ("marker removal once set is rejected... or ignored by the controller"). A naive `+kubebuilder:validation:XValidation` rule that only checks "the field exists" (not "the field, once non-empty, cannot change or clear") would let an operator `kubectl patch` the marker back to empty.
**Why it happens:** CEL transition rules read `oldSelf`/`self` on the SAME field's spec subtree; a rule that doesn't explicitly compare `oldSelf` to `self` doesn't enforce immutability, only presence.
**How to avoid:** Follow the EXACT precedent already in this codebase — `VerificationSpec`'s own Locked→Superseded CEL rule: `+kubebuilder:validation:XValidation:rule="oldSelf.phase != 'Locked' || self == oldSelf || self.phase == 'Superseded'"` (`task_types.go:90`). The cull marker's rule should be the simpler one-way form: `!has(oldSelf.culled) || self.culled == oldSelf.culled` (once set, the field's value can never change).
**Warning signs:** A CEL rule on the cull field that only says `has(self.culled)` or checks a boolean without comparing against `oldSelf`.

## Code Examples

### OVR-04 Removal Checklist (exact inventory, `[VERIFIED: repo grep]`)

Every production (non-test) reference to the two fields being removed:

```
api/v1alpha3/loop_types.go:57-60    Autonomy AutonomyLevel `json:"autonomy,omitempty"`  — REMOVE field
api/v1alpha3/loop_types.go:62-66    EvaluatorRef string `json:"evaluatorRef,omitempty"`  — REMOVE field
api/v1alpha3/loop_types.go:187-200  AutonomyLevel type + AutonomyAutonomous/AutonomySupervised consts — REMOVE
api/v1alpha3/zz_generated.deepcopy.go  — regenerate via `make manifests`/`make generate`, do not hand-edit

internal/controller/dispatch_helpers.go:1007   EvaluatorRef: spec.Evaluator,  (inside ResolveLoopPolicy) — REMOVE line
internal/controller/level_verify.go:445        EvaluatorRef: spec.Evaluator,  — REMOVE line
internal/controller/plan_controller.go:1498    EvaluatorRef: verification.Evaluator,  — REMOVE line
internal/controller/task_controller.go:3378    EvaluatorRef: verification.Evaluator,  — REMOVE line
internal/controller/task_controller.go:3456    EvaluatorRef: verification.Evaluator,  — REMOVE line

pkg/dispatch/envelope.go:697-699    EvaluatorRef string `json:"evaluatorRef,omitempty"`  (on VerifyContext) — REMOVE field
                                     ("the envelope" the design note says to also strip)

Tests that assert the removed fields (must be updated in the SAME commit):
api/v1alpha3/loop_types_test.go:60             EvaluatorRef: "default-evaluator",
internal/controller/task_verify_dispatch_test.go:543   Expect(envIn.Verify.EvaluatorRef).To(Equal("default-evaluator"))
pkg/dispatch/envelope_test.go:130-131, 312, 407, 416   multiple EvaluatorRef round-trip assertions
```

**Golden file check (`[VERIFIED]`):** `pkg/dispatch/testdata/envelope_in_golden.json` carries NO `verify` block at all (it's a planner-envelope fixture) — this golden needs NO change for the removal. If a plan discovers or adds a verifier-envelope golden with a `verify.evaluatorRef` key, that golden must be re-generated in the SAME commit (the practiced co-bump pattern).

**Python side (`[VERIFIED]`):** `cmd/tide-langgraph-verifier/verifier/envelope.py`'s `EnvelopeIn.verify` field is an untyped dict passthrough (not a typed dataclass) — zero Python model changes are structurally required, but grep `evaluator`/`autonomy` across `cmd/tide-langgraph-verifier/` before assuming this (re-verified at plan time in case a later commit added typing).

### Halt-class dispatch gate wiring point
```go
// Source: internal/controller/dispatch_helpers.go:1390-1430 (checkDispatchHolds)
// This IS the single shared chokepoint — add the new node-scoped BudgetExhausted
// check here (or as a parallel node-scoped sibling function called at the SAME
// five sites, since checkDispatchHolds today is project-scoped-only and takes
// no node-specific argument).
func checkDispatchHolds(ctx context.Context, project *tideprojectv1alpha3.Project, level, objName string) (held bool, result ctrl.Result) {
	if project == nil {
		return false, ctrl.Result{}
	}
	if checkBillingHalt(project) { /* ... 30s requeue ... */ }
	if checkFailureHalt(project) { /* ... */ }
	if checkVerifyHalt(project) { /* ... */ }
	if checkBudgetBlocked(project) && !budget.IsBypassed(project, time.Now()) { /* ... */ }
	// Phase 62 adds: node-scoped cull-held / rescope-held / budget-exhausted checks,
	// called from the SAME five reconciler sites (Milestone/Phase/Plan/Project/Task),
	// but keyed on the SPECIFIC node under dispatch, not just the Project.
}
```

### BudgetConfig precedent for the new per-node envelope shape
```go
// Source: api/v1alpha3/project_types.go:127-160 (BudgetConfig) — the Project-level
// precedent whose SHAPE (not scope) the new Milestone/Phase spec.budget field follows.
type BudgetConfig struct {
	// +kubebuilder:validation:Minimum=0
	AbsoluteCapCents int64 `json:"absoluteCapCents"`
	// +optional
	RollingWindowCapCents int64 `json:"rollingWindowCapCents,omitempty"`
	// +optional
	RollingWindowDuration *metav1.Duration `json:"rollingWindowDuration,omitempty"`
}
// D-12b: the new Milestone/Phase envelope is SPARSER — likely just an
// AllocatedCents int64, optional (nil/zero = unset, draws from ancestor per OVR-03),
// no rolling-window concept (that's a project-wide-only feature today).
```

### Reservation store — the accounting primitive to extend, not replace
```go
// Source: internal/budget/reservation.go:182-204 (HasHeadroom) — D-10's target
func (s *ReservationStore) HasHeadroom(project *tidev1alpha3.Project, estimatedCents int64) bool {
	if s == nil || project == nil { return true }
	// ... resolves the tightest of AbsoluteCapCents/RollingWindowCapCents ...
	committed := project.Status.Budget.CostSpentCents + s.TotalReserved()
	return committed+estimatedCents < capCents
}
// A subtree-scoped sibling needs: committed := derivedSubtreeSettledCents(node) +
// sumReservedFor(subtreeTaskUIDs), compared against envelope.AllocatedCents — same
// strict-less-than blocking condition, same ReservationStore instance (D-10).
```

## State of the Art

| Old Approach | Current Approach | When Changed | Impact |
|--------------|------------------|---------------|--------|
| Project-wide-only spend tracking (`Project.Status.Budget.CostSpentCents`) | Per-node subtree spend DERIVED on demand from descendant Task actuals | This phase (OVR-03), net-new | First sub-Project budget granularity in the codebase; sets precedent for any future per-node accounting need |
| `LoopStatus.CostCents` declared-but-dead | Wired as the per-Task settled-actual-cost carrier | This phase, as a byproduct of OVR-03's design need | Closes one instance of the "wired but never ran" class ahead of being flagged as a defect later |
| `LoopPolicy.Autonomy`/`EvaluatorRef`: carried, zero consumers | Removed entirely; autonomy derived from gate + escalation config | This phase (OVR-04) | Second `LoopPolicy` schema shrink since Phase 49 introduced it — reinforces the project's "grow per consumer, remove when zero" discipline |
| `globalDependentsMapper`: one-hop watch re-enqueue only | + `pkg/dag.ForwardReachable`: full transitive closure, reusable by cull AND rescope | This phase | First transitive-reachability primitive in `pkg/dag` — a natural extension point for any FUTURE feature needing "everything downstream of X" (the freeze/thaw seed will likely reuse it) |
| Halt-class trio (Billing/Failure/Verify) | Halt-class quartet (+ scoped BudgetExhausted) | This phase | Confirms the halt-class pattern generalizes to node-scoped (not just project-scoped) holds — worth naming explicitly in the phase's own code comments for the NEXT consumer (freeze/thaw) |

**Deprecated/outdated:** None — this phase adds and removes fields but doesn't obsolete any existing mechanism wholesale.

## Assumptions Log

| # | Claim | Section | Risk if Wrong |
|---|-------|---------|---------------|
| A1 | `VerificationSpec.Evaluator` (the raw authored CRD field at `task_types.go:129`, distinct from `LoopPolicy.EvaluatorRef`) should ALSO be removed once `VerifyContext.EvaluatorRef` (the envelope field) is stripped, since it would become a zero-consumer stranded field. CONTEXT.md's locked decision names only `LoopPolicy.Autonomy`/`LoopPolicy.EvaluatorRef`; the design note's "strip from LoopPolicy and the envelope" phrase does not explicitly name `VerificationSpec.Evaluator`. | Code Examples (OVR-04 Removal Checklist), Open Questions #1 | If left in place, `VerificationSpec.Evaluator` becomes a THIRD dead-config field of exactly the class this phase exists to eliminate — but removing it exceeds the CONTEXT.md-locked scope and could be seen as scope creep if the planner doesn't confirm it |
| A2 | `LoopStatus.CostCents` is the correct, intended carrier for per-Task settled actual cost, and wiring it (rather than adding a NEW field) is the right minimal design. | Summary, Common Pitfalls #1, Architecture Patterns Pattern 4 | This is MY design recommendation based on precedent (`SystemExperiment.Status.CostCents`'s shape) and the field's own doc comment ("cumulative spend... across all iterations of this loop") — not a locked CONTEXT.md decision. If the planner picks a different field/shape, the derivation logic changes but the PERSIST-02 constraint (no new aggregate on Milestone/Phase) still applies |
| A3 | A new `pkg/dag.ForwardReachable` helper is the right architectural home for the transitive-dependent walk (vs. an inline BFS in `internal/controller`). | Architecture Patterns Pattern 2 | Based on the codebase's own stated preference ("package controller only; do NOT import pkg/dag into this file" applies to depgraph.go's OWN imports, but `pkg/dag` IS imported BY `internal/controller`) and the "Layered Kahn in stdlib... not a graph library" doctrine favoring small, testable, k8s-free graph primitives. If wrong, the walk could instead live directly in `internal/controller/depgraph.go` as a fourth exported function alongside `buildScopeResolver`/`buildGlobalEdges` |
| A4 | Cull's in-flight-pod kill should use `client.Delete(job, DeletePropagationBackground)` directly (mirroring `deleteStaleWaveJobs`), not `DeletePropagationForeground` (used by `tide cancel`'s whole-Project delete) or an `ActiveDeadlineSeconds` patch. | Architecture Patterns Pattern 3 | Inferred from precedent, not verified against any cull-specific test (none exists yet). If Foreground is actually desired (e.g. to guarantee pod termination completes before the refund fires), the refund-ordering logic in Pattern 4 would need to wait on Job deletion completion rather than firing immediately |
| A5 | The new scoped `BudgetExhausted` condition type name should be `ConditionBudgetExhausted` with `ReasonSubtreeBudgetExhausted` (or similar), living on the NODE (Milestone/Phase) rather than reusing `ConditionBudgetBlocked` (which is Project-scoped, keyed to `Project.Spec.Budget`/`IsCapExceeded`). | Architecture Patterns Pattern 1, Code Examples | This is a naming/placement judgment call, not a locked decision — CONTEXT.md's "Claude's Discretion" list explicitly includes "which CRD conditions/reasons carry the new states" |

**If this table is empty:** N/A — see rows above.

## Open Questions (ALL RESOLVED at plan time — 2026-08-06)

> OQ1 → 62-03 D-62-03a (VerificationSpec.Evaluator IS removed; veto fallback documented) ·
> OQ2 → 62-08 D-62-08a (new reconcile branch; ordering closes the race) ·
> OQ3 → 62-02 D-62-02b + 62-05 D-62-05d (first-class tide.tidepool.* attrs; loop.parent_run_id not overloaded) ·
> OQ4 → 62-10 D-62-10c (parallel checkOversightHolds; checkDispatchHolds untouched)

1. **Does OVR-04's removal cascade to `VerificationSpec.Evaluator` (the raw authored field), or only to `LoopPolicy.EvaluatorRef` + `VerifyContext.EvaluatorRef`?**
   - What we know: CONTEXT.md's locked decision text says "LoopPolicy.Autonomy and LoopPolicy.EvaluatorRef are REMOVED." The design note says "Strip from LoopPolicy and the envelope" (envelope = `pkg/dispatch.VerifyContext.EvaluatorRef`, confirmed by the code trail: `ResolveLoopPolicy` sets `LoopPolicy.EvaluatorRef` FROM `spec.Evaluator`, and separately four call sites set `VerifyContext.EvaluatorRef` also FROM `verification.Evaluator` — same source field, two different downstream carriers).
   - What's unclear: whether the raw CRD-authored `VerificationSpec.Evaluator` field itself (task_types.go:129) should be removed too, since after the above two removals it becomes a write-only, zero-read field.
   - Recommendation: surface this explicitly at plan-check or discuss-phase time before Wave 1 lands — removing it is MORE consistent with the project's own anti-dead-config doctrine, but it is outside the CONTEXT.md-locked text and should get an explicit yes/no rather than being silently swept in or silently left dangling.

2. **Where exactly does the "atomic old-cull + new-materialize on rescope approval" (D-01) hook into the existing approve flow?**
   - What we know: `consumeApproveAndResume` (`level_status.go:130`) is the existing approve-annotation consume-and-resume two-step, used by all six planner-tier gate hooks. It explicitly documents "this helper NEVER advances a level to Succeeded... callers must not use this helper as a shortcut past that gate." Materialization of children happens via reporter Jobs (`internal/reporter.MaterializeChildCRDs`), a SEPARATE mechanism from the approve-annotation consume.
   - What's unclear: rescope's approval needs to trigger BOTH the ordinary resume-to-Running AND (atomically, or at least deterministically-sequenced) the cull cascade of the old subtree AND eventual materialization of the new re-planned children — three distinct existing mechanisms that have never been composed together.
   - Recommendation: model this as a NEW reconcile branch (not a reuse of `consumeApproveAndResume` verbatim) that, on observing the rescope-specific approve annotation, (a) calls the cull cascade (Pattern 2/3/4) against the OLD subtree's root, (b) THEN falls through to the ordinary materialization path for the newly-approved re-plan. Sequencing matters: if materialization races ahead of the cull cascade's kill step, a genuinely bad scenario (new children under a phase whose old subtree is still mid-kill) becomes reachable.

3. **What Phoenix-queryable attribute correlates a fan-out sibling group?**
   - What we know: `LabelTidepoolGroup`/`LabelTidepoolRole`/`LabelTidepoolIndex` exist as K8s labels on sibling/reduce CRs (Phase 56), but NOTHING threads a group identifier onto the corresponding OTel spans — each sibling Task's `LoopRunID` is its OWN UID (`task_controller.go:2830` etc.), not a shared group value. `buildLevelEnrichment`'s metadata JSON carries `level`/`name`/`wave_index`/`gate_profile`/`failure_profile`/`failure_halt` — no tidepool key.
   - What's unclear: whether to (a) add a `tidepool_group`/`tidepool_role` key to `buildLevelEnrichment`'s metadata+tags for Task-level AGENT/EVALUATOR spans (cheapest, reuses the existing enrichment plumbing), or (b) thread the group UID into the existing `loop.parent_run_id` attribute (semantically overloads "parent run" to also mean "sibling group," which may confuse the Task-loop's own use of that field for iteration lineage).
   - Recommendation: option (a) — extend `buildLevelEnrichment` (gated on the Task carrying `LabelTidepoolGroup`) — is lower-risk since it doesn't touch the `loop.*` family's existing semantics; needs a plan-time decision and a live Phoenix query proof per D-15.

4. **Should `checkDispatchHolds` grow a node-specific parameter, or should the new cull/rescope/budget checks be a separate parallel function called alongside it at the same five call sites?**
   - What we know: `checkDispatchHolds(ctx, project, level, objName)` today only reads `objName` for LOGGING, not for looking up node-specific state — it's purely Project-scoped.
   - What's unclear: extending its signature to accept the actual node object (so it can check that node's OWN cull/rescope/budget markers) touches all five existing call sites' signatures; a parallel sibling function avoids that but duplicates the "called from these five sites" wiring.
   - Recommendation: a parallel `checkOversightHolds(ctx, node client.Object, ancestors []client.Object) (held bool, result ctrl.Result)` function, called immediately after `checkDispatchHolds` at the same five sites, keeps the existing function's contract stable and matches this codebase's general preference for small single-purpose gate functions over one growing omnibus check.

## Environment Availability

| Dependency | Required By | Available | Version | Fallback |
|------------|------------|-----------|---------|----------|
| Go toolchain | All controller/CLI code | ✓ | 1.26.3 (matches pinned 1.26) | — |
| kind | OVR-05 live proof cluster | ✓ | 0.31.0 (matches pinned v0.31) | — |
| Docker | kind cluster backend | ✓ | 29.5.2, daemon running | — |
| kubectl | Manual verification during proof | ✓ | 1.34.1 (client) | — |
| controller-gen / `make manifests` | CRD schema regeneration (additive fields + Autonomy/EvaluatorRef removal) | Assumed ✓ (Makefile target exists, not independently re-verified this session) | — | — |
| Self-hosted Phoenix chart | D-15's one live Phoenix leg | Not currently running (no live cluster this session); documented recipe exists (`docs/observability.md` §Self-hosted Phoenix, `oci://registry-1.docker.io/arizephoenix/phoenix-helm`) and was live-proven in Phase 54 (`54-SC3-evidence/EVIDENCE.md`) | chart `10.0.1` / appVersion `18.1.0` per docs | Stand up fresh per the documented recipe at proof time — not a blocker, just not pre-verified this session |
| Stub subagent image | D-14's full-stub proof | Referenced in `cmd/stub-subagent/main.go` (exists in-repo) | — | — |
| Anthropic API key | NOT required this phase (D-14: stub subagents only for OVR-05; no billable rescope leg) | N/A | — | — |

**Missing dependencies with no fallback:** none identified.
**Missing dependencies with fallback:** Phoenix is not currently deployed but has a proven, documented stand-up recipe from Phase 54 — no risk, just needs to be executed at proof time.

## Validation Architecture

### Test Framework
| Property | Value |
|----------|-------|
| Framework (Go, Layer A) | Ginkgo v2.28 + Gomega, envtest-backed (`internal/controller/suite_test.go` pattern) |
| Framework (Go, Layer B) | Plain `go test` + kind cluster (`test/integration/kind/*_test.go`) |
| Framework (Python) | pytest (`cmd/tide-langgraph-verifier/verifier/tests/`) |
| Config file | `internal/controller/suite_test.go` (envtest bootstrap, existing — no new framework setup needed) |
| Quick run command | `go test ./internal/controller/... -run TestCullCascade` (or the relevant new test name) |
| Full suite command | `make test-int` (MAKE_EXIT + `^--- FAIL\|^FAIL\s` grep form per CLAUDE.md, never Ginkgo-SUCCESS-only) |

### Phase Requirements → Test Map
| Req ID | Behavior | Test Type | Automated Command | File Exists? |
|--------|----------|-----------|-------------------|-------------|
| OVR-01 | Cull cascade marks transitive dependents Culled, kills Jobs, refunds | unit+envtest (Ginkgo) | `go test ./internal/controller/... -run TestCullCascade` | ❌ Wave 0 — new file `cull_cascade_test.go` |
| OVR-01 | Real pod kill on a live cluster | kind (Layer B) | `make test-int` (new kind spec) | ❌ Wave 0 |
| OVR-02 | Rescope holds dispatch, re-plans, parks unconditionally | unit+envtest | `go test ./internal/controller/... -run TestRescope` | ❌ Wave 0 — new file `rescope_hold_test.go` |
| OVR-03 | Budget envelope enforcement + scoped park + resume | unit+envtest, mirrors `budget_blocked_test.go` | `go test ./internal/controller/... -run TestBudgetEnvelope` | ❌ Wave 0 — new file `budget_envelope_test.go` |
| OVR-04 | Schema removal, golden co-bump | unit (Go) + pytest | `go test ./api/v1alpha3/... ./pkg/dispatch/...` + `make test-langgraph-verifier` | ✅ existing test files to UPDATE (`loop_types_test.go`, `envelope_test.go`, `task_verify_dispatch_test.go`) |
| OVR-05 | Live cluster proof, all three verbs | manual/scripted live proof (not a pytest/Ginkgo assertion) | operator-run kind sequence, evidence captured as `.planning/phases/62-.../*-evidence/` artifacts, per D-14 | ❌ Wave 0 — no automated harness exists for multi-verb live sequences; this is the same manual-evidence-capture shape as Phase 54's SC3 proof |
| OBS-06 | Span attribute presence (deterministic) | unit (Go) | `go test ./pkg/otelai/... ./internal/controller/... -run TestSpan` | ✅ existing `attrs_test.go` pattern to EXTEND |
| OBS-06 | Live Phoenix query recipe | manual, one-time live proof | `GET /v1/projects/<id>/spans?limit=1000` against port-forwarded Phoenix (exact recipe proven in `54-SC3-evidence/EVIDENCE.md`) | ✅ recipe exists from Phase 54, reusable verbatim |

### Sampling Rate
- **Per task commit:** `go test ./internal/controller/... ./pkg/dag/... ./pkg/otelai/... -run <relevant>`
- **Per wave merge:** `make test-int` (full Layer A + Layer B) + `make lint` + `make test-langgraph-verifier`
- **Phase gate:** Full suite green (MAKE_EXIT + zero `^--- FAIL|^FAIL\s`) before `/gsd:verify-work`, PLUS `make verify-dashboard-freshness` if D-13's dashboard display changes land, PLUS the OVR-05 live-cluster proof and OBS-06 live-Phoenix leg as separate evidence artifacts (these are not automatable in CI — same posture as every prior phase's live-proof requirement).

### Wave 0 Gaps
- [ ] `internal/controller/cull_cascade_test.go` — covers OVR-01
- [ ] `internal/controller/rescope_hold_test.go` — covers OVR-02
- [ ] `internal/controller/budget_envelope_test.go` — covers OVR-03
- [ ] `pkg/dag/reachability_test.go` — covers the new `ForwardReachable` primitive (no existing coverage)
- [ ] A new `test/integration/kind/oversight_verbs_test.go` (or similar) for the kind-Layer-B real-pod-kill assertion under OVR-01
- [ ] Framework install: none — Ginkgo/envtest/kind/pytest are all already wired; only new test FILES are needed, not new framework setup

## Security Domain

### Applicable ASVS Categories

| ASVS Category | Applies | Standard Control |
|---------------|---------|-----------------|
| V2 Authentication | No | CLI verbs authenticate via the existing kubeconfig chain (`genericclioptions.NewConfigFlags`) — no new authn surface |
| V3 Session Management | No | N/A — stateless kubectl-style CLI invocations |
| V4 Access Control | Yes | K8s RBAC is the sole authorization layer for all mutating CLI verbs today (`tide cull`/`tide rescope`/`tide budget` patch CRD specs exactly like `tide approve`/`tide cancel`) — no new authz code needed, but RBAC role definitions (if the chart ships a `ClusterRole`) must be extended to cover the new spec fields being patched |
| V5 Input Validation | Yes | `kind/name` CLI argument parsing (D-09) must validate BOTH the kind enum (milestone\|phase\|plan\|task) and the name's DNS-1123 shape BEFORE any apiserver call — reuse `validation.IsDNS1123Label` + the `approveWaveRE`-style pre-validated-regex pattern (WR-07 precedent: a loose parser previously let invalid names reach the apiserver as a confusing 422) |
| V6 Cryptography | No | No new crypto surface — reuses existing kubeconfig TLS |

### Known Threat Patterns for this stack

| Pattern | STRIDE | Standard Mitigation |
|---------|--------|---------------------|
| Confused-deputy across ambiguous kind/name targets (a name that resolves to more than one Kind, e.g. a Phase and a Plan sharing a name) | Spoofing | Mirror `resolveScope`'s own documented WR-04 fix: union+flag collisions rather than silently picking one (`depgraph.go:93-152`'s `collisionNames()` pattern) — for `kind/name` CLI addressing this is naturally avoided since the kind is EXPLICIT in the argument (D-09's whole rationale: "no discovery magic, no bare-name kind inference") |
| Concurrent cull/approve/resume race on the same node | Tampering | `client.MergeFromWithOptimisticLock{}` on every new status-patch call site that could race with an existing gate-consume path (see Common Pitfalls #4) |
| Refund or cull-cascade double-fire on reconcile replay | Repudiation (duplicate/contradictory side effects) | Durable per-attempt/per-generation marker before the side effect fires, mirroring `TidepoolWinnerSettledUID` (see Common Pitfalls #3) |
| A destructive `tide cull`/`tide budget move` invoked without operator awareness of blast radius | Tampering (unintended data/spend loss) | Follow `cancel.go`'s `--dry-run` precedent — CONTEXT.md's own Claude's-Discretion note explicitly suggests "cull should probably echo the cascade scope like `tide cancel --dry-run` does" before the destructive write |
| Span attribute injection via operator-supplied rescope goal text or budget amounts landing raw in span metadata | Tampering / information disclosure | Reuse the existing redact-then-truncate pipeline (`internal/harness/redact.String`) IF any operator-supplied free text (rescope goal snippets) is ever placed in a span attribute value — do not inline raw goal text into `otelai.Metadata`/`Tags` without going through the same D-O5 contract every other span-carried text already follows |

## Sources

### Primary (HIGH confidence — direct repository reads this session)
- `/Users/justinsearles/Projects/tide/internal/controller/depgraph.go` — `buildScopeResolver`, `buildGlobalEdges`, `resolveScope`, `ancestorScopeNames`
- `/Users/justinsearles/Projects/tide/internal/controller/task_controller.go` — `globalDependentsMapper`, `computeGlobalIndegree`, `LoopRunID`/`AttemptID` stamping, Job-naming comments
- `/Users/justinsearles/Projects/tide/internal/controller/failure_halt.go`, `billing_halt.go`, `budget_blocked.go`, `verify_halt.go` — the halt-class trio pattern
- `/Users/justinsearles/Projects/tide/internal/budget/reservation.go`, `tally.go`, `cap.go` — `ReservationStore`, `RollUpUsage`, `IsCapExceeded`/`IsBypassed`
- `/Users/justinsearles/Projects/tide/internal/gates/annotation.go`, `doc.go` — the approve/reject annotation handshake vocabulary and threat-model notes
- `/Users/justinsearles/Projects/tide/internal/controller/level_status.go` — `patchLevelStatus`, `consumeApproveAndResume`, `exhaustVerifyLoop`, the `optimisticLock` doc comment
- `/Users/justinsearles/Projects/tide/cmd/tide/approve.go`, `cancel.go`, `resume.go`, `describe_budget.go`, `subcommands.go`, `root_flags.go` — every existing CLI verb pattern
- `/Users/justinsearles/Projects/tide/api/v1alpha3/loop_types.go`, `task_types.go`, `milestone_types.go`, `project_types.go`, `shared_types.go` — schema precedent, CEL immutability pattern (`task_types.go:90`), Condition/Reason vocabulary
- `/Users/justinsearles/Projects/tide/pkg/dispatch/envelope.go`, `terminal_reason.go` — envelope wire shape, `VerifyContext.EvaluatorRef`
- `/Users/justinsearles/Projects/tide/pkg/otelai/attrs.go` — every span-attribute helper, the `loop.*`/`evaluation.*`/`human_intervention` family doc comments
- `/Users/justinsearles/Projects/tide/internal/controller/span_emission.go` — `synthesizePlannerSpan`, `synthesizeEvaluatorSpan`, `buildLevelEnrichment`, the retroactive-synthesis architecture
- `/Users/justinsearles/Projects/tide/internal/systemloop/experiment_completion.go`, `eval_budget.go` — confirmed zero span emission, `Status.CostCents` settlement hook
- `/Users/justinsearles/Projects/tide/pkg/dag/kahn.go` — confirmed no existing reachability/transitive-closure primitive
- `/Users/justinsearles/Projects/tide/docs/observability.md` — self-hosted Phoenix recipe, sampling caveats, OpenInference attribute reference
- `/Users/justinsearles/Projects/tide/.planning/phases/54-runtime-selection-foundation-observability-gap-closure/54-SC3-evidence/EVIDENCE.md` — the live Phoenix query recipe precedent (`GET /v1/projects/<id>/spans`) to reuse for D-15
- `/Users/justinsearles/Projects/tide/internal/owner/label.go` — `LabelProject`, `LabelTidepoolGroup`, `LabelTidepoolRole` vocabulary
- `/Users/justinsearles/Projects/tide/cmd/dashboard/router_test.go` — the GET-only invariant
- `/Users/justinsearles/Projects/tide/.planning/seeds/freeze-thaw-verb.md`, `protected-paths-rails.md` — out-of-scope boundary confirmation
- `go.mod`, live `go version`/`kind version`/`docker info`/`kubectl version` shell output — environment availability

### Secondary (MEDIUM confidence)
- None — every claim in this document traces to a direct repository or environment read; no WebSearch was used (this phase's domain is entirely internal to the codebase, not an external library/framework question).

### Tertiary (LOW confidence)
- None.

## Metadata

**Confidence breakdown:**
- Standard stack: HIGH — no new dependencies, everything traces to `go.mod`/existing imports
- Architecture (reuse of existing patterns — halt classes, reservation store, span synthesis, CLI verbs): HIGH — every pattern read directly from working, tested code
- Architecture (the three NOVEL pieces — transitive graph walk, subtree spend derivation, sibling-group span correlation): LOW-MEDIUM — no existing implementation to verify against; design directions given are reasoned recommendations (see Assumptions Log), not confirmed facts
- Pitfalls: HIGH — five of six pitfalls are documented incidents from this project's own history (grep-verified); the sixth (CEL immutability) is a direct precedent extension

**Research date:** 2026-08-06
**Valid until:** 30 days (stable internal codebase; no external library drift risk) — re-verify the `Assumptions Log` entries specifically if more than one other phase lands on `internal/budget`, `api/v1alpha3/loop_types.go`, or `pkg/otelai` before this phase starts execution.
