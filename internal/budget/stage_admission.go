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
	"math"
	"slices"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// ProjectAccountingFinalizer keeps the Project tally alive while Stages settle.
const ProjectAccountingFinalizer = "tideproject.k8s/project-cleanup"

const stageRequestedState = "Requested"

// StageReservationAdmission publishes money protection for a prepared attempt.
// Check must hold the renewable Project admission Lease and validate immutable
// inputs, containing admission, policy, holds and capacity against fresh reads.
// This does not grant authority to create a Job; dispatch repeats those checks.
type StageReservationAdmission struct {
	lane   string
	Reader client.Reader
	Client client.Client
	Store  *ReservationStore
	Check  func(context.Context, *tidev1.Project, *tidev1.Stage) error
}

func (a StageReservationAdmission) Reserve(ctx context.Context, expected *tidev1.Stage, cents int64) (*tidev1.Stage, error) {
	if a.Reader == nil || a.Client == nil || a.Store == nil || a.Check == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" || a.execution(expected) == nil || cents < 1 {
		return nil, fmt.Errorf("stage reservation requires storage, positive estimate and admission checks")
	}
	current, project, err := a.readOwner(ctx, expected)
	if err != nil {
		return nil, err
	}
	e := a.execution(current)
	if e.Reservation != nil {
		obligation, err := stageLaneReservation(ctx, a.Reader, current, map[client.ObjectKey]*tidev1.Project{client.ObjectKeyFromObject(project): project}, a.lane)
		if err != nil {
			return nil, err
		}
		if obligation == nil {
			a.Store.Release(e.ID)
		} else {
			if err := a.Store.retainScopedLane(reservationProjectScope(project), e.ID, obligation.Cents, true); err != nil {
				return nil, err
			}
		}
		return current, nil
	}
	return a.admit(ctx, expected, current, project, cents)
}

func (a StageReservationAdmission) readOwner(ctx context.Context, expected *tidev1.Stage) (*tidev1.Stage, *tidev1.Project, error) {
	if err := validateStageOutcomeAccounting(expected, a.lane); err != nil {
		return nil, nil, err
	}
	var current tidev1.Stage
	if err := a.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return nil, nil, err
	}
	if current.UID != expected.UID || current.Spec.ProjectRef != expected.Spec.ProjectRef || !current.DeletionTimestamp.IsZero() || a.execution(&current) == nil || a.execution(&current).ID != a.execution(expected).ID || a.execution(&current).OwnerUID != string(current.UID) {
		return nil, nil, fmt.Errorf("stage reservation identity changed")
	}
	if err := validateStageOutcomeAccounting(&current, a.lane); err != nil {
		return nil, nil, err
	}
	var project tidev1.Project
	if err := a.Reader.Get(ctx, client.ObjectKey{Namespace: current.Namespace, Name: current.Spec.ProjectRef.Name}, &project); err != nil {
		return nil, nil, err
	}
	if err := validateStageSettlementProject(&current, &project); err != nil {
		return nil, nil, err
	}
	if !project.DeletionTimestamp.IsZero() || !slices.Contains(project.Finalizers, ProjectAccountingFinalizer) || !slices.Contains(current.Finalizers, StageAccountingFinalizer) {
		return nil, nil, fmt.Errorf("stage reservation requires active deletion protection")
	}

	return &current, &project, nil
}

func (a StageReservationAdmission) admit(ctx context.Context, expected, current *tidev1.Stage, project *tidev1.Project, cents int64) (*tidev1.Stage, error) {
	e := a.execution(current)
	if project.Status.Budget.PendingUsage != nil || !a.Store.RecoveryReady() || e.State != stageRequestedState || e.Settled || e.DispatchStartedAt != nil || e.JobUID != "" || current.ResourceVersion != expected.ResourceVersion {
		return nil, fmt.Errorf("stage reservation is not ready for admission")
	}
	if err := a.Check(ctx, project.DeepCopy(), current.DeepCopy()); err != nil {
		return nil, err
	}
	projected, err := projectReservations(ctx, a.Reader, a.Store, project)
	if err != nil {
		return nil, err
	}
	reserved := projected.TotalReservedForProject(project)
	if project.Status.Budget.CostSpentCents < 0 || reserved > math.MaxInt64-cents || project.Status.Budget.CostSpentCents > math.MaxInt64-cents-reserved {
		return nil, fmt.Errorf("invalid or overflowing Stage reservation total")
	}
	if !IsBypassed(project, time.Now()) && !projected.HasHeadroom(project, cents) {
		return nil, fmt.Errorf("stage reservation has insufficient Project headroom")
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
	if err := a.checkAdmissionSnapshot(ctx, current, &freshProject); err != nil {
		return nil, err
	}
	stamp := metav1.NewTime(time.Now().UTC().Truncate(time.Second))
	if stamp.Before(&e.RequestedAt) {
		stamp = e.RequestedAt
	}
	e.Reservation = &tidev1.StagePlannerReservation{Cents: cents, ReservedAt: stamp}
	if !IsBypassed(project, time.Now()) {
		e.Reservation.LimitCents = projected.SpendLimit(project)
	}
	if err := a.Client.Status().Update(ctx, current); err != nil {
		return nil, err
	}
	var observed tidev1.Stage
	if err := a.Reader.Get(ctx, client.ObjectKeyFromObject(current), &observed); err != nil {
		return nil, err
	}
	if observed.UID != current.UID || a.execution(&observed) == nil || a.execution(&observed).ID != e.ID || a.execution(&observed).Reservation == nil || !apiequality.Semantic.DeepEqual(a.execution(&observed).Reservation, e.Reservation) {
		return nil, fmt.Errorf("stage reservation readback mismatch")
	}
	if err := a.Store.retainScopedLane(reservationProjectScope(project), e.ID, cents, true); err != nil {
		return nil, err
	}
	return &observed, nil
}

// execution selects the actual role receipt; it never copies outcome work into
// the planner slot. The default lane preserves existing planner admission.
func (a StageReservationAdmission) execution(scope *tidev1.Stage) *tidev1.StagePlannerExecution {
	if scope == nil {
		return nil
	}
	return stageLaneExecution(scope, a.lane)
}

// Check callbacks receive detached objects. Re-read both authority owners after
// the final callback, before writing money protection; the caller still owns
// the renewable Lease and fresh non-financial admission checks.
func (a StageReservationAdmission) checkAdmissionSnapshot(ctx context.Context, scope *tidev1.Stage, project *tidev1.Project) error {
	for _, observed := range []client.Object{scope, project} {
		fresh := observed.DeepCopyObject().(client.Object)
		if err := a.Reader.Get(ctx, client.ObjectKeyFromObject(observed), fresh); err != nil {
			return err
		}
		if fresh.GetUID() != observed.GetUID() || fresh.GetResourceVersion() != observed.GetResourceVersion() || !fresh.GetDeletionTimestamp().IsZero() {
			return fmt.Errorf("stage reservation authority changed before publication")
		}
	}
	return nil
}
