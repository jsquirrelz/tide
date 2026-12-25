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
	"fmt"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/finalizer"
	"github.com/jsquirrelz/tide/internal/owner"
	"github.com/jsquirrelz/tide/internal/pool"
)

// pushResultEnvelope mirrors the JSON envelope emitted by cmd/tide-push
// (see cmd/tide-push/main.go pushResult). It is read from the push Pod's
// Status.ContainerStatuses[0].State.Terminated.Message — K8s
// terminationMessagePath default surface — so the ProjectReconciler can
// classify the push outcome by Reason without mounting the PVC.
//
// Phase 4 W-1: the Reason field is the source of truth for the exit-10
// vs exit-11 split. Plan 04-06 task 1 added this parsing.
type pushResultEnvelope struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	ProjectUID string `json:"projectUID"`
	Branch     string `json:"branch"`
	HeadSHA    string `json:"headSHA"`
	ExitCode   int    `json:"exitCode"`
	Reason     string `json:"reason"`

	// Phase 34 D-09/D-12: extended detail fields for the integration-miss
	// gate. JSON tags MUST match cmd/tide-push/main.go's pushResult struct
	// exactly (cross-binary contract). MissingBranches is truncated to the
	// first 10 (sorted) with MissingTotal carrying the full count
	// (termination-log 4096-byte cap). ConflictBranch names the task branch
	// that hit a genuine merge conflict (reason="merge-conflict").
	MissingBranches []string `json:"missingBranches,omitempty"`
	MissingTotal    int      `json:"missingTotal,omitempty"`
	ConflictBranch  string   `json:"conflictBranch,omitempty"`

	// Phase 35 (BASE-02/BASE-03): clone-mode envelope fields (CloneResult).
	// BaseSHA is the resolved 40-hex commit the run branch was created from —
	// stamped into status.git.baseSHA on clone success (D-11 provenance).
	// BaseRef echoes the ref as given by the operator; the WR-03 classification
	// branch compares it to the current spec.git.baseRef so a stale envelope
	// (operator edited the spec while a failed Job still exists) does not halt
	// on the old ref. JSON keys MUST match cmd/tide-push/main.go's pushResult.
	BaseSHA string `json:"baseSHA,omitempty"`
	BaseRef string `json:"baseRef,omitempty"`

	// Message is the redacted error text of a failed clone.
	Message string `json:"message,omitempty"`
}

// readPushEnvelope locates the first Pod belonging to the named push Job
// (label `job-name=<pushJobName>`) and parses its container[0]
// State.Terminated.Message as a pushResultEnvelope JSON document. Returns
// (envelope, true) on a successful parse; (zero, false) when no pod or no
// terminationMessage exists, or the body is unparseable.
//
// This is the operator-visible source of the push outcome's `reason` — the
// W-1 exit-10 leak path depends on this surface returning
// reason="leak-detected" so the leak-blocked metric fires.
func (r *ProjectReconciler) readPushEnvelope(ctx context.Context, namespace, pushJobName string) (pushResultEnvelope, bool) {
	// Phase 34 plan 34-02: delegate to the package-level helper (git_writer.go)
	// shared with the rescope proposal fetch (termination-log-only, Pitfall 2).
	return readJobPushEnvelope(ctx, r.Client, namespace, pushJobName)
}

const (
	projectFinalizer = budget.ProjectAccountingFinalizer
	// conditionTypeCycleDetected is the shared name for both the Project's
	// CycleDetected status condition Type and the Plan's ValidationState value —
	// the same "a cycle was detected" signal surfaced at two levels.

	// finalizerCleanupTimeout bounds every finalizer cleanup callback (Pitfall 21).
	finalizerCleanupTimeout = 5 * time.Minute
	// defaultSharedPVCName is the cluster-wide PVC provisioned by the Helm chart (Plan 12).
	defaultSharedPVCName = "tide-projects"
	// initJobBusyboxImage is the init Job container image (Plan 12 Helm value images.busybox).
	initJobBusyboxImage = "busybox:1.36"
	// initJobRequeueAfterNoPVC is the requeue interval when the shared PVC is absent (Pitfall 1).

	// maxBoundaryPushAttempts caps the controller-driven boundary-push
	// auto-retry (debug defect #13b). Once Status.BoundaryPush.Attempts reaches
	// this constant the controller STOPS dispatching push Jobs and sets
	// BoundaryPushed=False/PushFailed — bounded recovery, never a push-loop.
	// Small constant: a transient remote/auth/network failure clears well
	// within 5 attempts; a persistent failure surfaces as PushFailed for the
	// operator rather than looping forever.

	// boundaryPushBaseBackoff is the first capped-exponential requeue delay
	// between boundary-push retries (2m → 4m → 8m → … capped at
	// boundaryPushMaxBackoff). The push Job's own BackoffLimit handles
	// in-Job pod retries; this is the controller-level inter-attempt spacing.

	// boundaryPushMaxBackoff caps the capped-exponential requeue delay.

	// cloneEnvelopeReadCutoff bounds the read-before-flip wait on the clone
	// success arm (Phase 35 D-11, RESEARCH Pattern 2). When the clone Job has
	// Succeeded but its CloneResult envelope is not yet readable (pod not
	// observed, termination message empty), the controller requeues instead of
	// flipping CloneComplete with a lost baseSHA. Once the Job's completionTime
	// is older than this cutoff the controller flips anyway with an empty
	// baseSHA and logs degraded provenance. This MUST stay well under the clone
	// Job's 300s TTLSecondsAfterFinished: if the requeue loop outlived TTL GC,
	// IsNotFound would fire, the dispatch guard would re-clone, and the retried
	// clone would hit EnsureRunBranch's run-branch-exists early return (Pitfall
	// 6) — producing a no-fresh-baseSHA envelope and stalling the flip forever.
	cloneEnvelopeReadCutoff = 60 * time.Second
)

