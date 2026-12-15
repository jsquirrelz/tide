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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestMaterializedStagePlan(t *testing.T) {
	for _, scenario := range []string{"admitted", "pending", "child planning", "title", "changed goal", "missing", "replaced", "dependencies", "extra", "pending child planning", "race"} {
		t.Run(scenario, func(t *testing.T) {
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
			actual, children, err := VerifyStageMaterialization(context.Background(), reader, repo, parent)
			if valid != (err == nil) {
				t.Fatalf("materialization %s: %v", scenario, err)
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
