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

package stage

import (
	"context"
	"fmt"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// NewTaskExecution binds an executor identity to a previously retained snapshot.
// It grants no execution authority and performs no API or Job writes.
func NewTaskExecution(task *tidev1.Task, input tidev1.StageArtifactRef, attempt int32, requestedAt metav1.Time) (*tidev1.StageTaskExecution, error) {
	if task == nil || task.UID == "" || task.Spec.ProjectRef == nil || task.Spec.StageRef == nil || task.Spec.PlanRef != "" {
		return nil, fmt.Errorf("task executor requires observed Stage membership")
	}
	id, err := taskExecutionID(task, input, attempt)
	if err != nil {
		return nil, err
	}
	next := &tidev1.StageTaskExecution{ID: id, OwnerUID: string(task.UID), Parent: *task.Spec.StageRef, Input: input, Attempt: attempt, JobName: id, State: plannerRequested, RequestedAt: metav1.NewTime(requestedAt.Time.UTC().Truncate(time.Second))}
	if err := validateTaskExecution(task, next); err != nil {
		return nil, err
	}
	return next, nil
}

// TaskExecutionStore persists only the bounded current executor attempt. Check
// owns artifact/Job provenance, all admission gates, Project serialization and
// accounting acknowledgement. A missing Job never authorizes a replacement.
type TaskExecutionStore struct {
	// Repository is required before replacing an existing attempt.
	Repository *gogit.Repository
	Reader     client.Reader
	Status     client.SubResourceWriter
	Check      func(context.Context, *tidev1.Task, *tidev1.StageTaskExecution) error
	// Commit makes the status update the caller's commit point: Write returns
	// the update response with no readback or Check after it, so a caller that
	// creates a Job next has nothing fallible between its receipt and Create.
	Commit bool
	// CommitClock finalizes a new suspended Job credential after all the
	// expensive guards. It cannot run for recovery or move an existing clock.
	CommitClock func() (time.Time, error)
}

func (s TaskExecutionStore) Write(ctx context.Context, expected *tidev1.Task, next *tidev1.StageTaskExecution) (*tidev1.Task, error) {
	if s.Reader == nil || s.Status == nil || s.Check == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" {
		return nil, fmt.Errorf("task executor requires authoritative storage and checks")
	}
	if err := validateTaskExecution(expected, next); err != nil {
		return nil, err
	}
	next = next.DeepCopy()
	normalizeTaskExecutionTimes(next)
	current, err := s.read(ctx, expected)
	if err != nil {
		return nil, err
	}
	if err := s.Check(ctx, current.DeepCopy(), next.DeepCopy()); err != nil {
		return nil, err
	}
	if apiequality.Semantic.DeepEqual(current.Status.StageExecution, next) {
		return current, nil
	}
	if current.ResourceVersion != expected.ResourceVersion {
		return nil, fmt.Errorf("task changed before execution update")
	}
	if err := validateTaskTransition(current.Status.StageExecution, next); err != nil {
		return nil, err
	}
	if err := s.checkReplacementArchive(ctx, current, next); err != nil {
		return nil, err
	}
	fresh, err := s.read(ctx, current)
	if err != nil {
		return nil, err
	}
	if fresh.ResourceVersion != current.ResourceVersion {
		return nil, ObservationChanged("task changed during execution validation")
	}
	if err := s.Check(ctx, fresh.DeepCopy(), next.DeepCopy()); err != nil {
		return nil, err
	}
	if err := s.checkReplacementArchive(ctx, fresh, next); err != nil {
		return nil, err
	}
	if err := s.finishTransport(fresh, next); err != nil {
		return nil, err
	}
	fresh.Status.StageExecution = next
	if err := updateExecution(ctx, s.Status, fresh, s.Commit); err != nil {
		return nil, err
	}
	if s.Commit {
		return committedExecution(fresh, fresh.Status.StageExecution, next)
	}
	observed, err := s.read(ctx, fresh)
	if err != nil {
		return nil, err
	}
	if !apiequality.Semantic.DeepEqual(observed.Status.StageExecution, next) {
		return nil, fmt.Errorf("task execution readback mismatch")
	}
	if err := s.Check(ctx, observed.DeepCopy(), next.DeepCopy()); err != nil {
		return nil, err
	}
	return observed, nil
}

