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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

func (r *ProjectReconciler) reconcileStageProjectDeletion(ctx context.Context, project *tidev1.Project) (ctrl.Result, error) {
	if r.SettlementReader == nil {
		return ctrl.Result{}, fmt.Errorf("stage Project deletion requires authoritative reads")
	}
	if err := budget.FinishPendingUsage(ctx, r.Client, r.SettlementReader, project); err != nil {
		return ctrl.Result{}, err
	}
	children, err := r.stageProjectDeletionChildren(ctx, project)
	if err != nil {
		return ctrl.Result{}, err
	}
	for _, child := range children {
		if child.GetDeletionTimestamp().IsZero() {
			uid, version := child.GetUID(), child.GetResourceVersion()
			if err := r.Delete(ctx, child, client.Preconditions{UID: &uid, ResourceVersion: &version}); client.IgnoreNotFound(err) != nil {
				return ctrl.Result{}, err
			}
		}
	}
	if len(children) > 0 {
		return ctrl.Result{RequeueAfter: time.Second}, nil
	}
	var fresh tidev1.Project
	if err := r.SettlementReader.Get(ctx, client.ObjectKeyFromObject(project), &fresh); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if fresh.UID != project.UID || fresh.ResourceVersion != project.ResourceVersion || fresh.Status.Budget.PendingUsage != nil || fresh.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, fmt.Errorf("stage Project changed before cleanup completion")
	}
	patch := client.MergeFromWithOptions(fresh.DeepCopy(), client.MergeFromWithOptimisticLock{})
	controllerutil.RemoveFinalizer(&fresh, projectFinalizer)
	return ctrl.Result{}, r.Patch(ctx, &fresh, patch)
}

// Gather and validate both kinds before requesting any deletion. Tasks can
// outlive their Stage parents, so current graph membership is not a cleanup
// filter. Their finalizers retain the Project tally until settlement finishes.
func (r *ProjectReconciler) stageProjectDeletionChildren(ctx context.Context, project *tidev1.Project) ([]client.Object, error) {
	var scopes tidev1.StageList
	if err := r.SettlementReader.List(ctx, &scopes, client.InNamespace(project.Namespace), client.Limit(4097)); err != nil {
		return nil, err
	}
	if len(scopes.Items) > 4096 || scopes.Continue != "" {
		return nil, fmt.Errorf("stage Project deletion scan exceeds bound")
	}
	var tasks tidev1.TaskList
	if err := r.SettlementReader.List(ctx, &tasks, client.InNamespace(project.Namespace), client.Limit(4097)); err != nil {
		return nil, err
	}
	if len(tasks.Items) > 4096 || tasks.Continue != "" {
		return nil, fmt.Errorf("stage Project Task deletion scan exceeds bound")
	}
	var children []client.Object
	for i := range scopes.Items {
		scope := &scopes.Items[i]
		if scope.Spec.ProjectRef.UID != string(project.UID) {
			continue
		}
		if scope.Spec.ProjectRef.Name != project.Name || scope.Spec.ProjectRef.Kind != "Project" {
			return nil, fmt.Errorf("stage Project deletion found inconsistent ownership")
		}
		children = append(children, scope)
	}
	for i := range tasks.Items {
		task := &tasks.Items[i]
		ref := task.Spec.ProjectRef
		if ref == nil || ref.UID != string(project.UID) {
			continue
		}
		if ref.Name != project.Name || ref.Kind != "Project" || task.Spec.StageRef == nil || task.Spec.PlanRef != "" {
			return nil, fmt.Errorf("stage Project deletion found inconsistent Task ownership")
		}
		if e := task.Status.StageExecution; e != nil && e.Reservation != nil && !e.Settled && !controllerutil.ContainsFinalizer(task, budget.StageTaskAccountingFinalizer) {
			return nil, fmt.Errorf("stage Project deletion found unprotected Task accounting")
		}
		if e := task.Status.StageCheckExecution; e != nil && e.Reservation != nil && !controllerutil.ContainsFinalizer(task, budget.StageTaskAccountingFinalizer) {
			return nil, fmt.Errorf("stage Project deletion found unprotected Task check accounting")
		}
		children = append(children, task)
	}
	return children, nil
}
