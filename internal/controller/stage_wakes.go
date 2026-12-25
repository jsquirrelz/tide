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
	"reflect"
	"slices"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

const stageDependencyUIDIndex = "stage.controller.dependencyUID"

// acceptedRevalidationBackstop polls an accepted Stage or Task. Watches carry
// every API input its retained proof reads, so the poll only covers what no
// watch carries: Git references and receipts, which are immutable or only
// advance, and the Pods of an already stopped Job.
const acceptedRevalidationBackstop = 5 * time.Minute

// stageIndexes are the cached Stage field indexes the wake mappers read.
var stageIndexes = map[string]client.IndexerFunc{
	stageProjectUIDIndex: func(obj client.Object) []string { return []string{obj.(*tidev1.Stage).Spec.ProjectRef.UID} },
	stageParentUIDIndex:  func(obj client.Object) []string { return []string{obj.(*tidev1.Stage).Spec.ParentRef.UID} },
	stageDependencyUIDIndex: func(obj client.Object) []string {
		scope := obj.(*tidev1.Stage)
		var uids []string
		for _, prerequisites := range [][]tidev1.StagePrerequisite{scope.Spec.PlanningPrerequisites, scope.Spec.ExecutionDependencies} {
			for _, prerequisite := range prerequisites {
				uids = append(uids, prerequisite.Target.UID)
			}
		}
		return uids
	},
}

// stageWatch is one notification source of the Stage controller besides its
// own objects, owned Jobs and acceptance receipts. The wake budget test drives
// this table, so its counts follow the production wiring.
//
// Every Stage reconcile ends on a poll (30 s admission revalidation, a bound
// Job backstop, the accepted revalidation backstop) or a declared hold, so a
// dropped wake only delays a decision the poll still reaches. Parked holds are
// not polled; the changes they wait on (Project spec, conditions, budget,
// rescope and deletion; Stage spec, receipts and acceptance; for an exhausted
// Project capacity or edge bound and for changed plan inputs, any member's
// membership) all still wake.
// An accepted Stage's backstop is long, so every API input its retained proof
// reads wakes it: its own object and outcome Job, the Project's structure,
// each child, and the membership view of every Stage and Task of the Project,
// which carries each ancestor's policy, approval, admission and holds and
// every member the containing seals and the current graph read.
type stageWatch struct {
	name      string
	object    client.Object
	mapper    handler.MapFunc
	predicate predicate.Predicate
}

func (r *StageReconciler) stageWatches() []stageWatch {
	return []stageWatch{
		{name: "project", object: &tidev1.Project{}, mapper: r.relatedStages, predicate: changedPredicate(projectStructureView)},
		{name: "project-accounting", object: &tidev1.Project{}, mapper: r.unacceptedProjectStages, predicate: projectAccountingPredicate()},
		{name: "children", object: &tidev1.Stage{}, mapper: r.relatedStages, predicate: changedPredicate(stageChildView)},
		{name: "containing", object: &tidev1.Task{}, mapper: r.taskContainingStage, predicate: changedPredicate(taskWakeView)},
		{name: "stage-evidence", object: &tidev1.Stage{}, mapper: r.stageEvidenceDependents, predicate: newNativeStageEvidenceChangedPredicate()},
		{name: "task-evidence", object: &tidev1.Task{}, mapper: r.stageEvidenceDependents, predicate: newNativeTaskEvidenceChangedPredicate()},
		{name: "task-verifier", object: &tidev1.Task{}, mapper: r.verifierWaitingStages, predicate: newVerifierReleasedPredicate()},
		{name: "stage-verifier", object: &tidev1.Stage{}, mapper: r.verifierWaitingStages, predicate: newVerifierReleasedPredicate()},
		{name: "stage-membership", object: &tidev1.Stage{}, mapper: r.membershipReaders, predicate: changedPredicate(stageMembershipView)},
		{name: "task-membership", object: &tidev1.Task{}, mapper: r.membershipReaders, predicate: changedPredicate(taskMembershipView)},
	}
}

// A Stage's own update wakes it unless only its published hold or bookkeeping
// moved. The Waiting condition reports the outcome a reconcile returned; no
// decision reads it, and the hold it names is already polled or parked.
func stageSelfWakePredicate() predicate.Predicate {
	return changedPredicate(stageWakeView)
}

