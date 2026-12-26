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
	"math"
	"reflect"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

var errStageTaskCheckWindowExhausted = stageadmission.Park(stageadmission.TaskIntegrationRecheckExhaustedReason, errors.New("task integration check window exhausted"))

// This transient projection is not a tally. Immutable paid receipts retain the
// first clock, policy and every charge for one original executor's checks.
type stageTaskCheckWindow struct {
	deadline time.Time
	started  time.Time
	budget   *int64
	settled  int64
	attempts int32
	maximum  int32
}

func readStageTaskCheckWindow(ctx context.Context, repo *gogit.Repository, task *tidev1.Task) (*stageTaskCheckWindow, error) {
	return readStageTaskCheckWindowWithRecovery(ctx, repo, task, false)
}

// Only absence-proven cleanup may recover an acknowledged zero-cost unstarted
// receipt whose archive response was lost. Admission never uses this exception.
func readStageTaskCheckWindowWithRecovery(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, recoverUnstarted bool) (*stageTaskCheckWindow, error) {
	if task == nil || task.Spec.ProjectRef == nil || task.Status.StageExecution == nil || task.Status.StageCheckExecution == nil {
		return nil, fmt.Errorf("task check window requires original executor and check identity")
	}
	e := task.Status.StageCheckExecution
	input, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, task)
	if err != nil {
		return nil, err
	}
	owner := tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}
	history, err := stageadmission.ReadTaskCheckSettlementInventoryForTask(ctx, repo, task.Namespace, *task.Spec.ProjectRef, owner, stageTaskCheckHistoryLimit)
	if err != nil {
		return nil, err
	}
	records := history.Settlements()
	if err := checkStageTaskCheckHistoryContinuity(task, records); err != nil {
		return nil, err
	}
	view := &stageTaskCheckWindow{started: e.RequestedAt.Time}
	first := e.Attempt
	currentRetained := false
	for _, record := range records {
		old := record.Execution
		retained, err := view.includePaidCheck(ctx, repo, owner, input, e, old)
		if err != nil {
			return nil, err
		}
		currentRetained = currentRetained || retained
		if old.ExecutorID == e.ExecutorID && old.Attempt <= first {
			first, view.started = old.Attempt, old.RequestedAt.Time
		}
	}
	if currentRetained != e.Settled {
		zeroRecovery := recoverUnstarted && !currentRetained && e.Settled && e.State == stageExecutionFailed && e.SettledCostCents != nil && *e.SettledCostCents == 0 && e.DispatchStartedAt == nil && e.JobUID == "" && e.Output == nil
		if !zeroRecovery {
			return nil, fmt.Errorf("task check window lacks exact current paid history")
		}
	}
	if !currentRetained {
		view.attempts++
	}
	if err := view.applyPolicy(input); err != nil {
		return nil, err
	}
	if err := history.Check(ctx, repo); err != nil {
		return nil, err
	}
	return view, nil
}

func (view *stageTaskCheckWindow) includePaidCheck(ctx context.Context, repo *gogit.Repository, owner tidev1.ScopeRef, input *stageadmission.TaskCheckInput, current *tidev1.StageTaskCheckExecution, old tidev1.StageTaskCheckExecution) (bool, error) {
	retained := old.ID == current.ID
	if retained && !reflect.DeepEqual(&old, current) {
		return false, fmt.Errorf("task check window current archive differs from acknowledgement")
	}
	if old.ExecutorID != current.ExecutorID {
		return retained, nil
	}
	if !retained && (old.FinishedAt == nil || old.FinishedAt.After(current.RequestedAt.Time)) {
		return false, fmt.Errorf("task check window predecessor finished after current request")
	}
	if old.ExecutorJobUID != current.ExecutorJobUID || old.ExecutorInput != current.ExecutorInput || old.SettledCostCents == nil || *old.SettledCostCents < 0 || *old.SettledCostCents > math.MaxInt64-view.settled {
		return false, fmt.Errorf("task check window has conflicting executor or charge coverage")
	}
	prior, err := stageadmission.ReadTaskCheckInputArtifact(ctx, repo, owner, old.Input)
	if err != nil {
		return false, err
	}
	if !reflect.DeepEqual(prior.Subject, input.Subject) || !reflect.DeepEqual(prior.Executor, input.Executor) {
		return false, fmt.Errorf("task check window original subject changed")
	}
	view.settled += *old.SettledCostCents
	view.attempts++
	return retained, nil
}

