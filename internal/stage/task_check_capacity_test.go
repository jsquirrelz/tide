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
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

func taskCheckCapacityFixture(t *testing.T, uid string, parent *tidev1.TaskStageRef) tidev1.Task {
	t.Helper()
	task := tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: uid, Namespace: "test", UID: types.UID(uid)}, Spec: tidev1.TaskSpec{ProjectRef: &tidev1.ScopeRef{Kind: kindProject, Name: "project", UID: "project"}, StageRef: parent}}
	input := tidev1.StageArtifactRef{Path: "task-input.json", Commit: strings.Repeat("b", 40), SHA256: strings.Repeat("c", 64), SourceUID: uid}
	executor, err := NewTaskExecution(&task, input, 1, metav1.NewTime(time.Unix(1000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	executor.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: executor.RequestedAt}
	executor.DispatchStartedAt = new(metav1.NewTime(time.Unix(1001, 0)))
	executor.FinishedAt = new(metav1.NewTime(time.Unix(1002, 0)))
	executor.JobUID, executor.State = uid+"-executor-job", plannerCompleted
	output := input
	output.Path, output.ExecutionID = "out.json", executor.ID
	executor.Output, executor.Settled, executor.SettledCostCents = &output, true, new(int64(37))
	task.Status.StageExecution = executor
	input.Path = "task-check-input.json"
	check, err := NewTaskCheckExecution(&task, input, 1, metav1.NewTime(time.Unix(1003, 0)))
	if err != nil {
		t.Fatal(err)
	}
	task.Status.StageCheckExecution = check
	return task
}

func TestTaskCheckAncestorCapacity(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"outer full", "local full", "Project full", "another Task check", "existing candidate", "unknown sibling", "settled sibling", "sibling before its merge", "merged sibling", "sibling that never merges", "sibling sent back", "sibling finished first", "sibling finished later", "sibling of a replaced revision", "sibling held otherwise", "sibling never checked", "deleting sibling", "other root", "missing historical parent", "active settled", "changed executor", "cycle"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			root := tidev1.ScopeRef{Kind: kindProject, UID: "project"}
			outer := tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "outer", UID: "outer"}, Spec: tidev1.StageSpec{ParentRef: root, Concurrency: &tidev1.StageConcurrency{Verifier: new(int32(1))}}}
			local := tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "local", UID: "local"}, Spec: tidev1.StageSpec{ParentRef: tidev1.ScopeRef{Kind: kindStage, UID: "outer"}, Concurrency: &tidev1.StageConcurrency{Verifier: new(int32(2))}}}
			historical := tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "old", UID: "old"}, Spec: tidev1.StageSpec{ParentRef: tidev1.ScopeRef{Kind: kindStage, UID: "outer"}}}
			parent := &tidev1.TaskStageRef{Name: "local", UID: "local", Revision: 1, PlanDigest: strings.Repeat("a", 64), ChildKey: "candidate"}
			task := taskCheckCapacityFixture(t, "candidate", parent)
			task.Status.StageCheckExecution = nil
			parent = parent.DeepCopy()
			parent.Name, parent.UID, parent.ChildKey = "old", "old", "sibling"
			sibling := taskCheckCapacityFixture(t, "sibling", parent)
			projectLimit, wantError, now := 2, true, time.Unix(1030, 0)
			switch scenario {
			case "local full":
				outer.Spec.Concurrency.Verifier = new(int32(5))
				local.Spec.Concurrency.Verifier = new(int32(1))
				historical.Spec.ParentRef.UID = "local"
			case "Project full":
				outer.Spec.Concurrency.Verifier = new(int32(2))
				projectLimit = 1
			case "another Task check":
				// Incident: both integrate into the run branch. The first to finish outdated
				// the other, and with several siblings the last one ran out of attempts.
				outer.Spec.Concurrency.Verifier = new(int32(2))
			case "existing candidate":
				outer.Spec.Concurrency.Verifier = new(int32(2))
				task = taskCheckCapacityFixture(t, "candidate", task.Spec.StageRef)
				wantError = false
			case "unknown sibling", "settled sibling":
				e := sibling.Status.StageCheckExecution
				e.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: e.RequestedAt}
				e.DispatchStartedAt = new(metav1.NewTime(time.Unix(1004, 0)))
				e.State, e.FinishedAt = plannerUnknown, new(metav1.NewTime(time.Unix(1005, 0)))
				if scenario == "settled sibling" {
					e.Settled, e.SettledCostCents, wantError = true, new(int64(250)), false
				}
			case "sibling before its merge", "merged sibling", "sibling that never merges", "sibling sent back":
				// Incident: the next check began 20 seconds after this one, and the merge took
				// 35. It ran on the old run branch, and was run again.
				e := sibling.Status.StageCheckExecution
				e.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: e.RequestedAt}
				e.DispatchStartedAt = new(metav1.NewTime(time.Unix(1004, 0)))
				e.JobUID, e.State, e.FinishedAt = "sibling-check-job", plannerCompleted, new(metav1.NewTime(time.Unix(1005, 0)))
				output := e.Input
				output.Path, output.ExecutionID = "out.json", e.ID
				e.Output, e.Settled, e.SettledCostCents = &output, true, new(int64(40))
				outer.Spec.Concurrency.Verifier = new(int32(2))
				ready := metav1.Condition{Type: "StageReady", Status: metav1.ConditionFalse, Reason: "TaskAcceptancePending"}
				switch scenario {
				case "merged sibling":
					ready.Status, ready.Reason, wantError = metav1.ConditionTrue, TaskAcceptedReason, false
				case "sibling that never merges":
					now, wantError = now.Add(taskMergeGrace), false
				case "sibling sent back":
					ready.Reason, wantError = "TaskCheckRepairable", false
				}
				sibling.Status.Conditions = []metav1.Condition{ready}
			case "sibling finished first", "sibling finished later", "sibling of a replaced revision", "sibling held otherwise", "sibling never checked":
				// Incident: a Task waited 42 minutes for its check, and one that had finished
				// 13 minutes after it went first. Both had asked again and again, and the
				// other one happened to ask right after the check before them ended.
				outer.Spec.Concurrency.Verifier = new(int32(2))
				historical.Spec.Plan = &tidev1.StagePlanBinding{Revision: 1, Digest: strings.Repeat("a", 64)}
				sibling.Status.StageCheckExecution = nil
				task.Status.StageExecution.FinishedAt = new(metav1.NewTime(time.Unix(1010, 0)))
				switch scenario {
				case "sibling finished later":
					sibling.Status.StageExecution.FinishedAt, wantError = new(metav1.NewTime(time.Unix(1011, 0))), false
				case "sibling of a replaced revision":
					historical.Spec.Plan.Revision, wantError = 2, false
				case "sibling held otherwise":
					sibling.Status.Conditions = []metav1.Condition{{Type: "Waiting", Status: metav1.ConditionTrue, Reason: "ExecutionHeld"}}
					wantError = false
				case "sibling never checked":
					now, wantError = now.Add(taskTurnGrace), false
				}
			case "deleting sibling":
				sibling.DeletionTimestamp = new(metav1.NewTime(time.Unix(1005, 0)))
			case "other root":
				// Another Stage of the Project integrates into the same run branch.
				historical.Spec.ParentRef = root
			case "missing historical parent":
				historical.UID = "replacement"
			case "active settled":
				sibling.Status.StageCheckExecution.Settled = true
			case "changed executor":
				sibling.Status.StageExecution.JobUID = "replacement"
			case "cycle":
				historical.Spec.ParentRef.UID = "old"
			}
			ancestry := &Ancestry{Project: &tidev1.Project{ObjectMeta: metav1.ObjectMeta{UID: "project"}}, Stages: []*tidev1.Stage{&outer, &local}}
			inventory := &ProjectInventory{Stages: []tidev1.Stage{outer, local, historical}, Tasks: []tidev1.Task{task, sibling}}
			err := checkTaskVerifierCapacity(&task, ancestry, inventory, projectLimit, now)
			if (err != nil) != wantError {
				t.Fatalf("capacity err=%v wantError=%v", err, wantError)
			}
			invalid := map[string]bool{"missing historical parent": true, "active settled": true, "changed executor": true, "cycle": true}
			if o, ok := OutcomeOf(err); ok != (wantError && !invalid[scenario]) || ok && o.Reason != "VerifierCapacityFull" {
				t.Fatalf("Task check capacity hold is not a typed wait: %v", err)
			}
		})
	}
}