// ProjectReconciler reconciles a Project object at Standard depth (D-C1):
// fetch, finalizer-on-delete, finalizer-ensure-on-create, owner-ref-on-children
// (Project has no parent), status condition propagation, Status().Update.
//
// The Deps.Dispatcher field is nil in Phase 1; Phase 2 (REQ-SUB-01) injects a
// real dispatch.Dispatcher and fills the `if r.Deps.Dispatcher != nil { ... }`
// body.
type ProjectReconciler struct {
	client.Client
	Scheme *runtime.Scheme
	// SettlementReader bypasses the cache when recovering an already charged
	// source that may have been deleted or replaced. Set by SetupWithManager.
	SettlementReader client.Reader

	// MaxConcurrentReconciles is the per-Kind reconcile parallelism budget (CTRL-04).
	MaxConcurrentReconciles int

	// ExecutorPool is the executor parallelism budget (POOL-01); Project
	// leaves it unwired.
	ExecutorPool *pool.Pool

	// Deps carries the dispatch-tier dependencies shared with the Stage
	// reconciler (plan 41-06 consolidation).
	Deps PlannerReconcilerDeps

	// WatchNamespace narrows the watch (AUTH-02). Empty = watch-all-namespaces.
	WatchNamespace string

	// SharedPVCName is the name of the cluster-wide PVC provisioned by the
	// Helm chart (Plan 12). Defaults to "tide-projects". Configurable via
	// --workspaces-pvc-name flag on the manager (Blocker #2/#3 architecture).
	SharedPVCName string

	// StageWorkspaceRoot is the manager mount containing <Project UID>/workspace.
	// Empty disables root-intent persistence for callers without a mounted repository.
	StageWorkspaceRoot string

	// StageAdmissionEnabled permits root child creation/sealing only after runtime
	// qualification. Production wiring remains false while Stage execution is incomplete.
	StageAdmissionEnabled bool
	// StageDispatchEnabled mirrors the Job controllers for operator visibility.
	StageDispatchEnabled bool

	// Recorder emits K8s Events for observable budget and bypass transitions
	// (T-02-10-05 — audit trail for AbsoluteCapReached; T-02-10-01 — bypass).
	Recorder record.EventRecorder
}

// +kubebuilder:rbac:groups=tideproject.k8s,resources=projects,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=tideproject.k8s,resources=projects/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=tideproject.k8s,resources=projects/finalizers,verbs=update
// +kubebuilder:rbac:groups=tideproject.k8s,resources=stages,verbs=create
// +kubebuilder:rbac:groups=coordination.k8s.io,resources=leases,verbs=get;create;update
// +kubebuilder:rbac:groups=batch,resources=jobs,verbs=get;list;watch;create;delete
// +kubebuilder:rbac:groups="",resources=pods,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=events,verbs=create;patch
// +kubebuilder:rbac:groups="",resources=persistentvolumeclaims,verbs=get;list;watch

// Reconcile implements the six-step Standard-depth Reconcile pattern.
func (r *ProjectReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	if !r.Deps.Reservations.RecoveryReady() {
		return ctrl.Result{RequeueAfter: time.Second}, nil
	}

	logger := logf.FromContext(ctx)

	// 1. Fetch.
	var project tidev1alpha3.Project
	if err := r.Get(ctx, req.NamespacedName, &project); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	// Stage Projects end through the Stage and Task reconcilers' exit: a
	// declared hold requeues without error backoff, a failure carries no
	// requeue, and a lasting hold is published as the Waiting condition.
	if project.Spec.TopologyMode == tidev1alpha3.TopologyModeStages {
		ctx, seen := observeWaiting(ctx)
		noteWaiting(ctx, project.Status.Conditions)
		result, err := r.reconcileStageProject(ctx, &project)
		publishProjectWaiting(ctx, r.Client, req.NamespacedName, err, seen)
		return reconcileExit(result, err)
	}

	// A Project of the removed hierarchy only releases its finalizer.
	if !project.DeletionTimestamp.IsZero() {
		return finalizer.HandleDeletion(ctx, r.Client, &project, projectFinalizer,
			func(_ context.Context) error {
				logger.Info("project cleanup", "name", project.Name)
				return nil
			}, finalizerCleanupTimeout)
	}
	return r.refuseLegacyProject(ctx, &project)
}

