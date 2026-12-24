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
	"strings"
	"testing"
)

func TestDecodeAuthoredProposalsExcludeRuntimeFields(t *testing.T) {
	t.Parallel()
	stage := `{"manifestVersion":1,"childMode":"stages","children":[{"childKey":"stage","spec":{"title":"Ship","goal":"Verify the outcome"}}]}`
	task := `{"manifestVersion":1,"childMode":"tasks","children":[{"childKey":"task","spec":{"promptPath":"envelopes/task.json","filesTouched":["src/main.go"],"declaredOutputPaths":["out/result.txt"]}}]}`
	if _, err := DecodeStageProposals([]byte(stage), func(*StageProposal) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeTaskProposals([]byte(task), func(*TaskProposal) error { return nil }); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"projectRef":{}`, `"parentRef":{}`, `"parentAdmission":{}`, `"metadata":{}`, `"status":{}`, `"culled":{}`, `"policy":{"failure":{"profile":"strict"}}`} {
		t.Run("stage "+field, func(t *testing.T) {
			raw := strings.Replace(stage, `"title":"Ship"`, `"title":"Ship",`+field, 1)
			if got, err := DecodeStageProposals([]byte(raw), func(*StageProposal) error { return nil }); got != nil || err == nil {
				t.Fatal("accepted a removed or planner-authored runtime field")
			}
		})
	}
	for _, field := range []string{`"projectRef":{}`, `"stageRef":{}`, `"planRef":""`, `"dependsOn":[]`, `"rung":"plan"`, `"gates":{"phase":"auto"}`} {
		t.Run("task "+field, func(t *testing.T) {
			raw := strings.Replace(task, `"promptPath":"envelopes/task.json"`, `"promptPath":"envelopes/task.json",`+field, 1)
			if got, err := DecodeTaskProposals([]byte(raw), func(*TaskProposal) error { return nil }); got != nil || err == nil {
				t.Fatal("accepted legacy or server field")
			}
		})
	}
}

func TestProposalPrerequisitesKeepSymbolicAndPinnedReferencesDistinct(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, raw        string
		execution, valid bool
	}{
		{"symbolic", `{"childKey":"sibling","evidence":"accepted"}`, true, true},
		{"pinned Stage plan", `{"target":{"kind":"Stage","name":"other","uid":"other-uid"},"revision":2,"evidence":"plan"}`, false, true},
		{"pinned Task outcome", `{"target":{"kind":"Task","name":"other","uid":"other-uid"},"revision":2,"evidence":"accepted"}`, true, true},
		{"symbolic revision", `{"childKey":"sibling","revision":2,"evidence":"accepted"}`, true, false},
		{"two selectors", `{"childKey":"sibling","target":{"kind":"Stage","name":"other","uid":"uid"},"revision":2,"evidence":"accepted"}`, true, false},
		{"missing revision", `{"target":{"kind":"Stage","name":"other","uid":"uid"},"evidence":"accepted"}`, true, false},
		{"missing UID", `{"target":{"kind":"Stage","name":"other"},"revision":2,"evidence":"accepted"}`, true, false},
		{"Project target", `{"target":{"kind":"Project","name":"other","uid":"uid"},"revision":2,"evidence":"accepted"}`, true, false},
		{"Task plan", `{"target":{"kind":"Task","name":"other","uid":"uid"},"revision":2,"evidence":"plan"}`, false, false},
		{"execution plan", `{"childKey":"sibling","evidence":"plan"}`, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var ref ProposalPrerequisite
			if err := json.Unmarshal([]byte(tc.raw), &ref); err != nil {
				t.Fatal(err)
			}
			err := validateProposalPrerequisites([]ProposalPrerequisite{ref}, tc.execution)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v, error=%v", tc.valid, err)
			}
			if tc.valid && validateProposalPrerequisites([]ProposalPrerequisite{ref, ref}, tc.execution) == nil {
				t.Fatal("accepted duplicate prerequisite")
			}
		})
	}
	refs := make([]ProposalPrerequisite, 33)
	if validateProposalPrerequisites(refs, false) == nil {
		t.Fatal("accepted excess dependencies")
	}
}

func TestProposalSemanticFailureReturnsNoBatch(t *testing.T) {
	t.Parallel()
	raw := []byte(`{"manifestVersion":1,"childMode":"stages","children":[{"childKey":"one","spec":{"title":"One","goal":"first"}},{"childKey":"two","spec":{"title":"Two","goal":"second"}}]}`)
	cause := errors.New("capability unavailable")
	calls := 0
	got, err := DecodeStageProposals(raw, func(*StageProposal) error {
		calls++
		if calls == 2 {
			return cause
		}
		return nil
	})
	if got != nil || !errors.Is(err, cause) || calls != 2 {
		t.Fatalf("partial or unvalidated batch: %+v %v calls=%d", got, err, calls)
	}
	if got, err := DecodeStageProposals(raw, nil); got != nil || err == nil {
		t.Fatal("missing semantic validator accepted")
	}
	if got, err := DecodeTaskProposals([]byte(`{"manifestVersion":1,"childMode":"tasks","children":[]}`), nil); got != nil || err == nil {
		t.Fatal("empty batch bypassed semantic validator requirement")
	}
}

func TestProposalTaskPathsRejectTraversal(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"", "/absolute", "../parent", "src/../parent", "src//file", "src/./file", "bad\x00file"} {
		if validProposalPath(name) {
			t.Errorf("accepted path %q", name)
		}
	}
	for _, name := range []string{".github/workflows/check.yaml", "src/**/*.go", "out/result.txt"} {
		if !validProposalPath(name) {
			t.Errorf("rejected relative declaration %q", name)
		}
	}
}
