---
id: 260910-jvl
status: partial
gate_decision: BLOCKED
production_gate: BLOCKED
---

# Verification scope

F-66, the three child planners and Task executor/verifier settlement are verified
at this checkpoint (`31c15669` adds the Task paths). Task missing-receipt
fallback is committed in `16d4b2a7`; the subsequent Task panel slice now
qualifies mixed receipts and Job UID binding. Broader F-68 recovery, eight
higher-level verifier/reduce sites, F-67 and the combined runtime proof remain open. This is not an M0–M3 sign-off.

| Check | Result |
| --- | --- |
| Stale snapshot after another reset and seven-cent charge | RED erased the charge; GREEN preserves cost, tokens and new window. |
| Reset/charge interleaved between read and write | RED erased the charge; GREEN conflicts, re-reads and preserves it. |
| Write failed before commit / response lost after commit | RED changed caller state; GREEN leaves it unchanged and safely retries, retaining any subsequent new-window charge. |
| Same-name Project with replacement UID | RED changed replacement tally; GREEN rejects without modification. |
| Controller budget gate after reset failure | RED returned nil; GREEN returns the reset error without changing the gate input. |
| Existing reset cases / marker and unknown-cost retention | Passed. |
| Nine child-planner stale/uncertain-write cases | RED doubled a ten-cent dispatch at each level; GREEN charges once, clears pending state and acknowledges the source. |
| Six settlement write boundaries, before/after commit | All twelve interrupted-write cases recover once, including lost responses. |
| Stale source marker / stale Project tally after clear | Both rejected by conditional API writes. Stale Project return-state regression was RED before adding the final Project fence. |
| Concurrent duplicate/distinct completions | Passed with Go race detector; correct totals and no pending transaction after completion. |
| Spec changes, prior Plan attempts, deletion/recreation, cached absence, window reset | Passed; no replacement acknowledgement, duplicate charge or discarded pending record from cached absence. |
| Real Kubernetes API conditional source write / deleted-source recovery via Project reconcile | Passed in isolated envtest. |
| Existing Milestone/Phase/Plan rollup envtest cases | All three passed after waiting for fixture status-write versions. |
| Thirty Task handler stale/failed/uncertain-write cases | Passed across executor success/failure/anti-gaming and verifier approval/blocking/approval parking. Original RED showed duplicate charges, terminal escape after failed tally, released reservations and omitted verifier leaf cost. |
| Task executor → verifier → repair handoff | Passed; failed settlement blocks repair creation; repair sees both durable debits; stale executor/verifier completion preserves the current reservation. |
| Two Task lanes × six write boundaries × before/after commit | All 24 cases passed, with source-cost recovery without the original envelope. Independent attempts and stale cached leaf rejection passed. |
| Task halt phase/metadata after a lost write response | Two RED cases lost loop exit; GREEN commits phase, condition, loop summary and completion time together. |
| Project halt propagation after an uncertain Task terminal write | Two RED cases missed the Project halt; GREEN terminal retry restores it, then respects a later operator resume. Broader concurrent resume/stale-manager qualification remains open. |
| Focused planner/Task settlement race run | Passed. |
| `make lint-fix` | Final startup-recovery run exit 0, zero issues. |
| `make test` | Latest startup-recovery run exit 0; complete required Go unit/envtest tier, controller 88.168s, budget 3.625s and podjob 16.616s. Earlier evidence is retained below. |
| API generation / chart reproducibility | `make manifests generate` and `make helm` passed; Project/Task base and Helm CRDs are committed. The `31c15669` commit hook passed chart reproducibility. Chart values did not change. |
| `git diff --check` | Passed. |
| Task missing receipts / malformed or omitted usage / failed and lost tally responses / API failure | Thirty-six focused handler cases passed. Twenty-four initial absent-Pod cases and three omitted-usage cases reproduced the defects before their respective fixes. |
| Original estimate and pinned endpoint / panel reserve floors / malformed metadata | Focused tests passed; conservative estimates retain uncertainty, while explicit known zero stays known zero. |
| Uncached Job identity / source / prior attempt / replacement / nonterminal / unavailable API | All six cases passed; a stale cached completion cannot override the configured authoritative reader. |
| Combined Kind/Cilium recovery after this code change | Not run; remains open. |

Initial post-fix comparisons failed because the fake client stamps object
metadata during setup and API serialization normalizes timestamp location.
The fixture now takes its before-snapshot after setup and uses Kubernetes
semantic equality. Focused and full checks were rerun after that correction.
The controller's pre-fix RED was rerun after correcting a test's type name;
compilation failure was not counted as behavioral evidence.

Child-planner verification initially exposed a too-broad incoming resource-version
guard: unrelated status bookkeeping caused 44 tests to return retry errors.
The final protocol checks incoming spec/dispatch identity and conditionally
validates the newly read API resource version. Changed-spec and earlier-attempt
regressions retain the important rejection behavior. The full required suite
was rerun after this change and passed.

The existing three-level fixture also read cached objects immediately after a
direct status patch, sometimes replacing the written version with an older one.
It now waits for that exact version before the first completion call. The new
stale-snapshot cases remain intentionally stale and assert both persisted tally
and source acknowledgement; the boundary was not weakened to accommodate the
fixture.

Raw logs are retained in private temporary storage. The new reset checks use
the fake Kubernetes client with injected write boundaries. The full required
tier also exercises controller/envtest cases; no new cluster recovery claim is
derived from these unit checks.

The first full Task-migration run passed the existing Ginkgo suite but failed
five cases of the new approval fixture. That fixture authored OnExhaustion
without GateCommand, so the resolver correctly selected the default escalation
policy. The corrected fixture carries a locked contract with a gate command;
the focused tests and entire required Go tier passed on rerun. The legacy
cost-accumulation fixture now persists a distinct second attempt before charging
a second envelope; previously it described a repair without changing identity.

This slice created no Kind cluster and made no cloud/account operation or paid
model call. The combined runtime image still needs rebuilding and qualification
after the remaining accounting migrations. F-67 remains open; F-68 now has
Task fallback coverage but does not yet cover the broader recovery boundaries.

The first full missing-receipt run failed one existing envtest that injected
`context.DeadlineExceeded` and expected a permanent verifier halt. The updated
case requires a timeout to preserve Verifying, then injects a confirmed missing
receipt and requires fail-closed halt. The transport contract is deliberately
changed; the old test was not treated as an unrelated failure.


Final logs: `/tmp/tide-jvl-missing-receipt-focused-4.log`,
`/tmp/tide-jvl-missing-receipt-lint-3.log`, and
`/tmp/tide-jvl-missing-receipt-full-2.log`. An intermediate lint attempt caught
an unmatched brace in a newly added test; the syntax was fixed before the
final focused, lint and full-suite passes. It is not behavioral RED evidence.
No API types or markers changed; the required test target regenerated manifests
and deepcopy output without a tracked change.

The partial-panel gap identified at `16d4b2a7` was reproduced in the next slice:
13 of 16 added mixed cases failed. The final Job-bound Task panel reader passes
all 54 handler cases (including two additional quorum cases) and ten direct
ownership/accounting cases. The final fixture uses valid dominance/quorum
configuration; its initial absent reduce strategy was insufficient to prove
quality routing. Prior RED claims concern accounting, not a prior quorum approval.

| Mixed-panel qualification | Result |
| --- | --- |
| Readable 200-cent/10-token seat, known-zero/3-token seat, missing receipt | 225 cents, 13 tokens, one unknown rollup; before correction: 75 cents, zero tokens. |
| Failed/lost tally response and API read failure | Retry retains the reservation while settlement is uncertain; eventual Project and Task debit occurs once. |
| Old 900-cent third-seat attempt | Ignored by current Job UID; before correction it contributed to a 1,100-cent current charge. |
| Valid usage with malformed outcome | Preserves 250 cents and 18 tokens with known cost, while blocking approval. |
| Quorum with unavailable outcome receipt | Blocks partial approval; known dissent retains existing policy semantics. |
| Duplicate Pod / wrong owner name / invalid original profile | Error, no consumable partial results. |
| Wrong Job UID / non-controller owner / other namespace | Cannot contribute a vote or cost; current missing seat retains its unknown estimate. |
| Spoofed Pod profile | Original Job profile remains authoritative. |
| Cost/token integer overflow | Rejected before settlement. |
| Required lint / Go suite | `make lint-fix` exit 0, zero issues; `make test` exit 0 (controller 86.398s, podjob 16.204s). |

Final logs: `/tmp/tide-jvl-mixed-panel-focused-2.log`,
`/tmp/tide-jvl-mixed-panel-lint-2.log`, `/tmp/tide-jvl-mixed-panel-full.log`.
No cluster or paid/cloud
operation is part of this evidence. Remaining unbound readers, panel size changes,
receipt retention, F-67 startup recovery and combined runtime gates remain open.


## Startup recovery and atomic reservation snapshots

| Check | Result |
| --- | --- |
| Five production Reconcile entrypoints while recovery is pending | RED fetched resources; GREEN requeues before API access and resumes after successful publication. |
| Legacy and named Job admission while pending | RED created Jobs (and read named credentials); GREEN performs neither, then creates successfully after readiness. |
| Blocked startup read / failed read followed by retry | GREEN keeps admission closed and preserves the old map; successful retry replaces it and releases readiness. |
| Group update observed concurrently | RED saw 4,142 where valid totals were 4,096 or 8,192; GREEN exposes only whole snapshots. |
| Repeated shared reservation key | Maximum estimate retained independently of Job order. |
| Reservation race detector | Passed (2.938s). |
| Required lint / Go suite | `make lint-fix` exit 0, zero issues; `make test` exit 0 (controller 88.168s). |

