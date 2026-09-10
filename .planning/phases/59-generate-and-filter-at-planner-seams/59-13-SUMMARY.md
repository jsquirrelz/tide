---
phase: 59-generate-and-filter-at-planner-seams
plan: 13
subsystem: orchestration
tags: [tidepool, generate-and-filter, escalation, loop-policy, reporter, prompt-delivery, kubernetes-controller]

# Dependency graph
requires:
  - phase: 59-generate-and-filter-at-planner-seams
    provides: "D-07 zero-clear routing (routeFilterZeroClear/exhaustFilterZeroClear, plan 59-08), the generate-filter round trigger + hosting chain (plan 59-07), and the 59-12 live billable proof that surfaced both defects this plan closes"
provides:
  - "exhaustFilterHardFail + shared escalateFilterSeamExhausted helper: a hard-failed generate-and-filter round (regen or original, 0/N) now escalates its seam through the existing onExhaustion path instead of parking forever with no terminal state"
  - "GenerateFilterRequest.Prompt + rungSeamGenerateFilterPrompt: the round's candidate decomposition prompt rides inline on the request/seam object instead of depending on an externally-staged PVC file"
  - "ExpandTidepool(..., opts ...ExpandTidepoolOption) with WithPromptWriter/FilesystemPromptWriter: the in-namespace reporter Job can now write generate-filter/<round>/prompt.md from that inline content at expansion time"
  - "generate-filter-fixture redesigned: the racy seed-prompt-job.yaml external staging Job is gone; both legs carry their prompt inline on the applied/emitted objects"
