---
phase: 55-system-loop-eval-gated-promotion-machinery
plan: 01
subsystem: api
tags: [crd, controller-runtime, kubebuilder, cel-validation, system-loop, eval-gated-promotion]

# Dependency graph
requires: []
provides:
  - SystemCandidate v1alpha3 CRD (Project-scoped) — candidate identity/version/kind (template|prompt|runtime|config), declared ChangedPaths manifest, PromotionTarget
  - SystemExperiment v1alpha3 CRD (Project-scoped) — CandidateRef, BaselineSnapshot, embedded EvaluationSummary, PromotionRecord (pointer PreviousValue for exact rollback)
  - ConditionEvalBudgetHalt + Reason/Annotation/Phase vocabulary (shared_types.go), structurally isolated from checkDispatchHolds
  - BudgetConfig.EvalCapCents — fail-closed eval/shadow pool cap distinct from AbsoluteCapCents/RollingWindowCapCents
  - Regenerated CRD manifests + charts/tide-crds/ templates for both new kinds
affects: [55-02, 55-03, 55-04, 55-05, 55-06, 55-07, 55-08, phase-57-shadow-pair]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "SystemCandidate/SystemExperiment CRD pair modeled byte-for-byte on wave_types.go's minimal Spec/Status shape (WaveStatus discipline — Phase + Conditions only, no history)"
    - "CEL XValidation placed on the Spec type (not the object root) mirroring ProjectSpec's targetRepo rule — self.field refs the spec directly"
    - "Fourth halt-condition generation (BillingHalt -> FailureHalt -> VerifyHalt -> EvalBudgetHalt), deliberately NOT added to checkDispatchHolds"
    - "PromotionRecord.PreviousValue as *string (nil vs empty-string distinction) so rollback is a lookup, never a re-derivation"

key-files:
  created:
    - api/v1alpha3/system_candidate_types.go
    - api/v1alpha3/system_experiment_types.go
    - config/crd/bases/tideproject.k8s_systemcandidates.yaml
    - config/crd/bases/tideproject.k8s_systemexperiments.yaml
    - charts/tide-crds/templates/systemcandidate-crd.yaml
    - charts/tide-crds/templates/systemexperiment-crd.yaml
  modified:
    - api/v1alpha3/shared_types.go
    - api/v1alpha3/project_types.go
    - api/v1alpha3/zz_generated.deepcopy.go
    - api/v1alpha3/schema_test.go
    - config/crd/kustomization.yaml
    - config/crd/bases/tideproject.k8s_projects.yaml
    - charts/tide-crds/templates/project-crd.yaml

key-decisions:
  - "config/crd/kustomization.yaml required an explicit resources: entry per new CRD base — controller-gen writing the YAML to config/crd/bases/ alone is not sufficient for kustomize/helmify to pick it up; caught by the chart-reproducibility pre-commit hook, fixed at root (Rule 3)"
  - "Task 1's go build verify step needed deepcopy methods that only exist after codegen; ran make generate before Task 1's commit but staged only the four hand-authored type files, leaving zz_generated.deepcopy.go's diff uncommitted for Task 2 (which regenerates + commits it alongside CRD manifests) — keeps each task's commit scoped to its own stated file list"

requirements-completed: [SYS-01, SYS-03, SYS-04]

# Metrics
duration: 11min
completed: 2026-07-22
---

# Phase 55 Plan 01: SystemCandidate + SystemExperiment CRD Foundation Summary

**New SystemCandidate/SystemExperiment v1alpha3 CRD pair with a CEL-validated promotion target, an isolated EvalBudgetHalt condition, and a fail-closed BudgetConfig.EvalCapCents — the schema foundation the rest of Phase 55's eval-gated promotion machinery builds on.**

## Performance

- **Duration:** 11 min
- **Started:** 2026-07-22T17:33:14Z
- **Completed:** 2026-07-22T17:44:01Z
- **Tasks:** 2 completed
- **Files modified:** 13

