"""Tests for verifier.reduce_prompt (Phase 63 plan 08) — the LangGraph
zero-tool `reduce` role's compiled-in system prompt, the Python successor
to internal/subagent/common/templates/task_reduce.tmpl."""

from __future__ import annotations

import pytest

from verifier.reduce_prompt import (
    NO_VERDICT_PLACEHOLDER,
    EmptyReduceSiblingsError,
    render_reduce_system_prompt,
)


def _reduce_context(**overrides):
    context = {
        "siblings": [
            {
                "name": "group-s0",
                "branch": "tide/wt-s0-uid",
                "status": "Succeeded",
                "verdict": "APPROVED (0 finding(s))",
            },
            {
                "name": "group-s1",
                "branch": "tide/wt-s1-uid",
                "status": "Succeeded",
                "verdict": None,
            },
        ],
        "minSuccess": 1,
        "strategy": "judge",
    }
    context.update(overrides)
    return context


def test_returns_non_empty_string() -> None:
    prompt = render_reduce_system_prompt(_reduce_context(), "task-uid-1")

    assert isinstance(prompt, str)
    assert prompt.strip()


def test_contains_both_sibling_names_verbatim() -> None:
    prompt = render_reduce_system_prompt(_reduce_context(), "task-uid-1")

    assert "group-s0" in prompt
    assert "group-s1" in prompt


def test_contains_each_siblings_branch_and_status() -> None:
    prompt = render_reduce_system_prompt(_reduce_context(), "task-uid-1")

    assert "tide/wt-s0-uid" in prompt
    assert "tide/wt-s1-uid" in prompt
    assert prompt.count("Succeeded") >= 2


def test_verdictless_sibling_renders_stable_placeholder() -> None:
    prompt = render_reduce_system_prompt(_reduce_context(), "task-uid-1")

    assert NO_VERDICT_PLACEHOLDER == "no verdict recorded"
    assert NO_VERDICT_PLACEHOLDER in prompt
    assert "None" not in prompt


def test_states_group_threshold_min_success_and_strategy() -> None:
    prompt = render_reduce_system_prompt(
        _reduce_context(minSuccess=2, strategy="judge"), "task-uid-1"
    )

    assert "minSuccess=2" in prompt
    assert "strategy=judge" in prompt


def test_instructs_exactly_one_winner_verbatim_no_worktree_access() -> None:
    prompt = render_reduce_system_prompt(_reduce_context(), "task-uid-1")

    assert "EXACTLY ONE" in prompt
    assert "verbatim" in prompt
    assert "worktree" in prompt
    assert "diff" in prompt
    assert "commit history" in prompt


def test_contains_task_uid() -> None:
    prompt = render_reduce_system_prompt(_reduce_context(), "distinctive-task-uid-42")

    assert "distinctive-task-uid-42" in prompt


def test_empty_sibling_list_raises_named_error() -> None:
    with pytest.raises(EmptyReduceSiblingsError):
        render_reduce_system_prompt(_reduce_context(siblings=[]), "task-uid-1")


def test_no_reduce_json_write_instruction() -> None:
    """D-06 divergence 1: the port must NOT instruct writing reduce.json —
    the zero-tool role cannot write files; the winner returns via
    structured output instead (Task 2's agent.ReduceDecision)."""
    prompt = render_reduce_system_prompt(_reduce_context(), "task-uid-1")

    assert "reduce.json" not in prompt
