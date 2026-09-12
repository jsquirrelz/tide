---
id: 260910-jvl
status: complete
production_gate: BLOCKED
---

# Accounting recovery — active checkpoint

F-66 is fixed in `e1a8aa4f`. A stale rolling-window reset could erase a charge
already recorded in the new window. A failed reset also zeroed the caller's
in-memory tally and the controller continued evaluating its cap. Deterministic
tests reproduced both behaviors before the correction.

The reset now re-reads persisted state on each optimistic retry, checks Project
UID, and only refreshes the caller's budget after a successful no-op/read or
confirmed write. Failed/uncertain resets return an error from the controller
gate. Completion markers and the cumulative unknown-cost diagnostic survive
window expiration. Focused tests, `make lint-fix` and `make test` passed.

F-63's child-planner correction is committed as `4f7680ea`. Nine handler cases
reproduced a ten-cent dispatch charged twice across Milestone/Phase/Plan. They
now commit the Project tally with one bounded pending record, acknowledge the
source and clear the record. Conditional API writes validate cached source and
Project snapshots. Project reconciliation uses an API reader for deleted-source
recovery, and a pending-record watch triggers recovery without a spec change.

Tests pass for all six write boundaries before/after commit, stale source and
Project cache reads, source deletion/replacement, prior attempts, spec changes,
concurrent duplicate/distinct completions and rolling-window reset. Go's race
detector, the real API fencing/deletion cases, the three existing child-planner
envtest cases, required lint and the full Go unit/envtest tier passed. API types,
CRDs, deepcopy and Helm CRD output are synchronized; the chart reproducibility
hook passed.

Task executor/verifier settlement is committed as `31c15669`. Both use independent
finite markers and the same bounded Project pending slot. Source acknowledgement
commits the Task cumulative cost, including verifier spend, before terminal state
or repair admission. Failed settlement retains its reservation. Thirty actual
handler fault cases cover stale snapshots, failed/lost tally writes and
failed/lost terminal writes across success, failure, anti-gaming, verifier
approval, blocking and approval parking. A real handler handoff test proves
unsettled verification cannot admit a repair and stale completions cannot clear
a newer reservation.

Task halt phase, condition, loop summary and completion time now share an
optimistic patch. Two regressions reproduced a lost-response terminal without
its loop exit, and two more reproduced missing Project halt propagation.
Terminal reconciliation now recovers the Project halt and respects a subsequent
operator resume through the existing time fence. Prometheus delivery remains
independent of Kubernetes accounting.

Both Task lanes pass all six helper write boundaries before/after commit,
recovery without an envelope, independent attempts and stale leaf-cache rejection.
The focused planner/Task settlement race run passed. `make lint-fix` reported
zero issues; `make test` passed the full required unit/envtest tier (controller
86.431s); `make helm` and the commit's chart reproducibility hook passed. Chart
values were unchanged. The first full run exposed a new fixture that authored
OnExhaustion without GateCommand; it was corrected to use a real contract,
and focused plus full checks passed afterward.

At that checkpoint, eight additive rollup sites remained. Higher-level verifiers
were subsequently migrated; the final reduce migration is recorded below.
At that earlier checkpoint, startup reservation recovery (F-67) excluded queued
and completed-but-unsettled Jobs and did not block controllers. The subsequent
startup barrier fixes the dispatch race; obligation classification remains open.
Task missing-receipt settlement (F-68) was committed in `16d4b2a7` with 36 focused
handler cases. The original 24 absent-Pod/fault cases reproduced zero-cost
terminal escape or panels stuck waiting for deleted receipts; three additional
legacy cases reproduced omitted usage becoming known zero. Fallback now uses
the completed Job estimate and pinned endpoint, records one unknown dispatch
and Task cost through the bounded protocol, and retries API read failures.
An uncached Job reader fences source identity, prior attempts, replacement and
nonterminal Jobs; all six cases pass. Panel fallback apportions the group
estimate per seat. Missing legacy estimates
are explicitly unquantified, never known free. The final `make lint-fix` and `make test` passed (controller 76.902s);
no API/generated output changed. Broader F-68 recovery remains open.
See
[settlement notes](260910-jvl-SETTLEMENT-NOTES.md), including an unconfirmed
attribution risk when mutable ancestor references change after dispatch.
The bounded protocol does not reconstruct ambiguous historical billing.

