---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 04
subsystem: system-loop
tags: [go, text-template, prompt-engineering, shadow-pair, system-loop, evaluator]

# Dependency graph
requires:
  - phase: 55-slack-tide-task-loop-verification-driven-quality-iteration
    provides: SystemEvalContext / RenderSystemEvaluatorPrompt (the comparative renderer this plan sits beside, unmodified)
  - phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails
    provides: task_reduce.tmpl's zero-tool judge shape and branch-per-sibling isolation, the pattern the floor prompt follows
provides:
  - templates/system_shadow.tmpl — the floor-semantics shadow-pair judge prompt (four concrete criteria, CLI-as-reference-only framing)
  - ShadowFloorContext + RenderShadowFloorPrompt in internal/systemloop/evaluator_prompt.go
  - PromptTemplateVersion bumped to v7
affects: [57-12 (dispatch selection between RenderSystemEvaluatorPrompt and RenderShadowFloorPrompt), shadow-pair experiment wiring (D-01/D-02 in later Phase 57 plans)]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Floor-semantics judge prompt: PASS/FAIL against fixed criteria, reference artifact supplied for regression-spotting only, never a score to beat"
    - "Two coexisting renderers for one (role=verifier, level=system) dispatch: a comparative template (system_verifier.tmpl) and a floor template (system_shadow.tmpl) selected by template-selection key, not by envelope Role/Level"

key-files:
  created:
    - internal/subagent/common/templates/system_shadow.tmpl
  modified:
    - internal/subagent/common/prompt_templates.go
    - internal/systemloop/evaluator_prompt.go
    - internal/systemloop/evaluator_prompt_test.go
    - internal/subagent/common/prompt_templates_test.go

key-decisions:
  - "The gate is an absolute floor, never comparative (D-04): system_shadow.tmpl states four concrete, checkable criteria (schema validity, decomposition faithfulness, dependency coherence, no catastrophic regression) and explicitly forbids 'the reference is better' as a failure reason."
  - "'shadow' is a template-selection key only, not a new dispatch Role/Level: RenderShadowFloorPrompt still loads via LoadPromptTemplate(\"shadow\", \"system\"), but the envelope dispatched to the image keeps Role=\"verifier\"/Level=\"system\" so the image's level==\"system\" branch still writes a verdict."
  - "No byte ratchet for this template (recorded as a RATCHET DECISION comment in evaluator_prompt_test.go): the ratchet set covers only the five planner+executor templates; task_reduce.tmpl and every *_verifier.tmpl (including system_verifier.tmpl) already have none, so adding one for system_shadow.tmpl alone would be an inconsistent precedent. The render tests are the pin instead."

patterns-established:
  - "Coverage-not-conservatism finding instruction stated without ever writing the literal forbidden phrases ('be conservative', 'only ... high severity') — even in a negated sentence — since a grep-based acceptance check flags the substring regardless of negation."

requirements-completed: [MIG-04]

# Metrics
duration: 10min
completed: 2026-07-24
---

# Phase 57 Plan 04: Floor-Semantics Shadow-Pair Judge Prompt Summary

**New `system_shadow.tmpl` + `RenderShadowFloorPrompt` render an absolute-floor PASS/FAIL judgment of the LangGraph planner candidate, with the CLI sibling included only as a regression-spotting reference — never a score to beat — coexisting with the unmodified comparative `RenderSystemEvaluatorPrompt`.**

## Performance

- **Duration:** 10 min
- **Started:** 2026-07-24T20:28:27-04:00 (worktree base commit)
- **Completed:** 2026-07-24T20:38:32-04:00
- **Tasks:** 3
- **Files modified:** 5 (1 created, 4 modified) + 1 deferred-items log

