"""Tests for verifier.agent (create_agent wiring) and verifier.__main__ (the
seam-conformant entrypoint) — Task 3, D-01/D-02/D-04/D-07(revised)."""

from __future__ import annotations

import itertools
import json
from pathlib import Path
from typing import Any

import pytest
from langchain_core.language_models.fake_chat_models import GenericFakeChatModel
from langchain_core.messages import AIMessage, HumanMessage
from langgraph.errors import GraphRecursionError

from verifier import __main__ as entrypoint
from verifier import agent
from verifier import envelope
from verifier.envelope import EnvelopeIn
from verifier.params import ParamsError
from verifier.stage_emission import StagePlannerEmission


class FakeToolCallingModel(GenericFakeChatModel):
    """Minimal fake chat model implementing bind_tools so create_agent's
    tool-calling loop runs fully offline (no network, no real API key)."""

    def bind_tools(self, tools, *, tool_choice=None, **kwargs):  # noqa: ARG002
        return self


_call_ids = itertools.count()


def _fake_model(messages: list) -> FakeToolCallingModel:
    return FakeToolCallingModel(messages=iter(messages))


def _only_prose(content: str) -> list[AIMessage]:
    """Every reply of a model that never calls its structured output."""
    return [AIMessage(content=content)] * (agent.MAX_OUTPUT_REMINDERS + 1)


# ---------------------------------------------------------------------------
# agent.py
# ---------------------------------------------------------------------------


def test_build_agent_wires_exactly_the_two_tools() -> None:
    model = _fake_model(["final answer"])

    graph = agent.build_agent(model)

    tools_node = graph.nodes["tools"].bound
    assert set(tools_node.tools_by_name) == {"git_read", "run_gate_command"}


def test_build_agent_has_no_checkpointer() -> None:
    model = _fake_model(["final answer"])

    graph = agent.build_agent(model)

    assert graph.checkpointer is None


def test_run_agent_one_tool_call_then_final_answer(monkeypatch, fixture_worktree: Path) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    # CR-01: the command actually executed comes from the orchestrator-set
    # TIDE_GATE_COMMAND env var, not the model's tool-call args.
    monkeypatch.setenv("TIDE_GATE_COMMAND", "true")
    model = _fake_model(
        [
            AIMessage(
                content="",
                tool_calls=[{"name": "run_gate_command", "args": {}, "id": "call-1"}],
            ),
            *_only_prose("gate passed"),
        ]
    )

    result_text = agent.run_agent(model, "run the gate command")

    assert result_text == "gate passed"


def test_executor_reports_live_rounds_without_payloads(fixture_worktree: Path, capsys) -> None:
    model = _fake_model([
        AIMessage(content="", tool_calls=[{
            "name": "write_file", "args": {"path": "out.txt", "content": "private content"}, "id": "call-1",
        }]),
        AIMessage(content="private answer"),
    ])
    usage: dict[str, int] = {}
    assert agent.run_agent(model, "private prompt", role="executor", usage_sink=usage) == "private answer"
    assert usage["iterations"] == 2
    output = capsys.readouterr()
    assert output.out == ""
    assert output.err.splitlines() == [
        "started executor model request", "received executor model response",
        "started executor model request", "received executor model response",
    ]


def _call(name: str, **args: Any) -> AIMessage:
    return AIMessage(content="", tool_calls=[{"name": name, "args": args, "id": f"call-{next(_call_ids)}"}])


def _read_file_without_path(rounds: int) -> list[AIMessage]:
    return [AIMessage(content="", tool_calls=[{"name": "read_file", "args": {}, "id": f"call-{n}"}])
            for n in range(rounds)]


def test_run_agent_ends_on_one_tool_error_repeated(fixture_worktree: Path, capsys) -> None:
    """Incident (Stage coding executors, 2026-12-21): a model that repeats a
    rejected tool call gets the same error back each round and burned all
    50 model calls to the recursion limit. The loop ends once one tool
    returns one identical error REPEATED_TOOL_ERROR_LIMIT times in a row,
    naming the tool and the error."""
    with pytest.raises(agent.RepeatedToolError) as excinfo:
        agent.run_agent(_fake_model(_read_file_without_path(60)), "fix it", role="executor")

    assert excinfo.value.tool == "read_file"
    assert "path: Field required" in excinfo.value.error
    assert str(excinfo.value).startswith(
        f"tool 'read_file' returned the same error {agent.REPEATED_TOOL_ERROR_LIMIT} times in a row: ")
    requests = capsys.readouterr().err.count("started executor model request")
    assert requests == agent.REPEATED_TOOL_ERROR_LIMIT


def test_run_agent_ends_on_one_rejected_emission_repeated(fixture_worktree: Path, capsys) -> None:
    """Incident (Stage planner, local model server, 2026-12-24): the framework returns a
    rejected structured output without an error status, so the guard never
    counted it and one identical plan was resubmitted 14 times."""
    rejected = [AIMessage(content="", tool_calls=[{"name": "StagePlannerEmission", "args": {"version": 1}, "id": f"call-{n}"}])
                for n in range(10)]
    with pytest.raises(agent.RepeatedToolError) as excinfo:
        agent.run_agent(_fake_model(rejected), "plan it", role="planner", level="stage")

    assert excinfo.value.tool == "StagePlannerEmission"
    assert capsys.readouterr().err.count("started planner model request") == agent.REPEATED_TOOL_ERROR_LIMIT


EMISSION = {
    "version": 1, "planningMarkdown": "# Plan", "acceptance": [{"id": "done", "description": "It works"}],
    "manifest": {"manifestVersion": 1, "childMode": "tasks", "children": [{"childKey": "work", "spec": {
        "promptPath": "prompts/work.md", "filesTouched": ["out.txt"], "declaredOutputPaths": ["out.txt"]}}]},
    "taskPrompts": {"prompts/work.md": "Write out.txt"},
}


@pytest.mark.parametrize("role,level,document", [
    ("planner", "stage", EMISSION),
    ("verifier", "", {"verdict": "APPROVED", "summary": "gate passed", "findings": []}),
])
def test_run_agent_accepts_a_structured_output_sent_as_text(fixture_worktree: Path, capsys, role, level, document) -> None:
    """A server that ignores tool_choice may still return the right document."""
    replies = [AIMessage(content=json.dumps(document)), *_only_prose("The result is above.")]
    assert json.loads(agent.run_agent(_fake_model(replies), "do it", role=role, level=level)) == document
    assert capsys.readouterr().err.count(f"started {role} model request") == 1


