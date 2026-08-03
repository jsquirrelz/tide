---
phase: 60-executor-rung-migration
plan: 06
subsystem: testing
tags: [kind, fixture, tidepool, shadow-pair, system-loop, mig-05, executor-rung]

# Dependency graph
requires:
  - phase: 60-executor-rung-migration
    provides: "60-01 CRD Rung enum widen + buildEnvelopeIn/ensureRungWinnerCarried fixes; 60-04 executor role; 60-05 executor floor evaluator + evidence pre-step"
provides:
  - "test/integration/kind/testdata/shadow-pair-task-rung/ fixture (7 files): N=2 tidepool Task with rung:task, quorum reduce, a real gate-driven coding task, and SystemCandidate/SystemExperiment targeting Levels.task"
  - "Live-observed proof (zero billable spend) that the rung=task dispatch/reduce/carry/floor-eval seam works end-to-end on a real kind cluster"
affects: ["60-07 (billable floor lap, consumes this fixture directly)"]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Task-rung tidepool fixtures set spec.verification.gateCommand but deliberately leave spec.verification.phase unset, so the SystemExperiment floor evaluator can read the gate command while the ordinary Task-loop verifier dispatch (which additionally requires Phase==Locked) stays inert"
    - "Zero-spend kind mechanics laps repoint BOTH the tidepool siblings' images AND the chart's images.tideLanggraphVerifier.repository at the kind-loaded stub-subagent image, mirroring generate_filter_ceiling_test.go's own established precedent"

key-files:
  created:
    - test/integration/kind/testdata/shadow-pair-task-rung/project.yaml
    - test/integration/kind/testdata/shadow-pair-task-rung/per-namespace-resources.yaml
    - test/integration/kind/testdata/shadow-pair-task-rung/README.md
    - test/integration/kind/testdata/shadow-pair-task-rung/system-candidate.yaml
    - test/integration/kind/testdata/shadow-pair-task-rung/system-experiment.yaml
    - test/integration/kind/testdata/shadow-pair-task-rung/tidepool-task.yaml
    - test/integration/kind/testdata/shadow-pair-task-rung/fixture-prompt.md
    - .planning/phases/60-executor-rung-migration/60-06-mechanics-lap/RESULT.md
  modified: []

key-decisions:
  - "Ran the mechanics lap at literal $0 (stub image for both tidepool siblings AND the SystemExperiment evaluator), narrower than the plan's own permitted cheap-tier/stub range, per this worktree's explicit no-real-API-key constraint"
  - "Verification.Phase left unset on tidepool-task.yaml so the ordinary Task-loop verifier dispatch (hasVerificationContract requires Phase==Locked) never fires for the tidepool siblings, while deriveShadowFloorContext (no Phase check) still resolves the fixture's gate command"
  - "Fixed a real apply-order bug inherited from the plan-rung fixture's README (per-namespace-resources.yaml sequenced before project.yaml creates the namespace) — found live, fixed at the root, documented in RESULT.md"

requirements-completed: [MIG-05]

# Metrics
duration: 51min
completed: 2026-08-03
---

# Phase 60 Plan 06: Task-Rung Shadow-Pair Fixture + Zero-Spend Mechanics Lap Summary

**Authored the task-rung shadow-pair kind fixture (a real gate-driven coding task, not a decomposition prompt) and proved the full rung dispatch -> quorum reduce -> winner-carry -> executor floor evaluation seam live on a fresh kind cluster at zero billable spend, catching and fixing a real apply-order bug along the way.**

## Performance

- **Duration:** ~51 min (fixture authoring ~11 min; image build + cluster lap ~40 min)
- **Completed:** 2026-08-03
- **Tasks:** 2/2 completed
- **Files modified:** 13 (7 fixture files + README fix + RESULT.md + 5 evidence YAMLs)

## Accomplishments

- Authored `test/integration/kind/testdata/shadow-pair-task-rung/` — the fifth and final rung fixture in the
  Phase 57/57.1/60 shadow-pair ladder, mirroring `shadow-pair-plan-rung/`'s proven 7-file shape but with a
  REAL small coding task (add a `Farewell` function + `TestFarewell`, TDD-ordered) and a real
  `go build && go test` gate command, so all four floor dimensions (tool-loop, commit-protocol,
  diff-correctness, tool-error recovery) produce genuine signal (D-18).
- Ran a full live kind lap (fresh cluster, HEAD-built images, real CRDs/chart install, real fixture apply)
  and directly observed, with kubectl/git evidence (not assumption): both tidepool siblings dispatched as
  ordinary executors (Pattern 1 holds), the quorum reduce converged `TidepoolQuorumApproved` without ever
  hitting `WinnerCarriedNothing` (Pattern 2 holds), neither sibling's branch reached
  `--integrate-task-branches` (Pattern 3/D-03 holds), and the SystemExperiment correctly selected the
  executor floor template and threaded the real gate command + sibling UIDs onto a live evaluator Job,
  producing an `APPROVED` floor verdict.
- Zero billable spend end-to-end: both tidepool siblings and the floor evaluator ran the kind-loaded stub
  image, per this worktree's explicit constraint (narrower than the plan's own cheap-tier/stub allowance).

## Task Commits

1. **Task 1: Author the shadow-pair-task-rung fixture** - `6391e164` (test)
2. **Task 2: Cheap-tier/stub mechanics lap on a fresh kind cluster** - `0c3c48de` (test)

**Plan metadata:** (this commit)

