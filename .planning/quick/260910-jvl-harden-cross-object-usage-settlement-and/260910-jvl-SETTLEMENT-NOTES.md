# Accounting recovery audit — in progress

This is an active implementation audit, not completed recovery qualification.
The root planner uses an atomic Project patch (F-61). The three child planners
now use the bounded protocol below, committed as `4f7680ea` with required checks
passed. Task executor/verifier migration is implemented in this slice; focused
faults, race checks, required lint/unit-envtest and Helm generation passed.
Higher-level verifier and reduce migration are verified. All production charge
sites now use acknowledgements; receipt and outcome recovery remain open.

## Production call inventory

The original inventory contained 13 additive sites. Three child-planner sites
now call `RollUpPlannerUsage`. Task executor/verifier migration passed required
verification. Higher-level verifiers and all six reduce branches now use
independent financial acknowledgements; no production additive caller remains:

| Family | Source | Current ordering / risk to test |
| --- | --- | --- |
| Milestone, Phase, Plan planners | corresponding controllers | Migrated to one pending Project record and source acknowledgement. Nine handler cases reproduced double charges before the change and pass afterward. |
| Ordinary executor | `TaskReconciler.handleJobCompletion` | Migrated to an executor lane before terminal/verifying status; acknowledgement commits the Task cumulative cost. Failed settlement retains the reservation. |
| Task verifier | `settleVerifierSpend` | Migrated at envelope consumption, before verdict/repair progression and reservation release. Its independent lane includes summed panel usage in the Task cumulative cost. |
| Plan-check verifier | `settlePlanVerifierSpend` | Migrated before verdict processing, child deletion and iteration changes. Independent verifier lane; errors retry before progression. |
| Upper-level verifier | `settleLevelVerifierSpend` | Phase/Milestone use the pending protocol. Project commits tally and its own verifier marker together, without a self-referencing pending record. |
| Tidepool judge | two branches in `handleTidepoolJudgeCompletion` | Migrated to executor acknowledgement, shared with missing-receipt recovery, before winner/terminal writes. |
| Generate/filter | two branches in `handleTidepoolFilterCompletion` | Migrated to aggregate reduce acknowledgement before derived reservation release and outcome bookkeeping. Rung regeneration recovery is F-70. |
| Tournament | two branches in `dispatchTournamentReduce` | Migrated to aggregate reduce acknowledgement from persisted panel usage. Missing usage fails closed; merge executor billing remains separate. |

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

Task migration extends the same single pending slot with a closed
executor/verifier lane and a leaf-cost delta. Each Task has two finite last-Job
markers. The source acknowledgement commits the selected marker and cumulative
Task cost together, so Project recovery needs no surviving envelope to finish
the leaf debit. An omitted lane retains the existing planner interpretation.
Settle at the executor/verifier envelope-consumption boundary before any verdict
or repair transition; the downstream anti-gaming and operator-approval paths
must not invent a second verifier charge. Do not release an executor reservation
on a failed settlement. The separate reduce paths still require migration.
Thirty handler fault cases pass for stale snapshots, failed/lost tally responses
and failed/lost terminal writes, including approval parking and anti-gaming.
Both lanes pass all six helper write boundaries before/after commit, independent
attempts and recovery without the envelope. The real handler handoff test proves
failed settlement stops repair admission and stale completion cannot release the
new reservation. Required Go checks and Helm generation passed. No combined
Kind/Cilium runtime proof was rerun for this slice.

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

The supported source kinds now cover Milestone/Phase/Plan planners and Task
executor/verifier lanes. Extend finite lanes and acknowledgement behavior with
reproducing tests for each remaining family; do not route unrelated dispatches
through a planner marker. Previously ambiguous accounting from the old protocol cannot
be reconstructed from a marker alone. No gateway or memory release gate is
cleared by this design note.

## Additional recovery defects found during Task migration

- Task halt used two status writes: phase first, loop exit/verdict metadata
  second. Losing the first response left a terminal Task without its exit
  reason. Two deterministic handler cases reproduced this. Task now commits
  the policy-selected phase, condition, loop summary and completion time in
  one optimistic patch. The shared policy decision remains common to levels.
