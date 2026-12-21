"""Tests for the LangGraph `reduce` role's agent wiring and dispatch flow
(Phase 63 plan 08, MIG-06's removal prerequisite) — the successor to
task_reduce.tmpl's CLI-only file-based reduce.json contract."""

from __future__ import annotations

import json
from typing import Any

from langchain_core.messages import AIMessage

from verifier import __main__ as entrypoint
from verifier import agent
from verifier.childcrd import ChildCRDEmission
from verifier.verdict import GateDecision

# ---------------------------------------------------------------------------
# agent.py — ROLE_REGISTRY + ReduceDecision + validate_reduce_winner (Task 2)
# ---------------------------------------------------------------------------


def test_reduce_role_builds_with_zero_tools_and_reducedecision_format(monkeypatch) -> None:
    calls: list[dict[str, Any]] = []

    def _spy(model, *, tools, system_prompt=None, middleware=(), response_format=None):  # noqa: ARG001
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


# ---------------------------------------------------------------------------
# __main__.py entrypoint — the reduce dispatch branch (Task 3)
# ---------------------------------------------------------------------------


def _reduce_envelope(envelope_in_dict, **overrides):
    defaults = dict(
        role="reduce",
        level="task",
        provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"},
        reduce={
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
        },
    )
    defaults.update(overrides)
    return envelope_in_dict(**defaults)


def _fake_reduce_run_agent(winner: str, rationale: str = "chosen"):
    def _fn(
        model,
        prompt,
        role: str = "verifier",
        level: str = "plan",
        system_prompt=None,
        *,
        usage_sink: dict | None = None,
    ):  # noqa: ARG001
        return agent.ReduceDecision(winner=winner, rationale=rationale).model_dump_json()

    return _fn


def _fake_reduce_run_agent_with_usage(
    winner: str,
    *,
    input_tokens: int,
    output_tokens: int,
    cache_read_tokens: int = 0,
    cache_creation_tokens: int = 0,
    iterations: int = 1,
    rationale: str = "chosen",
):
    """D-1 (plan 64-06): a run_agent_fn double that populates usage_sink
    with fixed integers — proving the reduce branch's terminal writes
    carry a real, caller-supplied usage block through to both out.json and
    the termination stub, regardless of winner validity."""

    def _fn(
        model,
        prompt,
        role: str = "verifier",
        level: str = "plan",
        system_prompt=None,
        *,
        usage_sink: dict | None = None,
    ):  # noqa: ARG001
        if usage_sink is not None:
            usage_sink.update(
                {
                    "input_tokens": input_tokens,
                    "output_tokens": output_tokens,
                    "cache_read_tokens": cache_read_tokens,
                    "cache_creation_tokens": cache_creation_tokens,
                    "iterations": iterations,
                }
            )
        return agent.ReduceDecision(winner=winner, rationale=rationale).model_dump_json()

    return _fn


def test_reduce_dispatch_renders_sibling_table_prompt_and_invokes_reduce_role(
    tmp_path, envelope_in_dict
) -> None:
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_reduce_envelope(envelope_in_dict)))
    stub_path = tmp_path / "termination-log"

    captured: dict = {}

    def _capture_run_agent(
        model, prompt, role="verifier", level="plan", system_prompt=None, *, usage_sink: dict | None = None
    ):  # noqa: ARG001
        captured["role"] = role
        captured["system_prompt"] = system_prompt
        return agent.ReduceDecision(winner="group-s0", rationale="chosen").model_dump_json()

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_capture_run_agent,
    )

    assert exit_code == 0
    assert captured["role"] == "reduce"
    assert "group-s0" in captured["system_prompt"]
    assert "group-s1" in captured["system_prompt"]


def test_reduce_dispatch_writes_validated_winner_on_out_json_and_stub(
    tmp_path, envelope_in_dict
) -> None:
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_reduce_envelope(envelope_in_dict)))
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_reduce_run_agent("group-s1"),
    )

    assert exit_code == 0
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["reduce"]["winner"] == "group-s1"

    stub = json.loads(stub_path.read_text())
    assert stub["reduceWinner"] == "group-s1"


# ---------------------------------------------------------------------------
# D-1 (plan 64-06): the reduce branch's terminal writes carry a real,
# priced usage block on BOTH out.json and the termination stub.
# ---------------------------------------------------------------------------


