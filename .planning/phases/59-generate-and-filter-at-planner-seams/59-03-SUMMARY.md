---
phase: 59-generate-and-filter-at-planner-seams
plan: 03
subsystem: dispatch
tags: [go, python, langgraph, prompt-templates, generate-and-filter, envelope, podjob]

# Dependency graph
requires:
  - phase: 57
    provides: shadow-pair pod-side evidence pattern (shadow_evidence.py, TIDE_SHADOW_CANDIDATE_UID/TIDE_SHADOW_REFERENCE_UID env wiring, system_shadow.tmpl) — the proven precedent this plan mirrors for a single candidate
  - phase: 58
    provides: the shared verify-tier + GateDecision schema + OBS-04 findings chain this filter-verifier reuses
provides:
  - BuildOptions.FilterCandidateUID → TIDE_FILTER_CANDIDATE_UID env var (empty = off), independent of the shadow env vars
  - pod-side filter_evidence.py — deterministic, non-agentic single-candidate evidence substitution reading envelopes/<uid>/out.json off the filter-verifier pod's own mounted PVC
  - system_filter.tmpl — single-token (__CANDIDATE_CHILD_EVIDENCE__, zero __REFERENCE_CHILD_EVIDENCE__) filter-verifier prompt, render-test-pinned, GateDecision-shaped verdict with coverage-not-conservatism directive
affects: [59-05 (the per-candidate verdict dispatch that will set FilterCandidateUID and build the actual EnvelopeIn render-data shape at the real dispatch site)]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "empty = off env-var knob, mirrored 1:1 from buildShadowEnv into buildFilterEnv (same doc voice, same conditional-append shape)"
    - "pod-side deterministic non-agentic pre-step (never a LangChain tool) substitutes an evidence token into the resolved prompt before the agent loop starts — reads off the pod's OWN mounted PVC, never a manager-side cross-namespace read"
    - "verifier-family prompt templates are render-test-pinned (TestSystemFilterTemplate), not STRICT-byte-ratcheted — ratchets cover only the five planner/executor templates"

key-files:
  created:
    - cmd/tide-langgraph-verifier/verifier/filter_evidence.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_filter_evidence.py
    - internal/subagent/common/templates/system_filter.tmpl
  modified:
    - internal/dispatch/podjob/jobspec.go
    - internal/dispatch/podjob/jobspec_test.go
    - cmd/tide-langgraph-verifier/verifier/__main__.py
    - cmd/tide-langgraph-verifier/Dockerfile
    - internal/subagent/common/prompt_templates.go
    - internal/subagent/common/prompt_templates_test.go

key-decisions:
  - "FilterCandidateUID carries NO reference leg — a standalone Go field/env var/Python module/template, not a reuse of the shadow-pair candidate/reference pairing, matching D-05's 'judge one candidate blind against the seam spec' semantics"
  - "Dockerfile's per-file COPY list + build-time import guard extended for filter_evidence.py in the same commit as the module (Rule 2) — CLAUDE.md documents this exact omission class as a real ship-blocker (57-20's forgotten COPY); verified live via a full docker build"
  - "system_filter.tmpl designed with a SeamSpec field (the seam's own spec text) rather than a fixture-prompt/baseline comparison — the actual EnvelopeIn render-data shape the real dispatch site populates is 59-05's decision to make; this plan only proves the template renders deterministically against a plausible fixture"

requirements-completed: [FAN-04]

# Metrics
duration: ~25min
completed: 2026-08-02
---

# Phase 59 Plan 03: Filter-Verifier Evidence Channel Summary

**Single-candidate pod-side evidence channel for the generate-and-filter filter-verifier: one `FilterCandidateUID` env knob, a fail-visible Python substitution reading the pod's own PVC, and a render-test-pinned single-token verifier prompt — all mirroring the proven shadow-pair pattern minus the reference leg.**

## Performance

- **Duration:** ~25 min
- **Completed:** 2026-08-02T01:56:25Z
- **Tasks:** 3
- **Files modified:** 9 (3 created, 6 modified)

## Accomplishments
- `BuildOptions.FilterCandidateUID` stamps exactly one `TIDE_FILTER_CANDIDATE_UID` env var (empty = off), independent of `ShadowCandidateUID`/`ShadowReferenceUID`
- `filter_evidence.py` — a deterministic, non-agentic pod-side substitution that reads the ONE candidate's real `out.json` off the filter-verifier pod's own mounted PVC, fail-visible on any read/parse failure, never crossing to another sibling's UID
- `system_filter.tmpl` — a single-token (`__CANDIDATE_CHILD_EVIDENCE__`), no-reference-leg verifier prompt that judges the candidate blind against the seam's own spec, render-test-pinned with the coverage-not-conservatism directive

## Task Commits

Each task was committed atomically:

1. **Task 1: FilterCandidateUID BuildOptions field + buildFilterEnv** - `9712fd5c` (feat)
2. **Task 2: Pod-side filter evidence substitution** - `04be514b` (feat)
3. **Task 3: system_filter.tmpl single-token verifier prompt + render test** - `a13c1cd6` (feat)

_No TDD RED/GREEN split commits — each task's tests were authored alongside the implementation and verified green before commit._