The first budget test attempt had a fixture type mismatch (client.Client vs
client.WithWatch); it was fixed before rerunning the behavioral RED. Logs:
`/tmp/tide-jvl-startup-store-red.log`, `/tmp/tide-jvl-startup-recovery-red.log`,
`/tmp/tide-jvl-startup-admission-red.log`,
`/tmp/tide-jvl-startup-recovery-green.log`,
`/tmp/tide-jvl-startup-reservations-race.log`.

The gate does not fix the active-Job eligibility filter. Queued and completed-
unsettled obligations, derived keys, Project scoping, acknowledged terminal
Jobs, endpoint/subtree consistency, legacy missing estimates and combined
manager restart still need qualification. Production and M0–M3 remain BLOCKED.
No cluster, cloud/account operation or paid model call occurred in this slice.

Final startup logs: `/tmp/tide-jvl-startup-recovery-lint-2.log` and
`/tmp/tide-jvl-startup-recovery-full.log`. The initial lint run found one long
manager wiring line; it was wrapped before final lint/full checks passed.
No API markers/types or generated output changed. The startup gate's manager
wiring is source-checked and compiled; actual manager restart under Cilium is
still an independent open acceptance requirement.

## Higher-level verifier settlement — verified slice

| Evidence | Observed result |
| --- | --- |
| Original shipped-handler RED | 57 cases failed; replay doubled ten-cent usage, and tally failure advanced status/released the reservation. |
| Final handler matrix | 92 cases pass across four levels, approved/blocked/repairable/missing receipts, stale snapshots and failed/lost writes. |
| API write-boundary matrix | 38 cases pass: before/after each of six child transaction writes and the root's atomic write, with pending recovery and repeated replay. These are client fault-injection tests, not a combined cluster restart. |
| Missing-receipt identity | Seven cases pass; uncached estimate wins over stale input, changed source/Project labels, replacement, nonterminal Jobs and API/transport failures cannot produce a consumable fallback. |
| Reservation cleanup review | Intermediate implementation held 25 cents after acknowledgement when outcome writes failed; 32 RED cases pass after moving release directly after acknowledgement. |
| Required Go checks | Final lint: zero issues. Full `make test`: exit 0, controller 100.371s. |
| Race checks | Task and higher-level verifier settlement tests pass (6.239s). |
| Generation | `make manifests generate` and `make helm` pass; four status schemas generated in raw and Helm CRDs. |

Logs: `/tmp/tide-jvl-higher-verifier-red.log`,
`/tmp/tide-jvl-higher-verifier-release-red.log`,
`/tmp/tide-jvl-higher-verifier-focused-5.log`,
`/tmp/tide-jvl-higher-verifier-lint-3.log`,
`/tmp/tide-jvl-higher-verifier-full-2.log`,
`/tmp/tide-jvl-higher-verifier-race.log`.

An intermediate fixture had nonexistent label constants/imports; those compile
errors are not behavioral RED evidence. Missing receipts correctly report zero
known tokens, so their test expectation was corrected. The first full Go run
rejected an old Plan attempt read from the fixture's cache; the fixture now
waits for the persisted repair transition before driving the next exact step.
The dispatch fence was retained. Final tests include actual controller/envtest
flows and do not constitute manager restart under Cilium.

Six additive reduce sites, the shared F-67 obligation classifier, remaining
receipt binding/retention, historical attribution and higher-level halt recovery
remain open. Combined runtime, actual third-party, M2 and M3 gates remain open;
production is BLOCKED. No cloud/account operations, paid inference or cluster
operations occurred in this slice.

## Reduce settlement — verified slice

| Evidence | Observed result |
| --- | --- |
| Original six-branch handler RED | 36 failing cases; marker/charge interruption lost usage, swallowed errors or released reservations before acknowledgement. |
| Final handler matrix | 38 cases pass: six branches across stale snapshots and interrupted charge/ack/outcome writes, plus missing persisted tournament usage. |
| Shared protocol faults | 12 before/after-write cases pass, including receipt-free pending recovery and a separate merge executor charge. |
| Legacy/attempt fencing | Three legacy winner-marker cases stop without inventing a charge; an earlier aggregate attempt is rejected after advancement. |
| Actual API | The new envtest case persists the reduce lane/cost on Project, interrupts source acknowledgement, recovers and replays the stale source for exactly one charge and one Task cost increment. |
| Required Go | Final lint reports zero issues; `make test` exits 0, controller 108.331s. |
| Race detector | Aggregate and Task settlement checks pass (4.617s). |
| Generation | `make manifests generate` and `make helm` pass; new lane/Task marker generated in raw and Helm CRDs. |

Logs: `/tmp/tide-jvl-reduce-red.log`,
`/tmp/tide-jvl-reduce-missing-red.log`,
`/tmp/tide-jvl-reduce-focused-2.log`,
`/tmp/tide-jvl-reduce-lint-3.log`, `/tmp/tide-jvl-reduce-full.log`,
`/tmp/tide-jvl-reduce-race.log`.

Broad focused testing exposed three fake clients without the Project status
subresource. Their fixtures were corrected rather than restoring swallowed
write errors. Lint required extracting the legacy-ambiguity predicate from the
transaction's already large control flow; final checks pass. The two missing
persisted-usage cases first reproduced an intermediate migrated implementation
acknowledging zero; the final code refuses that unsupported acknowledgement.

There are no production additive RollUpUsage callers. That fact does not close
F-63: receipt completeness (F-68), shared obligation reconstruction (F-67),
historical attribution, higher-level outcome recovery and F-70 remain open.
F-70 is source-level evidence pending a dedicated interrupted-routing test.
Combined manager/Cilium recovery, third-party, memory and live inference gates
remain open. No cluster/cloud/account operations or paid inference occurred.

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

Logs: `/tmp/tide-jvl-receipts-red.log`,
`/tmp/tide-jvl-receipts-focused.log`, `/tmp/tide-jvl-receipts-lint.log`,
`/tmp/tide-jvl-receipts-full.log`. Initial sandbox/cache and tool-download
failures were retried with approved access and are not behavioral RED evidence.
The final required suite passed after both lint findings were corrected.

## F-67 shared outstanding obligations — 2026-09-12

This bounded implementation slice covers shared financial projection and local
recovery checks. Task 2 and the production gate remain incomplete/BLOCKED.

| Boundary | Observed result |
| --- | --- |
| Queued/running/completed/failed versus acknowledged | Initial RED lifecycle cases lost queued and terminal-unsettled reservations; shared classifier preserves them and excludes acknowledgements. |
| Cross-family identities | Root/child planners, higher verifiers, Task executor/verifier/panel, filter and tournament exercise outstanding and paid states. Ordinary panels share an estimate; tournament seats retain individual derived estimates. |
| Project isolation and atomic publication | RED global headroom coupled two Projects. Scoped totals now publish with reservation amounts under one lock; failed reads preserve the previous snapshot and closed startup gate. |
| Missing/invalid evidence | Missing/malformed estimates, absent/replaced sources, malformed dispatch identities and read faults reject the complete projection. Explicit zero remains valid. |
| Historical acknowledgement | Two settled attempts retain Job-bound proof after the source marker advances and the source is deleted. Before/after metadata write failures retain pending state and retry without an additional debit. |
| Cache lag | Deterministic RED rejected a stale reread after a successful source status write. Retention now uses the confirmed returned source. Focused controller envtest passed. |
| Reduce attempt zero | Family and actual filter dispatch recovery RED exposed reduce attempt zero versus verifier Job attempt one. Pinned original reduce IDs preserve queued and completed-unsettled derived reservations. |
| Repair Job before source status | RED rejected named endpoint attempt two while source remained attempt one. Validated later Jobs remain outstanding; admission and restart reconstruction now retain the ten-cent repair obligation. |
| Endpoint/subtree/CLI | RED admitted completed-unsettled cost under a fifteen-cent cap, double-counted panel estimates, or omitted derived/intermediate-rung reservations. Shared projection and expanded descendant identities correct those views. |
| Overflow | RED arithmetic wrap opened headroom. Invalid/overflowing totals now fail closed. |

The full Go suite initially exposed a System-pool estimate-label compatibility
regression and a controller fixture whose actual Job was not terminal. Both were
corrected; the latter then exposed the production cache-lag issue above. System
Jobs stay outside production accounting. Envtest fixtures now persist actual
terminal Job status and wait for the controller cache where required.

Final required checks:

- `make lint-fix`: exit 0, zero issues (`/tmp/tide-f67-lint.log`).
- `make test`: exit 0 (`/tmp/tide-f67-full.log`); controller 144.739s,
  System-loop 21.808s, budget 19.661s, podjob 20.910s, CLI 8.663s.
  Generation, formatting, vet and the complete short Go/unit-envtest tier passed.
- The first final rerun stopped before tests because controller-gen could not
  read a Go cache entry. The permitted retry above passed without code changes.
- `go test -race ./internal/budget ./internal/dispatch/podjob -count=1`: exit 0;
  budget 24.815s, podjob 23.131s (`/tmp/tide-f67-race.log`).
- `git diff --check`: passed. Generated manifests/deepcopies have no tracked drift.

 No API or
