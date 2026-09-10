---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 03
subsystem: api
tags: [crd, tidepool, fan-out, dispatch-override, planner-rung, cel]

# Dependency graph
requires:
  - phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails
    provides: TidepoolSpec/ReduceSpec + ExpandTidepool (the fan-out primitive this plan extends)
provides:
  - "DispatchOverride API type (Image/Vendor/Model) on TidepoolSpec.SiblingOverrides, index-aligned to N"
  - "TidepoolSpec.Rung — group-level planner-rung selector, no CEL uniformity rule by design"
  - "TaskSpec.DispatchOverride + TaskSpec.Rung — materialized per-sibling landing spots"
  - "ExpandTidepool extended to propagate both mechanisms onto siblings, never onto the reduce CR"
affects: [57-07-shadow-pair-dispatch, 58-generate-and-filter, 59-judge-panel]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Group-level selector with no per-member CEL uniformity rule — structural unrepresentability over expressible-then-rejected"
    - "Index-aligned optional override slice, CEL-count-guarded, deep-copied per member to avoid aliasing"

key-files:
  created: []
  modified:
    - api/v1alpha3/task_types.go
    - api/v1alpha3/zz_generated.deepcopy.go
    - config/crd/bases/tideproject.k8s_tasks.yaml
    - charts/tide-crds/templates/task-crd.yaml
    - internal/reporter/materialize.go
    - internal/reporter/materialize_test.go

key-decisions:
  - "Rung lives on TidepoolSpec (the group), never on DispatchOverride (the per-sibling struct) — makes a cross-rung shadow pair structurally unrepresentable rather than expressible-then-CEL-rejected, per the operator-approved extension in 57-CONTEXT.md"
  - "DispatchOverride carries only Image/Vendor/Model — no Rung field, no prompt/lens diversity (FAN-03 scope, deferred to Phase 58)"
  - "Reduce CR explicitly nils DispatchOverride and Rung after DeepCopy, even though reduce.Spec.Tidepool still carries the group's values — documented as harmless since the reduce path keys off Spec.Tidepool.Reduce != nil and dispatch reads level from Spec.Rung, never Spec.Tidepool.Rung"

patterns-established:
  - "Optional per-sibling override applied via explicit value-copy into a fresh pointer inside a materialization loop (never share a pointer into the base spec's slice)"

requirements-completed: [SYS-02, MIG-04]

# Metrics
duration: ~35min
completed: 2026-07-25
---

# Phase 57 Plan 03: DispatchOverride + Group-Level Planner Rung Summary

**Adds an index-aligned per-sibling `DispatchOverride` (Image/Vendor/Model) and a group-level `Rung` selector to `TidepoolSpec`/`TaskSpec`, materialized onto each sibling by an extended `ExpandTidepool` — the schema half of the Phase 57 shadow-pair.**

## Performance

- **Duration:** ~35 min
- **Started:** 2026-07-25T00:35:00Z (approx, worktree spawn)
- **Completed:** 2026-07-25T01:10:00Z (approx)
- **Tasks:** 3/3
- **Files modified:** 6 (task_types.go, zz_generated.deepcopy.go, tideproject.k8s_tasks.yaml, task-crd.yaml, materialize.go, materialize_test.go)

## Accomplishments

- `DispatchOverride` struct (Image/Vendor/Model, no CEL enum on Image, `Vendor` enum matches `LevelConfig.Vendor` byte-for-byte) added to `api/v1alpha3/task_types.go`.
- `TidepoolSpec.Rung` (group-level, `+kubebuilder:validation:Enum=project;milestone;phase;plan`) and `TidepoolSpec.SiblingOverrides []DispatchOverride` (CEL-guarded: `size(self.siblingOverrides) == self.n` when present) added — `Rung` deliberately absent from `DispatchOverride` (proven by a `python3` AST-adjacent regex check during verification).
- `TaskSpec.DispatchOverride *DispatchOverride` and `TaskSpec.Rung string` added as the per-Task materialized landing spots, both directly authorable on a hand-applied fixture Task.
- `ExpandTidepool` extended: each sibling `i` receives a deep-copied `SiblingOverrides[i]` (fresh pointer, never a shared slice pointer) when present, and every sibling receives the group's `Rung` uniformly. The reduce CR explicitly zeroes both (`reduce.Spec.DispatchOverride = nil`, `reduce.Spec.Rung = ""`) so a judge never inherits a candidate's runtime or dispatches as a planner.
- `internal/reporter/materialize_test.go` gained `TestExpandTidepool` with 5 subtests: divergent N=2 (CLI vs LangGraph image, uniform `plan` rung, reduce inherits neither), aliasing guard (mutating a returned sibling's override does not leak to its sibling or the caller's `base`), backward compatibility (neither field declared → byte-identical to pre-change), rung-without-overrides (mechanisms are independent), and short-slice tolerance (fewer overrides than N does not panic, still stamps rung on every sibling).
- `make manifests generate` regenerated the CRD + deepcopy with zero drift on a second run (idempotency verified); the `chart-reproducibility` pre-commit hook additionally regenerated `charts/tide-crds/templates/task-crd.yaml` from the updated CRD, staged and committed in the same commit as the API change.

