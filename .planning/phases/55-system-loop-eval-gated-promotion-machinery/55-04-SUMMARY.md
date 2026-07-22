---
phase: 55-system-loop-eval-gated-promotion-machinery
plan: 04
subsystem: systemloop
tags: [controller-runtime, kubebuilder, system-loop, eval-gated-promotion, envtest, rbac]

# Dependency graph
requires:
  - phase: 55-system-loop-eval-gated-promotion-machinery
    provides: "55-01 SystemCandidate/SystemExperiment CRDs + ConditionEvalBudgetHalt vocabulary; 55-02 ComputeManifestIntersection/ProtectedPaths + EvalHeadroom/SumSettledEvalSpend/Check-Set-ClearEvalBudgetHalt pure functions"
provides:
  - "internal/systemloop/candidate_controller.go — CandidateReconciler (owner labeling + Ready condition, no finalizer)"
  - "internal/systemloop/experiment_controller.go — ExperimentReconciler's Pending-phase pipeline: candidate/project resolution, SYS-03 manifest hard-block, SYS-04 budget gate, evaluator Job dispatch on the existing JobKindVerifier seam"
  - "internal/systemloop/evaluator_prompt.go + templates/system_verifier.tmpl — compiled-in candidate-vs-baseline evaluator prompt + renderer"
  - "ExperimentDeps/VerifierOutReader — the stable dependency-injection shape 55-07's main.go wiring will consume"
  - "config/rbac/role.yaml + charts/tide/templates/manager-rbac.yaml RBAC rules for systemcandidates/systemexperiments"
affects: [55-05, 55-06, 55-07, 55-08]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "internal/systemloop reconcilers follow wave_controller.go's six-step shape; CandidateReconciler drops the finalizer (no external resources to release), ExperimentReconciler keeps one (releases its eval-budget reservation on deletion)"
    - "System-loop evaluator dispatch mirrors dispatchLevelVerifier's exact shape (LO-01 empty-image park, cap-before-reserve, credproxy.Sign, podjob.BuildJobSpec/JobKindVerifier) but with NO worktree checkout and NO gate command — the evaluator judges declared prompt text (candidate identity/changed-paths vs baseline ref/summary), not a live re-run"
    - "Pending-phase pipeline order is load-bearing: manifest hard-block (SYS-03) and budget gate (SYS-04) both complete BEFORE any Reserve/Job-create call — mirrors plan_controller.go's file-touch-mismatch-before-wave-derivation precedent"
    - "make manifests now scans internal/systemloop/... (previously only api/, internal/controller/, internal/webhook/) so the new reconcilers' +kubebuilder:rbac: markers reach config/rbac/role.yaml"

key-files:
  created:
    - internal/subagent/common/templates/system_verifier.tmpl
    - internal/systemloop/evaluator_prompt.go
    - internal/systemloop/evaluator_prompt_test.go
    - internal/systemloop/candidate_controller.go
    - internal/systemloop/candidate_controller_test.go
    - internal/systemloop/suite_test.go
    - internal/systemloop/experiment_controller.go
    - internal/systemloop/experiment_controller_test.go
  modified:
    - Makefile
    - config/rbac/role.yaml
    - charts/tide/templates/manager-rbac.yaml

