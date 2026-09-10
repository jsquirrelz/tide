# Phase 59: Generate-and-Filter at Planner Seams - Pattern Map

**Mapped:** 2026-08-01
**Files analyzed:** 28 (new + modified)
**Analogs found:** 26 / 28 (2 genuinely novel, flagged below with the closest partial precedent)

RESEARCH.md already did deep line-verified analog identification for this phase (its Code
Examples / Sources sections). This file re-verifies those citations against the current
tree, adds the excerpts RESEARCH.md only named, and resolves two gaps RESEARCH.md flagged
as unconfirmed (Assumption A3: `milestone_planner.tmpl`/`phase_planner.tmpl` do **not**
share `plan_planner.tmpl`'s `FanoutMaxShape`/`Rung` block structure — read directly below).

## File Classification

| New/Modified File | Role | Data Flow | Closest Analog | Match Quality |
|---|---|---|---|---|
| `internal/controller/tidepool.go` (new `reduceStrategyFilter` case + `pickFilterWinner`) | controller | event-driven (reconcile fan-out/reduce) | `internal/controller/tidepool.go` `dispatchTidepoolReduce`/`pickQuorumWinner` (same file, extend) | exact |
| `internal/controller/tidepool_filter_test.go` (or extend `tidepool_test.go`) | test | — | `internal/controller/tidepool_test.go` | exact |
| `internal/controller/hosting_chain.go` (new `ensureRungHostingChain`) | controller | CRUD (scratch CR create) | `internal/controller/tidepool.go` `resolveRungWinnerParent` (read-path mirror) + `internal/controller/task_controller.go` `expandConfigDeclaredTidepool` (create-idiom) | role-match (novel capability, proven idioms) |
| `internal/controller/hosting_chain_test.go` | test | — | `internal/controller/tidepool_test.go`, `task_controller_test.go` | role-match |
| `internal/controller/tidepool_rails.go` (extend `ensureTidepoolGroupReservation`'s `total` formula) | controller | transform (budget) | same file, same function (extend, not new) | exact |
| `internal/controller/tidepool_rails_test.go` | test | — | same file's existing table tests | exact |
| `internal/controller/dispatch_helpers.go` (new `ResolveGenerateFilterRails`-style resolver, or extend `ResolveTidepoolRails`) | controller | transform (config resolution) | `internal/controller/dispatch_helpers.go` `ResolveTidepoolRails` (lines 560-589) | exact |
| `internal/controller/level_verify.go` (extract/reuse loop-status stamping for D-08) | controller | transform | `internal/controller/level_verify.go` `applyLevelLoopStatus` (lines 617-645) | exact |
| `internal/controller/artifact_push.go` (salvage-record staging-map entries for round candidates) | controller | CRUD (git-as-artifact-store) | `internal/controller/artifact_push.go` `stageEntry`/`ensureTaskEntries` (lines 278-321) | exact |
| `api/v1alpha3/plan_types.go` (add `GenerateFilter` field to `PlanSpec`) | model (CRD type) | CRUD | same file, `PlanSpec` (lines 24-58) | exact |
| `api/v1alpha3/phase_types.go` (add `GenerateFilter` field to `PhaseSpec`) | model (CRD type) | CRUD | same file, `PhaseSpec` (lines 24-44) | exact |
| `api/v1alpha3/milestone_types.go` (add `GenerateFilter` field to `MilestoneSpec`) | model (CRD type) | CRUD | same file, `MilestoneSpec` (lines 24-48) | exact |
| `api/v1alpha3/project_types.go` (extend `FanoutLevelOverrides` for phase/milestone/project rails ceiling) | model (CRD type) | CRUD | same file, `FanoutLevelOverrides`/`FanoutLevelConfig` (lines 319-335) | exact |
| `charts/tide/values.yaml` (new `subagent.generateFilter.levels.{plan,phase,milestone,project}` block) | config | config | same file, `subagent.verify.levels` (lines 297-396) + `fanout:` (lines 500-507) | exact |
| `pkg/dispatch/generate_filter_defaults.go` (new `ParseGenerateFilterLevelDefaults`) | utility (config parser) | transform | `pkg/dispatch/verify_defaults.go` `ParseVerifyLevelDefaults` (full file) | exact |
| `pkg/dispatch/generate_filter_defaults_test.go` | test | — | `pkg/dispatch/verify_defaults_test.go` (table pattern) | exact |
| `pkg/dispatch/childcrd.go` or `pkg/dispatch/envelope.go` (new `generateFilterProbe` + `hasGenerateFilterRequest`) | utility (JSON probe) | transform | `pkg/dispatch/envelope.go` `tidepoolNProbe`/`childExpansionCount` (lines 742-771) | exact |
| `internal/subagent/common/templates/plan_planner.tmpl` (add `generateFilter` emission directive) | template | transform | same file, `{{if .FanoutMaxShape}}` block (lines ~99-111) | exact |
| `internal/subagent/common/templates/phase_planner.tmpl` (add `generateFilter` emission directive) | template | transform | **same file** — has NO `FanoutMaxShape`/`Rung` precedent; closest structural landing spot is its own `{{if .SharedContext}}` guard (lines 49-51) | partial (structure differs from plan_planner.tmpl — see note below) |
| `internal/subagent/common/templates/milestone_planner.tmpl` (add `generateFilter` emission directive) | template | transform | **same file** — same caveat as phase_planner.tmpl; landing spot is its `{{if .SharedContext}}` guard (lines 42-44) | partial |
| `internal/subagent/common/prompt_templates_test.go` (ratchet bumps for the 3 templates above) | test | — | same file, `TestPlanPlannerTemplate_RungByteRatchet` (lines 756-808) | exact |
| `internal/dispatch/podjob/jobspec.go` (new `FilterCandidateUID` `BuildOptions` field + `buildFilterEnv`) | utility (Job spec builder) | transform | same file, `ShadowCandidateUID`/`ShadowReferenceUID` + `buildShadowEnv` (lines 266-278, 807-827) | exact |
| `cmd/tide-langgraph-verifier/verifier/shadow_evidence.py` (extend) or new `filter_evidence.py` | utility (pod-side substitution) | file-I/O | same repo, `shadow_evidence.py` (full file, 142 lines) | exact |
| `cmd/tide-langgraph-verifier/verifier/tests/test_shadow_evidence.py` (extend) or new test file | test | — | existing `test_shadow_evidence.py` | exact |
| `internal/subagent/common/templates/system_shadow.tmpl` (extend) or new `system_filter.tmpl` | template | transform | same file, `__CANDIDATE_CHILD_EVIDENCE__` token usage (lines 21, 28) | role-match (single-candidate, no "reference" leg) |
| `pkg/git/branch_delete.go` (new `DeleteBranch`) | service/utility | file-I/O (git) | `pkg/git/push.go` `Push` (full file, 80 lines) — **no delete precedent exists** | no analog (see below) |
| `pkg/git/branch_delete_test.go` | test | — | `pkg/git/push_test.go` (if present) | no analog |
| `cmd/tide-push/main.go` (new `--delete-branches` flag + sequenced-after-stage mode) | CLI / controller | CRUD | same file, `--stage-envelopes` flag + `parseStageEnvelopes` (lines 117-227, 311-370) | exact (flag/parse shape); no analog for the delete action itself |
| `cmd/tide-push/main_test.go` (extend) | test | — | same file's existing flag/parse test table | exact |
| `test/integration/kind/generate_filter_ceiling_test.go` | test (kind/Ginkgo) | integration | `test/integration/kind/tidepool_ceiling_test.go` (`Describe`/`It` shape, line 111) | exact |
| `test/integration/kind/testdata/generate-filter-fixture/` | test fixture | — | `test/integration/kind/testdata/` sibling tidepool/shadow-pair fixtures | role-match |

## Pattern Assignments

### `internal/controller/tidepool.go` — new `"filter"` reduce strategy (controller, event-driven)

**Analog:** same file's existing `dispatchTidepoolReduce` switch + `pickQuorumWinner`, plus `internal/controller/verify_panel.go`'s `reduceGateDecisions` fold and `internal/controller/plan_controller.go`'s `severityScore` weighting.

**Landing spot — the switch to extend** (`internal/controller/tidepool.go:197-241`):
```go
func (r *TaskReconciler) dispatchTidepoolReduce(ctx context.Context, task *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project, siblings []tideprojectv1alpha3.Task) (taskGateResult, error) {
	reduce := task.Spec.Tidepool.Reduce

	switch reduce.Strategy {
	case reduceStrategyQuorum:
		approvals := countQuorumApprovals(siblings)
		if approvals < int(reduce.MinSuccess) {
			if fErr := r.failTidepoolGroup(ctx, task, siblings); fErr != nil {
				return taskGateResult{}, fErr
			}
			return taskGateResult{shouldHalt: true, result: ctrl.Result{}}, nil
		}
		carry, winner, sErr := r.succeedTidepoolQuorum(ctx, task, project, siblings)
		// ... carryPending / carryFailedEmpty / default (carryViaBranch|carryDone)
	case reduceStrategyJudge:
		return r.dispatchTidepoolJudge(ctx, task, project, siblings) // billable LLM judge
	default:
		return taskGateResult{}, fmt.Errorf("dispatchTidepoolReduce: unknown reduce strategy %q on task %q", reduce.Strategy, task.Name)
	}
}
```
Add `case reduceStrategyFilter:` alongside `quorum`/`judge`. D-06 explicitly forbids an LLM judge
Job for the pick — the new case dispatches N K=1 verifier Jobs (Pattern below), gates on all N
landing (mirror `checkTidepoolReduceReadiness`'s readiness gate, unmodified), then picks
in-controller and falls into the **same** `stampTidepoolWinner`/`succeedTidepoolQuorum`-shaped
tail `quorum` already uses — do not duplicate `carryPending`/`carryFailedEmpty` handling.

**Tiebreak/pick precedent — `pickQuorumWinner`** (`tidepool.go:275-292`, DO NOT copy its
lexicographic tiebreak — D-06 requires the `LabelTidepoolIndex` tiebreak instead):
```go
func pickQuorumWinner(siblings []tideprojectv1alpha3.Task) *tideprojectv1alpha3.Task {
	var winner *tideprojectv1alpha3.Task
	for i := range siblings {
		s := &siblings[i]
		if s.Status.Phase != tideprojectv1alpha3.LevelPhaseSucceeded {
			continue
		}
		le := s.Status.LoopStatus.LastEvaluation
		approves := le == nil || le.Decision == "" || le.Decision == string(pkgdispatch.VerdictApproved)
		if !approves {
			continue
		}
		if winner == nil || s.Name < winner.Name { // <- D-06 wants LabelTidepoolIndex here, not Name
			winner = s
		}
	}
	return winner
}
```

**Winner stamp precedent — `stampTidepoolWinner`** (`tidepool.go:300-312`), reuse UNCHANGED:
```go
func stampTidepoolWinner(ctx context.Context, c client.Client, sibling *tideprojectv1alpha3.Task) error {
	patch := client.MergeFrom(sibling.DeepCopy())
	labels := sibling.GetLabels()
	if labels == nil {
		labels = make(map[string]string, 1)
	}
	labels[owner.LabelTidepoolWinner] = "true"
	sibling.SetLabels(labels)
	if err := c.Patch(ctx, sibling, patch); err != nil {
		return fmt.Errorf("stampTidepoolWinner: patch winner label on %q: %w", sibling.Name, err)
	}
	return nil
}
```

**Severity-weighted fold precedent — `reduceGateDecisions`** (`internal/controller/verify_panel.go:81-100`):
```go
func reduceGateDecisions(decisions []pkgdispatch.GateDecision, strategy string, minSuccess int) pkgdispatch.GateDecision {
	if len(decisions) == 0 {
		return pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictBlocked, Summary: "panel reduce: zero decisions present (fail-closed)"}
	}
	switch strategy {
	case pkgdispatch.ReducePanelStrategyDominance:
		return mergePanel(dominanceVerdict(decisions), strategy, decisions)
	case pkgdispatch.ReducePanelStrategyQuorum:
		return mergePanel(quorumVerdict(decisions, minSuccess), strategy, decisions)
	default:
		return pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictBlocked, Summary: fmt.Sprintf("panel reduce: unknown reduce strategy %q (fail-closed)", strategy)}
	}
}
```
D-06's `pickFilterWinner` is structurally closer to this than to `pickQuorumWinner`: N
**different candidate artifacts** each get one `GateDecision`, and the job is to SELECT a
branch, not fold K opinions about ONE artifact into one verdict. Filter to
`Verdict != BLOCKED` first (mirrors `dominanceVerdict`'s BLOCKED-dominates rule, lines 105-119),
then score survivors.

**Severity-weighting formula to extend — `severityScore`** (`internal/controller/plan_controller.go:1785-1787`):
```go
func severityScore(findingsCount, highSeverityCount int32) int {
	return int(highSeverityCount)*10 + int(findingsCount)
}
```
Only `"blocker"` is an enforced severity token today (`gateCommandFindingSeverity`,
`task_controller.go:3167`; `highSeverityFindingToken`, `pkg/dispatch/envelope.go:740`) — a
genuine 3-tier "blocker ≫ major ≫ minor" vocabulary does not exist in the codebase and must be
authored fresh (prompt + parsing + scoring) or D-06 reinterpreted as "blocker weight ≫
everything-else count," extending this 2-tier formula rather than inventing a 3rd tier from
nothing (RESEARCH.md Assumption A2 — budget for this explicitly).

**Tiebreak key — `LabelTidepoolIndex`** (`internal/reporter/materialize.go:451-486`, `ExpandTidepool`):
```go
siblingName := fmt.Sprintf("%s-s%d", logicalName, i)
labels[owner.LabelTidepoolGroup] = logicalName
labels[owner.LabelTidepoolRole] = "sibling"
labels[owner.LabelTidepoolIndex] = strconv.Itoa(i)  // the D-06 tiebreak key
```

**Strategy string constants — mirror, do not duplicate goconst literal** (`internal/controller/task_controller.go:93-97`):
```go
const (
	tidepoolRoleSibling  = "sibling"
	reduceStrategyJudge  = "judge"
	reduceStrategyQuorum = "quorum"
)
```
Add `reduceStrategyFilter = "filter"` alongside these three, plus a matching
`+kubebuilder:validation:Enum=quorum;judge;filter` on `ReduceSpec.Strategy`
(`api/v1alpha3/task_types.go:279-282`, currently `Enum=quorum;judge`).

---

### `internal/controller/hosting_chain.go` — hosting-structure synthesis (controller, CRUD) — GENUINELY NOVEL

**Read-path analog — `resolveRungWinnerParent`** (`internal/controller/tidepool.go:570-638`) tells you EXACTLY what the scratch chain must produce for each Rung — this is the authoritative shape spec, read it before designing the synthesizer:
```go
func (r *TaskReconciler) resolveRungWinnerParent(ctx context.Context, winnerSibling *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project) (parentKind, parentName string, parentObj metav1.Object, carry winnerCarryResult, err error) {
	switch winnerSibling.Spec.Rung {
	case "plan":
		parentName = winnerSibling.Spec.PlanRef // the real target Plan directly — no synthesis needed
	case "phase":
		// PlanRef -> hostPlan; hostPlan.Spec.PhaseRef must equal the real target Phase
	case "milestone":
		// PlanRef -> hostPlan -> hostPlan.Spec.PhaseRef -> hostPhase -> hostPhase.Spec.MilestoneRef must equal target Milestone
	case "project":
		return "Project", project.Name, project, carryPending, nil // no Get at all
	}
}
```
So the hosting chain for `phase` rung needs exactly **one scratch Plan** whose `Spec.PhaseRef`
equals the real target Phase; `milestone` rung needs a **two-level chain** (scratch Phase whose
`MilestoneRef` = target, plus a scratch Plan under it whose `PhaseRef` = that scratch Phase's
name); `project` rung needs a scratch Plan only to satisfy `PlanRef`'s CEL
`MinLength=1` requirement (the walk never reads it); `plan` rung needs nothing (D-18's live
proof targets this rung first for exactly this reason).

**Create-idempotency idiom to reuse — `expandConfigDeclaredTidepool`** (`internal/controller/task_controller.go:364-441`):
```go
func (r *TaskReconciler) expandConfigDeclaredTidepool(ctx context.Context, task *tideprojectv1alpha3.Task) (ctrl.Result, error) {
	// ...
	for _, obj := range members {
		obj.SetNamespace(task.Namespace)
		owner.StampProjectLabel(obj, project.Name)
		if oErr := owner.EnsureOwnerRef(obj, &plan, r.Scheme); oErr != nil {
			return ctrl.Result{}, fmt.Errorf("... ensure owner ref on sibling %q: %w", obj.GetName(), oErr)
		}
		if cErr := r.Create(ctx, obj); cErr != nil {
			if !apierrors.IsAlreadyExists(cErr) {
				return ctrl.Result{}, fmt.Errorf("... create sibling %q: %w", obj.GetName(), cErr)
			}
			// AlreadyExists: idempotent success (mirrors reporter.MaterializeChildCRDs).
		}
	}
}
```
Mirror this exact `Create` + `apierrors.IsAlreadyExists`-as-success idiom for the scratch
Plan/Phase creates. Name them deterministically off the round's own logical name (e.g.
`<round-name>-host-plan`, `<round-name>-host-phase`) so a re-reconcile is idempotent.
`owner.EnsureOwnerRef` (same import) gives D-17's ownerRef-cascade lifecycle for free — cascade
under the round's REAL target object, never under a scratch object's own children.

**Anti-pattern (RESEARCH.md Pitfall 4):** do not touch `expandConfigDeclaredTidepool` itself for
phase/milestone/project-specific logic — hosting synthesis is a strictly PRIOR step that
produces a valid `PlanRef`, consumed unmodified by the existing sibling-expansion path.

---

### `internal/controller/tidepool_rails.go` — extend `ensureTidepoolGroupReservation`'s total formula (D-16)

**Analog: the SAME function, extend the `total` computation, do not add a parallel reservation call** (`internal/controller/tidepool_rails.go:330-397`):
```go
reduceIsJudge := reduce.Spec.Tidepool != nil && reduce.Spec.Tidepool.Reduce != nil && reduce.Spec.Tidepool.Reduce.Strategy == reduceStrategyJudge

total := int64(len(siblings.Items)) * reserveEstimateCents
if reduceIsJudge {
	total += reserveEstimateCents
}
// ...
// D-13 idempotent admission (regression: the D-14.2 billable-proof deadlock).
var groupAlreadyReserved int64
for uid := range estimates {
	groupAlreadyReserved += reservations.ReservedFor(uid)
}
incremental := max(total-groupAlreadyReserved, 0)
if incremental > 0 && !reservations.HasHeadroom(project, incremental) {
	if pErr := setTidepoolGroupBudgetBlocked(ctx, c, project, total, reservations.TotalReserved()); pErr != nil {
		return true, fmt.Errorf("...: %w", pErr)
	}
	return true, nil
}
reservations.ReserveGroup(estimates)
```
D-16 says "N×planner + N×verifier estimates reserved up-front" — this reads as "extend `total`
with a filter-verifier-per-candidate term," exactly like the existing `reduceIsJudge` branch
adds one reduce-slot term. **Do not** write a second reservation call site
(`ensureGenerateFilterReservation`) — that would reintroduce the exact double-count deadlock
Phase 56's D-14.2 billable proof caught and fixed live (this file's own comment documents the
incident). The incremental-charge subtraction (`groupAlreadyReserved`) is the load-bearing
idempotency guarantee; preserve it byte-for-byte.

---

### `pkg/dispatch/generate_filter_defaults.go` — chart config parsing (utility, transform)

**Analog: `pkg/dispatch/verify_defaults.go` `ParseVerifyLevelDefaults`, full file** — same fail-closed
validation doctrine (unknown level key rejected, malformed JSON rejected, manager `os.Exit(1)`s
on error at startup):
```go
var verifyLevelKeys = map[string]bool{
	"task": true, "plan": true, "phase": true, "milestone": true, "project": true,
}

func ParseVerifyLevelDefaults(s string) (map[string]LevelVerifyDefault, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "{}" {
		return map[string]LevelVerifyDefault{}, nil
	}
	var raw map[string]LevelVerifyDefault
	if err := json.Unmarshal([]byte(s), &raw); err != nil {
		return nil, fmt.Errorf("verify level defaults: invalid JSON: %w", err)
	}
	for level, d := range raw {
		if !verifyLevelKeys[level] {
			return nil, fmt.Errorf("verify level defaults: unknown level %q (must be one of task|plan|phase|milestone|project)", level)
		}
		if d.MaxIterations < 0 {
			return nil, fmt.Errorf("verify level defaults: level %q has invalid maxIterations %d (must be >= 0)", level, d.MaxIterations)
		}
		// ...
	}
	return raw, nil
}
```
D-04's `generateFilter` chart block only needs `{plan,phase,milestone}` (RESEARCH.md's
architecture flow shows `project` is config-declared only, no parent planner to emit a
request — but D-15's "opt-in everywhere" and the chart precedent below still gate `project` via
its own `enabled`/`n` pair, just never via a planner-emitted request leg). Reuse
`verifyLevelKeys`' reject-unknown-key doctrine and `d.N < 2`-style validation
(mirroring `TidepoolSpec.N`'s CEL `Minimum=2` floor — never trust a planner-emitted `n`
directly, per RESEARCH.md's Security Domain V5 note).

---

### `api/v1alpha3/{plan,phase,milestone}_types.go` — additive `generateFilter` request field (model, CRUD)

**Analog: the existing Spec shapes themselves** — all three are small, flat, well-commented
structs with `+optional` fields (`api/v1alpha3/plan_types.go:24-58`):
```go
type PlanSpec struct {
	PhaseRef string `json:"phaseRef"`
	DependsOn []string `json:"dependsOn,omitempty"`
	SharedContext string `json:"sharedContext,omitempty"`
	Verification VerificationSpec `json:"verification,omitempty"`
}
```
Confirmed via direct read: none of `PlanSpec`/`PhaseSpec` (`phase_types.go:24-44`)/`MilestoneSpec`
(`milestone_types.go:24-48`) carries any `generateFilter`-shaped field today — this is a clean
additive field, e.g. `GenerateFilter *GenerateFilterRequest \`json:"generateFilter,omitempty"\``.

**Shape discipline — D-04 is explicit: NOT the full tidepool block.** Contrast with
`TidepoolSpec` (`api/v1alpha3/task_types.go:166-240`), which is deliberately the FULL shape
because Tasks are the terminal materialization target. The new request type should be minimal
(`{n: int32}`), letting the controller synthesize the rest (config gate + rails resolution) at
dispatch-admission time — mirroring how `DispatchOverride` stays scoped to "only what genuinely
differs" rather than carrying the whole dispatch contract.

**CEL precedent for a floor-only validation, no ceiling in CEL** (`api/v1alpha3/task_types.go:183-196`):
```go
// T-56-01-01 (DoS mitigation): N's floor is CEL-enforced (Minimum=2) but its
// CEILING is deliberately NOT expressed in CEL — the maxShape rail is
// config-resolved and enforced at materialization/dispatch admission
// (D-10), never a hard-coded CEL max. Do not "helpfully" add one later.
N int32 `json:"n"`
// +kubebuilder:validation:Minimum=2
```
Apply the identical floor-only discipline to `GenerateFilterRequest.N`.

**`FanoutLevelOverrides` extension precedent** (`api/v1alpha3/project_types.go:319-335`):
```go
// FanoutLevelOverrides carries per-level fan-out rail overrides (Phase 56).
// Task-only this phase (grow-per-consumer...) — Plan/Phase/Milestone entries
// are not added until a future phase actually fans out at those levels.
type FanoutLevelOverrides struct {
	Task *FanoutLevelConfig `json:"task,omitempty"`
}
type FanoutLevelConfig struct {
	MaxShape *int32 `json:"maxShape,omitempty"` // +kubebuilder:validation:Minimum=2
}
```
This doc comment names Phase 59 specifically ("a future phase actually fans out at those
levels") — add `Phase`/`Milestone`/`Project *FanoutLevelConfig` fields here if per-Project rail
override at those levels is in scope (`ResolveTidepoolRails`, `dispatch_helpers.go:560-589`,
already has the `helmDefaults.MaxShapes[level]` fallback for non-task levels — only the
CRD-level per-Project override is missing).

---

### `charts/tide/values.yaml` — new `subagent.generateFilter.levels.*` block (config)

**Analog: `subagent.verify.levels` (lines 297-396) — the exact per-level opt-in shape to mirror:**
```yaml
verify:
  levels:
    task:
      enabled: true
      panel: {k: 1, seats: [], reduce: {strategy: dominance, minSuccess: 1}}
    plan: {enabled: false, maxIterations: 1, onExhaustion: requireApproval}
    phase: {enabled: false}
    milestone: {enabled: true, onExhaustion: requireApproval}
    project: {enabled: true, onExhaustion: requireApproval}
```

**Second analog — `fanout:` block (lines 500-507), the rails-shape precedent:**
```yaml
fanout:
  defaults:
    maxShape: 5
    aggregateCap: 10
  levels:
    task:
      maxShape: 5
```
D-15 diverges from `verify`'s mixed enabled-by-default posture: `generateFilter` must be **OFF by
default at all four levels, fresh installs included** — so every level entry needs
`enabled: false` (no `posture: auto` sticky-install-ON tri-state like verify's; this is a
quality/cost multiplier, not a safety default, per D-15's explicit framing). Include `n: 3`
(D-14 default) per enabled level.

---

### `pkg/dispatch/childcrd.go` / `envelope.go` — `generateFilter` probe in `ChildCRDSpec.Spec` (utility, transform)

**Analog: `tidepoolNProbe`/`childExpansionCount`** (`pkg/dispatch/envelope.go:742-771`):
```go
type tidepoolNProbe struct {
	Tidepool *struct {
		N int32 `json:"n"`
	} `json:"tidepool,omitempty"`
}

func childExpansionCount(child ChildCRDSpec) int {
	if child.Kind != "Task" {
		return 1
	}
	var probe tidepoolNProbe
	if err := json.Unmarshal(child.Spec.Raw, &probe); err != nil || probe.Tidepool == nil || probe.Tidepool.N < 2 {
		return 1
	}
	return int(probe.Tidepool.N) + 1
}
```
This is the EXACT precedent for probing `ChildCRDSpec.Spec.Raw` for a `generateFilter` key
without importing `api/v1alpha3` (pkg/dispatch must stay import-clean of the API package —
`ChildCRDSpec`'s own doc comment states this explicitly, `pkg/dispatch/childcrd.go:21-43`).
Malformed/absent JSON falls back to the ordinary (non-fanned) count — mirror that fail-closed
default for a `generateFilter` probe too.

---

### `internal/subagent/common/templates/{plan,phase,milestone}_planner.tmpl` — emission directive (template, transform)

**Analog for `plan_planner.tmpl`: the EXISTING `FanoutMaxShape` block** (`plan_planner.tmpl:~99-111`):
```gotemplate
{{- /* WHY: fan-out ceiling injection (D-11) — the planner MUST know the
     per-shape rail before authoring a fan-out block... Guarded so a dark
     (zero) ceiling renders nothing — fan-out dark means this prompt stays
     byte-identical to pre-Phase-56 output. */ -}}
{{if .FanoutMaxShape}}
A Task child you emit MAY carry a fan-out block in its spec JSON:
"tidepool": {"n": <N>, "reduce": {"strategy": "quorum"|"judge", "minSuccess": <M>}}
— N sibling Tasks run that child's prompt in parallel and a reduce step
converges them; minSuccess is the required success count. EVERY fan-out
block you emit — not just the first — must request N <= {{.FanoutMaxShape}}.
Exceeding this ceiling is rejected and costs you your one re-plan attempt.
{{end}}
```
Add an analogous `{{if .GenerateFilterN}}` guarded block instructing the model that a Plan/
Phase/Milestone child it emits MAY carry `"generateFilter": {"n": <N>}` in its spec JSON.
**Explicit per-emission scope wording is load-bearing** (Opus literal-instruction guidance,
CLAUDE.md): "EVERY ... block you emit — not just the first" is the phrase to reuse verbatim,
not paraphrase.

**CORRECTION to RESEARCH.md Assumption A3 — `phase_planner.tmpl` and `milestone_planner.tmpl`
do NOT share this structure.** Read directly (full files, this session): neither template has a
`FanoutMaxShape`/`Rung`/`RepairFindings` block at all — they are much shorter, with only a
`{{if .SharedContext}}{{.SharedContext}}{{end}}` guard as the closest analogous conditional
insertion point:
```gotemplate
{{/* phase_planner.tmpl:46-51, milestone_planner.tmpl:37-44 — nearly identical shape */ -}}
Write ONLY into the children/ directory shown above; files elsewhere are
ignored. The orchestrator reads every *.json there into typed child CRDs.
Markdown is the human-review surface; the JSON files are the machine contract.
{{if .SharedContext}}
{{.SharedContext}}
{{end}}
TaskUID: {{.TaskUID}}
```
The new `{{if .GenerateFilterN}}` block for these two templates should land in this same
position (immediately after the "write only into children/" contract, before `TaskUID:`) — NOT
copy-pasted from `plan_planner.tmpl`'s surrounding Rung/RepairFindings machinery, which these
two templates never had. `project_planner.tmpl` gets NO emission directive at all (Project has
no parent planner to receive a request — D-01's "project" seam is config-declared-only, matching
`resolveRungWinnerParent`'s "project" case needing no walk).

**Ratchet discipline to follow — `TestPlanPlannerTemplate_RungByteRatchet`** (`internal/subagent/common/prompt_templates_test.go:756-808`):
```go
func TestPlanPlannerTemplate_RungByteRatchet(t *testing.T) {
	tmpl, err := LoadPromptTemplate("planner", "plan")
	// ... render with a fixed EnvelopeIn fixture ...
	const wantBytes = 4858
	if buf.Len() != wantBytes {
		t.Errorf("plan_planner.tmpl (Rung==\"plan\") byte count changed: rendered %d bytes, frozen ratchet %d — update this constant in the same deliberate commit if the template change is intentional", buf.Len(), wantBytes)
	}
}
```
Every edit to `{project,milestone,phase,plan}_planner.tmpl` MUST co-bump its ratchet constant
in `prompt_templates_test.go` in the SAME commit (STRICT rule, CLAUDE.md Conventions).

---

### `internal/dispatch/podjob/jobspec.go` — `FilterCandidateUID` env wiring (utility, transform)

**Analog: `ShadowCandidateUID`/`ShadowReferenceUID` + `buildShadowEnv`** (`jobspec.go:266-278`, `807-827`):
```go
// BuildOptions fields:
ShadowCandidateUID string
ShadowReferenceUID string

// buildShadowEnv returns the TIDE_SHADOW_CANDIDATE_UID/TIDE_SHADOW_REFERENCE_UID
// env vars for a systemloop shadow-evaluator dispatch, or nil for every
// non-shadow dispatch (empty = off).
func buildShadowEnv(opts BuildOptions) []corev1.EnvVar {
	var env []corev1.EnvVar
	if opts.ShadowCandidateUID != "" {
		env = append(env, corev1.EnvVar{Name: "TIDE_SHADOW_CANDIDATE_UID", Value: opts.ShadowCandidateUID})
	}
	if opts.ShadowReferenceUID != "" {
		env = append(env, corev1.EnvVar{Name: "TIDE_SHADOW_REFERENCE_UID", Value: opts.ShadowReferenceUID})
	}
	return env
}
```
D-05's filter-verifier evidence read needs only ONE UID per dispatch (a candidate judged blind
against the seam's spec — there is no "reference" leg in generate-filter, unlike shadow-pair's
candidate-vs-baseline). Add a single `FilterCandidateUID string` field +
`TIDE_FILTER_CANDIDATE_UID` env var, following the identical "empty = off" doc-voice convention.

---

### `cmd/tide-langgraph-verifier/verifier/shadow_evidence.py` — pod-side evidence substitution (utility, file-I/O)

**Analog: same file, full 142 lines — THE precedent, use this, NOT the deleted manager-side
`Deps.SiblingOut` mechanism CONTEXT.md's own canonical_refs cites (RESEARCH.md Pitfall 1 — confirmed
`internal/systemloop/*.go` has zero `ChildCRDs`/`siblingChildEvidence` matches today):**
```python
ENV_CANDIDATE_UID = "TIDE_SHADOW_CANDIDATE_UID"
CANDIDATE_TOKEN = "__CANDIDATE_CHILD_EVIDENCE__"
MAX_EVIDENCE_BLOCK_BYTES = 2048

def substitute_shadow_evidence(prompt: str, workspace_root: str) -> str:
    candidate_uid = os.environ.get(ENV_CANDIDATE_UID, "")
    reference_uid = os.environ.get(ENV_REFERENCE_UID, "")
    if not candidate_uid and not reference_uid:
        return prompt  # no-op for every non-shadow prompt
    out = prompt
    if candidate_uid:
        out = out.replace(CANDIDATE_TOKEN, _read_child_evidence(workspace_root, candidate_uid))
    ...
    return out

def _read_child_evidence(workspace_root: str, sibling_uid: str) -> str:
    out_path = os.path.join(workspace_root, "envelopes", sibling_uid, "out.json")
    try:
        with open(out_path, encoding="utf-8") as f:
            doc = json.load(f)
        children = doc.get("childCRDs") or []
        lines = [f"Child count: {len(children)}"]
        if children:
            lines.append("  Children:")
            for child in children:
                ...
        block = "\n".join(lines)
    except (FileNotFoundError, OSError, json.JSONDecodeError, KeyError, TypeError) as exc:
        block = f"Child count: unavailable — envelope unreadable: {exc}"
    return _bound_text(block, MAX_EVIDENCE_BLOCK_BYTES)
```
`__main__.main()` calls `substitute_shadow_evidence` deterministically, once, immediately after
prompt resolution and BEFORE the agent loop starts — mirror this exact call-site discipline for
a filter-evidence variant (new env var, new token, same fail-visible-not-crashing read). The
candidate's real product may live in `EnvelopeOut.ChildCRDs` (LangGraph sibling, this exact
`out.json` read) OR a `tide/wt-<uid>` branch diff (CLI sibling) — the pod-side read only needs
the PVC-mounted `out.json`, which both sibling runtimes write (per Phase 57 quick-task
260729-lge's CLI child-handoff lift into `out.json`).

**Prompt token precedent** (`internal/subagent/common/templates/system_shadow.tmpl:21,28`):
```
__CANDIDATE_CHILD_EVIDENCE__
__REFERENCE_CHILD_EVIDENCE__
```
A new `system_filter.tmpl` (or an extended `system_shadow.tmpl`, if the shape is close enough)
carries ONE token (no reference leg needed).

---

### `internal/controller/level_verify.go` — D-08 winner-verdict-substitutes-for-loop-iteration (controller, transform)

**Analog: `applyLevelLoopStatus`** (`internal/controller/level_verify.go:610-645`):
```go
// applyLevelLoopStatus stamps LoopStatus.Iteration/ParentRunID/ExitReason/
// LastEvaluation from a terminal level-verify EnvelopeOut.
func applyLevelLoopStatus(ls *tideprojectv1alpha3.LoopStatus, out pkgdispatch.EnvelopeOut, exitReason tideprojectv1alpha3.ExitReason) {
	if ls == nil {
		return
	}
	ls.Iteration = 1
	if out.LoopRunID != "" {
		ls.ParentRunID = out.LoopRunID
	}
	ls.ExitReason = exitReason
	if out.Verdict == nil {
		return
	}
	var highSeverity int32
	for _, f := range out.Verdict.Findings {
		if f.Severity == gateCommandFindingSeverity {
			highSeverity++
		}
	}
	summary := tideprojectv1alpha3.EvaluationSummary{
		Decision: string(out.Verdict.Verdict), FindingsCount: int32(len(out.Verdict.Findings)), HighSeverityCount: highSeverity,
	}
	ls.LastEvaluation = &summary
}
```
Takes an `EnvelopeOut` (reads `.Verdict`); the winner's filter `GateDecision` is not naturally
one. Either wrap it in a synthetic `EnvelopeOut{Verdict: &decision}`, or extract the shared
stamping body into a helper both this function and the new generate-filter completion path call
with a bare `*pkgdispatch.GateDecision`. This is what makes "no second identical dispatch on the
same artifact" (D-08) work for free: `levelVerifyDecision` (`level_verify.go:153-158`) already
treats a non-empty `LoopStatus.ExitReason` as `levelVerifyConverged` (a no-op) — stamping
`ExitReason` from the round's own convergence is sufficient to make the EXISTING level-verify
call site self-skip, zero change needed to `maybeRunLevelVerify` itself.

---

### `internal/controller/artifact_push.go` — salvage record staging (controller, CRUD)

**Analog: `stageEntry`/`ensureTaskEntries`** (`internal/controller/artifact_push.go:278-321`):
```go
// stageEntry formats a single <uid>:<kind>/<name> staging-map entry.
func stageEntry(kind, name, uid string) string {
	return fmt.Sprintf("%s:%s/%s", uid, kind, name)
}

func ensureTaskEntries(envelopes []string, projectUID string, ensure []*tideprojectv1alpha3.Task) []string {
	if len(ensure) == 0 {
		return envelopes
	}
	present := make(map[string]struct{}, len(envelopes))
	for _, e := range envelopes {
		present[e] = struct{}{}
	}
	for _, t := range ensure {
		if t == nil || taskFindingsProvenMissing(projectUID, t) {
			continue
		}
		entry := stageEntry("task", t.Name, string(t.UID))
		if _, ok := present[entry]; ok {
			continue
		}
		envelopes = append(envelopes, entry)
		present[entry] = struct{}{}
	}
	return envelopes
}
```
D-09's salvage record needs a new `stageEntry`-shaped call per candidate:
`stageEntry("round/<round-name>", "candidate-<i>", siblingUID)` (or similar convention) —
`destPrefixPattern` (`cmd/tide-push/main.go:180`) is a general path-shape regex, NOT a closed
enum, so a new `round/<name>/candidate-<i>` prefix is directly usable without touching
`tide-push`'s own parsing; only the manager-side staging-map computation needs the new code
path. Follow `taskFindingsProvenMissing`'s "must never be staged if unrecoverable" fail-closed
doctrine for what counts as a stageable candidate.

---

### `pkg/git/branch_delete.go` + `cmd/tide-push/main.go --delete-branches` — non-winner pruning (service + CLI) — GENUINELY NOVEL, no delete precedent exists

**Closest analog — `pkg/git/push.go` `Push`, full file (80 lines):**
```go
func Push(ctx context.Context, repo *gogit.Repository, branch, lastPushedSHA, pat string) error {
	refSpec := config.RefSpec(fmt.Sprintf("refs/heads/%s:refs/heads/%s", branch, branch))
	opts := &gogit.PushOptions{
		RemoteName: "origin",
		RefSpecs:   []config.RefSpec{refSpec},
		Auth:       &gitclient.BasicAuth{Username: "x-access-token", Password: pat},
	}
	if lastPushedSHA != "" {
		opts.ForceWithLease = &gogit.ForceWithLease{
			RefName: plumbing.NewBranchReferenceName(branch),
			Hash:    plumbing.NewHash(lastPushedSHA),
		}
	}
	if err := repo.PushContext(ctx, opts); err != nil {
		return fmt.Errorf("git push %s (lease=%q): %w", branch, lastPushedSHA, err)
	}
	return nil
}
```
Confirmed by exhaustive grep of `pkg/git/*.go` and `cmd/tide-push/main.go`: **no delete-branch
function exists today.** The standard git idiom for a delete-push is an empty-source refspec
(`:refs/heads/<branch>`) — go-git v5.19.0's wire protocol supports it (`packp.Command.Action()`
returns `Delete` when the New hash is zero, Context7-confirmed), but the exact
`config.RefSpec` string was not directly demonstrated against a `Push()` call in fetched docs
(RESEARCH.md Assumption A1 / Open Question 2 — spike before committing to the shape). Write
`DeleteBranch(ctx, repo, branch, pat string) error` in a new `pkg/git/branch_delete.go` mirroring
`Push`'s signature/auth/error-wrap shape, using `config.RefSpec(fmt.Sprintf(":refs/heads/%s", branch))`.

**Flag/parse shape analog for `--delete-branches`** — `cmd/tide-push/main.go`'s existing
`--stage-envelopes` CSV flag + `parseStageEnvelopes` (lines 190-227, already excerpted above
under artifact_push.go's pattern) is the closest shape: a CSV flag, parsed with fail-closed
validation, before any git operation. A new `--delete-branches` CSV-of-branch-names flag should
follow the identical `flag.String` + dedicated `parseXxx` + typed slice pattern
(`cmd/tide-push/main.go:311-370`'s `flag.NewFlagSet`/`fs.String` block).

**Sequencing constraint (D-11, security-critical — Anti-Pattern list):** deletion must run
strictly AFTER the salvage record has successfully staged. Do not fire `DeleteBranch` calls
inline with `stageEnvelopeArtifacts` (`cmd/tide-push/main.go:1198`) — gate them on that function's
success return, mirroring how `runPush`'s own step ordering already gates the boundary commit on
`stageArtifacts` (`main.go:937`) succeeding first.

---

### Test files — kind/Ginkgo shape (test)

**Analog: `test/integration/kind/tidepool_ceiling_test.go:111`:**
```go
var _ = Describe("Tidepool ceiling load — wave-cap hold + quorum reduce (FAN-02 D-14.1)", Label("kind"), func() {
	// ...
	It("D-14.1: group-a dispatches under the cap; group-b holds; the hold clears once group-a is terminal; both quorum reduces converge with zero reduce Jobs", func() {
		// ...
	})
})
```
Mirror this `Describe`/`It` naming convention (feature + guarantee in the description string,
`Label("kind")`) for `generate_filter_ceiling_test.go`'s zero-spend mechanics prong (stub-image
candidates, no OOM, rails proven) — the analog `verify_panel_ceiling_test.go` exists alongside
it for the K-panel case and is a second directly-comparable shape.

## Shared Patterns

### Fail-closed config parsing
**Source:** `pkg/dispatch/verify_defaults.go` `ParseVerifyLevelDefaults` (full file, 224 lines)
**Apply to:** `pkg/dispatch/generate_filter_defaults.go` (new)
Reject unknown level keys, reject `N < 2`, reject malformed JSON — manager `os.Exit(1)`s at
startup rather than starting with a silently-broken posture. Every error names the level and
offending value (the doc-comment convention this file and `pricing.go` both follow).

### Reject/park/hold — never clamp (D-03, D-10 inherited unchanged)
**Source:** `internal/controller/tidepool_rails.go` `tidepoolShapeGateCheck` (139-168) +
`tidepoolWaveCapCheck` (230-280)
**Apply to:** the round's admission point (new dispatch-admission gate call sites), the D-04
planner-emitted request validation
```go
if int(n) > rails.MaxShape {
	// stamp condition, event, requeue 30s — never silently rewrite n
	return true, ctrl.Result{RequeueAfter: 30 * time.Second}, nil
}
```
Both existing gates already implement the exact posture D-03 re-asserts; new call sites only,
no new posture code.

### AlreadyExists-as-success idempotent create
**Source:** `internal/controller/task_controller.go` `expandConfigDeclaredTidepool` (398-422)
**Apply to:** hosting-chain synthesis (`ensureRungHostingChain`), any new scratch-CR create loop
```go
if cErr := r.Create(ctx, obj); cErr != nil {
	if !apierrors.IsAlreadyExists(cErr) {
		return ctrl.Result{}, fmt.Errorf("... create %q: %w", obj.GetName(), cErr)
	}
	// AlreadyExists: idempotent success.
}
```

### Incremental group-reservation charge (D-13 double-count guard)
**Source:** `internal/controller/tidepool_rails.go` `ensureTidepoolGroupReservation` (330-397)
**Apply to:** D-16's extended round reservation formula
The `groupAlreadyReserved` subtraction before `HasHeadroom` is THE fix for the D-14.2 live
billable-proof deadlock (documented inline in the function's own comment) — any new reservation
work must extend this function's `total`, never write a parallel reservation call.

### `LabelTidepoolIndex` as the deterministic tiebreak key
**Source:** `internal/owner/label.go:60-63` + `internal/reporter/materialize.go:451-486`
**Apply to:** `pickFilterWinner`'s D-06 tiebreak (NOT `pickQuorumWinner`'s lexicographic-name
tiebreak, which is the WRONG precedent per RESEARCH.md Pitfall 3)
```go
labels[owner.LabelTidepoolIndex] = strconv.Itoa(i)  // "0".."N-1", stamped, currently unused for tiebreak anywhere
```

### STRICT prompt-template byte ratchets
**Source:** `internal/subagent/common/prompt_templates_test.go:756-808`
**Apply to:** every edit to `{project,milestone,phase,plan}_planner.tmpl`
Co-bump the ratchet constant in the SAME commit as the template edit — never a follow-up commit.

### Pod-side (not manager-side) cross-sibling evidence read
**Source:** `cmd/tide-langgraph-verifier/verifier/shadow_evidence.py` (full file)
**Apply to:** D-05's filter-verifier evidence read
The manager-side alternative (`Deps.SiblingOut`/`siblingEnvelopeChildEvidence`) was tried,
shipped, and deleted (260729-lge2) because it silently scored every candidate 0/0 in a real
multi-namespace deployment. Never resurrect that pattern even though CONTEXT.md's own
canonical_refs names it.

## No Analog Found

| File | Role | Data Flow | Reason |
|---|---|---|---|
| `pkg/git/branch_delete.go` | service/utility | file-I/O (git) | No delete-branch function exists anywhere in `pkg/git` or `cmd/tide-push` today (exhaustive grep confirmed). `push.go`'s `Push` is the closest shape (same auth/refspec/error-wrap pattern) but the actual delete-refspec syntax needs a small go-git spike before implementation (RESEARCH.md Open Question 2) — planner should budget a spike task, not assume the syntax. |
| `internal/controller/hosting_chain.go` | controller | CRUD | The CAPABILITY (create a scratch Plan/Phase chain ahead of a rung round) has never been built — every existing tidepool round anchors to a real, pre-existing Plan. The two component idioms it composes (`resolveRungWinnerParent`'s read-path walk, `expandConfigDeclaredTidepool`'s create-idempotency) are both HIGH-confidence analogs for their respective halves, so this is "novel composition of proven parts," not "no analog for any part" — listed here because no single existing function does the SYNTHESIS itself. |

## Metadata

**Analog search scope:** `internal/controller/` (tidepool.go, tidepool_rails.go, task_controller.go, level_verify.go, verify_panel.go, plan_controller.go, dispatch_helpers.go, artifact_push.go), `api/v1alpha3/` (task_types.go, plan_types.go, phase_types.go, milestone_types.go, project_types.go), `pkg/dispatch/` (verdict.go, verify_defaults.go, envelope.go, childcrd.go), `pkg/git/` (push.go, worktree.go, integrate.go), `cmd/tide-push/main.go`, `cmd/tide-langgraph-verifier/verifier/shadow_evidence.py`, `internal/dispatch/podjob/jobspec.go`, `internal/subagent/common/templates/` (all 13 templates), `internal/reporter/materialize.go`, `internal/owner/label.go`, `charts/tide/values.yaml`, `test/integration/kind/tidepool_ceiling_test.go`.
**Files scanned (Read in full or targeted line ranges):** 26
**Pattern extraction date:** 2026-08-01