// Stage Projects use isolated workspace bootstrap. Retained root acceptance
// survives a dispatch pause. Deletion and pending usage recovery continue to
// work independently.
func (r *ProjectReconciler) reconcileStageProject(ctx context.Context, project *tidev1alpha3.Project) (ctrl.Result, error) {
	if !project.DeletionTimestamp.IsZero() {
		return r.reconcileStageProjectDeletion(ctx, project)
	}
	if project.Status.Budget.PendingUsage != nil {
		if err := budget.FinishPendingUsage(ctx, r.Client, r.SettlementReader, project); err != nil {
			return ctrl.Result{}, err
		}
	}
	if !controllerutil.ContainsFinalizer(project, projectFinalizer) {
		patch := client.MergeFromWithOptions(project.DeepCopy(), client.MergeFromWithOptimisticLock{})
		controllerutil.AddFinalizer(project, projectFinalizer)
		if err := r.Patch(ctx, project, patch); err != nil {
			return ctrl.Result{}, err
		}
	}
	// Proposal retention only adds a Git reference. It neither gates nor
	// replaces workspace bootstrap or acceptance below.
	if err := r.reconcileStageRescopeProposal(ctx, project); err != nil {
		return ctrl.Result{}, err
	}
	if project.Status.StageRootAdmission != nil {
		return r.reconcileStageProjectAcceptance(ctx, project)
	}
	base := project.DeepCopy()
	reason, message := stageRuntimeUnavailableReason, "Stage root admission is disabled in this manager pending runtime qualification"
	if r.StageAdmissionEnabled {
		reason, message = "RootAdmissionPending", "Stage workspace and root admission are pending"
	}
	// A refused root keeps its published reason until a new generation.
	if !r.StageAdmissionEnabled || !stageRootRefused(project) {
		if r.setStageProjectConditions(project, metav1.Condition{
			Type: "StageReady", Status: metav1.ConditionFalse, Reason: reason,
			Message: message, ObservedGeneration: project.Generation,
		}) {
			if err := r.Status().Patch(ctx, project, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})); err != nil {
				return ctrl.Result{}, err
			}
		}
	}
	if r.Deps.Dispatcher != nil {
		return r.reconcileStageWorkspace(ctx, project)
	}
	return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
}

// legacyTopologyMessage explains the refusal of a removed-hierarchy object.
const legacyTopologyMessage = "The Milestone/Phase/Plan/Wave hierarchy was removed; this object is not reconciled. Import its committed artifacts into a new Stage Project with `tide stage-import`, or recreate the work with spec.topologyMode: stages; then delete this object."

// refuseLegacyProject records that a Project without Stage topology belongs to
// the removed fixed hierarchy. It is never converted and never dispatched;
// deletion above still releases its finalizer.
func (r *ProjectReconciler) refuseLegacyProject(ctx context.Context, project *tidev1alpha3.Project) (ctrl.Result, error) {
	base := project.DeepCopy()
	if !meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
		Type: tidev1alpha3.ConditionReady, Status: metav1.ConditionFalse,
		Reason:             tidev1alpha3.ReasonLegacyTopologyUnsupported,
		Message:            legacyTopologyMessage,
		ObservedGeneration: project.Generation,
	}) {
		return ctrl.Result{}, nil
	}
	return ctrl.Result{}, r.Status().Patch(ctx, project, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{}))
}

// ensureInitJob creates the one-shot init Job (idempotent — AlreadyExists is success).
func (r *ProjectReconciler) ensureInitJob(ctx context.Context, project *tidev1alpha3.Project, pvcName string) error {
	job := r.buildInitJob(project, pvcName)
	if err := owner.EnsureOwnerRef(job, project, r.Scheme); err != nil {
		return fmt.Errorf("ensure owner ref on init job: %w", err)
	}
	if err := r.Create(ctx, job); err != nil {
		if apierrors.IsAlreadyExists(err) {
			return nil // idempotent success
		}
		return fmt.Errorf("create init job: %w", err)
	}
	return nil
}

