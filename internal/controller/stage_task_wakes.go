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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

const taskProjectUIDIndex = "task.controller.projectUID"

// taskIndexes are the cached Task field indexes the wake mappers read.
var taskIndexes = map[string]client.IndexerFunc{
	taskProjectUIDIndex: func(obj client.Object) []string {
		if ref := obj.(*tidev1.Task).Spec.ProjectRef; ref != nil {
			return []string{ref.UID}
		}
		return nil
	},
}

// taskWatches are the Task controller's notification sources besides its own
// Tasks and owned Jobs. The wake budget test drives this table.
func (r *TaskReconciler) taskWatches() []stageWatch {
	return []stageWatch{
		// A Stage wakes the Tasks it contains when what their admission,
		// approval, capacity and hold checks read of it changes, and the Tasks
		// awaiting its acceptance when its accepted evidence changes. Its
		// outcome progress, accounting and published holds wake neither: its
		// outcome starts only after every contained Task is accepted.
		{name: "stage-contained", object: &tidev1.Stage{}, mapper: r.stageContainedTasks, predicate: changedPredicate(stageMembershipView)},
		{name: "stage-dependents", object: &tidev1.Stage{}, mapper: r.stageDependentTasks, predicate: changedPredicate(stageEvidenceView)},
		// WR-02: no-op resourceVersion bumps do not re-derive the global graph.
		{name: "task-dependents", object: &tidev1.Task{}, mapper: r.globalDependentsMapper, predicate: newStatusPhaseOrDepsChangedPredicate()},
		{name: "task-verifier", object: &tidev1.Task{}, mapper: r.verifierWaitingTasks, predicate: newVerifierReleasedPredicate()},
		{name: "stage-verifier", object: &tidev1.Stage{}, mapper: r.verifierWaitingTasks, predicate: newVerifierReleasedPredicate()},
		// Plan 04-05: annotation changes re-enqueue the Task through this
		// self watch rather than a For()-level predicate, which would filter
		// out the post-finalizer update (metadata only, no Generation bump)
		// and stall dispatch where the manager's auto-reconcile is the only
		// driver.
		{name: "annotations", object: &tidev1.Task{}, mapper: func(_ context.Context, obj client.Object) []reconcile.Request {
			return []reconcile.Request{{NamespacedName: client.ObjectKeyFromObject(obj)}}
		}, predicate: predicate.AnnotationChangedPredicate{}},
		// An accepted Task polls only as a backstop, so every API input its
		// retained proof or published holds read wakes it: the Project's
		// structure and holds, the membership view of every Stage and Task of
		// the Project, which carries each ancestor and every member the
		// containing seals and the current graph read, and its Tidepool
		// siblings. Ancestors also wake it through stage-contained.
		{name: "project", object: &tidev1.Project{}, mapper: r.acceptedProjectTasks, predicate: changedPredicate(projectStructureView)},
		{name: "stage-membership", object: &tidev1.Stage{}, mapper: r.acceptedProjectTasks, predicate: changedPredicate(stageMembershipView)},
		{name: "task-membership", object: &tidev1.Task{}, mapper: r.acceptedProjectTasks, predicate: changedPredicate(taskMembershipView)},
		{name: "tidepool", object: &tidev1.Task{}, mapper: r.acceptedTidepoolTasks, predicate: changedPredicate(taskWakeView)},
	}
}

// projectTasks lists the live Stage Tasks of a Project from the informer cache.
// Each status write in the Project notifies the mappers that call it, so an
// API read here would multiply with the write rate.
func (r *TaskReconciler) projectTasks(ctx context.Context, namespace string, projectRef tidev1.ScopeRef) ([]tidev1.Task, error) {
	var tasks tidev1.TaskList
	if err := r.List(ctx, &tasks, client.InNamespace(namespace), client.MatchingFields{taskProjectUIDIndex: projectRef.UID}); err != nil {
		return nil, err
	}
	live := tasks.Items[:0]
	for i := range tasks.Items {
		task := &tasks.Items[i]
		if task.Spec.StageRef != nil && task.Spec.ProjectRef != nil && *task.Spec.ProjectRef == projectRef && task.DeletionTimestamp.IsZero() {
			live = append(live, *task)
		}
	}
	return live, nil
}

// acceptedProjectTasks wakes the accepted Tasks of the changed object's
// Project.
func (r *TaskReconciler) acceptedProjectTasks(ctx context.Context, object client.Object) []reconcile.Request {
	projectRef, ok := nativeProjectRef(object)
	if !ok {
		return nil
	}
	tasks, err := r.projectTasks(ctx, object.GetNamespace(), projectRef)
	if err != nil {
		log.FromContext(ctx).Error(err, "could not list accepted Project Tasks")
		return nil
	}
	var requests []reconcile.Request
	for i := range tasks {
		if currentTaskAcceptedCondition(&tasks[i]) != nil {
			requests = append(requests, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&tasks[i])})
		}
	}
	return requests
}

// acceptedTidepoolTasks wakes the accepted members of the changed Task's
// Tidepool. A winner's quorum reads every sibling's settled check and its
// reducer, which names the group.
func (r *TaskReconciler) acceptedTidepoolTasks(ctx context.Context, object client.Object) []reconcile.Request {
	task, ok := object.(*tidev1.Task)
	if !ok || task.Spec.ProjectRef == nil {
		return nil
	}
	group := task.Labels[owner.LabelTidepoolGroup]
	if group == "" && task.Spec.Tidepool != nil {
		group = task.Name
	}
	if group == "" {
		return nil
	}
	var members tidev1.TaskList
	if err := r.List(ctx, &members, client.InNamespace(task.Namespace), client.MatchingLabels{owner.LabelTidepoolGroup: group}); err != nil {
		log.FromContext(ctx).Error(err, "could not list Tidepool members")
		return nil
	}
	var requests []reconcile.Request
	for i := range members.Items {
		member := &members.Items[i]
		if member.UID != task.UID && member.Spec.ProjectRef != nil && *member.Spec.ProjectRef == *task.Spec.ProjectRef && currentTaskAcceptedCondition(member) != nil {
			requests = append(requests, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(member)})
		}
	}
	return requests
}
