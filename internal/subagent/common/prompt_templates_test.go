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

// childFixture is a test-only render-data fixture matching the bounded
// child-Task summary shape plan_verifier.tmpl ranges over via {{.Children}}
// (Phase 52 D-09's pinned render-data contract). Plans 52-07/52-08/52-09
// supply the real dispatch-time equivalent; this type exists only to
// exercise the template here.
type childFixture struct {
	Name        string
	DependsOn   []string
	Files       []string
	GateCommand string
}

// planVerifierFixture is a test-only render-data fixture for
// plan_verifier.tmpl — embeds EnvelopeIn (for .Verify/.TaskUID/...) plus the
// D-09-pinned .PlanGoal/.Children fields.
type planVerifierFixture struct {
	pkgdispatch.EnvelopeIn
	PlanGoal string
	Children []childFixture
}

// levelVerifierFixture is a test-only render-data fixture for
// phase/milestone/project_verifier.tmpl — embeds EnvelopeIn plus the
// D-09-pinned .LevelGoal field.
type levelVerifierFixture struct {
	pkgdispatch.EnvelopeIn
	LevelGoal string
}

// TestLoadPromptTemplate_HappyPath verifies that LoadPromptTemplate returns a
// non-nil *template.Template for each of the six original {level,role} combos
// and that the template renders against a populated EnvelopeIn without error
// and produces non-empty output.
//
// Table-driven across all six (level, role) combinations: project/milestone/
// phase/plan planners, the task executor, plus the task verifier (Phase 51
// EVAL-04). Matches plan 03-05 Task 1 Test 6. The four Phase 52 D-09
// level-verifier templates (plan/phase/milestone/project) render against a
// different data shape (planVerifierFixture/levelVerifierFixture) and are
// covered separately by TestLoadPromptTemplate_LevelVerifiers.
func TestLoadPromptTemplate_HappyPath(t *testing.T) {
	tests := []struct {
		role  string
		level string
	}{
		{role: "planner", level: "project"},
		{role: "planner", level: "milestone"},
		{role: "planner", level: "phase"},
		{role: "planner", level: "plan"},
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

// TestLoadPromptTemplate_LevelVerifiers verifies the four Phase 52 D-09
// per-level verifier templates (plan/phase/milestone/project) load, render
// without error against their pinned render-data contract, and each carry
// their level-distinct marker plus the shared coverage-not-conservatism
// directive. plan_verifier.tmpl is goal-backward (four named dimensions);
// phase/milestone/project_verifier.tmpl are observable-outcome ("run branch"
// framing) per D-09.
func TestLoadPromptTemplate_LevelVerifiers(t *testing.T) {
	baseEnvelope := pkgdispatch.EnvelopeIn{
		APIVersion: pkgdispatch.APIVersionV1Alpha1,
		Kind:       pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:    "uid-level-verifier-fixture",
		Role:       "verifier",
		Provider: pkgdispatch.ProviderSpec{
			Vendor: "anthropic",
			Model:  "claude-sonnet-4-6",
		},
		Verify: &pkgdispatch.VerifyContext{
			GateCommand:       "make test-int",
			RequiredArtifacts: []string{"artifacts/out.txt"},
		},
	}

	tests := []struct {
		level         string
		levelDistinct string
	}{
		{level: "plan", levelDistinct: "goal alignment"},
		{level: "phase", levelDistinct: "run branch"},
		{level: "milestone", levelDistinct: "run branch"},
		{level: "project", levelDistinct: "run branch"},
	}

	for _, tc := range tests {
		t.Run(tc.level, func(t *testing.T) {
			tmpl, err := LoadPromptTemplate("verifier", tc.level)
			if err != nil {
				t.Fatalf("LoadPromptTemplate(verifier, %q): %v", tc.level, err)
			}

			in := baseEnvelope
			in.Level = tc.level

			var buf bytes.Buffer
			var execErr error
			if tc.level == "plan" {
				execErr = tmpl.Execute(&buf, planVerifierFixture{
					EnvelopeIn: in,
					PlanGoal:   "Ship the per-level verifier templates behind the existing loader.",
					Children: []childFixture{
						{
							Name:        "task-01-plan-verifier-tmpl",
							DependsOn:   nil,
							Files:       []string{"internal/subagent/common/templates/plan_verifier.tmpl"},
							GateCommand: "go test ./internal/subagent/common/...",
						},
					},
				})
			} else {
				execErr = tmpl.Execute(&buf, levelVerifierFixture{
					EnvelopeIn: in,
					LevelGoal:  "Ship v1.0.9 Slack Tide's per-level LoopPolicy parameterization.",
				})
			}
			if execErr != nil {
				t.Fatalf("template.Execute: %v", execErr)
			}

			rendered := buf.String()
			if rendered == "" {
				t.Fatal("rendered template is empty")
			}

			lower := strings.ToLower(rendered)
			if !strings.Contains(lower, "report a finding for every deviation") {
				t.Errorf("%s_verifier.tmpl missing the coverage-not-conservatism directive; rendered:\n%s", tc.level, rendered)
			}
			if !strings.Contains(lower, tc.levelDistinct) {
				t.Errorf("%s_verifier.tmpl missing level-distinct marker %q; rendered:\n%s", tc.level, tc.levelDistinct, rendered)
			}
		})
	}
}

// TestLoadPromptTemplate_PlanVerifier_FourDimensions asserts plan_verifier.tmpl
// names all four ESC-01 goal-backward rubric dimensions explicitly.
func TestLoadPromptTemplate_PlanVerifier_FourDimensions(t *testing.T) {
	tmpl, err := LoadPromptTemplate("verifier", "plan")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(verifier, plan): %v", err)
	}

	in := planVerifierFixture{
		EnvelopeIn: pkgdispatch.EnvelopeIn{
			APIVersion: pkgdispatch.APIVersionV1Alpha1,
			Kind:       pkgdispatch.KindTaskEnvelopeIn,
			TaskUID:    "uid-dimensions-fixture",
			Role:       "verifier",
			Level:      "plan",
			Provider: pkgdispatch.ProviderSpec{
				Vendor: "anthropic",
				Model:  "claude-sonnet-4-6",
			},
			Verify: &pkgdispatch.VerifyContext{GateCommand: "make test-int"},
		},
		PlanGoal: "fixture goal",
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, in); err != nil {
		t.Fatalf("template.Execute: %v", err)
	}
	rendered := strings.ToLower(buf.String())

	for _, dimension := range []string{"goal alignment", "file-touch plausibility", "dependency correctness", "verification derivability"} {
		if !strings.Contains(rendered, dimension) {
			t.Errorf("plan_verifier.tmpl missing rubric dimension %q; rendered:\n%s", dimension, buf.String())
		}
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

// TestPlanPlannerTemplate_FileTouchRule asserts that the plan-planner template
// contains the D-07 sibling-file-overlap rule (CUTS-07 prompt patch). A stable
// phrase from the rule is used as the substring target so that minor rewording
// does not break the assertion — only removing the rule entirely would cause failure.
func TestPlanPlannerTemplate_FileTouchRule(t *testing.T) {
	tmpl, err := LoadPromptTemplate("planner", "plan")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(planner, plan): %v", err)
	}

	in := pkgdispatch.EnvelopeIn{
		APIVersion: pkgdispatch.APIVersionV1Alpha1,
		Kind:       pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:    "uid-ft-rule-check",
		Role:       "planner",
		Level:      "plan",
		Prompt:     "fixture",
		Provider: pkgdispatch.ProviderSpec{
			Vendor: "anthropic",
			Model:  "claude-sonnet-4-6",
		},
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, in); err != nil {
		t.Fatalf("template.Execute: %v", err)
	}

	// The stable phrase from the FILE-TOUCH RULE section added in D-07.
	const rulePhrase = "must not declare the same path"
	if !strings.Contains(buf.String(), rulePhrase) {
		t.Errorf("plan-planner template is missing the D-07 file-touch sibling rule; expected to find %q in rendered output:\n%s",
			rulePhrase, buf.String())
	}
}

// TestPlanPlannerTemplate_RepairFindingsAbsentUnchanged asserts that
// rendering plan_planner.tmpl with RepairFindings unset produces the exact
// same output as rendering with RepairFindings explicitly set to an empty
// slice — proving the D-04 findings block contributes zero bytes when there
// is nothing to report (the "renders identically to today" requirement).
// The authoritative byte-for-byte proof against the PRE-D-04 template is the
// frozen internal/eval golden file + byte ratchet for plan_planner (both
// left uncommitted-to-change by this plan): those compare against a
// committed artifact from before this template edit, which this in-package
// test cannot reproduce without duplicating that fixture.
func TestPlanPlannerTemplate_RepairFindingsAbsentUnchanged(t *testing.T) {
	tmpl, err := LoadPromptTemplate("planner", "plan")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(planner, plan): %v", err)
	}

	base := pkgdispatch.EnvelopeIn{
		APIVersion: pkgdispatch.APIVersionV1Alpha1,
		Kind:       pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:    "uid-repair-findings-absent",
		Role:       "planner",
		Level:      "plan",
		Prompt:     "fixture prompt",
		Provider: pkgdispatch.ProviderSpec{
			Vendor: "anthropic",
			Model:  "claude-sonnet-4-6",
		},
	}

	var unset, empty bytes.Buffer
	unsetIn := base
	if err := tmpl.Execute(&unset, unsetIn); err != nil {
		t.Fatalf("template.Execute (unset): %v", err)
	}

	emptyIn := base
	emptyIn.RepairFindings = []pkgdispatch.RepairFinding{}
	if err := tmpl.Execute(&empty, emptyIn); err != nil {
		t.Fatalf("template.Execute (empty slice): %v", err)
	}

	if unset.String() != empty.String() {
		t.Errorf("plan_planner.tmpl renders differently for nil vs. empty RepairFindings:\nnil:\n%s\nempty:\n%s", unset.String(), empty.String())
	}
	if strings.Contains(unset.String(), "prior plan-check attempt") {
		t.Errorf("plan_planner.tmpl rendered the D-04 findings block with no RepairFindings set:\n%s", unset.String())
	}
}

// TestPlanPlannerTemplate_RepairFindingsBlock asserts that a populated
// RepairFindings slice renders EVERY finding's severity/confidence/summary
// into the D-04 re-plan evidence block, addressed positively ("address
// EVERY finding"), not just the first one.
func TestPlanPlannerTemplate_RepairFindingsBlock(t *testing.T) {
	tmpl, err := LoadPromptTemplate("planner", "plan")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(planner, plan): %v", err)
	}

	in := pkgdispatch.EnvelopeIn{
		APIVersion: pkgdispatch.APIVersionV1Alpha1,
		Kind:       pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:    "uid-repair-findings-populated",
		Role:       "planner",
		Level:      "plan",
		Prompt:     "fixture prompt",
		Provider: pkgdispatch.ProviderSpec{
			Vendor: "anthropic",
			Model:  "claude-sonnet-4-6",
		},
		RepairFindings: []pkgdispatch.RepairFinding{
			{Severity: "blocker", Confidence: "high", Summary: "task-02 declares no verification contract"},
			{Severity: "advisory", Confidence: "medium", Summary: "task-01 and task-03 file-touch overlap is unexplained"},
		},
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, in); err != nil {
		t.Fatalf("template.Execute: %v", err)
	}
	rendered := buf.String()

	if !strings.Contains(rendered, "Address EVERY finding") {
		t.Errorf("plan_planner.tmpl RepairFindings block missing positive-instruction framing; rendered:\n%s", rendered)
	}
	for _, want := range []string{
		"[blocker/high] task-02 declares no verification contract",
		"[advisory/medium] task-01 and task-03 file-touch overlap is unexplained",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("plan_planner.tmpl RepairFindings block missing finding %q; rendered:\n%s", want, rendered)
		}
	}
}

