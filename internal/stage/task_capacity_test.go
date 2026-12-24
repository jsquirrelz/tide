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
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestTaskExecutorAncestorCapacity(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"outer full", "local full", "available", "existing candidate", "unknown sibling", "settled sibling", "other root", "missing historical parent", "active settled", "cycle"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			root := tidev1.ScopeRef{Kind: kindProject, UID: "project"}
			outer := tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "outer", UID: "outer"}, Spec: tidev1.StageSpec{ParentRef: root, Concurrency: &tidev1.StageConcurrency{Executor: new(int32(1))}}}
			local := tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "local", UID: "local"}, Spec: tidev1.StageSpec{ParentRef: tidev1.ScopeRef{Kind: kindStage, UID: "outer"}, Concurrency: &tidev1.StageConcurrency{Executor: new(int32(2))}}}
			historical := tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "old", UID: "old"}, Spec: tidev1.StageSpec{ParentRef: tidev1.ScopeRef{Kind: kindStage, UID: "outer"}}}
			task := tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "candidate", UID: "candidate"}, Spec: tidev1.TaskSpec{StageRef: &tidev1.TaskStageRef{UID: "local"}}}
			sibling := tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "sibling", UID: "sibling"}, Spec: tidev1.TaskSpec{StageRef: &tidev1.TaskStageRef{UID: "old", Revision: 1}}}
			sibling.Status.StageExecution = &tidev1.StageTaskExecution{OwnerUID: "sibling", Parent: *sibling.Spec.StageRef, State: plannerRequested}
			// A full ceiling is a hold that a settlement clears; invalid
			// occupancy or ancestry stays a failure.
			wantError, wantHold := true, false
			switch scenario {
			case "outer full":
				wantHold = true
			case "local full":
				wantHold = true
				outer.Spec.Concurrency.Executor = new(int32(5))
				local.Spec.Concurrency.Executor = new(int32(1))
				historical.Spec.ParentRef.UID = "local"
			case "available":
				outer.Spec.Concurrency.Executor = new(int32(2))
				wantError = false
			case "existing candidate":
				outer.Spec.Concurrency.Executor = new(int32(2))
				task.Status.StageExecution = &tidev1.StageTaskExecution{OwnerUID: "candidate", Parent: *task.Spec.StageRef, State: plannerRunning}
				wantError = false
			case "unknown sibling":
				sibling.Status.StageExecution.State = plannerUnknown
				wantHold = true
			case "settled sibling":
				sibling.Status.StageExecution.State = plannerUnknown
				sibling.Status.StageExecution.Settled = true
				wantError = false
			case "other root":
				historical.Spec.ParentRef = root
				wantError = false
			case "missing historical parent":
				historical.UID = "replacement"
			case "active settled":
				sibling.Status.StageExecution.Settled = true
			case "cycle":
				historical.Spec.ParentRef.UID = "old"
			}
			ancestry := &Ancestry{Project: &tidev1.Project{ObjectMeta: metav1.ObjectMeta{UID: "project"}}, Stages: []*tidev1.Stage{&outer, &local}}
			inventory := &ProjectInventory{Stages: []tidev1.Stage{outer, local, historical}, Tasks: []tidev1.Task{task, sibling}}
			err := checkTaskExecutorCapacity(&task, ancestry, inventory)
			if (err != nil) != wantError {
				t.Fatalf("capacity err=%v wantError=%v", err, wantError)
			}
			if o, held := OutcomeOf(err); held != wantHold || held && (o.Reason != "StageExecutorCapacityFull" || o.After != 5*time.Second) {
				t.Fatalf("capacity err=%v held=%v wantHold=%v", err, held, wantHold)
			}
		})
	}
}