key-decisions:
  - "Makefile's `manifests` target scoped paths to api/+internal/controller/+internal/webhook/ only — internal/systemloop's new +kubebuilder:rbac: markers would never reach config/rbac/role.yaml without adding a fourth scanned path. Fixed at root (Rule 3 blocking issue) rather than hand-editing role.yaml, since make manifests/make helm must regenerate it reproducibly (make verify-chart-reproducible enforces this on every commit touching config/)."
  - "The in-flight concurrency gate (Task 2 step 6) is a literal namespace-wide cap of 1 (not per-project), matching RESEARCH.md's 'no fan-out dependency' governing decision — implemented as systemExperimentInFlightCount, a name-prefix + role/level-label filtered Job list, self-excluding the about-to-be-dispatched experiment's own deterministic Job name."
  - "ExperimentDeps carries no Helm-chart-defaults tier for agent identity (the plan's interfaces block fixes its shape to exactly 7 fields) — resolveExperimentAgentIdentity walks Project.Spec.Git.{AgentName,AgentEmail} -> pkggit.Default{AgentName,AgentEmail} only, one tier short of internal/controller's resolveAgentIdentity. Acceptable: the evaluator dispatch never commits, so the identity stamp is inert metadata on this path."
  - "ConditionParentUnresolved (existing shared_types.go vocabulary) is reused for candidate-not-found/project-not-found parks rather than inventing new Condition types, with local package-scoped Reason strings (CandidateNotFound/ProjectNotFound) per this project's D-06 grow-per-consumer discipline — mirrors 55-02's own reasonEvalBudgetHeadroomRestored precedent."

requirements-completed: [SYS-01, SYS-03, SYS-04]

# Metrics
duration: 38min
completed: 2026-07-22
---

# Phase 55 Plan 04: System-Loop Dispatch — CandidateReconciler + ExperimentReconciler Pending Pipeline Summary

**Two new envtest-proven controllers (CandidateReconciler + ExperimentReconciler) that dispatch exactly one evaluator Job through the existing JobKindVerifier seam once SYS-03's manifest hard-block and SYS-04's eval-budget gate both clear — plus the compiled-in candidate-vs-baseline evaluator prompt template.**

## Performance

- **Duration:** 38 min
- **Started:** 2026-07-22T18:12:29Z
- **Completed:** 2026-07-22T18:49:46Z
- **Tasks:** 2 completed
- **Files modified:** 11 (8 created, 3 modified)

## Accomplishments
- `templates/system_verifier.tmpl` + `evaluator_prompt.go`: a compiled-in evaluator prompt distinct in kind from `task_verifier.tmpl` — no tools section, no gate command, no worktree reference. It renders candidate kind/version/description, each identity field only when set, every declared changed path, and the baseline ref/summary, with explicit Phase-49 verdict semantics (APPROVED/REPAIRABLE/BLOCKED) and a coverage-not-conservatism findings directive.
- `CandidateReconciler`: wave_controller.go's six-step shape minus the finalizer (candidates hold no external resources); stamps `owner.LabelProject` from `Spec.ProjectRef` (overwriting any stale value) and a `Ready=True` condition.
- `ExperimentReconciler`'s Pending-phase pipeline, in the exact required order — candidate/project resolution → SYS-03 manifest hard-block (terminal, pre-dispatch) → SYS-04 eval-budget gate (fail-closed on unset cap) → LO-01 benign park on empty verifier image → in-flight concurrency gate (cap 1, self-excluding) → dispatch via `podjob.BuildJobSpec`/`JobKindVerifier` — landing the experiment at `Running` with `Status.CandidateIdentity`/`CandidateVersion` recorded (SYS-01).
- `ConditionEvalBudgetHalt` stays structurally isolated: zero references in `internal/controller/dispatch_helpers.go`, confirmed by grep gate.
- 9 new envtest specs (Ginkgo) + `make manifests`/`make helm` regeneration for the two reconcilers' RBAC needs, both proven reproducible (`make verify-chart-reproducible` green).

## Task Commits

Each task was committed atomically:

1. **Task 1: Evaluator prompt template + renderer, CandidateReconciler, envtest suite bootstrap** - `8dd55956` (feat)
2. **Task 2: ExperimentReconciler Pending pipeline — manifest hard-block, budget gate, evaluator dispatch** - `d76de730` (feat)

