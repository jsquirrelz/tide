# Stage failure, repair and retry qualification

`failure.py` runs acceptance procedures A06 and A07, and the provider billing halt, against the shipping Helm chart and the `tide` CLI. The default command is inert. It calls no model. Every role talks to the reviewed deterministic endpoint in `../stage-cpu-comparison`, which `fault_server.py` wraps. The wrapper claims only the requests of this run's goals (`FAILURE_*`) and passes everything else, tournament seats included, to the unchanged reviewed handler.

The installation, ledger, deadline, evidence scrub and UID-guarded cleanup come from `../stage-rollback-qualification/qualify.py`, which `failure.py` loads by path. Neither of those directories is changed: the CPU comparison hashes its own files.

## Requirements

The same requirements as `../stage-rollback-qualification/README.md`, plus:

- The manager image must ship `git` and `sh`. Settlement receipts are read from the native repository inside the manager Pod.
- About 60 minutes on a 4 CPU / 6 GiB node with 45 s Stage steps. `a06`, `a07-accept` and `billing-halt` run alone, one after the other; `a07-relay`, `a07-repair`, `a07-merge` and `a07-stale` then run together (see Schedule).

## Run

```sh
go build -o "$PWD/bin/tide" ./cmd/tide
python3 -B -m unittest discover -s scripts/stage-qualification-failure
scripts/stage-qualification-failure/failure.py            # inert: procedures, checks, source hashes

scripts/stage-qualification-failure/failure.py execute \
  --kubeconfig "$KUBECONFIG_PATH" --context "$CONTEXT" --node-uid "$NODE_UID" \
  --namespace tide-fq-1 --tide "$PWD/bin/tide" --root /absolute/fresh/evidence-directory \
  --image manager=REF@sha256:DIGEST --image dashboard=REF@sha256:DIGEST \
  --image worker=REF@sha256:DIGEST --image credproxy=REF@sha256:DIGEST \
  --image push=REF@sha256:DIGEST --image stub=REF@sha256:DIGEST \
  --image git-http=REF@sha256:DIGEST --relay-option A
```

`--relay-option` is required to execute: it names the human's relay decision (see Decisions), and `evidence.json` echoes it as `decisions.relay`. Add `--procedure a07-relay` (repeatable) to run a subset; `--procedure billing-halt` runs the provider billing halt alone. Add `--outcome-budget=contended-defect` to opt in to the contended outcome-dispatch measurement (see Budgets). The run has one derived deadline, and each wait has its own budget (see Budgets). Exit 0 means every declared check of every selected procedure passed, no denial is outstanding and cleanup finished. A procedure stops at its first failed check; the others go on. Every check it never reached is recorded as `FAIL` with `the procedure stopped before this check`.

### Schedule

| Order | Procedures | Why |
|---|---|---|
| 1 | `a06` alone | It removes `projects/status` from the manager role, which every other Project needs to progress |
| 2 | `a07-accept` alone | It removes `tasks/status`, which every other Project, `a06` included, needs to progress |
| 3 | `billing-halt` alone | It counts every Job of its Project over a quiet window, which another procedure's manager restart would disturb, and its three held executors would take the concurrent group's endpoint slots |
| 4 | `a07-relay`, `a07-repair`, `a07-merge`, `a07-stale` together, one thread each | Each reads only its own Project, Tasks, Jobs, receipts and fixture holds |

What keeps the concurrent procedures exact:

