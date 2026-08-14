---
status: resolved
trigger: "Plan 57-15 live billable plan-rung shadow-pair: LangGraph candidate sibling (role=planner, claude-sonnet-4-6, tide-langgraph-verifier:test) crashed with 'agent-error: Recursion limit of 100 reached without hitting a stop condition', 0 children/0 commits. CLI sibling succeeded. Confirm/refute the code-derived hypothesis that the planner never calls the ChildCRDEmission structured-output tool by observing the actual tool-call sequence."
created: 2026-07-28
updated: 2026-07-28
---

## Current Focus

hypothesis: CONFIRMED IN ROOT, REFINED IN MECHANISM. The LangGraph planner is prompted with the RAW promptPath JSON ({"spec":{"prompt":...}}) — plan_planner.tmpl is NEVER rendered for the LangGraph path — so the agent gets zero emission guidance and zero TaskSpec schema. Under ToolStrategy(ChildCRDEmission) its only clean terminal is a schema-VALID ChildCRDEmission call. The model DOES reach the emission tool (refuting the literal "never calls it" prediction), but because it was never told the required TaskSpec fields, its emissions fail validation and it must guess-and-retry (handle_errors=True feeds the pydantic error back) while also being tempted to explore/author with its file tools. Whether it lands a valid emission within 100 graph steps is NON-DETERMINISTIC; the live sonnet-4-6 run did not, and crashed with GraphRecursionError (caught as "agent-error").
test: DONE — 8 real billable sonnet-4-6 runs locally (direct API, s1's exact prompt + worktree) with streamed tool calls; plus a differential run with a schema-aware emission-directed prompt.
expecting: n/a (complete).
next_action: none — diagnosis complete, no fix applied (diagnose-only). Fix belongs in a gap-closure plan (57-20).

## Symptoms

expected: LangGraph planner sibling emits schema-constrained child Task CRDs (via ChildCRDEmission) and the pod exits 0, mirroring the CLI sibling's success.
actual: LangGraph sibling pod exits 1 with terminationMessage reason "agent-error: Recursion limit of 100 reached without hitting a stop condition. You can increase the limit by setting the `recursion_limit` config key." childCount=0, changedFileCount=0, gateDecision="", terminalReason="". Its worktree branch is byte-identical to the run branch tip (no commits).
errors: "agent-error: Recursion limit of 100 reached without hitting a stop condition" (GRAPH_RECURSION_LIMIT)
reproduction: Live billable plan-rung shadow-pair, kind cluster tide-test, namespace tide-shadow-pair-plan-rung, 2026-07-28. Bundle: .planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-15-rung1-billable-proof/. sonnet-4-6, tide-langgraph-verifier:test image.
started: First observed at production-tier full-scale. Same fixture + same model (sonnet-4-6) SUCCEEDED with childCount=2 in plan 57-14 mechanics lap and on the cheap tier in 57-18 (2 children) — production-tier / non-deterministic-appearing.

## Eliminated

## Evidence

- timestamp: 2026-07-28 (code read)
  checked: cmd/tide-langgraph-verifier/verifier/agent.py:78-93 (ROLE_REGISTRY) and :126-154 (run_agent)
  found: role="planner" resolves to tools=[git_read, read_file, write_file, edit_file, run_gate_command] and response_format=ToolStrategy(ChildCRDEmission). run_agent calls compiled.invoke() with config={"recursion_limit": RECURSION_LIMIT=100}. The structured_response is only set when the model calls the synthesized structured-output tool; "a run that ends without calling the structured-output tool leaves structured_response unset."
  implication: The ChildCRDEmission tool-call is the terminal that populates childCRDs. A run that never calls it either returns prose (fail-closed emission-miss) or, if it never produces a terminal at all, loops to the recursion limit.

- timestamp: 2026-07-28 (code read)
  checked: cmd/tide-langgraph-verifier/verifier/__main__.py:376-415 (planner prompt resolution + dispatch) and _handle_planner_result:165-222
  found: For role=="planner" with an empty inline prompt, __main__.py reads the promptPath FILE CONTENT DIRECTLY (Path(resolved_prompt_path).read_text()) and passes it verbatim to run_agent(model, prompt, role="planner"). There is NO plan_planner.tmpl rendering and NO .spec.prompt extraction on the LangGraph path. The planner result is consumed ONLY as childcrd.parse_emission(result_text) — the ChildCRDEmission structured output — NOT from children/*.json on disk. The recursion-limit error is raised from run_agent's compiled.invoke() and caught by the `except Exception as exc: return _fail(... f"agent-error: {exc}")` at :411-412.
  implication: The LangGraph agent never receives the plan_planner.tmpl scaffold (the "HOW TO EMIT" contract, the JSON shape, the file-touch rule). And write_file'd children are ignored — only the ChildCRDEmission structured call counts.

- timestamp: 2026-07-28 (code read)
  checked: internal/subagent/anthropic/subagent.go:241-268 (CLI in-pod prompt read + template render) and readPromptArtifact:757-785
  found: The CLI (claude-subagent) path DOES render plan_planner.tmpl in-pod. readPromptArtifact json.Unmarshal's the promptPath artifact and extracts .spec.prompt (the fixture-prompt.md text), sets in.Prompt, then LoadPromptTemplate("planner","plan").Execute(in) wraps it in the full template (including "Use your Write tool to create ONE JSON file per Task"). This is ASYMMETRIC with the LangGraph path.
  implication: The two siblings receive DIFFERENT prompts. CLI gets the full rendered plan_planner.tmpl; LangGraph gets the raw promptPath file.

- timestamp: 2026-07-28 (live cluster PVC read, debug pod shadow-pair-debug2, tide-projects PVC)
  checked: /pvc/56c826f1-b938-4018-8d6a-caf993a9cc4f/workspace/children/shadow-pair-plan-rung-task.json — the exact file s1's envelope promptPath pointed at
  found: The file is the RAW seeded artifact: {"spec":{"prompt":"<!-- fixture-prompt.md ... --> Decompose this plan into Tasks that add a small Farewell feature ..."}}. This is the literal, unmodified promptPath JSON. The LangGraph agent received this raw JSON blob as BOTH its system_prompt AND user message. It contains NO emission instructions of any kind (neither "use your Write tool" nor "call the emission tool") — only the fixture's WHAT-to-do prose, wrapped in JSON.
  implication: GROUND TRUTH confirms the LangGraph planner is prompted with raw {"spec":{"prompt":...}} JSON and never told how to terminate. Under ToolStrategy(ChildCRDEmission) the sole terminal is a tool it is never told exists.

- timestamp: 2026-07-28 (LIVE REPRO — 8 billable sonnet-4-6 runs, direct Anthropic API, s1's exact 2181-byte prompt + a git worktree mirroring s1's main.go)
  checked: build_agent_for_role(model, "planner", system_prompt=<raw promptPath JSON>), streamed tool-call sequence, recursion_limit 60 & 100
  found: |
    OBSERVED TOOL-CALL SEQUENCE (representative, recursion_limit=100):
      [round 1] read_file main.go ; read_file main_test.go (not found)
      [round 2] read_file go.mod (not found)
      [round 3] git_read ls-tree HEAD
      [round 4] git_read log --oneline -5
      [round 5] ChildCRDEmission (children=2) -> VALIDATION FAILED:
                "spec does not match the generated TaskSpec schema for kind 'Task':
                 3 validation errors: declaredOutputPaths Field required,
                 planRef Field required, promptPath Field required"
      [round 6] ChildCRDEmission (children=2) -> OK ("Returning structured response")
    Across 7 raw-prompt runs: EVERY run's FIRST ChildCRDEmission call failed validation
    (emission_fail=1) for the SAME missing required fields; the model recovered on the
    2nd attempt (emission_ok=1). None hit the recursion limit in my repro (the model
    reliably recovered by retry 2), confirming the failure is NON-DETERMINISTIC — the
    live run wandered/retried past 100 graph steps and crashed.
  implication: |
    The model DOES call ChildCRDEmission (refutes the literal "never calls it" prediction).
    The loop driver is schema-BLINDNESS: the model was never given the required TaskSpec
    fields (they live in the UNRENDERED plan_planner.tmpl), so its emissions fail the
    ChildCRDEmission ToolStrategy validator; handle_errors=True feeds the error back for
    an unbounded-until-recursion-limit guess-and-retry, interleaved with tool exploration.
    Raising the recursion limit would NOT fix this — it is not a genuine budget need.

- timestamp: 2026-07-28 (DIFFERENTIAL fix-direction run)
  checked: same agent (planner tools + ToolStrategy(ChildCRDEmission)) given a ROLE-CORRECT prompt naming the required TaskSpec fields (planRef/filesTouched/declaredOutputPaths/promptPath) and directing emission via the ChildCRDEmission structured tool (NOT "use your Write tool")
  found: outcome=converged, rounds=1, first_emission=OK, emission_fail=0. The agent called ChildCRDEmission ONCE, on round 1, and it validated cleanly — no wandering, no retry, no exploration.
  implication: Confirms the root cause is the missing schema-aware, emission-tool-directed prompt (and validates fix direction (a) below). Not a budget shortfall.

- timestamp: 2026-07-28 (schema-mismatch cross-check)
  checked: plan_planner.tmpl:24-36 (authored JSON shape) vs cmd/tide-langgraph-verifier/verifier/models/task_spec.py:214-268 (generated TaskSpec that ChildCRDEmission validates against)
  found: The template's authored spec shape uses field "prompt" and OMITS "promptPath"; the generated TaskSpec REQUIRES promptPath (constr min_length=1) and has no "prompt" field. So even rendering plan_planner.tmpl VERBATIM for the LangGraph agent would still produce ChildCRDEmission validation failures (missing promptPath) AND misdirect it to "Use your Write tool" (the CLI file-authoring mechanism, not the structured-output tool).
  implication: The shared CLI template is NOT a valid emission contract for the LangGraph ChildCRDEmission path. The fix must be a LangGraph-role-specific prompt, not "render the existing shared template".

## Resolution

root_cause: |
  The LangGraph `planner` dispatch (tide-langgraph-verifier image) is prompted with the
  RAW promptPath artifact — literally {"spec":{"prompt":"<fixture>"}} JSON — because
  verifier/__main__.py's planner path reads the promptPath file content directly
  (Path(...).read_text()) and NEVER renders plan_planner.tmpl (only the CLI/claude-subagent
  path renders it, via anthropic/subagent.go:readPromptArtifact + LoadPromptTemplate).
  So the agent receives no emission instructions and no TaskSpec schema. Its only clean
  terminal under ToolStrategy(ChildCRDEmission) is a SCHEMA-VALID ChildCRDEmission call, but
  it must reverse-engineer the required TaskSpec fields (planRef, filesTouched,
  declaredOutputPaths, promptPath — all required/non-empty) by trial-and-error against the
  validator (handle_errors=True retries). Every observed run's first emission failed
  validation for exactly those missing fields. Convergence within RECURSION_LIMIT=100 is
  non-deterministic (the model may wander with its file/git tools, or take the fixture's
  "add Farewell to main.go" literally and author via write_file, never landing a valid
  emission); the live sonnet-4-6 run did not converge and raised GraphRecursionError, caught
  by main() as "agent-error". Compounding: plan_planner.tmpl's authored shape ("prompt", no
  "promptPath") does not even match the generated TaskSpec ChildCRDEmission validates against,
  so the shared CLI template is not a correct emission contract for this path.
fix: NOT APPLIED (diagnose-only). See fix-shape recommendation below / in the returned diagnosis.
verification: |
  Root cause proven by (1) ground-truth PVC read of the exact prompt file s1 received;
  (2) 8 billable live sonnet-4-6 runs showing every first-emission validation failure on the
  raw prompt; (3) a differential run where a schema-aware, emission-tool-directed prompt
  converges cleanly in 1 round. Fix itself is unverified (belongs to gap-closure plan 57-20).
files_changed: []

## Closure (2026-08-13, v1.0.10 milestone-close triage)

Fix verified landed at HEAD: cmd/tide-langgraph-verifier/verifier/planner_prompt.py — compiled-in emission-contract system prompt whose module docstring cites this exact defect (raw promptPath JSON, no emission instructions); Phase 57/63 planner-rung arc.
