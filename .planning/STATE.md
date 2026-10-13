---
gsd_state_version: 1.0
milestone: v1.0.10
milestone_name: milestone
status: completed
stopped_at: context exhaustion at 75% (2026-09-12)
last_updated: "2026-09-12T21:00:39.811Z"
last_activity: 2026-09-12 — combined negative/limit matrix (29 records), stale-registrar fencing + cold trust replacement with a second full dispatch (27 records), and the approved public documentation server live through the shipped path (19 records) all passed on owned Kind/Cilium clusters
progress:
  total_phases: 13
  completed_phases: 13
  total_plans: 148
  completed_plans: 148
  percent: 100
---

# Project State

## Latest continuation — 2026-09-13

F-92 verifier admission is fixed and passed mutation, race, unit, lint and the
live Kind cap/panel/tournament/filter checks. Full integration lap 18 is RED:
MAKE_EXIT=2, Kind 36/37, with the chaos-resume release-writer helper failure
tracked as F-93. Next action is to preserve that Job's terminal status before
TTL/namespace cleanup and diagnose it. Read [.continue-here.md](.continue-here.md)
and [F-93](debug/chaos-release-writer.md). Production remains BLOCKED.
The older milestone/accounting status below is historical.

F-68 now binds single-executor/planner receipts to original dispatch Jobs,
preserves usage independently of outcome parsing and retries ambiguous/API
evidence. F-67 shared obligation accounting and retained acknowledgements remain. The active task and production qualification remain incomplete.
Continue from [.continue-here.md](.continue-here.md).

## Project Reference

See: .planning/PROJECT.md (updated 2026-08-14)

**Core value:** The five-level paradigm (Milestone → Phase → Plan → Task → Wave) runs as a real K8s orchestrator that can drive its own next milestone end-to-end.
**Current focus:** complete the manager → Job → gateway → approved third-party path under Cilium. The active combined fixture uses real planner/executor/verifier SDKs, reporters and credential routing with deterministic inference. It exposed root usage duplication (F-61), reporter workspace/sandbox failures (F-64) and the obsolete Project-wide output scan (F-65). All three corrections are committed. The final local run passed ten shipped Jobs plus the independent committed-result checker, with one MCP forward/debit and matching usage. The owned cluster was removed. Go lint/unit-envtest, 15 executor and 14 fixture tests passed. Cross-object settlement (F-63), combined negative/recovery/resource cases, actual third-party execution, independent memory M2 and M3/live inference remain open. Production remains BLOCKED; historical milestone percentages do not describe these capabilities.

Active accounting prerequisite: [260910-jvl](quick/260910-jvl-harden-cross-object-usage-settlement-and/260910-jvl-SUMMARY.md). All production charge sites now use recoverable acknowledgements; no additive `RollUpUsage` caller remains. Child planners, Task executor/verifier, higher-level verifiers and judge/filter/tournament paths are migrated. Judge Jobs share executor settlement; filter/tournament aggregates have a finite reduce marker separate from merge execution. Latest evidence: 38 reduce handler cases, 12 interrupted-write cases, legacy/attempt fences, actual API pending recovery, required Go lint/unit-envtest, race checks and generated Helm CRDs passed. Legacy winner markers without billing acknowledgement and missing persisted panel usage stop for reconciliation. F-63 remains open for complete recovery, not charge-site migration.

F-67 shared obligation classification is implemented across startup, endpoint admission and subtree accounting. Original Project scope and derived keys survive atomic publication; queued/completed-unsettled Jobs remain reserved and acknowledged Jobs are excluded. Failed reads and ambiguous legacy evidence keep recovery closed. Local verification is recorded in the active task; combined restart qualification remains open.

F-68 remains open. Task panels bind current terminal Job UIDs to controlling Pods and preserve each readable usage; 54 handler cases and ownership/overflow checks passed. Higher-level missing verifier receipts retain the uncached original Job estimate, and transport failures retry. Filter/tournament collectors now have 30 passing receipt, ownership, transport, known-zero and dissent cases; required lint and full Go checks pass. Single-executor/planner and single-verifier readers now bind original Jobs; Task verifier cohort configuration is now pinned and locally verified; source-lifetime receipt retention is now implemented and locally verified. Shared panel metadata/ownership completeness is also verified. Tournament configuration is now pinned and locally verified. Filter/tournament runtime qualification is COMPLETE on the F-73 manager: both happy-path baselines and both `--round-recovery` fault matrices passed on owned clusters (held panel-landing, interrupted settlement, receipt loss with the missing seat as one unknown estimate, blocked unavailable-outcome candidate, restart-no-recharge). Historical Project attribution remains an unconfirmed risk.

