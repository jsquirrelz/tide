---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 02
subsystem: api
tags: [pydantic, datamodel-code-generator, langgraph, structured-output, crd-codegen, child-crd]

# Dependency graph
requires:
  - phase: 48-56
    provides: cmd/tide-langgraph-verifier image scaffold (verdict.py's Pydantic + fail-closed-parse idiom, ToolStrategy(GateDecision) structured-output precedent, config/crd/bases/*.yaml v1alpha3 CRD schemas)
provides:
  - Five generated Pydantic v2 spec models (Milestone/Phase/Plan/Task/Wave) sourced directly from config/crd/bases/*.yaml, committed and byte-stable
  - make gen-langgraph-models / make verify-langgraph-schema drift-gate pair mirroring verify-chart-reproducible
  - ChildCRDEmission structured-output schema (verifier/childcrd.py) MIG-02's ToolStrategy wiring will point at in a later plan
affects: [57-06-agent-role-registry, 57-remaining-plan-authoring-integration]

# Tech tracking
tech-stack:
  added: [datamodel-code-generator==0.71.0 (dev-only)]
  patterns: ["CRD sub-schema extraction -> datamodel_code_generator.generate() library call, not CLI", "--check-style drift gate (regenerate to temp dir, diff -rq against committed tree)", "model_validator canonicalizing a dict field against a generated Pydantic class when the discriminator lives on a sibling field, not embedded in the union member"]

key-files:
  created:
    - cmd/tide-langgraph-verifier/scripts/gen_models.py
    - cmd/tide-langgraph-verifier/verifier/models/__init__.py
    - cmd/tide-langgraph-verifier/verifier/models/milestone_spec.py
    - cmd/tide-langgraph-verifier/verifier/models/phase_spec.py
    - cmd/tide-langgraph-verifier/verifier/models/plan_spec.py
    - cmd/tide-langgraph-verifier/verifier/models/task_spec.py
    - cmd/tide-langgraph-verifier/verifier/models/wave_spec.py
    - cmd/tide-langgraph-verifier/verifier/childcrd.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_childcrd.py
  modified:
    - cmd/tide-langgraph-verifier/requirements-dev.in
    - cmd/tide-langgraph-verifier/requirements-dev.txt
    - Makefile

key-decisions:
  - "childcrd.py's ChildCRDSpec.spec stays dict[str, Any] + a model_validator, not a Pydantic discriminated union: ChildCRDSpec.kind sits alongside spec rather than embedded inside it, so Annotated[Union[...], Discriminator] doesn't apply to this shape."
  - "The model_validator canonicalizes spec to the generated *Spec class's own validated dump — an unrecognized field is stripped, not merely tolerated or rejected, keeping D-14's 'validated output, never a parse source' true at the field-content level."
  - "requirements-dev.txt recompiled with --constraint requirements.txt so shared transitive pins (pydantic, annotated-types) stay aligned between the runtime and dev lockfiles — a plain re-compile picked a different annotated-types version and made the two lockfiles jointly uninstallable."

patterns-established:
  - "gen_models.py's _repo_root() walk-to-go.mod mirrors conftest.py's existing helper so the script behaves identically regardless of invoking cwd."
  - "verify-langgraph-schema's diff -rq -x __pycache__ pairs a --check-style drift gate with an explicit pycache exclusion — any future Python codegen drift gate in this repo should exclude __pycache__ up front rather than discovering the false-positive live."

requirements-completed: [MIG-02]

# Metrics
duration: ~20min
completed: 2026-07-24
---

# Phase 57 Plan 02: Generated Child-Spec Models + ChildCRDEmission Schema Summary

**CRD-schema-derived Pydantic models (Milestone/Phase/Plan/Task/Wave) generated via datamodel-code-generator, gated by a `--check`-style Makefile drift target, feeding a new `ChildCRDEmission` structured-output schema that closed-enums the five-Kind allowlist and structurally forbids the two orchestrator-owned fields.**

## Performance

- **Duration:** ~20 min
- **Started:** 2026-07-24T20:28:27-04:00 (worktree base commit)
- **Completed:** 2026-07-24T20:43:13-04:00
- **Tasks:** 3
- **Files modified:** 12 (9 created, 3 modified)

## Accomplishments
- `scripts/gen_models.py` extracts `.spec.versions[v1alpha3].schema.openAPIV3Schema.properties.spec` from each of the five CRD base files and drives `datamodel_code_generator.generate()` as a library call, hard-failing (not silently emitting an empty model) when the v1alpha3 entry or the `spec` property is missing
- Five generated, byte-stable Pydantic v2 spec modules are committed under `verifier/models/`, proven stable across two consecutive regenerations (`git status --porcelain` empty) and against a negative self-test (a hand-deleted line makes `verify-langgraph-schema` fail)
- `ChildCRDEmission`/`ChildCRDSpec` (`verifier/childcrd.py`) give MIG-02's future `ToolStrategy` wiring a schema that structurally cannot represent a non-allowlisted Kind or author `sourcePath`/`sharedContext`, bounded to `MAX_EMITTED_CHILDREN = 200`
- 11 new tests pin the allowlist, the field split, the DoS bound, the per-Kind spec validation/canonicalization behavior, and byte-identical serialization for both `out.json` and `children/*.json` consumers; full suite is 117/117 green

## Task Commits

Each task was committed atomically:

1. **Task 1: Add the codegen driver, the dev pin, and the Makefile gates** - `945d0654` (feat)
2. **Task 2: Build the ChildCRDSpec / ChildCRDEmission structured-output schema** - `c7431ac1` (feat)
3. **Task 3: Round-trip and allowlist tests for the emission schema** - `ee2e54d2` (test)

**Deviation fix:** `940662f8` (fix — `__pycache__` exclusion, see below)

_Note: Task 1's fix commit landed between Task 2 and Task 3 chronologically but is scoped entirely to Task 1's Makefile addition._

## Files Created/Modified
- `cmd/tide-langgraph-verifier/scripts/gen_models.py` - CRD sub-schema extraction + datamodel-code-generator driver (plain script, `--output` flag, hard-fails on missing v1alpha3/spec)
- `cmd/tide-langgraph-verifier/verifier/models/{milestone,phase,plan,task,wave}_spec.py` - generated, committed, byte-stable Pydantic v2 models
- `cmd/tide-langgraph-verifier/verifier/models/__init__.py` - re-exports exactly the five `*Spec` classes
- `cmd/tide-langgraph-verifier/verifier/childcrd.py` - `ChildKind` Literal, `ChildCRDSpec`, `ChildCRDEmission`, `serialize_children`, `parse_emission`, `EmissionError`
- `cmd/tide-langgraph-verifier/verifier/tests/test_childcrd.py` - 11 tests covering allowlist, field split, DoS bound, canonicalization, serializer parity
- `cmd/tide-langgraph-verifier/requirements-dev.in` / `.txt` - `datamodel-code-generator==0.71.0` pin, dev-only, slopchecked `[OK]`
- `Makefile` - `gen-langgraph-models`, `verify-langgraph-schema` targets in the `##@ LangGraph Verifier Test Infra` section

## Decisions Made
- **Fallback validation path for `ChildCRDSpec.spec` (Claude's Discretion per the plan):** kept `spec: dict[str, Any]` plus a `model_validator` rather than a true Pydantic discriminated union, because `kind` sits on the sibling/parent object rather than embedded inside each generated `*Spec` class — Pydantic's `Annotated[Union[...], Discriminator("kind")]` machinery requires the discriminator literal to live on the union member itself, which the generated CRD-derived models don't (and shouldn't) carry. Documented in the module docstring per the plan's requirement to record which path was taken.
- **Validation canonicalizes `spec`, not just checks it:** after a successful per-Kind validation, `self.spec` is replaced with the generated model's own `model_dump()`. An unrecognized field is silently stripped rather than passed through — this makes D-14's "the files are a serialization of validated output, never a parse source" true at the field-content level, not only at the file-vs-structured-output level. Pinned by `test_task_spec_field_absent_from_generated_taskspec_is_stripped_not_rejected`.
- **`requirements-dev.txt` recompiled with `--constraint requirements.txt`:** a plain `uv pip compile requirements-dev.in` resolved `annotated-types==0.8.0`, conflicting with `requirements.txt`'s already-pinned `annotated-types==0.7.0` (both files get installed together by `make test-langgraph-verifier`). Constraining against the runtime lockfile keeps shared transitive pins aligned.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] `verify-langgraph-schema` false-positived on `__pycache__`**
- **Found during:** Task 3, running `make verify-langgraph-schema` after the pytest suite had already imported `verifier.models` (creating `verifier/models/__pycache__/`, gitignored but present in the working tree)
- **Issue:** `diff -rq` compared the full committed `verifier/models/` tree — including the untracked `__pycache__` directory — against a freshly-regenerated temp dir that never has one, so the gate failed on every run after the test suite had executed once, with no actual schema drift
- **Fix:** Added `-x __pycache__` to the `diff -rq` invocation in the `verify-langgraph-schema` target
- **Files modified:** `Makefile`
- **Verification:** Ran `make test-langgraph-verifier` (regenerates `__pycache__`) immediately followed by `make verify-langgraph-schema` — passes cleanly
- **Committed in:** `940662f8`

**2. [Rule 1 - Bug] `requirements-dev.txt` compiled without `--constraint requirements.txt` produced an uninstallable pair**
- **Found during:** Task 1, first `make gen-langgraph-models` run
- **Issue:** `uv pip compile requirements-dev.in` (no constraint) resolved `annotated-types==0.8.0` for `datamodel-code-generator`'s pydantic dependency chain, but `requirements.txt` already pins `annotated-types==0.7.0` for the runtime `pydantic==2.13.4` — installing both lockfiles together (as `make test-langgraph-verifier`/`gen-langgraph-models`/`verify-langgraph-schema` all do) failed with "No solution found when resolving dependencies"
- **Fix:** Recompiled with `uv pip compile requirements-dev.in --generate-hashes --python-platform linux --python-version 3.13 --constraint requirements.txt --output-file requirements-dev.txt`, which reused the already-pinned `annotated-types==0.7.0`
- **Files modified:** `cmd/tide-langgraph-verifier/requirements-dev.txt`
- **Verification:** `make gen-langgraph-models` installs and runs cleanly
- **Committed in:** `945d0654` (part of Task 1's commit — caught before the task's first commit, not a separate fix commit)

---

**Total deviations:** 2 auto-fixed (both Rule 1 — bugs caught during verification, not scope changes)
**Impact on plan:** Both fixes were necessary for the plan's own stated verification commands to pass reliably; no scope creep beyond the plan's three tasks.

## Issues Encountered
None beyond the two auto-fixed deviations above.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
- `ChildCRDEmission`/`ChildCRDSpec` exist and are fully tested but NOT yet wired into `agent.py`'s `ToolStrategy` or any `ROLE_REGISTRY` — that integration is explicitly a later plan (57-06 per the phase's pattern map), consistent with this plan's `files_modified` scope (`childcrd.py` + its test only, no `agent.py`/template changes).
- The generated `*Spec` models mirror the real CRD schema exactly, including fields the orchestrator overwrites at materialization time regardless of model input (every Kind's parent-ref field via `stampParentRef`; `TaskSpec.promptPath` from `SourcePath`). A model must still supply SOME schema-valid placeholder for these at emission time — this mirrors existing CLI-planner behavior with parent-ref fields today, not a new constraint. The prompt-template-authoring plan should account for this when instructing the model what to emit for Task children.
- `make gen-langgraph-models` / `make verify-langgraph-schema` are ready for any future CRD schema change in this phase's remaining plans (e.g. D-01's `TidepoolSpec` per-sibling override field) to be caught as a build-gate failure rather than a live-run surprise.

---
*Phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati*
*Completed: 2026-07-24*

## Self-Check: PASSED

All 13 created/modified files verified present on disk; all 5 task/fix/docs commit hashes (`945d0654`, `c7431ac1`, `940662f8`, `ee2e54d2`, `6392bb7c`) verified in `git log`.
