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

// TestLoadPromptTemplate_Shadow asserts that LoadPromptTemplate("shadow",
// "system") resolves templates/system_shadow.tmpl (Phase 57 D-03's
// floor-semantics shadow-pair judge — the "shadow" role is a
// template-selection key only, the dispatched envelope's Role stays
// "verifier").
func TestLoadPromptTemplate_Shadow(t *testing.T) {
	tmpl, err := LoadPromptTemplate("shadow", "system")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(shadow, system): %v", err)
	}
	if tmpl == nil {
		t.Fatal("LoadPromptTemplate returned nil template")
	}
}

// systemFilterFixture is a test-only render-data fixture for
// system_filter.tmpl (Phase 59 FAN-04, D-05) — embeds EnvelopeIn (for
// .Rung) plus the single-candidate .SeamSpec/.CandidateBranch/
// .CandidateImage fields, mirroring the shape system_shadow.tmpl's own
// production dispatch site (internal/systemloop) populates, minus the
// reference leg this template deliberately has none of.
type systemFilterFixture struct {
	pkgdispatch.EnvelopeIn
	SeamSpec        string
	CandidateBranch string
	CandidateImage  string
}

// TestSystemFilterTemplate asserts system_filter.tmpl (Phase 59 FAN-04,
// D-05) loads, renders without error, carries EXACTLY one
// __CANDIDATE_CHILD_EVIDENCE__ token and ZERO __REFERENCE_CHILD_EVIDENCE__
// tokens (generate-filter judges one candidate blind against the seam spec
// — no reference/comparison leg, unlike system_shadow.tmpl's two-token
// shape), and instructs a GateDecision-shaped verdict with the
// coverage-not-conservatism directive (mirrors system_shadow.tmpl's own
// precedent, CLAUDE.md's Opus-4.8 tuning note).
func TestSystemFilterTemplate(t *testing.T) {
	tmpl, err := LoadPromptTemplate("filter", "system")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(filter, system): %v", err)
	}
	if tmpl == nil {
		t.Fatal("LoadPromptTemplate returned nil template")
	}

	in := systemFilterFixture{
		EnvelopeIn: pkgdispatch.EnvelopeIn{
			APIVersion: pkgdispatch.APIVersionV1Alpha1,
			Kind:       pkgdispatch.KindTaskEnvelopeIn,
			TaskUID:    "uid-filter-fixture",
			Role:       "verifier",
			Rung:       "plan",
			Provider: pkgdispatch.ProviderSpec{
				Vendor: "anthropic",
				Model:  "claude-sonnet-4-6",
			},
		},
		SeamSpec:        "Decompose the fixture goal into Task children covering every named deliverable.",
		CandidateBranch: "tide/wt-candidate-uid",
		CandidateImage:  "ghcr.io/jsquirrelz/tide-langgraph-verifier:test",
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, in); err != nil {
		t.Fatalf("template.Execute: %v", err)
	}
	rendered := buf.String()
	if rendered == "" {
		t.Fatal("rendered template is empty")
	}

	candidateCount := strings.Count(rendered, "__CANDIDATE_CHILD_EVIDENCE__")
	if candidateCount != 1 {
		t.Errorf("system_filter.tmpl rendered %d __CANDIDATE_CHILD_EVIDENCE__ token(s); want exactly 1; rendered:\n%s", candidateCount, rendered)
	}
	if strings.Contains(rendered, "__REFERENCE_CHILD_EVIDENCE__") {
		t.Errorf("system_filter.tmpl rendered a __REFERENCE_CHILD_EVIDENCE__ token — generate-filter judges one candidate blind, no reference leg; rendered:\n%s", rendered)
	}

	lower := strings.ToLower(rendered)
	if !strings.Contains(lower, "gatedecision") {
		t.Errorf("system_filter.tmpl missing the GateDecision-shaped verdict instruction; rendered:\n%s", rendered)
	}
	for _, phrase := range []string{"severity", "confidence"} {
		if !strings.Contains(lower, phrase) {
			t.Errorf("system_filter.tmpl missing severity-tagged findings phrase %q; rendered:\n%s", phrase, rendered)
		}
	}
	if !strings.Contains(lower, "every criterion that fails") && !strings.Contains(lower, "every deviation") {
		t.Errorf("system_filter.tmpl missing the coverage-not-conservatism directive; rendered:\n%s", rendered)
	}
	for _, forbidden := range []string{"conservative", "only high-severity", "only high severity"} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("system_filter.tmpl contains forbidden conservatism directive %q (Opus-4.8 tuning note: drops real low-severity findings)", forbidden)
		}
	}
}

// mergeRunnerUpFixture is a test-only render-data fixture for
// system_merge.tmpl's {{range .RunnerUps}} block (Phase 61 FAN-05).
// ChildrenPath (Plan 61-14 WR-04) is the runner-up's workspace-relative
// real product channel (envelopes/<uid>/children/) — tournament rounds run
// at a planner rung where the worktree branch carries no commits, so Branch
// alone names nothing readable; ChildrenPath is the graft stage's actual
// usable input.
type mergeRunnerUpFixture struct {
	Name         string
	Branch       string
	ChildrenPath string
	Score        int
	Findings     int
	Summary      string
}