chart schema changed. No Kind cluster, paid inference or cloud/account operation
was used. Combined manager restart, remaining F-68 receipt/cohort retention and
binding, and F-70 outcome recovery remain open.

## F-68 original single-executor/planner receipts — 2026-09-12

The bounded goal covers Task executor and Project/Milestone/Phase/Plan planner
receipt binding, conservative missing-usage recovery and local verification.
Single-verifier binding, Job TTL/cohort retention, F-70 and combined runtime
qualification are not closed by this slice. Production remains BLOCKED.

| Check | Evidence |
| --- | --- |
| Original Pod ownership | Initial RED consumed a higher-attempt stale Pod and accepted duplicate/wrong-name owners. Bound collection selects the controlling original Job UID, including unlabelled duplicates, and rejects ambiguity. |
| Independent usage/outcome | Initial RED lost readable usage with malformed outcomes and could not recover a missing Pod. The bound reader preserves usage, estimates only missing/invalid usage from the original Job, and marks absent outcomes failed. Known zero remains known. |
| Five source kinds | Forty source-binding cases validate original Job/source/Project/attempt/terminal identity and retry missing/replaced Jobs and unavailable authoritative reads. |
| Four planner handlers | Each actual planner handler records its original 75-cent estimate when the Pod is absent. |
| Planner emission retry | RED advanced through the retry branch while a valid seven-cent receipt remained uncharged. GREEN settles the original planner dispatch before that early-return branch advances the source iteration. |
| Synchronous backend | RED accepted a replaced Job when its cached original remained visible. GREEN uses the manager's uncached CompletionReader and rejects replacement. Backend and candidate salvage no longer use label-only production receipt selection. |
| Deadline compatibility | RED lost cap_exceeded classification and completion time for a deadline-killed Job with no Pod. GREEN preserves both from original Job conditions. |
| API/profile/overflow | Seventeen reader cases cover unavailable Pod reads, missing estimates, invalid pinned profiles, spoofed Pod estimates, namespace/owner ambiguity, overflow and receipt lifecycle behavior. |
| Settlement retries | Existing Task missing-receipt, before/after tally-write and API fault matrices pass with production-equivalent Job owner and panel-seat metadata. |

The final focused run passed: podjob 2.191s, controller 2.432s
(`/tmp/tide-f68-final-focused.log`). An earlier full `make test` passed before the
final backend cache/deadline corrections; final required checks follow below.
The first lint pass identified excess backend method complexity; receipt
collection was extracted without relaxing lint policy.

No API schema, chart contract, dependency or live cluster changed. The manager
now wires an uncached backend completion reader. Missing original Jobs and
legacy estimates remain reconciliation conditions; Job retention is separate.

Final required checks:

- `make lint-fix`: exit 0, zero issues (`/tmp/tide-f68-lint.log`).
- `make test`: exit 0 (`/tmp/tide-f68-full.log`); controller 114.828s,
  podjob 20.688s, manager 3.151s, System-loop 17.647s. Generation, formatting,
  vet and the complete short Go/unit-envtest tier passed; no generated drift.
- `go test -race ./internal/controller ./internal/dispatch/podjob -run 'Test(Completed.*|BackendRunReceiptUsesOriginalJob|PlannerMissingReceipt.*|TaskMissingReceiptSettlement|ChildPlannerRollupRecovery)$' -count=1`:
  exit 0; controller 16.404s, podjob 5.447s (`/tmp/tide-f68-race.log`).
- `git diff --check`: passed. No generated manifest/deepcopy drift.

Completion audit: all five production controller call sites use original-Job
binding; synchronous backend and candidate salvage use the bound interface too.
The manager supplies authoritative completion readers. Forty source-identity
cases, seventeen reader cases, five planner completion cases, two backend cases
and the existing Task settlement fault matrix pass. Required lint, full Go and
focused race checks pass. The bounded implementation is ready to commit; this
does not complete broader F-68 or the active multi-task recovery plan.

Original RED evidence is in `/tmp/tide-f68-single-red.log`,
`/tmp/tide-f68-emission-red.log`, `/tmp/tide-f68-backend-cache-red.log` and
`/tmp/tide-f68-deadline-red.log`. Test source retains the regression cases;
temporary logs are supporting local evidence rather than durable artifacts.

## F-68 single-verifier receipt binding — 2026-09-12

Task, Plan, Phase, Milestone and Project single-verifier production reads now
validate the freshly read original Job before collecting its controlling Pod's
receipt. They reuse the executor/planner identity fence and namespace-scoped
ownership reader. Source/Project/attempt/Job replacement and API ambiguity return
retryable errors before settlement. Missing Pods retain original unknown usage;
valid usage survives malformed outcomes. Full verdicts retain their evidence,
compact stubs relay verdicts only with an explicit successful exit code, and
failed/missing/null exit codes cannot yield approval.

RED evidence: `/tmp/tide-f68-verifier-red.log` reproduced missing owner/attempt
validation in the higher-verifier fallback and lack of verifier support in the
bound reader. The lasting source matrix adds 40 verifier identity cases; the
shared reader matrix now has 23 cases each for executor and verifier, including
six outcome-format cases. Existing Task missing-receipt and higher-verifier
settlement fault matrices remain green.

Final checks:
- `make lint-fix`: exit 0, zero issues (`/tmp/tide-f68-verifier-lint.log`).
- `make test`: exit 0, full short Go/unit-envtest tier, controller 134.153s and
  podjob 22.551s (`/tmp/tide-f68-verifier-full.log`).
- `go test -race ./internal/controller ./internal/dispatch/podjob -run 'Test(Completed.*|VerifierReceiptSourceBinding|TaskMissingReceiptSettlement|HigherVerifier.*)$' -count=1`:
  exit 0, controller 22.393s and podjob 5.808s (`/tmp/tide-f68-verifier-race.log`).
- `git diff --check`: passed; required generation produced no tracked drift.

The first lint pass reported reader complexity; extracting verifier outcome
decoding resolved it without suppressions. Sandbox dependency/cache failures
required rerunning the required targets with approved cache/network access.
No cluster, paid provider or deployment operation occurred.

F-68 remains active: dispatch Jobs still have a ten-minute TTL, Task verifier
panel readiness/reduction still reads current configuration, and historical Jobs
without sufficient metadata remain reconciliation conditions. Billing retention
alone does not prove outcome consumption; the retention design must preserve
both. Next: reproduce configuration-change and TTL recovery failures, pin the
original cohort decision, and implement receipt retention through consumption.
F-70 and combined runtime qualification remain separate; production is BLOCKED.

## F-68 Task verifier cohort checkpoint — 2026-09-12

Production Task verifier dispatch now writes one bounded
`tideproject.k8s/verifier-cohort` annotation before creating any seat Job. It
binds source UID, Project UID and attempt to K, resolved panel seats and the
reduction policy. Writes use fresh Task identity/phase and optimistic concurrency.
Read failures and failed/uncertain writes return before dispatch. A retry uses an
existing checkpoint; a later attempt replaces it only at dispatch. Existing Jobs
without a checkpoint cannot establish historical policy and fail closed.

