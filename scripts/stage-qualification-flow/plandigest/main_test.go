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

package main

import (
	"encoding/json"
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const children = `{"manifestVersion":1,"childMode":"tasks","children":[{"childKey":"first","spec":{"promptPath":"a08/first.md","filesTouched":["first.txt"],"declaredOutputPaths":["first.txt"]}}]}`

func fixture(t *testing.T) string {
	t.Helper()
	commands := []string{`test "$(cat first.txt)" = "fixture first"`}
	value := map[string]any{
		"project": map[string]any{"metadata": map[string]any{"name": "flow", "uid": "project-uid"},
			"spec": map[string]any{"topologyMode": "stages", "stageDefaults": map[string]any{"verification": map[string]any{"budgetCents": 20}}}},
		"ancestors": []any{
			map[string]any{"metadata": map[string]any{"name": "root", "uid": "root-uid"}},
			map[string]any{"metadata": map[string]any{"name": "shallow", "uid": "shallow-uid"},
				"spec": map[string]any{"policy": map[string]any{"verification": map[string]any{"commands": []string{"false"}}}}},
		},
		"proposal": map[string]any{"title": "shallow", "goal": "PARALLEL_DEPTH_FIRST",
			"policy":                map[string]any{"verification": map[string]any{"commands": commands, "requiredArtifacts": []string{"first.txt"}}},
			"executionDependencies": []any{map[string]any{"target": map[string]any{"kind": "Stage", "name": "deep", "uid": "deep-uid"}, "revision": 1, "evidence": "accepted"}},
			"plan": map[string]any{"revision": 2, "digest": strings.Repeat("0", 64), "childMode": "tasks",
				"artifact":         map[string]any{"path": "a08/plan.json", "commit": strings.Repeat("a", 40), "sha256": strings.Repeat("b", 64), "sourceUID": "project-uid"},
				"childrenManifest": map[string]any{"path": "a08/children.json", "commit": strings.Repeat("a", 40), "sha256": strings.Repeat("c", 64), "sourceUID": "project-uid"},
				"acceptance":       []any{map[string]any{"id": "first", "description": "first.txt passes its check"}}}},
		"manifest": json.RawMessage(children),
	}
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// The replaced Stage's own policy must give way to the proposal's, and the
// execution pin must enter the digest exactly as rescope resolves it.
func TestDigestMatchesRescopeResolution(t *testing.T) {
	got, err := run(strings.NewReader(fixture(t)))
	if err != nil {
		t.Fatal(err)
	}
	commands := []string{`test "$(cat first.txt)" = "fixture first"`}
	artifacts := []string{"first.txt"}
	budget := int64(20)
	policy := stage.ResolvePolicy(
		stage.PolicyLayer{Source: stage.PolicySource{Kind: "Project", Name: "flow", UID: "project-uid"}, Policy: &tidev1.StagePolicy{Verification: &tidev1.StageVerificationPolicy{BudgetCents: &budget}}},
		stage.PolicyLayer{Source: stage.PolicySource{Kind: "Stage", Name: "root", UID: "root-uid"}},
		stage.PolicyLayer{Source: stage.PolicySource{Kind: "Stage", Name: "shallow", UID: "shallow-uid"}, Policy: &tidev1.StagePolicy{Verification: &tidev1.StageVerificationPolicy{Commands: &commands, RequiredArtifacts: &artifacts}}})
	manifest, err := stage.DecodeTaskProposalsWithLimits([]byte(children), nil, func(*stage.TaskProposal) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	scope := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "shallow", UID: "shallow-uid"}, Spec: tidev1.StageSpec{Goal: "PARALLEL_DEPTH_FIRST",
		ExecutionDependencies: []tidev1.StagePrerequisite{{Target: tidev1.ScopeRef{Kind: "Stage", Name: "deep", UID: "deep-uid"}, Revision: 1, Evidence: "accepted"}},
		Plan:                  &tidev1.StagePlanBinding{Revision: 2, ChildMode: "tasks", Acceptance: []tidev1.StageAcceptanceCriterion{{ID: "first", Description: "first.txt passes its check"}}}}}
	want, err := stage.ManifestPlanDigest(scope, manifest, policy)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("digest %s, want %s", got, want)
	}
}

func TestDigestFollowsBehaviourNotDisplay(t *testing.T) {
	base, err := run(strings.NewReader(fixture(t)))
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string][2]string{
		"goal":     {`"goal":"PARALLEL_DEPTH_FIRST"`, `"goal":"PARALLEL_DEPTH_THIRD"`},
		"pin":      {`"revision":1`, `"revision":3`},
		"policy":   {`"requiredArtifacts":["first.txt"]`, `"requiredArtifacts":["third.txt"]`},
		"children": {`"declaredOutputPaths":["first.txt"]`, `"declaredOutputPaths":["third.txt"]`},
	} {
		changed, err := run(strings.NewReader(strings.Replace(fixture(t), change[0], change[1], 1)))
		if err != nil || changed == base {
			t.Errorf("%s: digest %s err %v, want a different digest", name, changed, err)
		}
	}
	retitled, err := run(strings.NewReader(strings.Replace(fixture(t), `"title":"shallow"`, `"title":"renamed"`, 1)))
	if err != nil || retitled != base {
		t.Errorf("a display title changed the digest: %s err %v", retitled, err)
	}
}

func TestRequestRejectsUnknownFieldsAndMissingPlan(t *testing.T) {
	for name, input := range map[string]string{
		"unknown":  strings.Replace(fixture(t), `"manifest":`, `"extra":1,"manifest":`, 1),
		"no plan":  strings.Replace(fixture(t), `"plan":{`, `"budget":null,"x":{`, 1),
		"no chain": strings.Replace(fixture(t), `"ancestors":[`, `"ancestors":[],"ignored":[`, 1),
	} {
		if _, err := run(strings.NewReader(input)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
