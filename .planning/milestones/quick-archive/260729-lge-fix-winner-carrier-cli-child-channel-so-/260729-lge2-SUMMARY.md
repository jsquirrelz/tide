---
phase: 260729-lge2
plan: 01
subsystem: system-loop
tags: [shadow-pair, evaluator, langgraph, kubernetes-jobs, envelope, cross-namespace]

# Dependency graph
requires:
  - phase: 57 (write-capable-langgraph-authoring-image-planner-rung-migrati)
    provides: SystemExperiment shadow-pair dispatch, system_shadow.tmpl, podjob.BuildJobSpec's JobKindVerifier variant
provides:
  - Shadow-pair sibling UID transport via TIDE_SHADOW_CANDIDATE_UID/TIDE_SHADOW_REFERENCE_UID container env
  - Tokenized system_shadow.tmpl (__CANDIDATE_CHILD_EVIDENCE__/__REFERENCE_CHILD_EVIDENCE__)
  - Pod-side deterministic evidence pre-step (verifier.shadow_evidence) reading sibling out.json from the evaluator's own mounted project PVC
  - Removal of the manager-side cross-namespace sibling envelope read (SiblingOutReader/Deps.SiblingOut/siblingEnvelopeChildEvidence)
affects: [phase-57-15-billable-lap, systemloop, tide-langgraph-verifier]

# Tech tracking
tech-stack:
  added: []
  patterns: ["deterministic non-agentic pod-side pre-step (mirrors commit.ensure_worktree)", "conditional env-stamping 'empty = off' (mirrors GateCommand/EgressProxyEndpoint)"]

key-files:
  created:
    - cmd/tide-langgraph-verifier/verifier/shadow_evidence.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_shadow_evidence.py
  modified:
    - internal/dispatch/podjob/jobspec.go
    - internal/dispatch/podjob/jobspec_test.go
    - internal/subagent/common/templates/system_shadow.tmpl
    - internal/systemloop/evaluator_prompt.go
    - internal/systemloop/evaluator_prompt_test.go
    - internal/systemloop/experiment_controller.go
    - internal/systemloop/experiment_controller_test.go
    - cmd/manager/main.go
    - cmd/manager/wiring_test.go
    - cmd/tide-langgraph-verifier/verifier/__main__.py

key-decisions:
  - "Evidence gathering moves INTO the evaluator pod (which already mounts the sibling's own project-namespace PVC read-only at /workspace) instead of trying to fix the manager's cross-namespace read — the manager only ever mounts the tide-system namespace's PVC, so no manager-side fix could work structurally."
  - "The pod-side pre-step is deterministic Python (shadow_evidence.py), never a LangChain tool — mirrors commit.ensure_worktree's non-agentic discipline so the model has zero visibility into or influence over the evidence it's judged against."
  - "Both-or-neither env var contract: the manager always sets both TIDE_SHADOW_*_UID vars together (a shadow-pair always resolves two siblings in the same reconcile); the pre-step still substitutes each token independently for defensive degradation."

requirements-completed: [SHADOW-FLOOR-CHILD-EVIDENCE-CROSS-NS]

# Metrics
duration: 45min
completed: 2026-07-30
---

# Quick Task 260729-lge2: Shadow-Pair Floor Evidence Cross-Namespace Fix Summary

**Moved shadow-pair floor evaluator child-evidence gathering from a structurally-broken manager-side cross-namespace envelope read into a pod-side deterministic Python pre-step that reads each sibling's own out.json off the evaluator pod's already-mounted project PVC.**

## Performance

- **Duration:** ~45 min
- **Started:** 2026-07-30T00:11:00-04:00
- **Completed:** 2026-07-30T00:49:27-04:00
- **Tasks:** 3 completed
- **Files modified:** 10 (2 created, 8 modified)

