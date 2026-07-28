# Plan 57-15 Task 1 — live billable plan-rung shadow-pair — RESULT

**Run:** 2026-07-28, kind `tide-test`, HEAD-built images (controller:test /
tide-reporter:test carrying plan 57-19's winner-integration fix), real
`ghcr.io/jsquirrelz/tide-claude-subagent:57-18` (CLI reference) +
`ghcr.io/jsquirrelz/tide-langgraph-verifier:test` (LangGraph candidate, HEAD),
real Anthropic API, production-tier model `claude-sonnet-4-6`.

## Verdict: FLOOR NOT CLEARED — STOPPED before Task 2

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
