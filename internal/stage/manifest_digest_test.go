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
	"reflect"
	"testing"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func manifestDigestFixture() (*tidev1alpha3.Stage, *ChildManifest[StageProposal]) {
	parent := &tidev1alpha3.Stage{Spec: tidev1alpha3.StageSpec{Title: "Parent", Goal: "Deliver", Plan: &tidev1alpha3.StagePlanBinding{Revision: 1, ChildMode: "stages", Acceptance: []tidev1alpha3.StageAcceptanceCriterion{{ID: "verified", Description: "Tests pass"}}}}}
	manifest := &ChildManifest[StageProposal]{ManifestVersion: 1, ChildMode: "stages", Children: []ManifestChild[StageProposal]{{ChildKey: "a", Spec: &StageProposal{Title: "A", Goal: "Build", ExecutionDependencies: []ProposalPrerequisite{{ChildKey: "c", Evidence: "accepted"}, {ChildKey: "b", Evidence: "accepted"}}}}, {ChildKey: "b", Spec: &StageProposal{Title: "B", Goal: "Prepare"}}, {ChildKey: "c", Spec: &StageProposal{Title: "C", Goal: "Check"}}}}
	return parent, manifest
}

func TestManifestPlanDigestExcludesTitlesAndNormalizesDependencies(t *testing.T) {
	t.Parallel()
	parent, manifest := manifestDigestFixture()
	before := append([]ProposalPrerequisite(nil), manifest.Children[0].Spec.ExecutionDependencies...)
	first, err := ManifestPlanDigest(parent, manifest, ResolvePolicy())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, manifest.Children[0].Spec.ExecutionDependencies) {
		t.Fatal("digest sorted caller dependencies")
	}
	parent.Spec.Title = "Renamed"
	manifest.Children[0].Spec.Title = "Renamed child"
	refs := manifest.Children[0].Spec.ExecutionDependencies
	refs[0], refs[1] = refs[1], refs[0]
	manifest.Children[0], manifest.Children[2] = manifest.Children[2], manifest.Children[0]
	second, err := ManifestPlanDigest(parent, manifest, ResolvePolicy())
	if err != nil || first != second {
		t.Fatalf("display/order changed digest: %s %s %v", first, second, err)
	}
	manifest.Children[0].Spec.Goal = "Different behavior"
	third, err := ManifestPlanDigest(parent, manifest, ResolvePolicy())
	if err != nil || third == first {
		t.Fatal("behavior change did not invalidate digest")
	}
}

func TestManifestPlanDigestTracksTaskAndPolicyBehavior(t *testing.T) {
	t.Parallel()
	parent, _ := manifestDigestFixture()
	parent.Spec.Plan.ChildMode = "tasks"
	manifest := &ChildManifest[TaskProposal]{ManifestVersion: 1, ChildMode: "tasks", Children: []ManifestChild[TaskProposal]{{ChildKey: "work", Spec: &TaskProposal{PromptPath: "work.json", FilesTouched: []string{"a.go", "b.go"}, DeclaredOutputPaths: []string{"out.txt"}}}}}
	baseline, err := ManifestPlanDigest(parent, manifest, ResolvePolicy())
	if err != nil {
		t.Fatal(err)
	}
	manifest.Children[0].Spec.PromptPath = "changed.json"
	changed, err := ManifestPlanDigest(parent, manifest, ResolvePolicy())
	if err != nil || changed == baseline {
		t.Fatal("Task prompt change missing from digest")
	}
	manifest.Children[0].Spec.PromptPath = "work.json"
	policy := ResolvePolicy()
	policy.Policy.Verification.Enabled = new(false)
	changed, err = ManifestPlanDigest(parent, manifest, policy)
	if err != nil || changed == baseline {
		t.Fatal("effective policy change missing from digest")
	}
}

func TestManifestPlanDigestRejectsIncompleteOrMismatchedManifest(t *testing.T) {
	t.Parallel()
	for _, failure := range []string{"nil parent", "nil manifest", "nil children", "nil spec", "version", "mode", "duplicate key", "dependency"} {
		t.Run(failure, func(t *testing.T) {
			t.Parallel()
			parent, manifest := manifestDigestFixture()
			switch failure {
			case "nil parent":
				parent = nil
			case "nil manifest":
				manifest = nil
			case "nil children":
				manifest.Children = nil
			case "nil spec":
				manifest.Children[0].Spec = nil
			case "version":
				manifest.ManifestVersion = 2
			case "mode":
				manifest.ChildMode = "tasks"
				parent.Spec.Plan.ChildMode = "tasks"
			case "duplicate key":
				manifest.Children[1].ChildKey = "a"
			case "dependency":
				manifest.Children[0].Spec.ExecutionDependencies[0].Evidence = "plan"
			}
			if got, err := ManifestPlanDigest(parent, manifest, ResolvePolicy()); got != "" || err == nil {
				t.Fatalf("invalid digest accepted: %s %v", got, err)
			}
		})
	}
}
