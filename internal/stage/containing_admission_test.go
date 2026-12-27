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
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

type containingFixtureReader struct {
	client.Client
	changeAfterList bool
	// moveBeforeList lists every object of this kind ("Stage" or "Task") at a
	// newer version than an earlier Get returned: a status write landed between
	// the ancestry read and the inventory list.
	moveBeforeList string
	// moveAfterLists leaves the first lists unmoved, so the move lands after
	// an earlier inventory read completed.
	moveAfterLists int
	// changeProjectWhileFencing moves the Project once the Stage fences begin.
	changeProjectWhileFencing bool
	lists, fences             int
}

func (r *containingFixtureReader) List(ctx context.Context, out client.ObjectList, opts ...client.ListOption) error {
	if err := r.Client.List(ctx, out, opts...); err != nil {
		return err
	}
	out.SetResourceVersion("fixture-list")
	r.lists++
	if r.lists <= r.moveAfterLists {
		return nil
	}
	switch list := out.(type) {
	case *tidev1.StageList:
		for n := range list.Items {
			if r.moveBeforeList == kindStage {
				list.Items[n].ResourceVersion = "moved"
			}
		}
	case *tidev1.TaskList:
		for n := range list.Items {
			if r.moveBeforeList == kindTask {
				list.Items[n].ResourceVersion = "moved"
			}
		}
	}
	return nil
}
func (r *containingFixtureReader) Get(ctx context.Context, key client.ObjectKey, out client.Object, opts ...client.GetOption) error {
	if err := r.Client.Get(ctx, key, out, opts...); err != nil {
		return err
	}
	if r.changeAfterList && r.lists > 0 {
		if _, ok := out.(*tidev1.Stage); ok {
			out.SetResourceVersion("changed")
		}
	}
	if r.lists > 0 {
		switch out.(type) {
		case *tidev1.Stage:
			r.fences++
		case *tidev1.Project:
			if r.changeProjectWhileFencing && r.fences > 0 {
				out.SetResourceVersion("changed")
			}
		}
	}
	return nil
}

func containingAdmissionFixture(t *testing.T, defaults ...*tidev1.StagePolicy) (*gogit.Repository, *tidev1.Project, []*tidev1.Stage) {
	t.Helper()
	return dependentAdmissionFixture(t, nil, defaults...)
}

