---
phase: 62-oversight-command-surface-full-loop-observability-provenance
plan: 16
subsystem: infra
tags: [opentelemetry, oversight, kubernetes-operator, controller-runtime, phoenix, otelai]

# Dependency graph
requires:
  - phase: 62-oversight-command-surface-full-loop-observability-provenance
    provides: "D-16 retroactive oversight-span emitter (synthesizeOversightSpan, oversight_span.go) covering cull/rescope/budget; the 62-14 live proof that found the resume gap"
provides:
  - "BudgetResumeSpanKey durable exactly-once marker on Milestone/PhaseStatus"
  - "emitBudgetResumeSpanIfNeeded manager-side resume-edge span emitter"
  - "tide.oversight.verb:resume now returns a real Phoenix result instead of empty"
affects: [63-*, any future phase touching oversight_span.go, budget_envelope.go, or docs/observability.md's Phoenix recipes]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Manager-side retroactive span emission for a CLI-only state transition: the CLI clears a condition + stamps an annotation, the manager detects the resulting steady state one reconcile later and mints the span — never give a short-lived CLI process its own OTel exporter"
    - "Kind-agnostic re-Get without a second type switch: DeepCopyObject() on the already-typed node produces a fresh object of the correct concrete type for client.Get, then the SAME accessor-resolving switch (resolveBudgetEnvelopeAccessor) is called again on the re-Got object to reach its status field pointer"

key-files:
  created:
    - internal/controller/oversight_resume_span.go
    - internal/controller/oversight_resume_span_test.go
  modified:
    - api/v1alpha3/milestone_types.go
    - api/v1alpha3/phase_types.go
    - config/crd/bases/tideproject.k8s_milestones.yaml
    - config/crd/bases/tideproject.k8s_phases.yaml
    - charts/tide-crds/templates/milestone-crd.yaml
    - charts/tide-crds/templates/phase-crd.yaml
    - internal/controller/budget_envelope.go
    - internal/controller/milestone_controller.go
    - internal/controller/phase_controller.go
    - docs/observability.md

key-decisions:
  - "D-62-16a honored: no OTel exporter added to cmd/tide; the manager mints the span retroactively at the next reconcile after the CLI's condition-clear"
  - "D-62-16b honored: BudgetResumeSpanKey is a status field (not an annotation), following the CullCascadeKey/CullRefundKey/{Level}SpanEmittedUID convention exactly"
  - "D-62-16c honored: mark-then-emit under retry.RetryOnConflict, mirroring the PhaseSpanEmittedUID idiom in phase_controller.go's handleJobCompletion — a crash between stamp and emission loses at most one span, never duplicates one"
  - "Deviation (Rule 3 - blocking issue): budget_envelope.go was not in the plan's declared files_modified frontmatter list, but the plan's own action text requires extending budgetEnvelopeAccessor with a resumeSpanKey pointer to avoid a second parallel type switch — edited it to honor the explicit instruction rather than duplicate the switch elsewhere"

patterns-established:
  - "A CLI-only state transition gets its audit span retroactively from the manager at the next reconcile, never from the CLI itself — extends the D-16 family (cull/rescope/budget/resume all now share this shape for resume specifically)"

requirements-completed: [OVR-03, OBS-06]

# Metrics
duration: ~45min
completed: 2026-08-07
---

# Phase 62 Plan 16: Manager-Side `tide resume` Oversight Span Summary

**Closes the 62-14 live-proof gap (defect #3): `tide resume <kind>/<name>` now emits exactly one `oversight.resume` span per resume instant, minted by the manager at the reconcile following the CLI's condition-clear — never by adding an OTel exporter to `cmd/tide`.**

## Performance

- **Duration:** ~45 min
- **Tasks:** 2/2 completed
- **Files modified:** 12 (2 created, 10 modified)

## Accomplishments

- `BudgetResumeSpanKey` durable exactly-once marker added to `MilestoneStatus`/`PhaseStatus`, following the `CullCascadeKey`/`CullRefundKey`/`{Level}SpanEmittedUID` house convention exactly (`"<nodeUID>-<AnnotationBudgetEnvelopeResumedAt value>"`); CRD bases, RBAC, and both chart CRD templates regenerated with zero drift.
- `emitBudgetResumeSpanIfNeeded` (`internal/controller/oversight_resume_span.go`) detects the resume edge — `AnnotationBudgetEnvelopeResumedAt` present AND `ConditionBudgetExhausted` no longer `True` — and mark-then-emits via the existing `synthesizeOversightSpan`, wired into both the Milestone and Phase reconcilers as step 4e (immediately after the existing budget-envelope evaluation, gated only on the annotation).
- Seven `TestEmitBudgetResumeSpan_*` deterministic tests (RED-first) cover the happy path, idempotent second reconcile, still-parked no-op, never-resumed no-op, fresh-resume-after-repark (key advances, new span), unsupported-kind no-op, and unresolvable-Project no-op.
- `docs/observability.md`'s `resume` gap caveat replaced with the working `tide.oversight.verb:resume` recipe.
- No live cluster leg (D-62-16e, honored) — this plan never touched a kind cluster, leaving the constrained VM free for sibling plan 62-15's live lap.

## Task Commits

1. **Task 1: BudgetResumeSpanKey status marker on Milestone and Phase, with generated manifests** - `23b67682` (feat)
2. **Task 2 (RED): failing tests for the resume-span emitter** - `c35e346c` (test)
2. **Task 2 (GREEN): emitter implementation + reconciler wiring + docs** - `133dba36` (feat)

**Plan metadata:** (this SUMMARY commit, to follow)

## Files Created/Modified

- `api/v1alpha3/milestone_types.go` / `api/v1alpha3/phase_types.go` - `BudgetResumeSpanKey` status field
- `config/crd/bases/tideproject.k8s_milestones.yaml` / `_phases.yaml`, `charts/tide-crds/templates/{milestone,phase}-crd.yaml` - regenerated CRD schema for the new field
- `internal/controller/oversight_resume_span.go` - `emitBudgetResumeSpanIfNeeded`, the manager-side resume-edge detector and one-shot emitter
- `internal/controller/oversight_resume_span_test.go` - the seven deterministic span-emission tests
- `internal/controller/budget_envelope.go` - `budgetEnvelopeAccessor` extended with a `resumeSpanKey *string` pointer (reused by the emitter's mark-then-emit re-Get, avoiding a second type switch)
- `internal/controller/milestone_controller.go` / `phase_controller.go` - new step 4e calling the emitter
- `docs/observability.md` - resume recipe replaces the former gap caveat

## Decisions Made

- Manager-side emission, no CLI OTel exporter (D-62-16a) — verified via `grep -rn "go.opentelemetry.io" cmd/tide/ | grep -v _test` returning nothing.
- Status-field marker, not an annotation (D-62-16b) — matches every other span-emission idempotency marker in this codebase.
- Mark-then-emit under `retry.RetryOnConflict` (D-62-16c) — mirrors `PhaseSpanEmittedUID`'s exact idiom; a crash loses at most one span, never duplicates.
- Kind-agnostic re-Get via `node.DeepCopyObject()` rather than a second Milestone/Phase type switch — reuses `resolveBudgetEnvelopeAccessor`'s own switch for both the initial read and the post-Get stamp, honoring the plan's explicit "extend that accessor... rather than adding a second parallel switch" instruction.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] `internal/controller/budget_envelope.go` edited despite being absent from the plan's `files_modified` frontmatter list**
- **Found during:** Task 2 (implementing `emitBudgetResumeSpanIfNeeded`)
- **Issue:** The plan's action text explicitly instructs: "Reach the field through a small type switch over Milestone/Phase, in the same shape `resolveBudgetEnvelopeAccessor` uses — extend that accessor with the key pointer rather than adding a second parallel switch." Honoring this literally requires editing `budgetEnvelopeAccessor`/`resolveBudgetEnvelopeAccessor` in `budget_envelope.go`, which the plan's frontmatter `files_modified` list omits.
- **Fix:** Added a `resumeSpanKey *string` field to `budgetEnvelopeAccessor` and populated it in both switch arms of `resolveBudgetEnvelopeAccessor`. This is the minimal change the plan's own text calls for; not extending the accessor would have forced a second parallel type switch inside `oversight_resume_span.go`, directly contradicting the action text.
- **Files modified:** `internal/controller/budget_envelope.go`
- **Verification:** `go test ./internal/controller/...` green (full package, including all pre-existing `budget_envelope_test.go` cases); `make lint` clean.
- **Committed in:** `133dba36` (Task 2 GREEN commit)

**2. [Rule 3 - Blocking] `cmd/tide-demo-init/fixture/` materialized before `go build ./...`**
- **Found during:** Task 1 verification (`go build ./...`)
- **Issue:** `go build ./...` failed with `pattern all:fixture: no matching files found` in `cmd/tide-demo-init/main.go` — a pre-existing, gitignored, build-time-generated directory (documented in `.gitignore` per "D-B3 MEDIUM-11 lock"), unrelated to this plan's changes.
- **Fix:** Ran `make demo-fixture` (`go generate ./cmd/tide-demo-init/...`) to materialize the directory locally so the full-repo `go build ./...` acceptance criterion could be verified cleanly. No source files changed; the directory is gitignored and was not committed.
- **Files modified:** none (gitignored generated directory only)
- **Verification:** `go build ./...` clean after materialization.
- **Committed in:** N/A (not a tracked change)

---

**Total deviations:** 2 auto-fixed (both Rule 3 - blocking issue)
**Impact on plan:** Both were necessary to honor the plan's own explicit instructions and verification commands. No scope creep — `budget_envelope.go`'s change is a two-line accessor extension already implied by the action text; the fixture materialization touched no tracked files.

## Issues Encountered

None beyond the two deviations above.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- All four D-16 Oversight verbs (cull, rescope, budget, resume) now emit spans; `tide.oversight.verb:resume` is Phoenix-queryable per the corrected `docs/observability.md` recipe.
- Sibling gap plan 62-15 (the other 62-14 defect — the `applyCullRollUp` supersede-race) is independent of this plan's files and was not touched.
- No kind cluster was stood up by this plan (D-62-16e), leaving the constrained VM free for 62-15's live lap.
- `go test ./internal/controller/... -count=1` green (full package, envtest-backed Ginkgo suite included, 153s); `make lint` clean; `make manifests generate helm-controller helm-crds` zero-diff after Task 2's changes (which touch no CRD-tagged types).

---
*Phase: 62-oversight-command-surface-full-loop-observability-provenance*
*Completed: 2026-08-07*

## Self-Check: PASSED

- FOUND: internal/controller/oversight_resume_span.go
- FOUND: internal/controller/oversight_resume_span_test.go
- FOUND: .planning/phases/62-oversight-command-surface-full-loop-observability-provenance/62-16-SUMMARY.md
- FOUND: 23b67682 (feat — BudgetResumeSpanKey marker)
- FOUND: c35e346c (test — RED)
- FOUND: 133dba36 (feat — GREEN)
- FOUND: b41af9d1 (docs — this SUMMARY)
