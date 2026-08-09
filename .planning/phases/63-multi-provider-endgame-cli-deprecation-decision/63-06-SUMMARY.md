---
phase: 63-multi-provider-endgame-cli-deprecation-decision
plan: 06
subsystem: infra
tags: [langgraph, init_chat_model, langchain-openai, multi-provider, params-allowlist, provider-vendor]

# Dependency graph
requires:
  - phase: 63-multi-provider-endgame-cli-deprecation-decision
    provides: "63-03's EnvelopeIn.provider_params/reduce Python wire fields (Go<->Python golden co-bump)"
provides:
  - "One provider-agnostic init_chat_model construction site (_build_default_model) serving both Anthropic and OpenAI from the identical envelope shape"
  - "cmd/tide-langgraph-verifier/verifier/params.py — the provider-scoped Python successor to the retired Go paramsAllowList, fail-fast-before-construction"
  - "SUPPORTED_VENDORS widened to {anthropic, openai} as the image-capability gate (controller-side selectability gate stays closed until plan 63-10)"
  - "langchain-openai==1.3.5 pin, patch-exact, zero collateral pin movement"
affects: [63-10-conformance-gate-openai-enablement]

# Tech tracking
tech-stack:
  added: ["langchain-openai==1.3.5"]
  patterns:
    - "One construction chokepoint per capability: _build_default_model is the sole init_chat_model call site; run_agent already takes a pre-built BaseChatModel, so no downstream role/level branch needed a vendor conditional"
    - "Fail-fast-before-construction params validation: params.validate_provider_params runs BEFORE init_chat_model, so a rejected key never reaches a provider SDK constructor and never triggers an opaque provider-specific TypeError"
    - "Image-capability gate vs controller-selectability gate kept explicitly distinct in code comments (SUPPORTED_VENDORS here; pkg/dispatch.enabledVendors + ProviderConfig.Name CEL enum on the controller side, flipped separately in plan 63-10)"

key-files:
  created:
    - cmd/tide-langgraph-verifier/verifier/params.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_params.py
  modified:
    - cmd/tide-langgraph-verifier/requirements.in
    - cmd/tide-langgraph-verifier/requirements.txt
    - cmd/tide-langgraph-verifier/verifier/__main__.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_agent.py
    - cmd/tide-langgraph-verifier/Dockerfile
    - cmd/tide-langgraph-verifier/verifier/tests/test_verdict.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_findings_artifact.py

key-decisions:
  - "langchain-openai pinned to 1.3.5 (not the newest 1.4.x) — 1.4.x floors at langchain-core>=1.5.3 which would cascade-bump the whole pinned stack; 1.3.5 satisfies the existing langchain-core<2.0.0,>=1.4.9 range untouched (63-RESEARCH.md Pitfall 2)."
  - "params.py deliberately validates KEYS and coerces VALUE TYPES only, never value RANGES — range semantics differ per vendor/model and belong to the provider SDK constructor, not this allowlist."
  - "RESEARCH Open Question 1 resolved: kept ToolStrategy unchanged for both vendors (agent.py's ROLE_REGISTRY untouched) rather than adding a provider-conditional ProviderStrategy speculatively — deferred to an evidence-based follow-up if the plan 63-10+ conformance laps surface an OpenAI-specific ToolStrategy reliability problem."
  - "SUPPORTED_VENDORS widening is the IMAGE-CAPABILITY gate only; the controller-side SELECTABILITY gate (pkg/dispatch.enabledVendors + ProviderConfig.Name CEL enum) deliberately stays closed until plan 63-10's conformance-record commit — verified by pkg/dispatch/vendor_registry.go and api/v1alpha3/project_types.go being untouched by this plan's diff."

patterns-established:
  - "Provider-scoped Python allowlist as the fail-fast successor to a retired Go allowlist: module-level per-vendor table + one pure validation function, mirroring planner_prompt.py's plain-module style (no framework, no class)."

requirements-completed: [PROV-01]

# Metrics
duration: ~55min
completed: 2026-08-09
---

# Phase 63 Plan 06: init_chat_model + Provider-Scoped Params Summary

**Swapped the LangGraph image's sole `ChatAnthropic(...)` construction site for `init_chat_model`, added a provider-scoped Python params allowlist succeeding the retired Go `paramsAllowList`, pinned `langchain-openai==1.3.5` with zero collateral pin movement, and widened the in-pod vendor gate to `{anthropic, openai}` — the controller-side selectability gate stays deliberately closed until plan 63-10.**

## Performance

