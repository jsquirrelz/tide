# Accounting recovery audit — in progress

This is an active implementation audit, not completed recovery qualification.
The root planner uses an atomic Project patch (F-61). The three child planners
now use the bounded protocol below, committed as `4f7680ea` with required checks passed. Executor, verifier
and reduce migration remains outstanding.

## Production call inventory

The original inventory contained 13 additive sites. Three child-planner sites
now call `RollUpPlannerUsage`; ten additive sites remain:

| Family | Source | Current ordering / risk to test |
| --- | --- | --- |
| Milestone, Phase, Plan planners | corresponding controllers | Migrated to one pending Project record and source acknowledgement. Nine handler cases reproduced double charges before the change and pass afterward. |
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

## Child-planner transaction

One `status.budget.pendingUsage` record is committed atomically with the Project
tally. It records source kind/name/UID, the deterministic attempt Job name and
the previous source marker. Source acknowledgement precedes clearing this slot.
The three existing planner markers remain the durable deduplication state;
there is no growing dispatch list on the Project.

Normal completion can use the cached controller client because it validates
the source with a conditional no-op status patch BEFORE the Project increment.
The Project resource-version guard spans this source check. A source change
after the check either belongs to a competing transaction that changes the
Project version, or causes a later marker/attempt fence to reject stale work.
The real API-server regression proves an old source version fails this write.
The helper also rejects a changed incoming source spec before starting a new
charge, and rejects an earlier Plan attempt after its iteration advances.
Unrelated status bookkeeping may advance resource version without invalidating
the request; comparing the entire incoming version initially caused unnecessary
retries in 44 existing tests. Spec/attempt checks preserve the relevant fence,
and the conditional write still validates the freshly read resource version.

Before returning an already acknowledged source, validate the Project snapshot
with a conditional no-op patch too. Otherwise a fresh source acknowledgement
can pair with an older cached zero tally and make the caller's cap input wrong.
A deterministic regression reproduced that return-state bug during review; the
final Project read-validation fence closes it.

Cached absence or a mismatched source UID cannot clear a pending record. Only
Project recovery, wired to `mgr.GetAPIReader()`, can confirm deletion/replacement
and clear the already charged transaction without acknowledging a replacement.
The Project watch admits pending-settlement updates even when generation and
annotations do not change. Recovery runs before ordinary Project progression.
Deleting the whole Project still deletes its status; this is not an external
financial ledger or a promise of billing-history retention after deletion.

Every source acknowledgement and Project clear uses an optimistic patch.
Interrupted writes at six boundaries (before commit and after commit with a
lost response), stale cached markers, cached absence, source deletion/recreation,
earlier attempts, concurrent duplicate/distinct completions and window resets
have focused tests. Real envtest covers the stale conditional write and deleted
source recovery through Project reconciliation. Required Go lint/unit-envtest,
focused race checks and chart reproducibility passed. Combined runtime
qualification still must be recorded before any broader claim.

## Remaining design and migration constraints

- Retain authoritative validation for cross-object decisions. A cached marker
  can lag after a cleared Project transaction; a Get plus a Project-only lock
  is insufficient. Removing the source conditional write requires an explicit
  equivalent authoritative-read/transaction proof.
- Read/check source UID and Project UID, and guard the Project write by resource
  version. Name reuse cannot charge or mark a replacement object.
- Investigate historical Project attribution when parent references change or
  an ancestor is deleted/recreated. The current resolvers follow names and the
  reference fields have no immutable marker; spec comparison covers a source
  edit during settlement, not all earlier ownership changes. This is an open
  source-level risk, not a reproduced cross-Project charge in this slice.
- A last-dispatch marker alone cannot reject an old request after a newer
  dispatch advances that marker. Fence the request against the source version
  and current dispatch/attempt; do not retry stale data against a fresh fence.
- Executor/verifier/reduce acknowledgement and loop/terminal progression need a defined order.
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

The initial source kinds are deliberately limited to Milestone/Phase/Plan
planners. Extend finite lanes and acknowledgement behavior with reproducing
tests for each remaining family; do not route unrelated dispatches through a
planner marker. Previously ambiguous accounting from the old protocol cannot
be reconstructed from a marker alone. No gateway or memory release gate is
cleared by this design note.
