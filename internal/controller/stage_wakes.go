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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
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
// Every Stage reconcile ends on a poll (30 s admission and acceptance
// revalidation, a bound Job backstop) or a declared hold, so a dropped wake
// only delays a decision the poll still reaches. Parked holds are not polled;
// the changes they wait on (Project spec, conditions, budget, rescope and
// deletion; Stage spec, receipts and acceptance) all still wake.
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
// charge and push moves. Structure changes wake every Stage of the Project.
func projectStructureView(project *tidev1.Project) *tidev1.Project {
	view := projectWakeView(project)
	view.Status.Budget, view.Status.Git, view.Status.LoopStatus, view.Status.VerifierRolledUpUID = tidev1.BudgetStatus{}, tidev1.GitStatus{}, tidev1.LoopStatus{}, ""
	return view
}

// Accounting and integration progress alone wakes the Stages still working.
// An accepted Stage only revalidates its retained proof, on its own poll.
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