## Accomplishments
- `podjob.BuildOptions.ShadowCandidateUID`/`ShadowReferenceUID` conditionally stamp `TIDE_SHADOW_CANDIDATE_UID`/`TIDE_SHADOW_REFERENCE_UID` on the evaluator Job's subagent container (empty = off, byte-identical-env regression pin when unset).
- `system_shadow.tmpl` renders `__CANDIDATE_CHILD_EVIDENCE__`/`__REFERENCE_CHILD_EVIDENCE__` tokens in place of the old manager-computed `Child count:`/`Children:` lines; `ShadowFloorContext` carries transport-only `CandidateUID`/`ReferenceUID` fields instead.
- The manager (`experiment_controller.go`) no longer reads any sibling envelope: `SiblingOutReader`, `Deps.SiblingOut`, `siblingEnvelopeChildEvidence`, and `boundShadowChildSummary` are deleted; `cmd/manager/main.go`'s `FilesystemEnvelopeReader{WorkspaceRoot:"/workspaces"}` wiring for `SiblingOut` is removed.
- New `verifier.shadow_evidence` module: a deterministic, non-agentic pre-step (never a LangChain tool) that reads `<workspace_root>/envelopes/<uid>/out.json` for each present `TIDE_SHADOW_*_UID` env var, builds a `Child count: N` + per-child `- <kind>/<name>: <bounded spec snippet>` block (capped at `MAX_EVIDENCE_BLOCK_BYTES = 2048`), and substitutes it into the resolved prompt before the agent loop runs. A missing/unreadable/malformed out.json renders a fail-visible `Child count: unavailable — envelope unreadable: <err>` block, never a silent zero. Wired into `__main__.py` immediately after prompt resolution, before the gate-command/`run_agent` path.

## Task Commits

Each task was committed atomically:

1. **Task 1: Add shadow sibling-UID transport to the evaluator Job env** - `39c3596b` (feat)
2. **Task 2: Tokenize the shadow template, thread UIDs onto the Job, delete the manager-side read** - `c9b5bc67` (fix)
3. **Task 3: Deterministic pod-side evidence pre-step + wire into the system path** - `73d1e113` (test, RED) + `9b45abb1` (feat, GREEN)

_Task 3 is `tdd="true"`: RED confirmed as an ImportError (module did not exist) before GREEN implemented it._

## Files Created/Modified
- `internal/dispatch/podjob/jobspec.go` - `BuildOptions.ShadowCandidateUID`/`ShadowReferenceUID` + conditional `TIDE_SHADOW_*_UID` env stamping
- `internal/dispatch/podjob/jobspec_test.go` - present-when-set + byte-identical-when-empty regression tests
- `internal/subagent/common/templates/system_shadow.tmpl` - evidence substitution tokens replace the Child count/Children lines
- `internal/systemloop/evaluator_prompt.go` - `ShadowFloorContext.CandidateUID`/`ReferenceUID` transport-only fields replace the four deleted count/summary fields
- `internal/systemloop/evaluator_prompt_test.go` - `TestRenderShadowFloorPrompt` asserts tokens present, UIDs never rendered
- `internal/systemloop/experiment_controller.go` - `deriveShadowFloorContext` sets `CandidateUID`/`ReferenceUID`; `dispatch()` threads them onto `BuildJobSpec`'s `BuildOptions`; `SiblingOutReader`/`Deps.SiblingOut`/`siblingEnvelopeChildEvidence`/`boundShadowChildSummary`/`maxShadowChildSummaryBytes` deleted
- `internal/systemloop/experiment_controller_test.go` - `fakeSiblingOutReader` deleted; two manager-read-count specs deleted; new spec asserts both `TIDE_SHADOW_*_UID` env vars on the dispatched Job
- `cmd/manager/main.go` - `ExperimentDeps.SiblingOut` wiring + its comment block removed
- `cmd/manager/wiring_test.go` - `Experiment.Deps.SiblingOut` required-field case + now-unused `systemloop` import removed
- `cmd/tide-langgraph-verifier/verifier/shadow_evidence.py` - new module: pod-side deterministic evidence pre-step
- `cmd/tide-langgraph-verifier/verifier/tests/test_shadow_evidence.py` - 4 pytest cases (real evidence, fail-visible unreadable, no-op when absent, byte bound)
- `cmd/tide-langgraph-verifier/verifier/__main__.py` - wires `shadow_evidence.substitute_shadow_evidence` after prompt resolution