- `RederiveReservations` skips every Job with `status.active <= 0`. Its existing
  “terminated” fixture sets no terminal condition at all. This also drops newly
  admitted/queued Jobs and completed Jobs awaiting settlement at restart.
  Confirmed source/test behavior; complete manager restart reproduction and
  correction remain required (F-67).
- An unreadable executor envelope becomes a terminal failure, releases the
  reservation and records no usage. Synthetic verifier envelopes carry zero
  usage too. A readable runtime unknown-cost report has a conservative debit,
  but envelope loss does not use that protocol. Confirmed source behavior;
  missing-envelope conservative settlement and restart provenance need repair
  before qualification (F-68).
- Project-wide VerifyHalt propagation follows the Task terminal patch. Losing
  that Task response prevented the Project halt, and the terminal handler used
  to retry findings publication only. Two more handler regressions reproduced
  the missing Project condition. Terminal reconciliation now retries the halt,
  with a timed requeue on a failed write, and uses the stored completion time
  for the existing operator-resume fence. The tests prove recovery followed by
  a later resume without re-halting. This is eventual cross-object recovery,
  not an atomic Task/Project condition transaction; broader concurrent resume
  and stale-manager fencing remain in combined qualification.


## Task missing-receipt recovery

Task executor and verifier fallback derives unknown usage from the completed
Job's persisted estimate and pinned endpoint profile. Current manager endpoint
configuration and the in-memory reservation map are not recovery authorities.
Malformed persisted estimates/profiles fail closed; a historical legacy Job
with no estimate records explicit unknown/unquantified usage. Missing receipt
cost is a conservative debit, not a reconciled provider bill.

A panel repeats its group estimate on each seat Job. For a wholly unreadable
panel, recovery verifies each expected Job is terminal and debits the maximum
shared estimate or the sum of individual endpoint reserve floors, whichever is
larger. Pod receipt normalization apportions the shared estimate per seat,
rounding up. A partially running cohort remains retryable. API read errors do
not establish missing receipts and must not advance terminal state or release
reservations. The existing bounded settlement handles failed/lost tally writes
and deduplicates retries before terminal completion.

Open recovery boundaries: panel size/profile changes after dispatch need a
pinned cohort contract; the ten-minute Job TTL can erase unconsumed estimates
and receipts; highest-available-attempt Pod selection is not a request bound to
one dispatch and may choose older evidence when the current receipt is absent.
That last case is a source-level risk pending a dedicated regression, not a
new runtime qualification result. Higher-level/reduce fallback and historical
missing estimates remain outside this verified Task slice.

The F-67 audit also found that the manager's recovery Runnable starts alongside
controllers under controller-runtime v0.24.1 and logs failure without closing
admission. Replacing its `status.active` filter alone would leave a recovery /
settlement race. Named endpoint admission's terminal-Job budget exclusion and
the subtree reservation index need the same outstanding-obligation definition.

The partial-panel risk above was reproduced and corrected in the subsequent
Task panel slice. Thirteen new cases failed: a 225-cent/13-token mixed receipt
became 75 cents/zero tokens, or an old seat's 900-cent receipt entered the current
attempt (1,100 total). Task production now reads the uncached completed Job
cohort, lists that Task's verifier Pods in its namespace, and requires the
controlling Job UID/name to match. Old/replaced/unowned Pods cannot vote or bill
the current attempt. Multiple Pods for one Job are ambiguous and retry without
settlement (the shipped Jobs use backoffLimit=0).

Per-seat fallback and named Pod normalization share the same estimate/profile
calculation. Readable usage is decoded independently from the outcome: malformed
outcomes can block verification while their valid cost/tokens remain accounted.
A missing/invalid outcome sets an explicit unavailable-receipt flag; quorum
cannot approve that incomplete evidence set. A valid BLOCKED vote remains valid
dissent governed by the existing reduction policy. Reported known zero remains
zero. Aggregate signed-integer overflow fails before accounting.

All 54 handler cases and ten direct ownership/accounting cases pass focused
checks. The test panel now uses real dominance/quorum configuration; the initial
fixture omitted reduce strategy and could not prove quality routing. The RED
claims above concern observed accounting loss, not a proven prior quorum approval.
Task single executor/verifier reads and tournament/higher-level readers remain
unbound; the new complete-cohort interface is used by Task production panels.
Pinned panel size across manager configuration changes, Job TTL/receipt retention,
F-67 startup admission and combined runtime recovery remain open.