The subsequent Task panel slice adds Job-bound receipt selection and preserves
known seat usage when other receipts are absent or invalid. All 54 handler cases
and ten ownership/overflow cases pass focused checks. Thirteen new RED cases
reproduced lost known usage or an old seat's 900-cent charge entering the current
attempt. Usage survives malformed outcomes; unavailable outcome receipts cannot
win a quorum. Final `make lint-fix` reported zero issues and `make test` passed
the required unit/envtest tier (controller 86.398s). No API or generated output
changed; combined runtime recovery remains unqualified.
This changes Task production panels; single/tournament/higher-level readers,
panel configuration changes, receipt retention and startup recovery remain open.

The next slice adds a startup publication barrier to all five production
controllers and shared Job admission. Recovery uses the uncached reader; read
failure keeps the gate closed and propagates to manager startup. Publication
replaces one locked snapshot before releasing work. Five controller cases,
two admission cases, blocked/failed-read recovery and reservation race checks
pass focused verification. F-69 also reproduced partially visible ReserveGroup
updates; a single locked map now supplies atomic group/read/release snapshots.
The reservation race run passed (2.938s); final `make lint-fix` reported zero
issues and `make test` passed the full required unit/envtest tier (controller
88.168s). No API/generated output changed; no Kind or cloud resources were used.

The F-67 eligibility and identity work remains open: the current active-Job
filter is still insufficient, and startup, endpoint admission and subtree
views need a common outstanding-obligation classifier. Reintroducing every
terminal Job would double-reserve already charged work. Derived keys, Project
scoping and the remaining verifier/reduce acknowledgement markers must be
qualified together before combined restart acceptance.

The requested turbovec assessment is recorded in the memory design. It is an
optional future compressed retrieval index behind the independent memory
service. Stable-ID filtering, empty-set behavior and single-writer limits need
adapter tests. No dependency was installed and the memory/deployment gates were
not expanded.

## Higher-level verifier settlement

Plan, Phase, Milestone and Project verifiers now acknowledge usage before any
verdict, child deletion or Plan repair transition. Child levels reuse bounded
pending settlement; Project commits its own tally and verifier marker together.
Acknowledged usage releases its reservation before later outcome processing.
Missing receipts retain unknown usage from an uncached original terminal Job;
transport failures retry without charging or advancing status.

The initial 57-case handler regression reproduced duplicate charges, swallowed
charge failures and missing acknowledgement. The final matrix has 92 cases,
including missing receipts and lost outcome responses; 38 write-boundary cases
and seven receipt identity cases also pass. Required lint reported zero issues;
`make test` passed (controller 100.371s), race checks passed (6.239s), and CRD/Helm
generation completed. The first full run exposed a fixture reading the previous
Plan attempt through its cache: its next explicit reconcile now waits for the
recorded attempt transition, while the production stale-attempt fence remains.

## Reduce settlement — all additive production callers migrated

Committed as `971f260e`; its chart reproducibility hook passed.

The six judge/filter/tournament charge branches now use recoverable settlement.
Judge Jobs reuse executor acknowledgement; aggregate filter/tournament usage
has one finite reduce marker and contributes its cost to the reduce Task.
Reservations release after acknowledgement. Winner labels and unscoped failed
outcomes can retry after a lost bookkeeping response. Ambiguous legacy winner
markers and missing persisted tournament usage require reconciliation.

