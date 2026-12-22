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
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestTaskOutputPublication(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"success", "subsecond completion", "failure", "lost status response", "authority lost after storage", "missing receipt", "authority lost", "conflicting published receipt", "stale task"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			w, out, _ := taskOutputFixture(t)
			if scenario == "subsecond completion" {
				out.CompletedAt = out.CompletedAt.Add(123 * time.Millisecond)
			}
			if scenario == "failure" {
				out.ExitCode = 1
				out.TerminalReason = dispatch.TerminalReasonInvalidOutput
			}
			ref, err := w.Persist(ctx, out)
			if err != nil {
				t.Fatal(err)
			}
			scheme := runtime.NewScheme()
			if err := tidev1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1.Task{}).WithObjects(w.Task).Build()
			if err := c.Get(ctx, client.ObjectKeyFromObject(w.Task), w.Task); err != nil {
				t.Fatal(err)
			}
			status := &taskExecutionStatusFault{SubResourceWriter: c.Status()}
			publisher := TaskOutputPublisher{Reader: c, Status: status, Repository: w.Repository, Check: func(context.Context, *tidev1.Task, dispatch.EnvelopeOut) error { return nil }}
			switch scenario {
			case "authority lost after storage":
				checks := 0
				publisher.Check = func(context.Context, *tidev1.Task, dispatch.EnvelopeOut) error {
					checks++
					if checks == 3 {
						return context.Canceled
					}
					return nil
				}
			case "lost status response":
				status.lost = errors.New("lost terminal publication response")
			case "missing receipt":
				scope, err := taskOutputScope(w.Task)
				if err != nil {
					t.Fatal(err)
				}
				if err := w.Repository.Storer.RemoveReference(retainedOutputReference(scope)); err != nil {
					t.Fatal(err)
				}
			case "authority lost":
				publisher.Check = func(context.Context, *tidev1.Task, dispatch.EnvelopeOut) error { return context.Canceled }
			case "conflicting published receipt":
				w.Task.Status.StageExecution.Output = ref.DeepCopy()
				w.Task.Status.StageExecution.Output.SHA256 = "conflict"
				if err := c.Status().Update(ctx, w.Task); err != nil {
					t.Fatal(err)
				}
			case "stale task":
				other := w.Task.DeepCopy()
				other.Labels = map[string]string{"changed": "true"}
				if err := c.Update(ctx, other); err != nil {
					t.Fatal(err)
				}
			}
			actual, usage, err := publisher.Ensure(ctx, w.Task)
			if scenario == "authority lost after storage" {
				if !errors.Is(err, context.Canceled) {
					t.Fatal("post-storage authority loss not surfaced", err)
				}
				publisher.Check = func(context.Context, *tidev1.Task, dispatch.EnvelopeOut) error { return nil }
				actual, usage, err = publisher.Ensure(ctx, w.Task)
			}
			if scenario == "lost status response" {
				if !errors.Is(err, status.lost) {
					t.Fatal("lost response not surfaced", err)
				}
				status.lost = nil
				actual, usage, err = publisher.Ensure(ctx, w.Task)
			}
			switch scenario {
			case "missing receipt", "authority lost", "conflicting published receipt", "stale task":
				if err == nil || status.writes != 0 {
					t.Fatal("invalid publication wrote status", err, status.writes)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			e := actual.Status.StageExecution
			wantState := plannerCompleted
			if out.ExitCode != 0 {
				wantState = plannerFailed
			}
			if e.State != wantState || e.Settled || !reflect.DeepEqual(e.Output, ref) || !e.FinishedAt.Time.Equal(out.CompletedAt.Truncate(time.Second)) || !plannerOutputEqual(t, usage, out) {
				t.Fatal("publication changed receipt or implied settlement")
			}
			if actual.Status.Phase != w.Task.Status.Phase || !reflect.DeepEqual(actual.Status.LoopStatus, w.Task.Status.LoopStatus) {
				t.Fatal("execution publication changed Task outcome/accounting")
			}
			again, _, err := publisher.Ensure(ctx, actual)
			if err != nil || again.ResourceVersion != actual.ResourceVersion || status.writes != 1 {
				t.Fatal("retry rewrote terminal status", err, status.writes)
			}
		})
	}
}
