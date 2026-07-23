---
phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails
plan: 01
subsystem: api
tags: [crd, cel-validation, kubebuilder, controller-runtime, kubernetes, tidepool, fan-out]

# Dependency graph
requires:
  - phase: 54-vendor-migration-foundation
    provides: "UnsupportedVendor benign-park pattern (condition + label naming conventions this plan's tidepool conditions/labels mirror)"
  - phase: 55-system-loop-eval-gated-promotion
    provides: "ReservationStore accounting precedent (D-13's whole-shape reservation extends this, in a later 56-0x plan)"
provides:
  - "TaskSpec.Tidepool (*TidepoolSpec: N + Reduce{Strategy,MinSuccess}) — the fan-out group declaration surface, Task-scoped only"
  - "ProjectSpec.Fanout (*FanoutConfig: MaxShape/AggregateCap/Levels.Task) — the cost/OOM rails precedence-chain source"
  - "ConditionTidepoolShapeParked/ConditionTidepoolWaveCapHeld + their Reasons — two distinct condition types for the D-10 leg-2/leg-3 breach behaviors"
  - "LabelTidepoolGroup/Role/Index/Winner — group-membership label constants for kubectl selection and dashboard rendering"
  - "CEL admission coverage proving minSuccess<=n, strategy enum, n>=2, and immutable-once-set all reject at the real apiserver"
affects: [56-shared-fan-out-materializer, 56-shared-fan-out-rails-dispatch, 56-shared-fan-out-dashboard, 57-planner-rung-shadow-pair]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Tidepool block on TaskSpec only (grow-per-consumer, OQ-2 resolution) — never added to Plan/Phase/Milestone/Wave specs"
    - "Two distinct condition types for two distinct breach behaviors (Pitfall 8) — never one combined 'tidepool blocked' condition"
    - "Field-level CEL transition rule (self == oldSelf) layered alongside a type-level cross-field CEL rule on the same optional pointer field — both render into one x-kubernetes-validations array at the same schema location"
    - "Admission-level CEL/enum tests live in internal/controller (envtest, real apiserver); struct-shape/round-trip tests live in api/v1alpha3/schema_test.go — house split confirmed against verification_immutability_test.go / project_vendor_cel_test.go"

key-files:
  created:
    - internal/controller/tidepool_schema_test.go
  modified:
    - api/v1alpha3/task_types.go
    - api/v1alpha3/project_types.go
    - api/v1alpha3/shared_types.go
    - api/v1alpha3/zz_generated.deepcopy.go
    - api/v1alpha3/schema_test.go
    - internal/owner/label.go
    - config/crd/bases/tideproject.k8s_tasks.yaml
    - config/crd/bases/tideproject.k8s_projects.yaml
    - charts/tide-crds/templates/task-crd.yaml
    - charts/tide-crds/templates/project-crd.yaml

key-decisions:
  - "Plan frontmatter's files_modified listed a non-existent charts/tide/crds/ path — the repo's actual CRD chart is the separate charts/tide-crds/ subchart (D-E1/D-E2 two-chart split from Phase 1). Regenerated via the correct make helm-crds target instead."
  - "CEL admission-level tests (minSuccess>n rejection, enum rejection, Minimum=2 floor, immutability transition) placed in a new internal/controller/tidepool_schema_test.go envtest file, mirroring the house split already established by verification_immutability_test.go and project_vendor_cel_test.go — api/v1alpha3/schema_test.go has no envtest harness and only carries struct-shape/round-trip coverage."

requirements-completed: [FAN-01, FAN-02]

# Metrics
duration: 20min
completed: 2026-07-23
---

# Phase 56 Plan 01: Tidepool + Fanout CRD Surface Summary

**TaskSpec.Tidepool/ReduceSpec + ProjectSpec.Fanout CRD schema with CEL cross-field and immutability validation, four tidepool group-membership labels, and two distinct condition/reason pairs for the D-10 rail-breach behaviors — all proven live against a real envtest apiserver.**

## Performance

- **Duration:** ~20 min
- **Started:** 2026-07-23T12:06:08-04:00
- **Completed:** 2026-07-23T12:25:49-04:00
- **Tasks:** 2
- **Files modified:** 10 (1 created, 9 modified)

