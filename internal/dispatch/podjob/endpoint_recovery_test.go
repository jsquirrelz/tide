package podjob

import (
	"context"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func TestEndpointAdmissionWaitsForRecovery(t *testing.T) {
	for _, named := range []bool{false, true} {
		t.Run(map[bool]string{false: "legacy", true: "named"}[named], func(t *testing.T) {
			opts := namedOptions(t, JobKindExecutor)
			opts.Task.Status.Attempt = 1
			if !named {
				opts.EnvelopeInJSON = nil
			}
			job, err := BuildJobSpecChecked(opts)
			if err != nil {
				t.Fatal(err)
			}
			job.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(opts.Task, tidev1.GroupVersion.WithKind("Task"))}
			scheme := runtime.NewScheme()
			for _, add := range []func(*runtime.Scheme) error{corev1.AddToScheme, batchv1.AddToScheme, tidev1.AddToScheme} {
				if err := add(scheme); err != nil {
					t.Fatal(err)
				}
			}
			secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "inference-key", Namespace: "test"}, Data: map[string][]byte{"api-key": []byte("fixture-key")}}
			base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(opts.Project, opts.Task, secret).Build()
			calls := 0
			c := interceptor.NewClient(base, interceptor.Funcs{
				Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
					calls++
					return c.Get(ctx, key, obj, opts...)
				},
				Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
					calls++
					return c.Create(ctx, obj, opts...)
				},
			})
			ready := false
			admission := &EndpointAdmission{Reader: c, ReadyForDispatch: func() bool { return ready }}
			if err := admission.Create(context.Background(), c, job); err == nil || calls != 0 {
				t.Errorf("admission touched credentials or Jobs during recovery: calls=%d err=%v", calls, err)
			}
			ready = true
			if err := admission.Create(context.Background(), c, job); err != nil {
				t.Fatalf("ready admission did not create Job: %v", err)
			}
		})
	}
}
