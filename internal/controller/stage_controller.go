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
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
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
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	"sigs.k8s.io/controller-runtime/pkg/source"
)

const stageProjectUIDIndex = "stage.controller.projectUID"
const stageParentUIDIndex = "stage.controller.parentUID"

// StageReconciler observes containing admission. Planning and execution remain
// disabled until their independent runtime gates have been qualified.
type StageReconciler struct {
	client.Client
	Scheme        *runtime.Scheme
	APIReader     client.Reader
	WorkspaceRoot string
	SharedPVCName string
	// StageAdmissionEnabled permits publishing a new revision and sealing its children.
	StageAdmissionEnabled bool
	// PlannerDispatchEnabled remains false in production until runtime qualification.
	PlannerDispatchEnabled bool
	// OutcomeDispatchEnabled remains false in production until runtime qualification.
	OutcomeDispatchEnabled bool
	// OutcomeNow supplies the clock for original intent and loop admission.
	// Production uses time.Now when unset.
	OutcomeNow func() time.Time
	// MaxConcurrentReconciles is the per-Kind reconcile parallelism budget.
	// Distinct Stages reconcile in parallel; the Project admission Lease and
	// optimistic resourceVersion fences serialize their shared writes.
	MaxConcurrentReconciles int
	Deps                    PlannerReconcilerDeps
	// acceptanceWakes carries Stages whose acceptance receipt was just
	// retained, so waiting parents and dependents run before their poll.
	acceptanceWakes chan event.GenericEvent
	// leaseWakes requeues Stages that found the Project admission Lease held
	// when this process releases it.
	leaseWakes leaseWakeQueue
}

// +kubebuilder:rbac:groups=tideproject.k8s,resources=stages,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=tideproject.k8s,resources=stages/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=tideproject.k8s,resources=projects,verbs=get;list;watch
// +kubebuilder:rbac:groups=tideproject.k8s,resources=tasks,verbs=get;list;watch;create;update;patch

func (r *StageReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	ctx, seen := observeWaiting(ctx)
	ctx = r.leaseWakes.with(ctx, "Stage", &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Namespace: req.Namespace, Name: req.Name}})
	result, err := r.reconcileStage(ctx, req)
	publishStageWaiting(ctx, r.Client, req.NamespacedName, err, seen)
	return reconcileExit(result, err)
}

func (r *StageReconciler) reconcileStage(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	if r.APIReader == nil {
		return ctrl.Result{}, fmt.Errorf("stage controller requires an authoritative API reader")
	}
	var scope tidev1.Stage
	if err := r.APIReader.Get(ctx, req.NamespacedName, &scope); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	noteWaiting(ctx, scope.Status.Conditions)
	if scope.DeletionTimestamp.IsZero() && rescopePending(&scope) {
		if !r.StageAdmissionEnabled {
			return r.holdRescope(ctx, &scope)
		}
		if !stageadmission.RescopeInProgress(&scope) && scope.Status.AdmittedRevision == nil {
			return r.reconcileSuppliedStagePlan(ctx, &scope)
		}
		return r.reconcileStageCull(ctx, &scope)
	}
	if scope.Spec.Cull != nil && scope.DeletionTimestamp.IsZero() {
		return r.reconcileStageCull(ctx, &scope)
	}
	if handled, result, err := r.reconcileStageOutcomeCompletion(ctx, &scope); handled || err != nil {
		// A read race alone neither confirms nor contradicts retained
		// acceptance; it polls the observation again.
		if err != nil && !onlyObservationRace(err) {
			err = errors.Join(err, r.invalidateUnverifiedStageAcceptance(ctx, &scope))
		}
		return result, err
	}
	if !scope.DeletionTimestamp.IsZero() {
		return r.reconcileStageDeletion(ctx, &scope)
	}
	if !controllerutil.ContainsFinalizer(&scope, budget.StageAccountingFinalizer) {
		patch := client.MergeFromWithOptions(scope.DeepCopy(), client.MergeFromWithOptimisticLock{})
		controllerutil.AddFinalizer(&scope, budget.StageAccountingFinalizer)
		if err := r.Patch(ctx, &scope, patch); err != nil {
			return ctrl.Result{}, err
		}
	}
	if stageadmission.PlannerRetryEligible(&scope, scope.Annotations[stageadmission.RetryPlannerAnnotation]) {
		return r.retryInitialPlanner(ctx, &scope)
	}
	if handled, result, err := r.reconcileStagePlanChanges(ctx, &scope); handled || err != nil {
		return result, err
	}
	if handled, result, err := r.reconcileStagePlannerDispatch(ctx, &scope); handled || err != nil {
		return result, err
	}
	if handled, result, err := r.reconcileStagePlannerRecovery(ctx, &scope); handled || err != nil {
		return result, err
	}
	if handled, err := r.recoverMissingStageJob(ctx, &scope); handled || err != nil {
		if err != nil {
			return ctrl.Result{}, err
		}
		return r.holdStoppedStagePlanner(ctx, &scope)
	}
	if stageadmission.PlanChangesPending(&scope) && scope.Status.AdmittedRevision == nil {
		// The refused plan never reaches admission. Its successor is on the way.
		return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
	}
	return r.reconcileStageAdmission(ctx, &scope)
}