## Files Created/Modified
- `internal/subagent/common/templates/system_verifier.tmpl` - compiled-in candidate-vs-baseline evaluator prompt (no gate-command semantics)
- `internal/systemloop/evaluator_prompt.go` - `SystemEvalContext` + `RenderSystemEvaluatorPrompt`
- `internal/systemloop/evaluator_prompt_test.go` - full-population + empty-identity-omitted render tests
- `internal/systemloop/candidate_controller.go` - `CandidateReconciler`
- `internal/systemloop/candidate_controller_test.go` - labeling + Ready-condition envtest specs; also hosts the shared `newTestCandidate` fixture both this file and `experiment_controller_test.go` build on
- `internal/systemloop/suite_test.go` - envtest bootstrap (CRD dir, v1alpha3 scheme, testEnv lifecycle) — no webhook server (neither new CRD has one); reconcilers are constructed per-test with per-Context `Deps`
- `internal/systemloop/experiment_controller.go` - `ExperimentReconciler`, `ExperimentDeps`, `VerifierOutReader`, the Pending-phase pipeline, dispatch, and helpers
- `internal/systemloop/experiment_controller_test.go` - 6 envtest specs covering every behavior row in the plan
- `Makefile` - `manifests` target now scans `internal/systemloop/...`
- `config/rbac/role.yaml`, `charts/tide/templates/manager-rbac.yaml` - regenerated RBAC rules for `systemcandidates`/`systemexperiments`

## Decisions Made
- Reused the existing `ConditionParentUnresolved` vocabulary for candidate/project-not-found parks (local `CandidateNotFound`/`ProjectNotFound` Reason strings) instead of introducing new shared Condition types for a single-plan consumer.
- `systemExperimentInFlightCount` is namespace-wide (not project-scoped) per RESEARCH.md's explicit "no fan-out dependency" decision — a literal cap of 1 concurrent system-evaluator dispatch across the whole watched namespace, mirroring the sequential-dispatch framing the governing notes describe.
- `resolveExperimentAgentIdentity` walks `Project.Spec.Git` → compiled default only (no Helm-chart tier) since `ExperimentDeps`'s shape is fixed by the plan's interfaces block and carries no helm-defaults field; the evaluator never commits, so this is inert metadata on this dispatch path.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] `make manifests` never scanned `internal/systemloop/`, so the new RBAC markers could not reach `config/rbac/role.yaml`**
- **Found during:** Task 2, running the plan's acceptance criterion `git diff config/rbac/role.yaml` after adding `+kubebuilder:rbac:` markers to both reconcilers
- **Issue:** The `manifests` Make target's `paths=` list was `./api/...`, `./internal/controller/...`, `./internal/webhook/...` only — a fourth package with RBAC markers is invisible to `controller-gen` without an explicit path entry, so `make manifests` was a no-op for `config/rbac/role.yaml` regardless of how the markers were written.
- **Fix:** Added `paths="./internal/systemloop/..."` to the `manifests` target's controller-gen invocation, then ran `make manifests` + `make helm` to regenerate both `config/rbac/role.yaml` and its Helm mirror `charts/tide/templates/manager-rbac.yaml`.
- **Files modified:** `Makefile`, `config/rbac/role.yaml`, `charts/tide/templates/manager-rbac.yaml`
- **Verification:** `git diff config/rbac/role.yaml` shows `systemcandidates`/`systemexperiments` rules present; `make verify-chart-reproducible` green (staged `charts/` tree matches a fresh `make helm` regeneration)
- **Committed in:** `d76de730` (Task 2 commit)

**2. [Rule 1 - Bug] `newTestCandidate`'s default `ChangedPaths` fixture was itself inside the protected-path set**
- **Found during:** Task 2, first envtest run — 4 of 6 new specs failed with `Status.Phase == "ManifestBlocked"` where `"Running"`/`"Pending"` was expected
- **Issue:** Task 1's shared `newTestCandidate` test helper (`candidate_controller_test.go`) defaulted `ChangedPaths` to `internal/subagent/common/templates/task_verifier.tmpl` — a path literally inside `ProtectedPaths`'s compiled-in `internal/subagent/common/templates/` prefix. Every experiment test that reused this fixture without overriding `ChangedPaths` was silently hard-blocked by its own SYS-03 gate before Task 2's own logic was exercised.
- **Fix:** Changed the default to `internal/subagent/anthropic/subagent.go` (outside every protected prefix); the dedicated `ManifestBlocked` spec continues to override `ChangedPaths` explicitly to exercise the hard-block path.
- **Files modified:** `internal/systemloop/candidate_controller_test.go`
- **Verification:** all 9 envtest specs green, confirmed stable across 3 randomized (`-ginkgo.randomize-all`) reruns
- **Committed in:** `d76de730` (Task 2 commit)