// TestPlanPlannerTemplate_FanoutCeilingAbsentUnchanged asserts that rendering
// plan_planner.tmpl with FanoutMaxShape unset (its zero value) produces
// output byte-identical to rendering with FanoutMaxShape explicitly set to
// 0 — proving the D-11 fan-out ceiling block contributes zero bytes when
// there is no ceiling to advertise (fan-out dark = prompt unchanged for
// non-fanout deployments, matching the pre-Phase-56 output exactly).
func TestPlanPlannerTemplate_FanoutCeilingAbsentUnchanged(t *testing.T) {
	tmpl, err := LoadPromptTemplate("planner", "plan")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(planner, plan): %v", err)
	}

	base := pkgdispatch.EnvelopeIn{
		APIVersion: pkgdispatch.APIVersionV1Alpha1,
		Kind:       pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:    "uid-fanout-ceiling-absent",
		Role:       "planner",
		Level:      "plan",
		Prompt:     "fixture prompt",
		Provider: pkgdispatch.ProviderSpec{
			Vendor: "anthropic",
			Model:  "claude-sonnet-4-6",
		},
	}

	var unset, zero bytes.Buffer
	if err := tmpl.Execute(&unset, base); err != nil {
		t.Fatalf("template.Execute (unset): %v", err)
	}

	zeroIn := base
	zeroIn.FanoutMaxShape = 0
	if err := tmpl.Execute(&zero, zeroIn); err != nil {
		t.Fatalf("template.Execute (explicit zero): %v", err)
	}

	if unset.String() != zero.String() {
		t.Errorf("plan_planner.tmpl renders differently for unset vs. explicit-zero FanoutMaxShape:\nunset:\n%s\nzero:\n%s", unset.String(), zero.String())
	}
	if strings.Contains(unset.String(), "fan-out block") {
		t.Errorf("plan_planner.tmpl rendered the D-11 fan-out ceiling block with no FanoutMaxShape set:\n%s", unset.String())
	}
}

