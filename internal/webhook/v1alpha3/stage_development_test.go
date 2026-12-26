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

package v1alpha3

import (
	"context"
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestStageDevelopmentWebhookNamespaceBoundary(t *testing.T) {
	ctx := context.Background()
	const namespace = "qualification"
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: namespace, UID: "project-uid"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	ref := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	stage := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "stage", Namespace: namespace, UID: "stage-uid"}, Spec: tidev1.StageSpec{ProjectRef: ref, ParentRef: ref, ParentAdmission: tidev1.StageParentAdmission{Revision: 1, PlanDigest: strings.Repeat("a", 64), ChildKey: "root"}, Title: "Outcome", Goal: "Verify the outcome", Plan: &tidev1.StagePlanBinding{Revision: 2, Digest: strings.Repeat("b", 64), ChildMode: "tasks"}}}
	stage.Status.AdmittedRevision = &tidev1.StageAdmissionRecord{Key: tidev1.StageRevisionKey{Revision: 2, PlanDigest: stage.Spec.Plan.Digest}}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: namespace, UID: "task-uid"}, Spec: tidev1.TaskSpec{ProjectRef: &ref, StageRef: &tidev1.TaskStageRef{Name: stage.Name, UID: string(stage.UID), Revision: 2, PlanDigest: stage.Spec.Plan.Digest, ChildKey: "task"}}}
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	reader := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, stage).Build()
	pv := &ProjectCustomValidator{StageAdmissionEnabled: true, StageAdmissionNamespace: namespace}
	sv := &StageCustomValidator{Reader: reader, StageAdmissionEnabled: true, StageAdmissionNamespace: namespace}
	tv := &TaskCustomValidator{Reader: reader, StageAdmissionEnabled: true, StageAdmissionNamespace: namespace}
	t.Run("empty scope remains disabled", func(t *testing.T) {
		if _, err := (&ProjectCustomValidator{StageAdmissionEnabled: true}).ValidateCreate(ctx, project); err == nil {
			t.Fatal("empty development scope enabled admission")
		}
		if _, err := sv.ValidateCreate(ctx, nil); err == nil {
			t.Fatal("nil Stage admitted")
		}
	})
	t.Run("in-scope references remain authoritative", func(t *testing.T) {
		if _, err := pv.ValidateCreate(ctx, project); err != nil {
			t.Fatal(err)
		}
		if _, err := sv.ValidateCreate(ctx, stage); err != nil {
			t.Fatal(err)
		}
		if _, err := tv.ValidateCreate(ctx, task); err != nil {
			t.Fatal(err)
		}
		changed := stage.DeepCopy()
		changed.Spec.ProjectRef.UID = "replaced-project"
		changed.Spec.ParentRef.UID = "replaced-project"
		if _, err := sv.ValidateCreate(ctx, changed); err == nil {
			t.Fatal("development admission waived Project identity")
		}
		changedTask := task.DeepCopy()
		changedTask.Spec.StageRef.Revision++
		if _, err := tv.ValidateCreate(ctx, changedTask); err == nil {
			t.Fatal("development admission waived parent revision")
		}
	})
	t.Run("foreign admission held but recovery writable", func(t *testing.T) {
		foreignProject := project.DeepCopy()
		foreignStage := stage.DeepCopy()
		foreignTask := task.DeepCopy()
		foreignProject.Namespace, foreignStage.Namespace, foreignTask.Namespace = "outside", "outside", "outside"
		_, pe := pv.ValidateCreate(ctx, foreignProject)
		_, se := sv.ValidateCreate(ctx, foreignStage)
		_, te := tv.ValidateCreate(ctx, foreignTask)
		for kind, err := range map[string]error{"Project": pe, "Stage": se, "Task": te} {
			if err == nil || !strings.Contains(err.Error(), "admission is disabled") {
				t.Fatalf("foreign %s admission was not held: %v", kind, err)
			}
		}
		updatedProject := foreignProject.DeepCopy()
		updatedProject.Status.Budget.CostSpentCents = 10
		if _, err := pv.ValidateUpdate(ctx, foreignProject, updatedProject); err != nil {
			t.Fatalf("foreign settlement write held: %v", err)
		}
		updatedStage := foreignStage.DeepCopy()
		updatedStage.Status.ObservedGeneration++
		if _, err := sv.ValidateUpdate(ctx, foreignStage, updatedStage); err != nil {
			t.Fatalf("foreign Stage recovery held: %v", err)
		}
		updatedStage.Status.AdmittedRevision.Key.Revision++
		if _, err := sv.ValidateUpdate(ctx, foreignStage, updatedStage); err == nil {
			t.Fatal("foreign Stage published a new seal")
		}
		updatedTask := foreignTask.DeepCopy()
		updatedTask.Status.Attempt++
		if _, err := tv.ValidateUpdate(ctx, foreignTask, updatedTask); err != nil {
			t.Fatalf("foreign Task recovery held: %v", err)
		}
		updatedTask.Spec.PromptPath = "new-material"
		if _, err := tv.ValidateUpdate(ctx, foreignTask, updatedTask); err == nil {
			t.Fatal("foreign Task material update admitted")
		}
		legacy := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Namespace: "outside"}, Spec: tidev1.TaskSpec{PlanRef: "legacy-plan"}}
		if _, err := tv.ValidateCreate(ctx, legacy); err == nil {
			t.Fatal("development scope admitted a Task outside a Stage")
		}
	})
}