// reconcileProjectWorkspace handles shared branch/clone state only. A stopped
// result preserves legacy early-return behavior. Completion and planner dispatch
// remain the caller's responsibility and are never inferred from workspace state.
func (r *ProjectReconciler) reconcileProjectWorkspace(ctx context.Context, project *tidev1alpha3.Project) (bool, ctrl.Result, error) {
	logger := logf.FromContext(ctx)
	// Step 1: Branch-name init (D-B6). Format: tide/run-<project>-<unix>.
	// Unix epoch only — refnames cannot contain ":" so RFC3339 is forbidden.
	//
	// WRITE-ONCE via optimistic lock: the name embeds the current unix
	// second, so a reconcile acting on a STALE cached Project (BranchName
	// still "" in the informer while the live object was already stamped)
	// would coin a DIFFERENT name and a plain merge patch would silently
	// overwrite the first — after which the clone Job (EnsureRunBranch on
	// name-1), task envelopes, and every downstream git consumer disagree on
	// the run branch. The optimistic lock turns the stale re-stamp into a
	// Conflict; the requeued reconcile re-reads and sees the stamped value.
	if project.Status.Git.BranchName == "" {
		patch := client.MergeFromWithOptions(project.DeepCopy(), client.MergeFromWithOptimisticLock{})
		project.Status.Git.BranchName = fmt.Sprintf("tide/run-%s-%d", project.Name, time.Now().Unix())
		if err := r.Status().Patch(ctx, project, patch); err != nil {
			if apierrors.IsConflict(err) {
				// Stale read — another reconcile already stamped BranchName.
				return true, ctrl.Result{Requeue: true}, nil
			}
			return true, ctrl.Result{}, fmt.Errorf("patch branch name: %w", err)
		}
		// Continue to clone dispatch on next reconcile.
		return true, ctrl.Result{Requeue: true}, nil
	}

	// The caller handles topology-specific holds and boundary-push behavior.

	// Step 3: Clone Job dispatch (D-B4 PVC layout init).
	pvcName := r.sharedPVCName()
	cloneJobName := fmt.Sprintf("tide-clone-%s", project.UID)
	var existingClone batchv1.Job
	cloneErr := r.Get(ctx, types.NamespacedName{Name: cloneJobName, Namespace: project.Namespace}, &existingClone)
	if cloneErr != nil && !apierrors.IsNotFound(cloneErr) {
		return true, ctrl.Result{}, cloneErr
	}
	if project.Spec.TopologyMode == tidev1alpha3.TopologyModeStages && cloneErr == nil && !metav1.IsControlledBy(&existingClone, project) {
		return true, ctrl.Result{}, fmt.Errorf("stage clone Job ownership mismatch")
	}
	// Phase 35 D-07 (Pattern 4): generation-scoped clone-dispatch halt. A prior
	// clone Job that terminal-failed with an unresolvable baseRef stamps
	// CloneFailed=True/BaseRefUnresolvable with ObservedGeneration = this
	// generation. The halt is the CONDITION, not Job existence (Pitfall 2: the
	// 300s TTL GCs the failed Job, so an IsNotFound-only guard would re-dispatch
	// the same bad ref forever). A spec edit to baseRef bumps metadata.generation
	// → ObservedGeneration no longer matches → the halt releases and a fresh
	// clone dispatches (recovery = one kubectl edit, classify-don't-retry).
	baseRefHalted := false
	if cond := meta.FindStatusCondition(project.Status.Conditions, tidev1alpha3.ConditionCloneFailed); cond != nil {
		baseRefHalted = cond.Status == metav1.ConditionTrue &&
			cond.Reason == tidev1alpha3.ReasonBaseRefUnresolvable &&
			cond.ObservedGeneration == project.Generation
	}

	// D-02 / BYPASS-02: gate clone dispatch on the durable CloneComplete flag.
	// IsNotFound alone is TTL-unreliable (clone Job TTL=300s; the Job may be GC'd
	// before a resume, causing a destructive re-clone into an existing workspace).
	if !project.Status.Git.CloneComplete && !baseRefHalted && apierrors.IsNotFound(cloneErr) && project.Spec.Git != nil && project.Spec.Git.RepoURL != "" {
		cloneOpts := CloneOptions{TidePushImage: r.Deps.TidePushImage}
		// B6: wire the run branch name so tide-push calls EnsureRunBranch + provisions
		// the run worktree during clone (B5). project.Status.Git.BranchName is set by
		// the ProjectReconciler before dispatching the clone Job (reconcilePhase3Lifecycle
		// stamps BranchName in the same reconcile cycle that dispatches the clone Job).
		if project.Status.Git.BranchName != "" {
			cloneOpts.RunBranch = project.Status.Git.BranchName
		}
		// Phase 35 D-01/D-04: plumb the operator-selected baseRef to the clone
		// Job (Spec.Git is non-nil here per the guard above). tide-push resolves
		// it inside EnsureRunBranch; empty preserves default-HEAD behavior.
		cloneOpts.BaseRef = project.Spec.Git.BaseRef
		cloneJob := buildCloneJob(project, pvcName, cloneOpts, r.Scheme)
		if cErr := r.Create(ctx, cloneJob); cErr != nil {
			if !apierrors.IsAlreadyExists(cErr) {
				return true, ctrl.Result{}, fmt.Errorf("create clone job: %w", cErr)
			}
			// AlreadyExists: idempotent success.
		}
		logger.Info("created clone Job", "job", cloneJobName)
	}

	return r.observeProjectClone(ctx, project, &existingClone, cloneErr)
}