def test_run_agent_counts_rejected_replies_not_the_calls_in_one(fixture_worktree: Path) -> None:
    """The framework answers every parallel structured call with one error."""
    calls = [{"name": "StagePlannerEmission", "args": EMISSION, "id": f"call-{n}"}
             for n in range(agent.REPEATED_TOOL_ERROR_LIMIT)]
    model = _fake_model([AIMessage(content="", tool_calls=calls), AIMessage(content="", tool_calls=calls[:1])])
    assert json.loads(agent.run_agent(model, "plan it", role="planner", level="stage"))["version"] == 1


def test_run_agent_asks_again_when_a_reply_skips_the_structured_output(fixture_worktree: Path) -> None:
    """Incident (Stage planner, local model server, 2026-12-24): a server that ignores
    tool_choice lets the model answer in prose, or stop at the token limit
    inside the call. Either ended the planner without a proposal."""
    counts = {"input_tokens": 100, "output_tokens": 10, "total_tokens": 110}
    model = _fake_model([
        AIMessage(content="Here is my plan.", usage_metadata=counts),
        AIMessage(content="", usage_metadata=counts, invalid_tool_calls=[
            {"name": "StagePlannerEmission", "args": '{"version": 1, "plann', "id": "call-1", "error": None}]),
        AIMessage(content="", usage_metadata=counts, tool_calls=[
            {"name": "StagePlannerEmission", "args": EMISSION, "id": "call-2"}]),
    ])
    usage: dict[str, Any] = {}
    result = agent.run_agent(model, "plan it", role="planner", level="stage", usage_sink=usage)

    assert json.loads(result)["manifest"]["children"][0]["childKey"] == "work"
    assert usage["iterations"] == 3 and usage["usage_complete"] is True


@pytest.mark.parametrize("role,level", [("planner", "stage"), ("verifier", ""), ("reduce", "")])
def test_run_agent_stops_asking_for_the_structured_output(fixture_worktree: Path, capsys, role, level) -> None:
    """Without tools the framework itself asks again until the recursion
    limit, so a prose-only reducer made 75 requests."""
    prose = [AIMessage(content=f"plan {n}") for n in range(100)]
    assert agent.run_agent(_fake_model(prose), "do it", role=role, level=level) == f"plan {agent.MAX_OUTPUT_REMINDERS}"
    assert capsys.readouterr().err.count(f"started {role} model request") == agent.MAX_OUTPUT_REMINDERS + 1


def test_run_agent_failure_after_a_reminder_leaves_usage_unsettled(fixture_worktree: Path) -> None:
    counts = {"input_tokens": 100, "output_tokens": 10, "total_tokens": 110}

    def replies():
        yield AIMessage(content="Here is my plan.", usage_metadata=counts)
        raise ConnectionError("endpoint went away")

    usage: dict[str, Any] = {}
    with pytest.raises(ConnectionError):
        agent.run_agent(FakeToolCallingModel(messages=replies()), "plan it", role="planner", level="stage", usage_sink=usage)
    assert usage["usage_complete"] is False


@pytest.mark.parametrize(("iterations", "rounds"), [
    (None, agent.MAX_MODEL_ROUNDS), (0, agent.MAX_MODEL_ROUNDS), ("7", agent.MAX_MODEL_ROUNDS), (True, agent.MAX_MODEL_ROUNDS),
    (7, 7), (agent.MAX_MODEL_ROUNDS + 5, agent.MAX_MODEL_ROUNDS + 5),
])
def test_run_agent_bounds_model_rounds_not_graph_steps(fixture_worktree: Path, capsys, iterations, rounds) -> None:
    """Incident (Stage coding executor, local model server, 2026-12-22): the repeated-
    error guard runs as its own graph node before every model request, so
    one tool round costs three graph steps, not two. The unchanged step
    limit of 100 silently cut the executor from 50 model rounds to 33.
    Incident (2026-12-25): caps.iterations was sent and never read, so no Task
    could be given more than the default."""
    agent.begin_model_rounds(iterations)
    reading = [_call("read_file", path=f"missing-{n}.md") for n in range(agent.MAX_MODEL_ROUNDS + 10)]

    with pytest.raises(GraphRecursionError, match=f"all {rounds} model rounds"):
        agent.run_agent(_fake_model(reading), "fix it", role="executor")

    assert capsys.readouterr().err.count("started executor model request") == rounds


def test_run_agent_keeps_going_after_an_error_the_model_recovers_from(fixture_worktree: Path) -> None:
    recovered = [
        *_read_file_without_path(agent.REPEATED_TOOL_ERROR_LIMIT - 1),
        AIMessage(content="", tool_calls=[{"name": "read_file", "args": {"path": "README.md"}, "id": "call-ok"}]),
        *_read_file_without_path(agent.REPEATED_TOOL_ERROR_LIMIT - 1),
        AIMessage(content="done"),
    ]
    assert agent.run_agent(_fake_model(recovered), "fix it", role="executor") == "done"


class _RecordingModel(FakeToolCallingModel):
    """Keeps the text of every user message each request ends with."""

    told: list = []

    def _generate(self, messages, *args, **kwargs):
        self.told.append(messages[-1].text if isinstance(messages[-1], HumanMessage) else "")
        return super()._generate(messages, *args, **kwargs)


