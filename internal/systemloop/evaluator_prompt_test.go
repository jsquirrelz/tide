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
	"strconv"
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

// RATCHET DECISION (Plan 57-04 Task 3): system_shadow.tmpl gets NO byte
// ratchet. internal/eval/testdata/ratchets/ covers exactly the five
// planner+executor templates (milestone_planner, phase_planner,
// plan_planner, project_planner, task_executor); no verifier- or
// reduce-family template has one today (task_reduce.tmpl and every
// *_verifier.tmpl, including system_verifier.tmpl, are unratcheted).
// Adding a ratchet for system_shadow.tmpl alone would create an
// inconsistent set while leaving its siblings unratcheted. The render
// tests below (TestRenderShadowFloorPrompt) are the pin instead. Do NOT
// modify internal/eval/render_test.go or add a file under
// internal/eval/testdata/ratchets/ for this template without first
// extending ratchet coverage to the whole verifier/reduce family.
func TestRenderShadowFloorPrompt(t *testing.T) {
	t.Run("fully populated renders every field", func(t *testing.T) {
		floorCtx := ShadowFloorContext{
			Rung:                  "plan",
			FixturePrompt:         "Decompose the widget-export feature into tasks.",
			CandidateBranch:       "tide/wt-shadow-candidate-1",
			CandidateChildCount:   4,
			CandidateChildSummary: "4 tasks: schema, handler, tests, docs",
			ReferenceBranch:       "tide/wt-shadow-reference-1",
			ReferenceChildCount:   5,
			ReferenceChildSummary: "5 tasks: schema, handler, tests, docs, changelog",
			CandidateImage:        "ghcr.io/jsquirrelz/tide-langgraph-verifier:test",
			ReferenceImage:        "ghcr.io/jsquirrelz/tide-claude-subagent:test",
		}

		out, err := RenderShadowFloorPrompt(floorCtx)
		if err != nil {
			t.Fatalf("RenderShadowFloorPrompt: %v", err)
		}

		// Assert on each field individually (Opus-authored templates drop
		// fields silently; a single spot-check would not catch it).
		if !strings.Contains(out, floorCtx.Rung) {
			t.Errorf("rendered prompt missing Rung %q\n---\n%s", floorCtx.Rung, out)
		}
		if !strings.Contains(out, floorCtx.FixturePrompt) {
			t.Errorf("rendered prompt missing FixturePrompt %q\n---\n%s", floorCtx.FixturePrompt, out)
		}
		if !strings.Contains(out, floorCtx.CandidateBranch) {
			t.Errorf("rendered prompt missing CandidateBranch %q\n---\n%s", floorCtx.CandidateBranch, out)
		}
		if !strings.Contains(out, strconv.Itoa(floorCtx.CandidateChildCount)) {
			t.Errorf("rendered prompt missing CandidateChildCount %d\n---\n%s", floorCtx.CandidateChildCount, out)
		}
		if !strings.Contains(out, floorCtx.CandidateChildSummary) {
			t.Errorf("rendered prompt missing CandidateChildSummary %q\n---\n%s", floorCtx.CandidateChildSummary, out)
		}
		if !strings.Contains(out, floorCtx.ReferenceBranch) {
			t.Errorf("rendered prompt missing ReferenceBranch %q\n---\n%s", floorCtx.ReferenceBranch, out)
		}
		if !strings.Contains(out, strconv.Itoa(floorCtx.ReferenceChildCount)) {
			t.Errorf("rendered prompt missing ReferenceChildCount %d\n---\n%s", floorCtx.ReferenceChildCount, out)
		}
		if !strings.Contains(out, floorCtx.ReferenceChildSummary) {
			t.Errorf("rendered prompt missing ReferenceChildSummary %q\n---\n%s", floorCtx.ReferenceChildSummary, out)
		}
		if !strings.Contains(out, floorCtx.CandidateImage) {
			t.Errorf("rendered prompt missing CandidateImage %q\n---\n%s", floorCtx.CandidateImage, out)
		}
		if !strings.Contains(out, floorCtx.ReferenceImage) {
			t.Errorf("rendered prompt missing ReferenceImage %q\n---\n%s", floorCtx.ReferenceImage, out)
		}
	})

	t.Run("floor semantics not comparative", func(t *testing.T) {
		floorCtx := ShadowFloorContext{
			Rung:                "phase",
			FixturePrompt:       "fixture prompt",
			CandidateBranch:     "candidate-branch",
			CandidateChildCount: 1,
			ReferenceBranch:     "reference-branch",
			ReferenceChildCount: 1,
		}
		out, err := RenderShadowFloorPrompt(floorCtx)
		if err != nil {
			t.Fatalf("RenderShadowFloorPrompt: %v", err)
		}
		lower := strings.ToLower(out)
		if strings.Contains(lower, "meets or improves on baseline") {
			t.Errorf("rendered shadow floor prompt contains the comparative phrase; rendered:\n%s", out)
		}
		for _, want := range []string{"schema validity", "decomposition faithfulness", "dependency coherence", "catastrophic regression"} {
			if !strings.Contains(lower, want) {
				t.Errorf("rendered shadow floor prompt missing floor criterion keyword %q; rendered:\n%s", want, out)
			}
		}
	})

	t.Run("unset optional fields omit their label lines", func(t *testing.T) {
		floorCtx := ShadowFloorContext{
			Rung:                "project",
			FixturePrompt:       "fixture prompt",
			CandidateBranch:     "candidate-branch",
			CandidateChildCount: 2,
			ReferenceBranch:     "reference-branch",
			ReferenceChildCount: 2,
			// CandidateChildSummary, ReferenceChildSummary, CandidateImage,
			// ReferenceImage deliberately left unset.
		}
		out, err := RenderShadowFloorPrompt(floorCtx)
		if err != nil {
			t.Fatalf("RenderShadowFloorPrompt: %v", err)
		}
		for _, notWant := range []string{"Children:", "Image:"} {
			if strings.Contains(out, notWant) {
				t.Errorf("rendered prompt should omit unset-field label %q\n---\n%s", notWant, out)
			}
		}
	})

	t.Run("diverges from the comparative renderer", func(t *testing.T) {
		floorOut, err := RenderShadowFloorPrompt(ShadowFloorContext{
			Rung:                "plan",
			FixturePrompt:       "shared fixture prompt",
			CandidateBranch:     "shared-branch",
			CandidateChildCount: 3,
			ReferenceBranch:     "shared-branch",
			ReferenceChildCount: 3,
		})
		if err != nil {
			t.Fatalf("RenderShadowFloorPrompt: %v", err)
		}

		comparativeOut, err := RenderSystemEvaluatorPrompt(SystemEvalContext{
			CandidateKind:    "prompt",
			CandidateVersion: "v1",
			ChangedPaths:     []string{"shared/path.go"},
			BaselineRef:      "shared-branch",
		})
		if err != nil {
			t.Fatalf("RenderSystemEvaluatorPrompt: %v", err)
		}

		if floorOut == comparativeOut {
			t.Error("RenderShadowFloorPrompt and RenderSystemEvaluatorPrompt produced identical output for equivalent inputs — the two renderers must not collapse")
		}
	})
}
