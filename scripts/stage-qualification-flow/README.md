# Stage flow qualification (A08, A09, A10)

`flow.py` drives acceptance procedures A08, A09 and A10 from
`docs/design/tide-reimagined/current-acceptance.md` against one dedicated
single-node cluster. Every action goes through the shipping chart, the `tide`
CLI, the dashboard API or a UID-preconditioned deletion. No model is called —
every dispatch uses the reviewed deterministic endpoint from
`../stage-cpu-comparison`.

Installation, identity checks, the post-renderer overlay (namespace-scoped
webhooks, local certificates), the `created.json` ledger, fail-closed
`evidence.json` and UID-exact cleanup are imported from
`../stage-rollback-qualification/qualify.py`.

## Fixture holds

The inference Deployment serves `flow_server.py`, a layer over the reviewed
endpoint (loaded unchanged) that reuses `../stage-qualification-failure/fault_server.py`
for its holds. It replaces only the reviewed pacing sleep: where the reviewed
endpoint sleeps (12 s per executor request, 17 s for `INSPECT_WORKTREE`, 2 s for
every planner, outcome and check request), each request waits on a hold the
driver releases with `kubectl exec`, and any other request answers at once. A
held request ends by itself after `HOLD_SECONDS` (45 s, below the worker's 60 s
timeout), so an INSPECT executor left unreleased still ends within eight such
requests. Every response is the reviewed endpoint's own.

Executor holds start closed. The planner, outcome and check seats start open,
so planning and verification run unpaced; a procedure closes a seat only where a
check reads a window from a Job in flight:

| Seat | Closed | Opened |
|---|---|---|
| `planner.seat` | A10, before the outage Project is applied | once every manager is stopped, so the root planner is still running then and completes unobserved |
| `check.seat` | A09, before the verification Project is applied | after the manager restart, so the first Task check holds the verifier limit across it |
| `outcome.seat` | A09, at that restart | once an outcome holds on the verifier limit, or after `2 × HOLD_SECONDS` without one: the first branch's outcome occupies the limit while the other branch's waits |

The 2 s pacing these seats replace made both windows a race: a planner could
finish before the stop, and the outcome hold went unobserved on flow-b8f91126.

| Hold | Serves | Held until |
|---|---|---|
| `inspect.executor` | the reviewed `PARALLEL_DEPTH_FIRST` executor | A08: Draining is observed. A09 verification Project: both branch executors are bound. A10 outage: the manager is stopped after the bind-continuity window. Open for A10's reservation Project. |
| `culled.executor` | A08 revision 2 (`FLOW_HOLD:culled` in its reviewed prompt) | never: the cull deletes its Job |
| `plain.executor` | every other executor | A09 execution Project: the deleted holder settles, since its container can outlive its deleted Pod. A09 verification Project: both branch executors are bound. Open elsewhere. |

Each procedure sets the holds it depends on before its first Project, so a
procedure run alone starts from a known state.

A settlement wait whose Project stays quiet, with the same receipts, acceptance,
conditions and accounting problems for 45 s (longer than the controllers' 30 s
requeue) while budget and history were read on every poll, fails at once with
that observation instead of at the 600 s step bound.

Quiet windows (`--quiet-seconds`, default 45) exist only to outlast that 30 s
requeue: the A09 execution Project's unaccepted settlement, A10's bind-continuity
window and the failure verdict above. They shrink with the flag once no
controller relies on a periodic requeue. Every other wait reads again the moment
a watched Project, Stage, Task, Job or Pod in the namespace changes, or after
2 s without a change.

An A08 branch or join acceptance wait fails at once, recording the condition,
when its Stage or a member at its current revision shows a fail-closed result:
`TaskIntegrationRecheckExhausted`, `VerificationLoopExhausted`,
`TaskExecutorUnknown`, `TaskCheckUnknown`, `StagePlannerUnknown` or
`StageOutcomeUnknown`. Members of a superseded revision keep their last
conditions and never stop a wait.

## Running

The default command is inert — it prints the check catalog and the driver's
own SHA-256:

```
python3 -B scripts/stage-qualification-flow/flow.py
```

A live run needs every identity explicitly and a fresh evidence directory:

```
python3 -B scripts/stage-qualification-flow/flow.py execute \
  --kubeconfig /abs/kubeconfig --context kind-qualify --node-uid <node metadata.uid> \
  --namespace tide-flow --tide /abs/bin/tide --root /abs/evidence/flow-<date> \
  --image manager=REF@sha256:… --image dashboard=… --image worker=… --image credproxy=… \
  --image push=… --image reporter=… --image import=… --image stub=… --image git-http=…
```

