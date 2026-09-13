---
id: posture-backlog-260913
created: 2026-09-13
status: open
production_gate: BLOCKED
---

# Recorded posture backlog — 2026-09-13

Three adversarial sweeps (torn-write class, retryable-forever class, operator
production posture) ran against the whole tree after the F-74/F-75 closeouts.
They surfaced substantially more than the findings list contained, which is
itself the lesson: an empty findings list recorded only the bugs a lap had
happened to trip, never a systematic sweep.

Seven findings were verified and fixed on 2026-09-13 (F-76 through F-82) — see
"What was fixed" at the end. Items already fixed are marked **[FIXED]** inline
below so the structural grouping stays readable; everything unmarked is
**recorded and open**. The point of this file is that none of it stays
invisible. Items are grouped by the structural cause they share, because
fixing the cause is cheaper than fixing the instances.

## Latest verification — F-92 fixed; F-93 open

**[FIXED — F-92]** Lap 16 observed three concurrent verifier Jobs against cap
two. Cached count-then-create had no serialization. A shared per-project lock
and authoritative Job reads now protect every verifier admission tier.
Independent mutations reproduce both failure mechanisms; unit, race and lint
checks pass. Lap 18 passed the live cap case (max 2, drain 0), three-seat panels,
tournaments and all-level filters. See [F-92](debug/verifier-cap-race.md).

**[OPEN — F-93]** Lap 18 is still RED (MAKE_EXIT=2, Kind 36/37): the
chaos-resume release-writer helper Job never reported Complete within the
120s observer budget. Containerd timed out repeatedly during its startup;
kubelet reported 48s startup against a 60s Job deadline. The terminal Job
reason was lost to TTL/namespace cleanup, so the cause remains unconfirmed.
Capture Job/Pod status BEFORE deletion on the next focused investigation;
do not silently retry away the failure or widen a timeout on a hypothesis.
See [F-93](debug/chaos-release-writer.md).

## Structural cause 1 — child-succession has no failure or exhaustion arm

Every "children not yet satisfied" answer routes to the same unbounded
`RequeueAfter: 5s`, whether the shortfall is genuinely in flight or
authoritatively permanent. Boundary-push and wave-integration both solved this
with a `.status` attempt tally plus a declared terminal; succession has
neither.

- **[PARTLY FIXED — F-85, `4818f2a9`]** A **Failed** child leaves Milestone/Phase polling forever
  (`milestone_controller.go:1074`, `phase_controller.go:988`);
  `boundarySatisfiedBy` accepts only Succeeded/Culled and nothing rolls a child
  failure up. Human-only escape — which is DELIBERATE (`tide resume
  --retry-failed` resets Failed levels at all four kinds, and auto-failing the
  parent would cascade a recoverable stall into a terminal one). What was
  actually broken was visibility: planner-level failures raise no FailureHalt,
  so the only trace was a V(1) log. F-85 adds `ConditionSuccessionBlocked`
  (naming the failed children and the recovery verb) at the three planner
  deferral arms. The Plan→Task arm was added later by F-88 (`c4f9a5b7`); still
  open is whether a conservative-profile run should escalate rather than wait.
- **[FIXED — F-88, `c4f9a5b7`]** `observed < expected` children polls forever at
  four levels (`project_controller.go:2379`, `milestone:1047`, `phase:963`,
  `plan:1164`) and **nothing handled a failed reporter Job** at those levels,
  though the tidepool path does (`tidepool.go:536,592`). The poll itself is
  still by design; what was missing was the signal. A dead reporter is strictly
  worse than a failed child — a failed child at least appears in a `kubectl
  get`, whereas a dead reporter means the children never existed to look at, so
  the level stalled with no condition, no terminal and a V(1) log.
  `ConditionSuccessionBlocked` now also reports `ReasonReporterFailed`, naming
  the Jobs to inspect, and ONLY when no reporter attempt is still in flight (a
  failed attempt with a live retry is progress; reporting it would cry wolf on
  every ordinary re-plan). Failed children keep precedence, so F-85's behaviour
  is unchanged wherever children exist. Detection sits inside
  `setSuccessionBlockedIfNeeded`, which already has the parent's namespace and
  UID, so the three existing call sites were untouched.
  The same commit closes F-85's other leftover: **Plan→Task had no succession
  signal at all**, making the one level whose children are the billable Tasks
  the only level that could stall invisibly. Still open from F-85: whether a
  conservative-profile run should escalate rather than wait.
