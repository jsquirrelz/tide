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
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

type pendingAcceptanceReader struct {
	client.Reader
	fault string
	err   error
}

func (r pendingAcceptanceReader) Get(ctx context.Context, key client.ObjectKey, out client.Object, opts ...client.GetOption) error {
	if r.err != nil {
		return r.err
	}
	if err := r.Reader.Get(ctx, key, out, opts...); err != nil {
		return err
	}
	switch r.fault {
	case "replacement":
		out.SetUID("replacement")
	case "version":
		out.SetResourceVersion("changed")
	case "deleting":
		now := metav1.Now()
		out.SetDeletionTimestamp(&now)
	}
	return nil
}

func TestAcceptancePendingPreservesAuthorityFailures(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	project := tidev1.ScopeRef{Kind: "Project", Name: "project", UID: "project-uid"}
	scope := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "stage", Namespace: "test", UID: "stage-uid", ResourceVersion: "1"}}
	scope.Spec.ProjectRef = project
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: "test", UID: "task-uid", ResourceVersion: "1"}}
	task.Spec.ProjectRef = &project
	api := fake.NewClientBuilder().WithScheme(scheme).WithObjects(scope, task).Build()
	readFailure := errors.New("interrupted authoritative prerequisite read")
	checks := []struct {
		name    string
		pending error
		read    func(client.Reader) error
	}{
		{"Stage", ErrStageAcceptancePending, func(reader client.Reader) error {
			_, _, err := VerifyAcceptedStage(context.Background(), reader, nil, scope)
			return err
		}},
		{"Task", ErrTaskAcceptancePending, func(reader client.Reader) error {
			_, _, err := ObserveAcceptedTask(context.Background(), reader, nil, task)
			return err
		}},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			if err := check.read(api); !errors.Is(err, check.pending) {
				t.Fatal("unchanged unstarted prerequisite did not hold", err)
			}
			if err := check.read(pendingAcceptanceReader{Reader: api, err: readFailure}); !errors.Is(err, readFailure) || errors.Is(err, check.pending) {
				t.Fatal("missing execution hid unavailable authority", err)
			}
			for _, fault := range []string{"replacement", "version"} {
				if err := check.read(pendingAcceptanceReader{Reader: api, fault: fault}); err == nil || errors.Is(err, check.pending) {
					t.Fatal("missing execution hid changed prerequisite identity", fault, err)
				}
			}
			if err := check.read(nil); err == nil || errors.Is(err, check.pending) {
				t.Fatal("unconfigured authority became a normal wait", err)
			}
		})
	}
	if _, _, err := VerifyAcceptedStage(context.Background(), pendingAcceptanceReader{Reader: api, fault: "deleting"}, nil, scope); err == nil || errors.Is(err, ErrStageAcceptancePending) {
		t.Fatal("deleting Stage became a normal prerequisite wait", err)
	}
}
