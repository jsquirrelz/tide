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

package common

import (
	"bytes"
	"strings"
	"testing"

	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// TestLoadPromptTemplate_HappyPath verifies that LoadPromptTemplate returns a
// non-nil *template.Template for the task executor and task verifier
// templates and that each renders against a populated EnvelopeIn without
// error and produces non-empty output.
func TestLoadPromptTemplate_HappyPath(t *testing.T) {
	tests := []struct {
		role  string
		level string
	}{
		{role: "executor", level: "task"},
		{role: "verifier", level: "task"},
	}

	for _, tc := range tests {
		t.Run(tc.level+"_"+tc.role, func(t *testing.T) {
			tmpl, err := LoadPromptTemplate(tc.role, tc.level)
			if err != nil {
				t.Fatalf("LoadPromptTemplate(%q, %q): %v", tc.role, tc.level, err)
			}
			if tmpl == nil {
				t.Fatal("LoadPromptTemplate returned nil template")
			}

			in := pkgdispatch.EnvelopeIn{
				APIVersion: pkgdispatch.APIVersionV1Alpha1,
				Kind:       pkgdispatch.KindTaskEnvelopeIn,
				TaskUID:    "uid-fixture-1",
				Role:       tc.role,
				Level:      tc.level,
				Prompt:     "fixture prompt",
				Provider: pkgdispatch.ProviderSpec{
					Vendor: "anthropic",
					Model:  "claude-sonnet-4-6",
				},
				Verify: &pkgdispatch.VerifyContext{
					GateCommand: "make test",
				},
			}

			var buf bytes.Buffer
			if err := tmpl.Execute(&buf, in); err != nil {
				t.Fatalf("template.Execute: %v", err)
			}
			if buf.Len() == 0 {
				t.Error("rendered template is empty")
			}
		})
	}
}

// TestLoadPromptTemplate_Verifier_CoverageNotConservatism asserts the
// EVAL-04 content directive: task_verifier.tmpl instructs the evaluator to
// report a finding for every deviation with severity + confidence tags
// (coverage), and never tells it to be conservative or to report only
// high-severity findings — the Opus-4.8 tuning note this template exists to
// satisfy (see 51-CONTEXT.md D-12).
func TestLoadPromptTemplate_Verifier_CoverageNotConservatism(t *testing.T) {
	tmpl, err := LoadPromptTemplate("verifier", "task")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(verifier, task): %v", err)
	}

	in := pkgdispatch.EnvelopeIn{
		APIVersion: pkgdispatch.APIVersionV1Alpha1,
		Kind:       pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:    "uid-verifier-fixture",
		Role:       "verifier",
		Level:      "task",
		Prompt:     "fixture prompt",
		Provider: pkgdispatch.ProviderSpec{
			Vendor: "anthropic",
			Model:  "claude-sonnet-4-6",
		},
		Verify: &pkgdispatch.VerifyContext{
			GateCommand:       "make test",
			RequiredArtifacts: []string{"artifacts/out.txt"},
		},
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, in); err != nil {
		t.Fatalf("template.Execute: %v", err)
	}
	rendered := buf.String()

	for _, phrase := range []string{"every deviation", "severity", "confidence"} {
		if !strings.Contains(strings.ToLower(rendered), phrase) {
			t.Errorf("task_verifier.tmpl missing coverage directive phrase %q; rendered:\n%s", phrase, rendered)
		}
	}

	lower := strings.ToLower(rendered)
	for _, forbidden := range []string{"conservative", "only high-severity", "only high severity"} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("task_verifier.tmpl contains forbidden conservatism directive %q (Opus-4.8 tuning note: drops real low-severity findings)", forbidden)
		}
	}
}

