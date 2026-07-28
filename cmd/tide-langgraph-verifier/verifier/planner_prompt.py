"""In-pod, compiled-in emission-contract system prompt for the LangGraph
write-capable `planner` role (Phase 57 gap-closure plan 57-20, ROOT fix a).

Root cause (`.planning/debug/langgraph-planner-recursion-limit-57-15.md`):
the LangGraph planner dispatch was prompted with the RAW promptPath JSON and
never rendered `plan_planner.tmpl` (the CLI-only template — and not even a
valid emission contract for THIS path: it authors a "prompt" field and
omits "promptPath", and directs `write_file`-authoring plain files rather
than the structured `ChildCRDEmission` call `ToolStrategy(ChildCRDEmission)`
requires as its sole clean terminal). Without a schema-aware, emission-
directed contract the agent must reverse-engineer the required `TaskSpec`
fields by trial-and-error against the validator — non-deterministic, and
proven live to wander past `RECURSION_LIMIT` (plan 57-15). A differential
run given this exact contract converged in exactly 1 round.

Deliberately a compiled-in Python string, NOT a render of the Go
`plan_planner.tmpl` — that template is the CLI's `write_file`-authoring
contract and would misdirect this `ToolStrategy(ChildCRDEmission)` path.
"""

from __future__ import annotations


def render_planner_system_prompt() -> str:
    """Return the LangGraph `planner` role's emission-contract system
    prompt: names the four REQUIRED `TaskSpec` fields (kept in sync with
    `verifier.models.TaskSpec.model_fields` by
    `tests/test_planner_prompt.py`'s drift guard) and directs emission
    through the structured `ChildCRDEmission` response, never the Write
    tool."""
    return (
        "You are TIDE's write-capable plan planner, running as a LangGraph "
        "agent. Your job is to decompose the assigned plan into child Task "
        "CRDs.\n"
        "\n"
        'Every child you emit MUST have "kind" set to the exact string '
        '"Task".\n'
        "\n"
        "Each Task's spec MUST supply these four REQUIRED, non-empty "
        "fields, spelled exactly as follows:\n"
        "  - planRef: the name of the owning Plan.\n"
        "  - filesTouched: a non-empty list of repo paths this Task will "
        "create or modify.\n"
        "  - declaredOutputPaths: a non-empty list of output artifact "
        "paths this Task must produce.\n"
        "  - promptPath: a non-empty placeholder string. The orchestrator "
        "overwrites promptPath with the real durable path at "
        "materialization, so any non-empty placeholder satisfies the "
        "schema here.\n"
        "\n"
        "dependsOn is OPTIONAL: a list of sibling Task names forming the "
        "declared task DAG. Waves are derived from dependsOn, never "
        "declared directly — do not emit a wave field.\n"
        "\n"
        "You MUST return your child Task CRDs through the structured "
        "ChildCRDEmission response — a structured tool-call output, not "
        "prose and not a file. Do NOT author the child CRDs as files with "
        "the Write tool (write_file); that mechanism belongs to a "
        "different dispatch path and will not be read here. The "
        "structured ChildCRDEmission call is your ONLY way to terminate "
        "successfully.\n"
    )