func (r *StageReconciler) reconcileStageAdmission(ctx context.Context, scope *tidev1.Stage) (ctrl.Result, error) {
	if r.StageAdmissionEnabled && scope.Spec.Plan != nil && scope.Status.PlannerExecution == nil && scope.Status.AdmittedRevision == nil {
		return r.reconcileSuppliedStagePlan(ctx, scope)
	}
	original := scope.DeepCopy()
	condition := metav1.Condition{Type: "ContainingAdmissionReady", Status: metav1.ConditionFalse, Reason: "ContainingAdmissionUnverified", ObservedGeneration: scope.Generation}
	ancestry, err := stageadmission.ReadAncestry(ctx, r.APIReader, scope)
	if err == nil && ancestry.Project.Status.StageRootAdmission == nil {
		condition.Reason = "AwaitingContainingAdmission"
		condition.Message = "The Project root revision is not sealed"
	} else {
		if err == nil {
			err = r.verifyContainingAdmission(ctx, scope)
		}
		if err == nil {
			condition.Status = metav1.ConditionTrue
			condition.Reason = "ContainingAdmissionVerified"
			condition.Message = "Current containing revisions match their committed manifests and complete child UID seals"
		} else {
			condition.Message = err.Error()
		}
	}
	meta.SetStatusCondition(&scope.Status.Conditions, condition)
	if condition.Status != metav1.ConditionTrue {
		meta.SetStatusCondition(&scope.Status.Conditions, metav1.Condition{Type: "PlannerIntentReady", Status: metav1.ConditionFalse, Reason: "ContainingAdmissionUnverified", Message: "Planning preparation waits for containing admission", ObservedGeneration: scope.Generation})
	}
	meta.SetStatusCondition(&scope.Status.Conditions, r.pendingStageReadiness(scope, condition))
	scope.Status.ObservedGeneration = scope.Generation
	if !reflect.DeepEqual(original.Status, scope.Status) {
		var fresh tidev1.Stage
		if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(scope), &fresh); err != nil {
			return ctrl.Result{}, err
		}
		if fresh.UID != original.UID || fresh.ResourceVersion != original.ResourceVersion || !fresh.DeletionTimestamp.IsZero() {
			return ctrl.Result{}, fmt.Errorf("stage changed before admission observation")
		}
		fresh.Status = scope.Status
		if err := r.Status().Update(ctx, &fresh); err != nil {
			return ctrl.Result{}, err
		}
		scope = &fresh
	}
	if condition.Status == metav1.ConditionTrue {
		if scope.Spec.Plan != nil {
			return r.reconcileStageOutcomeIntent(ctx, scope)
		}
		return r.reconcileStagePlannerIntent(ctx, scope)
	}
	// Watches promptly invalidate observations; bounded polling recovers missed
	// notifications and newly available Git objects. Conditions never authorize Jobs.
	return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
}

const (
	stageAcceptancePendingReason  = "StageAcceptancePending"
	stageAdmissionDisabledReason  = "StageAdmissionDisabled"
	outcomeDispatchDisabledReason = "OutcomeDispatchDisabled"
	outcomeDispatchHeldReason     = "OutcomeDispatchHeld"
)

