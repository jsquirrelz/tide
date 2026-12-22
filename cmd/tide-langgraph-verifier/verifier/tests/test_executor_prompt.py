"""Tests for verifier.executor_prompt (Phase 60 MIG-05, plan 60-04) — the
LangGraph executor's compiled-in system prompt."""

from __future__ import annotations

from verifier.executor_prompt import render_executor_system_prompt


def test_returns_non_empty_string() -> None:
    prompt = render_executor_system_prompt()

    assert isinstance(prompt, str)
    assert prompt.strip()


def test_takes_no_level_parameter() -> None:
    """Unlike render_planner_system_prompt, there is exactly one executor
    contract — calling with a level kwarg must fail."""
    import pytest

    with pytest.raises(TypeError):
        render_executor_system_prompt(level="plan")  # type: ignore[call-arg]


def test_directs_operating_inside_the_worktree() -> None:
    prompt = render_executor_system_prompt()

    assert "worktree" in prompt


def test_directs_declared_output_paths_scoping() -> None:
    prompt = render_executor_system_prompt()

    assert "DeclaredOutputPaths" in prompt
    assert "rejected" in prompt


def test_directs_no_push_no_credentials() -> None:
    prompt = render_executor_system_prompt()

    assert "push" in prompt
    assert "credentials" in prompt


def test_commit_is_deterministic_not_the_models_job() -> None:
    """D-12/D-13: the model must be told committing is not its job — the
    commit is a deterministic post-loop step it never triggers itself."""
    prompt = render_executor_system_prompt()

    assert "not your job" in prompt.lower()
    assert "commit" in prompt.lower()
    assert "orchestrator commits" in prompt or "deterministically" in prompt


def test_states_when_to_stop() -> None:
    """Incident (Stage coding executor on Spark, 2026-12-22): the model made
    a correct, test-passing edit in its 13th round and kept calling tools
    until the round limit failed the Task. The prompt named no stop
    condition and told the model to let the harness enforce its caps."""
    prompt = render_executor_system_prompt()

    assert "reply without a tool call" in prompt
    assert "ends your run" in prompt
    assert "let the harness enforce" not in prompt


def test_omits_envelopeout_emission_schema_language() -> None:
    """D-13: the prompt must NOT describe an EnvelopeOut schema/emission
    format — that stamping is a deterministic post-loop step, never
    something the model narrates or emits."""
    prompt = render_executor_system_prompt()

    assert "EnvelopeOut" not in prompt
    assert "git.headSHA" not in prompt
    assert "artifacts:" not in prompt
    assert "usage:" not in prompt
