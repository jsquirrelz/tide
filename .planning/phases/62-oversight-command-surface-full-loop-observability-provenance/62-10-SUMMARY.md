---
phase: 62-oversight-command-surface-full-loop-observability-provenance
plan: 10
subsystem: infra
tags: [kubernetes, controller-runtime, rbac, budget-envelope, oversight, cli]

# Dependency graph
requires:
  - phase: 62-04
    provides: "cull-cascade infrastructure, LabelSupersededByRescope, killSubtreeJobs — the shared subtree-kill/mark primitives"
  - phase: 62-07
    provides: "internal/budget/subtree.go — SubtreeCommittedCents/DescendantTaskUIDs derived-at-read-time spend"
  - phase: 62-08
    provides: "rescope_hold.go — checkRescopeHold, reconcileRescope, the ConditionRescopeHold vocabulary"
  - phase: 62-09
    provides: "cmd/tide/kindname.go — ParseKindName/GetNode D-09 addressing grammar, budgetEnvelopeKinds allow-list"
provides:
  - "checkBudgetExhausted / setBudgetExhaustedIfNeeded — the fourth halt-class member, per-node scoped and sticky (budget_envelope.go)"
  - "checkOversightHolds — the node-scoped sibling of checkDispatchHolds, wired at all four dispatch chokepoints (oversight_holds.go)"
  - "node-scoped `tide resume <kind>/<name>` — lifts a scoped BudgetExhausted park on a Milestone/Phase"
affects: [62-11, 62-13, 62-14]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Per-object sticky halt condition: setter never clears (grep RemoveStatusCondition == 0), only tide resume clears — mirrors billing_halt.go/failure_halt.go, deliberately diverges from budget_blocked.go's bidirectional auto-clear"
    - "Node-scoped resume time-fence stored on the RESOURCE's own annotations (not the Project's), read by the setter before re-stamping"
    - "Parallel hold-chain function (checkOversightHolds) called immediately after the existing project-wide chokepoint (checkDispatchHolds) rather than widening its signature"
    - "Ownership ancestor-chain walk (Task->Plan->Phase->Milestone) via sequential Gets, fail-closed (propagate non-NotFound errors) rather than fail-open"

key-files:
  created:
    - internal/controller/budget_envelope.go
    - internal/controller/budget_envelope_test.go
    - internal/controller/budget_envelope_regression_test.go
    - internal/controller/oversight_holds.go
    - internal/controller/oversight_holds_test.go
  modified:
    - internal/controller/milestone_controller.go
    - internal/controller/phase_controller.go
    - internal/controller/plan_controller.go
    - internal/controller/task_controller.go
    - cmd/tide/resume.go
    - cmd/tide/resume_test.go

key-decisions:
  - "Each level stamps its OWN BudgetExhausted condition (Milestone/Phase only, D-62-10a) — no RBAC widening for cross-level status writes"
  - "checkOversightHolds is a PARALLEL function, not a widened checkDispatchHolds (D-62-10c) — the existing project-wide gate's signature/order/requeue literals are untouched"
  - "Hold order: culled (terminal, no requeue) -> rescope-held -> budget-exhausted (both 30s requeue) — D-62-10d"
  - "Extracted clearBillingHaltIfPresent out of resumeRun (mirroring the existing clearVerifyHaltIfPresent shape) to keep cyclomatic complexity under the gocyclo threshold after adding the new node-scoped discriminator branch"

patterns-established:
  - "A fourth generation of the sticky halt-condition family (BillingHalt -> FailureHalt -> VerifyHalt -> EvalBudgetHalt -> BudgetExhausted) but PER-OBJECT scoped instead of project-wide"
  - "CLI kind/name shape detection as an unambiguous discriminator (a bare resource name can never contain '/') routing between a project-scoped and a node-scoped command path"

requirements-completed: [OVR-01, OVR-02, OVR-03]

# Metrics
duration: ~2h
completed: 2026-08-07
---

# Phase 62 Plan 10: Budget Envelope Enforcement + Node-Scoped Oversight Holds Summary

**Enforces per-node budget envelopes at dispatch time (sticky `ConditionBudgetExhausted`), wires culled/rescope-held/budget-exhausted into a new `checkOversightHolds` chokepoint at all four dispatch sites, and adds a node-scoped `tide resume <kind>/<name>` to lift a scoped park.**

## Performance

- **Duration:** ~2h
- **Tasks:** 3
- **Files modified:** 11 (5 created, 6 modified)

## Accomplishments