// TestLoadPromptTemplate_Verifier_Lens asserts task_verifier.tmpl's optional
// per-seat Lens block (Phase 58 FAN-03): a non-empty Verify.Lens renders the
// lens focus text and the "does not relax the coverage directive" guard
// phrase, while an empty Lens (today's single-verifier degenerate case)
// renders neither — the block is genuinely optional, not always-present.
func TestLoadPromptTemplate_Verifier_Lens(t *testing.T) {
	tmpl, err := LoadPromptTemplate("verifier", "task")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(verifier, task): %v", err)
	}

	render := func(lens string) string {
		in := pkgdispatch.EnvelopeIn{
			APIVersion: pkgdispatch.APIVersionV1Alpha1,
			Kind:       pkgdispatch.KindTaskEnvelopeIn,
			TaskUID:    "uid-verifier-lens-fixture",
			Role:       "verifier",
			Level:      "task",
			Prompt:     "fixture prompt",
			Provider: pkgdispatch.ProviderSpec{
				Vendor: "anthropic",
				Model:  "claude-sonnet-4-6",
			},
			Verify: &pkgdispatch.VerifyContext{
				GateCommand: "make test",
				Lens:        lens,
			},
		}
		var buf bytes.Buffer
		if err := tmpl.Execute(&buf, in); err != nil {
			t.Fatalf("template.Execute (lens=%q): %v", lens, err)
		}
		return buf.String()
	}

	t.Run("non-empty lens renders focus block", func(t *testing.T) {
		lens := "security-focused: hunt injection/secrets"
		rendered := render(lens)
		if !strings.Contains(rendered, lens) {
			t.Errorf("task_verifier.tmpl did not render Verify.Lens %q; rendered:\n%s", lens, rendered)
		}
		if !strings.Contains(strings.ToLower(rendered), "does not relax") {
			t.Errorf("task_verifier.tmpl lens block missing the 'does not relax the coverage directive' guard phrase; rendered:\n%s", rendered)
		}
	})

	t.Run("empty lens omits the guard phrase", func(t *testing.T) {
		rendered := render("")
		if strings.Contains(strings.ToLower(rendered), "does not relax") {
			t.Errorf("task_verifier.tmpl rendered the lens guard phrase with an empty Verify.Lens (should be byte-identical to the no-lens case); rendered:\n%s", rendered)
		}
	})
}

// TestPromptTemplateVersion_BumpedForVerifier asserts PromptTemplateVersion
// was co-bumped with the task_verifier.tmpl addition (the file's own
// MAINTENANCE RULE) — a stale version would silently corrupt cross-attempt
// run-evidence comparison (EXEC-03).
func TestPromptTemplateVersion_BumpedForVerifier(t *testing.T) {
	if PromptTemplateVersion == "v1" {
		t.Errorf("PromptTemplateVersion is still %q; must be bumped in the same commit as task_verifier.tmpl (MAINTENANCE RULE)", PromptTemplateVersion)
	}
}

