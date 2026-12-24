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
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Stage bootstrap shares init/clone operations, but never executes legacy graph,
// verification, completion, boundary push or planner paths. Workspace readiness
// alone does not admit roots, approve work, dispatch Tasks or mark a Project done.
func (r *ProjectReconciler) reconcileStageWorkspace(ctx context.Context, project *tidev1.Project) (ctrl.Result, error) {
	if project.Status.Phase == tidev1.LevelPhaseVerifyHalted {
		return recoverLevelVerifyHalt(ctx, r.Client, project, &project.Status.LoopStatus)
	}
	if held, result := checkDispatchHolds(ctx, project, "project", project.Name); held {
		return result, nil
	}
	if checkRescopeHold(project) {
		return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
	}
	result, err := r.handleBudgetGate(ctx, project, time.Now())
	if err != nil || project.Status.Phase == tidev1.PhaseBudgetExceeded {
		return result, err
	}
	if project.Spec.Git == nil || project.Spec.Git.RepoURL == "" {
		return r.stageWorkspaceCondition(ctx, project, false, "RepositoryNotConfigured", "Configure a repository before Stage bootstrap")
	}
	if project.Status.Git.CloneComplete && project.Status.Git.BranchName == "" {
		return r.stageWorkspaceCondition(ctx, project, false, "WorkspaceStateInvalid", "Completed clone has no recorded run branch")
	}
	var pvc corev1.PersistentVolumeClaim
	if err := r.Get(ctx, client.ObjectKey{Namespace: project.Namespace, Name: r.sharedPVCName()}, &pvc); err != nil {
		if !apierrors.IsNotFound(err) {
			return ctrl.Result{}, err
		}
		return r.stageWorkspaceCondition(ctx, project, false, "WaitingForPVC", "Workspace PVC is not available")
	}
	if pvc.Status.Phase != corev1.ClaimBound {
		return r.stageWorkspaceCondition(ctx, project, false, "WaitingForPVC", "Workspace PVC is not bound")
	}
	if project.Status.Git.BranchName == "" {
		var init batchv1.Job
		err := r.Get(ctx, client.ObjectKey{Namespace: project.Namespace, Name: fmt.Sprintf("tide-init-%s", project.UID)}, &init)
		if apierrors.IsNotFound(err) {
			if err := r.ensureInitJob(ctx, project, r.sharedPVCName()); err != nil {
				return ctrl.Result{}, err
			}
			return r.stageWorkspaceCondition(ctx, project, false, "Initializing", "Workspace initialization is pending")
		}
		if err != nil {
			return ctrl.Result{}, err
		}
		if !metav1.IsControlledBy(&init, project) {
			return ctrl.Result{}, fmt.Errorf("stage init Job ownership mismatch")
		}
		if isJobFailed(&init) {
			return r.stageWorkspaceCondition(ctx, project, false, "InitializationFailed", "Workspace initialization failed; inspect the init Job")
		}
		if !isJobSucceeded(&init) {
			return r.stageWorkspaceCondition(ctx, project, false, "Initializing", "Workspace initialization is pending")
		}
	}
	if stopped, result, err := r.reconcileProjectWorkspace(ctx, project); stopped || err != nil {
		return result, err
	}
	if !project.Status.Git.CloneComplete {
		return r.stageWorkspaceCondition(ctx, project, false, "Cloning", "Repository clone is pending")
	}
	if project.Status.Git.BaseSHA == "" {
		return r.stageWorkspaceCondition(ctx, project, false, "WorkspaceProvenanceUnavailable", "Clone completed without recorded base commit")
	}
	result, err = r.stageWorkspaceCondition(ctx, project, true, "WorkspaceInitialized", "Repository workspace is ready for Stage root admission")
	if err != nil || r.StageWorkspaceRoot == "" {
		return result, err
	}
	return r.reconcileStageRootIntent(ctx, project)
}

func (r *ProjectReconciler) stageWorkspaceCondition(ctx context.Context, project *tidev1.Project, ready bool, reason, message string) (ctrl.Result, error) {
	status := metav1.ConditionFalse
	if ready {
		status = metav1.ConditionTrue
	}
	original := project.DeepCopy()
	if meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{Type: "WorkspaceReady", Status: status, Reason: reason, Message: message, ObservedGeneration: project.Generation}) {
		patch := client.MergeFromWithOptions(original, client.MergeFromWithOptimisticLock{})
		if err := r.Status().Patch(ctx, project, patch); err != nil {
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
}