// TestPlanPlannerTemplate_FanoutCeilingBlock asserts that a non-zero
// FanoutMaxShape renders the D-11 ceiling directive with explicit
// per-emission scope and the tidepool JSON shape example.
func TestPlanPlannerTemplate_FanoutCeilingBlock(t *testing.T) {
	tmpl, err := LoadPromptTemplate("planner", "plan")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(planner, plan): %v", err)
	}

	in := pkgdispatch.EnvelopeIn{
		APIVersion:     pkgdispatch.APIVersionV1Alpha1,
		Kind:           pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:        "uid-fanout-ceiling-block",
		Role:           "planner",
		Level:          "plan",
		Prompt:         "fixture prompt",
		FanoutMaxShape: 5,
		Provider: pkgdispatch.ProviderSpec{
			Vendor: "anthropic",
			Model:  "claude-sonnet-4-6",
		},
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, in); err != nil {
		t.Fatalf("template.Execute: %v", err)
	}
	rendered := buf.String()

	if !strings.Contains(rendered, "N <= 5") {
		t.Errorf("plan_planner.tmpl FanoutMaxShape block missing the per-emission ceiling interpolation; rendered:\n%s", rendered)
	}
	if !strings.Contains(rendered, `"tidepool": {"n": <N>, "reduce"`) {
		t.Errorf("plan_planner.tmpl FanoutMaxShape block missing the tidepool JSON shape example; rendered:\n%s", rendered)
	}
	if !strings.Contains(rendered, "not just the first") {
		t.Errorf("plan_planner.tmpl FanoutMaxShape block missing the every-emission (not just the first) scope directive; rendered:\n%s", rendered)
	}
}