- **Duration:** ~55 min
- **Completed:** 2026-08-09T01:19:00Z (approx)
- **Tasks:** 3
- **Files modified:** 9 (2 created, 7 modified)

## Accomplishments
- `cmd/tide-langgraph-verifier/requirements.in`/`requirements.txt` gained `langchain-openai==1.3.5`, patch-exact, with the diff proven to be additions-only (`langchain-openai`, `openai`, `tiktoken`, and their own transitives) — `langchain-core==1.4.9` never moved.
- New `verifier/params.py`: a per-vendor allowlist table (`anthropic`: temperature/top_p/top_k/thinking_budget; `openai`: temperature/top_p) plus `validate_provider_params`, a pure function coercing wire-string values to constructor-ready kwargs and raising `ParamsError` (naming the offending key and, for a recognized vendor, its allowed set) on any unallowlisted key, unrecognized vendor, or non-coercible value.
- `_build_default_model` in `__main__.py` now builds through `langchain.chat_models.init_chat_model`'s provider-prefix form (`"<vendor>:<model>"`) instead of a bare `ChatAnthropic(...)` — one construction site, no vendor-conditional branch, proven by a test asserting exactly one construction call regardless of vendor.
- `SUPPORTED_VENDORS` widened to `frozenset({"anthropic", "openai"})` — the image-capability gate. `pkg/dispatch/vendor_registry.go` and `api/v1alpha3/project_types.go` are untouched, confirming the controller-side selectability gate stays closed until plan 63-10's conformance-record commit.
- Dockerfile COPY list and build-time import guard extended for `verifier/params.py`, closing the exact "forgotten COPY" defect class flagged by Task 1's `read_first` (plan 57-20's own incident).

## Task Commits

Each task was committed atomically:

1. **Task 1: Pin langchain-openai without moving any other pin** - `0849a642` (chore)
2. **Task 2: Provider-scoped params allowlist** - `7d918149` (test, RED) → `582c6a29` (feat, GREEN)
3. **Task 3: init_chat_model construction + widened in-pod vendor gate** - `eaa2a796` (test, RED) → `1faa496a` (feat, GREEN)

**Plan metadata:** this SUMMARY commit (docs: complete plan) — pending, per worktree parallel-executor protocol.

## Files Created/Modified
- `cmd/tide-langgraph-verifier/requirements.in` - added `langchain-openai==1.3.5` with a WHY-this-version comment
- `cmd/tide-langgraph-verifier/requirements.txt` - recompiled lockfile, additions-only diff
- `cmd/tide-langgraph-verifier/verifier/params.py` - new: provider-scoped params allowlist + validation
- `cmd/tide-langgraph-verifier/verifier/tests/test_params.py` - new: 16 tests covering the full behavior block
- `cmd/tide-langgraph-verifier/verifier/__main__.py` - `_build_default_model` now uses `init_chat_model`; `SUPPORTED_VENDORS` widened; module docstring updated (no remaining `ChatAnthropic` reference)
- `cmd/tide-langgraph-verifier/verifier/tests/test_agent.py` - added `_build_default_model` construction/params tests; retargeted the pre-existing wrong-vendor test from `openai` (now supported) to `google`
- `cmd/tide-langgraph-verifier/Dockerfile` - `params.py` added to the COPY list and the build-time import guard
- `cmd/tide-langgraph-verifier/verifier/tests/test_verdict.py` - Rule 1 fix: retargeted `test_main_rejects_verify_dispatch_from_wrong_vendor` from `openai` to `google`
- `cmd/tide-langgraph-verifier/verifier/tests/test_findings_artifact.py` - Rule 1 fix: retargeted `test_unsupported_vendor_writes_no_findings` from `openai` to `google`

