---
phase: 58-adversarial-verification-judge-panel-at-verify-seams
reviewed: 2026-08-01T22:14:02Z
depth: standard
files_reviewed: 30
files_reviewed_list:
  - charts/tide/values.yaml
  - cmd/stub-subagent/main.go
  - hack/helm/tide-values.yaml
  - internal/controller/dispatch_helpers.go
  - internal/controller/task_controller.go
  - internal/controller/task_verify_dispatch_test.go
  - internal/controller/task_verify_loop_test.go
  - internal/controller/verify_panel.go
  - internal/controller/verify_panel_test.go
  - internal/dispatch/podjob/backend.go
  - internal/dispatch/podjob/backend_test.go
  - internal/dispatch/podjob/jobspec.go
  - internal/dispatch/podjob/jobspec_test.go
  - internal/owner/label.go
  - internal/subagent/common/prompt_templates_test.go
  - internal/subagent/common/templates/task_verifier.tmpl
  - pkg/dispatch/envelope.go
  - pkg/dispatch/verify_defaults.go
  - pkg/dispatch/verify_defaults_test.go
  - test/integration/kind/verify_panel_ceiling_test.go
  - test/integration/kind/testdata/verify-panel-ceiling-fixture/hierarchy.yaml
  - test/integration/kind/testdata/verify-panel-ceiling-fixture/namespace.yaml
  - test/integration/kind/testdata/verify-panel-ceiling-fixture/per-namespace-resources.yaml
  - test/integration/kind/testdata/verify-panel-fixture/namespace.yaml
  - test/integration/kind/testdata/verify-panel-fixture/per-namespace-resources.yaml
  - test/integration/kind/testdata/verify-panel-fixture/hierarchy.yaml
  - test/integration/kind/testdata/verify-panel-fixture/demo-remote-pvc.yaml
  - test/integration/kind/testdata/verify-panel-fixture/demo-remote-init-job.yaml
  - test/integration/kind/testdata/verify-panel-fixture/git-http-server-deployment.yaml
  - test/integration/kind/testdata/verify-panel-fixture/seed-prompt-job.yaml
findings:
  critical: 2
  warning: 3
  info: 2
  total: 7
  fixed: 7
status: fixed
---

# Phase 58: Code Review Report

**Reviewed:** 2026-08-01T22:14:02Z
**Depth:** standard
**Files Reviewed:** 30
**Status:** issues_found

## Summary

Reviewed the Phase 58 adversarial-verification judge-panel implementation end to end: the deterministic reduce (`verify_panel.go`), chart panel schema + fail-closed validation (`verify_defaults.go`), K-seat dispatch with atomic admission and incremental reservation (`dispatchVerifyPanel`), the all-K-terminal gate (`checkVerifyingPanelState`), the seat-aware reader (`ReadVerifierPanelOut`), the `EnvelopeSeatSuffix` PVC-path fix, the attempt-scoped `ReadOut` root fix, the stub verifier branch, templates, chart values (verified `charts/tide/values.yaml` is byte-identical to `hack/helm/tide-values.yaml`), and all test/fixture files.

The reduce logic itself is sound and well-tested (dominance/quorum both fail closed on empty input, unknown strategy, and below-quorum; findings union is pinned). The single-verifier (k<=1) path is verifiably untouched, and the seat-suffix envelope isolation is correct (both `claude-subagent` and the Python verifier derive `out.json`/`findings.json` from the `TIDE_ENVELOPE_PATH` parent dir — confirmed by reading both entrypoints).

However, the panel's read/consume seam has two Critical defects the phase's own tests and live proof structurally could not catch: (1) `ReadVerifierPanelOut` is attempt-blind, so the repair loop's second panel read reliably hard-fails while the prior attempt's seat pods are inside their 10-minute TTL window — the exact multi-attempt-pod-coexistence defect class this phase root-fixed in `ReadOut` (58-06) and that `ReadVerifierOut` already solves; and (2) panel seats write `findings.json` into seat-suffixed directories, which either silently darkens the OBS-04 findings-push chain or — in the standard per-namespace-PVC deployment — poisons the project's entire fail-closed cumulative artifact push. Neither the 58-05 stub lap nor the 58-06 billable proof exercised a second panel read or a verdict-final panel task with a git remote push, so both defects are live-unexercised.

## Critical Issues

### CR-01: `ReadVerifierPanelOut` is attempt-blind — a K>1 panel's re-verify after a repair reliably fail-closes on `ErrPanelSeatLabelDuplicated`