// TestPlanPlannerTemplate_RungAbsentUnchanged asserts the D-A4 non-regression
// (Phase 57 D-G1, plan 57-17): rendering plan_planner.tmpl with Rung=="" (the
// ordinary hierarchy-planner shape) is byte-identical to the same render with
// no Rung field touched at all — proving the new {{if .Rung}} block
// contributes zero bytes when there is nothing rung-specific to report. The
// AUTHORITATIVE byte-for-byte proof against the PRE-D-G1 template is the
// frozen internal/eval golden file + byte ratchet for plan_planner (both LEFT
// UNCOMMITTED-TO-CHANGE by this plan, per its own envelopeFor fixture never
// setting Rung): TestGoldenRender_PlanPlanner and TestByteRatchet_PlanPlanner
// continue to pass unmodified after this template edit, which is the
// unregenerated proof — this in-package test cannot reproduce that without
// duplicating the eval fixture (mirroring the identical rationale already
// recorded above for TestPlanPlannerTemplate_RepairFindingsAbsentUnchanged).
func TestPlanPlannerTemplate_RungAbsentUnchanged(t *testing.T) {
	tmpl, err := LoadPromptTemplate("planner", "plan")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(planner, plan): %v", err)
	}

	base := pkgdispatch.EnvelopeIn{
		APIVersion: pkgdispatch.APIVersionV1Alpha1,
		Kind:       pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:    "uid-rung-absent",
		Role:       "planner",
		Level:      "plan",
		Prompt:     "fixture prompt",
		Provider: pkgdispatch.ProviderSpec{
			Vendor: "anthropic",
			Model:  "claude-sonnet-4-6",
		},
	}

	var untouched, explicitEmpty bytes.Buffer
	if err := tmpl.Execute(&untouched, base); err != nil {
		t.Fatalf("template.Execute (Rung untouched): %v", err)
	}

	emptyIn := base
	emptyIn.Rung = ""
	if err := tmpl.Execute(&explicitEmpty, emptyIn); err != nil {
		t.Fatalf("template.Execute (Rung explicit empty): %v", err)
	}

	if untouched.String() != explicitEmpty.String() {
		t.Errorf("plan_planner.tmpl renders differently for untouched vs. explicit-empty Rung:\nuntouched:\n%s\nexplicit-empty:\n%s", untouched.String(), explicitEmpty.String())
	}
	for _, absent := range []string{"WRITE-CAPABLE planner", "worktrees/" + base.TaskUID, "do not push"} {
		if strings.Contains(untouched.String(), absent) {
			t.Errorf("plan_planner.tmpl rendered the D-G1 rung directive block with no Rung set (found %q); rendered:\n%s", absent, untouched.String())
		}
	}
}

// TestPlanPlannerTemplate_RungDirectiveBlock asserts that a rung-marked
// dispatch (Rung=="plan") renders all three required directives (Phase 57
// D-G1): the per-Task worktree path, an explicit commit instruction naming
// both branches, and an explicit do-not-push/do-not-switch-checkout
// prohibition — three separate sentences, since the model does not
// generalize one directive's scope to the others (CLAUDE.md Opus prompting
// guidance).
func TestPlanPlannerTemplate_RungDirectiveBlock(t *testing.T) {
	tmpl, err := LoadPromptTemplate("planner", "plan")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(planner, plan): %v", err)
	}

	in := pkgdispatch.EnvelopeIn{
		APIVersion: pkgdispatch.APIVersionV1Alpha1,
		Kind:       pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:    "uid-rung-directive",
		Role:       "planner",
		Level:      "plan",
		Rung:       "plan",
		Branch:     "tide/run-test-project-123",
		Prompt:     "fixture prompt",
		Provider: pkgdispatch.ProviderSpec{
			Vendor: "anthropic",
			Model:  "claude-sonnet-4-6",
		},
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, in); err != nil {
		t.Fatalf("template.Execute: %v", err)
	}
	rendered := buf.String()

	if !strings.Contains(rendered, "/workspace/worktrees/uid-rung-directive/") {
		t.Errorf("plan_planner.tmpl rung block missing the per-Task worktree path; rendered:\n%s", rendered)
	}
	if !strings.Contains(rendered, "git commit") || !strings.Contains(rendered, "tide/wt-uid-rung-directive") || !strings.Contains(rendered, in.Branch) {
		t.Errorf("plan_planner.tmpl rung block missing the literal git-commit directive naming both branches; rendered:\n%s", rendered)
	}
	if !strings.Contains(strings.ToLower(rendered), "do not push") {
		t.Errorf("plan_planner.tmpl rung block missing the do-not-push directive; rendered:\n%s", rendered)
	}
}

