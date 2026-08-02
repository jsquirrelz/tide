---
phase: 59-generate-and-filter-at-planner-seams
plan: 14
subsystem: orchestration
tags: [tidepool, generate-and-filter, reporter, prompt-delivery, kubernetes-controller, dispatch-gate]

# Dependency graph
requires:
  - phase: 59-generate-and-filter-at-planner-seams
    provides: "59-13's GenerateFilterRequest.Prompt inline-prompt data model, ExpandTidepool/WithPromptWriter/FilesystemPromptWriter write machinery, and the residual-gap documentation naming exactly this fix"
provides:
  - "ensureRoundPromptWritten + escalateRoundPromptWriteFailure (tidepool.go): a structural spawn-and-park gate mirroring ensureRungWinnerCarried — a generate-and-filter round's siblings cannot be created until an in-namespace prompt-writer Job has Succeeded"
  - "BuildReporterJob WriteRoundPrompt shape + RoundPromptWriterJobNameFor (reporter_jobspec.go): a fourth reporter Job shape, distinct name namespace from materialization/trace-only/winner-carry"
  - "cmd/tide-reporter --write-round-prompt/--round-task-name mode: Gets the round's own seed Task and writes its inline prompt via the existing WriteRoundPrompt/FilesystemPromptWriter machinery"
  - "reporter.WriteRoundPrompt(base, w) (materialize.go): the write-site logic extracted out of ExpandTidepool into its own exported, independently callable, size-capped function"
