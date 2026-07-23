---
phase: 55-system-loop-eval-gated-promotion-machinery
plan: 08
subsystem: system-loop
tags: [kind, live-proof, evaluator, langgraph-verifier, promotion, rollback, eval-budget, cli]

# Dependency graph
requires:
  - phase: 55-system-loop-eval-gated-promotion-machinery (plans 01-07)
    provides: SystemCandidate/SystemExperiment CRDs, manifest-intersection anti-gaming, eval-budget halt, AwaitingApproval park, approve/reject/rollback reconciler arms, tide approve --system CLI
provides:
  - Live billable proof that the full SYS-01 path works end-to-end on a real cluster: evaluator dispatch → evidence packet → AwaitingApproval park → tide approve --system → promotion applied → one-annotation rollback restores the prior value
  - Live proof that SYS-03's manifest-intersection block stops a gaming candidate structurally, with zero evaluator Jobs created
  - Live proof that SYS-04's eval-budget halt isolates experiment spend from production dispatch on the same project
  - Four live-only defects found and root-fixed on the shipped path (evaluator verdict never written, verifier tools crash with no worktree, evaluator prompt missing tool-access context, sticky eval-halt hazard)
  - New `tide resume --system <experiment>` CLI verb (explicit one-shot resume for a sticky eval-budget halt)
  - Operator sign-off recorded — SYS-01/SYS-03/SYS-04 now fully delivered per the milestone's binding live-proof constraint
affects: [57-langgraph-rung-ladder-sys02, 62-oversight-command-surface]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Sticky halt requiring explicit operator resume — a halted condition never self-clears on headroom/state change alone; only a one-shot resume annotation, re-derived fresh, clears it (Oversight principle applied to spend; mirrors the approve-system annotation pattern)"
    - "Free-path-before-billable-path live proof sequencing — every static gate and zero-cost live check runs before any billable dispatch, so real defects are caught without spend"

key-files:
  created:
    - .planning/phases/55-system-loop-eval-gated-promotion-machinery/55-LIVE-evidence/ (16 capture files + EVIDENCE.md index)
    - .planning/phases/55-system-loop-eval-gated-promotion-machinery/deferred-items.md
    - cmd/tide-langgraph-verifier/verifier/tests/test_tools.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_verdict.py
    - internal/systemloop/experiment_controller_test.go (sticky-halt + resume specs added)
    - cmd/tide/resume_test.go (--system coverage added)
  modified:
    - cmd/tide-langgraph-verifier/verifier/tools.py
    - cmd/tide-langgraph-verifier/verifier/verdict.py
    - cmd/tide-langgraph-verifier/verifier/__main__.py
    - internal/subagent/common/templates/system_verifier.tmpl
    - internal/systemloop/experiment_controller.go
    - internal/systemloop/promotion_test.go
    - cmd/tide/resume.go
    - api/v1alpha3/shared_types.go

key-decisions:
  - "SYS-04 eval-budget halt is sticky: once ConditionEvalBudgetHalt=True, only an explicit tide resume --system <experiment> annotation clears it — headroom appearing alone (e.g. an operator raising EvalCapCents to fund a different experiment) never auto-resumes a halted one. Operator-directed after live evidence showed the prior auto-clear-on-headroom behavior implicitly re-authorizes ALL halted experiments on a project whenever ANY one gets funded."
  - "The costCents=0 gap (tide-langgraph-verifier's EnvelopeOut never carries real Usage) is deferred, not root-fixed inline — cross-cutting pre-existing gap (also affects Task-loop verify-completion cost rollup), needs new infrastructure (LangChain usage-metadata extraction + a pricing table), not a contained fix. Tracked as deferred-items.md D-1."
  - "Verify tier explicitly disabled for production Task dispatch in this proof (stub subagent image) so the ONLY billable dispatch in the entire live run is the System-loop evaluator itself — keeps the SC4 isolation proof free and the billable surface to exactly one real Anthropic call."

requirements-completed: [SYS-01, SYS-03, SYS-04]

# Metrics
duration: 5h28m (2026-07-22 16:43–22:11 across two live sessions, with an approx. 4h operator-review/root-cause-investigation gap between the initial evidence capture and the sticky-halt fix; plan closeout finalized 2026-07-23)
completed: 2026-07-23
---

# Phase 55 Plan 08: System Loop Live Billable Proof Summary

**Live billable System-loop promotion proven end-to-end on kind — a real evaluator verdict parks the experiment for approval, `tide approve --system` promotes it, one annotation rolls it back byte-identical; along the way, four live-only defects (verdict never written, no-worktree crash, missing tool-access context, sticky eval-halt hazard) were found and root-fixed on the shipped path, and the milestone's binding live-proof constraint is now satisfied for SYS-01/SYS-03/SYS-04.**

