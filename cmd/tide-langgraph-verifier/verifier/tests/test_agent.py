"""Tests for verifier.agent (create_agent wiring) and verifier.__main__ (the
seam-conformant entrypoint) — Task 3, D-01/D-02/D-04/D-07(revised)."""

from __future__ import annotations

import itertools
import json
import subprocess
from pathlib import Path
from typing import Any

import httpx
import openai
import pytest
from langchain_core.language_models.fake_chat_models import GenericFakeChatModel
from langchain_core.messages import AIMessage, HumanMessage, ToolMessage
from langgraph.errors import GraphRecursionError

from verifier import __main__ as entrypoint
from verifier import agent
from verifier import envelope, failures
from verifier.envelope import EnvelopeIn
from verifier.params import ParamsError
from verifier.stage_emission import FinalCall, bind_emission

from .conftest import plan_calls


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
    child, final = plan_calls(EMISSION)
    model = _StrictModel(_reply(*[final] * agent.REPEATED_TOOL_ERROR_LIMIT), _reply(child, final))
    assert json.loads(agent.run_agent(model, "plan it", role="planner", level="stage")) == EMISSION


def _reply(*calls: tuple[str, dict], broken: tuple[str, str] | None = None, content: str = "") -> AIMessage:
    """One reply with these calls, and one more whose arguments the client could not read."""
    return AIMessage(
        content=content, usage_metadata={"input_tokens": 100, "output_tokens": 10, "total_tokens": 110},
        tool_calls=[{"name": name, "args": args, "id": f"call-{next(_call_ids)}"} for name, args in calls],
        invalid_tool_calls=[{"name": broken[0], "args": broken[1], "id": f"call-{next(_call_ids)}", "error": None}] if broken else [])


def _answer(reply: AIMessage | Exception) -> AIMessage:
    if isinstance(reply, Exception):
        raise reply
    return reply.model_copy()


class _StrictModel(FakeToolCallingModel):
    """Refuses a transcript a real server refuses: a call that is broken, or that
    has no answer before the next message. Keeps the transcript of each request.
    An exception among the replies is the answer to that request."""

    seen: list = []

    def __init__(self, *replies: AIMessage | Exception) -> None:
        super().__init__(messages=map(_answer, replies), seen=[])

    def _generate(self, messages, *args, **kwargs):
        open_calls: set = set()
        for message in messages:
            if isinstance(message, ToolMessage):
                open_calls.remove(message.tool_call_id)
                continue
            assert not open_calls, f"calls without an answer: {open_calls}"
            if isinstance(message, AIMessage):
                assert not message.invalid_tool_calls
                open_calls = {call["id"] for call in message.tool_calls}
        assert not open_calls, f"calls without an answer: {open_calls}"
        self.seen.append(list(messages))
        return super()._generate(messages, *args, **kwargs)


TWO_TASKS = {**EMISSION, "manifest": {**EMISSION["manifest"], "children": [
    {"childKey": key, "spec": {"promptPath": f"prompts/{key}.md", "filesTouched": [f"{key}.txt"], "declaredOutputPaths": [f"{key}.txt"]}}
    for key in ("first", "second")]}, "taskPrompts": {f"prompts/{key}.md": f"Write {key}.txt" for key in ("first", "second")}}


@pytest.mark.parametrize("together", [False, True], ids=["one call a reply", "one reply"])
def test_a_planner_sends_its_plan_child_by_child(fixture_worktree: Path, together) -> None:
    """Incident (planner, local model server, 2026-12-25): one missing quote refused a
    whole plan of 8,600 tokens, and the model wrote all of it again six times."""
    calls = plan_calls(TWO_TASKS)
    model = _StrictModel(*([_reply(*calls)] if together else [_reply(call) for call in calls]))
    usage: dict[str, Any] = {}

    result = agent.run_agent(model, "plan it", role="planner", level="stage", usage_sink=usage)

    assert json.loads(result) == TWO_TASKS
    rounds = 1 if together else 3
    assert (usage["iterations"], usage["input_tokens"], usage["output_tokens"], usage["usage_complete"]) == (
        rounds, 100 * rounds, 10 * rounds, True)