Build and pin the `--image` set, and the `tide` binary, with
`hack/qualification/ship-build.sh` and `ship-bind.sh` (see
`hack/qualification/README.md`); each `pins/ROLE.pin` names one `--image`.

`--procedure A08` (repeatable) narrows the run. `cleanup --root <dir>` with the
same identity flags removes a retained run by UID. Plan digests for reviewed
rescope replacements come from `./plandigest`, which mirrors
`internal/stage/rescope.go`'s own resolution. `--plan-digest /abs/path` runs a
prebuilt helper (the sweep builds one for all its shards); without it, Go must
be on `PATH` and the helper is built into the run root before the run's
deadline starts. Rejected: building it beside the install under the run
deadline, which a cold build on a loaded host lost (sweep-4fb644c0 A08).

The run takes up to three hours, one absolute deadline shared by every step.
The state is `PASS` only if every catalogued check was recorded exactly once
as `PASS` and cleanup removed everything. A check that was never observed is
`FAIL`.

## Checks

| Procedure | Check | Asserts |
|---|---|---|
| A08 | drain-requested | CLI dry-run previews, `--force` records `spec.rescope` with this request ID and mode `drain` |
| A08 | drain-keeps-inflight | `status.rescope.state=Draining` while the same Job UID, Pod UID and container ID run, with no deletion |
| A08 | drain-settles-known | drained receipt `Completed`, settled with integer cents, one Job UID ever, `unknownCostDispatches=0` |
| A08 | drain-complete | rescope `Complete` at revision 2; old Task UID retained; one new Task at `stageRef.revision=2`; `superseded[]` = drain |
| A08 | join-pinned | join still pins the left branch at revision 1, holds with `PrerequisiteRevisionChanged`, nothing dispatched |
| A08 | cull-terminates | `--mode cull` to revision 3 deletes the running Job; receipt `Unknown` charged its reservation; unknown = 1 |
| A08 | cull-complete | `Complete` at revision 3; `superseded[]` = drain, cull; one revision 3 Task |
| A08 | sibling-unaffected | right branch accepted; every receipt in its subtree `Completed` on one Job UID |
| A08 | join-recovers | the left branch is observed accepted at its culled-to revision; a CLI rescope then re-pins the join to both accepted branches; join accepted at the next revision |
| A08 | accepted-exact | Project `StageProjectAccepted`; exact settlement with unknown = 1 |
| A09 | planner-hold | `PlannerIntentReady=False/PlannerIntentHeld`, exact planner-limit message, another planner occupying |
| A09 | executor-hold | `StageDispatchReady=False/StageDispatchHeld`, `ancestor Stage <root> executor concurrency is full`, another occupant |
| A09 | taskcheck-hold | `StageCheckReady=False/StageCheckHeld`, verifier-limit message, another verifier occupant |
| A09 | outcome-hold | `OutcomeIntentReady=False/OutcomeIntentHeld`, verifier-limit message, another verifier occupant outside the held Stage's own subtree |
| A09 | limits-invariant | in every snapshot, occupants ≤ limit for each limited role (controller counting rules) |
| A09 | lost-job-unknown | manager stopped, holder's running Job deleted by UID; restarted manager settles it `Unknown` at its reservation; unknown = 1 |
| A09 | restart-preserves-limits | after each restart, held work's `dispatchStartedAt` ≥ its holder's `finishedAt` |
| A09 | exact-settlement | both Projects exact (unknown 1 and 0); the verifier Project accepted |
| A10 | reservation-interrupted | manager killed (grace 0) while a receipt is reserved but undispatched; still reserved with no live leader; completes on one Job |
| A10 | bind-interrupted | manager killed while bound; for a full requeue period after the new leader, same Job, Pod and container; completes once |
| A10 | completion-before-settlement | managers stopped while the planner runs; Job completes unobserved; settles `Completed`, known, one Job |
| A10 | ttl-before-observation | managers stopped; completed executor Job deleted by UID before observation; settles `Completed`, known, one Job |
| A10 | single-dispatch | no execution ID ever showed two Job UIDs or two settled charges |
| A10 | exact-settlement | both Projects accepted and exact with unknown = 0 |

Exact settlement means: every receipt terminal, settled, integer-charged and
uniquely identified; receipts sum to `status.budget.costSpentCents`; no
`pendingUsage`; `unknownCostDispatches` and the count of `Unknown` receipts both
equal the expectation; `Unknown` charges ≥ their reservation; and the dashboard
budget shows `reservedCents=0`, `reservationCount=0`, `recordedCents` equal to
the Project charge, and role attribution covering it with no unattributed cents.