def test_reduce_dispatch_writes_priced_usage_on_out_and_stub(
    tmp_path, envelope_in_dict
) -> None:
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_reduce_envelope(envelope_in_dict)))
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_reduce_run_agent_with_usage(
            "group-s1", input_tokens=200_000, output_tokens=50_000, iterations=1
        ),
    )

    assert exit_code == 0
    # Hand-computed from claude-sonnet-4-6's compiled rates (300/1500 cents
    # per MTok input/output): (200_000*300 + 50_000*1500) / 1_000_000 =
    # (60_000_000 + 75_000_000) / 1_000_000 = 135, exact.
    expected_usage = {
        "inputTokens": 200_000,
        "outputTokens": 50_000,
        "estimatedCostCents": 135,
        "iterations": 1,
        "cacheReadTokens": 0,
        "cacheCreationTokens": 0,
    }

    out = json.loads((tmp_path / "out.json").read_text())
    assert out["usage"] == expected_usage

    stub = json.loads(stub_path.read_text())
    assert stub["usage"] == expected_usage


def test_reduce_dispatch_no_valid_winner_omits_reduce_key_but_exits_zero(
    tmp_path, envelope_in_dict
) -> None:
    """T-63-08-01 (fail-closed winner validation): a winner not among the
    declared siblings must never be guessed onto the wire — the reduce key
    is omitted entirely, and the dispatch itself still exits 0 (the
    controller's own fail-closed membership check is what fails the whole
    reduce group, D-08/D-09)."""
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_reduce_envelope(envelope_in_dict)))
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_reduce_run_agent("not-a-sibling"),
    )

    assert exit_code == 0
    out = json.loads((tmp_path / "out.json").read_text())
    assert "reduce" not in out

    stub = json.loads(stub_path.read_text())
    assert "reduceWinner" not in stub


def test_reduce_dispatch_missing_reduce_block_fails_closed(
    tmp_path, envelope_in_dict
) -> None:
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_reduce_envelope(envelope_in_dict, reduce=None)))
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_reduce_run_agent("group-s0"),
    )

    assert exit_code != 0
    stub = json.loads(stub_path.read_text())
    assert "reduce-context-missing" in stub["reason"]


def test_reduce_dispatch_empty_siblings_list_fails_closed(
    tmp_path, envelope_in_dict
) -> None:
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            _reduce_envelope(
                envelope_in_dict,
                reduce={"siblings": [], "minSuccess": 1, "strategy": "judge"},
            )
        )
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_reduce_run_agent("group-s0"),
    )

    assert exit_code != 0
    stub = json.loads(stub_path.read_text())
    assert "reduce-context-missing" in stub["reason"]


def test_verifier_dispatch_out_json_has_no_reduce_key(
    tmp_path, monkeypatch, fixture_worktree, envelope_in_dict
) -> None:
    """Mixed-fleet non-leak (D-A4-style): a verifier-role dispatch's
    out.json must never carry a `reduce` key, byte-unchanged by this plan."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    monkeypatch.setenv("TIDE_GATE_COMMAND", "true")
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            envelope_in_dict(
                role="verifier",
                level="task",
                provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"},
                verify={"gateCommand": "true", "commands": ["true"]},
            )
        )
    )
    stub_path = tmp_path / "termination-log"

    def _fake_verifier_run_agent(model, prompt, *, usage_sink: dict | None = None):  # noqa: ARG001
        return json.dumps({"verdict": "APPROVED", "summary": "ok", "findings": []})

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_verifier_run_agent,
    )

    assert exit_code == 0
    out = json.loads((tmp_path / "out.json").read_text())
    assert "reduce" not in out


def test_reduce_dispatch_never_falls_through_to_verifier_registry(
    tmp_path, envelope_in_dict
) -> None:
    """Regression for the latent fall-through defect this branch closes:
    before this plan, a reduce envelope with no dedicated branch would
    reach the generic `run_agent_fn(model, prompt)` call (no role passed),
    building a VERIFIER agent with git_read/run_gate_command tools — the
    opposite of Phase 56 D-06's zero-tool reducer. Assert the actual role
    threaded to run_agent_fn is "reduce", never absent/verifier."""
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_reduce_envelope(envelope_in_dict)))
    stub_path = tmp_path / "termination-log"

    captured: dict = {}

    def _capture_role_run_agent(
        model, prompt, role="verifier", level="plan", system_prompt=None, *, usage_sink: dict | None = None
    ):  # noqa: ARG001
        captured["role"] = role
        return agent.ReduceDecision(winner="group-s0", rationale="chosen").model_dump_json()

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_capture_role_run_agent,
    )

    assert exit_code == 0
    assert captured["role"] == "reduce"
