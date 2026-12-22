/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

import (
	"context"
	"errors"
	"slices"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	"sigs.k8s.io/controller-runtime/pkg/source"

	"k8s.io/client-go/tools/record"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/finalizer"
	"github.com/jsquirrelz/tide/internal/pool"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

const taskFinalizer = "tideproject.k8s/task-cleanup"

// Phase 56 FAN-01 tidepool-domain string literals shared across this file,
// tidepool.go, tidepool_rails.go, git_writer.go, and failure_halt.go
// (goconst: each crossed the 3-occurrence threshold once this plan's own
// judge-dispatch additions landed). owner.LabelTidepoolRole's VALUE space
// ("sibling"/"reduce") and ReduceSpec.Strategy's VALUE space ("judge"/
// "quorum") are distinct domains that happen to share tokens with other
// packages' own literals (e.g. pkgdispatch.EnvelopeIn.Role=="reduce") —
// these consts are scoped to internal/controller's tidepool-role/strategy
// comparisons only, not a repo-wide rename.
const (
	tidepoolRoleSibling  = "sibling"
	reduceStrategyJudge  = "judge"
	reduceStrategyQuorum = "quorum"
	// reduceStrategyFilter is the Phase 59 FAN-04 generate-and-filter
	// strategy: N independent per-candidate K=1 filter-verifier reads folded
	// by a deterministic severity-weighted pick (D-05/D-06) — zero judge Job
	// ever dispatched.

	// reduceStrategyTournament is the Phase 61 FAN-05 tournament-selection
	// strategy: N candidates each judged by an independent K-seat panel
	// (N*K verifier Jobs, zero head-to-head comparison), folded to a
	// deterministic rank, then grafted by a merge stage (the "+1" in
	// N*(1+K)+1) before the seam's ordinary verify loop re-validates the
	// result (tournament.go).

)

// taskPlanRefIndexKey is the field indexer key for Task.Spec.PlanRef.
// Registered in SetupWithManager; used by listSiblingTasks.
const taskPlanRefIndexKey = ".spec.planRef"

// outputPathsViolation is the EnvelopeOut.Result sentinel emitted when an
// executor wrote outside its DeclaredOutputPaths. Drives both the failure
// classification and the budget/metric reason mapping.
const outputPathsViolation = "output-paths-violation"

// jobReasonDeadlineExceeded is the batchv1 JobFailed condition Reason set when
// a Job's ActiveDeadlineSeconds wall-clock cap SIGKILLs the pod before it can
// write out.json. It is the ONLY failure reason mapped to cap_exceeded in the
// no-envelope synthesis path (fail-closed — every other reason stays
// unclassified). Shared by the Task, Plan-check, and level-verify
// no-envelope synthesizers.
const jobReasonDeadlineExceeded = "DeadlineExceeded"

// ErrParentUnresolved signals that resolveProject (or walkOwnerChainToProject)
// could not locate the owning Project via either the label fast-path or the
// bounded owner-ref chain walk. Callers convert this to a
// ConditionParentUnresolved status patch + 30s requeue. Phase 04.1 P1.4.
var ErrParentUnresolved = errors.New("no parent Project found via label or owner-ref chain")

// TaskReconcilerDeps carries the dispatch-related dependencies for TaskReconciler.
// Mirrors HelmProviderDefaults precedent at dispatch_helpers.go:60-69.
//
// Fields are populated at Manager wiring time (cmd/manager/main.go) and never
// mutated thereafter — copying a small struct at construction is cheaper than
// indirection at every dispatch (RESEARCH.md §P3.2 §Known pitfalls).
//
// Pool fields (ExecutorPool) and WatchNamespace stay as direct
// TaskReconciler fields because they're conceptually separate from "what to
// dispatch with" — they're concurrency limiters, not dispatch-tier deps.
type TaskReconcilerDeps struct {
	EndpointAdmission *podjob.EndpointAdmission
	// CompletionReader is uncached in the manager. Missing receipts must be
	// reconciled against the original Job/cohort before recording fallback cost.
	// Verifier admission also uses it to count newly-created Jobs without cache lag.
	CompletionReader client.Reader

	Dispatcher     dispatch.Dispatcher
	Budget         *budget.Store
	Defaults       budget.Limits
	SigningKey     []byte
	CredproxyImage string
	EnvReader      podjob.EnvelopeReader
	Recorder       record.EventRecorder
	// HelmProviderDefaults carry Helm-chart provider/model defaults, mirroring
	// the Milestone/Phase/Plan reconcilers. buildEnvelopeIn uses them to resolve
	// the executor task's ProviderSpec (Vendor "anthropic" + the task-level model).
	HelmProviderDefaults ProviderDefaults

	// Reservations is the in-process D-05 pre-charge store (nil-safe; wired in
	// main.go in Plan 14-05). All ReservationStore methods are nil-receiver-safe
	// so existing tests that do not set this field continue to pass without panic.
	Reservations *budget.ReservationStore

	// ReserveEstimateCents is the flat per-dispatch reservation estimate (D-05
	// Option B; sourced from Helm budget.reservePerDispatchCents via the
	// --budget-reserve-per-dispatch-cents flag, wired in Plan 14-05). Zero means
	// no pre-charge — safe default for pre-Phase-14 code paths.
	ReserveEstimateCents int64

	// PricingOverridesJSON is the validated D-02 override JSON forwarded
	// opaquely to executor Jobs as TIDE_PRICING_OVERRIDES_JSON. The manager
	// does not interpret prices — it passes the validated string through.
	// Wired in Plan 14-05.
	PricingOverridesJSON string

	// MemoryIngestImage runs the bounded post-completion handoff ingest Job
	// (docs/mcp-memory-design.md M2); empty = spawn skipped — memory is an
	// optional capability and completion never gates on it.
	MemoryIngestImage string

	// OTLPEndpoint is the D-06 spawn gate + Job-env forwarding value; empty =
	// no trace-only spawns, zero Job churn on plain clusters.
	OTLPEndpoint string

	// OTLPHeadersSecret carries the per-project-namespace headers-Secret NAME
	// (never the decoded value) forwarded into the trace-only reporter Job
	// env as a secretKeyRef, so its TracerProvider authenticates to the same
	// auth-enabled collector the manager uses (Phase 47 PHX-02/D-08); empty =
	// no headers env, mirrors OTLPEndpoint.
	OTLPHeadersSecret string

	// VerifierImage is the image ref for the tide-langgraph-verifier subagent
	// container (Phase 51 TASK-04/RESEARCH A5), mirroring HelmProviderDefaults'
	// role for the executor/planner Image resolution. A dev-head default is
	// wired at Manager startup; the chart-configurable surface (CFG-01) is
	// Phase 53 — this field only needs to exist and reach BuildJobSpec today.
	VerifierImage string

	// VerifyDefaults carries the Helm-chart-supplied verify-tier defaults
	// (D-01/D-04) — evaluator model + per-level enablement/LoopPolicy
	// defaults — consumed by verificationEnabledForLevel and the Phase-52
	// resolvers. Assigned from the same construction site in main.go as
	// PlannerReconcilerDeps.VerifyDefaults; no dispatch-site behavior
	// changes in this plan — the AND gates land in 53-06.
	VerifyDefaults VerifyDefaults

	// TidePushImage is the image ref for the tide-push container; empty =
	// trigger skipped — mirrors ProjectReconciler's field (main.go:454) /
	// PlannerReconcilerDeps.TidePushImage. Consumed by plan 53-10's Task
	// verdict-final findings-push trigger (maybeTriggerTaskFindingsPush),
	// which reuses the SAME triggerArtifactPush machinery the planner tier
	// already dispatches through — no second push mechanism.
	TidePushImage string

	// FanoutDefaults carry the Helm-chart-supplied fan-out/reduce (tidepool)
	// cost/OOM rails (Phase 56 FAN-02), mirroring PlannerReconcilerDeps'
	// identically-named field — assigned from the SAME construction site in
	// main.go so ResolveTidepoolRails resolves byte-identically regardless
	// of which reconciler calls it.
	FanoutDefaults FanoutDefaults

	// TournamentDefaults carries the Helm-chart-supplied tournament-selection
	// per-level defaults (Phase 61 D-03/D-11), keyed by plan|phase|milestone|
	// project. Unlike GenerateFilterDefaults (which has NO TaskReconcilerDeps
	// twin, since a K=1 filter round needs no config lookup at dispatch
	// time), a tournament round's K is DELIBERATELY never carried on the
	// CRD (61-CONTEXT D-02: TournamentRequest has no K field) — it resolves
	// exclusively from this map at the TaskReconciler's own dispatch time
	// (ensureTidepoolGroupReservation's reservation formula and
	// dispatchTournamentReduce/dispatchTournamentPanel's panel-seat
	// resolution both need it here, not just at the seam's trigger-time
	// config gate on PlannerReconcilerDeps). Assigned from the SAME
	// --tournament-levels-json-parsed map PlannerReconcilerDeps.
	// TournamentDefaults receives in main.go — one config chokepoint, two
	// dispatch tiers, mirroring VerifyDefaults'/FanoutDefaults' own
	// dual-wiring precedent.
	TournamentDefaults map[string]pkgdispatch.TournamentLevelDefault

	// EgressProxyEndpoint is the resolved egress-proxy Service URL (Phase 57
	// MIG-01, plan 57-10), threaded onto every BuildJobSpec call site's
	// EgressProxyEndpoint option. Mirrors PlannerReconcilerDeps' identically-
	// named field — assigned from the SAME construction site in main.go
	// (TIDE_EGRESS_PROXY_ENDPOINT) so the resolved endpoint is byte-identical
	// regardless of which reconciler dispatches. Empty = no proxy env emitted.
	EgressProxyEndpoint string
}

// TaskReconciler reconciles a Task object at Standard depth (D-C1).
// Task is owned by Plan; the parent ref is set via internal/owner.EnsureOwnerRef.
type TaskReconciler struct {
	// StageTaskDispatchEnabled remains false in production until Stage runtime
	// qualification passes. Completion and deletion recovery are independent.
	StageTaskDispatchEnabled bool
	// StageTaskCheckNow supplies the original Task check-window clock.
	// Production uses time.Now when unset; retries retain the first receipt.
	StageTaskCheckNow func() time.Time
	// StageWorkspaceRoot locates immutable Stage admission artifacts.
	StageWorkspaceRoot string
	client.Client
	Scheme *runtime.Scheme
	// leaseWakes requeues Tasks that found the Project admission Lease held
	// when this process releases it.
	leaseWakes leaseWakeQueue

	MaxConcurrentReconciles int

	// ExecutorPool — Task reconcile dispatches executor-pool subagents in Phase 2.
	ExecutorPool *pool.Pool

	// WatchNamespace narrows the watch (AUTH-02). Empty = watch-all-namespaces.
	WatchNamespace string

	// SharedPVCName is the name of the cluster-wide PVC provisioned by the
	// Helm chart (Plan 12). Defaults to "tide-projects". Configurable via
	// --workspaces-pvc-name flag on the manager (Blocker #2/#3 architecture).
	SharedPVCName string

	// Deps carries the dispatch-tier dependencies. Phase 04.1 P3.2 — mirrors the
	// HelmProviderDefaults precedent on Milestone/Phase/Plan reconcilers.
	Deps TaskReconcilerDeps
}

// sharedPVCName returns the configured shared PVC name or the default.
func (r *TaskReconciler) sharedPVCName() string {
	if r.SharedPVCName != "" {
		return r.SharedPVCName
	}
	return defaultSharedPVCName
}

// +kubebuilder:rbac:groups=tideproject.k8s,resources=tasks,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=tideproject.k8s,resources=tasks/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=tideproject.k8s,resources=tasks/finalizers,verbs=update
// +kubebuilder:rbac:groups=tideproject.k8s,resources=stages,verbs=get;list;watch
// +kubebuilder:rbac:groups=batch,resources=jobs,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=pods,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=events,verbs=create;patch
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=persistentvolumeclaims,verbs=get;list;watch
// +kubebuilder:rbac:groups=tideproject.k8s,resources=projects,verbs=get;list;watch
// +kubebuilder:rbac:groups=tideproject.k8s,resources=projects/status,verbs=get;update;patch

// Reconcile implements the six-step Standard-depth Reconcile pattern.
func (r *TaskReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	ctx, seen := observeWaiting(ctx)
	ctx = r.leaseWakes.with(ctx, "Task", &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Namespace: req.Namespace, Name: req.Name}})
	result, err := r.reconcileTask(ctx, req)
	publishTaskWaiting(ctx, r.Client, req.NamespacedName, err, seen)
	return reconcileExit(result, err)
}