## Task Commits

1. **Task 1: Add the DispatchOverride API type and the group-level Rung, and wire both into TidepoolSpec + TaskSpec** - `5ad5e0fe` (feat)
2. **Task 2: Apply the index-aligned override and the group rung inside ExpandTidepool** - `83bf33a6` (feat)
3. **Task 3: Extend the tidepool expansion tests** - `d6906e72` (test)

## Files Created/Modified

- `api/v1alpha3/task_types.go` - `DispatchOverride` struct; `TidepoolSpec.Rung`/`.SiblingOverrides`; `TaskSpec.DispatchOverride`/`.Rung`
- `api/v1alpha3/zz_generated.deepcopy.go` - regenerated (`make generate`)
- `config/crd/bases/tideproject.k8s_tasks.yaml` - regenerated (`make manifests`)
- `charts/tide-crds/templates/task-crd.yaml` - regenerated by the chart-reproducibility pre-commit hook (helmify pass over the updated CRD)
- `internal/reporter/materialize.go` - `ExpandTidepool` propagates `SiblingOverrides[i]` and `Rung`, nils both on the reduce CR
- `internal/reporter/materialize_test.go` - `TestExpandTidepool` (5 subtests) + `expandTidepoolBaseTask` fixture helper

## Decisions Made

- Kept `Rung` off `DispatchOverride` per the plan's explicit structural argument (a shadow pair compares two runtimes at ONE rung — cross-rung pairs must be unrepresentable by shape, not CEL-rejected). Verified with the acceptance criteria's regex/AST-style check that `Rung` never appears inside the `DispatchOverride` struct body.
- Left `reduce.Spec.Tidepool` carrying the group's `Rung`/`SiblingOverrides` untouched (only `reduce.Spec.DispatchOverride`/`reduce.Spec.Rung` are zeroed) — matches the plan's explicit instruction that this is harmless because the reduce path keys off `Spec.Tidepool.Reduce != nil` and dispatch resolution (plan 57-07) reads `Spec.Rung`, never `Spec.Tidepool.Rung`.

## Deviations from Plan

None - plan executed exactly as written. The chart-reproducibility pre-commit hook regenerating `charts/tide-crds/templates/task-crd.yaml` was anticipated by the plan's `make manifests generate` verification step and the project's own CLAUDE.md release-cascade lessons about CRD-adjacent artifacts; it was staged and folded into Task 1's commit rather than treated as a separate deviation.

## Issues Encountered

None. `go build ./cmd/tide-demo-init/...` fails with a pre-existing, unrelated `pattern all:fixture: no matching files found` embed error — confirmed pre-existing by stashing this plan's changes and re-running the build (same failure on unmodified `main`-derived worktree base). Not touched by this plan; scoped `go build`/`go vet`/`go test` against `./api/...`, `./internal/reporter/...`, `./internal/controller/...` all pass cleanly.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- The schema half of SC3 ("real N=2 consumer of the fan-out primitive") is in place: `DispatchOverride` + `TidepoolSpec.Rung` exist, are CEL-guarded, and `ExpandTidepool` materializes them correctly with no aliasing.
- Plan 57-07 (the resolution/dispatch half) can now read `Task.Spec.DispatchOverride` and `Task.Spec.Rung` at dispatch time — neither field has any consumer yet (confirmed: zero references to `DispatchOverride`/`.Rung` outside `api/v1alpha3` and `internal/reporter` in this worktree), which is expected and matches the plan's stated scope fence.
- No blockers. `make manifests generate` zero-diff, `go build`/`go vet`/`go test ./internal/reporter/...` all green, `make lint` 0 issues.

## Self-Check: PASSED

All modified files confirmed present on disk; all 4 commits (5ad5e0fe, 83bf33a6, d6906e72, efee19b8) confirmed in `git log`.

---
*Phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati*
*Completed: 2026-07-25*