func (s TaskExecutionStore) read(ctx context.Context, expected *tidev1.Task) (*tidev1.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var current tidev1.Task
	if err := s.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return nil, err
	}
	if current.UID != expected.UID || current.ResourceVersion == "" || !current.DeletionTimestamp.IsZero() || current.Spec.PlanRef != "" || !apiequality.Semantic.DeepEqual(current.Spec.ProjectRef, expected.Spec.ProjectRef) || !apiequality.Semantic.DeepEqual(current.Spec.StageRef, expected.Spec.StageRef) {
		return nil, fmt.Errorf("task execution owner changed")
	}
	return &current, nil
}

func validateTaskTransition(old, next *tidev1.StageTaskExecution) error {
	if old != nil && old.ID == next.ID {
		if old.SettledCostCents != nil && (next.SettledCostCents == nil || *old.SettledCostCents != *next.SettledCostCents) {
			return fmt.Errorf("settled Task attempt cost changed")
		}
		if old.ActivationExpired != next.ActivationExpired && (old.State != plannerRunning || old.JobUID == "" || old.JobUID != next.JobUID) {
			return fmt.Errorf("task activation expiry requires the original running receipt")
		}
	}
	return validatePlannerTransition(taskExecutionReceipt(old), taskExecutionReceipt(next))
}

// TaskActivationWindow is the original dispatch-to-activation allowance.
// A replacement never extends the old Job's authority.
const TaskActivationWindow = 5 * time.Minute

func validateTaskExecution(task *tidev1.Task, next *tidev1.StageTaskExecution) error {
	if task.Spec.ProjectRef == nil || task.Spec.ProjectRef.Kind != kindProject || task.Spec.ProjectRef.UID == "" || task.Spec.StageRef == nil || task.Spec.PlanRef != "" || next == nil || next.Parent != *task.Spec.StageRef {
		return fmt.Errorf("task execution membership changed")
	}
	id, err := taskExecutionID(task, next.Input, next.Attempt)
	if err != nil {
		return err
	}
	if next.ID != id || next.JobName != id {
		return fmt.Errorf("task execution identity does not match retained input")
	}
	if next.Input.Path != taskInputPath || next.Input.ExecutionID != "" {
		return fmt.Errorf("task execution requires retained Task input")
	}
	if next.State == plannerRunning && (next.Reservation == nil || next.DispatchStartedAt == nil) {
		return fmt.Errorf("running Task execution requires dispatch and reservation receipts")
	}
	if next.ActivationExpired && (next.State != plannerUnknown || next.Output != nil || next.JobUID == "" ||
		next.DispatchStartedAt == nil || next.FinishedAt == nil ||
		next.FinishedAt.Time.Before(next.DispatchStartedAt.Add(TaskActivationWindow))) {
		return fmt.Errorf("task activation expiry lacks a bound expired attempt")
	}
	if next.SettledCostCents != nil && (!next.Settled || *next.SettledCostCents < 0) {
		return fmt.Errorf("task charged cost requires nonnegative settlement acknowledgement")
	}
	owner := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{UID: task.UID}, Spec: tidev1.StageSpec{ProjectRef: *task.Spec.ProjectRef}}
	return validatePlannerExecution(owner, taskExecutionReceipt(next))
}

// Both roles share receipt and monotonic-transition rules. This projection is
// in-memory validation only; it does not create a Stage or legacy Plan owner.
func taskExecutionReceipt(e *tidev1.StageTaskExecution) *tidev1.StagePlannerExecution {
	if e == nil {
		return nil
	}
	return &tidev1.StagePlannerExecution{ID: e.ID, OwnerUID: e.OwnerUID, TargetRevision: e.Parent.Revision, Input: e.Input, Attempt: e.Attempt, JobName: e.JobName, JobUID: e.JobUID, State: e.State, RequestedAt: e.RequestedAt, Reservation: e.Reservation, DispatchStartedAt: e.DispatchStartedAt, FinishedAt: e.FinishedAt, Output: e.Output, Settled: e.Settled}
}

