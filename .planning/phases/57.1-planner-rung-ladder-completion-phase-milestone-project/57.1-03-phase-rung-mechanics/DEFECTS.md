# DEFECTS.md — Phase 57.1 Plan 03 (phase-rung cheap-tier mechanics lap)

## Summary

Lap count: **2** (lap 1 surfaced defect #1 before floor evaluation, root-fixed
in-plan, re-lapped clean on a fresh cluster; lap 2 confirmed all six live
assertions and produced this evidence bundle). Cumulative cheap-tier spend
across both laps: **$1.49 + $1.37 = $2.86** (both attempts stayed well under
the fixture's `budget.absoluteCapCents: 500` / `evalCapCents: 200` caps; no
`BudgetExceeded` ever hit). Zero promotions applied, zero images flipped.

## Defect #1 — ROOT-FIXED — LangGraph planner emission contract was
plan-rung-only, not level-aware

**Found:** Lap 1, first live exercise of the phase rung. The LangGraph
sibling (`env.level=="phase"`) exited 0 with a schema-VALID-but-wrong
emission: `kind: "Task"` children carrying `planRef`/`filesTouched`/
`declaredOutputPaths`/`promptPath` — the plan rung's Task-emission contract,
not the phase rung's Plan-emission contract. `Task` sits in the
`ChildKind` allowlist so nothing structurally rejected it; the emission
would have materialized as orphaned `Task` objects owned directly by the
target Phase had this sibling won the quorum.

**Root cause:** `cmd/tide-langgraph-verifier/verifier/planner_prompt.py`'s
`render_planner_system_prompt()` (authored by Phase 57 gap-closure plan
57-20 to fix the ORIGINAL "no emission contract at all" recursion-limit
defect) hard-coded the Task/`planRef` contract with no parameterization by
dispatch level. It was correct for its one proven case (the plan rung) and
never generalized — the exact "wired but never ran the shipped path" defect
class this milestone exists to close, one level further up the ladder.

**Fix (this plan, ROOT):** `render_planner_system_prompt(level: str =
"plan")` is now keyed on `env.level` via a `_LEVEL_CONTRACT` table mirroring
`internal/controller/dispatch_helpers.go`'s `levelOverrideKey` /
`internal/controller/tidepool.go`'s `resolveRungWinnerParent` idiom — one
case per level, an explicit child-Kind literal, the exact required
parent-ref field name (`phaseRef`/`milestoneRef`/`projectRef`) sourced
directly from the generated `PlanSpec`/`PhaseSpec`/`MilestoneSpec` models
(`cmd/tide-langgraph-verifier/verifier/models/`), never a derivation off the
level string. The default (`level="plan"`, i.e. every pre-Phase-57.1 caller)
is byte-preserved. `agent.run_agent()` now accepts a `level` parameter and
`__main__.py`'s planner call site passes `env.level` — governs BOTH an
ordinary hierarchy planner dispatch (`env.rung==""`) and a shadow-pair rung
sibling (`env.rung!=""`) identically, since the artifact shape a dispatch
must produce is determined by its LEVEL, not by whether it is a rung
sibling.

**Verified:**
- `cmd/tide-langgraph-verifier`: 198/198 pytest passed (185 pre-existing +
  13 new: 5 in `test_planner_prompt.py` parameterized across
  phase/milestone/project levels asserting the correct Kind + parent-ref
  field + the absence of Task-only fields, 1 backward-compat byte-identity
  guard, 1 unrecognized-level-falls-back-to-plan guard, 2 in `test_agent.py`
  and `test_planner_dispatch.py` proving `level` threads end-to-end from
  `main()` through `run_agent` to the rendered prompt). Zero regressions.
- Live re-lap (lap 2, this evidence bundle): the LangGraph sibling's
  `out.json` now shows `"kind":"Task"` nowhere — three `"kind":"Plan"`
  children, each with a `phaseRef` field, matching the CLI reference
  sibling's own (independently-authored, template-rendered) Plan
  decomposition.

**Files modified:** `cmd/tide-langgraph-verifier/verifier/planner_prompt.py`,
`cmd/tide-langgraph-verifier/verifier/agent.py`,
`cmd/tide-langgraph-verifier/verifier/__main__.py`,
`cmd/tide-langgraph-verifier/verifier/tests/test_planner_prompt.py`,
`cmd/tide-langgraph-verifier/verifier/tests/test_agent.py`,
`cmd/tide-langgraph-verifier/verifier/tests/test_planner_dispatch.py`.

**Impact on this plan's own success criteria:** Was a hard blocker on the
must_have "the LangGraph sibling emits schema-constrained Plan children" —
now holds. Every one of Phase 57.1's remaining rungs (milestone, project —
plans 05/07) reuses this same image and would have hit the identical class
of defect at their own first live exercise; the fix is level-general, so
this gap is paid down once for the whole ladder, matching plan 01's
winner-carry-resolver precedent.

