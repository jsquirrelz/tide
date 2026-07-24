# Phase 56 Plan 10 Task 2 — D-14.2 Billable Judge Proof — RESULT

**Run:** 2026-07-24, kind `tide-test`, real `ghcr.io/jsquirrelz/tide-claude-subagent`
(built from current main, tag `56-billable`), real Anthropic API. Task-level
subagent scoped to the real image; all planner tiers ran on the stub (zero-cost,
idempotent no-ops — the hierarchy is hand-authored).

**Bar:** the fixture drives to **Plan Succeeded** via winner-only integration
(the tidepool lives under the Plan; the 56-09 ceiling proof stopped at the same
bar). Phase/Milestone/Project deliberately do not advance — each would need its
own `ValidationState=Validated` stamp the fixture does not provide, exactly as
the Plan needs step 7b.

## Verdict: PASSED — every mechanism the billable prong exists to prove is proven live.

| Assertion | Evidence | Status |
|---|---|---|
| Config-declared expansion (1 Task → 3 siblings + reduce CR) | `kubectl get task` — s0/s1/s2 (sibling) + reduce | ✅ |
| Real fan-out: 3 siblings author real diffs on per-sibling `tide/wt-<uid>` branches | `winner-only-integration.txt` (3 wt-* branches, distinct SHAs) | ✅ |
| All 3 siblings dispatch + Succeed (D-13 fix live) | s0/s1/s2 = Succeeded (pre-fix only 1 dispatched) | ✅ |
| Real LLM judge reduce dispatched (real Job) | reduce cond `Running(Dispatched): tidepool judge Job …` | ✅ |
| Judge selects a valid winner | reduce cond `Succeeded(TidepoolJudgeApproved): selected winner "judge-fixture-reduce-s0"`; `reduce.json = {"winner":"judge-fixture-reduce-s0"}` | ✅ |
| Winner relayed to controller (winner-relay fix live) | reduce Succeeded (pre-fix: fail-closed `invalid winner ""`) | ✅ |
| `LabelTidepoolWinner` stamped on winner only | s0 `tidepool-winner=true`; s1/s2 unset | ✅ |
| **Winner-only integration (PRIMARY, T-56-10-02)** | ancestry: `wt-82dc40ec`(s0) INTEGRATED into run branch; `wt-f0cbad1e`(s1) + `wt-a035203f`(s2) ABSENT | ✅ |
| Plan reaches Succeeded (parent-Plan succession) | `plan.status.phase=Succeeded` | ✅ |
| Real cost, bounded well under cap | `Project.Status.Budget.costSpentCents=106` (~$1.06), cap 500¢ | ✅ |

### PRIMARY assertion — the git graph (from the shared PVC `repo.git`)

```
*   d79c975 tide: integrate tide/wt-82dc40ec…    <- run branch HEAD (winner s0 merged)
|\
| * 3c7baf1 tide: task 82dc40ec… authored        <- s0 (WINNER)
* | f3b07a0 tide: project complete
|/
| * e8e70bf tide: task a035203f… authored         <- s2 (LOSER) — dangling, never integrated
|/
| * cf9ba32 tide: task f0cbad1e… authored         <- s1 (LOSER) — dangling, never integrated
|/
* abf08cc tide: stage planning artifacts (project)
* 7d3a588 Initial fixture content
```

Only the judge-selected winner's commit reached the run branch. The two losers'
commits are dangling on their own `tide/wt-*` branches, absent from the run
branch's history (`git merge-base --is-ancestor` confirms). See
`winner-only-integration.txt`.

## Two product defects surfaced live and root-fixed (both with TDD regression tests)

Both are defects the **zero-spend ceiling proof (56-09) structurally could not
catch** — the billable prong is the first thing to exercise D-13 under a tight
cap and the judge winner-relay with a real winner.