func TestTaskCheckCountsStageOutcomeOccupancy(t *testing.T) {
	t.Parallel()
	root := tidev1.ScopeRef{Kind: kindProject, Name: "project", UID: "project"}
	outer := tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "outer", Namespace: "test", UID: "outer"}, Spec: tidev1.StageSpec{ProjectRef: root, ParentRef: root, Concurrency: &tidev1.StageConcurrency{Verifier: new(int32(1))}}}
	local := tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "local", Namespace: "test", UID: "local"}, Spec: tidev1.StageSpec{ProjectRef: root, ParentRef: tidev1.ScopeRef{Kind: kindStage, Name: "outer", UID: "outer"}}}
	sibling := tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "sibling", Namespace: "test", UID: "sibling"}, Spec: tidev1.StageSpec{ProjectRef: root, ParentRef: tidev1.ScopeRef{Kind: kindStage, Name: "outer", UID: "outer"}}}
	input := tidev1.StageArtifactRef{Path: outcomeCheckInputPath, Commit: strings.Repeat("b", 40), SHA256: strings.Repeat("c", 64), SourceUID: string(sibling.UID)}
	e, err := NewOutcomeExecution(&sibling, input, tidev1.StageRevisionKey{Revision: 1, PlanDigest: strings.Repeat("d", 64)}, 1, metav1.NewTime(time.Unix(1000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	sibling.Status.VerificationExecution = e
	task := taskCheckCapacityFixture(t, "candidate", &tidev1.TaskStageRef{Name: "local", UID: "local", Revision: 1, PlanDigest: strings.Repeat("a", 64), ChildKey: "candidate"})
	task.Status.StageCheckExecution = nil
	ancestry := &Ancestry{Project: &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "test", UID: "project"}}, Stages: []*tidev1.Stage{&outer, &local}}
	inventory := &ProjectInventory{Stages: []tidev1.Stage{outer, local, sibling}, Tasks: []tidev1.Task{task}}
	if err := checkTaskVerifierCapacity(&task, ancestry, inventory, 3, time.Unix(1030, 0)); err == nil {
		t.Fatal("Task check ignored sibling Stage outcome's occupied ancestor verifier slot")
	}
}
