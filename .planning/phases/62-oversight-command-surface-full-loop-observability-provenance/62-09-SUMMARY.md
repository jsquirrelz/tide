---
phase: 62-oversight-command-surface-full-loop-observability-provenance
plan: 09
subsystem: cli
tags: [cobra, kubernetes, budget, oversight, cli]

# Dependency graph
requires:
  - phase: 62-01
    provides: "RescopeMarker/BudgetEnvelope/CullMarker CRD types + CEL monotonicity rules"
  - phase: 62-06
    provides: "ParseKindName/GetNode shared kind/name CLI parser, tide cull verb conventions to mirror"
provides:
  - "tide rescope <kind>/<name> --goal-file <path> — goal-file staging (writer Pod) + RescopeMarker patch in one invocation"
  - "tide budget set/unset/move — Milestone/Phase spend envelope CLI, fail-safe move ordering"
  - "internal/budget/subtree.go — DescendantTaskUIDs/SubtreeSettledCents/SubtreeCommittedCents/SubtreeReservedFromJobs (62-07's documented contract, implemented here as a blocking-issue fix)"
  - "describe-budget per-node envelope section with ancestor-residual view + BudgetExhausted flag"
  - "all three Oversight verbs (cull, rescope, budget) registered in tide --help"
affects: ["62-07", "62-10", "62-11", "62-12"]

tech-stack:
  added: []
  patterns:
    - "writer Pod as the inverse of an inspector Pod: content travels base64-encoded through an env var, decoded inside the pod's shell — never fmt-interpolated"
    - "budget move: validate-then-two-ordered-patches, fail-safe-smaller-on-crash"
    - "out-of-process (CLI/dashboard) subtree spend reads: SubtreeSettledCents + SubtreeReservedFromJobs, never the manager's in-process ReservationStore"

key-files:
  created:
    - cmd/tide/rescope.go
    - cmd/tide/rescope_test.go
    - cmd/tide/budget.go
    - cmd/tide/budget_test.go
    - internal/budget/subtree.go
    - internal/budget/subtree_test.go
  modified:
    - cmd/tide/describe_budget.go
    - cmd/tide/describe_budget_run.go
    - cmd/tide/describe_budget_test.go
    - cmd/tide/subcommands.go

key-decisions:
  - "D-62-09a/b honored as written: non-Project levels land the goal edit via a short-lived writer Pod (content base64-encoded through an env var, decoded pod-side); Project rescope skips the Pod and patches OutcomePrompt + the marker in one MergeFrom patch."
  - "Rescope artifact filenames per kind confirmed from the actual planner templates (not guessed): MILESTONE.md, PHASE-BRIEF.md, PLAN.md."
  - "budget move computes committed spend via the out-of-process read (SubtreeSettledCents + SubtreeReservedFromJobs), matching D-62-07e — never the manager's in-process ReservationStore, which the CLI cannot reach."
  - "goal-file byte cap set at 250,000 bytes: generous for prose, and base64 inflation (~333KB) stays comfortably under a Pod's etcd object-size ceiling."

patterns-established:
  - "Writer-Pod seam (rescopeWriterPodRunner) is a package-level func var, mirroring artifact_get_run.go's inspectorPodRunner, so the failure path is testable without a live apiserver."

requirements-completed: [OVR-02, OVR-03, OVR-04]

# Metrics
duration: ~35min
completed: 2026-08-06
---

# Phase 62 Plan 09: Rescope + Budget CLI Verbs Summary

**`tide rescope` lands an edited goal artifact and its blast-radius marker in one invocation via a writer Pod; `tide budget set/unset/move` manages Milestone/Phase spend envelopes with a fail-safe two-patch move; `describe-budget` gains a full per-node envelope view including the ancestor-residual line the dashboard gauge omits.**

## Performance

- **Duration:** ~35 min
- **Tasks:** 3 completed
- **Files modified:** 10 (6 created, 4 modified)

## Accomplishments

- `tide rescope <kind>/<name> --goal-file <path>` ships for Project/Milestone/Phase/Plan (Tasks excluded with a "rescope the owning Plan" hint). Non-Project levels land the edit via a short-lived writer Pod mirroring `artifact_get_run.go`'s inspector Pod in reverse; the `RescopeMarker` patch fires only after that Pod succeeds, so a rescope can never trigger against text that failed to land.
- `tide budget set/unset/move` ships for Milestone/Phase envelopes. `move` validates remaining headroom (settled + reserved, out-of-process read) before issuing any patch, then shrinks `--from`, then grows `--to` only on that patch's success — a crash between patches leaves total allocation strictly smaller, and the CLI names the exact `tide budget set` command to finish by hand.
- `describe-budget` now renders a per-node envelope section (allocated/settled/reserved in USD) for every Milestone/Phase carrying an envelope, an ancestor-residual line for nodes without one, and an inline `BUDGET EXHAUSTED` flag with the resume command — while the existing project cap/spend block stays byte-identical (additions-only diff on its test file).
- All three Oversight verbs (`cull`, `rescope`, `budget`) are now registered and appear in `tide --help`.

