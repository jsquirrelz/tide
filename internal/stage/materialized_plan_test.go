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
