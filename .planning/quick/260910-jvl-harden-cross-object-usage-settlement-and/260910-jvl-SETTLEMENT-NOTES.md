# Accounting recovery audit — in progress

These are source observations and design constraints, not a completed design or
recovery qualification. The root planner's atomic Project patch (F-61) remains
the only dispatch-keyed tally transaction implemented at this checkpoint.

## Production call inventory

`rg -n 'budget.RollUpUsage\(' internal/controller` identifies 13 sites:

| Family | Source | Current ordering / risk to test |
| --- | --- | --- |
| Milestone, Phase, Plan planners | corresponding controllers | Project tally before source completion marker; stale snapshots and uncertain writes can repeat the increment. |
| Ordinary executor | `TaskReconciler.handleJobCompletion` | Task terminal/verifying state and loop cost precede the Project tally; failure is logged and swallowed. The comment promising leaf/Project agreement is stronger than the transaction. |
| Task verifier | `settleVerifierSpend` | Additive rollup failure is swallowed and the reservation released; inspect every verdict/repair caller's status ordering. |
| Plan-check verifier | `settlePlanVerifierSpend` | Same non-fatal rollup/reservation behavior, with multiple callers. |
| Upper-level verifier | `settleLevelVerifierSpend` | Same behavior through shared target callbacks; source includes Project itself. |
| Tidepool judge | two branches in `handleTidepoolJudgeCompletion` | Durable winner-settled marker precedes tally; interruption can lose the charge. |
| Generate/filter | two branches in `handleTidepoolFilterCompletion` | Marker precedes tally; then reservations release and winner/zero-clear routing proceeds. |
| Tournament | two branches in `dispatchTournamentReduce` | Panel evidence is durable, but the settled marker still precedes the Project tally. Routing retry does not itself repair settlement. |

The table identifies observable ordering in source, not confirmed loss in every
runtime family. Add failure injection at the actual handler boundaries before
claiming complete reproduction or repair.

## Bounded transaction candidate

Consider one pending settlement on each Project, committed atomically with the
tally. It identifies the source UID, a finite settlement lane, dispatch identity
and source fence. Any reconciler can help persist its source acknowledgement
before clearing the pending slot. A committed tally with a lost response is
recognizable without another increment. A pending slot is bounded current state,
not an unbounded dispatch/event list on the Project.

This candidate is provisional. The following must hold before implementation
can be called recoverable:

- Use authoritative reads for cross-object decisions. A cached source marker
  can lag after a cleared Project transaction and re-enable the same charge.
- Read/check source UID and Project UID, and guard the Project write by resource
  version. Name reuse cannot charge or mark a replacement object.
- A last-dispatch marker alone cannot reject an old request after a newer
  dispatch advances that marker. Fence the request against the source version
  and current dispatch/attempt; do not retry stale data against a fresh fence.
- Source acknowledgment and loop/terminal progression need a defined order.
  A charge cannot be forgotten because a source became terminal first. The
  source's current-iteration cost and Project cost need retry-safe agreement.
- Caller-side mutations, reporter markers, and other status writes can change
  source resource versions. A helper must return a usable fresh snapshot or
  deliberately requeue, without overwriting unrelated state.
- A failed or uncertain acknowledgment/clear can be helped after restart;
  deletion must retain already accepted charges and never mark a replacement.
- Reservation release occurs only after the relevant durable settlement.
  Prometheus emission cannot share an atomic transaction with Kubernetes;
  document its independent delivery limits rather than claiming equality.
- The rolling-window reset must preserve pending acknowledgments and durable
  dispatch markers. Old-window charges do not become new charges on retry.
- Keep finite lane schemas and bounded payloads; arbitrary patch paths,
  unbounded Project history and another mandatory database are not justified.

If fault-boundary tests cannot establish these properties simply, revise the
candidate before migrating callers. No gateway or memory release gate is cleared
by this design note.
