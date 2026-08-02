---
phase: 59-generate-and-filter-at-planner-seams
plan: 09
subsystem: infra
tags: [go, kubernetes, controller-runtime, generate-and-filter, prompt-templates, envelope]

# Dependency graph
requires:
  - phase: 59
    provides: "59-02 (GenerateFilterRequest/hasGenerateFilterRequest probe), 59-06 (ResolveTidepoolRails level-generic extension), 59-07 (triggerGenerateFilterRound + Deps.GenerateFilterDefaults wiring the round-trigger consumes)"
provides:
  - "EnvelopeIn.GenerateFilterN — guarded emission-ceiling field mirroring FanoutMaxShape's dark-render contract"
  - "Guarded population at the three EMITTER reconcilers' reconcilePlannerDispatch: phase_controller.go (plan child), milestone_controller.go (phase child), project_controller.go (milestone child) — each sets GenerateFilterN to ResolveTidepoolRails(childLevel).MaxShape ONLY when Deps.GenerateFilterDefaults[childLevel].Enabled"
  - "generateFilter emission directives in phase_planner.tmpl/milestone_planner.tmpl/project_planner.tmpl, guarded on {{if .GenerateFilterN}}, reusing plan_planner.tmpl's FanoutMaxShape 'not just the first' phrasing verbatim; plan_planner.tmpl untouched"