## Defect #2 — FOUND, DOCUMENTED, DEFERRED (out of this plan's declared
file scope) — `phase_planner.tmpl`'s JSON emission example names a
non-existent `PlanSpec.filesTouched` field

**Found:** Lap 2's floor evaluation. The CLI (reference) sibling — using the
existing, byte-unmodified `phase_planner.tmpl` — emitted Plan children
carrying `objective`, `filesTouched`, and `wave` fields alongside the real
`phaseRef`/`dependsOn`. `PlanSpec` (`api/v1alpha3/plan_types.go`) has NEITHER
`objective` NOR `filesTouched` NOR `wave` — only `phaseRef`, `dependsOn`,
`sharedContext`, `verification`. `internal/reporter/materialize.go` silently
drops unrecognized fields at materialization (confirmed: the real,
materialized `plan-01-add-farewell-function` Plan CRD's `.spec` contains
only `phaseRef`+`verification`; `plan-02`/`plan-03` additionally carry the
real `dependsOn` — `objective`/`filesTouched`/`wave` are absent from every
materialized object). `phase_planner.tmpl`'s own committed JSON example
block (`internal/subagent/common/templates/phase_planner.tmpl`) literally
shows `"filesTouched": []` as part of the Plan spec shape — a stale
contract that predates this plan and has silently cost nothing functionally
(the field is discarded, not rejected) since the CLI's Phase-level path has
never previously been shadow-pair-compared or promoted.

**Why this surfaced now, and why it is genuinely low-severity:** because
this plan's `render_planner_system_prompt("phase")` was authored freshly
against the REAL `PlanSpec` schema (not copied from the stale template), the
LangGraph candidate's Plan children carry ONLY `phaseRef`/`dependsOn` — no
extra fields. The floor evaluator (`system_shadow.tmpl`) compared the two
siblings' RAW EMITTED JSON (not the post-materialization CRDs) and correctly
observed the candidate lacks the `objective`/`filesTouched` fields the
reference includes, classifying it `REPAIRABLE` with `severity: major` on
the `schema-validity` dimension. This is an ACCURATE surface-level diff
finding, but a MISLEADING framing: neither field is part of the real Plan
schema, so the candidate's leaner emission is not actually less
schema-valid — if anything it is more schema-faithful than the reference's
stale-template output. Full verdict text is in `floor-verdict.json`.

**Why deferred, not fixed here:** `phase_planner.tmpl` is not in this plan's
declared `files_modified` (frontmatter: `tidepool-task.yaml`,
`system-candidate.yaml`, `system-experiment.yaml`, `fixture-prompt.md`, and
this evidence directory only) — it is Phase 57 Go/CLI-template territory,
orthogonal to the fixture re-pointing and the LangGraph defect this plan
exists to shake out. It does not block any of this plan's must_haves: the
`SystemExperiment` still reached `AwaitingApproval` with `Status.Evaluation`
genuinely populated (a `REPAIRABLE` decision with real, reasoned findings IS
"populated" — nothing in this plan's must_haves requires an `APPROVED`
verdict, only that the mechanism runs end-to-end and records a real
comparison). Logged to
`.planning/phases/57.1-planner-rung-ladder-completion-phase-milestone-project/deferred-items.md`
per the SCOPE BOUNDARY rule. Recommended follow-up: trim
`phase_planner.tmpl`'s JSON example to the real `PlanSpec` shape
(`{phaseRef, dependsOn}` only) in a future gap-closure plan or the next
phase-rung-touching plan (04's billable lap, or a dedicated cleanup) — a
one-line template edit plus its byte ratchet.

## Rogue-Job handling (operational, per README's documented pattern — not a
new defect)

Both laps hit the documented rogue plan-level planner Job (README step 5):
`project.yaml`'s `spec.subagent.levels.plan.image` (real CLI image, the
SHARED slot the phase rung deliberately reuses) resolves for ANY
plan-level dispatch, including the hand-authored scaffold Plan the moment it
is stamped `Validated`. Caught and deleted in both laps within seconds
(lap 1: while `Pending`, before dispatch; lap 2: while `Pending`, before
dispatch) via the README's documented selector
(`tideproject.k8s/role=planner,tideproject.k8s/plan-uid=<scaffold-Plan-UID>`)
— zero spend from either occurrence.

## Downstream continuation spend (observed, not a defect)

Once the winner's three Plan children materialized owned by the target
Phase (a REAL, live materialization — not a stub), the ordinary hierarchy
machinery correctly continued the pipeline: each new (non-`Validated`) Plan
naturally dispatched its OWN real plan-level planner Job (`Levels.plan.image`
= the real CLI image, the same shared slot), decomposing into real Task
children, which then dispatched (cheap, stub-image) Task executors — all
already `Succeeded` by the time evidence was captured. This is expected,
correct continuation of a genuinely materialized artifact tree (proof the
winner-carry target is REAL, not a dead-end stub), not a runaway loop or a
second rogue-Job class: it is accounted for in the `$1.37` lap-2 total,
which stayed well under the fixture's $5 cap throughout.