// Use the same pending observation before and after dispatch. A running Job
// cannot establish acceptance and must not be reported as a disabled runtime.
func (r *StageReconciler) pendingStageReadiness(scope *tidev1.Stage, containing metav1.Condition) metav1.Condition {
	ready := metav1.Condition{Type: "Ready", Status: metav1.ConditionFalse, ObservedGeneration: scope.Generation}
	switch {
	case containing.Status != metav1.ConditionTrue:
		ready.Reason, ready.Message = containing.Reason, containing.Message
	case scope.Spec.Plan != nil && scope.Status.AdmittedRevision == nil && !r.StageAdmissionEnabled:
		ready.Reason, ready.Message = stageAdmissionDisabledReason, "New revision admission is disabled in this manager"
	case scope.Spec.Plan != nil && r.OutcomeDispatchEnabled:
		ready.Reason, ready.Message = stageAcceptancePendingReason, "Independent Stage outcome and acceptance are pending"
	case scope.Spec.Plan != nil:
		ready.Reason, ready.Message = outcomeDispatchDisabledReason, "Independent Stage outcome dispatch is disabled in this manager"
	case stagePlannerStopped(scope) != "":
		ready.Reason, ready.Message = stagePlannerUnknownReason, stagePlannerStopped(scope)
	case !r.PlannerDispatchEnabled:
		ready.Reason, ready.Message = "PlannerDispatchDisabled", "Stage planner dispatch is disabled in this manager"
	default:
		ready.Reason, ready.Message = "StagePlanPending", "Stage planning and revision admission are pending"
	}
	return ready
}

const stagePlannerUnknownReason = stageadmission.StagePlannerUnknownReason

// A planner attempt that settled Unknown has no result, and it never
// redispatches, so the Stage can never publish a revision from it. Name the
// attempt and the reviewed replacement instead of reporting planning as pending.
func stagePlannerStopped(scope *tidev1.Stage) string {
	e := scope.Status.PlannerExecution
	if scope.Spec.Plan != nil && !stageadmission.PlanChangesPending(scope) || scope.Status.AdmittedRevision != nil || e == nil || !e.Settled || e.State != stageExecutionUnknown {
		return ""
	}
	return fmt.Sprintf("Planner %s attempt %d stopped without a result and keeps its reserved charge. %s", e.ID, e.Attempt, stagePlannerReplacement(scope))
}

// stagePlannerReplacement names what an operator can replace once a planner
// ended without a plan: the Stage's own admitted revision when the planner was
// repairing it, the plan that was sent back when it was revising one, else the
// revision of the Stage that contains it.
func stagePlannerReplacement(scope *tidev1.Stage) string {
	if admitted := scope.Status.AdmittedRevision; admitted != nil {
		return stageTaskReplacement(tidev1.TaskStageRef{Name: scope.Name, UID: string(scope.UID), Revision: admitted.Key.Revision})
	}
	if stageadmission.PlanChangesPending(scope) {
		return "Review the retained evidence, then send revision " + strconv.FormatInt(scope.Spec.Plan.Revision, 10) + " back again with tide request-changes stage/" + scope.Name
	}
	if parent := scope.Spec.ParentRef; parent.Kind == stageKind {
		return stageTaskReplacement(tidev1.TaskStageRef{Name: parent.Name, UID: parent.UID, Revision: scope.Spec.ParentAdmission.Revision})
	}
	if e := scope.Status.PlannerExecution; e != nil && stageadmission.PlannerRetryEligible(scope, e.ID) {
		return fmt.Sprintf("After correcting the cause, request one fresh attempt with tide retry-planner stage/%s --namespace %s --expected-uid %s --project-uid %s --execution-id %s", scope.Name, scope.Namespace, scope.UID, scope.Spec.ProjectRef.UID, e.ID)
	}
	return "Review the retained evidence. This root Stage has no revision to replace and no eligible planner retry"
}

const (
	stagePlannerFailedReason = stageadmission.StagePlannerFailedReason
	// A dispatch's reason can quote what its model wrote.
	maxFailureChars = 1024
)

// failureText is a dispatch's own reason as one bounded line.
func failureText(reason string) string {
	cause := []rune(strings.Join(strings.Fields(reason), " "))
	if len(cause) > maxFailureChars {
		cause = append(cause[:maxFailureChars], '…')
	}
	return string(cause)
}

// stagePlannerFailed reports a planner that settled as Failed and whose target
// revision nobody has supplied since.
func stagePlannerFailed(scope *tidev1.Stage) bool {
	e := scope.Status.PlannerExecution
	return e != nil && e.State == stageExecutionFailed && e.Settled && e.Output != nil &&
		(scope.Spec.Plan == nil || scope.Spec.Plan.Revision < e.TargetRevision)
}

