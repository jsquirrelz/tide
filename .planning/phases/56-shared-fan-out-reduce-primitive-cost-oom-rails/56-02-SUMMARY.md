---
phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails
plan: 02
subsystem: infra
tags: [helm, chart-config, controller-runtime, kubernetes, fan-out, rails, precedence-chain]

# Dependency graph
requires:
  - phase: 56-01
    provides: "TidepoolSpec/ReduceSpec on TaskSpec + FanoutConfig/FanoutLevelOverrides/FanoutLevelConfig on ProjectSpec (the CRD surface this plan resolves against)"
provides:
  - "charts/tide/values.yaml fanout: block (defaults.maxShape/aggregateCap + levels.task.maxShape) — FIXED-contract chart-first rails declaration"
  - "manager Deployment env TIDE_FANOUT_MAXSHAPE_TASK / TIDE_FANOUT_AGGREGATE_CAP, regenerated idempotently via make helm-controller"
  - "cmd/manager/env.go resolveFanoutDefaults() -> controller.FanoutDefaults (chart-tier resolution with compiled 5/10 fallbacks)"
  - "internal/controller.ResolveTidepoolRails(project, level, helmDefaults) TidepoolRails — the ONE resolved-rails precedence-chain resolver"
  - "FanoutDefaults threaded into both PlannerReconcilerDeps and TaskReconcilerDeps from one main.go construction site"
affects: [56-04-planner-ceiling-injection, 56-05-admission-rails-dispatch, 56-materializer, 56-tidepool-readiness]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "FanoutDefaults struct placed in internal/controller/dispatch_helpers.go alongside ProviderDefaults/VerifyDefaults (same package placement, same one-struct-two-Deps dual-wiring shape)"
    - "ResolveTidepoolRails copies ResolveProvider's three-tier precedence chain shape exactly (level -> spec -> helm -> compiled), with AggregateCap deliberately project-wide (D-12) rather than per-level"
    - "Go 1.26 new(expr) (generalized new builtin) used directly at test call sites instead of a bespoke *int32 pointer-literal helper function (modernize lint)"

key-files:
  created:
    - test/integration/kind/fanout_env_test.go
  modified:
    - hack/helm/tide-values.yaml
    - charts/tide/values.yaml
    - hack/helm/augment-tide-chart.sh
    - charts/tide/templates/deployment.yaml
    - cmd/manager/env.go
    - internal/controller/dispatch_helpers.go
    - internal/controller/dispatch_helpers_test.go
    - internal/controller/task_controller.go
    - cmd/manager/main.go

key-decisions:
  - "Edited hack/helm/tide-values.yaml and hack/helm/augment-tide-chart.sh (the actual source-of-truth files `make helm-controller` copies from/injects with), not just charts/tide/values.yaml and charts/tide/templates/deployment.yaml directly — the plan's Task 1 <files> list named only the generated chart paths, but this repo's own zero-diff/reproducibility discipline (make helm-controller re-copies hack/helm/tide-values.yaml verbatim and re-runs the augment script's marker-anchored Python injections) means a direct-only edit would be silently reverted on the next chart regeneration. Verified idempotent by running make helm-controller twice with identical resulting diff both times."
  - "FanoutDefaults struct defined in internal/controller/dispatch_helpers.go (not cmd/manager/env.go) per Task 1's own action text: 'match ProviderDefaults' package placement exactly' — ProviderDefaults/VerifyDefaults both live in dispatch_helpers.go, so FanoutDefaults follows the same precedent even though it's not in Task 1's file list."
  - "AggregateCap resolves as a single project-wide value (project.Spec.Fanout.AggregateCap -> helmDefaults.AggregateCap -> compiled 10), never per-level — matches D-12's explicit framing (the cap bounds total fanned sibling Jobs across ALL tidepools sharing a derived wave, not any one level's contribution)."

requirements-completed: [FAN-02]

# Metrics
duration: ~55min
completed: 2026-07-23
---

# Phase 56 Plan 02: Fanout Rails Config Chain Summary

**FAN-02's cost/OOM rails config chain end-to-end: chart `fanout:` block -> manager Deployment env -> `cmd/manager/env.go` resolution -> `ResolveTidepoolRails` precedence resolver -> both planner-tier and Task reconciler Deps, with a real `helm template` render test proving the chart-to-env link.**

## Performance

- **Duration:** ~55 min
- **Started:** 2026-07-23T16:10:00Z
- **Completed:** 2026-07-23T17:05:00Z
- **Tasks:** 2 (+ 1 auto-fix commit)
- **Files modified:** 10 (1 created, 9 modified)

