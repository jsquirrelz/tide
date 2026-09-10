---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 22
subsystem: orchestration
tags: [tidepool, shadow-pair, reporter, envelope, k8s-jobs, ginkgo, kind]

# Dependency graph
requires:
  - phase: 57-13
    provides: the shadow-pair floor evaluator (deriveShadowFloorContext, ShadowFloorContext)
  - phase: 57-19
    provides: the winner-carry guardrail (ensureRungWinnerCarried, ReporterJobNameFor, MaterializeChildCRDs)
provides:
  - "siblingEnvelopeChildEvidence: floor evidence read from a sibling's REAL out.json EnvelopeOut.ChildCRDs, not a structurally-zero live-CRD ownership scan"
  - "WinnerCarryReporterJobNameFor: collision-free winner-carry reporter Job naming keyed on the winner sibling's own UID"
  - "deterministic, non-billable RED-then-GREEN coverage for both fixes (systemloop envtest + controller unit test + kind full-path test)"
  - "root-caused (not fixed) a THIRD, previously-masked defect: ChildrenAlreadyMaterialized's idempotency check false-positives on a Rung=\"plan\" winner-carry target, since that Plan always already hosts the tidepool's own reduce+sibling Tasks"
affects: [57-15 (blocked on this defect for its next lap), a future DEFECT-3 gap-closure plan for ChildrenAlreadyMaterialized]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Package-local reader seam (SiblingOutReader) mirroring an existing precedent (VerifierOutReader) so systemloop never imports internal/controller/podjob concrete types"
    - "Fail-open evidence reads: a nil/missing/unreadable/empty source yields zero evidence, never a hard reconcile error"
    - "Winner-carry Job identity keyed on a per-dispatch UID instead of a coarser (parent, attempt) tuple to guarantee collision-freedom"

key-files:
  created:
    - internal/controller/winner_carry_collision_test.go
    - test/integration/kind/shadow_winner_carry_test.go
    - .planning/debug/tidepool-winner-carry-childrenalreadymaterialized-false-positive-57-22.md
  modified:
    - internal/systemloop/experiment_controller.go
    - internal/systemloop/experiment_controller_test.go
    - cmd/manager/main.go
    - cmd/manager/wiring_test.go
    - internal/controller/reporter_jobspec.go
    - internal/controller/tidepool.go
    - internal/controller/tidepool_test.go
    - test/integration/kind/fixtures_test.go

key-decisions:
  - "DEFECT 1 fix: siblingChildEvidence's live-CRD Controller=true ownership scan replaced with a direct read of the sibling's out.json EnvelopeOut.ChildCRDs via a fresh Deps.SiblingOut (FilesystemEnvelopeReader) — the SAME artifact the winner-carry reporter reads, so evaluator and materializer now agree on one source of truth"
  - "DEFECT 2 fix: the winner-carry reporter Job is named WinnerCarryReporterJobNameFor(winnerSibling.UID) instead of ReporterJobNameFor(parentPlan.UID, attempt) — a name namespace no ordinary ancestor-planner reporter for the same parent Plan can ever collide with"
  - "A THIRD defect (ChildrenAlreadyMaterialized false-positive on winner-carry) was discovered live during this plan's own GREEN verification of DEFECT 1+2. Per the plan's explicit Rule-4 instruction, it was root-caused and documented but NOT fixed — the fix touches a Phase-09 idempotency primitive shared by all four parent kinds and needs a real design decision (see the new debug doc's three candidate directions)"
  - "requirements-completed lists only SYS-02 (the floor evaluator's evidence is now real) — MIG-04 (\"a winner's children materialize under the Plan\") remains open: the mechanism-under-test is proven correct up through the winner-carry Job's OWN identity, but the reporter's idempotency guard still silently no-ops the actual materialize call"

requirements-completed: [SYS-02]

# Metrics
duration: ~3h (dominated by kind cluster bring-up/build/load cycles — 4 full cluster provisions across RED/GREEN verification of DEFECT 2 and the final make test-int gate)
completed: 2026-07-29
---

# Phase 57 Plan 22: Shadow-Pair Floor-Evidence + Winner-Carry Collision Summary

**Fixed the floor evaluator's structurally-zero child-count evidence (DEFECT 1) and the winner-carry reporter Job-name collision (DEFECT 2) with deterministic RED-then-GREEN coverage; live kind verification then surfaced a THIRD, previously-masked defect in the reporter's idempotency guard that still blocks a tidepool winner's decomposition from actually materializing — root-caused and documented, not fixed, per the plan's own stop-and-report directive.**

## Performance

