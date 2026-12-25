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
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

func plannerEnvelopeFixture(t *testing.T) dispatch.EnvelopeOut {
	t.Helper()
	raw, err := os.ReadFile("../../pkg/dispatch/testdata/stage_planner_envelope.json")
	if err != nil {
		t.Fatal(err)
	}
	var out dispatch.EnvelopeOut
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestDecodePlannerEnvelopeValidatesWholeBatch(t *testing.T) {
	t.Parallel()
	out := plannerEnvelopeFixture(t)
	calls := 0
	got, err := DecodePlannerEnvelope(out, nil, func(p *PlannerProposal) error {
		calls++
		if p.Tasks == nil || p.Stages != nil || len(p.Acceptance) != 1 || p.TaskPrompts[p.Tasks.Children[0].Spec.PromptPath] == "" {
			return errors.New("incomplete batch")
		}
		return nil
	})
	if err != nil || got == nil || calls != 1 {
		t.Fatalf("complete proposal: %v, calls=%d", err, calls)
	}
	rejected := errors.New("unsupported capability")
	if got, err := DecodePlannerEnvelope(out, nil, func(*PlannerProposal) error { return rejected }); got != nil || !errors.Is(err, rejected) || ProposalRefused(err) {
		t.Fatal("semantic rejection lost", err)
	}
	if got, err := DecodePlannerEnvelope(out, nil, nil); got != nil || err == nil || ProposalRefused(err) {
		t.Fatal("missing semantic validator accepted")
	}
}

func TestDecodePlannerEnvelopeRejectsPartialAndMalformedProposals(t *testing.T) {
	t.Parallel()
	for _, mutation := range []string{"legacy", "failed", "wrong version", "missing prompt", "extra prompt", "empty manifest", "duplicate acceptance", "no acceptance", "field case", "duplicate JSON", "unicode bytes", "manifest limit", "bad evidence", "trailing JSON"} {
		t.Run(mutation, func(t *testing.T) {
			t.Parallel()
			out := plannerEnvelopeFixture(t)
			var wire plannerProposalWire
			if err := json.Unmarshal(out.StageProposal, &wire); err != nil {
				t.Fatal(err)
			}
			var limits *tidev1.StageLimits
			switch mutation {
			case "legacy":
				out.PlanningArtifact = "legacy plan"
			case "failed":
				out.ExitCode = 1
			case "wrong version":
				out.APIVersion = "dispatch.invalid/v9"
			case "missing prompt":
				wire.TaskPrompts = nil
			case "extra prompt":
				wire.TaskPrompts["extra.md"] = "unrelated"
			case "empty manifest":
				wire.Manifest = json.RawMessage(`{"manifestVersion":1,"childMode":"tasks","children":[]}`)
				wire.TaskPrompts = nil
			case "duplicate acceptance":
				wire.Acceptance = append(wire.Acceptance, wire.Acceptance[0])
			case "no acceptance":
				wire.Acceptance = nil
			case "unicode bytes":
				wire.PlanningMarkdown = strings.Repeat("é", 40000)
			case "manifest limit":
				limits = &tidev1.StageLimits{MaxManifestBytes: new(int32(32))}
			case "bad evidence":
				wire.Acceptance[0].CheckRefs = []tidev1.StageArtifactRef{{Path: "../escape", Commit: strings.Repeat("a", 40), SHA256: strings.Repeat("b", 64), SourceUID: "source"}}
			}
			raw, err := json.Marshal(wire)
			if err != nil {
				t.Fatal(err)
			}
			switch mutation {
			case "field case":
				raw = []byte(strings.Replace(string(raw), `"acceptance"`, `"Acceptance"`, 1))
			case "duplicate JSON":
				raw = []byte(strings.Replace(string(raw), `"version":1`, `"version":1,"version":1`, 1))
			case "trailing JSON":
				raw = append(raw, []byte(` {}`)...)
			}
			out.StageProposal = raw
			calls := 0
			got, err := DecodePlannerEnvelope(out, limits, func(*PlannerProposal) error { calls++; return nil })
			if got != nil || err == nil || calls != 0 {
				t.Fatalf("invalid proposal reached semantic validation: got=%v err=%v calls=%d", got, err, calls)
			}
			// An envelope that carries no proposal has none to refuse.
			if envelope := mutation == "legacy" || mutation == "failed" || mutation == "wrong version"; ProposalRefused(err) == envelope {
				t.Fatalf("refusal=%t for %v", !envelope, err)
			}
		})
	}
}

func TestRefuseProposal(t *testing.T) {
	t.Parallel()
	cause := errors.New("cause")
	if err := RefuseProposal(cause); !ProposalRefused(err) || !errors.Is(err, cause) || err.Error() != cause.Error() {
		t.Fatalf("refusal lost its cause: %v", err)
	}
	if declared := Wait("TestWait", time.Second, cause); RefuseProposal(declared) != declared { //nolint:errorlint // the same outcome, not one like it
		t.Fatal("a declared outcome became a refusal")
	}
	if err := fmt.Errorf("stage: %w", RefuseProposal(cause)); !ProposalRefused(err) || ProposalRefused(errors.Join(err, errors.New("lease release failed"))) {
		t.Fatal("a wrapped refusal was lost, or one hid another failure")
	}
	if RefuseProposal(nil) != nil || ProposalRefused(nil) || ProposalRefused(cause) {
		t.Fatal("an unmarked error is a refusal")
	}
}

func TestDecodePlannerNoWorkStillRequiresEvidenceValidation(t *testing.T) {
	t.Parallel()
	out := plannerEnvelopeFixture(t)
	var wire plannerProposalWire
	if err := json.Unmarshal(out.StageProposal, &wire); err != nil {
		t.Fatal(err)
	}
	wire.Manifest = json.RawMessage(`{"manifestVersion":1,"childMode":"stages","children":[]}`)
	wire.TaskPrompts = nil
	wire.NoWork = &tidev1.StageNoWork{Reason: "Outcome already satisfied", EvidenceRefs: []tidev1.StageArtifactRef{{Path: "result.md", Commit: strings.Repeat("a", 40), SHA256: strings.Repeat("b", 64), SourceUID: "prior-evidence"}}}
	raw, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	out.StageProposal = raw
	missingEvidence := errors.New("evidence is not present in the bound repository")
	got, err := DecodePlannerEnvelope(out, nil, func(*PlannerProposal) error { return missingEvidence })
	if got != nil || !errors.Is(err, missingEvidence) {
		t.Fatal("no-work bypassed evidence validation", err)
	}
}
