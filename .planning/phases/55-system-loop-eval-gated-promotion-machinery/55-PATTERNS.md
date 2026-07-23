# Phase 55: System Loop — Eval-Gated Promotion Machinery - Pattern Map

**Mapped:** 2026-07-22
**Files analyzed:** 12 (8 new/modified production files + 4 test files)
**Analogs found:** 12 / 12 (all have a HIGH-confidence, directly-read codebase analog — this phase composes existing primitives, per RESEARCH.md's "no new mechanism classes" framing)

## File Classification

| New/Modified File | Role | Data Flow | Closest Analog | Match Quality |
|--------------------|------|-----------|-----------------|----------------|
| `api/v1alpha3/system_candidate_types.go` | model (CRD type) | CRUD | `api/v1alpha3/wave_types.go` | exact (explicitly cited in RESEARCH.md as the structural template) |
| `api/v1alpha3/system_experiment_types.go` | model (CRD type) | CRUD | `api/v1alpha3/wave_types.go` (shape) + `api/v1alpha3/loop_types.go` (`EvaluationSummary` reuse) | exact |
| `internal/systemloop/doc.go` | config (package doc / import-boundary note) | n/a | `internal/eval/doc.go` | exact (RESEARCH.md: "mirrors `internal/eval/doc.go`'s own discipline") |
| `internal/systemloop/candidate_controller.go` | controller | CRUD / event-driven | `internal/controller/wave_controller.go` | role-match (simplest existing six-step reconciler in the repo) |
| `internal/systemloop/experiment_controller.go` | controller | event-driven + request-response | `internal/controller/milestone_controller.go` (AwaitingApproval park) + `internal/controller/task_controller.go` (dispatch Job creation) | role-match (composite — no single existing controller does both park-for-approval AND dispatch-a-Job in the same shape) |
| `internal/systemloop/manifest_intersection.go` | utility | transform | `internal/webhook/v1alpha3/file_touch_utils.go` (`ComputeFileTouchMismatches`) | exact (explicitly named precedent in RESEARCH.md Pattern 3) |
| `internal/systemloop/eval_budget.go` | service / utility (halt-condition + reservation instance) | CRUD (Condition set/check) | `internal/controller/billing_halt.go` (check/set-if-needed idiom) + `internal/budget/reservation.go` (`ReservationStore` type) | exact (RESEARCH.md: "a fourth instance of this pattern") |
| `cmd/tide/approve.go` (MODIFY — add `findAwaitingSystem`) | route (CLI verb) | request-response | itself — `findAwaitingTask` (same file, lines 455-470) | exact (self-analog; RESEARCH.md: "follow the exact shape of `findAwaitingTask`") |
| `cmd/manager/main.go` (MODIFY — wire new reconciler(s)) | config (manager wiring) | n/a | itself — `WaveReconciler{...}.SetupWithManager(mgr)` block (lines 606-620) | exact (self-analog; every reconciler is wired the same way) |
| `api/v1alpha3/system_candidate_types_test.go`, `system_experiment_types_test.go` | test | n/a | `api/v1alpha3/schema_test.go` | exact (structural type-shape unit tests, no envtest) |
| `internal/systemloop/*_test.go` (controller envtest suite) | test | n/a | `internal/controller/suite_test.go` (envtest bootstrap) | role-match |
| `internal/systemloop/eval_budget_test.go`, `manifest_intersection_test.go` | test | n/a | `internal/controller/billing_halt_test.go` / `internal/controller/file_touch_gate_test.go` | exact (pure-function unit-test style) |
| `cmd/tide/approve_test.go` (MODIFY) | test | n/a | itself — existing `findAwaiting*` test cases in the same file | exact |

## Pattern Assignments

### `api/v1alpha3/system_candidate_types.go` (model, CRUD)

**Analog:** `api/v1alpha3/wave_types.go` (entire file, 100 lines — read in full, it is the simplest CRD in the repo and RESEARCH.md cites it verbatim as the template)

**Full shape to copy** (`api/v1alpha3/wave_types.go:17-99`):
```go
package v1alpha3

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type WaveSpec struct {
	// ProjectRef is the name of the owning Project (same namespace).
	// +kubebuilder:validation:MinLength=1
	ProjectRef string `json:"projectRef"`

	// +kubebuilder:validation:Minimum=0
	WaveIndex int `json:"waveIndex"`
}

// WaveStatus defines the observed state of Wave.
// Everything observed about this wave lives here, NOT in Spec.
type WaveStatus struct {
	// +optional
	Phase string `json:"phase,omitempty"`

	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// TaskRefs lists the Task names dispatched in this wave (observation only).
	// +optional
	TaskRefs []string `json:"taskRefs,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:storageversion
// +kubebuilder:resource:scope=Namespaced
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Status",type=string,JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"

// Wave is the Schema for the waves API
type Wave struct {
	metav1.TypeMeta `json:",inline"`
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`
	// +required
	Spec WaveSpec `json:"spec"`
	// +optional
	Status WaveStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// WaveList contains a list of Wave
type WaveList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []Wave `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Wave{}, &WaveList{})
}
```

**Field-shape guidance (Claude's-Discretion, per RESEARCH.md Pitfall 5 "grow-per-consumer"):** `SystemCandidateSpec` should carry only identity/version + kind ({template|prompt|runtime|config}) + declared touched-paths (Architecture Diagram box 2) — resist the full five-dimension `notes/five-loop-model.md` shape until Phase 57 needs it. `SystemCandidateStatus` follows `WaveStatus`'s discipline exactly: `Phase string` + `Conditions []metav1.Condition`, never an accumulating history (CRD `.status`-only doctrine, `make verify-no-aggregates` gate).

**Do NOT copy `TaskRefs`-style observation slices uncapped** — if `SystemCandidateStatus` needs an experiment-refs observation field, bound it the way `RunEvidence.ChangedFiles` bounds itself (see `pkg/dispatch/run_evidence.go:94-96`, `MaxRunEvidenceChangedFiles = 100`) rather than an unbounded `[]string`.

---

### `api/v1alpha3/system_experiment_types.go` (model, CRUD)

**Analog 1 (CRD shape):** `api/v1alpha3/wave_types.go` — same Spec/Status/List/init() boilerplate as above.

**Analog 2 (evidence-packet field reuse):** `api/v1alpha3/loop_types.go:162-185` — `EvaluationSummary` is the Phase-49 contract to embed verbatim in `SystemExperimentStatus`, not reinvent:
```go
// Source: api/v1alpha3/loop_types.go:162-185 — VERIFIED
type EvaluationSummary struct {
	// Decision is the locally-scoped verdict string ("APPROVED",
	// "REPAIRABLE", or "BLOCKED") — never the imported pkg/dispatch.GateDecision
	// type, per the two-homes design note above.
	// +kubebuilder:validation:Enum=APPROVED;REPAIRABLE;BLOCKED
	// +optional
	Decision string `json:"decision,omitempty"`

	// +kubebuilder:validation:Minimum=0
	// +optional
	FindingsCount int32 `json:"findingsCount,omitempty"`

	// +kubebuilder:validation:Minimum=0
	// +optional
	HighSeverityCount int32 `json:"highSeverityCount,omitempty"`

	// +optional
	CompletedAt *metav1.Time `json:"completedAt,omitempty"`
}
```
`SystemExperiment.Spec` should carry `CandidateRef string`, `BaselineRef string` (or equivalent trailing-baseline pointer, per RESEARCH.md Pitfall 4 — recommend a git-committed versioned snapshot reference, not a live query), and an `EvalBudget`-shaped cap. `SystemExperiment.Status` carries `Phase` (reuse the existing `LevelPhase*` vocabulary where it fits — `AwaitingApproval`, `Succeeded`, `Failed` — see Shared Patterns below), the embedded `EvaluationSummary`, and an `ExitReason` string — never a derived schedule or full run history.

**Candidate identity/version fields already exist — reference, don't reinvent** (`pkg/dispatch/run_evidence.go:76-86`):
```go
// Model is the model identifier this attempt ran under, echoed from
// EnvelopeIn.Provider.Model — never re-derived.
Model string `json:"model,omitempty"`

