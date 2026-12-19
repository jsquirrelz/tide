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
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

// An unsettled check or outcome receipt occupies Project verifier capacity
// until settlement acknowledges it. Releasing one wakes the Project's work
// held on VerifierCapacityFull instead of leaving it to the polling backstop.
// Wakeups carry no authority: admission recounts capacity under the Lease.
func newVerifierReleasedPredicate() predicate.Funcs {
	return predicate.Funcs{
		UpdateFunc: func(e event.UpdateEvent) bool {
			before, occupied := occupiedVerifierReceipt(e.ObjectOld)
			if !occupied {
				return false
			}
			after, still := occupiedVerifierReceipt(e.ObjectNew)
			return !still || after != before || e.ObjectOld.GetUID() != e.ObjectNew.GetUID()
		},
		CreateFunc: func(event.CreateEvent) bool { return false },
		DeleteFunc: func(e event.DeleteEvent) bool {
			_, occupied := occupiedVerifierReceipt(e.Object)
			return occupied
		},
		GenericFunc: func(event.GenericEvent) bool { return false },
	}
}

func occupiedVerifierReceipt(object client.Object) (string, bool) {
	switch scope := object.(type) {
	case *tidev1.Task:
		if e := scope.Status.StageCheckExecution; e != nil && !e.Settled {
			return e.ID, true
		}
	case *tidev1.Stage:
		if e := scope.Status.VerificationExecution; e != nil && !e.Settled {
			return e.ID, true
		}
	}
	return "", false
}

func verifierReleaseProject(object client.Object) (tidev1.ScopeRef, bool) {
	switch scope := object.(type) {
	case *tidev1.Task:
		if scope.Spec.ProjectRef != nil && scope.Spec.StageRef != nil {
			return *scope.Spec.ProjectRef, true
		}
	case *tidev1.Stage:
		return scope.Spec.ProjectRef, true
	}
	return tidev1.ScopeRef{}, false
}

// Tasks whose settled executor output awaits an unstarted independent check.
func (r *TaskReconciler) verifierWaitingTasks(ctx context.Context, released client.Object) []reconcile.Request {
	ref, ok := verifierReleaseProject(released)
	reader := r.Deps.CompletionReader
	if !ok || reader == nil {
		return nil
	}
	var project tidev1.Project
	if err := reader.Get(ctx, client.ObjectKey{Namespace: released.GetNamespace(), Name: ref.Name}, &project); err != nil {
		return nil
	}
	if ref != (tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}) {
		return nil
	}
	inventory, err := stageadmission.ReadProjectInventory(ctx, reader, &project)
	if err != nil {
		log.FromContext(ctx).V(1).Info("could not read Tasks awaiting verifier capacity", "released", released.GetName(), "error", err)
		return nil
	}
	var requests []reconcile.Request
	for i := range inventory.Tasks {
		task := &inventory.Tasks[i]
		if task.UID != released.GetUID() && task.DeletionTimestamp.IsZero() && stageTaskAwaitsCheck(task) {
			requests = append(requests, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(task)})
		}
	}
	return requests
}

func stageTaskAwaitsCheck(task *tidev1.Task) bool {
	subject := task.Status.StageExecution
	if subject == nil || subject.State != stageExecutionCompleted || !subject.Settled || subject.Output == nil {
		return false
	}
	e := task.Status.StageCheckExecution
	return e == nil || !e.Settled && e.DispatchStartedAt == nil
}

// Stages of the same Project whose independent outcome has not started.
func (r *StageReconciler) verifierWaitingStages(ctx context.Context, released client.Object) []reconcile.Request {
	ref, ok := verifierReleaseProject(released)
	if !ok || ref.UID == "" {
		return nil
	}
	var stages tidev1.StageList
	if err := r.List(ctx, &stages, client.InNamespace(released.GetNamespace()), client.MatchingFields{stageProjectUIDIndex: ref.UID}); err != nil {
		log.FromContext(ctx).Error(err, "could not list Stages awaiting verifier capacity")
		return nil
	}
	var requests []reconcile.Request
	for i := range stages.Items {
		scope := &stages.Items[i]
		if scope.UID == released.GetUID() || !scope.DeletionTimestamp.IsZero() || scope.Spec.ProjectRef != ref {
			continue
		}
		if e := scope.Status.VerificationExecution; e == nil || !e.Settled && e.DispatchStartedAt == nil {
			requests = append(requests, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(scope)})
		}
	}
	return requests
}