@pytest.mark.parametrize("cycle", [
    [("run_command", {"command": "exit 2"})],
    [("read_file", {"path": "README.md"}), ("run_command", {"command": "exit 2"})],
], ids=["one call", "two calls in turn"])
def test_run_agent_ends_a_loop_that_learns_nothing(fixture_worktree: Path, monkeypatch, cycle) -> None:
    """Incident (executor, local model server, 2026-12-25): a type check named
    one error, and the model ran it again about 85 times, to the round cap. A
    failing command is a result, not a tool error, so nothing counted it."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    monkeypatch.setattr(agent.run_command, "func", lambda command: f"exit_code=2\nran in {next(_call_ids)}.5s")
    model = _RecordingModel(messages=(_call(name, **args) for name, args in itertools.cycle(cycle)), told=[])

    with pytest.raises(agent.RepeatedCallError, match=r"'run_command' .*exit 2|'read_file' .*README.md"):
        agent.run_agent(model, "fix it", role="executor")

    every, times = agent.STALE_ROUNDS_PER_REMINDER, agent.MAX_STALE_REMINDERS
    assert len(model.told) == len(cycle) + every * (times + 1)
    reminders = [n for n, text in enumerate(model.told) if "already" in text]
    assert reminders == [len(cycle) + every * n for n in range(1, times + 1)]


def test_run_agent_leaves_a_loop_that_makes_progress_alone(fixture_worktree: Path, monkeypatch) -> None:
    """The same check fails the same way after every edit, and a file that
    changed is read again: both tell the model something new."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    monkeypatch.setattr(agent.run_command, "func", lambda command: "exit_code=2")
    rounds = 3 * agent.STALE_ROUNDS_PER_REMINDER
    working = [reply for n in range(rounds) for reply in (
        _call("write_file", path="out.txt", content=f"try {n}"), _call("run_command", command="sh check.sh"),
        _call("read_file", path="out.txt"), _call("run_command", command="sh check.sh"))]
    for reply in working:
        reply.tool_calls[0]["id"] = "call_0"  # some servers number the calls of each reply from zero
    model = _RecordingModel(messages=iter([*working, AIMessage(content="done")]), told=[])

    assert agent.run_agent(model, "fix it", role="executor") == "done"
    assert not any("already" in text for text in model.told)


def test_run_agent_continues_after_it_is_told_of_a_repeated_call(fixture_worktree: Path, monkeypatch) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    replies = [_call("read_file", path="README.md") for _ in range(agent.STALE_ROUNDS_PER_REMINDER + 1)]
    assert agent.run_agent(_fake_model([*replies, AIMessage(content="done")]), "fix it", role="executor") == "done"


def test_repeated_call_error_redacts_the_call() -> None:
    secret = "ghp_" + "a" * 36
    assert secret not in str(agent.RepeatedCallError({"name": "run_command", "args": {"command": f"echo {secret}"}}, 9))


