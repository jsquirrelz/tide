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
	"reflect"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// CheckReservedHeadroom rechecks an existing attempt's financial admission.
// It counts the durable receipt and retained Job once, merges outstanding
// process-local reservations conservatively, and adds no new estimate. The
// caller owns the Project admission Lease and separately checks all other
// dispatch authority, including every ancestor executor envelope. This read-only
// check neither reserves nor consumes bypass.
func (a StageTaskReservationAdmission) CheckReservedHeadroom(ctx context.Context, expected *tidev1.Task, expectedProject *tidev1.Project) error {
	return a.CheckProjectHeadroom(ctx, expected, expectedProject, 0)
}

// CheckProjectHeadroom checks all-role Project commitments without writing a
// reservation or consuming bypass. estimate is positive for a prepared candidate
// and zero for an existing reservation. The caller owns the Project Lease.
func (a StageTaskReservationAdmission) CheckProjectHeadroom(ctx context.Context, expected *tidev1.Task, expectedProject *tidev1.Project, estimate int64) error {
	if a.Reader == nil || a.Store == nil || !a.Store.RecoveryReady() || expected == nil || expected.UID == "" || expected.ResourceVersion == "" || a.execution(expected) == nil || expectedProject == nil || estimate < 0 {
		return fmt.Errorf("reserved Task headroom requires authoritative recovered accounting")
	}
	current, project, err := a.readOwner(ctx, expected)
	if err != nil {
		return err
	}
	if current.ResourceVersion != expected.ResourceVersion || project.UID != expectedProject.UID || project.ResourceVersion != expectedProject.ResourceVersion || project.Status.Budget.PendingUsage != nil {
		return fmt.Errorf("reserved Task accounting changed or has pending usage")
	}
	projected, err := projectReservations(ctx, a.Reader, a.Store, project)
	if err != nil {
		return err
	}
	if err := checkTaskProjectEstimate(a.execution(current), projected, estimate); err != nil {
		return err
	}
	spent, reserved := project.Status.Budget.CostSpentCents, projected.TotalReservedForProject(project)
	if spent < 0 || reserved < 0 || reserved >= math.MaxInt64-estimate || spent >= math.MaxInt64-estimate-reserved {
		return fmt.Errorf("invalid or overflowing Task dispatch total")
	}
	if !isStageTaskLaneBudgetBypassed(project, current, time.Now(), a.admissionLane()) && !projected.HasHeadroom(project, estimate) {
		return fmt.Errorf("reserved Task dispatch has insufficient Project headroom")
	}
	return a.checkProjectHeadroomSources(ctx, current, project, projected)
}

func (a StageTaskReservationAdmission) checkProjectHeadroomSources(ctx context.Context, current *tidev1.Task, project *tidev1.Project, projected *ReservationStore) error {
	freshProjection, err := projectReservations(ctx, a.Reader, a.Store, project)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(projected.m, freshProjection.m) || !reflect.DeepEqual(projected.nonExecutor, freshProjection.nonExecutor) {
		return fmt.Errorf("task Project reservations changed during validation")
	}
	for _, observed := range []client.Object{current, project} {
		fresh := observed.DeepCopyObject().(client.Object)
		if err := a.Reader.Get(ctx, client.ObjectKeyFromObject(observed), fresh); err != nil {
			return err
		}
		if fresh.GetUID() != observed.GetUID() || fresh.GetResourceVersion() != observed.GetResourceVersion() || !fresh.GetDeletionTimestamp().IsZero() {
			return fmt.Errorf("task dispatch accounting changed during validation")
		}
	}
	return nil
}

func checkTaskProjectEstimate(e *tidev1.StageTaskExecution, projected *ReservationStore, estimate int64) error {
	if e.Settled || e.State != stageRequestedState && e.State != "Running" {
		return fmt.Errorf("task Project headroom requires an active attempt")
	}
	if e.Reservation == nil {
		if estimate < 1 || e.State != stageRequestedState || e.DispatchStartedAt != nil || projected.ReservedFor(e.ID) != 0 {
			return fmt.Errorf("prepared Task estimate must be positive and counted exactly once")
		}
		return nil
	}
	if estimate != 0 || e.Reservation.Cents < 1 || projected.ReservedFor(e.ID) < e.Reservation.Cents {
		return fmt.Errorf("task dispatch reservation is absent or candidate counted twice")
	}
	return nil
}
