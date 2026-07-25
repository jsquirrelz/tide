---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 13
subsystem: infra
tags: [kubernetes, controller-runtime, systemloop, shadow-pair, langgraph, promotion]

# Dependency graph
requires:
  - phase: 57
    provides: "57-04's RenderShadowFloorPrompt/ShadowFloorContext (system_shadow.tmpl); 57-07's rung-marked dispatch (resolveTaskImage/resolveTaskProvider/dispatchLevelForTask, planner-shaped envelope) and per-sibling DispatchOverride; 57-11's write-capable image plumbing"
provides:
  - "SystemExperimentSpec.ShadowPair — optional block naming a tidepool group + rung under judgment"
  - "ExperimentReconciler.dispatch() branches on ShadowPair to derive sibling context live and render the floor-semantics prompt instead of the comparative one"
  - "every shadow-pair verdict (APPROVED/REPAIRABLE/BLOCKED) parks at AwaitingApproval — no auto-promote, no auto-reject, no pre-filter (D-03)"
  - "envtest proof of dispatch/ordering/malformed-pair/non-terminal/park-on-every-outcome/promote+rollback/rung-to-PromotionTarget.Level mapping"
affects: [57-14, 57-15]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Pre-dispatch derivation gate inside dispatch(): a shadow-pair's sibling context (branch/child-count/image) is resolved and validated BEFORE the eval-pool reservation, so a malformed pair or a non-terminal sibling never burns budget"
    - "Local re-implementation of internal/controller idioms (listTidepoolSiblings, countChildren's Controller+UID owner-ref predicate) inside internal/systemloop — the package cannot import internal/controller (RESEARCH.md Pitfall 2)"
    - "rung -> child-Kind mapping mirrors the four per-level reconcilers' own dispatch-level/child-Kind pairing (project/Milestone, milestone/Phase, phase/Plan, plan/Task) rather than a stored field"

key-files:
  created: []
  modified:
    - api/v1alpha3/system_experiment_types.go
    - api/v1alpha3/zz_generated.deepcopy.go
    - config/crd/bases/tideproject.k8s_systemexperiments.yaml
    - charts/tide-crds/templates/systemexperiment-crd.yaml
    - internal/systemloop/experiment_controller.go
    - internal/systemloop/experiment_completion.go
    - internal/systemloop/experiment_controller_test.go

key-decisions:
  - "TaskStatus carries no Branch or ChildCount field — a sibling's committed branch is derived via pkggit.TaskBranchName(sibling.UID) (the same deterministic naming git_writer.go's succeededTaskBranches already uses), and its child count is a LIVE List of the rung-appropriate child Kind filtered by a Controller=true owner-ref UID match (mirrors level_status.go's countChildren predicate), not a stored/invented field."
  - "Rule 2 deviation: experiment_completion.go's patchRunningTerminal only parked VerdictApproved at AwaitingApproval; REPAIRABLE/BLOCKED always failed outright. That contradicts the phase's locked D-03 decision and this plan's own must_haves ('every shadow-pair outcome parks — no auto-reject'). Added a shadow-pair-only branch that parks every verdict; the non-shadow-pair comparative path is untouched byte-for-byte (still fails outright on REPAIRABLE/BLOCKED)."
  - "Rung-to-PromotionTarget.Level mapping (levelOverrideKey: project->milestone, milestone->phase, phase->plan, plan->plan) is NOT computed by the controller — the SystemCandidate fixture declares Target.Level directly, and dispatch()/promotion.go apply it unchanged. Task 3's Rung:\"project\" spec is the executable record of that convention, not a new mapping function."
  - "The literal acceptance-check `grep -c \"internal/controller\" experiment_controller.go` returns 0 cannot hold literally — the file's PRE-EXISTING doc comments already cited internal/controller paths 9 times before this plan touched it (git show HEAD:...| grep -c). Verified the real invariant instead: `go list -deps ./internal/systemloop/...` has zero internal/controller entries — no actual import back-edge exists."

patterns-established:
  - "A malformed shadow-pair (sibling count != 2) both patches a ShadowPairMalformed condition (observability) AND returns a named *shadowPairMalformedError from Reconcile (so controller-runtime requeues with its own backoff) — belt-and-braces rather than either alone."

requirements-completed: [SYS-02, MIG-04]

# Metrics
duration: ~90min
completed: 2026-07-25
---

# Phase 57 Plan 13: Shadow-Pair Fan-Out to System Loop Summary

**A shadow-pair `SystemExperiment` derives both tidepool siblings' branch/child-count/image live from the cluster, renders the absolute-floor judge prompt instead of the comparative one, and parks every verdict — APPROVED or BLOCKED — at the SYS-01 human-approval gate.**

## Performance

- **Duration:** ~90 min
- **Tasks:** 3
- **Files modified:** 7 (3 planned + 1 helmify-derived chart template + 1 Rule-2 deviation file + 1 deferred-items log)

## Accomplishments

