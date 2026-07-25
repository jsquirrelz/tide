---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 08
subsystem: infra
tags: [langgraph, pydantic, dockerfile, planner-dispatch, fail-closed, terminal-reason]

# Dependency graph
requires:
  - phase: 57-06
    provides: agent.build_agent_for_role/UnknownRoleError/run_agent(role=...), ROLE_REGISTRY
  - phase: 57-02
    provides: childcrd.parse_emission/serialize_children/EmissionError
  - phase: 57-01
    provides: commit.commit_worktree/CommitError
provides:
  - "verifier/__main__.py resolves envelope Role once (D-11), fail-closed on unknown/absent role"
  - "promptPath resolution: reads the prompt from a manager-authored, workspace-confined path when env.prompt is empty"
  - "the planner dispatch branch: parse -> serialize once -> commit worktree -> write children/*.json + out.json.childCRDs -> stamp expanded childCount on the termination stub"
  - "fail-closed emission-miss handling: terminalReason=invalid_output with actionable EMISSION_MISS_REASON-prefixed detail, zero partial artifacts"
  - "Dockerfile ships childcrd.py, commit.py, verifier/models/ with a build-time import guard covering all three"
affects: [57-09, 57-10]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Role resolved exactly once at process start against agent.ROLE_REGISTRY, before build_model — never re-derived or defaulted"
    - "One serialization (childcrd.serialize_children) feeds both children/*.json and out.json's childCRDs — never two independent writers"
    - "Unexpanded childCount (out.json, producer-completeness check) vs tidepool-expanded childCount (termination stub, controller succession fallback) are deliberately distinct fields"

key-files:
  created:
    - cmd/tide-langgraph-verifier/verifier/tests/test_planner_dispatch.py
  modified:
    - cmd/tide-langgraph-verifier/verifier/__main__.py
    - cmd/tide-langgraph-verifier/Dockerfile
    - cmd/tide-langgraph-verifier/verifier/tests/conftest.py

key-decisions:
  - "run_agent_fn is called with an explicit role= kwarg ONLY on the planner branch; the verifier/system call site stays the original 2-arg form so every pre-existing test double keeps working unmodified"
  - "conftest.py's envelope_in_dict default role changed from 'executor' (never a ROLE_REGISTRY entry) to 'verifier', since this image only ever dispatches verifier/planner/reduce roles"
  - "promptPath workspace-root override uses a new TIDE_WORKSPACE_ROOT test-seam env var, following the same override pattern as tools.TIDE_WORKTREE_DIR"

patterns-established:
  - "Emission-miss fail-closed helper (_fail_emission_miss) is distinct from the generic _fail: it stamps terminalReason=invalid_output on both writers and guarantees zero children/childCRDs artifacts on any miss class"

requirements-completed: [MIG-01, MIG-02]

# Metrics
duration: 32min
completed: 2026-07-25
---

# Phase 57 Plan 08: Wire the planner dispatch entrypoint Summary

**Entrypoint resolves Role once (D-11), reads promptPath, runs the role's agent, and for planner dispatches validates+persists the structured child-CRD emission to both `out.json` and `children/*.json` from one serialization, commits the worktree deterministically, and stamps the tidepool-expanded childCount — failing closed with `terminalReason=invalid_output` on any structured-output miss.**

## Performance

- **Duration:** ~32 min
- **Tasks:** 3
- **Files modified:** 4 (1 created, 3 modified)

## Accomplishments