- **Restarts are independent and take turns.** `a07-relay`, `a07-merge` and `a07-repair` each restart the shared manager once, on their own thread, at their own point. `manager_lock` serializes only the restarts, so each deletes exactly the Pod it read. There is no cross-procedure barrier.
- **The turn and the restart have separate bounds.** A restart waits at most `TURN_SECONDS` (240 s, two other restarters × 120 s) for its turn. If it times out, its own `restart` check fails with `restart turn not obtained within 240 s`, and `observed.lockHolder` names the procedure holding the lock and for how long. Everything done under the turn — the re-read, the procedure's predicate, the delete and the wait for the new leader — shares one `RESTART_SECONDS` bound from the moment the turn is taken (120 s; a restart measured 13–19 s, including up to one 15 s lease expiry because the manager does not release on cancel). So no holder keeps the lock longer than 120 s, and two holders ahead fit inside one turn wait. The turn is taken in one-second slices that each check the run's halt, so a waiter that saw a halt never restarts the manager after the run clears it for cleanup. Neither wait is stall-checked, because a held Project is frozen on purpose.
- **The restart point is re-verified under the turn.** Under the lock, the driver reads one raw snapshot (outside the stall tracker) and the leader Lease. The procedure's own predicate, plus its `pre-restart` contradiction rows, must still hold, or the check fails with `pre-restart state lost before the restart` and nothing is deleted. `a06` requires the denial in the ledger, the denied Role hash, and the Project status read at the denial. `a07-accept` requires the denial, the frozen gate status and the same check ID. `a07-merge` requires left accepted, and right's check live, unsettled and not `TaskIntegrationIncomplete`. `a07-repair` requires repair requested or planning, no acceptance, and no settled revision-2 evaluation.
- **Completion reads only the API server.** A restart is complete when a Pod with a new UID is Ready, the Lease `holderIdentity` starts with `<newPodName>_`, and `leaseTransitions` exceeds the value read under the lock. `acquireTime` is recorded, never compared, so no node clock meets the host clock. Each `manager-restart` event and `restart` check records both Pod UIDs, the Lease holder, the transitions before and after, `turnWaitSeconds`, `restartSeconds`, the lock holder at arrival, and the pre-restart evidence.
- **Receipts are read off the lock.** The native repository is on the Projects volume, not in the Pod. A receipt read execs into the current Pod and counts only when the same Pod is current after the exec. Otherwise it retries for 120 s, then fails that procedure's accounting closed.
- **Every outgoing manager log is kept** as `manager-<podUID>.log` before the Pod is deleted. A failed procedure still keeps `<procedure>-manager.log` (and `-previous.log` after an in-place container restart) and `<procedure>-objects.json`, through the shared `qualify.Qualification.preserve`.
- **The fixture is shared but keyed.** `fault-injected` counts only `transport-reset` events for the `relay` Task, which only `a07-relay` has. `HOLDS` names the one procedure that owns each hold.
- **The fixture endpoint has 8 slots.** The concurrent group holds at most 4 at once. In the worst case, 4 holds plus a full tournament round's 4 seats need all 8, and other unheld work queues. Queueing cannot deadlock, because every release waits only on unheld work or the procedure's own restart (`RELEASE_AFTER`): `left.executor` on right's executor settled and right's check started, `early.executor` on late's executor settled and late's check started, `late.check` on early's check settled and early accepted, and `right.check` on left accepted and the restart. A test reads each fact from the procedure's own snapshot at the moment it releases, so the table cannot drift from the code. It does lengthen steps beyond failure-1's sample.
- **Deadlines are per thread** and share the run deadline. An interrupt halts every procedure before restore and cleanup run. Checks are reported in declared order, whatever order they finished in.

#### Decisions

- **Relay restarts at retry-prepared (option A).** There is no `relay.check` hold. Relay restarts once the attempt-1 check failed and a retry is prepared, as on 87f2057a, so the whole base point set is kept, `pre-bind` included. The re-read accepts `pre-bind` (no attempt-2 Job), `bound-no-pod` and `in-flight`, and records the one it met with the attempt-1 and attempt-2 identities and the Pod. If relay's turn outlasts its unheld retry (46–90 s measured), the re-read sees attempt 2 settled and fails closed. The rejected option B keeps `relay.check`, which pins only `in-flight`, and adds a second, unpinnable pre-bind restart case for one more restart and one more hold. Option A is the design's recommendation and the only one implemented. **Ratified 2026-12-18:** the human chose A. Execution still requires `--relay-option A`, which `evidence.json` records as `decisions.relay`, so every run names the decision it ran under.
- **Merge: left is the only winner.** `left.executor` is released once right's check is live, and `right.check` is released only after the restart, so `winner, loser = 'left', 'right'`. Right accepted first means its hold was lost, which is now a contradiction. This tightens the check: before, the driver accepted either order.

