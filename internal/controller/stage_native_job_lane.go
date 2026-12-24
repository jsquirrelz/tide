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
	"slices"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
)

// A selector for actual owned receipt slots. It never copies outcome state into
// planner status or introduces a surrogate Task. Zero preserves planner callers.
type stageNativeJobLane uint8

const (
	stageNativePlannerJob stageNativeJobLane = iota
	stageNativeOutcomeJob
)

func (l stageNativeJobLane) role() string {
	if l == stageNativeOutcomeJob {
		return "verifier"
	}
	return "planner"
}
func (l stageNativeJobLane) execution(scope *tidev1.Stage) *tidev1.StagePlannerExecution {
	if scope == nil {
		return nil
	}
	if l == stageNativeOutcomeJob {
		if scope.Status.VerificationExecution == nil {
			return nil
		}
		return &scope.Status.VerificationExecution.StagePlannerExecution
	}
	if l != stageNativePlannerJob {
		return nil
	}
	return scope.Status.PlannerExecution
}
func (l stageNativeJobLane) checkBindingAttempt(expected, scope *tidev1.Stage) error {
	e, want := l.execution(scope), l.execution(expected)
	if scope == nil || expected == nil || scope.UID != expected.UID || e == nil || want == nil || e.ID != want.ID || e.Settled || e.Reservation == nil || e.Reservation.Cents < 1 || e.State != stageExecutionRequested && e.State != stageExecutionRunning || !scope.DeletionTimestamp.IsZero() || !slices.Contains(scope.Finalizers, budget.StageAccountingFinalizer) {
		return fmt.Errorf("stage Job binding requires the protected current reserved attempt")
	}
	if e.OwnerUID != string(scope.UID) || e.State == stageExecutionRunning && e.JobUID == "" || e.State == stageExecutionRequested && e.JobUID != "" {
		return fmt.Errorf("stage Job binding has an inconsistent execution receipt")
	}
	if l == stageNativeOutcomeJob {
		return stageadmission.ValidateOutcomeExecutionReceipt(scope, scope.Status.VerificationExecution)
	}
	canonical, err := stageadmission.NewPlannerExecution(scope, e.Input, e.TargetRevision, e.Attempt, e.RequestedAt)
	if err != nil {
		return err
	}
	if canonical.ID != e.ID || canonical.JobName != e.JobName {
		return fmt.Errorf("stage Job binding has a noncanonical attempt identity")
	}
	return nil
}

// Typed boundaries force selection of the independent OutcomeExecutionStore.
type stageOutcomeJobBinder stagePlannerJobBinder

func (b stageOutcomeJobBinder) Ensure(ctx context.Context, expected *tidev1.Stage) (*tidev1.Stage, *batchv1.Job, error) {
	shared := stagePlannerJobBinder(b)
	shared.lane = stageNativeOutcomeJob
	return shared.Ensure(ctx, expected)
}

type stageOutcomeJobStarter stagePlannerJobStarter

func (s stageOutcomeJobStarter) Start(ctx context.Context, expected *tidev1.Stage, job *batchv1.Job) (*batchv1.Job, error) {
	shared := stagePlannerJobStarter(s)
	shared.lane = stageNativeOutcomeJob
	return shared.Start(ctx, expected, job)
}
