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
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

// Notifications carry no admission authority. Reconciliation still validates
// accepted evidence, containing revisions and every hold under the Project Lease.
func (r *TaskReconciler) nativeTaskDependents(ctx context.Context, changed *tidev1.Task) []reconcile.Request {
	if changed.Spec.ProjectRef == nil {
		return nil
	}
	return r.nativeScopeTaskDependents(ctx, changed.Namespace, *changed.Spec.ProjectRef, tidev1.ScopeRef{Kind: "Task", Name: changed.Name, UID: string(changed.UID)})
}

// Dependents are matched in the informer cache: each status write in the
// Project notifies this mapper, so an API read here multiplies with the write
// rate.
func (r *TaskReconciler) nativeScopeTaskDependents(ctx context.Context, namespace string, projectRef tidev1.ScopeRef, changed tidev1.ScopeRef) []reconcile.Request {
	if changed.UID == "" || projectRef.Kind != "Project" || projectRef.UID == "" {
		return nil
	}
	tasks, err := r.projectTasks(ctx, namespace, projectRef)
	if err != nil {
		log.FromContext(ctx).V(1).Info("could not list Stage Task dependents", "scope", changed.Name, "kind", changed.Kind, "error", err)
		return nil
	}
	stages := map[string]*tidev1.Stage{}
	stage := func(ref tidev1.ScopeRef) *tidev1.Stage {
		scope, seen := stages[ref.UID]
		if !seen {
			var current tidev1.Stage
			if r.Get(ctx, client.ObjectKey{Namespace: namespace, Name: ref.Name}, &current) == nil && string(current.UID) == ref.UID && current.Spec.ProjectRef == projectRef {
				scope = &current
			}
			stages[ref.UID] = scope
		}
		return scope
	}
	var requests []reconcile.Request
	for i := range tasks {
		task := &tasks[i]
		if string(task.UID) == changed.UID {
			continue
		}
		if nativeTaskDependsOn(task, changed, stage) {
			requests = append(requests, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(task)})
		}
	}
	return requests
}

// nativeTaskDependsOn reports whether task, or a Stage containing it, waits on
// changed, or changed contains it. stage resolves a containing Stage
// reference, or nil when none matches it.
func nativeTaskDependsOn(task *tidev1.Task, changed tidev1.ScopeRef, stage func(tidev1.ScopeRef) *tidev1.Stage) bool {
	if nativeTaskDependencyMatches(task.Spec.ExecutionDependencies, changed) {
		return true
	}
	if task.Spec.StageRef == nil {
		return false
	}
	ref := tidev1.ScopeRef{Kind: stageAccountingKind, Name: task.Spec.StageRef.Name, UID: task.Spec.StageRef.UID}
	seen := make(map[string]bool)
	for ref.Kind == stageAccountingKind {
		if ref == changed {
			return true
		}
		scope := stage(ref)
		if scope == nil || scope.Name != ref.Name || seen[ref.UID] {
			return false
		}
		seen[ref.UID] = true
		if nativeTaskDependencyMatches(scope.Spec.ExecutionDependencies, changed) {
			return true
		}
		ref = scope.Spec.ParentRef
	}
	return false
}

func nativeTaskDependencyMatches(dependencies []tidev1.StagePrerequisite, changed tidev1.ScopeRef) bool {
	for _, dependency := range dependencies {
		if dependency.Evidence == "accepted" && dependency.Target == changed {
			// A revision change must also wake the dependent to expose its stale
			// binding. The admission path, rather than this notification, checks it.
			return true
		}
	}
	return false
}