## Accomplishments
- Authored `templates/system_shadow.tmpl`: an opening PASS/FAIL-against-a-floor framing naming the structural reasons (cross-pod caching, vendor lock-in, dead `Provider.Params`) the CLI is disqualified for, four concrete checkable floor criteria, an explicit negative-example instruction that the reference artifact is never a score to beat, and a coverage-not-conservatism findings directive — all without reusing `system_verifier.tmpl`'s "meets or improves on baseline" wording or editing any existing template in place.
- Registered the template through the standard loader (`LoadPromptTemplate("shadow", "system")`), added `ShadowFloorContext` + `RenderShadowFloorPrompt` beside the existing `SystemEvalContext`/`RenderSystemEvaluatorPrompt`, and bumped `PromptTemplateVersion` v6 → v7 with a changelog line in the same commit (the file's own MAINTENANCE RULE).
- Pinned floor semantics, full-field coverage (each of the 10 `ShadowFloorContext` fields asserted individually), optional-field omission, and divergence from the comparative renderer with `TestRenderShadowFloorPrompt`'s four subtests, plus loader-level coverage in `prompt_templates_test.go` proving the loader's fail-closed behavior did not widen.

## Task Commits

Each task was committed atomically:

1. **Task 1: Author templates/system_shadow.tmpl with floor semantics** - `1657088b` (feat)
2. **Task 2: Register the template and bump PromptTemplateVersion** - `05a0ca68` (feat)
3. **Task 3: Render tests pinning floor semantics and full-field coverage** - `5fc0afd0` (test)

_Note: gofmt alignment was applied to Task 3's test file inline (struct literal field alignment) — not a separate commit, folded into the Task 3 commit._

## Files Created/Modified
- `internal/subagent/common/templates/system_shadow.tmpl` - The floor-semantics shadow-pair judge prompt (new)
- `internal/subagent/common/prompt_templates.go` - `PromptTemplateVersion` v6→v7 + changelog line + doc-comment entry for `role="shadow", level="system"`
- `internal/systemloop/evaluator_prompt.go` - `ShadowFloorContext` struct + `RenderShadowFloorPrompt` function, coexisting with `SystemEvalContext`/`RenderSystemEvaluatorPrompt`
- `internal/systemloop/evaluator_prompt_test.go` - `TestRenderShadowFloorPrompt` (4 subtests) + RATCHET DECISION comment
- `internal/subagent/common/prompt_templates_test.go` - `TestLoadPromptTemplate_Shadow` + a `(shadow, plan)` case added to `TestLoadPromptTemplate_Unknown`

## Decisions Made
- **Field guarding in `ShadowFloorContext`:** `CandidateChildCount`/`ReferenceChildCount` (ints) are always rendered, never guarded with `{{if .Field}}` — a zero count is itself floor-criterion-4 evidence (empty emission), not an absent field, so hiding it behind Go's int-zero-is-falsy template guard would suppress exactly the signal the floor criterion needs. `CandidateChildSummary`/`ReferenceChildSummary`/`CandidateImage`/`ReferenceImage` are guarded and omit their whole label line when unset, mirroring `system_verifier.tmpl`'s optional-field convention.
- **Coverage instruction phrasing avoided the literal forbidden substrings even in negated form.** An early draft wrote "do not be conservative or report only high-severity findings" — literally containing "be conservative", which a grep-based acceptance check flags regardless of negation. Rewrote as a purely positive instruction ("record the full finding set, not just the first failure you notice"), matching `system_verifier.tmpl`'s own precedent of never mentioning "conservative" at all.
- **No new byte ratchet.** Confirmed via `internal/eval/testdata/ratchets/` directory listing (exactly 5 files: the planner+executor set) that verifier/reduce-family templates are unratcheted today; adding one for `system_shadow.tmpl` alone would be inconsistent. Recorded as a `RATCHET DECISION` comment in the test file per the plan's instruction so a future planner doesn't relitigate it.

## Deviations from Plan

None — plan executed exactly as written. Two pre-existing, out-of-scope environmental gaps were discovered and logged (not fixed, per the scope-boundary rule) rather than treated as deviations from this plan's own file set:

### Logged (not fixed) — see `deferred-items.md`

1. **`go build ./...` fails on `cmd/tide-demo-init`** — its `//go:embed all:fixture` directive needs `cmd/tide-demo-init/fixture/`, a directory gitignored by design and materialized only via `make demo-fixture`. Last touched by an unrelated Phase 15 commit (`25fce55c`), not present in this plan's `files_modified`. Verified via `go build ./internal/... ./pkg/... ./cmd/...` (excluding that one package) instead, which exits 0.
2. **`internal/systemloop`'s Ginkgo/envtest suite (`TestSystemloop`) fails** — `fork/exec /usr/local/kubebuilder/bin/etcd: no such file or directory`; envtest assets are not installed on this worktree's host. Pre-existing/environmental. All plain `Test*` render functions in the same package — including the new `TestRenderShadowFloorPrompt` and the pre-existing `TestRenderSystemEvaluatorPrompt_*` — run and pass independently of the Ginkgo suite bootstrap (Go runs each `Test*` function independently within a package).

## Issues Encountered
- `gofmt -l` flagged struct-literal field alignment in the newly added `TestRenderShadowFloorPrompt`'s `ShadowFloorContext` literal (the `CandidateChildSummary`/`ReferenceChildSummary` field names are longer than the others, shifting gofmt's alignment column). Fixed with `gofmt -w` before the Task 3 commit; no functional change.
- `make lint` (part of the plan's overall `<verification>` block) could not run: `golangci-lint` is not installed/vendored in this worktree and the target's `demo-fixture` prerequisite hits the same gitignored-fixture gap as issue 1 above. Substituted `go vet ./internal/... ./pkg/...` (exits 0) and `gofmt -l` (clean after the fix above) as the closest available proxy for the files this plan touches.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
- `RenderShadowFloorPrompt` is ready for plan 57-12 to wire into shadow-pair dispatch selection alongside the unchanged `RenderSystemEvaluatorPrompt`.
- `ShadowFloorContext`'s field shape (`Rung`, `FixturePrompt`, `Candidate*`, `Reference*`) is the render-data contract downstream plans (D-01's per-sibling `TidepoolSpec` override, D-02's shadow-pair experiment wiring) need to populate from real dispatch data — no further schema decisions needed on the prompt side.
- Two environmental gaps (kubebuilder/etcd assets missing; `cmd/tide-demo-init`'s gitignored fixture) block full `make test-int`/`make lint`/`go build ./...` runs in this specific worktree; neither is caused by or blocking this plan's own scope, but a later plan in this wave (or the orchestrator) may want kubebuilder assets installed before attempting a full-suite run.

---
*Phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati*
*Completed: 2026-07-24*

## Self-Check: PASSED

All 5 files created/modified by this plan (`system_shadow.tmpl`,
`prompt_templates.go`, `evaluator_prompt.go`, `evaluator_prompt_test.go`,
`prompt_templates_test.go`) plus `deferred-items.md` verified present on
disk. All 4 commits (`1657088b`, `05a0ca68`, `5fc0afd0`, `fffa1342`)
verified present in `git log`.
