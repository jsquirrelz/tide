---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 06
subsystem: langgraph-verifier
tags: [langgraph, role-registry, envelope, child-crds, fail-closed]
dependency-graph:
  requires: ["57-01", "57-02"]
  provides:
    - "ROLE_REGISTRY / build_agent_for_role (verifier.agent)"
    - "write_envelope_out(child_crds=...) / write_children_dir / expanded_child_count / write_termination_stub(child_count=...) (verifier.envelope)"
  affects:
    - "cmd/tide-langgraph-verifier/verifier/agent.py"
    - "cmd/tide-langgraph-verifier/verifier/envelope.py"
tech-stack:
  added: []
  patterns:
    - "role-gated tool registry resolved once at process start, fail-closed on unknown/absent role"
    - "one serializer (childcrd.serialize_children) feeds both out.json's childCRDs and children/*.json"
key-files:
  created: []
  modified:
    - cmd/tide-langgraph-verifier/verifier/agent.py
    - cmd/tide-langgraph-verifier/verifier/envelope.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_agent.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py
decisions: []
metrics:
  duration: "~50 minutes"
  completed: "2026-07-25"
---

# Phase 57 Plan 06: ROLE_REGISTRY + envelope child-emission writer Summary

Unified the LangGraph image behind one fail-closed, role-gated tool registry (D-09/D-11) and taught the envelope writer to carry structured child CRD emission end-to-end, including the previously-missing tidepool-expanded `childCount` on the termination stub.

## What Was Built

**`verifier/agent.py`** — `ROLE_REGISTRY: dict[str, tuple[list, Any]]` maps exactly three envelope roles to their `(tools, response_format)` pair:
- `verifier` → `[git_read, run_gate_command]` + `ToolStrategy(GateDecision)` (byte-preserved original behavior)
- `planner` → `[git_read, read_file, write_file, edit_file, run_gate_command]` + `ToolStrategy(ChildCRDEmission)`
- `reduce` → `[]` + `ToolStrategy(GateDecision)` (zero tools, per Phase 56 D-06 — refs never blobs)

`build_agent_for_role(model, role, *, system_prompt=None)` resolves the registry exactly once and raises `UnknownRoleError` for any non-key role — including `""` and `None` — with no default-to-verifier fallback and no tool-list union. `build_agent` survives as a thin `build_agent_for_role(model, "verifier", ...)` wrapper. `run_agent` now takes `role: str = "verifier"`, threads it into `build_agent_for_role`, and generalizes the structured-response check to `ROLE_REGISTRY[role]`'s `response_format.schema` instead of a hardcoded `GateDecision` isinstance check — so a planner dispatch's `ChildCRDEmission` structured response serializes the same way a verifier's `GateDecision` always has.

No task-executor rung entry exists in the registry (MIG-05/Phase 60 owns that rung); an acceptance criterion asserts a literal grep for the role string returns zero, so the file deliberately avoids spelling it out even in comments.

**`verifier/envelope.py`** — `write_envelope_out` gained `child_crds: list[dict] | None = None`. When set, it joins `childCRDs` (verbatim) and `childCount` (`len(child_crds)`, UNEXPANDED) in one branch; both keys are omitted together when `None`, mirroring Go's `omitempty` on both fields and keeping `IsEnvelopeComplete`'s `len(ChildCRDs)==ChildCount` invariant satisfiable.

`write_children_dir(dir_path, *, children)` writes one `<name>.json` per child, verbatim, mirroring `write_findings`'s writer idiom (mkdir-parents, write_bytes, chmod 0o644). Filenames are sanitized to `[A-Za-z0-9._-]` and re-confirmed via `os.path.realpath` containment (the same two-layer discipline `verifier/tools.py`'s `_resolve_in_worktree` established); a disallowed character, an escaping path, or a duplicate name all raise `ChildWriteError` rather than silently coalescing.

`expanded_child_count(children)` mirrors `pkg/dispatch/envelope.go`'s `expandedChildCount`/`childExpansionCount` exactly: non-`Task` children count 1; a `Task` child with `spec.tidepool.n` present as an int `>= 2` counts `n + 1`; anything malformed (no tidepool block, `n < 2`, non-int `n`, non-dict `spec`) falls back to 1 — never raises.

`write_termination_stub` gained `child_count: int = 0`, joined into the stub dict UNCONDITIONALLY under the Go key `childCount` (never `omitempty`, never subject to the reason-truncation loop). This closes the producer/consumer gap the plan named explicitly: `plan_controller.go` reads `TerminationStub.ChildCount` as the `expected` succession-gating value when a full envelope read fails (`envReadOK=false`); before this plan, Python's writer never emitted the key at all, so a planner that authored children but hit a transient read failure would report `childCount=0` and let the level Succeed before its children existed — the same producer-never-populates-a-fallback-field shape as the P51 verdict-relay defect. The caller is responsible for passing the *expanded* count (via `expanded_child_count`), never `len(childCRDs)` — this two-counter distinction (`write_envelope_out`'s unexpanded vs. `write_termination_stub`'s expanded) is pinned by an explicit test on one shared input so a future "consistency" edit can't collapse them.