F-70 is FIXED and RUNTIME-QUALIFIED: filter regeneration persists a bounded per-attempt decision checkpoint (regenerate-with-round or exhaust) on the reduce CR before the seam iteration advances; recovery replays it idempotently, adopts demonstrable legacy rounds, and holds only ambiguous legacy evidence. Four interrupted-write regressions proved RED against the prior permanent hold, and the owned-cluster `--regen-recovery` lap proved the full cycle live (held decision across a manager restart, replayed round, regeneration winner, no-change final restart). Higher-level terminal/loop/halt recovery remains separately open. Turbovec remains an optional future memory-index experiment.

Combined qualification is COMPLETE in [260910-hvk](quick/260910-hvk-qualify-manager-dispatched-mcp-jobs-unde/260910-hvk-SUMMARY.md). Previous 47-check component evidence remains recorded in [260910-gsp](quick/260910-gsp-qualify-mcp-recovery-fencing-trust-rotat/260910-gsp-SUMMARY.md). See [qualification](../docs/mcp-qualification.md), [findings](../docs/development-findings.md) and [M0–M3](../docs/mcp-memory-design.md). Gateway policy and memory retain separate lifecycles.

## Current Position

Phase: Milestone v1.0.10 complete
Plan: —
Status: 260910-jvl, 260910-hvk and 260912-kzu COMPLETE; combined M0-M2 evidence closed; M3/live evidence and deployment gates remain; production BLOCKED
Last activity: 2026-10-12 — quick261012-o6q source correction delivered at 2204bbce (GREEN 63741d1d): proven held Stage/Task condition churn suppressed; full API 463/463 PASS, four race groups PASS, two required controller race groups FAIL with exact-baseline reproduction. Original ie2 runtime/A02/browser FAILs unchanged; full adoption INCOMPLETE. Next assess failed race coverage and fresh canonical runtime qualification.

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