affects: [59-generate-and-filter-at-planner-seams re-verify, any future plan rerouting expandConfigDeclaredTidepool's manager-triggered round materialization through an in-namespace Job]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Shared escalation helper: exhaustFilterZeroClear and exhaustFilterHardFail both route through ONE escalateFilterSeamExhausted body (exhaustVerifyLoop -> ExitEscalated patch -> failTidepoolGroup) rather than duplicating the D-07 onExhaustion sequence per caller."
    - "Functional-options backward compatibility: ExpandTidepool/MaterializeChildCRDs grew a variadic opts tail so every pre-existing call site (including the Manager's cross-namespace-unsafe path) compiles and behaves byte-identically with zero opts, while the one caller with real PVC access (cmd/tide-reporter) opts in."
    - "Inline-prompt-first, SharedContext-fallback: rungSeamGenerateFilterPrompt tries the explicit GenerateFilterRequest.Prompt first, falling back to the seam object's own SharedContext — letting a real planner's ALREADY-EXISTING emission channel (D-05/D-07's byte-identical SharedContext stamp) supply round content with zero prompt-template changes."

key-files:
  created: []
  modified:
    - internal/controller/tidepool.go
    - internal/controller/tidepool_filter_test.go
    - internal/controller/hosting_chain.go
    - internal/controller/task_controller.go
    - internal/reporter/materialize.go
    - internal/reporter/materialize_test.go
    - cmd/tide-reporter/main.go
    - api/v1alpha3/task_types.go
    - test/integration/kind/testdata/generate-filter-fixture/hierarchy.yaml
    - test/integration/kind/testdata/generate-filter-fixture/namespace.yaml
    - .planning/phases/59-generate-and-filter-at-planner-seams/59-VALIDATION.md
    - config/crd/bases/tideproject.k8s_{milestones,phases,plans}.yaml
    - charts/tide-crds/templates/{milestone,phase,plan}-crd.yaml

key-decisions:
  - "A hard-failed round (0/N, no verdicts at all) is treated as exhausted immediately — no regen lap fires for it, since it has zero findings to feed back, even when loop-policy iterations remain."
  - "The inline prompt carrier is GenerateFilterRequest.Prompt (new, optional field) with a fallback to the seam object's own pre-existing SharedContext field, rather than inventing a second, parallel channel."
  - "ExpandTidepool's PVC write is opt-in via a functional option (WithPromptWriter), never unconditional — the Manager's config-declared/regen expansion path (task_controller.go) has no PVC mount for any project namespace and must stay a pure no-op there."

patterns-established:
  - "Escalation-vs-regeneration split at checkTidepoolReduceReadiness's groupFailed branch: task.Spec.Tidepool.Reduce.Strategy==filter && Tidepool.Rung != \"\" routes to the seam-aware path; everything else keeps the pre-existing bare failTidepoolGroup terminal, unchanged."

requirements-completed: [FAN-04]

# Metrics
duration: 67min
completed: 2026-08-02
---

# Phase 59 Plan 13: D-07 Regen Hard-Fail Escalation + Generate-Filter Prompt Delivery Summary

**Closes both live-discovered defects from the 59-12 billable proof: a hard-failed generate-and-filter round now escalates its seam through the existing onExhaustion path instead of parking forever, and the round's candidate prompt now rides inline with the request instead of depending on an externally-staged PVC file that structurally could never win the race against the round firing on the seam's own first reconcile.**

## Performance

- **Duration:** ~67 min (2026-08-02 16:34 -> 17:41)
- **Tasks:** 2/2 completed
- **Files modified:** 18 (15 code/fixture + CRD/chart regen + the phase traceability map)

## Accomplishments

- A hard-failed generate-and-filter round (regen OR original, 0/N succeeded) now reaches a terminal, operator-visible escalation (VerifyHalted+ExitEscalated, or AwaitingApproval under requireApproval) — never a silent no-terminal park, never APPROVED — proven RED-first against the exact live incident from RESULT.md's "Root cause #2".
- Extracted the D-07 escalation body shared between the pre-existing zero-clear exhaustion path and the new hard-fail path into one helper (`escalateFilterSeamExhausted`), so the two callers can never drift.
- Exactly-once WINNER settlement is provably unchanged: `task_controller.go`'s `handleTidepoolFilterCompletion`/`TidepoolWinnerSettledUID` guard is untouched by the escalation fix (its own diff is a one-line, unrelated compile fix for Task 2's new `ExpandTidepool` error return).
- The generate-and-filter round's candidate prompt now rides inline on the request (leg A) or the seam's own SharedContext (leg B, a real planner's existing emission channel) — `ExpandTidepool` writes it to the PVC at expansion time when a caller supplies real filesystem access (the in-namespace `tide-reporter` Job), eliminating the racy external staging Job class the fixture previously depended on.
- `test/integration/kind/testdata/generate-filter-fixture/` no longer contains or references `seed-prompt-job.yaml`; both legs' apply-order collapses (leg A: 5 steps -> 4; leg B: 7 steps -> 5).

## Task Commits

1. **Task 1: Escalate a hard-failed generate-and-filter round through the seam onExhaustion path (RED-first)** - `56f0fae1` (test), `80570e61` (fix)
2. **Task 2: Deliver the round candidate prompt inline + refresh the fixture + traceability map** - `3ed6d7b8` (feat)

_Task 1 was TDD (`tdd="true"`): the incident test (`TestGenerateFilterRegenHardFail_PlanSeam_EscalatesSeam`) and its siblings were confirmed FAILING against the pre-fix binary before the GREEN commit landed._

## Files Created/Modified

- `internal/controller/tidepool.go` - `exhaustFilterHardFail`, `escalateFilterSeamExhausted`, `rungSeamGenerateFilterPrompt`, `buildRegenerationSharedContext`; `checkTidepoolReduceReadiness`'s groupFailed branch now routes Rung-carrying filter-strategy failures through the new escalation path
- `internal/controller/tidepool_filter_test.go` - RED-first incident test, original-round-hard-fail variant, non-filter/Rung-empty scope guard, re-reconcile idempotency test
- `internal/controller/hosting_chain.go` - `triggerGenerateFilterRound`'s seed now stamps `SharedContext` from `rungSeamGenerateFilterPrompt(targetObj)`
- `internal/controller/task_controller.go` - `expandConfigDeclaredTidepool`'s `ExpandTidepool` call site updated for the new `(members, error)` return (mechanical; passes zero opts, stays a no-op write)
- `internal/reporter/materialize.go` - `ExpandTidepool`/`MaterializeChildCRDs`/`buildChildMembers` gain a variadic `ExpandTidepoolOption` tail; `WithPromptWriter`, `PromptWriter`, `FilesystemPromptWriter`, the `generate-filter/` PromptPath-prefix discriminator, and the `{"spec":{"prompt":...}}` write-site shape
- `internal/reporter/materialize_test.go` - three new `TestExpandTidepool` subtests (writes to workspace, no-writer no-op, non-generate-filter scope guard)
- `cmd/tide-reporter/main.go` - wires a real `FilesystemPromptWriter(cfg.Workspace)` into its `MaterializeChildCRDs` call (the one caller that genuinely runs in-namespace with PVC access)
- `api/v1alpha3/task_types.go` - `GenerateFilterRequest.Prompt` (optional, additive)
- `config/crd/bases/tideproject.k8s_{milestones,phases,plans}.yaml`, `charts/tide-crds/templates/{milestone,phase,plan}-crd.yaml` - regenerated (`make manifests && make helm-crds`), confirmed deterministic (zero incremental diff on a second run)
- `test/integration/kind/testdata/generate-filter-fixture/hierarchy.yaml` - leg A's `gf-lega-plan.spec.generateFilter.prompt` carries the decomposition instruction inline; leg B's `outcomePrompt` instructs the real phase-planner to also set the emitted Plan's `sharedContext` to the same content
- `test/integration/kind/testdata/generate-filter-fixture/namespace.yaml` - apply-order steps A3/B5 (seed-prompt staging) removed; steps renumbered
- `test/integration/kind/testdata/generate-filter-fixture/seed-prompt-job.yaml` - deleted
- `.planning/phases/59-generate-and-filter-at-planner-seams/59-VALIDATION.md` - 59-13-T1/T2 rows + Wave 0 entries added

## Decisions Made

- A hard-failed round (0/N, zero verdicts) is exhausted immediately — no regen lap, since a hard-fail has no findings to carry forward as feedback (mirrors, but is distinct from, the zero-clear path which DOES have real verdicts and may still have a bounded lap available).
- Chose `GenerateFilterRequest.Prompt` (a new optional field) + a `SharedContext` fallback over a brand-new parallel channel, so a real phase-planner's existing, already-proven-live emission capability (D-05/D-07) can supply leg B's inline content with zero prompt-template changes.
- `ExpandTidepool`'s PVC write is strictly opt-in (functional option), never unconditional — preserves the Manager's Defect #10b invariant (never write cross-namespace) while making the write real and unit-provable for the one caller that legitimately can do it.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking issue] `ExpandTidepool`'s new error return required updating its one other call site**
- **Found during:** Task 2
- **Issue:** Adding `WithPromptWriter`'s write-failure error propagation to `ExpandTidepool` required changing its return signature from `[]client.Object` to `([]client.Object, error)`. `internal/controller/task_controller.go`'s `expandConfigDeclaredTidepool` (the Manager's config-declared/regen expansion path — outside this plan's stated `files_modified` list) calls this function directly and would not compile against the new signature.
- **Fix:** Updated the one call site to handle the new error return (2-line mechanical change: `members, err := ...; if err != nil { return ..., err }`). No behavior change on that path — it passes zero opts, so the write branch never fires there and `err` is always nil in practice.
- **Files modified:** `internal/controller/task_controller.go`
- **Verification:** `go build ./...` clean; `go test ./internal/controller/...` green (including `TestHandleTidepoolFilterCompletion_ReReconcile_DoesNotResettle`, the T-52-15 settlement-guard regression); `git diff` confirms the change is scoped to that one call site, disjoint from `handleTidepoolFilterCompletion`/`TidepoolWinnerSettledUID`.
- **Committed in:** `3ed6d7b8`

**2. [Rule 2 - Missing critical functionality] Wired a real prompt writer into `cmd/tide-reporter/main.go`**
- **Found during:** Task 2
- **Issue:** `ExpandTidepool`'s new write capability is inert unless SOME caller supplies a real `PromptWriter`. The plan's file list did not name `cmd/tide-reporter/main.go`, but without wiring it there the entire mechanism would be dead code exercised only by unit tests — no real binary would ever write the prompt file.
- **Fix:** Added `reporter.WithPromptWriter(reporter.FilesystemPromptWriter(cfg.Workspace))` to the reporter's existing `MaterializeChildCRDs` call — the ONE caller in this codebase that genuinely runs in-namespace with the project PVC mounted. The change is additive and backward compatible: `FilesystemPromptWriter` mirrors `readPromptArtifact`'s own traversal-defense contract, and the write only fires for a Task carrying the `generate-filter/` PromptPath convention (every other materialized child is unaffected).
- **Files modified:** `cmd/tide-reporter/main.go`
- **Verification:** `go build ./...` clean; `go test ./cmd/tide-reporter/...` green; `golangci-lint run ./cmd/tide-reporter/...` 0 issues.
- **Committed in:** `3ed6d7b8`

### Architectural note — NOT self-fixed (documented, per Rule 4 discretion)

**A manager-triggered round's own sibling expansion still cannot write the PVC prompt file today.**

`triggerGenerateFilterRound` (hosting_chain.go) and `triggerFilterRegeneration` (tidepool.go) both create a round's seed Task directly via the K8s API from the Manager (a Plan/Phase/Milestone/Project reconciler), for BOTH legs — there is no reporter Job involved in round *triggering*. That seed Task, once created, is picked up by `TaskReconciler.Reconcile` and expanded into N sibling Tasks by `expandConfigDeclaredTidepool` (task_controller.go), which ALSO runs entirely in the Manager — direct K8s API creation, zero PVC access. `internal/reporter.MaterializeChildCRDs` (the ONE code path with real, in-namespace PVC access, now wired with `WithPromptWriter`) is reached only when a real planner emits a Task child carrying an inline `Spec.Tidepool` block in its own `out.json.ChildCRDs` — a distinct, today-unused shape from how generate-filter rounds actually trigger.

**Net effect:** the prompt content now correctly flows through the data model end-to-end (`GenerateFilterRequest.Prompt` / seam `SharedContext` -> round seed's `SharedContext`), and the WRITE mechanism (`ExpandTidepool`'s `WithPromptWriter`) is real, unit-proven, and wired live in `cmd/tide-reporter`. But a manager-triggered round's own PVC prompt file is still not written by any code path today — the same structural gap RESULT.md's "Root cause #1" describes, just narrowed from "nothing ever writes it" to "the one caller with PVC access is ready, but round-trigger creation doesn't route through it yet."

**Why not fixed here:** rerouting `expandConfigDeclaredTidepool`'s round-specific sibling creation through an in-namespace Job (mirroring `ensureRungWinnerCarried`'s existing dispatch-and-park pattern in tidepool.go) is a genuine new Job-dispatch/park state machine — Rule 4 territory (new infrastructure), and outside this plan's stated file boundary (`cmd/tide-reporter/main.go`'s CLI surface would need a new mode; `task_controller.go`'s expansion flow would need a fundamentally different shape, not a signature fix). Task 1's escalation fix means this residual gap is no longer silent: a round whose siblings can't find their prompt hard-fails 0/N and now cleanly escalates its seam instead of parking forever.