// changedPredicate admits creations, deletions and updates whose views differ.
func changedPredicate[T client.Object](view func(T) T) predicate.Funcs {
	return predicate.Funcs{
		UpdateFunc: func(e event.UpdateEvent) bool {
			before, beforeOK := e.ObjectOld.(T)
			after, afterOK := e.ObjectNew.(T)
			return !beforeOK || !afterOK || !reflect.DeepEqual(view(before), view(after))
		},
	}
}

// clearWakeNoise removes what no Stage decision reads: write bookkeeping and
// the published Waiting condition.
func clearWakeNoise(obj metav1.Object, conditions *[]metav1.Condition) {
	obj.SetResourceVersion("")
	obj.SetManagedFields(nil)
	meta.RemoveStatusCondition(conditions, stageWaitingCondition)
	if len(*conditions) == 0 {
		*conditions = nil
	}
}

func stageWakeView(scope *tidev1.Stage) *tidev1.Stage {
	view := scope.DeepCopy()
	clearWakeNoise(view, &view.Status.Conditions)
	return view
}

// Children read their parent's spec, revisions, rescope, approval and
// conditions. The parent's outcome attempt starts only after every child has
// its own, and no child decision reads it.
func stageChildView(scope *tidev1.Stage) *tidev1.Stage {
	view := stageWakeView(scope)
	view.Status.VerificationExecution = nil
	return view
}

// Trace and reporter markers belong to observability Jobs; no Stage decision
// reads them.
func projectWakeView(project *tidev1.Project) *tidev1.Project {
	view := project.DeepCopy()
	clearWakeNoise(view, &view.Status.Conditions)
	view.Status.BoundaryPush = tidev1.BoundaryPushStatus{}
	view.Status.PlannerSpanEmittedUID, view.Status.ProjectTraceSpanID, view.Status.ProjectReporterSpawnedUID = "", "", ""
	return view
}

// projectStructureView omits the accounting and integration progress every
// charge and push moves. It keeps the integration branch and its base, which
// accepted work must still contain. Structure changes wake every Stage of the
// Project.
func projectStructureView(project *tidev1.Project) *tidev1.Project {
	view := projectWakeView(project)
	git := tidev1.GitStatus{BranchName: project.Status.Git.BranchName, BaseSHA: project.Status.Git.BaseSHA}
	view.Status.Budget, view.Status.Git, view.Status.LoopStatus, view.Status.VerifierRolledUpUID = tidev1.BudgetStatus{}, git, tidev1.LoopStatus{}, ""
	return view
}

// Accounting and integration progress alone wakes the Stages still working.
// It cannot withdraw an accepted Stage's retained proof.
func projectAccountingPredicate() predicate.Funcs {
	structure := changedPredicate(projectStructureView)
	return predicate.Funcs{
		UpdateFunc: func(e event.UpdateEvent) bool {
			return !structure.Update(e) && changedPredicate(projectWakeView).Update(e)
		},
		CreateFunc: func(event.CreateEvent) bool { return false },
		DeleteFunc: func(event.DeleteEvent) bool { return false },
	}
}

func taskWakeView(task *tidev1.Task) *tidev1.Task {
	view := task.DeepCopy()
	clearWakeNoise(view, &view.Status.Conditions)
	view.Status.TaskSpanEmittedUID, view.Status.TaskTraceSpanID, view.Status.TaskTraceReporterSpawnedUID = "", "", ""
	view.Status.MemoryHandoffSpawnedUID, view.Status.RoundPromptStagedUID, view.Status.TidepoolWinnerCarriedUID = "", "", ""
	return view
}

// stageMembershipView is what accepted work reads of a Stage other than
// itself: identity and ownership, which the current graph checks; the spec,
// admitted and superseded revisions and rescope state, which the containing
// seals and policy read; the approval; and the execution holds, by status.
func stageMembershipView(scope *tidev1.Stage) *tidev1.Stage {
	return &tidev1.Stage{
		ObjectMeta: metav1.ObjectMeta{UID: scope.UID, DeletionTimestamp: scope.DeletionTimestamp, OwnerReferences: scope.OwnerReferences},
		Spec:       scope.Spec,
		Status: tidev1.StageStatus{Rescope: scope.Status.Rescope, Superseded: scope.Status.Superseded, AdmittedRevision: scope.Status.AdmittedRevision,
			Approval: scope.Status.Approval, Conditions: executionHolds(scope.Status.Conditions)},
	}
}