func normalizeTaskExecutionTimes(e *tidev1.StageTaskExecution) {
	e.RequestedAt = metav1.NewTime(e.RequestedAt.Time.UTC().Truncate(time.Second))
	if e.Reservation != nil {
		e.Reservation.ReservedAt = metav1.NewTime(e.Reservation.ReservedAt.Time.UTC().Truncate(time.Second))
	}
	for _, value := range []*metav1.Time{e.DispatchStartedAt, e.FinishedAt} {
		if value != nil {
			*value = metav1.NewTime(value.Time.UTC().Truncate(time.Second))
		}
	}
}

func taskExecutionID(task *tidev1.Task, input tidev1.StageArtifactRef, attempt int32) (string, error) {
	digest, err := contentDigest(struct {
		ProjectUID string                  `json:"projectUID"`
		TaskUID    string                  `json:"taskUID"`
		Parent     tidev1.TaskStageRef     `json:"parent"`
		Input      tidev1.StageArtifactRef `json:"input"`
		Attempt    int32                   `json:"attempt"`
	}{task.Spec.ProjectRef.UID, string(task.UID), *task.Spec.StageRef, input, attempt})
	if err != nil {
		return "", err
	}
	return "tide-stage-task-" + digest[:40], nil
}

// A settled flag alone cannot authorize discarding the only charged receipt.
func (s TaskExecutionStore) checkReplacementArchive(ctx context.Context, current *tidev1.Task, next *tidev1.StageTaskExecution) error {
	old := current.Status.StageExecution
	if old == nil || old.ID == next.ID {
		return nil
	}
	if current.Status.StageCheckExecution != nil {
		if s.Repository == nil {
			return fmt.Errorf("task replacement requires retained independent check settlement")
		}
		check := current.Status.StageCheckExecution
		_, record, err := ReadTaskCheckSettlement(ctx, s.Repository, current.Namespace, *current.Spec.ProjectRef, tidev1.ScopeRef{Kind: kindTask, Name: current.Name, UID: string(current.UID)}, check.ID)
		if err != nil {
			return err
		}
		if !apiequality.Semantic.DeepEqual(&record.Execution, check) {
			return fmt.Errorf("task replacement independent check differs from retained settlement")
		}
	}
	if s.Repository == nil {
		return fmt.Errorf("task replacement requires retained settlement repository")
	}
	_, record, err := ReadTaskSettlement(ctx, s.Repository, current.Namespace, *current.Spec.ProjectRef, tidev1.ScopeRef{Kind: kindTask, Name: current.Name, UID: string(current.UID)}, old.ID)
	if err != nil {
		return err
	}
	if !apiequality.Semantic.DeepEqual(&record.Execution, old) {
		return fmt.Errorf("task replacement predecessor differs from retained settlement")
	}
	return nil
}

func (s TaskExecutionStore) finishTransport(fresh *tidev1.Task, next *tidev1.StageTaskExecution) error {
	if s.CommitClock != nil {
		prior := fresh.Status.StageExecution
		if !s.Commit || prior == nil || next.ID != prior.ID || prior.DispatchStartedAt != nil || next.DispatchStartedAt == nil || next.State != plannerRequested || next.JobUID != "" {
			return fmt.Errorf("only first creation may finalize the activation clock")
		}
		stamp, err := s.CommitClock()
		if err != nil {
			return err
		}
		if stamp.Before(next.DispatchStartedAt.Time) {
			return fmt.Errorf("activation clock moved backwards")
		}
		next.DispatchStartedAt = new(metav1.NewTime(stamp.UTC().Truncate(time.Second)))
	}
	if prior := fresh.Status.StageExecution; prior != nil && prior.ID != next.ID && prior.ActivationExpired {
		meta.SetStatusCondition(&fresh.Status.Conditions, metav1.Condition{Type: "TaskTransportReplaced", Status: metav1.ConditionTrue, Reason: "Unstarted", Message: prior.ID, ObservedGeneration: fresh.Generation})
	}
	return nil
}