## Accomplishments
- Chart-first rails declaration: `fanout:` block (mirroring `subagent.defaults`/`subagent.levels`) lands in `hack/helm/tide-values.yaml` (source of truth) and `charts/tide/values.yaml` (generated copy), documenting D-10's reject/park/hold breach semantics and D-12's two-rails-two-resources note inline
- Manager Deployment renders `TIDE_FANOUT_MAXSHAPE_TASK`/`TIDE_FANOUT_AGGREGATE_CAP` via a new `hack/helm/augment-tide-chart.sh` injection block, regenerated through `make helm-controller` and verified byte-identical across two consecutive runs (idempotency proof)
- `ResolveTidepoolRails` is now the single resolved-rails source: copies `ResolveProvider`'s exact three-tier chain shape, threaded into both `PlannerReconcilerDeps` and `TaskReconcilerDeps` from one `cmd/manager/main.go` construction site (`resolveFanoutDefaults()`) — 56-04/56-05 will consume rails with zero re-resolution drift
- 11 table-driven subtests cover every chain permutation (level/spec/helm/compiled wins for both MaxShape and AggregateCap, non-task level scoping, nil-project, nil-Fanout) plus a 2-case real `helm template` render test

## Task Commits

Each task was committed atomically:

1. **Task 1: Chart fanout block + manager Deployment env + env.go resolution** - `66281ead` (feat)
2. **Task 2: ResolveTidepoolRails resolver + Deps threading** - `ddee49be` (feat)
3. **Post-task lint fix: drop int32p helper for Go 1.26 `new(expr)`** - `a9f11c97` (fix)

_Note: commit 3 is a same-plan follow-up fixing a `make lint` finding (modernize analyzer) discovered after Task 2's commit — see Deviations below._

## Files Created/Modified
- `hack/helm/tide-values.yaml` - added `fanout:` block (source of truth, copied to `charts/tide/values.yaml` by `make helm-controller`)
- `charts/tide/values.yaml` - generated copy of the above
- `hack/helm/augment-tide-chart.sh` - new `ENV56FANOUT` idempotent injection block (anchored after the Phase 54 verify-vendor block)
- `charts/tide/templates/deployment.yaml` - generated: two new `TIDE_FANOUT_*` env entries on the manager container
- `cmd/manager/env.go` - `resolveFanoutDefaults() controller.FanoutDefaults` using the existing `atoiOrDefault` helper
- `internal/controller/dispatch_helpers.go` - `FanoutDefaults` struct (alongside `ProviderDefaults`/`VerifyDefaults`), `TidepoolRails` struct, `ResolveTidepoolRails` resolver, `FanoutDefaults` field on `PlannerReconcilerDeps`
- `internal/controller/task_controller.go` - `FanoutDefaults` field on `TaskReconcilerDeps`
- `internal/controller/dispatch_helpers_test.go` - `TestResolveTidepoolRails` (11 subtests)
- `cmd/manager/main.go` - `fanoutDefaults := resolveFanoutDefaults()` constructed once, assigned onto both `plannerDeps` and `TaskReconcilerDeps`
- `test/integration/kind/fanout_env_test.go` (new) - `TestFanoutEnvDefaultsRender` + `TestFanoutEnvLevelOverride`, real `helm template` render assertions

