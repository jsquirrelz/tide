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

## Operability finding: a 0/N-instant-failed generate-filter round is unretryable without manual Task deletion (59-12)

**Found during:** 59-12 Task 2's live billable proof, leg B lap 2+, while
root-causing a 100%-reproducible "prompt not found" failure across six fresh
Project attempts (`gf-legb3` through `gf-legb6-project`).

**Root cause:** `internal/controller/plan_controller.go`'s
`reconcilePlannerDispatch` calls `triggerGenerateFilterRound` with NO
`ValidationState` gate (confirmed by reading the full function, lines 248–447)
— the round fires on the Plan's very first reconcile after creation, whether
the Plan is hand-applied (config-declared leg) or reporter-materialized
(planner-emitted leg). `generateFilterRoundName` is deterministic on the
target's UID, which is unknowable before creation — so there is structurally
NO window for any external actor (a fixture's seed job, a real operator, a
future automation) to stage the round's `promptPath` artifact before the round
fires. Confirmed via exact timestamps: a Plan created at `19:10:33Z` had its
round's seed Task AND first sibling created in the SAME instant (`19:10:33Z`);
the fixture's own seed-prompt Job didn't even start until `19:10:55Z`.

Once the round's siblings fail (0/N succeeded, `failTidepoolGroup`'s "below
reduce.minSuccess" terminal — necessarily true the very first time, since no
prompt could have been seeded yet), `triggerGenerateFilterRound`'s own
idempotency check (`Get` by the deterministic round name, `hosting_chain.go`)
means the SAME round name can NEVER be recreated automatically — the round is
permanently stuck in a terminal `Failed` state with a valid prompt sitting
right next to it, unreachable without an operator manually deleting the 4 Task
objects (reduce + N siblings) so `triggerGenerateFilterRound` can recreate them
fresh against the (by-then-seeded) prompt.

**Why this is out of scope for 59-12 to fix directly:** the fixture's OWN
documented apply-order (seed prompt after resolving the target's UID) is what's
racy — not the controller's round-trigger design, which is correct and
production-safe (a real generateFilter request SHOULD fire immediately, not
wait for an external prompt-staging step that production has no equivalent of
— production Tasks materialized by a real planner carry their prompt content
inline via `children/*.json`'s `prompt` field, never a PVC-staged file; ONLY
this specific 59-11/59-12 zero-spend/billable-proof fixture family needs the
PVC-staged-file workaround at all, per `hosting_chain.go`'s own documented
placeholder comment).

**Recommendation for a future phase:** if a future fixture or tooling needs to
seed a generate-filter round's prompt reliably, it needs either (a) a
pre-creation reservation of the round's identity (not currently possible — UIDs
are server-assigned), or (b) an explicit HOLD mechanism on `triggerGenerateFilterRound`
analogous to `ValidationState`, gating the round's dispatch (not its creation)
until an external signal arrives — a real controller-API change, not a fixture
fix. Not urgent for production use (real planner-emitted requests never need
external prompt staging); relevant only to this billable-proof fixture family
and to operator recoverability of a hard-failed round in general (see the
related, more severe finding below).

## Real product defect: D-07 regeneration has no escalation path when the regen round itself hard-fails (59-12)

**Found during:** 59-12 Task 2's live billable proof, leg B lap 2+, on
`gf-legb6-project`'s round (`plan-01-legb6-wave-function`) — full evidence and
code citations in `59-12-billable-generate-filter-proof/RESULT.md`'s "Root
cause #2" section.

**Summary:** when a generate-and-filter round's real N=3 candidates all
dispatch and all receive real `BLOCKED` verdicts (zero floor-clearers), D-07's
`routeFilterZeroClear` correctly triggers ONE bounded regeneration round
(`internal/controller/tidepool.go`). If that regeneration round ITSELF
hard-fails (0/N succeeded via `failTidepoolGroup`, as opposed to
succeeding-but-zero-floor-clearers again), **the failure is recorded only on
the regen round's own orphaned Task object** — `failTidepoolGroup` never
touches the seam (Plan/Phase/Milestone/Project). The ORIGINAL round's reduce is
already permanently short-circuited by its own once-only
`TidepoolWinnerSettledUID` settlement guard (stamped when the regen was first
triggered), so it never re-evaluates and never notices the regen's fate. Net
effect: the entire round — and the owning seam — parks forever with no
terminal state and no operator-visible escalation.

**This is a real, live-discovered defect, not a test-harness artifact** — it
would occur in production identically if a regen round ever hard-failed for
ANY reason (transient infra failure, a mid-regen budget cap, a provider
outage affecting just the regen's 3 candidates), independent of the
prompt-seeding race documented above. In THIS proof it was triggered by that
same race (the regen round's own prompt was, by the same structural argument,
impossible to pre-seed), but the CONSEQUENCE — permanent silent stall — is
the actual defect and is orthogonal to what triggered it.

**Not fixed in this plan** — Rule 4 territory (an architectural decision:
should `failTidepoolGroup` on a Rung-tagged regen round patch the seam's own
`LoopStatus` to a terminal state? should `routeFilterZeroClear`'s regen
dispatch register a re-evaluation trigger instead of fire-and-forget? either
touches shared D-07 machinery across all four rung levels). Routed to the
operator via a `## CHECKPOINT REACHED` return from 59-12 rather than
force-fixed or worked around live.