## Accomplishments
- `SystemCandidate` CRD: generic over {template, prompt, runtime, config} candidate kinds, with a CEL rule (`self.kind in ['config','runtime'] ? has(self.target) : true`) hard-requiring a `PromotionTarget` (Level/Field enums restricted to the existing Levels keys and LevelConfig fields — T-55-01) and a `MinItems=1`/`MaxItems=100` `ChangedPaths` manifest (T-55-02).
- `SystemExperiment` CRD: references a candidate by name (re-evaluable across multiple experiments), declares a git-committed `BaselineSnapshot`, embeds the existing Phase-49 `EvaluationSummary` verbatim (never a parallel verdict schema), and records a `PromotionRecord` with a pointer `PreviousValue` at promotion time so rollback is a lookup.
- Fourth halt-condition generation `ConditionEvalBudgetHalt` added to `shared_types.go`, with the doc comment explicitly warning that folding it into `checkDispatchHolds` is a regression, not a cleanup (Pitfall 1).
- `BudgetConfig.EvalCapCents` added — unset/zero fail-closes System-loop dispatch, distinct from production `AbsoluteCapCents`/`RollingWindowCapCents`.
- CRD manifests + `charts/tide-crds/` templates regenerated and verified reproducible (`make verify-chart-reproducible` green).

## Task Commits

Each task was committed atomically:

1. **Task 1: Author SystemCandidate + SystemExperiment types, shared constants, and EvalCapCents** - `8128e281` (feat)
2. **Task 2: Regenerate deepcopy + CRD manifests, extend schema tests, run the no-aggregates gate** - `0b6f726c` (feat)

_Note: `zz_generated.deepcopy.go` was regenerated (via `make generate`) before Task 1's commit so `go build ./api/...` would pass, but only the four hand-authored type files were staged into Task 1 — the deepcopy diff itself landed in Task 2's commit alongside the CRD manifests it's paired with._

## Files Created/Modified
- `api/v1alpha3/system_candidate_types.go` - `SystemCandidateSpec`/`Status`, `CandidateIdentity`, `PromotionTarget`, CEL validation
- `api/v1alpha3/system_experiment_types.go` - `SystemExperimentSpec`/`Status`, `BaselineSnapshot`, `PromotionRecord`
- `api/v1alpha3/shared_types.go` - `ConditionEvalBudgetHalt` + Reason/Annotation constants, `SystemExperimentPhase{ManifestBlocked,Rejected,RolledBack}`
- `api/v1alpha3/project_types.go` - `BudgetConfig.EvalCapCents`
- `api/v1alpha3/zz_generated.deepcopy.go` - generated deepcopy for both new kinds + updated `BudgetConfig`
- `api/v1alpha3/schema_test.go` - 3 new structural tests (scheme registration, zero-value no-aggregate, CandidateIdentity tags)
- `config/crd/kustomization.yaml` - added the two new CRD base resources
- `config/crd/bases/tideproject.k8s_systemcandidates.yaml`, `tideproject.k8s_systemexperiments.yaml` - new generated CRD manifests
- `config/crd/bases/tideproject.k8s_projects.yaml` - regenerated with `evalCapCents`
- `charts/tide-crds/templates/systemcandidate-crd.yaml`, `systemexperiment-crd.yaml` - new chart templates
- `charts/tide-crds/templates/project-crd.yaml` - regenerated with `evalCapCents`

