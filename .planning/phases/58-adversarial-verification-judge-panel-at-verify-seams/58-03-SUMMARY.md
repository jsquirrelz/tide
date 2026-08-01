---
phase: 58-adversarial-verification-judge-panel-at-verify-seams
plan: 03
subsystem: verification
tags: [go, k8s-jobs, verifier-dispatch, budget-reservation, concurrency-admission]

# Dependency graph
requires:
  - phase: 58-01
    provides: "VerifyPanel/VerifyPanelSeat/VerifyPanelReduce chart schema on pkg/dispatch.LevelVerifyDefault"
  - phase: 58-02
    provides: "pkgdispatch.VerifyContext.Lens + internal/owner.LabelVerifySeat + task_verifier.tmpl {{if .Verify.Lens}} block"
provides:
  - "resolveVerifyPanelSeats + effectiveVerifierConcurrencyCap + panelAdmissionInFlight (internal/controller/dispatch_helpers.go)"
  - "dispatchVerifier K-seat panel branch: dispatchVerifyPanel + buildVerifierSeatEnvelopeIn (internal/controller/task_controller.go)"
  - "podjob.BuildOptions.EnvelopeSeatSuffix — the per-seat envelope PVC path fix (internal/dispatch/podjob/jobspec.go)"
affects: [58-04-consume-panel-reduce, 58-05-kind-mechanics-lap, 58-06-billable-proof]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Whole-group atomic admission via a shared-Job-name-prefix exclusion (panelAdmissionInFlight), mirroring tidepoolWaveCapCheck's hold-the-whole-group discipline rather than a per-seat defer"
    - "D-13 incremental idempotent reservation on a SINGLE shared key (task.UID) rather than N separate per-sibling keys — Reserve(uid, desired) overwrites, so the label stamped for restart-rederivation must carry the FULL desired total on every seat's Job, not each seat's own 1/K share"
    - "New-branch-before-old-code byte-identical guarantee: the k<=1 path is left as the tail of the ORIGINAL function body, with the new K>1 branch inserted as an early return before it, rather than wrapping both paths in a shared loop"

key-files:
  created: []
  modified:
    - internal/controller/dispatch_helpers.go
    - internal/controller/task_controller.go
    - internal/controller/task_verify_dispatch_test.go
    - internal/dispatch/podjob/jobspec.go
    - internal/dispatch/podjob/jobspec_test.go

key-decisions:
  - "Seat resolution happens right after the LO-01 VerifierImage-empty check, BEFORE the vendor-gate check and cap-check — not literally 'after the VerifierImage/vendor-gate checks' as the plan's action text reads, because moving the vendor-gate/cap-check ordering for the k<=1 path would break the plan's own stronger must_have ('byte-identical to today'). The vendor gate for a K>1 panel still runs (against the panel's BASE resolved vendor), just inside dispatchVerifyPanel instead of before the branch."
  - "EstimatedCostCents is stamped as the FULL k*estimate on every seat's Job, not each seat's 1/k share — otherwise budget.RederiveReservations (which Reserve()-overwrites per Job, keyed on the shared task.UID) would reconstruct only 1x estimate after a manager restart, silently under-counting the panel's true committed reservation by a factor of k."
  - "Rule 2 auto-fix: added podjob.BuildOptions.EnvelopeSeatSuffix (see Deviations) — a K-panel's seats would otherwise all read/write the SAME /workspace/envelopes/<taskUID> PVC path, defeating the 'distinct rendered prompts per seat' guarantee at runtime even though each seat's Job carries distinct EnvelopeInJSON bytes."

patterns-established:
  - "buildVerifierSeatEnvelopeIn duplicates buildVerifierEnvelopeIn's body (not parameterized into one shared function) specifically so the k<=1 path's call site is provably untouched — a shared helper would have required threading a seat-or-nil parameter through the existing function, risking exactly the byte-identical guarantee this plan's must_haves require"

