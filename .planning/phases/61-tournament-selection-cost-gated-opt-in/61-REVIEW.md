---
phase: 61-tournament-selection-cost-gated-opt-in
reviewed: 2026-08-06T19:45:58Z
depth: standard
files_reviewed: 18
files_reviewed_list:
  - api/v1alpha3/shared_types.go
  - api/v1alpha3/task_types.go
  - api/v1alpha3/zz_generated.deepcopy.go
  - charts/tide-crds/templates/task-crd.yaml
  - config/crd/bases/tideproject.k8s_tasks.yaml
  - internal/controller/task_controller.go
  - internal/controller/tidepool_filter_test.go
  - internal/controller/tidepool_rails_test.go
  - internal/controller/tidepool_rails.go
  - internal/controller/tidepool_winner_carry_rung_test.go
  - internal/controller/tidepool.go
  - internal/controller/tournament_merge_test.go
  - internal/controller/tournament_merge.go
  - internal/controller/tournament_test.go
  - internal/controller/tournament.go
  - internal/dispatch/podjob/backend_test.go
  - internal/dispatch/podjob/backend.go
  - test/integration/kind/testdata/tournament-billable-fixture/namespace.yaml
findings:
  critical: 2
  warning: 2
  info: 2
  total: 6
status: issues_found
---

# Phase 61: Code Review Report (round-3 delta, plans 61-17..61-20)

**Reviewed:** 2026-08-06T19:45:58Z
**Depth:** standard
**Files Reviewed:** 18
**Status:** issues_found

## Summary

Reviewed the round-3 gap-closure diff (`e0f5683a..HEAD`): the aggregate-cap
wedge fix (61-17), reservation-release symmetry + persisted panel usage +
zero-clear metric guard (61-18), durable prompt-staged / winner-carried
markers + terminal-phase merge guards (61-19), and the transport-class
error discrimination + re-entrant bounded plan-verify drive (61-20).

The intended fixes are individually sound and well-tested: charge/release
symmetry across all four round terminals (settlement, failTidepoolGroup,
requireApproval park, finalize) now balances; the marker persistence idiom
(RetryOnConflict + re-Get + compare-and-skip + optimistic lock) is applied
consistently across all three new markers; the CRD schema, deepcopy, and
both CRD YAML copies are in sync (3 new fields present, the removed
`index` field gone from both); the `ErrPanelSeatsUnreadable` /
`ErrPanelSeatsIncomplete` sentinel discrimination is correct at both ends
(double-`%w` wrapping preserves both chains; duplicate-seat and unparseable
envelopes deliberately keep their fail-closed identities and are proven so
by tests).

However, two of the fixes introduce new liveness holes in the failure legs
they reshaped. Both are of the exact class this gap round was hunting
(silent wedges surviving restarts/transient errors), which is why they are
classified Critical/BLOCKER despite narrow trigger windows.

## Critical Issues

### CR-01: promptWriteFailed can never reach the merge seam's bounded retry/exhaustion — persistent prompt-writer failure wedges the round in an infinite park loop

**File:** `internal/controller/tournament_merge.go:673-685` (interaction with `:130-173`)
**Severity:** BLOCKER · **Confidence:** high (mechanism), medium (operational frequency)

**Issue:** The 61-19 leg-2 guard in `retryOrExhaustTournamentMerge` refuses
the whole retry (no iteration bump, no delete, park 10s) whenever the merge
member exists with `Status.Phase != Failed`. But on the `promptWriteFailed`
route the member can **never** be `Failed`:

1. `ensureTournamentMerge` always creates-or-fetches the member first
   (`:130-140`), so the member always exists when the prompt gate runs.
2. The prompt gate only runs for non-terminal members (the 61-19 terminal
   guard at `:162`), so on `promptWriteFailed` the member phase is always
   `""`/`Pending` — a member whose prompt never staged cannot dispatch and
   therefore can never transition to `Failed` (its own reconcile just
   parks via `parkTournamentMergePromptWriteFailed`, which stamps a
   condition but never a phase — `task_controller.go:1015-1036`).