// taskMembershipView is what accepted work reads of a Task other than itself:
// identity, ownership and Tidepool labels, the spec, and the execution holds
// and halted phase a Tidepool reducer's own holds read.
func taskMembershipView(task *tidev1.Task) *tidev1.Task {
	return &tidev1.Task{
		ObjectMeta: metav1.ObjectMeta{UID: task.UID, DeletionTimestamp: task.DeletionTimestamp, OwnerReferences: task.OwnerReferences, Labels: task.Labels},
		Spec:       task.Spec,
		Status:     tidev1.TaskStatus{Phase: task.Status.Phase, Conditions: executionHolds(task.Status.Conditions)},
	}
}

// executionHolds keeps the type and status of each execution hold condition,
// the only parts a hold check reads.
func executionHolds(conditions []metav1.Condition) []metav1.Condition {
	var holds []metav1.Condition
	for _, hold := range stageadmission.ExecutionHoldConditions {
		if condition := meta.FindStatusCondition(conditions, hold); condition != nil {
			holds = append(holds, metav1.Condition{Type: condition.Type, Status: condition.Status})
		}
	}
	return holds
}

// nativeProjectRef names the Project a Stage-mode object belongs to.
func nativeProjectRef(object client.Object) (tidev1.ScopeRef, bool) {
	switch scope := object.(type) {
	case *tidev1.Project:
		return tidev1.ScopeRef{Kind: "Project", Name: scope.Name, UID: string(scope.UID)}, scope.UID != ""
	case *tidev1.Stage:
		return scope.Spec.ProjectRef, scope.Spec.ProjectRef.Kind == "Project" && scope.Spec.ProjectRef.UID != ""
	case *tidev1.Task:
		if scope.Spec.ProjectRef != nil && scope.Spec.StageRef != nil {
			return *scope.Spec.ProjectRef, scope.Spec.ProjectRef.Kind == "Project" && scope.Spec.ProjectRef.UID != ""
		}
	}
	return tidev1.ScopeRef{}, false
}

// membershipReaders wakes the Stages of the changed object's Project that read
// its whole membership, matched in the informer cache: accepted Stages, whose
// retained proof reads it, Stages parked on an exhausted Project-wide bound,
// which a member leaving or changing revision can free, and Stages whose
// finished plan waits for an ancestor's inputs to be restored.
func (r *StageReconciler) membershipReaders(ctx context.Context, object client.Object) []reconcile.Request {
	projectRef, ok := nativeProjectRef(object)
	if !ok {
		return nil
	}
	var stages tidev1.StageList
	if err := r.List(ctx, &stages, client.InNamespace(object.GetNamespace()), client.MatchingFields{stageProjectUIDIndex: projectRef.UID}); err != nil {
		log.FromContext(ctx).Error(err, "could not list Project membership readers")
		return nil
	}
	var requests []reconcile.Request
	for i := range stages.Items {
		if scope := &stages.Items[i]; scope.Spec.ProjectRef == projectRef && (stageAcceptedCurrent(scope) || stageParkedOnMembership(scope)) {
			requests = append(requests, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(scope)})
		}
	}
	return requests
}

func stageParkedOnMembership(scope *tidev1.Stage) bool {
	waiting := meta.FindStatusCondition(scope.Status.Conditions, stageWaitingCondition)
	return waiting != nil && waiting.Status == metav1.ConditionTrue &&
		slices.Contains([]string{stageadmission.ProjectCapacityExceeded, stageadmission.ProjectGraphEdgeLimitExceeded, stageadmission.PlanInputsChangedReason}, waiting.Reason)
}

func stageAcceptedCurrent(scope *tidev1.Stage) bool {
	ready := meta.FindStatusCondition(scope.Status.Conditions, "Ready")
	return ready != nil && ready.Status == metav1.ConditionTrue && ready.Reason == stageAcceptedReason && ready.ObservedGeneration == scope.Generation
}

func (r *StageReconciler) unacceptedProjectStages(ctx context.Context, object client.Object) []reconcile.Request {
	var stages tidev1.StageList
	if err := r.List(ctx, &stages, client.InNamespace(object.GetNamespace()), client.MatchingFields{stageProjectUIDIndex: string(object.GetUID())}); err != nil {
		log.FromContext(ctx).Error(err, "could not list Project Stages")
		return nil
	}
	var requests []reconcile.Request
	for i := range stages.Items {
		if !stageAcceptedCurrent(&stages.Items[i]) {
			requests = append(requests, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&stages.Items[i])})
		}
	}
	return requests
}
