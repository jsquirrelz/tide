---
phase: 63-multi-provider-endgame-cli-deprecation-decision
plan: 01
subsystem: infra
tags: [langgraph, cli-deprecation, migration-ladder, system-loop, decision-record]

# Dependency graph
requires:
  - phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
    provides: plan-rung promotion evidence (57-15) + the six-defect cascade closures (57-19..57-23)
  - phase: 57.1-planner-rung-ladder-completion-phase-milestone-project
    provides: phase/milestone/project rung promotion evidence (57.1-04/57.1-06/57.1-08)
  - phase: 60-executor-rung-migration
    provides: executor/task rung promotion evidence + the structural gate-dominance fix (60-07/60-12)
provides:
  - "MIG-06's recorded decision artifact: DEPRECATE + immediate code removal, with parity table, cost deltas, incident list, structural disqualifiers, removal scope, survivor set, removal prerequisite, and the chart-contract exception"
  - "The audit list every later Phase 63 removal plan checks its own deletion scope against"
affects: [63-02, 63-03, "every later Phase 63 removal plan (multi-provider + CLI-deprecation execution)"]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Every claim in a recorded decision doc carries a repo-relative path to its source artifact — 'not recorded' rather than an estimated figure when a value is genuinely absent"

key-files:
  created:
    - .planning/notes/cli-deprecation-decision-2026-08.md
  modified: []

key-decisions:
  - "Posture recorded verbatim per D-01/D-02: DEPRECATE with immediate code removal, both rejected alternatives (retain-as-fallback, named removal horizon) named explicitly"
  - "Release image count computed directly from .github/workflows/release.yaml's build-images matrix (10 components today, 9 after removing tide-claude-subagent) rather than asserted from memory"
  - "Removal Prerequisite section added per the plan's own required section: task_reduce.tmpl has no LangGraph reduce-role renderer today, so the port -> prove live -> flip chart default -> delete code sequence is recorded as mandatory ordering, not aspirational"

patterns-established:
  - "Pattern: a decision doc's parity/cost/incident claims cite repo-relative artifact paths exclusively — verified live via 'ls' against every cited path before commit, not asserted from context"

requirements-completed: [MIG-06]

# Metrics
duration: 8min
completed: 2026-08-08
---

# Phase 63 Plan 1: CLI Runtime Deprecation Decision Record Summary

**Authored the MIG-06 recorded decision doc (`.planning/notes/cli-deprecation-decision-2026-08.md`): DEPRECATE + immediate code removal, backed by a 5-rung parity table (all `APPROVED`, 0 findings), the cch-caching/dead-Provider.Params/Anthropic-lock-in structural disqualifiers, a 10-incident cascade history, and an explicit removal scope (10 -> 9 release images) with a five-item survivor set.**

## Performance

- **Duration:** 8 min
- **Started:** 2026-08-08T20:17:21-04:00
- **Completed:** 2026-08-08T20:25:30-04:00
- **Tasks:** 2
- **Files modified:** 1 (created)

## Accomplishments

- Assembled a parity table covering all five promoted migration rungs (plan, phase, milestone, project, executor/task) with floor verdict, laps-to-clear, recorded spend, and a verified-existing evidence path for each — every figure read from a cited `RESULT.md`/`COST.md`/`SUMMARY.md`, none estimated.
- Recorded the cross-pod-caching structural disqualifier (the CLI's `cch` billing nonce) with a citation to the deferred CACHE-F1 todo, explicitly without projecting a savings figure.
- Documented all ten named incidents across the ladder's billable arcs: the 57-15 six-defect cascade, the CLI winner-carrier child-channel defect (quick task 260729-lge), and Phase 60's four executor-rung infrastructure defects (culminating in 60-12's structural gate-dominance fix).
- Computed the release image count directly from `.github/workflows/release.yaml`'s `build-images` matrix (10 components today; 9 after removing `tide-claude-subagent`) rather than asserting it.
- Recorded the Removal Prerequisite (the reduce-role port must land and be proven live before the chart default flips, since `task_reduce.tmpl` has no LangGraph renderer today) and the Chart-Contract Exception (citing the Phase 13 D-01 `--subagent-image` flag-drop precedent already documented in `charts/tide/values.yaml`).

## Task Commits

1. **Task 1: Extract the rung parity, cost, and incident evidence** - `d439f900` (docs)
2. **Task 2: Author the decision record — posture, disqualifiers, removal scope, survivor set** - `a1e1c748` (docs)

**Plan metadata:** (this commit, pending) — docs: complete plan

## Files Created/Modified

- `.planning/notes/cli-deprecation-decision-2026-08.md` - the MIG-06 recorded decision: Decision, Parity Table, Cost Deltas, Incident List, Structural Disqualifiers, Removal Scope, Survivor Set, Removal Prerequisite, Chart-Contract Exception, Eval-Harness Baselines (240 lines, all ten required sections present)

## Decisions Made

- Cited `.planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/` (the actual, filesystem-truncated directory name) rather than the plan's own `<read_first>` reference to `.planning/phases/57-write-capable-langgraph-authoring-image-planner-rungs/`, which does not exist on disk — every cited path in the doc was verified with `ls` before commit, per the plan's own "no numbers without a path behind them" requirement.
- Treated the Project rung's first attempt (BLOCKED at an external Anthropic account credit-balance gate, $0.00 spend, zero evidence produced) as NOT a floor lap in the parity table's "laps to clear" column — only the evidence-producing re-run counts, since the first attempt produced no verdict to clear or fail.
- Recorded the executor/task rung's spend as the sum of plan 60-07's own arc total (~$1.31, stated explicitly in that plan's RESULT.md) plus plan 60-12's confirmation-lap spend ($0.45), for a combined ~$1.76 — matching the figure already recorded in MEMORY.md's project trajectory notes, cross-checked rather than assumed.

## Deviations from Plan

None - plan executed exactly as written. The one filesystem-path correction above (Task 1's `<read_first>` citing a non-existent directory name) is not a deviation from the plan's intent — it is exactly the kind of path-verification the plan's own acceptance criteria require ("Every cited artifact must be referenced by its repo-relative path so a reader can re-open the source"), and the correct existing path was used throughout.

## Issues Encountered

None.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

The recorded decision doc is the audit list every later Phase 63 removal plan checks its own deletion scope against. Its Removal Scope section names the exact delete set (`internal/subagent/anthropic/`, `cmd/claude-subagent/`, `images/claude-subagent/`, the `tide-claude-subagent` release-matrix entry and Makefile snapshot line, `internal/eval/cost_replay_test.go`, and the `images.claudeSubagent` chart key); its Survivor Set names what must NOT be deleted (tidepool/SystemExperiment machinery, the stub-subagent image, `internal/subagent/common/`, the `Subagent` interface, already-published GHCR CLI images). Its Removal Prerequisite is a hard blocker for any plan that flips the chart default before porting `task_reduce.tmpl` to the LangGraph image and proving it live — later plans in this phase must sequence accordingly.

---
*Phase: 63-multi-provider-endgame-cli-deprecation-decision*
*Completed: 2026-08-08*

## Self-Check: PASSED

- FOUND: `.planning/notes/cli-deprecation-decision-2026-08.md`
- FOUND: `.planning/phases/63-multi-provider-endgame-cli-deprecation-decision/63-01-SUMMARY.md`
- FOUND: commit `d439f900` (Task 1)
- FOUND: commit `a1e1c748` (Task 2)