- **Duration:** ~3h (mostly kind cluster provision/build/load cycles, not code-writing)
- **Started:** 2026-07-29T08:19:17-04:00 (gap-closure plan commit)
- **Completed:** 2026-07-29T11:29:30-04:00
- **Tasks:** 2 (both `tdd="true"`, each RED-then-GREEN)
- **Files modified:** 8 modified, 3 created

## Accomplishments

- **DEFECT 1 (floor evaluator never reads real children) — FIXED, GREEN.** `siblingEnvelopeChildEvidence` now reads each sibling's real `EnvelopeOut.ChildCRDs` from its own out.json via a fresh `Deps.SiblingOut` (`podjob.FilesystemEnvelopeReader{WorkspaceRoot: "/workspaces"}`) — never the old live-CRD `Controller=true` ownership scan, which no materialization path in the system has ever produced. Fail-open (a nil/missing/unreadable/empty read yields count 0) is pinned by its own regression test. `Deps.SiblingOut` is now a mandatory-wired dependency, guarded by a new `Experiment.Deps.SiblingOut` required-field row in `TestReconcilerWiringComplete`.
- **DEFECT 2 (winner-carry reporter Job-name collision) — FIXED, GREEN, live-proven on kind.** The winner-carry materializing reporter Job is now named `WinnerCarryReporterJobNameFor(winnerSibling.UID)` — keyed on the winner sibling's own UID, a namespace no ordinary ancestor-planner reporter for the same parent Plan can ever collide with. Live on kind: a pre-seeded, real, Succeeded reporter Job at the OLD colliding name (`tide-reporter-<planUID>`) and the NEW winner-carry Job (`tide-reporter-winner-<siblingUID>`) coexist as two distinct Jobs — the exact collision this defect closes no longer reproduces.
- **Deterministic, non-billable coverage for both fixes**, confirmed genuinely RED at HEAD before each fix landed:
  - `internal/systemloop/experiment_controller_test.go`: a candidate sibling that emitted 2 real children rendered "Child count: 0" at HEAD (RED), "Child count: 2" after the fix (GREEN); the reference sibling's own real count renders symmetrically; a genuinely-empty candidate still renders "Child count: 0" (regression pinned, correct before and after).
  - `internal/controller/winner_carry_collision_test.go`: a fake-client regression proving a stale colliding Job can never short-circuit `ensureRungWinnerCarried` to `carryDone` — RED at HEAD (returned `carryDone`), GREEN after the fix (returns `carryPending`, having spawned its own distinctly-named Job).
  - `test/integration/kind/shadow_winner_carry_test.go`: a full-path, non-billable kind spec (config-declared quorum tidepool, Rung="plan", real in-cluster git remote, a pre-seeded REAL colliding reporter Job) proving DEFECT 2's fix live — confirmed RED at HEAD (false `carryDone`, zero children) — but still RED after the fix (see below).