## Startup publication barrier and group snapshots

The manager creates the production reservation store in a recovering state.
Each of the five production Reconcile entrypoints returns a bounded requeue
before fetching or changing resources while recovery is pending. Shared Job
admission checks readiness before MCP preparation, credentials or creation;
HasHeadroom also fails closed. Evaluation/standalone stores retain their
independent ready-by-default construction.

Startup reconstruction uses the uncached API reader and stages a fresh map.
Read failure leaves the old snapshot unchanged and the gate closed; the manager
propagates that failure instead of continuing with an empty store. Success
replaces the map under its lock and then publishes readiness. Shared keys use
the maximum observed estimate rather than depending on Job listing order.
Controllers are stopped at the barrier while reconstruction runs, preventing
completion/recovery interleaving from reinserting a settled reservation.

The existing ReserveGroup claim was false: a single goroutine performing many
sync.Map writes does not prevent other goroutines from reading a prefix. The
RED test observed 4,142 during a 4,096 ↔ 8,192 transition. A plain map protected
by one RWMutex now supplies atomic group updates, reads, release sweeps and
startup replacement. This remains a reservation store; the separate
check/admit/reserve operations are not one monetary transaction.

F-67 is not closed. The current startup filter still excludes status.active=0
Jobs, including newly admitted work and completed Jobs awaiting settlement.
Simply retaining every terminal Job would also restore already charged work.
The shared classifier must use durable source/dispatch acknowledgements and
Project attribution, preserve panel/derived keys, and feed startup, endpoint
admission and subtree readers. The current global TotalReserved used by a
Project cap also couples headroom across Projects (source-level finding; a
dedicated regression is pending). The remaining verifier/reduce migrations are
needed to provide reliable acknowledgement markers for every lane. Historical
missing estimates and receipt retention across Job TTL remain open boundaries.

## Higher-level verifier qualification

Restart classification needs acknowledgements for every charge family. This
migration is therefore a prerequisite to the shared F-67 classifier, not a
replacement for it. Four optional finite verifier markers extend existing
statuses; there is no dispatch history or additional database. The root marker
lives directly on Project status and survives rolling-window resets.

Settlement happens before outcome mutations. Reservation release follows
acknowledgement, matching Task verification: retaining it until a later outcome
patch succeeds can leak an already charged reservation when that patch's
response is lost. An intermediate implementation reproduced this gap in 32
cases; the final handlers release acknowledged usage before outcome processing.
Plan attempt fences reject an old completion after repair advances the attempt.

Confirmed missing verifier receipts use the original terminal Job through the
API reader and the existing pinned-endpoint estimate normalizer. Replaced Jobs,
wrong source/Project labels, nonterminal Jobs and API failures cannot authorize
the fallback. Transport failures remain retryable. Available single receipts
still use the old reader selection and remain an F-68 qualification gap. Absent
legacy estimates remain explicitly unknown; they do not establish free usage.

Higher-level exhaustion still uses separate terminal/loop/halt writes. Charging
now precedes those writes, but their full recovery behavior is not qualified by
this settlement change. Historical attribution and Job/receipt retention remain
open alongside receipt collection, the shared obligation classifier and F-70.

## Reduce transaction and remaining outcome boundaries

Judge Jobs use the executor lane, including missing-receipt recovery, so a late
readable receipt cannot create a second charge through another lane. Aggregated
filter/tournament verifier usage uses `lane=reduce` and the logical dispatch
identity `tide-reduce-<TaskUID>-<attempt>`. Its finite `ReduceRolledUpUID` marker
and Task cumulative cost commit together during acknowledgement. A later merge
executor has a separate executor marker/charge. No history list is added.

All six branches acknowledge before releasing their relevant reservations or
writing winner/routing markers. Winner labels and unscoped failed outcomes are
retryable after uncertain bookkeeping writes. Legacy winner markers do not
prove billing: `ErrLegacyReduceSettlement` holds ambiguous historical attempts
without either guessing a new charge or asserting a free acknowledgement.
A landed tournament panel without persisted usage similarly requires explicit
accounting reconciliation. Do not infer a per-dispatch charge from a Project
aggregate or manually set an acknowledgement to make a gate green.