func (r *TaskReconciler) reconcileTask(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	if !r.Deps.Reservations.RecoveryReady() {
		return ctrl.Result{RequeueAfter: time.Second}, nil
	}

	logger := logf.FromContext(ctx)

	// 1. Fetch.
	var task tideprojectv1alpha3.Task
	if err := r.Get(ctx, req.NamespacedName, &task); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	noteWaiting(ctx, task.Status.Conditions)

	// 2. Handle deletion with a bounded-deadline cleanup (CTRL-05, Pitfall 21).
	if !task.DeletionTimestamp.IsZero() {
		if task.Spec.StageRef != nil || task.Status.StageExecution != nil || controllerutil.ContainsFinalizer(&task, budget.StageTaskAccountingFinalizer) {
			return r.reconcileStageTaskDeletion(ctx, &task)
		}
		return finalizer.HandleDeletion(ctx, r.Client, &task, taskFinalizer,
			func(_ context.Context) error {
				logger.Info("task cleanup", "name", task.Name)
				// D-05: release the reservation so a deleted Task does not leak
				// its reserved headroom until manager restart.
				r.Deps.Reservations.Release(string(task.UID))
				return nil
			}, finalizerCleanupTimeout)
	}

	// Stage Tasks have independent admission and never enter legacy ownership.
	if task.Spec.StageRef != nil {
		return r.reconcileStageTaskAdmission(ctx, &task)
	}

	return r.refuseLegacyTask(ctx, &task)
}

