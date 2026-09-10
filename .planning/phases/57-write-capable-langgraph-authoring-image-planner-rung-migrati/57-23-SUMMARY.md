---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 23
subsystem: agentic-dispatch
tags: [tidepool, winner-carry, reporter, idempotency, gap-closure]
requires:
  - phase: 57 (plans 57-19, 57-22)
    provides: "the winner-carry materialization leg (57-19) + the WinnerCarrySiblingUID seam and the RED shadow_winner_carry_test.go (57-22 DEFECT 3)"
provides:
  - "cmd/tide-reporter --winner-carry flag: skips the step-7 ChildrenAlreadyMaterialized pre-check for a winner-carry dispatch only, relying on MaterializeChildCRDs's per-child Create+AlreadyExists idempotency"
  - "BuildReporterJob emits --winner-carry under the same opts.WinnerCarrySiblingUID != \"\" predicate as the 57-22 Job-name branch"
  - "A Rung=\"plan\" tidepool winner's real decomposition now materializes under the target Plan even though that Plan already hosts the tidepool's own reduce+sibling Tasks (DEFECT 3 closed)"
affects:
  - "plan 57-15 (the live billable plan-rung promotion proof) — the winner-carry path is now proven end-to-end against the REAL tide-reporter binary; final lap unblocked"
tech-stack:
  added: []
  patterns:
    - "A shared idempotency primitive (Phase-09 ChildrenAlreadyMaterialized, correct only when the parent's first materialization has 0 pre-existing children) gets a per-call opt-out for the one caller (winner-carry) whose target legitimately already has unrelated children — keyed on a flag set at exactly one call site, so the ordinary-hierarchy guarantee is structurally preserved."
key-files:
  created: []
  modified:
    - cmd/tide-reporter/main.go
    - cmd/tide-reporter/main_test.go
    - internal/controller/reporter_jobspec.go
    - internal/controller/reporter_jobspec_test.go
key-decisions:
  - "Option (c) from the debug doc: skip the ChildrenAlreadyMaterialized pre-check on the winner-carry path rather than making it schema-aware (option b) or adding a sibling-owned label (option a). MaterializeChildCRDs's own per-child Create+AlreadyExists idempotency (materialize.go:335-341) is genuinely retry-safe on its own, so the higher-level pre-check adds nothing for this path — and skipping it is the smallest change that can't regress cascade-11."
  - "HARD CONSTRAINT preserved: the skip keys strictly on --winner-carry, emitted only when opts.WinnerCarrySiblingUID != \"\", set at exactly one call site (ensureRungWinnerCarried). Every ordinary Project/Milestone/Phase/Plan planner dispatch leaves it off → the pre-check stays in force. Pinned by a flag-off idempotent-skip guard test."
requirements-completed: [MIG-04, SYS-02]
completed: "2026-07-29"
---

# Phase 57 Plan 23: Winner-Carry Idempotency Pre-Check Skip (DEFECT 3)

**A `Rung="plan"` tidepool winner's real decomposition now materializes under the target Plan even though that Plan already hosts the tidepool's own reduce+sibling Tasks — by skipping the Phase-09 `ChildrenAlreadyMaterialized` pre-check on the winner-carry path (only) and relying on `MaterializeChildCRDs`'s own per-child `AlreadyExists` idempotency.**

## Accomplishments

- **Closed DEFECT 3** (the 6th defect of the phase's shadow-pair cascade): `ChildrenAlreadyMaterialized`'s `*Plan` case returned true on the first Task with matching `Spec.PlanRef`, which for a winner-carry target Plan (always already hosting the tidepool's own siblings) was vacuously true — so the reporter idempotent-skipped and the winner's decomposition never materialized (a false `carryDone`, same shape as DEFECT 2, different mechanism).
- **`--winner-carry` reporter flag** (`cmd/tide-reporter/main.go`, mirroring `--require-children`): step 7 skips `ChildrenAlreadyMaterialized` when set; the log records that it relies on per-child idempotency.
- **`BuildReporterJob` emits `--winner-carry`** under the same `opts.WinnerCarrySiblingUID != ""` predicate the 57-22 Job-name branch uses, so the distinct Job name and the skip signal can never disagree. No controller-logic change (`ensureRungWinnerCarried` already sets the field).
- **Ordinary hierarchy idempotency (cascade-11) preserved** — the skip keys strictly on the flag, set at exactly one call site; pinned by a flag-off idempotent-skip guard test.

## Task Commits

1. **Reporter consumes `--winner-carry`, skips step-7 pre-check on that path only** — `bae0348b` (fix)
2. **`BuildReporterJob` emits `--winner-carry` from the existing `WinnerCarrySiblingUID` seam** — `0f8d50d8` (fix)

## Verification

- **The load-bearing proof — 57-22's `test/integration/kind/shadow_winner_carry_test.go` (kind, REAL `tide-reporter` binary) now PASSES** (`make test-int` Layer B, `shadow_winner_carry_test.go:142`): *"winner-carry survived a colliding reporter Job name — winner's child materialized under the Plan, reduce converged Succeeded."* This is the first time in the codebase's history that 57-19's winner-carrier leg has succeeded end-to-end against a real reporter.
- Layer A envtest: `Ran 56 of 56 Specs … SUCCESS!`.
- `make test-int` MAKE_EXIT is non-zero on exactly ONE spec: `import_resume_test.go:355` (Tier b) — the known pre-existing `ImportComplete` resource-contention flake, owned by `ImportReconciler`/`ProjectController`, structurally untouched by this plan's diff (which edits only `cmd/tide-reporter/` + `internal/controller/reporter_jobspec.go`). Same dismissal git-archaeologied in 57-21 and 57-22.
- `make lint` clean.

## Next Phase Readiness

- **57-15 (the live billable plan-rung promotion proof) is unblocked.** All six defects the live laps + deterministic coverage surfaced (false-green, emission crash, dispatch race, floor-evidence, reporter collision, winner-carry idempotency) are now fixed, and the whole reduce→winner-carry→floor-eval path is covered by deterministic (non-billable) tests. The final billable lap (57-15 lap 4) should reach a real floor verdict with the winner's children materializing end-to-end.

---
*Phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati*
*Completed: 2026-07-29*

## Self-Check: PASSED

The winner-carrier kind spec passed against the real reporter binary; the two fix commits are on `main`; the sole `make test-int` failure is the pre-existing, diff-untouched `import_resume` flake.
