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

// Shared fixtures for budget unit tests: a fake controller-runtime client and
// Task/Job builders that simulate the reservation sources without a cluster.
package budget

import (
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// newSubtreeFakeClient builds a fake controller-runtime client pre-loaded
// with the provided objects, with both the core and TIDE schemes registered.
func newSubtreeFakeClient(t *testing.T, objs ...client.Object) client.Client {
	t.Helper()
	s := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	if err := tidev1alpha3.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme tidev1alpha3: %v", err)
	}
	return fake.NewClientBuilder().WithScheme(s).WithObjects(reservationFixtureObjects(objs...)...).Build()
}

func makeReservedJob(name, taskUID, level string, active int32, reservedCents string) *batchv1.Job {
	labels := map[string]string{}
	if reservedCents != "" {
		labels[reservedCostLabel] = reservedCents
	}
	if taskUID != "" {
		labels[taskUIDLabel] = taskUID
	}
	if level != "" {
		labels[levelLabel] = level
	}
	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", Labels: labels},
		Status:     batchv1.JobStatus{Active: active},
	}
}
