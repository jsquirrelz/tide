---
phase: 59-generate-and-filter-at-planner-seams
plan: 10
subsystem: dispatch
tags: [go, kubernetes, controller-runtime, tidepool, generate-and-filter, git-artifact-store, salvage]

# Dependency graph
requires:
  - phase: 59
    provides: "59-04 (pkg/git.DeleteBranch + tide-push --delete-branches flag, gated on a successful stage/push), 59-05 (handleTidepoolFilterCompletion/pickFilterWinner/decisions map), 59-07 (round hosting + LabelTidepoolGroup-scoped siblings), 59-08 (D-07/D-08 loop integration wrapping the same handleTidepoolFilterCompletion call site)"
provides:
  - "SalvageRecord/SalvageCandidate + buildSalvageRecord — a documented, versioned, size-bounded, redacted, RAG-ingestable per-round record of ALL N candidates (winner flagged), rendered as Markdown with a fenced structured-JSON block"
  - "artifact_push.go's candidateArtifactProvenMissing + ensureRoundEntries — per-candidate round/<name>/candidate-<i> staging entries reusing each candidate's own already-committed *.md + children/*.json (zero new PVC writes for candidate content)"
  - "stageAndPruneGenerateFilterRound — the round-close orchestration: stages the record via a dedicated Job, and ONLY once that Job is independently observed Succeeded dispatches a SEPARATE prune Job carrying --delete-branches for the siblings-minus-winner set, gated by a durable once-only Condition marker"
affects: []

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Two DEDICATED, sequentially-dispatched tide-push Jobs (stage, then prune) rather than one Job carrying both flags — gives the controller its own independently observable stage-then-prune gate (Get + isJobTerminal/isJobFailed) as defense in depth on top of tide-push's own internal post-push-success sequencing (59-04), and makes 'a stage failure aborts before any prune' directly unit-testable without mocking the tide-push binary"
    - "Round-summary content reuses each candidate's OWN existing envelope dir as its staging source (round/<name>/candidate-<i> keyed by the CANDIDATE's own UID) — zero new PVC writes for N-1 of the record's N candidates; only the round-level summary doc itself (SALVAGE.md, keyed by the REDUCE CR's own UID) is a genuinely new write, mirroring stageEvidencePacket's tolerant best-effort write shape"
    - "Fail-closed round-summary staging: a write that gets past MkdirAll but fails WriteFile would leave an existing-but-empty envelope dir — staging that anyway would hard-fail tide-push's stageEnvelopeArtifacts glob for the WHOLE cumulative push (the round-summary destPrefix isn't the 'task' kind exemption). The orchestration omits the summary entry entirely on any write error rather than risk that (caught via self-review, not the plan's own acceptance criteria)"
    - "job.OwnerReferences = nil before re-stamping a buildPushJob-derived Job with a different owner — controllerutil.SetControllerReference errors on a second, different controller owner; clearing first avoids the same silently-discarded-error class the codebase's own triggerWaveIntegrationJob (`_ = owner.EnsureOwnerRef(...)`) already has"

key-files:
  created:
    - internal/controller/generate_filter_salvage.go
    - internal/controller/generate_filter_salvage_test.go
  modified:
    - internal/controller/artifact_push.go
    - internal/controller/artifact_push_test.go
    - internal/controller/push_helpers.go
    - internal/controller/task_controller.go

key-decisions:
  - "Round-summary destPrefix is round/<round-name> (one entry, keyed by the reduce CR's own UID) and per-candidate destPrefixes are round/<round-name>/candidate-<i> (N entries, each keyed by that candidate's own UID) — both under the SAME round/<round-name>/ tree on the run branch, satisfying D-09's single-structured-document framing while still letting D-10's per-candidate real committed content ride for free"
  - "The salvage record is authored as Markdown (a human-readable table + a fenced, versioned JSON block) rather than raw JSON — satisfies tide-push's existing *.md glob requirement (cmd/tide-push/main.go's stageEnvelopeArtifacts) with ZERO changes to that binary, while the fenced JSON block stays the RAG-ingestable, schema-versioned machine format D-09 requires"
  - "push_helpers.go and task_controller.go added to files touched beyond the plan's declared list (tidepool.go, generate_filter_salvage.go/_test.go) — both Rule 3 scope corrections, documented below"
  - "The orchestration and its helpers (nonWinnerBranches, buildGenerateFilterPushJob, the once-only marker, park/mark helpers) live in generate_filter_salvage.go rather than tidepool.go — that file's own declared plan artifact explicitly says 'provides: salvage record builder + the stage-then-prune orchestration', and tidepool.go's declared inclusion appears to be the plan's own loose framing (mirrors 59-05/59-08's identical imprecision about where the filter completion tail 'lives')"
  - "The salvage+prune hook is scoped ONLY to the generate-and-filter reduce strategy (task_controller.go's handleTidepoolFilterCompletion), not the quorum/judge strategies (tidepool.go's succeedTidepoolQuorum) — D-09..D-12 are FAN-04-specific SC2 requirements, not a general tidepool feature"

