---
phase: 59-generate-and-filter-at-planner-seams
plan: 01
subsystem: api
tags: [crd, kubebuilder, controller-gen, helm, cel-validation, v1alpha3]

# Dependency graph
requires:
  - phase: 56-shared-fan-out-reduce-primitive
    provides: "TidepoolSpec/ReduceSpec fan-out+reduce mechanism, T-56-01-01 floor-only CEL discipline, FanoutLevelOverrides.Task precedent"
provides:
  - "ReduceSpec.Strategy CEL enum extended to quorum;judge;filter"
  - "GenerateFilterRequest type ({n int32}, floor-only Minimum=2 CEL) on task_types.go"
  - "Additive optional PlanSpec/PhaseSpec/MilestoneSpec.GenerateFilter *GenerateFilterRequest fields"
  - "FanoutLevelOverrides extended with Phase/Milestone/Project *FanoutLevelConfig rail overrides"
  - "Regenerated zz_generated.deepcopy.go, config/crd/bases/*, charts/tide-crds/templates/* — deterministic (verified via double regeneration)"
affects: [59-02, 59-03, 59-04, 59-05, 59-06]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Floor-only CEL discipline (Minimum=N, no ceiling) for any planner-emitted fan-out width request — ceiling always resolved at dispatch admission from rails config, never trusted from the model"
    - "Minimal request type at planner seams (GenerateFilterRequest{N}) distinct from the terminal materialization type (TidepoolSpec) — the controller synthesizes the rest at admission"

key-files:
  created: []
  modified:
    - api/v1alpha3/task_types.go
    - api/v1alpha3/plan_types.go
    - api/v1alpha3/phase_types.go
    - api/v1alpha3/milestone_types.go
    - api/v1alpha3/project_types.go
    - api/v1alpha3/zz_generated.deepcopy.go
    - config/crd/bases/tideproject.k8s_milestones.yaml
    - config/crd/bases/tideproject.k8s_phases.yaml
    - config/crd/bases/tideproject.k8s_plans.yaml
    - config/crd/bases/tideproject.k8s_projects.yaml
    - config/crd/bases/tideproject.k8s_tasks.yaml
    - charts/tide-crds/templates/milestone-crd.yaml
    - charts/tide-crds/templates/phase-crd.yaml
    - charts/tide-crds/templates/plan-crd.yaml
    - charts/tide-crds/templates/project-crd.yaml
    - charts/tide-crds/templates/task-crd.yaml

key-decisions:
  - "The plan's stated chart-mirrored CRD path (charts/tide/crds) does not exist — the real location is charts/tide-crds/templates/ (a dedicated CRD subchart, helmify-driven via 'make helm-crds'). Corrected as a Rule 3 blocking-issue path fix; verified via grep before regenerating."
  - "GenerateFilterRequest carries only N (D-04: not the full TidepoolSpec) — mirrors TidepoolSpec.N's T-56-01-01 no-CEL-ceiling discipline exactly, now cited as T-59-01-01 in the threat register."

requirements-completed: [FAN-04]

# Metrics
duration: 35min
completed: 2026-08-02
---

# Phase 59 Plan 01: Generate-and-Filter CRD Schema Foundation Summary

**Additive `filter` reduce strategy, a minimal `GenerateFilterRequest{n}` field on Plan/Phase/Milestone specs, and `FanoutLevelOverrides` extended to phase/milestone/project — the typed contract every later Phase 59 plan (controller, config, templates) compiles against.**

## Performance

- **Duration:** 35 min
- **Started:** 2026-08-02T01:15:00Z
- **Completed:** 2026-08-02T01:50:28Z
- **Tasks:** 3
- **Files modified:** 16

## Accomplishments
- `ReduceSpec.Strategy` CEL enum now accepts `filter` alongside `quorum`/`judge`, with a fail-closed rejection of any other value at admission.
- New `GenerateFilterRequest` type (single `N int32` field, `Minimum=2` CEL floor, no CEL ceiling — the maxShape rail resolves at dispatch admission per D-14) added to `task_types.go` alongside `ReduceSpec`.
- `PlanSpec`, `PhaseSpec`, `MilestoneSpec` each gained an additive `GenerateFilter *GenerateFilterRequest` field (`omitempty`) — a pre-Phase-59 CR round-trips byte-identical.
- `FanoutLevelOverrides` (`project_types.go`) extended with `Phase`/`Milestone`/`Project *FanoutLevelConfig` fields, closing the rails-override gap RESEARCH.md flagged (`ResolveTidepoolRails` already had the non-task helm-default fallback; only the per-Project CRD override was missing).
- CRDs + deepcopy regenerated (`make generate && make manifests && make helm-crds`), confirmed deterministic by running the full regeneration sequence twice with zero incremental diff on the second run.

## Task Commits

Each task was committed atomically:

1. **Task 1: ReduceSpec 'filter' enum + GenerateFilterRequest type** - `b4378b5d` (feat)
2. **Task 2: FanoutLevelOverrides phase/milestone/project extension** - `a7b77fb6` (feat)
3. **Task 3: Regenerate CRDs + deepcopy, zero-diff** - `6444be6f` (chore)

_No TDD-marked task produced separate red/green commits — all three tasks are additive CRD-schema changes verified by `go build`/`go vet`/CEL-content grep rather than a behavior test suite; there is no runtime behavior to unit-test at this layer._