F-70 is a source-level risk, not runtime-qualified here. Rung filter regeneration
writes the parent iteration before creating the next seed and parking the old
reduce. Re-driving that whole sequence blindly can use the next iteration;
retaining the old winner-marker hold can leave incomplete work. Keep a bounded
routing decision tied to source/target UIDs before progressing the iteration,
then qualify interruption at each write. Existing higher-level halt metadata
and historical Project attribution also remain independent recovery work.

F-68 still covers collectors that can lose usage before these settlement
helpers receive it: filter nil/unreadable outcomes, candidate/panel ownership,
missing receipts, changed panel configuration and retention. The ledger migration
does not prove receipt completeness or reconcile an actual provider bill.

## Filter and tournament receipt completeness — 2026-09-11

Production filter and tournament collectors now read original terminal Jobs
through the uncached completion reader and bind Pods to their controlling Job
UIDs. Job checks include candidate, Project, filter role, fixed dispatch attempt,
seat index and current controlling reduce Task. Every readable seat retains its
usage independently of its outcome. Missing Pods use the original per-Job
estimate as explicitly unknown usage; tournament estimates are individual seat
estimates, unlike ordinary Task panels' shared estimate.

Unavailable outcomes block candidate approval, including quorum. Valid dissent
still follows the configured reduction policy. Failed API reads, missing Jobs,
nonterminal Jobs and ownership ambiguity return no consumable partial results.
Filter collection now propagates retryable errors before settlement and outcome
processing. Combined candidate usage is checked for accounting overflow.

Eight of ten initial production-reader collector cases failed before the fix:
filter missing/malformed outcomes lost known usage, stale Pods could vote and
bill, tournament quorum could approve a missing outcome, and a missing current
Pod prevented collection despite its terminal Job. All 30 final collector cases
pass, including transport errors, mismatched candidate/Project/reduce ownership,
missing/nonterminal Jobs, duplicate Pods, known zero and valid dissent. Existing
filter/tournament/reduce and completed-panel tests pass too. Required lint reports
zero issues; full `make test` exits 0 (controller 107.411s, podjob 24.766s).
Generation made no tracked changes. Lint also required consolidating the existing
ENVELOPE_IN_B64 literals into one constant; its value and behavior are unchanged.

This is collector and unit/envtest evidence, not a manager restart or provider
bill reconciliation. Original Job retention, pinned panel configuration,
unbound single/planner readers, historical attribution, F-67, F-70 and combined
runtime qualification remain open. No Kind cluster, cloud/account operation or
paid inference was used.

## F-67 shared obligation projection — 2026-09-12

Startup reconstruction, named-endpoint admission and Job-derived subtree views
now share one outstanding-obligation classifier. Queued, running, completed and
failed Jobs retain their original estimates until acknowledged. Ordinary panel
seats share the maximum cohort estimate; filter and tournament reservations use
candidate-derived keys. Amounts and original namespace/Project UID scopes publish
under the existing snapshot lock. Production headroom uses that Project scope.
Subtree and CLI views include planner/verifier sources at intermediate rungs.

A missing estimate, ambiguous identity, unavailable original Project/source or
failed authoritative read rejects the entire projection. Explicit zero remains
known zero. Invalid/overflowing live totals cannot open headroom. System-pool
Jobs remain outside production budgeting. Endpoint capacity counts nonterminal
Jobs separately from outstanding financial obligations.

Each original terminal Job retains one acknowledgement bound to Job UID, source
UID, Project UID and dispatch ID. Settlement preserves the preceding proof before
replacing a source marker and the new proof before clearing Project pending state.
Failed or uncertain metadata writes leave settlement pending for retry without
another debit. The source returned by the successful status write supplies the
marker; a stale cache read cannot invalidate that confirmed write. Retained proof
survives source deletion/replacement. Older Jobs without sufficient proof require
reconciliation; aggregate totals and operational winner markers do not prove payment.

Filter/tournament Jobs pin the original reduce dispatch: reduce attempts begin at
zero, while their verifier Jobs use attempt one. Unpinned legacy reduce Jobs are
inferable only at source attempt zero. Repair Jobs can precede the source status
advance; validated later-attempt Jobs remain outstanding during that gap. Older
unacknowledged dispatches still fail closed, and overlapping obligations sharing
a reservation key require reconciliation.