**File:** `internal/dispatch/podjob/backend.go:342-411` (consumed at `internal/controller/task_controller.go:4276-4289`)
**Issue:** `ReadVerifierPanelOut` groups terminated verifier pods by `owner.LabelVerifySeat` only, ignoring the `tideproject.k8s/attempt` label entirely. A repair cycle dispatches a fresh panel at attempt N+1 (`repairOrHalt` → `dispatchRepairAttempt` → executor success → `dispatchVerifyPanel` at the new attempt), while attempt N's K seat pods linger for up to `ttlSecondsAfterFinished: 600` after their Jobs finish — the same "not a rare race" window this phase's own 58-06 `ReadOut` fix documents. The moment any seat label exists at two attempts, the read returns `ErrPanelSeatLabelDuplicated`, which `handleVerifierCompletion` treats as unreadable → `haltVerify(..., "VerifierEnvelopeUnreadable", ExitEscalated)` → Task `VerifyHalted` plus the project-wide `ConditionVerifyHalt` dispatch freeze. Since a repair executor + panel round normally completes well inside 10 minutes, REPAIRABLE→repair→re-verify — the routing SC2 exists to preserve — is structurally broken for every K>1 panel. This is the exact defect class `ReadVerifierOut` already solves ("HIGHEST attempt label wins — repair loops leave one terminated verifier pod per attempt", backend.go:245-248) and that the 58-06 lap-1 incident re-proved on the executor path. The backend test comment ("never 'highest attempt wins' ... would silently discard K-1 verdicts under same-attempt seats") conflates cross-seat selection with cross-attempt selection — the correct rule is highest attempt *per seat*. Note the 58-06 live proof never exercised this: attempt 1 failed before any verify dispatched and attempt 3 failed at the executor, so exactly one panel read ever ran; no test at any layer stages two attempts' seat pods.
**Fix:** In `ReadVerifierPanelOut`, track the best (highest-attempt) message per seat instead of erroring on the second sighting, and reserve the duplicate error for two pods with the same seat *and* same attempt (the genuine T-58-05 spoof/ambiguity case). Land RED-first per project convention with a regression test staging seat pods across two attempts:
```go
type seatMsgEntry struct{ attempt int; msg string }
best := make(map[string]seatMsgEntry, expectedSeats)
for _, pod := range pods.Items {
    seat, ok := pod.Labels[owner.LabelVerifySeat]
    if !ok { continue }
    // ... existing terminated-message extraction ...
    attempt := 0
    if a, err := strconv.Atoi(pod.Labels[owner.LabelAttempt]); err == nil { attempt = a }
    prev, seen := best[seat]
    switch {
    case seen && prev.attempt == attempt:
        return nil, fmt.Errorf("%w: seat %q attempt %d for task %s", ErrPanelSeatLabelDuplicated, seat, attempt, taskUID)
    case !seen || attempt > prev.attempt:
        best[seat] = seatMsgEntry{attempt: attempt, msg: msg}
    }
}
```
Optionally also reject seat labels outside `[0, expectedSeats)` so a stale seat from an older, larger-K chart config can never vote.

### CR-02: Panel seats write `findings.json` into seat-suffixed dirs — the OBS-04 findings-push chain either goes silently dark or poisons the project's entire cumulative artifact push

