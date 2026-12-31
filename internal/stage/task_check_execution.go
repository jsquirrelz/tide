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

// NewTaskCheckExecution creates an unreserved identity from retained check input
// and a completed executor subject. It grants no Job or accounting authority.
func NewTaskCheckExecution(task *tidev1.Task, input tidev1.StageArtifactRef, attempt int32, requestedAt metav1.Time) (*tidev1.StageTaskCheckExecution, error) {
	if task == nil || task.Status.StageExecution == nil || task.Spec.ProjectRef == nil || task.Spec.StageRef == nil {
		return nil, fmt.Errorf("task check requires observed executor membership")
	}
	id, err := taskCheckExecutionID(task, input, attempt)
	if err != nil {
		return nil, err
	}
	subject := task.Status.StageExecution
	e := &tidev1.StageTaskCheckExecution{ID: id, JobName: id, OwnerUID: string(task.UID), Parent: *task.Spec.StageRef,
		ExecutorID: subject.ID, ExecutorJobUID: subject.JobUID, ExecutorInput: subject.Input,
		Input: input, Attempt: attempt, State: plannerRequested, RequestedAt: metav1.NewTime(requestedAt.Time.UTC().Truncate(time.Second))}
	if err := validateTaskCheckExecution(task, e); err != nil {
		return nil, err
	}
	return e, nil
}

func taskCheckExecutionID(task *tidev1.Task, input tidev1.StageArtifactRef, attempt int32) (string, error) {
	digest, err := contentDigest(struct {
		ProjectUID string                  `json:"projectUID"`
		TaskUID    string                  `json:"taskUID"`
		Parent     tidev1.TaskStageRef     `json:"parent"`
		ExecutorID string                  `json:"executorID"`
		JobUID     string                  `json:"executorJobUID"`
		Input      tidev1.StageArtifactRef `json:"input"`
		Attempt    int32                   `json:"attempt"`
	}{task.Spec.ProjectRef.UID, string(task.UID), *task.Spec.StageRef, task.Status.StageExecution.ID, task.Status.StageExecution.JobUID, input, attempt})
	if err != nil {
		return "", err
	}
	return "tide-stage-check-" + digest[:40], nil
}

func validateTaskCheckExecution(task *tidev1.Task, e *tidev1.StageTaskCheckExecution) error {
	if task == nil || task.Spec.ProjectRef == nil || task.Spec.ProjectRef.Kind != kindProject || task.Spec.ProjectRef.UID == "" || task.Spec.StageRef == nil || task.Spec.PlanRef != "" || task.Status.StageExecution == nil || e == nil || e.Parent != *task.Spec.StageRef {
		return fmt.Errorf("task check membership changed")
	}
	if err := validateTaskCheckExecutorBinding(task, e); err != nil {
		return err
	}
	id, err := taskCheckExecutionID(task, e.Input, e.Attempt)
	if err != nil {
		return err
	}
	if e.ID != id || e.JobName != id || e.Input.Path != taskCheckInputPath || e.Input.ExecutionID != "" {
		return fmt.Errorf("task check identity differs from retained independent input")
	}
	if e.State == plannerRunning && (e.Reservation == nil || e.DispatchStartedAt == nil) {
		return fmt.Errorf("running Task check requires reservation and dispatch receipts")
	}
	if e.Settled && e.SettledCostCents == nil || e.SettledCostCents != nil && (!e.Settled || *e.SettledCostCents < 0) {
		return fmt.Errorf("task check settlement requires exact nonnegative charged cost")
	}
	owner := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{UID: task.UID}, Spec: tidev1.StageSpec{ProjectRef: *task.Spec.ProjectRef}}
	return validatePlannerExecution(owner, taskCheckExecutionReceipt(e))
}

