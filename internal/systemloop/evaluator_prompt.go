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

package systemloop

import (
	"bytes"
	"fmt"

	"github.com/jsquirrelz/tide/internal/subagent/common"
)

// SystemEvalContext is the render-data contract for
// templates/system_verifier.tmpl — a candidate-vs-baseline judgment. This is
// a deliberate deviation from common.LoadPromptTemplate's documented
// "context is an EnvelopeIn value" note (prompt_templates.go): a System-loop
// evaluation compares a declared CANDIDATE against a declared BASELINE,
// neither of which an EnvelopeIn carries — there is no TaskUID/worktree/gate
// command for this dispatch (RESEARCH.md: the system evaluator judges
// declared, rendered text, not a live gate-command re-run). The loader
// contract itself (filename convention + embed.FS) is unchanged; only the
// execution context type differs for this one (role, level) tuple.
type SystemEvalContext struct {
	// CandidateKind mirrors SystemCandidate.Spec.Kind (template|prompt|
	// runtime|config).
	CandidateKind string

	// CandidateVersion mirrors SystemCandidate.Spec.Version.
	CandidateVersion string

	// CandidateDescription mirrors SystemCandidate.Spec.Description. Empty
	// omits the "Description:" line entirely (optional field).
	CandidateDescription string

	// Model mirrors CandidateIdentity.Model. Empty omits the "Model:" line.
	Model string

	// PromptVersion mirrors CandidateIdentity.PromptVersion. Empty omits the
	// "Prompt version:" line.
	PromptVersion string

	// RuntimeVersion mirrors CandidateIdentity.RuntimeVersion. Empty omits
	// the "Runtime version:" line.
	RuntimeVersion string

	// ChangedPaths mirrors SystemCandidate.Spec.ChangedPaths — every
	// declared path is rendered, not a sample (Opus literalness: state scope
	// explicitly).
	ChangedPaths []string

	// BaselineRef mirrors BaselineSnapshot.Ref.
	BaselineRef string

	// BaselineSummary mirrors BaselineSnapshot.Summary. Empty omits the
	// "Summary:" line.
	BaselineSummary string
}