def test_a_refused_child_costs_only_that_child(fixture_worktree: Path) -> None:
    first, second, final = plan_calls(TWO_TASKS)
    refused = ("submit_task", {**second[1], "spec": {"promptPath": "prompts/second.md"}})
    model = _StrictModel(_reply(first, refused, final), _reply(second), _reply(final))

    assert json.loads(agent.run_agent(model, "plan it", role="planner", level="stage")) == TWO_TASKS

    answers = {message.name + message.status: message.text for message in model.seen[1] if isinstance(message, ToolMessage)}
    assert 'Refused ["second"]: spec.filesTouched: Field required' in answers["submit_taskerror"]
    assert '["second"] was refused and is not in the plan' in answers["StagePlannerEmissionerror"]


def test_a_refused_final_call_keeps_the_children(fixture_worktree: Path) -> None:
    first, second, (name, final) = plan_calls(TWO_TASKS)
    waiting = ("submit_task", {**second[1], "spec": {**second[1]["spec"], "executionDependencies": [
        {"childKey": "frist", "evidence": "accepted"}]}})
    whole = (name, TWO_TASKS)
    model = _StrictModel(_reply(first), _reply(waiting), _reply(whole), _reply((name, final)), _reply(second), _reply((name, final)))

    assert json.loads(agent.run_agent(model, "plan it", role="planner", level="stage")) == TWO_TASKS

    unread, unknown = (model.seen[n][-1] for n in (3, 4))
    assert "manifest: Extra inputs are not permitted" in unread.text
    assert 'executionDependencies names no sibling ["frist"]' in unknown.text
    assert all('The plan holds ["first", "second"].' in message.text for message in (unread, unknown))


def test_a_refused_final_call_names_the_children_sent_beside_it(fixture_worktree: Path) -> None:
    """The framework words this refusal before the children of the reply are applied."""
    first, second, (name, final) = plan_calls(TWO_TASKS)
    model = _StrictModel(_reply(first, second, (name, {**final, "acceptance": []})), _reply((name, final), (name, final)), _reply((name, final)))

    assert json.loads(agent.run_agent(model, "plan it", role="planner", level="stage")) == TWO_TASKS

    for seen in model.seen[1:]:
        refusals = [message for message in seen if isinstance(message, ToolMessage) and message.name == name]
        assert refusals and all(message.status == "error" for message in refusals)
        assert all('The plan holds ["first", "second"].' in message.text for message in refusals)


def test_the_last_submission_of_a_child_in_one_reply_counts(fixture_worktree: Path) -> None:
    """The framework runs the tools of one reply at the same time."""
    first, second, final = plan_calls(TWO_TASKS)
    drafts = [("submit_task", {**first[1], "prompt": f"Draft {n}"}) for n in range(20)]
    model = _StrictModel(_reply(*drafts, first, second, final))
    assert json.loads(agent.run_agent(model, "plan it", role="planner", level="stage")) == TWO_TASKS


def test_a_child_cut_off_beside_others_is_asked_for_again(fixture_worktree: Path) -> None:
    """A reply that ends at the output limit loses its last call, not the ones before it."""
    first, second, final = plan_calls(TWO_TASKS)
    cut = ("submit_task", '{"childKey": "second", "sp')
    model = _StrictModel(_reply(first, final, broken=cut), _reply(("git_read", {"git_args": "status"}), broken=cut),
                         _reply(second), _reply(final))

    assert json.loads(agent.run_agent(model, "plan it", role="planner", level="stage")) == TWO_TASKS

    answers = [message for message in model.seen[1] if isinstance(message, ToolMessage)]
    assert [message.status for message in answers] == ["error", "success", "error"]
    assert "another call of the same reply was not read" in answers[0].text and "cut off" in answers[2].text


def test_a_planner_keeps_its_children_when_a_reply_holds_no_call(fixture_worktree: Path) -> None:
    first, second, final = plan_calls(TWO_TASKS)
    model = _StrictModel(_reply(first), _reply(content="Now the second Task."), _reply(second),
                         _reply(broken=("StagePlannerEmission", '{"planningMark')), _reply(final))

    assert json.loads(agent.run_agent(model, "plan it", role="planner", level="stage")) == TWO_TASKS

    assert 'The plan holds ["first"].' in model.seen[2][-1].text
    assert 'The plan holds ["first", "second"].' in model.seen[4][-1].text


