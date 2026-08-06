---
phase: 61-tournament-selection-cost-gated-opt-in
plan: 17
subsystem: infra
tags: [kubernetes, controller-runtime, tidepool, tournament, aggregate-cap, dispatch-admission]

# Dependency graph
requires:
  - phase: 61-tournament-selection-cost-gated-opt-in
    provides: "tournament merge-member LabelTidepoolRole=sibling stamp (plan 61-11) that this plan's fix scopes"
provides:
  - "gateChecksTidepoolSibling excludes a group-less (merge-member) sibling-role Task from the tidepool group rails entirely"
  - "tidepoolWaveCapCheck's groupN partition terminal-skips group-less siblings (defense in depth)"
  - "createTournamentMergeMember's doc comment names all three real consumers of the sibling-role label stamp"
affects: [61-VERIFICATION.md gap 1 / truth 10, "future gap-closure plans in phase 61"]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Group-less discriminator (task.Labels[owner.LabelTidepoolGroup] == \"\") reused as the single early-return gate, mirroring tournamentMergeMemberSiblingPromptGate's existing discriminator"

key-files:
  created: []
  modified:
    - internal/controller/task_controller.go
    - internal/controller/tidepool_rails.go
    - internal/controller/tidepool_rails_test.go
    - internal/controller/tournament_merge.go
    - .planning/phases/61-tournament-selection-cost-gated-opt-in/deferred-items.md

key-decisions:
  - "Primary fix lives in gateChecksTidepoolSibling (dispatch-admission entry point), not inside tidepoolWaveCapCheck/ensureTidepoolGroupReservation themselves — matches the plan's stated 'exclude the merge member from the rails entirely' framing over a defensive-only fix"
  - "Defense-in-depth terminal-skip in tidepoolWaveCapCheck's partition applies ONLY when groupID == \"\" — a real group's fixed-width count (including terminal members) stays deliberately unchanged"
  - "No AggregateCap raise or clamp anywhere (D-10 doctrine held) — the fix removes a phantom count, never relaxes a real cap"

patterns-established: []

requirements-completed: [FAN-05]

# Metrics
duration: ~25min
completed: 2026-08-06
---

# Phase 61 Plan 17: Aggregate-Cap Wedge Gap Closure Summary

**Group-less tournament merge members no longer permanently consume the project's aggregate fan-out capacity — the 11th+ tournament round now dispatches its merge stage normally.**

## Performance

- **Duration:** ~25 min
- **Started:** 2026-08-06T13:00Z (approx, worktree-reset time)
- **Completed:** 2026-08-06T17:17:43Z
- **Tasks:** 2 completed
- **Files modified:** 5 (4 declared + 1 deferred-items.md documentation addition)

## Accomplishments
- Closed 61-VERIFICATION.md gap 1 (truth 10, the round-2 BLOCKER): a tournament round now remains dispatchable across a project's lifetime — completing a round no longer consumes a permanent unit of `AggregateCap`
- Severed the MIS-WIRED `createTournamentMergeMember → tidepoolWaveCapCheck` link at its source (`gateChecksTidepoolSibling`), with a defense-in-depth terminal skip inside `tidepoolWaveCapCheck` itself for any other group-less caller
- Corrected the misleading doc comment that claimed the merge member's dispatch-gate branch "degrades to a harmless no-op" — it now names all three real consumers of the label stamp

## Task Commits

Each task was committed atomically:

1. **Task 1: RED — reproduce the aggregate-cap wedge** - `c6dc2ffa` (test)
2. **Task 2: GREEN — exclude the group-less merge member from the group rails** - `176d3418` (fix)

_TDD tasks: RED → GREEN, no separate REFACTOR commit needed._

## Files Created/Modified
- `internal/controller/task_controller.go` - `gateChecksTidepoolSibling` now routes a group-less Task straight to `checkReadinessGates` after the prompt gate, skipping both group rails
- `internal/controller/tidepool_rails.go` - `tidepoolWaveCapCheck`'s `groupN` partition terminal-skips a group-less sibling when `groupID == ""` (defense in depth)
- `internal/controller/tidepool_rails_test.go` - RED-first regressions `TestTidepoolWaveCapCheck_GroupLessMergeMembers_TerminalNeverConsumeCapacity` + `TestGateChecksTidepoolSibling_MergeMember_SkipsGroupRails`, plus the `tournamentMergeMemberSibling` fixture helper
- `internal/controller/tournament_merge.go` - `createTournamentMergeMember`'s doc comment corrected to name the third (previously mis-wired) label consumer
- `.planning/phases/61-tournament-selection-cost-gated-opt-in/deferred-items.md` - logged an out-of-scope, pre-existing `goconst` finding surfaced by `make lint` during Task 2 verification

## Decisions Made
- The primary fix is an early-return inside `gateChecksTidepoolSibling` (the dispatch-admission entry point), placed immediately after the existing `tournamentMergeMemberSiblingPromptGate` call and before `ResolveTidepoolRails` — this matches the plan's "exclude entirely" framing rather than only patching `tidepoolWaveCapCheck`'s internals.
- The defense-in-depth terminal-skip inside `tidepoolWaveCapCheck`'s partition loop fires only when `groupID == ""` (i.e., the CALLING task itself carries no group label) — a real group's fixed-width count at `groupID != ""` is untouched, preserving the documented "all N siblings materialize atomically" invariant.
- No `AggregateCap` raise/clamp anywhere — per the plan's locked posture (D-10 no-clamping doctrine), this fix removes a phantom count rather than relaxing a real cap.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Fixed two self-introduced `modernize`/`prealloc` lint findings in Task 1's own new test code**
- **Found during:** Task 2 (`make lint` re-run as part of GREEN verification)
- **Issue:** Task 1's two new `for i := 0; i < 10; i++` loops triggered `golangci-lint`'s `modernize` (rangeint) finding; converting them to `for i := range 10` then triggered a follow-on `prealloc` finding on the two `objs` slices
- **Fix:** Converted both loops to Go 1.22+ range-over-int form and preallocated both `objs` slices with their known final capacity (11 and 13 respectively)
- **Files modified:** internal/controller/tidepool_rails_test.go
- **Verification:** `go test ./internal/controller/ -run 'TidepoolWaveCap|GateChecksTidepoolSibling_MergeMember' -count=1` still green; `make lint` no longer flags this file
- **Committed in:** `176d3418` (folded into the Task 2 GREEN commit — these are fixups to Task 1's own new code discovered during Task 2's lint verification, not a separate task)

**2. [Rule 3-adjacent / scope-boundary] Logged an out-of-scope, pre-existing `goconst` finding rather than fixing it**
- **Found during:** Task 2 (`make lint` re-run)
- **Issue:** `internal/subagent/anthropic/subagent.go:465` has 6 occurrences of the string literal `"planner"`, over `goconst`'s threshold. This file is untouched by any commit in this plan (last touching commit `de11ef3e`, unrelated to plan 61-17's declared file scope).
- **Fix:** NOT fixed — logged to `deferred-items.md` per the SCOPE BOUNDARY rule (pre-existing findings in unrelated files stay out of scope). `git diff --stat HEAD` confirms zero changes to this file across both of this plan's commits.
- **Files modified:** `.planning/phases/61-tournament-selection-cost-gated-opt-in/deferred-items.md` (documentation only)
- **Verification:** `make lint` after Task 2's fix exits with exactly this ONE finding, isolated to `subagent.go`; this plan's own 4 declared files contribute zero lint findings.
- **Committed in:** `176d3418` (part of the Task 2 commit)