// RenderSystemEvaluatorPrompt loads templates/system_verifier.tmpl via
// common.LoadPromptTemplate("verifier", "system") and executes it against
// evalCtx, returning the rendered prompt body.
func RenderSystemEvaluatorPrompt(evalCtx SystemEvalContext) (string, error) {
	tmpl, err := common.LoadPromptTemplate("verifier", "system")
	if err != nil {
		return "", fmt.Errorf("systemloop: load evaluator prompt template: %w", err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, evalCtx); err != nil {
		return "", fmt.Errorf("systemloop: render evaluator prompt template: %w", err)
	}
	return buf.String(), nil
}

// ShadowFloorContext is the render-data contract for
// templates/system_shadow.tmpl — Phase 57 D-03/D-04's absolute-floor
// shadow-pair judgment of ONE candidate (the LangGraph sibling) with the
// incumbent CLI sibling supplied only as a regression-spotting reference,
// never a score to beat. Like SystemEvalContext, this is a deliberate
// deviation from common.LoadPromptTemplate's documented "context is an
// EnvelopeIn value" note: a shadow-pair floor judgment compares two
// declared fan-out siblings, neither of which an EnvelopeIn carries. The
// loader contract itself (filename convention + embed.FS) is unchanged;
// only the execution context type differs for this (role, level) tuple.
type ShadowFloorContext struct {
	// Rung is the planner rung under judgment: project|milestone|phase|plan
	// (D-06's bottom-up promotion order).
	Rung string

	// FixturePrompt is bounded prose describing the fixture both shadow-pair
	// siblings ran against (D-02: same fixture, fresh dispatch each).
	FixturePrompt string

	// CandidateBranch is the LangGraph sibling's committed branch
	// (Phase 56 D-07 branch-per-sibling isolation).
	CandidateBranch string

	// CandidateUID is the LangGraph sibling Task's own UID — TRANSPORT ONLY.
	// Carried onto the evaluator Job's env as
	// BuildOptions.ShadowCandidateUID (TIDE_SHADOW_CANDIDATE_UID); NEVER
	// rendered by the template (quick task 260729-lge2). The manager no
	// longer reads sibling envelopes cross-namespace — the pod-side
	// deterministic pre-step (shadow_evidence.py) reads this sibling's own
	// out.json from the evaluator pod's OWN mounted project PVC and
	// substitutes the __CANDIDATE_CHILD_EVIDENCE__ token before the agent
	// runs.
	CandidateUID string

	// ReferenceBranch is the incumbent CLI sibling's committed branch —
	// D-02's BaselineSnapshot.Ref, supplied here as shadow-pair context.
	ReferenceBranch string

	// ReferenceUID is the CLI sibling Task's own UID — TRANSPORT ONLY, same
	// contract as CandidateUID above (BuildOptions.ShadowReferenceUID /
	// TIDE_SHADOW_REFERENCE_UID / __REFERENCE_CHILD_EVIDENCE__).
	ReferenceUID string

	// CandidateImage is the LangGraph sibling's dispatch image. Empty omits
	// the "Image:" line (optional field).
	CandidateImage string

	// ReferenceImage is the CLI sibling's dispatch image. Empty omits the
	// "Image:" line (optional field).
	ReferenceImage string
}

// RenderShadowFloorPrompt loads templates/system_shadow.tmpl via
// common.LoadPromptTemplate("shadow", "system") and executes it against
// floorCtx, returning the rendered prompt body.
//
// Two facts the next reader will otherwise get wrong:
//
//  1. "shadow" is a TEMPLATE-SELECTION key only. The dispatched envelope's
//     Role stays "verifier" and Level stays "system" — the image's
//     entrypoint (cmd/tide-langgraph-verifier/verifier/__main__.py) writes a
//     verdict for a pure-judgment dispatch only on the level == "system"
//     branch, so a different envelope Level would silently produce no
//     verdict at all.
//  2. This renderer never replaces RenderSystemEvaluatorPrompt. Both
//     coexist: RenderSystemEvaluatorPrompt renders the comparative
//     candidate-vs-baseline judgment (templates/system_verifier.tmpl),
//     RenderShadowFloorPrompt renders the absolute-floor shadow-pair
//     judgment (templates/system_shadow.tmpl). Plan 57-12 selects between
//     them at dispatch time.
func RenderShadowFloorPrompt(floorCtx ShadowFloorContext) (string, error) {
	tmpl, err := common.LoadPromptTemplate("shadow", "system")
	if err != nil {
		return "", fmt.Errorf("systemloop: load shadow floor prompt template: %w", err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, floorCtx); err != nil {
		return "", fmt.Errorf("systemloop: render shadow floor prompt template: %w", err)
	}
	return buf.String(), nil
}

// ExecutorShadowFloorContext is the render-data contract for
// templates/system_shadow_executor.tmpl — Phase 60 MIG-05's absolute-floor
// shadow-pair judgment of ONE candidate (the LangGraph executor sibling)
// against the four locked D-05 agent-loop dimensions (tool-loop behavior,
// commit-protocol fidelity, diff correctness, tool-error recovery), with the
// incumbent CLI executor sibling supplied only as a regression-spotting
// reference, never a score to beat — mirrors ShadowFloorContext's identical
// floor semantics one rung down. Like ShadowFloorContext, this is a
// deliberate deviation from common.LoadPromptTemplate's documented "context
// is an EnvelopeIn value" note: the loader contract itself (filename
// convention + embed.FS) is unchanged; only the execution context type
// differs for this (role, level) tuple.
//
// Unlike the planner floor, this evaluation judges from a REAL evidence
// packet (D-07) rather than declared summaries alone — diff correctness
// needs the diff, tool-loop behavior needs the trace. The evidence fields
// below are plain strings. In PRODUCTION they are POD-SIDE-substituted
// placeholder tokens that Phase 60's executor_evidence.py fills from each
// sibling's real worktree (including running the fixture gate command
// against each sibling worktree for the gate-command result) — the same
// pod-side-substitution discipline the planner floor's
// __CANDIDATE_CHILD_EVIDENCE__ token uses (quick task 260729-lge2: no
// manager cross-namespace reads). They carry no sibling identity, so they
// stay transport-free even though CandidateUID/ReferenceUID (below) do not.
type ExecutorShadowFloorContext struct {
	// Rung is the executor rung under judgment — always "task" (D-01's
	// TidepoolSpec.Rung enum widen), carried as a field rather than a
	// literal for structural parity with ShadowFloorContext.
	Rung string

	// FixturePrompt is bounded prose describing the fixture both shadow-pair
	// siblings ran against (D-18: a real small coding task with a gate
	// command, so all four dimensions produce real signal).
	FixturePrompt string

	// CandidateBranch is the LangGraph sibling's committed branch
	// (Phase 56 D-07 branch-per-sibling isolation).
	CandidateBranch string

	// CandidateUID is the LangGraph sibling Task's own UID — TRANSPORT ONLY,
	// same contract as ShadowFloorContext.CandidateUID; NEVER rendered by
	// the template.
	CandidateUID string

	// CandidateImage is the LangGraph sibling's dispatch image. Empty omits
	// the "Image:" line (optional field).
	CandidateImage string

	// CandidateDiff is the candidate's redacted branch-diff excerpt (D-06's
	// diff-correctness LLM-judged half; redact-then-truncate ordering per
	// redact.py's chokepoint discipline).
	CandidateDiff string

	// CandidateGateResult is the fixture gate-command result (PASS/FAIL)
	// against the candidate's worktree — D-06's diff-correctness
	// deterministic mechanical half.
	CandidateGateResult string

	// CandidateRunEvidence is a bounded summary of the candidate's
	// RunEvidence/TerminalReason off its envelope (D-06's commit-protocol
	// deterministic half).
	CandidateRunEvidence string

	// CandidateToolLoopTrace is a bounded summary of the candidate's
	// tool-loop trace, feeding the tool-loop-behavior and tool-error-
	// recovery LLM-judged dimensions.
	CandidateToolLoopTrace string

	// ReferenceBranch is the incumbent CLI sibling's committed branch,
	// supplied here as shadow-pair context.
	ReferenceBranch string

	// ReferenceUID is the CLI sibling Task's own UID — TRANSPORT ONLY, same
	// contract as CandidateUID above.
	ReferenceUID string

	// ReferenceImage is the CLI sibling's dispatch image. Empty omits the
	// "Image:" line (optional field).
	ReferenceImage string

	// ReferenceDiff is the reference's redacted branch-diff excerpt.
	ReferenceDiff string

	// ReferenceGateResult is the fixture gate-command result (PASS/FAIL)
	// against the reference's worktree.
	ReferenceGateResult string

	// ReferenceRunEvidence is a bounded summary of the reference's
	// RunEvidence/TerminalReason off its envelope.
	ReferenceRunEvidence string

	// ReferenceToolLoopTrace is a bounded summary of the reference's
	// tool-loop trace.
	ReferenceToolLoopTrace string
}

// RenderExecutorShadowFloorPrompt loads templates/system_shadow_executor.tmpl
// via common.LoadPromptTemplate("shadow_executor", "system") and executes it
// against floorCtx, returning the rendered prompt body.
//
// "shadow_executor" is a TEMPLATE-SELECTION key only, mirroring "shadow"'s
// identical convention (RenderShadowFloorPrompt's own doc comment) — the
// dispatched envelope's Role stays "verifier" and Level stays "system".
// This renderer never replaces RenderShadowFloorPrompt: both coexist,
// selected by the caller's floorCtx.Rung (Phase 60's dispatch-selection
// branch in internal/systemloop/experiment_controller.go).
func RenderExecutorShadowFloorPrompt(floorCtx ExecutorShadowFloorContext) (string, error) {
	tmpl, err := common.LoadPromptTemplate("shadow_executor", "system")
	if err != nil {
		return "", fmt.Errorf("systemloop: load executor shadow floor prompt template: %w", err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, floorCtx); err != nil {
		return "", fmt.Errorf("systemloop: render executor shadow floor prompt template: %w", err)
	}
	return buf.String(), nil
}
