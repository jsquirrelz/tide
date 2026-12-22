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
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func plannerExecutionFixture(t *testing.T) (PlannerExecutionStore, *publicationTestWriter, *tidev1.Stage, *tidev1.StagePlannerExecution) {
	t.Helper()
	scope := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "stage", Namespace: "default", UID: "stage-uid"}, Spec: tidev1.StageSpec{ProjectRef: tidev1.ScopeRef{Kind: "Project", Name: "project", UID: "project-uid"}}}
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1.Stage{}).WithObjects(scope).Build()
	if err := c.Get(context.Background(), client.ObjectKeyFromObject(scope), scope); err != nil {
		t.Fatal(err)
	}
	input := tidev1.StageArtifactRef{Path: "input.json", Commit: strings.Repeat("a", 40), SHA256: strings.Repeat("b", 64), SourceUID: string(scope.UID)}
	record, err := NewPlannerExecution(scope, input, 1, 1, metav1.NewTime(time.Unix(1000, 0).UTC()))
	if err != nil {
		t.Fatal(err)
	}
	writer := &publicationTestWriter{SubResourceWriter: c.Status(), client: c}
	return PlannerExecutionStore{Reader: c, Status: writer, Check: func(context.Context, *tidev1.Stage, *tidev1.StagePlannerExecution) error { return nil }}, writer, scope, record
}

func TestPlannerExecutionLostResponseAndLifecycle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store, writer, scope, record := plannerExecutionFixture(t)
	lost := errors.New("response lost")
	writer.lost = lost
	if got, err := store.Write(ctx, scope, record); got != nil || !errors.Is(err, lost) {
		t.Fatal("lost response not exposed", err)
	}
	writer.lost = nil
	current, err := store.Write(ctx, scope, record)
	if err != nil || writer.updates != 1 {
		t.Fatal("retry did not recover exact record", err)
	}
	for _, state := range []string{"Running", "Completed", "Settled"} {
		next := current.Status.PlannerExecution.DeepCopy()
		switch state {
		case "Running":
			next.State = "Running"
			next.JobUID = "job-uid"
		case "Completed":
			next.State = "Completed"
			next.FinishedAt = &metav1.Time{Time: time.Unix(1001, 0).UTC()}
			output := next.Input
			output.Path = "output.json"
			output.ExecutionID = next.ID
			next.Output = &output
		case "Settled":
			next.Settled = true
		}
		current, err = store.Write(ctx, current, next)
		if err != nil {
			t.Fatal(state, err)
		}
	}
	// There is no Job in this client; identity and completion survive its absence.
	next, err := NewPlannerExecution(current, record.Input, 1, 2, metav1.NewTime(time.Unix(1002, 0).UTC()))
	if err != nil {
		t.Fatal(err)
	}
	if next.ID == record.ID {
		t.Fatal("new attempt reused identity")
	}
	if _, err = store.Write(ctx, current, next); err != nil {
		t.Fatal("settled replacement rejected", err)
	}
	if scope.Status.PlannerExecution != nil {
		t.Fatal("caller mutated")
	}
}

func TestPlannerExecutionRejectsUnsafeTransitions(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"input", "owner", "counter", "rewind", "job replacement", "early settlement", "missing output", "foreign output", "terminal rewrite", "unsettled replacement"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			store, writer, scope, record := plannerExecutionFixture(t)
			current, err := store.Write(ctx, scope, record)
			if err != nil {
				t.Fatal(err)
			}
			running := record.DeepCopy()
			running.State = "Running"
			running.JobUID = "job-uid"
			current, err = store.Write(ctx, current, running)
			if err != nil {
				t.Fatal(err)
			}
			next := running.DeepCopy()
			switch fault {
			case "input":
				next.Input.SHA256 = strings.Repeat("c", 64)
			case "owner":
				next.OwnerUID = "other"
			case "counter":
				next.Attempt++
			case "rewind":
				next.State = "Requested"
				next.JobUID = ""
			case "job replacement":
				next.JobUID = "other-job"
			case "early settlement":
				next.Settled = true
			case "missing output":
				next.State = "Completed"
				next.FinishedAt = &metav1.Time{Time: time.Unix(1001, 0).UTC()}
			case "foreign output":
				next.State = "Completed"
				next.FinishedAt = &metav1.Time{Time: time.Unix(1001, 0).UTC()}
				out := next.Input
				out.ExecutionID = "other"
				next.Output = &out
			case "terminal rewrite", "unsettled replacement":
				terminal := running.DeepCopy()
				terminal.State = "Unknown"
				terminal.FinishedAt = &metav1.Time{Time: time.Unix(1001, 0).UTC()}
				current, err = store.Write(ctx, current, terminal)
				if err != nil {
					t.Fatal(err)
				}
				next = terminal.DeepCopy()
				if fault == "terminal rewrite" {
					next.State = "Failed"
				} else {
					next, err = NewPlannerExecution(current, record.Input, 1, 2, metav1.NewTime(time.Unix(1002, 0).UTC()))
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			before := writer.updates
			if got, err := store.Write(ctx, current, next); got != nil || err == nil {
				t.Fatal("unsafe transition accepted")
			}
			if writer.updates != before {
				t.Fatal("rejection reached writer")
			}
		})
	}
}