## Files Created/Modified

- `test/integration/kind/testdata/shadow-pair-task-rung/project.yaml` - Namespace + PVC + provider Secret + Project (Levels.task.image pin) + hand-authored Milestone/Phase/Plan
- `test/integration/kind/testdata/shadow-pair-task-rung/per-namespace-resources.yaml` - tide-subagent/tide-push/tide-reporter SAs+RBAC for this fixture's namespace
- `test/integration/kind/testdata/shadow-pair-task-rung/tidepool-task.yaml` - N=2 tidepool Task, rung:task, quorum reduce, real verification.gateCommand (Phase deliberately unset)
- `test/integration/kind/testdata/shadow-pair-task-rung/system-candidate.yaml` - SystemCandidate targeting `{level: task, field: image}` directly (no level-offset)
- `test/integration/kind/testdata/shadow-pair-task-rung/system-experiment.yaml` - SystemExperiment with `shadowPair.rung: task`
- `test/integration/kind/testdata/shadow-pair-task-rung/fixture-prompt.md` - Real TDD-ordered coding task both siblings execute
- `test/integration/kind/testdata/shadow-pair-task-rung/README.md` - Apply-order + step-9 assertions (corrected in Task 2 — see deviations)
- `.planning/phases/60-executor-rung-migration/60-06-mechanics-lap/RESULT.md` - Full live-lap evidence and must-have checklist
- `.planning/phases/60-executor-rung-migration/60-06-mechanics-lap/evidence/*.yaml` - Captured kubectl object snapshots (reduce Task, both siblings, final SystemExperiment)

## Decisions Made

- **Zero-spend, not cheap-tier-real-spend.** The plan's own text permits "cheap-tier/stub" (either a small
  real API spend or a fully stubbed run); this worktree's environment constraints required literal $0, so
  both tidepool siblings AND the SystemExperiment's floor evaluator ran the kind-loaded stub-subagent image
  (chart's `images.tideLanggraphVerifier.repository` repointed at the stub, mirroring
  `generate_filter_ceiling_test.go`'s own established zero-spend precedent). This proves every
  CONTROLLER-side mechanic (dispatch selection, env-var threading, reduce/carry, branch exclusion) but does
  NOT exercise the real `executor_evidence.py` pod-side diff-reading pre-step's live behavior — that is
  explicitly the plan's own deferred scope for 60-07's billable floor lap. Documented as a scope note in
  RESULT.md, not silently glossed over.
- **`spec.verification.phase` left unset in `tidepool-task.yaml`.** `hasVerificationContract`
  (`task_controller.go`) gates the ordinary Task-loop's OWN independent verifier dispatch on
  `GateCommand != "" && Phase == "Locked"`. Setting `Phase: "Locked"` would have made each tidepool sibling
  ALSO spawn a real Task-loop verifier Job on executor exit-0 — a second, unrelated verification mechanism
  this fixture does not want. `deriveShadowFloorContext` (the SystemExperiment's own gate-command resolver)
  has no such Phase check, so leaving it unset gets the floor evaluator its gate command for free while
  keeping the Task-loop's own verifier dispatch inert.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Fixed fixture README apply-order bug (per-namespace-resources.yaml before project.yaml)**
- **Found during:** Task 2, live fixture apply
- **Issue:** `README.md`'s apply-order (copied from `shadow-pair-plan-rung/README.md`'s identical sequencing) put step 2 (`per-namespace-resources.yaml`, targeting `tide-shadow-pair-task-rung`) BEFORE step 3 (`project.yaml`, which creates that Namespace). Applying live reproduced `NotFound: namespaces "tide-shadow-pair-task-rung" not found` for every object in step 2.
- **Fix:** Swapped the step 2/3 content so `project.yaml` (namespace-creating) applies first, `per-namespace-resources.yaml` second. The plan-rung fixture's own README carries the identical latent bug, undetected there because its own prior laps always ran against an already-existing shared namespace context from a previous run.
- **Files modified:** `test/integration/kind/testdata/shadow-pair-task-rung/README.md`
- **Verification:** Re-applied in the corrected order live; both objects created successfully, full lap completed.
- **Committed in:** `0c3c48de` (part of Task 2 commit)

### Observed operational artifacts (not fixed — out of scope per threat model, zero cost)

- **Rogue planner Jobs fired at BOTH the project level AND the plan level** (not just the plan level the plan-rung fixture's own threat model anticipated — T-60-06-03's `accept` disposition covers this class generally). Both ran the stub image (chart default), so zero cost either way; the rogue plan-level dispatch's own materialized child Task's wave-push Job hit `BackoffLimitExceeded` (likely a push-lease race with the concurrent project-level boundary push) and was garbage-collected without propagating an error to the Plan. Documented in RESULT.md; did not affect this fixture's own tidepool mechanics.

## Self-Check: PASSED

- `test -f test/integration/kind/testdata/shadow-pair-task-rung/tidepool-task.yaml` -> FOUND
- `test -f test/integration/kind/testdata/shadow-pair-task-rung/README.md` -> FOUND
- `test -f test/integration/kind/testdata/shadow-pair-task-rung/fixture-prompt.md` -> FOUND
- `test -f .planning/phases/60-executor-rung-migration/60-06-mechanics-lap/RESULT.md` -> FOUND
- `git log --oneline --all | grep -q 6391e164` -> FOUND
- `git log --oneline --all | grep -q 0c3c48de` -> FOUND