## Decisions Made
- Evidence gathering moves pod-side rather than attempting a manager-side fix, since the manager structurally cannot reach a sibling's own project-namespace PVC (per-namespace model, the #11/#12 lesson) — the evaluator pod already has the correct mount.
- The pre-step is deterministic Python, never a LangChain tool, mirroring `commit.ensure_worktree`'s discipline — the model has no visibility into or influence over its own evidence.
- Per-child spec snippets are bounded independently (120 chars) of the overall block bound (2048 bytes) so one oversized child spec cannot crowd out the other children's names before the outer truncation applies.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] `cmd/tide-demo-init` embed fixture missing (pre-existing, unrelated to this diff)**
- **Found during:** Task 1 (`go build ./...` verification)
- **Issue:** `cmd/tide-demo-init/main.go`'s `//go:embed all:fixture` failed because `cmd/tide-demo-init/fixture/` is a gitignored, `make generate`-materialized directory not present in a fresh worktree checkout.
- **Fix:** Ran `make demo-fixture` (existing Makefile target, `go generate ./cmd/tide-demo-init/...`) to materialize the fixture before running `go build ./...`. No source files were modified.
- **Files modified:** None (generated, gitignored directory only).
- **Verification:** `go build ./...` clean afterward.
- **Committed in:** N/A (generated artifact, not committed).

**2. [Rule 1 - Bug] `_bound_text`'s truncation marker could push the block 1 byte over `MAX_EVIDENCE_BLOCK_BYTES`**
- **Found during:** Task 3 (bounding-assertion pytest case)
- **Issue:** The initial implementation sliced the encoded string to `max_bytes` THEN appended the truncation marker, so the returned block could exceed `max_bytes` by the marker's own length.
- **Fix:** Reserve the marker's byte length out of the budget before slicing, so the returned string (content + marker) never exceeds `max_bytes`.
- **Files modified:** `cmd/tide-langgraph-verifier/verifier/shadow_evidence.py`
- **Verification:** `test_oversized_child_list_bounds_block_to_max_evidence_bytes` passes.
- **Committed in:** `9b45abb1` (Task 3 GREEN commit)

**3. [Rule 1 - Bug] Removed the now-unused `projectUID` parameter from `deriveShadowFloorContext`**
- **Found during:** Task 2
- **Issue:** After removing `siblingEnvelopeChildEvidence`'s call sites, `deriveShadowFloorContext`'s `projectUID` parameter had no remaining use — dead code that would trip the `unparam` linter.
- **Fix:** Removed the parameter and updated its sole call site (`dispatch()`) to match.
- **Files modified:** `internal/systemloop/experiment_controller.go`
- **Verification:** `go build ./...` / `go vet ./...` clean.
- **Committed in:** `c9b5bc67` (Task 2 commit)

---

**Total deviations:** 3 auto-fixed (1 pre-existing blocking-but-unrelated build gap, 1 bug, 1 dead-code cleanup)
**Impact on plan:** None affect scope or the plan's declared files; all necessary for a clean build/lint and correct byte-bound behavior.

## Issues Encountered
- A full `go test ./internal/controller/...` run showed 1 failure (`project_boundary_push_test.go:685`, a 5s `Eventually` timeout under CPU contention) on the first attempt. Confirmed via `git diff --stat` that zero commits in this plan touch `internal/controller/`, and re-ran the isolated spec (`-ginkgo.focus`) which passed in 13s, and a full clean re-run of all three target packages passed with zero failures — consistent with the project's documented `layer-a-envtest-flakes-pr9` class, not a regression from this diff.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
- The shadow-pair floor evaluator's child evidence is now sourced from the evaluator pod's own mounted project PVC — ready for the 57-15 billable re-lap to exercise the real fix (previously blocked at "0/0 children" for every candidate in a real multi-namespace deployment).
- Both `tide-langgraph-verifier` and the manager/controller images need rebuilding from HEAD before the next live lap picks up this fix (the defect lived in both the manager's dispatch code and the LangGraph verifier image).
- No blockers identified; the two envtest specs asserting the deleted manager-read behavior were intentionally removed per plan and replaced with a spec asserting the new env-var transport.

---
*Phase: 260729-lge2*
*Completed: 2026-07-30*

## Self-Check: PASSED

All 12 declared source/test files and the SUMMARY.md itself confirmed present via `[ -f ... ]`; all 4 task commits (`39c3596b`, `c9b5bc67`, `73d1e113`, `9b45abb1`) confirmed present via `git log --oneline --all`.
