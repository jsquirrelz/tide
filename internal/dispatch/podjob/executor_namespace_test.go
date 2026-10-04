package podjob

import (
	"context"
	"errors"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestExecutorCapacityUsesInstallationNamespace(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := batchv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	outside := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "outside", Namespace: "other", UID: "outside-job", Labels: map[string]string{"tideproject.k8s/role": "executor"}}}
	base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(outside).Build()
	listed := 0
	reader := interceptor.NewClient(base, interceptor.Funcs{List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
		if _, ok := list.(*batchv1.JobList); !ok {
			return c.List(ctx, list, opts...)
		}
		var options client.ListOptions
		options.ApplyOptions(opts)
		if options.Namespace != "test" {
			return errors.New("namespaced executor lookup was not scoped")
		}
		listed++
		return c.List(ctx, list, opts...)
	}})
	a := &EndpointAdmission{Reader: reader, ExecutorCapacity: 1, WatchNamespace: "test"}
	job := capacityJob("first")
	if err := a.Create(context.Background(), base, job); err != nil {
		t.Fatalf("namespaced admission could not use its available worker: %v", err)
	}
	if listed != 1 {
		t.Fatalf("expected one authoritative scoped read, got %d", listed)
	}
	if err := a.Create(context.Background(), base, capacityJob("second")); err == nil {
		t.Fatal("namespaced worker ceiling was not enforced")
	}
	foreign := capacityJob("foreign")
	foreign.Namespace = "other"
	before := listed
	if err := a.Create(context.Background(), base, foreign); err == nil || listed != before {
		t.Fatal("out-of-scope Job reached worker inventory or creation")
	}
	// A cluster installation still sees the original out-of-namespace work.
	cluster := &EndpointAdmission{Reader: base, ExecutorCapacity: 1}
	if err := cluster.Create(context.Background(), base, capacityJob("cluster")); err == nil {
		t.Fatal("cluster admission ignored workers in another namespace")
	}
}
