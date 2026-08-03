---
phase: 59-generate-and-filter-at-planner-seams
reviewed: 2026-08-03T01:28:47Z
depth: standard
files_reviewed: 30
files_reviewed_list:
  - api/v1alpha3/task_types.go
  - api/v1alpha3/plan_types.go
  - api/v1alpha3/phase_types.go
  - api/v1alpha3/milestone_types.go
  - api/v1alpha3/project_types.go
  - api/v1alpha3/zz_generated.deepcopy.go
  - internal/controller/tidepool.go
  - internal/controller/generate_filter_salvage.go
  - internal/controller/hosting_chain.go
  - internal/controller/tidepool_rails.go
  - internal/controller/task_controller.go
  - internal/controller/phase_controller.go
  - internal/controller/plan_controller.go
  - internal/controller/milestone_controller.go
  - internal/controller/project_controller.go
  - internal/controller/artifact_push.go
  - internal/controller/push_helpers.go
  - internal/controller/reporter_jobspec.go
  - internal/controller/level_verify.go
  - internal/controller/dispatch_helpers.go
  - internal/owner/label.go
  - internal/reporter/materialize.go
  - internal/dispatch/podjob/jobspec.go
  - internal/subagent/common/prompt_templates.go
  - internal/subagent/common/templates/system_filter.tmpl
  - pkg/dispatch/envelope.go
  - pkg/dispatch/generate_filter_defaults.go
  - pkg/git/branch_delete.go
  - cmd/tide-push/main.go
  - cmd/tide-reporter/main.go
  - cmd/manager/main.go
  - charts/tide/values.yaml
  - charts/tide/templates/deployment.yaml
findings:
  critical: 0
  warning: 7
  info: 3
  total: 10
status: issues_found
---

# Phase 59: Code Review Report

**Reviewed:** 2026-08-03T01:28:47Z
**Depth:** standard
**Files Reviewed:** 30 (source-substantive subset of the 79-file scope; generated CRD YAMLs, test files, and CI YAML checked for drift only)
**Status:** issues_found

## Summary

Phase 59 (FAN-04, generate-and-filter at planner seams) adds a `filter` tidepool reduce strategy, a hosting-chain synthesizer for phase/milestone/project-rung rounds, chart config + planner-emitted trigger legs, an all-N salvage record + non-winner branch prune, whole-round 2N reservation rails, and two gap fixes (hard-fail escalation; an in-namespace prompt-writer Job gating sibling creation).

The fail-closed invariants the phase most needed to get right are, on the whole, genuinely well-handled: no path resolves a missing/unreadable/unparseable verdict to a win (`collectFilterDecisions` → BLOCKED default; `pickFilterWinner` skips BLOCKED and unlanded); the zero-clear and hard-fail rounds both route through a real seam `onExhaustion` terminal AND stamp the reduce CR Failed (never park without a terminal); the once-only settlement marker (`TidepoolWinnerSettledUID`) guards budget roll-up and metrics against requeue re-entry; the salvage stage is independently observed Succeeded before any prune Job is created (no data loss before a confirmed stage); and the prompt-writer content path enforces a `maxSharedContextBytes` ceiling plus a traversal-defended `FilesystemPromptWriter`.

No BLOCKER-class defect was proven. The findings below are correctness/robustness/maintainability concerns — most are conditional on non-default configuration or are defense-in-depth gaps on destructive/credentialed surfaces that current callers happen not to trip. CRD YAMLs (config/crd vs charts/tide-crds) are consistent with the API types — no schema drift. Generated deepcopy for the new `GenerateFilterRequest` pointer fields is correct.

## Warnings

### WR-01: `pickFilterWinner` treats REPAIRABLE as floor-clearing, contradicting the template's own floor definition

**File:** `internal/controller/tidepool.go:372-393`
**Confidence:** medium
**Issue:** `pickFilterWinner` excludes a candidate only when `d.Verdict == VerdictBlocked`; every APPROVED **or REPAIRABLE** candidate is treated as a "floor-clearing candidate" and is eligible to win on lowest `filterCandidateScore`. But `system_filter.tmpl` defines the floor as all four criteria passing and defines REPAIRABLE as *"the candidate falls short of the floor, but a specific, identifiable fix could plausibly close the gap."* So a round in which **every** candidate is REPAIRABLE still produces a "winner" and materializes it (winner-only child materialization + salvage + prune), rather than routing through the D-07 zero-clear regeneration/exhaustion path. The doc comment on `pickFilterWinner` ("Among floor-clearers the LOWEST filterCandidateScore wins") is internally consistent with the code but inconsistent with the prompt's stated semantics.
**Fix:** Confirm the intended floor. If only APPROVED should clear, gate eligibility on `d.Verdict == VerdictApproved` (still fail-closed on unlanded/unparseable), leaving REPAIRABLE-only rounds to `routeFilterZeroClear`:
```go
d, ok := decisions[s.Name]
if !ok || d.Verdict != pkgdispatch.VerdictApproved {
    continue // only an APPROVED verdict clears the floor
}
```
If REPAIRABLE is deliberately promotable, align the `system_filter.tmpl` verdict semantics and the `pickFilterWinner` doc so the two no longer contradict.

