package budget

import (
	"context"
	"strconv"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func TestStageReservationRecoveryPreservesLocalCoverage(t *testing.T) {
	for _, role := range []string{"executor", "planner"} {
		for _, local := range []int64{0, 100, 600, 900} {
			t.Run(role+"/"+strconv.FormatInt(local, 10), func(t *testing.T) {
				ctx := context.Background()
				store := NewReservationStore()
				var project *tidev1.Project
				var key string
				var recoverReservation func() error
				if role == "executor" {
					api, p, task := newStageTaskAdmissionFixture(t)
					project = p
					a := StageTaskReservationAdmission{Reader: api, Client: api, Store: store, Check: func(context.Context, *tidev1.Project, *tidev1.Task) error { return nil }}
					reserved, err := a.Reserve(ctx, task, 600)
					if err != nil {
						t.Fatal(err)
					}
					key = reserved.Status.StageExecution.ID
					recoverReservation = func() error { _, err := a.Reserve(ctx, reserved, 600); return err }
				} else {
					api, p, scope := newStageAdmissionFixture(t)
					project = p
					a := StageReservationAdmission{Reader: api, Client: api, Store: store, Check: func(context.Context, *tidev1.Project, *tidev1.Stage) error { return nil }}
					reserved, err := a.Reserve(ctx, scope, 600)
					if err != nil {
						t.Fatal(err)
					}
					key = reserved.Status.PlannerExecution.ID
					recoverReservation = func() error { _, err := a.Reserve(ctx, reserved, 600); return err }
				}
				store.Release(key)
				if local > 0 {
					// Deliberately wrong local lane: durable role must win while
					// preserving the larger amount.
					store.reserveScopedLane(reservationProjectScope(project), key, local, role == "executor")
				}
				if err := recoverReservation(); err != nil {
					t.Fatal(err)
				}
				if got := store.ReservedFor(key); got != max(local, 600) {
					t.Fatalf("recovery lowered coverage: got %d, want %d", got, max(local, 600))
				}
				wantLeaf := int64(0)
				if role == "executor" {
					wantLeaf = max(local, 600)
				}
				if got := store.TotalLeafExecutorReservedFor([]string{key}); got != wantLeaf {
					t.Fatal("durable role classification lost", got)
				}
				if local == 900 && store.HasHeadroom(project, 200) {
					t.Fatal("recovery reopened exhausted Project headroom")
				}
				if err := recoverReservation(); err != nil {
					t.Fatal(err)
				}
				if store.ReservedFor(key) != max(local, 600) {
					t.Fatal("repeated recovery changed coverage")
				}
			})
		}
	}
}
