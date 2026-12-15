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
	"errors"
	"fmt"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestExecutionReadUsesExpandedDependencies(t *testing.T) {
	tasks := []tidev1.Task{{ObjectMeta: metav1.ObjectMeta{Name: "a"}, Spec: tidev1.TaskSpec{PlanRef: "p1"}}, {ObjectMeta: metav1.ObjectMeta{Name: "b"}, Spec: tidev1.TaskSpec{PlanRef: "p2", DependsOn: []string{"a", "p1", "missing"}}}}
	plans := []tidev1.Plan{{ObjectMeta: metav1.ObjectMeta{Name: "p1"}}, {ObjectMeta: metav1.ObjectMeta{Name: "p2"}, Spec: tidev1.PlanSpec{DependsOn: []string{"p1"}}}}
	got, err := ReadExecutionGraph(tasks, plans, nil, nil)
	if err != nil || len(got.Edges) != 1 || len(got.Waves) != 2 || got.Waves[0][0] != "a" || got.Waves[1][0] != "b" || len(got.EmptyReferences) != 1 {
		t.Fatalf("incorrect expanded read: %+v %v", got, err)
	}
	tasks[0].Spec.DependsOn = []string{"b"}
	got, err = ReadExecutionGraph(tasks, plans, nil, nil)
	if err != nil || len(got.Cycle) != 2 || len(got.Waves) != 0 {
		t.Fatalf("cycle received schedule: %+v %v", got, err)
	}
}
func TestExecutionReadStopsDenseFanout(t *testing.T) {
	tasks := make([]tidev1.Task, 130)
	for i := range tasks {
		tasks[i].Name = fmt.Sprintf("task-%d", i)
		tasks[i].Spec.PlanRef = "source"
		if i >= 65 {
			tasks[i].Spec.PlanRef = "target"
		}
	}
	plans := []tidev1.Plan{{ObjectMeta: metav1.ObjectMeta{Name: "source"}}, {ObjectMeta: metav1.ObjectMeta{Name: "target"}, Spec: tidev1.PlanSpec{DependsOn: []string{"source"}}}}
	got, err := ReadExecutionGraph(tasks, plans, nil, nil)
	if !errors.Is(err, ErrExecutionReadBound) || len(got.Edges) != 0 {
		t.Fatalf("dense graph returned partial data: edges=%d err=%v", len(got.Edges), err)
	}
}