- `internal/controller/budget_envelope.go`: `checkBudgetExhausted` (nil-safe reader, Milestone/Phase only) and `setBudgetExhaustedIfNeeded` (one-way sticky setter, strict-less-than boundary matching `ReservationStore.HasHeadroom`, resume time-fence reading the node's own `AnnotationBudgetEnvelopeResumedAt`, fail-closed on a zero or unparseable fence value). Wired into `MilestoneReconciler`/`PhaseReconciler` only — Plan/Task never call it.
- `internal/controller/oversight_holds.go`: `checkOversightHolds` resolves the ownership ancestor chain (Task→Plan→Phase→Milestone, stopping at the node's own level) and evaluates culled → rescope-held → budget-exhausted across the node and every resolved ancestor. Called immediately after the existing project-wide `checkDispatchHolds` at all four dispatch chokepoints (milestone/phase/plan/task reconcilers) — `checkDispatchHolds`'s own signature, order, and requeue literals are unchanged and its pre-existing tests pass unmodified.
- Minimal RBAC: `get;list;watch` on `phases`+`milestones` added to `TaskReconciler`, `milestones` added to `PlanReconciler`. `make manifests`/`make helm-controller` regenerate zero-diff — the aggregated ClusterRole was already saturated for these verbs from other reconcilers' existing markers, confirmed by re-running both generators and diffing.
- `cmd/tide/resume.go`: node-scoped `tide resume <kind>/<name>` (Milestone/Phase only) clears a scoped `BudgetExhausted` and stamps the resume fence via the same clear-then-separately-patch-metadata two-step every other halt-recovery path in this file uses. A `task/...` (or any other disallowed kind) target is refused with a message naming the two valid kinds. The existing project-scoped/`--wave`/`--system`/`--retry-failed` behavior is untouched — `resume_test.go`'s diff is additions only.

## Task Commits

1. **Task 1: Scoped BudgetExhausted — the fourth halt-class member** - `455a00ff` (feat)
2. **Task 2: checkOversightHolds — the node-scoped dispatch gate at all four chokepoints** - `250cb75a` (feat)
3. **Task 3: Node-scoped `tide resume <kind>/<name>`** - `44b53ba7` (feat)

## Files Created/Modified

- `internal/controller/budget_envelope.go` - `checkBudgetExhausted`/`setBudgetExhaustedIfNeeded`, the per-node sticky halt setter
- `internal/controller/budget_envelope_test.go` - behavior coverage (boundary, idempotency, resume fence, span-emission no-panic paths)
- `internal/controller/budget_envelope_regression_test.go` - RED-first: sticky-after-raise, unparseable-annotation fail-closed, zero-observedAt fail-closed
- `internal/controller/oversight_holds.go` - `checkOversightHolds`/`checkCulled`/`resolveOversightAncestorChain`
- `internal/controller/oversight_holds_test.go` - sibling-keeps-flowing, culled-beats-budget, fail-closed ancestor Get, and the full hold-type matrix
- `internal/controller/milestone_controller.go` - calls `setBudgetExhaustedIfNeeded` early in reconcile (4d) and `checkOversightHolds` after `checkDispatchHolds`
- `internal/controller/phase_controller.go` - same two call sites as Milestone
- `internal/controller/plan_controller.go` - `checkOversightHolds` call site + `milestones` RBAC marker
- `internal/controller/task_controller.go` - `checkOversightHolds` call site + `phases`/`milestones` RBAC markers
- `cmd/tide/resume.go` - `resumeNodeScoped`, `maybeResumeNodeScoped` discriminator, `clearBillingHaltIfPresent` extraction (gocyclo)
- `cmd/tide/resume_test.go` - node-scoped resume test coverage (additions only)

## Decisions Made

- **D-62-10a held exactly as planned:** each level stamps its own condition; a dispatching descendant only ever reads ancestor conditions via Gets, never patches them. This kept the RBAC delta to `get;list;watch` only.
- **D-62-10c held exactly as planned:** `checkOversightHolds` is a genuinely parallel function. Verified by an exact-signature grep on `checkDispatchHolds` and by the pre-existing `co_occurring_holds_test.go` suite passing byte-for-byte unmodified.
- **Unplanned but necessary:** extracted `clearBillingHaltIfPresent` out of `resumeRun` (mirroring the file's own `clearVerifyHaltIfPresent` precedent) because adding the new node-scoped discriminator branch pushed `resumeRun` over golangci-lint's `gocyclo` threshold (30). This is a pure refactor — the extracted function's behavior is byte-identical to the prior inline block, and `resume_test.go`'s existing assertions all still pass unmodified.
- **RBAC regeneration was zero-diff:** `phases`/`milestones` `get;list;watch` was already implied by the union of markers other reconcilers carry on those resources (e.g. `CullReconciler` already has `get;list;watch` on all four CR kinds). Both `config/rbac/role.yaml` and `charts/tide/templates/manager-rbac.yaml` were regenerated (per the plan's instruction) and produced no diff — confirmed, not assumed.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Fixed a self-defeating grep assertion in `budget_envelope.go`'s own doc comment**
- **Found during:** Task 1 acceptance-criteria verification
- **Issue:** A doc comment literally contained the string `grep -c 'RemoveStatusCondition' on this file returns 0`, which made the grep match itself and return 1 instead of 0 — the acceptance criterion the comment was trying to document was self-violating.
- **Fix:** Reworded the comment to describe the same guarantee without embedding the literal grep pattern.
- **Files modified:** `internal/controller/budget_envelope.go`
- **Verification:** `grep -c 'RemoveStatusCondition' internal/controller/budget_envelope.go` now returns 0.
- **Committed in:** `455a00ff` (Task 1 commit)

**2. [Rule 3 - Blocking] Extracted `clearBillingHaltIfPresent` to clear a gocyclo threshold breach**
- **Found during:** Task 3, post-implementation lint pass
- **Issue:** Adding the node-scoped discriminator branch to `resumeRun` pushed its cyclomatic complexity to 31/32 (over golangci-lint's `gocyclo` limit of 30), which would fail `make lint`.
- **Fix:** Extracted the existing inline BillingHalt-clearing block (already independently re-fetching `proj` and self-contained) into a standalone `clearBillingHaltIfPresent` function, mirroring the file's own `clearVerifyHaltIfPresent` precedent. No behavior change — `resume_test.go`'s pre-existing BillingHalt-recovery assertions (`TestResumeClearsBillingHalt`, `TestResumeStampsBillingResumedAt`, etc.) all still pass unmodified.
- **Files modified:** `cmd/tide/resume.go`
- **Verification:** `bin/golangci-lint run cmd/tide/...` returns 0 issues; full `cmd/tide` test suite green.
- **Committed in:** `44b53ba7` (Task 3 commit)

---

**Total deviations:** 2 auto-fixed (1 bug, 1 blocking)
**Impact on plan:** Both fixes were required for the plan's own stated acceptance criteria/verification gates to actually pass. No scope creep — no new files or behaviors beyond what the plan specified.

## Issues Encountered

- The sandboxed dev environment did not have the envtest control-plane binaries (`etcd`/`kube-apiserver`) or the `cmd/tide-demo-init` gitignored fixture directory materialized. Ran `make setup-envtest` and `make demo-fixture` (both pre-existing, documented Makefile targets — no code change) to unblock `go build ./...`, `go vet ./...`, and the full envtest-backed `internal/controller` Ginkgo suite. Neither is a code change; both are standard local dev-environment bootstrap steps this repo already documents.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- The three landed seams (`checkBudgetExhausted`/`setBudgetExhaustedIfNeeded`, `checkOversightHolds`, node-scoped `tide resume`) are exactly the interfaces 62-11 (dashboard condition rendering) and 62-13/62-14 (live proof plans) depend on per this plan's own `<interfaces>` block — no further wiring needed before those plans start.
- `internal/controller` full envtest suite (351 specs) green; `cmd/tide` suite green; `go build ./...`/`go vet ./...` clean; `make lint` (full repo) 0 issues; `make verify-no-rbac-wildcards`/`make verify-rbac-marker-discipline` both pass.
- No blockers identified for 62-11/62-13/62-14.

---
*Phase: 62-oversight-command-surface-full-loop-observability-provenance*
*Completed: 2026-08-07*

## Self-Check: PASSED

- FOUND: internal/controller/budget_envelope.go
- FOUND: internal/controller/budget_envelope_test.go
- FOUND: internal/controller/budget_envelope_regression_test.go
- FOUND: internal/controller/oversight_holds.go
- FOUND: internal/controller/oversight_holds_test.go
- FOUND commit: 455a00ff (Task 1)
- FOUND commit: 250cb75a (Task 2)
- FOUND commit: 44b53ba7 (Task 3)
- FOUND commit: 2e70d33f (SUMMARY.md)
- VERIFIED: full `internal/controller` envtest suite (351 specs) green, `cmd/tide` suite green (both confirmed via `go test ./internal/controller/... ./cmd/tide/... -count=1`, exit 0)
- VERIFIED: `go build ./...`, `go vet ./...`, full-repo `golangci-lint run ./...` (0 issues) all clean
- VERIFIED: `make verify-no-rbac-wildcards`, `make verify-rbac-marker-discipline` both pass