- `ShadowPairRef{TidepoolGroup, Rung}` lands as an optional field on `SystemExperimentSpec` — zero schema change to `SystemCandidateSpec`/`PromotionTarget`, confirmed via `go build`/CEL-enum grep and a regenerated, idempotent CRD + deepcopy + Helm chart template.
- `ExperimentReconciler.dispatch()` branches on `exp.Spec.ShadowPair != nil` BEFORE reserving eval-pool budget: lists the named tidepool group's siblings, sorts by numeric `LabelTidepoolIndex` (never name order — index 0 = reference/CLI, index 1 = candidate/LangGraph), requires exactly two and both terminal, then renders `RenderShadowFloorPrompt` with live branch/child-count/child-summary/image evidence for each. The comparative `RenderSystemEvaluatorPrompt` path is untouched and still serves template/prompt/model candidates.
- A malformed pair (not exactly 2 siblings) patches a `ShadowPairMalformed` condition and fails the reconcile with a named `*shadowPairMalformedError` (no Job dispatched); a non-terminal sibling requeues after 10s without dispatching or touching the reservation.
- Fixed a real gap the plan's own must_haves required but the pre-existing completion path didn't satisfy: every shadow-pair verdict (APPROVED, REPAIRABLE, BLOCKED) now reaches `AwaitingApproval` with `Status.Evaluation` populated and zero auto-promotion/auto-rejection — the non-shadow-pair comparative path (only APPROVED parks) is unchanged.
- Seven new envtest specs prove dispatch/ordering/malformed-pair/non-terminal/park-on-every-outcome/promote+rollback (including the nil-vs-empty `PreviousValue` round trip)/the `Rung:"project"` → `PromotionTarget{Level:"milestone"}` naming convention.

## Task Commits

Each task was committed atomically:

1. **Task 1: Add the optional ShadowPair block to SystemExperimentSpec** - `5b77695c` (feat)
2. **Task 2: Derive sibling context and dispatch the floor evaluator** - `bd40fef4` (feat)
3. **Task 3: Envtest coverage for park, promote, and rollback on a shadow-pair rung** - `94a7fed0` (test)

_No separate plan-metadata commit — SUMMARY.md is committed as part of the worktree wave-merge protocol; STATE.md/ROADMAP.md updates are owned by the orchestrator._

## Files Created/Modified

- `api/v1alpha3/system_experiment_types.go` - `ShadowPairRef` type + `SystemExperimentSpec.ShadowPair` optional field
- `api/v1alpha3/zz_generated.deepcopy.go` - regenerated (`controller-gen`)
- `config/crd/bases/tideproject.k8s_systemexperiments.yaml` - regenerated (`controller-gen`)
- `charts/tide-crds/templates/systemexperiment-crd.yaml` - regenerated (`make helm`, pre-commit chart-reproducibility hook)
- `internal/systemloop/experiment_controller.go` - `dispatch()`'s shadow-pair branch, `deriveShadowFloorContext`, sibling listing/ordering/terminal-check, rung→child-Kind mapping, live child-evidence counting, bounded-text helpers, `shadowPairMalformedError`, `patchShadowPairMalformed`
- `internal/systemloop/experiment_completion.go` - `patchRunningTerminal`'s shadow-pair-only park-on-every-outcome branch (Rule 2 deviation)
- `internal/systemloop/experiment_controller_test.go` - 7 new envtest specs + fixture builders (`newShadowSiblingTask`, `newShadowPairTestCandidate`, `newShadowPairTestExperiment`, `reachShadowPairRunning`, `decodeShadowEnvelopeIn`)

## Decisions Made

See `key-decisions` in frontmatter. Highlights:

- Branch/child-count are DERIVED (deterministic naming + live owner-ref List), never invented CRD fields — `TaskStatus` genuinely carries neither.
- The Rung-to-`PromotionTarget.Level` mapping is a fixture-authored convention proven by test, not controller logic — `promotion.go` needed zero changes, matching the plan's "promotion machinery itself needs no change" framing.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 2 - Missing critical functionality] `patchRunningTerminal` didn't park BLOCKED/REPAIRABLE shadow-pair verdicts**
- **Found during:** Task 2, cross-checking the plan's threat-model mitigation text ("every outcome including BLOCKED reaches AwaitingApproval") and this phase's locked `57-CONTEXT.md` D-03 decision against the actual code in `experiment_completion.go`
- **Issue:** `patchRunningTerminal`'s verdict switch only routed `VerdictApproved` to `AwaitingApproval`; `REPAIRABLE`/`BLOCKED` always set `Status.Phase = Failed` with no rollback/approval arm reachable — directly contradicting D-03 ("every outcome parks at SYS-01... no auto-reject") and this plan's must_haves truth "no auto-reject". The plan's own Task 2 action text asserted this already worked without changes and named no file beyond `experiment_controller.go`/`experiment_controller_test.go`, but the assertion didn't hold against the actual pre-existing code.
- **Fix:** Added a `case exp.Spec.ShadowPair != nil:` branch in `patchRunningTerminal`'s verdict switch that parks at `AwaitingApproval` for every verdict, with a message naming the recorded floor verdict and both approve/reject paths. The non-shadow-pair `VerdictApproved`-only case and the `REPAIRABLE`/`BLOCKED`-fails-outright default case are both byte-identical to before (proven by the pre-existing, now-still-passing `experiment_completion_test.go` BLOCKED spec).
- **Files modified:** `internal/systemloop/experiment_completion.go`
- **Verification:** New "park-on-every-outcome" spec (both APPROVED and BLOCKED cases) passes; the pre-existing non-shadow BLOCKED spec in `experiment_completion_test.go` still asserts `Failed`/`EvidenceRejected` and still passes unchanged.
- **Committed in:** `bd40fef4` (Task 2 commit)