requirements-completed: [FAN-03]

# Metrics
duration: ~55min
completed: 2026-08-01
---

# Phase 58 Plan 03: dispatchVerifier K-Seat Panel Branch Summary

**dispatchVerifier now fans out K read-only, distinctly-configured (vendor/model/lens) verifier Jobs per adversarial-verification panel Task, admitted atomically against max(cap,K) and reserved incrementally — plus a Rule 2 fix giving each seat its own envelope PVC directory so the K seats' distinct prompts are real at runtime, not just in the Job spec.**

## Performance

- **Duration:** ~55 min
- **Started:** 2026-08-01T13:14:39-04:00
- **Completed:** 2026-08-01T13:52:00-04:00 (verification)
- **Tasks:** 2 completed (plus one Rule 2 deviation commit)
- **Files modified:** 5 (2 test files, 3 source files)

## Accomplishments
- `resolveVerifyPanelSeats` resolves a chart-configured K-seat panel into exactly K seats (or one degenerate zero-value seat for K<=1/nil), each empty vendor/model filled from the existing `resolveVerifierVendor`/`resolveVerifierModel` chart-then-borrow chain, Lens carried through verbatim.
- `panelAdmissionInFlight` + `effectiveVerifierConcurrencyCap` implement Pitfall 1's whole-panel atomic admission: a lone K-seat panel is always admitted (`0 + K <= max(cap, K)`), a second panel is HELD (never partially dispatched) while another panel's seats occupy the cap.
- `dispatchVerifier` now branches to a new `dispatchVerifyPanel` for any K>1 panel, immediately after the `VerifierImage==""` check — the k<=1 single-verifier code below that branch point is untouched byte-for-byte (verified by direct grep/read, not just test-passing).
- `dispatchVerifyPanel` reserves K x estimate incrementally on the task's EXISTING reservation key (D-13 pattern: `ReservedFor` delta gates `HasHeadroom`, then `Reserve(uid, desired)` — never re-charges the full total on re-reconcile) and creates K Jobs named `<verifierJobName>-seat<i>`, each `ReadOnly:true`, stamped `owner.LabelVerifySeat=<i>` + `owner.LabelProject`, `AlreadyExists` treated as idempotent success per seat.
- `buildVerifierSeatEnvelopeIn` mirrors `buildVerifierEnvelopeIn` exactly except `Provider.Vendor/Model` come from the resolved seat and `Verify.Lens` carries the seat's adversarial focus — `buildVerifierEnvelopeIn`'s own signature is unchanged.
- **Deviation (Rule 2):** `podjob.BuildOptions.EnvelopeSeatSuffix` closes a K-panel envelope-path collision discovered while implementing Task 2 — see below.

## Task Commits

Each task was committed atomically (TDD: test -> feat, plus one Rule 2 fix commit between them):

1. **Task 1: resolveVerifyPanelSeats + whole-panel atomic admission helper**
   - `c6a17d03` test: failing tests for resolveVerifyPanelSeats + panelAdmissionInFlight
   - `c91c5f75` feat: resolveVerifyPanelSeats + whole-panel atomic admission helper
2. **Task 2: dispatchVerifier K-seat panel branch**
   - `25ea896e` test: failing tests for the K-seat dispatchVerifier panel branch
   - `8f754ba2` fix: add BuildOptions.EnvelopeSeatSuffix to prevent K-panel envelope-path collision (Rule 2 deviation)
   - `8a088a93` feat: dispatchVerifier K-seat panel branch (labels, per-seat envelope, ReadOnly, incremental reservation)

**Plan metadata:** (this commit, docs: complete plan)

_Note: Task 2's TDD triad is test -> fix -> feat rather than test -> feat, because the RED tests for the collision fix (podjob) and the panel dispatch (controller) were authored together, and the collision fix had to land before the panel dispatch code could compile against `EnvelopeSeatSuffix`._

