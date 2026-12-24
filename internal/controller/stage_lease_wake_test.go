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

package controller

import (
	"context"
	"testing"
	"time"

	coordinationv1 "k8s.io/api/coordination/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
)

// testAdmissionLeaseStore is the store a test holds a Project admission Lease
// through. Its clock is frozen at construction, so the holder's own ownership
// checks never see its claim expire however slowly the host runs, and its
// duration is the maximum, so a reconciler on the wall clock observes the
// claim live for five minutes. Only Release frees the Lease. A test that
// exercises expiry injects its own stepped clock instead.
func testAdmissionLeaseStore(reader client.Reader, writer client.Writer) stageadmission.AdmissionLeaseStore {
	now := time.Now()
	return stageadmission.AdmissionLeaseStore{Reader: reader, Writer: writer, Duration: 300 * time.Second, Now: func() time.Time { return now }}
}

func TestLeaseWakeQueueRequeuesContendedReconcilesOnRelease(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := coordinationv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "default", UID: "lease-wake-project"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	// The fake API server assigns no UID; the Lease store pins one.
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project).WithInterceptorFuncs(interceptor.Funcs{
		Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			obj.SetUID("lease-wake-lease")
			return c.Create(ctx, obj, opts...)
		},
	}).Build()
	// A frozen clock keeps the holder's ten-second claim live however slowly
	// the host reaches each contender; only Release frees the Lease.
	now := time.Now()
	store := stageadmission.AdmissionLeaseStore{Reader: c, Writer: c, Duration: 10 * time.Second, Now: func() time.Time { return now }}
	holder, err := store.Acquire(context.Background(), project, "holder")
	if err != nil {
		t.Fatal(err)
	}
	queue := make(leaseWakeQueue, 4)
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "task"}}
	stage := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "stage"}}
	for _, object := range []client.Object{task, stage} {
		kind := "Task"
		if _, ok := object.(*tidev1.Stage); ok {
			kind = "Stage"
		}
		ctx := queue.with(context.Background(), kind, object)
		if _, err := store.Acquire(ctx, project, object.GetName()); err != stageadmission.ErrAdmissionLeaseBusy { //nolint:errorlint // callers compare identity
			t.Fatal(err)
		}
	}
	if len(queue) != 0 {
		t.Fatalf("%d wakes queued while the Lease was held", len(queue))
	}
	// Each release requeues the longest waiting contender, in turn.
	for _, want := range []string{"task", "stage"} {
		if err := holder.Release(context.Background()); err != nil {
			t.Fatal(err)
		}
		woken := map[string]bool{}
		for len(queue) > 0 {
			woken[(<-queue).Object.GetName()] = true
		}
		if !woken[want] || len(woken) != 1 {
			t.Fatalf("release requeued %v, want only %s", woken, want)
		}
		if holder, err = store.Acquire(context.Background(), project, "holder"); err != nil {
			t.Fatal(err)
		}
	}
	if err := holder.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := (leaseWakeQueue)(nil).with(context.Background(), "Task", task); got != context.Background() {
		t.Fatal("a reconciler with no queue registered a wake")
	}
}