// refuseLegacyTask records that a Task without a Stage reference belongs to the
// removed fixed hierarchy. It is never dispatched; deletion above still
// releases its finalizer.
func (r *TaskReconciler) refuseLegacyTask(ctx context.Context, task *tideprojectv1alpha3.Task) (ctrl.Result, error) {
	base := task.DeepCopy()
	if !meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{
		Type: tideprojectv1alpha3.ConditionReady, Status: metav1.ConditionFalse,
		Reason:             tideprojectv1alpha3.ReasonLegacyTopologyUnsupported,
		Message:            legacyTopologyMessage,
		ObservedGeneration: task.Generation,
	}) {
		return ctrl.Result{}, nil
	}
	return ctrl.Result{}, r.Status().Patch(ctx, task, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{}))
}

// verificationPhaseLocked mirrors the CEL-enforced enum value
// api/v1alpha3.VerificationSpec.Phase carries once a planner locks a Task's
// verification contract (task_types.go's XValidation transition rule).
// VerificationSpec.Phase is a plain string with a +kubebuilder:validation:Enum
// marker — no Go const exists on the type itself — so this local const keeps
// the literal grep-distinct at its one call site (hasVerificationContract).

// defaultVerifierConcurrencyCap bounds concurrent verifier Jobs per project
// (ESC-04/D-10) via the count-based verifierInFlightCount gate — no
// pool.Pool semaphore is wired for the verifier tier this phase (Plan 06 has
// no cmd/manager/main.go wiring in scope; the executor/planner tiers' D3 cap
// checks run independently of, and before, their own pool Acquire,
// which this mirrors). Claude's Discretion (no live-run data yet, mirrors
// podjob.verifierCapsFloorSeconds' own precedent) — Plan 08's kind
// concurrent-dispatch test pins/re-tunes the exact value.
const defaultVerifierConcurrencyCap = 2