func (r *ProjectReconciler) observeProjectClone(ctx context.Context, project *tidev1alpha3.Project, clone *batchv1.Job, cloneErr error) (bool, ctrl.Result, error) {
	logger := logf.FromContext(ctx)
	existingClone := *clone
	cloneJobName := fmt.Sprintf("tide-clone-%s", project.UID)
	// D-02 / BYPASS-02: set-on-success — flip CloneComplete when the clone Job
	// reports terminal success. CloneComplete is NEVER set at dispatch time; a
	// failed clone leaves it false so dispatch is retried.
	//
	// Phase 35 D-11 (RESEARCH Pattern 2 — read-before-flip): the arm flips
	// CloneComplete exactly once, so it must read the CloneResult envelope FIRST
	// and stamp status.git.baseSHA in the SAME status patch — otherwise a
	// success whose envelope is momentarily unreadable would flip CloneComplete
	// and lose baseSHA permanently. On an unreadable envelope the arm requeues
	// (bounded by cloneEnvelopeReadCutoff) rather than flipping with empty
	// baseSHA on the first observation.
	if cloneErr == nil && existingClone.Status.Succeeded > 0 && !project.Status.Git.CloneComplete {
		env, ok := r.readPushEnvelope(ctx, project.Namespace, cloneJobName)
		if ok {
			patch := client.MergeFrom(project.DeepCopy())
			project.Status.Git.BaseSHA = env.BaseSHA
			project.Status.Git.CloneComplete = true
			// Clear any prior BaseRefUnresolvable halt: a spec edit released the
			// generation-scoped gate, a fresh clone ran, and it succeeded.
			meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
				Type:               tidev1alpha3.ConditionCloneFailed,
				Status:             metav1.ConditionFalse,
				Reason:             "CloneSucceeded",
				Message:            "Clone Job succeeded; run branch provisioned.",
				ObservedGeneration: project.Generation,
				LastTransitionTime: metav1.Now(),
			})
			if pErr := r.Status().Patch(ctx, project, patch); pErr != nil {
				return true, ctrl.Result{}, fmt.Errorf("patch CloneComplete: %w", pErr)
			}
		} else {
			// Envelope not yet readable. If the Job completed longer ago than the
			// sub-TTL cutoff, flip anyway with empty baseSHA and log degraded
			// provenance (bounded); otherwise requeue and try again shortly.
			if ct := existingClone.Status.CompletionTime; ct != nil && time.Since(ct.Time) > cloneEnvelopeReadCutoff {
				logger.Info("clone Job succeeded but CloneResult envelope unreadable past cutoff; flipping CloneComplete with empty baseSHA (degraded provenance)",
					"job", cloneJobName, "completionTime", ct.Time)
				patch := client.MergeFrom(project.DeepCopy())
				project.Status.Git.CloneComplete = true
				if pErr := r.Status().Patch(ctx, project, patch); pErr != nil {
					return true, ctrl.Result{}, fmt.Errorf("patch CloneComplete: %w", pErr)
				}
			} else {
				return true, ctrl.Result{RequeueAfter: 10 * time.Second}, nil
			}
		}
	}

	// WR-03 (Phase 27): terminal-failed clone arm. When the clone Job exhausts
	// its BackoffLimit it goes terminal-Failed (Failed>0, Succeeded==0). The
	// dispatch guard above is gated on IsNotFound(cloneErr), and set-on-success
	// is gated on Succeeded>0 — so a failed clone Job that still exists (not yet
	// TTL-GC'd) stalls the project for up to the clone Job TTL (300s) with no
	// progress signal: CloneComplete is never set and IsNotFound never fires.
	// Surface a CloneFailed condition with the reason, then delete the failed Job
	// cloneRetryDelay after it failed so the next reconcile re-dispatches a fresh
	// clone. The Job's own retries run first: Failed counts pods.
	if cloneErr == nil && existingClone.Status.Failed > 0 && existingClone.Status.Succeeded == 0 && !project.Status.Git.CloneComplete {
		// Phase 35 D-06/D-07 (BASE-02, RESEARCH Pattern 3): classify the failure
		// BEFORE the generic delete-and-re-dispatch. An unresolvable baseRef is a
		// config error, not a transient one — halt re-dispatch (classify-don't-
		// retry) instead of hot-looping a bad ref through the 300s TTL.
		env, _ := r.readPushEnvelope(ctx, project.Namespace, cloneJobName)
		staleBaseRef := env.Reason == "baseref-unresolvable"
		if staleBaseRef {
			// Stale-envelope guard: only halt when the failed ref still matches
			// the current spec. If the operator already edited spec.git.baseRef
			// (a newer generation) while this stale failed Job lingers, fall
			// through to delete-and-re-dispatch so the corrected spec gets a
			// fresh clone rather than a halt keyed to the old ref.
			currentBaseRef := ""
			if project.Spec.Git != nil {
				currentBaseRef = project.Spec.Git.BaseRef
			}
			if env.BaseRef == currentBaseRef {
				condPatch := client.MergeFrom(project.DeepCopy())
				meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
					Type:   tidev1alpha3.ConditionCloneFailed,
					Status: metav1.ConditionTrue,
					Reason: tidev1alpha3.ReasonBaseRefUnresolvable,
					// D-06 Argo CD canonical wording; the ref reached the system
					// only through the admission Pattern (no control chars), so
					// the interpolated message is log/UI-safe (T-35-03).
					Message:            fmt.Sprintf("unable to resolve '%s' to a commit SHA; fix spec.git.baseRef to re-attempt the clone", env.BaseRef),
					ObservedGeneration: project.Generation,
					LastTransitionTime: metav1.Now(),
				})
				if pErr := r.Status().Patch(ctx, project, condPatch); pErr != nil {
					return true, ctrl.Result{}, fmt.Errorf("patch BaseRefUnresolvable condition: %w", pErr)
				}
				logger.Info("clone Job failed: baseRef unresolvable; halting re-dispatch (generation-scoped), Job left for TTL GC",
					"job", cloneJobName, "baseRef", env.BaseRef, "generation", project.Generation)
				// The halt is the CONDITION (Pitfall 2): do NOT delete the Job
				// and do NOT requeue — a spec edit bumps the generation and the
				// dispatch guard releases.
				return true, ctrl.Result{}, nil
			}
		}
		message := fmt.Sprintf("Clone Job %s failed; a new one starts %s after its last attempt", cloneJobName, cloneRetryDelay)
		if env.Message != "" {
			message += ": " + env.Message
		}
		condPatch := client.MergeFrom(project.DeepCopy())
		if meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
			Type:    tidev1alpha3.ConditionCloneFailed,
			Status:  metav1.ConditionTrue,
			Reason:  "CloneJobFailed",
			Message: message,
		}) {
			if pErr := r.Status().Patch(ctx, project, condPatch); pErr != nil {
				return true, ctrl.Result{}, fmt.Errorf("patch CloneFailed condition: %w", pErr)
			}
		}
		if wait := cloneRetryWait(&existingClone, time.Now()); wait > 0 && !staleBaseRef {
			return true, ctrl.Result{RequeueAfter: wait}, nil
		}
		logger.Info("clone Job terminal-failed; deleting to re-dispatch", "job", cloneJobName, "failed", existingClone.Status.Failed)
		if dErr := r.Delete(ctx, &existingClone, client.PropagationPolicy(metav1.DeletePropagationBackground)); dErr != nil && !apierrors.IsNotFound(dErr) {
			return true, ctrl.Result{}, fmt.Errorf("delete failed clone job: %w", dErr)
		}
		// Requeue so the next reconcile re-dispatches now that the failed Job is gone.
		return true, ctrl.Result{Requeue: true}, nil
	}

	return false, ctrl.Result{}, nil
}