**File:** `internal/dispatch/podjob/jobspec.go:448-449` (seat-suffixed `envelopeDir`) interacting with `internal/controller/artifact_push.go:58-68` / `internal/controller/task_controller.go:3795-3849,3915-3923,3962-3967`
**Issue:** With `EnvelopeSeatSuffix` set, every seat's verifier derives `findings.json` from its `in.json` parent dir (`_findings_path_for` in `cmd/tide-langgraph-verifier/verifier/__main__.py`), i.e. `envelopes/<taskUID>-seatN/findings.json`. The entire findings-push chain, however, keys on `envelopes/<taskUID>/findings.json`: `taskFindingsProvenMissing` stats that path, and `cmd/tide-push` resolves a staged task entry's srcDir as `envelopes/<uid>` and hard-fails the ENTIRE cumulative push when the staged dir lacks `findings.json` (fail-closed contract documented at artifact_push.go:46-50,137-140). A panel-verified Task always satisfies `taskFindingsStageable` (the reduce sets `LoopStatus.LastEvaluation` at every verdict-final phase — `Succeeded`, `VerifyHalted`, and the ESC-02 `AwaitingApproval` park), so once such a Task reaches verdict-final on a git-configured Project:
- Manager *with* PVC visibility of the project workspace: `taskFindingsProvenMissing` returns true (dir exists via the executor's own envelope, no `findings.json`) → the entry is silently never staged. The OBS-04 findings chain built in Phase 53 is permanently dark for every panel-verified Task — a silent regression relative to k<=1.
- Manager *without* PVC visibility (the standard per-namespace-PVC model — the manager's `/workspaces` mount is tide-system's own claim, not the project namespace's; this includes the 58-06 fixture shape): the WR-05 guard fail-opens, the entry stages, and tide-push hard-fails the whole cumulative push — boundary pushes for every level included — with no self-heal, since the verifier Jobs are complete and `envelopes/<uid>/findings.json` will never appear.
The 58-06 live proof could not catch this: its Task terminated at `Failed` (executor attempt ceiling), which is not a stageable phase. Deferred item 3 covers the *status-side* FindingsCount loss; this PVC-side path break is distinct and untracked.
**Fix:** Make the panel consumption path produce the canonical artifact, or make the staging path panel-aware. Simplest root fix consistent with the union semantics: after `reduceGateDecisions`, have the controller (or a small post-reduce writer) materialize the merged decision as `envelopes/<taskUID>/findings.json` where it has PVC visibility — and, because the manager often does not, the more robust shape is to teach `taskFindingsStageable`/`collectStageEnvelopes`/`maybeTriggerTaskFindingsPush` to treat a panel-verified Task (chart panel K>1 at verify time) as ineligible-for-staging in BOTH observability branches until a seat-aware merge exists, so the fail-closed push can never be poisoned:
```go
// maybeTriggerTaskFindingsPush / collectStageEnvelopes:
if panelVerified(task) { return findingsPushIneligible, nil } // never stage a path tide-push must hard-fail on
```
Whichever shape is chosen, add a kind-layer assertion that a verdict-final panel Task on a git-configured Project does not wedge the cumulative push.

## Warnings

### WR-01: `checkVerifyingPanelState` never re-dispatches a *partial* panel — 0 < seats < K with all present seats terminal stalls in `Verifying` with no requeue

**File:** `internal/controller/task_controller.go:1065-1082`
**Issue:** The re-dispatch retry fires only when `len(seatJobs) == 0`; the "not all terminal" branch returns `ctrl.Result{}` (watch-driven, no `RequeueAfter`). If the manager crashes between seat Creates in `dispatchVerifyPanel`'s loop (seats 0..i created, i+1..K-1 not), or a reservation-headroom defer follows a partial pass whose error path released the reservation, or the chart's K is raised mid-verify, the Task ends up with fewer than K seat Jobs that all reach terminal. From then on `terminalCount < k` holds forever, no Job transition ever fires the watch again, and the Task stalls in `Verifying` until an unrelated event or the multi-hour informer resync. The AlreadyExists-idempotent seat loop was explicitly built to make re-dispatch safe, but this gate never invokes it for the partial case.
**Fix:** Retry the (idempotent) dispatch whenever the panel is under-populated, not only when it is empty:
```go
if len(seatJobs) < k {
    // partial or zero dispatch — dispatchVerifyPanel is AlreadyExists-idempotent per seat
    ... resolveProject ...
    result, _, dErr := r.dispatchVerifier(ctx, task, project)
    return taskGateResult{shouldHalt: true, result: result}, dErr
}
```

### WR-02: Panel consumption discards all K seats' Usage — verifier spend can never roll up into `Project.Status.budget`, and the terminal envelope inherits a nondeterministic representative Job's failure classification

**File:** `internal/controller/task_controller.go:4291-4293` (with `settleVerifierSpend` at 3702-3711, `finishVerifierTerminal` at 3719-3731)
**Issue:** The panel branch builds `out = synthesizeNoEnvelopeOut(task, verifierJob)` and grafts only the reduced Verdict. `settleVerifierSpend` then rolls up `out.Usage` (always zero) and `Settle`s the K×estimate reservation; `emitTaskMetrics` and the evaluator span see the same zero Usage. The k<=1 path, by contrast, deliberately captures the stub's Usage ("ExitCode/Reason/Usage share JSON keys across both types", backend.go:288-291). Today's live impact is masked by deferred item D-1 (the verifier image doesn't populate Usage), but this seam structurally forecloses the D-1 fix for panels: when D-1 lands, single verifiers start costing correctly while K sonnet-tier seats per verify remain invisible to the budget — the exact spend-blind-spot class the 58-06 lap-2 8-cent gap (deferred item 5) is already tracked for. Secondary: the synthesized base envelope inherits `seatJobs[0]`'s Job conditions — under quorum, a Task can `markVerifiedSucceeded` while its recorded envelope carries `TerminalReason=cap_exceeded`/`Reason=wall-clock` from a dead seat picked by nondeterministic List order.
**Fix:** Extend the panel read seam to return per-seat Usage alongside GateDecisions (e.g. `ReadVerifierPanelOut` returns `[]SeatResult{Decision, Usage}` or a summed `pkgdispatch.Usage`), sum it onto the synthesized envelope before `settleVerifierSpend`, and zero out the representative-Job failure-classification graft on the success path (only apply `synthesizeNoEnvelopeOut`'s JobFailed mapping when the reduce is non-APPROVED).

### WR-03: Per-seat `vendor` overrides bypass the D-06 recognized-vendor gate — an unsupported seat vendor burns repeated billable attempts instead of parking

**File:** `internal/controller/task_controller.go:2825-2837` (gate) vs `pkg/dispatch/verify_defaults.go:168-198` (validation), `internal/controller/dispatch_helpers.go:758-783` (seat resolution)
**Issue:** `dispatchVerifyPanel` runs `vendorGateCheck` against only the BASE resolved vendor; a seat's own `Vendor` override (the diversity axis the chart schema, the D-08 doctrine, and this phase's own tests advertise — `{Vendor: "openai", Model: "gpt-5"}` in `task_verify_dispatch_test.go`) is never checked, and `validateVerifyPanel` validates seat *shape* but not vendor membership. The Python verifier hard-rejects any vendor outside `SUPPORTED_VENDORS = {"anthropic"}` (`cmd/tide-langgraph-verifier/verifier/__main__.py`), so a cross-vendor seat fail-fasts every dispatch → that seat becomes a permanent BLOCKED vote (`ReadVerifierPanelOut`'s crashed-judge synthesis) → under dominance every attempt reduces BLOCKED, and under quorum the panel can exhaust MaxIterations across repeated *real-spend* attempts on the healthy seats — instead of the benign, operator-visible `UnsupportedVendor` park the k<=1 path gets. The doc comment acknowledges the choice but the failure mode it buys is silent spend, not a gate.
**Fix:** Gate every distinct seat vendor before reserving/dispatching:
```go
for _, v := range distinctSeatVendors(seats) {
    if parked, res, err := vendorGateCheck(ctx, r.Client, r.Deps.Recorder, task, &task.Status.Conditions, v, "task"); err != nil || parked {
        return res, false, err
    }
}
```
Alternatively (or additionally) validate seat vendors against the enabled-vendor set in `validateVerifyPanel` so a misconfigured chart fails at manager startup, matching this file's own fail-closed doctrine.

## Info

### IN-01: Stub verifier's default-APPROVED token mapping is documented as "fail-closed" — it is fail-open at the seat level

**File:** `cmd/stub-subagent/main.go:672-676` (doc comment on `dispatchVerifierSuccess`)
**Issue:** The comment says "anything else (incl. empty) -> VerdictApproved (fail-closed default...)". Defaulting to APPROVED is fail-open for the seat; the parenthetical's real point is that the reduce owns the fail-closed gate. Test-infrastructure-only, but the mislabel invites copying "APPROVED as fail-closed default" into a production surface.
**Fix:** Reword to "deliberately fail-open at the seat level — the panel reduce, not this stub, owns the fail-closed gate."

### IN-02: `validateVerifyPanel` silently ignores configured seats on a K=1 panel

**File:** `pkg/dispatch/verify_defaults.go:168-198`
**Issue:** A hand-authored chart value of `panel: {k: 1, seats: [<five seats>], reduce: ...}` validates cleanly; `resolveVerifyPanelSeats` then ignores every seat. This file's own doctrine (see `verifyLevelKeys`' comment) is that a hand-authored Helm value that cannot take effect "is very likely a typo ... and must be rejected, not silently ignored" — an operator who configured seats but forgot to raise `k` gets today's single-verifier behavior with no signal.
**Fix:** Reject `len(p.Seats) > p.K` (for any K) with the level and counts named in the error, mirroring the existing k>1 exact-length check.

### IN-03: Consume path tolerates more than K seat votes after a mid-flight K shrink

**File:** `internal/controller/task_controller.go:1052-1082`, `internal/dispatch/podjob/backend.go:376-378`
**Issue:** `checkVerifyingPanelState` counts every Job matching the seat prefix (any index) and gates on `terminalCount < k`, and `ReadVerifierPanelOut` only checks `len(seatMsg) < expectedSeats` — both accept supersets. If the chart's K is reduced between a panel's dispatch and its consume (helm upgrade mid-verify), the reduce runs over more decisions than the validated K, and quorum's `minSuccess` (validated against the new K) votes over a larger electorate. Operator-initiated edge case; today it degrades toward stricter verdicts (extra voters can only add non-APPROVED weight under quorum thresholds sized to the smaller K), so no fail-open — but the invariant "reduce folds exactly K validated seats" silently does not hold.
**Fix:** Cheapest guard lives in `ReadVerifierPanelOut`: reject seat labels `>= expectedSeats` (see CR-01's fix), which simultaneously bounds the electorate to the current panel config.

---

## Fix Log

All 7 findings fixed 2026-08-01, on `main`, sequentially (single agent, no worktree). Contract-behavior fixes landed RED-first (a failing regression test commit precedes the fix commit); doc-only and validation-only fixes are noted accordingly.

| Finding | Commit(s) | Resolution |
|---|---|---|
| CR-01 | `21dfa282` (RED), `68ecab74` (fix) | `ReadVerifierPanelOut` now selects the highest attempt PER SEAT instead of erroring on any cross-attempt seat-label duplication; `ErrPanelSeatLabelDuplicated` reserved for genuine same-seat/same-attempt spoofing. Also folds in IN-03's seat-range bound (see below). |
| CR-02 | `9c670b49` (RED), `a5e26d8f` (fix), `c8421351` (lint follow-up) | `tide-push`'s `stageEnvelopeArtifacts` materializes the canonical `envelopes/<uid>/findings.json` for a panel-verified task by globbing and unioning its seat-suffixed siblings' `findings.json` (mirrors `reduceGateDecisions`/`unionFindings`) — tide-push always mounts the project's own namespace-scoped PVC, so this is deployment-topology-independent unlike a manager-side write. |
| WR-01 | `71409cfe` (RED), `a9ff8506` (fix) | `checkVerifyingPanelState` now retries `dispatchVerifier` whenever `len(seatJobs) < k` (not only when zero), so a partial dispatch with every present seat terminal no longer stalls forever with no requeue. |
| WR-02 | `b9589f2c` (RED), `c6031eb3` (fix) | `ReadVerifierPanelOut` returns `podjob.PanelSeatResult` (decision + per-seat Usage); the panel consume path sums every seat's Usage onto the synthesized envelope before `settleVerifierSpend`'s roll-up, and `synthesizePanelTerminalEnvelope` clears the representative seat Job's own failure classification on an APPROVED reduce (preserved on non-APPROVED). |
| WR-03 | `f51512ad` (RED), `bc5cff86` (fix) | `dispatchVerifyPanel` now runs the D-06 enabled-vendor gate against `distinctSeatVendors(seats)` — every distinct vendor a seat could dispatch under — instead of only the panel's base resolved vendor; an unsupported per-seat override now parks the whole panel (`ConditionUnsupportedVendor`) before any seat Job is created. |
| IN-01 | `0afc829f` (docs) | Reworded the stub verifier's doc comment: the seat-level default-to-APPROVED mapping is fail-OPEN, not "fail-closed default" — the panel reduce owns the actual fail-closed gate. |
| IN-02 | `c7faac5a` (RED), `0eb6ca71` (fix) | `validateVerifyPanel` now rejects a K=1 panel carrying any configured seats (`resolveVerifyPanelSeats` ignores them on the degenerate k<=1 path) — reject, don't silently ignore, per this file's own doctrine. Chart default (`k:1, seats:[]`) unaffected. |
| IN-03 | folded into `68ecab74` | `ReadVerifierPanelOut` now rejects/ignores seat labels outside `[0, expectedSeats)`, bounding the electorate to the current panel config — exactly the fix the finding itself named as sufficient (the write-side `checkVerifyingPanelState` over-count is gating/timing only, never folded into the reduce). |

Verification: `go test ./internal/dispatch/podjob/... ./pkg/dispatch/...` green; `go test ./internal/controller/...` green except the pre-existing, untouched `project_boundary_push_test.go:685` timing flake (337/338 on a full run, 1/1 green re-run focused — zero commits in this fix pass touch that file or its production path); `golangci-lint run` clean on every touched package; `make build` green with zero generate/manifests diff.

_Reviewed: 2026-08-01T22:14:02Z_
_Reviewer: Claude (gsd-code-reviewer)_
_Depth: standard_
