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
	"embed"
	"fmt"
	"text/template"
)

// CLAUDE.md anti-pattern, verbatim: "Don't vendor get-shit-done Markdown.
// Re-implement planner/executor prompts as compiled-in Go templates."
// The templates below are embedded into the binary at build time via go:embed
// so the running pod has zero runtime filesystem dependency on prompt content
// — there is no `kubectl apply -f prompts.yaml` story, no ConfigMap mount, no
// host bind-mount. The bytes ship inside the subagent image.

//go:embed templates/*.tmpl
var templateFS embed.FS

// PromptTemplateVersion is the compiled-in prompt-template version stamped
// onto [pkgdispatch.RunEvidence.PromptVersion] (Phase 50 D-03/EXEC-03). It is
// a single package-level version covering every template in this package —
// NOT per-template — matching the repo's explicit-compiled-const idiom
// (e.g. highSeverityFindingToken in pkg/dispatch/envelope.go) over an
// auto-derived content hash.
//
// MAINTENANCE RULE (applies to every template file in templates/*.tmpl, not
// just one): bump this const in the SAME commit as any prompt-template
// content change. PromptVersion is a run-evidence field consumed for
// cross-attempt evidence comparison (EXEC-03); a stale value silently
// corrupts that comparison by claiming two attempts ran the same prompt when
// they did not.
//
// v6 (Phase 56 FAN-01 Plan 07): added templates/task_reduce.tmpl (role=
// "reduce", the judge strategy's dispatch prompt) to the set this const
// versions.
//
// v7 (Phase 57 D-03): added templates/system_shadow.tmpl
// (LoadPromptTemplate("shadow", "system") — the floor-semantics shadow-pair
// judge prompt).
//
// v8 (Phase 57 D-G1, plan 57-17): added the {{if .Rung}}-guarded
// worktree/commit/no-push directive block to templates/plan_planner.tmpl.
// Renders as zero bytes when Rung=="" (the D-A4 non-regression for an
// ordinary hierarchy planner) — see plan_planner.tmpl's own WHY comment.
//
// v9 (plan 57-18, gap closure): the v8 directive told a write-capable rung
// sibling to "commit your work" without a literal command — a live cheap-tier
// lap showed the CLI sibling (claude-subagent) write PLAN.md into its own
// worktree, report exitCode=0/Succeeded, and never run `git commit`, leaving
// its tide/wt-<uid> branch with zero new commits. A first fix spelled out
// the literal `git add -A && git commit -m ...` sequence; re-lapping showed
// that instruction is actively unsafe — the model's own Bash call for it
// either silently no-ops or hard-fails the whole `claude` invocation
// (`claude exit 1`) under `--permission-mode acceptEdits`, which auto-
// approves only the Write/Edit tools, not Bash. The directive now tells the
// model NOT to run git itself; committing is a deterministic Go-side
// post-step (cmd/claude-subagent/main.go, env.IsRepoWriteCapable()) that
// runs unconditionally, mirroring the LangGraph sibling's own
// commit_worktree (never agent-invoked either). Still renders as zero bytes
// when Rung=="".
//
// v10 (Phase 59 FAN-04, plan 59-03): added templates/system_filter.tmpl
// (LoadPromptTemplate("filter", "system") — the generate-and-filter K=1
// per-candidate judge, D-05: blind against the seam's own spec, no
// reference/comparison leg — coexists with role="shadow"/role="verifier",
// level="system" the same way those two coexist today).
//
// v11 (Phase 60 MIG-05, plan 60-03): added templates/system_shadow_executor.tmpl
// (LoadPromptTemplate("shadow_executor", "system") — the task-executor rung's
// absolute-floor shadow-pair judge, mirroring system_shadow.tmpl's floor
// framing with the four locked D-05 agent-loop dimensions (tool-loop
// behavior, commit-protocol fidelity, diff correctness, tool-error
// recovery) in place of the planner floor's schema/decomposition/dependency/
// regression criteria, and a real injected evidence packet (D-07) in place
// of the planner floor's zero-evidence "declared summaries only" posture.
// Like system_shadow.tmpl and system_filter.tmpl before it, "shadow_executor"
// is a TEMPLATE-SELECTION key only — the dispatched envelope's Role stays
// "verifier". This template carries NO byte ratchet (only the five
// planner/executor templates in internal/eval/testdata/ratchets/ are
// ratcheted); it is pinned by TestRenderExecutorShadowFloorPrompt instead.
// v12 (Phase 61 FAN-05, plan 61-04): added templates/system_merge.tmpl
// (LoadPromptTemplate("merge", "system") — the tournament-selection graft
// merge stage, the "+1" in N*(1+K)+1: a planner-class dispatch grafting the
// bracket winner's artifact with every floor-clearing runner-up's best
// material, never a from-scratch rewrite. Dispatched via the UNMODIFIED
// rung-planner path (Role="planner", Rung != "") — this template's rendered
// output is staged to Spec.SharedContext and written to the project PVC by
// the reused Phase 59-14 prompt-writer Job, NOT delivered via EnvelopeIn.Prompt
// like a verifier dispatch. Like system_shadow.tmpl/system_filter.tmpl
// before it, "merge" is a TEMPLATE-SELECTION key only; this template carries
// NO byte ratchet (only the five planner/executor templates in
// internal/eval/testdata/ratchets/ are ratcheted) — it is pinned by
// TestRenderTournamentMergePrompt instead.
//
// v13 (Phase 61 FAN-05, plan 61-06): added the {{if .TournamentN}}-guarded
// tournament emission directive to templates/{phase,milestone,project}_planner.tmpl
// (the second trigger leg, D-10 — mirrors the existing {{if .GenerateFilterN}}
// block exactly, plus an explicit D-12 mutual-exclusion note: a "tournament"
// request and a "generateFilter" request are mutually exclusive on the same
// child). Renders as zero bytes when TournamentN is unset (D-15's dark-guard
// invariant) — plan_planner.tmpl is untouched (TaskSpec carries no
// GenerateFilterRequest/TournamentRequest field, D-09: Task-seam tournament
// is out of scope). The three edited templates ARE byte-ratcheted
// (internal/eval/testdata/ratchets/{phase,milestone,project}_planner.txt).
const PromptTemplateVersion = "v13"

