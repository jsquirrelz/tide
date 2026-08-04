---
phase: 61-tournament-selection-cost-gated-opt-in
plan: 06
subsystem: infra
tags: [go, controller-runtime, text-template, tournament, generate-filter, salvage-record]

# Dependency graph
requires:
  - phase: 61-04
    provides: tournament merge-stage dispatch (ensureTournamentMerge, system_merge.tmpl)
  - phase: 61-05
    provides: triggerTournamentRound + D-12 mutual-exclusion wiring at all four planner seams
provides:
  - "SalvageRecord/SalvageCandidate grown with tournament bracket scores, D-03 tie-break keys (BlockerCount), and D-07 merge provenance (MergeProvenance/MergeGraftSource)"
  - "stageAndPruneTournamentRound: the tournament-shape stage-then-prune round-close orchestration, wired into ensureTournamentMerge's carryDone branch so it actually fires on the real dispatch path"
  - "{phase,milestone,project}_planner.tmpl gain a dark-guarded {{if .TournamentN}} emission directive with an explicit D-12 mutual-exclusion note"
affects: [61-07, 61-08]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Tournament-shape sibling functions mirror their generate-filter precedent exactly (stageAndPruneTournamentRound / stageAndPruneGenerateFilterRound) rather than parameterizing one function for both round kinds — matches the codebase's established per-shape-dedicated-helper idiom (parkTournamentReducePending / parkTidepoolFilterPending, etc.)"
    - "Prune-ALL vs prune-minus-one: nonWinnerBranches(siblings, nil) reused unmodified to compute 'every sibling's branch' by passing a nil winner (no UID ever matches nil) — the tournament shape's surviving artifact lives on a Task entirely outside the siblings slice (the merge member), so 'non-winner' among siblings is simply 'all of them'"

key-files:
  created: []
  modified:
    - internal/controller/generate_filter_salvage.go
    - internal/controller/generate_filter_salvage_test.go
    - internal/controller/tournament.go
    - internal/controller/tournament_merge.go
    - internal/controller/tournament_merge_test.go
    - internal/subagent/common/prompt_templates.go
    - internal/subagent/common/templates/phase_planner.tmpl
    - internal/subagent/common/templates/milestone_planner.tmpl
    - internal/subagent/common/templates/project_planner.tmpl

key-decisions:
  - "Wired stageAndPruneTournamentRound into ensureTournamentMerge's carryDone branch (tournament.go/tournament_merge.go), even though those two files were not listed in the plan's files_modified frontmatter — without this wiring the new staging/pruning logic would be dead code, never exercised by a real tournament round, contradicting the plan's own must_haves truths"
  - "BlockerCount (not a full TieBreakKeys struct) is the only new SalvageCandidate field — Score and Index (D-03 keys 1 and 4) already existed; the raw findings count (key 3) is captured implicitly since BlockerCount/Score are computed from the same pre-truncation GateDecision the ranker used"
  - "Ratchets/goldens for {phase,milestone,project}_planner.txt were verified (not blindly re-written) to need zero byte-count change — the dark guard (TournamentN unset, the ratchet test's own fixture) renders exactly zero bytes, proving D-15's byte-identical-when-closed invariant empirically rather than assuming it"

requirements-completed: [FAN-05]

duration: ~55min
completed: 2026-08-04
---

# Phase 61 Plan 06: Tournament Round Record + Planner Emission Directive Summary

**A tournament round now stages a single RAG-ready salvage record (all N candidates + bracket scores + D-03 tie-break keys + D-07 merge provenance), prunes every bracket candidate's branch only after a confirmed stage, and can be planner-requested at three seams via a dark-guarded `{{if .TournamentN}}` directive with an explicit D-12 mutual-exclusion note.**

## Performance

- **Duration:** ~55 min
- **Completed:** 2026-08-04
- **Tasks:** 3
- **Files modified:** 9 (0 created)

## Accomplishments

