# Stage failure, repair and retry qualification

`failure.py` runs acceptance procedures A06 and A07 against the shipping Helm chart and the `tide` CLI. The default command is inert. It calls no model. Every role talks to the reviewed deterministic endpoint in `../stage-cpu-comparison`, which `fault_server.py` wraps. The wrapper claims only the requests of this run's goals (`FAILURE_*`) and passes everything else, tournament seats included, to the unchanged reviewed handler.

The installation, ledger, deadline, evidence scrub and UID-guarded cleanup come from `../stage-rollback-qualification/qualify.py`, which `failure.py` loads by path. Neither of those directories is changed: the CPU comparison hashes its own files.

## Requirements

The same requirements as `../stage-rollback-qualification/README.md`, plus:

- The manager image must ship `git` and `sh`. Settlement receipts are read from the native repository inside the manager Pod.
- About 35 minutes on a 4 CPU / 6 GiB node with 45 s Stage steps. `a06` and `a07-accept` run alone, one after the other; `a07-relay`, `a07-repair`, `a07-merge` and `a07-stale` then run together (see Schedule).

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
  --image push=REF@sha256:DIGEST --image reporter=REF@sha256:DIGEST \
  --image import=REF@sha256:DIGEST --image stub=REF@sha256:DIGEST \
  --image git-http=REF@sha256:DIGEST
```

Add `--procedure a07-relay` (repeatable) to run a subset. The run has one 80 minute deadline, and each wait has its own budget (see Budgets). Exit 0 means every declared check of every selected procedure passed, no denial is outstanding and cleanup finished. A procedure stops at its first failed check; the others go on. Every check it never reached is recorded as `FAIL` with `the procedure stopped before this check`.

### Schedule

| Order | Procedures | Why |
|---|---|---|
| 1 | `a06` alone | It removes `projects/status` from the manager role, which every other Project needs to progress |
| 2 | `a07-accept` alone | It removes `tasks/status`, which every other Project, `a06` included, needs to progress |
| 3 | `a07-relay`, `a07-repair`, `a07-merge`, `a07-stale` together, one thread each | Each reads only its own Project, Tasks, Jobs, receipts and fixture holds |

What keeps the concurrent procedures exact:

- **Restarts take turns.** `a07-relay`, `a07-repair` and `a07-merge` each restart the shared manager. Restarts and the in-Pod receipt reads hold one lock, so each restart deletes exactly the Pod it read and no receipt read meets a Pod being deleted. Each restart records its Pod UIDs and how long it waited for its turn in a `manager-restart` event, and each check records its time, so a check can be placed against every restart. A restart by another procedure can only delay a Project, never change what its checks assert; a restart that did would be the product defect `a07-*` `restart` exists to catch.
- **Every outgoing manager log is kept** as `manager-<podUID>.log` before the Pod is deleted, since a later failure in another procedure would otherwise find that log gone. A failed procedure still keeps `<procedure>-manager.log` and `<procedure>-objects.json`.
- **The fixture is shared but keyed.** `fault-injected` counts only `transport-reset` events for the `relay` Task, which only `a07-relay` has. Each hold is named after one Task and released once.
- **The fixture endpoint has 8 slots.** The reviewed fixture registers 3, which would queue concurrent Jobs behind held windows; the overlay widens it for this driver only.
- **Deadlines are per thread** and share the run deadline. An interrupt halts every procedure before restore and cleanup run. Checks are reported in declared order, whatever order they finished in.

## What it checks

Each record in `evidence.json` `checks` carries the observed values and `PASS` or `FAIL`. A wait that times out or stalls is `FAIL` with `unobservable`.

### Budgets

Each wait's budget is about 2-3x what it took in a passing run with 45 s Stage steps, never more than the former 900 s. A wait over several Stage steps also fails as `stalled` once its own Project's Jobs, Pods, executions and conditions stop changing for 150 s, which is over three steps and one manager restart. Progress never extends a budget.

| Budget | Seconds | Waits |
|---|---|---|
| First check | 360 | A06 fault windows, `relay` retry, `gate` check Pod (stall-checked) |
| First acceptance | 360 | `merge` and `stale` first acceptance (stall-checked) |
| Step | 180 | holds and releases after restore or resume, sibling exit, gate acceptance |
| Outcome | 240 | sibling and relay acceptance, Project acceptance, integration conflict, stale base, bounded exhaustion (stall-checked) |
| Held exit | 180 | a released check exits in seconds; a lost release ends after 4 held rounds of 45 s |
| Settle | 240 | `exact-settlement` quiet work (stall-checked) |
| Tournament | 900 | `repairable` and `repair-accepted`: a 7-Job round, a Task and an evaluation each (stall-checked) |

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
| | `restart` | The manager Pod is replaced during the retry |
| | `retry-accepted` | Check attempt 2 of the same executor accepts the Task with a new check ID and Job |
| | `fault-injected` | The fixture log has exactly one `transport-reset`. The receipts show attempt 1 `Failed`, then attempt 2 `Completed` |
| `a07-repair` | `repairable` | The tournament Stage (`n=2`, two seats, dominance) gets REPAIRABLE and asks for repair (`StageRepairRequested`, `StageRepairPlanning` or a planner targeting revision 2) |
| | `restart` | The manager Pod is replaced during repair |
| | `repair-accepted` | The Stage is accepted at admitted revision 2 by evaluation attempt 2 |
| | `bounded-exhaustion` | A sibling Stage with `maxRepairAttempts: 0` ends in `StageRepairExhausted` after one evaluation and no repair planner |
| | `tournament-rounds` | Planner receipts are exactly 7 Jobs (`n(1+k)+1`) for each of revisions 1 and 2, plus two outcome receipts |
| `a07-merge` | `one-accepted` | Of two siblings writing the same line of `shared.txt`, exactly one is accepted first |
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

## Overlay and fixture

- The post-renderer, webhook scope and certificates are the ones from `../stage-rollback-qualification`, and the webhooks select only this run's namespace.
- The values add `subagent.tournament.levels.stage` and turn on both Stage switches. Install checks that the manager runs with both switches and with this exact panel.
- The reviewed fixture ConfigMap gains `fault_server.py`, and the inference Deployment runs that script instead of `launcher.py`. Its SHA-256 is in the `installed` event. Every fault it injects is logged as one `{"event": "fixture-fault", ...}` line.
- Fault windows are holds, not fixed delays. A held request waits until the driver creates `/tmp/fixture-releases/<task>.<executor|check>` in the fixture container (`kubectl exec`, recorded as a `fixture-release` event), then every request of that hold answers at once. Each held request ends by itself after 45 s, below the worker client's 60 s timeout, so a lost release ends after the hold's rounds. Every held request logs one `fixture-hold` line.

| Hold | Released when |
|---|---|
| `blocked.check`, `sibling.executor` | `projects/status` is denied and `can-i` answers `no` |
| `unknown.executor` | never: its Job is deleted while it waits |
| `gate.check` | `tasks/status` is denied and `can-i` answers `no` |
| `left.executor` | `right`'s check Pod runs, so that check starts on the base without `left` |
| `right.check` | `left` is accepted and the manager has restarted |
| `early.executor` | `late`'s first check Pod runs, so that check starts on the base without `early` |
| `late.check` | `early` is accepted |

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
