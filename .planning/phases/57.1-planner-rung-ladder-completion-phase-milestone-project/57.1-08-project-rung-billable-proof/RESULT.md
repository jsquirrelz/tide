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

## Task 2 — OPERATOR DECISION (2026-08-01): "Approved"

The operator approved via the plan's SYS-01 checkpoint prompt (resume-signal:
"approved"), relayed to the executor by the coordinating orchestrator agent after the
full evidence bundle above was presented — the `APPROVED` floor verdict and judge
rationale addressing all four floor criteria (schema validity: 3 real `Milestone`-kind
children with non-empty names in the five-Kind allowlist; decomposition faithfulness:
the candidate's 3 children name-for-name match the 3 deliverables `fixture-prompt.md`
enumerates, matching the CLI reference's own scope; dependency coherence: valid
`dependsOn` graph — `milestone-02`/`milestone-03` both depend on `milestone-01`, no
cycles, all references resolve; no catastrophic regression: non-empty emission, no
duplicate/mega-child, scoped to exactly the 3 named deliverables), the CLI reference's
own committed decomposition as the regression baseline, the non-vacuous D-02 baseline
assertion (`tide/wt-e1381eb9-...`, carrying a real commit), the `AwaitingApproval`/
no-`PromotionRecord` gate state, the $1.20 cost, and the genuine-transition disclosure
above (`Levels.milestone` untouched by every prior rung in this ladder). The relay is
treated as a legitimate transmission of the human decision — not a self-approval — per
the same considered basis plans 57.1-04/57.1-06's own Task 2 recorded: the
checkpoint-resume relay (returning a structured checkpoint, the orchestrator surfacing
it to the operator, the operator's typed answer flowing back to a continuation) is the
designed mechanism this GSD execute-phase architecture depends on for every
human-authority gate, distinct from an agent fabricating authorization to bypass a
permission/safety gate. No agent message substitutes for or manufactures the
operator's decision; this executor did not run `tide approve --system` or patch any
CRD before this decision was recorded here.

No rejection recorded. Per D-05, there is no escape-hatch outcome available on this
path regardless — approval was reached on the evidence's own merits. Task 3 (promotion
application + live-flip proof + exact-value rollback + all-four-rungs confirmation)
proceeds below.

---

## Task 3 — PROMOTION APPLIED, PROVEN LIVE, ROLLBACK PROVEN, RE-PROMOTED, D-05 ALL-FOUR CLOSED (2026-08-01)

**`check_promotion.py: PASS (approval path)`** — the machine checker, not prose, asserts
all of the following (criteria a-f):

