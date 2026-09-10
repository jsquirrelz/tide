---
phase: 62-oversight-command-surface-full-loop-observability-provenance
plan: 13
subsystem: testing
tags: [kind, layer-b, cull, budget-envelope, rescope, go-test, controller-runtime]

# Dependency graph
requires:
  - phase: 62-04
    provides: the cull cascade (runCullCascade/killSubtreeJobs, cull_cascade.go)
  - phase: 62-07
    provides: cull refund arithmetic wired into the cull cascade
  - phase: 62-08
    provides: reconcileRescope / rescope_hold.go
  - phase: 62-10
    provides: checkOversightHolds + budget_envelope.go's ConditionBudgetExhausted evaluation
provides:
  - Permanent Layer B kind assertions that a real Pod dies under `tide cull`, a real budget
    envelope park stays scoped and sticky, and a real rescope marker holds new dispatch —
    each paired with an unaffected sibling assertion
  - A root-fixed production bug in the cull cascade's Job-kill mechanism (killSubtreeJobs),
    which the live proof caught and envtest's own fixture had been masking
affects: [62-14]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Standalone go test functions (not Ginkgo specs) for kind-cluster assertions that must
       be independently selectable via `go test -run <name>` — mirrors egress_policy_test.go's
       local-ctx bootstrap precedent, never touching the package-level suite vars"
    - "Force a controller's AnnotationChangedPredicate self-watch (a harmless annotation patch)
       to make a test's wait deterministic when the real trigger is an indirect,
       contention-sensitive cascade rather than a direct watch"

key-files:
  created:
    - test/integration/kind/oversight_verbs_test.go
  modified:
    - test/integration/kind/fixtures_test.go
    - internal/controller/cull_cascade.go
    - internal/controller/cull_cascade_test.go

key-decisions:
  - "TestOversightCullKillsInFlightPod / TestOversightBudgetEnvelopeParksSubtreeOnly / TestOversightRescopeHoldsDispatchUnderNode are standalone go test functions, not Ginkgo It() blocks, because go test -run cannot select a Ginkgo spec at all and a zero-match run still exits 0 — satisfying that acceptance criterion honestly (not vacuously) required a literal top-level Test function"
  - "killSubtreeJobs lists Jobs by namespace scope only, never by owner.LabelProject — that label is never stamped on ordinary executor/planner Jobs in production, only on verifier Jobs for an unrelated need; the owner-ref-to-culledUIDs membership check is the real correctness authority"
  - "The budget-park wait is driven by a direct nudgePhaseReconcile annotation patch (PhaseReconciler's own self-watch), not an increasingly generous timeout, once the same class of contention-induced timeout recurred at a raised bound"

requirements-completed: [OVR-01, OVR-05]

# Metrics
duration: ~2h
completed: 2026-08-07
---

# Phase 62 Plan 13: Real-Pod Cull/Budget/Rescope Proofs Summary

**Three standalone Layer B `go test` functions pin real-pod cull-kill, budget-park, and rescope-hold behavior on a live kind cluster, and the live cull proof caught + root-fixed a genuine production bug where the cull cascade could never kill an ordinary executor or planner Job.**

## Performance

- **Duration:** ~2h
- **Started:** 2026-08-07T00:51:46-04:00 (base commit `af19b236`)
- **Completed:** 2026-08-07T02:52:58-04:00
- **Tasks:** 2 (plus one live-discovered production bug fix)
- **Files modified:** 4 (1 created, 3 modified)

## Accomplishments

- `TestOversightCullKillsInFlightPod`, `TestOversightBudgetEnvelopeParksSubtreeOnly`, and
  `TestOversightRescopeHoldsDispatchUnderNode` all pass individually, combined
  (`-run 'TestOversight'`), and inside a full `make test-int` run — real Pods dying, real
  budget parks, and real rescope holds are now permanent CI-visible assertions, each paired
  with a sibling assertion that would fail on a globally destructive regression.
- Found and root-fixed a real production bug live: `killSubtreeJobs` filtered its Job List by
  `owner.LabelProject`, a label ordinary executor and planner dispatch Jobs never carry
  (`createDispatchJob` / the main planner-dispatch sites never stamp it — only the
  verifier/filter-verifier sites do, for an unrelated need). The cull cascade's "kill in-flight
  pods" contract was silently unreachable for the two most common Job kinds; envtest's own Job
  fixture had masked this by manually stamping the label real code never adds.