---

**Total deviations:** 1 auto-fixed (Rule 2 — missing critical functionality)
**Impact on plan:** Necessary for the plan's own stated must_haves truth ("Every shadow-pair outcome parks at the SYS-01 approval gate — no auto-promote, no auto-reject, no pre-filter") and Task 3's own acceptance criteria (BLOCKED reaching AwaitingApproval) to hold at all. No scope creep — the change is a single new switch-case gated strictly on `exp.Spec.ShadowPair != nil`; every other verdict-routing behavior is untouched.

## Issues Encountered

- The plan's literal Task 2 acceptance check `grep -c "internal/controller" internal/systemloop/experiment_controller.go` returns 0 cannot hold literally: the file's pre-existing doc comments already cited `internal/controller` paths 9 times before this plan touched it (`git show HEAD:internal/systemloop/experiment_controller.go | grep -c "internal/controller"` → 9). Verified the real "no import back-edge" invariant instead via `go list -deps ./internal/systemloop/... | grep "jsquirrelz/tide/internal/controller$"` (zero matches) — no actual Go import exists, only prose cross-references, which is the established convention throughout this package's comments.
- `make lint` (full-repo `golangci-lint run`) surfaced one finding in this plan's own new code (`unconvert`: redundant `string(...)` wrap around an already-`string` field in a test assertion) — fixed inline before the Task 3 commit. Two additional findings (`span_emission.go:206` goconst, `plan_controller_test.go:903` staticcheck) are pre-existing, untouched by this plan's `files_modified`, and already logged by plans 57-07/57-10 in `deferred-items.md`; re-confirmed via `git log --oneline -1` on both files (neither touched by any 57-13 commit) and logged again for completeness.
- `go build ./...` fails on `cmd/tide-demo-init` in a fresh worktree checkout (missing gitignored `fixture/` materialized via `make demo-fixture`) — pre-existing/environmental per plan 57-04's already-logged deferred item; resolved locally by running `make demo-fixture` once before the full-repo build/test/lint passes recorded below.

## Verification Evidence

- `make manifests generate && git diff --exit-code config/crd api/v1alpha3/zz_generated.deepcopy.go` — clean after commit (verified idempotent via a third consecutive regeneration producing zero further diff before committing).
- `go build ./... && go vet ./...` — both exit 0 (after `make demo-fixture`).
- `go test ./internal/systemloop/... -count=1` — `ok`, 37/37 specs (30 pre-existing + 7 new).
- `make test` (Layer A envtest, full repo) — all packages `ok`, including `internal/controller` (155s) and `internal/systemloop` (47s, 77.5% coverage).
- `make lint` — exits non-zero solely on the two pre-existing, out-of-scope findings above; targeted `./bin/golangci-lint run ./internal/systemloop/...` reports `0 issues` after the inline `unconvert` fix.

## Next Phase Readiness

- SYS-02's one-mechanism claim holds: the shadow-pair fan-out rides the same `ExperimentReconciler` pipeline, `ApplyPromotion`/`ApplyRollback`, and SYS-01 approval gate every other System-loop candidate uses — no parallel promotion path was introduced.
- **BLAST-RADIUS reminder for 57.1-class follow-on plans** (carried from this plan's own objective, reasserted here since it's easy to miss): `levelOverrideKey("phase") == levelOverrideKey("plan") == "plan"` — promoting the `plan` rung also switches phase-level dispatch to the LangGraph image, since both dispatches share `Levels.Plan`. A plan-rung shadow-pair promotion may pre-empt evidence a later phase-rung promotion still needs to independently produce.
- **Production gap flagged, not fixed (out of scope for this plan's `files_modified`):** `cmd/tide-reporter/main.go`'s `resolveParent`/`--parent-kind` flag only supports `Project|Milestone|Phase|Plan` — a rung-marked sibling Task (Role=planner, `Dispatch.ParentName=task.Name`) has no reporter-side path to materialize its own children with `ParentKind=Task` today. This plan's envtest fixtures construct owned children directly via the k8s API (bypassing the reporter), so the gap doesn't block this plan's own coverage, but a LIVE billable shadow-pair run (57-14/57-15) will need this closed first, or the candidate sibling's "child count" evidence will always read 0 in production. Recommend a small reporter gap-closure task before the first live rung proof.

## Self-Check: PASSED

All 7 modified/created source files (Task 1-3) plus SUMMARY.md and the deferred-items.md update confirmed present on disk; all 4 commits (`5b77695c`, `bd40fef4`, `94a7fed0`, `612d50d8`) confirmed present in `git log --oneline --all`.