Observed RED cases covered lifecycle omissions, Project coupling, endpoint
oversubscription, shared-panel double counting, lost derived/rung reservations,
historical proof retention, failed reads/writes, stale cache, overflow, reduce
attempt zero and repair-before-status admission. The verification record contains
final check results. This is local Go/unit/envtest evidence; Job retention, remaining
F-68 binding, F-70 outcome recovery and combined runtime qualification remain open.

## F-68 single/planner binding — 2026-09-12

The active goal binds single-executor and all four planner receipt paths to their
original dispatch Jobs. Initial RED reader cases consumed a stale higher-attempt
Pod, accepted duplicate/mismatched ownership, and discarded accounting evidence
when a Pod or outcome was unavailable. The new production reader selects by the
controlling original Job UID, preserves usage independently of outcome decoding,
and uses the original estimate/profile for missing usage. Missing outcomes become
failed outcomes; API/identity ambiguity returns no consumable receipt.

Controller reads now fetch the original Job through CompletionReader and validate
source UID/name/kind, Project UID, attempt, Job UID/name and terminal state before
reading Pods. The synchronous backend and candidate salvage collection also use
the bound path. In-process test/filesystem readers retain their explicit seam.
Five-source identity matrices, seventeen reader cases, all four planner missing-Pod
handlers and the existing Task receipt/write-fault matrix pass focused checks.
Task fixtures needed the owner references and panel-seat metadata that production
Jobs carry. No production identity checks were relaxed for those fixtures.

Additional RED cases exposed a seven-cent planner receipt skipped by the
emission-retry early return, a stale backend Job cache accepting replacement,
and lost deadline classification/time for a missing Pod. Settlement now precedes
emission retry; the manager supplies an uncached backend CompletionReader; missing
receipt synthesis retains original terminal Job deadline metadata. Expanded
API/profile/ownership and overflow checks pass. Required lint reports zero issues;
final full Go/race outcomes and the checkpoint are recorded in VERIFICATION.

Remaining single-verifier binding, Job TTL/cohort-configuration retention, F-70
outcome recovery and combined runtime qualification remain separate work.

## F-68 single-verifier binding — 2026-09-12

All five single-verifier levels now use the original-Job/controlling-Pod reader
before settlement. Missing usage retains original estimates; malformed outcomes
retain readable usage and cannot approve. Identity/API ambiguity retries.
Forty added verifier source cases and the expanded receipt matrix pass, along
with required zero-issue lint, full Go/unit-envtest and focused race checks.
Exact evidence is in VERIFICATION. No generated drift or live operations.

F-68 stays active for pinned cohort configuration, Job/receipt retention and
legacy evidence qualification. Current dispatch Jobs retain a ten-minute TTL;
Task panel completion still consumes current configuration. Preserve receipts
through outcome consumption as well as billing acknowledgement.

## F-68 Task verifier cohort checkpoint — 2026-09-12

Task verifier dispatch now persists original source/Project/attempt, K, resolved
panel seats and reduction policy before Job creation. Authoritative readiness,
retry and completion use that bounded checkpoint. Existing Jobs with no original
checkpoint fail closed instead of adopting current defaults. Two config-removal
RED cases now pass; nine checkpoint fault cases, the 56-case receipt/settlement
matrix, zero-issue lint, full Go/unit-envtest and focused race checks pass. Exact
commands/results are in VERIFICATION.

F-68 remains active for Job/receipt retention through outcome consumption,
shared panel/reduce and legacy metadata completeness, reduce-cohort configuration
qualification and combined restart evidence. No live operations occurred.

## F-68 dispatch receipt retention — 2026-09-12

The shared dispatch Job builder now omits completion TTLs; owning resources
control cleanup. Startup removes legacy non-System dispatch TTLs with uncached
identity checks and optimistic patches before publishing reservations. Failed or
uncertain operations preserve the closed barrier and prior snapshot. A billing
acknowledgement alone never enables receipt expiry. Long-lived sources retain
more Job/Pod history; source deletion still follows ordinary garbage collection.

Three Job-spec RED cases and eight recovery cases pass, as do required lint,
full Go/unit-envtest and focused race checks. Exact evidence is in VERIFICATION.
No generated drift or live operations. Remaining F-68 work: tournament cohort
configuration, shared panel-reader completeness, legacy reconciliation and actual
combined TTL/restart qualification. Already deleted receipts cannot be restored.