- Full `make test-int` (Layer A envtest 351/351, Layer A2 heavy 56/56, Layer B kind Ginkgo
  37/37 plus every plain go-test including this plan's own 3) ran clean: `MAKE_EXIT=0`,
  `grep -nE '^--- FAIL|^FAIL\s'` zero matches. Log: `/tmp/oversight-test-int-full2.log`.

## Task Commits

Both tasks' oversight_verbs_test.go/fixtures_test.go content is combined into one commit
(see Deviations — a single shared file across both tasks made a clean historical per-task
split impractical without correctness risk under the session's time constraints). The
production bug discovered while implementing Task 1 landed in its own atomic commit, first:

1. **Discovered-and-fixed: killSubtreeJobs owner-ref bug** — `a48b79e6` (fix) — RED-first
   regression `TestCullCascade_KillsRealisticExecutorJob` in the same commit.
2. **Task 1 + Task 2: real-pod cull/budget/rescope proofs** — `651506ac` (feat) — fixtures_test.go's
   three new option constructors + the full oversight_verbs_test.go (all three specs + shared
   bootstrap infra).

**Plan metadata:** committed separately after this SUMMARY (docs: complete plan).

## Files Created/Modified

- `test/integration/kind/oversight_verbs_test.go` (new, 800 lines) — the three standalone
  `TestOversight*` functions, an `oversightEnv` local-ctx bootstrap (cluster/CRD/cert-manager/
  helm reuse via egress_policy_test.go's helpers + suite_test.go's `helmControllerArgs`),
  `wait.PollUntilContextTimeout`-based `eventually`/`consistently` poll helpers, and
  `nudgePhaseReconcile`.
- `test/integration/kind/fixtures_test.go` — `withCullMarker()` (planOpt), `withRescopeMarker(revision)`
  and `withBudgetEnvelope(cents)` (new `phaseOpt` type; `newStubPhase` now takes variadic opts).
- `internal/controller/cull_cascade.go` — `killSubtreeJobs` lists Jobs by namespace scope only.
- `internal/controller/cull_cascade_test.go` — `TestCullCascade_KillsRealisticExecutorJob`, a
  fake-client regression test building the Job fixture the way production actually does
  (`owner.EnsureOwnerRef`, no project label) rather than the pre-existing fixture's
  hand-stamped label.

## Decisions Made

- **Standalone `go test` functions, not Ginkgo specs.** The plan's own acceptance criteria
  require `go test ./test/integration/kind/... -run TestOversight... -count=1` to select and
  exercise real assertions. A Ginkgo `It()` block cannot be selected by `-run` at all (only
  `TestIntegrationKind`, the Ginkgo entry point, is a `-run`-visible name), and CLAUDE.md's own
  documented "`-run` silently no-ops on zero matches" gotcha means a filter matching nothing
  still exits 0 — a vacuous, dishonest "pass." `egress_policy_test.go` had already established
  the correct pattern in this exact package (a local-ctx bootstrap untangled from the shared
  suite's `BeforeSuite`/`AfterSuite` vars) and was reused directly.
- **`killSubtreeJobs` fix scope.** Considered stamping `owner.LabelProject` at every
  executor/planner Job-create call site (matching the verifier sites' pattern) versus removing
  the label filter entirely. Removing the filter is the smaller, more robust fix: TIDE's
  namespace-per-project tenancy already makes `client.InNamespace(project.Namespace)` a
  correct and sufficient pre-filter, and the owner-ref-to-`culledUIDs` membership check is the
  actual correctness authority — no second signal is needed, and it can't silently drift out of
  sync with new Job-create call sites the way a per-site stamp could.
- **`nudgePhaseReconcile` over a longer timeout.** The budget-park wait first failed at 120s
  under contention (running with the other two `TestOversight*` specs back-to-back); raising it
  to 240s hit the *same* failure again inside a full `make test-int` run. Per CLAUDE.md's "stop
  brute-forcing" doctrine, the second identical failure at a larger bound was the signal to fix
  the trigger, not the number: `PhaseReconciler` doesn't watch `Task` directly, so noticing a
  descendant's fresh budget reservation depends on an indirect `Plan`-status cascade with
  contention-sensitive latency. `PhaseReconciler` already wires a self-`Watches(&Phase{}, ...,
  AnnotationChangedPredicate{})` for exactly this purpose (the same seam approve/reject
  annotations use); patching a harmless test-only annotation forces an immediate, deterministic
  reconcile regardless of cluster load.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug, discovered live] `killSubtreeJobs` could never kill an ordinary executor or planner Job**
- **Found during:** Task 1's first live run of `TestOversightCullKillsInFlightPod` — Plan A and
  its Task both correctly reached `Status.Phase == "Culled"`, but the Task's real dispatch Pod
  stayed `Running` past the wait window.
- **Issue:** `killSubtreeJobs` (`internal/controller/cull_cascade.go`) listed Jobs with
  `client.MatchingLabels{owner.LabelProject: project.Name}`. `createDispatchJob`
  (`task_controller.go`) and the main planner-dispatch Job-create sites (`plan_controller.go`
  and its milestone/phase/project siblings) never stamp that label on the Job they create —
  only the verifier/filter-verifier Job-create sites do, for an unrelated project-scoped List
  need (confirmed via the codebase's own comment at that call site: "mirrors the
  executor/planner cases" — i.e., those cases don't stamp it either). The List therefore
  silently found zero matching Jobs for the two most common dispatch kinds.
- **Fix:** Removed the label filter; List is namespace-scoped only. Namespace-per-project
  tenancy makes this a correct, sufficient pre-filter, and the existing owner-ref check against
  `culledUIDs` is the real correctness authority.
- **Files modified:** `internal/controller/cull_cascade.go`,
  `internal/controller/cull_cascade_test.go` (new RED-first regression test
  `TestCullCascade_KillsRealisticExecutorJob`, which builds its Job fixture the way production
  actually does — the pre-existing regression file's own fixture had manually stamped the label,
  which is exactly why Layer A envtest never caught this).
- **Verification:** `TestCullCascade_KillsRealisticExecutorJob` RED before the fix, GREEN after;
  full `internal/controller` package (351 specs) green post-fix; the live kind proof
  (`TestOversightCullKillsInFlightPod`) passes cleanly with the fix, standalone, combined with
  the other two `TestOversight*` specs, and inside the full `make test-int` run.
- **Committed in:** `a48b79e6`

**2. [Rule 1 - Bug] Missing `withTargetRepo(...)` on the three Project fixtures**
- **Found during:** The first live run of `TestOversightCullKillsInFlightPod` — `Project`
  admission failed CEL validation (`spec.targetRepo` must be a non-empty http(s)/SSH URL).
- **Fix:** Added `withTargetRepo("https://github.com/example/"+ns+".git")` to all three
  `newStubProject(...)` calls, matching `applyHierarchy`'s established fixture convention.
  Confirmed this does not trigger any real clone attempt — `Spec.TargetRepo` and `Spec.Git`
  (the field that actually gates clone dispatch) are separate fields; only `Spec.Git` was left
  unset, by design.
- **Files modified:** `test/integration/kind/oversight_verbs_test.go`.
- **Verification:** Re-ran live; Project admission succeeded, no clone Job ever dispatched.

**3. [Rule 3 - Blocking/flaky] Budget-park wait was contention-sensitive; timed out under load**
- **Found during:** Running all three `TestOversight*` specs back-to-back (120s timeout), then
  again inside a full `make test-int` run (240s timeout) — the same failure class recurring at
  a larger bound.
- **Fix:** Added `nudgePhaseReconcile`, which patches a harmless annotation on the Phase to
  fire `PhaseReconciler`'s own `AnnotationChangedPredicate` self-watch, making the subsequent
  condition-wait deterministic instead of dependent on an indirect, contention-sensitive
  Plan-status cascade. Reverted the timeout back down to 60s once the trigger was fixed.
- **Files modified:** `test/integration/kind/oversight_verbs_test.go`.
- **Verification:** Re-ran the full `TestOversight` suite (3/3 green, 252s total) and the full
  `make test-int` run (`MAKE_EXIT=0`, zero `FAIL` matches) with the fix in place.

---

**Total deviations:** 3 auto-fixed (2× Rule 1, 1× Rule 3).
**Impact on plan:** All three were necessary for correctness — the cull cascade fix in
particular is a genuine production defect this plan's own live-proof requirement (D-62-13a)
exists to catch. No scope creep beyond what the plan's own acceptance criteria and threat
model (T-62-13-01/02/04) demanded.

## Issues Encountered

- **Task-commit granularity.** `test/integration/kind/oversight_verbs_test.go` is the sole file
  both Task 1 and Task 2 modify (per the plan's own `files_modified` frontmatter), and it was
  authored as one cohesive file (shared bootstrap infra used by all three specs). Reconstructing
  a historically-accurate Task-1-only intermediate version post-hoc, under this session's severe
  time constraints, risked introducing an error for marginal benefit; both tasks' content
  landed in one commit (`651506ac`) instead of two. Documented here rather than silently
  deviating from the "atomic per-task commit" convention.
- **Full `make test-int` took ~41 minutes for Layer B alone** (`2479.655s`), on top of Layer
  A/A2 — consistent with this project's own documented history of the suite's wall-clock growth
  (`kindTestTimeout`'s 85-minute ceiling exists for exactly this reason). No action needed; ran
  to completion with a clean result.

## User Setup Required

None — no external service configuration required.

## Next Phase Readiness

- OVR-01 (cull) and OVR-05 (live proof requirement) are now backed by permanent, CI-visible
  Layer B assertions in addition to Task 1/62-04's envtest coverage.
- 62-14 (the operator-driven three-verb narrative, per this plan's own D-62-13a) can proceed:
  the mechanical core it builds on is now proven on a real cluster, and the `killSubtreeJobs`
  fix means `tide cull` will actually work end-to-end for 62-14's live operator run, not just
  mark CRs terminal.
- No blockers.

---
*Phase: 62-oversight-command-surface-full-loop-observability-provenance*
*Plan: 13*
*Completed: 2026-08-07*

## Self-Check: PASSED

- FOUND: `test/integration/kind/oversight_verbs_test.go`
- FOUND: `internal/controller/cull_cascade.go`
- FOUND: `internal/controller/cull_cascade_test.go`
- FOUND: `test/integration/kind/fixtures_test.go`
- FOUND commit: `a48b79e6` (fix)
- FOUND commit: `651506ac` (feat)
- FOUND commit: `66726a69` (docs: this summary)

All files and commit hashes cited in this SUMMARY were independently verified present in the
working tree and git history after writing.
