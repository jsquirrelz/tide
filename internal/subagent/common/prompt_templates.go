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
// History: v6 added templates/task_reduce.tmpl, v7 system_shadow.tmpl, v10
// system_filter.tmpl, v11 system_shadow_executor.tmpl and v12
// system_merge.tmpl; v8, v9 and v13 edited planner templates of the removed
// fixed hierarchy. "shadow", "filter", "shadow_executor" and "merge" are
// TEMPLATE-SELECTION keys only. The system templates carry no byte ratchet;
// each is pinned by its own render test.
//
// v14: removed the project/milestone/phase/plan planner and verifier
// templates of the removed hierarchy. The byte ratchet in
// internal/eval/testdata/ratchets/ now covers task_executor.tmpl only.
const PromptTemplateVersion = "v14"

// LoadPromptTemplate returns the compiled-in Go text/template for the given
// (role, level) tuple:
//
//   - role="executor", level="task"       → templates/task_executor.tmpl
//   - role="verifier", level="task"       → templates/task_verifier.tmpl
//   - role="reduce",   level="task"       → templates/task_reduce.tmpl (Phase
//     56 FAN-01 D-04's judge reduce strategy)
//   - role="verifier", level="system"     → templates/system_verifier.tmpl
//     (the comparative System-loop evaluator)
//   - role="shadow",   level="system"     → templates/system_shadow.tmpl
//     (Phase 57 D-03's floor-semantics shadow-pair judge)
//   - role="filter",   level="system"     → templates/system_filter.tmpl
//     (Phase 59 FAN-04's generate-and-filter K=1 per-candidate judge)
//   - role="shadow_executor", level="system" → templates/system_shadow_executor.tmpl
//     (Phase 60 MIG-05's task-executor rung absolute-floor shadow-pair judge)
//   - role="merge",   level="system"     → templates/system_merge.tmpl
//     (Phase 61 FAN-05's tournament-selection graft merge stage)
//
// The Stage planner's prompt is built in internal/stage, not here.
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