// handleBudgetGate checks the budget cap and bypass annotations, patching
// Project.Status.Phase and emitting K8s Events as needed (D-D4, FAIL-04).
// After this call, project.Status.Phase reflects the current budget state.
//
//nolint:unparam // ctrl.Result kept so callers can `return r.handleBudgetGate(...)` in the reconcile chain
func (r *ProjectReconciler) handleBudgetGate(ctx context.Context, project *tidev1alpha3.Project, now time.Time) (ctrl.Result, error) {
	logger := logf.FromContext(ctx)

	// A failed or uncertain reset must retry before evaluating the cap. Its
	// persisted window and tally may differ from this reconcile's snapshot.
	if _, err := budget.MaybeResetWindow(ctx, r.Client, project, now); err != nil {
		return ctrl.Result{}, fmt.Errorf("reset budget window: %w", err)
	}

	// Existing cap check follows — now sees the post-reset CostSpentCents value.
	bypassed := budget.IsBypassed(project, now)
	capExceeded := budget.IsCapExceededWith(project, r.Deps.Reservations.CapDefaults())

	if project.Status.Phase == tidev1alpha3.PhaseBudgetExceeded && bypassed {
		// Bypass is active — clear BudgetExceeded and record Event.
		logger.Info("budget bypass active; clearing BudgetExceeded", "project", project.Name)

		// Consume the one-shot annotation if present.
		newAnnotations := budget.ConsumeBypass(project)
		if len(newAnnotations) != len(project.Annotations) {
			// Annotations changed — patch metadata.
			annotPatch := client.MergeFrom(project.DeepCopy())
			project.Annotations = newAnnotations
			if err := r.Patch(ctx, project, annotPatch); err != nil {
				return ctrl.Result{}, fmt.Errorf("consume bypass annotation: %w", err)
			}
		}

		// Clear the phase. D-01: if the workspace is already initialized (BranchName
		// is set), resume at Running — not Pending — to avoid re-entering the init-Job
		// dispatch path (BYPASS-01 fix).
		// D-04: record the acknowledged-spend baseline so re-halt fires only on NEW
		// post-bypass spend, not on the already-incurred amount.
		statusPatch := client.MergeFrom(project.DeepCopy())
		if project.Status.Git.BranchName != "" {
			project.Status.Phase = tidev1alpha3.PhaseRunning
		} else {
			project.Status.Phase = tidev1alpha3.PhasePending
		}
		project.Status.Budget.BypassBaselineCents = project.Status.Budget.CostSpentCents
		meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
			Type:               tidev1alpha3.ConditionBudgetExceeded,
			Status:             metav1.ConditionFalse,
			Reason:             tidev1alpha3.ReasonBypassApplied,
			Message:            "Budget exceeded bypass applied by operator",
			LastTransitionTime: metav1.Now(),
		})
		if err := r.Status().Patch(ctx, project, statusPatch); err != nil {
			return ctrl.Result{}, err
		}
		if r.Recorder != nil {
			r.Recorder.Event(project, corev1.EventTypeNormal, tidev1alpha3.ReasonBypassApplied,
				"Budget exceeded bypass applied by operator; dispatch resumed")
		}
		return ctrl.Result{}, nil
	}

	// D-04: re-halt fires only when new spend has occurred since the bypass
	// acknowledged the prior spend. A fresh bypass sets BypassBaselineCents ==
	// CostSpentCents, so re-halt is suppressed until dispatch spends more.
	// Without this guard, raising the absolute cap alone (or just resuming)
	// would immediately re-halt because the rolling-window cap is still
	// numerically exceeded by the already-incurred amount.
	newSpendSinceBypass := project.Status.Budget.CostSpentCents > project.Status.Budget.BypassBaselineCents
	if project.Status.Phase != tidev1alpha3.PhaseBudgetExceeded && capExceeded && !bypassed && newSpendSinceBypass {
		// Determine which cap triggered the halt (absolute takes priority when both are exceeded).
		reason := "AbsoluteCapReached"
		if project.Spec.Budget.AbsoluteCapCents <= 0 ||
			project.Status.Budget.CostSpentCents <= project.Spec.Budget.AbsoluteCapCents {
			reason = "RollingWindowCapReached"
		}
		message := fmt.Sprintf("Cost spent %d cents exceeds cap (absolute %d cents, rolling-window %d cents)",
			project.Status.Budget.CostSpentCents,
			project.Spec.Budget.AbsoluteCapCents,
			project.Spec.Budget.RollingWindowCapCents)

		// Cap hit — set BudgetExceeded and record Event.
		logger.Info("budget cap exceeded; halting dispatch", "project", project.Name, "reason", reason)
		statusPatch := client.MergeFrom(project.DeepCopy())
		project.Status.Phase = tidev1alpha3.PhaseBudgetExceeded
		meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
			Type:               tidev1alpha3.ConditionBudgetExceeded,
			Status:             metav1.ConditionTrue,
			Reason:             reason,
			Message:            message,
			LastTransitionTime: metav1.Now(),
		})
		if err := r.Status().Patch(ctx, project, statusPatch); err != nil {
			return ctrl.Result{}, err
		}
		if r.Recorder != nil {
			r.Recorder.Event(project, corev1.EventTypeWarning, reason, message)
		}
		return ctrl.Result{}, nil
	}

	return ctrl.Result{}, nil
}