Rejected alternatives:

- **Barrier rounds** (a shared relay+merge restart): save at most one R, off the critical path, and add partial rounds, cross-procedure state loss, failure propagation and generation races.
- **One global round**: a held check would wait about 17 minutes, past the 900 s check wall clock.
- **Staged apply keyed on a repair milestone**: relies on a duration estimate.
- **A reader-writer restart-sensitive section**: risks writer starvation.
- **A FIFO or priority lock**: at most two others can be ahead, so a plain lock already bounds the turn at 2 × `RESTART_SECONDS`.
- **Comparing `acquireTime`** with the driver's clock: mixes the node clock with the host clock.
- **Unbounded holds**: a crashed driver would pin Jobs until the product deadline.
- **A `final.executor` hold for repair**: repair's window (about 590 s over 7 planner steps) already exceeds the turn and restart bounds.

### Contradictions

Every procedure wait, and each restart's re-read, carries a row in `CONTRADICTIONS`. A row is a condition (object, condition type, reason) or a driver-state test. A wait checks its rows on every snapshot before success, and fails at once with `observed.contradiction` = `{object, childKey or goal, type, status, reason, message, lastTransitionTime}`. This failure is distinct from `timed out` and `stalled`. Rows read only the status of the wait's own Project's objects and the driver's own records, never a manager log.

- **Every wait** fails on Project `StageAdmissionEnabled` or `StageDispatchEnabled` `DisabledByManager`, on Project `StageReady=StageRuntimeUnavailable`, on Stage `StageAdmissionDisabled`, and on Task or Stage `StageDispatchDisabled`.
- **Every wait but the settlement (`quiet`) waits** fails on a Stage planner settled `Unknown`, or on Stage `Ready=StagePlannerUnknown`: such a planner never redispatches, so its Stage can never publish a revision. The settlement waits still check its charge.
- **Expected reasons** (`EXPECTED`) never fail. They include `failed`'s `TaskExecutorFailed`, `unknown`'s `TaskExecutorUnknown` after its deletion, relay's `TaskInfrastructureRetry`, late's `TaskIntegrationRecheckExhausted`, and right's `StageCheckHeld`. So do the transient holds (`NEVER`: `StageCheckHeld`, `StageRepairHeld`, `OutcomeIntentHeld`, `StageDispatchHeld`, `TaskAcceptancePending`, `StagePlanPending`, `RootStagesPending`, and the two acceptance-unverified reasons until their recovery is confirmed). The stall bound still covers these.
- `StageCheckObserved=True` is **not** a contradiction for the gate check wait. The product writes it when check dispatch is observed (`stage_task_admission.go`), so it is present on the success path.

### Teardown