### WR-02: filter-verifier pods reuse the exact `task-uid`+`role=verifier`+`attempt=1` label triple a candidate's own task-verifier uses

**File:** `internal/controller/task_controller.go` (`dispatchOneFilterVerifier`, `collectFilterDecisions`) + `internal/dispatch/podjob/backend.go:249-286` (`ReadVerifierOut`)
**Confidence:** medium (conditional on a candidate carrying its own verification contract)
**Issue:** The K=1 filter-verifier Job is built with `Kind=JobKindVerifier`, `ParentObj=sibling`, `Attempt=1`, so its pod carries `{task-uid: <siblingUID>, role: "verifier", attempt: "1"}`. `collectFilterDecisions` reads the verdict via `readVerifierEnvelope(... siblingUID)` → `ReadVerifierOut`, which selects the pod purely by `task-uid`+`role=verifier` and breaks ties on the highest `attempt` label. If a candidate sibling ALSO ran its own task-level verifier (`hasVerificationContract(sibling)` → same task-uid, same role, attempt 1), the two pods are indistinguishable and the tie resolves to whichever pod iterates last (non-deterministic), so the filter fold could read the *candidate's own task-verify verdict* instead of the *filter-verifier's blind seam judgment* — a wrong winner selection. The `EnvelopeSeatSuffix="-filter"` only disambiguates the PVC path, not the pod labels the verdict read actually uses. Seam-triggered and regeneration seeds never set `Spec.Verification`, so the collision is not reachable there; a **config-declared** `filter` tidepool whose seed carries `GateCommand` + locked verification would reach it.
**Fix:** Add a distinguishing pod label for the filter-verifier (e.g. stamp `owner.LabelVerifySeat` or a dedicated `filter=true` label) and have the read path prefer it, or key the filter-verifier read on the Job name (`podjob.VerifierJobName(filterVerifierJobLevel, siblingUID, 1)`) rather than the shared `task-uid`+`role` selector, so a candidate's own task-verify pod can never be mistaken for its filter-verify pod.

### WR-03: the destructive `--delete-branches` primitive enforces no `tide/wt-*` allowlist — only the controller caller does

**File:** `pkg/git/branch_delete.go:54-78`, `cmd/tide-push/main.go` (`parseDeleteBranches`, `deleteNamedBranches`, `finishPushSuccess`)
**Confidence:** medium (not currently exploitable; defense-in-depth gap the review scope explicitly called out)
**Issue:** `parseDeleteBranches` accepts any non-empty token; `deleteNamedBranches`/`DeleteBranch` delete whatever branch name is passed, with the already-resolved push PAT. The "only ever delete this round's `tide/wt-<sibling-uid>` branches minus the winner" invariant is enforced solely by `nonWinnerBranches` (controller-side). Neither the CLI flag parser, `deleteNamedBranches`, nor `DeleteBranch` refuses `main`, the run branch (`cfg.Branch` — which `finishPushSuccess` just pushed to), or any non-`tide/wt-*` ref. A single upstream bug (a mis-computed winner UID, a stale branch list, a future second caller) would silently delete an arbitrary branch on the remote using production credentials. `DeleteBranch` already documents "branch is the CALLER's responsibility to have validated" but adds no belt-and-braces of its own.
**Fix:** Add a defensive guard at the destructive boundary — reject any delete target that is not `strings.HasPrefix(branch, "tide/wt-")`, and explicitly reject `cfg.Branch`/`main`, before issuing the empty-source refspec:
```go
func DeleteBranch(ctx context.Context, repo *gogit.Repository, branch, pat string) error {
    if branch == "" { return fmt.Errorf("git delete-branch: empty branch") }
    if !strings.HasPrefix(branch, "tide/wt-") {
        return fmt.Errorf("git delete-branch: refusing %q — only tide/wt-* refs may be pruned", branch)
    }
    // ...
}
```

