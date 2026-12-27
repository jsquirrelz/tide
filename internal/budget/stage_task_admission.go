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

package budget

import (
	"context"
	"fmt"
	"slices"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// StageTaskReservationAdmission publishes money protection for a prepared attempt.
// Check must hold the renewable Project admission Lease and validate immutable
// inputs, containing admission, policy, holds and capacity against fresh reads.
// Check also enforces all ancestor executor envelopes and accepted prerequisites.
// This does not grant authority to create a Job; dispatch repeats those checks.
type StageTaskReservationAdmission struct {
	lane   string
	Reader client.Reader
	Client client.Client
	Store  *ReservationStore
	Check  func(context.Context, *tidev1.Project, *tidev1.Task) error
}

func (a StageTaskReservationAdmission) Reserve(ctx context.Context, expected *tidev1.Task, cents int64) (*tidev1.Task, error) {
	if a.Reader == nil || a.Client == nil || a.Store == nil || a.Check == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" || a.execution(expected) == nil || cents < 1 {
		return nil, fmt.Errorf("stage Task reservation requires storage, positive estimate and admission checks")
	}
	current, project, err := a.readOwner(ctx, expected)
	if err != nil {
		return nil, err
	}
	e := a.execution(current)
	if e.Reservation != nil {
		obligation, err := stageTaskLaneReservation(ctx, a.Reader, current, map[client.ObjectKey]*tidev1.Project{client.ObjectKeyFromObject(project): project}, a.admissionLane())
		if err != nil {
			return nil, err
		}
		if obligation == nil {
			a.Store.Release(e.ID)
		} else {
			if err := a.Store.retainScopedLane(reservationProjectScope(project), e.ID, obligation.Cents, !obligation.LeafExecutor); err != nil {
				return nil, err
			}
		}
		return current, nil
	}
	return a.admit(ctx, expected, current, project, cents)
}

func (a StageTaskReservationAdmission) readOwner(ctx context.Context, expected *tidev1.Task) (*tidev1.Task, *tidev1.Project, error) {
	var current tidev1.Task
	if err := a.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return nil, nil, err
	}
	if current.Spec.ProjectRef == nil || current.Spec.StageRef == nil || current.Spec.PlanRef != "" || current.UID != expected.UID || !apiequality.Semantic.DeepEqual(current.Spec, expected.Spec) || !current.DeletionTimestamp.IsZero() || a.execution(&current) == nil || a.execution(&current).ID != a.execution(expected).ID || a.execution(&current).OwnerUID != string(current.UID) || a.execution(&current).Parent != *current.Spec.StageRef {
		return nil, nil, fmt.Errorf("stage Task reservation identity changed")
	}
	if a.admissionLane() == "verifier" {
		if err := validateStageTaskCheckExecutor(&current); err != nil {
			return nil, nil, err
		}
	}
	var project tidev1.Project
	if err := a.Reader.Get(ctx, client.ObjectKey{Namespace: current.Namespace, Name: current.Spec.ProjectRef.Name}, &project); err != nil {
		return nil, nil, err
	}
	if err := validateStageSettlementProject(&current, &project); err != nil {
		return nil, nil, err
	}
	if !project.DeletionTimestamp.IsZero() || !slices.Contains(project.Finalizers, ProjectAccountingFinalizer) || !slices.Contains(current.Finalizers, StageTaskAccountingFinalizer) {
		return nil, nil, fmt.Errorf("stage Task reservation requires active deletion protection")
	}

	return &current, &project, nil
}

func (a StageTaskReservationAdmission) admit(ctx context.Context, expected, current *tidev1.Task, project *tidev1.Project, cents int64) (*tidev1.Task, error) {
	e := a.execution(current)
	if project.Status.Budget.PendingUsage != nil || !a.Store.RecoveryReady() || e.State != stageRequestedState || e.Settled || e.DispatchStartedAt != nil || current.ResourceVersion != expected.ResourceVersion {
		return nil, fmt.Errorf("stage Task reservation is not ready for admission")
	}
	if err := a.Check(ctx, project.DeepCopy(), current.DeepCopy()); err != nil {
		return nil, err
	}
	if err := a.CheckProjectHeadroom(ctx, current, project, cents); err != nil {
		return nil, err
	}
	var freshProject tidev1.Project
	if err := a.Reader.Get(ctx, client.ObjectKeyFromObject(project), &freshProject); err != nil {
		return nil, err
	}
	if err := stage.FenceVersion("project changed during reservation admission", project, &freshProject, true); err != nil {
		return nil, err
	}
	if err := a.Check(ctx, freshProject.DeepCopy(), current.DeepCopy()); err != nil {
		return nil, err
	}
	stamp := metav1.NewTime(time.Now().UTC().Truncate(time.Second))
	if stamp.Before(&e.RequestedAt) {
		stamp = e.RequestedAt
	}
	e.Reservation = &tidev1.StagePlannerReservation{Cents: cents, ReservedAt: stamp}
	if !isStageTaskLaneBudgetBypassed(project, current, time.Now(), a.admissionLane()) {
		projected, err := projectReservations(ctx, a.Reader, a.Store, project)
		if err != nil {
			return nil, err
		}
		e.Reservation.LimitCents = projected.SpendLimit(project)
	}
	if a.admissionLane() == "verifier" {
		current.Status.StageCheckExecution.Reservation = e.Reservation
	}
	if err := a.Client.Status().Update(ctx, current); err != nil {
		return nil, err
	}
	var observed tidev1.Task
	if err := a.Reader.Get(ctx, client.ObjectKeyFromObject(current), &observed); err != nil {
		return nil, err
	}
	if observed.UID != current.UID || a.execution(&observed) == nil || a.execution(&observed).ID != e.ID || a.execution(&observed).Reservation == nil || !apiequality.Semantic.DeepEqual(a.execution(&observed).Reservation, e.Reservation) {
		return nil, fmt.Errorf("stage Task reservation readback mismatch")
	}
	if err := a.Store.retainScopedLane(reservationProjectScope(project), e.ID, cents, a.admissionLane() != "executor" || !IsLeafExecutorTask(current)); err != nil {
		return nil, err
	}
	return &observed, nil
}

func (a StageTaskReservationAdmission) admissionLane() string {
	if a.lane == "verifier" {
		return "verifier"
	}
	return "executor"
}

func (a StageTaskReservationAdmission) execution(task *tidev1.Task) *tidev1.StageTaskExecution {
	if task == nil {
		return nil
	}
	return stageTaskLaneExecution(task, a.admissionLane())
}