Readiness and completion read the authoritative checkpoint. Removing or changing
manager defaults cannot shrink an existing panel or change its reduction policy.
Explicit in-process readers retain their test seam; the manager's Pod reader
uses the checkpoint. This does not pin unrelated live dispatch policy or grant
configuration. The Task-only seat resolver no longer accepts a redundant level
argument (required lint's unparam finding).

RED: the two named/legacy endpoint cases in
`TestTaskMissingReceiptSettlement/panel/.*/mixed_config_removed` treated a panel
seat as a single verifier after defaults were removed and failed original Job
identity validation (`/tmp/tide-f68-cohort-red.log`). Both now settle all original
seat usage. The full 56-case receipt/settlement matrix passes.

`TestVerifierCohortCheckpoint` has nine cases: normal, failed write, lost write
response, failed read, replaced Task, changed attempt, legacy Jobs, malformed pin
and wrong Project. The lost-response case changes manager defaults before retry
and recovers the saved cohort. Repeated checkpoint/readback preserves K, resolved
seats and reduction policy.

Final checks:
- `make lint-fix`: exit 0, zero issues (`/tmp/tide-f68-cohort-lint.log`).
- `make test`: exit 0, full short Go/unit-envtest tier; controller 115.827s
  (`/tmp/tide-f68-cohort-full.log`).
- `go test -race ./internal/controller -run 'Test(VerifierCohortCheckpoint|TaskMissingReceiptSettlement)$' -count=1`:
  exit 0, 12.483s (`/tmp/tide-f68-cohort-race.log`).
- `git diff --check`: passed; generation produced no tracked drift.

F-68 remains active. Dispatch Jobs still have a ten-minute TTL; retention must
preserve receipts through billing AND outcome consumption. Shared panel/reduce
reader metadata and legacy-estimate behavior still need a final completeness
audit, and reduce-cohort configuration needs qualification separately from this
Task verifier checkpoint. Combined restart proof is still open. No cluster,
cloud, paid provider or deployment operation occurred; production is BLOCKED.

## F-68 dispatch receipt retention — 2026-09-12

New executor/planner/verifier Jobs built by the shared builder no longer have a
completion TTL. Their original owner references govern cleanup. Receipts remain
available through billing and outcome consumption without treating a financial
acknowledgement as proof that all outcome writes completed. The historical
600-second constant remains deprecated for compatibility. This increases retained
Job/Pod history for long-lived source resources; this slice adds no timer-based
cleanup after acknowledgement.

The manager now calls `budget.RecoverRetainedReservations` before opening the
shared recovery/admission barrier. It lists through the uncached reader, validates
original dispatch metadata, and removes TTLs from identifiable legacy non-System
dispatch Jobs with resourceVersion-fenced patches. It then invokes the established
atomic reservation reconstruction. A failed/uncertain write, unavailable read or
invalid identity leaves admission closed and the previous snapshot intact.
Unknown legacy estimates still block accounting, but valid identified Jobs have
their TTL removed first so the retained evidence does not expire while blocked.
Unrelated Job TTLs and the existing separate System recovery scope are unchanged.
Already deleting/deleted receipts cannot be restored by this migration; source
or namespace deletion still follows ordinary Kubernetes garbage collection.

RED evidence: `TestDispatchReceiptRetention` failed for executor, planner and
verifier with the existing 600-second TTL (`/tmp/tide-f68-retention-red.log`). This
is a generated Job-spec regression, not a claim that a live TTL controller ran.
Eight recovery cases cover queued/completed/acknowledged Jobs, failed writes,
lost responses, failed reads, changed identity and missing estimates. They verify
preserved prior snapshots on failure, successful retry, retained acknowledged
receipts, unchanged unrelated TTLs and correct recovered reservations.

Final checks:
- `make lint-fix`: exit 0, zero issues (`/tmp/tide-f68-retention-lint.log`). The
  initial pass required naming the repeated reduce-lane constant; values and
  accounting behavior are unchanged.
- `make test`: exit 0, full short Go/unit-envtest tier; budget 12.170s, controller
  115.703s, podjob 21.512s (`/tmp/tide-f68-retention-full.log`).
- `go test -race ./internal/budget ./internal/dispatch/podjob -run 'Test(ReceiptRetentionBeforeRecovery|ReservationRecoveryPublication|DispatchReceiptRetention|Completed.*)$' -count=1`:
  exit 0, budget 3.886s, podjob 6.165s (`/tmp/tide-f68-retention-race.log`).
- `git diff --check`: passed; generation produced no tracked drift.

F-68 remains active for tournament cohort configuration, shared panel-reader
metadata/ownership completeness and legacy reconciliation qualification. Source
inspection confirms tournament dispatch/collection still resolves current panel
defaults. The panel reader also needs parity with the single reader's strict
metadata and controlling-owner checks. Actual TTL/restart evidence belongs to
combined qualification; no cluster, cloud, paid or deployment operation occurred.
Production remains BLOCKED; this checkpoint does not complete the active goal.

## F-68 shared panel reader completeness — 2026-09-12

Shared Task-panel and filter/tournament reads now enumerate Pods in the original
Job namespace without trusting mutable Pod labels. A controlling reference with
the original Job UID but wrong API version, kind or name is ambiguous, as is any
second owned Pod, including an unlabelled one. Such errors return no consumable
partial results. Jobs require consistent source, Project and canonical attempt
metadata and an explicit original estimate. Missing/null exitCode cannot approve
a seat; independently readable usage is retained while the outcome is blocked.

Task completion cohort reads additionally require exact Task ownership,
source/Project/attempt/role/seat labels, Job UID and original estimate. Missing
metadata is no longer accepted by optional-label checks. Production panel reads
with a nil representative Job cannot fall back to label-selected receipts.
Explicit in-process readers retain their existing seam.

RED evidence:
- `/tmp/tide-f68-panel-red.log`: eight new cases reproduced accepted unlabelled
  duplicates, wrong owner API/kind, missing/mixed Project, missing estimate and
  approval from missing/null exitCode. The expanded reader matrix has 18 cases.
- `/tmp/tide-f68-panel-source-red.log`: eight failures exposed absent metadata
  and Task ownership checks; the authoritative-source matrix now has 16 cases.
- `/tmp/tide-f68-panel-missing-job-red.log`: three approved votes were consumed
  from label-only Pods without any original Job. The regression now requires a
  retryable error with no results.

The 56-case Task receipt/settlement matrix and 30 filter/tournament collector
cases also pass. No further fixtures needed adjustment in the full suite.
Final checks:
- `make lint-fix`: exit 0, zero issues (`/tmp/tide-f68-panel-lint.log`); the first
  pass required preallocating the new three-Pod test fixture.
- `make test`: exit 0, full short Go/unit-envtest tier, controller 117.519s and
  podjob 20.251s (`/tmp/tide-f68-panel-full.log`).
- `go test -race ./internal/controller ./internal/dispatch/podjob -run 'Test(MissingReceiptUsesAuthoritativeJobIdentity|PanelCompletionRequiresOriginalJob|TaskMissingReceiptSettlement|ReduceReceiptCompleteness|CompletedPanelOwnershipAndAccounting)$' -count=1`:
  exit 0, controller 19.717s and podjob 5.503s (`/tmp/tide-f68-panel-race.log`).
- `git diff --check`: passed; generation produced no tracked drift.

F-68 remains active for tournament cohort configuration and final legacy/runtime
qualification. Tournament dispatch and collection still resolve current panel
defaults; pin the original cohort before seat creation and use it on retry and
collection. Legacy incomplete metadata now fails closed, but its reconciliation
and actual TTL/restart behavior still need qualification. No cluster, paid,
cloud or deployment operations occurred. Production remains BLOCKED.

## F-68 tournament cohort checkpoint — 2026-09-12

Before production tournament seat creation or collection, the reduce Task now
persists one `tideproject.k8s/tournament-cohort` checkpoint. It binds source and
Project UID, attempt, rung, resolved evaluator seats, reduction policy and the
canonical candidate name/UID/terminal-eligibility set. Source and candidates are
read through CompletionReader; source identity/spec changes and changed candidate
identity, membership or eligibility stop before dispatch/collection. Candidate
list ordering is not identity. The encoded checkpoint is capped at 64 KiB and
the panel at seven seats, retaining bounded per-source metadata.

Writes use optimistic concurrency. Failed reads/writes return before seat
creation; a lost response retries against the saved checkpoint even if manager
defaults changed. Existing evaluator Jobs without an original checkpoint fail
closed. The already-landed branch continues using its persisted decisions/usage;
this slice does not reinterpret previously acknowledged historical charges or
change the later ranking/merge/outcome protocol. Task Tidepool spec immutability
already exists in the API; no schema or dependency change was needed.

RED: `TestTournamentCompletionUsesPinnedCohort` reproduced only 7 cents charged
from an original three-seat cohort with 21 readable cents when current defaults
collapsed to one seat (`/tmp/tide-f68-tournament-red.log`). The production handler
now collects and settles all three original seats. Thirteen checkpoint cases
cover normal retry, failed/lost writes, failed reads, source replacement, attempt
changes, legacy Jobs, invalid/oversized metadata, candidate replacement,
eligibility changes, wrong Project and changed membership. Retries also reverse
candidate list order; the size-limit case uses otherwise-valid oversized JSON.

Final checks:
- `make lint-fix`: exit 0, zero issues (`/tmp/tide-f68-tournament-lint.log`).
  Fixture preallocation and redundant conversions were corrected. A missed
  whitespace-sensitive replacement was corrected with an exact patch.
- `make test`: exit 0, full short Go/unit-envtest tier; controller 100.134s
  (`/tmp/tide-f68-tournament-full.log`). This final run includes the strengthened
  valid-JSON size limit and candidate-order checks.
- `go test -race ./internal/controller -run 'Test(Tournament.*|DispatchTournamentReduce.*|ReduceReceiptCompleteness|ReduceSettlementRecovery)$' -count=1`:
  exit 0, controller 5.890s (`/tmp/tide-f68-tournament-race.log`).
- `git diff --check`: passed; generation produced no tracked drift.

F-68 remains active for a final legacy-behavior audit and actual runtime/restart
qualification. Derive the final acceptance matrix from F-68 and this task before
claiming completion; local tests do not substitute for combined runtime proof.
Docker, Kind and kubectl are installed, and the existing owned-cluster runner
and its plan/verification have been inspected. No cluster was created or changed;
no cloud, paid provider or deployment operation occurred. F-70 and broader
M0–M3/production gates remain separate and open.


## F-68 completion audit and runtime harness — 2026-09-12

Tournament checkpoint committed as `c96c74e7`. This audit preserves the active
plan's full receipt/recovery scope; local evidence does not close runtime gates.

| Requirement | Current authoritative evidence | Remaining proof |
| --- | --- | --- |
| Original source/Project/attempt/Job/Pod identity | `completed_receipt.go`, `completed_single.go`, `completed_panel.go`; binding and ambiguity matrices recorded above | Combined runtime missing/ambiguous receipt cases |
| Known usage survives unavailable outcomes; fallback uses original estimate/endpoint | Single and panel readers, `completion_usage.go`, Task/higher-verifier/reduce handler tests | Shipped missing-receipt fallback and restart |
| API errors remain retryable; no partial collection/approval | Binding/collector error paths and fault tests; quorum tests distinguish dissent from unavailable outcomes | Runtime transport interruption |
| Configuration changes cannot shrink paid cohorts | Task and tournament metadata checkpoints; lost-write and changed-default tests | Restart/configuration-change runtime cohort |
| Receipts survive settlement/outcome recovery | Shared Job builder omits TTL; startup retention migration precedes reservation publication; eight migration cases | New-Job TTL lifetime and executor legacy-TTL migration passed below; remaining cohort/runtime cases stay open |
| Legacy ambiguity stays explicit | Existing Jobs without cohort checkpoints stop; missing estimates retain evidence while startup stays closed; deleted original Jobs cannot provide trusted receipts | Runtime legacy rejection; no claim of reconstructing deleted evidence |
| Bounded accounting and no double charge after interrupted writes | Project pending record, per-source markers/per-Job acknowledgements, full fault-boundary tests | Executor tally-to-ack runtime interruption passed below; remaining receipt/family cases stay open |

Added optional `--receipt-recovery` mode to the existing combined runner. It
checks six actual dispatch Job identities and original controlling Pod receipt
hashes, exact fixture accounting (6 cents / 80 tokens), a changed Ready manager
Pod UID, and unchanged receipts/accounting beyond the former 600-second TTL.
This first runtime slice covers **settled** restart and retention only. It does
not stand in for missing-receipt, interrupted settlement, legacy migration or
panel/reduce runtime cases. No envelopes or completion statuses are synthesized.

`python3 -m unittest discover -s hack/probe-mcp-combined -p 'test_*.py'`
passes 19 tests, including five new receipt/restart evidence tests. `git diff
--check` passes. These are harness checks, not runtime evidence.

Environment inspection found Docker Desktop stopped and all six fixture tags
absent. Started installed Docker Desktop; daemon 29.5.2 reports 8,218,746,880
bytes memory. Kind v0.31.0, kubectl v1.34.1, Helm v3.16.3, Python 3.13.0 are
installed. Manager rebuild started; no cluster has been created yet.


Runtime preparation follow-up: all six images built successfully (manager log
`/tmp/tide-f68-manager-build.log`; other logs use runtime/credproxy/reporter/policy/
egress in place of manager). The manager image config digest is
`sha256:080d5529265d32cf10b1809be355d6dd245a3cbd8837587cfb5e6113d91574b9`.
The documented host Python environment failed its runner import because
`cryptography` is absent. A disposable private environment installs only the
hash-locked cryptography/cffi/pycparser/PyYAML entries from the runtime lock file;
the existing development environment is preserved.

Docker uses its classic overlay2 store: the local runtime image has an empty
RepoDigests list. The runner now obtains the actual manifest digest after Kind
imports the image, hashes the raw manifest and checks its config digest against
the locally built image ID before catalog/Job use. This preserves exact image
identity without confusing a Docker config ID with an OCI manifest digest.
Twenty offline tests pass, including rejecting malformed/ambiguous image
listings. This preparation still provides no actual cluster qualification.


### Live run in progress

Runner source checkpoint: `76f00af3`. The disposable host environment also
required locked grpcio/typing-extensions through the reused enforcement helper.
Its imports and 20 offline tests pass. The original development venv is intact.

The owned combined run has observed PASS for imported image identity, Kind/Cilium
readiness, combined services, proxy/TLS readiness, shipped manager start, Task
success, one ledger debit, one correlated upstream call, backend credential
replacement, and the independent committed-result check. The settled-restart
check observed a different Ready manager Pod UID with the exact six original
Job/Pod receipt identities/hashes and unchanged 6-cent/80-token Project budget.

The runner is still waiting past the former 600-second TTL. Its final retention
record, exit status and owned-cluster cleanup are not yet established. Resume
session 68449; private console evidence is /tmp/tide-f68-combined-runtime.log.
Do not count this partial run as the remaining interrupted-settlement,
missing-receipt, legacy migration or panel/reduce runtime proof.

Operator documentation was corrected to describe implemented receipt binding,
cohort pinning, retention and shared obligation accounting accurately, while
keeping the unexecuted runtime requirements open.


### Settled restart and former-TTL qualification — PASS, 2026-09-12

The owned run using runner checkpoint `76f00af3` exited **0**. All thirteen
recorded checks passed; `gate_decision` deliberately remains BLOCKED for the
unexecuted overall qualification matrix. Six original dispatch Job/Pod receipt
identities and exact termination-message hashes survived a confirmed manager
Pod replacement and the latest Job completion time plus more than 610 seconds.
Project accounting remained exactly **6 fixture cents / 80 tokens**, with no
pending transaction or unknown-cost count. No new inference work was introduced
by the restart. The independent committed-result check and one-forward/one-debit
checks also passed.

The final receipt/accounting snapshot exactly equals the pre-restart snapshot.
Its SHA256 is
`7722f8fa320dc2793a6035ea3b5295d97d4f63e8eebc16c20c9c07d0fd539b5d`.
All nine saved Python source files match the checked-in runner byte-for-byte.
The runner reported owned-cluster cleanup, and a separate `kind get clusters`
check confirmed that exact generated name is absent. No active runtime session
or owned cluster remains. Full evidence remains private; the console log is
`/tmp/tide-f68-combined-runtime.log`.

This proves settled manager restart and new-Job retention under the actual TTL
controller. It does not prove interrupted pending settlement, missing receipts,
legacy TTL migration, API/ownership ambiguity or panel/reduce runtime recovery.
Those requirements remain open in the completion audit. The next fault-boundary
plan is in SETTLEMENT-NOTES.md; source inspection ruled out blanket Task status
RBAC denial because it also prevents the pre-charge source fence.


## Interrupted executor settlement runtime — PASS, 2026-09-12

Runner checkpoint `8a31cf9e` adds `--settlement-recovery`. Twenty-seven offline
fixture tests pass, including seven fault-scope/pending/recovery checks. No Go
or image source changed after the prior verified manager build.

A fresh owned Kind/Cilium run exited **0**, with all **15** recorded checks
passing. The namespace/manager-scoped native admission policy type-checked with
no warnings. It permitted the pre-charge Task fence and denied only adding the
executor acknowledgement. Actual manager execution produced:

- One terminal original executor Job and an unacknowledged **Running** Task.
- A real Project pendingUsage record identifying that Task UID/Job dispatch,
  with **5 cents / 70 tokens** charged and no unknown-cost count.
- The exact injected acknowledgement denial in the manager's captured log.
- A changed Ready manager Pod after stopping the old manager and removing only
  the owned fault policy. The runner never wrote pending usage or a source ack.
- Recovered executor acknowledgement, cleared pending usage, independent
  verifier completion and Task success at **6 cents / 80 tokens**.
- A further settled manager replacement with unchanged six original Job/Pod
  receipt identities/hashes and unchanged accounting.

One MCP forward/debit and the independent clean committed-result check passed.
All **11** saved Python files match the committed runner byte-for-byte. Report
SHA256: `f9d338c449af891a31febf92e2f64747dc65f5669dc119929e9ac362318a1fee`.
The runner reported cleanup and a separate Kind membership check confirmed its
owned cluster absent. Runtime session 71902 is terminal; no owned run remains.
Private console evidence: `/tmp/tide-f68-settlement-runtime.log`; its first
line identifies the private object/log/source captures.

This closes the actual executor tally-to-source-ack restart boundary. It does
not replace the missing-receipt/original-estimate, legacy migration, ambiguity,
or panel/reduce runtime evidence still required by the completion audit. F-70,
third-party integration, memory/M3 and production gates remain separate/open.


## Missing executor receipt and legacy TTL runtime — PASS, 2026-09-12

Runner checkpoint `d0b07fe9` adds `--missing-executor-receipt`. All **34** offline
fixture tests pass, including seven new identity, prior-charge, unknown-usage,
TTL/profile, unavailable-outcome and fault-scope checks. No production Go change.

The first attempt exited during image inspection, before cluster creation:
all six local fixture tags were absent. Rebuilt all six sequentially from the
existing Dockerfiles; the manager config ID remained
`sha256:080d5529265d32cf10b1809be355d6dd245a3cbd8837587cfb5e6113d91574b9`.
The second owned Kind/Cilium run exited **0**, with all **16** checks passing:

- Scoped Project-status admission fault allowed the four planner cents and
  denied the actual executor charge. The real executor Job completed, with
  Task Running/unacknowledged and Project at **4 cents / 40 tokens**.
- With the manager stopped, the runner saved original Job/Pod evidence, added
  a **3600-second legacy TTL**, and removed only the controlling executor Pod.
  Original Job estimate was **100 cents**; the manager default reserve changed
  to **1100 cents** with a new endpoint revision.
- Replacement manager startup removed the legacy TTL. Recovery preserved the
  original Job UID/profile and charged its **100-cent original estimate** as
  unknown cost, yielding **104 cents / 40 tokens / one unknown dispatch**.
- Task cumulative cost was 100 cents, its executor ack matched the original
  Job, pending usage was clear, Task was Failed, and no verifier was dispatched.
  The missing Pod stayed absent; no replacement inference Job appeared.
- Independent Git/MCP validation still proved the executor committed the exact
  upstream result before its receipt was removed. One forward matched one debit.
- Another manager Pod replacement preserved exactly the recovered fallback
  snapshot, including unknown count and original acknowledgement: no recharge.

All **13** saved Python sources match the committed runner byte-for-byte. Report
SHA256: `de8bf6df68fc12780c8aa236681904a884febcde7a99427199fc5de5fd33d3eb`.
The runner reported cleanup; a separate Kind membership check confirmed the
owned cluster absent. Sessions 21278 (builds) and 68592 (runtime) are terminal.
No owned run remains. Private logs: `/tmp/tide-f68-missing-runtime.log` (preflight
failure) and `/tmp/tide-f68-missing-runtime-retry.log` (successful run); build logs
use `/tmp/tide-f68-missing-<image>-build.log`.

This proves original-estimate fallback for a missing executor Pod, changed
manager endpoint configuration, legacy TTL migration and repeat-restart
idempotence. It does not close the remaining API/ownership ambiguity and
panel/reduce runtime matrix or F-70 outcome recovery.


## Pinned Task panel runtime — PASS, 2026-09-12

Runner checkpoints: `89bdaf5e` introduced panel faults; `cffc62ec` supplied
required distinct lenses; `21a6f638` corrected the expected verification halt;
`3951b210` staged images individually with timings. All **44** offline fixture
tests pass. No production Go code changed in this qualification slice.

Observed failures were investigated before corrections:

1. Three identical seats were rejected by the manager's existing diversity
   validator. Added distinct lenses; the owned failed run was cleaned up.
2. The next run reached the correct **VerifyHalted** phase with Failed=True,
   reason VerifyBlocked and an unavailable-outcome message. Its accounting was
   correct at 107 cents / 90 tokens, but the fixture waited for phase Failed.
   Corrected the specific terminal predicate and replayed all recovery assertions
   against the saved actual API objects before another run. Cleanup confirmed.
3. A later attempt exceeded the aggregate 240-second image-import timeout,
   before dispatch. After reassessment, switched to individual bounded imports
   with timings. The successful run measured runtime-image import at **234.40s**
   alone (manager 35.58s, proxy 9.08s, policy 19.06s, reporter 32.07s, egress
   13.29s), explaining the insufficient aggregate limit. No unrelated Docker
   images, volumes or cache were removed. That failed owned cluster was removed.

Final fresh owned Kind/Cilium run, source `3951b210`, exited **0** with all
**22** records passing (six image-staging checks plus sixteen fixture/recovery
checks):

- Three real verifier Jobs approved with known usage under a pinned K=3,
  quorum/minSuccess=2 configuration. The Project was held at 5 cents/70 tokens
  before any panel charge.
- Removing only the manager's Pod-list permission produced authoritative
  completed-panel API errors. A further retry after the charge-denial policy
  was removed left both charge and Task outcome unchanged.
- With access restored, a manager restart using default K=1 still consumed the
  pinned three-seat cohort. An unlabelled, unscheduled duplicate Pod with the
  original seat Job owner caused explicit ambiguous-ownership rejection. It had
  no fabricated completion receipt and made no inference request.
- Removing that duplicate and one original seat Pod left two readable approvals.
  The controller preserved their known usage and estimated only the missing
  seat: **107 Project cents / 90 tokens / one unknown aggregate**, Task cumulative
  cost **103 cents**. It acknowledged the original panel and reached
  **VerifyHalted / VerifyBlocked**, so quorum did not approve unavailable evidence.
- The independent clean committed-result check and one MCP forward/debit passed.
  A further changed manager Pod retained the exact recovered panel/accounting
  snapshot, original Job identities and remaining Pod identities: no recharge.

All **15** saved Python files match the checked-in sources byte-for-byte.
Report SHA256:
`235fc04662574fe88ff364841c2b2bac41671d890025416449c742a4fac406b7`.
Runtime session 11524 exited 0; the runner reported cleanup and a separate Kind
membership check confirmed its owned cluster absent. Earlier panel sessions
4245, 1615 and 29457 are terminal and cleaned up. No owned run remains.
Private console logs are `/tmp/tide-f68-panel-runtime.log`,
`/tmp/tide-f68-panel-runtime-retry.log`, `/tmp/tide-f68-panel-runtime-final.log`
and the successful `/tmp/tide-f68-panel-runtime-staged.log`.

This qualifies Task-panel API retry, unlabelled ownership ambiguity, pinned
configuration recovery, mixed known/unknown usage, unavailable-quorum rejection
and restart idempotence. Filter/tournament receipt/cohort runtime requirements
remain open; F-70 outcome routing remains separate.

## F-68 round fixture preparation (2026-09-12)

The combined runner now accepts separate `--round-baseline filter|tournament`
runs. Real phase-planner responses carry Plan requests with N=2 and an inline
prompt; the manager supplies tournament K=3/quorum=2. The independent artifact
checker selects the single locked output-contract Task rather than the first
Task returned by Kubernetes. Expected evaluator counts prevent an ordinary
Plan run from passing as a round. All 47 offline tests, CLI import/help and
`git diff --check` pass. Runtime baseline and receipt-fault qualification remain
unproven at this preparation checkpoint; no F-68 closure is claimed.

## F-68 filter baseline exposed MCP rung admission failure (2026-09-12)

Runner `42088879` reached real Project, Milestone and Phase planner completion;
the Phase reporter materialized the authored Plan generateFilter request. The
controller created the reduce Task and two plan-rung candidate Tasks. Neither
candidate Job could be created: manager logs repeatedly reported
`create job: MCP envelope identity mismatch`. Project usage remained 3 cents,
30 tokens, with no pending transaction. Receipt faults were not injected.

Source inspection locates the mismatch: Task dispatch uses JobKindExecutor
for lifecycle/accounting while buildEnvelopeIn selects planner/plan for a
plan-rung candidate. MCP admission compares the envelope role with the Job role
label and uses that label for catalog authorization. Do not fix this by merely
relaxing the comparison: planner candidates must not inherit executor-only
permissions. Track the prerequisite as F-71 and preserve billing/source identity.
Tournament additionally persists panel decisions/usage before Project charging;
its future missing-receipt fault must hold that earlier status write.

The runner was deliberately stopped with SIGTERM after capturing the repeated
failure. Its finally block captured objects/logs and removed the owned cluster;
process 48919 exited 130 and a separate Kind membership check confirmed absence.
All 15 saved Python sources exactly match the committed runner. This is failed
baseline evidence, not recovery qualification. Private evidence:
`/var/folders/51/h7gq6p5x3592gvrbhrd985q80000gn/T/tide-mcp-combined-rix7qvrv`;
log `/tmp/tide-f68-filter-baseline.log`; report SHA256
`896f62e744679ea0d379630ff936010afab1869d674a930488748636131a55c3`.
All six fixture images were rebuilt successfully before this run. No paid
inference, account access or production operation occurred.

## F-71 planner-rung MCP authority correction (2026-09-12)

Eight local RED cases reproduced the filter runtime admission failure across
all four planner rungs with executor-only and planner-authorized catalogs.
Admission now validates a planner-rung envelope against the current controlling
Task (UID, Project label, rung, non-reduce source, dispatch parent and Job attempt)
and resolves MCP permissions using its actual planner role. The executor Job
label remains unchanged for lifecycle/receipt accounting. Executor-only requests
produce no planner grant; explicit planner permission produces a planner grant.
Other role mismatches remain rejected. Fourteen negative cases cover absent or
recreated source, other Project, changed/unknown rung, reduce source/envelope,
missing or incorrect owner, parent, attempt, level and executor impersonation;
rejections create neither Job nor grant.

All MCP admission tests pass. `make lint-fix` reports zero issues; `make test`
exits 0 (controller 112.510s, podjob 24.825s), and focused MCP race tests pass
(22.862s). `git diff --check` passes; required generation caused no drift.
Logs: `/tmp/tide-f71-{red,focused,lint,full,race}.log`. Runtime confirmation with
a rebuilt manager is still required before resuming F-68 receipt faults.

## F-71 runtime confirmation; F-72 generated schema drift (2026-09-12)

The owned filter run with manager `2871c74f` passed the original dispatch
boundary. Both executor-labeled candidate Jobs contained planner/plan envelopes
without MCP grants, and captured manager logs contain zero MCP envelope identity
mismatch errors. Manager image config:
`sha256:836f1cfe44b2a48daa462b5a4bb7632a88fbe2f72326a204ebbebf5c6f45e831`.

The baseline then failed because both candidate termination receipts reported
`prompt-unresolved` and `empty .spec.prompt in promptArtifact`. The captured Plan
had no generateFilter request, and all three round Tasks lacked SharedContext.
The generated SDK Plan/Phase/Milestone models omitted generateFilter/tournament;
ChildCRDSpec canonicalization silently dropped those authored fields. Manager
level defaults created the round despite the lost request. Six local RED cases
reproduce loss across all three child kinds and both request types (F-72).

Regenerated all models using the repository's actual scripts/gen_models.py and
installed pinned datamodel-code-generator 0.71.0; four model files drifted from
the CRDs. No generated file was hand-edited. Fresh generation in a separate
environment installed from both hash-locked requirement files matches exactly.
Direct generator/pytest commands preserve the existing development environment;
they execute the same script/suite as the Make targets without mutating .venv.
The 24 child-emission tests pass, including six new request round trips. Full
Python suite: 557 passed in 70.80s. The initial full run stopped after 213 passes
because the sandbox denied a local fake HTTP listener; the authorized rerun
passed. Combined offline tests: 47 passed; git diff --check passes. The runner
now checks the persisted Plan request explicitly in addition to evaluator count.

Runtime 14779 exited 1 after the prompt failure. Capture/cleanup completed and
owned cluster absence was independently confirmed. All 15 snapshotted runner
sources matched before subsequent edits. Private evidence:
`/var/folders/51/h7gq6p5x3592gvrbhrd985q80000gn/T/tide-mcp-combined-bom0bv6u`;
log `/tmp/tide-f71-filter-runtime.log`; report SHA256
`f42e18369af42844c7c78f20a9ea78c51e56ea67361d43538624529e7285f796`.
F-72 logs: `/tmp/tide-f72-{red,childcrd,reproducible,python-full-retry}.log`.
Temporary test environment locator: `/tmp/tide-f72-env-path`.
The runtime image must be rebuilt with the regenerated models before another
filter baseline. Neither this failed baseline nor local schema checks close
F-68 receipt-fault qualification. No owned run remains active.

## F-68 baseline polling correction (2026-09-12)

Runner a4debb34 with rebuilt model schemas stopped on a kubectl get TLS
handshake timeout before the candidate round. Final capture subsequently read
six objects, eight Pods and 73 events; no captured Job was Failed. This is a
transport-interrupted baseline, not evidence for or against F-72 completion.
After the three differing baseline failures, the harness was reassessed rather
than repeating an unchanged run. Only read-only get calls now retry the observed
`net/http: TLS handshake timeout`, at most three attempts with two-second pauses
and a 30-second per-process default. Errors are captured privately. Forbidden,
NotFound, other failures and all mutations retain their prior failure behavior.
All 50 offline tests and git diff --check pass.

Runtime 21347 exited 1, its capture/cleanup completed, and owned cluster absence
was independently confirmed. All 15 saved Python sources match committed
runner a4debb34. Private log: /tmp/tide-f72-filter-runtime.log; evidence:
/var/folders/51/h7gq6p5x3592gvrbhrd985q80000gn/T/tide-mcp-combined-1xdzk12n.
Report SHA256: 56de00369bc59a78c63790db8ada32cdc049d6d28a804ee7d4f9d8600743e890.
A fresh run with bounded read retries is still required; F-68 remains active.

## F-68 image staging and storage reassessment (2026-09-12)

Two ed848d75 runs timed out during the combined runtime image load (360s),
before controller workload qualification. The first owned node measured 96%
disk usage with 2.6 GB available. Reclaiming unused build cache and two untagged,
unused obsolete fixture images increased usable Docker space from 7.12 GiB
after cluster cleanup to 12.62 GiB; statvfs confirmed 3 GiB reserved blocks.
No unrelated image, container or volume was removed. Removed image config IDs
were the recorded old manager 080d5529... and runtime efdbde25..., verified to
have no tags, digests or container references. Cache logs:
/tmp/tide-f68-cache-reclaim{,-second,-final}.log.

The subsequent owned node measured 83% usage with 9.5 GB available but still
hit the image-load timeout. Disk pressure alone therefore does not explain the
staging failure. A standalone export with no cluster running succeeded in
113.86s, producing /tmp/tide-f72-runtime.tar (620741632 bytes), config digest
65b9119674e46491d19ef7147c472209af1229bbe883438cfa246733d38ff7f4.

The runner now stages and validates this archive before cluster creation and
imports images before Cilium bootstrap. Archive export and import have separate
bounded timeouts/timings; reuse requires the exact current image reference and
config hash. The existing imported manifest/config check remains. Node readiness
now allows the actual Cilium bootstrap after import, rather than relying on its
implicit overlap with image loading. All 51 offline tests pass; runtime proof
of this staging change and the filter baseline remain open.

Both timed-out runners are terminal and owned cluster absence was independently
confirmed. All 17 saved source files matched ed848d75 before staging edits.
Logs/evidence: /tmp/tide-f72-filter-runtime-retry.log →
/var/folders/51/h7gq6p5x3592gvrbhrd985q80000gn/T/tide-mcp-combined-z0yne7u0
(report SHA256 9bee012a030f2a1aa3791a853a585f5230ee821045e834ca4fddf80009b7da31);
/tmp/tide-f72-filter-runtime-space.log →
/var/folders/51/h7gq6p5x3592gvrbhrd985q80000gn/T/tide-mcp-combined-bszg8nen
(report SHA256 ecdcf95053b70bf23eaee0812daebc67805634f56fbdd8234eb714c935e92068).
Node disk measurements are in node-resources.txt under each evidence directory.

## F-68 staged runtime progress; F-73 evaluator proxy correction (2026-09-12)

Runner 03be4ed2 reused the verified runtime archive and imported it in 59.36s;
the manager import took 14.46s. All image identity, Cilium/service readiness and
inference proxy checks passed. The real Plan retained its authored N=2 filter
request and inline prompt, and both candidate Tasks succeeded with non-empty
shared prompt content. This confirms the F-72 Plan request correction in runtime.

Both filter evaluators then failed before reaching inference, with HTTP 502
termination reasons. Their credential proxy logs reported a direct inference
Service :443 dial timeout. Captured evaluator Job specs lacked proxy env vars.
Source inspection found filter and tournament seat builders omitted
EgressProxyEndpoint; the other Task dispatch builders already forwarded it.

F-73 correction forwards the existing configured endpoint at those two sites.
A four-case dispatch matrix covers both strategies with proxy configured and
disabled. The configured cases reproduced missing HTTP/HTTPS proxy env in both
runtime and credential proxy containers and missing loopback exemptions. The
initial test fixture omitted ProviderSecretRef and therefore did not construct
a sidecar; it was corrected before the authoritative RED run or production edit.
Configured/disabled cases and existing filter/tournament dispatch tests now pass.
`make lint-fix`: zero issues. `make test`: exit 0, controller 121.065s. Focused
race checks: pass, 4.385s. No generated drift; git diff --check passes.
Logs: /tmp/tide-f73-{red,focused,lint,full,race}.log.

Runtime 59950 exited 1 after the evaluator failure. Capture/cleanup completed;
a transient independent Kind query failure was retried, and cluster absence
was then confirmed. All 19 source snapshots match runner 03be4ed2. Private
log: /tmp/tide-f72-filter-runtime-archive.log; evidence:
/var/folders/51/h7gq6p5x3592gvrbhrd985q80000gn/T/tide-mcp-combined-kodnebaz.
Report SHA256: 7f0697c2a1e256aa132b6261b67855e1bad6cd5d221e1ca0b18fc3b7254c9ea8.
The F-73 manager must be rebuilt and the full filter baseline rerun. No receipt
faults were injected; filter/tournament F-68 recovery remains open. No run remains
active. The runtime archive /tmp/tide-f72-runtime.tar is reusable only while its
config matches the current local runtime image (the runner enforces this).

## F-68 filter runtime baseline passed with F-73 manager (2026-09-12)

The manager was rebuilt from 1fff9583 (new image config ee029264f4c1) and the
51 offline runner tests passed first. The initial launch used the README's
langgraph interpreter and stopped at a cryptography import error before any
cluster or evidence operation; the recorded hash-locked qualification
environment (locator /tmp/tide-f68-qualification-env-path) ran the baseline.

Runner 1fff9583 reused the verified runtime archive (identity check 2.67s,
SHA256 6592b2437b9719df6fda4db437f8f7879287b76a3cacb313b9ba836b82f2db56) and
imported all six fixture images before Cilium bootstrap (manager 7.74s, runtime
32.65s). Cilium/service readiness, the inference proxy TLS preflight and the
shipped manager checks passed. The real Plan retained its authored N=2 filter
request, both candidate Tasks succeeded, and both filter evaluators completed
through the configured egress proxy — requested-round-evaluators-completed
observed 2 of 2 expected seats, where the prior manager failed both evaluators
with HTTP 502 direct inference dial timeouts. This confirms F-73's filter
dispatch path in runtime.

The production ledger debited exactly once with one correlated authorized
upstream attempt; backend credentials were replaced; the independent
committed-result checker passed. All 20 report records passed and
gate_decision remains BLOCKED: the combined negative/recovery matrix, public
third-party, memory and M3/live evidence remain required. The runner exited 0
and removed its owned cluster; an independent kind query reports no clusters.
All 19 source snapshots match committed runner 1fff9583. Private log:
/tmp/tide-f72-filter-runtime-f73.log; evidence:
/var/folders/51/h7gq6p5x3592gvrbhrd985q80000gn/T/tide-mcp-combined-bcqd7hc4.
Report SHA256: bd9c0ed6b824d9b60686aba9d2ed6a6b24922e8de71193639adfbd74e7c8c44f.

No receipt faults were injected. The tournament baseline and filter/tournament
F-68 receipt-fault recovery remain open; F-73's tournament half has only local
dispatch-matrix coverage so far.

## F-68 tournament runtime baseline passed (2026-09-12)

The same rebuilt 1fff9583 manager and verified runtime archive then ran the
tournament baseline (archive identity check 2.15s; manager import 6.7s,
runtime 28.83s). Startup, Cilium/service readiness, the inference proxy TLS
preflight and the shipped-manager checks passed. The authored Plan round
request was preserved and all six tournament evaluator seats completed through
the configured egress proxy — two candidates across the manager's three-seat
quorum configuration, the second dispatch site F-73 corrected. The production
ledger debited exactly once with one correlated authorized upstream attempt;
backend credentials were replaced; the independent committed-result checker
passed.

All 20 report records passed and gate_decision remains BLOCKED: the combined
negative/recovery matrix, public third-party, memory and M3/live evidence
remain required. The runner exited 0 and removed its owned cluster; an
independent kind query reports no clusters. All 19 source snapshots match
committed runner 1fff9583. Private log:
/tmp/tide-f72-tournament-runtime-f73.log; evidence:
/var/folders/51/h7gq6p5x3592gvrbhrd985q80000gn/T/tide-mcp-combined-zy15seam.
Report SHA256: 6419b0fd0eeda58335ad2b5cb1896dfc80f7e9d03d3e194bb471074f600459df.

Both F-73 dispatch halves now have runtime confirmation on the happy path.
These baselines inject no faults: filter/tournament receipt-fault recovery
(F-68), F-70 regeneration recovery and combined restart qualification remain
open.

## F-68 filter/tournament receipt-fault recovery passed (2026-09-12)

The combined runner gained `--round-recovery {filter,tournament}` (committed
7b48d261 with 11 offline tests; README documents both shapes). The tournament
mode denies the reduce Task's panel-landed status write with an owned
ValidatingAdmissionPolicy — the write that precedes Project charging — and the
filter mode denies the reduce acknowledgement after the charge has committed
its bounded pending record. Both modes reuse the verified runtime archive and
the full baseline check set.

Two tournament laps failed on harness defects, never the product; each was
fixed RED-first offline before the next lap. Lap 1 (runner 7b48d261) passed
every recovery stage live but asserted the carried winner equals the winning
candidate's UID; captured evidence showed s0 APPROVED/s1 BLOCKED correctly and
TidepoolWinnerCarriedUID holding the winner's MERGE output Task UID (the
filter flow, with no merge step, carries the candidate UID). Fixed in
655c3317. Lap 2 (655c3317) raised inside the settlement window when polling
landed between the acknowledgement marker write and the later pending-clear
write; captured evidence showed the final tally exactly right (110 cents, 100
tokens, one unknown dispatch). Both observers now wait out marker-set-with-
pending-present while still raising on any wrong tally (9cfc99c4, offline
suite 64 passing). An initial launch attempt also failed on a transient Docker
"No such image" for the present manager image; a retry inspected it fine.