- A genuinely childless imported/stub level with no Job polls 5s forever
  (`milestone_controller.go:1105`, `phase:1019`, `plan:1173`) — the
  `envReaderPresent` arm assumes children may still be materializing, but with
  the production bound reader `readBoundReceipt` returns gone without ever
  consulting the envelope.
- **[FIXED — F-86 `0c962d38` + F-89 `9ff96681`]** Terminal `ImportFailed` was
  treated as "import pending" forever (`dispatch_helpers.go:1653`,
  `project_controller.go:1768`). F-86 fixed the escape hatch: `retry-import` was
  unreachable from Failed and, from Complete, reset to a state that immediately
  re-parked without re-importing; it now restarts the import from both terminal
  states and is consumed one-shot. F-89 fixed the holds. They could not tell
  not-started from terminally-failed because the question was unanswerable from
  outside — the phase classifier was a method on `ImportReconciler`, so nothing
  else could ask. Extracted as `importStateOf` and shared; a terminal import now
  parks at 30s like the other operator-cleared holds and its log names the
  retry verb, instead of re-reconciling every child of the project every 5
  seconds while claiming to be "pending".
  Noted while in view, still open and harmless today: the classifier's
  in-progress arms match on `cond.Message`, and the only in-progress marker any
  writer emits is `Reason=CopyingEnvelopes` — so the message-matching arms are
  dead code. The IN-01 TODO (make the phase a machine-owned field) still stands;
  F-89 moved the logic byte-for-byte rather than re-deciding it.

## Structural cause 2 — consume-before-commit without a resume detector