// PromptVersion is the compiled-in prompt-template version this attempt
PromptVersion string `json:"promptVersion,omitempty"`

// RuntimeVersion is the executor runtime (CLI) version this attempt ran
RuntimeVersion string `json:"runtimeVersion,omitempty"`
```
SYS-01's "recorded candidate identity/version" = persisting/referencing these already-produced fields on `SystemCandidate.Spec` or `.Status`, not inventing a parallel identity scheme.

---

### `internal/systemloop/doc.go` (config, import-boundary note)

**Analog:** `internal/eval/doc.go` (entire file, 53 lines)

**Pattern to mirror** (`internal/eval/doc.go:45-53`):
```go
// Import boundary — this package MUST NOT import:
//   - internal/controller  (import cycle: controller → subagent → eval)
//   - internal/budget      (import cycle: budget → metrics → eval)
//   - internal/metrics     (import cycle: metrics → eval)
//   - api/v1alpha3         (import cycle: api → controller → eval)
//
// The only allowed project-package imports are internal/subagent/common
// (LoadPromptTemplate) and pkg/dispatch (EnvelopeIn fixture type).
package eval
```
**Critical divergence:** `internal/systemloop/doc.go` states the OPPOSITE boundary — it is FREE to import `api/v1alpha3`, `internal/controller`-adjacent helpers it needs (`internal/gates`, `internal/budget`), and `pkg/dispatch` types, but MUST NOT import `internal/eval` itself (see Common Pitfall 2 in Shared Patterns). Document this explicitly, mirroring the specificity of the `eval` boundary comment — this is the phase's own new precedent (RESEARCH.md State of the Art: "First halt condition... intentionally NOT part of the shared chain — document this divergence clearly").

---

### `internal/systemloop/candidate_controller.go` (controller, CRUD/event-driven)

**Analog:** `internal/controller/wave_controller.go` (entire file, 287 lines — read in full; simplest existing reconciler)

**Imports pattern** (`wave_controller.go:19-41`):
```go
import (
	"context"
	"fmt"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch"
	"github.com/jsquirrelz/tide/internal/finalizer"
	"github.com/jsquirrelz/tide/internal/owner"
)
```

**Six-step Reconcile skeleton** (`wave_controller.go:72-122`):
```go
func (r *WaveReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := logf.FromContext(ctx)

	// 1. Fetch the CRD.
	var wave tideprojectv1alpha3.Wave
	if err := r.Get(ctx, req.NamespacedName, &wave); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	// 2. Handle deletion with a bounded-deadline cleanup (CTRL-05).
	if !wave.DeletionTimestamp.IsZero() {
		return finalizer.HandleDeletion(ctx, r.Client, &wave, waveFinalizer,
			func(_ context.Context) error {
				logger.Info("wave cleanup", "name", wave.Name)
				return nil
			}, finalizerCleanupTimeout)
	}

	// 3. Ensure finalizer is set on create.
	if !controllerutil.ContainsFinalizer(&wave, waveFinalizer) {
		controllerutil.AddFinalizer(&wave, waveFinalizer)
		if err := r.Update(ctx, &wave); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}

	// 4. Owner ref to parent — set at create time by the creating reconciler, not here.

	// 5. Reconcile body.
	// ...

	// 6. Update status conditions and persist via Status().Update/Patch.
	meta.SetStatusCondition(&wave.Status.Conditions, metav1.Condition{...})
	if err := r.Status().Update(ctx, &wave); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}