So the `promptWriteFailed → retryOrExhaustTournamentMerge` delete/iteration
leg is now dead code, and with it the exhaustion terminal for the whole
prompt-writer failure class. Pre-fix, a persistently failing writer (bad
reporter image, unbound PVC, RBAC denial) consumed one loop iteration per
lap and escalated at `MaxIterations` (requireApproval park / VerifyHalt —
a human is notified). Post-fix, the only retry mechanism is the failed
writer Job's own 300s TTL-GC → same-name re-Create; a persistent failure
loops forever at 10s cadence, the seam loop budget is never consumed, and
`escalateFilterSeamExhausted` is unreachable. The round wedges with only
per-lap Warning Events, violating the documented bounded-retry contract
("routes a merge-stage crash — a Failed merge Job, **or its prompt-writer
Job failing outright** — through the SAME ResolveLoopPolicy-driven bounded
retry").

The regression test (`TestRetryOrExhaustTournamentMerge_RefusesToDeleteNonFailedMember`)
only covers a `Running` member — the hazard 61-19 targeted — not the
never-dispatched member, which is the *common* case on this route.

**Fix:** Narrow the refusal to members that have (or may have) a live or
completed dispatch. A never-dispatched member is always safe to delete —
there is no billable Job to cascade-kill and no materialized product:

```go
// refuse only when the member may carry a live/completed dispatch;
// a never-dispatched member (prompt never staged, phase ""/Pending)
// is safe to delete — the pre-fix bounded-retry contract must hold
// for a genuinely failing prompt-writer.
neverDispatched := (stale.Status.Phase == "" || stale.Status.Phase == tideprojectv1alpha3.LevelPhasePending) &&
    stale.Status.RoundPromptStagedUID == ""
if getErr == nil && stale.Status.Phase != tideprojectv1alpha3.LevelPhaseFailed && !neverDispatched {
    // ... existing refusal ...
}
```

`RoundPromptStagedUID == ""` is the load-bearing half of the discriminator:
a staged prompt means the member may dispatch between this reconcile and
the delete, so the phase check alone is not sufficient.

### CR-02: zero-clear terminal routing is permanently lost if `routeTournamentZeroClear` fails after the settlement marker lands — round wedges, seam never escalated, "+1" reservation leaks

**File:** `internal/controller/tournament.go:183-222`
**Severity:** BLOCKER · **Confidence:** medium-high

**Issue:** The 61-18 WR-06 fix moved `routeTournamentZeroClear` inside the
`!alreadySettled` block and made the `alreadySettled` re-entry a bare
`shouldHalt` with no requeue (`:218-222`), on the stated assumption that
"the round's terminal outcome (escalate/park) was already decided on the
SAME reconcile that ran the settlement above." That assumption fails
whenever the router does **not** complete after the settled marker stamped:

- `stampTidepoolWinnerSettledUID` succeeds (`:185`), then
  `routeTournamentZeroClear` returns an error — `resolveRungWinnerParent`
  Get failure, `exhaustVerifyLoop` seam patch failure, the LoopStatus
  patch, or the park patch (`tidepool.go:1503-1533`) — or the manager
  crashes in that window.
- The reconcile retries, but `alreadySettled` is now durably true, so
  every subsequent reconcile short-circuits at `:222` and the router is
  **never invoked again**.

Consequences: the seam (host Plan/Phase) never receives its exhaustion
condition or AwaitingApproval park — the hierarchy above waits forever;
the reduce stays Pending with no requeue and no terminal; and the reduce's
own "+1" reservation slot leaks permanently (it is released only inside
the router's terminals — `parkTidepoolFilterAwaitingSeamApproval:1570` /
`failTidepoolGroup:1029` — the settlement block at `:191` releases only
the seat slots). One transient API error converts into a permanent silent
wedge — the same defect class 61-18 WR-02 closed for the panel markers,
reopened one stage later.

`TestDispatchTournamentReduce_ZeroClear_ParkedReEntry_EmitsCompletionOnce`
covers only the happy path (router completed on call 1); the interrupted
router is untested. Note the filter twin
(`handleTidepoolFilterCompletion`, `task_controller.go:4393-4421`) has the
same shape pre-existing since Phase 59 — this diff (commit `d2900048`)
newly introduces it on the tournament path, replacing the pre-fix
unconditional router call that was re-drive-safe (its cost was only a
double-counted metric).

**Fix:** Make the re-entry leg re-drive the terminal routing when no
durable terminal exists, instead of a blind halt. The seam-side re-entry
guard (`escalateFilterSeamExhausted`'s `ConditionWaveOrLevelPaused` check)
already makes re-driving safe; only the completion metric needs its own
first-drive gate:

```go
// Re-entry against an already-settled attempt: re-drive the terminal
// routing unless the round already reached its durable terminal —
// the requireApproval park marker or a terminal reduce phase.
if meta.IsStatusConditionTrue(task.Status.Conditions, tideprojectv1alpha3.ConditionWaveOrLevelPaused) {
    return taskGateResult{shouldHalt: true, result: ctrl.Result{}}, nil
}
return r.routeTournamentZeroClear(ctx, task, project, siblings, usage) // metric emission gated on first drive
```

(Gate `emitTaskMetrics(countCompletion=true)` inside the router on the
same park/terminal-absence check, or on a dedicated once-only marker, so
the WR-06 metric fix is preserved.) Apply the same repair to the filter
twin or record it as a tracked known defect.

## Warnings

### WR-01: plan-verify drive "give-up" is not durable — re-entry after gave-up resets the clock, re-parks another full budget, and clobbers the Missed record

**File:** `internal/controller/tournament_merge.go:366-408`
**Severity:** WARNING · **Confidence:** high

**Issue:** `parkOrGiveUpTournamentPlanSeamVerifyDrive`'s give-up branch
requires `existing.Status == ConditionTrue` (`:368`). After giving up, the
condition is `False/Missed`. If the drive is re-entered — the concrete
path: `planSeamVerifyDriveGaveUp` → `finalizeTidepoolQuorumSucceeded`
fails transiently (`ensureTournamentMerge:237`) → reconcile error → retry
re-runs the whole Succeeded branch → drive → host Plan still unvalidated —
the code falls through to the stamp-True branch, `meta.SetStatusCondition`
sees a False→True status change and **resets `LastTransitionTime`**, and
the round re-parks for up to another full 2-minute budget before giving up
again. Each cycle re-emits both Warning Events (duplicate noise) and
overwrites the durable `ReasonTournamentPlanVerifyDriveMissed` record with
`Waiting` — the "loud, durable miss" the fix promises is neither durable
nor once-only. With a persistently failing finalize this oscillates
indefinitely (2-min park → give up → finalize error → repeat).

**Fix:** Treat a prior Missed record as terminal:

```go
existing := meta.FindStatusCondition(reduce.Status.Conditions, tideprojectv1alpha3.ConditionTournamentPlanVerifyDrivePending)
if existing != nil && existing.Status == metav1.ConditionFalse &&
    existing.Reason == tideprojectv1alpha3.ReasonTournamentPlanVerifyDriveMissed {
    return planSeamVerifyDriveGaveUp, nil // already gave up durably — never restart the clock
}
```

### WR-02: transient member-Get error in `retryOrExhaustTournamentMerge` bypasses the refusal guard and burns a seam loop iteration on partial information

**File:** `internal/controller/tournament_merge.go:674-708`
**Severity:** WARNING · **Confidence:** medium

**Issue:** The refusal guard is `getErr == nil && phase != Failed`; the
delete guard is `getErr == nil`. A transient (non-NotFound) Get error
therefore skips the refusal check AND the delete but still proceeds to
patch `loopStatus.Iteration = iteration + 1`. The member always exists at
this call site (created/fetched by `ensureTournamentMerge` moments
earlier), so a non-NotFound Get error is a transient API failure — yet the
seam's bounded loop budget is consumed without the corresponding member
delete, and (on the promptWriteFailed route) potentially while the member
is live. Repeated transient errors can exhaust the whole budget without a
single real retry lap ever happening. Pre-fix the Get sat after the
iteration patch and only guarded the delete, so this is a behavior change
introduced by reordering, not a faithful preservation.

**Fix:** Return the error on a non-NotFound Get so controller-runtime
retries with the state actually observed:

```go
getErr := r.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: failedMergeName}, &stale)
if getErr != nil && !apierrors.IsNotFound(getErr) {
    return taskGateResult{}, fmt.Errorf("retryOrExhaustTournamentMerge: get merge member %q: %w", failedMergeName, getErr)
}
```

## Info

### IN-01: group-less `role=sibling` Tasks now bypass every budget gate, not just the group rails

**File:** `internal/controller/task_controller.go:943-945`
**Severity:** INFO · **Confidence:** high

The 61-17 early return sends any group-less sibling-labeled Task straight
to `checkReadinessGates`, skipping `tidepoolWaveCapCheck`,
`ensureTidepoolGroupReservation`, **and** (because the sibling branch at
`:856` returns before them) the task-only legacy budget check and the
BUDGET-03 reservation-headroom check at `:864-888`. For the controller-
created merge member this is correct — its slot is the round's "+1"
reservation on the reduce UID. But any *other* group-less Task stamped
`LabelTidepoolRole=sibling` (hand-authored, or a future controller path)
now dispatches with zero budget gating and no reservation at all. The
pre-fix code at least held such Tasks under the empty-group wave-cap
bucket. Consider asserting `isTournamentMergeMemberTask(task)` before the
early return (the prompt gate above already computed the discriminator)
so unknown group-less siblings fall back to the rails instead of the
bypass.

### IN-02: drive-pending park reuses the "awaiting the graft-merge stage to stage its prompt" message

**File:** `internal/controller/tournament_merge.go:234-236, 415-432`
**Severity:** INFO · **Confidence:** high

When the reduce parks on `planSeamVerifyDrivePending`, the merge member is
already Succeeded and its prompt long since staged, but
`parkTournamentMergeStaging` stamps `ConditionReconciling` with "bracket
ranked, awaiting the graft-merge stage to stage its prompt and complete" —
misleading operator signal for a round that is actually waiting on host
Plan validation. The `TournamentPlanVerifyDrivePending` condition on the
same object compensates, but a dedicated message (or a parameterized park
reason) would keep the two states distinguishable at a glance.

---

_Reviewed: 2026-08-06T19:45:58Z_
_Reviewer: Claude (gsd-code-reviewer)_
_Depth: standard_