## Decisions Made
- `langchain-openai==1.3.5` (not the newest `1.4.x`) — see key-decisions above; verified live via `uv pip compile` diff.
- No value-range validation added in `params.py` — key allowlisting + type coercion only.
- `ToolStrategy` kept unchanged for both vendors (RESEARCH Open Question 1) rather than speculatively adding `ProviderStrategy` for OpenAI.
- `SUPPORTED_VENDORS` widening is the image-capability gate only, explicitly distinct from the controller-side selectability gate.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Two pre-existing tests broke when SUPPORTED_VENDORS widened to include "openai"**
- **Found during:** Task 3, full-suite verification after the GREEN implementation
- **Issue:** `test_main_rejects_verify_dispatch_from_wrong_vendor` (test_verdict.py) and `test_unsupported_vendor_writes_no_findings` (test_findings_artifact.py) both used `vendor="openai"` as their "unsupported vendor" fixture — a correct assumption before this plan, now stale since openai is a supported vendor as of this plan. The verdict test's specific failure mode was a crash (`FileNotFoundError` from a gate-command subprocess with no worktree set up), not a clean assertion failure, because with openai now accepted the dispatch proceeded past the vendor gate into gate-command execution.
- **Fix:** Retargeted both tests to `vendor="google"` (Gemini, explicitly out of scope this milestone per 63-CONTEXT.md and STATE.md) — still genuinely outside `SUPPORTED_VENDORS`, preserving each test's original intent (assert the unsupported-vendor gate fires) without asserting a now-false claim about openai.
- **Files modified:** `cmd/tide-langgraph-verifier/verifier/tests/test_verdict.py`, `cmd/tide-langgraph-verifier/verifier/tests/test_findings_artifact.py`
- **Verification:** Full suite (`make test-langgraph-verifier`) green at 314 passed after the fix.
- **Committed in:** `1faa496a` (Task 3 commit)

**2. [Rule 3 - Blocking] Dockerfile COPY/import-guard missing for the new params.py module**
- **Found during:** Task 3, plan-level `docker-build-langgraph-verifier` verification
- **Issue:** `__main__.py` now imports `verifier.params`, but the Dockerfile's per-file COPY list and build-time import guard (both deliberately exhaustive, not a directory COPY) had no entry for the new module — the exact "forgotten COPY" defect class plan 57-20 hit, which only surfaces at image build, never at `make test-langgraph-verifier`.
- **Fix:** Added `verifier/params.py` to the Dockerfile's COPY list and appended `verifier.params` to the build-time `python -c "import ..."` guard.
- **Files modified:** `cmd/tide-langgraph-verifier/Dockerfile`
- **Verification:** `docker build -f cmd/tide-langgraph-verifier/Dockerfile -t tide-langgraph-verifier:pin-check .` and `make docker-build-langgraph-verifier` both exit 0.
- **Committed in:** `1faa496a` (Task 3 commit)

**3. [Rule 1 - Bug] A test assertion in the RED test file itself was wrong**
- **Found during:** Task 3, GREEN verification (before committing)
- **Issue:** `test_build_default_model_threads_validated_provider_params_as_kwargs` asserted `captured["kwargs"] == {"temperature": 0.5, "top_k": 20}` exactly, but `_build_default_model` also splats `api_key` as a kwarg to `init_chat_model` — the fake capture legitimately includes it, and the strict equality was a test-authoring bug caught by running the new test against the real implementation.
- **Fix:** Loosened the assertion to check the two relevant keys individually rather than exact dict equality.
- **Files modified:** `cmd/tide-langgraph-verifier/verifier/tests/test_agent.py`
- **Verification:** Test passes; the fix does not touch production code.
- **Committed in:** `1faa496a` (Task 3 commit, part of the GREEN test-file diff)

---

**Total deviations:** 3 auto-fixed (2 Rule 1 bug fixes, 1 Rule 3 blocking fix)
**Impact on plan:** All three were necessary to reach a genuinely green, buildable state after widening SUPPORTED_VENDORS as the plan specified. No scope creep — no new features, no architectural changes.

## Issues Encountered
None beyond the deviations documented above.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- Plan 63-10 can now flip `pkg/dispatch.enabledVendors["openai"]` and widen the `ProviderConfig.Name` CEL enum in the same commit as its passing conformance record — this plan's diff deliberately left both untouched (verified: `git diff --name-only` excludes `pkg/dispatch/vendor_registry.go` and `api/v1alpha3/project_types.go`).
- The conformance suite (plan 63-10+) can exercise both vendors through the identical `_build_default_model` code path proven here — no per-vendor branch to special-case.
- `params.py`'s allowlist is ready to accept new per-vendor knobs without touching the construction site, if a future plan needs them.
- No blockers identified.

---
*Phase: 63-multi-provider-endgame-cli-deprecation-decision*
*Completed: 2026-08-09*

## Self-Check: PASSED

- FOUND: `cmd/tide-langgraph-verifier/verifier/params.py`
- FOUND: `cmd/tide-langgraph-verifier/verifier/tests/test_params.py`
- FOUND: commit `0849a642` (Task 1)
- FOUND: commit `7d918149` (Task 2 RED)
- FOUND: commit `582c6a29` (Task 2 GREEN)
- FOUND: commit `eaa2a796` (Task 3 RED)
- FOUND: commit `1faa496a` (Task 3 GREEN)