@pytest.mark.parametrize("error,reason", [
    (agent.RepeatedToolError("read_file", "path: Field required", agent.REPEATED_TOOL_ERROR_LIMIT),
     "agent-error: tool 'read_file' returned the same error"),
    (agent.RepeatedCallError({"name": "run_command", "args": {"command": "sh check.sh"}}, 9),
     "agent-error: repeated earlier calls for 9 rounds and learned nothing new, last 'run_command' with"),
])
def test_main_repetition_fails_closed_as_tool_failure(tmp_path: Path, envelope_in_dict, error, reason) -> None:
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(envelope_in_dict(provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"})))
    stub_path = tmp_path / "termination-log"

    def _repeating(model, prompt, **kwargs):  # noqa: ARG001
        raise error

    assert entrypoint.main(in_path=str(in_path), termination_message_path=str(stub_path),
                           build_model=lambda env: object(), run_agent_fn=_repeating) != 0
    stub = json.loads(stub_path.read_text())
    assert stub["terminalReason"] == "tool_failure"
    assert stub["reason"].startswith(reason)


def test_run_agent_sums_usage_across_rounds(monkeypatch, fixture_worktree: Path) -> None:
    """D-1: a multi-round tool-calling loop must SUM usage_metadata across
    every AIMessage, not sample only the last one — the same two-message
    tool-call-then-answer shape as test_run_agent_one_tool_call_then_final_answer,
    each message now carrying usage_metadata."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    monkeypatch.setenv("TIDE_GATE_COMMAND", "true")
    model = _fake_model(
        [
            AIMessage(
                content="",
                tool_calls=[{"name": "run_gate_command", "args": {}, "id": "call-1"}],
                usage_metadata={
                    "input_tokens": 100,
                    "output_tokens": 10,
                    "total_tokens": 110,
                    "input_token_details": {"cache_read": 5, "cache_creation": 2},
                },
            ),
            AIMessage(
                content="gate passed",
                usage_metadata={
                    "input_tokens": 250,
                    "output_tokens": 40,
                    "total_tokens": 290,
                },
            ),
        ]
    )
    usage_sink: dict[str, Any] = {}

    result_text = agent.run_agent(model, "run the gate command", role="executor", usage_sink=usage_sink)

    assert result_text == "gate passed"
    # Hand-written sums, not recomputed from the implementation.
    assert usage_sink["input_tokens"] == 350
    assert usage_sink["output_tokens"] == 50
    assert usage_sink["cache_read_tokens"] == 5
    assert usage_sink["cache_creation_tokens"] == 2
    assert usage_sink["iterations"] == 2


def test_run_agent_usage_sink_optional(monkeypatch, fixture_worktree: Path) -> None:
    """DEC-2: omitting usage_sink behaves exactly as before D-1 — same
    return value, no exception."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    monkeypatch.setenv("TIDE_GATE_COMMAND", "true")
    model = _fake_model(
        [
            AIMessage(
                content="",
                tool_calls=[{"name": "run_gate_command", "args": {}, "id": "call-1"}],
            ),
            *_only_prose("gate passed"),
        ]
    )

    result_text = agent.run_agent(model, "run the gate command")

    assert result_text == "gate passed"


def test_run_agent_usage_sink_populated_on_recursion_exhaustion(monkeypatch) -> None:
    """T-64-17: a recursion-exhausted planner still burned tokens — the sink
    is left with all five contract keys present as integers on the failure
    path too (try/finally around the invoke), never partially written."""

    class _RecursionLimitCompiledGraph:
        def invoke(self, inputs, config=None, **kwargs):  # noqa: ARG002
            raise GraphRecursionError("Recursion limit of 100 reached without hitting a stop condition.")

    monkeypatch.setattr(
        agent, "build_agent_for_role", lambda model, role, **kwargs: _RecursionLimitCompiledGraph()
    )
    usage_sink: dict[str, Any] = {}

    with pytest.raises(agent.EmissionExhaustedError):
        agent.run_agent(_fake_model(["unused"]), "go", role="planner", usage_sink=usage_sink)

    for key in ("input_tokens", "output_tokens", "cache_read_tokens", "cache_creation_tokens", "iterations"):
        assert key in usage_sink
        assert isinstance(usage_sink[key], int)


def test_run_agent_usage_sink_missing_metadata_is_zero(monkeypatch, fixture_worktree: Path) -> None:
    """A model that reports no usage_metadata at all must never crash the
    dispatch — the sink still populates, all five keys at 0."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    model = _fake_model([AIMessage(content="looks fine to me")])
    usage_sink: dict[str, Any] = {}

    result_text = agent.run_agent(model, "change the file", role="executor", usage_sink=usage_sink)

    assert result_text == "looks fine to me"
    assert usage_sink == {
        "input_tokens": 0,
        "output_tokens": 0,
        "cache_read_tokens": 0,
        "cache_creation_tokens": 0,
        "iterations": 1,
        "usage_complete": False,
    }


def test_run_agent_usage_sink_clamps_negative_metadata(monkeypatch, fixture_worktree: Path) -> None:
    """WR-01: a provider/integration reporting an anomalous NEGATIVE
    usage_metadata value — the exact anomaly class the defensive shim
    exists to absorb — must contribute 0 per value, never flow through to
    a negative estimatedCostCents that would SUBTRACT from the manager's
    recorded budget spend. Positive values in the same aggregation still
    count."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    monkeypatch.setenv("TIDE_GATE_COMMAND", "true")
    model = _fake_model(
        [
            AIMessage(
                content="",
                tool_calls=[{"name": "run_gate_command", "args": {}, "id": "call-1"}],
                usage_metadata={
                    "input_tokens": -1_000_000,
                    "output_tokens": 10,
                    "total_tokens": 10,
                    "input_token_details": {"cache_read": -5, "cache_creation": 2},
                },
            ),
            AIMessage(
                content="gate passed",
                usage_metadata={
                    "input_tokens": 250,
                    "output_tokens": -40,
                    "total_tokens": 250,
                },
            ),
        ]
    )
    usage_sink: dict[str, Any] = {}

    result_text = agent.run_agent(model, "run the gate command", role="executor", usage_sink=usage_sink)

    assert result_text == "gate passed"
    # Hand-written expectations: each negative contributes 0, each
    # non-negative sums as usual.
    assert usage_sink["input_tokens"] == 250
    assert usage_sink["output_tokens"] == 10
    assert usage_sink["cache_read_tokens"] == 0
    assert usage_sink["cache_creation_tokens"] == 2
    assert usage_sink["iterations"] == 2


def test_run_agent_ignores_model_supplied_gate_command(monkeypatch, fixture_worktree: Path) -> None:
    """CR-01 regression: even through the full tool-calling loop, a
    model-emitted `command` tool-call argument (e.g. a prompt-injection
    attempt) never reaches subprocess — only TIDE_GATE_COMMAND executes."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    monkeypatch.setenv("TIDE_GATE_COMMAND", "true")
    captured: dict = {}

    from verifier import tools as verifier_tools

    real_run = verifier_tools.command_capture.run

    def _spy_run(command, **kwargs):
        if isinstance(command, list) and command[:2] == ["/bin/sh", "-c"]:
            captured["command"] = command[2]
        return real_run(command, **kwargs)

    monkeypatch.setattr(verifier_tools.command_capture, "run", _spy_run)

    model = _fake_model(
        [
            AIMessage(
                content="",
                tool_calls=[
                    {
                        "name": "run_gate_command",
                        "args": {"command": "printenv ANTHROPIC_API_KEY"},
                        "id": "call-1",
                    }
                ],
            ),
            *_only_prose("gate passed"),
        ]
    )

    result_text = agent.run_agent(model, "run the gate command")

    assert result_text == "gate passed"
    assert captured["command"] == "true"


def test_run_agent_returns_structured_gate_decision_json(monkeypatch, fixture_worktree: Path) -> None:
    """The ToolStrategy(GateDecision) wiring: a model that emits its verdict
    by calling the synthesized GateDecision tool yields a structured_response,
    and run_agent returns its by_alias JSON — the exact bytes
    verdict.classify_verdict parses (D-04). Without this wiring every verdict
    fail-closes to BLOCKED and APPROVED/REPAIRABLE are unreachable."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    model = _fake_model(
        [
            AIMessage(
                content="",
                tool_calls=[
                    {
                        "name": "GateDecision",
                        "args": {"verdict": "APPROVED", "summary": "gate green", "findings": []},
                        "id": "call-1",
                    }
                ],
            ),
        ]
    )

    result_text = agent.run_agent(model, "verify the candidate")

    parsed = json.loads(result_text)
    assert parsed["verdict"] == "APPROVED"
    assert parsed["summary"] == "gate green"


def test_run_agent_prose_final_message_falls_back_to_text(monkeypatch, fixture_worktree: Path) -> None:
    """A run that never calls the GateDecision tool, even when asked again,
    has no structured_response — run_agent returns the prose, which
    classify_verdict fail-closes to BLOCKED."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    model = _fake_model(_only_prose("looks fine to me"))

    result_text = agent.run_agent(model, "verify the candidate")

    assert result_text == "looks fine to me"


def _install_create_agent_spy(monkeypatch) -> list[dict[str, Any]]:
    """Patch agent.create_agent to record each call's kwargs instead of
    building a real graph, returning the list of captured kwarg dicts —
    shared by every D-11 fail-closed-registry test below so each one
    asserts on the actual argument create_agent received, never on
    ROLE_REGISTRY's literal contents (a registry that is correct but wired
    wrong is exactly the bug this proof exists to catch)."""
    calls: list[dict[str, Any]] = []

    def _spy(model, *, tools, system_prompt=None, middleware=(), response_format=None):  # noqa: ARG001
        calls.append(
            {
                "model": model,
                "tools": tools,
                "system_prompt": system_prompt,
                "response_format": response_format,
            }
        )
        return object()

    monkeypatch.setattr(agent, "create_agent", _spy)
    return calls


def test_fail_closed_registry_unknown_role(monkeypatch) -> None:
    calls = _install_create_agent_spy(monkeypatch)

    with pytest.raises(agent.UnknownRoleError):
        agent.build_agent_for_role(_fake_model(["unused"]), "nope")

    assert calls == []


def test_fail_closed_registry_empty_role(monkeypatch) -> None:
    """D-11's 'absent Role' clause — the case a malformed envelope produces."""
    calls = _install_create_agent_spy(monkeypatch)

    with pytest.raises(agent.UnknownRoleError):
        agent.build_agent_for_role(_fake_model(["unused"]), "")

    assert calls == []