## Task Commits

Each task was committed atomically:

1. **Task 1: tide rescope — goal-file staging and the marker patch** - `325de26c` (feat)
2. **Task 2: tide budget set and tide budget move** - `42785b70` (feat)
3. **Task 3: Envelope display in describe-budget, plus verb registration** - `95b89ff5` (feat)

## Files Created/Modified

- `cmd/tide/rescope.go` - `newRescopeCmd`, writer-Pod runner, marker patch (Project + non-Project branches)
- `cmd/tide/rescope_test.go` - RED tests: task rejection, oversized/missing goal file, writer-Pod failure leaves marker unset, project branch spawns no Pod, CEL rejection surfaced verbatim, revision increment, per-kind filenames
- `cmd/tide/budget.go` - `newBudgetCmd` with set/unset/move subcommands, fail-safe move ordering
- `cmd/tide/budget_test.go` - RED tests: create/zero-is-valid/negative-rejected/plan-task-excluded, unset, shrink-then-grow, cross-kind move, zero-patches-on-failed-validation, landed-patch-plus-completing-command on second-patch failure, reservation-aware validation
- `internal/budget/subtree.go` - `DescendantTaskUIDs`/`SubtreeSettledCents`/`SubtreeCommittedCents`/`SubtreeReservedFromJobs` (see Deviations — this is 62-07's documented deliverable, implemented here as a blocking-issue fix)
- `internal/budget/subtree_test.go` - ownership-walk tests per kind, orphan-Plan exclusion, List-error propagation, Job-reservation mirroring of `RederiveReservations`
- `cmd/tide/describe_budget_run.go` - `renderEnvelopeSection`/`renderEnvelopeRow`, additive after the unchanged project block
- `cmd/tide/describe_budget_test.go` - additions only: zero-envelope explanatory line, per-node section, ancestor-residual view (both cases), BudgetExhausted flag, `tide --help` lists all three verbs
- `cmd/tide/subcommands.go` - registers `newRescopeCmd()` and `newBudgetCmd()`

## Decisions Made

- Artifact filenames per rescopable kind (MILESTONE.md / PHASE-BRIEF.md / PLAN.md) were confirmed by grepping the actual planner templates (`internal/subagent/common/templates/{milestone,phase,plan}_planner.tmpl`) rather than assumed, since the plan left this to discretion.
- Goal-file content travels to the writer Pod via a base64-encoded env var (not stdin/exec), decoded pod-side by a shell one-liner — satisfies T-62-09-02's "never shell-interpolated" requirement with far less machinery than a `remotecommand`/exec attach session, and stays well under the Pod object's etcd size ceiling at the chosen 250,000-byte cap.
- `budget move`'s validation reads committed spend via `SubtreeSettledCents` + `SubtreeReservedFromJobs` (the out-of-process path, D-62-07e) rather than the manager's in-process `ReservationStore`, which a CLI process cannot reach.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] Implemented `internal/budget/subtree.go` — a sibling wave-3 plan's (62-07) undeclared dependency**
- **Found during:** Task 2 (`tide budget move`'s committed-spend computation) and Task 3 (`describe-budget`'s envelope rows) — both hard-require `budget.SubtreeSettledCents`/`budget.SubtreeReservedFromJobs`/`budget.DescendantTaskUIDs`.
- **Issue:** This plan's frontmatter declares `depends_on: ["62-01", "62-06"]` only, but Tasks 2 and 3's own `<read_first>`/`<action>` text cites `internal/budget/subtree.go` as "62-07's `SubtreeSettledCents`/`SubtreeReservedFromJobs`" — i.e., the plan assumes 62-07 (also wave 3) had already landed. Wave-parallel worktree execution means sibling wave-3 plans are NOT visible to each other until the orchestrator merges them; `internal/budget/subtree.go` did not exist in this worktree, and Task 3's acceptance criteria (`grep -c 'SubtreeSettledCents' cmd/tide/describe_budget_run.go`) cannot be satisfied without it.
- **Fix:** Implemented `internal/budget/subtree.go` matching 62-07-PLAN.md's own documented interface **verbatim** (I have full read access to that sibling plan file): the four function signatures, the ownership-walk semantics (D-62-07c: `Task.Spec.PlanRef → Plan.Spec.PhaseRef → Phase.Spec.MilestoneRef`, never the dependency DAG), the orphan-Plan exclusion, and `SubtreeReservedFromJobs` mirroring `RederiveReservations`'s exact Job-label scan (D-62-07e). Full test coverage added in `internal/budget/subtree_test.go`.
- **Files modified:** `internal/budget/subtree.go`, `internal/budget/subtree_test.go`
- **Verification:** `go test ./internal/budget/... -count=1` green (28 tests incl. new ones); `make verify-no-aggregates` exits 0; `grep -c 'ForwardReachable' internal/budget/subtree.go` returns 0 (D-62-07c honored).
- **Committed in:** `42785b70` (Task 2 commit)
- **Merge risk (flagged for the orchestrator):** if 62-07's own worktree also creates `internal/budget/subtree.go`, the merge will either land byte-compatible (both implementations trace the same documented contract) or surface a clean, expected `git merge` conflict on one file — never a silent behavior mismatch, since both implementations honor the same interface contract 62-07-PLAN.md already specifies.