// dependentAdmissionFixture gives the second child the prerequisites, which it
// plans and runs after.
func dependentAdmissionFixture(t *testing.T, second []ProposalPrerequisite, defaults ...*tidev1.StagePolicy) (*gogit.Repository, *tidev1.Project, []*tidev1.Stage) {
	t.Helper()
	ctx := context.Background()
	var authoredAt []time.Time
	if len(defaults) > 0 {
		authoredAt = []time.Time{time.Unix(1, 0).UTC()}
	}
	repo, dir, base, _ := gitManifestFixture(t, authoredAt...)
	project := rootArtifactProject(base.Commit)
	if len(defaults) > 0 {
		project.Spec.StageDefaults = defaults[0]
	}
	project.ResourceVersion = "1"
	manifest, err := DefaultRootManifest(project)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := PersistDefaultRootManifest(ctx, repo, project, "Fixture", "fixture@example.invalid")
	if err != nil {
		t.Fatal(err)
	}
	policy := ResolvePolicy(PolicyLayer{Policy: project.Spec.StageDefaults})
	digest, err := RootManifestDigest(project, manifest, policy)
	if err != nil {
		t.Fatal(err)
	}
	policyDigest, err := PolicyDigest(policy)
	if err != nil {
		t.Fatal(err)
	}
	key := tidev1.StageRevisionKey{Revision: 1, PlanDigest: digest}
	project.Status.StageRootPending = &tidev1.StageAdmissionRecord{Key: key, Artifact: ref, Manifest: ref, ManifestDigest: ref.SHA256, EffectivePolicyDigest: policyDigest, ChildMode: childModeStages}
	root, err := BuildPendingStage(project, project, key, manifest.Children[0])
	if err != nil {
		t.Fatal(err)
	}
	root.UID, root.ResourceVersion = "root-uid", "2"
	seal, err := MaterializationSeal(projectScope(project), projectScope(project), key, manifest, []ChildBinding{{ChildKey: "root", Scope: tidev1.ScopeRef{Kind: kindStage, Name: root.Name, UID: string(root.UID)}, Revision: 1}})
	if err != nil {
		t.Fatal(err)
	}
	now := metav1.Now()
	project.Status.StageRootAdmission = &tidev1.StageAdmissionRecord{Key: key, Artifact: ref, Manifest: ref, ManifestDigest: ref.SHA256, EffectivePolicyDigest: policyDigest, ChildMode: childModeStages, Seal: seal, AdmittedAt: &now}
	children := &ChildManifest[StageProposal]{ManifestVersion: 1, ChildMode: childModeStages, Children: []ManifestChild[StageProposal]{
		{ChildKey: "first", Spec: &StageProposal{Title: "First", Goal: "Deliver first"}},
		{ChildKey: "second", Spec: &StageProposal{Title: "Second", Goal: "Deliver second", PlanningPrerequisites: second, ExecutionDependencies: second}},
	}}
	raw, err := json.Marshal(children)
	if err != nil {
		t.Fatal(err)
	}
	nestedRef := commitManifestFixture(t, repo, dir, raw, authoredAt...)
	nestedRef.SourceUID = string(root.UID)
	nestedRef.ExecutionID = "planner-execution"
	root.Spec.Plan = &tidev1.StagePlanBinding{Revision: 1, ChildMode: childModeStages, Artifact: nestedRef, ChildrenManifest: nestedRef, Acceptance: []tidev1.StageAcceptanceCriterion{{ID: "done", Description: "Deliver the outcome"}}}
	digest, err = ManifestPlanDigest(root, children, policy)
	if err != nil {
		t.Fatal(err)
	}
	root.Spec.Plan.Digest = digest
	key = tidev1.StageRevisionKey{Revision: 1, PlanDigest: digest}
	root.Status.PendingRevision = &tidev1.StageAdmissionRecord{Key: key, Artifact: nestedRef, Manifest: nestedRef, ManifestDigest: nestedRef.SHA256, EffectivePolicyDigest: policyDigest, ChildMode: childModeStages}
	all := make([]*tidev1.Stage, 0, 1+len(children.Children))
	all = append(all, root)
	bindings := make([]ChildBinding, 0, len(children.Children))
	for _, child := range children.Children {
		scope, err := BuildPendingStage(project, root, key, child)
		if err != nil {
			t.Fatal(err)
		}
		scope.UID = types.UID("nested-" + child.ChildKey)
		scope.ResourceVersion = "3"
		all = append(all, scope)
		bindings = append(bindings, ChildBinding{ChildKey: child.ChildKey, Scope: tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}, Revision: 1})
	}
	if len(second) > 0 {
		pins, err := ResolvePrerequisites(bindings[1].Scope, second, bindings, true)
		if err != nil {
			t.Fatal(err)
		}
		all[2].Spec.PlanningPrerequisites, all[2].Spec.ExecutionDependencies = pins, pins
	}
	seal, err = MaterializationSeal(projectScope(project), tidev1.ScopeRef{Kind: kindStage, Name: root.Name, UID: string(root.UID)}, key, children, bindings)
	if err != nil {
		t.Fatal(err)
	}
	root.Status.AdmittedRevision = &tidev1.StageAdmissionRecord{Key: key, Artifact: nestedRef, Manifest: nestedRef, ManifestDigest: nestedRef.SHA256, EffectivePolicyDigest: policyDigest, ChildMode: childModeStages, Seal: seal, AdmittedAt: &now}
	return repo, project, all
}

