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

// Plan 55-04 Task 1 — evaluator_prompt.go render tests.
package systemloop

import (
	"strings"
	"testing"

	"github.com/jsquirrelz/tide/internal/subagent/common"
)

func TestLoadPromptTemplate_SystemVerifier(t *testing.T) {
	if _, err := common.LoadPromptTemplate("verifier", "system"); err != nil {
		t.Fatalf("LoadPromptTemplate(verifier, system): %v", err)
	}
}

func TestRenderSystemEvaluatorPrompt_FullyPopulated(t *testing.T) {
	evalCtx := SystemEvalContext{
		CandidateKind:        "prompt",
		CandidateVersion:     "v2",
		CandidateDescription: "Trims the task_verifier template by 12 percent",
		Model:                "claude-sonnet-5",
		PromptVersion:        "v5",
		RuntimeVersion:       "claude-code-2.1.178",
		ChangedPaths:         []string{"internal/subagent/common/templates/task_verifier.tmpl", "internal/subagent/common/prompt_templates.go"},
		BaselineRef:          "v1.0.9-tag",
		BaselineSummary:      "Pre-trim template, 620 avg tokens",
	}

	out, err := RenderSystemEvaluatorPrompt(evalCtx)
	if err != nil {
		t.Fatalf("RenderSystemEvaluatorPrompt: %v", err)
	}

	wantSubstrings := []string{
		evalCtx.CandidateKind,
		evalCtx.CandidateVersion,
		evalCtx.CandidateDescription,
		evalCtx.Model,
		evalCtx.PromptVersion,
		evalCtx.RuntimeVersion,
		evalCtx.ChangedPaths[0],
		evalCtx.ChangedPaths[1],
		evalCtx.BaselineRef,
		evalCtx.BaselineSummary,
		"APPROVED", "REPAIRABLE", "BLOCKED",
	}
	for _, want := range wantSubstrings {
		if !strings.Contains(out, want) {
			t.Errorf("rendered prompt missing %q\n---\n%s", want, out)
		}
	}
}

func TestRenderSystemEvaluatorPrompt_EmptyIdentityOmitted(t *testing.T) {
	evalCtx := SystemEvalContext{
		CandidateKind:    "config",
		CandidateVersion: "v1",
		ChangedPaths:     []string{"some/path.go"},
		BaselineRef:      "baseline-ref",
	}

	out, err := RenderSystemEvaluatorPrompt(evalCtx)
	if err != nil {
		t.Fatalf("RenderSystemEvaluatorPrompt: %v", err)
	}

	notWant := []string{"Model:", "Prompt version:", "Runtime version:", "Description:", "Summary:"}
	for _, s := range notWant {
		if strings.Contains(out, s) {
			t.Errorf("rendered prompt should omit unset-field section %q\n---\n%s", s, out)
		}
	}
	// The set fields must still be present.
	for _, want := range []string{"config", "v1", "some/path.go", "baseline-ref"} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered prompt missing set field %q\n---\n%s", want, out)
		}
	}
}
