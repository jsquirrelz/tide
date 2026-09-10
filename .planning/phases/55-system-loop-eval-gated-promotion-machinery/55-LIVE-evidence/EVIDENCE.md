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

**PASSED.** Operator reviewed this EVIDENCE.md index (including the
sticky-halt fix and its live re-check) against the checkpoint's
`how-to-verify` steps and responded "Approved" on 2026-07-22. Approval
recorded in `55-08-SUMMARY.md` frontmatter (`sign-off` field) and Task
Commits section.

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
`kubectl logs`), so it never reached the Anthropic API.

**Correction (operator-directed root-cause fix, post-sign-off-review):** the
paragraph above originally framed this as a fixture-design lesson. On
review of this evidence, the operator asked for the actual root cause and
directed a proper fix rather than a fixture workaround — see "SYS-04
sticky-halt hazard-fix" below. It is a product defect, not a fixture
ordering mistake: SYS-04's free-path halt requeued on a 30s timer, so ANY
operator raising `Budget.EvalCapCents` for ANY reason implicitly
re-authorized dispatch on EVERY currently-halted experiment on that
project, not just the one the raise was intended to fund. Sharing one
Project between a free-path halt fixture and a billable-proof fixture is
exactly the kind of ordinary operator workflow the fix now makes safe.

Full deviation detail: `55-08-SUMMARY.md` "Deviations from Plan".

## SYS-04 sticky-halt hazard-fix (post-sign-off root cause + fix)

**Root cause:** `internal/systemloop/experiment_controller.go`'s SYS-04
budget-gate halt (`reconcilePending` step 4) requeued every 30s while
halted. The moment `Project.Spec.Budget.EvalCapCents` gained headroom, the
very next poll's `default` branch cleared `ConditionEvalBudgetHalt` and
fell straight through to dispatch — no distinction between "the operator
funded THIS experiment" and "the operator funded SOME experiment, and this
halted one happened to poll at the right moment." The live incident above
is the concrete case: raising the cap to fund `promotion-experiment` (Task
2) also cleared `budget-test-experiment`'s halt (Task 1's free-path
fixture), which began dispatching its own uninvited evaluator Job.

**Operator decision (locked):** sticky halt. Once
`ConditionEvalBudgetHalt=True` on a SystemExperiment, the reconciler must
never auto-dispatch it — even when headroom appears — until the operator
explicitly resumes it via a one-shot `tideproject.k8s/resume-system=true`
annotation (`tide resume <project> --system <experiment>`). Halt is a hold;
resume is a decision — the Oversight principle applied to spend.

**Fix commits (on `main`, atomic per logical unit):**

| Commit | Type | Summary |
|---|---|---|
| `f2e90623` | fix | Sticky `ConditionEvalBudgetHalt` in `experiment_controller.go` — headroom alone never clears a halt; only the resume annotation, re-derived fresh, does. No timer requeue while halted (relies on the existing `AnnotationChangedPredicate` self-watch). Halt messages now name the exact resume command. |
| `8c1b8b8a` | test | envtest hazard-closure spec: halt set → cap raised → reconcile 3x (simulating 90s+ of polling) → zero Jobs, halt stays True. Plus resume-with-headroom (dispatches, annotation consumed) and resume-without-headroom (re-halts, annotation still consumed one-shot) specs. |
| `45c7b018` | fix | `tide resume --system <experiment>` — explicit-target CLI surface mirroring `tide approve --system` (T-55-07: never discovered). Refuses on a non-halted experiment. Mutually exclusive with `--retry-failed`. |
| `da025969` | test | `cmd/tide` unit suite for `--system` mirroring `approve_test.go`'s shape (writes-annotation, not-halted refusal, wrong-project refusal, not-found, mutual exclusivity, `--help` flag registration). |
| `42d85291` | fix | golangci-lint fixups (gocyclo/lll/modernize) surfaced by the above — no behavior change. |

**Static gates (all green post-fix):** `make test` MAKE_EXIT=0, zero
`^--- FAIL\|^FAIL\s` matches. `make lint` — 0 issues. `make manifests
generate` — zero working-tree diff (new annotation constant is a plain Go
string, no CRD/RBAC/DeepCopy surface). Isolation grep —
`grep -c ConditionEvalBudgetHalt internal/controller/dispatch_helpers.go`
= 0 (unchanged; the halt remains invisible to production dispatch's shared
`checkDispatchHolds` chokepoint, SC4 intact).

**Free live re-check (same `kind-tide-test` cluster, ns `tide-55-proof`,
zero billable spend):** manager image rebuilt from the fix commit tree,
kind-loaded, rolled out (new pod confirmed on the freshly built image
digest). A fresh `sticky-halt-check-experiment` (reusing Task 1's
`budget-test-candidate` fixture) was created against a cap-unset Project,
halted immediately with the new resume-command message, then the cap was
raised to 500 WITHOUT any resume annotation — reproducing the exact
Task-2 incident trigger. Polled every 5s for 95s (18 samples, exceeding the
3×30s / 90s requirement): job count stayed 0 and the halt condition stayed
`True` at every sample; the experiment's `resourceVersion` never changed
after the halt was first set, and manager logs show zero "dispatched
system evaluator" lines for it. Full transcript and final captured YAML:
`sys04-sticky-halt-no-autodispatch.txt` / `.yaml`. The resume-annotation
clear/re-halt paths were deliberately NOT exercised live (would spend a
real dispatch) — they are proven in the two new envtest specs listed
above.
