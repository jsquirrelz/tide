# Plan 57.1-08 — project-rung billable proof — RESULT

## Credit-balance blocker: RESOLVED

The first attempt at Task 1 (below, preserved for the record) failed at an external
Anthropic account credit-balance gate before any output was produced ($0.00 spend). The
operator added credit to the account and the coordinator independently verified live
that a minimal `/v1/messages` call with the real key from `~/.tide/anthropic.key` now
returns HTTP 200 (no credit error) BEFORE this re-run was authorized. This section
records the RE-RUN, which is the plan's actual Task 1 result.

## Task 1 (RE-RUN) — floor CLEARED (`APPROVED`, 0 findings)

Real N=2 billable shadow-pair on the production tier. Both siblings dispatched as
planners at `Level=project, Rung=project`:

- **s0 (CLI reference, quorum winner):** authored a real `MILESTONES.md` and committed
  it plus 3 real `Milestone` children (`milestone-01-add-farewell-function`,
  `milestone-02-wire-farewell-into-main`, `milestone-03-add-farewell-test`, correctly
  `dependsOn`-sequenced) to its own `tide/wt-e1381eb9-cd24-4478-904d-2d616fef86ce`
  branch (commit `6fb78fc`, "tide: task e1381eb9-... authored"). Model
  `claude-opus-4-8` (the `Levels.milestone` tier's chart default — model resolution
  keys off the SAME `levelOverrideKey("project")=="milestone"` collapse the
  promotion's image-field target uses, matching the pattern plans 57.1-04/57.1-06
  already disclosed for their own rungs; verified live via the sibling's own
  `runEvidence.model`, not assumed). `estimatedCostCents=27`.
- **s1 (LangGraph candidate):** emitted 3 real `Milestone` children via its envelope
  (`childCount:3`, matching plan 57.1-03's generalized
  `_LEVEL_CONTRACT["project"] = ("Milestone", "projectRef")` contract). Its own branch
  legitimately carries no local commit of its own — the same established
  envelope-channel finding as every prior rung since Phase 57.

Reduce converged `Succeeded` (`TidepoolQuorumApproved`); winner-carry materialized all
3 children owned `Controller=true` directly by the target Project
(`shadow-pair-plan-rung-project`) via the ZERO-HOP resolver (plan 57.1-01's `"project"`
case — proven live once already at cheap tier in plan 57.1-07, now proven again at
production scale). D-02 baseline resolved deterministically and confirmed live
(`baseline-ref-applied.txt`: 4 lines, all assertions hold — never the placeholder,
never a `tide/run-` ref).

**Floor verdict: `APPROVED`, 0 findings.** Summary (`floor-verdict.json`): "Candidate
LangGraph sibling meets all four floor criteria: valid schema, faithful decomposition
of the fixture prompt, coherent dependency graph with no cycles, and no catastrophic
regressions." Full reasoning cross-referenced against all four floor criteria in
`judge-rationale.txt`.

