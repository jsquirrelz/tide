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
	"errors"
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestEndpointAdmissionUsesInstallationNamespaceAcrossRoles(t *testing.T) {
	for _, kind := range []JobKind{JobKindPlanner, JobKindExecutor, JobKindVerifier} {
		t.Run(string(kind), func(t *testing.T) {
			ctx := context.Background()
			opts := namedOptions(t, kind)
			parentKind := "Task"
			if kind == JobKindPlanner {
				opts.ParentObj, opts.Task, opts.Level = opts.Project, nil, "project"
				parentKind = "Project"
			}
			var input dispatch.EnvelopeIn
			if err := json.Unmarshal(opts.EnvelopeInJSON, &input); err != nil {
				t.Fatal(err)
			}
			input.Provider.Endpoint.MaxConcurrent = 1
			input.Provider.Endpoint.Namespaces = []string{"test", "other"}
			endpoint := input.Provider.Endpoint.WithDigest()
			input.Provider.Endpoint = &endpoint
			opts.EnvelopeInJSON, _ = json.Marshal(input)
			job, err := BuildJobSpecChecked(opts)
			if err != nil {
				t.Fatal(err)
			}
			job.UID = "local-job"
			job.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(opts.ParentObj, tidev1.GroupVersion.WithKind(parentKind))}
			outside := job.DeepCopy()
			outside.Name, outside.Namespace, outside.UID = "outside", "other", "outside-job"
			scheme := runtime.NewScheme()
			for _, add := range []func(*runtime.Scheme) error{corev1.AddToScheme, batchv1.AddToScheme, tidev1.AddToScheme} {
				if err := add(scheme); err != nil {
					t.Fatal(err)
				}
			}
			secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "inference-key", Namespace: "test"}, Data: map[string][]byte{"api-key": []byte("fixture-key")}}
			objects := []client.Object{opts.Project, secret, outside}
			if opts.Task != nil {
				objects = append(objects, opts.Task)
			}
			base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()
			reader := interceptor.NewClient(base, interceptor.Funcs{List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				var options client.ListOptions
				options.ApplyOptions(opts)
				if options.Namespace != "test" {
					return errors.New("namespaced endpoint inventory was not scoped")
				}
				if err := c.List(ctx, list, opts...); err != nil {
					return err
				}
				list.(metav1.ListInterface).SetResourceVersion("fixture-snapshot")
				return nil
			}})
			admission := &EndpointAdmission{Reader: reader, WatchNamespace: "test", ReadyForDispatch: func() bool { return true }}
			if err := admission.Create(ctx, base, job); err != nil {
				t.Fatalf("namespace-only endpoint admission failed for %s: %v", kind, err)
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil {
				t.Fatal(err)
			}
			if err := admission.CheckExisting(ctx, job); err != nil {
				t.Fatalf("retained local Job could not activate: %v", err)
			}
			candidate := job.DeepCopy()
			candidate.Name, candidate.UID, candidate.ResourceVersion = "second", "", ""
			intents := 0
			if err := admission.CreateWithIntent(ctx, base, candidate, func(context.Context) error { intents++; return nil }); err == nil || intents != 0 {
				t.Fatal("full local endpoint admitted another Job or recorded its intent")
			}
			if err := admission.CheckProviderCapacity(ctx, "other", input.Provider, nil); err == nil || !strings.Contains(err.Error(), "outside the installation namespace") {
				t.Fatal("namespace-only preflight accepted a foreign request")
			}
			foreign := candidate.DeepCopy()
			foreign.Namespace = "other"
			if err := admission.Create(ctx, base, foreign); err == nil || !strings.Contains(err.Error(), "outside the installation namespace") {
				t.Fatal("namespace-only endpoint admitted a foreign Job")
			}
			if err := base.Delete(ctx, job); err != nil {
				t.Fatal(err)
			}
			if err := (&EndpointAdmission{Reader: base}).Create(ctx, base, candidate); err == nil {
				t.Fatal("cluster installation ignored the occupied foreign endpoint slot")
			}
		})
	}
}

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