def test_the_whole_plan_is_checked_against_its_dispatch_before_the_run_ends(fixture_worktree: Path) -> None:
    """The entrypoint checks the returned plan again, but by then no model can correct it."""
    planning = {"baseCommit": "a" * 40, "scope": {"projectRef": {"uid": "project-uid"}}}
    schema = bind_emission("Author the Stage proposal:\n" + json.dumps(planning), str(fixture_worktree))
    *children, (name, final) = plan_calls(TWO_TASKS)
    invented = {**final, "acceptance": [{**final["acceptance"][0], "checkRefs": [
        {"path": "invented.md", "commit": "a" * 40, "sha256": "b" * 64, "sourceUID": "x"}]}]}
    model = _StrictModel(_reply(*children, (name, invented)), _reply((name, final)))
    result = agent.run_agent(model, "plan it", role="planner", level="stage", response_format=agent.ToolStrategy(schema))
    assert json.loads(result) == TWO_TASKS
    assert any('unknown evidence reference ["invented.md"]' in message.text for message in model.seen[1])


@pytest.mark.parametrize("scenario", ["corrected", "kept", "as text", "last rounds", "little time"])
def test_a_plan_with_an_open_question_goes_back_once(monkeypatch, fixture_worktree: Path, scenario) -> None:
    """Incident (local install, 2026-12-26): a plan left out a file that the Project
    named. The Task's check asked for it, the repair wrote it, and the undeclared
    path ended the run. The planner is asked while it can still answer."""
    base = subprocess.run(["git", "-C", str(fixture_worktree), "rev-parse", "HEAD"], capture_output=True, text=True, check=True).stdout.strip()
    planning = {"baseCommit": base, "scope": {"projectRef": {"uid": "project-uid"}, "goal": "Write first.txt, second.txt and tests/third.txt."}}
    schema = agent.ToolStrategy(bind_emission("Author the Stage proposal:\n" + json.dumps(planning), str(fixture_worktree)))
    first, second, (name, final) = plan_calls(TWO_TASKS)
    paths = ["second.txt", "tests/third.txt"]
    corrected = ("submit_task", {**second[1], "spec": {**second[1]["spec"], "filesTouched": paths, "declaredOutputPaths": paths}})
    if scenario == "last rounds":
        agent.begin_model_rounds(agent.ROUNDS_TO_ANSWER + 1)
    if scenario == "little time":
        monkeypatch.setattr(agent, "request_timeout", lambda limit: limit - 1)
    whole = AIMessage(content=json.dumps(final)) if scenario == "as text" else _reply((name, final))
    model = _StrictModel(_reply(first, second), whole, _reply(*([corrected] if scenario == "corrected" else []), (name, final)))

    plan = json.loads(agent.run_agent(model, "plan it", role="planner", level="stage", response_format=schema))

    if scenario in ("last rounds", "little time"):
        assert plan == TWO_TASKS and len(model.seen) == 2
        return
    asked = model.seen[2][-1].text
    assert '["tests/third.txt"], which is not in the repository and which no Task writes' in asked
    assert "say why in planningMarkdown" in asked and 'The plan holds ["first", "second"].' in asked
    assert plan["manifest"]["children"][1]["spec"]["filesTouched"] == (paths if scenario == "corrected" else ["second.txt"])


