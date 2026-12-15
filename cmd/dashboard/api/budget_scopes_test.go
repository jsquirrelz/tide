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

package api

import (
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestBudgetEnvelopesFollowSpecAncestorsWithoutDuplicatingSources(t *testing.T) {
	ms := newMilestone("m", "ns", "root", "Running")
	ms.UID = "m-uid"
	ms.Spec.Budget = &tidev1.BudgetEnvelope{AllocatedCents: 2000}
	phase := &tidev1.Phase{ObjectMeta: metav1.ObjectMeta{Name: "ph", Namespace: "ns", UID: "ph-uid"}, Spec: tidev1.PhaseSpec{MilestoneRef: "m", Budget: &tidev1.BudgetEnvelope{AllocatedCents: 1000}}}
	phase.Status.Conditions = []metav1.Condition{{Type: tidev1.ConditionBudgetExhausted, Status: metav1.ConditionTrue, Reason: "SubtreeBudgetExhausted"}}
	plan := newPlan("plan", "ns", "ph", "Running")
	plan.UID = "plan-uid"
	task := newTaskCRD("task", "ns", "plan", "Running", nil, 1)
	task.UID = "task-uid"
	task.Status.LoopStatus.CostCents = 500
	// An auxiliary owner tree must not replace the actual spec-ref billing chain.
	controller := true
	task.OwnerReferences = []metav1.OwnerReference{{Kind: "Project", Name: "root", UID: "root-uid", Controller: &controller}}
	planner := newTaskCRD("planning", "ns", "plan", "Running", nil, 1)
	planner.UID = "planning-uid"
	planner.Spec.Rung = "plan"
	planner.Status.LoopStatus.CostCents = 900
	objects := []dispatchMemberObject{{kind: "Milestone", object: ms}, {kind: "Phase", object: phase}, {kind: "Plan", object: plan}, {kind: "Task", object: task}, {kind: "Task", object: planner}}
	members := map[string]dispatchOwner{"root-uid": {Kind: "Project", UID: "root-uid", Name: "root"}}
	for _, entry := range objects {
		uid := string(entry.object.GetUID())
		members[uid] = dispatchOwner{Kind: entry.kind, Name: entry.object.GetName(), UID: uid}
	}
	obligations := []budget.Obligation{{SourceUID: "task-uid", Cents: 200, LeafExecutor: true}, {SourceUID: "plan-uid", Cents: 100}, {SourceUID: "planning-uid", Cents: 800}}
	rows, note, err := scopeBudgetEnvelopes("task-uid", members, objects, obligations)
	if err != nil || note != "" || len(rows) != 2 {
		t.Fatalf("rows=%+v note=%s err=%v", rows, note, err)
	}
	for _, row := range rows {
		if row.SettledCents != 500 || row.ReservedCents != 200 {
			t.Fatalf("duplicated or lost source: %+v", row)
		}
	}
	if rows[0].Scope.UID != "ph-uid" || rows[0].HeadroomCents != 300 || len(rows[0].Conditions) != 1 || rows[1].HeadroomCents != 1300 {
		t.Fatalf("wrong constraints: %+v", rows)
	}
	delete(members, "m-uid")
	if _, _, err := scopeBudgetEnvelopes("task-uid", members, objects, obligations); err == nil {
		t.Fatal("foreign ancestor accepted")
	}
	members["m-uid"] = dispatchOwner{Kind: "Milestone", Name: "m", UID: "m-uid"}
	plan.Spec.PhaseRef = "missing"
	rows, note, err = scopeBudgetEnvelopes("task-uid", members, objects, obligations)
	if err != nil || note == "" || len(rows) != 0 {
		t.Fatalf("missing native ancestor not disclosed: %+v %s %v", rows, note, err)
	}
}