Tournament lap 3 (runner 9cfc99c4) PASSED all 25 report records: six real
seat receipts held uncharged before the panel-landed write (held budget 5
cents/50 tokens), hold stable across a manager restart, one original seat Pod
of candidate s1 removed before releasing the fault, settlement adding exactly
the persisted panel usage once (105 cents = five known 1-cent seats + the
missing seat's own 100-cent per-Job estimate; costSource mixed-usage-sources,
costUnknown true, one unknown dispatch), s1 BLOCKED by its unavailable
outcome, s0 the sole APPROVED winner with its merge output carried, full green
completion (6/6 evaluators, single ledger debit, independent committed-result
checker), and a final restart changing nothing. Evidence:
/var/folders/51/h7gq6p5x3592gvrbhrd985q80000gn/T/tide-mcp-combined-xuwjq058;
report SHA256
86426d133cba9de9fa248641bbc7aea6125209258fa05deb1734a333135c1555; log
/tmp/tide-f68-tournament-recovery.log (all three laps). All 21 source
snapshots match 9cfc99c4; cluster removal independently confirmed each lap.

The filter lap (runner 9cfc99c4) PASSED all 25 records first try: the reduce
charge held with its bounded pending record (lane reduce, sourceCostCents 2,
dispatchID tide-reduce-<uid>-0), held settlement stable across restart,
acknowledgement clearing pending without adding the committed cost again,
full green completion (2/2 evaluators, ledger, checker), winner and original
evaluator receipts preserved, and no recharge on final restart. Evidence:
/var/folders/51/h7gq6p5x3592gvrbhrd985q80000gn/T/tide-mcp-combined-06dym9dg;
report SHA256
18e4f16bc8c78aadae6dd41c1ce852892385daca29c26d78bbfbc44cd67c9383; log
/tmp/tide-f68-filter-recovery.log.