## F-68 shared panel completeness — 2026-09-12

Shared panel reads now reject hidden duplicate Pods, malformed controlling
owners, incomplete/inconsistent original Job metadata and unavailable exit codes.
Task cohort reads require exact owner/source/Project/attempt/role/seat identity.
A missing representative Job cannot enable a production label-reader fallback.
Readable usage survives unavailable outcomes; identity/API ambiguity retries.

Seventeen new observed failures are covered by lasting regressions. The expanded
reader/source matrices, existing Task and reduce settlement coverage, required
zero-issue lint, full Go/unit-envtest and focused race checks pass. VERIFICATION
records exact evidence. F-68 remains active for tournament cohort configuration
and final legacy/runtime qualification. No live operations occurred.

## F-68 tournament cohort checkpoint — 2026-09-12

Tournament dispatch/collection now uses a bounded source checkpoint for original
source/Project/attempt, resolved seats, reduction policy and candidate identities
and eligibility. Uncached reads and optimistic writes precede Job creation;
changed membership/identity and legacy Jobs without configuration fail closed.
Already-landed decisions/usage retain their existing recovery path.

A RED handler case charged 7 cents instead of the original cohort's 21; it now
settles all seats. Thirteen checkpoint fault cases, required zero-issue lint,
full Go/unit-envtest and focused race checks pass. Exact evidence and the 64 KiB
metadata bound are in VERIFICATION. F-68 remains active for final legacy audit
and runtime/restart qualification; no cluster or live provider operation occurred.


## Remaining F-68 runtime fault boundaries — 2026-09-12

The first owned runtime lap has passed settled restart and is waiting for the
former TTL. Keep its runner source fixed until cleanup. Subsequent fault modes
belong in the same combined runner; do not create synthetic completion receipts.

1. Hold the deterministic executor inference response after the manager has
   dispatched its real Job and recorded Task Running. The fixture records a
   barrier arrival, uses a finite wait and requires an explicit release. This
   controls timing without replacing SDK model construction or receipt writing.
2. For interrupted settlement, use an owned, namespace-scoped validating
   admission policy that allows the unchanged Task executor acknowledgement but
   rejects adding/changing it. A blanket tasks/status RBAC denial is unsuitable:
   settlement.go performs a conditional no-op source status patch BEFORE the
   Project charge, so RBAC would prevent reaching the intended fault boundary.
   The policy must admit that fence and reject only the later acknowledgement.
   Release inference and observe the real terminal Job, Project pendingUsage,
   and absent Task executor acknowledgement. Stop the manager, preserve a before
   snapshot, remove the owned fault policy, and restart. Require a new Ready Pod
   UID, one eventual acknowledgement, cleared pending usage, six cents/eighty
   tokens after verifier completion and unchanged original dispatch identities.
   A repeated settled restart must not add another charge. This targets the
   actual tally-to-source-ack boundary without fabricating a pending record.
3. For missing executor receipts, stop the manager at the same inference
   barrier, release the actual runtime and wait for Job completion. Save the
   original Job's UID, source/Project/attempt, estimate and endpoint digest;
   delete only its controlling Pod while the manager is stopped. Add a legacy
   TTL to this owned Job and change the manager endpoint default reserve, then
   restart. Require startup TTL removal, an explicit unknown debit from the
   original estimate/profile (not the new default), durable source ack and
   terminal failure without unavailable-outcome approval. Restart again and
   prove the fallback was not charged twice. Check actual outcome reason from
   code/runtime rather than assuming the legacy EnvelopeReadFailed branch:
   the bound reader can return a failed envelope with retained unknown usage.
4. Preserve exact fixture role/count/token expectations separately for success
   and missing-receipt runs; an expected failure cannot pass the happy-path
   tasks_complete checker. Independent Git/MCP result checks still verify work
   actually happened before evidence was removed. Keep absent original Jobs,
   ambiguous Pod ownership, API transport and panel/reduce cases explicit in
   the audit until their matching runtime evidence exists.

All mutations affect only the runner-owned namespace, fault admission policy
and Jobs. Save original Deployment specs privately, remove the owned policy
and restore configuration before recovery,
and keep finally cleanup authoritative. Never clear Project pendingUsage,
set source completion/ack markers, or manufacture an EnvelopeOut as a fixture.