- `verifier/__main__.py`'s `main()` now resolves the envelope `Role` exactly once against `agent.ROLE_REGISTRY`, immediately after the vendor gate and before any model is built — an unknown/absent role fails closed before `build_model` is ever reached (D-11).
- Added `promptPath` resolution: when `env.prompt` is empty and the envelope carries a `promptPath`, the prompt is read from that path resolved+confined against a workspace root (`/workspace` default, `TIDE_WORKSPACE_ROOT` test override), with the same realpath-based confinement discipline `tools._resolve_in_worktree` uses for write-tool paths.
- Added the planner dispatch branch: parses the agent's structured output via `childcrd.parse_emission`, serializes once via `childcrd.serialize_children`, commits the worktree deterministically via `commit.commit_worktree` (an empty diff is not a failure; a `CommitError` is), writes the same serialized list to both `children/*.json` (`envelope.write_children_dir`) and `out.json`'s `childCRDs` (`envelope.write_envelope_out`), and stamps the tidepool-**expanded** `childCount` (`envelope.expanded_child_count`) onto the termination stub — distinct from `out.json`'s own unexpanded `childCount`.
- Both structured-output-miss classes (a `childcrd.EmissionError` validation failure, and a validated-but-empty `children` list) route through a single `_fail_emission_miss` helper: `exitCode=1`, `terminalReason="invalid_output"` on both `out.json` and the termination stub, an actionable `EMISSION_MISS_REASON`-prefixed detail string, and zero `children/`/`childCRDs` artifacts (a partial emission is a poisoned batch, matching `MaterializeChildCRDs`' reject-the-whole-batch posture).
- The verifier/system dispatch paths (Phase 51 command dominance, Phase 55 `env.level == "system"` pure-judgment branch) are byte-unchanged for any role other than `"planner"`.
- Dockerfile's COPY list now ships `childcrd.py`, `commit.py`, and `verifier/models/` (a deliberate directory-COPY exception to the file's per-file discipline, since the generated `*_spec.py` package is regenerated as a unit); the build-time import guard directly imports all three so an omitted COPY fails the build, not a live dispatch. Verified with a manual negative self-test (temporarily removed `childcrd.py` from the COPY list, confirmed `make docker-build-langgraph-verifier` fails with `ModuleNotFoundError`, restored).
- New `verifier/tests/test_planner_dispatch.py` (11 tests) drives `main()` fully offline: happy path, tidepool-expansion divergence between `out.json` and the stub, `promptPath` resolution/escape/missing-file, both emission-miss classes plus an empty-children variant, commit behavior (dirty vs clean worktree, compiled agent identity), and a verifier-role mixed-fleet regression pin (identical envelope shape to a planner dispatch, role alone gates the branch).

## Task Commits

Each task was committed atomically:

1. **Task 1: Resolve the role once and add the planner branch to main()** - `82a8a7a5` (feat)
2. **Task 2: Fail closed on a structured-output miss with a machine-classifiable reason** - `3260d6f0` (fix)
3. **Task 3: Extend the Dockerfile COPY list and import guard, and add the offline dispatch test** - `c7cf40a8` (test)

_Note: this plan is not TDD-gated (`type="auto"` tasks, no `tdd="true"` frontmatter); commits are feat/fix/test by content, not RED/GREEN/REFACTOR gates._

## Files Created/Modified

- `cmd/tide-langgraph-verifier/verifier/__main__.py` - role resolution, promptPath resolution, planner dispatch branch, emission-miss fail-closed helper
- `cmd/tide-langgraph-verifier/Dockerfile` - COPY list + build-time import guard extended for childcrd/commit/models
- `cmd/tide-langgraph-verifier/verifier/tests/conftest.py` - `envelope_in_dict` default role fixed from `"executor"` to `"verifier"` (deviation, see below)
- `cmd/tide-langgraph-verifier/verifier/tests/test_planner_dispatch.py` - new offline end-to-end planner dispatch coverage (11 tests)

## Decisions Made

