# Plan 57-15 Task 1 — live billable plan-rung shadow-pair — RESULT

## Lap 5 (THE CLEARING LAP) — 2026-07-29/30, same fresh `tide-test` cluster

**Task 1 COMPLETE: floor CLEARED (`APPROVED`, 0 findings), experiment parked at
`AwaitingApproval`, NO promotion applied. The plan's Task-1 automated verify passes:
`verdict APPROVED children 2 baseline tide/wt-57b44acc-2096-4d44-9d81-663ceb638976`.**

Run on the two same-day root fixes (both landed as quick tasks in the 260729-lge arc):

1. **Worktree child-CRD lift** (`de11ef3e` + Dockerfile guard `959c5b73`): the CLI
   sibling image (`tide-claude-subagent:260729-lift`) now lifts its worktree-committed
   `children/*.json` into `EnvelopeOut.ChildCRDs` (ChildCount stamped, same
   `readChildCRDs` allowlist). Proven live: s0's `out.json` carries
   `childCount=2` with `sourcePath=worktrees/<uid>/children/...`, the winner-carry
   reporter Succeeded, and — the assertion every prior lap failed — **the winner's
   decomposition materialized as real Task CRDs under the Plan**
   (`task-01-farewell-impl`, `task-02-farewell-test`), which then **dispatched (stub),
   Succeeded, and integrated their branches** — the full downstream flow end-to-end.
