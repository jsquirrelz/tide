---
phase: 60-executor-rung-migration
plan: 03
subsystem: eval
tags: [prompt-templates, shadow-pair, systemloop, go-text-template, tdd]

# Dependency graph
requires:
  - phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
    provides: "ShadowFloorContext/RenderShadowFloorPrompt + system_shadow.tmpl (the exact analog this plan mirrors), the render-test-pinning convention for non-ratcheted verifier/reduce/shadow templates"
provides:
  - "system_shadow_executor.tmpl — the executor-rung absolute-floor shadow-pair judge prompt naming the four locked D-05 agent-loop dimensions (tool-loop behavior, commit-protocol fidelity, diff correctness, tool-error recovery) as concrete checkable criteria, with a real injected evidence packet in place of the planner floor's zero-evidence disclaimer"
  - "ExecutorShadowFloorContext + RenderExecutorShadowFloorPrompt in internal/systemloop/evaluator_prompt.go"
  - "TestRenderExecutorShadowFloorPrompt — the render test pinning per-field coverage and transport-only omission (no byte ratchet)"
  - "prompt_templates.go v11 loader-map entry for (\"shadow_executor\",\"system\")"
affects: ["60-04", "60-05", "60-06", "60-07"]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Render-test-pinned (not byte-ratcheted) template addition to the shadow/filter/verifier family — internal/eval/testdata/ratchets/ stays exactly the five planner+executor templates"
    - "Evidence-packet fields rendered as real Go template fields ({{.CandidateDiff}} etc.), not literal pod-side-substituted tokens like the planner floor's __CANDIDATE_CHILD_EVIDENCE__ — the executor floor's evidence values are themselves expected to carry pod-side-substituted placeholder tokens in production (60-05), one level removed from the Go template mechanism"

key-files:
  created:
    - internal/subagent/common/templates/system_shadow_executor.tmpl
  modified:
    - internal/subagent/common/prompt_templates.go
    - internal/systemloop/evaluator_prompt.go
    - internal/systemloop/evaluator_prompt_test.go

key-decisions:
  - "Evidence fields (CandidateDiff/CandidateGateResult/CandidateRunEvidence/CandidateToolLoopTrace + Reference equivalents) are real Go template fields on ExecutorShadowFloorContext, not literal tokens hardcoded in the .tmpl file — matches Task 1's 'template placeholders fed by the context struct' instruction and lets the render test assert per-field coverage the same way the planner floor's branch/image fields are asserted"
  - "Rung field kept on ExecutorShadowFloorContext for structural parity with ShadowFloorContext even though D-01 fixes this rung's value to always \"task\" — no functional need, but keeps the two context types symmetric for a future reader"
  - "Deterministic-dominates-judge sentence's bracketed examples were swapped from the planner floor's (schema decode / dependency reference / empty emission) to executor-relevant ones (missing commit / headSHA mismatch / failing gate-command result) while keeping the surrounding sentence structure and the coverage-plus-severity-plus-confidence paragraph 100% verbatim, per D-06/D-08's explicit reuse requirement"

requirements-completed: [MIG-05]

# Metrics
duration: 13min
completed: 2026-08-03
---

# Phase 60 Plan 03: Executor-Rung Floor Judge Template + Context/Renderer Summary

**New `system_shadow_executor.tmpl` floor-judge prompt (four D-05 agent-loop dimensions + real evidence packet) plus `ExecutorShadowFloorContext`/`RenderExecutorShadowFloorPrompt` in Go, pinned by a render test with zero byte ratchet.**

## Performance

- **Duration:** ~13 min
- **Started:** 2026-08-03T07:37:47Z
- **Completed:** 2026-08-03T07:50:08Z
- **Tasks:** 2 completed (Task 2 ran full RED → GREEN TDD cycle)
- **Files modified:** 4

## Accomplishments
- Authored `system_shadow_executor.tmpl`, mirroring `system_shadow.tmpl`'s exact absolute-floor structure (opening "never a contest" framing, coverage-plus-severity-plus-confidence directive verbatim, deterministic-dominates-judge sentence, GateDecision emission footer) with the four locked D-05 criteria (tool-loop behavior, commit-protocol fidelity, diff correctness, tool-error recovery) and a real injected evidence packet replacing the planner floor's zero-evidence disclaimer
- Registered `("shadow_executor","system")` in `prompt_templates.go`'s loader doc-comment map as a v11 entry, with version-history documentation of what changed and why
- Implemented `ExecutorShadowFloorContext` (16 fields: Rung/FixturePrompt/branch+image pairs/transport-only UID pairs/four evidence fields per sibling) and `RenderExecutorShadowFloorPrompt`, a 5-line `LoadPromptTemplate("shadow_executor","system")` + `tmpl.Execute` wrapper mirroring `RenderShadowFloorPrompt`'s exact shape
- `TestRenderExecutorShadowFloorPrompt` pins the template with per-field individual assertions (not a spot-check), confirms `CandidateUID`/`ReferenceUID` never render (transport-only), confirms the four criteria keywords are present without the planner floor's comparative phrase, and confirms optional `Image:` lines omit cleanly when unset

## Task Commits

Each task was committed atomically:

1. **Task 1: Author system_shadow_executor.tmpl mirroring the planner floor with the four D-05 dimensions** - `f7c51972` (feat)
2. **Task 2: Add ExecutorShadowFloorContext + RenderExecutorShadowFloorPrompt + render test** - `44035d37` (test, RED) → `0a75014a` (feat, GREEN)