**2. [Rule 1 - Bug] Fixed `make lint` line-length (lll) findings in this plan's own new code**
- **Found during:** Task 3's `make lint` verification step.
- **Issue:** Several lines in `cmd/tide/budget.go`, `cmd/tide/describe_budget_run.go`, and `cmd/tide/rescope.go` exceeded the 120-character `lll` limit.
- **Fix:** Wrapped the offending lines (error-message `fmt.Errorf` argument lists, a `//nolint` comment placement, a chained `renderEnvelopeRow` call).
- **Files modified:** `cmd/tide/budget.go`, `cmd/tide/describe_budget_run.go`, `cmd/tide/rescope.go`
- **Verification:** `make lint` re-run — all `lll` findings cleared.
- **Committed in:** `95b89ff5` (Task 3 commit)

---

**Total deviations:** 2 auto-fixed (1 blocking-issue, 1 bug)
**Impact on plan:** Both were necessary for Tasks 2/3 to compile, pass their own acceptance criteria, and pass `make lint`. No scope creep beyond what Tasks 2/3 structurally required.

## Issues Encountered

- `make lint` reports one **pre-existing, out-of-scope** finding unrelated to this plan: `cmd/tide/artifact_get_run.go:315` — `randSuffix - n always receives 8 (unparam)`. Confirmed via `git diff --stat 3884c175... -- cmd/tide/artifact_get_run.go` (empty — this plan never touches that file) that 3 call sites already passed the literal `8` before this plan added a 4th (`rescope.go`'s writer Pod). The "always receives 8" truth value was already true with the pre-existing 3 call sites; this plan's diff does not change it. Not fixed, per the scope boundary rule (only auto-fix issues directly caused by the current task's changes). `go build ./...`, `go vet ./...`, and `go test ./cmd/tide/... ./internal/budget/... -count=1` are all green; this is the sole remaining `make lint` finding.

## Known Stubs

None — every verb (`rescope`, `budget set/unset/move`) is fully wired to real apiserver reads/writes; no hardcoded/mock data paths.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- `internal/budget/subtree.go` now exists with the exact contract 62-07/62-10/62-11 need — those plans can call `SubtreeSettledCents`/`SubtreeCommittedCents`/`SubtreeReservedFromJobs`/`DescendantTaskUIDs` without further design, per 62-07-PLAN.md's own success criteria.
- **Orchestrator attention needed at merge:** if 62-07's worktree independently created `internal/budget/subtree.go`, resolve the merge by keeping whichever implementation lands second (both trace the same documented contract) and re-running `go test ./internal/budget/... -count=1` to confirm no regression.
- `tide resume <kind>/<name>` (the literal command string this plan's `describe-budget` output prints for a `BudgetExhausted` node) is not yet a real CLI verb — 62-10 is documented as the plan that ships that resume branch. The printed string is stable regardless of landing order (per this plan's own action text), so no rework is needed once 62-10 lands.

---
*Phase: 62-oversight-command-surface-full-loop-observability-provenance*
*Completed: 2026-08-06*

## Self-Check: PASSED

All 10 created/modified files confirmed present on disk (`cmd/tide/rescope.go`, `cmd/tide/rescope_test.go`,
`cmd/tide/budget.go`, `cmd/tide/budget_test.go`, `internal/budget/subtree.go`, `internal/budget/subtree_test.go`,
`cmd/tide/describe_budget_run.go`, `cmd/tide/describe_budget_test.go`, `cmd/tide/subcommands.go`, this SUMMARY.md).
All 4 commit hashes (`325de26c`, `42785b70`, `95b89ff5`, `2ab03fa4`) confirmed present in `git log --oneline`.