- **Root-caused a THIRD, previously-masked defect** (not part of this plan's original 2-defect scope) surfaced by the kind test's own GREEN-verification run: `reporter.ChildrenAlreadyMaterialized`'s idempotency pre-check false-positives on the winner-carry target Plan, because that Plan always already hosts the tidepool group's own reduce+sibling Tasks (their `Spec.PlanRef` matches the same Plan name the winner-carry mechanism targets — this is not a fixture artifact, it is the only shape a Rung="plan" tidepool group ever takes). The reporter exits 0 via its "idempotent skip" branch without ever calling `MaterializeChildCRDs`; `ensureRungWinnerCarried` reads that as `carryDone`. Per the plan's own explicit instruction ("If a SIXTH defect surfaces ... STOP and report it in the SUMMARY rather than papering over it"), this was diagnosed and documented — NOT fixed — because a safe fix requires a real design decision on a Phase-09 idempotency primitive shared by all four parent kinds' ordinary hierarchy materialization (three candidate directions recorded in the new debug doc).

## Task Commits

Each task was committed as a RED/GREEN pair:

1. **Task 1: Floor evaluator scores a sibling by its REAL emitted children (DEFECT 1)**
   - RED — `ae60fe47` (`test`): new envtest confirmed failing at HEAD ("Child count: 0" for a 2-child candidate); inert `SiblingOutReader`/`Deps.SiblingOut` seam added so the test compiles.
   - GREEN — `9d4c833e` (`fix`): `siblingEnvelopeChildEvidence` rewrite, `deriveShadowFloorContext` re-wired, `Deps.SiblingOut` wired in `main.go`, mandatory wiring-completeness row added, dead code (`shadowChildKindForRung`) removed.
2. **Task 2: Winner-carry reporter Job named off the winner sibling's UID (DEFECT 2) + kind full-path coverage**
   - RED — `6bccb4ed` (`test`): `TestEnsureRungWinnerCarried_NoFalsePositiveFromCollidingReporterJob` confirmed failing at HEAD (returned `carryDone` from the stale colliding Job); `WinnerCarryReporterJobNameFor`/`ReporterOptions.WinnerCarrySiblingUID` added inert; the kind full-path spec (`shadow_winner_carry_test.go`) authored and confirmed RED at HEAD live on kind.
   - GREEN — `fbfbe0a2` (`fix`): `WinnerCarrySiblingUID` wired into `BuildReporterJob`'s name derivation; `ensureRungWinnerCarried` uses the new collision-free name at both the existence Get and Create; the pre-existing 57-19 winner-carrier unit tests ((a)/(b)/(c)/(d)) updated to the new naming scheme.

**Deviation-driven commit:** `b967d677` (`docs`): root-cause documentation of the newly-discovered DEFECT 3 (`ChildrenAlreadyMaterialized` false-positive) — see Deviations below.

_Note: no `refactor` commit was needed for either task._

## Files Created/Modified

- `internal/systemloop/experiment_controller.go` - `SiblingOutReader` interface, `Deps.SiblingOut`, `siblingEnvelopeChildEvidence` (replaces `siblingChildEvidence`/`shadowChildKindForRung`), `deriveShadowFloorContext` threads `projectUID`
- `internal/systemloop/experiment_controller_test.go` - `fakeSiblingOutReader`, updated `newTestExperimentDeps`, two new shadow-pair specs (real-count + empty-candidate regression)
- `cmd/manager/main.go` - wires `Deps.SiblingOut` to a fresh `podjob.FilesystemEnvelopeReader{WorkspaceRoot: "/workspaces"}`
- `cmd/manager/wiring_test.go` - new `Experiment.Deps.SiblingOut` required-field row in `TestReconcilerWiringComplete`
- `internal/controller/reporter_jobspec.go` - `WinnerCarryReporterJobNameFor`, `ReporterOptions.WinnerCarrySiblingUID`, `BuildReporterJob`'s name-derivation branch
- `internal/controller/tidepool.go` - `ensureRungWinnerCarried` uses the new collision-free name; dropped the now-dead `reduce.Status.Attempt` read (parameter kept, `//nolint:unparam`-justified for call-site symmetry)
- `internal/controller/tidepool_test.go` - (a)/(b)/(c)/(d) winner-carrier tests updated to assert against `WinnerCarryReporterJobNameFor`
- `internal/controller/winner_carry_collision_test.go` - NEW: DEFECT 2's fake-client regression test
- `test/integration/kind/fixtures_test.go` - NEW `withTidepoolRung` fixture option
- `test/integration/kind/shadow_winner_carry_test.go` - NEW: the deterministic, non-billable kind full-path spec
- `.planning/debug/tidepool-winner-carry-childrenalreadymaterialized-false-positive-57-22.md` - NEW: root-cause diagnosis of the newly-discovered third defect

## Decisions Made

- Read DEFECT 1's fix through the SAME artifact (`out.json`) `ensureRungWinnerCarried`'s reporter already reads for materialization, rather than inventing a parallel evidence channel — evaluator and materializer now structurally agree.
- Named the winner-carry Job off the winner sibling's own UID (option (b) from the DEFECT 2 debug doc) rather than a discriminating label/purpose suffix on the existing name scheme (option (a)) — simpler, and the UID is already unique per dispatch by construction.
- On discovering the third defect live during GREEN verification: did NOT attempt a same-session fix. The plan's own critical-acceptance-notes explicitly instruct stopping and reporting a "sixth defect" rather than papering over it; `ChildrenAlreadyMaterialized` is used by all four parent-kind ordinary-hierarchy completions (Project/Milestone/Phase/Plan), so a safe fix is a genuine design decision (see the debug doc's three candidate directions), not a targeted bug patch.
- Left `test/integration/kind/shadow_winner_carry_test.go`'s assertions as written and genuinely failing (not skipped/pended) — Ginkgo has no established `PIt`/`Skip`-as-known-failure convention in this codebase, and silently skipping would hide the very defect this deterministic coverage exists to surface. `make test-int` therefore reports this one spec as a real, honest FAIL, distinct from and NOT masking DEFECT 1/DEFECT 2 (both independently proven fixed).

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] `ensureRungWinnerCarried`'s `reduce` parameter became a lint-flagged unused parameter after DEFECT 2's fix**
- **Found during:** Task 2 GREEN (`golangci-lint`'s `unparam` check)
- **Issue:** dropping `reduce.Status.Attempt` (no longer needed once the Job name keys on the winner sibling's UID instead of `(parentPlan.UID, attempt)`) left the `reduce *Task` parameter genuinely unused inside the function body
- **Fix:** kept the parameter (removing it would ripple the signature change up through both production call sites — `succeedTidepoolQuorum` and `task_controller.go`'s judge-completion leg — for no behavior change) and added a justified `//nolint:unparam` comment explaining why, mirroring this file's own existing `//nolint:unparam` precedent for `ctrl.Result` return values kept for reconcile-chain call-site symmetry
- **Files modified:** `internal/controller/tidepool.go`
- **Verification:** `golangci-lint run ./internal/controller/...` → 0 issues
- **Committed in:** `fbfbe0a2` (Task 2 GREEN commit)

**2. [Rule 1 - Bug, pre-existing test accuracy] The 57-19 winner-carrier unit tests (a)/(b)/(d) asserted against the OLD reporter Job name**
- **Found during:** Task 2 GREEN, running the full `internal/controller` suite
- **Issue:** `tidepool_test.go`'s existing "(a) HAPPY"/"(b) LOUD FAIL"/"(d) ASYNC JUDGE EXACTLY-ONCE" specs computed the expected reporter Job name via `ReporterJobNameFor(plan.UID, ...)` — the OLD, now-superseded naming scheme — and would silently start asserting against a Job that no longer exists at that name once DEFECT 2's fix landed
- **Fix:** captured each test's winner-sibling `s0` (previously discarded) and switched the expected-name computation to `WinnerCarryReporterJobNameFor(s0.UID)`; test (c)'s absence-check was updated identically for consistency (it always trivially passed either way, but now checks the semantically-correct name)
- **Files modified:** `internal/controller/tidepool_test.go`
- **Verification:** `go test ./internal/controller/...` — 318/318 GREEN (verified twice to rule out an unrelated pre-existing timing flake in a different file)
- **Committed in:** `fbfbe0a2` (Task 2 GREEN commit)

---

**Total deviations:** 2 auto-fixed (both Rule 1 — bug/accuracy fixes directly caused by this plan's own changes)
**Impact on plan:** Both fixes necessary for `make lint`/`go test` correctness. No scope creep beyond the two declared defects.

### A THIRD, previously-masked defect (NOT auto-fixed — Rule 4, architectural, per plan's explicit stop-and-report instruction)

**`reporter.ChildrenAlreadyMaterialized` false-positives on a Rung="plan" winner-carry target Plan**

- **Found during:** Task 2's live kind GREEN-verification run (`shadow_winner_carry_test.go`), AFTER both DEFECT 1 and DEFECT 2 were independently confirmed fixed
- **Issue:** the winner-carry reporter Job now runs under its own collision-free name (proving DEFECT 2's fix is real — the stale colliding Job and the new `tide-reporter-winner-<uid>` Job coexist as two distinct Jobs), but it exits via `ChildrenAlreadyMaterialized`'s idempotency pre-check before ever calling `MaterializeChildCRDs`. That check treats ANY pre-existing Task whose `Spec.PlanRef` matches the target Plan as proof materialization already ran — and for a "plan" rung, the target Plan is BY CONSTRUCTION the same Plan already hosting the tidepool group's own reduce+sibling Tasks. This is structurally universal to the winner-carry "plan" rung, not a fixture artifact, and was invisible until now because DEFECT 2 prevented the real reporter binary from ever running against a live winner-carry dispatch (every prior test either faked the Job terminal directly or never reached a completed winner-carry Job at all).
- **Why not fixed here:** `ChildrenAlreadyMaterialized` is a shared Phase-09 idempotency primitive used by ALL FOUR parent kinds' ordinary hierarchy materialization (Project→Milestone, Milestone→Phase, Phase→Plan, Plan→Task) — not winner-carry-specific code. A safe fix must not regress its original ordinary-hierarchy guarantee (cascade-11's own documented invariant: "at the first materialize the parent has 0 existing children"). Three candidate fix directions are recorded in the debug doc (a distinguishing label on materialized children; comparing the expected child-name SET rather than a bare existence check; skipping the pre-check entirely for the winner-carry path and relying on `MaterializeChildCRDs`'s own per-child idempotent Create). This is a genuine design decision, matching the plan's own explicit "STOP and report ... rather than papering over it" instruction for exactly this class of discovery.
- **Documented in:** `.planning/debug/tidepool-winner-carry-childrenalreadymaterialized-false-positive-57-22.md` (full evidence + candidate fix directions), committed `b967d677`
- **Left as:** `test/integration/kind/shadow_winner_carry_test.go`'s assertions unchanged and genuinely failing — an honest, tracked RED, not hidden behind a skip
- **Practical consequence:** no Rung="plan" tidepool winner has ever successfully carried its decomposition forward end-to-end against a real (non-faked) `tide-reporter` binary in this codebase's history — Plan 57-19's winner-carrier guardrail, built specifically to close the 57-18 false-green, has itself never actually succeeded live. `requirements-completed` therefore lists only `SYS-02`; `MIG-04` remains open pending this defect's own gap-closure plan.

## Issues Encountered

- **Kind cluster lifecycle friction (environmental, not a defect):** the kind test suite's `AfterSuite` unconditionally deletes the `tide-test` cluster unless `KEEP_KIND_CLUSTER=true` is set. Two RED/GREEN verification cycles for the kind spec were each preceded by a full cluster re-provision (CRDs, cert-manager, helm install, ~5 min) plus a full `test-int-kind-prep` image reload (~6-7 min) after the first run auto-deleted the cluster without that flag set. No code impact; purely execution overhead accounted for in the plan's duration.
- **`project_boundary_push_test.go` timing flake:** one `internal/controller` full-suite run showed a single `Eventually` timeout in an unrelated boundary-push spec (last touched Phase 40/41, well before this plan). Reran the full suite (318/318 GREEN) and the isolated spec (GREEN) to confirm it was a transient timing flake, not a regression.
- **`import_resume_test.go` Tier b timing flake during the full `make test-int` gate run:** `Eventually` timed out waiting for `ImportComplete` after ~38 minutes of continuous kind-suite execution (resource contention on the 7.65 GiB Docker VM, consistent with CLAUDE.md's documented constrained-VM flakiness class). `git log` confirms this file was last touched at commit `03f8d8b6` (Phase 40), untouched by any commit in this plan. Reran the spec in isolation (fresh cluster, images reloaded) — PASSED (346s). Confirmed environmental, not a regression.

## make test-int / make lint Gate (per CLAUDE.md protocol — verified before claiming)

- **`make lint`:** clean — `0 issues`.
- **`make test-int`:** `MAKE_EXIT=1` (`make: *** [test-int] Error 1`). `grep -nE '^--- FAIL|^FAIL\s'` on the captured log returns:
  ```
  --- FAIL: TestIntegrationKind (2268.79s)
  FAIL	github.com/jsquirrelz/tide/test/integration/kind	2356.444s
  ```
  This wraps exactly 2 failed Ginkgo specs out of 31: (1) this plan's own new `shadow_winner_carry_test.go` spec — an honest, expected RED proving the newly-discovered third defect (DEFECT 3), NOT DEFECT 1 or DEFECT 2 (both independently confirmed fixed above); (2) `import_resume_test.go`'s "Tier b" spec — confirmed via isolated rerun (PASSED, 346s) and `git log` archaeology (file last touched Phase 40, zero commits from this plan) to be a pre-existing, environmental resource-contention flake, not a regression.
  Layer A (`./test/integration/envtest/...`) and Layer A2 (heavy `./internal/controller/...` envtests) both ran clean within this same `make test-int` invocation.
  **This gate is NOT green**, and this is stated plainly rather than papered over: the plan's own instructions explicitly prioritize surfacing DEFECT 3 over forcing a fabricated green.

## Known Stubs

None — no hardcoded empty values or placeholder UI/data introduced by this plan.

## Threat Flags

None beyond the plan's own pre-declared threat register (T-57-22-01/02/03, all `mitigate`/`accept` per plan, no new surface introduced).

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- DEFECT 1 and DEFECT 2 are fully fixed, independently verified, and safe to build on.
- **NOT ready:** Plan 57-15's next shadow-pair "plan" rung lap will STILL produce a false-green integration of nothing until the newly-discovered `ChildrenAlreadyMaterialized` defect is fixed — a dedicated gap-closure plan is required before any further billable shadow-pair lap on the "plan" rung (and, by the debug doc's analysis, likely before the phase/milestone/project rungs Phase 57.1 plans to reuse this same mechanism for).
- The deterministic kind spec (`shadow_winner_carry_test.go`) is left in place, authored and RED — it will flip GREEN automatically once the follow-up defect is fixed, serving as that plan's own regression proof.

---
*Phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati*
*Completed: 2026-07-29*

## Self-Check: PASSED

All 11 created/modified files listed above confirmed present on disk. All 5 commit hashes (`ae60fe47`, `9d4c833e`, `6bccb4ed`, `fbfbe0a2`, `b967d677`) confirmed present in `git log`.
