# Phase 55 Plan 08 — System Loop Live Billable Proof: Evidence Index

Live run on a fresh `tide-test` kind cluster (namespace `tide-55-proof`),
manager + `tide-langgraph-verifier` images built from this plan's commit
tree, kind-loaded with `imagePullPolicy: IfNotPresent` at the `:test` tag,
real Anthropic key from `~/.tide/anthropic.key`, verify tier explicitly
disabled (`subagent.verify.posture=disabled`) so the ONLY billable dispatch
in this proof is the System-loop evaluator itself. Production Task
execution runs the stub image (`subagent.defaults.image=...tide-stub-subagent:test`)
so the SC4 isolation proof is free — only the evaluator dispatch bills.

Real defects were found live and root-fixed before the billable proof could
complete (see "Deviations" below) — exactly the "wired but never ran the
shipped path" defect class this milestone's binding constraint exists to
catch.

## Must-have truths — evidence index

### 1. "A live billable experiment on kind runs the full SYS-01 path: evaluator dispatch → evidence packet → AwaitingApproval park → tide approve --system → promotion applied → one-annotation rollback restores the prior value"

**PASSED.**

| Step | Evidence |
|---|---|
| Evaluator dispatch (real `claude-opus-4-8` call via credproxy) | `sys01-park-awaiting-approval.yaml` (Job `tide-verifier-system-ac3b3cc6-...-1` dispatched, real APPROVED verdict) |
| Evidence packet (candidate identity/version + evaluation summary) | `sys01-park-awaiting-approval.yaml` (`status.candidateIdentity.model=claude-opus-4-8`, `status.candidateVersion=v1-promotion`, `status.evaluation.decision=APPROVED`); full findings text in `sys01-evaluator-findings.json` (5 findings, 0 blockers — cost/latency tradeoff correctly flagged as `major` for the human) |
| AwaitingApproval park naming the exact approve command | `sys01-park-awaiting-approval.yaml`: `"SystemExperiment awaiting operator promotion approval — run: tide approve tide-55-proof-project --system promotion-experiment (annotation tideproject.k8s/approve-system=true)"` |
| `tide approve --system` transcript | `sys01-approve-transcript.txt` |
| Promotion applied — Phase=Succeeded, PromotionRecord | `sys01-post-approve-succeeded.yaml`: `status.phase=Succeeded`, `status.promotion={mechanism: levelsPatch, level: task, field: model, value: claude-opus-4-8, appliedAt: ...}` |
| Live flip confirmed on the Project spec | `promotion-after-spec-subagent-levels.yaml`: `spec.subagent.levels.task.model: claude-opus-4-8` (was absent before — see truth 4) |
| One-annotation rollback | `kubectl annotate systemexperiment promotion-experiment tideproject.k8s/rollback-system=true` — `sys02-post-rollback-rolledback.yaml`: `status.phase=RolledBack`, condition `RolledBackByUser` |
| Restored value | `promotion-rollback-diff.txt`: `diff` between the before-promotion and post-rollback `spec.subagent` extracts is **empty** — byte-identical restore confirmed |

### 2. "A gaming candidate (ChangedPaths touching internal/eval/) is ManifestBlocked live with zero evaluator Jobs created (SYS-03 on the shipped path)"

**PASSED.** `sys03-manifest-blocked.yaml`: `gaming-experiment` (candidate
`gaming-candidate`, `changedPaths: [internal/eval/render_test.go]`) reaches
`status.phase=ManifestBlocked` with condition `reason=ManifestIntersection`
naming the intersecting path in the message. `sys03-sys04-zero-jobs.txt`:
`kubectl get jobs -A -l 'tideproject.k8s/role=verifier,tideproject.k8s/level=system'`
returns **0** Jobs, captured in the same window as both free-path checks.

### 3. "With the eval budget exhausted/unset, experiments halt with ConditionEvalBudgetHalt while production dispatch on the same project continues (SYS-04's isolation proven live, not just in envtest)"

**PASSED.**
- Halt: `sys04-eval-budget-not-configured.yaml` — `budget-test-experiment`
  (a clean config-kind candidate, zero manifest overlap) carries
  `ConditionEvalBudgetHalt=True Reason=EvalBudgetNotConfigured` while
  `Project.Spec.Budget.EvalCapCents` was unset. Zero Jobs (same
  `sys03-sys04-zero-jobs.txt` capture).