```

**SetupWithManager pattern** (`wave_controller.go:261-286`) — namespace-filter predicate + `AnnotationChangedPredicate` self-watch (needed here too, since `SystemCandidate`/`SystemExperiment` will also react to operator annotation writes):
```go
func (r *WaveReconciler) SetupWithManager(mgr ctrl.Manager) error {
	nsPred := predicate.NewPredicateFuncs(func(obj client.Object) bool {
		if r.WatchNamespace == "" {
			return true
		}
		return obj.GetNamespace() == r.WatchNamespace
	})
	annotationOnly := predicate.AnnotationChangedPredicate{}
	return ctrl.NewControllerManagedBy(mgr).
		For(&tideprojectv1alpha3.Wave{}).
		Watches(
			&tideprojectv1alpha3.Wave{},
			handler.EnqueueRequestsFromMapFunc(func(_ context.Context, obj client.Object) []reconcile.Request {
				return []reconcile.Request{{NamespacedName: client.ObjectKeyFromObject(obj)}}
			}),
			builder.WithPredicates(annotationOnly),
		).
		WithEventFilter(nsPred).
		WithOptions(controller.Options{MaxConcurrentReconciles: r.MaxConcurrentReconciles}).
		Named("wave").
		Complete(r)
}
```

---

### `internal/systemloop/experiment_controller.go` (controller, event-driven + request-response)

**Analog 1 — parking at AwaitingApproval** (`internal/controller/milestone_controller.go:1071-1099`):
```go
// patchMilestoneAwaitingApproval parks the Milestone at Status.Phase=AwaitingApproval
// with ConditionWaveOrLevelPaused True. Returns ctrl.Result{} with no requeue —
// only an AnnotationChangedPredicate-triggered re-reconcile (via the approve
// annotation write) advances the level (no-polling mitigation).
func (r *MilestoneReconciler) patchMilestoneAwaitingApproval(ctx context.Context, ms *tideprojectv1alpha3.Milestone, policy tideprojectv1alpha3.GatePolicy) (ctrl.Result, error) {
	reason := tideprojectv1alpha3.ReasonAwaitingApproval
	message := "Milestone awaiting operator approve annotation (tideproject.k8s/approve-milestone=true)"
	return patchLevelStatus(ctx, r.Client, ms, &ms.Status.Conditions, &ms.Status.Phase, tideprojectv1alpha3.LevelPhaseAwaitingApproval, true, ctrl.Result{},
		metav1.Condition{
			Type:    tideprojectv1alpha3.ConditionWaveOrLevelPaused,
			Status:  metav1.ConditionTrue,
			Reason:  reason,
			Message: message,
		},
	)
}
```
For `SystemExperiment`, the equivalent is: after the evidence packet is written to `.Status`, call `gates.CheckApprove(experiment, "system")` — if false and not yet parked, patch `Status.Phase = AwaitingApproval` with an analogous message pointing at `tideproject.k8s/approve-system=true`. **Governing decision (RESEARCH.md Open Question 2, recommended reading):** treat `"system"` as hardcoded always-requires-approval — do not wire it into a configurable `GatePolicy` enum the way milestone/phase/plan/task are (`policy == gates.PolicyPause` branch above should NOT have a `system` analog that allows `auto`).

**Analog 2 — gate check reuse (zero package changes)** (`internal/gates/annotation.go:65-77`):
```go
// CheckApprove returns true iff obj.GetAnnotations()[approve-<level>] equals
// the literal string "true" (strict). Any other value (including "TRUE",
// "false", or empty) returns false.
func CheckApprove(obj client.Object, level string) bool {
	if obj == nil {
		return false
	}
	v, ok := obj.GetAnnotations()[AnnotationApprovePrefix+level]
	return ok && v == "true"
}
```
Call as `gates.CheckApprove(experiment, "system")` exactly like `MilestoneReconciler` calls it with `"milestone"` — zero package changes needed (RESEARCH.md Pattern 1).

**Analog 3 — fail-closed verdict classification (reuse verbatim)** (`pkg/dispatch/verdict.go:95-118`):
```go
func ClassifyVerdict(raw json.RawMessage) Verdict {
	if len(raw) == 0 {
		return VerdictBlocked // empty JSON
	}
	var parsed struct {
		Verdict string `json:"verdict"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return VerdictBlocked // malformed
	}
	switch Verdict(parsed.Verdict) {
	case VerdictApproved, VerdictRepairable, VerdictBlocked:
		return Verdict(parsed.Verdict)
	default:
		return VerdictBlocked // missing/unrecognized verdict field
	}
}
```
The candidate-vs-baseline judgment should call this directly (`import "github.com/jsquirrelz/tide/pkg/dispatch"`) rather than re-parsing `out.json` with a bespoke switch.

**Dispatch-site pitfall (from RESEARCH.md, load-bearing for this file specifically):** the eval-budget headroom check (see `eval_budget.go` below) and the SYS-03 manifest-intersection check (see `manifest_intersection.go` below) must both be called from THIS file's own dispatch call site — never folded into `internal/controller/dispatch_helpers.go:checkDispatchHolds` (Common Pitfall 1).

---

### `internal/systemloop/manifest_intersection.go` (utility, transform)

**Analog:** `internal/webhook/v1alpha3/file_touch_utils.go` — `ComputeFileTouchMismatches` (read in full, lines 33-102+)

**Type shape to mirror** (`file_touch_utils.go:33-37`):
```go
type FileTouchMismatchPair struct {
	TaskA      string
	TaskB      string
	SharedPath string // the EXACT path shared between TaskA.filesTouched and TaskB.filesTouched
}
```

**Set-intersection algorithm to mirror** (`file_touch_utils.go:62-102`, condensed):
```go
func ComputeFileTouchMismatches(tasks []tideprojectv1alpha3.Task) []FileTouchMismatchPair {
	// Build name -> dependsOn set for fast lookup.
	dependsOnSet := make(map[string]map[string]struct{}, len(tasks))
	for i := range tasks {
		t := &tasks[i]
		deps := make(map[string]struct{}, len(t.Spec.DependsOn))
		for _, d := range t.Spec.DependsOn {
			deps[d] = struct{}{}
		}
		dependsOnSet[t.Name] = deps
	}

	var mismatches []FileTouchMismatchPair
	for i := range tasks {
		for j := i + 1; j < len(tasks); j++ {
			a, b := &tasks[i], &tasks[j]
			if a.Name > b.Name {
				a, b = b, a
			}
			// EXACT-equality intersection only (Pitfall G defense: "x.go" and
			// "x_test.go" are different strings — they do NOT intersect).
			bFiles := make(map[string]struct{}, len(b.Spec.FilesTouched))
			for _, f := range b.Spec.FilesTouched {
				bFiles[f] = struct{}{}
			}
			var shared []string
			for _, f := range a.Spec.FilesTouched {
				if _, ok := bFiles[f]; ok {
					shared = append(shared, f)
				}
			}
			if len(shared) == 0 {
				continue
			}
			// ... declared-edge exemption check, then append pairs ...
		}
	}
	return mismatches
}
```

**How to adapt for SYS-03:** replace the two Task-vs-Task file sets with ONE candidate's changed-file manifest (`pkg/dispatch.RunEvidence.ChangedFiles`, already `git --name-status`) intersected against a declared "protected" path set (evaluator harness code, baseline snapshot, fixture/golden files) — a single-set intersection, simpler than the pairwise O(N²) loop above, computed BEFORE any eval dispatch (RESEARCH.md Pattern 3, Architecture Diagram box "SYS-03 manifest check"). Hard-block (never park-and-continue) on non-empty intersection, per SYS-03's "hard-blocked or elevated-approval, never silently promoted."

**Call-site precedent** (`internal/controller/plan_controller.go:2339-2349`, structural reference for WHERE/WHEN to call — read via grep, not full-file):
```go
mismatches := webhookv1alpha3.ComputeFileTouchMismatches(taskList.Items)
if len(mismatches) > 0 {
	// Park: ValidationState=FileTouchMismatch, no wave derivation, no dispatch.
	return r.patchPlanFileTouchMismatch(ctx, plan, mismatches)
}
```
Mirror this exact "compute intersection, block BEFORE dispatch" ordering in `experiment_controller.go`'s dispatch path — call `systemloop.ComputeManifestIntersection(...)` before creating any baseline/candidate Job.

---

### `internal/systemloop/eval_budget.go` (service/utility, CRUD Condition + reservation)

**Analog 1 — halt-condition check/set-if-needed idiom** (`internal/controller/billing_halt.go`, entire file, 130 lines):
```go
// checkBillingHalt returns true if the Project has a BillingHalt=True condition...
// Nil-safe: a nil project returns false.
func checkBillingHalt(project *tideprojectv1alpha3.Project) bool {
	if project == nil {
		return false
	}
	return meta.IsStatusConditionTrue(project.Status.Conditions, tideprojectv1alpha3.ConditionBillingHalt)
}

// setBillingHaltIfNeeded classifies reason; if it is a billing failure,
// stamps BillingHalt=True with Reason=CreditBalanceTooLow via the status
// subresource. Nil project is a safe no-op.
func setBillingHaltIfNeeded(ctx context.Context, c client.Client, project *tideprojectv1alpha3.Project, reason string, jobStart time.Time) error {
	if project == nil {
		return nil
	}
	if !isBillingFailureReason(reason) {
		return nil
	}
	patch := client.MergeFrom(project.DeepCopy())
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionBillingHalt,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonCreditBalanceTooLow,
		Message:            "...",
		LastTransitionTime: metav1.Now(),
	})
	return c.Status().Patch(ctx, project, patch)
}
```
Adapt as `checkEvalBudgetHalt` / `setEvalBudgetHaltIfNeeded` — **but note the target object differs**: Billing/Failure/Verify halts stamp `Project.Status.Conditions` because they gate production dispatch project-wide. `ConditionEvalBudgetHalt` should be stamped on the `SystemExperiment` (or a System-loop-scoped object), NOT on `Project`, to keep it structurally impossible for `checkDispatchHolds` (which only ever reads `Project.Status.Conditions`) to accidentally observe it — this is the concrete mechanism behind RESEARCH.md's Common Pitfall 1 warning.

**Analog 2 — halt-condition constant declaration site** (`api/v1alpha3/shared_types.go:264-282`, pattern for the new constant block — add to `shared_types.go` or a `systemloop`-local equivalent, matching the existing doc-comment density):
```go
// Phase 13 condition + reason vocabulary — provider billing halt (HALT-01).
const (
	// ConditionBillingHalt — provider returned a credit-exhaustion 400;
	// new dispatch is halted project-wide until the operator refills credits
	// and runs `tide resume`. Set by reconciler billing classifier on Project;
	// read by all five dispatch gates; cleared by tide resume. Phase 13 HALT-01.
	ConditionBillingHalt = "BillingHalt"

	// ReasonCreditBalanceTooLow — Anthropic API returned HTTP 400 with
	// "credit balance" in the error body. Set on Project by the reconciler
	// billing classifier.
	ReasonCreditBalanceTooLow = "CreditBalanceTooLow"

	// AnnotationBillingResumedAt — RFC3339 timestamp stamped by `tide resume`
	// when clearing the BillingHalt condition.
	AnnotationBillingResumedAt = "tideproject.k8s/billing-resumed-at"
)
```
Follow this EXACT three-part shape for the new block: `ConditionEvalBudgetHalt = "EvalBudgetHalt"` + `ReasonEvalBudgetExceeded` + an `AnnotationEvalBudgetResumedAt` (mirrors the resume time-fence idiom every prior halt class uses — see `billing_halt.go:105-118` for the time-fence check to replicate).

**Analog 3 — second `ReservationStore` instance** (`internal/budget/reservation.go`, entire file, 186 lines — read in full):
```go
type ReservationStore struct {
	m sync.Map // taskUID (string) -> int64 estimated cents
}

func NewReservationStore() *ReservationStore { return &ReservationStore{} }
func (s *ReservationStore) Reserve(taskUID string, estimatedCents int64) { s.m.Store(taskUID, estimatedCents) }
func (s *ReservationStore) Settle(taskUID string)                       { s.m.Delete(taskUID) }
func (s *ReservationStore) Release(taskUID string)                      { s.m.Delete(taskUID) }
func (s *ReservationStore) TotalReserved() int64 { /* sums via s.m.Range */ }
func (s *ReservationStore) HasHeadroom(project *tidev1alpha3.Project, estimatedCents int64) bool {
	// committed := project.Status.Budget.CostSpentCents + s.TotalReserved()
	// return committed+estimatedCents < capCents
}
```
Instantiate a SECOND, independent `budget.NewReservationStore()` for eval spend in `cmd/manager/main.go` (alongside the existing production one) — `HasHeadroom`'s signature reads `project.Status.Budget`/`project.Spec.Budget`, so the eval instance needs its OWN cap source (likely `SystemExperiment.Spec.EvalBudget` or a per-Project eval-cap field), not the production `project.Spec.Budget.AbsoluteCapCents`. Do not extend `ReservationStore` itself — RESEARCH.md's "Alternatives Considered" explicitly rejects adding a pool concept to the existing type.

---

### `cmd/tide/approve.go` (route/CLI, request-response) — MODIFY

**Analog:** the file's own `findAwaitingTask` (simplest of the five existing branches, `cmd/tide/approve.go:455-470`):
```go
func findAwaitingTask(ctx context.Context, c client.Client, ns, projectName string) (client.Object, string, error) {
	var list tidev1alpha3.TaskList
	if err := c.List(ctx, &list, client.InNamespace(ns)); err != nil {
		return nil, "", fmt.Errorf("list tasks: %w", err)
	}
	for i := range list.Items {
		t := &list.Items[i]
		if t.Labels[owner.LabelProject] != projectName {
			continue
		}
		if t.Status.Phase == tidev1alpha3.LevelPhaseAwaitingApproval {
			return t, "task", nil
		}
	}
	return nil, "", nil
}
```
Write `findAwaitingSystem` in the exact same shape, listing `SystemExperimentList` instead of `TaskList`.

**Discovery-chain insertion point** (`cmd/tide/approve.go:167-222`, `approveLevel`):
```go
if obj, level, err := findAwaitingProject(ctx, c, ns, projectName); err != nil {
	return err
} else if obj != nil {
	return approveLevelTarget(ctx, c, obj, level, projectName)
}
// ... Milestone, Phase, Plan, Task branches, same shape ...
if obj, level, err := findAwaitingTask(ctx, c, ns, projectName); err != nil {
	return err
} else if obj != nil {
	return approveLevelTarget(ctx, c, obj, level, projectName)
}
// NEW: insert findAwaitingSystem branch here (or at whatever position the
// plan decides System-loop experiments should rank in discovery order —
// RESEARCH.md does not prescribe an order, only the branch shape).

// No AwaitingApproval level found ...
```

**`approveLevelTarget`'s type switch must also gain a case** (`cmd/tide/approve.go:238-249`):
```go
var targetPhase string
switch v := obj.(type) {
case *tidev1alpha3.Project:
	targetPhase = v.Status.Phase
case *tidev1alpha3.Milestone:
	targetPhase = v.Status.Phase
case *tidev1alpha3.Phase:
	targetPhase = v.Status.Phase
case *tidev1alpha3.Plan:
	targetPhase = v.Status.Phase
case *tidev1alpha3.Task:
	targetPhase = v.Status.Phase
	// NEW: case *tidev1alpha3.SystemExperiment: targetPhase = v.Status.Phase
}
```

**Annotation-write pattern reused unchanged** (`cmd/tide/approve.go:472-487`, `patchApproveLevel` — zero changes needed, `level="system"` flows through the existing generic function):
```go
func patchApproveLevel(ctx context.Context, c client.Client, obj client.Object, level string) error {
	original := obj.DeepCopyObject().(client.Object)
	patch := client.MergeFrom(original)
	anno := obj.GetAnnotations()
	if anno == nil {
		anno = map[string]string{}
	}
	anno[gates.AnnotationApprovePrefix+level] = "true"
	obj.SetAnnotations(anno)
	if err := c.Patch(ctx, obj, patch); err != nil {
		// ...
	}
}
```

---

### `cmd/manager/main.go` (config/wiring) — MODIFY

**Analog:** the existing `WaveReconciler` wiring block (`cmd/manager/main.go:606-620`):
```go
if err := (&controller.WaveReconciler{
	Client:                  mgr.GetClient(),
	Scheme:                  mgr.GetScheme(),
	MaxConcurrentReconciles: cfg.MaxConcurrentReconciles.Wave,
	WatchNamespace:          watchNamespace,
	Dispatcher:              dispatcher,
}).SetupWithManager(mgr); err != nil {
	setupLog.Error(err, "unable to create controller", "controller", "Wave")
	os.Exit(1)
}
```
Add analogous blocks for `systemloop.CandidateReconciler{...}` and `systemloop.ExperimentReconciler{...}`, each ending in the same `SetupWithManager(mgr)` / `os.Exit(1)`-on-error idiom. The eval-budget `ReservationStore` instance (see `eval_budget.go` above) should be constructed once here (mirroring wherever the production `budget.ReservationStore` is constructed in this same file) and injected into `ExperimentReconciler`.

## Shared Patterns

### Annotation-based approval gate (level-string-generic — zero `internal/gates` changes)
**Source:** `internal/gates/annotation.go:65-77` (`CheckApprove`), `:111-120` (`ConsumeApprove`)
**Apply to:** `internal/systemloop/experiment_controller.go`, `cmd/tide/approve.go`
```go
func CheckApprove(obj client.Object, level string) bool {
	if obj == nil {
		return false
	}
	v, ok := obj.GetAnnotations()[AnnotationApprovePrefix+level]
	return ok && v == "true"
}
```
Call with `level = "system"` — this is the single load-bearing reuse point of the whole phase; SYS-01's promotion decision literally IS this function call plus a human annotation write, per the governing decision "evidence is necessary, human approval is sufficient."

### Halt-condition idiom (4th instance — deliberately isolated)
**Source:** `api/v1alpha3/shared_types.go:264-282` (constant block shape), `internal/controller/billing_halt.go` (check/set-if-needed shape), `internal/controller/dispatch_helpers.go:987-1023` (`checkDispatchHolds` — READ-ONLY reference, do not modify)
**Apply to:** `internal/systemloop/eval_budget.go`
```go
// checkDispatchHolds — existing chokepoint, for reference only. DO NOT add
// ConditionEvalBudgetHalt here (Common Pitfall 1).
func checkDispatchHolds(ctx context.Context, project *tideprojectv1alpha3.Project, level, objName string) (held bool, result ctrl.Result) {
	if project == nil {
		return false, ctrl.Result{}
	}
	if checkBillingHalt(project) { return true, ctrl.Result{RequeueAfter: 30 * time.Second} }
	if checkFailureHalt(project) { return true, ctrl.Result{RequeueAfter: 30 * time.Second} }
	if checkVerifyHalt(project)  { return true, ctrl.Result{RequeueAfter: 30 * time.Second} }
	if checkBudgetBlocked(project) && !budget.IsBypassed(project, time.Now()) { return true, ctrl.Result{RequeueAfter: 30 * time.Second} }
	// ... import-pending check ...
}
```
`internal/controller/dispatch_helpers.go` must have ZERO new references to `ConditionEvalBudgetHalt` after this phase — a code-review grep for that string inside `internal/controller/dispatch_helpers.go` returning any hit is a regression (RESEARCH.md Common Pitfall 1 "Warning signs").

### Reservation store (second, independent instance)
**Source:** `internal/budget/reservation.go` (entire file)
**Apply to:** `internal/systemloop/eval_budget.go`, `cmd/manager/main.go`
Already-generic, goroutine-safe, restart-rederivable via `RederiveReservations` scanning Job labels. Do not fork or extend the type — instantiate a second `*ReservationStore` with its own cap source.

### Verdict/evidence wire format (reuse verbatim — do not fork)
**Source:** `pkg/dispatch/verdict.go` (entire file — `Verdict`, `Finding`, `GateDecision`, `ClassifyVerdict`), `pkg/dispatch/run_evidence.go:50-96` (`RunEvidence`, bounding constants)
**Apply to:** `internal/systemloop/experiment_controller.go`, `api/v1alpha3/system_experiment_types.go`
This is the Phase-49 contract every evaluator in TIDE already speaks — a candidate-vs-baseline judgment must produce/consume the same `GateDecision`/`Verdict` shape, and `SystemExperiment.Status` should embed `EvaluationSummary` (`api/v1alpha3/loop_types.go:162-185`), not a parallel schema.

### Manifest/set intersection (structural anti-gaming check)
**Source:** `internal/webhook/v1alpha3/file_touch_utils.go:33-102+` (`ComputeFileTouchMismatches`, `FileTouchMismatchPair`), call-site precedent `internal/controller/plan_controller.go:2339-2349`
**Apply to:** `internal/systemloop/manifest_intersection.go`, `internal/systemloop/experiment_controller.go`
Exact-string-equality set intersection, computed BEFORE dispatch, hard-blocking on non-empty overlap. Never an LLM-prompted self-check (SYS-03's explicit requirement).

## No Analog Found

None. Every file in this phase's scope has at least one HIGH-confidence, directly-read structural analog already in the codebase — consistent with RESEARCH.md's central finding that "every load-bearing primitive this phase needs already exists and is directly reusable, not reinventable." The only genuinely novel artifact is the CRD *pair* itself (`SystemCandidate`/`SystemExperiment`), and even that has a named structural template (`wave_types.go`) plus a named prior-art precedent for the concept (`notes/five-loop-model.md`).

## Metadata

**Analog search scope:** `api/v1alpha3/`, `internal/controller/`, `internal/gates/`, `internal/budget/`, `internal/webhook/v1alpha3/`, `internal/eval/`, `pkg/dispatch/`, `cmd/tide/`, `cmd/manager/` — all searched directly via Glob/Grep/Read this session (no `.claude/worktrees/*` copies used; excluded from search).
**Files scanned:** ~20 read in full or targeted-range; ~15 more located via grep for line-number confirmation.
**Pattern extraction date:** 2026-07-22