**3. [Rule 1 - Bug] envtest's lack of a garbage collector let dispatched evaluator Jobs from earlier specs count against later specs' in-flight-1 concurrency gate**
- **Found during:** Task 2, same envtest run — 2 further specs failed once fixture #2 was fixed, both reporting `inFlight: 1` from a still-open Job a prior spec had dispatched and never cleaned up (envtest's apiserver+etcd install runs no owner-ref garbage collector, so `client.Delete` on the owning `SystemExperiment` does not cascade-delete its owned Job)
- **Issue:** The namespace-wide in-flight-1 gate (by design, see Decisions above) means any dispatching spec's Job persists across the rest of the suite unless explicitly deleted, silently starving every subsequent dispatching spec.
- **Fix:** Added `DeferCleanup` blocks that explicitly delete each dispatched evaluator Job once its spec's assertions complete.
- **Files modified:** `internal/systemloop/experiment_controller_test.go`
- **Verification:** all 9 specs green, order-independent across 3 randomized reruns
- **Committed in:** `d76de730` (Task 2 commit)

---

**Total deviations:** 3 auto-fixed (1 blocking, 2 bugs)
**Impact on plan:** All three were caught and fixed before their respective commits landed; no scope creep. #1 is a genuine infrastructure gap this plan's own acceptance criteria surfaced — every future plan adding `internal/systemloop` RBAC markers benefits from the fix. #2 and #3 are test-fixture-only fixes with zero production-code impact.

## Issues Encountered
None beyond the three auto-fixed deviations above.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
- `ExperimentDeps`/`VerifierOutReader` are declared with the exact shape 55-04-PLAN.md's interfaces block specifies, so 55-07's `main.go` wiring can consume them unchanged once 55-05/55-06 land.
- `Deps.VerifierOut` is intentionally nil in this plan (declared, unconsumed) — 55-05's Running-phase verdict-consumption logic is the first real reader.
- The `default` switch arm in `ExperimentReconciler.Reconcile` (everything past `Pending`) is an explicit no-op with a doc comment naming 55-05 (verdict consumption + settlement) and 55-06 (approval-gate park / promotion / rollback) as the next consumers — the `Owns(&batchv1.Job{})` watch already re-triggers reconciliation on the dispatched Job's completion, so no additional wiring is needed for those plans to pick up where this one stops.
- `make test` (Layer A, full suite — not just `internal/systemloop`) ran green at `d76de730` (all packages, including the `cmd/tide-demo-init` package 55-01/55-02 had flagged as a pre-existing, environment-dependent embed failure — it built and passed cleanly in this run).

## Known Stubs
- `ExperimentDeps.VerifierOut` is a declared-but-nil dependency this plan never reads (by design — see Next Phase Readiness). Not a UI-facing stub; flagged here only so a future reader doesn't mistake the unused field for an oversight.

---
*Phase: 55-system-loop-eval-gated-promotion-machinery*
*Completed: 2026-07-22*

## Self-Check: PASSED

All created/modified files verified present on disk; both task commits verified present in `git log --oneline --all`:
- `internal/subagent/common/templates/system_verifier.tmpl`, `internal/systemloop/{evaluator_prompt,candidate_controller,suite_test,experiment_controller}.go` + their `_test.go` files, `Makefile`, `config/rbac/role.yaml`, `charts/tide/templates/manager-rbac.yaml`
- `.planning/phases/55-system-loop-eval-gated-promotion-machinery/55-04-SUMMARY.md`
- Commits `8dd55956`, `d76de730` both found
