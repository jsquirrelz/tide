# Phase 61: Tournament Selection (Cost-Gated Opt-In) - Pattern Map

**Mapped:** 2026-08-04
**Files analyzed:** 20 (new + modified)
**Analogs found:** 20 / 20

RESEARCH.md already performed function-level archaeology (exact file/line citations for every reuse point) — this document adds the concrete code excerpts a planner copies from, organized by the actual file each new/modified file lands in. Where RESEARCH.md's own "Code Examples" section already contains a verbatim excerpt, this file cites it by section rather than re-quoting it.

## File Classification

| New/Modified File | Role | Data Flow | Closest Analog | Match Quality |
|---|---|---|---|---|
| `api/v1alpha3/task_types.go` (`ReduceSpec.Strategy` enum += `tournament`) | model (CRD type) | CRUD (schema) | same file, `ReduceSpec` (lines 277-298) | exact — same struct, enum growth only |
| `api/v1alpha3/plan_types.go` (+ `Tournament *TournamentRequest`) | model (CRD type) | CRUD (schema) | same file, `PlanSpec.GenerateFilter` (lines 59-66) | exact |
| `api/v1alpha3/phase_types.go` (+ `Tournament *TournamentRequest`) | model (CRD type) | CRUD (schema) | `PhaseSpec.GenerateFilter` (mirrors plan_types.go) | exact |
| `api/v1alpha3/milestone_types.go` (+ `Tournament *TournamentRequest`) | model (CRD type) | CRUD (schema) | `MilestoneSpec.GenerateFilter` (mirrors plan_types.go) | exact |
| `pkg/dispatch/tournament_defaults.go` (NEW) | config | transform (parse+validate) | `pkg/dispatch/generate_filter_defaults.go` (full file) + `pkg/dispatch/verify_defaults.go` `VerifyPanel`/`validateVerifyPanel` (lines 36-207) | exact — direct composition of two existing files |
| `internal/controller/tournament.go` (NEW: rank/tie-break, panel dispatch, decision collection) | controller (reduce logic) | transform + request-response (Job dispatch) | `internal/controller/tidepool.go` `pickFilterWinner`/`filterCandidateScore`/`filterTidepoolIndex` (lines 315-399) + `internal/controller/verify_panel.go` `reduceGateDecisions` (lines 81-100) + `task_controller.go` `dispatchOneFilterVerifier`/`dispatchVerifyPanel` seat loop (lines 3050-3119, 3920-4018) | exact — pure composition, no new mechanism |
| `internal/controller/tournament_merge.go` (NEW: merge-member synthesis, dispatch, winner re-stamp) | controller (dispatch + carry) | request-response (Job dispatch) + event-driven (completion watch) | `internal/controller/tidepool.go` `ensureRungWinnerCarried`/`resolveRungWinnerParent` (lines 597-694) + `hosting_chain.go` `triggerGenerateFilterRound` (lines 254-369) | role-match — MEDIUM confidence per RESEARCH.md Assumption A1; verify the synthetic-member design against `ensureRungWinnerCarried`'s caller assumptions FIRST |
| `internal/controller/hosting_chain.go` (+ `triggerTournamentRound`) | controller (trigger/gate) | request-response | same file, `triggerGenerateFilterRound` (lines 254-369) | exact |
| `internal/controller/tidepool.go` (`dispatchTidepoolReduce` switch += `case reduceStrategyTournament`) | controller (dispatch switch) | request-response | same file, `dispatchTidepoolReduce` (lines 210-263) | exact |
| `internal/controller/tidepool_rails.go` (`ensureTidepoolGroupReservation` estimates loop extended) | controller (budget gate) | transform (pure estimate math) | same file, `ensureTidepoolGroupReservation` (lines 330-431) — see RESEARCH.md "Code Examples: reservation formula" for the exact diff shape | exact |
| `internal/controller/tidepool_rails.go` or new site (D-12 mutual-exclusion condition) | controller (admission gate) | request-response | same file, `setTidepoolShapeParkedCondition`/`clearTidepoolShapeParkedCondition` (lines 87-121) — see RESEARCH.md "Code Examples: reject/park condition pattern" | exact |
| `internal/controller/generate_filter_salvage.go` (`SalvageRecord`/`SalvageCandidate` += bracket score/tie-break/merge provenance fields) | controller (salvage/staging) | transform + file-I/O (staged Markdown) | same file, `SalvageRecord`/`SalvageCandidate`/`buildSalvageRecord` (lines 89-231) | exact — additive fields only |
| `internal/controller/generate_filter_salvage.go` (`stageAndPruneGenerateFilterRound` extended for tournament) | controller (staging orchestration) | file-I/O + event-driven (Job completion) | same file, `stageAndPruneGenerateFilterRound` (line 479+) | exact |
| `charts/tide/values.yaml` (+ `subagent.tournament.levels.*`) | config | CRUD (chart values) | same file, `generateFilter.levels.*` (lines 422-435) + `verify.levels.task.panel` (lines 379-384) | exact — direct structural merge of two existing blocks |
| `charts/tide/templates/deployment.yaml` (+ `--tournament-levels-json` flag) | config (Helm template) | CRUD | same file, `--generate-filter-levels-json` injection (lines 69-74) | exact |
| `cmd/manager/main.go` (+ tournament flag parse) | config (startup) | transform (fail-closed parse) | same file, `generateFilterLevelsJSON` flag + `ParseGenerateFilterLevelDefaults` call (lines 193-200, 310-318) | exact |
| `internal/subagent/common/templates/{phase,milestone,project}_planner.tmpl` (+ tournament emission directive) | prompt template | transform (Go template render) | same files, existing `generateFilter` emission-guard block (`phase_planner.tmpl` lines 52-66) | exact |
| `internal/subagent/common/templates/system_merge.tmpl` (NEW, or merge-role variant) | prompt template | request-response | closest sibling: `internal/subagent/common/templates/system_shadow.tmpl` (render-test-pinned, non-ratcheted floor-judge template) | role-match — genuinely new prompt content, no byte-for-byte analog |
| `internal/controller/tournament_test.go` (NEW) | test | unit/envtest | `internal/controller/tidepool_filter_test.go`-style file (per RESEARCH.md "extend existing test tables" doctrine) — extend the sibling test file's table shape, don't fork a new style | exact |
| `internal/controller/tournament_merge_test.go` (NEW) | test | envtest | same precedent as above, scoped to `ensureRungWinnerCarried` reuse assertions | exact |
| `pkg/dispatch/tournament_defaults_test.go` (NEW) | test | unit | `pkg/dispatch/generate_filter_defaults_test.go` (table-driven; confirm file exists and extend its table, per RESEARCH.md Wave 0 Gaps note) | exact |
| `internal/controller/tidepool_schema_test.go` (MODIFY: `"tournament"` reject → accept) | test | envtest | same file, lines 110-122 — flip in the SAME commit as the enum growth | exact — mandatory paired edit |
| `test/integration/kind/testdata/tournament-fixture/` (NEW) | test fixture | file-I/O | `test/integration/kind/testdata/generate-filter-fixture/` (Phase 59-12) | exact |

