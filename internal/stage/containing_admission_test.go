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
		{ChildKey: "second", Spec: &StageProposal{Title: "Second", Goal: "Deliver second"}},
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
