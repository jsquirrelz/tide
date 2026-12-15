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
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// CheckReservedHeadroom rechecks an existing attempt's financial admission.
// It counts the durable receipt and retained Job once, merges outstanding
// process-local reservations conservatively, and adds no new estimate. The
// caller owns the Project admission Lease and separately checks all other
// dispatch authority. This read-only check neither reserves nor consumes bypass.
func (a StageReservationAdmission) CheckReservedHeadroom(ctx context.Context, expected *tidev1.Stage, expectedProject *tidev1.Project) error {
	if a.Reader == nil || a.Store == nil || !a.Store.RecoveryReady() || expected == nil || a.execution(expected) == nil || expectedProject == nil {
		return fmt.Errorf("reserved Stage headroom requires authoritative recovered accounting")
	}
	current, project, err := a.readOwner(ctx, expected)
	if err != nil {
		return err
	}
	if current.ResourceVersion != expected.ResourceVersion || project.UID != expectedProject.UID || project.ResourceVersion != expectedProject.ResourceVersion || project.Status.Budget.PendingUsage != nil {
		return fmt.Errorf("reserved Stage accounting changed or has pending usage")
	}
	e := a.execution(current)
	if e.Reservation == nil || e.Settled || e.State != stageRequestedState && e.State != "Running" {
		return fmt.Errorf("stage dispatch requires an outstanding active reservation")
	}
	projected, err := projectReservations(ctx, a.Reader, a.Store, project)
	if err != nil {
		return err
	}
	if projected.ReservedFor(e.ID) < e.Reservation.Cents || e.Reservation.Cents < 1 {
		return fmt.Errorf("stage dispatch reservation is absent from accounting")
	}
	spent, reserved := project.Status.Budget.CostSpentCents, projected.TotalReservedForProject(project)
	if spent < 0 || reserved < 0 || spent >= math.MaxInt64-reserved {
		return fmt.Errorf("invalid or overflowing Stage dispatch total")
	}
	if !isStageLaneBudgetBypassed(project, current, time.Now(), a.lane) && !projected.HasHeadroom(project, 0) {
		return fmt.Errorf("reserved Stage dispatch has insufficient Project headroom")
	}
	for _, observed := range []client.Object{current, project} {
		fresh := observed.DeepCopyObject().(client.Object)
		if err := a.Reader.Get(ctx, client.ObjectKeyFromObject(observed), fresh); err != nil {
			return err
		}
		if fresh.GetUID() != observed.GetUID() || fresh.GetResourceVersion() != observed.GetResourceVersion() || !fresh.GetDeletionTimestamp().IsZero() {
			return fmt.Errorf("stage dispatch accounting changed during validation")
		}
	}
	return nil
}