## Performance

- **Duration:** 5h28m wall-clock across the full plan (16:43–22:11 on 2026-07-22), including an operator review/investigation gap; closeout (sign-off recording, SUMMARY, requirements marks, cluster teardown) finalized 2026-07-23
- **Started:** 2026-07-22T16:43:01-04:00
- **Completed:** 2026-07-23 (closeout)
- **Tasks:** 3 (2 auto + 1 checkpoint)
- **Files modified:** 30 across the plan's commits (16 evidence captures + 1 evidence index + 1 deferred-items doc + 12 production/test source files)

## Accomplishments

- Full SYS-01 round trip witnessed live on a real cluster: real `claude-opus-4-8` evaluator dispatch via credproxy → evidence packet with findings → AwaitingApproval park naming the exact approve command → `tide approve --system` transcript → `status.phase=Succeeded` with a recorded `PromotionRecord` → live `Levels.task.model` flip → one-annotation rollback (`tideproject.k8s/rollback-system=true`) restoring a byte-identical `spec.subagent` extract
- SYS-03 anti-gaming proven structural, not prompt-based: a candidate touching `internal/eval/render_test.go` reaches `ManifestBlocked` with zero evaluator Jobs ever created
- SYS-04 eval-budget isolation proven live, not just in envtest: an unset-cap experiment halts with `ConditionEvalBudgetHalt=True Reason=EvalBudgetNotConfigured` while the SAME project's production Milestone→Phase→Plan→Task cascade continues dispatching and completing normally in the same window
- Three real defects that would have silently fail-closed every System-loop evaluation were found and root-fixed on the shipped path before the billable proof could even produce a real verdict (see Deviations)
- A fourth, more serious defect was found during the operator's evidence review, not by the plan's own tasks: the eval-budget halt auto-cleared on ANY budget increase, not just the one funding the halted experiment. Root-caused and fixed live (sticky halt + new `tide resume --system` verb), with a fresh live re-check reproducing the exact incident trigger and proving it no longer fires
- Operator sign-off recorded; SYS-01/SYS-03/SYS-04 marked complete in REQUIREMENTS.md now that the full 55-01..55-08 chain has a live-proof attached, per this milestone's binding constraint

## Task Commits

Each task was committed atomically:

1. **Task 1: Pre-flight — full static suite + free-path live checks** (zero billable spend)
   - `65c1eebb` (docs) — capture SYS-03/SYS-04 free-path live proof evidence
   - `33406b6d` (fix) — drop deprecated `ctrl.Result.Requeue` assertion blocking `make lint` (staticcheck SA1019, pre-existing in 55-06's `promotion_test.go` but blocking this plan's own "every make gate exit 0" acceptance criterion)
