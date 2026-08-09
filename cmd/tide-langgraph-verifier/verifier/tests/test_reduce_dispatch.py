"""Tests for the LangGraph `reduce` role's agent wiring and dispatch flow
(Phase 63 plan 08, MIG-06's removal prerequisite) — the successor to
task_reduce.tmpl's CLI-only file-based reduce.json contract."""

from __future__ import annotations

from typing import Any

from langchain_core.messages import AIMessage

from verifier import agent
from verifier.childcrd import ChildCRDEmission
from verifier.verdict import GateDecision

# ---------------------------------------------------------------------------
# agent.py — ROLE_REGISTRY + ReduceDecision + validate_reduce_winner (Task 2)
# ---------------------------------------------------------------------------


def test_reduce_role_builds_with_zero_tools_and_reducedecision_format(monkeypatch) -> None:
    calls: list[dict[str, Any]] = []

    def _spy(model, *, tools, system_prompt=None, response_format=None):
        calls.append({"tools": tools, "response_format": response_format})
        return object()

    monkeypatch.setattr(agent, "create_agent", _spy)

    agent.build_agent_for_role(object(), "reduce")

    assert calls[0]["tools"] == []
    assert calls[0]["response_format"].schema is agent.ReduceDecision


def test_reduce_decision_carries_winner_and_rationale() -> None:
    decision = agent.ReduceDecision(winner="group-s0", rationale="best test coverage")

    assert decision.winner == "group-s0"
    assert decision.rationale == "best test coverage"


def test_verifier_planner_executor_registry_entries_unchanged() -> None:
    verifier_tools, verifier_format = agent.ROLE_REGISTRY["verifier"]
    assert {t.name for t in verifier_tools} == {"git_read", "run_gate_command"}
    assert verifier_format.schema is GateDecision

    planner_tools, planner_format = agent.ROLE_REGISTRY["planner"]
    assert {t.name for t in planner_tools} == {
        "git_read",
        "read_file",
        "write_file",
        "edit_file",
        "run_gate_command",
    }
    assert planner_format.schema is ChildCRDEmission

    executor_tools, executor_format = agent.ROLE_REGISTRY["executor"]
    assert {t.name for t in executor_tools} == {
        "git_read",
        "read_file",
        "write_file",
        "edit_file",
        "run_gate_command",
        "run_command",
    }
    assert executor_format is None


def test_validate_reduce_winner_accepts_exact_match() -> None:
    result_text = agent.ReduceDecision(winner="group-s1", rationale="cleaner diff").model_dump_json()

    winner = agent.validate_reduce_winner(result_text, ["group-s0", "group-s1"])

    assert winner == "group-s1"


def test_validate_reduce_winner_rejects_non_member_name() -> None:
    result_text = agent.ReduceDecision(
        winner="not-a-sibling", rationale="hallucinated"
    ).model_dump_json()

    winner = agent.validate_reduce_winner(result_text, ["group-s0", "group-s1"])

    assert winner == ""


def test_validate_reduce_winner_rejects_case_differing_near_match() -> None:
    result_text = agent.ReduceDecision(winner="GROUP-S0", rationale="case drift").model_dump_json()

    winner = agent.validate_reduce_winner(result_text, ["group-s0", "group-s1"])

    assert winner == ""


def test_validate_reduce_winner_rejects_whitespace_differing_near_match() -> None:
    result_text = agent.ReduceDecision(
        winner=" group-s0", rationale="whitespace drift"
    ).model_dump_json()

    winner = agent.validate_reduce_winner(result_text, ["group-s0", "group-s1"])

    assert winner == ""


def test_validate_reduce_winner_no_structured_response_prose_fallback_yields_empty() -> None:
    """A run that never calls the synthesized structured-output tool falls
    back to prose text (run_agent's own documented behavior) — that text is
    not a parseable ReduceDecision document, so validation yields empty,
    never a guessed winner."""
    winner = agent.validate_reduce_winner(
        "I think group-s0 is better.", ["group-s0", "group-s1"]
    )

    assert winner == ""


def test_validate_reduce_winner_empty_winner_field_yields_empty() -> None:
    result_text = agent.ReduceDecision(winner="", rationale="no clear winner").model_dump_json()

    winner = agent.validate_reduce_winner(result_text, ["group-s0", "group-s1"])

    assert winner == ""


def test_run_agent_reduce_role_uses_caller_supplied_system_prompt(monkeypatch) -> None:
    """Task 2's run_agent branch: role="reduce" with a caller-supplied
    system_prompt uses it verbatim, distinct from the raw prompt."""
    captured: dict[str, Any] = {}

    class _FakeCompiledGraph:
        def invoke(self, inputs, config=None, **kwargs):  # noqa: ARG002
            captured["messages"] = inputs["messages"]
            return {"messages": [AIMessage(content="final answer")]}

    def _fake_build_agent_for_role(model, role, **kwargs):  # noqa: ARG001
        captured["role"] = role
        captured["system_prompt"] = kwargs.get("system_prompt")
        return _FakeCompiledGraph()

    monkeypatch.setattr(agent, "build_agent_for_role", _fake_build_agent_for_role)

    rendered_reduce_prompt = "the rendered sibling-table reduce prompt"
    raw_prompt = ""
    result = agent.run_agent(
        object(), raw_prompt, role="reduce", system_prompt=rendered_reduce_prompt
    )

    assert result == "final answer"
    assert captured["role"] == "reduce"
    assert captured["system_prompt"] == rendered_reduce_prompt
    assert captured["system_prompt"] != raw_prompt
    assert captured["messages"][0]["content"] == raw_prompt


def test_run_agent_reduce_role_without_system_prompt_falls_back_to_prompt(monkeypatch) -> None:
    """A reduce call with NO system_prompt supplied (e.g. a stale caller)
    must fall back to the raw prompt, never crash and never silently reuse
    a stale system prompt — D-A4-style fail-safe default."""
    captured: dict[str, Any] = {}

    class _FakeCompiledGraph:
        def invoke(self, inputs, config=None, **kwargs):  # noqa: ARG002
            return {"messages": [AIMessage(content="final answer")]}

    def _fake_build_agent_for_role(model, role, **kwargs):  # noqa: ARG001
        captured["system_prompt"] = kwargs.get("system_prompt")
        return _FakeCompiledGraph()

    monkeypatch.setattr(agent, "build_agent_for_role", _fake_build_agent_for_role)

    agent.run_agent(object(), "raw prompt text", role="reduce")

    assert captured["system_prompt"] == "raw prompt text"
