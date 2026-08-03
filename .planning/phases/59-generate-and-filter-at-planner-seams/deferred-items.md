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

**STATUS: FIXED — gap plan 59-13 (commits `56f0fae1` RED / `80570e61` GREEN),
CONFIRMED LIVE.** `exhaustFilterHardFail` + the shared `escalateFilterSeamExhausted`
helper now route a hard-failed round (regen OR original) through the seam's
existing `onExhaustion` path — `VerifyHalted`/`ExitEscalated`, or
`AwaitingApproval` under `requireApproval` — never a silent park. Live
re-confirmation in 59-12's own RESULT.md "LEG B lap 3" section: a genuinely
fresh round (`gf-legb7-project`) hard-failed 0/3 and reached
`Plan.status.phase=VerifyHalted` / `reason=VerifyExhausted` within ~12 seconds,
with a clear operator-visible message — never the multi-hour silent stall the
pre-fix `plan-01-legb6-wave-function` round exhibited. Closed.

## Real product defect, CONFIRMED STILL OPEN post-59-13: a manager-triggered generate-filter round still cannot write its own PVC prompt file (root cause #1)

**Found during:** 59-12 lap 2+ (root-caused); re-confirmed independently in
lap 3 against gap plan 59-13's own shipped fix, per the operator's own
directive to verify rather than assume.

**Status: 59-13 did NOT close this gap, by its own authors' explicit
disclosure** (its SUMMARY's own "Architectural note — NOT self-fixed"
section), now independently re-confirmed live rather than merely trusted.
`internal/controller/hosting_chain.go`'s `triggerGenerateFilterRound` still
unconditionally stamps `PromptPath: "generate-filter/<round>/prompt.md"` on
every round's seed Task (line 345). 59-13 added a real, unit-proven inline
content channel (`GenerateFilterRequest.Prompt` / seam `SharedContext`,
threaded into the seed's own `SharedContext`) and a real write mechanism
(`internal/reporter.ExpandTidepool`'s new `WithPromptWriter` option) — but the
write mechanism is wired ONLY into `cmd/tide-reporter/main.go`, a binary that
never runs for a round's own trigger/expansion (`triggerGenerateFilterRound`
and `expandConfigDeclaredTidepool` both run entirely inside the Manager, zero
PVC access, neither calls `ExpandTidepool` with a prompt writer). Confirmed
live on a fresh, create-only lap (`gf-legb7-project`): the candidate pod's
`readPromptArtifact` call fails identically to before ("no such file or
directory"), before the template's `SharedContext` fallback is ever reached.

**Net effect, unchanged from lap 2+'s original finding:** winner-only
materialization cannot be observed live for either leg under the
currently-shipped code without an external, race-prone PVC-seeding workaround
— which 59-13 deliberately removed from this fixture (`seed-prompt-job.yaml`
deleted) precisely because it was racy, and reintroducing it live would just
reintroduce the same unsolved race.

**Recommended fix shape (59-13's own SUMMARY recommendation, confirmed
necessary by this re-verification):** dispatch a small in-namespace Job at
round-trigger time (reusing `BuildReporterJob`/`ReporterOptions`) that writes
the prompt file via the now-existing `ExpandTidepool`/`WithPromptWriter`
machinery, gating sibling creation on that Job's completion — mirroring the
shape `ensureRungWinnerCarried` already uses for winner materialization. This
is a genuine new Job-dispatch/park state machine (Rule 4 — new infrastructure,
touches the round-trigger path shared by all four rung levels), not
absorbable into 59-12's own file boundary. Routed to the operator via a
`## CHECKPOINT REACHED` return from 59-12.

**STATUS: FIXED — gap plan 59-14 (commits `c6a78a7d` RED / `58639b44` GREEN /
`4365eb79` RED / `2cfb4c30` feat / `cc3b4c4f` fix), CONFIRMED LIVE.** Sibling
creation at the single materialization funnel (`expandConfigDeclaredTidepool`)
now gates on an in-namespace `tide-reporter --write-round-prompt` Job
(`RoundPromptWriterJobNameFor`, keyed on the round seed Task's own UID)
completing first, covering all three round-trigger shapes. Live re-confirmation
in 59-12's own RESULT.md "LEG A/B lap 4" section: two genuinely fresh rounds
(`gf-legb8-project`, `gf-lega3-project`) both show the sibling Tasks created
~7 seconds after the seed Task (a timestamp-gap consistent with the writer Job
running to completion in between — the Job object itself is since
garbage-collected and not directly re-queryable, noted transparently). On
`gf-lega3-project` this closed with a full, clean, first-attempt, zero-
intervention winner-only materialization + salvage + prune — the definitive
proof of the complete fix stack (T-59-12-BUG1 + 59-13 + 59-14) working
end-to-end. On `gf-legb8-project` the same gate correctly failed the round
closed (0/3) because the written prompt was empty (see the recurring finding
below) — proving the writer-gate mechanism itself is correct even when its
upstream input is bad. Closed.

## Minor finding: a real phase-planner does not reliably follow an instruction outside its compiled template's own documented contract

**Found during:** 59-12 lap 3, `gf-legb7-project`.

**Observation:** the fixture's outcome prompt instructed the real
phase-planner to (a) set `generateFilter: {"n":3}` on its emitted Plan child
— a field `phase_planner.tmpl`'s own compiled `{{if .GenerateFilterN}}` block
documents and injects a ceiling for — and (b) ALSO set that same Plan child's
top-level `sharedContext` field verbatim to a specific string — a field with
NO template-level contract, purely an ad-hoc instruction in this fixture's own
outcome prompt. The phase-planner reliably did (a) (confirmed on NINE
independent live dispatches across this whole plan, through lap 4's
`gf-legb8-project`) but did NOT do (b) (`plan-01-legb7-wave-function.spec.sharedContext`
was empty in lap 3; `plan-01-legb8-wave-function.spec.sharedContext` was
AGAIN empty in lap 4 — the same gap reproduced a third time, now against the
59-14 writer-gate, which correctly fails the round closed on the resulting
empty prompt rather than silently proceeding).

**Why not fixed/investigated further here:** moot to the round's own
functional outcome in this instance (root cause #1 above blocks the read
regardless of whether `sharedContext` is populated), and is fixture
prompt-engineering scope (a stronger/more template-native instruction
shape), not a code defect. Worth keeping in mind for any FUTURE fixture or
production feature that depends on a real planner setting an
outside-the-template field reliably: prefer routing such content through a
field the compiled template already documents and enforces (mirroring how
(a) above worked reliably) over an ad-hoc prompt instruction for a field the
template contract is silent on.