2. **Task 2: Billable proof — evaluate → park → approve → promote → rollback**
   - `abb4ac27` (fix) — verifier tools fail gracefully when no worktree is materialized (was crashing the agent loop to an unstructured BLOCKED before any real judgment)
   - `f2e1f016` (fix) — write the System-loop evaluator's LLM verdict at all (was gated entirely behind a Task-loop-only `env.verify` check, so every System-loop dispatch fail-closed to BLOCKED regardless of model output)
   - `7278fea2` (fix) — clarify the evaluator prompt has no tool access (the first real verdict after the two fixes above was an honest BLOCKED caused by the model discovering it has no worktree/gate command and treating that as an unconfirmable-integrity concern; this is the plan's own explicitly-allowed one-time "adjust framing and re-run")
   - `5ed3866c` (docs) — capture SYS-01 billable promotion/rollback live proof evidence (the genuine second verdict: APPROVED)
3. **Task 3: Operator sign-off on the System-loop live proof** (checkpoint — includes the operator-directed sticky-halt root-cause fix surfaced during evidence review, before approval was given)
   - `f2e90623` (fix) — make eval-budget halt sticky; only an explicit resume annotation clears it, never headroom alone
   - `8c1b8b8a` (test) — envtest hazard-closure specs: halt survives repeated reconciles with headroom, resume-with-headroom dispatches, resume-without-headroom re-halts
   - `45c7b018` (fix) — add `tide resume --system <experiment>` CLI verb mirroring `tide approve --system`
   - `da025969` (test) — `cmd/tide` unit coverage for `--system` resume (annotation write, not-halted refusal, wrong-project refusal, not-found, mutual exclusivity with `--retry-failed`, `--help` registration)
   - `42d85291` (fix) — golangci-lint fixups (gocyclo/lll/modernize) on the resume change, no behavior change
   - `db31ba36` (docs) — record sticky-halt root cause, operator decision, and live re-check transcript

**Plan metadata:** (this commit) — record operator sign-off in EVIDENCE.md truth #4, write this SUMMARY, mark SYS-01/SYS-03/SYS-04 complete in REQUIREMENTS.md, tear down the `tide-test` proof cluster

_Note: this plan intermixed `fix`/`test` commits with its own `docs` evidence-capture commits per task, matching the live-proof nature of the work — every defect found while driving toward a real verdict was root-fixed inline before evidence capture continued._

## Files Created/Modified

- `.planning/phases/55-system-loop-eval-gated-promotion-machinery/55-LIVE-evidence/EVIDENCE.md` - indexes every capture against the plan's four must-have truths; truth 4 now PASSED with the sign-off record
- `.planning/phases/55-system-loop-eval-gated-promotion-machinery/55-LIVE-evidence/sys01-*.yaml`, `sys02-*.yaml`, `sys03-*.yaml`, `sys04-*.{yaml,txt}`, `promotion-*.{yaml,txt}` - raw kubectl/CLI captures for the SYS-01/03/04 live proof and the sticky-halt re-check
- `.planning/phases/55-system-loop-eval-gated-promotion-machinery/deferred-items.md` - D-1: `tide-langgraph-verifier`'s `EnvelopeOut` never carries real token/cost `Usage`, root cause and recommended follow-up
- `cmd/tide-langgraph-verifier/verifier/tools.py` - `git_read`/`run_gate_command` check worktree existence up front, return a recoverable tool-result string instead of crashing
- `cmd/tide-langgraph-verifier/verifier/verdict.py` - `parse_gate_decision`, a fail-closed enum backed by the existing `classify_verdict`
- `cmd/tide-langgraph-verifier/verifier/__main__.py` - `level=="system"` branch now assembles and writes a verdict (previously gated entirely behind `env.verify is not None`)
- `internal/subagent/common/templates/system_verifier.tmpl` - explicit paragraph naming the no-worktree/no-gate-command dispatch shape
- `internal/systemloop/experiment_controller.go` - sticky `ConditionEvalBudgetHalt` (headroom alone never clears it; halt message names the resume command; no requeue-on-timer while halted)
- `cmd/tide/resume.go` - `--system <experiment>` explicit-target resume, mutually exclusive with `--retry-failed`, refuses on a non-halted experiment
- `api/v1alpha3/shared_types.go` - resume-system annotation constant

## Decisions Made

- **Sticky eval-budget halt.** Once `ConditionEvalBudgetHalt=True` on a `SystemExperiment`, the reconciler never auto-dispatches it again — even when `Project.Spec.Budget.EvalCapCents` gains headroom — until the operator explicitly resumes it via `tideproject.k8s/resume-system=true` (`tide resume <project> --system <experiment>`). Rationale: the prior auto-clear-on-headroom behavior meant raising the cap to fund ONE experiment silently re-authorized dispatch on EVERY currently-halted experiment on that project — a real spend hazard the live proof itself triggered. "Halt is a hold; resume is a decision" — the same Oversight principle already applied elsewhere in this milestone, now applied to eval spend.
- **CostCents gap deferred, not fixed inline.** `SystemExperiment.Status.CostCents` recorded `0` for a genuinely billable dispatch because `tide-langgraph-verifier`'s envelope never populates `Usage`. This is pre-existing (predates Phase 55), cross-cutting (also affects the Task loop's cost rollup), and its correct fix is new infrastructure, not a contained bug — deferred per the scope-boundary rule to `deferred-items.md` D-1 rather than fabricated or silently patched.
- **Verify tier disabled for production dispatch during the proof.** Production Task execution ran the stub subagent image so the SC4 isolation proof (production dispatch continuing during an eval halt) was free; only the System-loop evaluator itself made a real billable call. Keeps the live proof's total spend to exactly one Anthropic API call.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Verifier tools crashed the agent loop with no worktree materialized**
- **Found during:** Task 2 (driving toward the real billable dispatch)
- **Issue:** `subprocess.run(cwd=...)` in `git_read`/`run_gate_command` raised an uncaught `FileNotFoundError` against the System-loop evaluator's non-existent worktree dir; the outer `try/except` in `__main__.main()` turned that into an unstructured `agent-error` that fail-closed to BLOCKED with zero real judgment, before any `GateDecision` was ever emitted.
- **Fix:** Both tools now check worktree existence up front and return a normal, recoverable tool-result string instead of raising.
- **Files modified:** `cmd/tide-langgraph-verifier/verifier/tools.py`
- **Verification:** 4 new regression tests (`test_tools.py`); confirmed live — the evaluator no longer crashes on tool invocation with no worktree.
- **Committed in:** `abb4ac27`

