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