// holdFailedStagePlanner parks failures until an explicit, eligible operator action.
func (r *StageReconciler) holdFailedStagePlanner(ctx context.Context, current *tidev1.Stage) error {
	repo, err := r.stageRepository(current)
	if err != nil {
		return err
	}
	_, out, err := stageadmission.RecoverPlannerOutput(ctx, repo, current)
	if err != nil {
		return err
	}
	e := current.Status.PlannerExecution
	message := fmt.Sprintf("Planner %s attempt %d failed: %s. %s", e.ID, e.Attempt, failureText(out.Reason), stagePlannerReplacement(current))
	return errors.Join(r.recordStagePublicationHold(ctx, current, stagePlannerFailedReason, message), stageadmission.Park(stagePlannerFailedReason, errors.New(message)))
}

// holdStoppedStagePlanner parks a Stage whose settled planner stopped without
// a result. Only a reviewed replacement or a watched change clears it.
func (r *StageReconciler) holdStoppedStagePlanner(ctx context.Context, expected *tidev1.Stage) (ctrl.Result, error) {
	var current tidev1.Stage
	if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return ctrl.Result{}, err
	}
	message := stagePlannerStopped(&current)
	if message == "" || current.UID != expected.UID || !current.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}
	before := current.DeepCopy()
	meta.SetStatusCondition(&current.Status.Conditions, metav1.Condition{Type: "Ready", Status: metav1.ConditionFalse, Reason: stagePlannerUnknownReason, Message: message, ObservedGeneration: current.Generation})
	if !reflect.DeepEqual(before.Status, current.Status) {
		if err := r.Status().Patch(ctx, &current, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})); err != nil {
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{}, stageadmission.Park(stagePlannerUnknownReason, errors.New(message))
}

func (r *StageReconciler) verifyContainingAdmission(ctx context.Context, scope *tidev1.Stage) error {
	repo, err := r.stageRepository(scope)
	if err != nil {
		return err
	}
	return stageadmission.VerifyContainingAdmission(ctx, r.APIReader, repo, scope)
}

func (r *StageReconciler) stageRepository(scope *tidev1.Stage) (*gogit.Repository, error) {
	return openStageRepository(r.WorkspaceRoot, scope.Spec.ProjectRef.UID)
}

func openStageRepository(workspaceRoot, uid string) (*gogit.Repository, error) {
	return stageadmission.OpenStageRepository(workspaceRoot, uid)
}

func (r *StageReconciler) relatedStages(ctx context.Context, object client.Object) []reconcile.Request {
	index := stageParentUIDIndex
	if _, ok := object.(*tidev1.Project); ok {
		index = stageProjectUIDIndex
	}
	var children tidev1.StageList
	if err := r.List(ctx, &children, client.InNamespace(object.GetNamespace()), client.MatchingFields{index: string(object.GetUID())}); err != nil {
		log.FromContext(ctx).Error(err, "could not list related Stages")
		return nil
	}
	requests := make([]reconcile.Request, 0, len(children.Items))
	for n := range children.Items {
		requests = append(requests, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&children.Items[n])})
	}
	return requests
}

func (r *StageReconciler) SetupWithManager(mgr ctrl.Manager) error {
	if r.APIReader == nil {
		r.APIReader = mgr.GetAPIReader()
	}
	for index, extract := range stageIndexes {
		if err := mgr.GetFieldIndexer().IndexField(context.Background(), &tidev1.Stage{}, index, extract); err != nil {
			return err
		}
	}
	if r.acceptanceWakes == nil {
		r.acceptanceWakes = make(chan event.GenericEvent, 64)
	}
	if r.leaseWakes == nil {
		r.leaseWakes = make(leaseWakeQueue, leaseWakeQueueSize)
	}
	b := ctrl.NewControllerManagedBy(mgr).
		For(&tidev1.Stage{}, builder.WithPredicates(stageSelfWakePredicate())).
		Owns(&batchv1.Job{})
	for _, watch := range r.stageWatches() {
		b = b.Watches(watch.object, handler.EnqueueRequestsFromMapFunc(watch.mapper), builder.WithPredicates(watch.predicate))
	}
	return b.WatchesRawSource(source.Channel(r.acceptanceWakes, handler.EnqueueRequestsFromMapFunc(r.stageEvidenceDependents))).
		WatchesRawSource(source.Channel(r.leaseWakes, &handler.EnqueueRequestForObject{})).
		WithOptions(controller.Options{MaxConcurrentReconciles: r.MaxConcurrentReconciles, RateLimiter: reconcileRateLimiter()}).
		Named("stage").Complete(r)
}