| # | Description | Date | Commit | Directory | Status |
|---|-------------|------|--------|-----------|--------|
| 261008-8ld | Approved capacity/recovery; canonical parser build/install and original runtime/browser qualification | 2026-10-12 | b214e39b plan; a3a8f132 build; dated terminal receipt | [261008-8ld](quick/261008-8ld-build-canonical-changed-stage-parser-man/) | COMPLETE delivery; runtime/native FAIL, scoped browser PASS; full adoption INCOMPLETE |
| 261012-f97 | Measure and reduce full dependent Task-check admission with fresh native fencing | 2026-10-12 | 9b1b0efb RED; 810b3c8a GREEN; 5b1cab3f integration | [261012-f97](quick/261012-f97-measure-and-reduce-full-dependent-task-c/) | COMPLETE source; deployment NOT RUN; full adoption INCOMPLETE |
| 261012-ie2 | Canonical dependent Task-check build and sole original runtime/browser qualification | 2026-10-12 | fd0924aa plan;13291c28 leader clarification;6bd320bf RUNNING receipt;dated terminal receipt | [261012-ie2](quick/261012-ie2-build-canonical-dependent-task-check-can/) | COMPLETE delivery; runtime/native FAIL; full browser session failures retained; full adoption INCOMPLETE |
| 261012-l54 | Recover original expired suspended Task executors and diagnose complete admission | 2026-10-12 | 4bdbe7eb RED;1379b674 GREEN;3046d614 integration | [261012-l54](quick/261012-l54-measure-complete-stage-task-executor-adm/) | COMPLETE source delivery; per-callback measurement partial; runtime/A02 FAIL unchanged; full adoption INCOMPLETE |
| 261012-o6q | Suppress proven held Stage and Task condition churn with native authority preserved | 2026-10-12 | fc039d54 RED;63741d1d GREEN;2204bbce integration | [261012-o6q](quick/261012-o6q-prove-and-suppress-self-induced-stage-an/) | COMPLETE source delivery; two required race groups FAIL, exact-base reproduced; runtime/browser unqualified; full adoption INCOMPLETE |
| 261008-324 | Measure complete outcome admission and combine fresh-payload Stage JSON inspection; preserve independent financial/Job authority | 2026-10-08 | c9052519, 1e39a5ab; merge fe5d047b | [261008-324](quick/261008-324-measure-and-correct-the-complete-stage-o/) | COMPLETE source qualification delivery; controller race FAIL, source not deployed, A02/adoption unqualified |
| 261007-wzl | Build/import changed canonical manager/dashboard; parent-owned unchanged bounded runtime, deployed browser and preservation | 2026-10-08 | cfb97890 plan; runtime/browser receipt | [261007-wzl](quick/261007-wzl-build-canonical-changed-stage-manager-in/) | COMPLETE qualification delivery; original runtime FAIL, full A02/adoption unqualified |
| 261007-syg | Diagnose measured retained outcome preparation; preserve current authority, clocks and conservative recovery; qualify affected source | 2026-10-08 | 0c8163cf, 4e5185dd; merge 483b92b3 | [261007-syg](quick/261007-syg-diagnose-and-correct-stage-admission-pre/) | COMPLETE source slice; broader race FAIL, source not deployed, A02/adoption unqualified |
| 261007-qdh | Build/import clean canonical candidates and observe unchanged original concurrent acceptance with deployed browser/preservation | 2026-10-07 | 0c4d897d plan; runtime/browser receipt | [261007-qdh](quick/261007-qdh-build-and-install-clean-stage-candidates/) | COMPLETE qualification delivery; original runtime FAIL, full A02/adoption unqualified |
| 261007-pkc | Qualify isolated host-backed Kind containerd/PVC storage and one bounded restart without shared Docker changes | 2026-10-07 | 978636e7 plan; storage receipt | [261007-pkc](quick/261007-pkc-qualify-a-bounded-host-backed-kind-stora/) | COMPLETE infrastructure only; candidate/A02/adoption unqualified |
| 261007-ok6 | Preserve keyboard tree collapse across polling and control selection/log/activity announcements | 2026-10-07 | 435b8899, f65f1f9b | [261007-ok6](quick/261007-ok6-preserve-workbench-keyboard-tree-collaps/) | COMPLETE scoped fix/browser; full A17/adoption unqualified |
| 261007-myf | Resolve legacy Workbench Project links through authoritative inventory without identity reassignment | 2026-10-07 | c066afd2, 2ff3fa12 | [261007-myf](quick/261007-myf-resolve-legacy-workbench-project-links-t/) | COMPLETE scoped fix/browser; full adoption unqualified |
| 260910-jvl | Harden cross-object usage settlement; F-66..F-73 fixes; filter/tournament + regen runtime qualification | 2026-09-12 | e5929136, 9cfc99c4, b73730a5, 67ffd860 | [260910-jvl](quick/260910-jvl-harden-cross-object-usage-settlement-and/) | COMPLETE; production BLOCKED |
| 260910-hvk | Combined manager/MCP qualification: negative/limit matrix, trust replacement, public third-party | 2026-09-12 | f35f38ab, 4009d249, f0696b61, be8eb591 | [260910-hvk](quick/260910-hvk-qualify-manager-dispatched-mcp-jobs-unde/) | COMPLETE; production BLOCKED |
| 260912-kzu | Memory M2: independent scoped service, deterministic handoff, executor recall, 31-record lap | 2026-09-12 | aa45b298, 2593a383, 5ac56fd3, 00f0fed6, 2aea16c1 | [260912-kzu](quick/260912-kzu-implement-memory-m2-handoff-and-recall/) | COMPLETE; production BLOCKED |
| 260912-mq2 | Physical etcd recovery drill (27 records) + M3 comparison harness dry run | 2026-09-12 | 4145c14a, a51b95b3, 879be0b8 | [260912-mq2](quick/260912-mq2-etcd-recovery-drill-and-m3-harness-dry-run/) | COMPLETE; production BLOCKED |
| 260912-jgn | Root-fix ascent wedge (completion-Job absence retryable-forever) + integration tier green end-to-end | 2026-09-12 | 1f66c156, d96cf2b4, 9211df9a | [260912-jgn](quick/260912-jgn-completion-job-gone-ascent-wedge/) | COMPLETE; production BLOCKED |
| 260912-att | Ancestor identity fence (F-74): project-uid anchor + fenced resolvers + CEL parent-ref immutability | 2026-09-13 | 6738e57b | [260912-att](quick/260912-att-ancestor-identity-fence/) | COMPLETE; production BLOCKED |
| 260912-mwr | Atomic exhaustion writes (F-75): phase + ConditionFailed + ExitReason in one status patch at every level | 2026-09-13 | b2d186c3 | [260912-mwr](quick/260912-mwr-atomic-exhaustion-writes/) | COMPLETE; production BLOCKED |
| 260913-pyl | Kind import specs no longer leak project.yaml into the repo tree (CLI CWD write contract preserved) | 2026-09-13 | b716654a | [260913-pyl](quick/260913-pyl-import-envelopes-cwd-leak/) | COMPLETE; production BLOCKED |
| 260913-ppr | Production posture (F-76/F-77): chart budget caps enforced, metrics TLS, watchNamespace cache scoping, readyz cache-sync, completion-absence terminal at reader boundary | 2026-09-13 | c053c6a8 | [260913-ppr](quick/260913-ppr-production-posture/) | COMPLETE; backlog recorded in [posture-backlog-260913](posture-backlog-260913.md); production BLOCKED |
| 260913-vhl | Blocked level-verify verdicts held, never laundered into Complete/published (F-78) + planner-level `tide resume` recovery | 2026-09-13 | 569177ad | [260913-vhl](quick/260913-vhl-verify-halt-laundering/) | COMPLETE; production BLOCKED |
| 260913-wav | Interrupted wave approval self-heals instead of stranding Tasks (F-79) | 2026-09-13 | ff99f3ce | [260913-wav](quick/260913-wav-wave-approval-strand/) | COMPLETE; production BLOCKED |
| 260913-jdg | Reduce judge re-adopts its in-flight Job instead of double-dispatching (F-80) | 2026-09-13 | c324c616 | [260913-jdg](quick/260913-jdg-duplicate-judge-dispatch/) | COMPLETE; production BLOCKED |
| 260913-est | Receipt reads tolerate the absent reservation label disabled pre-charge produces (F-81) | 2026-09-13 | f852476b | (folded into posture backlog) | COMPLETE; production BLOCKED |
| 260910-fr2 | Refresh evidence and qualify checked MCP configuration/collector lifecycle | 2026-09-10 | 440845f5, 7d3ef131 | [260910-fr2](quick/260910-fr2-refresh-mcp-evidence-and-harden-reusable/) | PASSED; production BLOCKED |
| 260910-gsp | Qualify cold MCP recovery/trust and HTTP2; fix F-58–F-60 | 2026-09-10 | c4abfa27 | Verified; production BLOCKED | [260910-gsp](quick/260910-gsp-qualify-mcp-recovery-fencing-trust-rotat/) |
| 260910-bqs | Pin output schemas, qualify actual protocol and implement authenticated finite ledger | 2026-09-10 | 83bfa1be, 6a6f33dd, 61236c04, 0e1b4956 | [260910-bqs](quick/260910-bqs-pin-mcp-output-schemas-and-qualify-gatew/) | PASSED; production BLOCKED |
| 260910-8s8 | Qualify forwarding controls, assess real server and select initial Kubernetes ledger | 2026-09-10 | fb85677d | [260910-8s8](quick/260910-8s8-qualify-mcp-forwarding-server-compatibil/) | |
| 260910-8du | Three-way adversarial review; revise forwarding, recovery and store-selection contracts | 2026-09-10 | a9438606 | [260910-8du](quick/260910-8du-conduct-three-way-adversarial-review-of-/) | |
| 260910-7sc | Evaluate adopted MCP guardrails/quotas and durable SQL debit | 2026-09-10 | 3050a3f2 | [260910-7sc](quick/260910-7sc-evaluate-adopted-mcp-argument-guardrails/) | |
| 260910-1mj | Implement bounded MCP client and qualify production gateway claims/executor Job | 2026-09-10 | 6ce90e74, 44feedd3 | [260910-1mj](quick/260910-1mj-implement-bounded-mcp-client-and-qualify/) | |
| 260910-0t6 | Implement MCP grant resolution and dedicated dispatch credential issuance | 2026-09-10 | db02bb63, 82f34a23 | [260910-0t6](quick/260910-0t6-implement-mcp-binding-resolution-and-sco/) | |
| 260909-x5v | Evaluate adopted MCP gateway with authentication, Cilium boundaries and lifecycle fixtures | 2026-09-10 | 2ee90579 | [260909-x5v](quick/260909-x5v-spike-adopted-mcp-gateway-authentication/) | |
| 260909-vd9 | Bound command output; implement named inference contract and verify actual role Jobs | 2026-09-10 | 8fa697fe, 8cb1d882, 2261352b | [260909-vd9](quick/260909-vd9-bound-command-output-and-implement-named/) | |
| 260909-uc4 | Harden command/file writes, credential admission and acceptance; verify TLS/Cilium and zero-cost smoke | 2026-09-10 | e3ed8dcb, 99a15bc7, 3923e120, 355eaf48 | [260909-uc4](quick/260909-uc4-harden-workspace-evidence-isolation-cred/) | |
| 260909-tp5 | Clarify third-party MCP cluster gateway and separate memory lifecycle | 2026-09-10 | 5c090281 | [260909-tp5](quick/260909-tp5-clarify-third-party-mcp-integration-thro/) | |
| 260909-srx | Fix endpoint/egress prerequisites, add probes, design MCP/memory and assimilate research | 2026-09-10 | d9ce780a, ddb2896d, 2cb11545 | [260909-srx](quick/260909-srx-prepare-named-inference-endpoint-routing/) | |
| 260909-sd1 | Align release docs, fix two test races, consolidate CI | 2026-09-10 | 48ff1142, 65dbc2f0, 9a99d1be | [260909-sd1](quick/260909-sd1-align-release-documentation-repair-bound/) | |
| 260729-lge | Fix winner-carrier CLI child channel so git-emitting plan-rung winner materializes (57-15 lap4) | 2026-07-29 | de11ef3e | [260729-lge-fix-winner-carrier-cli-child-channel-so-](milestones/quick-archive/260729-lge-fix-winner-carrier-cli-child-channel-so-/) | |
| 260729-lge2 | Pod-side shadow-floor evidence read (evaluator PVC pre-step; manager cross-ns read removed) | 2026-07-30 | 9b45abb1 | [260729-lge-fix-winner-carrier-cli-child-channel-so-](milestones/quick-archive/260729-lge-fix-winner-carrier-cli-child-channel-so-/) | |
| 260729-lge3 | D-G1 rung gate on LangGraph planner worktree steps (ordinary planner runs worktree-free) | 2026-07-30 | 5c45630a | (inline fix, same arc) | |
| Phase 57.1 P04 | 3h10m | 3 tasks | 33 files | |
| Phase 57.1 P06 | 3h40m | 3 tasks | 34 files | |
| Phase 57.1 P08 | ~4h | 3 tasks | 0 files | |

