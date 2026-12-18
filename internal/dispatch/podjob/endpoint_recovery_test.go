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

package podjob

import (
	"context"
	"encoding/json"
	"reflect"

	"testing"

	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"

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
			} else if o, ok := stageadmission.OutcomeOf(err); !ok || o.Reason != "ReservationRecoveryPending" {
				t.Errorf("recovery refusal is not a recovery wait: %v", err)
			}
			ready = true
			if err := admission.Create(context.Background(), c, job); err != nil {
				t.Fatalf("ready admission did not create Job: %v", err)
			}
		})
	}
}

func TestEndpointExistingJobValidation(t *testing.T) {
	for _, scenario := range []string{"retained", "full", "overfull", "stale", "replacement", "terminal", "credential missing", "profile mismatch", "recovery", "changed during check", "truncated scan", "oversized scan"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			opts := namedOptions(t, JobKindExecutor)
			opts.Task.Status.Attempt = 1
			job, err := BuildJobSpecChecked(opts)
			if err != nil {
				t.Fatal(err)
			}
			job.UID = "retained-job"
			job.Spec.Suspend = new(true)
			job.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(opts.Task, tidev1.GroupVersion.WithKind("Task"))}
			scheme := runtime.NewScheme()
			for _, add := range []func(*runtime.Scheme) error{corev1.AddToScheme, batchv1.AddToScheme, tidev1.AddToScheme} {
				if err := add(scheme); err != nil {
					t.Fatal(err)
				}
			}
			secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "inference-key", Namespace: "test"}, Data: map[string][]byte{"api-key": []byte("fixture-key")}}
			if scenario == "profile mismatch" {
				job.Labels[EndpointLabel] = "different"
			}
			if scenario == "terminal" {
				job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
			}
			base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(opts.Project, opts.Task, secret, job).Build()
			if err := base.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "stale":
				job.ResourceVersion = "old"
			case "replacement":
				job.UID = "old-job"
			case "credential missing":
				if err := base.Delete(ctx, secret); err != nil {
					t.Fatal(err)
				}
			case "full", "overfull":
				var endpoint dispatch.InferenceEndpoint
				if err := json.Unmarshal([]byte(job.Annotations[EndpointAnnotation]), &endpoint); err != nil {
					t.Fatal(err)
				}
				count := endpoint.MaxConcurrent - 1
				if scenario == "overfull" {
					count++
				}
				for i := 0; i < count; i++ {
					other := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{GenerateName: "other-", Namespace: "other", Labels: map[string]string{EndpointLabel: endpoint.Name}}}
					if err := base.Create(ctx, other); err != nil {
						t.Fatal(err)
					}
				}
			}
			reads := 0
			c := interceptor.NewClient(base, interceptor.Funcs{List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, options ...client.ListOption) error {
				if jobs, ok := list.(*batchv1.JobList); ok {
					var observed client.ListOptions
					observed.ApplyOptions(options)
					if observed.Limit != 4097 {
						t.Fatal("endpoint scan is unbounded")
					}
					switch scenario {
					case "truncated scan":
						jobs.Continue = "more"
						return nil
					case "oversized scan":
						jobs.Items = make([]batchv1.Job, 4097)
						return nil
					}
				}
				return c.List(ctx, list, options...)
			}, Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, options ...client.GetOption) error {
				reads++
				if scenario == "changed during check" {
					if _, ok := obj.(*corev1.Secret); ok {
						var current batchv1.Job
						if err := c.Get(ctx, client.ObjectKeyFromObject(job), &current); err != nil {
							return err
						}
						current.Labels["changed"] = "true"
						if err := c.Update(ctx, &current); err != nil {
							return err
						}
					}
				}
				return c.Get(ctx, key, obj, options...)
			}})
			before := job.DeepCopy()
			admission := &EndpointAdmission{Reader: c, ReadyForDispatch: func() bool { return scenario != "recovery" }}
			err = admission.CheckExisting(ctx, job)
			wantPass := scenario == "retained" || scenario == "full"
			if (err == nil) != wantPass {
				t.Fatalf("validation error=%v, want success=%v", err, wantPass)
			}
			if !reflect.DeepEqual(before, job) {
				t.Fatal("validation mutated supplied Job")
			}
			if scenario == "recovery" && reads != 0 {
				t.Fatal("recovery gate performed API reads")
			}
		})
	}
}