## Files Created/Modified
- `internal/controller/dispatch_helpers.go` - `resolveVerifyPanelSeats`, `effectiveVerifierConcurrencyCap`, `panelAdmissionInFlight`
- `internal/controller/task_controller.go` - `dispatchVerifier`'s new K>1 branch point, `dispatchVerifyPanel`, `buildVerifierSeatEnvelopeIn`
- `internal/controller/task_verify_dispatch_test.go` - 4 new plain-Go tests (Task 1) + `VerifyPanelDispatch` Ginkgo Describe with 5 specs (Task 2)
- `internal/dispatch/podjob/jobspec.go` - `BuildOptions.EnvelopeSeatSuffix`, `buildEnvelopeSeatEnv`, envelope-writer/mount changes
- `internal/dispatch/podjob/jobspec_test.go` - 2 new tests pinning the `EnvelopeSeatSuffix` fix

## Decisions Made
- Seat resolution/branch point placed right after the `VerifierImage==""` check (before vendor-gate/cap-check), not literally "after" both checks as the plan's action text reads — preserves the plan's own stronger, explicit "byte-identical k<=1" must_have; the panel path re-runs its own vendor-gate check against the base resolved vendor inside `dispatchVerifyPanel`.
- `EstimatedCostCents` stamped as the FULL `k*estimate` on every seat's Job (not each seat's own share), so `budget.RederiveReservations` reconstructs the correct total after a manager restart — see Deviations for the reasoning this generalizes from.
- `buildVerifierSeatEnvelopeIn` is a parallel function, not a parameterized variant of `buildVerifierEnvelopeIn` — the plan explicitly required this ("do NOT change the existing buildVerifierEnvelopeIn signature") specifically to keep the k<=1 call site provably untouched.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 2 - Missing Critical Functionality] K-panel seats would silently share one envelope PVC path**
- **Found during:** Task 2, while designing `dispatchVerifyPanel`'s per-seat `BuildJobSpec` calls.
- **Issue:** Every verifier Job's envelope-writer init container writes `in.json` to `/workspace/envelopes/<parentUID>` (keyed on `TIDE_TASK_UID`), and the subagent process (both `claude-subagent` and the `tide-langgraph-verifier` Python entrypoint) reads its envelope back from that SAME default path. For a K>1 panel, all K seats verify the SAME Task, so `parentUID` is identical across all K seats — without a per-seat distinguisher, all K seats' envelope-writer init containers would race to write the IDENTICAL PVC path, and whichever seat's pod writes last would silently overwrite every other seat's `in.json`. Every seat's subagent would then read the SAME (wrong) seat's `Lens`/vendor/model instead of its own — the plan's own must_have ("distinct rendered prompts per seat") would be true only at the Go `Job.Spec` level (each seat's `EnvelopeInJSON` bytes ARE genuinely distinct in the K8s object), not at PVC-mounted runtime, which is where it actually matters.
- **Fix:** Added `podjob.BuildOptions.EnvelopeSeatSuffix` (empty = byte-identical to every pre-Phase-58 caller). When non-empty, it: (a) is appended to the envelope-directory UID used for the envelope-writer's write target (via a new `TIDE_ENVELOPE_DIR` env var, replacing the previously-hardcoded `${TIDE_TASK_UID}`-only path construction), (b) re-targets the ReadOnly variant's second (RW `envelopes/`) `VolumeMount`'s `MountPath`/`SubPath`, and (c) stamps a `TIDE_ENVELOPE_PATH` override on the subagent container — an override BOTH `claude-subagent` (Go) and the `tide-langgraph-verifier` Python entrypoint already honored (falling back to the `TIDE_TASK_UID`-derived default when unset) but that `BuildJobSpec` had never wired. Deliberately does NOT change `TIDE_TASK_UID` itself or the `tideproject.k8s/task-uid` Job/Pod label — those stay the real parent UID unconditionally, because `credproxy` binds its token-subject validation to `TIDE_TASK_UID` (D-C3); changing it per-seat would have broken every seat's credproxy auth. `dispatchVerifyPanel` sets `EnvelopeSeatSuffix: "-seat" + i` for each seat.
- **Files modified:** `internal/dispatch/podjob/jobspec.go`, `internal/dispatch/podjob/jobspec_test.go`
- **Verification:** `TestBuildJobSpec_Verifier_EnvelopeSeatSuffix_DistinctPVCPath` (distinct dir/mount/path, `TIDE_TASK_UID` unchanged) + `TestBuildJobSpec_EnvelopeSeatSuffix_EmptyIsByteIdentical` (executor + verifier, byte-identical when unset); full `internal/dispatch/podjob` suite green; `golangci-lint run ./internal/dispatch/podjob/...` 0 issues.
- **Committed in:** `8f754ba2`

