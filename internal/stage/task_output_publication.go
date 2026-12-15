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
	"fmt"
	"reflect"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// TaskOutputPublisher publishes a retained executor receipt into execution
// status. Check owns stopped Job/Pod proof, input/endpoint provenance, accounting
// protection and the Project Lease. Publication does not accept work or settle
// usage; the returned transport is the retained evidence for later settlement.
type TaskOutputPublisher struct {
	Reader     client.Reader
	Status     client.SubResourceWriter
	Repository *gogit.Repository
	Check      func(context.Context, *tidev1.Task, dispatch.EnvelopeOut) error
}

func (p TaskOutputPublisher) Ensure(ctx context.Context, expected *tidev1.Task) (*tidev1.Task, dispatch.EnvelopeOut, error) {
	var empty dispatch.EnvelopeOut
	if p.Reader == nil || p.Status == nil || p.Repository == nil || p.Check == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" || expected.Status.StageExecution == nil {
		return nil, empty, fmt.Errorf("task output publication requires observed execution and authority checks")
	}
	ref, out, err := RecoverTaskOutput(ctx, p.Repository, expected)
	if err != nil {
		return nil, empty, err
	}
	next := expected.Status.StageExecution.DeepCopy()
	if next.Output != nil && !reflect.DeepEqual(next.Output, ref) {
		return nil, empty, fmt.Errorf("task published output differs from retained receipt")
	}
	next.Output = ref
	next.State = plannerFailed
	if out.ExitCode == 0 {
		next.State = plannerCompleted
	}
	stamp := metav1.NewTime(out.CompletedAt)
	next.FinishedAt = &stamp
	normalizeTaskExecutionTimes(next)
	store := TaskExecutionStore{Reader: p.Reader, Status: p.Status, Check: func(ctx context.Context, current *tidev1.Task, proposed *tidev1.StageTaskExecution) error {
		// Read against the observed owner each time, including after status storage.
		// A replaced attempt or changed retained reference cannot reuse this outcome.
		actual, err := ReadTaskOutput(ctx, p.Repository, current, *ref)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(proposed, next) || !reflect.DeepEqual(actual, out) {
			return fmt.Errorf("task output changed during publication")
		}
		return p.Check(ctx, current, actual)
	}}
	observed, err := store.Write(ctx, expected, next)
	if err != nil {
		return nil, empty, err
	}
	return observed, out, nil
}