1. **D-13 whole-group reservation double-count** (`internal/controller/tidepool_rails.go`).
   `ensureTidepoolGroupReservation` re-checked `HasHeadroom(fullGroupTotal)` on
   every sibling reconcile, but `TotalReserved()` already contained that group's
   own standing reservation → after the first sibling admitted the group, every
   other sibling double-counted and blocked permanently (`tidepool group
   reservation of 400 cents would exceed the budget cap`). A tidepool with a cap
   < ~2× its group reservation deadlocked at 1 sibling; minSuccess unreachable.
   **Fix:** charge only the *incremental* reservation (full total minus what the
   group already holds) → idempotent admission. Regression test:
   `TestEnsureTidepoolGroupReservation_ReEntrant_AdmitsAllSiblingsUnderTightCap`.

2. **Reduce winner-relay drop** (`internal/dispatch/podjob/backend.go`) — the P51
   nil-verdict-relay bug's exact twin. `PodStatusEnvelopeReader.ReadOut`
   unmarshalled the cross-namespace `TerminationStub` straight into `EnvelopeOut`
   but never grafted `stub.ReduceWinner → out.Reduce` (the stub's `reduceWinner`
   key ≠ the `reduce` object), unlike `ReadVerifierOut` which grafts
   `GateDecision → Verdict`. So a real judge that wrote `reduce.json` +
   `out.json.reduce.winner` correctly still fail-closed on an empty winner.
   **Fix:** graft `stub.ReduceWinner` in `ReadOut`, mirroring `ReadVerifierOut`.
   Regression test: `TestPodStatusEnvelopeReader_ReadOut_GraftsStubReduceWinner`.

## Two fixture defects fixed (never applied to a live CRD before — Task 1 was static-only)

1. **YAML 1.1 boolean-key coercion** (`tidepool-task.yaml`): the bare key `n:`
   was parsed as boolean `false` by kubectl's YAML→JSON converter →
   `unknown field spec.tidepool.false`. Quoted the key.
2. **Cap below the group reservation** (`hierarchy.yaml`): `absoluteCapCents: 200`
   ($2) is structurally below the 400¢ whole-group reservation (3×100 + judge
   100) at the manager's default 100¢/dispatch estimate → blocked before any
   spend. Raised to 500¢ (operator-approved) and scoped the real subagent image
   to the task level so only the tidepool is billable.

## Budget reserve → settle → release (observed across the run)

- **Reserve:** the D-13 gate reserved the whole group up front — 3 siblings ×
  100¢ + judge 100¢ = **400¢** (observed as the `BudgetCapReached` message
  before the fix; admitted under the 500¢ cap after).
- **Settle:** `costSpentCents` accrued 0 → 18 → 98 → **106** as each real
  dispatch's actual usage rolled up (far below the 100¢/dispatch reservation).
- **Release:** reservations freed on each task's completion — the manager's next
  restart rederived `totalReservedCents: 0` from zero in-flight jobs.

## Cost

**$1.06 total** (106¢), well under the $5 cap. Judge re-dispatch (after the
winner-relay fix) was 8¢; the paid sibling authoring (~86¢) was reused rather
than re-run. Per-dispatch example (judge): in=4874 out=2166 cacheRead=146483
→ 8¢.

## Caveats / notes (transparent)

- **Verify tier disabled for this run** (`subagent.verify.posture=disabled`) to
  keep the proof focused on fan-out+reduce+integration and off the verifier's
  cost/image surface. Consequence: siblings carry no differentiating verdicts,
  and the D-06 reduce contract gives the judge refs-only (no diffs) — so the
  judge legitimately had no basis to differentiate three equally-Succeeded
  siblings and selected s0 by **deterministic ordering** (see
  `judge-rationale.txt`). The *mechanism* (select → relay → winner-only
  integrate) is fully proven; *meaningful* judging needs verify-on so siblings
  carry verdicts. Not a defect — a use-mode note.
- **Mid-run manager restarts** (to deploy the two fixes) left one cosmetic git
  ordering artifact (`tide: project complete` sequenced before the winner
  integration merge). The winner-only ancestry proof is restart-independent and
  unaffected.
- **Dashboard screenshot** not captured (the dashboard image isn't built/loaded
  in this controller-only deploy; the CRD + git evidence is authoritative).
  Available as a follow-up on request.
