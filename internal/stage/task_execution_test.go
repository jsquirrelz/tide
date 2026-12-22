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
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

type taskExecutionStatusFault struct {
	client.SubResourceWriter
	lost   error
	writes int
}

func (w *taskExecutionStatusFault) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	w.writes++
	if err := w.SubResourceWriter.Update(ctx, obj, opts...); err != nil {
		return err
	}
	return w.lost
}

func TestTaskExecutionStorage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: "ns", UID: "task-uid"}, Spec: tidev1.TaskSpec{ProjectRef: &tidev1.ScopeRef{Kind: kindProject, Name: "project", UID: "project-uid"}, StageRef: &tidev1.TaskStageRef{Name: "parent", UID: "stage-uid", Revision: 1, PlanDigest: strings.Repeat("a", 64), ChildKey: "work"}}}
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1.Task{}).WithObjects(task).Build()
	if err := c.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
		t.Fatal(err)
	}
	status := &taskExecutionStatusFault{SubResourceWriter: c.Status(), lost: errors.New("lost Task execution status response")}
	store := TaskExecutionStore{Reader: c, Status: status, Check: func(context.Context, *tidev1.Task, *tidev1.StageTaskExecution) error { return nil }}
	input := tidev1.StageArtifactRef{Path: taskInputPath, Commit: strings.Repeat("b", 40), SHA256: strings.Repeat("c", 64), SourceUID: string(task.UID)}
	at := metav1.NewTime(time.Unix(1000, 123).UTC())
	next, err := NewTaskExecution(task, input, 1, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Write(ctx, task, next); !errors.Is(err, status.lost) {
		t.Fatal("lost status response not exposed", err)
	}
	status.lost = nil
	current, err := store.Write(ctx, task, next)
	if err != nil || status.writes != 1 {
		t.Fatal("retry rewrote execution intent", err)
	}
	if current.Status.StageExecution.RequestedAt.Nanosecond() != 0 {
		t.Fatal("request timestamp not normalized")
	}
	assertTaskExecutionRejects(t, store, current, input)
	next = current.Status.StageExecution.DeepCopy()
	next.Reservation = &tidev1.StagePlannerReservation{Cents: 20, ReservedAt: metav1.NewTime(time.Unix(1001, 0))}
	current, err = store.Write(ctx, current, next)
	if err != nil {
		t.Fatal(err)
	}
	next.DispatchStartedAt = &metav1.Time{Time: time.Unix(1002, 0).UTC()}
	current, err = store.Write(ctx, current, next)
	if err != nil {
		t.Fatal(err)
	}
	next.State, next.JobUID = plannerRunning, "job-uid"
	current, err = store.Write(ctx, current, next)
	if err != nil {
		t.Fatal(err)
	}
	next.State, next.FinishedAt = plannerUnknown, &metav1.Time{Time: time.Unix(1003, 0).UTC()}
	current, err = store.Write(ctx, current, next)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := NewTaskExecution(current, input, 2, metav1.NewTime(time.Unix(1004, 0)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Write(ctx, current, retry); err == nil {
		t.Fatal("unsettled predecessor allowed replacement")
	}
	next.Settled = true
	next.SettledCostCents = new(int64(20))
	current, err = store.Write(ctx, current, next)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []*int64{nil, new(int64(21)), new(int64(-1))} {
		changed := current.Status.StageExecution.DeepCopy()
		changed.SettledCostCents = value
		if _, err := store.Write(ctx, current, changed); err == nil {
			t.Fatal("settled cost mutation allowed")
		}
	}
	if _, err := store.Write(ctx, current, retry); err == nil {
		t.Fatal("unarchived settled predecessor allowed replacement")
	}
}

func assertTaskExecutionRejects(t *testing.T, store TaskExecutionStore, current *tidev1.Task, input tidev1.StageArtifactRef) {
	t.Helper()
	for _, mutation := range []string{"owner", "membership", "input", "counter", "running", "job", "output", "settled", "unacknowledged cost", "identity"} {
		t.Run(mutation, func(t *testing.T) {
			next := current.Status.StageExecution.DeepCopy()
			switch mutation {
			case "owner":
				next.OwnerUID = "replacement"
			case "membership":
				next.Parent.PlanDigest = strings.Repeat("d", 64)
			case "input":
				next.Input.SHA256 = strings.Repeat("d", 64)
			case "counter":
				next, _ = NewTaskExecution(current, input, 2, next.RequestedAt)
			case "running":
				next.State, next.JobUID = plannerRunning, "job-uid"
			case "job":
				next.JobUID = "job-uid"
			case "output":
				next.State, next.FinishedAt = plannerCompleted, next.RequestedAt.DeepCopy()
			case "settled":
				next.Settled = true
			case "unacknowledged cost":
				next.SettledCostCents = new(int64(1))
			case "identity":
				next.ID = "other"
			}
			if _, err := store.Write(context.Background(), current, next); err == nil {
				t.Fatal("invalid execution transition accepted")
			}
		})
	}
}
