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
	"slices"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/util/uuid"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const stageTaskCheckHistoryLimit = 4096

func (r *TaskReconciler) stopDeletedStageTaskCheckHistoryWork(ctx context.Context, task *tidev1.Task, lease *stageadmission.AdmissionLease) error {
	if !stageTaskNeedsCheckHistoryCleanup(task) {
		return nil
	}
	project, err := r.stageTaskCompletionProject(ctx, task)
	if err != nil {
		return err
	}
	return r.stopStageTaskCheckHistoryWork(ctx, task, project, lease)
}

func stageTaskNeedsCheckHistoryCleanup(task *tidev1.Task) bool {
	return task.Status.StageCheckExecution != nil && task.Status.StageCheckExecution.Attempt > 1 ||
		task.Status.StageExecution != nil && task.Status.StageExecution.Attempt > 1
}

// A replacement receipt grants no authority over its predecessor. Cleanup uses
// immutable acknowledged history and the original Project Lease, even when new
// dispatch is disabled or the original parent no longer exists.
func (r *TaskReconciler) reconcileStageTaskCheckHistoryCleanup(ctx context.Context, task *tidev1.Task) (bool, ctrl.Result, error) {
	if !stageTaskNeedsCheckHistoryCleanup(task) {
		return false, ctrl.Result{}, nil
	}
	result := ctrl.Result{RequeueAfter: time.Second}
	if r.Deps.CompletionReader == nil || r.Client == nil {
		return true, result, fmt.Errorf("historical Task check cleanup requires authoritative dependencies")
	}
	if r.stageTaskCheckHistoryFinished(ctx, task) {
		return false, ctrl.Result{}, nil
	}
	project, err := r.stageTaskCompletionProject(ctx, task)
	if err != nil {
		return true, result, err
	}
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.Deps.CompletionReader, Writer: r.Client, Site: "task-check-history-cleanup"}).AcquireForCleanup(ctx, project, string(uuid.NewUUID()))
	if errors.Is(err, stageadmission.ErrAdmissionLeaseBusy) {
		return true, result, nil
	}
	if err != nil {
		return true, result, err
	}
	err = lease.Run(ctx, func(ctx context.Context) error {
		return r.stopStageTaskCheckHistoryWork(ctx, task, project, lease)
	})
	if errors.Is(err, errStageTaskCheckExecutionActive) {
		return true, result, nil
	}
	return err != nil, result, err
}

// stageTaskCheckHistoryFinished reports a complete history without work that could
// still run. Every pass of a repaired Task asks this, long after its acceptance, so
// the answer must not cost the Project's Lease, for which all of its other work
// waits. A settled attempt never changes and a replaced one gets no successor, so
// reading them needs no Lease. Whatever is unclear is left to the leased cleanup.
func (r *TaskReconciler) stageTaskCheckHistoryFinished(ctx context.Context, task *tidev1.Task) bool {
	if task.Spec.ProjectRef == nil || task.Spec.StageRef == nil {
		return false
	}
	repo, err := openStageRepository(r.StageWorkspaceRoot, task.Spec.ProjectRef.UID)
	if err != nil {
		return false
	}
	owner := tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}
	inventory, err := stageadmission.ReadTaskCheckSettlementInventoryForTask(ctx, repo, task.Namespace, *task.Spec.ProjectRef, owner, stageTaskCheckHistoryLimit)
	if err != nil {
		return false
	}
	records := inventory.Settlements()
	return checkStageTaskCheckHistoryContinuity(task, records) == nil &&
		!slices.ContainsFunc(records, func(record stageadmission.TaskCheckSettlement) bool { return stoppedWithoutResult(task, record) })
}

// stoppedWithoutResult reports a replaced check whose Job may have outlived it. The
// current check has its own recovery.
func stoppedWithoutResult(task *tidev1.Task, record stageadmission.TaskCheckSettlement) bool {
	current := task.Status.StageExecution != nil && record.Execution.ExecutorID == task.Status.StageExecution.ID &&
		task.Status.StageCheckExecution != nil && record.Execution.ID == task.Status.StageCheckExecution.ID
	return record.Execution.State == stageExecutionUnknown && !current
}

