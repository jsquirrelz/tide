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

func TestExecutorCapacitySurvivingPods(t *testing.T) {
	for _, scenario := range []string{"orphan running", "orphan pending", "orphan unknown", "orphan deleting", "terminal Job running Pod", "terminal Pod", "live Job and Pod count once", "orphan Pods count one original Job", "replacement Job counts separately", "missing owner holds", "wrong owner API holds", "conflicting UID holds", "conflicting owner name holds", "outside namespace", "existing with orphan overflow"} {
		t.Run(scenario, func(t *testing.T) {
			scheme := runtime.NewScheme()
			if err := batchv1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			if err := corev1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			original := capacityJob("original")
			original.UID, original.ResourceVersion = "original-uid", "1"
			pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "survivor", Namespace: "test", UID: "survivor-uid", Labels: map[string]string{"tideproject.k8s/role": "executor"}, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(original, batchv1.SchemeGroupVersion.WithKind("Job"))}}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
			objects := []client.Object{pod}
			capacity, denied := 1, true
			existing := false
			switch scenario {
			case "orphan pending":
				pod.Status.Phase = corev1.PodPending
			case "orphan unknown":
				pod.Status.Phase = corev1.PodUnknown
			case "orphan deleting":
				pod.DeletionTimestamp, pod.Finalizers = new(metav1.Now()), []string{"retain"}
			case "terminal Job running Pod":
				original.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
				objects = append(objects, original)
			case "terminal Pod":
				pod.Status.Phase, denied = corev1.PodSucceeded, false
			case "live Job and Pod count once":
				objects, capacity, denied = append(objects, original), 2, false
			case "orphan Pods count one original Job":
				second := pod.DeepCopy()
				second.Name, second.UID = "second-survivor", "second-survivor-uid"
				objects, capacity, denied = append(objects, second), 2, false
			case "replacement Job counts separately":
				original.UID = "replacement-uid"
				objects, capacity = append(objects, original), 2
			case "missing owner holds":
				pod.OwnerReferences, capacity = nil, 10
			case "wrong owner API holds":
				pod.OwnerReferences[0].APIVersion, capacity = "unrelated/v1", 10
			case "conflicting UID holds":
				pod.Labels["batch.kubernetes.io/controller-uid"], capacity = "unrelated-uid", 10
			case "conflicting owner name holds":
				pod.OwnerReferences[0].Name, capacity = "unrelated-name", 10
				objects = append(objects, original)
			case "outside namespace":
				pod.Namespace, denied = "other", false
			case "existing with orphan overflow":
				existing = true
				objects = append(objects, original)
				pod.OwnerReferences[0].UID = "other-original-uid"
			}
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()
			a := &EndpointAdmission{Reader: c, ExecutorCapacity: capacity, WatchNamespace: "test"}
			var err error
			if existing {
				err = a.CheckExisting(context.Background(), original)
			} else {
				err = a.Create(context.Background(), c, capacityJob("candidate"))
			}
			if denied != (err != nil) {
				t.Fatalf("%s: denied=%v err=%v", scenario, denied, err)
			}
			if denied && !existing {
				var candidate batchv1.Job
				if err := c.Get(context.Background(), client.ObjectKey{Namespace: "test", Name: "candidate"}, &candidate); err == nil {
					t.Fatal("held admission created candidate Job")
				}
			}
		})
	}
}

func TestExecutorCapacityPodScanFailuresHold(t *testing.T) {
	for _, scenario := range []string{"unavailable", "continued", "over bound"} {
		t.Run(scenario, func(t *testing.T) {
			scheme := runtime.NewScheme()
			_ = batchv1.AddToScheme(scheme)
			_ = corev1.AddToScheme(scheme)
			c := fake.NewClientBuilder().WithScheme(scheme).Build()
			reader := interceptor.NewClient(c, interceptor.Funcs{List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				pods, ok := list.(*corev1.PodList)
				if !ok {
					return c.List(ctx, list, opts...)
				}
				var options client.ListOptions
				options.ApplyOptions(opts)
				if options.Namespace != "test" || options.Limit != 4097 {
					return errors.New("unbounded or unscoped Pod inventory")
				}
				switch scenario {
				case "unavailable":
					return errors.New("Pod inventory unavailable")
				case "continued":
					pods.Continue = "next"
				case "over bound":
					pods.Items = make([]corev1.Pod, 4097)
				}
				return nil
			}})
			if err := (&EndpointAdmission{Reader: reader, ExecutorCapacity: 1, WatchNamespace: "test"}).Create(context.Background(), c, capacityJob("candidate")); err == nil {
				t.Fatal("uncertain Pod inventory admitted executor")
			}
		})
	}
}