// TestPlanPlannerTemplate_RungByteRatchet is a STRICT frozen-byte-count
// ratchet for the Rung=="plan" render, scoped to this file per plan 57-17's
// file list (internal/eval/testdata/ratchets/plan_planner.txt is
// deliberately left untouched — see TestPlanPlannerTemplate_RungAbsentUnchanged).
// Any divergence — growth or shrink — means the block changed and this
// constant must move in the SAME deliberate commit (the STRICT ratchet rule
// applied at file scope, mirroring internal/eval's ratchetAssert).
func TestPlanPlannerTemplate_RungByteRatchet(t *testing.T) {
	tmpl, err := LoadPromptTemplate("planner", "plan")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(planner, plan): %v", err)
	}

	in := pkgdispatch.EnvelopeIn{
		APIVersion: pkgdispatch.APIVersionV1Alpha1,
		Kind:       pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:    "eval-fixture-uid-000",
		Role:       "planner",
		Level:      "plan",
		Rung:       "plan",
		Branch:     "tide/run-test-project-123",
		Prompt:     "EVAL FIXTURE: do not submit",
		Provider: pkgdispatch.ProviderSpec{
			Vendor: "anthropic",
			Model:  "claude-sonnet-4-6",
		},
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, in); err != nil {
		t.Fatalf("template.Execute: %v", err)
	}

	// Frozen ratchet: the byte count of the SAME fixture shape as the
	// internal/eval golden (TaskUID "eval-fixture-uid-000"), with Rung=="plan"
	// and Branch set. The internal/eval ordinary-planner ratchet for this
	// fixture (Rung=="") is 3985 bytes (testdata/ratchets/plan_planner.txt,
	// unchanged by this plan) — this is the "after" byte count for the SAME
	// fixture WITH the rung directive block populated. Both numbers are
	// recorded in the 57-17-SUMMARY.md before/after table.
	//
	// Bumped 4634 -> 4908 -> 4858 in plan 57-18 (gap closure): a first pass
	// spelled out a literal `git add -A && git commit -m ...` sequence
	// (4908), then re-lapping showed that instruction is actively unsafe —
	// the model's own Bash call for it either no-ops or hard-fails the whole
	// `claude` invocation under `--permission-mode acceptEdits` (Write/Edit
	// only, not Bash). The directive now tells the model NOT to run git
	// itself; see PromptTemplateVersion's v9 comment in prompt_templates.go.
	const wantBytes = 4858
	if buf.Len() != wantBytes {
		t.Errorf("plan_planner.tmpl (Rung==\"plan\") byte count changed: rendered %d bytes, frozen ratchet %d — update this constant in the same deliberate commit if the template change is intentional", buf.Len(), wantBytes)
	}
}

// ============================================================
// Phase 59 Plan 09 (D-04/D-18 second trigger leg): GenerateFilterN emission
// directives in the three EMITTER templates — phase_planner.tmpl (Plan
// child), milestone_planner.tmpl (Phase child), project_planner.tmpl
// (Milestone child). plan_planner.tmpl is deliberately untouched (it emits
// Task children via the tidepool block, not generateFilter — see the
// package's own TestPlanPlannerTemplate_FanoutCeilingAbsentUnchanged
// precedent above, which this section mirrors one level up for each of the
// three emitter levels).
//
// Each template gets the same three-test shape as the FanoutMaxShape/Rung
// precedent above: (1) AbsentUnchanged proves a dark (zero/unset)
// GenerateFilterN renders byte-identically and the block is absent; (2)
// Block proves a lit (non-zero) GenerateFilterN renders the directive with
// the explicit per-emission-scope phrasing; (3) ByteRatchet freezes the lit
// render's byte count so a future edit must update it deliberately. The
// internal/eval dark-fixture ratchets (testdata/ratchets/{phase,milestone,
// project}_planner.txt) are LEFT UNCOMMITTED-TO-CHANGE by this plan — see
// TestGoldenRender_PhasePlanner et al., which continue to pass unmodified
// after these template edits (proven by internal/eval's own test run).
// ============================================================