## Accomplishments
- Landed the entire Phase 56 CRD/label/condition surface every downstream plan (materializer, rails, readiness, dashboard) compiles against: `TidepoolSpec`/`ReduceSpec` on `TaskSpec`, `FanoutConfig`/`FanoutLevelOverrides`/`FanoutLevelConfig` on `ProjectSpec`
- CEL validation proven live at the real apiserver (not just structurally present in generated YAML): `reduce.minSuccess <= n`, `strategy` enum, `n >= 2`, and a field-level immutable-once-set transition rule all reject at admission; 9/9 new envtest specs pass
- Regenerated `config/crd/bases/` and `charts/tide-crds/templates/` in the same commit as the Go schema changes (zero-diff discipline verified by re-running `make manifests generate` and `make helm-crds` twice)

## Task Commits

Each task was committed atomically:

1. **Task 1: TidepoolSpec/ReduceSpec on TaskSpec + FanoutConfig on ProjectSpec + condition/label constants** - `cf111c68` (feat)
2. **Task 2: CEL/schema validation tests (Wave 0)** - `47859aca` (test)

_Note: Task 2 required creating one file outside the plan's stated `<files>` list (see Deviations) to follow the plan's own house-split instruction._

## Files Created/Modified
- `api/v1alpha3/task_types.go` - `TidepoolSpec`/`ReduceSpec` types + `TaskSpec.Tidepool` field with CEL cross-field rule and field-level immutability transition rule
- `api/v1alpha3/project_types.go` - `FanoutConfig`/`FanoutLevelOverrides`/`FanoutLevelConfig` types + `ProjectSpec.Fanout` field
- `api/v1alpha3/shared_types.go` - `ConditionTidepoolShapeParked`/`ConditionTidepoolWaveCapHeld` + `Reason*` constants
- `api/v1alpha3/zz_generated.deepcopy.go` - regenerated DeepCopy methods for the 5 new types (controller-gen)
- `api/v1alpha3/schema_test.go` - struct-shape/round-trip tests (`TestTidepoolSpecRoundTrip`, `TestTaskSpecTidepoolOmitted`, `TestFanoutConfigAllNilValid`, `TestFanoutConfigJSONTags`)
- `internal/owner/label.go` - `LabelTidepoolGroup`/`LabelTidepoolRole`/`LabelTidepoolIndex`/`LabelTidepoolWinner`
- `internal/controller/tidepool_schema_test.go` (new) - envtest admission proof for all 4 CEL/enum rejection cases + 4 acceptance cases
- `config/crd/bases/tideproject.k8s_tasks.yaml`, `config/crd/bases/tideproject.k8s_projects.yaml` - regenerated (`make manifests`)
- `charts/tide-crds/templates/task-crd.yaml`, `charts/tide-crds/templates/project-crd.yaml` - regenerated (`make helm-crds`)

## Decisions Made
- Followed the D-15-locked vocabulary exactly: field name `tidepool`, sub-block `reduce` with `strategy`/`minSuccess`; rails config name `fanout` with `maxShape`/`aggregateCap`.
- The type-level CEL cross-field rule (`!has(self.reduce) || self.reduce.minSuccess <= self.n`) and the field-level immutability transition rule (`self == oldSelf`) both attach to the same `tidepool` schema property — controller-gen merges them into a single `x-kubernetes-validations` array at that location, confirmed by inspecting the generated YAML.
- Kept `FanoutConfig`/`FanoutLevelOverrides`/`FanoutLevelConfig` Task-only this phase (no Plan/Phase/Milestone entries), matching `TidepoolSpec`'s own OQ-2 scope resolution — grow-per-consumer.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] Corrected CRD chart path from the plan's stated `charts/tide/crds/` to the repo's actual `charts/tide-crds/`**
- **Found during:** Task 1 (regenerating manifests)
- **Issue:** The plan's frontmatter `files_modified` and Task 1's `<files>` list both cite `charts/tide/crds/`, which does not exist in this repo. The actual CRD subchart (per Phase 1's D-E1/D-E2 two-chart split, documented in the Makefile's `##@ Helm Chart Generation` section) is the separate `charts/tide-crds/` chart, generated via `make helm-crds`.
- **Fix:** Ran `make helm-crds` (which itself runs `manifests kustomize helmify` then the augment script) instead of hand-editing a nonexistent path. Also ran `make helm-controller` to confirm `charts/tide/` (the controller chart) has zero diff, since this plan touches no RBAC/controller code.
- **Files modified:** `charts/tide-crds/templates/task-crd.yaml`, `charts/tide-crds/templates/project-crd.yaml`
- **Verification:** `git diff --stat -- charts/` showed only the two expected additive CRD-schema diffs (103 insertions, 0 deletions, 0 unrelated reformatting); re-running `make helm-crds` a second time produced an identical zero-diff result.
- **Committed in:** `cf111c68` (Task 1 commit)

