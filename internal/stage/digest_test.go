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
	"encoding/json"
	"strings"
	"testing"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func digestContent() PlanContent {
	return PlanContent{Goal: "Ship the outcome", ChildMode: "tasks", Policy: ResolvePolicy().Policy,
		Children:              []ChildContent{{ChildKey: "b", Spec: map[string]any{"goal": "second", "commands": []string{"prepare", "check"}}}, {ChildKey: "a", Spec: map[string]any{"goal": "first"}}},
		PlanningPrerequisites: []tidev1alpha3.StagePrerequisite{{Target: tidev1alpha3.ScopeRef{Kind: "Stage", Name: "b", UID: "b"}, Revision: 1, Evidence: "plan"}, {Target: tidev1alpha3.ScopeRef{Kind: "Stage", Name: "a", UID: "a"}, Revision: 1, Evidence: "plan"}},
		Acceptance:            []tidev1alpha3.StageAcceptanceCriterion{{ID: "verified", Description: "All checks pass"}},
	}
}

func TestCanonicalJSONSortsNestedStructsWithoutLosingIntegers(t *testing.T) {
	t.Parallel()
	value := struct {
		Z bool `json:"z"`
		A any  `json:"a"`
	}{true, struct {
		Z string `json:"z"`
		A int64  `json:"a"`
	}{"<&é", 9007199254740993}}
	raw, err := canonicalJSON(value)
	if err != nil || string(raw) != `{"a":{"a":9007199254740993,"z":"<&é"},"z":true}` {
		t.Fatalf("canonical=%s err=%v", raw, err)
	}
	if _, err := canonicalJSON(json.RawMessage(`{"x":1,"x":2}`)); err == nil {
		t.Fatal("duplicate keys accepted")
	}
}

func TestPlanDigestNormalizesSetsWithoutMutatingOrSortingOrderedContent(t *testing.T) {
	t.Parallel()
	input := digestContent()
	first, err := PlanDigest(input)
	if err != nil {
		t.Fatal(err)
	}
	if input.Children[0].ChildKey != "b" || input.PlanningPrerequisites[0].Target.UID != "b" {
		t.Fatal("digest mutated caller order")
	}
	input.Children[0], input.Children[1] = input.Children[1], input.Children[0]
	input.PlanningPrerequisites[0], input.PlanningPrerequisites[1] = input.PlanningPrerequisites[1], input.PlanningPrerequisites[0]
	input.ContextRefs = []tidev1alpha3.StageArtifactRef{}
	second, err := PlanDigest(input)
	if err != nil || second != first {
		t.Fatalf("equivalent set/empty inputs changed digest: %s %s %v", first, second, err)
	}
	input.Children[1].Spec = map[string]any{"goal": "second", "commands": []string{"check", "prepare"}}
	third, err := PlanDigest(input)
	if err != nil || third == first {
		t.Fatal("ordered command change did not change digest")
	}
}

func TestPlanDigestTracksMaterialChanges(t *testing.T) {
	t.Parallel()
	baseline, _ := PlanDigest(digestContent())
	changes := map[string]func(*PlanContent){
		"goal":                  func(p *PlanContent) { p.Goal = "different outcome" },
		"policy":                func(p *PlanContent) { p.Policy.Planning.Enabled = new(false) },
		"prerequisite revision": func(p *PlanContent) { p.PlanningPrerequisites[0].Revision++ },
		"acceptance":            func(p *PlanContent) { p.Acceptance[0].Description = "Additional required check" },
		"child content":         func(p *PlanContent) { p.Children[0].Spec = map[string]any{"goal": "different child"} },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			input := digestContent()
			change(&input)
			got, err := PlanDigest(input)
			if err != nil || got == baseline {
				t.Fatalf("material change missing: %s %v", got, err)
			}
		})
	}
}