**2. [Rule 1 - Bug] `gocyclo` complexity breach from the inline `TIDE_ENVELOPE_PATH` conditional**
- **Found during:** Task 2 lint verification, after landing the `EnvelopeSeatSuffix` fix inline in `BuildJobSpec`.
- **Issue:** `golangci-lint` flagged `BuildJobSpec`'s cyclomatic complexity at 31 (limit 30) after adding an inline `if opts.EnvelopeSeatSuffix != "" { ... }` block.
- **Fix:** Extracted `buildEnvelopeSeatEnv(opts, envelopeDir)`, mirroring the existing `buildShadowEnv`/`buildOTLPEnv` extraction precedent in the same file.
- **Files modified:** `internal/dispatch/podjob/jobspec.go`
- **Verification:** `golangci-lint run ./internal/dispatch/podjob/...` 0 issues.
- **Committed in:** `8f754ba2` (same commit as deviation 1 — found during that commit's own verification pass, before it landed)

**3. [Rule 1 - Bug] Two lint findings in newly-authored test code**
- **Found during:** Task 2 lint verification.
- **Issue:** `golangci-lint`'s `modernize` check flagged three `for i := 0; i < 3; i++` loops in `task_verify_dispatch_test.go` (should be `for i := range 3`); `unparam` flagged `buildVerifierSeatEnvelopeIn`'s `project` parameter as unused (it is genuinely unused in the body — `seat` already carries the fully-resolved vendor/model — but the plan's own action text specifies this exact signature to mirror `buildVerifierEnvelopeIn`).
- **Fix:** Rewrote the three loops to `for i := range 3`. Added a `//nolint:unparam` directive on `buildVerifierSeatEnvelopeIn` documenting why `project` is intentionally kept (signature parity with the function it mirrors; a future per-seat resolution tier would need it back).
- **Files modified:** `internal/controller/task_verify_dispatch_test.go`, `internal/controller/task_controller.go`
- **Verification:** `golangci-lint run ./internal/controller/... ./internal/dispatch/podjob/...` 0 issues.
- **Committed in:** `8a088a93` (Task 2 feat commit)

**4. [Rule 1 - Bug] Two new Ginkgo specs hit a pre-existing envtest cache-race under load**
- **Found during:** Task 2 verification — the "all seats are ReadOnly" and "no panel: byte-identical" specs each intermittently observed `Task.Status.Phase == "Running"` (or the verifier Job not-yet-created) instead of the expected post-dispatch state, on a single un-retried `r.Reconcile` call after `completeExecutorJob`.
- **Issue:** This is the SAME documented cache-race class the file's own pre-existing "defers verifier dispatch at the ESC-04 concurrency cap" spec already works around (its own comment: "the suite manager's own TaskReconciler can interleave with this direct Reconcile call around the executor-Job completion edge, yielding a transient zero-requeue pass") and that STATE.md tracks as `level_verify_dispatch_test.go:682`'s "Eventually-wrap advisory." Confirmed NOT caused by this plan's diff: the identical failure mode (`Running` vs `Verifying`) struck an UNMODIFIED Phase-51 spec (`task_verify_dispatch_test.go:517`, predates this plan) in one of several repeated runs under system load.
- **Fix:** Wrapped both new specs' post-`completeExecutorJob` reconcile+assert in the SAME `Eventually`-retry idiom the existing cap-hit spec already uses. Confirmed stable across 3 consecutive focused runs after the fix (0 failures), vs. 2/6 runs failing before it.
- **Files modified:** `internal/controller/task_verify_dispatch_test.go`
- **Verification:** `go test ./internal/controller/... -args --ginkgo.focus 'VerifierDispatch|VerifyPanelDispatch'` — 10/10 specs green across 3 repeated runs.
- **Committed in:** `8a088a93` (Task 2 feat commit)

---

**Total deviations:** 4 auto-fixed (1 missing-critical-functionality collision fix, 3 bug/lint fixes)
**Impact on plan:** Deviation 1 is required for the plan's own must_have ("distinct rendered prompts per seat") to be true at runtime, not just at the Go Job-spec level — without it, a real K-panel dispatch on a cluster would silently defeat the whole phase's adversarial-diversity purpose. Deviations 2-4 are hygiene/lint/flake-hardening required for the plan's own acceptance criteria (`go vet`/`golangci-lint` clean, non-vacuous Ginkgo focus green). No scope creep beyond what Tasks 1-2 specified functionally.

## Issues Encountered

- **Pre-existing, unrelated `make lint` failure** — `internal/subagent/anthropic/subagent.go:465` (`goconst`: `"planner"` string appears 6+ times). Confirmed via `git diff --stat` that this file is untouched by any of this plan's 5 commits, and reproduced independently via the pre-built `bin/golangci-lint` binary on that package alone. Logged to `deferred-items.md`, not fixed (out of scope).
- **Pre-existing, tracked `project_boundary_push` envtest flake** — `go test ./internal/controller/...` (full package, no focus filter) intermittently times out at `project_boundary_push_test.go:685` (unrelated Eventually assertion). Reproduced twice across two independent full-package runs (325/326 both times, same spec both times). Already listed as a carried-forward deferred item in `.planning/PROJECT.md`'s Phase 57.1 close note (dated the session immediately before this phase started). Logged to `deferred-items.md`, not fixed (out of scope). The plan's own targeted verification (`--ginkgo.focus 'VerifierDispatch|VerifyPanelDispatch'`) is 10/10 green across repeated runs, and the full package is green except this one unrelated spec.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness
- Plan 58-04 (the BACKWARD half — `handleVerifierCompletion` reading K seat verdicts and folding via `reduceGateDecisions`) can build directly on this plan's `dispatchVerifyPanel`/`owner.LabelVerifySeat` stamps and 58-02's `ReadVerifierPanelOut`.
- `podjob.BuildOptions.EnvelopeSeatSuffix` and `TIDE_ENVELOPE_PATH` are proven-correct, tested contracts any future K-seat (or other same-parent-UID concurrent-pod) dispatch shape can reuse without re-discovering the collision.
- No blockers. `go test ./internal/controller/... -args --ginkgo.focus 'VerifierDispatch|VerifyPanelDispatch'` and `go test ./internal/dispatch/podjob/...` both fully green; `golangci-lint run ./internal/controller/... ./internal/dispatch/podjob/...` 0 issues. Two unrelated pre-existing issues logged to `deferred-items.md` (not blockers for this plan).

## Self-Check: PASSED

All 5 created/modified source+test files, `deferred-items.md`, and this
SUMMARY.md confirmed present on disk (`FOUND` for all 7 paths). All 5 task
commits (`c6a17d03`, `c91c5f75`, `25ea896e`, `8f754ba2`, `8a088a93`)
confirmed present in `git log --oneline --all`.

---
*Phase: 58-adversarial-verification-judge-panel-at-verify-seams*
*Completed: 2026-08-01*