- **`run_agent_fn` call convention split by role.** The seam's original 2-arg call (`run_agent_fn(model, prompt)`) is preserved byte-for-byte for every role except `"planner"`, which is called with an explicit `role=role` kwarg. This lets every pre-existing test double (`lambda model, prompt: ...`) keep working unmodified while still routing the planner through `agent.run_agent`'s role-aware tool/schema selection — the alternative (always passing `role=`) would have broken every existing fake in `test_findings_artifact.py`/`test_agent.py`.
- **`_fail_emission_miss` is a dedicated helper, not a reuse of `_fail`.** The generic `_fail` doesn't accept a `terminal_reason`, and the miss path needs `terminalReason="invalid_output"` on both writers plus a guarantee of zero children artifacts — codifying this as its own function keeps the invariant structural rather than convention.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] Fixed conftest.py's stale default envelope role**
- **Found during:** Task 1 (adding the universal role-resolution gate)
- **Issue:** `verifier/tests/conftest.py`'s `envelope_in_dict` fixture defaulted `"role": "executor"` — not a `ROLE_REGISTRY` key (this image only ever dispatches `verifier`/`planner`/`reduce`; the task-executor rung is deliberately not a registry entry yet, per `agent.py`'s own comment). Before this plan, `main()` never consulted `env.role` at all, so the stale default was harmless; the new D-11 fail-closed role gate would have broken every existing test in the suite that doesn't explicitly override `role` (most of them), since they'd all fail at the role gate before reaching the behavior under test.
- **Fix:** Changed the fixture default from `"executor"` to `"verifier"`, matching this image's actual dispatch space and the implicit `role="verifier"` behavior `main()` already had before this plan (via `agent.run_agent`'s own default parameter).
- **Files modified:** `cmd/tide-langgraph-verifier/verifier/tests/conftest.py`
- **Verification:** Full suite (`make test-langgraph-verifier`) passes 167/167 with the gate active; grepped every test file for a literal `"executor"` role assertion first — none exist, confirming no test depended on the stale default's specific value.
- **Committed in:** `82a8a7a5` (Task 1 commit)

---

**Total deviations:** 1 auto-fixed (1 blocking)
**Impact on plan:** Necessary for the new fail-closed role gate to coexist with the existing test suite without modifying any of the other test files (which stayed untouched, as the plan's `files_modified` list requires). No scope creep — the fixture default now matches production reality rather than a historical placeholder.

## Issues Encountered

None.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- MIG-01/MIG-02 are now a real dispatch: a planner-role envelope with a `promptPath` reads its prompt, runs the role-resolved agent, and on a valid emission produces `out.json`/`children/*.json`/a worktree commit/an expanded stub `childCount`.
- The `EMISSION_MISS_REASON`/`terminalReason="invalid_output"` contract is in place for plan 57-10's bounded re-emit loop to key on.
- Noted candidate improvement (not implemented this plan, per Task 2's scope note): `agent.py`'s planner `ToolStrategy` entry doesn't yet configure `handle_errors=...` for the cheap in-graph malformed-tool-call-argument retry path (RESEARCH.md Pitfall 1's first layer) — this plan's fail-closed helper covers the "never called the tool" / domain-violation layer only, which is the correct division of responsibility but leaves the cheaper retry layer for a future agent.py-scoped plan to add.
- `make docker-build-langgraph-verifier`, `make test-langgraph-verifier`, `make verify-langgraph-pins`, `make verify-langgraph-schema`, and `make test-verifier-readonly` all pass — the adversarial read-only proof confirms the ReadOnly-mount/no-credentials contract is unaffected by this plan's write-capable planner branch (a verify dispatch's structural isolation is orthogonal to role).

## Self-Check: PASSED

All 4 claimed files exist (`cmd/tide-langgraph-verifier/verifier/__main__.py`, `cmd/tide-langgraph-verifier/Dockerfile`, `cmd/tide-langgraph-verifier/verifier/tests/conftest.py`, `cmd/tide-langgraph-verifier/verifier/tests/test_planner_dispatch.py`) and all 3 task commit hashes (`82a8a7a5`, `3260d6f0`, `c7cf40a8`) are present in `git log --oneline --all`.

---
*Phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati*
*Completed: 2026-07-25*
