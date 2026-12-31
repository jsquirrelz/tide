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
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestPendingSiblingCannotHideSupersededStage(t *testing.T) {
	t.Parallel()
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
			unplanned := join.DeepCopy()
			unplanned.Spec.PlanningPrerequisites = join.Spec.ExecutionDependencies
			if err := CheckPendingPlanningPrerequisites(t.Context(), reader, unplanned, chain); err != nil {
				t.Fatal("existing plan was deferred")
			}
			unplanned.Spec.Plan = nil
			if err := CheckPendingPlanningPrerequisites(t.Context(), reader, unplanned, chain); !errors.Is(err, want) {
				t.Fatalf("planner got %v, want %v", err, want)
			}
			unplanned.Status.PlannerExecution = &tidev1.StagePlannerExecution{}
			if err := CheckPendingPlanningPrerequisites(t.Context(), reader, unplanned, chain); err != nil {
				t.Fatal("planner recovery was deferred")
			}
			err := CheckPendingPrerequisites(t.Context(), reader, task, chain)
			if !errors.Is(err, want) {
				t.Fatalf("got %v, want %v", err, want)
			}
		})
	}
}

// A dependent whose prerequisite Task is still running or awaiting its check
// holds without the Project Lease: under the Lease it could only wait too, and
// taking it would delay the very work it waits for. Any prerequisite this read
// cannot classify is left to the Lease-held check, so the hold never hides its
// reason, and an accepted prerequisite never holds by itself.
func TestPendingTaskPrerequisiteHoldsWithoutLease(t *testing.T) {
	t.Parallel()
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "project", UID: "p"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	scope := projectScope(project)
	parent := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "parent", UID: "s"}, Spec: tidev1.StageSpec{ProjectRef: scope, ParentRef: scope, Plan: &tidev1.StagePlanBinding{Revision: 1, ChildMode: childModeTasks, Digest: strings.Repeat("a", 64)}}}
	prerequisite := func(name string) *tidev1.Task {
		return &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: name, UID: types.UID(name + "-uid")}, Spec: tidev1.TaskSpec{ProjectRef: &scope, StageRef: &tidev1.TaskStageRef{Name: parent.Name, UID: string(parent.UID), Revision: 1, PlanDigest: parent.Spec.Plan.Digest, ChildKey: name}}}
	}
	pin := func(task *tidev1.Task) tidev1.StagePrerequisite {
		return tidev1.StagePrerequisite{Target: tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, Revision: 1, Evidence: evidenceAccepted}
	}
	accepted := metav1.Condition{Type: "StageReady", Status: metav1.ConditionTrue, Reason: TaskAcceptedReason}
	for _, tc := range []struct {
		name string
		edit func(first, second *tidev1.Task, deps []tidev1.StagePrerequisite) []tidev1.StagePrerequisite
		want error
	}{
		{"unstarted", nil, ErrTaskAcceptancePending},
		{"executor running", func(first, _ *tidev1.Task, deps []tidev1.StagePrerequisite) []tidev1.StagePrerequisite {
			first.Status.StageExecution = &tidev1.StageTaskExecution{State: "Running"}
			return deps
		}, ErrTaskAcceptancePending},
		{"awaiting check", func(first, _ *tidev1.Task, deps []tidev1.StagePrerequisite) []tidev1.StagePrerequisite {
			first.Status.StageExecution = &tidev1.StageTaskExecution{State: plannerCompleted, Settled: true}
			first.Status.StageCheckExecution = &tidev1.StageTaskCheckExecution{State: "Running"}
			return deps
		}, ErrTaskAcceptancePending},
		{"accepted", func(first, _ *tidev1.Task, deps []tidev1.StagePrerequisite) []tidev1.StagePrerequisite {
			first.Status.Conditions = []metav1.Condition{accepted}
			return deps
		}, nil},
		{"accepted join waits on running sibling", func(first, second *tidev1.Task, deps []tidev1.StagePrerequisite) []tidev1.StagePrerequisite {
			first.Status.Conditions = []metav1.Condition{accepted}
			return append(deps, pin(second))
		}, ErrTaskAcceptancePending},
		{"retired without activation", func(first, _ *tidev1.Task, deps []tidev1.StagePrerequisite) []tidev1.StagePrerequisite {
			first.Status.StageExecution = &tidev1.StageTaskExecution{State: plannerUnknown, Settled: true, ActivationExpired: true, JobUID: "bound"}
			return deps
		}, ErrTaskAcceptancePending},
		{"late activity after expiry", func(first, _ *tidev1.Task, deps []tidev1.StagePrerequisite) []tidev1.StagePrerequisite {
			first.Status.StageExecution = &tidev1.StageTaskExecution{State: plannerUnknown, Settled: true, ActivationExpired: true, JobUID: "bound"}
			first.Status.Conditions = []metav1.Condition{{Type: "TaskActivationUncertain", Status: metav1.ConditionTrue}}
			return deps
		}, nil},
		{"ordinary unknown", func(first, _ *tidev1.Task, deps []tidev1.StagePrerequisite) []tidev1.StagePrerequisite {
			first.Status.StageExecution = &tidev1.StageTaskExecution{State: plannerUnknown, Settled: true, JobUID: "bound"}
			return deps
		}, nil},
		{"failed executor", func(first, _ *tidev1.Task, deps []tidev1.StagePrerequisite) []tidev1.StagePrerequisite {
			first.Status.StageExecution = &tidev1.StageTaskExecution{State: "Failed", Settled: true}
			return deps
		}, nil},
		{"replaced UID", func(_, _ *tidev1.Task, deps []tidev1.StagePrerequisite) []tidev1.StagePrerequisite {
			deps[0].Target.UID = "replaced-uid"
			return deps
		}, nil},
		{"changed revision cannot hide behind a running sibling", func(_, second *tidev1.Task, deps []tidev1.StagePrerequisite) []tidev1.StagePrerequisite {
			deps[0].Revision = 2
			return append(deps, pin(second))
		}, nil},
		{"culled parent", func(first, _ *tidev1.Task, deps []tidev1.StagePrerequisite) []tidev1.StagePrerequisite {
			first.Spec.StageRef.Name, first.Spec.StageRef.UID = "culled", "culled-uid"
			return deps
		}, nil},
		{"Tidepool reducer", func(first, _ *tidev1.Task, deps []tidev1.StagePrerequisite) []tidev1.StagePrerequisite {
			first.Spec.Tidepool = &tidev1.TidepoolSpec{}
			return deps
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first, second := prerequisite("first"), prerequisite("second")
			culled := parent.DeepCopy()
			culled.Name, culled.UID = "culled", "culled-uid"
			culled.Spec.Cull = &tidev1.StageCull{Target: tidev1.StageRevisionKey{Revision: 1}}
			deps := []tidev1.StagePrerequisite{pin(first)}
			if tc.edit != nil {
				deps = tc.edit(first, second, deps)
			}
			dependent := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "dependent", UID: "dependent-uid"}, Spec: tidev1.TaskSpec{ExecutionDependencies: deps}}
			reader := outcomeSubjectClient(t, []client.Object{project, parent, culled, first, second})
			err := CheckPendingPrerequisites(t.Context(), reader, dependent, &Ancestry{Project: project})
			if tc.want == nil && err != nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

// A child created for its parent's current revision before the parent sealed
// it holds without the Project Lease: under the Lease it could only learn the
// same, and sibling Tasks that took the Lease to learn it starved the seal.
// Every other shape is left to the Lease-held admission check, which alone
// reports it.
func TestUnsealedParentHoldsChildWithoutLease(t *testing.T) {
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "project", UID: "p"}}
	scope := projectScope(project)
	digest := strings.Repeat("a", 64)
	sealed := func(revision int64, planDigest string) *tidev1.StageAdmissionRecord {
		return &tidev1.StageAdmissionRecord{Key: tidev1.StageRevisionKey{Revision: revision, PlanDigest: planDigest}, Seal: strings.Repeat("c", 64)}
	}
	for _, tc := range []struct {
		name string
		edit func(parent *tidev1.Stage, task *tidev1.Task)
		hold bool
	}{
		{"unsealed", nil, true},
		{"earlier revision sealed", func(parent *tidev1.Stage, task *tidev1.Task) {
			parent.Status.AdmittedRevision = sealed(1, strings.Repeat("b", 64))
			parent.Spec.Plan.Revision, task.Spec.StageRef.Revision = 2, 2
		}, true},
		{"sealed", func(parent *tidev1.Stage, _ *tidev1.Task) { parent.Status.AdmittedRevision = sealed(1, digest) }, false},
		{"Task of an earlier revision", func(parent *tidev1.Stage, _ *tidev1.Task) { parent.Spec.Plan.Revision = 2 }, false},
		{"Task of another plan", func(_ *tidev1.Stage, task *tidev1.Task) { task.Spec.StageRef.PlanDigest = strings.Repeat("b", 64) }, false},
		{"no plan", func(parent *tidev1.Stage, _ *tidev1.Task) { parent.Spec.Plan = nil }, false},
		{"culled parent", func(parent *tidev1.Stage, _ *tidev1.Task) {
			parent.Spec.Cull = &tidev1.StageCull{Target: tidev1.StageRevisionKey{Revision: 1}}
		}, false},
		{"not a Stage Task", func(_ *tidev1.Stage, task *tidev1.Task) { task.Spec.StageRef = nil }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "parent", UID: "s"}, Spec: tidev1.StageSpec{ProjectRef: scope, ParentRef: scope, Plan: &tidev1.StagePlanBinding{Revision: 1, ChildMode: childModeTasks, Digest: digest}}}
			task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "task", UID: "t"}, Spec: tidev1.TaskSpec{ProjectRef: &scope, StageRef: &tidev1.TaskStageRef{Name: parent.Name, UID: string(parent.UID), Revision: 1, PlanDigest: digest, ChildKey: "task"}}}
			if tc.edit != nil {
				tc.edit(parent, task)
			}
			// A child Stage of the same revision, as one with a supplied plan.
			child := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "child", UID: "c"}, Spec: tidev1.StageSpec{ProjectRef: scope, ParentRef: tidev1.ScopeRef{Kind: kindStage, Name: parent.Name, UID: string(parent.UID)}}}
			if ref := task.Spec.StageRef; ref != nil {
				child.Spec.ParentAdmission = tidev1.StageParentAdmission{Revision: ref.Revision, PlanDigest: ref.PlanDigest, ChildKey: "child"}
			}
			for name, err := range map[string]error{
				"Task":  CheckTaskParentSealed(task, &Ancestry{Project: project, Stages: []*tidev1.Stage{parent}}),
				"Stage": CheckStageParentSealed(child, &Ancestry{Project: project, Stages: []*tidev1.Stage{parent, child}}),
			} {
				if !tc.hold {
					if err != nil {
						t.Fatalf("%s: held a shape the Lease-held check must report: %v", name, err)
					}
					continue
				}
				if o, ok := OutcomeOf(err); !ok || o.Reason != "ParentRevisionUnsealed" || !errors.Is(err, ErrParentRevisionUnsealed) {
					t.Fatalf("%s: got %v, want a ParentRevisionUnsealed hold", name, err)
				}
			}
		})
	}
	root := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "root", UID: "r"}, Spec: tidev1.StageSpec{ProjectRef: scope, ParentRef: scope}}
	if err := CheckStageParentSealed(root, &Ancestry{Project: project, Stages: []*tidev1.Stage{root}}); err != nil {
		t.Fatalf("a root Stage has no parent Stage seal to wait for: %v", err)
	}
}

func TestTaskExecutionBaseRequiresAcceptedPrerequisites(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"independent", "Task dependency", "parent dependency", "root dependency", "executor complete", "artifact produced", "Ready condition", "missing base", "invalid base", "cancelled"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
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