def test_fail_closed_registry_none_role(monkeypatch) -> None:
    """D-11's 'absent Role' clause — the case a malformed envelope produces."""
    calls = _install_create_agent_spy(monkeypatch)

    with pytest.raises(agent.UnknownRoleError):
        agent.build_agent_for_role(_fake_model(["unused"]), None)

    assert calls == []


def test_fail_closed_registry_verify_role_has_no_write_tool(monkeypatch) -> None:
    calls = _install_create_agent_spy(monkeypatch)

    agent.build_agent_for_role(_fake_model(["unused"]), "verifier")

    tool_names = {t.name for t in calls[0]["tools"]}
    assert "write_file" not in tool_names
    assert "edit_file" not in tool_names


def test_planner_role_has_read_tools_and_stage_emission_schema(monkeypatch) -> None:
    calls = _install_create_agent_spy(monkeypatch)

    agent.build_agent_for_role(_fake_model(["unused"]), "planner", level="stage")

    assert {t.name for t in calls[0]["tools"]} == {"git_read", "read_file"}
    assert calls[0]["response_format"].schema is StagePlannerEmission


def test_reduce_role_has_no_tools(monkeypatch) -> None:
    calls = _install_create_agent_spy(monkeypatch)

    agent.build_agent_for_role(_fake_model(["unused"]), "reduce")

    assert calls[0]["tools"] == []


def test_executor_role_has_authoring_tools_and_the_bounded_command_tool(monkeypatch) -> None:
    """Phase 60 MIG-05: the executor registry entry is fail-closed and grants
    the planner's authoring tools PLUS the new bounded command tool
    (run_command) — not run_gate_command's del-command discard tool alone."""
    monkeypatch.setenv("TIDE_GATE_COMMAND", "make test")
    calls = _install_create_agent_spy(monkeypatch)

    agent.build_agent_for_role(_fake_model(["unused"]), "executor")

    tool_names = {t.name for t in calls[0]["tools"]}
    assert "write_file" in tool_names
    assert "edit_file" in tool_names
    assert "read_file" in tool_names
    assert "git_read" in tool_names
    assert "run_gate_command" in tool_names
    assert "run_command" in tool_names


def test_executor_without_a_declared_gate_gets_no_gate_tool(monkeypatch) -> None:
    """Incident (Stage coding executor, local model server, 2026-12-22): Stage executor
    Jobs carry no TIDE_GATE_COMMAND, so run_gate_command could only refuse.
    A task prompt asking for the gate kept the model calling a tool that can
    never succeed. An executor sees the gate tool only when a gate exists."""
    monkeypatch.delenv("TIDE_GATE_COMMAND", raising=False)
    calls = _install_create_agent_spy(monkeypatch)

    agent.build_agent_for_role(_fake_model(["unused"]), "executor")
    agent.build_agent_for_role(_fake_model(["unused"]), "verifier")

    assert "run_gate_command" not in {t.name for t in calls[0]["tools"]}
    assert "run_command" in {t.name for t in calls[0]["tools"]}
    assert "run_gate_command" in {t.name for t in calls[1]["tools"]}


def test_run_agent_passes_explicit_recursion_limit(monkeypatch) -> None:
    configs: list[dict[str, Any]] = []

    class _FakeCompiledGraph:
        def invoke(self, inputs, config=None, **kwargs):  # noqa: ARG002
            configs.append(config)
            return {"messages": [*inputs["messages"], AIMessage(content="final answer")]}

    monkeypatch.setattr(
        agent, "build_agent_for_role", lambda model, role, **kwargs: _FakeCompiledGraph()
    )

    result = agent.run_agent(_fake_model(["unused"]), "go")

    assert result == "final answer"
    # Each reply that is sent back has used one of the dispatch's rounds.
    steps = agent.recursion_limit() // agent._model_rounds
    assert [c["recursion_limit"] for c in configs] == [
        agent.recursion_limit() - steps * n for n in range(agent.MAX_OUTPUT_REMINDERS + 1)]
    assert all(len(c["callbacks"]) == 1 for c in configs)
    assert agent.recursion_limit() < 9999


def test_run_agent_planner_role_gets_emission_contract_system_prompt(monkeypatch) -> None:
    """Plan 57-20 ROOT fix: role="planner" splits the HOW (system_prompt =
    the compiled-in emission contract) from the WHAT (the user-turn message
    content = the raw fixture prompt, unchanged)."""
    captured: dict[str, Any] = {}

    class _FakeCompiledGraph:
        def invoke(self, inputs, config=None, **kwargs):  # noqa: ARG002
            captured.setdefault("messages", inputs["messages"])
            return {"messages": [AIMessage(content="final answer")]}

    def _fake_build_agent_for_role(model, role, **kwargs):  # noqa: ARG001
        captured["role"] = role
        captured["system_prompt"] = kwargs.get("system_prompt")
        return _FakeCompiledGraph()

    monkeypatch.setattr(agent, "build_agent_for_role", _fake_build_agent_for_role)

    raw_prompt = "the raw fixture prompt text"
    result = agent.run_agent(_fake_model(["unused"]), raw_prompt, role="planner", level="stage")

    assert result == "final answer"
    assert captured["system_prompt"] == agent.STAGE_PLANNER_SYSTEM_PROMPT
    assert captured["system_prompt"] != raw_prompt
    assert captured["messages"][0]["content"] == raw_prompt


def test_run_agent_planner_role_threads_level_to_build_agent_for_role(monkeypatch) -> None:
    """run_agent's `level` must reach build_agent_for_role for a planner at
    every level, so the factory can refuse every level but "stage"."""
    captured: dict[str, Any] = {}

    class _FakeCompiledGraph:
        def invoke(self, inputs, config=None, **kwargs):  # noqa: ARG002
            return {"messages": [AIMessage(content="final answer")]}

    def _fake_build_agent_for_role(model, role, **kwargs):  # noqa: ARG001
        captured["level"] = kwargs.get("level")
        return _FakeCompiledGraph()

    monkeypatch.setattr(agent, "build_agent_for_role", _fake_build_agent_for_role)

    agent.run_agent(_fake_model(["unused"]), "author the Stage", role="planner", level="plan")

    assert captured["level"] == "plan"