### WR-04: enabling generate-filter without a configured `ReporterImage` stalls the seam indefinitely with no event or escalation

**File:** `internal/controller/tidepool.go:795-802` (`ensureRoundPromptWritten`, `apierrors.IsNotFound` + `ReporterImage == ""` branch)
**Confidence:** medium
**Issue:** When `r.Deps.ReporterImage == ""`, `ensureRoundPromptWritten` returns `promptWritePending` with a 10s requeue **forever** — it never spawns a writer Job, never reaches `promptWriteDone`, and never escalates. Because `expandConfigDeclaredTidepool` gates all sibling creation on this, and the seam's `triggerGenerateFilterRound` already returned `triggered=true` (suppressing the ordinary single-planner path), enabling `subagent.generateFilter.levels.<L>.enabled=true` in a deployment whose manager has an empty reporter image completely wedges that seam: no round siblings, no fallback planner, no Warning event, no condition. It is fail-safe (no cost, no wrong output) but operationally opaque.
**Fix:** Surface the stalled state — emit a Warning Event / stamp a condition on the seam when a round is gated on a missing reporter image, rather than silently parking. Alternatively fail closed to the seam's `onExhaustion` after a bounded number of pending laps, mirroring `escalateRoundPromptWriteFailure`.

### WR-05: conservative-profile `requireApproval` exhaustion parks the seam for approval yet stamps the reduce Failed, raising a project-wide FailureHalt

**File:** `internal/controller/tidepool.go:1239-1278` (`escalateFilterSeamExhausted`), `internal/controller/tidepool.go:872-903` (`failTidepoolGroup`)
**Confidence:** low-medium (conservative profile is non-default; strict is the default)
**Issue:** `escalateFilterSeamExhausted` runs `exhaustVerifyLoop` (which, on `EscalationRequireApproval`, parks the seam at `AwaitingApproval` — a recoverable, human-in-the-loop state) and then unconditionally calls `failTidepoolGroup`, stamping the reduce CR `Failed`. Per `tidepool.go`'s own header, a reduce CR carries `LabelTidepoolRole="reduce"`, so `failure_halt.go`'s tolerance guard never suppresses it — a reduce failure raises a project-wide `ConditionFailureHalt` under the conservative profile. That FailureHalt freezes new dispatch project-wide, including the approval-driven recovery the `requireApproval` policy was meant to enable. The two terminals encode contradictory intent: "wait for a human to approve this seam" vs "this group failed, halt the project."
**Fix:** On the `EscalationRequireApproval` leg, do not stamp the reduce `Failed` — park it (mirroring `parkTidepoolFilterRegenerating`) so the seam's `AwaitingApproval` state can actually be resumed, and reserve the `failTidepoolGroup` terminal for the `EscalationEscalate`/default leg.

### WR-06: filter round's 2N reservation is released per-sibling on completion and can be re-inflated on re-reconcile