func (r *TaskReconciler) stopStageTaskCheckHistoryWork(ctx context.Context, task *tidev1.Task, project *tidev1.Project, lease *stageadmission.AdmissionLease) error {
	if !stageTaskNeedsCheckHistoryCleanup(task) {
		return nil
	}
	if lease == nil || task.Spec.ProjectRef == nil || task.Spec.StageRef == nil || !slices.Contains(task.Finalizers, budget.StageTaskAccountingFinalizer) {
		return fmt.Errorf("historical Task check cleanup requires protected original ownership")
	}
	if err := lease.CheckProject(ctx, project); err != nil {
		return err
	}
	repo, err := openStageRepository(r.StageWorkspaceRoot, task.Spec.ProjectRef.UID)
	if err != nil {
		return err
	}
	owner := tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}
	inventory, err := stageadmission.ReadTaskCheckSettlementInventoryForTask(ctx, repo, task.Namespace, *task.Spec.ProjectRef, owner, stageTaskCheckHistoryLimit)
	if err != nil {
		return err
	}
	records := inventory.Settlements()
	if err := checkStageTaskCheckHistoryContinuity(task, records); err != nil {
		return err
	}
	for _, record := range records {
		if !stoppedWithoutResult(task, record) {
			continue
		}
		identity := func(ctx context.Context, _ *tidev1.Task) (*tidev1.Task, error) {
			return r.stageTaskArchivedCheckIdentity(ctx, repo, task, record, inventory)
		}
		original, err := identity(ctx, task)
		if err != nil {
			return err
		}
		work, err := r.stageTaskCheckAccountingWorkWithIdentity(ctx, original, identity)
		if err != nil {
			return err
		}
		if err := r.deleteStageTaskCheckWorkWithIdentity(ctx, original, func(ctx context.Context) error { return lease.CheckProject(ctx, project) }, identity, work); err != nil {
			return err
		}
	}
	if err := inventory.Check(ctx, repo); err != nil {
		return err
	}
	if err := r.fenceStageTaskCheckHistoryOwner(ctx, task); err != nil {
		return err
	}
	return lease.CheckProject(ctx, project)
}

// A missing predecessor is not evidence that there is no historical work.
// Check attempts are sequential for the Task, including executor replacements;
// duplicate or missing slots
// hold progression rather than silently discarding the replaced receipt.
func checkStageTaskCheckHistoryContinuity(task *tidev1.Task, records []stageadmission.TaskCheckSettlement) error {
	e := task.Status.StageCheckExecution
	if e == nil {
		return nil
	}
	if e.Attempt > stageTaskCheckHistoryLimit+1 {
		return fmt.Errorf("task check history exceeds cleanup bound")
	}
	seen := make(map[int32]bool)
	currentRetained := false
	for _, record := range records {
		old := record.Execution
		if task.Spec.StageRef == nil || old.Parent != *task.Spec.StageRef {
			return fmt.Errorf("task check history membership changed")
		}
		if old.ID == e.ID {
			currentRetained = reflect.DeepEqual(&old, e)
			continue
		}
		if old.Attempt >= e.Attempt || seen[old.Attempt] || old.ExecutorID == e.ExecutorID && (old.ExecutorJobUID != e.ExecutorJobUID || old.ExecutorInput != e.ExecutorInput) {
			return fmt.Errorf("task check history has conflicting attempt identity")
		}
		seen[old.Attempt] = true
	}
	if task.Status.StageExecution != nil && e.ExecutorID != task.Status.StageExecution.ID && !currentRetained {
		return fmt.Errorf("task check history lacks the retained previous executor check")
	}
	if len(seen) != int(e.Attempt-1) {
		return fmt.Errorf("task check history lacks a retained predecessor")
	}
	return nil
}

func (r *TaskReconciler) fenceStageTaskCheckHistoryOwner(ctx context.Context, expected *tidev1.Task) error {
	var current tidev1.Task
	if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return err
	}
	if err := stageadmission.FenceVersion("task changed during historical check cleanup", expected, &current, reflect.DeepEqual(current.Spec.ProjectRef, expected.Spec.ProjectRef) && reflect.DeepEqual(current.Spec.StageRef, expected.Spec.StageRef) && slices.Contains(current.Finalizers, budget.StageTaskAccountingFinalizer)); err != nil {
		return err
	}
	return nil
}

// This detached original snapshot is cleanup-only. It is never published into
// current status or passed to admission, activation, output or settlement writers.
func (r *TaskReconciler) stageTaskArchivedCheckIdentity(ctx context.Context, repo *gogit.Repository, current *tidev1.Task, record stageadmission.TaskCheckSettlement, inventory *stageadmission.TaskCheckSettlementInventory) (*tidev1.Task, error) {
	if err := r.fenceStageTaskCheckHistoryOwner(ctx, current); err != nil {
		return nil, err
	}
	if err := inventory.Check(ctx, repo); err != nil {
		return nil, err
	}
	if record.Namespace != current.Namespace || record.Task != (tidev1.ScopeRef{Kind: "Task", Name: current.Name, UID: string(current.UID)}) || record.Project != *current.Spec.ProjectRef || record.Execution.Parent != *current.Spec.StageRef || record.Execution.State != stageExecutionUnknown || record.Execution.DispatchStartedAt == nil {
		return nil, fmt.Errorf("historical Task check cleanup identity changed")
	}
	_, retained, err := stageadmission.ReadTaskCheckSettlement(ctx, repo, record.Namespace, record.Project, record.Task, record.Execution.ID)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(*retained, record) {
		return nil, fmt.Errorf("historical Task check archive changed")
	}
	input, err := stageadmission.ReadTaskCheckInputArtifact(ctx, repo, record.Task, record.Execution.Input)
	if err != nil {
		return nil, err
	}
	original := current.DeepCopy()
	original.Status.StageCheckExecution = record.Execution.DeepCopy()
	original.Status.StageExecution = input.Executor.DeepCopy()
	if _, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, original); err != nil {
		return nil, err
	}
	if err := r.fenceStageTaskCheckHistoryOwner(ctx, current); err != nil {
		return nil, err
	}
	return original, inventory.Check(ctx, repo)
}