// TestPhasePlannerTemplate_GenerateFilterAbsentUnchanged asserts that
// rendering phase_planner.tmpl with GenerateFilterN==0 (the ordinary,
// gate-closed shape) is byte-identical whether the field is left untouched
// or set explicitly to zero, and that the D-04 directive block is absent —
// mirroring TestPlanPlannerTemplate_FanoutCeilingAbsentUnchanged one level
// up (D-15: dark = unchanged).
func TestPhasePlannerTemplate_GenerateFilterAbsentUnchanged(t *testing.T) {
	tmpl, err := LoadPromptTemplate("planner", "phase")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(planner, phase): %v", err)
	}

	base := pkgdispatch.EnvelopeIn{
		APIVersion: pkgdispatch.APIVersionV1Alpha1,
		Kind:       pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:    "uid-genfilter-phase-absent",
		Role:       "planner",
		Level:      "phase",
		Prompt:     "fixture prompt",
		Provider: pkgdispatch.ProviderSpec{
			Vendor: "anthropic",
			Model:  "claude-sonnet-4-6",
		},
	}

	var unset, zero bytes.Buffer
	if err := tmpl.Execute(&unset, base); err != nil {
		t.Fatalf("template.Execute (unset): %v", err)
	}
	zeroIn := base
	zeroIn.GenerateFilterN = 0
	if err := tmpl.Execute(&zero, zeroIn); err != nil {
		t.Fatalf("template.Execute (explicit zero): %v", err)
	}

	if unset.String() != zero.String() {
		t.Errorf("phase_planner.tmpl renders differently for unset vs. explicit-zero GenerateFilterN:\nunset:\n%s\nzero:\n%s", unset.String(), zero.String())
	}
	if strings.Contains(unset.String(), "generateFilter") {
		t.Errorf("phase_planner.tmpl rendered the D-04 generateFilter block with no GenerateFilterN set:\n%s", unset.String())
	}
}

// TestPhasePlannerTemplate_GenerateFilterBlock asserts that a non-zero
// GenerateFilterN renders the D-04 directive naming the Plan child, the
// generateFilter JSON shape, and the explicit per-emission-scope phrasing
// ("not just the first") reused verbatim from plan_planner.tmpl's
// FanoutMaxShape block.
func TestPhasePlannerTemplate_GenerateFilterBlock(t *testing.T) {
	tmpl, err := LoadPromptTemplate("planner", "phase")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(planner, phase): %v", err)
	}

	in := pkgdispatch.EnvelopeIn{
		APIVersion:      pkgdispatch.APIVersionV1Alpha1,
		Kind:            pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:         "uid-genfilter-phase-block",
		Role:            "planner",
		Level:           "phase",
		Prompt:          "fixture prompt",
		GenerateFilterN: 5,
		Provider: pkgdispatch.ProviderSpec{
			Vendor: "anthropic",
			Model:  "claude-sonnet-4-6",
		},
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, in); err != nil {
		t.Fatalf("template.Execute: %v", err)
	}
	rendered := buf.String()

	if !strings.Contains(rendered, "Plan child") {
		t.Errorf("phase_planner.tmpl GenerateFilterN block missing the Plan-child directive; rendered:\n%s", rendered)
	}
	if !strings.Contains(rendered, `"generateFilter": {"n": <N>}`) {
		t.Errorf("phase_planner.tmpl GenerateFilterN block missing the generateFilter JSON shape example; rendered:\n%s", rendered)
	}
	if !strings.Contains(rendered, "N <= 5") {
		t.Errorf("phase_planner.tmpl GenerateFilterN block missing the per-emission ceiling interpolation; rendered:\n%s", rendered)
	}
	if !strings.Contains(rendered, "not just the first") {
		t.Errorf("phase_planner.tmpl GenerateFilterN block missing the every-emission (not just the first) scope directive; rendered:\n%s", rendered)
	}
}

// TestPhasePlannerTemplate_GenerateFilterByteRatchet is a STRICT
// frozen-byte-count ratchet for the GenerateFilterN>0 render, scoped to this
// file (mirrors TestPlanPlannerTemplate_RungByteRatchet — the
// internal/eval dark-fixture ratchet, testdata/ratchets/phase_planner.txt,
// is deliberately left untouched; see TestPhasePlannerTemplate_GenerateFilterAbsentUnchanged).
func TestPhasePlannerTemplate_GenerateFilterByteRatchet(t *testing.T) {
	tmpl, err := LoadPromptTemplate("planner", "phase")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(planner, phase): %v", err)
	}

	in := pkgdispatch.EnvelopeIn{
		APIVersion:      pkgdispatch.APIVersionV1Alpha1,
		Kind:            pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:         "eval-fixture-uid-000",
		Role:            "planner",
		Level:           "phase",
		GenerateFilterN: 5,
		Prompt:          "EVAL FIXTURE: do not submit",
		Provider: pkgdispatch.ProviderSpec{
			Vendor: "anthropic",
			Model:  "claude-sonnet-4-6",
		},
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, in); err != nil {
		t.Fatalf("template.Execute: %v", err)
	}

	const wantBytes = 2349
	if buf.Len() != wantBytes {
		t.Errorf("phase_planner.tmpl (GenerateFilterN==5) byte count changed: rendered %d bytes, frozen ratchet %d — update this constant in the same deliberate commit if the template change is intentional", buf.Len(), wantBytes)
	}
}