### Roadmap Evolution

- **v1.0.10 roadmap surgery 2026-07-22 (Oversight reframe):** Phase 55 (classifier feature schema — rejected) and Phase 63 (Product loop — deferred to Future Requirements) REMOVED; remaining phases renumbered to 54–63 (10 phases). Old Phase 64 replaced wholesale by Phase 62 "Oversight Command Surface + Full-Loop Observability Provenance" (cull/rescope/budget as declarative spec edits; `LoopPolicy.Autonomy` + `EvaluatorRef` removal; OBS-06 re-homed here). SYS-01 / MIG-04 / MIG-05 amended: promotion parks at the approval gate — evidence informs, the human decides. Requirements 30 → 26 (OVR-01..06 rewritten as OVR-01..05; PROD-01..03 to Future). Dependency chain now: 55 (System) + 56 (fan-out) → 57 (planner rungs) → 58/59 (judge panel / generate-filter) → 61 (tournament) → 62 (oversight + provenance, also ← 55); 60 (executor) ← 57+55; 63 (endgame) ← 57+60. Governing notes: oversight-reframe-2026-07-22 + oversight-command-surface-design. NOTE: entries below this line predate the surgery and cite pre-renumber phase numbers.
- **v1.0.10 roadmap defined 2026-07-21:** Phases 54–65 (12 phases), 30 requirements (MIG-01..06, PROV-01..04, PROD-01..03, SYS-01..04, OVR-01..06, FAN-01..05, OBS-05..06), 100% mapped, 0 orphans. Phase numbering continues from v1.0.9 (Phase 53 was the last phase); Phase 54 is the first v1.0.10 phase.
- Sequencing deviates from research's suggested 12-phase order in one deliberate way: the System loop's controller-CRD persistence stage (research's separate Phase 10) is merged into Phase 56 up front, because SYS-01 requires recorded candidate/experiment artifacts from day one and MIG-04 (Phase 58) has a hard dependency on SYS-02 existing before any rung promotes — matches the milestone brief's explicit sequencing instruction over research's later-persistence suggestion.
- Dependency chain: 54 (foundation) and 55 (Oversight schema, sequenced early per instruction) have no hard technical dependency on each other; 56 (System loop) and 57 (fan-out primitive) are each independent and both precede 58 (planner rung migration, consumes both); 59/60 (judge panel / generate-filter) each depend only on 57; 61 (executor rung) depends on 58; 62 (tournament) depends on 57+59+60; 63 (Product loop) depends on 56; 64 (Oversight loop + full observability closure) depends on 63+56; 65 (multi-provider + CLI-deprecation) depends on 61+58 as the milestone's closing move.
- Research-flagged phases (`research: true`): Phase 57 (fan-out + reduce primitive — no existing code precedent beyond `ChildCount`), Phase 61 (executor rung — agent-loop eval dimensions don't exist in any form today), Phase 62 (tournament — budget pre-flight math + tie-break rules are novel), Phase 64 (Oversight — autonomy-resolver heuristic formula is from-scratch design).
- v1.0.9 roadmap (for reference): Phases 48–53, 28 requirements, 100% mapped, strict chain 48→49→50→51→52→53.
- v1.0.8 roadmap (for reference): Phases 42–47, 19 requirements, 100% mapped, strict chain 42→43→44→45→46→47.
- Phase 64 added: Address tech debt: usage population + integration seams (D-1, F1, F2, F3)
- Phase 64.1 inserted after Phase 64: Fix tide-push Job-name collision: artifact push starves boundary push (run branch can silently miss approved task commits) (URGENT)

## Deferred Items

Items acknowledged and deferred at v1.0.10 close (2026-08-13) — 3 open todos, none blocking. The v1.0.9 carry-forward backlog (31 artifacts) was TRIAGED TO ZERO at this close: 25 completed quick tasks archived to `milestones/quick-archive/`, 8 debug sessions closed with landed-fix evidence (commit citations in each file under `debug/resolved/`), 62-HUMAN-UAT completed.

| Category | Item | Status |
|----------|------|--------|
| todos | 2026-07-03-signed-commits-verified-badge | pending (GPG scope, Future Requirements) |
| todos | 2026-08-07-boundary-push-test9-flake | completed (quick task 260909-sd1; focused and full checks passed) |
| todos | cache-f1-direct-sdk-cross-pod-caching | pending (vNext+ optimization seed) |

Historical advisories awaiting a fresh source audit: verifier-dispatch timing patterns, Phase 52/53 security artifacts, agent identity validation markers, and Phase 37 review follow-ups. The previously listed `LoopPolicy.Autonomy` / `EvaluatorRef` removal is complete in Phase 62; it is not pending work. Current observed findings are tracked in [development findings](../docs/development-findings.md).
| Phase 57 P14 | ~4h | 2 tasks | 9 files |
| Phase 57 P17 | ~40min+65min-verify | 2 tasks | 5 files |

## Session Continuity

Last session: 2026-09-12T21:00:39.789Z
Stopped at: context exhaustion at 75% (2026-09-12)
Resume file: None

## Operator Next Steps

- Combined M0-M1 evidence is COMPLETE (260910-hvk): negative/limit matrix incl. foreign-scope denials and Job-create retries (29 records), stale-registrar fencing + cold trust replacement with a second full dispatch under only new trust (27 records), and the approved anonymous public documentation server driven live through the shipped manager/executor/gateway path with per-run pinned schemas and an independent structural receipt (19 records). Evidence hashes and lap histories are in 260910-hvk-VERIFICATION.md; docs/mcp-qualification.md carries the follow-ups.
- Memory M2 is COMPLETE (260912-kzu: service + deterministic handoff + executor recall, 31-record owned-cluster lap covering the full gate list). Next is M3: read-only MCP plus memory on representative coding work through actual inference/egress, baseline/no-memory comparison at fixed versions, independent receipts and the quality/cost gates — paid model calls and any cloud use need their own explicit authorization before that lap. Chart integration of the memory service is a separate reviewed change.
- Keep the deployment gates explicit: physical etcd recovery with an external fence, clock skew, replica/resource enforcement, representative controller load, and operator catalog trust decisions with the R3 requalification interval. Do not promote a catalog or runtime image from qualification laps. Keep deployment configuration and associations outside the public repository.
