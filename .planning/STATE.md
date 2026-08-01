---
gsd_state_version: 1.0
milestone: v1.0.10
milestone_name: King Tide
status: executing
stopped_at: 57.1-08 Task 1 RE-RUN succeeded (floor APPROVED); parked at SYS-01 AwaitingApproval, cluster tide-test left up; awaiting operator decision (Task 2)
last_updated: "2026-08-01T05:04:42.742Z"
last_activity: 2026-08-01
progress:
  total_phases: 11
  completed_phases: 4
  total_plans: 54
  completed_plans: 53
  percent: 36
---

# Project State

## Project Reference

See: .planning/PROJECT.md (updated 2026-07-21)

**Core value:** The five-level paradigm (Milestone → Phase → Plan → Task → Wave) runs as a real K8s orchestrator that can drive its own next milestone end-to-end.
**Current focus:** Phase 57.1 — Planner Rung Ladder Completion — phase → milestone → project

## Current Position

Phase: 57.1 (Planner Rung Ladder Completion — phase → milestone → project) — EXECUTING
Plan: 8 of 8, Task 1 RE-RUN succeeded, parked at SYS-01 AwaitingApproval — Task 2 (operator decision) is the only remaining step
Status: Task 1's credit-balance blocker is RESOLVED. The billable project-rung shadow-pair re-ran successfully: floor evaluator returned APPROVED (0 findings), $1.20 spend, convention guard held. The SystemExperiment is parked at AwaitingApproval on cluster tide-test (left up). Awaiting the operator's SYS-01 promotion decision (Task 2) — see .planning/phases/57.1-planner-rung-ladder-completion-phase-milestone-project/57.1-08-project-rung-billable-proof/RESULT.md.
Last activity: 2026-08-01

**Gap closure PLANNED 2026-07-27** (`ddca140f`, `9c33b45e`). Two operator decisions
locked at the plan-phase checkpoint:

- **D-G1 — discriminator = plumb the EXISTING `Rung` into `EnvelopeIn`.** DEFECTS.md
  framed this as needing a new discriminator; it does not. `TaskSpec.Rung` already
  exists (`api/v1alpha3/task_types.go:402`, materialized by `ExpandTidepool`) and is
  already mirrored in `verifier/models/task_spec.py:253`. Only the envelope hop was
  missing. All three fix sites gate on `Role=="executor" || Rung != ""`, so an ordinary
  hierarchy planner (`Rung==""`) keeps the D-A4 zero-repo-write invariant — asserted,
  not assumed. REJECTED: a new `WriteCapable` bool (second source of truth, can drift);
  redefining `Role=="planner"` write-capable system-wide (breaks D-A4 everywhere).

- **D-G2 — proof tier = cheap-tier live re-lap on kind** (57-18), asserting two distinct
  `tide/wt-<uid>` branches with ≥1 commit each, before 57-15 spends billable budget.

- **`cmd.Dir` scope:** operator signed off on the ROOT fix — set for all write-capable
  dispatches incl. executors, guarded on worktree-dir existence (degrade, not fail).
  Real regression surface on the shipped executor path; carried as a required
  green-suite acceptance criterion (MAKE_EXIT + `^--- FAIL|^FAIL\s`, not Ginkgo SUCCESS).

**✓ `gsd-plan-checker` gate CLEARED 2026-07-27** (`d2f321e5`). The verification loop
that context exhaustion cut short has run to completion: iteration 1 returned 1 BLOCKER

+ 5 warnings, the planner revised, iteration 2 returned `VERIFICATION PASSED`. Waves and

`depends_on` were preserved across the revision (57-14→16→17→18→15 at 7/8/9/10).

The BLOCKER was a live D-02 hazard the gap plans would have *created*: `system-experiment.yaml`
ships `spec.baseline.ref: "__CLI_SIBLING_BRANCH__"`, and both `README.md` step 5 and the
yaml header instructed `kubectl get task ... -o jsonpath='{.status.branchName}'` — a field
that does not exist (`grep -rn branchName api/v1alpha3/` returns only
`Project.Status.Git.BranchName`). The documented run-branch fallback is correct ONLY while
DEFECTS.md #2 is open; once 57-16/17/18 land, the CLI sibling's commit moves to its own
`tide/wt-<uid>` and the run branch goes empty of it — so 57-15's billable lap would have
recorded a **vacuous baseline**. Fix: both instruction sites now carry the deterministic
`tide/wt-$(kubectl get task <s0> -o jsonpath='{.metadata.uid}')` derivation
(`pkg/git/worktree.go:31`); 57-18 emits a `baseline-ref.txt` handoff; 57-15 Task 1
re-resolves against **its own** run's sibling UID, substitutes, applies, and reads the ref
back off the live object into a 4-line `baseline-ref-applied.txt` asserted to be neither
the placeholder nor a `tide/run-` ref.

Four warnings also closed: 57-16 gained a plan-level `make test-int` gate in
`MAKE_EXIT` + `^--- FAIL|^FAIL\s` form (it edits `task_controller.go`); 57-16 gained
`pkg/dispatch/testdata/envelope_in_golden.json`, a Go-emitted golden both a Go and a
Python test read, so the `rung` wire key can no longer drift by rename; 57-15 Task 3
gained `check_promotion.py` machine-verifying the image flip and the exact `PreviousValue`
rollback (nil-vs-empty distinguished); `57-VALIDATION.md` went to revision 2.

