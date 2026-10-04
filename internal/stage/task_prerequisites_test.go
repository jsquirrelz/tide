package stage

import (
	"context"
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestTaskExecutionBaseRequiresAcceptedPrerequisites(t *testing.T) {
	for _, scenario := range []string{"independent", "Task dependency", "parent dependency", "root dependency", "executor complete", "artifact produced", "Ready condition", "missing base", "invalid base", "cancelled"} {
		t.Run(scenario, func(t *testing.T) {
			repo, project, stages := containingAdmissionFixture(t)
			ancestry := &Ancestry{Project: project, Stages: stages}
			task := &tidev1.Task{}
			dependency := tidev1.StagePrerequisite{Target: tidev1.ScopeRef{Kind: "Task", Name: "prerequisite", UID: "original-uid"}, Revision: 7, Evidence: "accepted"}
			ctx := context.Background()
			switch scenario {
			case "Task dependency", "executor complete", "artifact produced", "Ready condition":
				task.Spec.ExecutionDependencies = []tidev1.StagePrerequisite{dependency}
				// These observations are deliberately insufficient acceptance proof.
				if scenario == "executor complete" {
					task.Status.StageExecution = &tidev1.StageTaskExecution{State: "Completed", Settled: true}
				}
				if scenario == "artifact produced" {
					task.Status.StageExecution = &tidev1.StageTaskExecution{Output: &tidev1.StageArtifactRef{SourceUID: "original-uid"}}
				}
				if scenario == "Ready condition" {
					task.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: metav1.ConditionTrue}}
				}
			case "parent dependency":
				stages[len(stages)-1].Spec.ExecutionDependencies = []tidev1.StagePrerequisite{dependency}
			case "root dependency":
				stages[0].Spec.ExecutionDependencies = []tidev1.StagePrerequisite{dependency}
			case "missing base":
				project.Status.Git.BaseSHA = strings.Repeat("f", 40)
			case "invalid base":
				project.Status.Git.BaseSHA = "main"
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			base, _, err := taskExecutionBase(ctx, nil, repo, task, ancestry)
			if scenario == "independent" {
				if err != nil || base != project.Status.Git.BaseSHA {
					t.Fatalf("independent Task did not select initialized base: %s, %v", base, err)
				}
			} else if err == nil || base != "" {
				t.Fatalf("unready Task selected an executable base: %s, %v", base, err)
			} else if strings.Contains(scenario, "dependency") && (!strings.Contains(err.Error(), "original-uid") || !strings.Contains(err.Error(), "revision 7")) {
				t.Fatalf("hold lost exact prerequisite identity: %v", err)
			}
		})
	}
}