// TestLoadPromptTemplate_TaskReduce asserts that task_reduce.tmpl (role=
// "reduce", level="task" — Phase 56 FAN-01 D-04's judge strategy) loads,
// renders a 3-sibling fixture without error, names every sibling verbatim,
// and instructs the model to pick exactly one winner (the D-08/D-09
// fail-closed relay this template exists to drive).
func TestLoadPromptTemplate_TaskReduce(t *testing.T) {
	tmpl, err := LoadPromptTemplate("reduce", "task")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(reduce, task): %v", err)
	}

	in := pkgdispatch.EnvelopeIn{
		APIVersion: pkgdispatch.APIVersionV1Alpha1,
		Kind:       pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:    "uid-reduce-fixture",
		Role:       "reduce",
		Level:      "task",
		Provider: pkgdispatch.ProviderSpec{
			Vendor: "anthropic",
			Model:  "claude-sonnet-4-6",
		},
		Reduce: &pkgdispatch.ReduceDispatchContext{
			Siblings: []pkgdispatch.ReduceSiblingSummary{
				{Name: "task-01-s0", Branch: "tide/wt-uid0", Status: "Succeeded", Verdict: "APPROVED (0 finding(s))"},
				{Name: "task-01-s1", Branch: "tide/wt-uid1", Status: "Succeeded"},
				{Name: "task-01-s2", Branch: "tide/wt-uid2", Status: "Failed"},
			},
			MinSuccess: 2,
			Strategy:   "judge",
		},
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, in); err != nil {
		t.Fatalf("template.Execute: %v", err)
	}
	rendered := buf.String()

	for _, sibling := range []string{"task-01-s0", "task-01-s1", "task-01-s2"} {
		if !strings.Contains(rendered, sibling) {
			t.Errorf("task_reduce.tmpl missing sibling name %q; rendered:\n%s", sibling, rendered)
		}
	}
	lower := strings.ToLower(rendered)
	if !strings.Contains(lower, "exactly one winner") {
		t.Errorf("task_reduce.tmpl missing the single-winner instruction; rendered:\n%s", rendered)
	}
	if !strings.Contains(rendered, "reduce.json") {
		t.Errorf("task_reduce.tmpl missing the reduce.json output-path instruction; rendered:\n%s", rendered)
	}
	if !strings.Contains(rendered, "uid-reduce-fixture") {
		t.Errorf("task_reduce.tmpl did not thread TaskUID through; rendered:\n%s", rendered)
	}
}

// TestLoadPromptTemplate_RendersEnvelopeFields asserts that at least one
// shipped template references {{.Level}} or {{.TaskUID}} or {{.Provider.Model}},
// verifying the EnvelopeIn struct is the template-context shape callers must
// pass. (We don't assert which field appears — the .tmpl content is the
// executor's discretion per CONTEXT.md "Claude's Discretion: Prompt-template
// content"; we only assert SOMETHING from the envelope flows through.)
func TestLoadPromptTemplate_RendersEnvelopeFields(t *testing.T) {
	tmpl, err := LoadPromptTemplate("executor", "task")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(executor,task): %v", err)
	}

	const uniqueTaskUID = "TASKUID-EXEC-FIXTURE-XYZ-987"
	in := pkgdispatch.EnvelopeIn{
		APIVersion: pkgdispatch.APIVersionV1Alpha1,
		Kind:       pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:    uniqueTaskUID,
		Role:       "executor",
		Level:      "task",
		Provider: pkgdispatch.ProviderSpec{
			Vendor: "anthropic",
			Model:  "claude-sonnet-4-6",
		},
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, in); err != nil {
		t.Fatalf("template.Execute: %v", err)
	}

	// The task_executor.tmpl is required to thread {{.TaskUID}} through (the
	// executor must know the per-Task envelope path /workspace/envelopes/{uid}/).
	if !strings.Contains(buf.String(), uniqueTaskUID) {
		t.Errorf("task_executor template did not thread TaskUID through; got:\n%s", buf.String())
	}
}

// TestLoadPromptTemplate_Unknown asserts LoadPromptTemplate returns an error
// for unknown (role, level) combinations. The file template.ParseFS attempts
// to load does not exist in the embed.FS, so this should surface fs.ErrNotExist
// (wrapped by template.ParseFS).
func TestLoadPromptTemplate_Unknown(t *testing.T) {
	cases := [][2]string{
		{"invalid", "invalid"},
		{"planner", "task"},   // valid role + valid level, invalid combo
		{"executor", "stage"}, // valid role, no template at that level
		// removed templates: the hierarchy's planner and verifier, and the
		// planner-rung shadow, filter and merge judges
		{"planner", "milestone"},
		{"verifier", "plan"},
		{"shadow", "system"},
		{"filter", "system"},
		{"merge", "system"},
	}
	for _, c := range cases {
		t.Run(c[0]+"_"+c[1], func(t *testing.T) {
			tmpl, err := LoadPromptTemplate(c[0], c[1])
			if err == nil {
				t.Errorf("LoadPromptTemplate(%q,%q): expected error, got nil (tmpl=%v)", c[0], c[1], tmpl)
			}
		})
	}
}