def test_run_agent_non_planner_role_keeps_raw_prompt_as_system_prompt(monkeypatch) -> None:
    """D-A4 non-leak: the emission contract must never reach verifier/reduce
    — every non-planner role keeps system_prompt == the raw prompt exactly
    as before this plan."""
    captured: dict[str, Any] = {}

    class _FakeCompiledGraph:
        def invoke(self, inputs, config=None, **kwargs):  # noqa: ARG002
            return {"messages": [AIMessage(content="final answer")]}

    def _fake_build_agent_for_role(model, role, **kwargs):  # noqa: ARG001
        captured["system_prompt"] = kwargs.get("system_prompt")
        return _FakeCompiledGraph()

    monkeypatch.setattr(agent, "build_agent_for_role", _fake_build_agent_for_role)

    raw_prompt = "verify the candidate"
    agent.run_agent(_fake_model(["unused"]), raw_prompt, role="verifier")

    assert captured["system_prompt"] == raw_prompt


def test_run_agent_executor_role_gets_executor_system_prompt(monkeypatch) -> None:
    """Phase 60 MIG-05: role="executor" splits the HOW (system_prompt = the
    compiled-in executor contract) from the WHAT (the user-turn message
    content = the raw fixture prompt, unchanged) — mirrors the planner
    split, using render_executor_system_prompt() instead."""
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

    raw_prompt = "execute this task"
    result = agent.run_agent(_fake_model(["unused"]), raw_prompt, role="executor")

    assert result == "final answer"
    assert captured["system_prompt"] == agent.render_executor_system_prompt()
    assert captured["system_prompt"] != raw_prompt
    assert captured["messages"][0]["content"] == raw_prompt


def test_run_agent_executor_recursion_error_reraises_unchanged(monkeypatch) -> None:
    """An executor's recursion exhaustion is a DIFFERENT failure shape from
    the planner's (no child-emission contract to miss) — it must propagate
    as the raw GraphRecursionError, never reclassify to
    EmissionExhaustedError."""

    class _RecursionLimitCompiledGraph:
        def invoke(self, inputs, config=None, **kwargs):  # noqa: ARG002
            raise GraphRecursionError("Recursion limit of 100 reached without hitting a stop condition.")

    monkeypatch.setattr(
        agent, "build_agent_for_role", lambda model, role, **kwargs: _RecursionLimitCompiledGraph()
    )

    with pytest.raises(GraphRecursionError):
        agent.run_agent(_fake_model(["unused"]), "go", role="executor")


def test_run_agent_planner_recursion_error_converts_to_emission_exhausted(monkeypatch) -> None:
    """Plan 57-20 HARDENING (c): a planner GraphRecursionError is the
    deterministic reclassification target for a schema-blind/non-converging
    loop — it must become agent.EmissionExhaustedError, never propagate as
    the raw langgraph exception."""

    class _RecursionLimitCompiledGraph:
        def invoke(self, inputs, config=None, **kwargs):  # noqa: ARG002
            raise GraphRecursionError(
                "Recursion limit of 100 reached without hitting a stop condition."
            )

    monkeypatch.setattr(
        agent, "build_agent_for_role", lambda model, role, **kwargs: _RecursionLimitCompiledGraph()
    )

    with pytest.raises(agent.EmissionExhaustedError) as excinfo:
        agent.run_agent(_fake_model(["unused"]), "go", role="planner")

    assert str(excinfo.value) == f"used all {agent.MAX_MODEL_ROUNDS} model rounds (caps.iterations) without finishing"


def test_run_agent_non_planner_recursion_error_reraises_unchanged(monkeypatch) -> None:
    """D-A4: a non-planner GraphRecursionError still surfaces exactly as
    before — no reclassification for verifier/reduce."""

    class _RecursionLimitCompiledGraph:
        def invoke(self, inputs, config=None, **kwargs):  # noqa: ARG002
            raise GraphRecursionError("Recursion limit of 100 reached without hitting a stop condition.")

    monkeypatch.setattr(
        agent, "build_agent_for_role", lambda model, role, **kwargs: _RecursionLimitCompiledGraph()
    )

    with pytest.raises(GraphRecursionError):
        agent.run_agent(_fake_model(["unused"]), "go", role="verifier")


# ---------------------------------------------------------------------------
# __main__.py entrypoint
# ---------------------------------------------------------------------------


def test_main_missing_envelope_writes_envelope_missing_stub(tmp_path: Path) -> None:
    missing_in_path = tmp_path / "in.json"
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(in_path=str(missing_in_path), termination_message_path=str(stub_path))

    assert exit_code != 0
    stub = json.loads(stub_path.read_text())
    assert stub["reason"] == "envelope-missing"
    assert stub["exitCode"] != 0


def test_main_rejects_wrong_vendor(tmp_path: Path, envelope_in_dict) -> None:
    """Phase 63 D-08/PROV-01: SUPPORTED_VENDORS is the IMAGE-CAPABILITY gate
    ({"anthropic", "openai"} as of this plan) — a vendor outside that set
    ("google" here; Gemini is out of scope this milestone) still fails
    closed at the existing unsupported-vendor gate with its existing
    message shape."""
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(envelope_in_dict(provider={"vendor": "google", "model": "gemini-x"}))
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(in_path=str(in_path), termination_message_path=str(stub_path))

    assert exit_code != 0
    stub = json.loads(stub_path.read_text())
    assert "vendor" in stub["reason"]