Filter/tournament runtime qualification is COMPLETE: happy-path baselines plus
held-landing, interrupted-settlement, receipt-loss, blocked-candidate and
restart-stability faults all carry owned-cluster evidence on the F-73 manager.
gate_decision remains BLOCKED: F-70, combined negative/recovery/trust and
approved third-party cases (260910-hvk), memory and M3/live evidence remain.
No paid inference or cloud operation was used in any lap.

## F-70 bounded regeneration decision checkpoint (2026-09-12)

triggerFilterRegeneration advanced the seam iteration as its FIRST write, so
a crash before the seed/park writes left the retry reading an already
advanced iteration — and the settled-marker hold (task_controller.go) then
kept every interrupted rung round closed forever. The fix records ONE bounded
decision per settled attempt on the reduce CR
(tideproject.k8s/filter-regen-decision, ≤4096 bytes): regenerate with its
deterministic round name and iteration, or exhaust — persisted BEFORE the
seam patch through a fresh identity-fenced read and optimistic lock (the
pinTournamentCohort idiom). driveFilterRegeneration replays idempotently:
the seam advances only while behind the recorded lap, the hosting chain and
seed create are AlreadyExists-safe, and the park re-stamps the same
condition. Recovery resolves a recorded decision first; with none, an
unadvanced seam derives fresh (checkpointing this time), a demonstrable
legacy "-regen<iteration>" round owned by the seam is adopted — never the
exhausted round's own reduce CR, which carries that very name — and only
genuinely ambiguous legacy evidence still holds closed.