// TestMilestonePlannerTemplate_GenerateFilterAbsentUnchanged mirrors
// TestPhasePlannerTemplate_GenerateFilterAbsentUnchanged one level up:
// milestone_planner.tmpl's directive covers its Phase children.
func TestMilestonePlannerTemplate_GenerateFilterAbsentUnchanged(t *testing.T) {
	tmpl, err := LoadPromptTemplate("planner", "milestone")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(planner, milestone): %v", err)
	}

	base := pkgdispatch.EnvelopeIn{
		APIVersion: pkgdispatch.APIVersionV1Alpha1,
		Kind:       pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:    "uid-genfilter-ms-absent",
		Role:       "planner",
		Level:      "milestone",
		Prompt:     "fixture prompt",
		Provider: pkgdispatch.ProviderSpec{
			Vendor: "anthropic",
			Model:  "claude-sonnet-4-6",
		},
	}

	var unset, zero bytes.Buffer
	if err := tmpl.Execute(&unset, base); err != nil {
		t.Fatalf("template.Execute (unset): %v", err)
	}
	zeroIn := base
	zeroIn.GenerateFilterN = 0
	if err := tmpl.Execute(&zero, zeroIn); err != nil {
		t.Fatalf("template.Execute (explicit zero): %v", err)
	}

	if unset.String() != zero.String() {
		t.Errorf("milestone_planner.tmpl renders differently for unset vs. explicit-zero GenerateFilterN:\nunset:\n%s\nzero:\n%s", unset.String(), zero.String())
	}
	if strings.Contains(unset.String(), "generateFilter") {
		t.Errorf("milestone_planner.tmpl rendered the D-04 generateFilter block with no GenerateFilterN set:\n%s", unset.String())
	}
}

// TestMilestonePlannerTemplate_GenerateFilterBlock mirrors
// TestPhasePlannerTemplate_GenerateFilterBlock one level up: the directive
// names the Phase child.
func TestMilestonePlannerTemplate_GenerateFilterBlock(t *testing.T) {
	tmpl, err := LoadPromptTemplate("planner", "milestone")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(planner, milestone): %v", err)
	}

	in := pkgdispatch.EnvelopeIn{
		APIVersion:      pkgdispatch.APIVersionV1Alpha1,
		Kind:            pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:         "uid-genfilter-ms-block",
		Role:            "planner",
		Level:           "milestone",
		Prompt:          "fixture prompt",
		GenerateFilterN: 6,
		Provider: pkgdispatch.ProviderSpec{
			Vendor: "anthropic",
			Model:  "claude-sonnet-4-6",
		},
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, in); err != nil {
		t.Fatalf("template.Execute: %v", err)
	}
	rendered := buf.String()

	if !strings.Contains(rendered, "Phase child") {
		t.Errorf("milestone_planner.tmpl GenerateFilterN block missing the Phase-child directive; rendered:\n%s", rendered)
	}
	if !strings.Contains(rendered, `"generateFilter": {"n": <N>}`) {
		t.Errorf("milestone_planner.tmpl GenerateFilterN block missing the generateFilter JSON shape example; rendered:\n%s", rendered)
	}
	if !strings.Contains(rendered, "N <= 6") {
		t.Errorf("milestone_planner.tmpl GenerateFilterN block missing the per-emission ceiling interpolation; rendered:\n%s", rendered)
	}
	if !strings.Contains(rendered, "not just the first") {
		t.Errorf("milestone_planner.tmpl GenerateFilterN block missing the every-emission (not just the first) scope directive; rendered:\n%s", rendered)
	}
}

// TestMilestonePlannerTemplate_GenerateFilterByteRatchet mirrors
// TestPhasePlannerTemplate_GenerateFilterByteRatchet one level up (the
// internal/eval dark-fixture ratchet, testdata/ratchets/milestone_planner.txt,
// is deliberately left untouched).
func TestMilestonePlannerTemplate_GenerateFilterByteRatchet(t *testing.T) {
	tmpl, err := LoadPromptTemplate("planner", "milestone")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(planner, milestone): %v", err)
	}

	in := pkgdispatch.EnvelopeIn{
		APIVersion:      pkgdispatch.APIVersionV1Alpha1,
		Kind:            pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:         "eval-fixture-uid-000",
		Role:            "planner",
		Level:           "milestone",
		GenerateFilterN: 6,
		Prompt:          "EVAL FIXTURE: do not submit",
		Provider: pkgdispatch.ProviderSpec{
			Vendor: "anthropic",
			Model:  "claude-sonnet-4-6",
		},
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, in); err != nil {
		t.Fatalf("template.Execute: %v", err)
	}

	const wantBytes = 2239
	if buf.Len() != wantBytes {
		t.Errorf("milestone_planner.tmpl (GenerateFilterN==6) byte count changed: rendered %d bytes, frozen ratchet %d — update this constant in the same deliberate commit if the template change is intentional", buf.Len(), wantBytes)
	}
}