func TestContainingAdmissionChecksCompleteSeals(t *testing.T) {
	t.Parallel()
	for _, mutation := range []string{"valid", "missing sibling", "replaced sibling", "root seal", "nested seal", "root policy", "parent plan", "stale read", "moved before list", "moved Project", "unsealed parent", "owner"} {
		t.Run(mutation, func(t *testing.T) {
			t.Parallel()
			repo, project, stages := containingAdmissionFixture(t)
			switch mutation {
			case "missing sibling":
				stages = stages[:2]
			case "replaced sibling":
				stages[2].UID = "replacement-uid"
			case "root seal":
				project.Status.StageRootAdmission.Seal = strings.Repeat("a", 64)
			case "nested seal":
				stages[0].Status.AdmittedRevision.Seal = strings.Repeat("b", 64)
			case "root policy":
				project.Spec.StageDefaults = &tidev1.StagePolicy{Approval: &tidev1.StageApprovalPolicy{Mode: new(approvalModeRequired)}}
			case "parent plan":
				stages[0].Spec.Goal = "Changed parent outcome"
			case "unsealed parent":
				stages[0].Status.AdmittedRevision = nil
			case "owner":
				stages[1].OwnerReferences[0].UID = "foreign-uid"
			}
			scheme := runtime.NewScheme()
			if err := tidev1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			objects := make([]client.Object, 0, 1+len(stages))
			objects = append(objects, project)
			for _, scope := range stages {
				objects = append(objects, scope)
			}
			reader := &containingFixtureReader{Client: fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build(), changeAfterList: mutation == "stale read",
				changeProjectWhileFencing: mutation == "moved Project"}
			if mutation == "moved before list" {
				reader.moveBeforeList = kindStage
			}
			view, err := ReadContainingAdmission(context.Background(), reader, repo, stages[1])
			if mutation != "valid" {
				if err == nil || view != nil {
					t.Fatal("invalid containing admission returned a usable view")
				}
				if mutation == "owner" {
					assertPendingChildCollision(t, err, "Stage "+stages[1].Name+" UID "+string(stages[1].UID))
					return
				}
				requireObservationRace(t, err, mutation == "stale read" || mutation == "moved before list" || mutation == "moved Project")
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if reader.lists != 2 || view.Inventory.Project.ResourceVersion != view.Ancestry.Project.ResourceVersion || len(view.Inventory.Stages) != len(stages) {
				t.Fatal("expected one complete Stage and Task inventory with matching Project version", reader.lists)
			}
			for _, s := range stages {
				if view.Graph.ResourceVersions[string(s.UID)] != s.ResourceVersion {
					t.Fatalf("missing current version for %s", s.Name)
				}
			}
		})
	}
}

// correctedAdmissionFixture is dependentAdmissionFixture after an operator
// rescoped the first child to revision 2. The second child still names revision 1.
func correctedAdmissionFixture(t *testing.T) (*gogit.Repository, *tidev1.Project, []*tidev1.Stage) {
	t.Helper()
	repo, project, stages := dependentAdmissionFixture(t, []ProposalPrerequisite{{ChildKey: "first", Evidence: evidenceAccepted}})
	first, plan := stages[1], stages[0].Spec.Plan.DeepCopy()
	from := tidev1.StageRevisionKey{Revision: 1, PlanDigest: strings.Repeat("a", 64)}
	plan.Revision, plan.Digest, plan.Artifact.ExecutionID, plan.ChildrenManifest.ExecutionID = 2, strings.Repeat("b", 64), "", ""
	first.Spec.Plan = plan
	first.Status.Superseded = []tidev1.SupersededStageRevision{{Request: tidev1.StageRescope{From: from, ToRevision: 2}, Admission: tidev1.StageAdmissionRecord{Key: from, Seal: strings.Repeat("c", 64), AdmittedAt: new(metav1.Now())}}}
	return repo, project, stages
}

func containing(t *testing.T, project *tidev1.Project, stages []*tidev1.Stage) client.Reader {
	t.Helper()
	return &containingFixtureReader{Client: ancestryReader(t, project, stages).(client.Client)}
}

func TestPinsMoveOnlyWhileNothingWasPlannedFromThem(t *testing.T) {
	t.Parallel()
	planner := func(state string, settled bool) *tidev1.StagePlannerExecution {
		return &tidev1.StagePlannerExecution{ID: "planner", State: state, Settled: settled, TargetRevision: 1}
	}
	waiting := func(s *tidev1.Stage) {
		s.Spec.Plan = &tidev1.StagePlanBinding{Revision: 1, Digest: strings.Repeat("d", 64), ChildMode: childModeTasks, Artifact: tidev1.StageArtifactRef{ExecutionID: "planner"}}
		s.Status.PlannerExecution = planner(plannerCompleted, true)
	}
	sentBack := func(s *tidev1.Stage) {
		waiting(s)
		s.Spec.PlanChanges = &tidev1.StagePlanChanges{Target: tidev1.StageRevisionKey{Revision: 1, PlanDigest: s.Spec.Plan.Digest}}
	}
	for _, test := range []struct {
		name   string
		change func(first, second *tidev1.Stage)
		moves  bool
	}{
		{"no plan yet", func(_, _ *tidev1.Stage) {}, true},
		{"plan sent back", func(_, second *tidev1.Stage) { sentBack(second) }, true},
		{"planner started", func(_, second *tidev1.Stage) { second.Status.PlannerExecution = planner(plannerRunning, false) }, false},
		{"plan waits", func(_, second *tidev1.Stage) { waiting(second) }, false},
		{"sent back, planner started", func(_, second *tidev1.Stage) {
			sentBack(second)
			second.Status.PlannerExecution = planner(plannerRunning, false)
		}, false},
		{"sent back after admission", func(_, second *tidev1.Stage) {
			sentBack(second)
			second.Status.AdmittedRevision = &tidev1.StageAdmissionRecord{Key: second.Spec.PlanChanges.Target}
		}, false},
		{"culled", func(_, second *tidev1.Stage) { second.Spec.Cull = &tidev1.StageCull{} }, false},
		{"rescoped itself", func(_, second *tidev1.Stage) { second.Spec.Rescope = &tidev1.StageRescope{} }, false},
		{"the target's planner replaced its own plan", func(first, _ *tidev1.Stage) {
			first.Spec.Plan.Artifact.ExecutionID, first.Status.Superseded = "planner", nil
		}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, project, stages := correctedAdmissionFixture(t)
			first, second := stages[1], stages[2]
			test.change(first, second)
			reader := containing(t, project, stages)
			if err := reader.Get(t.Context(), client.ObjectKeyFromObject(second), second); err != nil {
				t.Fatal(err)
			}
			next := second.DeepCopy()
			moved, err := MovePins(t.Context(), reader, project, next)
			if err != nil || moved != test.moves {
				t.Fatalf("moved %t: %v", moved, err)
			}
			want := second.Spec.DeepCopy()
			if moved {
				want.PlanningPrerequisites[0].Revision, want.ExecutionDependencies[0].Revision = 2, 2
			}
			if !reflect.DeepEqual(want, &next.Spec) {
				t.Fatalf("pins %+v and %+v", next.Spec.PlanningPrerequisites, next.Spec.ExecutionDependencies)
			}
			next.Spec.PlanningPrerequisites[0].Revision, next.Spec.ExecutionDependencies[0].Revision = 2, 2
			if err := ValidateMovedPins(t.Context(), reader, project, second, next); (err == nil) != test.moves {
				t.Fatalf("the move was judged %v", err)
			}
		})
	}
}