func validateTaskCheckExecutorBinding(task *tidev1.Task, e *tidev1.StageTaskCheckExecution) error {
	subject := task.Status.StageExecution
	if err := validateTaskExecution(task, subject); err != nil {
		return err
	}
	if subject.State != plannerCompleted || !subject.Settled || subject.SettledCostCents == nil || subject.Output == nil || subject.FinishedAt == nil || subject.JobUID == "" || e.ExecutorID != subject.ID || e.ExecutorJobUID != subject.JobUID || e.ExecutorInput != subject.Input || e.JobUID != "" && e.JobUID == subject.JobUID || e.RequestedAt.Before(subject.FinishedAt) {
		return fmt.Errorf("task check requires its exact acknowledged independent executor subject")
	}
	return nil
}

func taskCheckExecutionReceipt(e *tidev1.StageTaskCheckExecution) *tidev1.StagePlannerExecution {
	if e == nil {
		return nil
	}
	return &tidev1.StagePlannerExecution{ID: e.ID, OwnerUID: e.OwnerUID, TargetRevision: e.Parent.Revision, Input: e.Input,
		Attempt: e.Attempt, JobName: e.JobName, JobUID: e.JobUID, State: e.State, RequestedAt: e.RequestedAt,
		Reservation: e.Reservation, DispatchStartedAt: e.DispatchStartedAt, FinishedAt: e.FinishedAt, Output: e.Output, Settled: e.Settled}
}

// TaskCheckExecutionStore persists only independent check status. Check owns
// exact input/output provenance, stopped Job identity, accounting, gates and the
// original Project Lease, including stopped late work before replacement.
// Executor status is preserved; replacement requires the exact retained charge.
type TaskCheckExecutionStore struct {
	Repository *gogit.Repository
	Reader     client.Reader
	Status     client.SubResourceWriter
	Check      func(context.Context, *tidev1.Task, *tidev1.StageTaskCheckExecution) error
	// Commit makes the status update the caller's commit point: Write returns
	// the update response with no readback or Check after it, so a caller that
	// creates a Job next has nothing fallible between its receipt and Create.
	Commit bool
	// CommitClock finalizes a new suspended Job credential after all the
	// expensive guards. It cannot run for recovery or move an existing clock.
	Unstarted   bool
	CommitClock func() (time.Time, error)
}

func (s TaskCheckExecutionStore) Write(ctx context.Context, expected *tidev1.Task, next *tidev1.StageTaskCheckExecution) (*tidev1.Task, error) {
	return s.write(ctx, expected, next, false)
}

func (s TaskCheckExecutionStore) write(ctx context.Context, expected *tidev1.Task, next *tidev1.StageTaskCheckExecution, blocked bool) (*tidev1.Task, error) {
	if s.Reader == nil || s.Status == nil || s.Check == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" {
		return nil, fmt.Errorf("task check requires authoritative storage and checks")
	}
	if err := validateTaskCheckExecution(expected, next); err != nil {
		return nil, err
	}
	next = next.DeepCopy()
	normalizeTaskCheckExecutionTimes(next)
	current, err := s.read(ctx, expected)
	if err != nil {
		return nil, err
	}
	if err := validateTaskCheckExecution(current, next); err != nil {
		return nil, err
	}
	if err := s.Check(ctx, current.DeepCopy(), next.DeepCopy()); err != nil {
		return nil, err
	}
	if apiequality.Semantic.DeepEqual(current.Status.StageCheckExecution, next) {
		return current, nil
	}
	if current.ResourceVersion != expected.ResourceVersion {
		return nil, fmt.Errorf("task changed before check execution update")
	}
	if err := validateTaskCheckTransition(current.Status.StageCheckExecution, next); err != nil {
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
		return nil, ObservationChanged("task changed during check execution validation")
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
	fresh.Status.StageCheckExecution = next
	if blocked {
		if err := markVerificationBlocked(fresh); err != nil {
			return nil, err
		}
	}
	if err := updateExecution(ctx, s.Status, fresh, s.Commit); err != nil {
		return nil, err
	}
	if s.Commit {
		return committedExecution(fresh, fresh.Status.StageCheckExecution, next)
	}
	observed, err := s.read(ctx, fresh)
	if err != nil {
		return nil, err
	}
	if !apiequality.Semantic.DeepEqual(observed.Status.StageCheckExecution, next) {
		return nil, fmt.Errorf("task check execution readback mismatch")
	}
	if err := s.Check(ctx, observed.DeepCopy(), next.DeepCopy()); err != nil {
		return nil, err
	}
	return observed, nil
}

