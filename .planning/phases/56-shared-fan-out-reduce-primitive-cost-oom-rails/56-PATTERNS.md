# Phase 56: Shared Fan-Out + Reduce Primitive + Cost/OOM Rails - Pattern Map

**Mapped:** 2026-07-23
**Files analyzed:** 20 (12 production + 3 discretionary wiring + 5 test)
**Analogs found:** 20 / 20 — every touchpoint has an exact same-repo analog (this phase is pure internal-mechanism generalization; RESEARCH.md's own verdict: "no invention, disciplined generalization")

## File Classification

| New/Modified File | Role | Data Flow | Closest Analog | Match Quality |
|---|---|---|---|---|
| `api/v1alpha3/shared_types.go` | model (CRD schema + condition/reason consts) | CRUD | itself — existing `ConditionUnsupportedVendor`/`ConditionBudgetBlocked`/`ConditionFailureHalt` const block (lines ~302-461) | exact |
| `api/v1alpha3/task_types.go` | model (CRD schema) | CRUD | itself — `TaskSpec.DependsOn` field + its two CEL `XValidation` rules (lines 176-187, 376) | exact |
| `internal/controller/tidepool.go` (NEW) | controller (group-readiness resolver) | event-driven | `internal/gates/boundary.go` `BoundaryDetected` (childless-contract shape) — explicitly NOT `computeGlobalIndegree` | role-match (deliberately NOT the nearest-looking function) |
| `internal/controller/tidepool_rails.go` (NEW) | controller (dispatch gate / benign-park) | request-response | `internal/controller/unsupported_vendor.go` `vendorGateCheck` | exact |
| `internal/controller/task_controller.go` | controller (reconcile — wiring the new readiness hook in) | event-driven | itself — `checkReadinessGates` (lines 646-699), the exact call site of `computeGlobalIndegree` this hook sits beside | exact |
| `internal/controller/dispatch_helpers.go` | service (config-chain resolver) | transform | itself — `ResolveProvider`/`resolveVendor`/`ResolveLoopPolicy` (lines 344-693) | exact |
| `internal/budget/reservation.go` | service (accounting) | CRUD | itself — `Reserve`/`Settle`/`Release`/`HasHeadroom`/`RederiveReservations` (whole file) | exact |
| `internal/reporter/materialize.go` | service (child-CRD materialization) | batch | itself — `MaterializeChildCRDs`/`ChildKindAllowlist`/`maxSharedContextBytes` (whole file) | exact |
| `internal/controller/git_writer.go` | controller helper (git branch integration) | batch | itself — `succeededTaskBranches` (lines 43-87) | exact |
| `internal/controller/plan_controller.go` | controller (plan-check re-plan loop — D-10 leg-1 rejection wiring) | event-driven | itself — `repairOrHaltPlan`/`setReplanFindingsAnnotation`/`decodeReplanFindings` (lines 1656-1759) | exact |
| `internal/subagent/common/templates/plan_planner.tmpl` | template (planner prompt) | request-response | itself — `{{if .RepairFindings}}` block (lines 99-103) | exact |
| `dashboard/web/src/components/GlobalExecutionDAGView.tsx` | component (React Flow view) | transform (render) | itself — `computeBands`/`WaveBand`/`WaveBackground` (lines 136-192, 334-349) | exact |
| `cmd/dashboard/api/execution_dag.go` | route (read-only dashboard API) | request-response | itself — `ExecutionDAGHandler.Get` + `planTaskCard` JSON shape | exact |
| `charts/tide/values.yaml` | config (Helm chart values) | — | itself — `subagent.defaults`/`subagent.levels`/`subagent.verify` block (lines 281-355) | exact |
| `cmd/manager/env.go` | config (env-var resolution helpers) | — | itself — `resolvePerLevelModels`/`resolvePerLevelVendors`/`tideHelmProviderDefaults` | exact |
| `internal/controller/tidepool_test.go` (NEW) | test (envtest unit) | — | `internal/controller/unsupported_vendor_test.go` (Set/Idempotent/Clear/NilSafe shape) | exact |
| `internal/controller/tidepool_rails_test.go` (NEW) | test (envtest unit) | — | `internal/controller/budget_blocked_test.go` + `unsupported_vendor_test.go` | exact |
| `internal/controller/git_writer_test.go` (extension) | test (envtest unit) | — | itself — existing `succeededTaskBranches` coverage | exact |
| `api/v1alpha3/schema_test.go` (extension) | test (schema/CEL) | — | itself — `TestLevelOverridesShape`/`TestProjectSpecV1alpha3` shape | exact |
| `test/integration/kind/tidepool_ceiling_test.go` (NEW) | test (Layer B kind, plain go-test) | — | `test/integration/kind/configmap_planner_concurrency_test.go` (`helm template` + `exec.Command` shape) | exact |

## Pattern Assignments

### `internal/controller/tidepool.go` (NEW — controller, event-driven)

**Analog:** `internal/gates/boundary.go` (`BoundaryDetected`) for the childless-contract shape; `internal/controller/task_controller.go` `computeGlobalIndegree` cited **as the anti-pattern to avoid**, not to copy.

**Why not `computeGlobalIndegree`** (`internal/controller/task_controller.go:2014-2062`) — its satisfaction rule is Succeeded-only and PERMANENT on failure:
```go
// internal/controller/task_controller.go:2042-2048
// A coarse ref is satisfied only when ALL member tasks have Succeeded.
for _, member := range memberTasks {
	if statusByName[member] != tideprojectv1alpha3.LevelPhaseSucceeded {
		indegree++
		break // one unsatisfied member in this dep is enough
	}
}
```
Reusing this for the reduce edge would make a Failed-but-tolerated sibling permanently block the reduce even when `minSuccess` is met by the others. D-08 requires a structurally distinct all-terminal+minSuccess rule — write a new function, never bend this one.

**Childless-contract shape to copy** (`internal/gates/boundary.go:58-91`):
```go
// Childless contract: returns (false, nil) when the filtered child set is
// empty. "All children Succeeded" is vacuously true on an empty set, but a
// vacuous boundary is NOT a real boundary...
matched := 0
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

**New function shape** (from RESEARCH.md, verified against the codebase's actual constant names — `tideprojectv1alpha3.LevelPhaseSucceeded`/`LevelPhaseFailed`):
```go
func (r *TaskReconciler) computeTidepoolReadiness(siblings []tideprojectv1alpha3.Task, minSuccess int) (ready, groupFailed bool) {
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

**Group-failure propagation — ride the existing implicit mechanism, do not invent a new one.** There is NO explicit "mark parent Failed" code path anywhere in `plan_controller.go`/`phase_controller.go`/`milestone_controller.go` today — `gates.BoundaryDetected` simply never returns `true` while any child's `Status.Phase != Succeeded` (see the exact loop above). Stamp the reduce CR `Status.Phase = LevelPhaseFailed` directly (same as any ordinary Task failure) when `groupFailed` is true; the parent's existing `gates.BoundaryDetected(ctx, r.Client, plan, "Task")` call already denies succession forever — zero new propagation code. **Open Question 1 in RESEARCH.md flags this reading should be confirmed at plan-check time**, not re-litigated here.

**Wiring point** (where this new function gets *called* — `internal/controller/task_controller.go:646-699`, `checkReadinessGates`):
```go
// internal/controller/task_controller.go:669-699
indegree := r.computeGlobalIndegree(ctx, *task, allProjectTasks, planList.Items, phaseList.Items, msList.Items)
if indegree > 0 {
	patch := client.MergeFrom(task.DeepCopy())
	task.Status.Phase = tideprojectv1alpha3.LevelPhasePending
	meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{
		Type:    tideprojectv1alpha3.ConditionReconciling,
		Status:  metav1.ConditionTrue,
		Reason:  tideprojectv1alpha3.ReasonAwaitingDispatch,
		Message: fmt.Sprintf("Waiting for %d predecessor(s) to complete", indegree),
		LastTransitionTime: metav1.Now(),
	})
	if err := r.Status().Patch(ctx, task, patch); err != nil {
		return taskGateResult{}, err
	}
	return taskGateResult{shouldHalt: true, result: ctrl.Result{RequeueAfter: 10 * time.Second}}, nil
}
```
The tidepool-readiness consult is a **sibling branch inside this same function**, gated on `task.Spec.Tidepool.Reduce != nil` (only reduce CRs consult it) — never folded into the `computeGlobalIndegree` call above it. Mirrors the existing pattern of parking with a bounded `RequeueAfter` while unready.

---

### `internal/controller/tidepool_rails.go` (NEW — controller, request-response)

**Analog:** `internal/controller/unsupported_vendor.go` — copy the `vendorGateCheck` shape **verbatim in structure**, substituting Type/Reason and the maxShape/aggregate-cap predicate.

**Full precedent** (`internal/controller/unsupported_vendor.go:132-167`):
```go
func vendorGateCheck(
	ctx context.Context,
	c client.Client,
	recorder record.EventRecorder,
	obj client.Object,
	conditions *[]metav1.Condition,
	vendor, level string,
) (parked bool, res ctrl.Result, err error) {
	if !vendorGate(vendor) {
		before, ok := obj.DeepCopyObject().(client.Object)
		if !ok {
			return true, ctrl.Result{}, fmt.Errorf("vendorGateCheck: %T does not implement client.Object", obj)
		}
		patch := client.MergeFrom(before)
		if setUnsupportedVendorCondition(conditions, vendor, level) {
			if pErr := c.Status().Patch(ctx, obj, patch); pErr != nil {
				return true, ctrl.Result{}, fmt.Errorf("patch UnsupportedVendor condition: %w", pErr)
			}
			if recorder != nil {
				recorder.Event(obj, corev1.EventTypeWarning, tideprojectv1alpha3.ReasonUnsupportedVendor, unsupportedVendorMessage(vendor, level))
			}
		}
		return true, ctrl.Result{RequeueAfter: 30 * time.Second}, nil
	}
	before, ok := obj.DeepCopyObject().(client.Object)
	if !ok {
		return false, ctrl.Result{}, nil
	}
	patch := client.MergeFrom(before)
	if clearUnsupportedVendorCondition(conditions) {
		if pErr := c.Status().Patch(ctx, obj, patch); pErr != nil {
			logf.FromContext(ctx).Error(pErr, "could not clear UnsupportedVendor condition (non-fatal)")
		}
	}
	return false, ctrl.Result{}, nil
}
```

**Idempotent set/clear helper pair to mirror** (`internal/controller/unsupported_vendor.go:81-115`):
```go
func setUnsupportedVendorCondition(conditions *[]metav1.Condition, vendor, level string) bool {
	existing := meta.FindStatusCondition(*conditions, tideprojectv1alpha3.ConditionUnsupportedVendor)
	if existing != nil && existing.Status == metav1.ConditionTrue {
		return false // idempotent
	}
	meta.SetStatusCondition(conditions, metav1.Condition{
		Type: tideprojectv1alpha3.ConditionUnsupportedVendor, Status: metav1.ConditionTrue,
		Reason: tideprojectv1alpha3.ReasonUnsupportedVendor, Message: unsupportedVendorMessage(vendor, level),
		LastTransitionTime: metav1.Now(),
	})
	return true
}
```
Use this exact shape for **two distinct** new condition types per D-10/Pitfall 8 — never one combined condition:
- `TidepoolShapeParked` (config-declared shape over `maxShape` — leg 2 of D-10, benign park, 30s requeue)
- `TidepoolWaveCapHeld` (per-wave aggregate cap breach — leg 3 of D-10, HOLD-the-group, mirrors `checkDispatchHolds`' shape below)

**Aggregate-cap HOLD should slot into the existing hold-chain shape** (`internal/controller/dispatch_helpers.go:997-1046`, `checkDispatchHolds`):
```go
// internal/controller/dispatch_helpers.go:1010-1017
if checkFailureHalt(project) {
	logf.FromContext(ctx).V(1).Info("dispatch held: project failure halt (conservative profile)", ...)
	return true, ctrl.Result{RequeueAfter: 30 * time.Second}
}
```
Add a new `checkTidepoolWaveCapHeld`-style predicate as one more entry in this same ordered chain (after the existing five holds), returning the same `(held bool, result ctrl.Result)` shape — do not invent a new hold-check signature.

**Distinct-gate discipline (Pitfall 8):** never combine the rails check (`maxShape`/aggregate-cap) with `budget.ReservationStore.HasHeadroom` (`internal/budget/reservation.go:155`) in one condition — keep two independently diagnosable Reasons, mirroring how `checkBudgetBlocked` and `checkFailureHalt` are already two separate checks in `checkDispatchHolds`.

---

### `internal/budget/reservation.go` (MODIFY — service, CRUD)

**Analog:** itself — extend `ReservationStore`, do not replace it.

**Existing per-UID reserve/settle/release** (`internal/budget/reservation.go:79-104`):
```go
func (s *ReservationStore) Reserve(taskUID string, estimatedCents int64) {
	if s == nil {
		return
	}
	s.m.Store(taskUID, estimatedCents)
}
func (s *ReservationStore) Settle(taskUID string) { if s == nil { return }; s.m.Delete(taskUID) }
func (s *ReservationStore) Release(taskUID string) { if s == nil { return }; s.m.Delete(taskUID) }
```

**D-13's "atomic whole-shape reservation" is just N+1 calls to the existing `Reserve` inside ONE materialization reconcile** (no new locking needed — a single Go function body already guarantees no intervening reconcile observes a partial reservation, since the in-process `sync.Map` is only visible within this process):
```go
for _, siblingUID := range siblingUIDs {
	reservations.Reserve(siblingUID, perSiblingEstimateCents)
}
reservations.Reserve(reduceUID, reduceEstimateCents) // 0 for the deterministic strategy
```

**HasHeadroom's permissive-when-uncapped default** (`internal/budget/reservation.go:155-177`) — reuse this unmodified for the budget leg of D-13's "refused before any spend," but keep it a SEPARATE check from the maxShape/aggregate-cap rail (see Pitfall 8 above):
```go
func (s *ReservationStore) HasHeadroom(project *tidev1alpha3.Project, estimatedCents int64) bool {
	if s == nil { return true }
	if project == nil { return true }
	// ... tightest-configured-cap logic, returns true (permissive) when no cap set
	committed := project.Status.Budget.CostSpentCents + s.TotalReserved()
	return committed+estimatedCents < capCents
}
```

**RederiveReservations extension point** (`internal/budget/reservation.go:195-224`) — the crash-mid-batch security finding (RESEARCH §Known Threat Patterns) requires this restart-rederivation to also recognize tidepool-group reservation labels, same skip-System-loop-Jobs discipline already present:
```go
if job.Labels[levelLabel] == systemLevel {
	continue // T-55-21: eval-pool spend never rederives into production store
}
```

---

### `internal/reporter/materialize.go` (MODIFY — service, batch)

**Analog:** itself — `MaterializeChildCRDs`, extend with a pre-check, never fork a parallel path.

**Kind-allowlist + oversized-blob pre-flight** (`internal/reporter/materialize.go:198-213`) — the tidepool fan-out block's `maxShape` rail check slots in as one more pre-flight loop over `children`, BEFORE any `Create`, same "abort whole batch on violation" posture:
```go
func MaterializeChildCRDs(ctx context.Context, c client.Client, scheme *runtime.Scheme, parent metav1.Object, children []pkgdispatch.ChildCRDSpec) error {
	for _, child := range children {
		if !ChildKindAllowlist[child.Kind] {
			return fmt.Errorf("MaterializeChildCRDs: kind %q not in allowlist ...")
		}
		if len(child.SharedContext) > maxSharedContextBytes {
			return fmt.Errorf("MaterializeChildCRDs: child %q SharedContext size %d bytes exceeds maxSharedContextBytes (%d) ...")
		}
	}
	for _, child := range children {
		// ... typed unmarshal per Kind, stampParentRef, StampProjectLabel, EnsureOwnerRef, Create (AlreadyExists = idempotent success)
	}
	return nil
}
```
D-10 leg 1 (planner-emitted shape over `maxShape`) is a REJECT of this whole batch — reuse the same "return an error before any Create" posture, then route that error through the plan-level re-plan loop (see `plan_controller.go` below) rather than surfacing it as a hard materialization failure.

**AlreadyExists-is-idempotent-success convention** (line 297-302) — the N sibling + 1 reduce CRs materialize through this exact loop; no new idempotency mechanism needed:
```go
if err := c.Create(ctx, obj); err != nil {
	if !apierrors.IsAlreadyExists(err) {
		return fmt.Errorf("MaterializeChildCRDs: create %s/%s: %w", child.Kind, child.Name, err)
	}
	// AlreadyExists: idempotent success (SUB-03 / Pitfall F).
}
```

**Pitfall 3 (partial-batch race) is already handled by the existing `ChildCount` gate** — no new mechanism, just verify `ChildCount` for a tidepool counts ALL of (siblings + reduce): `internal/controller/plan_controller.go:933-961` (excerpted below) already tolerates a partially-materialized batch.

---

### `internal/controller/git_writer.go` (MODIFY — controller helper, batch)

**Analog:** itself — `succeededTaskBranches`, needs a winner-only exclusion filter (D-07), not new branch-creation machinery (branch-per-sibling already exists via `pkg/git.TaskBranchName`/`AddWorktree`, untouched).

**The function requiring the new filter** (`internal/controller/git_writer.go:43-87`, unconditional today):
```go
func succeededTaskBranches(ctx context.Context, c client.Client, ns, projectName string) ([]string, error) {
	var tasks tideprojectv1alpha3.TaskList
	if err := c.List(ctx, &tasks, client.InNamespace(ns), client.MatchingLabels{owner.LabelProject: projectName}); err != nil {
		return nil, err
	}
	pausedPlans := make(map[string]bool)
	for i := range tasks.Items {
		if _, paused := tasks.Items[i].Labels[owner.LabelWavePaused]; paused {
			pausedPlans[tasks.Items[i].Spec.PlanRef] = true
		}
	}
	var branches []string
	for i := range tasks.Items {
		t := &tasks.Items[i]
		if t.Status.Phase != tideprojectv1alpha3.LevelPhaseSucceeded || pausedPlans[t.Spec.PlanRef] {
			continue
		}
		branches = append(branches, pkggit.TaskBranchName(string(t.UID)))
	}
	sort.Strings(branches)
	return branches, nil
}
```
**Required change (Pitfall 2 in RESEARCH.md, Assumption A2):** add a `continue` for any Task carrying the tidepool-sibling label (EXCLUDE all tidepool-sibling Tasks from this list by default — only the reduce CR's own branch contributes to the run branch). This means the deterministic reduce strategy needs a minimal git-writing capability (mint/point a branch even without an LLM Job) so `succeededTaskBranches`-equivalent coverage for the reduce CR is never empty — flagged explicitly in RESEARCH.md as a Claude's-Discretion item that must be resolved before the D-14.2 billable proof, or the proof will silently integrate loser branches.

**Consumption site (unchanged structurally — just fed a filtered list)** — `internal/controller/plan_controller.go:2163-2177`:
```go
branches, bErr := succeededTaskBranches(ctx, r.Client, plan.Namespace, project.Name)
if bErr != nil {
	return ctrl.Result{}, true, fmt.Errorf("compute cumulative succeeded-task branches: %w", bErr)
}
if err := triggerWaveIntegrationJob(ctx, r.Client, r.Scheme, plan, project, waveNum, branches, r.Deps.TidePushImage, r.sharedPVCName(), r.Deps.HelmProviderDefaults); err != nil {
	return ctrl.Result{}, true, err
}
```

**Per-Task branch mechanism already exists, untouched** (`pkg/git/worktree.go:30-32`):
```go
func TaskBranchName(taskUID string) string {
	return "tide/wt-" + taskUID
}
```

---

### `internal/controller/dispatch_helpers.go` (MODIFY — service, transform)

**Analog:** itself — `ResolveProvider`/`resolveVendor`/`ResolveLoopPolicy`. Copy this three-tier precedence chain shape for the new shape/rails resolver (e.g. `ResolveTidepoolRails`).

**The exact chain shape to copy** (`internal/controller/dispatch_helpers.go:417-464`, `ResolveProvider`):
```go
func ResolveProvider(project *tideprojectv1alpha3.Project, level string, helmDefaults ProviderDefaults) pkgdispatch.ProviderSpec {
	key := levelOverrideKey(level)
	var levelCfg *tideprojectv1alpha3.LevelConfig
	if project != nil {
		switch key {
		case "milestone": levelCfg = project.Spec.Subagent.Levels.Milestone
		case "phase":     levelCfg = project.Spec.Subagent.Levels.Phase
		case "plan":      levelCfg = project.Spec.Subagent.Levels.Plan
		case "task":      levelCfg = project.Spec.Subagent.Levels.Task
		}
	}
	var model string
	switch {
	case levelCfg != nil && levelCfg.Model != "":
		model = levelCfg.Model
	case project != nil && project.Spec.Subagent.Model != "":
		model = project.Spec.Subagent.Model
	default:
		if helmDefaults.Models != nil {
			model = helmDefaults.Models[key]
		}
	}
	return pkgdispatch.ProviderSpec{Vendor: resolveVendor(project, level, helmDefaults), Model: model, Params: params}
}
```
Mirror for the fanout rails resolver: `Levels.<overrideKey>.MaxShape → Spec.Fanout.MaxShape → helmDefaults.MaxShapes[key] → compiled default`.

**`ResolveLoopPolicy`'s per-level clamp-vs-default branching** (`internal/controller/dispatch_helpers.go:652-693`) is the closest analog for how the aggregate-cap default should vary by level (task-level fan-out likely needs a higher default ceiling than plan/phase-level):
```go
maxIter := spec.MaxIterations
switch level {
case "task":
	if maxIter == 0 && chartLevel.MaxIterations > 0 { maxIter = chartLevel.MaxIterations }
case "plan":
	if maxIter == 0 && chartLevel.MaxIterations > 0 { maxIter = chartLevel.MaxIterations } else if maxIter == 0 { maxIter = 1 }
case "phase", "milestone", "project":
	maxIter = 0 // D-07: no repair branch at these levels
}
```

**D-10 leg-1 rejection routing (planner-over-ceiling) — Claude's Discretion, Open Question 3 in RESEARCH.md:** whether the synthetic "fan-out shape rejected" finding shares `repairOrHaltPlan`'s existing `LoopPolicy.MaxIterations` counter or needs its own. Default recommendation: share the SAME counter (simplest; matches the "one plan-level loop, not a parallel bespoke system" doctrine SYS-02 states elsewhere) — confirm at plan-check if this double-consumption proves problematic in the live proof.

---

### `internal/controller/plan_controller.go` (MODIFY — controller, event-driven)

**Analog:** itself — the `ChildCount`-gated succession this generalizes needs ZERO changes (the reduce CR becomes one more counted child transparently); the re-plan loop is what D-10 leg-1 rides.

**`ChildCount`-gated succession — confirmed generalizes for free** (`internal/controller/plan_controller.go:933-961`):
```go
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
Since `EnvelopeOut.ChildCount` (`pkg/dispatch/envelope.go:546`, `ChildCount: len(out.ChildCRDs)`) already counts every emitted `ChildCRDSpec` including the tidepool's N siblings + 1 reduce, this gate needs literally no code change — it is the exact D-03 "ChildCount generalization" the phase requires.

**The re-plan feedback loop D-10 leg-1 rides** (`internal/controller/plan_controller.go:1656-1759`):
```go
func (r *PlanReconciler) setReplanFindingsAnnotation(ctx context.Context, plan *tideprojectv1alpha3.Plan, out pkgdispatch.EnvelopeOut) error {
	var findings []pkgdispatch.Finding
	if out.Verdict != nil {
		findings = out.Verdict.Findings
	}
	bounded := boundedRepairFindings(findings)
	// ... marshal onto replanFindingsAnnotation, r.Patch
}

func (r *PlanReconciler) repairOrHaltPlan(ctx context.Context, plan *tideprojectv1alpha3.Plan, project *tideprojectv1alpha3.Project, out pkgdispatch.EnvelopeOut) (ctrl.Result, error) {
	policy := ResolveLoopPolicy(project, plan, nil, "plan", r.Deps.VerifyDefaults)
	// ... stall check, then MaxIterations boundary, else dispatchPlanRepair
	if int(plan.Status.LoopStatus.Iteration) >= int(policy.MaxIterations) {
		return r.exhaustPlanVerifyLoop(ctx, plan, project, out, "...")
	}
	return r.dispatchPlanRepair(ctx, plan, project, out)
}
```
For D-10 leg 1, construct a synthetic `pkgdispatch.Finding{Dimension: "fanOutShape", Severity: "blocker", Evidence: "requested N=8, ceiling=5"}` and drive it through this SAME `setReplanFindingsAnnotation` → `repairOrHaltPlan` path — no real verifier ran, but the annotation/iteration machinery does not care about the finding's origin.

---

### `internal/subagent/common/templates/plan_planner.tmpl` (MODIFY — template, request-response)

**Analog:** itself — the `{{if .RepairFindings}}` block is the exact scope-explicit injection pattern D-11 needs for the per-shape ceiling.

**Existing block to extend** (`internal/subagent/common/templates/plan_planner.tmpl:96-103`):
```
{{if .SharedContext}}
{{.SharedContext}}
{{end}}
{{- if .RepairFindings}}
A prior plan-check attempt was rejected — this is your one re-plan attempt.
Address EVERY finding below in the fresh plan, not just the first one:
{{range .RepairFindings}}  - [{{.Severity}}/{{.Confidence}}] {{.Summary}}
{{end}}{{end}}
```
Per D-11 and CLAUDE.md's Opus-4.8 literal-instruction guidance, add a new block with the SAME explicit-scope discipline used by the existing WHY-annotated directives in this file (e.g. lines 40-45, 64-67, 78-81, 87-90 — every load-bearing directive in this template carries a `{{/* WHY: ... */}}` comment explaining why removing it breaks something):
```
{{/* WHY: fan-out ceiling injection — the planner MUST know the per-shape rail
     before authoring a fan-out block, or D-10's REJECT/re-plan cycle fires on
     every wide-shape attempt instead of being the rare backstop. */ -}}
{{if .TidepoolMaxShape}}
Any fan-out block you emit must request N <= {{.TidepoolMaxShape}}. Requesting
more will be rejected and cost you your one re-plan attempt.
{{end}}
```
Note the `.RepairFindings` field is rendered orchestrator-side (Go `text/template`, never Python) — same doctrine the ceiling injection must follow (`ResolveLoopPolicy`/config-chain resolved BEFORE template render, injected as a struct field).

---

### `charts/tide/values.yaml` (MODIFY — config)

**Analog:** itself — `subagent.defaults`/`subagent.levels`/`subagent.verify` block, the exact `defaults: {...}` + `levels: {<level>: {...}}` shape to mirror for `fanout:`.

**Shape to mirror** (`charts/tide/values.yaml:281-355`):
```yaml
subagent:
  defaults:
    image: ghcr.io/jsquirrelz/tide-claude-subagent
    model: claude-sonnet-4-6
    vendor: anthropic
  levels:
    milestone:
      model: claude-opus-4-8
    task:
      model: claude-haiku-4-5
  verify:
    model: ""
    vendor: ""
    posture: auto
    levels:
      task:
        enabled: true
        maxIterations: 3
        onExhaustion: requireApproval
```
New block (Claude's Discretion on exact names, per CONTEXT.md):
```yaml
fanout:
  defaults:
    maxShape: <compiled default, e.g. 5>
    aggregateCap: <compiled default>
  levels:
    task:
      maxShape: ...
```
**Top-of-file convention note** (`charts/tide/values.yaml:1-14`) — this file is hand-maintained and copied back over helmify's regenerated output; any new tunable here needs the matching `internal/config.Load` wiring (Pitfall 6 — `make manifests` zero-diff discipline applies to the CRD side, not this ConfigMap side, but the render-test precedent below still applies).

---

### `cmd/manager/env.go` (MODIFY — config)

**Analog:** itself — `resolvePerLevelModels`/`resolvePerLevelVendors`/`tideHelmProviderDefaults`, the exact env-var-per-level resolution shape.

**Shape to mirror** (`cmd/manager/env.go:79-135`):
```go
func resolvePerLevelModels() map[string]string {
	return map[string]string{
		"milestone": envOrDefault("TIDE_DEFAULT_MODEL_MILESTONE", "claude-opus-4-8"),
		"phase":     envOrDefault("TIDE_DEFAULT_MODEL_PHASE", "claude-sonnet-4-6"),
		"plan":      envOrDefault("TIDE_DEFAULT_MODEL_PLAN", "claude-sonnet-4-6"),
		"task":      envOrDefault("TIDE_DEFAULT_MODEL_TASK", "claude-haiku-4-5"),
	}
}

func atoiOrDefault(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" { return fallback }
	n, err := strconv.Atoi(v)
	if err != nil { return fallback }
	return n
}
```
New helpers: `resolvePerLevelMaxShapes()`/`resolvePerLevelAggregateCaps()` using `atoiOrDefault` (already exists, reuse directly) keyed by `TIDE_FANOUT_MAXSHAPE_<LEVEL>`/`TIDE_FANOUT_AGGREGATE_CAP` per the Recommended Project Structure in RESEARCH.md. Wire into a `tideHelmProviderDefaults`-sibling struct construction, called once at manager startup exactly like the existing `ProviderDefaults` build.

---

### `dashboard/web/src/components/GlobalExecutionDAGView.tsx` (MODIFY — component, transform/render)

**Analog:** itself — `computeBands`/`WaveBand`/`WaveBackground`, the exact grouped-bounding-box + status-driven visual signal pattern to mirror for the tidepool hull.

**Grouping + bounding-box shape to mirror** (`dashboard/web/src/components/GlobalExecutionDAGView.tsx:151-192`):
```typescript
function computeBands(nodes: Node[], waveMap: Map<string, number>): WaveBand[] {
  const grouped = new Map<number, Node[]>();
  for (const n of nodes) {
    const w = waveMap.get(n.id);
    if (w === undefined) continue;
    if (!grouped.has(w)) grouped.set(w, []);
    grouped.get(w)!.push(n);
  }
  const bands: WaveBand[] = [];
  for (const [w, ns] of grouped.entries()) {
    const xs = ns.map((n) => n.position.x);
    // ... minX/minY/maxX/maxY bounding box with PADDING
    let failedCount = 0;
    for (const n of ns) {
      const data = n.data as TaskNodeData | undefined;
      if (data && FAILED_TASK_STATUSES.has(data.status)) failedCount += 1;
    }
    bands.push({ waveIndex: w, bounds: {...}, taskCount: ns.length, failedCount });
  }
  return bands.sort((a, b) => a.waveIndex - b.waveIndex);
}
```
Mirror this exact shape for `computeTidepoolHulls(nodes, groupIdMap)` — group by the new tidepool group-ID label instead of `waveIndex`, producing a hull/tint region plus a badge payload (strategy, minSuccess, sibling tally) on the reduce node, per D-16. Reuse `<WaveBackground>`'s existing `ViewportPortal` rendering approach (imported at line 18) rather than a new SVG layer.

**Node data building precedent** (`buildExecutionGraph`, lines 76-112) — siblings render as ordinary task nodes for free (they're real CRs with the same `TaskNodeData` shape); only the reduce node needs an additive badge field on its `data` payload.

---

### `cmd/dashboard/api/execution_dag.go` (MODIFY — route, request-response)

**Analog:** itself — `ExecutionDAGHandler.Get`, additive JSON fields on the existing `planTaskCard` shape.

**Existing handler shape** (`cmd/dashboard/api/execution_dag.go:60-134`):
```go
func (h *ExecutionDAGHandler) Get(w http.ResponseWriter, r *http.Request) {
	// list Tasks by owner.LabelProject, list Waves for waveByTask map
	cards := make([]planTaskCard, 0, len(tasks.Items))
	for i := range tasks.Items {
		tk := &tasks.Items[i]
		cards = append(cards, planTaskCard{
			Name: tk.Name, Phase: phase, WaveIndex: waveByTask[tk.Name],
			Attempt: tk.Status.Attempt, DependsOn: deps,
		})
	}
	sort.Slice(cards, func(i, j int) bool { /* waveIndex ASC, name ASC */ })
	writeJSON(w, http.StatusOK, projectExecutionDAGResponse{ProjectName: name, Tasks: cards})
}
```
Add `TidepoolGroupID`/`ReduceStrategy`/`ReduceMinSuccess` (omitempty) fields to `planTaskCard`, populated from the Task's tidepool label/spec when present — same GET-only, zero-mutation contract (`DASH-05`, stated in the file's own header comment) applies unchanged.

## Shared Patterns

### Config-breach benign PARK (D-10 leg 2)
**Source:** `internal/controller/unsupported_vendor.go:56-167` (whole file — `vendorGate`/`setUnsupportedVendorCondition`/`clearUnsupportedVendorCondition`/`vendorGateCheck`)
**Apply to:** `internal/controller/tidepool_rails.go`'s config-declared-over-`maxShape` leg. Copy the idempotent-set / idempotent-clear / 30s-requeue / nil-safe-recorder shape exactly; only the condition Type/Reason strings and the boolean predicate change.

### Distinct hold-chain entry (D-10 leg 3, aggregate cap)
**Source:** `internal/controller/dispatch_helpers.go:997-1046` (`checkDispatchHolds`)
**Apply to:** New `checkTidepoolWaveCapHeld`-style predicate, inserted as one more ordered entry in this exact hold chain (same `(held bool, result ctrl.Result)` signature, same `RequeueAfter` idiom), consulted at every dispatch site that already calls `checkDispatchHolds`.

### Group-failure blocks succession (D-08/D-09 "parent fails normally")
**Source:** `internal/gates/boundary.go:58-150` (`BoundaryDetected`)
**Apply to:** No new code beyond stamping the reduce CR `Status.Phase = LevelPhaseFailed`. Every parent reconciler's succession check already denies `BoundaryDetected` while any child (now including the reduce CR) is non-Succeeded — reuse verbatim.

### Materialize-then-rederive (siblings + reduce are ordinary same-Kind CRs)
**Source:** `internal/reporter/materialize.go` (whole file) + `pkg/dag/kahn.go` `ComputeWaves` (lines 46-97, unmodified)
**Apply to:** Every tidepool materialization path (planner-emitted, config-declared, or controller-initiated N=2 for Phase 57's shadow-pair). No caching, no special-casing — `ComputeWaves` treats the reduce CR's N-entry `DependsOn` list identically to any ordinary multi-dependency node.

### Precedence-chain config resolution
**Source:** `internal/controller/dispatch_helpers.go:344-464` (`levelOverrideKey`/`resolveVendor`/`ResolveProvider`)
**Apply to:** Any new `ResolveTidepoolRails`-style function — `Levels.<overrideKey>.<field> → Spec.Fanout.<field> → helmDefaults.<field> → compiled default`, same switch-over-`levelOverrideKey` shape.

### Whole-shape reservation via existing per-UID store
**Source:** `internal/budget/reservation.go:79-134` (`Reserve`/`Settle`/`Release`/`TotalReserved`)
**Apply to:** Group materialization (N+1 `Reserve` calls in one reconcile pass) and per-sibling/reduce completion (existing `Settle`/`Release`, unchanged call sites).

## No Analog Found

None. Every touchpoint in this phase has an exact, recently-shipped, same-repository precedent (RESEARCH.md's own conclusion: "the engineering risk is not how do we build fan-out — it's which existing function must NOT be touched"). The two functions that must be explicitly NOT reused as-is are documented above as anti-patterns rather than analogs:
- `computeGlobalIndegree` (`internal/controller/task_controller.go:2014`) — Succeeded-only satisfaction, permanently blocks on Failed; wrong for the all-terminal+minSuccess tidepool edge class.
- `succeededTaskBranches` (`internal/controller/git_writer.go:54`) — unconditional merge-all; needs a winner-only exclusion filter before it can safely consume tidepool sibling output.

## Metadata

**Analog search scope:** `internal/controller/`, `internal/budget/`, `internal/reporter/`, `internal/gates/`, `internal/subagent/common/templates/`, `pkg/dag/`, `pkg/dispatch/`, `pkg/git/`, `api/v1alpha3/`, `dashboard/web/src/components/`, `cmd/dashboard/api/`, `cmd/manager/`, `charts/tide/`, `test/integration/kind/`
**Files scanned (Read in full or targeted offset/limit):** 24 (`internal/gates/boundary.go`, `internal/controller/unsupported_vendor.go` + its `_test.go`, `internal/controller/git_writer.go`, `internal/budget/reservation.go`, `internal/controller/failure_halt.go`, `internal/controller/budget_blocked.go`, `internal/controller/task_controller.go` [2 targeted ranges], `internal/controller/plan_controller.go` [3 targeted ranges], `internal/controller/dispatch_helpers.go` [3 targeted ranges], `pkg/dag/kahn.go`, `pkg/dispatch/childcrd.go`, `pkg/dispatch/envelope.go` [grep], `internal/reporter/materialize.go`, `api/v1alpha3/task_types.go` [2 ranges], `api/v1alpha3/project_types.go` [1 range + grep], `api/v1alpha3/loop_types.go` [1 range], `internal/subagent/common/templates/plan_planner.tmpl`, `dashboard/web/src/components/GlobalExecutionDAGView.tsx` [2 ranges], `cmd/dashboard/api/execution_dag.go`, `charts/tide/values.yaml` [2 ranges], `cmd/manager/env.go`, `pkg/git/worktree.go`, `test/integration/kind/configmap_planner_concurrency_test.go`)
**Pattern extraction date:** 2026-07-23