@pytest.mark.parametrize("ending", ["prose", "out of rounds", "repeats a refused call", "provider failure"])
def test_a_plan_survives_the_question_about_it(monkeypatch, fixture_worktree: Path, ending) -> None:
    """The plan was complete and valid before its planner was asked."""
    planning = {"baseCommit": "HEAD", "scope": {"projectRef": {"uid": "project-uid"}, "goal": "Write tests/third.txt."}}
    schema = agent.ToolStrategy(bind_emission("Author the Stage proposal:\n" + json.dumps(planning), str(fixture_worktree)))
    if ending == "out of rounds":
        agent.begin_model_rounds(agent.ROUNDS_TO_ANSWER + 3)
    refused = ("submit_task", {"childKey": "first", "spec": {}, "prompt": "Do"})
    after = {"prose": _only_prose("The plan is right."), "repeats a refused call": [_reply(refused) for _ in range(5)],
             "out of rounds": [_reply(("read_file", {"path": f"{n}.md"})) for n in range(20)],
             "provider failure": [_server_error(503, "overloaded")]}[ending]
    usage: dict[str, Any] = {}
    model = _StrictModel(_reply(*plan_calls(TWO_TASKS)), *after)
    assert json.loads(agent.run_agent(model, "plan it", role="planner", level="stage", response_format=schema, usage_sink=usage)) == TWO_TASKS
    assert usage["usage_complete"] == (ending != "provider failure" and ending != "prose")


def test_a_planner_may_send_the_final_call_as_text(fixture_worktree: Path) -> None:
    *children, (_, final) = plan_calls(TWO_TASKS)
    model = _StrictModel(_reply(*children), AIMessage(content=json.dumps(final)))
    assert json.loads(agent.run_agent(model, "plan it", role="planner", level="stage")) == TWO_TASKS


def test_a_draft_belongs_to_one_run(fixture_worktree: Path) -> None:
    first, _, final = plan_calls(TWO_TASKS)
    unfinished = _StrictModel(_reply(first), *_only_prose("I stop here."))
    assert agent.run_agent(unfinished, "plan it", role="planner", level="stage") == "I stop here."
    model = _StrictModel(_reply(final), *_only_prose("Nothing is held."))
    assert agent.run_agent(model, "plan it", role="planner", level="stage") == "Nothing is held."
    assert "The plan holds []." in model.seen[1][-1].text


def test_run_agent_ends_on_one_refused_child_repeated(fixture_worktree: Path) -> None:
    empty = ("submit_task", {"childKey": "first", "spec": {}, "prompt": "Do"})
    model = _StrictModel(*[_reply(empty) for _ in range(10)])
    with pytest.raises(agent.RepeatedToolError, match="submit_task.*spec.promptPath: Field required"):
        agent.run_agent(model, "plan it", role="planner", level="stage")
    assert len(model.seen) == agent.REPEATED_TOOL_ERROR_LIMIT