**2. [Rule 3 - Blocking, plan-directed] Admission-level CEL/enum tests placed in a new `internal/controller/tidepool_schema_test.go` rather than `api/v1alpha3/schema_test.go`**
- **Found during:** Task 2
- **Issue:** Task 2's own `<action>` text instructs: "If the existing XValidation rules ... are exercised via envtest CRD admission in internal/controller tests instead of this file, put the admission-level cases where those live." Investigation confirmed `api/v1alpha3/schema_test.go` has no envtest harness (plain Go struct tests only) and that CEL/enum admission rejection for the precedent rules (`VerificationSpec` immutability, `SubagentConfig.Vendor` enum) both live in `internal/controller/*_test.go` files using the shared envtest `k8sClient`.
- **Fix:** Created `internal/controller/tidepool_schema_test.go` mirroring `verification_immutability_test.go`/`project_vendor_cel_test.go`'s exact harness shape (Ginkgo `Describe`/`It`, `k8sClient.Create`/`Update`, `apierrors.IsInvalid`), covering: `minSuccess>n` rejection, `strategy` enum rejection, `n<2` rejection, immutable-once-set rejection on UPDATE, and `FanoutConfig.MaxShape=1` rejection. Kept struct-shape/round-trip tests in `api/v1alpha3/schema_test.go` per the same instruction.
- **Files modified:** `internal/controller/tidepool_schema_test.go` (new, not in the plan's stated `<files>` list for Task 2)
- **Verification:** Ran the new specs live against a real envtest apiserver (`KUBEBUILDER_ASSETS` from `setup-envtest`): 9/9 specs pass (`Ran 9 of 294 Specs ... SUCCESS! -- 9 Passed | 0 Failed`). Full `go test -short ./...` and `make lint` (0 issues) also green afterward.
- **Committed in:** `47859aca` (Task 2 commit)

---

**Total deviations:** 2 auto-fixed (both Rule 3 — blocking issues where the plan's own stated path/instruction required a corrected target)
**Impact on plan:** Both corrections were necessary to actually satisfy the plan's stated intent (zero-diff chart regeneration; admission-level CEL proof) using the repo's real structure. No scope creep — no additional CRD fields, conditions, or labels were added beyond what the plan specified.

## Issues Encountered
- `go build ./...` initially failed on `cmd/tide-demo-init` due to a gitignored `//go:embed all:fixture` directory not yet materialized — pre-existing, unrelated to this plan's changes; resolved by running `make demo-fixture` (the documented prerequisite) before building.
- None of the required tools (`controller-gen`, `kustomize`, `helmify`, `setup-envtest`) were pre-installed in this worktree; all downloaded cleanly via `go install` through the Makefile's `go-install-tool` mechanism (network access confirmed available).

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness
- Every downstream Phase 56 plan (materializer/`internal/reporter/materialize.go`, the tidepool readiness resolver/`internal/controller/tidepool.go`, the rails dispatch gate/`internal/controller/tidepool_rails.go`, the reservation extension, the dashboard group-badge rendering) can now compile against `TidepoolSpec`/`ReduceSpec`/`FanoutConfig` and the four `LabelTidepool*` constants without further schema work.
- CEL admission is proven live, not just structurally present — the next plans can rely on the apiserver rejecting invalid shapes rather than needing their own admission-layer defenses.
- No blockers. `make lint`, `go build ./...`, `go vet ./api/...`, `go test -short ./...` (full repo), and the new envtest specs are all green.

---
*Phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails*
*Completed: 2026-07-23*

## Self-Check: PASSED

All 10 created/modified files verified present on disk; all 3 commit hashes (`cf111c68`, `47859aca`, `92adcff4`) verified present in `git log --oneline --all`. No missing items.