def test_main_happy_path_writes_trivial_envelope_out(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(envelope_in_dict(provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"}))
    )
    stub_path = tmp_path / "termination-log"

    fake_model = _fake_model(_only_prose("the gate command passed"))

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: fake_model,
    )

    assert exit_code == 0
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["exitCode"] == 0
    assert out["result"] == "the gate command passed"
    assert "git" not in out
    assert "childCRDs" not in out
    # env.verify is absent on this envelope (D-06): no gate ran, so no
    # verdict is assembled at all — distinct from the fail-closed BLOCKED
    # case where verify IS present but commands is empty.
    assert "verdict" not in out

    stub = json.loads(stub_path.read_text())
    assert stub["exitCode"] == 0


def test_main_agent_failure_is_fail_closed(tmp_path: Path, envelope_in_dict) -> None:
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(envelope_in_dict(provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"}))
    )
    stub_path = tmp_path / "termination-log"

    def _raising_run_agent(model, prompt, *, usage_sink: dict | None = None):  # noqa: ARG001
        raise RuntimeError("boom")

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_raising_run_agent,
    )

    assert exit_code != 0
    stub = json.loads(stub_path.read_text())
    assert "agent-error" in stub["reason"]


# ---------------------------------------------------------------------------
# D-1 (plan 64-06): failure-path usage reporting (Task 2) — a dispatch that
# burned real tokens and then failed still reports its spend; a dispatch
# that never reached a provider reports NO usage key at all, never a
# fabricated zero.
# ---------------------------------------------------------------------------


def test_main_build_model_failure_writes_no_usage_key(tmp_path: Path, envelope_in_dict) -> None:
    """T-64-22: a build_model failure never reached a provider — no tokens
    were burned — so out.json and the stub carry NO usage key at all
    (never a fabricated zero), keeping a genuine zero-cost run
    distinguishable from a never-attempted one. Strict key-absence
    assertion, not a falsy check."""
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(envelope_in_dict(provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"}))
    )
    stub_path = tmp_path / "termination-log"

    def _raising_build_model(env):  # noqa: ARG001
        raise RuntimeError("credproxy unreachable")

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=_raising_build_model,
    )

    assert exit_code != 0
    out = json.loads((tmp_path / "out.json").read_text())
    assert "usage" not in out

    stub = json.loads(stub_path.read_text())
    assert "usage" not in stub


def test_main_agent_error_with_oversized_reason_and_usage_stays_under_stub_cap(
    tmp_path: Path, envelope_in_dict
) -> None:
    """T-64-21/T-64-18: the failure path where `reason` is longest — an
    agent-loop exception with a huge message, combined with a real usage
    block from tokens the model burned before raising — still serializes
    strictly under the 4096-byte termination-stub cap, with every usage
    field intact. Reuses test_envelope.py's own oversized-reason-stays-
    small assertion style rather than re-deriving the size math here."""
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(envelope_in_dict(provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"}))
    )
    stub_path = tmp_path / "termination-log"

    burned_usage = {
        "input_tokens": 154_000,
        "output_tokens": 8_200,
        "cache_read_tokens": 12_000,
        "cache_creation_tokens": 4_000,
        "iterations": 50,
    }

    def _raising_run_agent_with_usage(model, prompt, *, usage_sink: dict | None = None):  # noqa: ARG001
        if usage_sink is not None:
            usage_sink.update(burned_usage)
        raise RuntimeError("x" * 10_000)

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_raising_run_agent_with_usage,
    )

    assert exit_code != 0
    data = stub_path.read_bytes()
    assert len(data) < envelope.TERMINATION_STUB_MAX_BYTES
    stub = json.loads(data)
    assert "agent-error" in stub["reason"]
    assert stub["usage"]["inputTokens"] == burned_usage["input_tokens"]
    assert stub["usage"]["outputTokens"] == burned_usage["output_tokens"]
    assert stub["usage"]["cacheReadTokens"] == burned_usage["cache_read_tokens"]
    assert stub["usage"]["cacheCreationTokens"] == burned_usage["cache_creation_tokens"]
    assert stub["usage"]["iterations"] == burned_usage["iterations"]
    assert stub["usage"]["estimatedCostCents"] > 0


# ---------------------------------------------------------------------------
# D-1 (plan 64-06): the generic verifier/system tail's terminal writes carry
# a real, priced usage block — plus the shared assembly site's pricing-
# fallback and TIDE_PRICING_OVERRIDES_JSON behavior, neither of which is
# role-specific.
# ---------------------------------------------------------------------------


def _fake_run_agent_with_usage(
    text: str,
    *,
    input_tokens: int,
    output_tokens: int,
    cache_read_tokens: int = 0,
    cache_creation_tokens: int = 0,
    iterations: int = 1,
):
    """D-1 (plan 64-06): a run_agent_fn double that populates usage_sink
    with fixed integers — proving the generic verifier/system tail's
    terminal writes carry a real, caller-supplied usage block through to
    both out.json and the termination stub."""

    def _fn(model, prompt, *, usage_sink: dict | None = None):  # noqa: ARG001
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
        return text

    return _fn


def test_main_generic_tail_writes_priced_usage_on_out_and_stub(
    tmp_path: Path, envelope_in_dict
) -> None:
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(envelope_in_dict(provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"}))
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent_with_usage(
            "the gate command passed", input_tokens=100_000, output_tokens=20_000, iterations=1
        ),
    )

    assert exit_code == 0
    # Hand-computed from claude-sonnet-4-6's compiled rates (300/1500 cents
    # per MTok input/output): (100_000*300 + 20_000*1500) / 1_000_000 =
    # (30_000_000 + 30_000_000) / 1_000_000 = 60, exact.
    expected_usage = {
        "inputTokens": 100_000,
        "outputTokens": 20_000,
        "estimatedCostCents": 60,
        "iterations": 1,
        "cacheReadTokens": 0,
        "cacheCreationTokens": 0,
    }

    out = json.loads((tmp_path / "out.json").read_text())
    assert out["usage"] == expected_usage

    stub = json.loads(stub_path.read_text())
    assert stub["usage"] == expected_usage


def test_main_writes_pricing_fallback_usage_for_unmatched_model(
    tmp_path: Path, envelope_in_dict
) -> None:
    """A model absent from the compiled price table prices at vendor's
    conservative tier (never 0) and names itself via pricingFallbackModel —
    never a silent zero-cost fabrication for real, non-zero token spend."""
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            envelope_in_dict(provider={"vendor": "anthropic", "model": "claude-does-not-exist-9000"})
        )
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent_with_usage(
            "the gate command passed", input_tokens=100_000, output_tokens=10_000, iterations=1
        ),
    )

    assert exit_code == 0
    out = json.loads((tmp_path / "out.json").read_text())
    # Conservative tier for anthropic is claude-fable-5's rate (1000/5000
    # cents per MTok input/output): (100_000*1000 + 10_000*5000) /
    # 1_000_000 = (100_000_000 + 50_000_000) / 1_000_000 = 150.
    assert out["usage"]["estimatedCostCents"] == 150
    assert out["usage"]["estimatedCostCents"] != 0
    assert out["usage"]["pricingFallbackModel"] == "claude-does-not-exist-9000"