affects: [59-generate-and-filter-at-planner-seams re-verify, the generate-filter-fixture's LEG A/B live billable proof (59-12), any future manager-triggered dispatch of an in-namespace reporter Job before sibling materialization]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Structural sibling-creation gate at the single expansion funnel: expandConfigDeclaredTidepool is the ONE code path that materializes round siblings for all three trigger paths (seam-triggered, config-declared, regeneration) — gating there closes all three with one mechanism, mirroring the codebase's existing 'one funnel, one fix' precedent (57-19's winner-carry gate at ensureRungWinnerCarried)."
    - "Synthetic-object resolver reuse: escalateRoundPromptWriteFailure feeds resolveRungWinnerParent a throwaway *Task carrying only {Namespace, Spec.Rung, Spec.PlanRef} — the seed's own Tidepool.Rung/PlanRef fields, mirrored onto the synthetic object's TOP-LEVEL Spec fields the resolver actually reads — avoiding a second seam-resolution implementation."
    - "Defense-in-depth size cap enforced at the write site, not just the materialize pre-flight: WriteRoundPrompt independently re-checks maxSharedContextBytes so a caller that bypasses MaterializeChildCRDs (a manager-triggered round's direct Task Create) is still bounded by the same 64 KiB ceiling the threat model claims for both legs."

key-files:
  created: []
  modified:
    - internal/controller/reporter_jobspec.go
    - internal/controller/tidepool.go
    - internal/controller/task_controller.go
    - internal/controller/tidepool_filter_test.go
    - internal/reporter/materialize.go
    - internal/reporter/materialize_test.go
    - cmd/tide-reporter/main.go
    - cmd/tide-reporter/main_test.go
    - test/integration/kind/testdata/generate-filter-fixture/namespace.yaml
    - .planning/phases/59-generate-and-filter-at-planner-seams/59-VALIDATION.md

key-decisions:
  - "The write-round-prompt Job's Args carry --parent-namespace (an existing, already-registered flag) alongside --write-round-prompt/--round-task-name, but NOT --parent-name/--parent-kind — the mode resolves the seed Task by name+namespace only, never materializes against a parent CR."
  - "ExpandTidepool's inline-prompt write block was extracted into an exported reporter.WriteRoundPrompt(base, w) function that both ExpandTidepool and the new reporter mode call — one write-site implementation, two callers, rather than duplicating the marshal/write logic in cmd/tide-reporter."
  - "The maxSharedContextBytes (64 KiB) etcd-DoS cap is now enforced INSIDE WriteRoundPrompt itself (Rule 2 self-review addition), not only in MaterializeChildCRDs' pre-flight loop — a manager-triggered round's seed never passes through MaterializeChildCRDs, so without this the write path was bounded only by etcd's ambient ~1.5 MiB object ceiling, not the intended screen the threat model claims."

patterns-established:
  - "A fourth BuildReporterJob dispatch shape (WriteRoundPrompt) joins TraceOnly/materialization/WinnerCarry — each keyed on a mutually-exclusive opts field with its own distinct Job-name namespace, selected via a switch (not chained if/else) in the Args-construction site."

requirements-completed: [FAN-04]

# Metrics
duration: ~35min
completed: 2026-08-02
---

# Phase 59 Plan 14: In-Namespace Round Prompt-Writer Job Summary

**A generate-and-filter round's candidate siblings can no longer be created until an in-namespace prompt-writer Job has actually written the round's prompt.md to the project PVC — closing RESULT.md's "Root cause #1" for the one trigger shape (manager-triggered: seam/config-declared/regeneration) that 59-13 left open, proven RED-first against the exact live incident.**

## Performance

- **Duration:** ~35 min
- **Tasks:** 2/2 completed
- **Files modified:** 10

## Accomplishments

- A manager-triggered generate-and-filter round (seam-triggered, config-declared, or regeneration — all three funnel through `expandConfigDeclaredTidepool`) now dispatches an in-namespace `tide-reporter-roundprompt-<seedUID>` Job that writes `generate-filter/<round>/prompt.md` to the project PVC BEFORE any candidate sibling Task is created — the exact "no such file or directory" 0/N class RESULT.md's "Root cause #1" describes is eliminated by construction, proven against the pre-fix binary (siblings created immediately, zero writer Job) before the fix landed.
- The gate is structural, not timing: siblings are a precondition on the writer Job reaching `Succeeded` — a candidate cannot dispatch and read a not-yet-written prompt because it does not exist yet either.
- A failed prompt-writer Job routes the owning seam through 59-13's existing `escalateFilterSeamExhausted` onExhaustion path — `VerifyHalted`+`ExitEscalated` (plan default) or `AwaitingApproval` (requireApproval policy), never a silent park, never `ExitApproved`/`Succeeded`.
- `pickFilterWinner`, `ensureRungWinnerCarried`, `handleTidepoolFilterCompletion`/`TidepoolWinnerSettledUID`, and salvage are provably untouched (`git diff` shows zero deletions in `tidepool.go` beyond the new functions); no `api/v1alpha3` schema change, `make manifests` has nothing to regenerate.
- `cmd/tide-reporter`'s `--write-round-prompt` mode reuses the SAME `WriteRoundPrompt`/`FilesystemPromptWriter` write machinery 59-13 built and unit-proved, extracted into its own exported function so `ExpandTidepool` and the new CLI mode share one implementation.
- Self-review (Rule 2) closed a gap between the plan's own threat model and the actual write path: a manager-triggered round's `SharedContext` never passes through `MaterializeChildCRDs`' size-cap pre-flight, so `WriteRoundPrompt` now independently enforces the same 64 KiB `maxSharedContextBytes` ceiling before every write.

## Task Commits

1. **Task 1: Gate round sibling creation on an in-namespace prompt-writer Job; escalate a failed writer (RED-first)** - `c6a78a7d` (test), `58639b44` (fix)
2. **Task 2: The tide-reporter --write-round-prompt mode writes the seed's prompt; refresh fixture note + traceability map** - `4365eb79` (test), `2cfb4c30` (feat)
3. **Self-review deviation: enforce maxSharedContextBytes on WriteRoundPrompt's write path** - `cc3b4c4f` (fix)

_Both Task 1 and Task 2 are TDD (`tdd="true"`): each task's new tests were confirmed FAILING against the pre-fix binary (Task 1: siblings created immediately with no writer Job; Task 2: `go build` failure — the new `reporterConfig` fields/flags do not exist yet) before their respective GREEN commit landed._

## Files Created/Modified

- `internal/controller/reporter_jobspec.go` - `ReporterOptions.WriteRoundPrompt`/`RoundTaskName`, `RoundPromptWriterJobNameFor`, `BuildReporterJob`'s new Args branch (switch-based, mutually exclusive with TraceOnly/materialization/WinnerCarry) and job-name selection
- `internal/controller/tidepool.go` - `promptWriteResult` enum, `ensureRoundPromptWritten` (mirrors `ensureRungWinnerCarried`'s spawn-and-park shape), `escalateRoundPromptWriteFailure` (feeds a synthetic Task into `resolveRungWinnerParent`, routes through `escalateFilterSeamExhausted`)
- `internal/controller/task_controller.go` - `generateFilterPromptPathPrefix` const + `isGenerateFilterRoundTask` discriminator; `expandConfigDeclaredTidepool` gates on `ensureRoundPromptWritten` right after the parent-Plan Get, before building `base`
- `internal/controller/tidepool_filter_test.go` - `TestRoundPromptWriterGate_SeedDoesNotExpandUntilWriterSucceeds` (the incident), `TestRoundPromptWriterGate_WriterFailureEscalatesSeam`, `TestRoundPromptWriterGate_ReReconcileIdempotent`, `TestExpandConfigDeclared_NonRoundTidepool_NoWriterGate` (scope guard, 3 subtests)
- `internal/reporter/materialize.go` - `ExpandTidepool`'s inline write block extracted into exported `WriteRoundPrompt(base, w)`; the function now also enforces `maxSharedContextBytes`
- `internal/reporter/materialize_test.go` - new `TestExpandTidepool` subtest asserting an oversized `SharedContext` is rejected before any write
- `cmd/tide-reporter/main.go` - `--write-round-prompt`/`--round-task-name` flags, the self-contained write-round-prompt mode branch, `buildReporterClient` (extracted, shared with the combined-materialization path)
- `cmd/tide-reporter/main_test.go` - `TestRunWriteRoundPrompt` (write success, empty-SharedContext-still-writes, missing-flag/missing-Task fail-closed cases), `TestParseFlagsWriteRoundPrompt` (Args round-trip against `BuildReporterJob`'s literal emitted Args)
- `test/integration/kind/testdata/generate-filter-fixture/namespace.yaml` - header note + corrected A3 attribution: the round now self-stages its prompt via the in-namespace writer Job dispatched at round-trigger, not at planner-materialization time as the pre-59-14 comment implied
- `.planning/phases/59-generate-and-filter-at-planner-seams/59-VALIDATION.md` - 59-14-T1/T2 rows at Wave 10 + Wave 0 entries

## Decisions Made

- The write-round-prompt Job's Args reuse the existing `--parent-namespace` flag (already registered for the materialization/trace-only shapes) rather than inventing a new flag, since the seed Task's namespace resolution needs is identical.
- `WriteRoundPrompt`'s size-cap check was added directly to the extracted function rather than left only in `MaterializeChildCRDs`, so the SAME ceiling the plan's own threat model claims for "the content" applies uniformly to both the planner-emitted (LEG B) and manager-triggered (LEG A) legs.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 2 - Missing critical functionality] Enforced `maxSharedContextBytes` inside `WriteRoundPrompt` itself**
- **Found during:** Self-review after Task 2's GREEN commit
- **Issue:** The plan's own `<threat_model>` (T-59-14-01) claims "the content is size-capped at maxSharedContextBytes (64 KiB) at materialize time" as part of its stated mitigation. That check lives in `MaterializeChildCRDs`' pre-flight loop — but a manager-triggered round's seed Task is created directly by `triggerGenerateFilterRound`/`triggerFilterRegeneration` (`r.Create(ctx, seed)`), never routed through `MaterializeChildCRDs` at all. Without an independent check, the write-round-prompt path for a config-declared/regen round was bounded only by etcd's ambient ~1.5 MiB object ceiling on the Task CRD, not the intended 64 KiB screen the threat model asserts.
- **Fix:** `WriteRoundPrompt` now rejects an oversized `SharedContext` before any write, mirroring `MaterializeChildCRDs`' existing check (same constant, same error shape).
- **Files modified:** `internal/reporter/materialize.go`, `internal/reporter/materialize_test.go`
- **Verification:** `go test ./internal/reporter/... -run TestExpandTidepool` green — new oversized-SharedContext subtest passes, all seven pre-existing subtests unaffected.
- **Committed in:** `cc3b4c4f`

---

**Total deviations:** 1 auto-fixed (1 missing critical functionality)
**Impact on plan:** Closes a gap between the plan's own stated threat-model mitigation and the actual implementation. No scope creep — the fix lives entirely inside a function this plan already created.

## Issues Encountered

None beyond the deviation above. Both tasks' RED-first proofs required reverting the just-written GREEN implementation files via `git checkout -- <file>` (no commits yet existed at that point, so this discarded only uncommitted in-session edits), confirming the new tests genuinely failed against the pre-fix binary, then re-applying the identical GREEN edits before committing — standard TDD hygiene, not a defect.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- Both prior documented gaps in the generate-and-filter round's prompt-delivery chain (59-13's "Root cause #1" residual) are now closed: the write mechanism (59-13) and the manager-triggered dispatch of that mechanism (59-14) both exist and are unit-proven.
- The `generate-filter-fixture`'s LEG A (config-declared) is the fixture most directly exercised by this fix — its own header now correctly documents the mechanism; a live billable re-lap (59-12's own Task 2, previously blocked exactly by this gap per 59-13's lap-3 re-verification) can now proceed without hitting the "no such file or directory" class.
- `internal/controller`'s Ginkgo envtest suite (`TestControllers`) could not be run in this sandbox (missing `/usr/local/kubebuilder/bin/etcd` — a pre-existing, environment-only limitation unrelated to this diff); the plan's own package-scoped `go test ./internal/controller/... -run <pattern>` verification (the acceptance-criteria-mandated command) ran clean. A full `make test-int` pass is recommended before the phase re-verify, per the phase's own `59-VALIDATION.md` sampling cadence.

## Threat Flags

None. All four `<threat_model>` dispositions (T-59-14-01 write-content safety, T-59-14-02 structural gate, T-59-14-03 fail-closed escalation, T-59-14-04 winner/settlement isolation) were addressed as scoped — T-59-14-01's stated size-cap mitigation is now literally true for both legs (see Deviations above). No new trust boundary, network endpoint, auth path, or schema change was introduced; the writer Job writes to the SAME `generate-filter/<round>/prompt.md` path candidates already read.

## Known Stubs

None introduced by this plan.

## Self-Check: PASSED

- `internal/controller/reporter_jobspec.go` — FOUND
- `internal/controller/tidepool.go` — FOUND
- `internal/controller/task_controller.go` — FOUND
- `internal/controller/tidepool_filter_test.go` — FOUND
- `internal/reporter/materialize.go` — FOUND
- `internal/reporter/materialize_test.go` — FOUND
- `cmd/tide-reporter/main.go` — FOUND
- `cmd/tide-reporter/main_test.go` — FOUND
- `test/integration/kind/testdata/generate-filter-fixture/namespace.yaml` — FOUND
- `.planning/phases/59-generate-and-filter-at-planner-seams/59-VALIDATION.md` — FOUND (59-14-T1/T2 rows present)
- Commit `c6a78a7d` — FOUND in `git log --oneline --all`
- Commit `58639b44` — FOUND in `git log --oneline --all`
- Commit `4365eb79` — FOUND in `git log --oneline --all`
- Commit `2cfb4c30` — FOUND in `git log --oneline --all`
- Commit `cc3b4c4f` — FOUND in `git log --oneline --all`

---
*Phase: 59-generate-and-filter-at-planner-seams*
*Completed: 2026-08-02*