func TestStageAdmitsPlanChangesAloneAndOnlyWhileApprovalIsPending(t *testing.T) {
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "scope", UID: "p"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	ref := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	digest := strings.Repeat("a", 64)
	project.Status.StageRootAdmission = &tidev1.StageAdmissionRecord{Key: tidev1.StageRevisionKey{Revision: 1, PlanDigest: digest}, Seal: strings.Repeat("b", 64)}
	artifact := func(path string) tidev1.StageArtifactRef {
		return tidev1.StageArtifactRef{Path: path, Commit: strings.Repeat("c", 40), SHA256: strings.Repeat("d", 64), SourceUID: "r", ExecutionID: "producer"}
	}
	key := tidev1.StageRevisionKey{Revision: 1, PlanDigest: strings.Repeat("e", 64)}
	root := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "root", Namespace: project.Namespace, UID: "r"}, Spec: tidev1.StageSpec{
		ProjectRef: ref, ParentRef: ref, ParentAdmission: tidev1.StageParentAdmission{Revision: 1, PlanDigest: digest, ChildKey: "root"}, Goal: "Review",
		Policy: &tidev1.StagePolicy{Approval: &tidev1.StageApprovalPolicy{Mode: new("required")}},
		Plan:   &tidev1.StagePlanBinding{Revision: key.Revision, Digest: key.PlanDigest, ChildMode: "tasks", Artifact: artifact("plan.md"), ChildrenManifest: artifact("manifest.json")},
	}}
	policy, err := stageadmission.PolicyDigest(stageadmission.ResolvePolicy((&stageadmission.Ancestry{Project: project, Stages: []*tidev1.Stage{root}}).PolicyLayers()...))
	if err != nil {
		t.Fatal(err)
	}
	root.Status.PendingRevision = &tidev1.StageAdmissionRecord{Key: key, Artifact: root.Spec.Plan.Artifact, Manifest: root.Spec.Plan.ChildrenManifest, ManifestDigest: root.Spec.Plan.ChildrenManifest.SHA256, EffectivePolicyDigest: policy, ChildMode: "tasks"}
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	requested := root.DeepCopy()
	requested.Spec.PlanChanges = &tidev1.StagePlanChanges{Target: key, Feedback: "declare the dependency", Actor: "reviewer", RequestedAt: metav1.Now()}
	admitted := root.DeepCopy()
	admitted.Status.AdmittedRevision = admitted.Status.PendingRevision.DeepCopy()
	for _, test := range []struct {
		name     string
		old, new *tidev1.Stage
		mutate   func(*tidev1.Stage)
		want     string
	}{
		// This fixture retains no plan. The controller scenario "plan sent back"
		// takes an accepted request through the same webhook.
		{name: "request", old: root, new: requested, mutate: func(*tidev1.Stage) {}, want: "read the retained plan"},
		{name: "request that also changes the goal", old: root, new: requested, mutate: func(s *tidev1.Stage) { s.Spec.Goal = "weaker" }, want: "cannot change the proposal"},
		{name: "request for another digest", old: root, new: requested, mutate: func(s *tidev1.Stage) { s.Spec.PlanChanges.Target.PlanDigest = digest }, want: "waits for approval"},
		{name: "request after admission", old: admitted, new: requested, mutate: func(*tidev1.Stage) {}, want: "tide rescope"},
		{name: "withdrawn request", old: requested, new: root, mutate: func(*tidev1.Stage) {}, want: "cannot be withdrawn"},
		{name: "rewritten request", old: requested, new: requested, mutate: func(s *tidev1.Stage) { s.Spec.PlanChanges.Feedback = "something else" }, want: "already requested"},
	} {
		t.Run(test.name, func(t *testing.T) {
			v := StageCustomValidator{Reader: fake.NewClientBuilder().WithScheme(scheme).WithObjects(project.DeepCopy(), test.old.DeepCopy()).Build(), WorkspaceRoot: t.TempDir(), StageAdmissionEnabled: true, StageAdmissionNamespace: project.Namespace}
			var old tidev1.Stage
			if err := v.Reader.Get(t.Context(), client.ObjectKeyFromObject(test.old), &old); err != nil {
				t.Fatal(err)
			}
			next := old.DeepCopy()
			next.Spec = *test.new.Spec.DeepCopy()
			test.mutate(next)
			if _, err := v.ValidateUpdate(t.Context(), &old, next); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want %q", err, test.want)
			}
		})
	}
	if _, err := (&StageCustomValidator{StageAdmissionEnabled: true, StageAdmissionNamespace: project.Namespace}).ValidateCreate(t.Context(), requested); err == nil {
		t.Fatal("a new Stage arrived with a request to change its plan")
	}
}