affects: [59-11, 59-12 (kind/live proof — will exercise a real model-authored generateFilter request through this wire, closing D-18's model-initiated trigger leg end-to-end)]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Envelope field mutated AFTER BuildPlannerEnvelope returns, requiring a remarshal of envInJSON — mirrors plan_controller.go's existing FanoutMaxShape precedent exactly (envIn.FanoutMaxShape set post-BuildPlannerEnvelope, then json.Marshal again before Job creation)"
    - "One resolution chokepoint shared by prompt-promise and round-trigger admission: ResolveTidepoolRails(project, childLevel, Deps.FanoutDefaults).MaxShape is the SAME call triggerGenerateFilterRound (59-07) uses to admit/park a round at that level — the emitter's promise and the trigger's ceiling can never drift apart"
    - "Plain testing.T + fake-client controller tests (not Ginkgo/envtest) for envelope-field-population assertions, mirroring hosting_chain_test.go/dispatch_concurrency_cap_test.go — required because the Ginkgo suite bootstraps as a single TestControllers entry point that `go test -run` cannot target at test-function granularity"
    - "Template byte-ratchet split: the internal/eval dark-fixture ratchets (testdata/ratchets/{phase,milestone,project}_planner.txt) stay untouched (dark render is byte-identical by construction); a NEW lit-render byte-ratchet constant lives in-package in prompt_templates_test.go, mirroring TestPlanPlannerTemplate_RungByteRatchet's precedent for guarded blocks that only fire on a specific field"

key-files:
  created:
    - internal/controller/generate_filter_emitter_envelope_test.go
  modified:
    - pkg/dispatch/envelope.go
    - internal/controller/phase_controller.go
    - internal/controller/milestone_controller.go
    - internal/controller/project_controller.go
    - internal/subagent/common/templates/phase_planner.tmpl
    - internal/subagent/common/templates/milestone_planner.tmpl
    - internal/subagent/common/templates/project_planner.tmpl
    - internal/subagent/common/prompt_templates_test.go

key-decisions:
  - "The child-level mapping is emitter-produces-kind, not emitter's-own-level: phase_controller.go (emits Plan children) resolves the PLAN-level ceiling gated on generateFilter.levels.plan.enabled; milestone_controller.go (emits Phase children) resolves PHASE; project_controller.go (emits Milestone children) resolves MILESTONE. This corrects PATTERNS.md's earlier {plan,phase,milestone}-keyed-by-own-level misread, settled by the same precedent that puts plan_planner.tmpl's FanoutMaxShape (Task-child) directive in the PLAN emitter, not the Task level itself."
  - "plan_planner.tmpl is deliberately untouched — it emits Task children via the tidepool block (a distinct fan-out mechanism, Phase 56), not generateFilter. project_controller.go's OWN round trigger (triggerGenerateFilterRound at level='project', from 59-07) stays config-declared-only per that plan's own comment — Project has no parent planner to emit a generateFilter request into, so this plan's emitter leg never touches project_controller.go's own-level dispatch, only its emission of the MILESTONE-child ceiling."
  - "Reused hosting_chain.go's own resolver (ResolveTidepoolRails) rather than inventing a second ceiling computation — the plan's own must_have ('bounded by the SAME rails as the config-declared leg') is satisfied structurally, not by convention."

requirements-completed: [FAN-04]

# Metrics
duration: ~55min
completed: 2026-08-02
---

# Phase 59 Plan 09: Planner-Emitted generateFilter Requests (D-18 Second Trigger Leg) Summary

**A parent planner is now told, via a guarded `EnvelopeIn.GenerateFilterN` field and matching template directives, that it MAY emit a `generateFilter:{n:N}` request into a Plan/Phase/Milestone child's spec — populated and rendered ONLY where the operator's config gate for that child level is open, bounded by the same `ResolveTidepoolRails` ceiling the round-trigger (59-07) admits against.**

## Performance

- **Duration:** ~55 min
- **Started:** 2026-08-02T04:20:00Z (approx, worktree checkout + plan/context read)
- **Completed:** 2026-08-02T04:41:00Z
- **Tasks:** 2
- **Files modified:** 9 (1 created, 8 modified)

## Accomplishments

- `pkg/dispatch.EnvelopeIn.GenerateFilterN int` (json `generateFilterN,omitempty`): mirrors `FanoutMaxShape`'s dark-render contract exactly — zero/unset means the corresponding template block renders nothing, byte-identical to today.
- Guarded population at all three emitter dispatch sites (`phase_controller.go`, `milestone_controller.go`, `project_controller.go`'s `reconcilePlannerDispatch`/`reconcileProjectPlannerDispatch`): each resolves the CHILD level's `ResolveTidepoolRails(...).MaxShape` and stamps it onto `envIn.GenerateFilterN` ONLY when `Deps.GenerateFilterDefaults[childLevel].Enabled` — a closed gate leaves the field at its zero value and the envelope JSON is remarshaled unconditionally-only-when-open (mirrors `plan_controller.go`'s existing `FanoutMaxShape` remarshal precedent, which this plan did not need to touch).
- `internal/controller/generate_filter_emitter_envelope_test.go` (new, 6 plain `testing.T` tests, fake client — not Ginkgo/envtest): for each of the three emitters, a gate-open test dispatches a real planner Job through the full `reconcilePlannerDispatch` path and decodes its `ENVELOPE_IN_B64` init-container env to assert `GenerateFilterN` equals the resolved child-level ceiling; a gate-closed test asserts it stays `0`. All 6 pass; `go build ./...` clean.
- Three emitter templates (`phase_planner.tmpl`, `milestone_planner.tmpl`, `project_planner.tmpl`) each gain a `{{if .GenerateFilterN}}` block at the same landing position as `{{if .SharedContext}}` (after the "write only into children/" contract, before `TaskUID:`), naming the correct child kind (Plan/Phase/Milestone respectively), the `"generateFilter": {"n": <N>}` JSON shape, and the `plan_planner.tmpl`-precedent phrasing "EVERY generateFilter request you emit — not just the first — must request N <= {{.GenerateFilterN}}" reused verbatim. `plan_planner.tmpl` is untouched (`grep -c generateFilter` returns `0`).
- `internal/subagent/common/prompt_templates_test.go` gained 9 new tests (3 per template): an `AbsentUnchanged` byte-identity proof, a `Block` content proof, and a STRICT in-file lit-render byte-count ratchet (`TestPhasePlannerTemplate_GenerateFilterByteRatchet` = 2349 bytes @ N=5, `TestMilestonePlannerTemplate_GenerateFilterByteRatchet` = 2239 bytes @ N=6, `TestProjectPlannerTemplate_GenerateFilterByteRatchet` = 3053 bytes @ N=8) — mirroring `TestPlanPlannerTemplate_RungByteRatchet`'s precedent for a field-guarded block. `internal/eval`'s existing dark-fixture goldens/ratchets for all three templates (`TestGoldenRender_{Phase,Milestone,Project}Planner`, `TestByteRatchet_{Phase,Milestone,Project}Planner`) pass **unmodified**, proving the dark render contributes zero bytes.

## Task Commits

Each task was committed atomically:

1. **Task 1: EnvelopeIn.GenerateFilterN + guarded emitter population** - `b87eba53` (feat)
2. **Task 2: Emission directives in the three emitter templates + ratchet co-bumps** - `a6e40cfd` (feat)

_No separate plan-metadata commit — SUMMARY.md is committed with this same worktree-agent branch per the parallel-executor protocol; the orchestrator's post-wave merge carries both._

## Files Created/Modified

- `pkg/dispatch/envelope.go` - Adds `EnvelopeIn.GenerateFilterN int` with a doc comment mirroring `FanoutMaxShape`'s dark-render note and cross-referencing the `ResolveTidepoolRails` chokepoint.
- `internal/controller/phase_controller.go` - Adds `encoding/json` import + a guarded 9-line block after `BuildPlannerEnvelope` that resolves the PLAN-level ceiling and remarshals `envInJSON` when `GenerateFilterDefaults["plan"].Enabled`.
- `internal/controller/milestone_controller.go` - Same shape, PHASE-level ceiling, gated on `GenerateFilterDefaults["phase"].Enabled`.
- `internal/controller/project_controller.go` - Same shape, MILESTONE-level ceiling, gated on `GenerateFilterDefaults["milestone"].Enabled`.
- `internal/controller/generate_filter_emitter_envelope_test.go` - New: 6 fake-client controller tests proving the gate-open/gate-closed envelope contract at all three emitter sites, plus small reusable `decodeEnvelopeInFromJob`/`onlyPlannerJob` test helpers scoped to this file.
- `internal/subagent/common/templates/phase_planner.tmpl` - Adds the guarded Plan-child `generateFilter` directive.
- `internal/subagent/common/templates/milestone_planner.tmpl` - Adds the guarded Phase-child `generateFilter` directive.
- `internal/subagent/common/templates/project_planner.tmpl` - Adds the guarded Milestone-child `generateFilter` directive.
- `internal/subagent/common/prompt_templates_test.go` - Adds 9 tests (absent/block/byte-ratchet ×3 templates) proving the new directive's dark/lit render contract.

## Decisions Made

- Kept the guarded envelope-population pattern IDENTICAL to `plan_controller.go`'s pre-existing `FanoutMaxShape` precedent (set field after `BuildPlannerEnvelope` returns, remarshal `envInJSON`) rather than threading a new parameter through `BuildPlannerEnvelope` itself — smaller diff, and the remarshal only fires when the gate is open (unlike `plan_controller.go`'s always-remarshal, since `FanoutMaxShape`'s compiled floor is never zero on that dispatch; `GenerateFilterN` is legitimately zero on every gate-closed dispatch, so the remarshal is conditionally skipped to avoid a needless allocation on the common dark path).
- Chose plain `testing.T` + fake client for the new controller test (not envtest/Ginkgo) because the plan's own `<verify>` block (`go test ./internal/controller/... -run 'TestGenerateFilterEmitterEnvelope'`) requires a top-level `TestXxx` function name `-run` can target — the Ginkgo suite bootstraps as a single `TestControllers` entry point invisible to that filter.

## Deviations from Plan

None — plan executed exactly as written. Both tasks' acceptance criteria were met on the first implementation pass except the byte-ratchet constants, which were necessarily measured empirically (the plan does not — and cannot — predict exact byte counts in advance); this is expected ratchet-authoring mechanics, not a deviation.

## Verification

- `go build ./...` — clean (pre-existing, unrelated `cmd/tide-demo-init` embed-fixture build error is environmental and untouched by this plan's file list).
- `go test ./internal/controller/... -run 'TestGenerateFilterEmitterEnvelope'` — 6/6 PASS.
- `go test ./internal/subagent/common/... -run 'PlannerTemplate|ByteRatchet'` — all PASS (existing + 9 new).
- `go test ./internal/eval/... -run 'TestGoldenRender|TestByteRatchet'` — all PASS unmodified, proving the dark render is byte-identical for all three edited templates.
- `grep -l "generateFilter" internal/subagent/common/templates/*.tmpl` — exactly `phase_planner.tmpl`, `milestone_planner.tmpl`, `project_planner.tmpl`.
- `grep -c "generateFilter" internal/subagent/common/templates/plan_planner.tmpl` — `0`.
- `./bin/golangci-lint run ./pkg/dispatch/... ./internal/controller/... ./internal/subagent/common/...` — 0 findings in any file this plan touched (2 pre-existing `prealloc` advisories in an untouched test file, `tidepool_filter_test.go`, are out of scope).
- Full `go test ./internal/controller/...` (envtest, 338 specs, `KUBEBUILDER_ASSETS` via `make setup-envtest`): 337/338 passed on a contended run; the single failure (`project_boundary_push_test.go:685`, a 5s `Eventually` timing assertion in the UNRELATED boundary-push auto-retry test) passed cleanly in an isolated re-run and is git-archaeology-confirmed untouched by this plan's diff (last modified at commit `7e864173`, phase 41) — root-caused to host CPU contention from a sibling parallel worktree agent's own concurrent envtest run, observed live via `ps aux` during this verification. This matches the project's own documented `layer-a-envtest-flakes-pr9` CPU-contention flake class (STATE.md).

## Self-Check: PASSED

- FOUND: `pkg/dispatch/envelope.go`
- FOUND: `internal/controller/phase_controller.go`
- FOUND: `internal/controller/milestone_controller.go`
- FOUND: `internal/controller/project_controller.go`
- FOUND: `internal/controller/generate_filter_emitter_envelope_test.go`
- FOUND: `internal/subagent/common/templates/phase_planner.tmpl`
- FOUND: `internal/subagent/common/templates/milestone_planner.tmpl`
- FOUND: `internal/subagent/common/templates/project_planner.tmpl`
- FOUND: `internal/subagent/common/prompt_templates_test.go`
- FOUND commit `b87eba53` in `git log --oneline --all`
- FOUND commit `a6e40cfd` in `git log --oneline --all`