// globalDependentsMapper re-enqueues the Stage Tasks whose UID-bound execution
// prerequisites name the changed Task, including declarations on containing
// Stages, through the bounded Project inventory mapper. A changed Stage maps
// through stageContainedTasks and stageDependentTasks.
func (r *TaskReconciler) globalDependentsMapper(ctx context.Context, obj client.Object) []reconcile.Request {
	task, ok := obj.(*tideprojectv1alpha3.Task)
	if !ok || task.Spec.StageRef == nil {
		return nil
	}
	return r.nativeTaskDependents(ctx, task)
}

// isJobTerminal returns true if the Job has a Complete or Failed condition with Status=True.
func isJobTerminal(job *batchv1.Job) bool {
	for _, c := range job.Status.Conditions {
		if c.Status == corev1.ConditionTrue {
			if c.Type == batchv1.JobComplete || c.Type == batchv1.JobFailed {
				return true
			}
		}
	}
	return false
}

// SetupWithManager wires the watch with Owns(&batchv1.Job{}) per CTRL-02, a
// newStatusPhaseOrDepsChangedPredicate returns a predicate.Predicate that fires
// on legacy Task phase/dependency changes or native Stage Task execution/check
// evidence, membership, dependencies and accepted-condition changes.
// This is the WR-02 guard on globalDependentsMapper's Task watch: no-op
// resourceVersion-only bumps are excluded so global re-derivation is not
// triggered spuriously on every controller-manager heartbeat or label patch.
//
// Conservative contract: if either object fails the *Task type assertion, the
// predicate returns true so the event is never silently dropped.
// CreateFunc and DeleteFunc always return true (new/removed tasks must be
// reflected in the global indegree map). GenericFunc returns false.
//
// Exported as newStatusPhaseOrDepsChangedPredicate (lowercase package-internal
// constructor) so the unit test in task_controller_predicate_test.go can
// exercise the firing matrix without going through SetupWithManager.
func newStatusPhaseOrDepsChangedPredicate() predicate.Predicate {
	return predicate.Funcs{
		UpdateFunc: func(e event.UpdateEvent) bool {
			oldT, ok1 := e.ObjectOld.(*tideprojectv1alpha3.Task)
			newT, ok2 := e.ObjectNew.(*tideprojectv1alpha3.Task)
			if !ok1 || !ok2 {
				return true // conservative: let untyped events through
			}
			return oldT.Status.Phase != newT.Status.Phase ||
				!slices.Equal(oldT.Spec.DependsOn, newT.Spec.DependsOn) || nativeTaskEvidenceChanged(oldT, newT)
		},
		CreateFunc:  func(event.CreateEvent) bool { return true },
		DeleteFunc:  func(event.DeleteEvent) bool { return true },
		GenericFunc: func(event.GenericEvent) bool { return false },
	}
}