## Pattern Assignments

### `api/v1alpha3/task_types.go` — `ReduceSpec.Strategy` enum growth (model, CRUD)

**Analog:** same file, `ReduceSpec` struct (lines 277-298)

**Current shape to extend** (lines 284-298):
```go
type ReduceSpec struct {
	// Strategy names the reduce policy this group converges with.
	// +kubebuilder:validation:Enum=quorum;judge;filter
	Strategy string `json:"strategy"`

	// MinSuccess is the minimum number of terminal-Succeeded siblings
	// required for the group to be considered successful (D-08). ...
	// +kubebuilder:validation:Minimum=1
	MinSuccess int32 `json:"minSuccess"`
}
```
The struct's own doc comment (lines 277-283) *names* `"tournament"` as the anticipated third value — grow the `+kubebuilder:validation:Enum` annotation to `quorum;judge;filter;tournament` and update the doc comment's "FAN-03/04/05's specific policies... are NOT pre-built" sentence to reflect FAN-05 landing. Run `make manifests` in the same commit (zero-diff discipline) and flip `internal/controller/tidepool_schema_test.go:110-122`'s reject-assertion to an accept-assertion in the SAME commit (CLAUDE.md-cited pairing, RESEARCH.md Phase Requirements table row for D-01).

**`GenerateFilterRequest` as the request-block precedent** (lines 300-321, for the sibling `TournamentRequest` type):
```go
type GenerateFilterRequest struct {
	// N is the requested fan-out width for this generate-and-filter round.
	//
	// T-59-01-01 (DoS mitigation): N's floor is CEL-enforced (Minimum=2) but
	// its CEILING is deliberately NOT expressed in CEL — mirrors
	// TidepoolSpec.N's T-56-01-01 discipline: the maxShape rail is
	// config-resolved and enforced at dispatch admission (D-14), never a
	// hard-coded CEL max. Do not "helpfully" add one later.
	// +kubebuilder:validation:Minimum=2
	N int32 `json:"n"`

	// Prompt carries this round's candidate decomposition prompt INLINE
	// with the request ...
```
`TournamentRequest{N int32, K int32, Prompt string}` mirrors this exactly — same no-CEL-ceiling discipline on N, and per D-11 a CEL floor-only Minimum on K too (Minimum=1, matching the panel's K>=1 rule in `validateVerifyPanel`).

---

### `api/v1alpha3/plan_types.go` / `phase_types.go` / `milestone_types.go` — `Tournament *TournamentRequest` field (model, CRUD)

**Analog:** `PlanSpec.GenerateFilter` (`plan_types.go` lines 59-66)

```go
	// GenerateFilter is a generate-and-filter round request (Phase 59
	// FAN-04/D-04) this Plan's parent planner may attach when emitting this
	// child. Presence alone does not fire a round — the chart-config gate
	// (subagent.generateFilter.levels.plan.enabled) plus rails resolution at
	// dispatch admission decide whether it fires, exactly as tidepool.n does
	// not self-admit.
	// +optional
	GenerateFilter *GenerateFilterRequest `json:"generateFilter,omitempty"`
```
Add `Tournament *TournamentRequest \`json:"tournament,omitempty"\`` immediately after this field on `PlanSpec`, `PhaseSpec`, `MilestoneSpec` — Project omits it (chart-default-only, matching `GenerateFilter`'s omission on `ProjectSpec`, per RESEARCH.md Pattern 4). D-12's mutual-exclusion doc comment belongs on BOTH fields once added — reference each other by name so a reader of either field learns about the conflict.

---

### `pkg/dispatch/tournament_defaults.go` (NEW) — chart config parse/validate (config, transform)

**Analog 1:** `pkg/dispatch/generate_filter_defaults.go` (full file, 100 lines) — the `ParseXLevelDefaults` skeleton:
```go
type GenerateFilterLevelDefault struct {
	Enabled bool  `json:"enabled"`
	N       int32 `json:"n"`
}

var generateFilterLevelKeys = map[string]bool{
	"plan":      true,
	"phase":     true,
	"milestone": true,
	"project":   true,
}

const generateFilterMinN = 2

func ParseGenerateFilterLevelDefaults(s string) (map[string]GenerateFilterLevelDefault, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "{}" {
		return map[string]GenerateFilterLevelDefault{}, nil
	}
	var raw map[string]GenerateFilterLevelDefault
	if err := json.Unmarshal([]byte(s), &raw); err != nil {
		return nil, fmt.Errorf("generate-filter level defaults: invalid JSON: %w", err)
	}
	for level, d := range raw {
		if !generateFilterLevelKeys[level] {
			return nil, fmt.Errorf(
				"generate-filter level defaults: unknown level %q (must be one of plan|phase|milestone|project)",
				level)
		}
		if d.N < generateFilterMinN {
			return nil, fmt.Errorf(
				"generate-filter level defaults: level %q has invalid n %d (must be >= %d)",
				level, d.N, generateFilterMinN)
		}
	}
	return raw, nil
}
```

**Analog 2:** `pkg/dispatch/verify_defaults.go` — `VerifyPanel`/`VerifyPanelSeat`/`VerifyPanelReduce` (lines 66-89) reused VERBATIM as the K/seats/reduce-strategy sub-block, and `validateVerifyPanel` (lines 171-207) reused directly for its validation:
```go
type VerifyPanel struct {
	K      int               `json:"k"`
	Seats  []VerifyPanelSeat `json:"seats,omitempty"`
	Reduce VerifyPanelReduce `json:"reduce"`
}
type VerifyPanelSeat struct {
	Vendor string `json:"vendor,omitempty"`
	Model  string `json:"model,omitempty"`
	Lens   string `json:"lens,omitempty"`
}
type VerifyPanelReduce struct {
	Strategy   string `json:"strategy"`
	MinSuccess int    `json:"minSuccess"`
}

func validateVerifyPanel(level string, p *VerifyPanel) error {
	if p.K < 1 || p.K > maxVerifyPanelSeats { ... }
	if p.K == 1 && len(p.Seats) > 0 { ... }
	if p.K > 1 {
		if len(p.Seats) != p.K { ... }
		if allSeatsIdentical(p.Seats) { ... }
	}
	if p.Reduce.Strategy != ReducePanelStrategyDominance && p.Reduce.Strategy != ReducePanelStrategyQuorum { ... }
	if p.Reduce.MinSuccess < 1 || p.Reduce.MinSuccess > p.K { ... }
	return nil
}
```

**Composed shape for `TournamentLevelDefault`:**
```go
type TournamentLevelDefault struct {
	Enabled bool         `json:"enabled"`
	N       int32        `json:"n"`
	Panel   *VerifyPanel `json:"panel,omitempty"` // reuse VerifyPanel verbatim for K/seats/reduce
}
```
`ParseTournamentLevelDefaults` follows `ParseGenerateFilterLevelDefaults`'s exact skeleton (level-key closed-set check, N floor check) PLUS a `validateVerifyPanel(level, d.Panel)` call when `d.Panel != nil`, matching `ParseVerifyLevelDefaults`'s own composition (`verify_defaults.go` lines 152-156). Fail-closed error strings name the level and offending value, matching both precedents' doc-comment convention.

**Validation gap to close explicitly:** unlike `LevelVerifyDefault.Panel` (which may be nil = K=1 degenerate), D-11 requires K=2 at chart defaults, so `TournamentLevelDefault.Panel` should likely be required-non-nil when `Enabled: true` (or K defaults to a fixed floor) — decide and CEL/parse-validate accordingly; do not silently allow an enabled tournament with no panel config.

---

### `internal/controller/tournament.go` (NEW) — rank/tie-break, per-candidate K-panel dispatch, decision collection (controller, transform + request-response)

**Analog 1:** `internal/controller/tidepool.go` — `filterCandidateScore`/`filterTidepoolIndex`/`pickFilterWinner` (lines 315-399), reused UNMODIFIED, generalized from single-winner to ranked-list:
```go
const (
	filterScoreBlockerWeight = 1000
	filterScoreOtherWeight   = 1
)

func filterCandidateScore(d pkgdispatch.GateDecision) int {
	var blockers, other int
	for _, f := range d.Findings {
		if f.Severity == gateCommandFindingSeverity {
			blockers++
		} else {
			other++
		}
	}
	return blockers*filterScoreBlockerWeight + other*filterScoreOtherWeight
}

func filterTidepoolIndex(sibling *tideprojectv1alpha3.Task) int {
	raw, ok := sibling.GetLabels()[owner.LabelTidepoolIndex]
	if !ok {
		return math.MaxInt
	}
	idx, err := strconv.Atoi(raw)
	if err != nil {
		return math.MaxInt
	}
	return idx
}
```
See RESEARCH.md Pattern 1's full `rankTournamentCandidates` composition (lines 219-254 of RESEARCH.md) for the D-03 tie-break chain (score → blockers → findings → index) built directly on top of these two unmodified functions — extract `blockerCount` as a shared two-line helper from `filterCandidateScore`'s loop body rather than duplicating the severity-weight constants.

**Analog 2:** `internal/controller/verify_panel.go` — `reduceGateDecisions` (lines 81-100), reused UNMODIFIED, called once per candidate to fold that candidate's K seats into one `GateDecision`:
```go
func reduceGateDecisions(decisions []pkgdispatch.GateDecision, strategy string, minSuccess int) pkgdispatch.GateDecision {
	if len(decisions) == 0 {
		return pkgdispatch.GateDecision{
			Verdict: pkgdispatch.VerdictBlocked,
			Summary: "panel reduce: zero decisions present (fail-closed)",
		}
	}
	switch strategy {
	case pkgdispatch.ReducePanelStrategyDominance:
		return mergePanel(dominanceVerdict(decisions), strategy, decisions)
	case pkgdispatch.ReducePanelStrategyQuorum:
		return mergePanel(quorumVerdict(decisions, minSuccess), strategy, decisions)
	default:
		return pkgdispatch.GateDecision{
			Verdict: pkgdispatch.VerdictBlocked,
			Summary: fmt.Sprintf("panel reduce: unknown reduce strategy %q (fail-closed)", strategy),
		}
	}
}
```

**Analog 3 (per-candidate K-seat dispatch loop):** `task_controller.go` `dispatchVerifyPanel`'s seat loop (lines 3050-3115) composed with `dispatchOneFilterVerifier`'s per-candidate Job-build idiom (lines 3920-4018):
```go
for i, seat := range seats {
	_, envInJSON, bErr := r.buildVerifierSeatEnvelopeIn(task, project, attempt, token, seat)
	seatSuffix := "-seat" + strconv.Itoa(i)
	job := podjob.BuildJobSpec(podjob.BuildOptions{
		Kind:               podjob.JobKindVerifier,
		Task:               task,
		ParentObj:          task,
		Level:              "task",
		...
		EnvelopeSeatSuffix: seatSuffix,
	})
	job.Name = verifierJobName + seatSuffix
	job.Labels[owner.LabelVerifySeat] = strconv.Itoa(i)
	...
	if createErr := r.Create(ctx, job); createErr != nil {
		if !apierrors.IsAlreadyExists(createErr) { ... }
		// AlreadyExists: idempotent success — re-reconcile after a partial K-loop must not fail re-creating earlier seats.
	}
}
```
and (candidate-scoping half):
```go
job := podjob.BuildJobSpec(podjob.BuildOptions{
	Kind:                podjob.JobKindVerifier,
	...
	ReadOnly:            true,
	FilterCandidateUID:  string(sibling.UID),
	EnvelopeSeatSuffix:  filterVerifierEnvelopeSuffix,
	...
})
job.Labels[owner.LabelFilterVerifier] = "true"
```
Tournament's `dispatchTournamentPanel` composes both: `EnvelopeSeatSuffix: filterVerifierEnvelopeSuffix + "-seat" + strconv.Itoa(i)`, `FilterCandidateUID: string(sibling.UID)`, plus `job.Labels[owner.LabelVerifySeat]` AND `job.Labels[owner.LabelFilterVerifier]` both stamped (per RESEARCH.md Pattern 2). The Job is OWNED by the reduce Task (not the candidate sibling), mirroring `dispatchOneFilterVerifier`'s comment: "Owned by the REDUCE task ... so TaskReconciler's watch re-enqueues the reduce CR ... on this Job's completion."

**Envelope read-back — flagged genuinely new plumbing (RESEARCH.md Pattern 2, last paragraph):** neither the candidate-scoped filter reader nor the task-scoped panel reader natively covers "K seats for candidate X" — a small reader extension composing the existing `EnvelopeSeatSuffix` convention is required; do not assume an existing reader covers this.

**Error handling / fail-closed:** `reduceGateDecisions`'s own empty-slice and unknown-strategy branches are the house fail-closed idiom to mirror in the new envelope-read-back reader — a missing/unparseable seat envelope resolves to `VerdictBlocked`, never a silent pass (Pitfall 6 in RESEARCH.md — a plumbing bug that always returns zero seats must fail closed to BLOCKED, not to APPROVED).

---

### `internal/controller/tournament_merge.go` (NEW) — merge-member synthesis, dispatch, winner re-stamp (controller, request-response + event-driven)

**Analog 1:** `internal/controller/tidepool.go` `ensureRungWinnerCarried` (lines 597-662), called UNMODIFIED against the merge member once it Succeeds:
```go
func (r *TaskReconciler) ensureRungWinnerCarried(ctx context.Context, winnerSibling *tideprojectv1alpha3.Task, reduce *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project) (winnerCarryResult, error) {
	if winnerSibling.Spec.Rung == "" || winnerSibling.Spec.Rung == "task" {
		return carryViaBranch, nil
	}
	parentKind, _, parentObj, carry, err := r.resolveRungWinnerParent(ctx, winnerSibling, project)
	if err != nil {
		return carry, err
	}
	// reporterJobName is keyed on the WINNER SIBLING's own UID (Plan 57-22
	// DEFECT 2 fix), never ReporterJobNameFor(parentPlan.UID, attempt) — that
	// name collides with an ordinary ancestor-planner's own reporter Job ...
	reporterJobName := WinnerCarryReporterJobNameFor(winnerSibling.UID)
	var existing batchv1.Job
	getErr := r.Get(ctx, client.ObjectKey{Namespace: project.Namespace, Name: reporterJobName}, &existing)
	switch {
	case getErr == nil:
		if isJobSucceeded(&existing) { return carryDone, nil }
		if isJobFailed(&existing) { return carryFailedEmpty, nil }
		return carryPending, nil
	case apierrors.IsNotFound(getErr):
		if r.Deps.ReporterImage == "" { return carryPending, nil }
		job := BuildReporterJob(parentObj, project, r.sharedPVCName(), string(winnerSibling.UID), parentKind,
			ReporterOptions{ ReporterImage: ..., RequireChildren: true, WinnerCarrySiblingUID: string(winnerSibling.UID) }, r.Scheme)
		if cErr := r.Create(ctx, job); cErr != nil && !apierrors.IsAlreadyExists(cErr) { ... }
		return carryPending, nil
	default:
		return carryPending, fmt.Errorf(...)
	}
}
```
**Pitfall 5 (job-name collision, RESEARCH.md):** `WinnerCarryReporterJobNameFor(winnerSibling.UID)` is keyed on the DISPATCHING member's OWN UID, never `reduce.UID` or `parentPlan.UID` + a fixed suffix — this convention applies unmodified to the merge member ONLY if the merge member is a genuinely distinct Task CR with its own UID (reinforces the synthetic-member design).

**Analog 2:** `internal/controller/hosting_chain.go` `triggerGenerateFilterRound` (lines 254-369) — the trigger/park/hosting-chain/seed-Task-create idiom the merge dispatch's own Task-Create call should mirror (idempotent-via-deterministic-name check first, `ensureRungHostingChain` reused unmodified, `owner.StampProjectLabel` + `owner.EnsureOwnerRef` before Create, `apierrors.IsAlreadyExists` treated as idempotent success):
```go
seed := &tideprojectv1alpha3.Task{
	ObjectMeta: metav1.ObjectMeta{Name: roundName, Namespace: targetObj.GetNamespace()},
	Spec: tideprojectv1alpha3.TaskSpec{
		PlanRef:             planRef,
		FilesTouched:        []string{roundName},
		DeclaredOutputPaths: []string{roundName},
		PromptPath:          fmt.Sprintf("generate-filter/%s/prompt.md", roundName),
		SharedContext:       rungSeamGenerateFilterPrompt(targetObj),
		Tidepool: &tideprojectv1alpha3.TidepoolSpec{
			N: n, Rung: level,
			Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: reduceStrategyFilter, MinSuccess: 1},
		},
	},
}
owner.StampProjectLabel(seed, project.GetName())
if oErr := owner.EnsureOwnerRef(seed, targetObj, scheme); oErr != nil { ... }
if cErr := c.Create(ctx, seed); cErr != nil {
	if !apierrors.IsAlreadyExists(cErr) { ... }
}
```
The merge member's Task carries `Spec.Rung = <level>` exactly like this seed's siblings, but is Created only AFTER `pickTournamentBracket` resolves a winner + graft material (not at round-trigger time) — see RESEARCH.md Pattern 3 for the full "synthetic (N+1)th tidepool member" design and its three explicitly-flagged open design questions (merge Task's prompt content is new prompt-engineering work; whether the merge dispatch needs its own `expandConfigDeclaredTidepool` sub-round-trip or can be a plain Rung-carrying Task outside tidepool group labels — VERIFY before committing; merge-failure retry semantics per Open Question 1).

**D-06 re-entry — why zero new code is needed:** `stampFilterWinnerLoopStatus` (`task_controller.go:1015-1040`, the D-08 verdict-substitution write) is simply never called for a tournament reduce, so `maybeRunLevelVerify`'s EXISTING call site naturally re-validates the merged artifact on its own next reconcile — confirm this by reading `stampFilterWinnerLoopStatus`'s call site and its guard condition before implementation, to verify it truly gates on `reduceStrategyFilter` and not on a broader condition that would need updating.

---

### `internal/controller/hosting_chain.go` — `triggerTournamentRound` (controller, request-response)

**Analog:** same file, `triggerGenerateFilterRound` (full function, lines 254-369) — copy its exact control flow: config-gate check first (`false, ctrl.Result{}, nil` on closed gate), idempotency check via deterministic seed-Task name SECOND, rails-ceiling park via `ResolveTidepoolRails` (reused unmodified) THIRD, recover-path condition-clear FOURTH, `ensureRungHostingChain` (reused unmodified) FIFTH, seed-Task Create LAST. See the full excerpt above (Analog 2 under `tournament_merge.go`) for the exact idempotency/park/create idiom — `triggerTournamentRound` is structurally identical with `Reduce.Strategy: "tournament"` and N/K resolution instead of just N.

**D-12 mutual-exclusion insertion point:** per RESEARCH.md Pattern 4's last bullet, insert the check ONCE per reconcile, in each seam reconciler, BEFORE either `triggerTournamentRound` or `triggerGenerateFilterRound` fires — not inside either trigger function — so `triggerGenerateFilterRound` itself stays byte-unchanged. See "Shared Patterns: mutual exclusion" below for the condition-stamping excerpt.

---

### `internal/controller/tidepool.go` — `dispatchTidepoolReduce` switch extension (controller, request-response)

**Analog:** same file, the existing switch (lines 210-263):
```go
switch reduce.Strategy {
case reduceStrategyQuorum:
	... // deterministic, zero Jobs
case reduceStrategyJudge:
	// Phase 56 Plan 07 D-04: dispatch the judge's LLM Job through the
	// SAME Job/envelope path an ordinary Task uses — no new dispatch
	// machinery (task_controller.go's dispatchTidepoolJudge).
	return r.dispatchTidepoolJudge(ctx, task, project, siblings)
case reduceStrategyFilter:
	// Phase 59 FAN-04 D-05/D-06: ...
	return r.dispatchTidepoolFilter(ctx, task, project, siblings)
default:
	// CRD enum validation (ReduceSpec.Strategy) makes this unreachable in
	// a real cluster; guarded defensively rather than panicking.
	return taskGateResult{}, fmt.Errorf("dispatchTidepoolReduce: unknown reduce strategy %q on task %q", reduce.Strategy, task.Name)
}
```
Add `case reduceStrategyTournament: return r.dispatchTournamentReduce(ctx, task, project, siblings)` following the exact same one-line-delegate shape as the `judge`/`filter` cases — all real logic lives in `tournament.go`/`tournament_merge.go`, this switch arm stays a pure dispatch. Add `reduceStrategyTournament = "tournament"` alongside the existing `reduceStrategyQuorum`/`reduceStrategyJudge`/`reduceStrategyFilter` constants (grep their declaration site in the same file for the exact const-block location).

---

### `internal/controller/tidepool_rails.go` — reservation formula extension (controller, transform)

**Analog:** same file, `ensureTidepoolGroupReservation` (lines 330-431) — full function read above; RESEARCH.md's "Code Examples: reservation formula" section (lines 376-423 of RESEARCH.md) gives the exact ~10-line diff to apply: add a `reduceIsTournament` boolean alongside the existing `reduceIsJudge`/`reduceIsFilter`, extend the per-sibling loop to add K reservation slots (`filterVerifierReservationKey(uid) + "-seat" + strconv.Itoa(seat)`) instead of one, and add ONE more slot keyed on `reduce.UID` for the merge stage (reusing the exact `reduceIsJudge` single-slot-on-reduce-UID pattern). Do NOT touch the `incremental`/`groupAlreadyReserved` subtraction logic below the estimates-map loop (Pitfall 4 — it already generalizes correctly to a larger map).

**Key precedent comment to preserve the spirit of** (from the same function, lines 369-380):
```go
// Per-slot lifecycle guards (WR-06's second half): a slot is included in
// the estimates map ONLY while its dispatch is still owed. A terminal
// sibling's planner slot was already settled/released by that sibling's
// own completion path — re-reserving it here ... would leak headroom
// permanently ...
```
The K-per-candidate slots and the merge slot need the SAME lifecycle discipline: a Failed candidate drops its K verify slots (never verified); the merge slot drops once the merge Job settles.

---

### `charts/tide/values.yaml` — `subagent.tournament.levels.*` (config, CRUD)

**Analog 1:** `generateFilter.levels.*` (lines 422-435):
```yaml
  generateFilter:
    levels:
      plan:
        enabled: false
        "n": 3
      phase:
        enabled: false
        "n": 3
      milestone:
        enabled: false
        "n": 3
      project:
        enabled: false
        "n": 3
```
Note the mandatory quoted `"n"` key (Norway-problem discipline, explained in the comment block immediately above at lines 419-421) — reproduce this exactly for the tournament block's `"n"` key too.

**Analog 2:** `verify.levels.task.panel` (lines 379-384) for the embedded K/seats/reduce sub-block:
```yaml
        panel:
          k: 1
          seats: []
          reduce:
            strategy: dominance
            minSuccess: 1
```

**Composed D-11 shape:**
```yaml
  tournament:
    levels:
      plan:
        enabled: false
        "n": 3
        panel:
          k: 2
          seats: []
          reduce:
            strategy: dominance
            minSuccess: 1
      phase:
        enabled: false
        "n": 3
        panel: { k: 2, seats: [], reduce: { strategy: dominance, minSuccess: 1 } }
      milestone:
        enabled: false
        "n": 3
        panel: { k: 2, seats: [], reduce: { strategy: dominance, minSuccess: 1 } }
      project:
        enabled: false
        "n": 3
        panel: { k: 2, seats: [], reduce: { strategy: dominance, minSuccess: 1 } }
```
Comment block above the tournament key should mirror `generateFilter`'s comment style (lines 398-421) verbatim in tone — cite `N·(1+K)+1`, cite that this is a cost MULTIPLIER not a safety default (no sticky install-ON posture), cite the fail-closed manager-startup validation path.

---

### `charts/tide/templates/deployment.yaml` — `--tournament-levels-json` flag injection (config, CRUD)

**Analog:** same file, lines 69-74:
```yaml
          # phase53-verify-args-injected
          {{- if .Values.subagent.generateFilter }}
          {{- if .Values.subagent.generateFilter.levels }}
          - --generate-filter-levels-json={{ .Values.subagent.generateFilter.levels | toJson }}
          {{- end }}
          {{- end }}
          # phase59-generate-filter-args-injected
```
Add an equivalent guarded block for `.Values.subagent.tournament.levels`, tagged with a `# phase61-tournament-args-injected` marker comment following the existing per-phase marker-comment convention (grep for other `# phaseNN-*-injected` markers in this file to confirm the convention before authoring a new one).

---

### `cmd/manager/main.go` — tournament flag parse (config, transform)

**Analog:** same file — flag declaration (lines 193-200):
```go
	flag.StringVar(&verifyLevelsJSON, "verify-levels-json", "",
		"JSON map of level to verify posture defaults (Helm subagent.verify.levels, D-01/D-04); validated at startup")
	// Phase 59 flag (D-02/D-14/D-15): the structured per-level generate-and-
	// filter posture map, mirroring --verify-levels-json's flag shape exactly
	// (one structured value, not four discrete TIDE_GENERATE_FILTER_* env vars).
	flag.StringVar(&generateFilterLevelsJSON, "generate-filter-levels-json", "",
		"JSON map of level to generate-and-filter posture defaults "+
			"(Helm subagent.generateFilter.levels, D-02/D-14/D-15); validated at startup")
```
and fail-closed parse call (lines 310-318):
```go
	// Phase 59 startup validation (T-59-02-01 / ASVS V5): identical fail-fast
	// shape to --verify-levels-json above — the PARSED map populates
	// plannerDeps.GenerateFilterDefaults below.
	generateFilterLevelDefaults, err := pkgdispatch.ParseGenerateFilterLevelDefaults(generateFilterLevelsJSON)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid --generate-filter-levels-json: %v\n", err)
		os.Exit(1)
	}
```
Add `tournamentLevelsJSON` following the identical declare/parse/`os.Exit(1)`-on-error shape, then thread the parsed `map[string]pkgdispatch.TournamentLevelDefault` into `PlannerReconcilerDeps.TournamentDefaults` (mirrors `GenerateFilterDefaults`'s own threading — grep its assignment site near the `plannerDeps` construction for the exact insertion point).

---

### `internal/subagent/common/templates/{phase,milestone,project}_planner.tmpl` — tournament emission directive (prompt template, transform)

**Analog:** `phase_planner.tmpl` lines 52-66 (the existing generate-filter emission-guard block):
```gotemplate
{{- /* WHY: generate-and-filter emission ceiling injection (Phase 59 D-04/
     D-18 second trigger leg) — the phase planner MUST know the per-child
     ceiling before authoring a Plan child that requests a round, or an
     over-ceiling request gets silently parked at the round-trigger instead
     of being the rare backstop it is meant to be. Guarded so a dark (zero)
     ceiling renders nothing — a closed generateFilter gate means this
     prompt stays byte-identical to its pre-Phase-59 output (D-15). */ -}}
{{if .GenerateFilterN}}
A Plan child you emit MAY carry a generate-and-filter request in its spec
JSON: "generateFilter": {"n": <N>} — N candidate plan authors run this
child's decomposition in parallel and a filter step selects the strongest
result. EVERY generateFilter request you emit — not just the first — must
request N <= {{.GenerateFilterN}}. Exceeding this ceiling is rejected; the
round never fires.
{{end}}
```
Add an analogous `{{if .TournamentN}}...{{end}}` block, worded per the Opus literal-instruction guidance (CLAUDE.md's "explicit per-item scope" directive) — state plainly that EVERY tournament request emitted, not just the first, must respect the ceiling, and that a tournament request and a generateFilter request are mutually exclusive on the SAME child (D-12) — spell this out explicitly rather than assuming the model infers it. **Scope note:** this directive belongs on `project_planner.tmpl` (emits Milestones), `milestone_planner.tmpl` (emits Phases), and `phase_planner.tmpl` (emits Plans) — NOT `plan_planner.tmpl`, because `TaskSpec` carries no `GenerateFilterRequest`/`TournamentRequest` field (Task-seam tournament is explicitly out of scope, D-09) and `plan_planner.tmpl` correspondingly has no existing `generateFilter` directive to mirror — confirmed by grep: `plan_planner.tmpl` does not reference `generateFilter` today.

**Ratchet discipline:** these three templates are among the FIVE byte-ratcheted templates (`internal/eval/testdata/ratchets/{milestone,phase,plan,project}_planner.txt` + `task_executor.txt`) — any edit here MUST co-bump the matching ratchet file in the SAME commit (CLAUDE.md's STRICT discipline, RESEARCH.md's Sources section confirms this file list).

---

### `internal/subagent/common/templates/system_merge.tmpl` (NEW) — merge-role prompt (prompt template, request-response)

**Analog:** no byte-for-byte precedent — the closest structural sibling is `internal/subagent/common/templates/system_shadow.tmpl`, the floor-judge template that (per `prompt_templates.go` line 94-96) "carries NO byte ratchet (only the five planner/executor templates ... are ratcheted); it is pinned by TestRenderExecutorShadowFloorPrompt instead." A new `system_merge.tmpl` follows the SAME non-ratcheted-but-render-test-pinned discipline — author a `TestRenderTournamentMergePrompt`-style test (grep `TestRenderExecutorShadowFloorPrompt`'s own file for the exact render-test idiom to mirror) rather than adding this template to the ratchet set.

**Content requirements (genuinely new authoring, per RESEARCH.md Pattern 3's flagged item #1 and CLAUDE.md's coverage-not-conservatism directive):** the template must explicit-scope "graft the winner's base + best ideas from EVERY floor-clearing runner-up you're given — not just the first" (the Opus literal-instruction lesson), and must explicitly instruct "never a from-scratch rewrite" (D-05's exact prohibition) to prevent the model degrading the merge into a fresh generation.

---

### `internal/controller/generate_filter_salvage.go` — `SalvageRecord`/`SalvageCandidate` field growth + salvage extension (controller, transform + file-I/O)

**Analog:** same file, `SalvageRecord`/`SalvageCandidate` (lines 89-114) and `buildSalvageRecord` (lines 191-231):
```go
type SalvageRecord struct {
	APIVersion  string             `json:"apiVersion"`
	Kind        string             `json:"kind"`
	Round       string             `json:"round"`
	Rung        string             `json:"rung"`
	GeneratedAt time.Time          `json:"generatedAt"`
	Candidates  []SalvageCandidate `json:"candidates"`
}

type SalvageCandidate struct {
	Index       int                   `json:"index"`
	Sibling     string                `json:"sibling"`
	Branch      string                `json:"branch"`
	Winner      bool                  `json:"winner"`
	Verdict     pkgdispatch.Verdict   `json:"verdict"`
	Summary     string                `json:"summary,omitempty"`
	Findings    []pkgdispatch.Finding `json:"findings,omitempty"`
	ChildCRDs   []salvageChildCRD     `json:"childCRDs,omitempty"`
	Score       int                   `json:"score"`
	Recoverable bool                  `json:"recoverable"`
}
```
D-08 additive fields: `TieBreakKeys` (or fold into the existing `Score` field's semantics — decide whether tie-break keys need their own field or are derivable from `Score`+`Findings`+`Index` already present) on `SalvageCandidate`, and a top-level `MergeProvenance` field on `SalvageRecord` (what the graft took from which runner-up — a `[]string` or small struct keyed by runner-up sibling name). Follow `buildSalvageRecord`'s existing redact-then-bound discipline (`salvageBoundText`, called on lines 222-223) for ANY new free-text field — never write raw LLM-authored merge-provenance text into the record without routing it through `salvageBoundText` first.

**Redaction chokepoint (Security Domain, RESEARCH.md line 549):** the merge Job's PROMPT construction is a NEW content-assembly path distinct from the salvage record's own write path — `internal/harness/redact.String` must ALSO gate prompt assembly, not just the salvage record. Verify this explicitly; do not assume the salvage record's redaction coverage extends to the merge prompt for free.

---

## Shared Patterns

### Reject/park/hold condition (D-12 mutual exclusion, D-11 shape ceiling)
**Source:** `internal/controller/tidepool_rails.go` `setTidepoolShapeParkedCondition`/`clearTidepoolShapeParkedCondition` (lines 87-121), also mirrored in `hosting_chain.go` `setGenerateFilterRoundParkedCondition`/`clearGenerateFilterRoundParkedCondition` (lines 187-219)
**Apply to:** `triggerTournamentRound`'s own shape-ceiling park, AND the new D-12 mutual-exclusion condition
```go
func setTidepoolShapeParkedCondition(conditions *[]metav1.Condition, n int32, rails TidepoolRails) bool {
	existing := meta.FindStatusCondition(*conditions, tideprojectv1alpha3.ConditionTidepoolShapeParked)
	if existing != nil && existing.Status == metav1.ConditionTrue {
		return false // idempotent
	}
	meta.SetStatusCondition(conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionTidepoolShapeParked,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonTidepoolOverMaxShape,
		Message:            tidepoolShapeParkedMessage(n, rails),
		LastTransitionTime: metav1.Now(),
	})
	return true
}
```
RESEARCH.md's own D-12 excerpt (lines 425-445) already drafts the exact `setTournamentGenerateFilterConflictCondition` function following this shape — use it verbatim as the starting point, choosing the condition-type/reason names per the "tide metaphor where natural" discretion CONTEXT.md leaves open.

### Budget pre-flight (single `ReservationStore`, whole-shape atomic reservation)
**Source:** `internal/controller/tidepool_rails.go` `ensureTidepoolGroupReservation` (lines 330-431)
**Apply to:** `internal/controller/tournament.go`/`tournament_merge.go` — NEITHER file should call `HasHeadroom`/`ReserveGroup` itself (Pitfall 3); all reservation logic lives in the ONE extended function in `tidepool_rails.go`, called from the SAME `gateChecks` call site every other tidepool shape already uses.

### Winner-carry materialization
**Source:** `internal/controller/tidepool.go` `ensureRungWinnerCarried` (lines 597-662)
**Apply to:** the merge member's own materialization — called UNMODIFIED once the merge Task Succeeds and is re-stamped `LabelTidepoolWinner`.

### Fail-closed verdict fold
**Source:** `internal/controller/verify_panel.go` `reduceGateDecisions` (lines 81-100)
**Apply to:** `collectTournamentDecisions`'s per-candidate K-seat fold — an empty or malformed seat set must resolve to `VerdictBlocked`, never a false `VerdictApproved`.

### Owner-ref + idempotent Create idiom
**Source:** every trigger/dispatch function cited above (`triggerGenerateFilterRound`, `dispatchOneFilterVerifier`, `dispatchVerifyPanel`'s seat loop) shares the exact same three-line tail:
```go
if oErr := owner.EnsureOwnerRef(job_or_task, parent, r.Scheme); oErr != nil {
	return fmt.Errorf("...: ensure owner ref: %w", oErr)
}
if cErr := r.Create(ctx, job_or_task); cErr != nil {
	if !apierrors.IsAlreadyExists(cErr) {
		return fmt.Errorf("...: create ...: %w", cErr)
	}
	// AlreadyExists: idempotent success — watch-lag race or partial-loop retry.
}
```
**Apply to:** every new Create call site in `tournament.go`/`tournament_merge.go`/`hosting_chain.go`'s `triggerTournamentRound` — this idiom is load-bearing for re-reconcile safety after a partial K-loop or partial round dispatch (Pitfall 3's "never orphan a partial fan-out" concern applies at the code-idiom level too, not just the budget level).

## No Analog Found

None — every file in this phase's scope has at least a role-match analog. The two files with only MEDIUM-confidence (role-match, not exact) analogs are flagged above:
- `internal/controller/tournament_merge.go` — the synthetic-tidepool-member design is RESEARCH.md's own Assumption A1 (MEDIUM confidence); verify `ensureRungWinnerCarried`'s caller assumptions extend to a non-seed-expanded member BEFORE committing task breakdown to this shape.
- `internal/subagent/common/templates/system_merge.tmpl` — genuinely new prompt content; `system_shadow.tmpl` is a structural (non-ratcheted, render-test-pinned) analog only, not a content analog.

## Metadata

**Analog search scope:** `api/v1alpha3/`, `internal/controller/` (tidepool.go, tidepool_rails.go, verify_panel.go, hosting_chain.go, generate_filter_salvage.go, task_controller.go, tidepool_schema_test.go), `pkg/dispatch/` (generate_filter_defaults.go, verify_defaults.go), `charts/tide/` (values.yaml, templates/deployment.yaml), `cmd/manager/main.go`, `internal/subagent/common/templates/`, `internal/owner/label.go`
**Files scanned:** ~20 source files read in full or targeted-section form (all cited above); RESEARCH.md's own Sources section (12 files, full or near-full reads) cross-verified against this session's independent reads — no discrepancies found, one clarification added (the emission directive lands on `{phase,milestone,project}_planner.tmpl`, not `plan_planner.tmpl` — confirmed by grep, `plan_planner.tmpl` has no existing `generateFilter` reference since `TaskSpec` carries no request field).
**Pattern extraction date:** 2026-08-04

---

*Phase: 61-Tournament Selection (Cost-Gated Opt-In)*
*Patterns mapped: 2026-08-04*