**Tests** — `test_agent.py` gained a shared `_install_create_agent_spy` fixture-style helper and six new tests: unknown/empty/None role all raise `UnknownRoleError` with `create_agent` never called (3 tests, satisfying `-k fail_closed_registry` with room to spare); the verifier role's captured tool list (asserted on the actual argument `create_agent` received, not the registry literal) omits `write_file`/`edit_file`; the planner role's captured tools include both write tools and `response_format.schema is ChildCRDEmission`; the reduce role's captured tools list is empty. `test_envelope.py` gained fourteen new tests covering the no-children byte-parity path, the `childCRDs`/`childCount` join, `write_children_dir`'s happy path plus rejection of unsafe/duplicate names, the stub's always-present `childCount` (default 0), a six-row Go/Python parity table for `expanded_child_count` referencing `childExpansionCount` by name, the two-counter distinction on one shared input, and the WR-01 truncation-loop timeout guard extended to cover `child_count`.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Updated `test_run_agent_passes_explicit_recursion_limit`'s monkeypatch target**
- **Found during:** Task 1 verification
- **Issue:** The plan's explicit instruction to thread `role` into `build_agent_for_role` inside `run_agent` (rather than calling `build_agent`) meant the pre-existing test's `monkeypatch.setattr(agent, "build_agent", ...)` no longer intercepted `run_agent`'s call path, breaking the test.
- **Fix:** Changed the monkeypatch target to `agent.build_agent_for_role` (with a `role` parameter accepted by the stub lambda) so the test still verifies `RECURSION_LIMIT` is passed explicitly at invoke time.
- **Files modified:** `cmd/tide-langgraph-verifier/verifier/tests/test_agent.py`
- **Commit:** `45638b91`

**2. [Rule 3 - Blocking] Reworded a code comment to avoid a literal grep match on the excluded role string**
- **Found during:** Task 1 self-check against acceptance criteria
- **Issue:** `grep -c '"executor"' agent.py` returned 1 because an explanatory comment spelled out the excluded role name in quotes, even though no registry entry existed for it.
- **Fix:** Reworded the comment to describe the exclusion without the literal quoted string, keeping the grep a true negative while preserving the rationale (MIG-05/Phase 60 owns that rung).
- **Files modified:** `cmd/tide-langgraph-verifier/verifier/agent.py`
- **Commit:** `45638b91`

### Out-of-Scope Discovery (not fixed — logged to deferred-items.md)

**`make verify-langgraph-schema` fails** on a pre-existing cross-plan regeneration gap: `verifier/models/task_spec.py` was last regenerated at commit `945d0654` (plan 57-02), but the CRD file `config/crd/bases/tideproject.k8s_tasks.yaml` was subsequently changed by commit `5ad5e0fe` (plan 57-03, a sibling wave-1 plan merged into this worktree) to add `DispatchOverride`/`Rung`/`SiblingOverride`. None of this plan's `files_modified` touch `config/crd/bases/` or `verifier/models/`, so this is out of scope per the executor's scope-boundary rule. `make test-langgraph-verifier`, `make verify-langgraph-pins`, and the D-11 proof all pass independently. Logged in `.planning/phases/57-.../deferred-items.md` under "From Plan 57-06" for a gap-closure plan.

## Verification

- `make test-langgraph-verifier` — 156 passed, exit 0
- `cd cmd/tide-langgraph-verifier && python -m pytest verifier/tests/test_agent.py -k fail_closed_registry -q` — 4 passed
- `cd cmd/tide-langgraph-verifier && python -m pytest verifier/tests/test_envelope.py -k child_count -q` — 10 passed
- `make verify-langgraph-pins` — exit 0
- `make verify-langgraph-schema` — FAILS on the pre-existing cross-plan (57-02/57-03) regeneration gap documented above; not caused by this plan
- All Task-level acceptance-criteria greps/one-liners from the PLAN.md ran individually and passed

## Self-Check: PASSED

- FOUND: cmd/tide-langgraph-verifier/verifier/agent.py
- FOUND: cmd/tide-langgraph-verifier/verifier/envelope.py
- FOUND: cmd/tide-langgraph-verifier/verifier/tests/test_agent.py
- FOUND: cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py
- FOUND commit 45638b91 (Task 1)
- FOUND commit 801bf7a8 (Task 2)
- FOUND commit 845d36fa (Task 3)