## Decisions Made
- Followed the plan's own instruction to place `FanoutDefaults` in `internal/controller/dispatch_helpers.go` (matching `ProviderDefaults`' placement) even though Task 1's abbreviated `<files>` list didn't name that file — the action text was explicit and unambiguous.
- Edited the actual hand-maintained source-of-truth files (`hack/helm/tide-values.yaml`, `hack/helm/augment-tide-chart.sh`) rather than only the generated `charts/tide/` output, then regenerated via `make helm-controller` and confirmed a second run produced an identical diff (zero-diff/reproducibility discipline, same as Plan 56-01's CRD-chart correction).
- `AggregateCap` resolves as one project-wide value, never per-level, per D-12's explicit framing.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] Edited hack/helm/ source-of-truth files, not just the generated chart paths named in Task 1's `<files>` list**
- **Found during:** Task 1
- **Issue:** Task 1's `<files>` names `charts/tide/values.yaml` and `charts/tide/templates/` directly, but this repo's `make helm-controller` target unconditionally copies `hack/helm/tide-values.yaml` over `charts/tide/values.yaml` and re-runs `hack/helm/augment-tide-chart.sh`'s marker-anchored Python injections over `charts/tide/templates/deployment.yaml`. An edit to only the generated files would silently revert on the next chart regeneration (the exact "chart is FIXED contract, never hand-edited" discipline `verify_chart_config_test.go`'s own failure messages name explicitly).
- **Fix:** Added the `fanout:` block to `hack/helm/tide-values.yaml` and a new idempotent `ENV56FANOUT` injection block to `hack/helm/augment-tide-chart.sh`, then ran `make helm-controller` (which downloaded `kustomize`/`controller-gen`/`helmify` via `go install`) to regenerate both `charts/tide/values.yaml` and `charts/tide/templates/deployment.yaml`.
- **Files modified:** `hack/helm/tide-values.yaml`, `hack/helm/augment-tide-chart.sh` (in addition to the plan-named `charts/tide/values.yaml`, `charts/tide/templates/deployment.yaml`)
- **Verification:** Ran `make helm-controller` twice in succession; `git status --short` showed the identical 4-file diff both times (no further drift). `helm template` confirmed both env vars render with correct defaults and `--set` overrides.
- **Committed in:** `66281ead` (Task 1 commit)

**2. [Rule 1 - Bug] Dropped a bespoke `int32p` pointer-literal test helper flagged by golangci-lint's `modernize` analyzer**
- **Found during:** post-Task-2 `make lint` run
- **Issue:** `dispatch_helpers_test.go:759` defined `func int32p(v int32) *int32 { return &v }` to build `*int32` test fixtures for `FanoutConfig`'s pointer fields. `modernize` flagged it as an inlinable wrapper around Go 1.26's generalized `new(expr)` builtin (verified: `new(int32(3))` compiles and returns `*int32` on this repo's `go 1.26.0` toolchain).
- **Fix:** Removed the helper function; replaced all 5 call sites with `new(int32(N))` directly.
- **Files modified:** `internal/controller/dispatch_helpers_test.go`
- **Verification:** `go test ./internal/controller/... -run TestResolveTidepoolRails -count=1` still 11/11 green; `./bin/golangci-lint run ./internal/controller/...` and the full `make lint` both report 0 issues.
- **Committed in:** `a9f11c97` (separate follow-up commit, not amended into Task 2's commit per the never-amend rule)

---

**Total deviations:** 2 auto-fixed (1 Rule 3 blocking — source-of-truth file correction; 1 Rule 1 bug — lint-flagged helper simplification)
**Impact on plan:** Both corrections were necessary to actually satisfy the plan's stated intent (a real, reproducible chart change; a lint-clean commit). No scope creep — no additional chart keys, env vars, or resolver behavior beyond what the plan specified.

## Issues Encountered
- `go build ./...` fails on `cmd/tide-demo-init` (gitignored `//go:embed all:fixture` not yet materialized) — pre-existing, unrelated to this plan (same issue Plan 56-01 documented); resolved locally via `make demo-fixture` before running `make lint`.
- `kustomize`/`controller-gen`/`helmify`/`setup-envtest` were not pre-installed in this worktree; all downloaded cleanly via `go install` through the Makefile's `go-install-tool` mechanism.
- envtest's `KUBEBUILDER_ASSETS` must be an absolute path (a relative `bin/k8s/...` path fails with `fork/exec: no such file or directory` because `etcd`/`kube-apiserver` are invoked from a different working directory internally) — used `$(pwd)/bin/k8s/...` instead.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness
- `ResolveTidepoolRails` is reachable from both `PlannerReconcilerDeps.FanoutDefaults` and `TaskReconcilerDeps.FanoutDefaults` — Plan 56-04 (planner ceiling injection) and Plan 56-05 (admission rails dispatch) can call it directly with zero re-resolution drift.
- Chart-first contract honored and proven reproducible: `hack/helm/tide-values.yaml`/`hack/helm/augment-tide-chart.sh` are the edited source files; `make helm-controller` regenerates `charts/tide/` identically on repeat runs.
- No blockers. `go build ./internal/... ./cmd/manager/... ./api/... ./pkg/...`, `go vet`, the full 294/294 envtest suite, `go test ./test/integration/kind/ -run TestFanout`, and `make lint` (0 issues) are all green.

---
*Phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails*
*Completed: 2026-07-23*

## Self-Check: PASSED

All 10 created/modified files verified present on disk; all 3 commit hashes (`66281ead`, `ddee49be`, `a9f11c97`) verified present in `git log --oneline --all`. No missing items.