A failed procedure records `procedure-failed`, keeps its log and objects, then deletes its own Project by UID (`teardown-delete`, also listed in `teardowns`). Only after the delete is accepted does it release its own unreleased holds (`fixture-release`, `reason=teardown`). A deleting Project creates, binds and starts no further Job, check or acceptance, so the release only lets held Pods answer while their Jobs are deleted. Release alone would leave the failed Project reconciling (failure-1's 35 stale-base reconcile errors). Teardown never takes the manager lock and touches only its own Project and holds. A procedure stopped by a run-level halt is preserved but not torn down: its delete could only fail on the halt, and cleanup removes every Project. Its Job-deletion burst can slow a survivor's outcome dispatch, and that latency event lists the teardown.

At run end, after the halt clears, the driver re-checks the node and namespace UIDs. If they match, it releases every unreleased hold of every selected procedure (`reason=run-end`), interrupts included, before restore and cleanup. If they do not match, it execs nothing and records `run-end-release-skipped`.

## What it checks

Each record in `evidence.json` `checks` carries the observed values and `PASS` or `FAIL`. A wait that times out or stalls is `FAIL` with `unobservable`.

### Budgets

Contradictions and the 150 s stall bound decide every wait. A wait over several Stage steps fails as `stalled` once its own Project's Jobs, Pods, executions and conditions stop changing for 150 s. The fingerprint is `qualify.progress`, shared with every driver's stall-checked wait: each execution's attempt, request, reservation, dispatch, bound Job, state and settlement; each Job its Project owns or an execution names, with its counts; each such Job's Pods, with their phase and every container's state; and each condition. Live a07-repair (sweep-4fb644c0) failed as stalled 47 s after its tournament planner's attempt 11 was reserved, which the earlier fingerprint (state and settlement) did not see. Budgets are backstops only, for work that keeps moving but never finishes, and progress never extends one. The set of stall-checked waits is unchanged from 87f2057a.

`a06` and `a07-accept` keep their hand-set budgets (2.5–6× their measurements): first check 360 s, step 180 s, outcome 240 s, held exit 180 s, settle 240 s. `billing-halt` uses the same constants, except for its two waits over several steps, which are derived like the concurrent ones with no R: billing fault window `B + 3S` (690 s) and held work acceptance `3S + A` (750 s).

The concurrent budgets come from one `MEASURED` table, taken from failure-1's Job timestamps, condition times and events:

| | Meaning | Seconds |
|---|---|---|
| B | apply → first planner Job | 30 |
| S | Job created → next dependent Job created (max of 13; median 84) | 140 |
| A | check or outcome complete → acceptance | 61 |
| G | executor exit → dependent check Job created, concurrent | 110 |
| C | unheld check created → complete | 47 |
| X | released hold → exit | 10 |
| R | what one manager restart adds to a straddling step | 110 |
| T | tournament round: 7 × 84 + (140 − 84) | 644 |
| O | last child accepted → outcome Job created: 13 alone; 310 contended (**defect-derived**) | 13 / 310 |
| F | final accounting | 112 |
| P0 | preflight → concurrent start | 580 |

Each backstop is `ceil30(1.5 × Σ components)`. A wait adds R for each other restarting procedure that can land inside it (`K`: relay 2, merge 2, stale 3, repair 2), plus one R for the first wait after the procedure's own restart. Restarts add their hard bounds unscaled (240 s turn + 120 s under the turn); both bounds live in `MEASURED` with the measurements, and `COMPONENTS` derives each wait's R terms from `K`.

| Wait | Components | O = 13 | O = 310 | failure-1 |
|---|---|---|---|---|
| relay retry | B + 3S + 2R | 1020 | 1020 | 256 |
| relay acceptance | S + A + 3R | 810 | 810 | 46 |
| relay Project acceptance | O + S + A + 2R | 660 | 1110 | unfinished at 240 |
| merge one-accepted | B + 4S + X + A + 2R | 1350 | 1350 | 456 |
| merge integration conflict | X + S + 3R | 720 | 720 | not reached |
| stale early acceptance | B + 4S + X + A + 3R | 1500 | 1500 | 443 |
| stale base | X + S + 3R | 720 | 720 | 36 |
| repairable | B + 4S + T + 2A + O + S + 2R | 2610 | 3060 | over 890 |
| repair acceptance | T + 3S + 2A + O + 3R | 2310 | 2760 | |
| repair exhaustion | O + S + A + 2R | 660 | 1110 | about 380 |
| settle | S + 2R (stale S + 3R) | 540 (720) | 540 (720) | |

**Run deadline.** The run deadline is `ceil30(P0 + 1.5 × repair's critical path + 240 + 120)`, where the critical path counts each restart once. That is 6210 s, or 7560 s with the contended O. It is at least P0 plus every other concurrent procedure's own path. A wait cut off by the run deadline fails as `<wait> timed out at the run deadline (backstop <n> s)`, so no timeout is ever unattributed. P0 was measured before `billing-halt` existed, so a run that selects it adds 1.5 × its own path: 8190 s, or 9540 s contended. The expected run without it is about 3500 s; `billing-halt` alone took 190 s on `b33d01ed`, install and cleanup included. The ceiling matters only for a slow but still moving tail, which can hold the node for up to about 2 hours, or 2.3 with `billing-halt`.

**O policy (ratified 2026-12-18: the strict default stays, and the product's outcome-dispatch latency is fixed rather than budgeted).** By default O is the single-Project measurement, 13 s. This fails closed: until the outcome-dispatch starvation under four Projects (`endpoint preflight inventory changed during observation`) is fixed, relay Project acceptance, repairable, repair-accepted and bounded-exhaustion are expected to fail. `--outcome-budget=contended-defect` opts in to 310 s, so that the rest of the matrix can still be qualified. `evidence.json` echoes the choice as `budgetPolicy`. In both modes, each wait that includes O records `outcomeDispatchLatency`: the last child's acceptance time to the outcome Job's creation time, both API server times. Relay's Project acceptance records it on `fault-injected`, the check that follows it. Any latency over 60 s is an `outcome-dispatch-latency` event that lists every `teardown-delete` and `manager-restart` inside it. Both are placed by their API server time (the Project's `deletionTimestamp`, the new manager Pod's `creationTimestamp`), so the comparison stays on one clock; an event whose API server time could not be read is listed under `unplaced`, never placed by the driver's clock. `evidence.json` surfaces these events at top level even when every check passes.

**Holds.** Each concurrent-group hold lasts 17 held requests × 45 s = 765 s. Executors make 15 reads, the write and the final reply. Checks make 16 rounds and the verdict. That is 17–18 agent turns, within the 20-iteration default and far below `RECURSION_LIMIT` 100. 765 + 60 s grace fits both the 900 s check and the 1200 s executor wall clocks, read from source by the fit test. Each hold must outlive its span to release, computed from measured maxima:

| Hold | Span | Seconds | Margin |
|---|---|---|---|
| `left.executor` | S + 2R + 30 | 390 | 375 |
| `early.executor` | S + 3R + 30 | 500 | 265 |
| `late.check` | X + G + C + A + 3R | 558 | 207 |
| `right.check`, to the restart's delete | 4 + X + G + C + A + 2R + 240 + 4 | 696 | 69 |

`fixture-hold` lines carry a per-hold `seq`. When `right.check` is released after the restart, the driver reads the highest `seq` at arrival. Every held request ends by itself after 45 s and the next one is held again, so a round running out between arrival and release is routine (often one in an ordinary run) and is only counted (`expiredCount`). `holdState` is `expired` only when the hold's final request (`finalRequest`, the verdict: request 17) answered unreleased, whether before or after the arrival; that is the event that would cut the 69 s margin. Otherwise it is `released`. Either way an expiry after the delete is reported rather than failed. **This departs from the design's text; the human ratified this reading on 2026-12-18.** The design calls the hold `expired` when any unreleased line follows the watermark. Because rounds run out routinely, that reading would report `expired` in ordinary runs. The literal reading is still in the record as `expiredCount > 0`, so ratifying either reading needs no new run. G and C come from one run (6 and 7 samples); each live run should add its samples so `MEASURED` can be re-derived.

### A06 `a06-failure`: failure holds, sibling progress, exact resume

Five Tasks: `blocked` (its check is held, then answers BLOCKED), `failed` (its executor writes outside `declaredOutputPaths`), `unknown` (a held executor that is never released), `sibling` (a held executor) and `dependent` (depends on `failed`).

| Check | Assertion |
|---|---|
| `status-denied` | While the blocked check and the sibling executor both run, `projects/status` is removed from the manager ClusterRole this run installed. `kubectl auth can-i` answers `no` for patch and update. After the check container exits, the Project status stays unchanged for 40 s |
| `restart-while-denied` | The manager Pod is deleted by UID and a new one becomes Ready. The Project status is unchanged for another 40 s and still equals the status read right after the denial |
| `rbac-restored` | The role's rules are byte-identical (SHA-256) to the originals, and `can-i` answers `yes` |
| `blocked-hold` | Task and Project `VerifyHalt` are True with `StageVerificationBlocked` and the same message. Project `StageReady` is held with the same reason. The check is the one that ran during the denial. The advertised `tide resume` command is exactly the one built from the Task status |
| `sibling-progress` | The sibling executor that was running at the denial exits 0 after the denial time, then settles `Completed` with the same execution ID and Job UID |
| `stale-resume-refused` | `tide resume` naming the executor's ID instead of the check exits nonzero. The hold is unchanged and no `tideproject.k8s/stage-verify-resolution` annotation appears |
| `exact-resume` | The exact command exits 0 with `released task/`. Both holds become `StageVerificationResolved`, and the annotation names the check ID |
| `sibling-accepted` | The sibling reaches `TaskAccepted` |
| `failed-executor` | `StageReady` is `TaskExecutorFailed` with `failed with blocked`, and the execution settled `Failed` |
| `unknown-executor` | The slow executor's Job was deleted by UID while its Pod ran. It settled `Unknown` once under the same ID, with one receipt, and reports `TaskExecutorUnknown` |
| `dependent-held` | No execution and no Job. `StageDispatchReady` is False with `StageDispatchHeld` and a missing-prerequisite-acceptance message |
| `blocked-unaccepted` | The release grants no acceptance to the blocked Task, the root Stage or the Project |
| `no-duplicate-executions` | Every settlement receipt in the native repository has a unique execution ID and Job UID, and no Task settled its executor twice |
| `exact-settlement` | After all work is quiet, every receipt has an integer settled charge. They sum exactly to `costSpentCents`, nothing is pending, and each current execution in status equals its receipt |

### A07: tournament, repair, integration, retry

| Procedure | Check | Assertion |
|---|---|---|
| `a07-relay` | `retry-prepared` | The fixture resets the first check's TCP connection, and the Task shows `TaskInfrastructureRetry` or a second check |
| | `restart` | The manager Pod is replaced during the retry, which has not settled; the sub-point (`pre-bind`, `bound-no-pod`, `in-flight`) is recorded |
| | `retry-accepted` | Check attempt 2 of the same executor accepts the Task with a new check ID and Job |
| | `fault-injected` | The fixture log has exactly one `transport-reset`. The receipts show attempt 1 `Failed`, then attempt 2 `Completed` |
| `a07-repair` | `repairable` | The tournament Stage (`n=2`, two seats, dominance) gets REPAIRABLE and asks for repair (`StageRepairRequested`, `StageRepairPlanning` or a planner targeting revision 2) |
| | `restart` | The manager Pod is replaced during repair |
| | `repair-accepted` | The Stage is accepted at admitted revision 2 by evaluation attempt 2 |
| | `bounded-exhaustion` | A sibling Stage with `maxRepairAttempts: 0` ends in `StageRepairExhausted` after one evaluation and no repair planner |
| | `tournament-rounds` | Planner receipts are exactly 7 Jobs (`n(1+k)+1`) for each of revisions 1 and 2, plus two outcome receipts |
| `a07-merge` | `one-accepted` | Of two siblings writing the same line of `shared.txt`, exactly one, `left`, is accepted first |
| | `restart` | The manager Pod is replaced before the second integration |
| | `conflict-held` | The other sibling reports `TaskIntegrationIncomplete` and stays unaccepted for 40 s while the first stays accepted |
| `a07-stale` | `early-accepted` | The fast sibling is accepted |
| | `stale-base-recheck` | The slow sibling's attempt-1 check was requested before the fast sibling's acceptance, and the moved base was either refused (`TaskIntegrationRecheckExhausted`) or rechecked (attempt 2). Records `consumesInfrastructureAttempt` under `maxInfrastructureAttempts: 1`: `true` if refused, `false` if rechecked. This records what happens and does not enforce a policy. Acceptance on attempt 1 means the window was never exercised, which is a `FAIL` |
| `a07-accept` | `status-denied` | While the gate check runs, `tasks/status` is withdrawn. After the check exits, the Task status is unchanged for 40 s and not accepted |
| | `restart-while-denied` | A new manager Pod starts while the denial holds, and the Task status stays frozen |
| | `rbac-restored` | The rules are byte-identical to the originals |
| | `accepted-once` | The same check ID and Job complete the acceptance, with one check receipt and one `task-acceptances` reference |
| | `project-accepted` | The root Stage and the Project are accepted |

Every A07 procedure also ends with `no-duplicate-executions` and `exact-settlement`, as in A06.

### `billing-halt`: provider out of credit

The fixture answers one Task's executor with the response an OpenAI account without credit gives. No provider account is used and nothing is spent. The response is plain provider output: the real credproxy classifies it, the real worker reports it and the manager halts the Project. The fixture never sets `X-Tide-Billing-Halt` or the `billing-halt:` reason prefix.

The root plans one child Stage, `lane`, with an executor limit of 2 and three equal independent Tasks. Whichever two take the slots become `exhausted` and `running`, and the third is `queued`. When the refused executor settles, its slot frees and only the halt still holds `queued`.

| Check | Assertion |
|---|---|
| `work-in-flight` | Two lane executors run unsettled. The third Task has no execution and is held only by the lane's executor limit. The Project's executions and Jobs are recorded as the baseline |
| `billing-halted` | `BillingHalt` is True with `CreditBalanceTooLow`. Its message names the refused execution and `tide resume billing-halt --namespace <namespace> --billing --project-uid <Project UID>`. The other executor still runs |
| `provider-exhausted` | The fixture logged one `credit-exhausted` refusal, the `tide-credproxy` log of that Pod has one classification line for `/openai` and status 429, and the worker's termination message starts with `billing-halt:` |
| `running-settled` | Released under the halt, the running executor settles `Completed` as the same execution and Job with its own archived charge. The refused one settles `Failed`. All receipts sum to the Project charge |
| `quiet-while-halted` | The settled Task's check and the queued executor both report `BillingHalt execution hold`. Over the quiet window no Job or execution outside the baseline exists, and the condition does not change |
| `wrong-uid-refused` | `tide resume` with the lane Stage's UID exits nonzero with `which is not incarnation`. The halt is unchanged and no `tideproject.k8s/billing-resumed-at` annotation appears |
| `exact-resume` | After the fixture is switched back, the command read from the condition message exits 0, `BillingHalt` is False with `BillingResumed` and the annotation is set |
| `held-work-completed` | The held check and the queued executor and check start with new executions and Jobs, complete, and both Tasks are accepted. The running executor did not repeat |
| `exhausted-attempt-final` | The refused execution is still the Task's only receipt and Job, sent no request after the switch back (which would have succeeded), and has no check. The Task reports `TaskExecutorFailed`, and the Task, both Stages and the Project are unaccepted |

It also ends with `no-duplicate-executions` and `exact-settlement`. From the switch-off to the resume, every wait on the Project fails at once on an execution or Job outside the baseline. If the halt never appears, a `billing-halt-missing` event keeps what the fixture, credproxy and worker each reported before teardown removes the Pod.

Rejected alternatives:

- **Refuse every request**, as a real empty account would: the running executor would fail too, and nothing would show that running work completes and settles under the halt.
- **A dependent Task as the undispatched work**: its missing prerequisite would hold it with or without the halt.
- **A fixed refused Task**: the three Tasks race for two slots, so the named one might be the one without a slot.

## Overlay and fixture

- The post-renderer, webhook scope and certificates are the ones from `../stage-rollback-qualification`, and the webhooks select only this run's namespace.
- The values add `subagent.tournament.levels.stage` and turn on both Stage switches. Install checks that the manager runs with both switches and with this exact panel.
- The reviewed fixture ConfigMap gains `fault_server.py`, and the inference Deployment runs that script instead of `launcher.py`. Its SHA-256 is in the `installed` event. Every fault it injects is logged as one `{"event": "fixture-fault", ...}` line.
- Quiet windows (`unchanged`: A06 and A07-accept's status while denied and after the restart, A07-merge's conflicted Task, billing-halt's Jobs and executions) are 40 s only to outlast the controllers' 30 s poll; `--quiet-seconds` shrinks them once that backstop is gone. Requests the fault layer does not claim reach the reviewed endpoint without its pacing sleeps.
- Fault windows are holds, not fixed delays. A held request waits until the driver creates `/tmp/fixture-releases/<task>.<executor|check>` in the fixture container (`kubectl exec`, recorded as a `fixture-release` event), then every request of that hold answers at once. Each held request ends by itself after 45 s, below the worker client's 60 s timeout, so a lost release ends after the hold's rounds. Every held request logs one `fixture-hold` line.

| Hold | Released when |
|---|---|
| `blocked.check`, `sibling.executor` | `projects/status` is denied and `can-i` answers `no` |
| `unknown.executor` | never: its Job is deleted while it waits |
| `gate.check` | `tasks/status` is denied and `can-i` answers `no` |
| `left.executor` | `right`'s check Pod runs, so that check starts on the base without `left` (765 s) |
| `right.check` | `left` is accepted and the manager has restarted (765 s) |
| `early.executor` | `late`'s first check Pod runs, so that check starts on the base without `early` (765 s) |
| `late.check` | `early` is accepted (765 s) |
| `<exhausted>.executor` | both slots are taken and that Task's provider is switched off (765 s) |
| `<running>.executor` | the Project is halted (765 s) |
| `<queued>.executor` | the wrong resume was refused, just before the exact one, so it never waits |

`/tmp/fixture-releases/<task>.exhausted` is a provider switch, not a hold. While it exists, that Task's executor requests get HTTP 429 with the `insufficient_quota` body and log one `credit-exhausted` fault each. The driver creates it before it releases the refused executor and removes it before it resumes. A test pins the served status and body to a row that `TestIsOpenAIQuotaExhaustion_Classifies429Bodies` accepts.

## Cleanup

Withdrawn status permissions are restored before cleanup, on every exit path, after every procedure thread has stopped. Cleanup is the base one: Projects first, so their manager can settle them, then the webhooks, the namespace and every recorded cluster object, each by UID. If a run is interrupted:

```sh
scripts/stage-qualification-failure/failure.py cleanup --kubeconfig ... --context ... --node-uid ... \
  --namespace tide-fq-1 --image ... --tide ... --root /absolute/retained/evidence-directory
```

A role left denied by an interrupted run is removed together with the release.

## Not covered

- **A REPAIRABLE Task check with bounded Task-level repair.** `TaskCheckRepairable` holds the Task, but Task work never repeats within its admitted revision (`internal/controller/stage_task_admission.go`). Only a reviewed replacement of the containing Stage repairs it, so bounded repair is qualified at the Stage level (`a07-repair`).
- **A denied Stage acceptance patch.** `a07-accept` withdraws `tasks/status` (Task acceptance). Stage acceptance is written by the same manager through `stages/status`, and that variant is not exercised.
- **Relay drops on planner or executor traffic.** The worker classifies transport retries only on the Task check path. Only that path is dropped.

Fixture assumptions that only a live run can confirm:

- The reducer's `round.merge[].proposal` string is the emission the fixture returns.
- The check checkout's `git diff HEAD^1 HEAD` shows `+fixture <key>`.
- A TCP reset reaches the worker as `httpx.ReadError`, which is a `NetworkError`.
- Tournament planner settlements are archived under `refs/tide/stage-planner-settlements/`.
- The executor concurrency is high enough that the blocked check and the slow sibling run at the same time.
- The 429 body reaches the worker as an SDK status error that keeps the credproxy's response header, and the failed Pod still serves its `tide-credproxy` log when the halt is observed.
