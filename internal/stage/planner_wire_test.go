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
	"os"
	"strings"
	"testing"

	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

func TestStagePlannerPythonWirePreservesTypedManifest(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../pkg/dispatch/testdata/stage_planner_envelope.json")
	if err != nil {
		t.Fatal(err)
	}
	var envelope pkgdispatch.EnvelopeOut
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}
	if len(envelope.PlanQuestions) != 1 || !strings.Contains(envelope.PlanQuestions[0], "names no command") {
		t.Fatalf("open questions about the plan were lost: %q", envelope.PlanQuestions)
	}
	if len(envelope.StageProposal) == 0 || len(envelope.ChildCRDs) != 0 || envelope.PlanningArtifact != "" {
		t.Fatal("Stage proposal lost or converted to legacy authoring")
	}
	var proposal struct {
		Version     int               `json:"version"`
		Manifest    json.RawMessage   `json:"manifest"`
		TaskPrompts map[string]string `json:"taskPrompts"`
	}
	if err := json.Unmarshal(envelope.StageProposal, &proposal); err != nil {
		t.Fatal(err)
	}
	manifest, err := DecodeTaskProposals(proposal.Manifest, func(*TaskProposal) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if proposal.Version != 1 || len(manifest.Children) != 1 || proposal.TaskPrompts[manifest.Children[0].Spec.PromptPath] == "" {
		t.Fatal("typed manifest and prompt mapping changed across runtimes")
	}
	encoded, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	var restored pkgdispatch.EnvelopeOut
	if err := json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	expected, err := json.Marshal(envelope.StageProposal)
	if err != nil {
		t.Fatal(err)
	}
	if string(restored.StageProposal) != string(expected) {
		t.Fatal("Stage transport changed during Go round trip")
	}
}