**Recommendation for a follow-up plan:** dispatch a small in-namespace Job at round-trigger time (reusing `BuildReporterJob`/`ReporterOptions`) that writes the prompt file via the now-existing `ExpandTidepool`/`WithPromptWriter` machinery, gating sibling creation on that Job's completion — the same shape `ensureRungWinnerCarried` already uses for winner materialization.

## Threat Flags

None. All four `<threat_model>` dispositions (T-59-13-01..04, fail-open escalation / double-settlement / DoS-stall / prompt-content disclosure) were addressed exactly as scoped — no new trust boundary or unmitigated surface was introduced. The inline prompt content flows through the SAME PromptPath candidates already read; no new network endpoint, auth path, or schema change at a trust boundary was added.

## Known Stubs

None introduced by this plan. The residual gap documented above (manager-triggered round PVC writes) is a pre-existing structural limitation this plan narrows but does not fully close — not a stub this plan introduced.

## Self-Check: PASSED

- `internal/controller/tidepool.go` — FOUND
- `internal/controller/tidepool_filter_test.go` — FOUND
- `internal/controller/hosting_chain.go` — FOUND
- `internal/controller/task_controller.go` — FOUND
- `internal/reporter/materialize.go` — FOUND
- `internal/reporter/materialize_test.go` — FOUND
- `cmd/tide-reporter/main.go` — FOUND
- `api/v1alpha3/task_types.go` — FOUND
- `test/integration/kind/testdata/generate-filter-fixture/hierarchy.yaml` — FOUND
- `test/integration/kind/testdata/generate-filter-fixture/namespace.yaml` — FOUND
- `test/integration/kind/testdata/generate-filter-fixture/seed-prompt-job.yaml` — CONFIRMED REMOVED
- `.planning/phases/59-generate-and-filter-at-planner-seams/59-VALIDATION.md` — FOUND (59-13-T1/T2 rows present)
- Commit `56f0fae1` — FOUND in `git log --oneline --all`
- Commit `80570e61` — FOUND in `git log --oneline --all`
- Commit `3ed6d7b8` — FOUND in `git log --oneline --all`