## Files Created/Modified
- `internal/dispatch/podjob/jobspec.go` - `FilterCandidateUID` field + `buildFilterEnv` (mirrors `buildShadowEnv`)
- `internal/dispatch/podjob/jobspec_test.go` - empty/set/independence-from-shadow tests for `buildFilterEnv`
- `cmd/tide-langgraph-verifier/verifier/filter_evidence.py` - single-candidate pod-side evidence substitution
- `cmd/tide-langgraph-verifier/verifier/tests/test_filter_evidence.py` - unset/valid/zero-children/missing/malformed/cross-sibling-isolation/oversize tests
- `cmd/tide-langgraph-verifier/verifier/__main__.py` - wires `substitute_filter_evidence` adjacent to the shadow call, before the agent loop
- `cmd/tide-langgraph-verifier/Dockerfile` - COPY list + build-time import guard extended for `filter_evidence.py` (deviation, see below)
- `internal/subagent/common/templates/system_filter.tmpl` - single-token filter-verifier prompt
- `internal/subagent/common/prompt_templates.go` - `LoadPromptTemplate("filter", "system")` doc entry + `PromptTemplateVersion` bumped v9→v10
- `internal/subagent/common/prompt_templates_test.go` - `TestSystemFilterTemplate` render assertion + `(filter, plan)` fail-closed guard case

## Decisions Made
- Mirrored `buildShadowEnv`'s exact "empty = off" shape for `buildFilterEnv` rather than generalizing a shared helper — the two knobs are semantically independent (no reference leg for filter) and the codebase's own precedent (`buildShadowEnv`/`buildOTLPEnv`/`buildEgressProxyEnv`) is one small function per concern, not a generic parameterized builder.
- `filter_evidence.py` is a standalone module, not an import of `shadow_evidence`'s candidate/reference pairing — per the plan's explicit instruction, since generate-filter has no comparison semantics at all.
- `system_filter.tmpl`'s render-data fixture (`SeamSpec`/`CandidateBranch`/`CandidateImage`) is this plan's own design choice for a renderable, testable shape; the actual production `EnvelopeIn`-equivalent struct the real filter-verifier dispatch populates is 59-05's responsibility to build against this token contract.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 2 - Missing Critical] Extended cmd/tide-langgraph-verifier/Dockerfile's COPY list + build-time import guard for filter_evidence.py**
- **Found during:** Task 2 (pod-side filter evidence substitution)
- **Issue:** The Dockerfile copies verifier source files via an explicit per-file COPY list (never a blanket `verifier/`), and a build-time `RUN python -c "import ..."` guard exists specifically to catch an omitted COPY at build time instead of live dispatch. CLAUDE.md documents this exact omission class as a real incident (Phase 57-20 forgot to add `planner_prompt.py` to this same COPY list, shipping an image that never built from HEAD until a later re-lap caught it). `filter_evidence.py` is a brand-new module the new `__main__.py` import depends on at runtime.
- **Fix:** Added `cmd/tide-langgraph-verifier/verifier/filter_evidence.py` to the Dockerfile's COPY list and to the build-time import guard's module list.
- **Files modified:** cmd/tide-langgraph-verifier/Dockerfile
- **Verification:** Ran a full `docker build` from repo root against the modified Dockerfile — image built successfully, and the import guard step (`import verifier, ..., verifier.filter_evidence`) passed, proving the module is both shipped and importable in the actual image, not just on the local source tree.
- **Committed in:** `04be514b` (Task 2 commit)

**2. [Documentation correction] Tests landed in prompt_templates_test.go, not prompt_templates_render_test.go**
- **Found during:** Task 3 (system_filter.tmpl render test)
- **Issue:** The plan's `files_modified` frontmatter names `internal/subagent/common/prompt_templates_render_test.go`; no file by that name exists in the package — the actual render-test file (verified by reading `internal/subagent/common/`) is `prompt_templates_test.go`, which already hosts every other template's render assertions (`TestLoadPromptTemplate_Shadow`, `TestLoadPromptTemplate_LevelVerifiers`, etc.).
- **Fix:** Added `TestSystemFilterTemplate` and the `systemFilterFixture` render-data type to the existing `prompt_templates_test.go`, per the codebase's own "extend existing test tables and files; don't fork them" convention.
- **Files modified:** internal/subagent/common/prompt_templates_test.go (not a new file)
- **Committed in:** `a13c1cd6` (Task 3 commit)

---

**Total deviations:** 2 (1 auto-fixed missing-critical, 1 documentation correction)
**Impact on plan:** Both necessary — the Dockerfile fix prevents a real ship-blocker class this project has hit before; the file-name correction just points at where the codebase's actual render-test file already lives. No scope creep.

## Issues Encountered
None.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
- `TIDE_FILTER_CANDIDATE_UID` env wiring, the pod-side reader, and the single-token prompt are all independently tested and ready for 59-05 to consume at the actual per-candidate verdict dispatch site (which will populate `BuildOptions.FilterCandidateUID` and the template's render-data struct for real).
- No blockers. The Docker image builds clean with the new module included — the "wired but never ran the shipped path" risk class this project's own memory flags is pre-empted for the packaging layer (the dispatch wiring itself is still 59-05's job to prove live).

---
*Phase: 59-generate-and-filter-at-planner-seams*
*Completed: 2026-08-02*

## Self-Check: PASSED

All 9 declared files (created + modified) confirmed present on disk; all 4 commit hashes (`9712fd5c`, `04be514b`, `a13c1cd6`, `136a9e3f`) confirmed present in `git log --oneline --all`.