func (view *stageTaskCheckWindow) applyPolicy(input *stageadmission.TaskCheckInput) error {
	policy := input.Subject.Policy.Policy
	if policy == nil || policy.Verification == nil || policy.Verification.MaxDuration == nil || policy.Verification.MaxDuration.Duration <= 0 || policy.Verification.MaxDuration.Duration > 24*time.Hour || policy.Integration == nil || policy.Integration.MaxInfrastructureAttempts == nil {
		return fmt.Errorf("task check window lacks original finite policy")
	}
	view.maximum = *policy.Integration.MaxInfrastructureAttempts
	if view.maximum < 1 || view.maximum > 3 {
		return fmt.Errorf("task check window has invalid infrastructure attempt bound")
	}
	view.deadline = view.started.Add(policy.Verification.MaxDuration.Duration)
	if policy.Verification.BudgetCents != nil {
		if *policy.Verification.BudgetCents < 0 {
			return fmt.Errorf("task check window budget is negative")
		}
		view.budget = new(*policy.Verification.BudgetCents)
	}
	return nil
}

// Existing first attempts may carry the formerly fixed default cap. Their
// immutable transport stays verifiable, but new admission and acceptance must
// still fit the original window. Newly retained first intents use reduced caps.
func (w *stageTaskCheckWindow) retainedCaps(defaults dispatch.Caps, stored *stageadmission.TaskCheckInput, e *tidev1.StageTaskCheckExecution) (dispatch.Caps, error) {
	if e.Attempt == 1 && reflect.DeepEqual(defaults, stored.Caps) {
		return defaults, nil
	}
	return w.runtimeCaps(defaults, e.RequestedAt.Time)
}

// Requested time pins the cap once. Later validation recomputes from that same
// receipt, rather than changing an attempt's input as wall-clock time advances.
func (w *stageTaskCheckWindow) runtimeCaps(caps dispatch.Caps, requested time.Time) (dispatch.Caps, error) {
	if requested.Before(w.started) {
		return dispatch.Caps{}, fmt.Errorf("task check window clock precedes its original start")
	}
	seconds := int64(w.deadline.Sub(requested) / time.Second)
	activation := min(int64(stageJobActivationWindow/time.Second), max(int64(0), seconds/4))
	worker := seconds - podjob.DefaultWallClockGraceSeconds - activation
	if worker < 1 {
		return dispatch.Caps{}, fmt.Errorf("%w: original duration cannot contain worker and Job grace", errStageTaskCheckWindowExhausted)
	}
	caps.WallClockSeconds = min(caps.WallClockSeconds, int(worker))
	return caps, nil
}

// A repair Task's check fits both its own infrastructure window and what the
// original verification loop window leaves at the check's requested time.
func (r *TaskReconciler) stageTaskCheckRuntimeCaps(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, w *stageTaskCheckWindow, caps dispatch.Caps, requested time.Time) (dispatch.Caps, error) {
	caps, err := w.runtimeCaps(caps, requested)
	if err != nil {
		return dispatch.Caps{}, err
	}
	return r.stageRepairTaskWindowCaps(ctx, repo, task, caps, requested, "Task check")
}

// A retained repair check input written before checks joined the loop window
// carries only its infrastructure-window cap. It stays verifiable and remains
// subject to loop admission at dispatch.
func (r *TaskReconciler) stageTaskCheckRetainedCaps(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, w *stageTaskCheckWindow, defaults dispatch.Caps, stored *stageadmission.TaskCheckInput) (dispatch.Caps, error) {
	e := task.Status.StageCheckExecution
	caps, err := w.retainedCaps(defaults, stored, e)
	if err != nil || reflect.DeepEqual(caps, stored.Caps) {
		return caps, err
	}
	return r.stageRepairTaskWindowCaps(ctx, repo, task, caps, e.RequestedAt.Time, "Task check")
}

func (w *stageTaskCheckWindow) checkAdmission(now time.Time, caps dispatch.Caps, cents int64, replacement bool) error {
	attempts := w.attempts
	if replacement {
		attempts++
	}
	if attempts > w.maximum {
		return fmt.Errorf("%w: original infrastructure attempt bound reached", errStageTaskCheckWindowExhausted)
	}
	if now.Before(w.started) {
		return fmt.Errorf("task check window clock moved backwards")
	}
	if caps.WallClockSeconds < 1 || int64(caps.WallClockSeconds) > math.MaxInt64/int64(time.Second)-podjob.DefaultWallClockGraceSeconds {
		return fmt.Errorf("task check window requires a finite worker duration")
	}
	if time.Duration(int64(caps.WallClockSeconds)+podjob.DefaultWallClockGraceSeconds)*time.Second > w.deadline.Sub(now) {
		return fmt.Errorf("%w: original duration cannot contain worker and Job grace", errStageTaskCheckWindowExhausted)
	}
	if cents < 0 || cents > math.MaxInt64-w.settled {
		return fmt.Errorf("task check window coverage is invalid or would overflow")
	}
	if w.budget != nil && w.settled+cents > *w.budget {
		return fmt.Errorf("%w: original cumulative verification budget reached", errStageTaskCheckWindowExhausted)
	}
	return nil
}

func (r *TaskReconciler) stageTaskCheckNow() time.Time {
	if r.StageTaskCheckNow != nil {
		return r.StageTaskCheckNow()
	}
	return time.Now()
}