**File:** `internal/controller/tidepool_rails.go:354-415` (`ensureTidepoolGroupReservation`, `reduceIsFilter` branch)
**Confidence:** low
**Issue:** The filter branch folds the per-candidate filter-verifier estimate into that candidate's own UID entry (`estimates[siblingUID] = 2 * reserveEstimateCents`). But a candidate's filter-verifier dispatches only **after** the candidate reaches Succeeded, and the candidate's own completion/settle path settles/releases its whole UID entry — freeing the verifier's reserved headroom before the verifier ever dispatches. Separately, the idempotent-admission math `incremental = max(total - groupAlreadyReserved, 0)` recomputes `groupAlreadyReserved` by summing `ReservedFor(uid)` across the estimate keys; once some siblings have completed and released, a later admission re-run sees `groupAlreadyReserved < total`, computes `incremental > 0`, and calls `ReserveGroup(estimates)` again — re-reserving already-completed siblings' slots. Actual spend is still correctly rolled up by `collectFilterDecisions` → `budget.RollUpUsage`, so this is a pre-charge/headroom-accounting imprecision, not lost money, but it undermines the "whole-round 2N reservation holds until the verifiers run" guarantee the phase intended.
**Fix:** Verify the reservation lifecycle against a partial-completion trace. If the verifier headroom must survive candidate completion, key the filter-verifier reservation on a distinct store key (e.g. the verifier Job's own name) rather than folding it into the candidate's UID entry, so the candidate's settle can't release it early.

### WR-07: ignored error on the reduce-owned push Job's owner ref, despite a comment claiming the opposite

**File:** `internal/controller/generate_filter_salvage.go:366-389` (`buildGenerateFilterPushJob`)
**Confidence:** low
**Issue:** The doc comment argues the code clears `job.OwnerReferences` first specifically to avoid "silently discarding that error (the class of bug `triggerWaveIntegrationJob`'s own `_ = owner.EnsureOwnerRef` return-ignore would otherwise reproduce here)." The very next line then does exactly that: `_ = owner.EnsureOwnerRef(job, reduce, r.Scheme)`. If the ref stamp ever failed (e.g. a future cross-namespace change), the stage/prune Job would be created with no controller owner and would not be garbage-collected on reduce deletion. Same namespace makes it succeed today, so this is a latent maintainability trap, not a live defect.
**Fix:** Return/handle the error rather than discarding it:
```go
if oErr := owner.EnsureOwnerRef(job, reduce, r.Scheme); oErr != nil {
    return nil, fmt.Errorf("buildGenerateFilterPushJob: own push job under reduce: %w", oErr)
}
```
(propagate through `buildGenerateFilterPushJob`'s signature), matching the comment's stated intent.

## Info

### IN-01: `ResolveTidepoolRails` doc says "plan" shares the phase ceiling; it actually falls through to the project-wide/compiled ceiling

**File:** `internal/controller/dispatch_helpers.go:558-605`
**Issue:** `FanoutLevelOverrides` gained Phase/Milestone/Project entries but has **no** `Plan` field, so `ResolveTidepoolRails(project, "plan", …)` leaves `levelCfg` nil and resolves via `Fanout.MaxShape` → helm → compiled 5. The comment states `"plan" … shares the phase seam's ceiling` — it does not; it shares the project-wide/compiled ceiling. Consequently a plan-level generate-filter round (a valid `generateFilterLevelKeys` entry) cannot be capped independently of other levels, unlike phase/milestone/project. Minor doc inaccuracy plus a small config-surface asymmetry.
**Fix:** Correct the comment, and if per-level plan capping is desired, add a `Plan *FanoutLevelConfig` to `FanoutLevelOverrides` with the matching `ResolveTidepoolRails` case.

### IN-02: zero-clear regeneration emits a completion metric for a reduce that parks, not completes

**File:** `internal/controller/task_controller.go` (`handleTidepoolFilterCompletion`, zero-clear `!alreadySettled` block → `emitTaskMetrics(..., metricReasonInternal, true)`)
**Issue:** In the zero-clear path the completion metric is emitted with `countCompletion=true` before `routeFilterZeroClear` decides whether to regenerate. When a bounded re-generation lap fires, the reduce CR parks Pending (`parkTidepoolFilterRegenerating`) rather than reaching a terminal — but a completion has already been counted. A regenerated-then-succeeded round therefore over-counts one completion for the abandoned lap. Cost roll-up is correct (real spend); only the completion counter is affected.
**Fix:** Defer the completion counter to the genuine terminal (exhaustion/failure), or emit it with `countCompletion=false` on the regeneration branch.

### IN-03: `parseDeleteBranches` rejects empty CSV tokens while `parseStageEnvelopes` skips them

**File:** `cmd/tide-push/main.go:239-259` vs `cmd/tide-push/main.go:200-211`
**Issue:** `parseStageEnvelopes` silently `continue`s on an empty token (leading/trailing/doubled comma); `parseDeleteBranches` hard-errors on one. Both behaviors are individually documented and defensible, but the divergence between two sibling CSV parsers in the same file is a small readability/consistency snag for future maintainers.
**Fix:** Pick one convention (skipping empties is the safer default for a machine-generated CSV) or add a one-line note cross-referencing the deliberate difference.

---

_Reviewed: 2026-08-03T01:28:47Z_
_Reviewer: Claude (gsd-code-reviewer)_
_Depth: standard_

## Fix Log

**Fixed:** 2026-08-02 (gsd-code-fixer) — all 7 Warnings + all 3 Info items fixed; every behavior change landed RED-first.

| Finding | Status | Commit | Test evidence |
|---------|--------|--------|---------------|
| WR-01 | fixed — only APPROVED clears the floor; REPAIRABLE routes to the D-07 zero-clear path (per the fail-closed reading of D-06 "floor-clearing" + `system_filter.tmpl`'s own floor definition) | `1ccb5e0a` | RED→GREEN: `TestPickFilterWinner_RepairableOnly_ReturnsNil`, `TestPickFilterWinner_RepairableNeverBeatsApproved`; existing clearer tests migrated to APPROVED fixtures |
| WR-02 | fixed — `owner.LabelFilterVerifier` stamp on filter-verifier Job+pod; `ReadVerifierOut` skips stamped pods, new `ReadFilterVerifierOut` requires them (fail-closed); `collectFilterDecisions` consumes the filter-aware seam | `dc9949b0` | RED→GREEN: `TestPodStatusEnvelopeReader_ReadVerifierOut_IgnoresFilterVerifierPod` (deterministic name-ordered collision); plus `..._ReadFilterVerifierOut_SelectsFilterPodOnly`, `..._NoFilterPodErrors`, `TestCollectFilterDecisions_PrefersFilterAwareSeam`, Job/pod label assertions — both directions regression-tested, task-verifier path unchanged (`..._GraftsStubVerdict`, `..._PicksHighestAttempt` still green) |
| WR-03 | fixed — `pkg/git.TaskBranchPrefix` exported; `DeleteBranch` refuses any non-`tide/wt-<uid>` ref BEFORE any git op; `parseDeleteBranches` enforces the same allowlist as the first gate | `4b403c9e` | RED→GREEN: `TestDeleteBranchRefusesNonTaskBranches` (6 refusal cases + remote-survival proof of the default branch), 5 new `parseDeleteBranches` reject cases incl. `main` among valid tokens |
| WR-04 | fixed — the fail-safe park stays; it now logs + emits Warning Event `GenerateFilterReporterImageMissing` naming the missing image | `56a86e57` | RED→GREEN: `TestRoundPromptWriterGate_MissingReporterImage_EmitsWarningEvent` |
| WR-05 | fixed — requireApproval leg parks the reduce (`parkTidepoolFilterAwaitingSeamApproval`, mirrors the Phase-52 gate-park precedent) instead of stamping Failed; `WaveOrLevelPaused/VerifyExhausted` marker doubles as a re-entry guard so a dormant reduce never re-parks an operator-resumed seam | `63b557ca` | RED→GREEN (3 assertions): extended `TestGenerateFilterZeroClear_PhaseSeam_Exhausted_OnIteration1` + new `TestGenerateFilterHardFail_PhaseSeam_RequireApproval_ParksReduceAndNeverReparksApprovedSeam` |
| WR-06 | fixed — verifier slots on distinct `<uid>-filter` keys the candidate's settle cannot free; estimates include a slot only while its dispatch is still owed (no re-inflation of settled terminal slots); `releaseFilterVerifierReservations` frees them at the settlement-marker blocks + `failTidepoolGroup` | `b840bbc2` | RED→GREEN (5 assertions): `TestEnsureTidepoolGroupReservation_Filter_VerifierSlotSurvivesCandidateSettle`, `..._Filter_NoReinflationAfterCandidateSettle`, updated `..._Filter_ReservesTwoSlotsPerSibling`, release assertions in the completion + hard-fail tests |
| WR-07 | fixed — `buildGenerateFilterPushJob` returns `(job, error)`; both stage/prune call sites propagate the `EnsureOwnerRef` failure | `6c107c2e` | `TestBuildGenerateFilterPushJob_OwnerRefErrorPropagates` (cross-namespace error path + happy-path controller-owner stamp) |
| IN-01 | fixed (doc-only) — comment now states "plan" resolves through project-wide/helm/compiled tiers (it does NOT share the phase ceiling) and points at where a `Plan` override would go; adding the API field is out of scope for a review fix | `0132a9ba` | n/a (comment; `make build` green) |
| IN-02 | fixed — metric emission moved into `routeFilterZeroClear`: regeneration branch emits `countCompletion=false` (spend recorded, no completion for a parked lap); bare-fail/exhaustion branches count exactly once at the genuine terminal | `42b30598` | RED→GREEN: `TasksFailedTotal` delta assertions — regen lap delta 0, exhaustion delta 1 |
| IN-03 | fixed (doc-only) — both CSV parsers now cross-reference the deliberate empty-token divergence (additive stage entry vs destructive delete target) | `6810b149` (+ the `parseDeleteBranches` side in `4b403c9e`) | n/a (comment) |
| — | lint follow-up on WR-02/WR-03 (goconst, lll) | `3257e1bc` | `make lint` 0 issues |

**Validation:** `make build` green (manifests/generate/fmt/vet zero-drift) · `make test` unit tier green — `internal/controller` failed once on the first full-parallel run, then passed two consecutive fresh runs (154s/160s, `-count=1`); the added tests are all fake-client plain go tests and passed every run, consistent with the known envtest-under-CPU-contention flake class · `make lint` 0 issues · full suites green for every touched package (`internal/controller`, `internal/dispatch/podjob`, `internal/owner`, `pkg/git`, `cmd/tide-push`).