## Decisions Made
- Placed the CEL `XValidation` marker on `SystemCandidateSpec` (not the `SystemCandidate` object root) so `self.kind`/`self.target` reference the spec fields directly — mirrors `ProjectSpec`'s `targetRepo` transport-scheme rule rather than `Task`'s object-root `self.spec.dependsOn` pattern (both exist in this codebase; picked the one matching the plan's literal rule text `self.kind in [...]`, not `self.spec.kind`).
- `config/rbac/role.yaml` left unchanged — no `+kubebuilder:rbac:` markers exist yet for the new kinds (no controller code this plan); the plan's own note confirms RBAC lands with the controllers in plan 55-04.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] `config/crd/kustomization.yaml` missing entries for the two new CRD bases**
- **Found during:** Task 2, running `make helm` after `make manifests generate`
- **Issue:** `controller-gen` writes new CRD YAMLs into `config/crd/bases/` correctly, but `config/crd/kustomization.yaml`'s `resources:` list is a hand-maintained enumeration (not a glob) that kustomize/helmify read to build `charts/tide-crds/`. Without an entry, the new CRDs are silently absent from the chart — `make helm` initially only regenerated `project-crd.yaml` (for `evalCapCents`) and produced zero new chart templates for `systemcandidate`/`systemexperiment`. The `chart-reproducibility` pre-commit hook (which runs `make helm` and diffs `charts/`) caught this on the first commit attempt.
- **Fix:** Added `bases/tideproject.k8s_systemcandidates.yaml` and `bases/tideproject.k8s_systemexperiments.yaml` to `config/crd/kustomization.yaml`'s `resources:` list, then re-ran `make helm`, producing `charts/tide-crds/templates/systemcandidate-crd.yaml` and `systemexperiment-crd.yaml`.
- **Files modified:** `config/crd/kustomization.yaml`, `charts/tide-crds/templates/systemcandidate-crd.yaml`, `charts/tide-crds/templates/systemexperiment-crd.yaml`
- **Verification:** `make verify-chart-reproducible` exits 0 ("OK: charts/ tree is reproducible from hack/helm/ source")
- **Committed in:** `0b6f726c` (Task 2 commit)

---

**Total deviations:** 1 auto-fixed (1 blocking)
**Impact on plan:** Necessary for the chart-reproducibility pre-commit gate to pass and for the new CRDs to actually be installable via the Helm chart; no scope creep — the plan's own file list already named `config/crd/bases/` generically.

## Issues Encountered
- Mid-task, accidentally ran `git stash` while investigating an unrelated pre-existing `go build ./...` failure (`cmd/tide-demo-init/main.go:112` — a gitignored `//go:embed all:fixture` fixture, confirmed pre-existing and unrelated by checking the base commit). `git stash` is prohibited in worktree mode per the destructive-git-prohibition rules (shared `refs/stash` across worktrees can leak state between sibling worktree sessions). Recovered immediately with `git stash pop` (stash was empty afterward, `git stash list` confirmed clean) and re-staged the affected files — no data loss, but noting it here per the "Verify Before Claiming" discipline. No repeat of this command for the remainder of the plan; `git checkout -- <file>` is the correct sanctioned alternative for discarding a specific file's changes.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
- The `SystemCandidate`/`SystemExperiment` CRD pair, `ConditionEvalBudgetHalt` vocabulary, and `BudgetConfig.EvalCapCents` are ready for plan 55-02 onward to build the `internal/systemloop` controller(s), the manifest-intersection anti-gaming check (SYS-03), and the second `budget.ReservationStore` instance (SYS-04) against.
- No controller code exists yet for either kind — `config/rbac/role.yaml` has zero markers for `systemcandidates`/`systemexperiments`; plan 55-04 (per the plan's own note) is expected to add the `+kubebuilder:rbac:` markers alongside the reconciler(s).
- `cmd/tide/approve.go`'s `findAwaitingSystem` branch (RESEARCH.md Pattern 1) is not yet added — still pending a later plan in this phase.

---
*Phase: 55-system-loop-eval-gated-promotion-machinery*
*Completed: 2026-07-22*

## Self-Check: PASSED

All created files verified present on disk; all task/summary commits verified present in `git log --oneline --all`:
- `api/v1alpha3/system_candidate_types.go`, `api/v1alpha3/system_experiment_types.go`
- `config/crd/bases/tideproject.k8s_systemcandidates.yaml`, `tideproject.k8s_systemexperiments.yaml`
- `charts/tide-crds/templates/systemcandidate-crd.yaml`, `systemexperiment-crd.yaml`
- `.planning/phases/55-system-loop-eval-gated-promotion-machinery/55-01-SUMMARY.md`
- Commits `8128e281`, `0b6f726c`, `bb6aa977` all found