Cost: **$1.20 tracked** (`COST.md`), well under the $5 cap (24%) — this figure is the
Project's full rolled-up spend including the downstream continuation the winner's 3
materialized Milestones triggered (3 Milestone-level dispatches on the zero-cost stub
image, 1 real Phase-level + 2 real Plan-level dispatches on the real CLI image via the
shared `Levels.plan` slot Phase 57 already promoted, 2 Task-level executor dispatches
on the zero-cost stub image) — all settled `Complete` with **no credproxy-readiness
contention this time** (plan 57.1-07's cheap-tier lap did trip that contention
downstream; this billable run's cascade did not reproduce it). No
`PromotionRecord`. Experiment parked at `AwaitingApproval`. Full detail: `run.log`,
`crd-state-and-budget.txt`.

**Genuine transition, disclosed up front (before the operator decision below):** this
promotion's target is `PromotionTarget{Level: milestone, Field: image}` because
`levelOverrideKey("project") == "milestone"` — the project rung is planned by the
`Levels.milestone` config slot, which no prior rung in this ladder has touched
(Phase 57 promoted `Levels.plan`; plan 57.1-04 confirmed the shared-slot phase rung on
`Levels.plan`; plan 57.1-06 promoted the DISTINCT `Levels.phase` slot for the milestone
rung). Confirmed live: `Project.Spec.Subagent.Levels.milestone` is entirely unset on
this fixture pre-approval — `kubectl get project ... -o jsonpath='{.spec.subagent.levels.milestone.image}'`
returns empty. Approving here is a **genuine CLI->LangGraph transition** —
`previous_value` will be `null` (unset), `new_value` the LangGraph ref, machine-checked
in Task 3 with no same-value caveat needed. Convention guard held throughout: the live
`SystemCandidate.spec.target.level` and the applied `SystemExperiment.status.candidateTarget.level`
both read `"milestone"` — never `"project"` (no such enum value exists on
`PromotionTarget.Level`, and none was introduced).

**Correction made during evidence capture (documented for transparency, not a code
defect):** this executor's first D-02 baseline check read the WRONG repository (the
external `demo-remote.git` served by `tide-git-http-server`, which correctly carries
only `master` + the shared run branch — no per-task worktree refs). The correct
location for `tide/wt-<uid>` branches is the Project's OWN workspace-local bare mirror
(`<workspaceRoot>/repo.git` on the `tide-projects` PVC) — `pkg/git.TaskBranchName`
worktree branches are never pushed to the external remote; only the shared run branch
is. Re-checked the correct repo (a debug Pod mounting the same `tide-projects` PVC
already used for the envelope/children capture) and confirmed the commit exists
exactly as expected. Full detail in `run.log`'s "D-02 baseline derivation" section.

## Task 2 — AWAITING OPERATOR DECISION

The floor verdict, both siblings' Milestone artifacts, and the cost are captured and
committed. Per this plan's own instruction — never self-approve — this executor is
stopping here and returning the SYS-01 checkpoint. No `tide approve --system` has been
run, no CRD has been patched, and no promotion has been applied. See the checkpoint
returned alongside this evidence for the operator's review prompt.

## Task 3 — NOT REACHED

Gated on Task 2's operator decision, not yet recorded.

---

## APPENDIX: First attempt (BLOCKED, preserved for the record)

The following is preserved from the first attempt at this plan's Task 1, which ran
before the operator resolved the credit-balance blocker. It did NOT produce a floor
verdict and is superseded by the RE-RUN above.

### Task 1 (first attempt) — BLOCKED (external account billing gate, not a floor rejection)

**Task 1 did not complete.** The billable project-rung shadow-pair was dispatched on a
fresh kind cluster, fully mirroring plan 57.1-06/57-15's proven mechanics (all four
code-bearing images rebuilt from current HEAD and confirmed byte-identical to plan
57.1-07's own last build — zero code drift), but **both siblings failed immediately at
the Anthropic API's own account-billing boundary**, before either could author or emit
anything:

- **s0 (CLI reference)**, task-uid `ac8c4e3e-39e2-494a-bbab-1728ea6b8e87`: failed after
  ~12s, `exitCode 1`, **zero token usage** (`inputTokens:0, outputTokens:0,
  estimatedCostCents:0`), `terminalReason: "tool_failure"`.
- **s1 (LangGraph candidate)**, task-uid `1dcf7b88-6d73-4800-b32a-db74f80fe903`: failed
  after ~22s with an explicit, authoritative error from the live Anthropic API itself:

  > `Error code: 400 - {'type': 'error', 'error': {'type': 'invalid_request_error',
  > 'message': 'Your credit balance is too low to access the Anthropic API. Please go
  > to Plans & Billing to upgrade or purchase credits.'}, 'request_id':
  > 'req_011Cdb8AwkCAMoMzrbbmLGdw'}`

This was a genuine, distinct-`request_id` 400 response from `api.anthropic.com`, not a
malformed-key or local/config symptom. **$0.00 real spend was incurred.** All four
code-bearing images were confirmed byte-identical to plan 57.1-07's last build (zero
drift) before this attempt — not a regression. Full original detail preserved in
`run.log`'s pre-separator section and `BLOCKER-*` files (evidence-scrubbed of the one
credential-shaped value `kubectl describe pod` printed — an ephemeral credproxy proxy
token, not the real key).

Cluster was torn down after this first attempt per constrained-VM discipline (no point
holding a heavy resource idle against an unbounded external wait). A fresh cluster was
stood up for the re-run above.