@pytest.mark.parametrize("role,level,output,document", [
    ("planner", "stage", "StagePlannerEmission", {key: EMISSION[key] for key in ("planningMarkdown", "acceptance")}),
    ("verifier", "", "GateDecision", {"verdict": "APPROVED", "summary": "gate passed", "findings": []}),
])
def test_a_refused_output_beside_another_call_does_not_end_the_run(
    monkeypatch, fixture_worktree: Path, role, level, output, document
) -> None:
    """The framework stops after such a reply. The reminder then replaced the
    answer of the other call, and a server rejects a call without an answer."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    children = plan_calls(EMISSION)[:-1] if role == "planner" else []
    model = _StrictModel(_reply(("git_read", {"git_args": "ls-files"}), (output, {})), _reply(*children, (output, document)))
    agent.run_agent(model, "do it", role=role, level=level)
    assert any(isinstance(message, ToolMessage) and "README.md" in message.text for message in model.seen[1])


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
            {"name": name, "args": args, "id": name} for name, args in plan_calls(EMISSION)]),
    ])
    usage: dict[str, Any] = {}
    result = agent.run_agent(model, "plan it", role="planner", level="stage", usage_sink=usage)

    assert json.loads(result)["manifest"]["children"][0]["childKey"] == "work"
    assert usage["iterations"] == 3 and usage["usage_complete"] is True


def _server_error(status: int, message: str) -> openai.APIStatusError:
    response = httpx.Response(status, request=httpx.Request("POST", "https://127.0.0.1:8443/v1/chat/completions"))
    return openai.InternalServerError(f"Error code: {status} - {{'error': {{'message': '{message}'}}}}", response=response, body=None)


# What becomes of a reply that reaches the output limit inside a tool call.
UNREAD_REPLIES = {
    "refused by Ollama": _server_error(500, 'llama-server returned invalid tool call arguments for "run_command": unexpected end of JSON input'),
    "refused by its XML reader": _server_error(500, "XML syntax error on line 13: unexpected EOF"),
    "refused by another parser": _server_error(500, "error parsing tool call: raw='{bad'"),
    "sent as it is": _reply(broken=("run_command", '{"command": "cat > led')),
    "left out by an OpenAI server": _reply().model_copy(update={"response_metadata": {"finish_reason": "length"}}),
    "left out by Anthropic": _reply(content="Now the file.").model_copy(update={"response_metadata": {"stop_reason": "max_tokens"}}),
}


@pytest.mark.parametrize("unread", UNREAD_REPLIES.values(), ids=UNREAD_REPLIES)
def test_an_executor_hears_that_its_reply_was_not_read(fixture_worktree: Path, unread) -> None:
    """Incident (executor, local model server, 2026-12-25): a call ran into the
    output limit. The server answered HTTP 500, and the Task failed as if the
    server were down. A server that leaves the call out ends the work unfinished."""
    working = _reply(("read_file", {"path": "README.md"}))
    model = _StrictModel(unread, unread, working, unread, unread, AIMessage(content="done", usage_metadata=working.usage_metadata))
    usage: dict[str, Any] = {}

    assert agent.run_agent(model, "fix it", role="executor", usage_sink=usage) == "done"

    assert all("not read" in model.seen[n][-1].text and "in parts" in model.seen[n][-1].text for n in (1, 2, 4, 5))
    assert usage["iterations"] == 6
    # A refused reply was generated, and nobody says how long it was.
    assert usage["usage_complete"] is not isinstance(unread, Exception)


@pytest.mark.parametrize("unread", UNREAD_REPLIES.values(), ids=UNREAD_REPLIES)
def test_an_executor_whose_replies_are_never_read_failed_by_itself(fixture_worktree: Path, unread) -> None:
    """The provider prefix would keep the Task from a repair attempt."""
    model = _StrictModel(*[unread] * 10)
    with pytest.raises(agent.UnreadReplyError, match="3 replies in a row could not be read") as failure:
        agent.run_agent(model, "fix it", role="executor")
    assert len(model.seen) == agent.MAX_OUTPUT_REMINDERS + 1
    assert failures.reason(failure.value).startswith("agent-error: ")


def test_unread_replies_count_as_model_rounds(fixture_worktree: Path) -> None:
    agent.begin_model_rounds(2)
    model = _StrictModel(*[UNREAD_REPLIES["refused by Ollama"]] * 10)
    with pytest.raises(agent.UnreadReplyError):
        agent.run_agent(model, "fix it", role="executor")
    assert len(model.seen) == 2


@pytest.mark.parametrize("error", [
    _server_error(502, "the server is gone"), _server_error(500, "invalid model"), _server_error(400, "invalid tool call arguments"),
], ids=["bad gateway", "other server error", "refused request"])
def test_another_server_error_still_ends_the_run(fixture_worktree: Path, error) -> None:
    model = _StrictModel(error, AIMessage(content="done"))
    with pytest.raises(openai.APIStatusError):
        agent.run_agent(model, "fix it", role="executor")
    assert len(model.seen) == 1


@pytest.mark.parametrize("role,level,document", [
    ("planner", "stage", EMISSION),
    ("verifier", "", {"verdict": "APPROVED", "summary": "gate passed", "findings": []}),
    ("reduce", "", {"winner": "first", "rationale": "smaller"}),
])
def test_every_role_hears_that_its_reply_was_not_read(monkeypatch, fixture_worktree: Path, role, level, document) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    output = {"verifier": "GateDecision", "reduce": "ReduceDecision"}.get(role)
    calls = plan_calls(document) if role == "planner" else [(output, document)]
    beside = [] if role == "reduce" else [_reply(("git_read", {"git_args": "ls-files"}), broken=("git_read", '{"git_args": "sh'))]
    model = _StrictModel(UNREAD_REPLIES["refused by Ollama"], *beside, _reply(*calls))

    assert json.loads(agent.run_agent(model, "do it", role=role, level=level)) == document

    assert "not read" in model.seen[1][-1].text
    if beside:
        # Not run with empty arguments: some tools would accept them.
        assert ["cut off" in m.text for m in model.seen[2] if isinstance(m, ToolMessage) and m.status == "error"] == [True]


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
    assert usage["iterations"] == 1


def test_a_run_whose_first_request_fails_counts_no_round(fixture_worktree: Path) -> None:
    """The controller reads no rounds and no tokens as a failure outside the
    work, which it does not repair."""
    usage: dict[str, Any] = {}
    with pytest.raises(openai.APIStatusError):
        agent.run_agent(_StrictModel(_server_error(500, "broken")), "fix it", role="executor", usage_sink=usage)
    assert (usage["iterations"], usage["input_tokens"], usage["output_tokens"]) == (0, 0, 0)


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
    usage: dict[str, Any] = {}

    with pytest.raises(GraphRecursionError, match=f"all {rounds} model rounds"):
        agent.run_agent(_fake_model(reading), "fix it", role="executor", usage_sink=usage)

    assert capsys.readouterr().err.count("started executor model request") == rounds
    assert usage["iterations"] == rounds


def test_a_loop_that_ends_itself_knows_what_it_cost(fixture_worktree: Path) -> None:
    """Every reply arrived, so its charge is not a guess."""
    agent.begin_model_rounds(4)
    usage: dict[str, Any] = {}
    with pytest.raises(GraphRecursionError, match="used all 4 model rounds"):
        agent.run_agent(_StrictModel(*[_reply(("read_file", {"path": f"{n}.md"})) for n in range(9)]), "fix it", role="executor", usage_sink=usage)
    assert (usage["iterations"], usage["input_tokens"], usage["output_tokens"], usage["usage_complete"]) == (4, 400, 40, True)


def test_the_calls_of_one_reply_run_in_their_order(monkeypatch, fixture_worktree: Path) -> None:
    """Incident (executor, local model server, 2026-12-26): several edits of one file
    in one reply ran at the same time. Each read the file before the others had
    written it, all but the last were lost, and every call reported success. Two
    attempts of a Task were rejected for text that the model had written."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    words = ["one", "two", "three", "four", "five", "six"]
    model = _StrictModel(
        _reply(("write_file", {"path": "out.txt", "content": "".join(f"{word}\n" for word in words)}),
               *[("edit_file", {"path": "out.txt", "old": f"{word}\n", "new": f"{word} done\n"}) for word in words],
               ("run_command", {"command": "grep -c done out.txt"})),
        _reply(content="done"))

    assert agent.run_agent(model, "fix it", role="executor") == "done"

    assert (fixture_worktree / "out.txt").read_text() == "".join(f"{word} done\n" for word in words)
    answers = [message.text for message in model.seen[1] if isinstance(message, ToolMessage)]
    assert answers[1:-1] == ["edit_file: applied 1 replacement in out.txt"] * len(words)
    assert f"stdout:\n{len(words)}\n" in answers[-1]


def test_run_agent_bounds_the_rounds_of_a_planner(fixture_worktree: Path) -> None:
    """A round that only changes the draft, or whose final call is refused, runs
    no tools step, so the graph's step limit alone allows half as many again."""
    agent.begin_model_rounds(6)
    first, _, (name, final) = plan_calls(TWO_TASKS)
    model = _StrictModel(*[_reply(("submit_task", {**first[1], "prompt": f"Draft {n}"}), (name, {**final, "noWork": n})) for n in range(20)])
    with pytest.raises(agent.EmissionExhaustedError, match="used all 6 model rounds"):
        agent.run_agent(model, "plan it", role="planner", level="stage")
    assert len(model.seen) == 6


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

    assert {t.name for t in calls[0]["tools"]} == {"git_read", "read_file", "submit_task", "submit_stage", "remove_child"}
    assert calls[0]["response_format"].schema is FinalCall
    assert set(FinalCall.model_fields) == {"planningMarkdown", "acceptance", "noWork"}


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