func TestMovedPinsAdmitNoOtherChange(t *testing.T) {
	t.Parallel()
	other := tidev1.StagePrerequisite{Target: tidev1.ScopeRef{Kind: kindStage, Name: "other", UID: "other-uid"}, Revision: 1, Evidence: evidenceAccepted}
	for name, forge := range map[string]func(*tidev1.StageSpec){
		"nothing moved": func(s *tidev1.StageSpec) {
			s.PlanningPrerequisites[0].Revision, s.ExecutionDependencies[0].Revision = 1, 1
		},
		"half moved":          func(s *tidev1.StageSpec) { s.ExecutionDependencies[0].Revision = 1 },
		"moved past the plan": func(s *tidev1.StageSpec) { s.PlanningPrerequisites[0].Revision = 3 },
		"weaker evidence":     func(s *tidev1.StageSpec) { s.PlanningPrerequisites[0].Evidence = "plan" },
		"dropped":             func(s *tidev1.StageSpec) { s.ExecutionDependencies = nil },
		"added":               func(s *tidev1.StageSpec) { s.ExecutionDependencies = append(s.ExecutionDependencies, other) },
		"another target":      func(s *tidev1.StageSpec) { s.PlanningPrerequisites[0].Target = other.Target },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo, project, stages := correctedAdmissionFixture(t)
			parent, second := stages[0], stages[2]
			reader := containing(t, project, stages)
			if err := reader.Get(t.Context(), client.ObjectKeyFromObject(second), second); err != nil {
				t.Fatal(err)
			}
			next := second.DeepCopy()
			if moved, err := MovePins(t.Context(), reader, project, next); err != nil || !moved {
				t.Fatal(moved, err)
			}
			check := func() (error, error) {
				members := []*tidev1.Stage{parent, stages[1], next}
				_, _, err := VerifyStageMaterialization(t.Context(), containing(t, project, members), repo, parent)
				return ValidateMovedPins(t.Context(), reader, project, second, next), err
			}
			if write, member := check(); write != nil || member != nil {
				t.Fatalf("the exact move: %v, %v", write, member)
			}
			forge(&next.Spec)
			write, member := check()
			if write == nil {
				t.Fatal("the write was admitted")
			}
			// The parent reads each pin alone, so one that has yet to move is fine.
			if unmoved := name == "nothing moved" || name == "half moved"; (member == nil) != unmoved {
				t.Fatalf("the parent judged its member %v", member)
			}
		})
	}
}