**Original blocker (operator decision 2026-07-26 — gap-close before billable), now
addressed by 57-16..57-18:** plan
57-14's cheap-tier mechanics lap root-caused but did NOT fix defect #2 — the CLI
(REFERENCE) sibling commits to the shared run branch instead of its own
`tide/wt-<uid>` branch. Three-part root cause: `harness.EnsureWorktree`
short-circuits on the CLI Role gate; `internal/subagent/anthropic/subagent.go`'s
`Run()` never sets `cmd.Dir`; and `plan_planner.tmpl` (the template BOTH
shadow-pair siblings render) carries no worktree instruction that
`task_executor.tmpl` has. The proper fix needs a design decision — no
`EnvelopeIn` field today distinguishes a read-only hierarchy planner from a
write-capable rung sibling — so it is Rule-4/architectural, not a same-file patch.

This blocks plan 57-15: its acceptance criterion requires `sibling-branches.txt`
to show two distinct branches with ≥1 commit each, and its `baseline.ref` (D-02)
IS the CLI sibling's own branch. Do NOT spend billable budget on 57-15 until a
gap-closure plan root-fixes this. Every Phase 57.1 rung reuses the same fixture,
so the gap is paid down once. Full writeup:
`.planning/phases/57-.../57-14-rung1-mechanics/DEFECTS.md` #2.

Progress: [██████████] 96%

## Performance Metrics

**Velocity (recent milestones):**

- v1.0.9: 46 plans across 6 phases in ~4 days (2026-07-18 → 2026-07-21) · 354 commits · +58.6k/−0.9k LOC
- v1.0.8: 32 plans across 6 phases in ~3 days (2026-07-15 → 2026-07-17) · 240 commits · +34.8k/−343 LOC
- v1.0.7: 51 plans across 8 phases in ~12 days (2026-07-03 → 2026-07-15)
- v1.0.6: 8 plans across 3 phases in ~2 days (2026-06-28 → 2026-06-29)
- v1.0.5: 3 plans, 1 phase (2026-06-27)
- Total plans completed v1.0.0–v1.0.9: ~430+

## Accumulated Context

### Decisions

Decisions are logged in PROJECT.md Key Decisions table.

**v1.0.9 binding constraints (Task loop + five-loop model — see [notes/five-loop-model.md](notes/five-loop-model.md), research committed `f85ee3d`):**

- **Verification closes a loop, not a gate.** One verification-driven loop parameterized per level by `LoopPolicy`: Task `maxIterations:N` (auto-repair, the core), Plan/plan-check `maxIterations:1` (re-plan), Phase/Milestone/Project `maxIterations:0` (escalate to `requireApproval`). Gate policy resolves from loop level + risk + confidence, not hierarchy position.
- **Shared loop contract, not a generic Loop controller.** `LoopPolicy`/`LoopStatus` are shared API types embedded in domain CRDs. Minimal fields for the two v1.0.9 consumers (Task loop + plan-check); grow per loop. Five elements (goal, candidate, evaluator feedback, repeat policy, bounded exit) or it is a pipeline stage, not a loop.
- **Iteration history lives in traces/artifacts, never CRD status** — etcd stays a state store, not an event DB. `LoopStatus` carries only the current-iteration summary + exit reason.
- **infra-retry ≠ quality-iteration.** Eviction/transient rerun of the same attempt is preserved; the blind `maxAttemptsPerTask` quality-retry is replaced by evaluator-driven fresh attempts that receive the original spec + a compact evidence packet, not the prior agent's full context.
- **The evaluator is logically independent** from the implementation agent (the read-only LangGraph image, a distinct runtime/process), and **a deterministic failure dominates an LLM judge's approval**. The Execution (in-Job) loop never stamps the Task correct.
- **Fail-closed verdict handling** — empty/partial/unparseable `gate_decision` routes to escalation, never collapses to APPROVED (fail-open would reproduce the 2026-07-03 silent-`Complete` incident this milestone exists to fix).
- **`ConditionVerifyHalt` mirrors `failure_halt.go` + Phase 25's resume time-fence, gates BOTH tiers** (a BLOCKED verify means the artifact tree is suspect), and is a **distinct halt class** — never a reinterpretation of `Failed` wave semantics.
- **Read-only enforced structurally** (ReadOnly mount + credential omission, no manager-side child-CRD consumption path), not by prompt. Verifier prompts render orchestrator-side (Go template, no Python port).
- **Cost/concurrency is the biggest multiplier yet** (attempts × evaluator × levels): `LoopPolicy.BudgetCents` + the reservation store + the Phase-32 concurrency gate (verifier pods MUST be counted, same phase as dispatch sites) bound it; `onExhaustion: requireApproval` is the human backstop.
- **A1 correction:** httpx honors `SSL_CERT_FILE` only (`REQUESTS_CA_BUNDLE` is dead); the credproxy-TLS path through `ChatAnthropic` is a genuine build spike (`langchain#35843`), scheduled first (Phase 48) with an `http_client=`/`anthropic_client=` fallback.
- **Named future arc:** Product / System / Oversight loops are later milestones; `internal/eval` seeds the System loop, the existing gates seed Oversight enforcement (resolve gate policy from loop level/risk/confidence/history).

**v1.0.10 "King Tide" binding constraints (research committed 2026-07-21, confidence MEDIUM-HIGH):**

