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

// Plan 25-02 Task 2 — TDD RED tests for global TaskReconciler dispatch.
// Tests: listProjectTasks, computeGlobalIndegree, globalDependentsMapper.
// RED until Task 2 implementation is in place.
package controller

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

// makeProjectTask builds a Task with the owner.LabelProject label set.
func makeProjectTask(name, ns, projectName, planRef string, dependsOn []string, phase string) *tideprojectv1alpha3.Task {
	return &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: ns,
			UID:       types.UID("uid-" + name),
			Labels: map[string]string{
				owner.LabelProject: projectName,
			},
		},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:   planRef,
			DependsOn: dependsOn,
		},
		Status: tideprojectv1alpha3.TaskStatus{
			Phase: phase,
		},
	}
}

// A Task without a Stage reference belongs to the removed hierarchy: its
// changes never re-enqueue name-matched dependents, labeled or not.
func TestGlobalDependentsMapper_LegacyTaskEnqueuesNothing(t *testing.T) {
	const ns = "default"
	for _, proj := range []string{"test-proj", ""} {
		taskA := makeProjectTask("task-a", ns, proj, "plan-1", nil, "Succeeded")
		taskB := makeProjectTask("task-b", ns, proj, "plan-1", []string{"task-a"}, "")

		s := fakeSchemeWithAll(t)
		c := fake.NewClientBuilder().WithScheme(s).WithObjects(taskA, taskB).Build()
		r := &TaskReconciler{Client: c, Scheme: s}

		if reqs := r.globalDependentsMapper(context.Background(), taskA); len(reqs) != 0 {
			t.Errorf("project label %q: legacy Task change re-enqueued %v, want none", proj, reqs)
		}
	}
}