func TestParentReadsAPinThatMovedForward(t *testing.T) {
	t.Parallel()
	_, _, stages := correctedAdmissionFixture(t)
	first := stages[1]
	first.Spec.Plan.Revision = 3
	first.Status.Superseded[0].Request.ToRevision = 3
	first.Status.Superseded[0].Request.From.Revision, first.Status.Superseded[0].Admission.Key.Revision = 2, 2
	kept := stages[2].DeepCopy()
	kept.Name, kept.UID, kept.Spec.Plan = "kept", "kept-uid", first.Spec.Plan.DeepCopy()
	inventory := &ProjectInventory{Stages: []tidev1.Stage{*first, *kept}}
	pin := func(target *tidev1.Stage, revision int64) []tidev1.StagePrerequisite {
		return []tidev1.StagePrerequisite{{Target: tidev1.ScopeRef{Kind: kindStage, Name: target.Name, UID: string(target.UID)}, Revision: revision, Evidence: evidenceAccepted}}
	}
	for name, test := range map[string]struct {
		authored, observed []tidev1.StagePrerequisite
		want               bool
	}{
		"as authored":                       {pin(first, 1), pin(first, 1), true},
		"to the current revision":           {pin(first, 1), pin(first, 3), true},
		"past the current revision":         {pin(first, 1), pin(first, 4), false},
		"backward":                          {pin(first, 2), pin(first, 1), false},
		"to a target that was not replaced": {pin(kept, 1), pin(kept, 3), false},
		"to another target":                 {pin(kept, 1), pin(first, 1), false},
	} {
		child := &tidev1.Stage{Spec: tidev1.StageSpec{PlanningPrerequisites: test.observed}}
		if got := inventory.pinsMovedFrom(child, test.authored, nil); got != test.want {
			t.Errorf("planning pin %s: %t", name, got)
		}
		child = &tidev1.Stage{Spec: tidev1.StageSpec{ExecutionDependencies: test.observed}}
		if got := inventory.pinsMovedFrom(child, nil, test.authored); got != test.want {
			t.Errorf("execution pin %s: %t", name, got)
		}
	}
}