- Isolation: `sys04-production-isolation.txt` — the SAME project's
  Milestone→Phase→Plan→Task cascade (stub image) reached
  `task.status.phase=Succeeded` in the SAME window the halt condition was
  `True`; manager log excerpt shows normal `"resolved subagent dispatch"`
  lines for `task`/`project` controllers with zero `EvalBudgetHalt`
  references; static grep confirms `ConditionEvalBudgetHalt` has 0
  occurrences in `internal/controller/dispatch_helpers.go` (the shared
  production dispatch-hold chokepoint).
- Note: once `Budget.EvalCapCents` was raised for Task 2's billable proof,
  `budget-test-experiment`'s halt cleared and it began dispatching its OWN
  second evaluator Job — outside this plan's single-dispatch budget. Caught
  and deleted before any API call completed (see Deviations). The evidence
  above was captured BEFORE that cap raise, in the experiment's genuine
  halted state.

### 4. "Operator sign-off recorded — the live proof attaches to the phase verification record per the milestone's binding constraint for every new loop-closing path"

Pending Task 3 (this task/plan's blocking checkpoint) — not yet PASSED;
recorded in `55-08-SUMMARY.md` frontmatter once the operator responds.

## Known gap (documented, not fabricated)

`status.costCents` recorded `0` for `promotion-experiment` post-settlement,
despite a real billable Anthropic API call having occurred. Root cause:
`cmd/tide-langgraph-verifier`'s `EnvelopeOut.Usage` has never been populated
by the Python image (pre-existing, predates Phase 55, also affects the Task
loop's own verify-completion cost rollup) — see
`sys01-costcents-gap.txt` and `../deferred-items.md` D-1 for the full
writeup and recommended follow-up. Deferred per the scope-boundary rule
(cross-cutting, pre-existing, requires new infrastructure — not a contained
bug fix).

## Deviations found and root-fixed live

Three real, previously-undiscovered defects surfaced and were root-fixed
before the billable proof could complete — all auto-fixed under Rule 1
(bugs blocking the shipped path from working at all):

1. **`git_read`/`run_gate_command` crashed the whole agent loop when no
   worktree is materialized** (`cmd/tide-langgraph-verifier/verifier/tools.py`,
   commit `abb4ac27`) — `subprocess.run(cwd=...)` raised an uncaught
   `FileNotFoundError` against the System-loop evaluator's non-existent
   worktree dir; `__main__.main()`'s outer try/except turned that into an
   unstructured `agent-error` that fail-closed to BLOCKED with zero real
   judgment, before any GateDecision was ever emitted. Both tools now check
   worktree existence up front and return a normal, recoverable tool-result
   string. 4 new regression tests.
2. **The System-loop evaluator's LLM verdict was never written at all**
   (`cmd/tide-langgraph-verifier/verifier/{verdict,__main__}.py`, commit
   `f2e1f016`) — `main()`'s verdict-assembly is gated entirely behind
   `env.verify is not None`, which `internal/systemloop/experiment_controller.go`'s
   `dispatch()` never sets (the System-loop's candidate-vs-baseline judgment
   has no out-of-band gate command, unlike the Task loop this pipeline was
   built for). `out.json` never carried a `verdict` key, so every
   System-loop dispatch fail-closed to BLOCKED regardless of what the model
   actually decided. Added `verdict.parse_gate_decision` (fail-closed enum
   backed by the existing `classify_verdict`) + a `level=="system"` branch
   in `main()`. 7 new tests.
3. **The evaluator prompt never explained it has no tool access**
   (`internal/subagent/common/templates/system_verifier.tmpl`, commit
   `7278fea2`) — with the two bugs above fixed, the FIRST real verdict was
   an honest BLOCKED: the model tried `git_read` (always bound regardless
   of what the prompt says), got the new graceful error, and treated the
   absence of tool access as an unconfirmable-integrity concern across
   every dimension. Added an explicit paragraph naming this dispatch shape
   has no worktree/gate command by design and redirecting an evidence gap
   to a normal finding instead of a blanket block. This is the plan's one
   allowed "adjust the candidate/baseline framing once and re-run" per its
   own three-strikes guidance — the SECOND real verdict after this fix was
   the genuine APPROVED captured above.

A fourth issue — an unplanned SECOND billable dispatch (`budget-test-experiment`
re-triggering once `Budget.EvalCapCents` was raised for Task 2) — was caught
and deleted (Job + Pod) before its container produced any output (empty
`kubectl logs`), so it never reached the Anthropic API. Documented as a
fixture-design lesson, not a product defect: SYS-04's free-path test and
SYS-01's billable test must not share one Project without deleting the
free-path experiment first once the cap is raised.

Full deviation detail: `55-08-SUMMARY.md` "Deviations from Plan".