def test_main_honors_pricing_overrides_json_env(
    tmp_path: Path, monkeypatch, envelope_in_dict
) -> None:
    """TIDE_PRICING_OVERRIDES_JSON, present in the pod env, is merged onto
    the compiled table at the single assembly site — the written
    estimatedCostCents reflects the override, not the compiled rate."""
    monkeypatch.setenv(
        "TIDE_PRICING_OVERRIDES_JSON",
        json.dumps(
            {"claude-sonnet-4-6": {"inputCentsPerMTok": 10000, "outputCentsPerMTok": 20000}}
        ),
    )
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(envelope_in_dict(provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"}))
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent_with_usage(
            "the gate command passed", input_tokens=100_000, output_tokens=10_000, iterations=1
        ),
    )

    assert exit_code == 0
    out = json.loads((tmp_path / "out.json").read_text())
    # Overridden: (100_000*10000 + 10_000*20000) / 1_000_000 =
    # (1_000_000_000 + 200_000_000) / 1_000_000 = 1200.
    # Compiled-rate (unoverridden) would have been (100_000*300 +
    # 10_000*1500) / 1_000_000 = 45 — computed by hand here too, to prove
    # the two diverge.
    assert out["usage"]["estimatedCostCents"] == 1200
    assert out["usage"]["estimatedCostCents"] != 45


# ---------------------------------------------------------------------------
# _build_default_model (Phase 63 D-08/PROV-01: init_chat_model construction)
# ---------------------------------------------------------------------------


def _build_envelope_in(
    *, vendor: str, model: str = "some-model", provider_params: dict[str, str] | None = None
) -> EnvelopeIn:
    return EnvelopeIn(
        api_version=envelope.API_VERSION,
        kind=envelope.KIND_IN,
        task_uid="00000000-0000-0000-0000-000000000001",
        role="verifier",
        level="task",
        prompt="",
        provider_vendor=vendor,
        provider_model=model,
        provider_params=provider_params or {},
        raw={"signedToken": "test-signed-token"},
    )


def test_build_default_model_anthropic_builds_anthropic_backed_model(monkeypatch) -> None:
    captured: dict[str, Any] = {}

    def _fake_init_chat_model(model_string, **kwargs):
        captured["model_string"] = model_string
        captured["kwargs"] = kwargs
        return "anthropic-model-sentinel"

    monkeypatch.setattr("langchain.chat_models.init_chat_model", _fake_init_chat_model)
    env = _build_envelope_in(vendor="anthropic", model="claude-sonnet-4-6")

    model = entrypoint._build_default_model(env)

    assert model == "anthropic-model-sentinel"
    assert captured["model_string"] == "anthropic:claude-sonnet-4-6"


def test_build_default_model_openai_builds_openai_backed_model(monkeypatch) -> None:
    captured: dict[str, Any] = {}

    def _fake_init_chat_model(model_string, **kwargs):
        captured["model_string"] = model_string
        captured["kwargs"] = kwargs
        return "openai-model-sentinel"

    monkeypatch.setattr("langchain.chat_models.init_chat_model", _fake_init_chat_model)
    env = _build_envelope_in(vendor="openai", model="gpt-5.4")

    model = entrypoint._build_default_model(env)

    assert model == "openai-model-sentinel"
    assert captured["model_string"] == "openai:gpt-5.4"


def test_build_default_model_uses_one_construction_call_for_either_vendor(monkeypatch) -> None:
    """Both vendors go through the SAME function with no vendor-conditional
    construction branch — asserted by inspecting that the construction call
    is made exactly once per invocation, for either vendor."""
    calls: list[str] = []

    def _fake_init_chat_model(model_string, **kwargs):  # noqa: ARG001
        calls.append(model_string)
        return object()

    monkeypatch.setattr("langchain.chat_models.init_chat_model", _fake_init_chat_model)

    entrypoint._build_default_model(_build_envelope_in(vendor="anthropic"))
    assert len(calls) == 1

    entrypoint._build_default_model(_build_envelope_in(vendor="openai"))
    assert len(calls) == 2


def test_build_default_model_threads_validated_provider_params_as_kwargs(monkeypatch) -> None:
    captured: dict[str, Any] = {}

    def _fake_init_chat_model(model_string, **kwargs):  # noqa: ARG001
        captured["kwargs"] = kwargs
        return object()

    monkeypatch.setattr("langchain.chat_models.init_chat_model", _fake_init_chat_model)
    env = _build_envelope_in(
        vendor="anthropic", provider_params={"temperature": "0.5", "top_k": "20"}
    )

    entrypoint._build_default_model(env)

    assert captured["kwargs"]["temperature"] == 0.5
    assert captured["kwargs"]["top_k"] == 20


def test_build_default_model_rejects_non_allowlisted_param_before_construction(monkeypatch) -> None:
    """thinking_budget is Anthropic-only; forwarding it to openai must abort
    BEFORE init_chat_model is ever called."""
    calls: list[str] = []

    def _fake_init_chat_model(model_string, **kwargs):  # noqa: ARG001
        calls.append(model_string)
        return object()

    monkeypatch.setattr("langchain.chat_models.init_chat_model", _fake_init_chat_model)
    env = _build_envelope_in(vendor="openai", provider_params={"thinking_budget": "1024"})

    with pytest.raises(ParamsError):
        entrypoint._build_default_model(env)

    assert calls == []


def test_main_non_allowlisted_param_fails_closed_via_agent_error(
    tmp_path: Path, envelope_in_dict
) -> None:
    """End-to-end through main(): a non-allowlisted param aborts before
    construction with the params module's named error, surfacing through
    the existing structured agent-error fail-closed path rather than
    crashing."""
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            envelope_in_dict(
                provider={
                    "vendor": "openai",
                    "model": "gpt-5.4",
                    "params": {"thinking_budget": "1024"},
                }
            )
        )
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(in_path=str(in_path), termination_message_path=str(stub_path))

    assert exit_code != 0
    stub = json.loads(stub_path.read_text())
    assert "agent-error" in stub["reason"]
    assert "thinking_budget" in stub["reason"]