patterns-established:
  - "A stage failure (or a prune failure) is tolerated, not fatal to the round's own success — the winner's product has already been carried by the time this orchestration runs; salvage/prune degradation is surfaced via a K8s Event, never blocks or fails the reduce CR"

requirements-completed: [FAN-04]

# Metrics
duration: ~75min
completed: 2026-08-02
---

# Phase 59 Plan 10: Runner-Up Salvage + Non-Winner Branch Prune Summary

**At generate-and-filter round close, a documented/versioned/RAG-ready Markdown record of all N candidates (winner flagged) stages via a dedicated tide-push Job, and only once that Job is independently observed Succeeded does a second dedicated Job prune every non-winner's `tide/wt-<uid>` branch — gated by a durable once-only Condition so a reconcile storm never re-stages or re-prunes.**

## Performance

- **Duration:** ~75 min
- **Completed:** 2026-08-02
- **Tasks:** 2
- **Files modified:** 6 (2 created, 4 modified)

## Accomplishments

- `SalvageRecord`/`SalvageCandidate` (`generate_filter_salvage.go`): a self-describing, versioned (`apiVersion`/`kind`) record listing every round candidate — sibling index, `tide/wt-<uid>` branch ref, its filter-verifier `GateDecision` (verdict/summary/findings), its emitted `ChildCRDSpec`s, and its `filterCandidateScore` pick score — winner flagged, sorted deterministically by index. Findings/ChildCRDs/free-text fields are size-bounded (`salvageMaxFindingsPerCandidate=20`, `salvageMaxChildCRDsPerCandidate=50`, `salvageMaxTextLen=2000`) and redacted-before-truncated via the existing `internal/harness/redact.String` chokepoint.
- `renderMarkdown`/`stageSalvageRecordMarkdown`: the record renders as a human-readable table plus a fenced, versioned JSON block, written to the shared PVC at `envelopes/<reduceUID>/SALVAGE.md` — the SAME `envelopes/<uid>/*.md` convention `tide-push`'s existing `--stage-envelopes` glob already copies, so zero changes were needed to that binary.
- `artifact_push.go`'s `candidateArtifactProvenMissing` + `ensureRoundEntries`: mirrors the existing `taskFindingsProvenMissing`/`ensureTaskEntries` fail-closed doctrine — every candidate's own ALREADY-COMMITTED envelope dir (real `*.md` + `children/*.json`) is staged under `round/<name>/candidate-<i>` for free (D-10's "marginal cost near zero"); a candidate whose dir is PROVABLY empty is excluded (staging it would hard-fail the whole cumulative push), while an unobservable dir (no PVC mount, e.g. envtest) fails OPEN, same posture as the existing WR-05 guard.
- `stageAndPruneGenerateFilterRound`: the round-close state machine, wired into `handleTidepoolFilterCompletion`'s carry-resolved branch right before `finalizeTidepoolQuorumSucceeded`. Dispatches a dedicated `tide-push-genfilter-stage-<reduceUID>` Job carrying `--stage-envelopes` (the round summary + every candidate entry); only once that Job is independently observed `Succeeded` does it compute `nonWinnerBranches` (siblings minus the winner, never a broader scan) and dispatch a SEPARATE `tide-push-genfilter-prune-<reduceUID>` Job carrying `--delete-branches`. A stage Failure aborts before any prune Job is ever created (T-59-10-01) — surfaced via a K8s Event, but the reduce CR still finalizes since the winner's own product already carried. Gated by a package-local `GenerateFilterSalvagePruned` Condition so a re-reconcile after completion creates zero further Jobs.
- `push_helpers.go` gained `PushOptions.DeleteBranches` + the `--delete-branches` conditional arg in `buildPushJob` — the controller-side wiring 59-04's own SUMMARY explicitly handed off to this plan.

## Task Commits

Each task was committed atomically:

1. **Task 1: Salvage record builder + round-candidate staging entries** - `7d41033e` (feat)
2. **Task 2: Stage-then-prune orchestration at round close** - `c9ce4b8f` (feat)

## Files Created/Modified

- `internal/controller/generate_filter_salvage.go` (new) - `SalvageRecord`/`SalvageCandidate`/`buildSalvageRecord`/`renderMarkdown`/`stageSalvageRecordMarkdown`/`candidateRecoverabilityMap`/`roundRung` (Task 1) + `stageAndPruneGenerateFilterRound`/`nonWinnerBranches`/`buildGenerateFilterPushJob`/`collectCandidateChildCRDs`/the once-only marker + park/mark helpers (Task 2)
- `internal/controller/generate_filter_salvage_test.go` (new) - `TestGenerateFilterSalvage_*` (record builder: all-N-recorded/winner-flagged, fail-closed missing-decision default, size-bounding) + `TestSalvageStageThenPrune_*` (prune-set exclusion/scoping, stage-first dispatch, summary-write-failure omission, stage-failure abort, stage-succeeded prune dispatch, prune-succeeded completion, once-only re-reconcile no-op)
- `internal/controller/artifact_push.go` - `candidateArtifactProvenMissing` + `ensureRoundEntries`
- `internal/controller/artifact_push_test.go` - `TestEnsureRoundEntries_DestPrefixShape`, `TestEnsureRoundEntries_UnrecoverableExcluded_UnobservableIncluded`
- `internal/controller/push_helpers.go` - `PushOptions.DeleteBranches` field + conditional `--delete-branches` arg in `buildPushJob`
- `internal/controller/task_controller.go` - one call-site insertion in `handleTidepoolFilterCompletion`'s carry-resolved `default:` branch

## Decisions Made

See `key-decisions` in frontmatter for full rationale. Summary:
- Two dedicated, sequential Jobs (stage, then prune) rather than one Job carrying both `--stage-envelopes` and `--delete-branches` — gives the controller its own independently-observable gate as defense-in-depth atop tide-push's own internal ordering, and makes the "stage failure aborts before prune" acceptance criterion directly unit-testable.
- The round-summary Markdown doc and the per-candidate entries share the SAME `round/<round-name>/` tree but different sub-paths and different source UIDs — the summary is a genuinely new PVC write (best-effort, mirrors `stageEvidencePacket`); the candidate entries are free re-references to already-existing content.
- Salvage/prune scoped exclusively to the `filter` reduce strategy — quorum/judge reduce CRs are untouched.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] `internal/controller/push_helpers.go` added to files touched**
- **Found during:** Task 2
- **Issue:** The plan's action text says "invoke tide-push --delete-branches" via "the artifact-push trigger", but `PushOptions` (the sole Job-args builder `buildPushJob` reads) had no `DeleteBranches` field — 59-04's own SUMMARY "Next Phase Readiness" section explicitly names this exact wiring gap as 59-10's to close ("59-10 owns computing the non-winner branch set and the controller-side stage-before-prune sequencing enforcement").
- **Fix:** Added `PushOptions.DeleteBranches []string` + a conditional `--delete-branches=<CSV>` arg in `buildPushJob`, mirroring the existing `IntegrateTaskBranches`/`StageEnvelopes` conditional-arg pattern in the same function.
- **Files modified:** internal/controller/push_helpers.go
- **Verification:** `go build`/`go vet` clean; `TestSalvageStageThenPrune_StageSucceeded_DispatchesPruneJob` asserts the rendered arg string.
- **Committed in:** `c9ce4b8f` (Task 2)