## Files Created/Modified
- `api/v1alpha3/task_types.go` - `ReduceSpec.Strategy` enum extended; new `GenerateFilterRequest{N int32}` type
- `api/v1alpha3/plan_types.go` - `PlanSpec.GenerateFilter *GenerateFilterRequest` additive field
- `api/v1alpha3/phase_types.go` - `PhaseSpec.GenerateFilter *GenerateFilterRequest` additive field
- `api/v1alpha3/milestone_types.go` - `MilestoneSpec.GenerateFilter *GenerateFilterRequest` additive field
- `api/v1alpha3/project_types.go` - `FanoutLevelOverrides.{Phase,Milestone,Project} *FanoutLevelConfig` additive fields; doc comment updated to drop the "Task-only this phase" note
- `api/v1alpha3/zz_generated.deepcopy.go` - regenerated (`make generate`)
- `config/crd/bases/tideproject.k8s_{milestones,phases,plans,projects,tasks}.yaml` - regenerated (`make manifests`)
- `charts/tide-crds/templates/{milestone,phase,plan,project,task}-crd.yaml` - regenerated (`make helm-crds`)

## Decisions Made
- Applied the identical floor-only CEL discipline (`Minimum=2`, no ceiling) from `TidepoolSpec.N`'s T-56-01-01 precedent to `GenerateFilterRequest.N`, cited as T-59-01-01 in this plan's threat register — the maxShape ceiling stays config-resolved at dispatch admission (Phase 59's later plans), never a hard-coded CEL max.
- Kept `GenerateFilterRequest` minimal (`{n}` only) per D-04's explicit instruction, distinct from the full `TidepoolSpec` shape — the controller synthesizes rails/reduce policy at admission rather than trusting a planner-authored shape wholesale.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] Corrected the chart-mirrored CRD path from the plan's stated `charts/tide/crds` to the real `charts/tide-crds/templates/`**
- **Found during:** Task 3 (Regenerate CRDs + deepcopy)
- **Issue:** The plan's `files_modified` frontmatter and Task 3's action text both named `charts/tide/crds`. That path does not exist in the repo — `charts/tide/` is the controller chart (no `crds/` subdirectory); the CRD-mirroring chart is a dedicated subchart at `charts/tide-crds/`, produced by `make helm-crds` (helmify-driven from `config/crd/bases` via kustomize), confirmed by `grep -n 'charts/tide/crds\|helmify\|sync.*crd' Makefile` and a directory listing before editing.
- **Fix:** Ran `make helm-crds` (which itself re-runs `make manifests` internally) instead of a hand-copy/sync step; the pre-existing `make verify-chart-reproducible`-style pre-commit hook (`chart reproducibility (make helm + diff)`) independently confirmed the committed tree now matches a fresh `make helm` output.
- **Files modified:** `charts/tide-crds/templates/{milestone,phase,plan,project,task}-crd.yaml` (in place of the nonexistent `charts/tide/crds` path)
- **Verification:** `git diff --stat -- charts/tide-crds` showed the expected `generateFilter`/`filter`-enum additions; re-running the full `make generate && make manifests && make helm-crds` sequence a second time produced zero additional diff (determinism); the commit's pre-commit hook (`chart reproducibility`) passed.
- **Committed in:** `6444be6f` (Task 3 commit)

---

**Total deviations:** 1 auto-fixed (1 blocking — stale file path in plan frontmatter/action text)
**Impact on plan:** No scope creep — the correction only changes which files the (functionally identical) regeneration step writes to; the acceptance criteria (`generateFilter` property present with `minimum: 2`, `filter` in the Task CRD's strategy enum, deterministic re-run) are met against the real chart path.

## Issues Encountered
- `go build ./...` fails with `cmd/tide-demo-init/main.go:112:12: pattern all:fixture: no matching files found` — a pre-existing `//go:embed all:fixture` directive referencing a `fixture/` directory that is "positioned at build time" (per its own doc comment) and is absent from this worktree checkout. Confirmed pre-existing and unrelated to this plan's diff by stashing all three tasks' changes and re-running `go build ./...` on the unmodified worktree base — the identical failure reproduced. `cmd/tide-demo-init` is not in this plan's `files_modified` list. Verified instead via `go build ./api/... ./internal/... ./pkg/... ./cmd/manager/... ./cmd/tide-reporter/... ./cmd/credproxy/... ./cmd/dashboard/... ./cmd/tide-push/...` (all packages this plan's diff can affect, minus the pre-broken package), which exits 0. Logged here per the deviation-rules SCOPE BOUNDARY instruction (pre-existing, unrelated-file failures are out of scope, not auto-fixed); no `deferred-items.md` existed yet in this phase directory to append to, so it is recorded here instead.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness
- The typed `GenerateFilterRequest`/`ReduceSpec.Strategy=filter`/`FanoutLevelOverrides` surface is in place and CRD-regenerated; downstream Phase 59 plans (controller `reduceStrategyFilter` case, `pickFilterWinner`, chart config, template emission directives, pod-side filter-evidence read, branch-pruning) can now compile against real fields instead of exploring.
- No blockers. The one open item is the pre-existing, unrelated `cmd/tide-demo-init` embed-fixture build gap noted above — it predates this plan and does not block any Phase 59 work (no later Phase 59 plan touches that package per RESEARCH.md/PATTERNS.md's file classification).

## Self-Check: PASSED

All created/modified files and all 4 commit hashes (`b4378b5d`, `a7b77fb6`, `6444be6f`, `925fe69d`) verified present in the working tree / git log.
