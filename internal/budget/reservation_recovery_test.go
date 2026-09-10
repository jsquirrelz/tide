package budget

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestReservationRecoveryPublication(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprintf("read_failure=%v", fail), func(t *testing.T) {
			store := NewRecoveringReservationStore()
			store.Reserve("old", 7)
			base := newBudgetFakeClient(t, makeJobWithCostLabel("running", "current", 250, 1))
			watch, ok := base.(client.WithWatch)
			if !ok {
				t.Fatal("fixture requires fake client watch support")
			}
			entered, release := make(chan struct{}), make(chan struct{})
			c := interceptor.NewClient(watch, interceptor.Funcs{List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				close(entered)
				<-release
				if fail {
					return errors.New("fixture API unavailable")
				}
				return c.List(ctx, list, opts...)
			}})
			done := make(chan error, 1)
			go func() { done <- RederiveReservations(context.Background(), c, store) }()
			<-entered
			if store.RecoveryReady() || store.HasHeadroom(nil, 1) || store.TotalReserved() != 7 {
				t.Error("recovery admitted work or published partial state during its read")
			}
			close(release)
			err := <-done
			if fail {
				if err == nil || store.RecoveryReady() || store.TotalReserved() != 7 {
					t.Errorf("failed read opened admission or changed reservations: ready=%v total=%d err=%v", store.RecoveryReady(), store.TotalReserved(), err)
				}
				if err := RederiveReservations(context.Background(), base, store); err != nil {
					t.Fatal(err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if !store.RecoveryReady() || store.ReservedFor("old") != 0 || store.ReservedFor("current") != 250 || store.TotalReserved() != 250 {
				t.Errorf("recovery did not atomically replace the snapshot: ready=%v total=%d", store.RecoveryReady(), store.TotalReserved())
			}
		})
	}
}

func TestReserveGroupSnapshotAtomic(t *testing.T) {
	store := NewReservationStore()
	one, two := map[string]int64{}, map[string]int64{}
	const members = 4096
	for i := range members {
		key := fmt.Sprintf("task-%d", i)
		one[key], two[key] = 1, 2
	}
	store.ReserveGroup(one)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 128 {
			store.ReserveGroup(two)
			store.ReserveGroup(one)
		}
	}()
	defer func() { <-done }()
	for range 512 {
		total := store.TotalReserved()
		if total != members && total != 2*members {
			t.Fatalf("group reservation became partially visible: %d", total)
		}
	}
}

func TestReservationRecoverySharedKeyUsesMaximum(t *testing.T) {
	// Panel Jobs repeat one shared reservation key. Listing order must not
	// replace its larger estimate with a smaller one.
	reader := newBudgetFakeClient(t,
		makeJobWithCostLabel("a-larger", "shared", 500, 1),
		makeJobWithCostLabel("z-smaller", "shared", 250, 1),
	)
	store := NewRecoveringReservationStore()
	if err := RederiveReservations(context.Background(), reader, store); err != nil {
		t.Fatal(err)
	}
	if !store.RecoveryReady() || store.TotalReserved() != 500 {
		t.Fatalf("shared reservation depended on Job order: total=%d", store.TotalReserved())
	}
}
