# Phase 59 — Deferred Items

Items surfaced during plan execution that are out of scope for the plan that
found them (per the SCOPE BOUNDARY rule — only auto-fix issues directly caused
by the current task's own changes). Logged here rather than fixed.

## Plan succession is vacuously true when all owned Tasks are deleted (59-12)

**Found during:** 59-12 Task 2's live billable proof, while manually
recovering leg B's generate-filter round from an executor debugging mistake
(deleting an in-flight `-regen1` recovery Task group before it had a chance to
complete — see `59-12-billable-generate-filter-proof/RESULT.md`'s "Leg B
non-clearing note" for the full account).

**Observation:** After deleting ALL of a Plan's owned Tasks (the generate-filter
round's reduce + 3 siblings, which were at that point the Plan's only children),
the owning Plan (`plan-01-add-wave-function`) spuriously transitioned to
`status.phase=Succeeded` with condition `TasksCompleted: "All owned Tasks
reached Succeeded; Plan complete"` — **despite also carrying a
`Failed`/`VerifyExhausted` condition from the round's own exhaustion, and
despite zero real work having materialized under the Plan.** The succession
check ("all owned Tasks succeeded") is vacuously true over an empty set.

**Why this is out of scope for 59-12:** the trigger — deleting every child Task
of a Plan mid-round — is not an operation any real gate/reconcile path
performs; it only happened because this executor manually deleted CRDs while
live-debugging a stuck reconcile. 59-12's own file boundary (the plan-seam
generate-filter fixture + `cmd/tide-push`) does not touch the shared Plan
succession/"all owned Tasks" logic every parent-kind hierarchy level (Milestone/
Phase/Plan) relies on.

**Recommendation for a future phase:** the succession check that transitions a
level to `Succeeded` on "all owned Tasks succeeded" should probably also
require `len(ownedTasks) > 0` (or otherwise not treat a wholly-empty child set
as trivially complete) — mirroring the discipline already applied elsewhere in
this codebase for vacuous-truth footguns (e.g. `TestVerifyIntegrationCompleteEmptyExpectedListVacuouslyPasses`
already documents accepting vacuous truth as intentional for THAT check; this
one is a candidate for the opposite call, since a Plan reaching `Succeeded`
with zero owned Tasks contradicts its own sibling `Failed` condition on the
SAME object). Not urgent — no normal operator action reaches this state.
