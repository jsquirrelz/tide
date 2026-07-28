# Plan 57-15 Task 1 — live billable plan-rung shadow-pair — RESULT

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
until it clears, never recorded as 'stays CLI'"), this result is written up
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
verdict is not clearable, do NOT record 'stays CLI' and do NOT relax the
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

Per D-05, this is NOT recorded as "stays CLI". The plan rung has not yet had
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