RED evidence: four interrupted-write regressions failed against the prior
hold exactly as designed (injected seed-create failure, injected seam-patch
failure proving decision-before-advance ordering, injected escalation failure
replaying the exhaust decision, legacy seed adoption) and pass with the
checkpoint; a fifth pins the ambiguous-legacy fail-closed hold and a stable
iteration of exactly one across recovery. Final checks: make lint-fix zero
issues (/tmp/tide-f70-lint.log); full make test exit 0, controller 104.694s,
zero FAIL lines across 44 packages (/tmp/tide-f70-full.log); focused race run
pass 3.846s (/tmp/tide-f70-race.log); make manifests generate produced no
tracked drift (/tmp/tide-f70-gen.log). No API schema changed — the checkpoint
is bounded metadata. Combined runtime/restart qualification of this path
remains open with the rest of the 260910-hvk matrix; the manager must be
rebuilt before the next combined run.

The manager was then rebuilt from e5929136 (image config 8536957b814b) and
requalified: the full filter baseline passed all 20 report records on an
owned cluster with the reused runtime archive (evaluators 2/2, single ledger
debit, independent committed-result check, gate BLOCKED as intended). All
source snapshots match; owned-cluster absence independently confirmed.
Evidence:
/var/folders/51/h7gq6p5x3592gvrbhrd985q80000gn/T/tide-mcp-combined-a0obbv6p;
report SHA256
df716f020527915bf79821be53e145ad39b0b9bab43b72a5c82e6c8c00dda066; log
/tmp/tide-f72-filter-runtime-f73.log. The zero-clear regeneration path itself
is not exercised by the deterministic happy-path fixture (its evaluators
approve); its runtime case belongs to the combined negative matrix, where a
fixture mode returning BLOCKED verdicts can drive a real zero-clear round.

