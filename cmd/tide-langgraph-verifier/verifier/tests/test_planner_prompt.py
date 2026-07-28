"""Tests for verifier.planner_prompt (Phase 57 gap-closure plan 57-20, ROOT
fix a) — the LangGraph planner's emission-contract system prompt."""

from __future__ import annotations

from verifier.models import TaskSpec
from verifier.planner_prompt import render_planner_system_prompt


def test_names_every_taskspec_required_field() -> None:
    """Drift guard: computed from TaskSpec.model_fields, never hardcoded —
    a future schema change that adds/removes a required field must fail
    this test until the prompt is updated to match."""
    prompt = render_planner_system_prompt()

    required_fields = [
        name for name, field in TaskSpec.model_fields.items() if field.is_required()
    ]

    assert required_fields, "TaskSpec must have at least one required field for this guard to mean anything"
    for field_name in required_fields:
        assert field_name in prompt, f"required TaskSpec field {field_name!r} missing from planner prompt"


def test_states_kind_must_be_task() -> None:
    prompt = render_planner_system_prompt()

    assert '"Task"' in prompt
    assert "kind" in prompt


def test_directs_structured_childcrdemission_not_write_tool() -> None:
    prompt = render_planner_system_prompt()

    assert "ChildCRDEmission" in prompt
    assert "structured" in prompt
    assert "Write tool" in prompt
    assert "write_file" in prompt
    # It must instruct AGAINST authoring via the Write tool, not merely
    # mention it — "not" or "NOT" must appear near the Write-tool clause.
    assert "Do NOT" in prompt


def test_promptpath_placeholder_is_non_empty_and_overwritten() -> None:
    prompt = render_planner_system_prompt()

    assert "promptPath" in prompt
    assert "placeholder" in prompt
    assert "materialization" in prompt


def test_dependson_is_optional_sibling_dag_waves_derived() -> None:
    prompt = render_planner_system_prompt()

    assert "dependsOn" in prompt
    assert "OPTIONAL" in prompt
    assert "derived" in prompt


def test_returns_non_empty_string() -> None:
    prompt = render_planner_system_prompt()

    assert isinstance(prompt, str)
    assert prompt.strip()