// buildInitJob constructs the one-shot busybox init Job that bootstraps the
// per-Project workspace layout on the shared PVC (D-G1, Blocker #2/#3).
//
// The Job is deterministically named `tide-init-{project.UID}` — the
// AlreadyExists dedup key. The subPath isolates this Project's slice of the
// shared PVC from all other Projects.
func (r *ProjectReconciler) buildInitJob(project *tidev1alpha3.Project, pvcName string) *batchv1.Job {
	backoffLimit := int32(2)
	ttl := int32(300)
	runAsUser := int64(1000)
	runAsGroup := int64(1000)
	fsGroup := int64(1000)
	allowPrivEsc := false
	subPath := fmt.Sprintf("%s/workspace", project.UID)
	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fmt.Sprintf("tide-init-%s", project.UID),
			Namespace: project.Namespace,
		},
		Spec: batchv1.JobSpec{
			BackoffLimit:            &backoffLimit,
			TTLSecondsAfterFinished: &ttl,
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					RestartPolicy:      corev1.RestartPolicyNever,
					ServiceAccountName: "tide-subagent",
					SecurityContext: &corev1.PodSecurityContext{
						FSGroup: &fsGroup,
					},
					Volumes: []corev1.Volume{
						{
							Name: "project-workspace",
							VolumeSource: corev1.VolumeSource{
								PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
									ClaimName: pvcName,
								},
							},
						},
					},
					Containers: []corev1.Container{
						{
							Name:  "init",
							Image: initJobBusyboxImage,
							Command: []string{
								"sh", "-c",
								// chmod 2775 (setgid) so the shared workspace dirs are
								// group-writable AND new entries created under them by
								// other-uid pods (planner/executor uid 1000, tide-push uid
								// 65532) inherit the shared gid 1000. Without setgid the
								// tide-push Job cannot mkdir /workspace/envelopes/push.
								//
								// GAP-7: envelopes is chmod'd separately and tolerantly. In
								// the resume-from-import flow the tide-import Job (uid 65532)
								// creates+owns /workspace/envelopes and sets it 2775 itself;
								// this uid-1000 init Job then cannot chmod it (EPERM, non-
								// owner) — so swallow that failure rather than flip the
								// Project to InitFailed. In the normal flow init owns the dir
								// and the chmod succeeds, so the `|| true` never fires.
								"mkdir -p /workspace/repo /workspace/artifacts /workspace/envelopes && chmod 2775 /workspace/repo /workspace/artifacts && { chmod 2775 /workspace/envelopes 2>/dev/null || true; }",
							},
							SecurityContext: &corev1.SecurityContext{
								RunAsUser: &runAsUser,
								// RunAsGroup pins the primary gid to 1000 so the shared
								// dirs this init Job creates are group-owned 1000, not gid
								// 0 — the root cause of the tide-push 'mkdir /workspace/
								// envelopes/push: permission denied' cross-uid failure.
								RunAsGroup:               &runAsGroup,
								ReadOnlyRootFilesystem:   new(false),
								AllowPrivilegeEscalation: &allowPrivEsc,
								Capabilities: &corev1.Capabilities{
									Drop: []corev1.Capability{"ALL"},
								},
							},
							VolumeMounts: []corev1.VolumeMount{
								{
									Name:      "project-workspace",
									MountPath: "/workspace",
									SubPath:   subPath,
								},
							},
						},
					},
				},
			},
		},
	}
}

// sharedPVCName returns the configured shared PVC name or the default.
func (r *ProjectReconciler) sharedPVCName() string {
	if r.SharedPVCName != "" {
		return r.SharedPVCName
	}
	return defaultSharedPVCName
}