func TestSealedStagePlannerPublication(t *testing.T) {
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "scope", UID: "p"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	ref := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	digest := strings.Repeat("a", 64)
	project.Status.StageRootAdmission = &tidev1.StageAdmissionRecord{Key: tidev1.StageRevisionKey{Revision: 1, PlanDigest: digest}, Seal: strings.Repeat("b", 64)}
	root := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "root", Namespace: project.Namespace, UID: "r"}, Spec: tidev1.StageSpec{
		ProjectRef: ref, ParentRef: ref, ParentAdmission: tidev1.StageParentAdmission{Revision: 1, PlanDigest: digest, ChildKey: "root"}, Goal: "Review",
	}}
	artifact := func(path string) tidev1.StageArtifactRef {
		return tidev1.StageArtifactRef{Path: path, Commit: strings.Repeat("c", 40), SHA256: strings.Repeat("d", 64), SourceUID: string(root.UID), ExecutionID: "producer"}
	}
	now := metav1.Now()
	root.Status.PlannerExecution = &tidev1.StagePlannerExecution{ID: "producer", OwnerUID: string(root.UID), TargetRevision: 1,
		State: "Completed", Settled: true, Reservation: &tidev1.StagePlannerReservation{}, JobUID: "job", DispatchStartedAt: &now, FinishedAt: &now, Output: new(artifact("output.json"))}
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	reader := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, root).Build()
	v := StageCustomValidator{Reader: reader, StageAdmissionEnabled: true, StageAdmissionNamespace: project.Namespace}
	proposed := root.DeepCopy()
	proposed.Spec.Plan = &tidev1.StagePlanBinding{Revision: 1, Digest: strings.Repeat("e", 64), ChildMode: "tasks", Artifact: artifact("plan.md"),
		ChildrenManifest: artifact("manifest.json"), Acceptance: []tidev1.StageAcceptanceCriterion{{ID: "review", Description: "Verify output"}}}
	if _, err := v.ValidateUpdate(t.Context(), root, proposed); err != nil {
		t.Fatalf("legitimate planner publication blocked: %v", err)
	}
	for _, mutate := range []func(*tidev1.Stage){
		func(s *tidev1.Stage) { s.Spec.Goal = "Changed" },
		func(s *tidev1.Stage) { s.Spec.Plan.Revision++ },
		func(s *tidev1.Stage) { s.Spec.Plan.ChildrenManifest.ExecutionID = "other" },
	} {
		changed := proposed.DeepCopy()
		mutate(changed)
		if _, err := v.ValidateUpdate(t.Context(), root, changed); err == nil {
			t.Errorf("accepted changed publication %+v", changed.Spec)
		}
	}
}