The initial 36 handler cases reproduced failed/lost charge and marker writes.
The final 38-case matrix includes two missing-persisted-usage regressions;
12 before/after-write cases, three legacy ambiguity cases and an older-attempt
case pass. A real envtest API case observes `lane=reduce` plus its pending cost,
recovers without an envelope, then replays a stale source without recharging.
Lint reports zero issues; `make test` passed (controller 108.331s); settlement
race checks passed (4.617s); manifests, DeepCopy and Helm generation passed.
Three fake-client fixtures needed Project status-subresource registration:
the old non-fatal rollup had swallowed their write errors. The legacy additive
helper remains available for tests, with no production controller callers.

F-70 records a separate source-level filter-regeneration recovery risk. Parent
iteration, next-round creation and old-reduce parking still need a bounded
checkpoint; this slice does not enable indiscriminate rung retries. F-68 receipt
collection can still lose evidence before settlement and remains open.

## Completion — 2026-09-12

All three plan tasks are satisfied. F-66/F-63/F-67/F-69 accounting recovery
and the complete F-68 receipt-binding/cohort/retention/collector sweep are
implemented with local RED/GREEN evidence; the F-71/F-72/F-73 runtime
prerequisites are fixed and runtime-confirmed; filter and tournament runtime
qualification is complete (happy-path baselines plus both receipt-fault
matrices); F-70 is fixed with the bounded regeneration decision checkpoint
and runtime-qualified end-to-end via `--regen-recovery`. The rebuilt manager
(image config 8536957b814b) requalified the combined baseline. Exact
evidence, hashes and lap history are in VERIFICATION.

Carried open, tracked in [development findings](../../../docs/development-findings.md)
and 260910-hvk rather than this task: historical Project attribution under
mutable ancestor references, higher-level terminal/loop/halt multiwrite
recovery, the combined negative/trust matrix (scope/bypass/limits/aliases/
stale-registrar/cold-trust on the combined path), the approved public
third-party server, memory M2/M3 and live inference. Production remains
BLOCKED; nothing here is a promotion.

M2 memory and M3 representative/live inference remain subsequent requirements.
No paid calls or cloud/account operations occurred. No cluster was created or
modified in this slice. User-owned `.playwright-mcp/` remains untouched.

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

## F-67 obligation accounting — 2026-09-12

One classifier now supplies startup reconstruction, named-endpoint admission and
Job-derived subtree accounting. It retains queued and terminal-unsettled estimates,
excludes durable acknowledgements, deduplicates ordinary panels and preserves
filter/tournament keys. Project-scoped costs publish atomically behind the existing
uncached startup gate. CLI and subtree views include intermediate planner/verifier
sources. Missing or ambiguous evidence and failed reads keep accounting closed.

Settlement retains one original Job-bound acknowledgement before replacing source
markers and clearing pending state. Interrupted writes retry without another debit;
retained proof survives later attempts and source deletion. Regression work also
corrected stale-cache acknowledgement retention, reduce attempt-zero identity and
repair admission before source status advances. See VERIFICATION for RED/GREEN,
required lint/full Go and race evidence.

Required lint (zero issues), full Go/unit-envtest and budget/endpoint race checks
passed. This completes the bounded F-67 implementation slice; Task 2 remains in progress for remaining F-68 and F-70 work. Combined
restart qualification, M0–M3 and production remain open. No deployment or paid
operation occurred.

## F-68 single-executor/planner receipts — 2026-09-12

Task executor and all four planner levels now bind production receipts to freshly
read original Jobs and controlling Pod UIDs. Higher-attempt stale Pods cannot
supply receipts; duplicate ownership and API/identity ambiguity retry without
settling. Missing usage retains original estimates/profiles, known usage survives
malformed outcomes, and missing outcomes cannot report success. The synchronous
backend uses an uncached completion reader; candidate salvage also binds Jobs.

RED tests additionally exposed planner emission retry skipping a seven-cent
receipt, stale backend cache accepting replacement and lost deadline metadata.
Each correction has a passing regression. VERIFICATION records the five-source
identity matrix, reader cases, actual planner handlers, existing Task settlement
faults and required final checks. Task 2 stays in progress: single-verifier
binding, cohort/Job retention, F-70 and combined restart qualification remain.
Production stays BLOCKED; no live cluster or paid operation was used.