// isJobSucceeded returns true if the Job has a Complete condition with ConditionTrue.
func isJobSucceeded(job *batchv1.Job) bool {
	for _, c := range job.Status.Conditions {
		if c.Type == batchv1.JobComplete && c.Status == corev1.ConditionTrue {
			return true
		}
	}
	return false
}

// isJobFailed returns true if the Job has a Failed condition with ConditionTrue.
func isJobFailed(job *batchv1.Job) bool {
	for _, c := range job.Status.Conditions {
		if c.Type == batchv1.JobFailed && c.Status == corev1.ConditionTrue {
			return true
		}
	}
	return false
}

// cloneRetryDelay spaces the clone Jobs of a Project whose clone keeps failing.
const cloneRetryDelay = time.Minute

// cloneRetryWait returns how long a failed clone Job is still kept. A Job without
// a Failed condition has attempts of its own left.
func cloneRetryWait(job *batchv1.Job, now time.Time) time.Duration {
	for _, c := range job.Status.Conditions {
		if c.Type == batchv1.JobFailed && c.Status == corev1.ConditionTrue {
			return cloneRetryDelay - now.Sub(c.LastTransitionTime.Time)
		}
	}
	return cloneRetryDelay
}

// ---------------------------------------------------------------------------
// Version-crank fail-closed guard (D-04 / Phase 40 Plan 40-03 — generalized
// from the Phase 23 Plan 23-03 SCHEMA-03/D-09 guard)
// ---------------------------------------------------------------------------

// taskToProject maps a Stage Task to its owning Project through the immutable
// spec reference.
func (r *ProjectReconciler) taskToProject(ctx context.Context, obj client.Object) []reconcile.Request {
	task, ok := obj.(*tidev1alpha3.Task)
	if !ok || task.Spec.StageRef == nil || task.Spec.ProjectRef == nil || task.Spec.PlanRef != "" {
		return nil
	}
	return r.stageMemberToProject(ctx, obj, *task.Spec.ProjectRef)
}

func (r *ProjectReconciler) stageToProject(ctx context.Context, obj client.Object) []reconcile.Request {
	scope, ok := obj.(*tidev1alpha3.Stage)
	if !ok {
		return nil
	}
	return r.stageMemberToProject(ctx, obj, scope.Spec.ProjectRef)
}

// Native members use their immutable Project incarnation, including nested
// Stage changes. A name reused by another Project must not receive old events.
func (r *ProjectReconciler) stageMemberToProject(ctx context.Context, obj client.Object, ref tidev1alpha3.ScopeRef) []reconcile.Request {
	if r.SettlementReader == nil || ref.Kind != "Project" || ref.Name == "" || ref.UID == "" {
		return nil
	}
	key := client.ObjectKey{Namespace: obj.GetNamespace(), Name: ref.Name}
	var project tidev1alpha3.Project
	if err := r.SettlementReader.Get(ctx, key, &project); err != nil || string(project.UID) != ref.UID || project.Spec.TopologyMode != tidev1alpha3.TopologyModeStages {
		return nil
	}
	return []reconcile.Request{{NamespacedName: key}}
}

// SetupWithManager wires the watch with Owns(&batchv1.Job{}) per CTRL-02,
// annotation-change predicate for bypass annotations (D-D4), and a
// namespace-filter predicate per AUTH-02.
func (r *ProjectReconciler) SetupWithManager(mgr ctrl.Manager) error {
	r.SettlementReader = mgr.GetAPIReader()
	if r.Recorder == nil {
		//nolint:staticcheck // SA1019: GetEventRecorderFor returns record.EventRecorder (the Recorder field's type);
		// GetEventRecorder returns the incompatible events/v1 type — migrating is out of scope for lint hygiene.
		r.Recorder = mgr.GetEventRecorderFor("project-controller")
	}
	nsPred := predicate.NewPredicateFuncs(func(obj client.Object) bool {
		if r.WatchNamespace == "" {
			return true // watch-all-namespaces mode
		}
		return obj.GetNamespace() == r.WatchNamespace
	})
	return ctrl.NewControllerManagedBy(mgr).
		For(&tidev1alpha3.Project{},
			builder.WithPredicates(predicate.Or(
				predicate.GenerationChangedPredicate{},
				predicate.AnnotationChangedPredicate{},
				predicate.Funcs{UpdateFunc: stageRootAdmissionChanged},
				// Pending settlement must recover even when its source disappears
				// and no child completion remains available to retry it.
				predicate.NewPredicateFuncs(func(obj client.Object) bool {
					project, ok := obj.(*tidev1alpha3.Project)
					return ok && project.Status.Budget.PendingUsage != nil
				}),
			)),
		).
		Owns(&batchv1.Job{}).
		Watches(&tidev1alpha3.Task{}, handler.EnqueueRequestsFromMapFunc(r.taskToProject)).
		Watches(&tidev1alpha3.Stage{}, handler.EnqueueRequestsFromMapFunc(r.stageToProject)).
		WithEventFilter(nsPred).
		WithOptions(controller.Options{MaxConcurrentReconciles: r.MaxConcurrentReconciles, RateLimiter: reconcileRateLimiter()}).
		Named("project").
		Complete(r)
}