2. **Pod-side shadow evidence** (`39c3596b`..`9b45abb1`): the floor evaluator's child
   evidence now comes from a deterministic pre-step (`verifier/shadow_evidence.py`)
   reading both siblings' envelopes off the project PVC the evaluator pod itself
   mounts (`TIDE_SHADOW_{CANDIDATE,REFERENCE}_UID` env vars; template tokens), replacing
   the manager-side cross-namespace read that structurally failed open to 0/0 in every
   real deployment (the #11/#12 lesson recreated — see the lap-5 defect note below).

**Lap-5 evidence (root-named files = this lap):** `floor-verdict.json` (APPROVED, 0
findings), `judge-rationale.txt`, `baseline-ref-applied.txt` (4-line D-02 assertion,
byte-identical derived/live), `sibling-0-plan.md` + `sibling-0-children/` (s0's real
72-insertion commit `17708fa`), `sibling-1-children/` + both `*-envelope-out.json`,
`sibling-branches.txt`, `evaluator-{in,out}.json`, `crd-state-and-budget.txt`
(AwaitingApproval, decision APPROVED, 5 Plan-owned Tasks incl. both materialized
children, costSpentCents=29, empty promotionRecord), `COST.md` (29¢ tracked, floor),
`manager.log` (secret-scanned clean).

**Mid-lap defect found + root-fixed (the 6th of this plan's arc):** the first lap-5
evaluator run returned BLOCKED claiming "child count: 0" for BOTH siblings while both
envelopes carried 2 — `Deps.SiblingOut` was a `FilesystemEnvelopeReader` inside the
manager pod reading `/workspaces` = the **tide-system** PVC, while the project's
envelopes live on the **project-namespace** PVC (same name, different PVC; the
main.go:798 comment's "shared PVC always available" assumption is false
cross-namespace). Fix #2 above; evidence `lap5-evaluator-{in,out}.json` (the 0/0
prompt + BLOCKED verdict) vs `evaluator-{in,out}.json` (tokens + APPROVED).

**Task 3 — PROMOTION APPLIED, PROVEN LIVE, ROLLBACK PROVEN, RE-PROMOTED (2026-07-30).
`check_promotion.py: PASS (approval path)` — the machine checker, not prose, asserts all of
the following (criteria a–f):**

- **Flip:** `tide approve --system` → controller applied `status.promotion`
  (`level=plan, field=image, mechanism=levelsPatch`): live
  `spec.subagent.levels.plan.image` = `ghcr.io/jsquirrelz/tide-langgraph-verifier:test`,
  byte-equal to `promotion-values.json.new_value` AND `candidate-target-image.txt`
  (two independent sources). `previousValue` recorded as the explicit string
  `ghcr.io/jsquirrelz/tide-claude-subagent:260729-lift` (not nil). Captures:
  `promotion-record.txt`, `levels-after-promotion.txt`, `image-after-promotion.txt`.
- **Post-promotion dispatch (the shipped-path proof):** a real plan-level planner Job
  (`post-promo-plan`) dispatched through the promoted config on the LangGraph image and
  **Succeeded**, emitting 2 schema-constrained Task children
  (`post-promotion-dispatch.log`, `post-promotion-children/`). **Its FIRST attempt
  surfaced defect #7 of this plan's arc** — the ordinary hierarchy planner (rung=="")
  died at `ensure_worktree: empty branch` because the image's worktree pre-step gated on
  `role=="planner"` alone, missing D-G1's write-capability discriminant. Root-fixed in
  `5c45630a` (gate `ensure_worktree` + the post-loop `commit_worktree` on `env.rung`;
  regression test proves an ordinary planner runs with NO worktree at all; 185/185).
  Exactly the defect class this Task-3 step exists to catch — a promotion "verified" by
  reading a CRD field alone would have shipped it.
- **Rollback:** `tideproject.k8s/rollback-system=true` → live image restored to the
  EXACT recorded `previousValue` (`image-after-rollback.txt` byte-equal;
  `rollback.txt` raw yaml carries no promoted ref on any image line; experiment
  `RolledBack/RolledBackByUser`; a re-approve against the RolledBack terminal state is
  correctly refused by the CLI).
- **Re-promote:** fresh experiment through the same shipped path — the floor evaluator
  independently returned **APPROVED a second time** (the pod-side evidence fix
  reproduces) — then the operator's standing approval applied: final state
  `levels-final.txt` shows the promoted LangGraph ref live.
- **Cost:** 29¢ tracked total on this cluster (`COST.md`; floor per D-1).
- **Blast radius (for 57.1's planner):** `levelOverrideKey` maps BOTH phase-level and
  plan-level dispatch to `Levels.Plan` — this flip also switches phase-level dispatch to
  the LangGraph image. **Phase 57.1 owns the phase, milestone, and project rungs**, each
  with its own evidence and approval; this plan promoted the PLAN rung only.
- **Teardown:** recorded below the summary section (cluster deleted at close).

**Task 2 — OPERATOR DECISION (2026-07-30): "Approved"** (verbatim). The operator
approved at the SYS-01 park after reviewing the presented bundle: the APPROVED
floor verdict + judge rationale (all four floor criteria addressed), the candidate's
2 schema-constrained children against the fixture's named deliverables (with the
noted fold of "wire into main()" into `add-farewell-function`), the CLI reference's
committed decomposition as the regression baseline, the non-vacuous D-02 baseline
assertion, the `AwaitingApproval`/no-PromotionRecord gate state, and the 29¢ cost.
The `levelOverrideKey` blast-radius note (this flip also switches phase-level
dispatch to the LangGraph image; Phase 57.1 still owes the phase rung its own
evidence) was presented before the decision. Task 3 (promotion + live-flip proof +
exact-value rollback) proceeds.

---

## Lap 4 (post-57-22/23 "final-lap" attempt) — 2026-07-29, fresh `tide-test` cluster

**Non-clearing lap (D-05): a NEW winner-carrier defect, root-fix + re-lap required. Full
detail in `lap4-DEFECT.md`; evidence in the `lap4-*` bundle.**

All 57-22/23 fixes were confirmed present in the freshly-rebuilt images before dispatch. Both
siblings produced real, valid output on the production tier (`claude-sonnet-4-6`, cost 38¢):
- **s0 (CLI reference, the quorum winner):** committed a real decomposition — `PLAN.md` + 3 valid
  `Task` children, 93 insertions (`tide/wt-9b468c18…` @ `a3d5eea`). Envelope `ChildCRDs` empty.
- **s1 (LangGraph candidate):** 2 valid schema-constrained `Task` children in its envelope.

The reduce **Failed** (`WinnerCarriedNothing`) BEFORE the floor verdict, because the
`--winner-carry --require-children` reporter reads the winner's product from its envelope
`out.json.ChildCRDs` ONLY (`cmd/tide-reporter/main.go:386`) — but the CLI winner emits via the
git-commit channel, so `--require-children` trips → reporter fails → `carryFailedEmpty` → reduce
fails. `pickQuorumWinner` always selects index-0 (the CLI), so every plan-rung shadow-pair hits
this now that 57-22/23 removed the false-`carryDone` short-circuit that masked it. Zero children
materialized under the Plan (README step-9 assertion fails). NOT recorded as an incumbent-stays outcome (D-05); the
floor was never relaxed. Recommended root fix: unify the child channel at the CLI sibling's
envelope-writer (shape B) — see `lap4-DEFECT.md`. This is the 4th lap in the surface→root-fix→
re-lap sequence laps 1–3 established.

---

## Lap 3 (3rd re-lap, post-57-20 AND post-57-21) — 2026-07-29, fresh `tide-test` cluster

**STOPPED before Task 2 — for TWO NEW, DIFFERENT reasons than Lap 1 or Lap 2.**

**Headline: BOTH prior fixes hold.** 57-20's LangGraph emission-contract fix
and 57-21's `resolveDispatchAttempt` idempotency fix were both rebuilt from
HEAD (`controller:test` at digest `sha256:c993a108...`, `tide-langgraph-
verifier:test` at digest `sha256:853f424c...`, confirmed matching the
running Pod/loaded-node images before any billable dispatch) and BOTH held
under real production-tier load:

- **s1 (LangGraph) reached `Succeeded` cleanly** — Job
  `tide-task-1199b989-77f1-44b3-bb69-78dcbd15fc9c-1` Complete in 55s,
  envelope `childCount: 2`, two valid schema-constrained `kind: Task`
  children (`add-farewell-function`, `add-farewell-test`), no
  recursion-limit crash. **First lap this candidate has ever succeeded
  cleanly on this fixture's production tier.**
- **Neither sibling was spuriously Failed** — both Tasks show clean
  `attempt: 1`, `reason: JobComplete`, no `ExceededAttempts` anywhere in
  the manager log. The attempt-counting race (57-21's target) did not
  recur.

**But TWO NEW, previously-undiscovered defects surfaced once the run
finally progressed far enough to exercise code paths no prior lap ever
reached** (Lap 1 crashed before any reduce could run; Lap 2's Task
corruption meant the reduce never legitimately converged). This is the
FIRST lap in which the tidepool reduce ever reached `Succeeded` with a
`Rung="plan"` winner on a build carrying 57-19's winner-integration
guardrail, and the first lap in which the floor evaluator ever judged a
candidate with REAL, non-crashed, non-corrupted output. Both defects were
invisible until this exact combination of conditions was reached — exactly
the "wired but never ran the shipped path" defect class this milestone
keeps rediscovering.

### New Defect #1 — winner-materialization false-`carryDone` via reporter-Job-name collision

Full root-cause: `.planning/debug/tidepool-winner-reporter-jobname-
collision-57-15-lap3.md`.

The reduce converged to `Succeeded` in the same reconcile window s0
(the quorum winner, CLI) reached its own terminal phase, with message
`"tidepool quorum reduce reached reduce.minSuccess approvals; group
converged with no billable Job dispatched"` — a message shared by BOTH the
legitimate `carryViaBranch` case AND the `carryDone` case. **Zero new
child Task CRDs were ever materialized under the Plan** —
`ensureRungWinnerCarried` never actually spawned a materializing
`--require-children` reporter Job. Root cause: its Job-naming function
(`ReporterJobNameFor(planUID, attempt)`, with `attempt` = the reduce's own
never-set `Status.Attempt`, always 0) collapses to the SAME bare name
(`tide-reporter-<planUID>`) this fixture's own documented rogue
ordinary-planner Job's trace-only reporter ALREADY used minutes earlier
(README step 5's rogue-Job artifact — always present on a fresh apply).
`ensureRungWinnerCarried` found that pre-existing, already-`Succeeded`,
TRACE-ONLY Job by name collision and returned `carryDone` without ever
creating a real materializing reporter — confirmed via exhaustive grep of
the manager log's only two `"spawned reporter Job"` lines (neither a
winner-carrier) and a live check that the Plan's owned Task CRDs are
unchanged (still only the three pre-existing tidepool Tasks).

The branch-EXCLUSION half of 57-19's fix still works correctly (confirmed:
the boundary push log shows `"merged 0 task branch(es)"`, so the winner's
empty-by-design branch was correctly excluded from
`--integrate-task-branches`) — this is purely a materialization-carrier
defect, not a regression of 57-19's branch-exclusion mechanism.

### New Defect #2 — the floor evaluator's child-count evidence is structurally disconnected from real sibling output (MORE SEVERE)

Full root-cause: `.planning/debug/shadow-floor-siblingchildevidence-
owner-uid-mismatch-57-15-lap3.md`.

The floor verdict (`lap3-floor-verdict.json`) reads: `"verdict":"BLOCKED"`,
`"summary":"Candidate emission is completely empty (child count: 0)"` —
**directly contradicted by the candidate's own real envelope**
(`/workspace/envelopes/1199b989-.../out.json`), which shows `childCount: 2`
with two valid, schema-constrained children (captured in
`lap3-sibling-1-children/`). Root cause: `siblingChildEvidence`
(`internal/systemloop/experiment_controller.go:768`) counts a sibling's
children by looking for live CRDs owned (`Controller=true`) by the
SIBLING TASK's own UID — but no code path in the ENTIRE system ever
creates a child CRD owned that way. The only materialization mechanism
(57-19's `ensureRungWinnerCarried`) attributes ownership to the rung's
TARGET PARENT (the Plan), never to the originating sibling — confirmed by
reading both production call sites of `MaterializeChildCRDs`. Even a
FULLY-FIXED version of Defect #1 above would not fix this: the evaluator's
evidence-gathering mechanism is structurally incompatible with how the
system's only materialization path actually attributes ownership, and
additionally the LOSING sibling never gets any materialization attempt at
all, win or lose. **This means the floor verdict this fixture has produced
in EVERY lap so far (BLOCKED, "empty emission") is not a real judgment of
candidate quality — it is a structurally-guaranteed 0 regardless of what
either sibling actually produces.** Lap 1's "empty" verdict happened to be
TRUE (the candidate really had crashed) — this lap is the first proof the
mechanism reports "empty" even when the candidate's real output is valid.

This is assessed as the higher-priority of the two new defects: fixing
Defect #1 alone would not unblock a real floor verdict, because Defect #2
independently guarantees the same "BLOCKED — empty" outcome regardless of
either sibling's actual quality. **No further billable lap of this fixture
(or any rung reusing it in Phase 57.1) can produce a trustworthy floor
verdict until Defect #2 is fixed.**

### What DID work this lap

1. **Both siblings ran on the intended production images**, confirmed:
   s0 = `ghcr.io/jsquirrelz/tide-claude-subagent:57-18`, s1 =
   `ghcr.io/jsquirrelz/tide-langgraph-verifier:test`, both
   `claude-sonnet-4-6` (`lap3-termination-messages.txt`).
2. **The LangGraph sibling emitted schema-constrained children** — real,
   valid, 2 children in its envelope (`lap3-sibling-1-children/`). It did
   NOT "commit them" in the git sense (by design — the envelope IS its
   commit channel, per 57-18's established finding); its `tide/wt-
   1199b989-...` branch is legitimately empty, confirmed in
   `lap3-sibling-branches.txt`.
3. **Neither Task record was spuriously Failed.** Both show clean
   `attempt: 1`/`JobComplete`.
4. **The D-02 baseline is correctly resolved and non-vacuous**: derived
   `tide/wt-81e1518c-89c5-4748-bc2b-19fb9ce477d8` (s0's own UID), confirmed
   via debug pod to carry a real 83-insertion, 4-file commit BEFORE
   applying `system-experiment.yaml`, and the LIVE `spec.baseline.ref`
   read back byte-identical (`lap3-baseline-ref-applied.txt`). Neither the
   `__CLI_SIBLING_BRANCH__` placeholder nor the shared run branch was
   used.
5. **The experiment reached `AwaitingApproval`** with `Status.Evaluation`
   populated (`decision: BLOCKED`) and **no `PromotionRecord`** —
   `lap3-crd-state-and-budget.txt`.

### What did NOT hold

- **README step 9's winner-materialization assertion FAILS**: zero new
  child Task CRDs exist under the Plan. Defect #1.
- **The floor verdict is corrupted evidence, not a real judgment**: it
  says "completely empty" about a candidate whose real output was valid.
  Defect #2. Captured verbatim in `lap3-floor-verdict.json`/
  `lap3-judge-rationale.txt` for transparency, but explicitly flagged in
  both files as NOT a legitimate basis for a promotion decision.
- Task 1's own `<verify><automated>` python check (shape-only — verdict
  presence, children presence/kind, baseline arithmetic) MECHANICALLY
  PASSES against the lap3- prefixed files despite the above — the
  automated check cannot detect a semantically-corrupted verdict, only a
  structurally-absent one. This is noted explicitly, not glossed over.

### Operational note (not a new defect, mirrors prior laps' rogue-Job finding)

Deleting the fixture's documented rogue ordinary-planner Job (README step
5) before it produced output left the Plan's `AuthoringPlanner=
PlannerDispatched` condition set with no corresponding envelope markdown.
The Project's periodic boundary-push then entered a retry loop
(`"artifact-stage-failed"`, capped at 5 attempts, `BackoffLimitExceeded`,
self-retriggering) — a git-push-only Job (no LLM spend), not a budget or
correctness risk, but a known side-effect of the documented rogue-Job
workaround worth flagging for whoever next revises this fixture's apply
order.

### Cost

**23 cents tracked** (`Project.Status.Budget.costSpentCents`) — a floor,
per the same known D-1 gap prior laps documented (the LangGraph verifier
image, used by both s1 and the floor evaluator, never populates
`EnvelopeOut.Usage`). Well under both `absoluteCapCents: 500` and
`evalCapCents: 200`. No `BillingHalt`/`FailureHalt` raised. Full breakdown:
`lap3-COST.md`.

### Recommendation — NOT a promotion decision

Per D-05, this is NOT recorded as an incumbent-stays outcome (D-05). Two gap-closure plans are
needed before a fourth lap can produce trustworthy evidence:

1. **Priority 1 (blocks any trustworthy floor verdict on ANY rung):** fix
   `siblingChildEvidence`'s evidence-gathering to read each sibling's REAL
   product from the channel it actually used (envelope `ChildCRDs` for an
   envelope-emitting runtime, branch diff for a worktree-writing runtime)
   instead of a live-owned-CRD shape nothing in the system produces. See
   the debug file's Resolution section for concrete options — reading the
   envelope directly (option a) is the smallest, most targeted fix.
2. **Priority 2 (blocks README step 9's winner-materialization proof):**
   give `ensureRungWinnerCarried`'s materializing reporter Job a
   collision-proof identity (not `ReporterJobNameFor(planUID, attempt)`,
   which any prior reporter Job against the same parent can pre-empt).
3. Only after BOTH land: re-run Task 1 a fourth time for a floor verdict
   this lap's own evidence can finally trust.
4. Task 2 (operator approval) and Task 3 (promotion + rollback) remain
   UNCHANGED and UNREACHED.

### Cluster state

**Left up, NOT torn down**, per the stop-contract, so the operator or a
gap-closure plan can inspect it live: `tide-shadow-pair-plan-rung`
namespace, `SystemExperiment` at `AwaitingApproval`, no `PromotionRecord`.
Debug pod `shadow-pair-debug` (used for git/envelope inspection) has since
completed on its own `sleep 600` timer (`Completed`, not deleted) — a new
one can be recreated identically (mounts `tide-projects` PVC subPath
`2a47677c-8cda-40bf-8d78-c2b33aca2ed6/workspace` read-only) if further live
inspection is needed. No `tide approve --system` was run;
`STATE.md`/`ROADMAP.md` untouched.

### Files added this lap (all `lap3-` prefixed to preserve Lap 1/Lap 2 evidence)

- `lap3-manager.log` — full manager log for the run window (secret-scanned: 0 matches)
- `lap3-sibling-0-children/` + `lap3-sibling-0-plan.md` — s0's real committed PLAN.md + 3 children (from its branch)
- `lap3-sibling-1-children/` — s1's real envelope children (2 valid `kind: Task`)
- `lap3-sibling-branches.txt` — both siblings' branch logs + diff-stats vs. the run branch
- `lap3-baseline-ref-applied.txt` — the 4-line D-02 baseline resolution (verified byte-identical)
- `lap3-floor-verdict.json` / `lap3-judge-rationale.txt` — the raw (corrupted) verdict, with an explicit caveat header
- `lap3-termination-messages.txt` — both siblings' real termination data
- `lap3-crd-state-and-budget.txt` — full CRD state (experiment/candidate/reduce/both Tasks/project)
- `lap3-COST.md` — actual spend (23 cents tracked, floor)
- `.planning/debug/tidepool-winner-reporter-jobname-collision-57-15-lap3.md` — Defect #1 full root-cause
- `.planning/debug/shadow-floor-siblingchildevidence-owner-uid-mismatch-57-15-lap3.md` — Defect #2 full root-cause

---

## Lap 2 (re-lap after 57-20) — 2026-07-28, same `tide-test` cluster

**STOPPED before Task 2 — for a NEW and DIFFERENT reason than Lap 1.**

**Headline: 57-20's fix WORKS.** The LangGraph candidate's real dispatch
Job (`tide-task-da319908-8f84-432e-a2ea-6a40b3c098ac-1`) reached
`Complete`/exitCode 0 with terminationMessage
`{"exitCode": 0, "reason": "", "gateDecision": "", "findingsCount": 0,
"highSeverityCount": 0, "terminalReason": "completed", "changedFileCount": 0,
"childCount": 2}` — schema-valid emission, no recursion-limit crash, mirroring
57-14's and 57-18's earlier successes. This directly confirms 57-20's
emission-contract root fix holds at full production scale.

**But the evidence this lap would produce is corrupted by an unrelated,
newly-discovered controller defect, not the candidate.** Before the Job's
real success could be recorded, the Task's own reconcile loop raced itself:
`prepareDispatch`'s attempt-counter (`nextAttempt`, `task_controller.go:2286`)
lists Jobs by `tideproject.k8s/task-uid` label to compute the next attempt
number, with NO memory of "did THIS reconcile's own Job creation just
succeed." Sequence observed live (`relap2-manager-race-excerpt.log`,
reconcileID `720c7582`):

1. `22:30:23Z` — `resolved subagent dispatch` (step 10's optimistic-lock
   Status.Attempt patch succeeded; Job about to be created).
2. `22:30:23Z` — `Reconciler error`: `"the object has been modified; please
   apply your changes to the latest version and try again"` on a LATER
   status patch (step 12, Running) for the SAME reconcile — a routine,
   otherwise-benign conflict that fires constantly across every controller
   in this codebase (confirmed identical pattern in Lap 1's own
   `manager.log`, e.g. Plan/Phase/Milestone/Task conflicts at `20:24:38Z`
   and `20:26:05-06Z`, none of which corrupted state that time).
3. The automatic requeue re-entered `prepareDispatch` from scratch. It
   re-listed Jobs by task-uid, found the Job it had ALREADY created in step 2
   above (labeled attempt `1`), computed `nextAttempt = 1 + 1 = 2`, saw
   `2 > maxAttemptsPerTask(1)`, and stamped the Task **Failed**
   (`reason: ExceededAttempts`) via an **unprotected `client.MergeFrom` patch
   with no optimistic lock** (`task_controller.go:1112`) — unlike step 10's
   locked patch, this branch has no defense against clobbering a dispatch
   that is, in fact, already live and will succeed.

Confirmed live (`relap2-task-s1-final.yaml`, `relap2-job-s1-final.yaml`):
the Task shows `phase: Failed`, `reason: ExceededAttempts`,
`message: "Exceeded max attempts 1"` — while its own Job independently shows
`Complete`, `succeeded: 1`, and the pod's real termination message reports a
clean, schema-valid, 2-child decomposition. Because `handleFailedTerminal`
(`task_controller.go:797`) short-circuits terminal-Failed Tasks
unconditionally, this real success is now permanently unreachable — no
reporter, no winner-materialization, no reduce credit will ever see it.

**This is not the candidate's failure. It is a pre-existing Task-dispatch
attempt-counting race, orthogonal to 57-19/57-20, that this lap is the first
to expose at exactly this timing window.** The tidepool reduce
(`shadow-pair-plan-rung-reduce`) already reports `Failed` ("1/2 sibling(s)
succeeded, below reduce.minSuccess=2") purely as a downstream consequence of
this corrupted Task record — `relap2-task-reduce-final.yaml`.

**Per this plan's own stop-contract ("never fake evidence, never apply a
vacuous baseline"), `system-experiment.yaml` was deliberately NOT applied
this lap.** Applying it would dispatch the floor evaluator against a Task
record we independently know to be wrong (`deriveShadowFloorContext` treats
`Succeeded`/`Failed` as equally terminal per Lap 1's own finding, so it would
score sibling 1 as "0 children, catastrophic regression" — a verdict that
would misrepresent what the candidate actually did). No `floor-verdict.json`
was produced this lap, deliberately — writing one from this corrupted state
would be the exact "fake evidence" this plan's stop-contract forbids.

**Cost this lap: 19 cents tracked** (`Project.Status.Budget.costSpentCents`),
well under both caps (`absoluteCapCents: 500`, `evalCapCents: 200`) —
`relap2-project-final.yaml`.

**Deviation logged (Rule 3 — blocking issue, unrelated to the controller
race above):** the LangGraph image did not build from HEAD at all until a
one-line Dockerfile fix — plan 57-20 added
`cmd/tide-langgraph-verifier/verifier/planner_prompt.py` (the module
`render_planner_system_prompt` that carries the whole fix) but never added
it to `cmd/tide-langgraph-verifier/Dockerfile`'s explicit per-file `COPY`
list or its build-time import-guard `RUN`. Fixed inline (both the `COPY` and
the `RUN ... python -c "import ... verifier.planner_prompt"` guard so a
future omission fails the BUILD again, matching the file's own established
per-file discipline) before any billable dispatch — see commit `<TBD>`.
The pre-spend gate (`render_planner_system_prompt()` asserting
`planRef`/`declaredOutputPaths`/`ChildCRDEmission` all present) passed
cleanly after the fix, confirmed via `docker run --entrypoint python` (the
image's `ENTRYPOINT ["python","-m","verifier"]` means a bare
`docker run <image> python -c ...` appends args to that entrypoint instead
of replacing it — an override is required for any ad hoc invocation of this
image).

**Recommendation — NOT a promotion decision:** author a gap-closure plan for
the `nextAttempt`/`prepareDispatch` race (make the max-attempts check locked
against the Job it may have just itself created within the same dispatch,
or make `nextAttempt` idempotent per-reconcile rather than recomputed from
a live Job list on every retry) before attempting Task 1 a third time. This
is a correctness-affecting defect in the shared Task-dispatch path — not
scoped to this fixture — and should get the same root-cause treatment 57-19
gave the winner-integration false-green, including a regression test. Task 2
(operator approval) and Task 3 (promotion + rollback) remain UNREACHED.

**Cluster left up, NOT torn down**, so the operator or a gap-closure plan can
inspect `tide-shadow-pair-plan-rung` live: the real, successful LangGraph Job
output is still readable off the pod's terminated container status and the
PVC, even though the Task CR itself is stuck Failed.

## Files added this lap

- `relap2-task-s1-final.yaml` / `relap2-task-s0-final.yaml` /
  `relap2-task-reduce-final.yaml` — live Task state proving the corruption
- `relap2-job-s1-final.yaml` — the real Job showing `Complete`/`succeeded: 1`
  against the Task's `Failed` record
- `relap2-manager-race-excerpt.log` — the manager log window containing the
  race (secret-scanned: 0 matches beyond the `ANTHROPIC_API_KEY` env var
  NAME in the Job spec, no values)
- `relap2-project-final.yaml` — live budget state (19 cents, both caps intact)

---

## Lap 1 (original) — Verdict: FLOOR NOT CLEARED — STOPPED before Task 2

**This is not a routine approve/reject checkpoint.** The LangGraph candidate
crashed before producing any output. Task 1's own automated verify FAILS
(confirmed by running it — `AssertionError: no LangGraph children captured`).
Per this plan's D-05 ("no escape hatch — a rung that resists gets iterated
until it clears, never recorded as an incumbent-stays outcome"), this result is written up
as a specific, root-caused failure for a gap-closure plan, not presented to
the operator as a normal promotion decision. **Task 2 (the approval
checkpoint) was NOT reached; nothing is pending an operator decision on
"approve vs. reject the floor verdict".** What IS pending is an operator
decision on how to root-cause and fix the candidate's crash before another
billable lap is attempted — see "Recommendation" below.

## What happened

Both siblings dispatched on their intended production images (confirmed:
`envelopes-in-out.txt`, `termination-messages.txt`):

| Sibling | Image | Model | Result |
|---|---|---|---|
| s0 (CLI, reference, index 0) | `ghcr.io/jsquirrelz/tide-claude-subagent:57-18` | `claude-sonnet-4-6` | **Succeeded** — authored `PLAN.md` + 3 `children/*.json` (84 insertions), committed `3713675` on its own `tide/wt-84028ad2-...` branch |
| s1 (LangGraph, candidate, index 1) | `ghcr.io/jsquirrelz/tide-langgraph-verifier:test` | `claude-sonnet-4-6` | **FAILED**, exitCode=1: `agent-error: Recursion limit of 100 reached without hitting a stop condition` — zero children, zero commits, its `tide/wt-4f73566d-...` branch is byte-identical to the run branch tip |

The tidepool reduce (`shadow-pair-plan-rung-reduce`) reported **Failed**:
`"tidepool group failed: 1/2 sibling(s) succeeded, below reduce.minSuccess=2"`
(reason `TidepoolGroupFailed`). No winner was ever selected or stamped
(`LabelTidepoolWinner` absent from every Task in the namespace — see
`crd-state-and-budget.txt`).

The SystemExperiment still dispatched its floor-semantics evaluator directly
against the two live sibling Tasks (`deriveShadowFloorContext` treats
`Succeeded` and `Failed` as equally terminal — it does not require a reduce
winner), reached `AwaitingApproval`, and rendered:

```
verdict: BLOCKED
summary: Candidate emission is completely empty (0 children) — this is a
         catastrophic regression that fails the floor on multiple criteria
         and makes any substantive evaluation impossible.
```

4 findings, all `severity: blocker`, `confidence: high`, covering all four
floor criteria (schema validity, decomposition faithfulness, dependency
coherence, catastrophic regression) — see `floor-verdict.json` and
`judge-rationale.txt`. No `PromotionRecord` was written; no
`tide approve --system` was run.

## Task 1's own five confirmations

1. **Both siblings ran on the intended production images.** ✅ Confirmed —
   `ghcr.io/jsquirrelz/tide-claude-subagent:57-18` (s0) and
   `ghcr.io/jsquirrelz/tide-langgraph-verifier:test` (s1), model
   `claude-sonnet-4-6` for both (`envelopes-in-out.txt`).
2. **The LangGraph sibling emitted schema-constrained children and committed
   them.** ❌ **FAILS.** Zero children, zero commits (`termination-messages.txt`,
   `sibling-branches.txt` — s1's branch SHA is byte-identical to the run
   branch tip).
3. **The experiment reached `AwaitingApproval` with a populated
   `Status.Evaluation`.** ✅ Confirmed — `crd-state-and-budget.txt`
   (`status.evaluation.decision: BLOCKED`).
4. **No promotion was auto-applied.** ✅ Confirmed — no `PromotionRecord`
   anywhere in `crd-state-and-budget.txt`.
5. **The live `spec.baseline.ref` is the CLI sibling's own `tide/wt-<uid>`
   branch.** ✅ Confirmed — `baseline-ref-applied.txt`'s 4 lines resolve and
   match exactly; the branch carries a real commit
   (`sibling-branches.txt`).

**Confirmation 2 fails.** Per the plan's own instruction ("If the floor
verdict is not clearable, do NOT record an incumbent-stays outcome and do NOT relax the
floor. Write the specific failure into the evidence bundle and stop for a
gap-closure plan"), this executor stopped here.

## Root cause (independently corroborated, not judge-supplied)

The LangGraph candidate's own subagent container terminated with:

```
agent-error: Recursion limit of 100 reached without hitting a stop condition.
You can increase the limit by setting the `recursion_limit` config key.
For troubleshooting, visit:
https://docs.langchain.com/oss/python/langgraph/errors/GRAPH_RECURSION_LIMIT
```

`RECURSION_LIMIT = 100` is a hardcoded constant
(`cmd/tide-langgraph-verifier/verifier/agent.py:51`), not configurable per
dispatch. This is genuinely new evidence: the SAME fixture, the SAME
production-tier model (`claude-sonnet-4-6`), and the SAME candidate image
family already succeeded once before, cleanly, with 2 real children, in plan
57-14's mechanics lap (`57-14-rung1-mechanics/out-sibling-1.json`,
`childCount: 2`, `exitCode: 0`). This run is the first time this exact path
has been exercised at full production scale with real API latency/behavior
under this plan's specific fixture-prompt.md shape and DID NOT reproduce that
prior success — the graph looped for 100 steps without reaching an END
condition. Whether this is a deterministic control-flow bug in the LangGraph
agent's graph (an edge that never routes to a terminal node under some
tool-response shape) or a non-deterministic path a real, more capable
production-tier model can wander into that a cheaper/simpler run did not, is
NOT established by this evidence alone — no LangGraph internal tool-call
trace was captured (`pod-s0-subagent.log` / `pod-s1-subagent.log` are both
empty; the subagent container does not appear to log to stdout/stderr in
this image, only the terminal envelope). This is flagged as an open question
for the gap-closure plan's own investigation, not resolved here.

## Rogue-Job note (operational, not a product defect — same shape as 57-14)

An ordinary (non-tidepool) Plan-level planner Job
(`tide-plan-d21e8df6-...-1`, `role=planner`, `level=plan`, empty prompt) was
auto-dispatched by the reconciler against the hand-authored Plan immediately
upon its creation — before either tidepool sibling ran — because
`Project.Spec.Subagent.Levels.plan.image` (this fixture's own pinned
CLI/LangGraph override) resolves for ANY plan-level dispatch, not only the
tidepool group. This is the exact shape plan 57-14's mechanics lap already
documented and defused (`57-14-rung1-mechanics/run.log` lines 27-38). Caught
via `kubectl get jobs` within ~15s and deleted; confirmed it did not
recreate over 30s of subsequent polling. See `run.log` and `COST.md` for
full detail. Not a Task 1 blocker — flagged for transparency and for
whoever authors a future rung's fixture apply procedure (this rogue
dispatch will recur on EVERY fresh apply of this fixture shape, and README
step numbering — 0b before step 1 — needs a documentation fix; also flagged
in `run.log`).

## Cost

**27 cents tracked** (`Project.Status.Budget.costSpentCents`), a floor — see
`COST.md` for the full breakdown and the known D-1 gap (the LangGraph
verifier image, used by both the candidate sibling and the floor evaluator,
does not populate `EnvelopeOut.Usage`). Well under both
`absoluteCapCents: 500` and `evalCapCents: 200`.

## Recommendation (not a promotion decision — a debugging decision)

Per D-05, this is NOT recorded as an incumbent-stays outcome (D-05). The plan rung has not yet had
a fair, complete lap against the production tier — this lap's candidate
crashed before producing evidence the floor judge could meaningfully assess
beyond "it produced nothing". Recommend:

1. A gap-closure plan investigating the LangGraph recursion-limit crash:
   reproduce (re-run this exact fixture, ideally with verbose LangGraph
   tracing/logging enabled so the tool-call loop is observable, not just its
   terminal error), determine whether it is a deterministic graph bug or a
   non-deterministic real-model behavior, and fix at the root (or, if
   genuinely non-deterministic and rare, document the retry/backoff
   contract this rung needs before another billable lap is attempted).
2. Only after that fix lands: re-run Task 1 of this plan (a fresh billable
   lap) to get a floor verdict the candidate actually has a chance to clear.
3. Task 2 (operator approval) and Task 3 (promotion + rollback proof) of
   this plan are UNCHANGED and UNREACHED — they still require a Task 1 that
   clears its own automated verify, which this lap did not produce.

## Cluster state

**Left up, NOT torn down**, per this executor's stop-contract, so the
operator or a gap-closure plan can inspect it live:
`tide-shadow-pair-plan-rung` namespace, `SystemExperiment` at
`AwaitingApproval`, no `PromotionRecord`. The one-off debug pod
(`shadow-pair-debug`) used to read git/envelope state has been deleted;
everything else (Project, Milestone, Phase, Plan, Tasks, SystemCandidate,
SystemExperiment) is untouched.

## Files in this bundle

- `run.log` / `run.clean.log` — full command transcript (secret-free,
  verified against the bundle-wide credential scan → 0 matches)
- `manager.log` — controller manager log for the run window
- `sibling-0-children/` — s0's (CLI) 3 committed child Task CRDs
- `sibling-1-children/` — **empty** (s1/LangGraph produced zero children —
  this emptiness IS the evidence, not a capture gap)
- `sibling-0-branch-dump.txt` — s0's commit diff-stat + full PLAN.md +
  children content
- `sibling-branches.txt` — `git branch -a` + per-branch `log`/`diff --stat`
  proving branch-per-sibling isolation for s0 and s1's empty branch
- `envelopes-in-out.txt` — both siblings' raw `in.json`/`out.json`
- `termination-messages.txt` — both siblings' pod termination messages
  (the raw recursion-limit error for s1)
- `evaluator-envelopes.txt` — the floor evaluator's raw `in.json`/`out.json`
  (including the full rendered prompt)
- `baseline-ref-applied.txt` — the 4-line D-02 baseline resolution
  (verified: line 3 == "tide/wt-" + line 2, line 4 == line 3)
- `floor-verdict.json` — the raw `GateDecision` (`verdict`/`summary`/
  `findings`)
- `judge-rationale.txt` — human-readable rationale + root-cause annotation
- `crd-state-and-budget.txt` — full CRD state for the experiment,
  candidate, reduce, both sibling Tasks, Project, plus the README-step-6
  winner-materialization check (empty — no winner was ever selected)
- `COST.md` — actual spend (27 cents tracked, floor)
- `RESULT.md` — this file

---

## Cluster teardown (2026-07-30)

`kind delete cluster --name tide-test` executed at plan close after `levels-final.txt`
was captured; `kind get clusters` returns no clusters. The promoted end-state, the
rollback proof, and every capture above were taken off the LIVE objects before deletion.