// mergePromptFixture is a test-only render-data fixture for
// system_merge.tmpl — embeds EnvelopeIn (for .Level, naming which rung's
// child-CRD emission shape applies) plus the winner + every runner-up's own
// reference fields, mirroring the shape tournament_merge.go's own
// production render site (internal/controller) populates.
// WinnerChildrenPath mirrors mergeRunnerUpFixture.ChildrenPath for the
// winner's own base (Plan 61-14 WR-04).
type mergePromptFixture struct {
	pkgdispatch.EnvelopeIn
	WinnerName         string
	WinnerBranch       string
	WinnerChildrenPath string
	RunnerUps          []mergeRunnerUpFixture
}

// TestRenderTournamentMergePrompt asserts system_merge.tmpl (Phase 61
// FAN-05, D-05) loads, renders a winner + two-runner-up fixture without
// error, and carries its two load-bearing directives: the explicit
// per-runner-up scope phrase ("not just the first") and the "never a
// from-scratch rewrite" prohibition. Also asserts BOTH runner-up names
// render (proving the {{range}} loop covers every entry, not just the
// first) and the coverage-not-conservatism directive is present, mirroring
// system_filter.tmpl's own TestSystemFilterTemplate precedent.
func TestRenderTournamentMergePrompt(t *testing.T) {
	tmpl, err := LoadPromptTemplate("merge", "system")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(merge, system): %v", err)
	}
	if tmpl == nil {
		t.Fatal("LoadPromptTemplate returned nil template")
	}

	in := mergePromptFixture{
		EnvelopeIn: pkgdispatch.EnvelopeIn{
			APIVersion: pkgdispatch.APIVersionV1Alpha1,
			Kind:       pkgdispatch.KindTaskEnvelopeIn,
			TaskUID:    "uid-merge-fixture",
			Role:       "planner",
			Level:      "plan",
			Rung:       "plan",
			Provider: pkgdispatch.ProviderSpec{
				Vendor: "anthropic",
				Model:  "claude-sonnet-4-6",
			},
		},
		WinnerName:         "reduce-tourn-1-s0",
		WinnerBranch:       "tide/wt-winner-uid",
		WinnerChildrenPath: "envelopes/winner-uid/children/",
		RunnerUps: []mergeRunnerUpFixture{
			{Name: "reduce-tourn-1-s1", Branch: "tide/wt-runnerup1-uid", ChildrenPath: "envelopes/runnerup1-uid/children/", Score: 3, Findings: 1, Summary: "minor style deviation"},
			{Name: "reduce-tourn-1-s2", Branch: "tide/wt-runnerup2-uid", ChildrenPath: "envelopes/runnerup2-uid/children/", Score: 5, Findings: 2, Summary: "covers an edge case the winner missed"},
		},
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, in); err != nil {
		t.Fatalf("template.Execute: %v", err)
	}
	rendered := buf.String()
	if rendered == "" {
		t.Fatal("rendered template is empty")
	}

	lower := strings.ToLower(rendered)
	if !strings.Contains(lower, "not just the first") {
		t.Errorf("system_merge.tmpl missing the per-runner-up scope phrase (\"not just the first\"); rendered:\n%s", rendered)
	}
	if !strings.Contains(lower, "never regenerating it from scratch") && !strings.Contains(lower, "from-scratch rewrite") {
		t.Errorf("system_merge.tmpl missing the never-a-from-scratch-rewrite prohibition; rendered:\n%s", rendered)
	}
	if !strings.Contains(rendered, in.WinnerName) {
		t.Errorf("system_merge.tmpl missing the winner name %q; rendered:\n%s", in.WinnerName, rendered)
	}
	// Plan 61-14 WR-04: tournament rounds run at a planner rung where the
	// worktree branch carries no commits — the branch name alone points at
	// nothing readable. The prompt must name each candidate's REAL product
	// channel (workspace-relative envelopes/<uid>/children/) so the graft
	// stage reads actual child-CRD material, not empty branches.
	if !strings.Contains(rendered, in.WinnerChildrenPath) {
		t.Errorf("system_merge.tmpl missing the winner's real children/ product path %q; rendered:\n%s", in.WinnerChildrenPath, rendered)
	}
	for _, runnerUp := range in.RunnerUps {
		if !strings.Contains(rendered, runnerUp.Name) {
			t.Errorf("system_merge.tmpl missing runner-up %q — every runner-up must render, not just the first; rendered:\n%s", runnerUp.Name, rendered)
		}
		if !strings.Contains(rendered, runnerUp.ChildrenPath) {
			t.Errorf("system_merge.tmpl missing runner-up %q's real children/ product path %q — every runner-up's children/ directory must be named, not just the first; rendered:\n%s", runnerUp.Name, runnerUp.ChildrenPath, rendered)
		}
	}
	if !strings.Contains(lower, "coverage, not conservatism") {
		t.Errorf("system_merge.tmpl missing the coverage-not-conservatism directive; rendered:\n%s", rendered)
	}
	for _, forbidden := range []string{"conservative", "only high-severity", "only high severity"} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("system_merge.tmpl contains forbidden conservatism directive %q (Opus-4.8 tuning note: drops real low-value grafts)", forbidden)
		}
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
		{"shadow", "task"},    // valid new role, wrong level — the loader's
		// fail-closed behavior must not have widened beyond the single
		// registered (shadow, system) combo
		{"filter", "task"}, // same guard for the (filter, system) combo
		// the removed hierarchy's planner and verifier templates
		{"planner", "milestone"},
		{"verifier", "plan"},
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