Final validation passed: zero-issue `make lint-fix`, full `make test` (controller
114.828s), and focused receipt/settlement race checks (controller 16.404s,
podjob 5.447s). Generation produced no tracked drift. The bounded
single-executor/planner goal is complete at this checkpoint; broader gates above
remain open.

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

## F-73 runtime confirmation — filter and tournament baselines — 2026-09-12

The manager was rebuilt from the committed F-73 correction and both round
baselines passed end-to-end on owned Kind/Cilium clusters with the staged
runtime archive. The filter round completed 2 of 2 evaluator seats and the
tournament round 6 of 6, where the prior manager failed every evaluator with
HTTP 502 direct inference dial timeouts. Both runs preserved the authored Plan
request, debited the production ledger exactly once against one correlated
authorized upstream attempt, replaced backend credentials and passed the
independent committed-result checker. All 20 report records passed in each
run; cluster removal and source-snapshot integrity were independently
confirmed. The 51 offline runner tests passed before either run. Exact
evidence, timings and report hashes are in VERIFICATION.

These baselines inject no faults. F-68 filter/tournament receipt-fault
recovery, F-70 regeneration recovery, combined restart qualification and the
260910-hvk matrix remain open. Production stays BLOCKED; no paid inference or
cloud/account operation was used.

## F-68 filter/tournament receipt-fault recovery — 2026-09-12

The combined runner gained `--round-recovery {filter,tournament}` and both
modes passed all 25 checks on owned Kind/Cilium clusters. Tournament: six real
seat receipts held uncharged before the panel-landed write, hold stable across
a manager restart, one original seat Pod removed, settlement adding exactly
the persisted panel usage once (known seats kept their usage; only the missing
seat used its per-Job estimate as one unknown dispatch), the candidate with
the unavailable outcome BLOCKED, the remaining valid candidate winning with
its merge output carried, and a final restart changing nothing. Filter: the
reduce charge held with its bounded pending record, stable across restart,
then acknowledged once without re-adding the committed cost.

Two tournament laps failed on harness defects fixed RED-first (the carried
winner is the merge output Task, not the candidate; settlement observers must
wait out the write between acknowledgement and pending clear) — the product
passed every stage in all laps. Offline runner suite: 64 passing. Exact
evidence, hashes and lap history are in VERIFICATION.

Filter/tournament runtime qualification is COMPLETE. F-70, combined
restart/negative/trust cases (260910-hvk), M0–M3 and production remain open.
No paid inference or cloud/account operation was used.

## F-70 bounded regeneration decision checkpoint — 2026-09-12

Rung filter regeneration now records one bounded per-attempt decision on the
reduce CR — regenerate with its round and iteration, or exhaust — before the
seam iteration ever advances. Recovery replays the recorded branch
idempotently instead of holding forever or spending a second lap: the seam
advances only while behind, the seed create is AlreadyExists-safe, and
exhaustion re-escalates the same terminal. An unadvanced seam with no
checkpoint derives fresh; a demonstrable legacy round owned by the seam is
adopted; only genuinely ambiguous legacy evidence still holds closed.

Four interrupted-write regressions failed against the prior hold and pass
with the checkpoint; a fifth pins the ambiguous-legacy hold. Zero-issue lint,
full Go/unit-envtest (controller 104.694s), focused race checks and clean
generation are recorded in VERIFICATION.

F-70 then passed OWNED-CLUSTER RUNTIME qualification via the new
`--regen-recovery` mode: fixture-blocked first-round evaluators drove a real
zero-clear; the recorded decision held uncharged while the seed create was
denied, survived a manager restart byte-identical, replayed the same round
after release, and the regeneration candidates' winner carried the run to a
green completion — with a final restart preserving decision, iteration and
outcome. The rebuilt F-70 manager also requalified the plain filter baseline
(20/20). A recurring Docker Desktop missing-image transient wasted two lap
starts and is now retried boundedly in the runner preflight. All evidence,
hashes and lap history are in VERIFICATION.
