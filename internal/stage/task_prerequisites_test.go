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
	"errors"
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestPendingSiblingCannotHideSupersededStage(t *testing.T) {
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "project", UID: "p"}}
	parent := projectScope(project)
	branch := func(name string) *tidev1.Stage {
		return &tidev1.Stage{
			ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: name},
			Spec:       tidev1.StageSpec{ProjectRef: parent, ParentRef: parent, Plan: &tidev1.StagePlanBinding{Revision: 1}},
		}
	}
	left, right := branch("left"), branch("right")
	left.UID, right.UID = "a", "b"
	join := branch("join")
	for _, s := range []*tidev1.Stage{left, right} {
		join.Spec.ExecutionDependencies = append(join.Spec.ExecutionDependencies, tidev1.StagePrerequisite{
			Target: tidev1.ScopeRef{Kind: kindStage, Name: s.Name, UID: string(s.UID)}, Evidence: evidenceAccepted, Revision: 1,
		})
	}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Namespace: "ns"}}
	chain := &Ancestry{Project: project, Stages: []*tidev1.Stage{join}}
	// A prerequisite that has not planned yet is pending, not changed; it
	// cannot hide a later sibling's superseded revision either.
	for _, tc := range []struct{ name, stale, unplanned string }{
		{"none", "", ""}, {"left", "left", ""}, {"right", "right", ""},
		{"unplanned left", "", "left"}, {"unplanned left hides no superseded right", "right", "left"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := left.DeepCopy(), right.DeepCopy()
			want := ErrStageAcceptancePending
			for _, scope := range []*tidev1.Stage{a, b} {
				if scope.Name == tc.unplanned {
					scope.Spec.Plan = nil
				}
				if scope.Name == tc.stale {
					scope.Spec.Plan.Revision++
					old := tidev1.StageRevisionKey{Revision: 1}
					scope.Status.Superseded = []tidev1.SupersededStageRevision{{
						Request: tidev1.StageRescope{From: old}, Admission: tidev1.StageAdmissionRecord{Key: old, Seal: strings.Repeat("a", 64)},
					}}
					want = ErrPrerequisiteRevisionChanged
				}
			}
			reader := outcomeSubjectClient(t, []client.Object{a, b})
			err := CheckPendingStagePrerequisites(t.Context(), reader, task, chain)
			if !errors.Is(err, want) {
				t.Fatalf("got %v, want %v", err, want)
			}
		})
	}
}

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