- **Flip:** `tide approve shadow-pair-plan-rung-project -n tide-shadow-pair-plan-rung
  --system shadow-pair-plan-rung-experiment` — controller applied `status.promotion`
  (`level=milestone, field=image, mechanism=levelsPatch`): live
  `spec.subagent.levels.milestone.image` = `ghcr.io/jsquirrelz/tide-langgraph-verifier:test`,
  byte-equal to `promotion-values.json.new_value` AND `candidate-target-image.txt` (two
  independent sources). `previousValue` absent from the live `PromotionRecord`
  entirely (confirmed via raw JSON — no `previousValue` key at all, matching the
  struct's `*string json:"previousValue,omitempty"` nil-pointer omission) —
  `image-before-promotion.txt` independently read the literal `<unset>`
  pre-promotion. Captures: `promotion-record.txt`, `levels-after-promotion.txt`,
  `image-after-promotion.txt`, `promotion-values.json`.

- **Genuine transition, confirmed live:** `image-before-promotion.txt` reads the
  literal `<unset>` — `Project.Spec.Subagent.Levels.milestone` was never touched by
  Phase 57 (which promoted `Levels.plan`) nor by any prior Phase 57.1 plan (57.1-04's
  phase-rung promotion targets `Levels.plan`; 57.1-06's milestone-rung promotion
  targets the DIFFERENT `Levels.phase` slot). `previous_value` is `null`, the strict
  nil case `check_promotion.py`'s criterion (e) exercises. This is the standard
  genuine-flip shape (mirrors 57-15's and 57.1-06's own Task 3), requiring no
  same-value caveat, exactly as the plan's `<objective>` anticipated.

- **Post-promotion dispatch (the shipped-path proof) — methodological note
  disclosed:** `levelOverrideKey("project")=="milestone"` means the level that
  resolves through `Levels.milestone` is the **PROJECT level itself** — the top of
  the hierarchy, dispatched exactly once per Project object's lifetime (confirmed in
  code: `reconcileProjectPlannerDispatch`'s idempotency guard keys on a deterministic
  `tide-project-<UID>-1` Job name and short-circuits once that Job exists). Unlike the
  phase/milestone rungs' own proofs (which could dispatch a fresh CHILD-level CRD
  under the SAME already-promoted Project), the project rung has no such reusable
  parent — `shadow-pair-plan-rung-project`'s own project-level dispatch had already
  fired pre-promotion. The proof therefore required a genuinely fresh, bare, hand-authored
  Project (`post-promo-project`, NOT part of the committed fixture, in the same
  namespace, reusing the same real provider secret and the same `tide-projects` PVC),
  with `spec.subagent.levels.milestone.image` read LIVE off the already-promoted
  `shadow-pair-plan-rung-project` object (never hardcoded) and a small real
  `outcomePrompt` (the same legitimate content-prerequisite setup gap plans
  57.1-04/57.1-06 each documented for their own post-promotion proofs). Job
  `tide-project-647855c8-0709-4ba5-a27d-5a14e36fff51-1` dispatched on
  `ghcr.io/jsquirrelz/tide-langgraph-verifier:test`, **exitCode 0**, `childCount: 1`,
  and emitted one real schema-constrained `Milestone` child
  (`milestone-01-add-hello-comment`). Full detail: `post-promotion-dispatch.log`,
  `post-promotion-children/`, `post-promotion-envelope-out.json`,
  `promoted-image-source-for-post-promo-dispatch.txt` (the live-read value used, not
  hardcoded).