A wait ends as soon as its result can no longer change. An acceptance wait
fails at once on a fail-closed condition in its current subtree; a failed
outcome (`StageOutcomeFailed`) or exhausted repair (`StageRepairExhausted`)
counts only at the Stage's current generation, since a rescope can replace it.
A quiet Project with an accounting problem fails once it stays unchanged for
`QUIET_SECONDS` (45 s). A dashboard read that keeps failing with the same
cause on an accepted, quiet Project fails after `UNOBSERVABLE_SECONDS` (120 s),
not at the step bound; an intermittent or changing cause still waits it out.

## Known gaps — these checks are expected to FAIL or are not covered

- **A08 join-recovers needs the proposal fetch.** The join replacement names
  runtime Stage UIDs, so it is authored after the run starts and pushed to a
  branch descending from the Project base. `tide rescope --replacement-ref`
  makes the manager retain that commit through a tide-push `fetch-proposal`
  Job without moving the run branch. A candidate image without that Job (or
  with Stage admission disabled) refuses the rescope, and the check fails
  with the `StageProposalRetained` reason as evidence.
- **A09 outcome-hold rests on one handoff race.** An outcome held on its own
  children's absent acceptance receipts never reaches the verifier limit, so a
  tasks-mode root's outcome cannot contend with its own Task checks. The
  verification Project is therefore a stages-mode `PARALLEL_DEPTH_ROOT` root
  with `verifier=1` and two independent branches: `shallow` (one INSPECT
  Task) and `deep` (three nested Stages over one Task), with `join` after both.
  Both branch executors are released together once both are bound, so their
  checks and the deep branch's three outcomes queue on the one slot. The wait
  for both bindings spans four sequential planner levels; it is stall-checked
  against the Project's progress with a 1800 s ceiling, not a fixed step bound
  (sweep-4fb644c0 missed a fixed 600 s while every level moved). When a check
  or outcome settles, the sibling waiter is woken at once while the settled
  branch's next outcome must first see its acceptance receipt, so the waiter
  usually takes the slot and the outcome holds against it. A run in which every
  newly eligible outcome wins its handoff observes no contended outcome hold and
  fails the check. Work below a held Stage never counts as its contention: a
  stages-mode parent reaches the limit while its own last child verifies.
- **A10 ttl-before-observation is a simulation.** Native Stage Jobs carry no
  `ttlSecondsAfterFinished` (`internal/dispatch/podjob/jobspec.go`), and manager
  startup strips any patched TTL. Expiry is reproduced by the same deletion the
  TTL controller performs, while no manager runs.
- **A10 reservation-interrupted is opportunistic.** The reservation and
  `dispatchStartedAt` are written in one reconcile pass. The driver polls and
  kills on first sight, retrying on each new execution, and passes only if the
  receipt was still reserved once no leader remained.
- **Not covered:** the full A10 matrix over every write, acknowledgement and
  refund boundary; only the named reservation, bind, completion and TTL
  boundaries are exercised.

## Retained evidence

Cleanup removes the namespace, so the driver keeps what a diagnosis needs in the evidence directory first:

| File | Written | Holds |
|---|---|---|
| `PROCEDURE-manager-POD_UID.log` | at a procedure's first failure, once: a recorded failed check (kept as it is recorded, before the procedure retires a Project or restarts a manager), a raised failure, or a driver defect that then ends the run | each manager Pod's whole log (`--tail=-1`) |
| `PROCEDURE-manager-POD_UID-previous.log` | the same, when that Pod's manager container restarted in place | the previous container's log (`--previous`) |
| `PROCEDURE-objects.json` | the same | every Project, Stage, Task and Job in the namespace, with status and conditions |
| `PROCEDURE-pod-POD_UID.log` | the same, for each Pod of a `Failed` outcome, check or executor Job in that snapshot | every container's log, init containers included (`--all-containers --prefix --tail=-1`); `-previous.log` too when a container had restarted |
| `manager-POD_UID.log` | before A09 and A10 kill or stop a manager Pod | the outgoing Pod's whole log; `manager-POD_UID-previous.log` too when its container had restarted |

A failed procedure also records `diagnosis`, `manager-restarts` and one `worker-log` event per kept worker Pod. A part that cannot be read is a `preserve-failed` event (an outgoing log a `manager-log-lost` event); neither replaces the procedure's own failure. Each log read is bounded at 32 MiB.

## Tests

Offline only. No cluster, Helm, image or model is contacted; git is real.

```
python3 -B -m unittest discover -s scripts/stage-qualification-flow
go test ./scripts/stage-qualification-flow/plandigest/
```

The A10 tests run the real procedure against a virtual-time namespace simulator.
Each fault (skipped reservation write, late kill, unknown TTL classification,
restarted container, second Job, wrong charge) must fail its own check.