- **Nothing new needed at the dispatch spine** — every King Tide capability rides the seam the read-only verifier already proved: `EnvelopeIn`/`EnvelopeOut`, `pkg/dispatch.Subagent`, one Job per dispatch, and three precedence-chain resolvers (`ResolveProvider`, `resolveImage`, `ResolveLoopPolicy`) as the only config chokepoints.
- **The fan-out + reduce primitive is the one genuinely new, highest-leverage build item** — shadow-pair runtime comparison and all three dynamic-workflow patterns (judge panel, generate-and-filter, tournament) are the SAME mechanism with different N and reduce strategy. Its cost/OOM rails (`maxShape`, per-wave aggregate cap) MUST land in the SAME phase as the first fan-out shape (Phase 56), never retrofitted — direct lesson from the dogfood run-2b OOM incident.
- **"Wired but never ran the shipped path" is this project's own recurring defect class** (Phase 22 stale embed, Phase 51 nil-verdict relay, Phase 52 DEFECT-B/C). Every phase introducing a NEW loop-closing path (System promotion, an Oversight command verb, a fan-out reduce step) requires a live billable proof run attached to its verification record, not deferred to milestone close.
- **`SelfInstruments("langgraph")` already returns true with no instrumentation behind it** — every live LangGraph dispatch today produces zero trace spans. Closed in Phase 54, first, not inherited silently into the write-capable authoring image.
- **System loop precedes the rungs that consume it** (Phase 55 before Phase 57) — the migration ladder's evidence-gate requirement makes System loop's core contract a hard dependency, not a parallel track. SYS-01 requires recorded candidate/experiment artifacts from day one (no separate later "persist it" phase), and the promotion decision PARKS at the approval gate — evidence informs, the human approves.
- **SUPERSEDED (2026-07-22, Oversight reframe):** the "classifier feature schema lands EARLY" constraint died with the rejected adaptive-gate concept — Oversight is the human's command surface (cull/rescope/budget as declarative spec edits; evidence informs, the human decides; no ML corpus this milestone). Governing notes: [oversight-reframe-2026-07-22](notes/oversight-reframe-2026-07-22.md) + [oversight-command-surface-design](notes/oversight-command-surface-design.md).
- **SUPERSEDED (2026-07-22, Oversight reframe):** "Product/Oversight sequenced last for real signal" no longer applies as written — the Product loop is deferred entirely to a future arc (project-outcome verification + external signals, under its true name); the Oversight command surface (Phase 62) still closes the loop story late, alongside full-loop provenance, because OBS-06 needs all shapes to exist.
- **Multi-provider + CLI-deprecation (Phase 63) is explicitly the closing move** — gated on the accumulated evidence from the full ladder (Phase 57 planner rungs + Phase 60 executor rung), not pulled forward just because `init_chat_model` is mechanically simple.
- **Gemini is out of scope this milestone** (Future Requirements) — its dual CA-trust path (`SSL_CERT_FILE` + `REQUESTS_CA_BUNDLE`) is unverified and needs its own build spike; only Anthropic + OpenAI ship as PROV-01..04.
- **`sounding-dynamic-orchestration-design.md` is a precedent, not a locked design** — re-confirm the fan-out primitive's actual scope against Phase 56's real requirements at `/gsd:plan-phase 56`, don't assume its full apparatus (judge subagent escalation, ML classifier tiers) is in scope.
- [Phase 57]: Root-fixed the LangGraph write-capable planner worktree gap as a deterministic Python pre-step (verifier.commit.ensure_worktree); the CLI subagent's parallel gap (commits to the run branch, not its own sibling branch) needs a real envelope-schema design decision, routed to a follow-up gap-closure plan.
- [Phase 57]: cmd.Dir is set for EVERY write-capable dispatch (executors included, not just Rung != "") — operator-approved root fix; the narrower Rung-only gate was rejected at plan time
- [Phase 57]: internal/eval's plan_planner golden+ratchet stay untouched: D-A4 is proven by them continuing to pass UNMODIFIED (Rung=="" renders zero new bytes by construction), not by regenerating them
- [Phase 57]: Rung-marked write-capable planner commits are now deterministic (env.IsRepoWriteCapable() gate), never model-invoked — A model-invoked git commit under --permission-mode acceptEdits (Write/Edit auto-approved, Bash not) either silently no-ops or crashes the claude CLI; the commit now happens as a Go-side post-step mirroring the LangGraph sibling's own commit_worktree
- [Phase ?]: 57-18: DEFECTS.md #2 proven closed LIVE for the CLI sibling (commit 50e0715 on tide/wt-a6a22d07-...); D-G1 and D-A4 confirmed on the live wire; 46c spend, cluster torn down
- [Phase ?]: 57-18: did NOT weaken check_branches.py, did NOT self-approve Task 2 — the LangGraph sibling's branch is empty because it emits children through the envelope, not the worktree (Rule 4 Option A/B decision in RESULT.md)
- [Phase 57]: 57-18 Task 2 RESOLVED 2026-07-28 — operator "root-fix false-green first". Discovered+live-verified defect: an envelope-only planner that WINS a promotion integrates to nothing (empty branch → silent git-merge no-op; Task-parent reporter is TraceOnly so no child-CRD carrier). Gap plan 57-19 closes it (winner-path child-CRD leg OR empty-winner-branch hard error) BEFORE assertion #2 is finalized and 57-15's billable lap is released. Options A (masks) and B (ships false-green) both rejected.
- [Phase 57.1]: Phase-rung floor cleared APPROVED on the first billable lap (no gap-closure cascade needed, unlike the plan rung's 5-lap arc) — Real N=2 shadow-pair on the production tier reused 57.1-03's proven mechanics unmodified; 0 findings, all four floor criteria addressed
- [Phase 57.1]: Phase rung's shared Levels.plan config slot promoted live, proven by a real post-promotion LangGraph dispatch and an exact-value rollback — tide approve --system applied the operator's SYS-01 decision; this evidence run captured a genuine CLI->LangGraph transition (fresh ephemeral cluster, not the persistent-production same-value-confirmation case) -- disclosed explicitly per the plan's own instruction
- [Phase 57.1]: Milestone rung's floor cleared APPROVED on the first billable lap (no gap-closure cascade), matching the phase rung's own clean-first-lap outcome
- [Phase 57.1]: Milestone rung's DISTINCT Levels.phase config slot promoted live (a genuine CLI->LangGraph transition, previous_value null) — proven by a real post-promotion MILESTONE-level dispatch and an exact nil-vs-empty rollback
- [Phase 57.1]: Model resolution shares the SAME levelOverrideKey collapse as image resolution — the milestone rung's siblings ran on claude-sonnet-4-6 (the phase-tier default), not claude-opus-4-8 (the milestone-tier default); disclosed explicitly, verified live
- [Phase 57.1]: Plan 57.1-08 project-rung billable proof RE-RUN after the operator resolved an external Anthropic credit-balance blocker (verified live via a pre-flight 200 on /v1/messages). Floor evaluator returned APPROVED, 0 findings; $1.20 spend; convention guard held (target level 'milestone', never 'project'); experiment parked at AwaitingApproval, no self-approval. Evidence at 57.1-08-project-rung-billable-proof/RESULT.md (commit 0b10a168).

### Pending Todos

- CACHE-F1 direct-SDK cross-pod caching backend — `.planning/todos/pending/cache-f1-direct-sdk-cross-pod-caching.md` (deferred; carried forward, no v1.0.10 requirement touches it).
- `subagent.levels` semantic rename — CLOSED, folded into v1.0.7 Phase 40 (CRANK-04).

### Blockers/Concerns

- **Carried lesson from v1.0.8/v1.0.9 release cascades:** GSD per-phase verification never runs the `ci.yaml`-only gates (`make lint`, `verify-dashboard-freshness`, kind image-pin tests) — wire these into each v1.0.10 phase's verification, don't wait for release pre-flight to catch them.
- **Cross-pod clock skew (Pitfall 5, v1.0.8) remains unverified** — single-node kind can't surface child-span-outside-parent-window rendering; relevant again for OBS-06's fan-out-sibling-group Phoenix queries in Phase 62.
- **57-18 Task 2 checkpoint ANSWERED 2026-07-28 — operator chose "root-fix the false-green first" (NOT approved as-is).** Branch-isolation accepted as proven (lap 5 ran end-to-end; the earlier credit-exhaustion blocker is cleared). But the winner-INTEGRATION path is false-green for envelope-only planners: an empty sibling branch merges as a silent "Already up to date" (`pkg/git/integrate.go:70`, `IntegrateTaskBranches` git-merge-only), the `--is-ancestor` post-merge gate passes, and the only Task-parent reporter Job is `TraceOnly` (`task_controller.go:1528` → `cmd/tide-reporter/main.go:296`, no child-CRD leg) → TIDE reports a green push having promoted nothing. Options A/B both rejected (A masks the gap, B ships the false-green). Decision recorded verbatim in `57-18-.../RESULT.md`.
- **Gap plan 57-19 EXECUTED + verified on `main` 2026-07-28** (commits `1bdabe07`/`eeb57452`/`5633ae5d`/`4ea8103c`/`b3aba8c0`). The winner-integration false-green is CLOSED: (1) `succeededTaskBranches` excludes an empty-branch rung winner (`Rung != ""`) so it never merges as a silent no-op; (2) `ensureRungWinnerCarried` spawns a `--require-children` materializing reporter against the winner's target Plan and gates the reduce's terminal phase on it; (3) a zero-carry winner hard-fails with `ReasonWinnerCarriedNothing`. D-A4/TraceOnly boundary preserved + envtest-asserted (`Rung==""` opens no materialization path). The plan-checker caught + forced a fix for a live T-52-15-class async-judge budget/metrics double-count (durable `TidepoolWinnerSettledUID` marker, settlement fires exactly once). Verified: `make test-int` GREEN in MAKE_EXIT+zero-FAIL form (Layer A 56/56, Layer B 30/30 on a real kind cluster, executor-recorded); orchestrator independently corroborated `go build`/`go vet` clean, reporter guardrail unit tests pass, artifacts+diff scoped to the 13 declared files, no CRD drift, Self-Check PASSED. 2 pre-existing envtest CPU-contention flakes confirmed untouched by the diff (`layer-a-envtest-flakes-pr9` class).
- **57-15 Task 1 RAN LIVE 2026-07-28 — FLOOR NOT CLEARED; 57-15 remains INCOMPLETE (evidence `03dfce53`).** Real billable plan-rung shadow-pair on production tier (`claude-sonnet-4-6`), HEAD images (controller:test/tide-reporter:test carry 57-19 — pre-spend gate confirmed `--require-children`). **s0 (CLI) succeeded** (PLAN.md + 3 children, commit `3713675`, D-02 baseline resolved live). **s1 (LangGraph candidate) CRASHED: `Recursion limit of 100 reached without hitting a stop condition`** → 0 children, 0 commits. Reduce `Failed` (1/2 < minSuccess=2); no winner; floor evaluator rendered **BLOCKED** (4 blocker findings, all "0 children"); experiment parked `AwaitingApproval`, NO PromotionRecord. **$0.27** spent (both caps untouched). Executor correctly did NOT approve, did NOT record "stays CLI" (D-05), did NOT relax the floor. **Cluster `tide-test` LEFT UP** at AwaitingApproval for debug inspection. 57-19's winner-carrier leg was NOT exercised (never reached a winner). Root cause OPEN: `RECURSION_LIMIT=100` is a hardcoded global (`agent.py:51`), reactively bumped 10→50→100; whether s1 genuinely loops (graph bug) or just needs more steps on production tier is UNRESOLVED — no LangGraph tool-call trace captured (image logs only the terminal envelope). Per D-05: gap-closure + re-lap required, never "stays CLI".
- **ROOT CAUSE CONFIRMED 2026-07-28 (traced repro, `/gsd:debug`; session `.planning/debug/langgraph-planner-recursion-limit-57-15.md`).** NOT a too-low limit. The LangGraph `planner` path reads the `promptPath` RAW and never renders any template (`__main__.py:382-391` verified — only the CLI sibling renders `plan_planner.tmpl` via `anthropic/subagent.go`). So the LangGraph planner gets a prompt with NO emission contract + NO `TaskSpec` schema, yet its only clean terminal under `ToolStrategy(ChildCRDEmission)` is a SCHEMA-VALID emission — it must reverse-engineer the required fields (`planRef`/`filesTouched`/`declaredOutputPaths`/`promptPath`) by trial-and-error against the validator (`handle_errors=True` retries). Every first emission failed validation in the repro; convergence within `RECURSION_LIMIT=100` is model-dependent → `sonnet-4-6` wandered/retried past 100 steps → `GraphRecursionError`. Differential run with a schema-aware, emission-directed prompt → clean 1-round emission (proves the fix). Compounding: `plan_planner.tmpl` uses `prompt`/"Use your Write tool" and omits `promptPath` — not a valid emission contract for this path. **FIX SHIPPED in 57-20** (operator chose a+c; b declined) — see the 57-20 entry above: (a) ROOT = in-pod `render_planner_system_prompt()` naming the required `TaskSpec` fields + directing structured `ChildCRDEmission` (drift-guarded against `TaskSpec.model_fields`); (c) fail-closed `EmissionExhaustedError` (`GraphRecursionError`→`invalid_output`, planner-scoped) feeding 57-10's D-13 re-emit loop; rogue plan-level Job + README renumber folded in. 180/180 pytest green.
- **Rogue-Job note (operational, not a product defect):** a non-tidepool plan-level planner Job auto-dispatches on every fresh fixture apply (Levels.plan override resolves for ANY plan-level dispatch); caught+deleted within 15s here, same as 57-14. README step-numbering fix (0b before 1) flagged in the bundle's `run.log`.
- **57-15 Lap 4 RAN LIVE 2026-07-29 — NON-CLEARING (evidence `c9e00414`/`e160e9f8`, 38¢).** Fresh cluster, HEAD images (57-20/22/23 all confirmed in-image pre-spend). BOTH siblings succeeded with real output on `claude-sonnet-4-6`: s0 (CLI) committed PLAN.md + 3 valid Task children (93 insertions, `tide/wt-<uid>` @ `a3d5eea`); s1 (LangGraph) emitted 2 valid envelope children (57-20 fix holds). Reduce **Failed `WinnerCarriedNothing`** before any floor verdict: the `--winner-carry --require-children` reporter reads the winner's children from envelope `out.json.ChildCRDs` ONLY (`cmd/tide-reporter/main.go:386`), but the CLI winner emits via git commit with an empty envelope — `pickQuorumWinner` always selects index-0 (CLI), so every plan-rung shadow-pair hit this once 57-22/23 removed the masking false-`carryDone`. **ROOT FIX LANDED 2026-07-29 (quick task 260729-lge, commits `87fbdafc` RED / `de11ef3e` GREEN):** `anthropic/subagent.go`'s planner child-handoff now lifts a write-capable rung sibling's worktree-committed `children/*.json` into `ChildCRDs` (same `readChildCRDs` allowlist/traversal defense; `ChildCount` stamped; gated `len(children)==0 && IsRepoWriteCapable()` so LangGraph/ordinary-planner/executor paths unchanged). Re-lap requires rebuilding the **`tide-claude-subagent`** image from the fix (the defect is in the CLI sibling image, not controller/reporter). RESOLVED 2026-07-30: laps 5 cleared (APPROVED on real evidence), operator approved, plan rung PROMOTED, rollback proven, cluster torn down — see 57-15-SUMMARY.md. Two further same-arc root fixes: pod-side shadow evidence (260729-lge2) + ordinary-planner rung gate (260729-lge3, defect #7).

### Quick Tasks Completed

| # | Description | Date | Commit | Directory |
|---|-------------|------|--------|-----------|
| 260729-lge | Fix winner-carrier CLI child channel so git-emitting plan-rung winner materializes (57-15 lap4) | 2026-07-29 | de11ef3e | [260729-lge-fix-winner-carrier-cli-child-channel-so-](./quick/260729-lge-fix-winner-carrier-cli-child-channel-so-/) |
| 260729-lge2 | Pod-side shadow-floor evidence read (evaluator PVC pre-step; manager cross-ns read removed) | 2026-07-30 | 9b45abb1 | [260729-lge-fix-winner-carrier-cli-child-channel-so-](./quick/260729-lge-fix-winner-carrier-cli-child-channel-so-/) |
| 260729-lge3 | D-G1 rung gate on LangGraph planner worktree steps (ordinary planner runs worktree-free) | 2026-07-30 | 5c45630a | (inline fix, same arc) |
| Phase 57.1 P04 | 3h10m | 3 tasks | 33 files |
| Phase 57.1 P06 | 3h40m | 3 tasks | 34 files |

### Roadmap Evolution

- **v1.0.10 roadmap surgery 2026-07-22 (Oversight reframe):** Phase 55 (classifier feature schema — rejected) and Phase 63 (Product loop — deferred to Future Requirements) REMOVED; remaining phases renumbered to 54–63 (10 phases). Old Phase 64 replaced wholesale by Phase 62 "Oversight Command Surface + Full-Loop Observability Provenance" (cull/rescope/budget as declarative spec edits; `LoopPolicy.Autonomy` + `EvaluatorRef` removal; OBS-06 re-homed here). SYS-01 / MIG-04 / MIG-05 amended: promotion parks at the approval gate — evidence informs, the human decides. Requirements 30 → 26 (OVR-01..06 rewritten as OVR-01..05; PROD-01..03 to Future). Dependency chain now: 55 (System) + 56 (fan-out) → 57 (planner rungs) → 58/59 (judge panel / generate-filter) → 61 (tournament) → 62 (oversight + provenance, also ← 55); 60 (executor) ← 57+55; 63 (endgame) ← 57+60. Governing notes: oversight-reframe-2026-07-22 + oversight-command-surface-design. NOTE: entries below this line predate the surgery and cite pre-renumber phase numbers.
- **v1.0.10 roadmap defined 2026-07-21:** Phases 54–65 (12 phases), 30 requirements (MIG-01..06, PROV-01..04, PROD-01..03, SYS-01..04, OVR-01..06, FAN-01..05, OBS-05..06), 100% mapped, 0 orphans. Phase numbering continues from v1.0.9 (Phase 53 was the last phase); Phase 54 is the first v1.0.10 phase.
- Sequencing deviates from research's suggested 12-phase order in one deliberate way: the System loop's controller-CRD persistence stage (research's separate Phase 10) is merged into Phase 56 up front, because SYS-01 requires recorded candidate/experiment artifacts from day one and MIG-04 (Phase 58) has a hard dependency on SYS-02 existing before any rung promotes — matches the milestone brief's explicit sequencing instruction over research's later-persistence suggestion.
- Dependency chain: 54 (foundation) and 55 (Oversight schema, sequenced early per instruction) have no hard technical dependency on each other; 56 (System loop) and 57 (fan-out primitive) are each independent and both precede 58 (planner rung migration, consumes both); 59/60 (judge panel / generate-filter) each depend only on 57; 61 (executor rung) depends on 58; 62 (tournament) depends on 57+59+60; 63 (Product loop) depends on 56; 64 (Oversight loop + full observability closure) depends on 63+56; 65 (multi-provider + CLI-deprecation) depends on 61+58 as the milestone's closing move.
- Research-flagged phases (`research: true`): Phase 57 (fan-out + reduce primitive — no existing code precedent beyond `ChildCount`), Phase 61 (executor rung — agent-loop eval dimensions don't exist in any form today), Phase 62 (tournament — budget pre-flight math + tie-break rules are novel), Phase 64 (Oversight — autonomy-resolver heuristic formula is from-scratch design).
- v1.0.9 roadmap (for reference): Phases 48–53, 28 requirements, 100% mapped, strict chain 48→49→50→51→52→53.
- v1.0.8 roadmap (for reference): Phases 42–47, 19 requirements, 100% mapped, strict chain 42→43→44→45→46→47.

## Deferred Items

Items acknowledged and deferred at v1.0.9 close (2026-07-21) — 31 open artifacts, none blocking, carried forward unchanged into v1.0.10.

| Category | Count | Notes |
|----------|-------|-------|
| quick_tasks | 24 | SUMMARY frontmatter `status:` field missing/unknown — audit-scanner bookkeeping only; the work itself shipped (same class carried since v1.0.7) |
| todos | 2 | signed-commits-verified-badge (GPG scope, Future Requirements) · cache-f1-direct-sdk-cross-pod-caching (vNext+). The two W-2 dispatch-gate todos were FOLDED and closed in Phase 51 (D-09). |
| debug_sessions | 2 | knowledge-base.md (a KB file, not a session) · layer-a-envtest-flakes-pr9 [investigating] — CI-side Layer A envtest flakes; local envtest runs green |
| uat_gaps | 2 | 51-HUMAN-UAT.md + 53-HUMAN-UAT.md — both phases' live proofs were operator-approved; files stay `partial` until `/gsd:verify-work` formally records results |
| verification_gaps | 1 | 53-VERIFICATION.md `human_needed` — the approved live-render item's bookkeeping trail |

Tech-debt still carried forward: `LoopPolicy.Autonomy` + `LoopPolicy.EvaluatorRef` are dead schema scheduled for REMOVAL in Phase 62 (OVR-04 — zero consumers / carried-never-resolved; Go↔Python envelope golden co-bump), `level_verify_dispatch_test.go:682` Eventually-wrap advisory, no SECURITY.md for Phases 52/53 (`/gsd:secure-phase` recommended), W-4 agentName/agentEmail CRD pattern locks not re-established post-crank, Phase 36 residual 'bot' vocabulary (7 comment/fixture refs), 37-REVIEW advisory warnings (secrets RBAC blast radius, gitfetch timeouts, settings-match determinism, Job-name coupling) + GIT_PAT fetch-path allowance.
| Phase 57 P14 | ~4h | 2 tasks | 9 files |
| Phase 57 P17 | ~40min+65min-verify | 2 tasks | 5 files |

## Session Continuity

Last session: 2026-08-01T05:04:42.701Z
Stopped at: 57.1-08 Task 1 RE-RUN succeeded (floor APPROVED); parked at SYS-01 AwaitingApproval, cluster tide-test left up; awaiting operator decision (Task 2)
Resume file: None

## Operator Next Steps

- **ACTION NEEDED NOW: Plan 57.1-08 (the FINAL plan of Phase 57.1) is parked at the
  SYS-01 operator-approval checkpoint (Task 2).** The credit-balance blocker that
  stalled the first Task 1 attempt is RESOLVED (operator topped up the account;
  verified live via a pre-flight `/v1/messages` 200). The billable project-rung
  shadow-pair RE-RAN successfully: floor evaluator returned **`APPROVED`, 0 findings**
  (all four floor criteria addressed), **$1.20** total spend (well under the $5 cap),
  the convention guard held (`SystemCandidate.spec.target.level` / the applied
  `SystemExperiment.status.candidateTarget.level` both read `"milestone"`, never
  `"project"`). The `SystemExperiment` is parked at `AwaitingApproval` on cluster
  `tide-test` (left up); no `tide approve --system` has been run, no CRD patched, no
  promotion applied. **Approving flips `Levels.milestone` (a genuine CLI->LangGraph
  transition) and closes D-05's all-four-rungs condition — every planner rung then
  runs on LangGraph.** Review the evidence and record a decision:
  `.planning/phases/57.1-planner-rung-ladder-completion-phase-milestone-project/57.1-08-project-rung-billable-proof/RESULT.md`
  (`floor-verdict.json`, `judge-rationale.txt`, `sibling-0-children/`,
  `sibling-1-children/`) (commit `0b10a168`).

- **Gap plan 57-20 EXECUTED + verified on `main` 2026-07-28** (commits `8513e5a4`/`77b762cb`/`d2fb84f3`/`1e3795bb`) — closes the confirmed 57-15 root cause. `render_planner_system_prompt()` (`verifier/planner_prompt.py`, drift-guarded against `TaskSpec.model_fields`) gives the LangGraph planner an emission contract naming the four required fields + directing structured `ChildCRDEmission`; `EmissionExhaustedError` (planner-scoped `GraphRecursionError`→`invalid_output`, `agent.py:173-178`) makes a non-converging run fail CLOSED instead of an opaque recursion crash — and its `terminalReason="invalid_output"` feeds plan 57-10's D-13 controller-side bounded re-emit loop. CLI path + verifier/reduce roles byte-unchanged (D-A4 non-leak tests). Verified: orchestrator independently ran `make test-langgraph-verifier` → **180 passed** (up from 177), `make lint` exit 0, README renumber check `OK-README [1..9]`. Python-only; no billable run (its live proof is the 57-15 re-lap).
- **57-15 re-lap (Lap 2) RAN 2026-07-28 — 57-20 FIX CONFIRMED LIVE, but a NEW controller race blocked the floor verdict. 57-15 still INCOMPLETE. $0.19.** GOOD: the LangGraph candidate's real Job **succeeded — `exitCode 0`, `childCount 2`, schema-valid emission, NO recursion crash** (57-20's emission-contract fix works at production scale). BAD: a **separate, pre-existing controller race** corrupted the Task record before the verdict could be captured — `nextAttempt` (`task_controller.go:2286`) recomputes attempt from a fresh Job `List` every reconcile with no memory of the Job THIS dispatch just created; a routine post-Job-creation status-patch conflict (`"object has been modified"`) requeued → re-counted the just-created Job → `attempt(1) > maxAttemptsPerTask(1)` → stamped `Failed`/`ExceededAttempts` via an **UNLOCKED** `client.MergeFrom` patch (`:1112`, vs step-10's `MergeFromWithOptimisticLock` at `:1209`), discarding the live success. VERIFIED in code + live (`relap2-task-s1-final.yaml` Failed vs `relap2-job-s1-final.yaml` Complete). Affects EVERY Task on its final permitted attempt (intermittent, narrow timing window; fired harmlessly in Lap 1 too). Executor correctly did NOT run the floor evaluator against the corrupted record (no faked verdict), did NOT approve. Debug session: `.planning/debug/task-dispatch-attempt-race-57-15-relap.md`. Also fixed inline: `a0e1027f` — 57-20 forgot to add `planner_prompt.py` to the LangGraph Dockerfile COPY/import-guard, so the image never built from HEAD (local `make test-langgraph-verifier` can't catch an image-build break — the recurring "GSD verification skips ci-only gates" class). Cluster `tide-test` left up.
- **NOT caused by 57-19/57-20** — neither touched `task_controller.go`'s attempt-counting. A latent shared-path concurrency bug the billable dogfood surfaced. **ROOT-FIXED in gap plan 57-21, EXECUTED + verified on `main` 2026-07-28** (commits `8263537b`/`113aec76`/`9b47178e`): new `resolveDispatchAttempt` (`task_controller.go:2313`) short-circuits to `Status.Attempt` (committed under the step-10 optimistic lock before Job-create) when a non-failed Job exists at that attempt — so a requeue never re-counts the dispatch's own just-created Job; the `:1112` `ExceededAttempts` patch is now optimistic-locked (defense-in-depth). RED-first regression (`task_dispatch_attempt_race_test.go`, 4 tests incl. the incident reproduction `TestDispatch_PostJobCreationConflictDoesNotExhaust`); genuinely-exhausted + fresh-Task paths still reach `ExceededAttempts`. Verified: orchestrator independently ran all 6 targeted tests → PASS (exit 0), diff scoped to `task_controller.go` + the new test only. `make lint`/`go build`/`go vet` clean. `make test-int` = 29/30 kind specs; the 1 failure (Import resume E2E Tier b `ImportComplete` timeout) is a pre-existing env flake in `ImportReconciler`/`ProjectController` — confirmed structurally impossible for 57-21's diff to have caused (touches zero import/project-controller files), logged to `deferred-items.md`.
- **57-15 Lap 3 RAN 2026-07-29 — BOTH prior fixes HOLD under real load, but the reduce→floor path (first-ever real run) exposed TWO MORE defects. 57-15 still INCOMPLETE. $0.23. Evidence `08a0a418`.** CONFIRMED live: 57-20's candidate `Succeeded` (`childCount 2`, no crash) + 57-21's dispatch is clean (`attempt: 1`, no `ExceededAttempts`). NEW defects (both root-caused + code-verified by orchestrator; debug files in `.planning/debug/`):
  1. **SEVERE — floor evaluator has NEVER seen real children** (`shadow-floor-siblingchildevidence-owner-uid-mismatch-...`). `siblingChildEvidence` (`experiment_controller.go:801`) counts children owned by the SIBLING TASK's UID (`ref.UID == siblingUID && ref.Controller`), but the ONLY materialization path (`ensureRungWinnerCarried`→`BuildReporterJob(&parentPlan,...)`→`EnsureOwnerRef(obj, parent)`, tidepool.go:526) owns children by the PLAN — never the sibling. It also never reads the envelope (LangGraph children) or git branch (CLI children). So the filter can NEVER match → floor verdict structurally BLOCKED at "0 children" regardless of real quality. Lap 1's "0 children" was coincidentally true (candidate had crashed), which hid this until a candidate finally succeeded. SYS-02/57-13 (evaluator) and 57-19 (materialization) were built a phase apart and never reconciled. VERIFIED in code. Fix (recommended, debug option a): make `siblingChildEvidence` read each sibling's REAL product from the channel it used — `EnvelopeOut.ChildCRDs` at `/workspace/envelopes/<siblingUID>/out.json` (envelope runtimes) OR the sibling's `tide/wt-<uid>` branch diff (worktree runtimes) — sidesteps ownership + doesn't need materialization to have run + is strictly earlier/cheaper than reduce. Needs an envtest seeding a sibling's envelope payload asserting a real count.
  2. **Reporter Job-name collision** (`tidepool-winner-reporter-jobname-collision-...`). `ensureRungWinnerCarried`'s materializing reporter Job name (`ReporterJobNameFor(planUID, attempt=0)`) collides with the fixture's rogue ordinary-planner Job's trace-only reporter (already Succeeded) → the winner-carry check finds the stale Job → false `carryDone` → zero children materialized under the Plan → README step-9 winner-materialization fails. Blocks the promotion carrying real children. (Priority 2; the severe one is priority 1 — even a fixed collision leaves the floor verdict wrong.)
- **PATTERN (systems-thinking):** defects surfaced serially because the reduce→winner-carry→floor-eval path was NEVER exercised end-to-end by any deterministic test (57-13 evaluator + 57-19 winner-carry both shipped with unit tests that FAKED the integration points — the real reporter binary against a real Rung="plan" winner never ran until now).
- **Gap plan 57-22 EXECUTED + verified on `main` 2026-07-29** (commits `ae60fe47`/`9d4c833e`/`6bccb4ed`/`fbfbe0a2`/`b967d677`/`dd2ef592`). **DEFECT 1 FIXED** — `siblingChildEvidence` now reads each sibling's REAL `EnvelopeOut.ChildCRDs` from its `out.json` via a fresh `Deps.SiblingOut` `FilesystemEnvelopeReader` (unified channel for BOTH CLI+LangGraph; fail-open so a genuinely-empty candidate still scores empty; wired in `main.go` + asserted in `wiring_test.go`). **DEFECT 2 FIXED** — winner-carry reporter Job renamed `tide-reporter-winner-<winnerSiblingUID>` (`WinnerCarryReporterJobNameFor`), can't collide with an ancestor planner's `tide-reporter-<planUID>`. Both independently verified GREEN (orchestrator ran `internal/systemloop` + `internal/controller` tests → ok; artifacts + diff scoped to the two fixes + tests + the kind full-path test). **The deterministic full-path kind test (`shadow_winner_carry_test.go`) PAID OFF — it surfaced a 3rd/6th defect for FREE** (no billable lap): **DEFECT 3** — `reporter.ChildrenAlreadyMaterialized` (Phase-09 idempotency primitive) FALSE-POSITIVES on a Rung="plan" winner-carry target Plan, because that Plan ALWAYS already hosts the tidepool's own reduce+sibling Tasks (all with `Spec.PlanRef==thePlan`), so the reporter idempotent-skips → winner's decomposition never materializes → false `carryDone` (same shape as DEFECT 2, different mechanism; DEFECT 2 masked it). VERIFIED in code (`materialize.go:198-206` returns true on first `PlanRef==name` Task). Root-caused + documented (`.planning/debug/tidepool-winner-carry-childrenalreadymaterialized-false-positive-57-22.md`), NOT fixed (Rule 4 — the primitive is shared by all 4 parent-kind hierarchy completions). `make lint` clean; `make test-int` MAKE_EXIT=1 = exactly 2 Ginkgo FAILs: the new kind spec (RED, correctly proving DEFECT 3) + `import_resume` Tier b (pre-existing flake, git-archaeologied, untouched by the diff). **57-19's winner-carrier leg has NEVER succeeded end-to-end against a real reporter — DEFECT 3 is why.**
- **Gap plan 57-23 EXECUTED + verified on `main` 2026-07-29** (commits `bae0348b`/`0f8d50d8`; SUMMARY committed). **DEFECT 3 FIXED** — `--winner-carry` reporter flag skips `ChildrenAlreadyMaterialized` on the winner-carry path only (relies on `MaterializeChildCRDs`'s per-child `AlreadyExists` idempotency); `BuildReporterJob` emits it under the same `WinnerCarrySiblingUID != ""` predicate as the Job name; ordinary hierarchy pre-check preserved (flag set at exactly one call site, `ensureRungWinnerCarried`; flag-off guard test). VERIFIED: **57-22's `shadow_winner_carry_test.go` (kind, REAL reporter binary) now PASSES** — "winner's child materialized under the Plan, reduce converged Succeeded" — the FIRST time 57-19's winner-carrier leg has succeeded end-to-end against a real reporter. Layer A 56/56. `make test-int` MAKE_EXIT!=0 ONLY on the pre-existing `import_resume_test.go:355` flake (diff-untouched: 57-23 edits only `cmd/tide-reporter/` + `reporter_jobspec.go`). `make lint` clean.
- **ALL SIX defects of the 57-15 cascade are now fixed** (false-green→57-19, emission crash→57-20, dispatch race→57-21, floor-evidence→57-22, reporter collision→57-22, winner-carry idempotency→57-23) AND the whole reduce→winner-carry→floor-eval path is covered by deterministic non-billable tests. **57-15 (the final billable plan-rung lap) is the SOLE remaining plan of phase 57.** Next: the final billable 57-15 lap 4 — rebuild `controller:test` (57-21/22/23) + `tide-langgraph-verifier:test` (57-20) from HEAD, clean cluster, run the capped billable Task 1 → Task 2 operator approval → Task 3 promotion/rollback → phase-57 verification + completion. GATED on operator go-ahead for billable spend. **Recommend a FRESH session for the final lap** (this session is context-heavy after the 6-defect corrective arc).