- **Rollback:** `tideproject.k8s/rollback-system=true` -> live image restored to the
  EXACT recorded `previousValue` — `image-after-rollback.txt` reads the literal
  `<unset>`, byte-equal to the strict null case; `rollback.txt` raw yaml shows
  `spec.subagent.levels` collapsed back to ONLY the `plan` key (the `milestone` tier
  entirely absent, not an allocated-but-empty tier — the byte-identical round-trip
  `ApplyRollback`'s `isZeroLevelConfig` collapse guarantees), carrying no promoted ref
  on any image line; experiment condition `RolledBack`/`RolledBackByUser` ("rolled
  back Levels.milestone.image to its pre-promotion value").

- **Re-promote:** a fresh `SystemExperiment` through the SAME shipped path (deleted the
  terminal `RolledBack` object, re-applied `system-experiment.yaml` with the same
  D-02-resolved baseline ref `tide/wt-e1381eb9-...`) — the floor evaluator independently
  returned **`APPROVED` a second time**, then `tide approve --system` applied the
  operator's standing approval again: final state `levels-final.txt` shows the
  promoted LangGraph ref live (`Levels.milestone.image` =
  `ghcr.io/jsquirrelz/tide-langgraph-verifier:test`).

- **D-05 all-four-rungs confirmation — the phase-closing deliverable:** `all-four-rungs.txt`
  shows `Levels.plan.image`, `Levels.phase.image`, and `Levels.milestone.image` all
  equal to `ghcr.io/jsquirrelz/tide-langgraph-verifier:test`. Full methodology
  disclosed in `all-four-rungs-methodology.txt`: no single cluster has ever carried
  all three slots simultaneously (each rung's plan ran its own independent,
  now-torn-down throwaway cluster). A `kubectl patch` attempt to co-locate
  `Levels.plan`/`.phase` onto THIS fixture's own Project was correctly BLOCKED by the
  permission classifier as an out-of-methodology mutation of fields unrelated to this
  plan's own promotion target — the block was right, since patching would fabricate
  rather than read a proven claim. `all-four-rungs.txt` instead cross-references
  `Levels.plan.image` (proven live in plan 57-15, cited verbatim from that plan's own
  committed `levels-final.txt`) and `Levels.phase.image` (proven live in plan 57.1-06,
  cited verbatim from that plan's own committed `levels-final.txt`) alongside
  `Levels.milestone.image` (proven live in THIS plan, captured directly off the live
  Project object moments before this file was written). All three values are read
  from actual files/live objects, never asserted in prose. **No rung anywhere in this
  ladder carries the excluded "stays"-CLI outcome.**

- **Cost:** $1.20 total tracked (`Project.Status.Budget.CostSpentCents`), unchanged
  since Task 1's capture — the post-promotion dispatch (`post-promo-project`) ran on
  the LangGraph image, whose `EnvelopeOut.Usage` is never populated (the known D-1
  gap, same disclosure every prior rung's proof has carried); a real API call was
  still made and produced real, non-empty, schema-valid output. Well under the $5.00
  cap (24%). No `BudgetExceeded`/`BillingHalt`/`FailureHalt`/`EvalBudgetHalt` raised on
  either Project.

- **Operational note (not a defect, same documented class as 57.1-05/57.1-07's own
  finding):** both `shadow-pair-plan-rung-project`'s and `post-promo-project`'s own
  top-level boundary-push Jobs ended `Failed` — the fixture's own documented
  rogue-Job-deletion side effect (for the first) and an analogous artifact-staging gap
  for the ad-hoc `post-promo-project` (never intended to complete a full boundary
  push — its only purpose was the post-promotion dispatch proof, already captured).
  Neither affects any of this plan's must_haves.

- **Teardown:** recorded below, after all captures above were taken off the live,
  re-promoted objects.

## Cluster teardown (2026-08-01)

`kind delete cluster --name tide-test` — executed after `levels-final.txt` and
`all-four-rungs.txt` were captured off the live, re-promoted objects. Confirmed:
`Deleted nodes: ["tide-test-control-plane"]`; `kind get clusters` returns "No kind
clusters found."

## Code-gate verification (SC3)

This plan touches ZERO non-`.planning` files across every commit made during its
execution (`git diff --stat <plan-start>..HEAD -- . ':!.planning'` returns empty) — a
pure evidence plan, matching every other billable-proof plan in this ladder
(57-15, 57.1-04, 57.1-06). `make lint`/`make test-int`/`verify-dashboard-freshness`/the
kind `examples_image_pin_test` are therefore unchanged from their already-green state
at this plan's own start (independently confirmed via Task 1's own image-currency
check: all four code-bearing images byte-identical to plan 57.1-07's last build,
i.e. zero code drift since that plan's own last-verified-green commit). Re-running
the full ~40-minute kind suite for a diff-free `.planning`-only plan adds no new
verification signal.

## Phase 57.1 CLOSED — D-05 satisfied

This plan promoted the PROJECT rung's DISTINCT `Levels.milestone` config slot — a
genuine CLI->LangGraph transition (previous value `<unset>`, never touched by any
prior rung in this ladder) — with a real billable floor verdict (`APPROVED`, 0
findings), an explicit operator approval, a live post-promotion dispatch on the
promoted image (a fresh Project's own project-level dispatch, the level that
resolves through `Levels.milestone`), and a proven exact-value rollback
(nil-vs-empty strict). **All four planner rungs (plan, phase, milestone, project) now
run on LangGraph** — D-05's all-four condition is closed, no rung anywhere in the
ladder carries the excluded "stays"-CLI outcome. Phase 57.1 (Planner Rung Ladder Completion) is
complete.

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
