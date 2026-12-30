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

package dispatch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func stageCheckEvidenceFixture(t *testing.T) []StageCheckRequirement {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "stage_check_evidence_golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	var evidence []StageCheckRequirement
	if err := decoder.Decode(&evidence); err != nil {
		t.Fatal(err)
	}
	return evidence
}

// The worker's records and these types share one fixture. The worker's test builds
// the same records and compares them with it.
func TestStageCheckEvidenceGolden(t *testing.T) {
	evidence := stageCheckEvidenceFixture(t)
	encoded, err := json.Marshal(evidence)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join("testdata", "stage_check_evidence_golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	if json.Unmarshal(encoded, &got) != nil || json.Unmarshal(raw, &want) != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Go dropped or renamed evidence: %s", encoded)
	}
	if err := ValidateStageCheckEvidence(evidence, VerdictApproved); err != nil {
		t.Fatal(err)
	}
}

func TestStageCheckEvidenceDeniesApproval(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		change func(*StageCheckRequirement)
		// refused is why an approval is refused. Evidence that is only bad news
		// stands when the check asked for changes; damaged evidence never does.
		refused string
		damaged bool
	}{
		{"conflict", func(r *StageCheckRequirement) { r.Observations[1].Outcome = StageCheckConflicts }, "although its evidence conflicts", false},
		{"test that cannot tell", func(r *StageCheckRequirement) {
			r.Observations[1].Kind, r.Observations[1].Outcome = "loose assertion", StageCheckOpen
		}, "although its evidence open", false},
		{"conflict of a test", func(r *StageCheckRequirement) { r.Observations[0].Outcome = StageCheckConflicts }, "although its evidence conflicts", false},
		{"guessed value", func(r *StageCheckRequirement) {
			r.Observations[1].Outside, r.Observations[1].Guessed = "the city's register", "how the parts are joined"
		}, "nothing but the work itself states what the city's register expects", false},
		{"code that was not run", func(r *StageCheckRequirement) { r.Observations[0].Kind = "not run" }, "nobody compared", true},
		{"nothing observed", func(r *StageCheckRequirement) { r.Unobserved[0].Outcome = StageCheckOpen }, "nothing shows sentence 3", false},
		{"never compared", func(r *StageCheckRequirement) { r.Observations[1].Outcome = "" }, "nobody compared", true},
		{"admitted difference", func(r *StageCheckRequirement) { r.Observations[0].Differs = "another reason" }, "nobody compared", true},
		{"loose test", func(r *StageCheckRequirement) { r.Observations[0].Kind = "loose assertion" }, "nobody compared", true},
		{"sentence left out", func(r *StageCheckRequirement) { r.Unobserved = nil }, "leaves out sentence 3", true},
		{"unknown sentence", func(r *StageCheckRequirement) { r.Observations[0].Sentences = []int{4} }, "unknown sentence", true},
		{"unknown kind", func(r *StageCheckRequirement) { r.Observations[0].Kind = "claim" }, "incomplete observation", true},
		{"unknown outcome", func(r *StageCheckRequirement) { r.Observations[1].Outcome = "fine" }, "incomplete observation", true},
		{"no quote", func(r *StageCheckRequirement) { r.Observations[0].Quote = " " }, "incomplete observation", true},
		{"no reason", func(r *StageCheckRequirement) { r.Unobserved[0].Reason = "" }, "incomplete gap", true},
		{"no sentences", func(r *StageCheckRequirement) { r.Sentences = nil }, "no distinct requirement", true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			evidence := stageCheckEvidenceFixture(t)
			scenario.change(&evidence[0])
			if err := ValidateStageCheckEvidence(evidence, VerdictApproved); err == nil || !strings.Contains(err.Error(), scenario.refused) {
				t.Fatalf("approval: %v, want %q", err, scenario.refused)
			}
			if err := ValidateStageCheckEvidence(evidence, VerdictRepairable); (err != nil) != scenario.damaged {
				t.Fatalf("a check that asks for changes: %v", err)
			}
		})
	}
	for _, harmless := range []string{StageCheckAgrees, StageCheckOpen, StageCheckSilent, StageCheckUnconfirmed, StageCheckOnlyUntested} {
		evidence := stageCheckEvidenceFixture(t)
		evidence[0].Observations[1].Outcome = harmless
		if err := ValidateStageCheckEvidence(evidence, VerdictApproved); err != nil {
			t.Fatalf("a result that was only read and is %s holds up the work: %v", harmless, err)
		}
	}
	for _, harmless := range []string{StageCheckSilent, StageCheckUnconfirmed} {
		evidence := stageCheckEvidenceFixture(t)
		evidence[0].Unobserved[0].Outcome = harmless
		if err := ValidateStageCheckEvidence(evidence, VerdictApproved); err != nil {
			t.Fatalf("a sentence that asks nothing of the work (%s) holds it up: %v", harmless, err)
		}
	}
	evidence := stageCheckEvidenceFixture(t)
	if err := ValidateStageCheckEvidence(append(evidence, evidence[0]), VerdictApproved); err == nil {
		t.Fatal("the same requirement twice was accepted")
	}
	if err := ValidateStageCheckEvidence(nil, VerdictApproved); err != nil {
		t.Fatal("a check from before the evidence existed lost its verdict", err)
	}
}

func TestDisputedObservationRequiresBlockedVerdict(t *testing.T) {
	evidence := stageCheckEvidenceFixture(t)
	evidence[0].Observations[1].Outcome = "disputed"
	for _, verdict := range []Verdict{VerdictApproved, VerdictRepairable, VerdictBlocked} {
		err := ValidateStageCheckEvidence(evidence, verdict)
		if (err == nil) != (verdict == VerdictBlocked) {
			t.Fatalf("dispute with verdict %s: %v", verdict, err)
		}
	}
}