_Task 2 ran the full TDD cycle: the test referencing `ExecutorShadowFloorContext`/`RenderExecutorShadowFloorPrompt` was written and committed first, confirmed to fail the build (RED — verified via `go test ./internal/systemloop/... -run TestRenderExecutorShadowFloorPrompt`), then the implementation landed and all three subtests passed (GREEN). No REFACTOR commit was needed — the implementation mirrors `RenderShadowFloorPrompt`'s shape exactly with no cleanup pass required._

## Files Created/Modified
- `internal/subagent/common/templates/system_shadow_executor.tmpl` - the executor-rung floor-judge prompt (new)
- `internal/subagent/common/prompt_templates.go` - `PromptTemplateVersion` bumped to v11; loader doc-comment map gains the `("shadow_executor","system")` entry
- `internal/systemloop/evaluator_prompt.go` - `ExecutorShadowFloorContext` struct + `RenderExecutorShadowFloorPrompt` function
- `internal/systemloop/evaluator_prompt_test.go` - `TestRenderExecutorShadowFloorPrompt` (3 subtests)

## Decisions Made
- Evidence-packet fields (diff, gate-command result, run evidence, tool-loop trace) are real Go struct fields rendered via `{{.FieldName}}`, not literal string tokens hardcoded into the `.tmpl` like the planner floor's `__CANDIDATE_CHILD_EVIDENCE__` — per Task 1's explicit "template placeholders fed by the context struct" instruction. In production these string values are themselves expected to be pod-side-substituted placeholder tokens (per Task 2's action text, a job for a later plan's `executor_evidence.py`); this plan's render test populates them with representative content strings to pin per-field coverage, which is a valid stand-in per the plan's own "this render test populates them with representative values" instruction.
- Kept the deterministic-dominates-judge sentence's rhetorical structure and the coverage-plus-severity-plus-confidence paragraph verbatim per D-06/D-08, swapping only the bracketed illustrative examples in the dominance sentence from the planner floor's schema/dependency/emission triad to the executor-relevant commit/headSHA/gate-result triad — the planner examples do not apply to an executor's deterministic checks, and PATTERNS.md's own framing ("copy verbatim... criteria block replaced") supports example substitution while preserving the sentence's structure and reuse of the core phrase.

## Deviations from Plan

None — plan executed exactly as written. Two out-of-scope, pre-existing environment gaps were discovered and logged to `deferred-items.md` (not fixed, per the executor's scope boundary):

1. `go build ./...` at the repo root fails on `cmd/tide-demo-init/main.go`'s `//go:embed all:fixture` — the `fixture/` directory is gitignored, materialized only by `make demo-fixture`, and unrelated to any file this plan touches (confirmed via `git log` — last touched by an unrelated pre-Phase-60 commit). The plan's own task-level `go build ./internal/...` verification (and the scoped `go build ./internal/... ./api/... ./pkg/...`) passes cleanly.
2. `go test ./internal/systemloop/...`'s Ginkgo `TestSystemloop` suite fails its `BeforeSuite` because `/usr/local/kubebuilder/bin/etcd` is not installed in this sandbox (envtest binaries absent). The plain `go test ./internal/systemloop/... -run TestRenderExecutorShadowFloorPrompt` this plan's own verification targets passes standalone and is unaffected.

## Issues Encountered
None beyond the two deferred, out-of-scope environment gaps above.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness

The executor floor template and its Go render surface exist and are unit-tested ahead of any billable rung lap, satisfying SC1's ordering constraint (dimensions must exist in the harness BEFORE the executor rung is judged). Ready for:
- 60-04 (or later plan): the CRD `Rung: task` enum widen + `buildEnvelopeIn`/`ensureRungWinnerCarried` seam fixes (PATTERNS.md Patterns 1–3), which the D-01..D-04 hazards live in — not touched by this plan.
- 60-05: `experiment_controller.go`'s template-selection branch (`if floorCtx.Rung == "task" { RenderExecutorShadowFloorPrompt(...) }`) and the pod-side `executor_evidence.py` that will populate this plan's evidence fields with real per-sibling diff/gate/run-evidence/trace content from each sibling's own worktree.
- The LangGraph image's `ROLE_REGISTRY["executor"]` entry and the executor prompt/tools/commit machinery (separate Python-side work, unblocked by this plan).

No blockers. This plan's scope was deliberately narrow (Go/template only, no controller wiring, no Python) per its own objective statement.

## Self-Check: PASSED

- FOUND: `internal/subagent/common/templates/system_shadow_executor.tmpl`
- FOUND: `internal/systemloop/evaluator_prompt.go`
- FOUND: `.planning/phases/60-executor-rung-migration/60-03-SUMMARY.md`
- FOUND commits: `f7c51972`, `44035d37`, `0a75014a`, `6566c6b4`
- `ExecutorShadowFloorContext` present in `evaluator_prompt.go` (3 occurrences)
- `RenderExecutorShadowFloorPrompt` present in `evaluator_prompt.go` (2 occurrences)
- `"shadow_executor"` registered in `prompt_templates.go` (4 occurrences)
- `PromptTemplateVersion = "v11"` confirmed in `prompt_templates.go`

---
*Phase: 60-executor-rung-migration*
*Completed: 2026-08-03*
