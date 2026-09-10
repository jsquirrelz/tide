"""In-pod, compiled-in system prompt for the LangGraph zero-tool `reduce`
role (Phase 63 plan 08 — MIG-06's removal prerequisite) — the Python
successor to internal/subagent/common/templates/task_reduce.tmpl.

Deliberately a compiled-in Python string, NOT a render of the Go
task_reduce.tmpl template — mirrors the planner_prompt.py / executor_prompt.py
divide (see planner_prompt.py's own module doc comment): the Go template is
the CLI reduce judge's own contract (it directs the model to WRITE its
decision to a file via a Write tool) and would misdirect this image's
zero-tool reduce dispatch, whose winner and rationale return through a
structured ToolStrategy response instead (Task 2, agent.ReduceDecision).

Every semantic constraint task_reduce.tmpl carries survives the port: the
judge's identity as a tidepool reduce judge selecting exactly one winner
among independent sibling attempts at the same objective; the no-tools/
no-worktree-access constraint (judgment comes from the sibling table
alone, never a diff or commit history); the sibling table itself
(name/branch/status/verdict, with a stable placeholder when a sibling
carries no recorded verdict); the group threshold line (minSuccess/
strategy); the instruction to pick exactly one winner from the listed
names verbatim, no partial or invented name; and the dispatch's task UID.

Two deliberate divergences from the Go template (Phase 63 plan 08 — the
reduce role's zero-tool boundary from Phase 56 D-06 is NOT reopened here):

  1. task_reduce.tmpl instructs the model to WRITE its decision to
     /workspace/envelopes/{TaskUID}/reduce.json via a Write tool. The
     LangGraph reduce role has ZERO tools (agent.ROLE_REGISTRY["reduce"])
     and cannot write files. This prompt instead directs the winner
     through the structured response Task 2 establishes
     (agent.ReduceDecision) — the process, not the model, writes the
     envelope (verifier.__main__'s reduce branch, Task 3).
  2. task_reduce.tmpl asks for the rationale in the final response TEXT.
     Here the rationale is a FIELD of the structured response
     (agent.ReduceDecision.rationale) alongside the winner, not separate
     prose.
"""

from __future__ import annotations

from typing import Any

# The stable placeholder a sibling with no recorded LoopStatus.LastEvaluation
# renders instead of an empty field or a Python `None` — byte-identical to
# task_reduce.tmpl's own `{{else}}no verdict recorded{{end}}` fallback text
# (the D-14.1 stub-image ceiling-prong compatibility case, mirroring
# ReduceSiblingSummary's own doc comment in pkg/dispatch/envelope.go).
NO_VERDICT_PLACEHOLDER = "no verdict recorded"


class EmptyReduceSiblingsError(ValueError):
    """Raised by [render_reduce_system_prompt] when the reduce dispatch's
    sibling table is empty. A judge prompt with no candidates to choose
    from is a caller bug — task_controller.go's buildReduceEnvelopeIn
    always populates at least one sibling row for a real reduce dispatch —
    so failing closed HERE, at render time, is cheaper than letting an
    empty-choice prompt reach the model and produce an invented winner
    downstream."""


def render_reduce_system_prompt(reduce: dict[str, Any], task_uid: str) -> str:
    """Return the LangGraph `reduce` role's system prompt for `reduce` (the
    envelope's `EnvelopeIn.reduce` dict — `{"siblings": [...],
    "minSuccess": int, "strategy": str}`, the SAME wire shape
    pkg/dispatch.ReduceDispatchContext serializes) and `task_uid`.

    Each sibling row is `{"name": str, "branch": str, "status": str,
    "verdict": str | None}` — matching ReduceSiblingSummary's JSON tags
    exactly. `verdict` renders NO_VERDICT_PLACEHOLDER when absent, empty,
    or None, never an empty field or the Python string "None".

    Raises EmptyReduceSiblingsError when `reduce` carries no siblings — see
    that error's own docstring for the fail-closed rationale.
    """
    siblings = (reduce or {}).get("siblings") or []
    if not siblings:
        raise EmptyReduceSiblingsError(
            "reduce dispatch context carries zero siblings; refusing to "
            "render a judge prompt with nothing to choose from"
        )

    sibling_rows = "\n".join(
        f"  - name: {sibling.get('name', '')}\n"
        f"    branch: {sibling.get('branch', '')}\n"
        f"    status: {sibling.get('status', '')}\n"
        f"    verdict: {sibling.get('verdict') or NO_VERDICT_PLACEHOLDER}"
        for sibling in siblings
    )
    min_success = reduce.get("minSuccess", 0)
    strategy = reduce.get("strategy", "")

    return (
        "You are TIDE's tidepool reduce judge — selecting exactly one "
        "winner among independent sibling attempts at the same "
        "objective.\n"
        "\n"
        "You have no tools beyond your own structured response. Judge "
        "from the sibling table below alone — you cannot read any "
        "sibling's worktree, diff, or commit history.\n"
        "\n"
        f"Siblings (choose your winner from EXACTLY these {len(siblings)} "
        "names, no others):\n"
        f"{sibling_rows}\n"
        "\n"
        f"Group threshold: reduce.minSuccess={min_success}, "
        f"strategy={strategy}.\n"
        "\n"
        "Your job:\n"
        "  - Pick EXACTLY ONE winner from the sibling names listed above "
        "— verbatim, no other name, no partial name, no name not in the "
        "list.\n"
        "  - Return your winner and your rationale through your "
        "structured response, not as a file — you have no file-writing "
        "tool.\n"
        "  - Do NOT commit any code changes — you have no worktree and "
        "nothing to commit.\n"
        "\n"
        f"TaskUID: {task_uid}\n"
    )