The codebase has three correct defenses (a resume detector at
`experiment_controller.go:897`, the `cull_refund.go` write-ahead journal, and
`rescope_hold.go:294`'s guard field stamped atomically with its mutation).
Each site below copied a neighbor's *ordering* without its *detector*. The
governing rule, which should become the review check: **consume-first ordering
is only legal when a status field persisted before the consume can re-drive the
arm.**

- **[FIXED — F-79, `ff99f3ce`]** `maybePauseForWaveApprove` (`plan_controller.go:2795`) — the Plan patch
  consumes the approval and stamps `wave-approved-N` together, then a separate
  loop clears each Task's `wave-paused` label. The next reconcile
  short-circuits on the label *before* re-checking the approval, and
  `plan_controller.go:2871` is the only deleter of that label repo-wide, so a
  conflict partway through the loop strands those Tasks permanently. Needs no
  crash. The idempotent clear is now re-run by the short-circuit instead of
  being skipped, so a partial application self-heals.
- **[FIXED — F-83, `a3cd499d`]** System-loop rollback
  (`experiment_controller.go:1034`) consumed its trigger before writing
  `Phase=RolledBack`; the Project spec reverted but the experiment read
  Succeeded forever. `Status.RolledBackAt` is persisted before the consume and
  was the perfect detector with zero readers — the arm now enters on it, skips
  re-applying the revert, and completes the terminal write. This was the ONLY
  genuinely permanent member of this cause.

**The other three in this cause were investigated 2026-09-13 and are NOT
defects — do not "fix" them.** They are the deliberate T-04-G2 trade that
`level_status.go:173` documents: consume the one-shot annotation before the
status write, explicitly preferring a LOST approval over a DOUBLE-FIRED one.
Each keeps the two properties that make that trade sound — accurate persisted
state and a self-evident recovery prompt — so the cost is one wasted operator
round-trip, not a wedge. Recording the verification so a later pass does not
mistake intent for a bug and reintroduce double-fire risk:

- `checkReadinessGates` (`task_controller.go:1276`) consumes `approve-task`
  and can then park at the vendor gate or on slot acquisition. The inline
  comment's claim that a gated Task "never reaches this point without also
  being dispatch-ready" is false — but the next reconcile re-parks it at
  AwaitingApproval via `patchTaskAwaitingApproval`, which is visible and
  re-approvable.
- One-shot budget bypass (`project_controller.go:2425`): the phase stays
  `BudgetExceeded` and re-annotating makes `IsBypassed` true again, so the arm
  re-enters and clears. The TTL form is immune, which is why `cap.go` already
  calls it "raceless".
- Push-lease bypass (`project_controller.go:1495`): consumes, deletes the
  terminal failed push Job, then clears the phase. An interruption leaves the
  phase `PushLeaseFailed` (halted and visible); re-annotating re-enters, and
  the already-deleted Job is a tolerated NotFound. Evidence loss is real but
  recovery is not blocked.

## Structural cause 3 — cross-object and metadata↔status splits

F-75's stamp hook collapses intra-object status splits only. Status
subresources make annotation↔status writes necessarily two calls.

- **[PARTLY FIXED — F-78, `569177ad`]** The uncovered half of F-75:
  `exhaustVerifyLoop` commits the level
  terminal atomically, then writes `ConditionVerifyHalt` to the *Project* via
  `setVerifyHaltIfNeeded`, with the error swallowed as non-fatal
  (`level_status.go:249`). A transient conflict suffices — no crash needed.
  Without that condition `checkDispatchHolds` never engages and the project
  keeps spending while the dashboard shows no blocking pill. Task has a repair
  arm (`handleVerifyHaltedTerminal`, whose comment names this failure);
  Plan/Phase/Milestone/Project have none, and re-entry is impossible because
  `level_verify.go:160` requires `Phase == Verifying`. This is the
  "higher-level halt recovery" item F-63 already lists as open. F-78 closed
  the consequence (a held level can no longer be laundered into Succeeded) and
  added the missing planner-level `tide resume` recovery; the cross-object
  write itself is still non-atomic with its error swallowed, so the Project
  can still miss `ConditionVerifyHalt` and keep dispatching elsewhere.
- **[FIXED — F-78, `569177ad`]** Project-level `VerifyHalted` was laundered into `Complete`
  (`level_verify.go:590` → `project_controller.go:1627`): `levelVerifyConverged`
  fires because `ExitReason != ""`, `checkProjectComplete` patches Complete,
  and the boundary push runs — **a blocked project-level verdict publishes to
  the remote anyway.** Severity is high: it is an external, irreversible side
  effect of a blocked verdict.
- **[PARTLY FIXED — F-82, `88eae722`]** The Plan completion handler is reachable exactly once
  (`plan_controller.go:357` returns above the arm at `:375`), unlike
  Phase/Milestone which order the guards the other way. Three last-chance
  writes hang off it, including one where a lost optimistic-lock race leaves a
  Plan armed for wave materialization but not parked — **child Tasks then
  dispatch billable executor Jobs unapproved**, defeating the Phase 62 OVR-02
  invariant, unconditionally for a rescoped re-plan. F-82 made the arming and
  the park ONE write, so that specific fail-open is closed (the residual crash
  state is now fail-closed: not armed, the Plan stalls).

  **[FIXED — F-87, this entry's recommended fix was WRONG; do not retry it.]**
  This entry said to fix the guard ORDERING, matching Phase/Milestone. That was
  tried and reverted: moving the tasks-exist guard below the Running arm re-enters
  the completion handler on EVERY Running reconcile, which drives ChildCount
  succession early and clears an approved Plan straight out of Running. It fails
  12 specs (`plan_gates_test.go:483` "after approval Plan must return to Running",
  plus the Phase-52 replan and plan-check suites). Milestone gets away with that
  placement because its completion handler IS its succession driver; Plan's also
  owns the replan loop, plan-check entry and gate park, so it must run once per
  planner completion, not once per reconcile. The `CR-03 partial-fix note` in
  `plan_controller.go` was right that the plan path is "structurally different".

  The real defect was the write ORDER inside the handler, and it was worse than
  "torn writes become permanent": `budget.RollUpPlannerUsage` sat AFTER the
  reporter spawn. The reporter materializes the Tasks that make the handler
  unreachable, so an interruption between the two — a manager restart is enough,
  no crash-during-write needed — meant the settlement was never ENTERED. Since it
  never started it wrote no pending record, so its own documented recovery ("any
  later completion or Project reconcile can help finish an interrupted
  acknowledgement") had nothing to resume: the planner charge was dropped
  permanently, and F-76's `budget.EffectiveCaps` then enforced the install-wide
  spend cap against an undercount. Fixed by settling (and classifying billing
  halt) BEFORE the spawn — an interruption now leaves the charge recorded and the
  reporter un-spawned, which the marker-guarded retry completes. Regression
  `TestPlanPlannerSettlementPrecedesReporterSpawn` fails the reporter Create and
  requires the charge to already be recorded; mutation-proven.

  **Milestone/Phase share the ordering but are NOT defective — do not "fix" them.**
  Their children guard sits after their Running arm (`milestone:413` vs `:396`,
  `phase:377` vs `:360`), so an interrupted reconcile re-enters and completes the
  settlement; that recovery is exactly what `TestChildPlannerRollupRecovery`
  exercises. Plan (`:357` vs `:375`) was the only level where that recovery arm
  was structurally unreachable. The live hazard now is the inverse of this
  entry's original advice: moving Milestone's or Phase's guard ABOVE their Running
  arm for "symmetry" would reproduce this money bug at two more levels.
- **[FIXED — F-84, `d8b79e9a`]** The reporter declared success on a truncated child batch
  (`materialize.go:423` + `ChildrenAlreadyMaterialized:191` returning true on
  the first match) — dying after child 1 of N exits 0 and children 2..N never
  exist, leaving the parent polling `observed < expected` forever. The
  `WinnerCarry` path already skips that pre-check and relies on
  `MaterializeChildCRDs`'s per-child `AlreadyExists` idempotency, which its
  own comment calls "genuinely retry-safe without a higher-level pre-check".

  **Fixed with the provenance discriminator, NOT a count compare.** The
  pre-check is not a count guard, it is a PROVENANCE guard
  (cascade-11, `materialize.go:156`): it stops a planner-Job completion from
  materializing a spurious stub subtree for a parent whose real children were
  applied out-of-band (the multi-doc `kubectl apply` race), and 62-15 later
  taught it to ignore rescope-superseded children so a fresh re-plan is not
  silently dropped. Replacing "≥1 child exists" with "expected count matches"
  would re-open cascade-11 exactly: one real out-of-band child plus an
  envelope wanting three would read as "incomplete" and author the stubs.

  The discriminator that actually separates the two cases is NAME PROVENANCE,
  not cardinality: on a truncated retry the existing children are a strict
  subset of the names THIS envelope intends, whereas in cascade-11 the
  existing child is not among them. A correct fix compares the envelope's
  intended child names against what exists — skip when all are present,
  proceed when the existing set is a subset of them, and keep the cascade-11
  refusal when an unrelated child occupies the parent. That needs its own
  plan and regressions covering cascade-11, the 62-15 rescope case, and
  bare-Project bootstrap — all of which the shipped fix now carries. The
  pre-check takes the intended child names, refuses when any live child is
  unclaimed by the envelope (cascade-11 unchanged), skips only when every
  intended name is present, and otherwise proceeds so the per-child
  AlreadyExists idempotency fills the gap.

## Discrete high-severity items

- **`--budget-reserve-per-dispatch-cents=0` is a documented, supported value
  that wedges every level.** `ReadCompletedOut` hard-requires the
  `estimated-cost` label (`completed_single.go:33`), but `jobspec.go` stamps it
  only when the estimate is > 0. Two contracts conflict and both are
  test-pinned. The chart default is 100, so default installs are safe.
- **Duplicate billable judge Job**: `dispatchTidepoolJudge`
  (`task_controller.go:3754`) is the only raw `nextAttempt` call outside
  `resolveDispatchAttempt`; a lost `Phase=Running` write yields two concurrent
  judge Jobs on the same output — double LLM spend, first orphaned. No test
  coverage.
- A TTL-GC'd *completed* verifier Job is indistinguishable from "never
  dispatched" and earns a fresh **billable** re-dispatch with no attempt
  counter (`level_verify.go:209`, `plan_controller.go:1308`).
- Push Jobs set `BackoffLimit: 2` and a TTL but **no `ActiveDeadlineSeconds`**
  (`push_helpers.go:349`), so a hung push pod never terminalizes and the
  salvage path parks on it forever. `import_jobspec.go:117` adds a 600s
  deadline for exactly this reason.
- `prepareDispatch` writes `Failed` without `CompletedAt`
  (`task_controller.go:1563`), which permanently disables the
  `failure_halt.go:111` resume fence — every other Task Failed write stamps it.
- Eval reservation leaked on a permanent build error
  (`experiment_controller.go:633` misses the `releaseOnError()` its neighbours
  call), draining into the sticky `EvalBudgetHalt`.
- `siblingTerminal` (`experiment_controller.go:830`) omits `Culled`, which
  `tidepoolTerminalCount` counts and documents as necessary to avoid requeueing
  forever; `Culled` appears nowhere in `internal/systemloop/`.
- Multi-group aggregate-cap mutual deadlock under the **chart defaults**
  (`tidepool_rails.go:298`, `maxShape: 5` / `aggregateCap: 10`): three groups
  hold each other at 30s forever, and `maxShape > aggregateCap` makes a group
  permanently unadmittable with no cross-validation or CEL guard.
- Memory: `admit` counts expired records as live so a filled scope is
  permanently full and served as 429 (`internal/memory/store.go:300`); and
  `MaxTokenSeconds = 900` versus the 1200s executor wall-clock floor means the
  recall credential dies 300s before the pod, after which **required** recall
  degrades open in `memory_client.py`.

## Operator posture gaps (chart/manager, beyond F-76)

- **No gauges anywhere** — CONFIRMED 2026-09-13 by count: `internal/metrics/
  registry.go` has 14 `NewCounterVec` and 2 `NewHistogramVec`, zero gauges. So
  budget-blocked, halted-verification, stuck-wave and pool-saturation are
  invisible to alerting. This is exactly the failure class this codebase's own
  history is made of — and this session added three MORE states that a gauge
  would surface and a counter will not: `ConditionSuccessionBlocked` (F-85/F-88),
  a level held at a non-approved verify exit (F-78), and a terminally failed
  import holding every child (F-89). Each is a LEVEL, not an event: the useful
  alert is "N objects are stuck right now", which a counter cannot express.
  Next engineering item; not started — it needs new metrics plus wiring at each
  condition site plus a verification lap, so it wants a clean context.
- No `PodDisruptionBudget`, no `PrometheusRule`, no on-call runbook; a node
  drain takes down the only `failurePolicy: Fail` webhook backend.
- Metrics are unauthenticated (the `metrics-auth` RBAC grant has no consumer);
  closing it needs a matching chart change so the scraper can present a token.
- `egress-proxy.yaml` has no resource requests/limits — BestEffort QoS on the
  sole permitted network path for every dispatch pod, and rejected under a
  ResourceQuota requiring limits.
- `metrics-certs.yaml` ships unsubstituted `SERVICE_NAME`/`SERVICE_NAMESPACE`
  helmify placeholders, creating a garbage Certificate on every install.
- **`signing-secret.yaml` — CONFIRMED, and it is a FIX-SHAPE FORK, not a
  mechanical fix. Do not pick one unilaterally.** The template guards on
  `lookup`, which returns nil with no cluster, so `helm template` (and Argo CD's
  default render path) mints a FRESH `randAlphaNum 64` every sync and the applied
  manifest overwrites the live Secret, invalidating in-flight credproxy tokens.
  `helm.sh/resource-policy: keep` does not help — Argo applies the manifest
  directly. Investigated 2026-09-13; the options each cost something visible:
  (a) add a `signingKey.value` so GitOps supplies the key explicitly — correct,
  but `values.yaml` is a FIXED contract and additions need the user's call;
  (b) render-`fail` when `lookup` is unavailable — fail-closed and needs no
  values change, but breaks EVERY Argo render rather than silently corrupting,
  which is a large unilateral behaviour change;
  (c) stop shipping the Secret and require it out-of-band — cleanest, most
  breaking.
  REJECTED while investigating: deriving the key deterministically from
  release/namespace so re-renders are stable. It removes the rotation but makes
  an HMAC signing key guessable from public inputs — a security regression
  traded for an availability fix.
- **[FIXED — F-90 `422b81c2` + F-91 `b510aee2`]** Nothing guarded `replicas > 1`
  with leader election disabled; the pools and reservation store are
  per-process, so N replicas means N× the concurrency cap and N× reservation
  headroom. **This was carried as a USER-OWNED deployment gate ("replica
  enforcement") and should not have been** — it is an enforceable invariant, not
  an operator decision. The chart now render-`fail`s on the combination, the
  same fail-closed shape as the verify-posture enum guard; standby replicas WITH
  leader election keep rendering.
  Investigating it surfaced the entry below as a prerequisite:
  `leaderElection.enabled` WAS dead config. It reached the ConfigMap, but
  `internal/config` never parsed it and `--leader-elect` was never rendered at
  all, so the manager's flag default (true) always won and setting it false
  silently did nothing — which also meant the new guard was protecting an
  unreachable state. Now wired to `--leader-elect`, via `hasKey` and NEVER Sprig
  `default` (default coerces boolean false to its fallback, which is exactly how
  the always-true behaviour would return while looking correct). The ConfigMap
  mirror carried the same coercion bug, inert but a landmine for whoever wires
  the parser; truthful now too.
  Still open from the original entry: the lease/renew/retry invariant is
  validated only inside `mgr.Start`, so a timing typo CrashLoops after a green
  install rather than failing at render.
- `terminationGracePeriodSeconds: 10` is hardcoded below controller-runtime's
  30s graceful-shutdown default, truncating drain and the OTel span flush.
- `docs/production.md` still says "at v1.0" / "Known limitations at v1.0" while
  the charts ship 0.0.11.

## What was fixed on 2026-09-13

Every item below was verified against source first, fixed RED-first, and
proven by mutation (reverting the fix turns its test red) rather than trusting
a green run.

- **F-76** (`c053c6a8`) — chart-tier budget caps enforced; metrics TLS;
  watchNamespace cache scoping; readyz cache-sync.
- **F-77** (`c053c6a8`) — completion-Job absence terminal at the reader
  boundary, closing the half of the 260912-jgn wedge that reopened one frame
  later inside the fallback's own re-Get.
- **F-78** (`569177ad`) — blocked level-verify verdicts are HELD instead of
  laundered into Succeeded/Complete-and-published; `tide resume` gained the
  planner-level halt recovery it never had, so the hold is releasable rather
  than a dead end. Strikes the "uncovered half of F-75" and the
  "VerifyHalted laundered into Complete" items from cause 3, and closes the
  "higher-level halt recovery" item F-63 carried open.
- **F-79** (`ff99f3ce`) — an interrupted wave approval self-heals; strikes the
  top item of structural cause 2.
- **F-80** (`c324c616`) — the reduce judge re-adopts its in-flight Job instead
  of dispatching a duplicate billable one.
- **F-81** (`f852476b`) — receipt reads no longer require a reservation label
  that `--budget-reserve-per-dispatch-cents=0` never stamps.
- **F-86** (`0c962d38`) — the documented `retry-import` annotation now
  actually restarts a failed import instead of being unreadable from the
  Failed state and destructive from the Complete state.
- **F-85** (`4818f2a9`) — a Failed child now raises an operator-visible
  `SuccessionBlocked` condition instead of stalling its parent silently; the
  stall semantics are unchanged (still recovered by `tide resume
  --retry-failed`), only the invisibility is fixed.
- **F-83** (`a3cd499d`) — an interrupted System-loop rollback now completes via
  its own durable `RolledBackAt` marker instead of reporting an applied
  promotion forever.
- **F-84** (`d8b79e9a`) — the reporter completes a truncated child batch
  instead of reporting it materialized, using name provenance so cascade-11's
  spurious-stub refusal is preserved exactly.
- **F-82** (`88eae722`) — the Plan's wave-arming stamp now commits in the SAME
  write as its approval park, closing unapproved billable Task dispatch after
  a lost park. Note the near-miss that found it: the regression initially
  "passed" because the file was named `*_arm_test.go` and `_arm` is a GOARCH
  suffix, so Go silently excluded it from the build — recorded in CLAUDE.md
  beside the `-run` no-op gotcha, and the reason every fix here is proven by
  mutation rather than by a green run.

**Still open:** structural cause 1 in full (child-succession has no failure or
exhaustion arm) — now the largest remaining item; the Plan completion
handler's single-entry guard ordering in cause 3 (the lost-park race itself is
closed by F-82, but the ordering is what makes any torn write there permanent
rather than self-healing); the non-atomic cross-object `setVerifyHaltIfNeeded`
write whose error is swallowed; and the operator posture gaps (no gauges, no PDB, no alerting rules, unauthenticated
metrics, egress-proxy resources, the helmify placeholder cert, the
signing-secret re-render, and the missing `replicas > 1` guard).
