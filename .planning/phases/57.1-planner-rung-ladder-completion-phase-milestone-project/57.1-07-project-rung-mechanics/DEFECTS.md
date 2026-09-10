# DEFECTS.md — Phase 57.1 Plan 07 (project-rung cheap-tier mechanics lap)

## Summary

Lap count: **1** (clean on the first live exercise — no re-lap needed, matching
plan 57.1-05's own zero-defect outcome).
Cumulative cheap-tier spend: **$1.37** (`Project.Status.Budget.CostSpentCents
= 137`), well under the fixture's `budget.absoluteCapCents: 500` /
`evalCapCents: 200` caps; no `BudgetExceeded` ever hit. Zero promotions
applied, zero images flipped.

This is the second consecutive rung (after plan 57.1-05's milestone rung)
whose own first live exercise found **zero mechanism-blocking defects** on
any of this plan's declared must_haves. The project rung is the fourth and
final rung in the ladder, and — per the plan's own framing — the highest
blast-radius case, since it is the ONE rung where the config key does not
match the rung name (`levelOverrideKey("project")=="milestone"`). That
level-offset held correctly, live, on the first try.

## Assumption A3 resolution — the project-rung prompt is answerable by
project_planner.tmpl

**Confirmed live, no defect.** The CLI (reference) sibling authored a real
`MILESTONES.md` (and a byte-identical `PLAN.md` — see "Non-blocking
observation" below) via the Write tool, correctly interpreting
`project_planner.tmpl`'s "Decompose the outcome into one or more
milestones... Emit one Milestone child-CRD per milestone" directive against
`fixture-prompt.md`'s project-rung prompt, and emitted exactly 3
`kind: "Milestone"` children under `children/` with correct
`projectRef`/`dependsOn` shape (`milestone-01-add-farewell-function` ->
`[milestone-02-wire-farewell-into-main, milestone-03-add-farewell-test]`),
matching the prompt's declared DAG exactly. No prompt rewrite was needed
beyond the one-time re-pointing this plan's Task 1 already did.

## Assumption — the LangGraph sibling emits schema-constrained Milestone
children at the project rung

**Confirmed live, no defect (plan 57.1-03's `_LEVEL_CONTRACT` generalization
holds at every rung it has now been exercised against).** The LangGraph
candidate sibling emitted exactly 3 `kind: "Milestone"` children through the
structured `ChildCRDEmission` response (never the Write tool, never a
`kind: "Phase"`/`"Task"`/`"Plan"` mismatch), each carrying the single
required `projectRef` field plus `dependsOn`. No code change was needed in
`cmd/tide-langgraph-verifier/` for this rung — the fourth rung this exact
generalized contract has now paid off with zero additional work.

## Assumption — the zero-hop winner-carry resolution materializes the target
Project's Milestone children correctly

**Confirmed live, no defect (plan 57.1-01's `resolveRungWinnerParent`
`"project"` case — the simplest of the four, `project` is already the
function parameter, zero `client.Get` calls).** The winner (s0, CLI) carried
its 3 Milestone children, materialized owned (`Controller=true`) by
`shadow-pair-plan-rung-project` directly — see `winner-carry.txt` for the
full `ownerReferences` dump on all three. This is the FIRST live exercise of
this rung's zero-hop case (plan 57.1-02's kind proof exercised it
structurally; this is the first real shadow-pair dispatch to walk it
end-to-end).

## Floor evaluator — APPROVED, zero findings

The System-loop evaluator returned `verdict: APPROVED` with an empty
`findings` array (see `floor-verdict.json`) — the cleanest verdict of any
rung in this ladder so far (the milestone rung returned `REPAIRABLE` with one
`major` finding). `Status.Evaluation` is genuinely populated
(`completedAt`/`decision`), `Status.PromotionRecord` is confirmed absent, and
`Project.Spec.Subagent.Levels.milestone.Image` is confirmed UNCHANGED (in
fact `Levels.milestone` is entirely absent from the Project spec — this
fixture only ever pins `Levels.plan`, and the project rung's own target slot,
`Levels.milestone`, has never been touched by any rung in this ladder before
plan 08's eventual promotion).

## Non-blocking observation — the CLI sibling authored two byte-identical
files (`MILESTONES.md` and `PLAN.md`)

**Found:** the CLI reference sibling's single commit
(`49ff7820e9cac16e8b3d2fcc07ff44ff31008437`) added both `MILESTONES.md` and
`PLAN.md`, byte-identical in content. `project_planner.tmpl`'s directive says
"Produce one MILESTONE.md per milestone (or a combined MILESTONES.md) as the
human-review surface" — the sibling additionally wrote a `PLAN.md` copy,
likely because the envelope's `declaredOutputPaths: ["PLAN.md"]` field (a
constant inherited unmodified from the shared tidepool-task.yaml fixture
across every rung — see that file's own header comment on why
`declaredOutputPaths` isn't rung-parameterized) primed the model toward that
filename in addition to the template's own instruction.

**Why this is NOT a defect:** the machine contract (`children/*.json`) is
authoritative and unambiguous — three `kind: "Milestone"` files, correctly
shaped, is what the reporter reads and materializes. The redundant
human-review doc is harmless (two copies of the same declarative markdown),
not a schema violation, and does not affect any must_have. Not fixed; not
blocking.

## Non-blocking observation — the LangGraph sibling self-declares
`projectRef: "medium"` instead of the real Project's name

**Found:** the LangGraph candidate's `children/*.json` files each declare
`"projectRef": "medium"` — neither the real Project's name
(`shadow-pair-plan-rung-project`) nor any plausible slug for it. This is the
same shape as the milestone rung's self-declared-`milestoneRef` mismatch
(DEFECTS.md, plan 57.1-05) and the phase rung's Defect #2 — the sibling is
inventing a plausible-looking value (likely picking up on the target repo's
`examples/projects/medium` git remote / demo-remote naming, which is visible
in its dispatch context), not reading the real Project's `metadata.name`
from anywhere it is given.

**Why this is NOT a defect:** `ensureRungWinnerCarried` resolves the target
Project independently (it is the function parameter — zero hops, no reading
of any self-declared ref at all) and the reporter's `EnsureOwnerRef` stamps
the REAL Project onto the materialized objects regardless of what either
sibling's own JSON self-declared — confirmed live: all three materialized
Milestone objects carry `spec.projectRef: shadow-pair-plan-rung-project` (the
correct, reporter-overwritten value), never `"medium"`. Interestingly the
floor evaluator did NOT flag this as a finding this time (unlike the
milestone rung's evaluator, which flagged the analogous mismatch as
`major`) — the verdict returned zero findings and APPROVED regardless. Not
fixed; not blocking.

## Disclosed, not assumed — model resolution shares the level-offset
collapse (opus-4-8, not the project tier's own default)

Both siblings' `in.json` envelopes show `"provider":{"vendor":"anthropic",
"model":"claude-opus-4-8"}` at `level: "project"`. This is the SAME
`levelOverrideKey` collapse image/vendor resolution uses
(`Levels.<levelOverrideKey(dispatchLevel)>.Model`) — since
`levelOverrideKey("project")=="milestone"`, both siblings ran on whatever the
chart's `Levels.milestone` tier default model is (`claude-opus-4-8`), NOT a
hypothetical project-tier-specific default. Matches the pattern plan 57.1-06
first disclosed for the milestone rung (which itself resolved through
`Levels.phase`, landing on the phase tier's `claude-sonnet-4-6` default) —
worth checking explicitly on every rung's proof, never assumed from the
rung's own name. Confirmed live, not a defect.

## Rogue-Job handling — TWO rogue Jobs at this rung, both harmless

Unlike every prior rung (which only ever surfaces the plan-level rogue
Job — README step 5's documented pattern, present at every rung since the
tidepool Task's `PlanRef` always points at the same hand-authored Plan), the
project rung ALSO surfaces a second, distinct rogue Job: the Project's own
ordinary project-level planner dispatch (`reconcileProjectPlannerDispatch`,
`internal/controller/project_controller.go`), which fires unconditionally
once `Project.Status.Phase` reaches `Running` — regardless of whether
`Spec.OutcomePrompt` is set (this fixture's `project.yaml` never sets it).

Both were caught and deleted before the real API key was substituted (per
this plan's `<interfaces>` "Pitfall 3" directive):

- **Project-level rogue Job** (`tide-project-<project-uid>-1`, labels
  `role=planner,level=project,project-uid=<uid>`): resolved through
  `resolveImage(project, "project", ...)` -> `Levels.milestone.Image`
  (unset) -> chart default -> the **stub-subagent image**, so it ran to
  `Complete` in ~11s at **zero real cost** before deletion. Zero Milestone
  CRDs were produced by it (confirmed: only the one hand-authored
  `shadow-pair-plan-rung-milestone` existed at deletion time).
- **Plan-level rogue Job** (`tide-plan-<plan-uid>-1`, labels
  `role=planner,level=plan,plan-uid=<uid>`): resolved through
  `Levels.plan.Image` (pinned to the real CLI image), but ran on the STILL-
  STUB provider secret at the time it fired (before Task 2's real-key
  substitution step), so it `Failed`/`BackoffLimitExceeded` at zero real
  cost — same shape as every prior rung's plan-level rogue Job.

The selector safety claim in this plan's own `<interfaces>` text is confirmed
live: `role=planner` never matches the tidepool siblings (their Task
dispatches carry `role=executor` at the k8s Job-label level regardless of
the ENVELOPE's internal `Role=planner` field —
`internal/dispatch/podjob/jobspec.go`'s `default: // JobKindExecutor` branch
hardcodes `labels["tideproject.k8s/role"] = "executor"` for any Task-parented
dispatch), so neither rogue-Job selector was ever at risk of deleting a
sibling.

## Downstream continuation — resource contention under wider fan-out (observed,
not a defect in this plan's scope)

Once the winner's 3 Milestone children materialized owned by the target
Project, the ordinary hierarchy machinery correctly continued the pipeline —
each new (non-`Validated`) Milestone dispatched its own real milestone-level
planner Job (`Levels.phase.image` — unset, falls to chart default
stub-subagent, zero cost), decomposing into real Phase children, which then
dispatched real phase-level planner Jobs (`Levels.plan.image` — the real CLI
image, the shared pinned slot), decomposing into real Plan children, which
then attempted to dispatch their own plan-level planner Jobs.

**Observed but out of this plan's scope:** with 3 Milestones cascading in
parallel (vs. the milestone rung's 3 Phases, and the phase/plan rungs' single
Plan/Task chains — this rung has the widest fan-out of the whole ladder, per
the plan's own "highest blast radius" framing), 3 concurrent plan-level
dispatch pods' `tide-credproxy` sidecars failed their readiness probe
repeatedly (`dial tcp ...:8443: connect: connection refused`) and were killed
after ~2 minutes, failing their subagent's Anthropic calls before any tokens
were spent (confirmed: budget stayed at $1.37 throughout, no cost
attributable to these 3 failed attempts) — all 3 `tide-plan-*` Jobs
terminated `Failed`/`BackoffLimitExceeded`, and the Project's own top-level
boundary-push Job subsequently `Failed` as a consequence (same downstream
shape as the milestone rung's rogue-Job-cleanup side effect, different root
cause: here it is single-node kind resource contention under wider parallel
fan-out, not a stale reporter Job name).

**Why this is NOT a defect of this plan:** all four of this plan's declared
must_haves (fixture re-pointing, the zero-hop winner-carry, the floor
evaluator's populated verdict, no promotion applied) were confirmed BEFORE
this downstream cascade began — `crd-state.txt`'s capture scope deliberately
excludes `Project`, matching every prior rung's plan. This plan's own file
scope (fixture YAML + evidence) touches nothing in the dispatch/credproxy
path. Logged to `deferred-items.md` as a resource-sizing note for future
wide-fan-out proofs on constrained single-node clusters (recommendation:
either raise the node's CPU/memory headroom or stagger the winner-carried
children's own downstream dispatch when running the project rung's billable
proof in plan 08, since that lap uses real Anthropic calls all the way down
by design).