// TestProjectPlannerTemplate_GenerateFilterAbsentUnchanged mirrors
// TestPhasePlannerTemplate_GenerateFilterAbsentUnchanged one level up:
// project_planner.tmpl's directive covers its Milestone children.
func TestProjectPlannerTemplate_GenerateFilterAbsentUnchanged(t *testing.T) {
	tmpl, err := LoadPromptTemplate("planner", "project")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(planner, project): %v", err)
	}

	base := pkgdispatch.EnvelopeIn{
		APIVersion: pkgdispatch.APIVersionV1Alpha1,
		Kind:       pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:    "uid-genfilter-proj-absent",
		Role:       "planner",
		Level:      "project",
		Prompt:     "fixture prompt",
		Provider: pkgdispatch.ProviderSpec{
			Vendor: "anthropic",
			Model:  "claude-sonnet-4-6",
		},
	}

	var unset, zero bytes.Buffer
	if err := tmpl.Execute(&unset, base); err != nil {
		t.Fatalf("template.Execute (unset): %v", err)
	}
	zeroIn := base
	zeroIn.GenerateFilterN = 0
	if err := tmpl.Execute(&zero, zeroIn); err != nil {
		t.Fatalf("template.Execute (explicit zero): %v", err)
	}

	if unset.String() != zero.String() {
		t.Errorf("project_planner.tmpl renders differently for unset vs. explicit-zero GenerateFilterN:\nunset:\n%s\nzero:\n%s", unset.String(), zero.String())
	}
	if strings.Contains(unset.String(), "generateFilter") {
		t.Errorf("project_planner.tmpl rendered the D-04 generateFilter block with no GenerateFilterN set:\n%s", unset.String())
	}
}

// TestProjectPlannerTemplate_GenerateFilterBlock mirrors
// TestPhasePlannerTemplate_GenerateFilterBlock one level up: the directive
// names the Milestone child.
func TestProjectPlannerTemplate_GenerateFilterBlock(t *testing.T) {
	tmpl, err := LoadPromptTemplate("planner", "project")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(planner, project): %v", err)
	}

	in := pkgdispatch.EnvelopeIn{
		APIVersion:      pkgdispatch.APIVersionV1Alpha1,
		Kind:            pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:         "uid-genfilter-proj-block",
		Role:            "planner",
		Level:           "project",
		Prompt:          "fixture prompt",
		GenerateFilterN: 8,
		Provider: pkgdispatch.ProviderSpec{
			Vendor: "anthropic",
			Model:  "claude-sonnet-4-6",
		},
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, in); err != nil {
		t.Fatalf("template.Execute: %v", err)
	}
	rendered := buf.String()

	if !strings.Contains(rendered, "Milestone child") {
		t.Errorf("project_planner.tmpl GenerateFilterN block missing the Milestone-child directive; rendered:\n%s", rendered)
	}
	if !strings.Contains(rendered, `"generateFilter": {"n": <N>}`) {
		t.Errorf("project_planner.tmpl GenerateFilterN block missing the generateFilter JSON shape example; rendered:\n%s", rendered)
	}
	if !strings.Contains(rendered, "N <= 8") {
		t.Errorf("project_planner.tmpl GenerateFilterN block missing the per-emission ceiling interpolation; rendered:\n%s", rendered)
	}
	if !strings.Contains(rendered, "not just the first") {
		t.Errorf("project_planner.tmpl GenerateFilterN block missing the every-emission (not just the first) scope directive; rendered:\n%s", rendered)
	}
}

// TestProjectPlannerTemplate_GenerateFilterByteRatchet mirrors
// TestPhasePlannerTemplate_GenerateFilterByteRatchet one level up (the
// internal/eval dark-fixture ratchet, testdata/ratchets/project_planner.txt,
// is deliberately left untouched).
func TestProjectPlannerTemplate_GenerateFilterByteRatchet(t *testing.T) {
	tmpl, err := LoadPromptTemplate("planner", "project")
	if err != nil {
		t.Fatalf("LoadPromptTemplate(planner, project): %v", err)
	}

	in := pkgdispatch.EnvelopeIn{
		APIVersion:      pkgdispatch.APIVersionV1Alpha1,
		Kind:            pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:         "eval-fixture-uid-000",
		Role:            "planner",
		Level:           "project",
		GenerateFilterN: 8,
		Prompt:          "EVAL FIXTURE: do not submit",
		Provider: pkgdispatch.ProviderSpec{
			Vendor: "anthropic",
			Model:  "claude-sonnet-4-6",
		},
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, in); err != nil {
		t.Fatalf("template.Execute: %v", err)
	}

	const wantBytes = 3053
	if buf.Len() != wantBytes {
		t.Errorf("project_planner.tmpl (GenerateFilterN==8) byte count changed: rendered %d bytes, frozen ratchet %d — update this constant in the same deliberate commit if the template change is intentional", buf.Len(), wantBytes)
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
		{"executor", "phase"}, // valid role + valid level, invalid combo
		{"shadow", "plan"},    // valid new role, wrong level — the loader's
		// fail-closed behavior must not have widened beyond the single
		// registered (shadow, system) combo
		{"filter", "plan"}, // same guard for the (filter, system) combo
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