// stageEvidenceDependents wakes the Stages that wait on a changed Stage or
// Task: a Stage's parent, whose outcome waits for its child Stages, and every
// Stage of the same Project whose planning prerequisites or execution
// dependencies name the changed scope by UID. It maps from the event and the
// informer cache: each status write in the Project notifies it twice, so an
// API read here multiplies with the write rate. Notifications carry no
// authority; reconciliation still verifies evidence under the Project Lease.
func (r *StageReconciler) stageEvidenceDependents(ctx context.Context, object client.Object) []reconcile.Request {
	var projectRef, changed tidev1.ScopeRef
	var parent *tidev1.ScopeRef
	switch scope := object.(type) {
	case *tidev1.Stage:
		projectRef, changed = scope.Spec.ProjectRef, tidev1.ScopeRef{Kind: stageAccountingKind, Name: scope.Name, UID: string(scope.UID)}
		if scope.Spec.ParentRef.Kind == stageAccountingKind {
			parent = &scope.Spec.ParentRef
		}
	case *tidev1.Task:
		if scope.Spec.ProjectRef == nil || scope.Spec.StageRef == nil {
			return nil
		}
		projectRef, changed = *scope.Spec.ProjectRef, tidev1.ScopeRef{Kind: "Task", Name: scope.Name, UID: string(scope.UID)}
	default:
		return nil
	}
	if changed.UID == "" || projectRef.Kind != "Project" || projectRef.UID == "" {
		return nil
	}
	var requests []reconcile.Request
	if parent != nil && parent.UID != changed.UID {
		requests = append(requests, reconcile.Request{NamespacedName: client.ObjectKey{Namespace: object.GetNamespace(), Name: parent.Name}})
	}
	var dependents tidev1.StageList
	if err := r.List(ctx, &dependents, client.InNamespace(object.GetNamespace()), client.MatchingFields{stageDependencyUIDIndex: changed.UID}); err != nil {
		log.FromContext(ctx).V(1).Info("could not list Stage dependents", "scope", changed.Name, "kind", changed.Kind, "error", err)
		return requests
	}
	for i := range dependents.Items {
		scope := &dependents.Items[i]
		if string(scope.UID) == changed.UID || scope.Spec.ProjectRef != projectRef || !scope.DeletionTimestamp.IsZero() || parent != nil && scope.Name == parent.Name {
			continue
		}
		if stagePrerequisiteNames(scope.Spec.PlanningPrerequisites, changed) || stagePrerequisiteNames(scope.Spec.ExecutionDependencies, changed) {
			requests = append(requests, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(scope)})
		}
	}
	return requests
}

// stagePrerequisiteNames reports whether any prerequisite, of any evidence
// kind, targets the exact scope.
func stagePrerequisiteNames(prerequisites []tidev1.StagePrerequisite, changed tidev1.ScopeRef) bool {
	for _, prerequisite := range prerequisites {
		if prerequisite.Target == changed {
			return true
		}
	}
	return false
}

func newNativeTaskEvidenceChangedPredicate() predicate.Funcs {
	return predicate.Funcs{
		UpdateFunc: func(e event.UpdateEvent) bool {
			before, beforeOK := e.ObjectOld.(*tidev1.Task)
			after, afterOK := e.ObjectNew.(*tidev1.Task)
			return beforeOK && afterOK && (before.UID != after.UID || nativeTaskEvidenceChanged(before, after) || !reflect.DeepEqual(before.DeletionTimestamp, after.DeletionTimestamp))
		},
		CreateFunc:  func(event.CreateEvent) bool { return true },
		DeleteFunc:  func(event.DeleteEvent) bool { return true },
		GenericFunc: func(event.GenericEvent) bool { return false },
	}
}

func newNativeStageEvidenceChangedPredicate() predicate.Funcs {
	return predicate.Funcs{
		UpdateFunc: func(e event.UpdateEvent) bool {
			before, beforeOK := e.ObjectOld.(*tidev1.Stage)
			after, afterOK := e.ObjectNew.(*tidev1.Stage)
			if !beforeOK || !afterOK {
				return false
			}
			before, after = stageWakeView(before), stageWakeView(after)
			return before.UID != after.UID ||
				!reflect.DeepEqual(before.Spec, after.Spec) ||
				!reflect.DeepEqual(before.Status, after.Status) ||
				!reflect.DeepEqual(before.DeletionTimestamp, after.DeletionTimestamp) ||
				!reflect.DeepEqual(before.Finalizers, after.Finalizers) ||
				!reflect.DeepEqual(before.OwnerReferences, after.OwnerReferences) ||
				!reflect.DeepEqual(before.Labels, after.Labels) ||
				!reflect.DeepEqual(before.Annotations, after.Annotations)
		},
		CreateFunc:  func(event.CreateEvent) bool { return true },
		DeleteFunc:  func(event.DeleteEvent) bool { return true },
		GenericFunc: func(event.GenericEvent) bool { return false },
	}
}

func nativeTaskEvidenceChanged(before, after *tidev1.Task) bool {
	if before.Spec.StageRef == nil && after.Spec.StageRef == nil {
		return false
	}
	return !reflect.DeepEqual(before.Spec.ProjectRef, after.Spec.ProjectRef) ||
		!reflect.DeepEqual(before.Spec.StageRef, after.Spec.StageRef) ||
		!reflect.DeepEqual(before.Spec.ExecutionDependencies, after.Spec.ExecutionDependencies) ||
		!reflect.DeepEqual(before.Status.StageExecution, after.Status.StageExecution) ||
		!reflect.DeepEqual(before.Status.StageCheckExecution, after.Status.StageCheckExecution) ||
		!reflect.DeepEqual(meta.FindStatusCondition(before.Status.Conditions, "StageReady"), meta.FindStatusCondition(after.Status.Conditions, "StageReady"))
}