---

**Total deviations:** 2 (1 self-fix of own new code, 1 scope-boundary documentation of pre-existing unrelated debt)
**Impact on plan:** No scope creep — both deviations are either fixups to this plan's own new code or documentation of debt explicitly outside this plan's declared files. The plan's core fix (3 production files) and RED-first regressions land exactly as specified.

## Issues Encountered

- **Worktree base mismatch at startup:** the spawned worktree's HEAD did not match the expected base commit (`e0f5683a640b8dea9080af37b31b604e56947af0`); corrected via the mandated `git reset --hard` to the expected base per the worktree-branch-check protocol before any work began.
- **cwd-drift on the plan's own literal verify commands:** the plan's `<verify>` blocks are authored as `cd /Users/justinsearles/Projects/tide && ...`, which — when run via a single compound Bash call — silently targeted the MAIN repo checkout instead of this worktree (the sandbox's cwd-drift guard caught and blocked the compound form; the equivalent commands were re-run without the `cd`, directly from the worktree root, which is where the Bash tool's cwd already was). This is worth flagging for future plan authoring in worktree-executed sessions: literal `cd <absolute-main-repo-path> &&` in a plan's verify block is a latent worktree hazard.
- **`go build ./...` failed on a pre-existing, gitignored, `go generate`-materialized fixture directory** (`cmd/tide-demo-init/fixture/`, unrelated to any of this plan's files). Resolved by running `make demo-fixture` (the documented, idempotent, local-only materialization step) — not a code change, not part of this plan's scope, but required for the plan's own `go build ./...` acceptance criterion to run at all in a fresh worktree.
- **Full Ginkgo envtest suite (`TestControllers`) fails in this worktree** with `fork/exec /usr/local/kubebuilder/bin/etcd: no such file or directory` — a missing `KUBEBUILDER_ASSETS`/setup-envtest binary, entirely environmental and unrelated to this plan's diff. The plan's own `<verify>` blocks never invoke the full Ginkgo suite (they use `-run` filters matching only the plain Go unit tests this plan added/touches), so this did not block any acceptance criterion; noted here for completeness since it surfaced during an extra, broader verification pass beyond what the plan required.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- 61-VERIFICATION.md gap 1 / truth 10 is closed: a tournament round remains dispatchable across a project's lifetime.
- The remaining 61-VERIFICATION.md gaps (2, 3-6, per the report's own grouping) are explicitly out of this plan's scope and belong to subsequent gap-closure plans (61-18..61-20 per the phase's plan numbering) — this plan's `<threat_model>` and `<verification>` sections scope it to gap 1 only.
- `make lint` has exactly one remaining finding, isolated to `internal/subagent/anthropic/subagent.go` (pre-existing, unrelated, logged to `deferred-items.md`) — a trivial follow-up for a future plan touching that file.

---
*Phase: 61-tournament-selection-cost-gated-opt-in*
*Completed: 2026-08-06*

## Self-Check: PASSED

- FOUND: `.planning/phases/61-tournament-selection-cost-gated-opt-in/61-17-SUMMARY.md`
- FOUND: `c6dc2ffa` (Task 1 RED commit)
- FOUND: `176d3418` (Task 2 GREEN commit)
- FOUND: `08bd6e8e` (this SUMMARY's own metadata commit)