func (s TaskCheckExecutionStore) read(ctx context.Context, expected *tidev1.Task) (*tidev1.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var current tidev1.Task
	if err := s.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return nil, err
	}
	if current.UID != expected.UID || current.ResourceVersion == "" || !current.DeletionTimestamp.IsZero() || !apiequality.Semantic.DeepEqual(current.Spec.ProjectRef, expected.Spec.ProjectRef) || !apiequality.Semantic.DeepEqual(current.Spec.StageRef, expected.Spec.StageRef) || !apiequality.Semantic.DeepEqual(current.Status.StageExecution, expected.Status.StageExecution) {
		return nil, fmt.Errorf("task check executor owner changed")
	}
	return &current, nil
}

func validateTaskCheckTransition(old, next *tidev1.StageTaskCheckExecution) error {
	if old == nil && next.Reservation != nil {
		return fmt.Errorf("initial Task check must be unreserved")
	}
	if old != nil {
		if old.ID == next.ID && (old.ExecutorID != next.ExecutorID || old.ExecutorJobUID != next.ExecutorJobUID || old.ExecutorInput != next.ExecutorInput || old.Parent != next.Parent || old.SettledCostCents != nil && (next.SettledCostCents == nil || *old.SettledCostCents != *next.SettledCostCents)) {
			return fmt.Errorf("task check subject or acknowledged cost changed")
		}
	}
	return validatePlannerTransition(taskCheckExecutionReceipt(old), taskCheckExecutionReceipt(next))
}

func (s TaskCheckExecutionStore) checkReplacementArchive(ctx context.Context, task *tidev1.Task, next *tidev1.StageTaskCheckExecution) error {
	old := task.Status.StageCheckExecution
	if old == nil || old.ID == next.ID {
		return nil
	}
	if s.Repository == nil {
		return fmt.Errorf("task check replacement requires retained independent settlement archive")
	}
	_, record, err := ReadTaskCheckSettlement(ctx, s.Repository, task.Namespace, *task.Spec.ProjectRef, tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, old.ID)
	if err != nil {
		return err
	}
	if !apiequality.Semantic.DeepEqual(&record.Execution, old) {
		return fmt.Errorf("task check replacement predecessor differs from retained settlement")
	}
	return nil
}

func normalizeTaskCheckExecutionTimes(e *tidev1.StageTaskCheckExecution) {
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

func (s TaskCheckExecutionStore) finishTransport(fresh *tidev1.Task, next *tidev1.StageTaskCheckExecution) error {
	if s.CommitClock != nil {
		prior := fresh.Status.StageCheckExecution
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
	if s.Unstarted {
		prior := fresh.Status.StageCheckExecution
		if prior == nil || prior.ID != next.ID || prior.State != plannerRunning || next.State != plannerUnknown || next.Output != nil || next.Settled || next.JobUID == "" || next.DispatchStartedAt == nil {
			return fmt.Errorf("invalid unstarted check transition")
		}
		meta.SetStatusCondition(&fresh.Status.Conditions, metav1.Condition{Type: "CheckActivationExpired", Status: metav1.ConditionTrue, Reason: "Unstarted", Message: next.ID + "/" + next.JobUID, ObservedGeneration: fresh.Generation})
	} else if prior := fresh.Status.StageCheckExecution; prior != nil && prior.ID != next.ID {
		meta.RemoveStatusCondition(&fresh.Status.Conditions, "CheckActivationExpired")
	}
	return nil
}