- `SalvageRecord`/`SalvageCandidate` grew tournament-specific fields (`MergeProvenance`, `MergeGraftSource`, `BlockerCount`) purely additively — every existing generate-and-filter test/behavior is byte-for-byte unchanged (mergeProvenance==nil branch)
- `stageAndPruneTournamentRound` — the tournament-shape sibling of `stageAndPruneGenerateFilterRound` — stages the full round record then prunes ALL bracket candidate branches (never siblings-minus-one, since the surviving artifact is the separate merge member's own branch), preserving the T-59-10-01 "never prune before a confirmed stage" invariant
- Wired the new orchestration into `ensureTournamentMerge`'s `carryDone` branch so a real tournament round actually stages + prunes before finalizing `Succeeded` — closes the "wired but never ran the shipped path" gap this project has repeatedly hit
- `{phase,milestone,project}_planner.tmpl` gained the tournament emission directive (dark when `TournamentN` unset, per D-15); `plan_planner.tmpl` correctly left untouched (Task-seam tournament is out of scope, D-09)

## Task Commits

1. **Task 1: Salvage record additive fields + tournament record builder (redacted)** - `1c7f0171` (feat)
2. **Task 2: Tournament staging + prune-after-stage + salvage envtest** - `52c28872` (feat)
3. **Task 3: Planner emission directive ({phase,milestone,project}_planner.tmpl) + ratchet co-bump** - `880b86db` (feat)

_Note: Task 2's commit also includes the necessary wiring into `tournament.go`/`tournament_merge.go` (see Deviations)._

## Files Created/Modified

- `internal/controller/generate_filter_salvage.go` - `SalvageRecord.MergeProvenance` + `MergeGraftSource`/`MergeProvenance` types, `SalvageCandidate.BlockerCount`, `buildSalvageRecord`'s tournament branch, `buildTournamentMergeProvenance`, `stageAndPruneTournamentRound` + its dedicated once-only-marker/park/job-name helpers
- `internal/controller/generate_filter_salvage_test.go` - pure-function tests for the tournament branch of `buildSalvageRecord`/`buildTournamentMergeProvenance` (incl. a redaction proof) + envtest state-machine coverage for `stageAndPruneTournamentRound` (record completeness, prune-all-including-winner, stage-failure-aborts-prune, once-only-marker)
- `internal/controller/tournament.go` - `dispatchTournamentReduce` now threads the full N-candidate `siblings` slice into `ensureTournamentMerge`
- `internal/controller/tournament_merge.go` - `ensureTournamentMerge` signature grows a `siblings` param; its `carryDone` branch now calls `stageAndPruneTournamentRound` before finalizing
- `internal/controller/tournament_merge_test.go` - 6 existing call sites updated for the new `siblings` parameter (no behavioral test changes needed — none of the existing tests reach the `carryDone` branch)
- `internal/subagent/common/prompt_templates.go` - `PromptTemplateVersion` bumped v12 → v13
- `internal/subagent/common/templates/{phase,milestone,project}_planner.tmpl` - dark-guarded `{{if .TournamentN}}` emission directive with an explicit D-12 mutual-exclusion sentence

## Decisions Made

- **BlockerCount is the sole new tie-break field.** Score (D-03 key 1) and Index (key 4) were already present on `SalvageCandidate`; the pre-truncation findings count (key 3) is implicit in BlockerCount/Score's shared source `GateDecision`. Avoided a redundant `TieBreakKeys` struct per the plan's own "avoid redundant fields" guidance.
- **Prune scope for tournament = ALL bracket candidates, including the bracket winner.** Reused `nonWinnerBranches(siblings, nil)` unmodified — passing a nil "winner" makes every sibling's branch eligible for deletion, which is exactly correct here since the real surviving artifact (the merge member) is a Task outside the `siblings` slice entirely.
- **Ratchets verified, not blindly rewritten.** Ran `TestByteRatchet_{Phase,Milestone,Project}Planner` and `TestGoldenRender_*` after the template edit; all passed unchanged (0-byte delta), empirically confirming the `{{if .TournamentN}}` guard renders nothing when `TournamentN` is unset — the same D-15 invariant the existing `GenerateFilterN` guard already relies on.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 2 - Missing Critical Functionality] Wired `stageAndPruneTournamentRound` into the real dispatch path**
- **Found during:** Task 2
- **Issue:** The plan's `files_modified` frontmatter lists only `generate_filter_salvage.go`/`generate_filter_salvage_test.go` for Task 2, but Task 2's own action text and the plan's `must_haves.truths` ("A tournament round stages ONE RAG-ready salvage record... Non-winner branches... are pruned only AFTER a confirmed stage") describe a runtime behavior, not just a capability. Without wiring the new function into `ensureTournamentMerge`'s `carryDone` branch, it would be dead code — never exercised by a real tournament round, reproducing exactly the "wired but never ran the shipped path" defect class this project has hit repeatedly (Phase 22 stale embed, Phase 51 nil-verdict relay, Phase 52 DEFECT-B/C, Phase 56 D-13, Phase 57's six-defect cascade) and that 61-07's kind test (dependent on this plan) explicitly expects to observe ("the salvage record stages bracket scores + merge provenance").
- **Fix:** `ensureTournamentMerge`'s `carryDone` branch now calls `stageAndPruneTournamentRound` before `finalizeTidepoolQuorumSucceeded`, mirroring `handleTidepoolFilterCompletion`'s identical proceed/gateResult call shape. `dispatchTournamentReduce`/`ensureTournamentMerge` thread the full `siblings` slice through (needed for D-10's "all N" record requirement).
- **Files modified:** `internal/controller/tournament.go`, `internal/controller/tournament_merge.go`, `internal/controller/tournament_merge_test.go` (6 call sites updated for the new signature; no assertion changes needed since none of the existing tests reach the `carryDone` branch)
- **Verification:** `go build ./internal/controller/...` clean; `go test ./internal/controller/... -run 'TestSalvage|TestStageAndPrune|TestTournamentSalvage|TestEnsureTournamentMerge|TestTournament'` green; full non-Ginkgo `go test ./internal/controller/...` (`-skip TestControllers`) green
- **Committed in:** `52c28872` (Task 2 commit)

---

**Total deviations:** 1 auto-fixed (Rule 2 - missing critical functionality)
**Impact on plan:** Necessary for the plan's own must_haves truths to actually hold at runtime; no scope creep beyond what Task 2's action text already described as intended behavior.

## Issues Encountered

- `go test ./internal/controller/...` (the full package, including the Ginkgo `TestControllers` envtest suite) fails in this sandbox with `fork/exec /usr/local/kubebuilder/bin/etcd: no such file or directory` — the envtest binaries are not installed in this worktree's environment. Confirmed pre-existing/environmental (not caused by this plan's diff): `/usr/local/kubebuilder/bin/` does not exist on this host at all, and none of the 5 files this plan touches are envtest-suite files. All plain `go test` (non-Ginkgo) targets, including every new test this plan added, pass cleanly.
- `go build ./...` fails on the unrelated `cmd/tide-demo-init` package (`pattern all:fixture: no matching files found` — its `fixture/` directory is a build-time-generated, git-untracked artifact absent in this worktree). Confirmed pre-existing/environmental and untouched by this plan's diff (zero files under `cmd/tide-demo-init/` modified). `go build ./internal/... ./pkg/... ./api/... ./cmd/manager/...` (everything this plan's diff can affect) is clean.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- 61-07 (kind fixture + cheap-tier mechanics proof) can now exercise the FULL tournament round end-to-end, including the salvage-stage + bracket-branch-prune leg this plan wires in — its own acceptance criteria ("the salvage record stages bracket scores + merge provenance") depend directly on this plan's wiring.
- 61-08 (live billable proof) inherits the same wiring; no further controller changes are anticipated for the D-07/D-08/D-10 salvage-record truths.
- No blockers. The pre-existing sandbox limitations noted above (missing envtest binaries, missing demo-init fixture) are environmental and orthogonal to this plan; they do not block 61-07's kind-cluster-based proof (which runs in a real kind environment, not this sandbox).

---
*Phase: 61-tournament-selection-cost-gated-opt-in*
*Completed: 2026-08-04*

## Self-Check: PASSED

All 9 modified source files + this SUMMARY.md confirmed present on disk; all 4 commit hashes (`1c7f0171`, `52c28872`, `880b86db`, `571bbdfa`) confirmed present in `git log --oneline --all`.