**2. [Rule 3 - Blocking] `internal/controller/task_controller.go` added to files touched**
- **Found during:** Task 2
- **Issue:** The plan's declared file list names `tidepool.go` for the wiring call site ("In tidepool.go's filter completion tail (after ensureRungWinnerCarried), add the salvage+prune hook"), but `handleTidepoolFilterCompletion` (the actual filter completion tail, where `ensureRungWinnerCarried` is called) lives in `task_controller.go`, not `tidepool.go` — the SAME scope gap 59-05's and 59-08's own SUMMARYs independently documented and corrected via Rule 3.
- **Fix:** One minimal, surgical insertion in `handleTidepoolFilterCompletion`'s carry-resolved `default:` branch, right before the existing `finalizeTidepoolQuorumSucceeded` call — calls `stageAndPruneGenerateFilterRound` and defers finalization until it returns `proceed=true`.
- **Files modified:** internal/controller/task_controller.go
- **Verification:** `git diff` on the file shows exactly one ~13-line insertion; the full `TestHandleTidepoolFilterCompletion_*`/`TestGenerateFilterZeroClear_*` suite (pre-existing, unrelated to this plan) remains green, proving no other behavior in that function shifted.
- **Committed in:** `c9ce4b8f` (Task 2)

**3. [Rule 1 - Bug, self-review] Round-summary staging entry omitted on write failure**
- **Found during:** self-review before finalizing Task 2 (not surfaced by the plan's own acceptance criteria)
- **Issue:** The initial implementation always emitted the round-summary staging entry regardless of whether `stageSalvageRecordMarkdown`'s write actually succeeded. A write that got past `MkdirAll` but failed `WriteFile` (e.g. disk full) would leave `envelopes/<reduceUID>/` existing but EMPTY — staging that entry (`round/<name>`, not the `task` kind exemption) would hard-fail `tide-push`'s `stageEnvelopeArtifacts` glob for the WHOLE cumulative push, poisoning the per-candidate entries and any other in-flight artifact staging riding the same Job.
- **Fix:** The round-summary entry is now included ONLY when the write genuinely succeeds; a write failure is logged non-fatally and the stage Job still dispatches with just the per-candidate entries (which are independently gated by their own `candidateArtifactProvenMissing` fail-closed check).
- **Files modified:** internal/controller/generate_filter_salvage.go
- **Verification:** New regression test `TestSalvageStageThenPrune_SummaryWriteFailure_OmitsSummaryEntry_KeepsCandidates` (workspacesRoot left at its unwritable default) asserts the summary entry is absent while the candidate entry is present.
- **Committed in:** `c9ce4b8f` (Task 2)

---

**Total deviations:** 3 auto-fixed (2 blocking scope corrections, 1 bug found via self-review)
**Impact on plan:** All three were necessary to land the plan's own stated behavior correctly and safely. No scope creep beyond the described wiring points and the fail-closed correction.

## Issues Encountered

- Writing both tasks' logic into `generate_filter_salvage.go` in one pass (for design coherence) initially produced a single non-atomic diff spanning both tasks. Split into two clean, independently-verified commits by temporarily reverting `task_controller.go`/`push_helpers.go` to their pre-Task-2 state and trimming `generate_filter_salvage.go`/`_test.go` to their Task-1-only content, confirming `go build`/`go vet`/the Task 1 test subset were all green in isolation, committing, then restoring the full Task 2 content and re-verifying before the second commit. Not a deviation — a commit-granularity technique, mirroring 59-05's own documented "split the diff at the hunk level and confirm Task 1 compiles/tests in isolation" precedent.
- The Layer A envtest Ginkgo suite (`TestControllers`) cannot run in this sandbox (`/usr/local/kubebuilder/bin/etcd` absent, no `setup-envtest`) — a pre-existing environmental limitation unrelated to this diff, confirmed by running the SAME `-run` filters the plan's own `<verify>` blocks specify (which structurally exclude the Ginkgo entry point) plus a broader non-Ginkgo `-run` sweep of the whole package, all green.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- FAN-04's D-09/D-10/D-11 (runner-up salvage + non-winner branch prune) are complete: every generate-and-filter round now leaves a durable, RAG-ready record of all N candidates on the run branch, and non-winner `tide/wt-<uid>` branches no longer accumulate as litter.
- D-12 (surfacing = existing artifacts API only) required zero new code — the salvage record rides the SAME gitfetch-backed artifacts API + dashboard artifact browsing every other staged envelope already uses.
- Live billable proof of this path (both the config-declared leg and the planner-emitted leg per D-18) is a later plan's concern per the phase's roadmap split between mechanism plans and live-proof plans (mirrors 59-07's own "Known gap" framing for its own placeholder content) — not built or claimed here.
- No blockers.

---
*Phase: 59-generate-and-filter-at-planner-seams*
*Completed: 2026-08-02*

## Self-Check: PASSED

- FOUND: internal/controller/generate_filter_salvage.go
- FOUND: internal/controller/generate_filter_salvage_test.go
- FOUND: internal/controller/artifact_push.go
- FOUND: internal/controller/artifact_push_test.go
- FOUND: internal/controller/push_helpers.go
- FOUND: internal/controller/task_controller.go
- FOUND: .planning/phases/59-generate-and-filter-at-planner-seams/59-10-SUMMARY.md
- FOUND commit: `7d41033e` (Task 1)
- FOUND commit: `c9ce4b8f` (Task 2)