// namespace-filter predicate per AUTH-02 and a dependents watch
// (globalDependentsMapper) for readiness re-enqueue.
func (r *TaskReconciler) SetupWithManager(mgr ctrl.Manager) error {
	nsPred := predicate.NewPredicateFuncs(func(obj client.Object) bool {
		if r.WatchNamespace == "" {
			return true
		}
		return obj.GetNamespace() == r.WatchNamespace
	})
	for index, extract := range taskIndexes {
		if err := mgr.GetFieldIndexer().IndexField(context.Background(), &tideprojectv1alpha3.Task{}, index, extract); err != nil {
			return err
		}
	}
	if r.leaseWakes == nil {
		r.leaseWakes = make(leaseWakeQueue, leaseWakeQueueSize)
	}
	b := ctrl.NewControllerManagedBy(mgr).
		For(&tideprojectv1alpha3.Task{}).
		Owns(&batchv1.Job{})
	for _, watch := range r.taskWatches() {
		b = b.Watches(watch.object, handler.EnqueueRequestsFromMapFunc(watch.mapper), builder.WithPredicates(watch.predicate))
	}
	return b.
		WatchesRawSource(source.Channel(r.leaseWakes, &handler.EnqueueRequestForObject{})).
		WithEventFilter(nsPred).
		WithOptions(controller.Options{MaxConcurrentReconciles: r.MaxConcurrentReconciles, RateLimiter: reconcileRateLimiter()}).
		Named("task").
		Complete(r)
}