**2. [Rule 1 - Bug] System-loop evaluator's LLM verdict was never written at all**
- **Found during:** Task 2
- **Issue:** `main()`'s verdict-assembly in `cmd/tide-langgraph-verifier` is gated entirely behind `env.verify is not None`, which `internal/systemloop/experiment_controller.go`'s `dispatch()` never sets (the System-loop's candidate-vs-baseline judgment has no out-of-band gate command, unlike the Task loop this pipeline was originally built for). `out.json` never carried a `verdict` key, so every System-loop dispatch fail-closed to BLOCKED regardless of what the model actually decided.
- **Fix:** Added `verdict.parse_gate_decision` (fail-closed enum backed by the existing `classify_verdict`) plus a `level=="system"` branch in `main()`.
- **Files modified:** `cmd/tide-langgraph-verifier/verifier/verdict.py`, `cmd/tide-langgraph-verifier/verifier/__main__.py`
- **Verification:** 7 new tests (`test_verdict.py`); confirmed live — a real verdict now reaches the experiment's status.
- **Committed in:** `f2e1f016`

**3. [Rule 1 - Bug] Evaluator prompt never explained it has no tool access**
- **Found during:** Task 2
- **Issue:** With the two bugs above fixed, the FIRST real verdict was an honest BLOCKED: the model tried `git_read` (always bound regardless of what the prompt said), got the new graceful error, and treated the absence of tool access as an unconfirmable-integrity concern across every dimension.
- **Fix:** Added an explicit paragraph to the system-verifier template naming that this dispatch shape has no worktree/gate command by design, redirecting an evidence gap to a normal finding instead of a blanket block. This is the plan's own explicitly-allowed one-time "adjust the candidate/baseline framing once and re-run" — the second real verdict after this fix was the genuine APPROVED captured in evidence.
- **Files modified:** `internal/subagent/common/templates/system_verifier.tmpl`
- **Verification:** Live — the second real evaluator dispatch produced a genuine APPROVED verdict with 5 findings, 0 blockers.
- **Committed in:** `7278fea2`

**4. [Rule 1 - Bug] Pre-existing deprecated `ctrl.Result.Requeue` assertion blocked `make lint`**
- **Found during:** Task 1 (static-gate pass)
- **Issue:** A staticcheck SA1019 in plan 55-06's `promotion_test.go` (`res.Requeue` is deprecated) predates this plan and is unrelated to any of its own files, but blocks the plan's own explicit "every make gate exit code 0" acceptance criterion. An earlier pre-flight run had silently masked this by piping `make lint` through `tail`.
- **Fix:** Replaced with `res.RequeueAfter` (already asserted zero on the preceding line) — the modern, sufficient check for "no requeue scheduled."
- **Files modified:** `internal/systemloop/promotion_test.go`
- **Verification:** `make lint` — 0 issues, verified via explicit `MAKE_EXIT`, not a piped summary.
- **Committed in:** `33406b6d`

### Architectural Change (operator-directed, Rule 4)

**5. [Rule 4 - Architectural] SYS-04 eval-budget halt was not sticky — any budget increase silently re-authorized every currently-halted experiment on the project**
- **Found during:** Task 3 (operator's evidence review, before sign-off)
- **Issue:** `internal/systemloop/experiment_controller.go`'s SYS-04 budget-gate halt requeued every 30s while halted. The moment `Project.Spec.Budget.EvalCapCents` gained ANY headroom, the very next poll's `default` branch cleared `ConditionEvalBudgetHalt` and dispatched — no distinction between "the operator funded THIS experiment" and "the operator funded SOME experiment, and this halted one happened to poll at the right moment." The live incident: raising the cap to fund `promotion-experiment` (Task 2) also cleared `budget-test-experiment`'s halt (Task 1's free-path fixture), which began dispatching its own uninvited evaluator Job — caught and deleted before its container produced any output, so it never reached the Anthropic API, but it is a real spend hazard on the shipped path.
- **Why Rule 4, not Rule 1-3:** this changes the halt-condition's clearing semantics (a behavioral contract change, not a bug in the narrow sense) and adds a new CLI verb — the operator was consulted and made the call before the fix proceeded, per the checkpoint's "on reported issues: diagnose, surface the gap, never brute-force past an operator observation" protocol.
- **Operator decision:** sticky halt — only an explicit `tideproject.k8s/resume-system=true` annotation (`tide resume --system`) clears a halted experiment; headroom alone never does.
- **Fix:** `internal/systemloop/experiment_controller.go` (sticky halt, no timer requeue while halted, halt message names the resume command); new `cmd/tide/resume.go` `--system` verb (mutually exclusive with `--retry-failed`, refuses on a non-halted experiment); `api/v1alpha3/shared_types.go` resume-system annotation constant.
- **Files modified:** `internal/systemloop/experiment_controller.go`, `internal/systemloop/experiment_controller_test.go`, `cmd/tide/resume.go`, `cmd/tide/resume_test.go`, `cmd/tide/resume_failure_test.go`, `api/v1alpha3/shared_types.go`
- **Verification:** 2 new envtest specs (halt survives repeated reconciles with headroom; resume-with/without-headroom); full `cmd/tide` unit suite for `--system`; live re-check on the same cluster reproducing the exact incident trigger (raise cap without resuming) polled every 5s for 95s (18 samples, exceeding the 3×30s requirement) — zero Jobs, halt stayed True throughout, `resourceVersion` never changed, manager logs show zero dispatch lines for the halted experiment. `make lint` 0 issues; `make manifests generate` zero working-tree diff; isolation grep (`ConditionEvalBudgetHalt` in `internal/controller/dispatch_helpers.go`) still 0 — SC4 production-dispatch isolation intact.
- **Committed in:** `f2e90623`, `8c1b8b8a`, `45c7b018`, `da025969`, `42d85291`, `db31ba36`

---

**Total deviations:** 5 (4 auto-fixed under Rule 1, 1 operator-directed architectural fix under Rule 4)
**Impact on plan:** All five were necessary for the System-loop's shipped path to actually produce a real verdict and to close a genuine spend-isolation hazard the live proof itself surfaced. No scope creep — every fix is either directly blocking the plan's own acceptance criteria or a defect the plan's live-proof purpose exists specifically to catch ("wired but never ran the shipped path," this project's own recurring defect class).

