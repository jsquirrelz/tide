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
	"context"
	"reflect"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestMaterializedStagePlan(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"admitted", "pending", "child planning", "child sent back", "title", "changed goal", "missing", "replaced", "dependencies", "extra", "pending child planning", "pending child sent back", "race", "moved before list"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			repo, project, stages := containingAdmissionFixture(t)
			parent := stages[0]
			seal := parent.Status.AdmittedRevision.Seal
			valid := false
			switch scenario {
			case "admitted":
				valid = true
			case "pending":
				parent.Status.AdmittedRevision = nil
				valid = true
			case "child planning":
				stages[1].Spec.Plan = parent.Spec.Plan.DeepCopy()
				valid = true
			case "pending child planning":
				parent.Status.AdmittedRevision = nil
				stages[1].Spec.Plan = parent.Spec.Plan.DeepCopy()
			case "child sent back", "pending child sent back":
				stages[1].Spec.PlanChanges = &tidev1.StagePlanChanges{Target: tidev1.StageRevisionKey{Revision: 1, PlanDigest: parent.Spec.Plan.Digest}, Feedback: "name the file", Actor: "reviewer", RequestedAt: metav1.Now()}
				if valid = scenario == "child sent back"; !valid {
					parent.Status.AdmittedRevision = nil
				}
			case "extra":
				extra := stages[1].DeepCopy()
				extra.Name, extra.UID, extra.Spec.ParentAdmission.ChildKey = "extra", "extra-uid", "extra"
				stages = append(stages, extra)
			case "title":
				stages[1].Spec.Title = "New display title"
				valid = true
			case "changed goal":
				stages[1].Spec.Goal = "Different outcome"
			case "missing":
				stages = stages[:2]
			case "replaced":
				stages[1].UID = "replacement"
			case "dependencies":
				stages[1].Spec.ExecutionDependencies = []tidev1.StagePrerequisite{{Target: tidev1.ScopeRef{Kind: kindStage, Name: stages[2].Name, UID: string(stages[2].UID)}, Revision: 1, Evidence: "accepted"}}
			}
			before := parent.DeepCopy()
			c := ancestryReader(t, project, stages).(client.Client)
			reader := &containingFixtureReader{Client: c, changeAfterList: scenario == "race"}
			if scenario == "moved before list" {
				// A status write to the parent lands after containing admission
				// read the inventory and before materialization lists it again.
				probe := &containingFixtureReader{Client: c}
				if err := VerifyContainingAdmission(context.Background(), probe, repo, parent); err != nil {
					t.Fatal(err)
				}
				reader.moveBeforeList, reader.moveAfterLists = kindStage, probe.lists
			}
			actual, children, err := VerifyStageMaterialization(context.Background(), reader, repo, parent)
			if valid != (err == nil) {
				t.Fatalf("materialization %s: %v", scenario, err)
			}
			if !valid {
				requireObservationRace(t, err, scenario == "race" || scenario == "moved before list")
			}
			if valid && (actual != seal || len(children) != 2) {
				t.Fatal("incomplete materialization seal or read set")
			}
			if !reflect.DeepEqual(before, parent) {
				t.Fatal("observation mutated parent")
			}
		})
	}
}

// A child whose rescope is still progressing holds materialization until the
// replacement owns admission. A culled child or a completed rescope that cannot
// be verified is a failure, never a hold.
func TestReplacementMemberHoldsOnlyAProgressingRescope(t *testing.T) {
	t.Parallel()
	req := tidev1.StageRescope{RequestID: "drain", From: tidev1.StageRevisionKey{Revision: 1}, ToRevision: 2, Mode: "drain"}
	progress := func(state string) *tidev1.StageRescopeStatus {
		return &tidev1.StageRescopeStatus{RequestID: req.RequestID, From: req.From, ToRevision: req.ToRevision, State: state}
	}
	for _, tc := range []struct {
		name   string
		change func(*tidev1.Stage)
		hold   bool
	}{
		{"unobserved request", func(*tidev1.Stage) {}, true},
		{"draining", func(s *tidev1.Stage) { s.Status.Rescope = progress("Draining") }, true},
		{"planning replacement", func(s *tidev1.Stage) { s.Status.Rescope = progress("Planning") }, true},
		{"earlier request complete", func(s *tidev1.Stage) {
			s.Status.Rescope = progress("Complete")
			s.Status.Rescope.RequestID = "earlier"
		}, true},
		{"complete without retained history", func(s *tidev1.Stage) {
			s.Status.Rescope = progress("Complete")
			s.Status.Rescope.CompletedAt = new(metav1.Now())
		}, false},
		{"culled", func(s *tidev1.Stage) {
			s.Status.Rescope = progress("Draining")
			s.Spec.Cull = &tidev1.StageCull{}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			child := &tidev1.Stage{Spec: tidev1.StageSpec{Rescope: req.DeepCopy()}}
			tc.change(child)
			got, err := verifiedReplacementMember(context.Background(), nil, nil, &tidev1.Stage{}, child)
			o, held := OutcomeOf(err)
			if got != nil || err == nil || held != tc.hold || held && (o.Reason != "ChildRescopeInProgress" || o.After != 10*time.Second) {
				t.Fatalf("got %v, %v (hold %t), want hold %t", got, err, held, tc.hold)
			}
		})
	}
}