func TestPlannerExecutionFencesAndConflict(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"lease", "conflict", "stale caller"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			store, writer, scope, record := plannerExecutionFixture(t)
			switch fault {
			case "lease":
				store.Check = func(context.Context, *tidev1.Stage, *tidev1.StagePlannerExecution) error {
					return ErrAdmissionLeaseLost
				}
			case "conflict":
				writer.race = true
			case "stale caller":
				scope.ResourceVersion = "stale"
			}
			got, err := store.Write(context.Background(), scope, record)
			if got != nil || err == nil {
				t.Fatal("unfenced write accepted")
			}
			if fault == "conflict" && !apierrors.IsConflict(err) {
				t.Fatal("conflict lost", err)
			}
			var current tidev1.Stage
			if err := writer.client.Get(context.Background(), client.ObjectKeyFromObject(scope), &current); err != nil {
				t.Fatal(err)
			}
			if current.Status.PlannerExecution != nil {
				t.Fatal("rejected attempt persisted")
			}
		})
	}
}

func TestPlannerExecutionIdentityBindsInputs(t *testing.T) {
	t.Parallel()
	_, _, scope, first := plannerExecutionFixture(t)
	same, err := NewPlannerExecution(scope, first.Input, 1, 1, first.RequestedAt)
	if err != nil || !reflect.DeepEqual(first, same) {
		t.Fatal("unstable identity", err)
	}
	input := first.Input
	input.SHA256 = strings.Repeat("c", 64)
	changed, err := NewPlannerExecution(scope, input, 1, 1, first.RequestedAt)
	if err != nil || changed.ID == first.ID {
		t.Fatal("input change not bound", err)
	}
}

func TestPlannerReservationReceiptRecovery(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store, writer, scope, record := plannerExecutionFixture(t)
	current, err := store.Write(ctx, scope, record)
	if err != nil {
		t.Fatal(err)
	}
	reserved := record.DeepCopy()
	reserved.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: metav1.NewTime(time.Unix(1001, 0).UTC())}
	lost := errors.New("reservation response lost")
	writer.lost = lost
	if _, err := store.Write(ctx, current, reserved); !errors.Is(err, lost) {
		t.Fatal("missing lost response", err)
	}
	writer.lost = nil
	current, err = store.Write(ctx, current, reserved)
	if err != nil {
		t.Fatal("reservation recovery failed", err)
	}
	for _, change := range []string{"erase", "amount", "time", "running before dispatch", "dispatch before reservation"} {
		t.Run(change, func(t *testing.T) {
			invalid := reserved.DeepCopy()
			switch change {
			case "erase":
				invalid.Reservation = nil
			case "amount":
				invalid.Reservation.Cents++
			case "time":
				invalid.Reservation.ReservedAt = metav1.NewTime(time.Unix(1002, 0).UTC())
			case "running before dispatch":
				invalid.State = "Running"
				invalid.JobUID = "job"
			case "dispatch before reservation":
				invalid.DispatchStartedAt = &metav1.Time{Time: time.Unix(1000, 0).UTC()}
			}
			if _, err := store.Write(ctx, current, invalid); err == nil {
				t.Fatal("invalid receipt accepted")
			}
		})
	}
	started := reserved.DeepCopy()
	started.DispatchStartedAt = &metav1.Time{Time: time.Unix(1002, 0).UTC()}
	current, err = store.Write(ctx, current, started)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Write(ctx, current, reserved); err == nil {
		t.Fatal("dispatch receipt erased")
	}
	terminal := started.DeepCopy()
	terminal.State = "Unknown"
	terminal.FinishedAt = &metav1.Time{Time: time.Unix(1003, 0).UTC()}
	current, err = store.Write(ctx, current, terminal)
	if err != nil {
		t.Fatal(err)
	}
	// No Job exists in this client. The amount remains available for conservative settlement.
	if current.Status.PlannerExecution.Reservation.Cents != 250 || current.Status.PlannerExecution.Settled {
		t.Fatal("terminal attempt lost its obligation")
	}
	replacement, err := NewPlannerExecution(current, record.Input, 1, 2, metav1.NewTime(time.Unix(1004, 0).UTC()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Write(ctx, current, replacement); err == nil {
		t.Fatal("unsettled reservation replaced")
	}
}
