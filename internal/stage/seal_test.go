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
	"strings"
	"testing"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func sealFixture() (tidev1alpha3.ScopeRef, tidev1alpha3.ScopeRef, tidev1alpha3.StageRevisionKey, *ChildManifest[manifestTestSpec], []ChildBinding) {
	project := graphProject()
	parent := tidev1alpha3.ScopeRef{Kind: "Stage", Name: "parent", UID: "parent-uid"}
	key := tidev1alpha3.StageRevisionKey{Revision: 7, PlanDigest: strings.Repeat("a", 64)}
	manifest := &ChildManifest[manifestTestSpec]{ManifestVersion: 1, ChildMode: "tasks", Children: []ManifestChild[manifestTestSpec]{{ChildKey: "a", Spec: &manifestTestSpec{Goal: "ship"}}, {ChildKey: "b", Spec: &manifestTestSpec{Goal: "check"}}}}
	bindings := []ChildBinding{{ChildKey: "a", Scope: tidev1alpha3.ScopeRef{Kind: "Task", Name: "a", UID: "a-uid"}, Revision: 7}, {ChildKey: "b", Scope: tidev1alpha3.ScopeRef{Kind: "Task", Name: "b", UID: "b-uid"}, Revision: 7}}
	return project, parent, key, manifest, bindings
}

func TestMaterializationSealHasStableCanonicalIdentity(t *testing.T) {
	t.Parallel()
	project, parent, key, manifest, bindings := sealFixture()
	got, err := MaterializationSeal(project, parent, key, manifest, bindings)
	if err != nil {
		t.Fatal(err)
	}
	// Independently encoded sorted-key JSON/SHA256 vector protects the wire format.
	if got != "fb55978b6c84c07f49db6403ff0d4796bb8e0c735582b496afce3a74c54a705b" {
		t.Fatalf("seal encoding changed: %s", got)
	}
	manifest.Children[0], manifest.Children[1] = manifest.Children[1], manifest.Children[0]
	bindings[0], bindings[1] = bindings[1], bindings[0]
	again, err := MaterializationSeal(project, parent, key, manifest, bindings)
	if err != nil || again != got || manifest.Children[0].ChildKey != "b" || bindings[0].ChildKey != "b" {
		t.Fatalf("order or input mutation changed seal: %s %v", again, err)
	}
}

func TestMaterializationSealBindsMaterialAndIncarnations(t *testing.T) {
	t.Parallel()
	project, parent, key, manifest, bindings := sealFixture()
	original, err := MaterializationSeal(project, parent, key, manifest, bindings)
	if err != nil {
		t.Fatal(err)
	}
	for _, mutation := range []string{"Project", "parent", "revision", "digest", "manifest", "child UID"} {
		t.Run(mutation, func(t *testing.T) {
			p, parent, key, m, b := sealFixture()
			switch mutation {
			case "Project":
				p.UID = "new-project"
			case "parent":
				parent.UID = "new-parent"
			case "revision":
				key.Revision++
			case "digest":
				key.PlanDigest = strings.Repeat("b", 64)
			case "manifest":
				m.Children[0].Spec.Goal = "changed"
			case "child UID":
				b[0].Scope.UID = "replacement-child"
			}
			got, err := MaterializationSeal(p, parent, key, m, b)
			if err != nil || got == original {
				t.Fatalf("changed %s did not rebind seal: %s %v", mutation, got, err)
			}
		})
	}
}

func TestMaterializationSealRequiresExactManifestMembership(t *testing.T) {
	t.Parallel()
	for _, mutation := range []string{"missing", "extra", "wrong key", "wrong kind", "duplicate UID", "duplicate key", "nil spec", "parent UID"} {
		t.Run(mutation, func(t *testing.T) {
			t.Parallel()
			project, parent, key, manifest, bindings := sealFixture()
			switch mutation {
			case "missing":
				bindings = bindings[:1]
			case "extra":
				manifest.Children = manifest.Children[:1]
			case "wrong key":
				bindings[0].ChildKey = "unexpected"
			case "wrong kind":
				bindings[0].Scope.Kind = "Stage"
			case "duplicate UID":
				bindings[1].Scope.UID = bindings[0].Scope.UID
			case "duplicate key":
				manifest.Children[1].ChildKey = "a"
			case "nil spec":
				manifest.Children[0].Spec = nil
			case "parent UID":
				bindings[0].Scope.UID = parent.UID
			}
			if got, err := MaterializationSeal(project, parent, key, manifest, bindings); got != "" || err == nil {
				t.Fatalf("invalid membership sealed: %s %v", got, err)
			}
		})
	}
}

func TestMaterializationSealKeepsNestedPlanRevisionSeparate(t *testing.T) {
	t.Parallel()
	project, parent, key, manifest, bindings := sealFixture()
	manifest.ChildMode = "stages"
	for n := range bindings {
		bindings[n].Scope.Kind = "Stage"
		bindings[n].Revision = 1
	}
	first, err := MaterializationSeal(project, parent, key, manifest, bindings)
	if err != nil {
		t.Fatal(err)
	}
	bindings[0].Revision = 2
	second, err := MaterializationSeal(project, parent, key, manifest, bindings)
	if err != nil || first != second {
		t.Fatalf("nested own-plan revision changed containing UID membership seal: %s %v", second, err)
	}
}

func TestMaterializationSealHandlesRootAndEmptyManifestBindings(t *testing.T) {
	t.Parallel()
	project, _, key, manifest, bindings := sealFixture()
	if got, err := MaterializationSeal(project, project, key, manifest, bindings); got != "" || err == nil {
		t.Fatal("Project root accepted Task children")
	}
	manifest.ChildMode = "stages"
	manifest.Children = []ManifestChild[manifestTestSpec]{}
	// This is only a fingerprint. Empty-work acceptance is not performed here.
	if got, err := MaterializationSeal(project, project, key, manifest, nil); !validDigest(got) || err != nil {
		t.Fatalf("explicit empty manifest fingerprint failed: %s %v", got, err)
	}
	manifest.Children = nil
	if got, err := MaterializationSeal(project, project, key, manifest, nil); got != "" || err == nil {
		t.Fatal("absent child array treated as explicit no-work transport")
	}
}