func TestPlanDigestRejectsAmbiguousOrOversizedChildren(t *testing.T) {
	t.Parallel()
	input := digestContent()
	input.Children[1].ChildKey = input.Children[0].ChildKey
	if _, err := PlanDigest(input); err == nil {
		t.Fatal("duplicate child key accepted")
	}
	input = digestContent()
	input.PlanningPrerequisites = append(input.PlanningPrerequisites, input.PlanningPrerequisites[0])
	if _, err := PlanDigest(input); err == nil {
		t.Fatal("duplicate prerequisite accepted")
	}
	input = digestContent()
	input.Children[0].Spec = map[string]any{"goal": strings.Repeat("x", 262145)}
	if _, err := PlanDigest(input); err == nil {
		t.Fatal("oversized child content accepted")
	}
	input = digestContent()
	input.Children[0].ChildKey = strings.Repeat("é", 64)
	if _, err := PlanDigest(input); err != nil {
		t.Fatalf("valid UTF-8 character bound rejected: %v", err)
	}
}

func TestPolicyDigestExcludesProvenanceButIncludesBehavior(t *testing.T) {
	t.Parallel()
	first := ResolvePolicy()
	a, err := PolicyDigest(first)
	if err != nil {
		t.Fatal(err)
	}
	first.Sources["planning.enabled"] = PolicySource{Kind: "Stage", Name: "renamed", UID: "other-source"}
	b, err := PolicyDigest(first)
	if err != nil || a != b {
		t.Fatal("provenance changed effective-policy digest")
	}
	first.Policy.Verification.BudgetCents = new(int64(0))
	c, err := PolicyDigest(first)
	if err != nil || c == a {
		t.Fatal("explicit zero cap did not change uncapped policy digest")
	}
}

// Every guard re-encodes the same inputs. A repeated canonicalization is
// answered from memory, as a private copy, and refusals are never remembered.
// Serial: AllocsPerRun counts process-wide allocations and the memo is shared.
func TestCanonicalJSONRemembersEncodingsOfIdenticalInput(t *testing.T) {
	content := digestContent()
	first, err := canonicalJSON(content)
	if err != nil {
		t.Fatal(err)
	}
	uncached := testing.AllocsPerRun(20, func() {
		raw, _ := json.Marshal(content)
		if _, err := canonicalizeJSON(raw); err != nil {
			t.Fatal(err)
		}
	})
	cached := testing.AllocsPerRun(20, func() {
		if _, err := canonicalJSON(content); err != nil {
			t.Fatal(err)
		}
	})
	if cached*2 > uncached {
		t.Fatalf("repeated canonicalization allocated %.0f times; canonicalizing allocates %.0f", cached, uncached)
	}
	remembered, err := canonicalJSON(content)
	if err != nil || string(remembered) != string(first) {
		t.Fatalf("remembered encoding %s differs from %s: %v", remembered, first, err)
	}
	first[0], remembered[0] = 'x', 'x'
	again, err := canonicalJSON(content)
	if err != nil || again[0] != '{' {
		t.Fatalf("a caller's change reached the remembered encoding: %s %v", again, err)
	}
	for range 2 {
		if _, err := canonicalJSON(json.RawMessage(`{"x":1,"x":2}`)); err == nil {
			t.Fatal("duplicate keys accepted")
		}
	}
}

func TestCanonicalMemoStaysWithinItsBound(t *testing.T) {
	t.Parallel()
	memo := newCanonicalMemo(1000)
	for i := range 20 {
		memo.put([32]byte{byte(i)}, []byte(strings.Repeat("a", 100)))
	}
	if memo.size > 1000 {
		t.Fatalf("memo holds %d bytes over a 1000-byte bound", memo.size)
	}
	if _, ok := memo.get([32]byte{19}); !ok {
		t.Fatal("most recent encoding was evicted")
	}
	if _, ok := memo.get([32]byte{0}); ok {
		t.Fatal("oldest encoding was kept past the bound")
	}
	memo.put([32]byte{99}, []byte(strings.Repeat("a", 200)))
	if _, ok := memo.get([32]byte{99}); ok {
		t.Fatal("an encoding over an eighth of the bound was remembered")
	}
}