// LoadPromptTemplate returns the compiled-in Go text/template for the given
// (role, level) tuple. Phase 52 D-09 ships ten templates — one per
// orchestrator-dispatched planner/executor/verifier level (project,
// milestone, phase, plan, task, plus a verifier for every level):
//
//   - role="planner",  level="project"    → templates/project_planner.tmpl
//   - role="planner",  level="milestone"  → templates/milestone_planner.tmpl
//   - role="planner",  level="phase"      → templates/phase_planner.tmpl
//   - role="planner",  level="plan"       → templates/plan_planner.tmpl
//   - role="executor", level="task"       → templates/task_executor.tmpl
//   - role="verifier", level="task"       → templates/task_verifier.tmpl
//   - role="verifier", level="plan"       → templates/plan_verifier.tmpl
//   - role="verifier", level="phase"      → templates/phase_verifier.tmpl
//   - role="verifier", level="milestone"  → templates/milestone_verifier.tmpl
//   - role="verifier", level="project"    → templates/project_verifier.tmpl
//   - role="reduce",   level="task"       → templates/task_reduce.tmpl (Phase
//     56 FAN-01 D-04's judge reduce strategy; siblings/reduce-quorum never
//     reach this seam)
//   - role="shadow",   level="system"     → templates/system_shadow.tmpl
//     (Phase 57 D-03's floor-semantics shadow-pair judge — coexists with
//     role="verifier", level="system" (templates/system_verifier.tmpl, the
//     comparative System-loop evaluator); "shadow" is a TEMPLATE-SELECTION
//     key only, the dispatched envelope's Role stays "verifier")
//   - role="filter",   level="system"     → templates/system_filter.tmpl
//     (Phase 59 FAN-04's generate-and-filter K=1 per-candidate judge, D-05:
//     one candidate judged BLIND against the seam's own spec, no
//     reference/comparison leg — "filter" is a TEMPLATE-SELECTION key only,
//     mirroring "shadow"'s identical convention; the dispatched envelope's
//     Role stays "verifier")
//   - role="shadow_executor", level="system" → templates/system_shadow_executor.tmpl
//     (Phase 60 MIG-05's task-executor rung absolute-floor shadow-pair
//     judge — the four locked D-05 agent-loop dimensions judged from a real
//     injected evidence packet, D-07; "shadow_executor" is a
//     TEMPLATE-SELECTION key only, mirroring "shadow"'s identical
//     convention; the dispatched envelope's Role stays "verifier")
//   - role="merge",   level="system"     → templates/system_merge.tmpl
//     (Phase 61 FAN-05's tournament-selection graft merge stage — grafts
//     the bracket winner's artifact with every floor-clearing runner-up's
//     best material; "merge" is a TEMPLATE-SELECTION key only for loading
//     the template — the DISPATCHED envelope's Role is "planner"/Level is
//     the rung, since the merge member dispatches through the ordinary
//     rung-planner path, not a verifier dispatch)
//
// The project-level planner authors the Milestone from Project.Spec.outcome —
// mirroring the stub-subagent's case "project" project→Milestone authoring
// (cmd/stub-subagent/main.go). The level set MUST stay project→milestone→phase
// →plan→task (CLAUDE.md: "Don't collapse levels or invent new ones").
//
// Filename convention is "<level>_<role>.tmpl" — see PATTERNS.md
// §"internal/subagent/common/prompt_templates.go (NEW)". The template is
// loaded fresh on each call (template.ParseFS reads from the embed.FS — no
// disk I/O); callers that want a cached parse should cache the returned
// *template.Template themselves.
//
// The expected template execution context is a [pkgdispatch.EnvelopeIn] value:
// templates may reference {{.Level}}, {{.TaskUID}}, {{.Role}},
// {{.Provider.Model}}, {{.Provider.Vendor}}, etc. Per CONTEXT.md §"Claude's
// Discretion: Prompt-template content", the exact prose is v1-minimal and
// users refine the templates iteratively post-v1; the loader contract is
// fixed.
//
// Returns a wrapped fs.ErrNotExist (via template.ParseFS) if no template
// matches the requested (role, level) tuple.
func LoadPromptTemplate(role, level string) (*template.Template, error) {
	name := fmt.Sprintf("templates/%s_%s.tmpl", level, role)
	tmpl, err := template.ParseFS(templateFS, name)
	if err != nil {
		return nil, fmt.Errorf("common: load prompt template %q: %w", name, err)
	}
	return tmpl, nil
}