## Issues Encountered

- An unplanned second billable dispatch (`budget-test-experiment` re-triggering once `Budget.EvalCapCents` was raised for Task 2, before the sticky-halt fix existed) was caught and its Job/Pod deleted before the container produced any output (empty `kubectl logs`) — it never reached the Anthropic API and cost nothing. This is the live incident that led directly to the Rule 4 sticky-halt fix above; no separate resolution needed beyond that fix.
- `status.costCents` recorded `0` for the genuinely billable `promotion-experiment` dispatch — not a bug introduced by this plan, but a pre-existing gap in `tide-langgraph-verifier`'s envelope (`EnvelopeOut.Usage` never populated). Captured honestly rather than fabricated; tracked in `deferred-items.md` D-1 with root cause and recommended follow-up (LangChain usage-metadata extraction + a per-model pricing table, benefiting the Task loop's own cost rollup too).

## User Setup Required

None - no external service configuration required. (The live proof used the operator's existing `~/.tide/anthropic.key`, already set up in a prior phase.)

## Next Phase Readiness

- SYS-01/SYS-02(consumer)/SYS-03/SYS-04's promotion machinery is now live-proven end-to-end; Phase 57 (SYS-02, the LangGraph rung ladder) can ride this mechanism as its first real consumer with confidence the underlying path works, not just passes envtest.
- The sticky-halt pattern ("halt is a hold; resume is a decision") is a precedent Phase 62 (Oversight command surface, OVR-01..05) should reuse rather than reinvent for cull/rescope/budget-envelope halts.
- Deferred: `deferred-items.md` D-1 (CostCents/Usage extraction) is a real gap worth a small dedicated follow-up plan or quick-task — not a blocker for any currently-scoped phase, but the eval-pool's real-dollar exhaustion guarantee is inert until it lands.
- Proof cluster `tide-test` torn down after sign-off per the plan's default disposition; `kind-tide-dogfood` was never touched.

---
*Phase: 55-system-loop-eval-gated-promotion-machinery*
*Completed: 2026-07-23*

## Self-Check: PASSED

All 12 task commits (`65c1eebb`, `abb4ac27`, `f2e1f016`, `7278fea2`, `33406b6d`, `5ed3866c`, `f2e90623`, `8c1b8b8a`, `45c7b018`, `da025969`, `42d85291`, `db31ba36`) verified present in `git log --oneline --all`. `55-LIVE-evidence/EVIDENCE.md` verified to contain the recorded sign-off text under truth 4. `deferred-items.md` verified present. Proof cluster `tide-test` verified torn down (`kind get clusters` returns none); `kind-tide-dogfood` was never referenced or touched during this closeout.