## F-70 runtime qualification — zero-clear regeneration recovery (2026-09-12)

The combined runner gained `--regen-recovery` (committed eebdf042): the
inference fixture returns BLOCKED verdicts for FIRST-ROUND seam evaluators
only — keyed on the blind-seam wording plus the absence of a "-regen"
candidate name, both verified against real captured evaluator requests — and
an owned ValidatingAdmissionPolicy denies the regeneration seed Task create.
The mode has its own terminal predicate: every Task Succeeded except the
superseded first reduce, which must stay parked Pending naming its
regeneration round. Offline suite: 70 tests at eebdf042.

Lap 1 failed before any cluster operation on the recurring Docker Desktop
transient: `docker image inspect` reported the demonstrably present manager
image missing (second occurrence; the image listing recovered within
minutes both times, and dangling history shows only the expected re-tags).
The runner preflight now retries ONLY the read-only inspect, only on that
exact response, three bounded attempts with retries logged to evidence
(b73730a5, mirroring the read-only kubectl TLS retry precedent; 73 offline
tests).

Lap 2 (runner b73730a5, manager 8536957b814b) PASSED all 24 report records
end-to-end on an owned cluster: both first-round candidates completed and
both evaluators returned BLOCKED; the real zero-clear recorded the
regeneration decision on the reduce CR (settleKey <reduceUID>-0, kind
regenerate, round ...-regen1, iteration 1, rung plan) with the seam advanced
exactly once and NO seed while the create stayed denied, held at 7 cents/70
tokens; the hold survived a manager restart with the decision byte-identical;
after fault release the manager replayed the SAME recorded round — the seed
dispatched, both regeneration candidates were approved, the superseded first
reduce stayed parked Pending, and the flow completed green (4/4 evaluators
across both rounds, single ledger debit, one correlated authorized upstream
attempt, independent committed-result checker) at 13 cents/150 tokens with
the winner one of the regeneration round's own two candidates. A final
manager restart preserved the decision, iteration and settled outcome
exactly. Evidence:
/var/folders/51/h7gq6p5x3592gvrbhrd985q80000gn/T/tide-mcp-combined-rphifwbw;
report SHA256
3c3538715bc9691872ec64283c33e083cff85df93c8be4ba41650bcb3ecb0c21; log
/tmp/tide-f70-regen-recovery.log (both laps). All 21 source snapshots match
b73730a5; owned-cluster absence independently confirmed.

F-70 now has BOTH local interrupted-write regressions and owned-cluster
runtime recovery evidence. This lap is also the first combined negative-path
case (BLOCKED verdicts driving the loop machinery live). The remaining
260910-hvk matrix — combined scope/bypass/limit/trust negative cases, the
approved public third-party server, memory and M3/live — stays open;
production remains BLOCKED.
