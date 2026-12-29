"""Role-gated agent factory for the unified write-capable LangGraph image
(D-09/D-11).

Uses `langchain.agents.create_agent` — NOT the langgraph-prebuilt module's
older factory, which is formally deprecated at the pinned langgraph==1.2.9
(RESEARCH Pitfall B). No checkpointer is wired (D-02); this is a bare
seam-conformance shell (D-01), not a multi-turn/resumable agent.

D-09: one generic image serves every LangGraph-backed role; `Role` (the
dispatch envelope's `role` field) selects the tool set, never a build-time
image variant. D-11: role resolution happens EXACTLY ONCE per process, via
`ROLE_REGISTRY`/`build_agent_for_role` — never re-derived, unioned, or
defaulted mid-run.
"""

from __future__ import annotations

import dataclasses
import json
import os
import re
import sys
from collections.abc import Callable, Sequence
from typing import TYPE_CHECKING, Any

import pydantic
from langchain.agents import create_agent
from langchain.agents.middleware import AgentMiddleware, ModelResponse, hook_config
from langchain.agents.structured_output import ToolStrategy
from langchain_core.callbacks import BaseCallbackHandler, get_usage_metadata_callback
from langchain_core.messages import AIMessage, HumanMessage, ToolMessage
from langgraph.errors import GraphRecursionError

from verifier import failures, inference, redact, run_budget
from verifier.executor_prompt import render_executor_system_prompt
from verifier.inference import REQUEST_TIMEOUT_SECONDS
from verifier.run_budget import DeadlineReached, SpendingLimitReached
from contextlib import nullcontext

from verifier.observations import CHECKER, Checklist, Claim, Comparison, Objection, Parties, Stated
from verifier.stage_emission import SYSTEM_PROMPT as STAGE_PLANNER_SYSTEM_PROMPT
from verifier.stage_emission import FinalCall, PlanDraft, StagePlannerEmission

from verifier.tools import (
    GATE_COMMAND_ENV, edit_file, git_read, read_file, request_timeout, run_command, run_gate_command, write_file,
)
from verifier.verdict import GateDecision

if TYPE_CHECKING:
    from langchain_core.language_models.chat_models import BaseChatModel

# EXPLICIT recursion cap. create_agent's compiled graph bakes in a default of
# 9999 (RESEARCH Pitfall C) — orders of magnitude larger than needed. Sized
# for the Phase-51 controller-rendered task-verifier prompt, which instructs
# a multi-action pass (read the repo README, run the gate command, confirm
# required artifacts, read the candidate's diff and commits, emit the
# structured verdict): each tool round costs 2 graph steps, so 50 admits
# ~25 rounds — the original shell-sized cap of 10 (~4 rounds) starved the
# live agent mid-verification (proven on kind, 2026-07-19). The K8s Job's
# activeDeadlineSeconds remains the ultimate backstop regardless; this cap
# bounds the LangGraph loop itself.
#
# Bumped 50 -> 100 in plan 57-18 (gap closure): 50 was tuned against the
# 2-tool verifier role (git_read, run_gate_command); the authoring roles
# explore the repository over a wider tool surface before their terminal
# write, and a live lap hit "Recursion limit of 50 reached" twice in a row on
# the SAME fixture prompt (reproducible, not flaky) before ever reaching a
# terminal write. Still a small multiple of the tuned verifier cost, and
# orders of magnitude below create_agent's own 9999 default.
#
# The bound is model rounds; the graph limit derives from it. Each round
# runs the repeated-tool-error guard, the model and the tools as three graph
# steps, so a fixed step limit of 100 silently cut the 50 rounds to 33 once
# the guard landed. A round without a tools step costs two, so the guard counts
# the rounds themselves. The controller sets the bound per dispatch, in the
# envelope's caps.iterations; the constant is for an envelope without one.
MAX_MODEL_ROUNDS = 50
_GRAPH_STEPS_PER_ROUND = 3
_model_rounds = MAX_MODEL_ROUNDS


def begin_model_rounds(iterations: object) -> None:
    """Bound this dispatch's model rounds by the envelope's caps.iterations."""
    global _model_rounds
    _model_rounds = iterations if type(iterations) is int and iterations > 0 else MAX_MODEL_ROUNDS


def round_limit() -> int:
    return _model_rounds


# A check reads the work, then records what it sees, requirement by requirement. The 50
# rounds of its input date from when it judged in one go, and that input is pinned.
# What ends a check that gets nowhere is its repetition, its time and its spending.
MIN_CHECK_ROUNDS = 300


def begin_check_rounds() -> None:
    global _model_rounds
    _model_rounds = max(_model_rounds, MIN_CHECK_ROUNDS)


def recursion_limit(messages: Sequence = ()) -> int:
    """The graph steps left to a loop that resumes from this transcript, so a
    reply that is sent back never buys more rounds than the bound."""
    # One more step lets the guard end the loop itself, with its transcript.
    return max(1, (_model_rounds - _rounds_used(messages)) * _GRAPH_STEPS_PER_ROUND + 1)


def _rounds_used(messages: Sequence) -> int:
    return sum(isinstance(message, AIMessage) for message in messages)


# A complete plan goes back with questions only while its planner can still
# answer them. A plan that nobody asked about beats one that is lost.
ROUNDS_TO_ANSWER = 5
SECONDS_TO_ANSWER = 300


def _can_answer(messages: Sequence) -> bool:
    return (_model_rounds - _rounds_used(messages) > ROUNDS_TO_ANSWER
            and request_timeout(SECONDS_TO_ANSWER) == SECONDS_TO_ANSWER)


TOOLS = [git_read, run_gate_command]

# A model that repeats a rejected tool call gets the same error back every
# round; nothing in the loop changes until the recursion limit ends it, 50
# model calls later. Three identical errors from one tool in a row end the
# loop instead. Distinct errors, or any successful tool result between
# them, reset the count, so a model that corrects its call keeps going.
REPEATED_TOOL_ERROR_LIMIT = 3

# A failing command is a result, not a tool error. A model that repeats one
# unchanged sees the same text each round, and at temperature 0 it answers the
# same way each time. After this many rounds in a row that brought nothing new it
# is told so, MAX_STALE_REMINDERS times; as many rounds later the loop ends.
STALE_ROUNDS_PER_REMINDER = 3
MAX_STALE_REMINDERS = 2
_DURATION = re.compile(r"\d+(\.\d+)?\s?m?s\b")

# A run is worth its time while it changes something. After this many rounds in a
# row that left an executor's files as they were, it is told so; after as many
# more the loop ends, and the independent check decides about the work.
IDLE_ROUNDS_PER_REMINDER = 30

# What the provider refuses because it is busy, or does not answer at all, was
# not started and costs nothing. The same request is sent again after these
# seconds, or after what the refusal asks for, up to the longest of them.
REFUSED_REQUEST_WAITS = (5, 15, 45)

# What a role does with its last minutes.
_WRAP_UP = {
    "executor": (
        "Finish the change you are working on and start nothing new. Leave your files in a state that builds, run the check that "
        "matters most once, then reply without a tool call: say what you changed and what is still missing. "
        "What is in your declared files then is kept, and an independent check judges it."
    ),
    "planner": "Send the children that are still missing now, then make the final call. A plan without that call is lost.",
}

# Forcing the structured output is a request (tool_choice) that a server may
# ignore, and a reply cut off at the token limit loses its tool call. A role
# with a structured output is asked again this many times before its last
# text fails closed. An executor whose finished work would be rejected is told
# so as many times.
MAX_OUTPUT_REMINDERS = 2
# An executor that solves one problem and meets the next gets on. It is told of new
# ones up to this many times in all.
MAX_FINISH_REMINDERS = 8
_REPEATED_TOOL_ERROR_TEXT_CHARS = 300

# The internal role that compares one observation with the written requirement. No
# envelope can ask for it. Its answers are short: one that needs more has lost its way.
COMPARE = "compare"
MAX_COMPARISON_TOKENS = 6000

# A server that cannot read the call its own model wrote may answer with a
# server error. Only its wording tells that from a failure of the server. A
# wrong guess costs MAX_OUTPUT_REMINDERS more requests and one repair attempt.
_UNREAD_CALL = re.compile(r"(pars|invalid).*tool call|tool call.*(pars|invalid)|XML syntax error", re.IGNORECASE | re.DOTALL)
_UNREAD_REPLY = (
    "Your last reply was not read, and nothing in it was done. It was too long, or its tool call was not valid JSON. "
    "The same reply will fail again. Send a shorter one with one call. Write a long file in parts."
)
_ONLY_THOUGHT = (
    "Your last reply reached its limit while you were still thinking, so nothing in it was done. You had worked out this much:\n\n"
    "%s\n\nDo not work it out again. Act on it now: put the first part into the file with one call, at most about 150 lines, and "
    "the next parts after it. What is still open can be settled once the code is there."
)
_STILL_THINKING = "they reached the output limit while the model was still thinking"
# The start holds the design, the end the newest of the draft.
DRAFT_HEAD_CHARS, DRAFT_TAIL_CHARS = 20_000, 60_000
# Fewer characters of thought for each token of a reply mean that it held something else.
_THOUGHT_CHARS_PER_TOKEN = 2


class UnknownRoleError(Exception):
    """Raised by [build_agent_for_role] when `role` is not a ROLE_REGISTRY
    key — including the empty string and None, the shapes a malformed or
    absent envelope `Role` produces (D-11, T-57-06-02). Carries the
    offending role string so the caller's fail-closed termination path can
    report it verbatim."""

    def __init__(self, role: str | None) -> None:
        self.role = role
        super().__init__(f"unknown or absent Role: {role!r}")


class UnsupportedPlannerLevelError(Exception):
    """Raised by [build_agent_for_role] for role=="planner" at any level other
    than "stage". The controller dispatches planners only at level "stage"
    (internal/stage/planner_input.go); any other level has no emission
    contract, so it fails closed instead of building an agent."""

    def __init__(self, level: str) -> None:
        self.level = level
        super().__init__(f"planner dispatch requires level 'stage', got {level!r}")


class RepeatedToolError(Exception):
    """Raised out of the agent loop when one tool returned the same error
    REPEATED_TOOL_ERROR_LIMIT times in a row. Names the tool and the error so
    the fail-closed terminal reason says what the model kept hitting."""

    def __init__(self, tool: str, error: str, count: int) -> None:
        self.tool = tool
        self.error = error
        self.count = count
        super().__init__(
            f"tool {tool!r} returned the same error {count} times in a row: {error[:_REPEATED_TOOL_ERROR_TEXT_CHARS]}"
        )


class RepeatedCallError(Exception):
    """Raised out of the agent loop when the model went on repeating calls it
    already had the results of. Names the last one."""

    def __init__(self, call: dict[str, Any], rounds: int) -> None:
        super().__init__(
            f"repeated earlier calls for {rounds} rounds and learned nothing new, last {call['name']!r} with "
            f"{redact.string(json.dumps(call['args'], sort_keys=True))[:_REPEATED_TOOL_ERROR_TEXT_CHARS]}"
        )


class NoProgressError(Exception):
    """Raised out of the agent loop when an executor kept busy without changing
    its files."""

    def __init__(self, rounds: int) -> None:
        super().__init__(f"changed none of its declared files in its last {rounds} replies")


# What ends a loop between two rounds. No edit was cut off, so the worktree holds
# finished ones. A request that ran out of the worker's time did not reach it.
LOOP_ENDED = (GraphRecursionError, RepeatedToolError, RepeatedCallError, NoProgressError, DeadlineReached, SpendingLimitReached)


class UnreadReplyError(Exception):
    """Raised out of the agent loop when no reply of the model could be read,
    one after another. The model's own failure: the server error it may come
    from is quoted, never chained, so it does not count as the provider's."""

    def __init__(self, count: int, cause: str) -> None:
        super().__init__(f"{count} replies in a row could not be read: {cause[:_REPEATED_TOOL_ERROR_TEXT_CHARS]}")


def _stale_rounds(messages: Sequence) -> int:
    """The last rounds in a row whose every call and result the transcript
    already held. Durations in a result do not make it new."""
    rounds: list[set] = []
    calls: dict[str | None, str] = {}
    for message in messages:
        if isinstance(message, AIMessage) and message.tool_calls:
            calls = {c["id"]: json.dumps([c["name"], c["args"]], sort_keys=True) for c in message.tool_calls}
            rounds.append(set())
        elif isinstance(message, ToolMessage) and rounds:
            rounds[-1].add((calls.get(message.tool_call_id), _DURATION.sub("", str(message.content))))
    seen: set = set()
    stale = 0
    for made in rounds:
        stale = stale + 1 if made <= seen else 0
        seen |= made
    return stale


class _RepetitionGuard(AgentMiddleware):
    """Ends the loop before the next model request once the most recent
    REPEATED_TOOL_ERROR_LIMIT replies got nothing but one tool's identical error,
    and tells a model that repeats itself to do something else before it ends
    that loop too.

    A structured output the framework rejects comes back without an error
    status. An accepted one ends the loop, so any result under its name that
    precedes another model request is a rejection.

    A reply without a tool call also ends the loop. Only a role without tools
    gets here with one: the framework would ask it again, unchanged, until the
    recursion limit.

    It also ends the loop at the dispatch's last model round, which the graph's
    step limit allows to pass when a round runs no tools step, and before a
    request that the time left cannot serve. Shortly before either, and when an
    executor's files stop changing, it tells the model."""

    def __init__(self, structured_tool: str = "", role: str = "", after_round: Callable[[], int] | None = None) -> None:
        super().__init__()
        self.structured_tool, self.role, self.after_round = structured_tool, role, after_round

    @hook_config(can_jump_to=["end"])
    def before_model(self, state: Any, runtime: Any) -> dict[str, Any] | None:  # noqa: ARG002
        try:
            return self._before(state["messages"])
        except LOOP_ENDED as exc:
            exc.transcript = state["messages"]
            raise

    def _before(self, messages: Sequence) -> dict[str, Any] | None:
        if isinstance(messages[-1], AIMessage):
            return {"jump_to": "end"}
        # Before anything can end the loop, so that the round's work is kept.
        idle = self.after_round() if self.after_round and isinstance(messages[-1], ToolMessage) else 0
        if _rounds_used(messages) >= _model_rounds:
            raise GraphRecursionError(f"all {_model_rounds} model rounds are used")
        replies, results = 0, []
        for message in reversed(messages):
            if isinstance(message, ToolMessage):
                results.append(message)
            elif isinstance(message, AIMessage):
                replies += 1
                if replies == REPEATED_TOOL_ERROR_LIMIT:
                    break
            else:
                break
        if (
            replies == REPEATED_TOOL_ERROR_LIMIT
            and all(m.status == "error" or m.name == self.structured_tool for m in results)
            and len({(m.name, str(m.content)) for m in results}) == 1
        ):
            raise RepeatedToolError(results[0].name or "", str(results[0].content), replies)
        notes = [self._stale_reminder(messages), self._idle_reminder(idle), self._wrap_up(messages)]
        text = "\n\n".join(note for note in notes if note)
        return {"messages": [HumanMessage(text)]} if text else None

    @staticmethod
    def _stale_reminder(messages: Sequence) -> str:
        stale = _stale_rounds(messages) if isinstance(messages[-1], ToolMessage) else 0
        if not stale or stale % STALE_ROUNDS_PER_REMINDER:
            return ""
        if stale > STALE_ROUNDS_PER_REMINDER * MAX_STALE_REMINDERS:
            raise RepeatedCallError([m for m in messages if isinstance(m, AIMessage)][-1].tool_calls[-1], stale)
        return (
            f"Your last {stale} replies only made calls you had already made, and got the results you already had. "
            "Making them again will not change that. If a command fails without saying why, run the commands inside it one by one "
            "to see their output. Change something, try a different call, or give your final answer."
        )

    @staticmethod
    def _idle_reminder(idle: int) -> str:
        if idle >= 2 * IDLE_ROUNDS_PER_REMINDER:
            raise NoProgressError(idle)
        if idle != IDLE_ROUNDS_PER_REMINDER:
            return ""
        return (
            f"Your last {idle} replies changed none of the files that this Task may change. If your work is done, reply now "
            "without a tool call, with a short summary. If something is missing, make that change next."
        )

    def _wrap_up(self, messages: Sequence) -> str:
        if self.role not in _WRAP_UP:
            return ""
        budget = run_budget.current()
        if why := budget.too_late():
            raise DeadlineReached(why)
        notice = budget.notice(budget.check_spending(_model_rounds - _rounds_used(messages)), _model_rounds)
        return f"{notice} {_WRAP_UP[self.role]}" if notice else ""


class _RequestDeadline(AgentMiddleware):
    """Limits a request to the time its Job has left, tells the worker's own limit
    from a failure of the provider, and waits a little for a provider that is busy."""

    def wrap_model_call(self, request: Any, handler: Any) -> Any:
        waits = iter(REFUSED_REQUEST_WAITS)
        while True:
            budget = run_budget.current()
            limit = getattr(request.model, "request_timeout", None) or getattr(request.model, "default_request_timeout", None)
            timed = request
            if isinstance(limit, (int, float)) or budget.seconds:
                limit = limit if isinstance(limit, (int, float)) else REQUEST_TIMEOUT_SECONDS
                timed = request.override(model_settings={**request.model_settings, "timeout": request_timeout(limit)})
            limit = limit if isinstance(limit, (int, float)) else REQUEST_TIMEOUT_SECONDS
            timeout = timed.model_settings.get("timeout", limit)
            budget.asking(limit, timeout)
            failure = None
            try:
                response = handler(timed)
            except Exception as exc:  # noqa: BLE001 — raised again below, outside this block, where it is no longer the context
                failure = exc
            took = budget.answered(reply=failure is None)
            if failure is None:
                for message in getattr(response, "result", None) or []:
                    _add_usage_entry(budget.tokens, getattr(message, "usage_metadata", None))
                budget.count_tokens()
                return response
            # A provider that never answered in the whole run is not excused by the clock.
            if timeout < limit and took >= 0.9 * timeout and budget.replies and failures.timed_out(failure):
                raise DeadlineReached(
                    f"used {budget.elapsed():.0f} of its {budget.seconds} seconds (caps.wallClockSeconds). Its last request got the "
                    f"{timeout:.0f} seconds that were left, not the {limit:.0f} it is normally allowed, and had no answer by then")
            wait = next(waits, 0) if failures.refused_for_now(failure) else 0
            if wait:
                wait = min(max(wait, failures.retry_after(failure)), REFUSED_REQUEST_WAITS[-1])
            if not wait or wait >= budget.working():
                raise failure
            print(f"the provider is busy; asking again in {wait:.0f} s", file=sys.stderr, flush=True)
            budget.wait(wait)


def _refused_call(error: Exception) -> bool:
    """Whether a server error is about the tool call that the model wrote."""
    status = getattr(getattr(error, "response", None), "status_code", None)
    return type(status) is int and status >= 500 and _UNREAD_CALL.search(str(error)) is not None


def _at_output_limit(reply: AIMessage) -> bool:
    ended = reply.response_metadata
    return ended.get("finish_reason") == "length" or ended.get("stop_reason") == "max_tokens"


def _only_thought(reply: AIMessage) -> str:
    """The thoughts that filled a reply up to its limit, or nothing if it held more."""
    if not _at_output_limit(reply) or reply.tool_calls or reply.invalid_tool_calls:
        return ""
    draft = inference.thoughts().strip()
    if len(draft) < _THOUGHT_CHARS_PER_TOKEN * ((reply.usage_metadata or {}).get("output_tokens") or 1000):
        return ""
    if len(draft) <= DRAFT_HEAD_CHARS + DRAFT_TAIL_CHARS:
        return draft
    return f"{draft[:DRAFT_HEAD_CHARS]}\n[...]\n{draft[-DRAFT_TAIL_CHARS:]}"


def _setting_refused(error: Exception) -> bool:
    return getattr(getattr(error, "response", None), "status_code", None) in (400, 422)


def _answer_unread(reply: AIMessage) -> tuple[AIMessage, list[ToolMessage]]:
    """The reply with its unreadable calls made readable, and an error for each.
    A server rejects a broken call sent back to it, and a call without an answer."""
    unread = [{"type": "tool_call", "name": call["name"] or "unknown", "args": {}, "id": call["id"]}
              for call in reply.invalid_tool_calls]
    if not unread:
        return reply, []
    reply = reply.model_copy(update={"tool_calls": [*reply.tool_calls, *unread], "invalid_tool_calls": []})
    return reply, [ToolMessage(
        "This call was cut off, or its arguments are not valid JSON, so it was not read. Send it again. "
        "If it is long, send it as the only call of the reply, and write a long file in parts.",
        name=call["name"], tool_call_id=call["id"], status="error") for call in unread]


class _UnreadReplies(AgentMiddleware):
    """Tells a model that its reply was not read, so that it sends another one.

    A reply that reaches the output limit inside a tool call loses that call.
    The client reports it as invalid, or the server leaves it out and the reply
    looks like a final answer, or the server refuses the reply with an error.

    A reply without any call is sent back here only for a role without a
    structured output. The other roles are reminded of theirs.

    A reply that was all thinking comes back to any role with its own thoughts: they
    hold what the model worked out, and it would only begin again. For the one reply
    that follows it is asked not to think, where the server knows how."""

    def __init__(self, structured: bool) -> None:
        super().__init__()
        self.structured = structured

    def wrap_model_call(self, request: Any, handler: Any) -> Any:
        lost: list = []
        draft, quiet = "", {}
        reminders = min(MAX_OUTPUT_REMINDERS, _model_rounds - _rounds_used(request.messages) - 1)
        while True:
            refusal = ""
            try:
                response = handler(request.override(messages=[*request.messages, *lost], model_settings={**request.model_settings, **quiet}))
            except Exception as exc:  # noqa: BLE001 — any other error is raised again
                if quiet and _setting_refused(exc):
                    quiet = {}
                    continue
                if not _refused_call(exc):
                    raise
                # No usage: what the refused reply cost stays unknown.
                response, refusal = ModelResponse(result=[AIMessage(content="")]), str(exc)
            reply, *answers = response.result
            draft = "" if refusal else _only_thought(reply)
            quiet = {"reasoning_effort": "none"} if draft else {}
            readable, unread = bool(reply.tool_calls), []
            if readable or not self.structured:
                reply, unread = _answer_unread(reply)
            if readable or not refusal and not unread and not draft and (self.structured or not _at_output_limit(reply)):
                return dataclasses.replace(response, result=[*lost, reply, *answers, *unread])
            if reminders <= 0:
                break
            reminders -= 1
            if not unread:
                reply = reply if reply.text else reply.model_copy(update={"content": "(no text)"})
                unread = [HumanMessage(_ONLY_THOUGHT % draft if draft else _UNREAD_REPLY)]
            lost += [reply, *unread]
        raise UnreadReplyError(_rounds_used(lost) + 1, refusal or (_STILL_THINKING if draft else "a tool call was cut off or was not valid JSON"))


class _PlanCalls(AgentMiddleware):
    """Settles a planner's reply against its draft, in the order of its calls.

    The framework judges a final call before it runs the other tools of the
    same reply, and runs those at the same time. A final call sent beside
    children would complete a plan without them, and two submissions of one
    child would race. So the draft's own calls are applied here, and the final
    call then completes the plan they leave."""

    def __init__(self, draft: PlanDraft) -> None:
        super().__init__()
        self.draft = draft

    def wrap_model_call(self, request: Any, handler: Any) -> Any:
        response = handler(request)
        reply, *answers = response.result
        if not reply.tool_calls:
            return response
        applied = [self.draft.answer(call) for call in reply.tool_calls if call["name"] in self.draft.tools]
        reply, unread = _answer_unread(reply)
        applied += unread
        completed, reason = None, ""
        if response.structured_response is not None:
            try:
                if unread:
                    raise ValueError("another call of the same reply was not read")
                completed = self.draft.complete(response.structured_response, ask=_can_answer(request.messages))
            except ValueError as exc:
                reason = self.draft.reason(exc)
        if completed is None:
            # A refusal by the framework holds only its reason: it is worded
            # before the children of the reply are applied.
            answers = [answer.model_copy(update={"content": self.draft.refusal(reason or answer.text), "status": "error"})
                       for answer in answers]
        return dataclasses.replace(response, result=[reply, *answers, *applied], structured_response=completed)


class EmissionExhaustedError(Exception):
    """Raised by [run_agent], for role=="planner" ONLY, when the planner
    agent loop uses its last model round without ever producing a schema-valid
    StagePlannerEmission (plan 57-20 HARDENING c) — the deterministic
    reclassification of the 57-15 recursion crash into a fail-closed
    emission miss. `__main__.py`'s planner branch catches this and routes
    it through `_fail_emission_miss` (terminalReason="invalid_output")
    instead of the generic "agent-error" path. Every other role's
    GraphRecursionError keeps its type — this is not a general
    recursion-limit handler."""


class ReduceDecision(pydantic.BaseModel):
    """The structured-output document a `reduce`-role dispatch returns
    (Phase 63 plan 08, MIG-06's removal prerequisite) — the LangGraph
    successor to the CLI reduce judge's file-based reduce.json contract
    (task_reduce.tmpl, Phase 56 D-04). The reduce role carries ZERO tools
    (Phase 56 D-06: refs, never blobs), so it cannot write a file the way
    the CLI judge does; winner and rationale return through this
    ToolStrategy-synthesized structured response instead — the same
    mechanism verdict.GateDecision already proves for the read-only
    verifier role.

    Confirmed (this plan's own required grep, recorded in the SUMMARY) that
    no Go consumer reads a reduce dispatch's EnvelopeOut.Verdict — only
    EnvelopeOut.Reduce.Winner, via task_controller.go's
    handleTidepoolJudgeCompletion — so swapping this role's
    response_format model off GateDecision is not a breaking wire change.
    """

    winner: str = ""
    rationale: str = ""


def validate_reduce_winner(result_text: str, sibling_names: list[str]) -> str:
    """Validate a `reduce`-role dispatch's structured winner selection
    against the declared sibling names, fail-closed (Phase 63 plan 08) —
    mirrors the controller's own fail-closed membership check
    (task_controller.go's handleTidepoolJudgeCompletion, D-08/D-09):
    returns the winner ONLY on an EXACT, verbatim match against one of
    `sibling_names` — no case-folding, no whitespace-trimming, no
    near-match normalization.

    Returns "" (never a guessed default) when `result_text` is not a
    parseable ReduceDecision document (including the prose fallback
    `run_agent` returns when the model never called the synthesized
    structured-output tool — RESEARCH.md Pitfall 1), when the parsed
    winner is empty, or when the parsed winner is not a member of
    `sibling_names`. An empty return here is NOT a dispatch-level failure
    — `__main__.py`'s reduce branch still exits 0; the controller's own
    fail-closed membership check is what fails the whole reduce group on
    an empty/invalid winner (Phase 56 D-08/D-09), never this function.
    """
    try:
        parsed = ReduceDecision.model_validate_json(result_text)
    except (pydantic.ValidationError, ValueError, TypeError):
        return ""
    if parsed.winner and parsed.winner in sibling_names:
        return parsed.winner
    return ""


# ROLE_REGISTRY resolves an envelope `Role` to the (tools, response_format)
# pair a dispatch of that role receives — D-11's fail-closed authority: a
# role not present here gets NO tools, never a default/union superset.
ROLE_REGISTRY: dict[str, tuple[list, Any]] = {
    # The original read-only behavior, byte-preserved.
    "verifier": ([git_read, run_gate_command], ToolStrategy(GateDecision)),
    # The Stage planner reads the repository and returns one structured
    # Stage proposal; it never changes the repository, so it gets no write,
    # edit or command tool. The tools that send the proposal child by child
    # belong to one dispatch's draft: [build_agent_for_role] adds them, and
    # narrows the structured output to the final call. Planners dispatch only
    # at level "stage" (internal/stage/planner_input.go);
    # [build_agent_for_role] refuses any other level.
    "planner": ([git_read, read_file], ToolStrategy(StagePlannerEmission)),
    # Zero tools, intentionally. Phase 56 D-06: "the reducer receives refs,
    # never blobs" — a reduce dispatch judges from declared prompt text
    # alone. RESEARCH.md Open Question 1 resolves to START zero-tool;
    # extending to a bounded `children/*.json` read is a later decision.
    # Full git_read/worktree access would reopen the boundary Phase 56
    # deliberately drew around the reducer. Phase 63 plan 08: response_format
    # is now ReduceDecision (winner + rationale), not GateDecision — the
    # winner returns as structured output because this role has no write
    # tool to satisfy task_reduce.tmpl's CLI-only reduce.json file
    # contract; that channel dies with the CLI (MIG-06). The zero-tool
    # list itself is UNCHANGED.
    "reduce": ([], ToolStrategy(ReduceDecision)),
    # Zero tools: it must not see the work, only what was observed of it.
    COMPARE: ([], ToolStrategy(Comparison)),
    # Phase 60 MIG-05/D-13: the task executor — the authoring tool set
    # (git_read, read_file, write_file, edit_file, run_gate_command) PLUS the
    # bounded command-execution tool (run_command),
    # which the executor needs to run its own build/test/lint commands.
    # response_format is None (prose-only): the model's text plays a
    # smaller correctness role here since the deterministic commit
    # (__main__.py's executor branch) is the real product of record, not a
    # structured emission the model must validate against — verified against
    # the pinned langchain==1.3.14: create_agent accepts response_format=None
    # and simply skips synthesizing a structured-output tool.
    "executor": (
        [git_read, read_file, write_file, edit_file, run_gate_command, run_command],
        None,
    ),
}


def _registered_format(role: str, level: str) -> Any:
    """The structured output of a registered role, or None for prose."""
    if role == "verifier" and level == "stage":
        from verifier.stage_outcome_check import StageOutcomeDecision
        return ToolStrategy(StageOutcomeDecision)
    return ROLE_REGISTRY[role][1]


def _after_records(response_format: ToolStrategy, checklist: Checklist) -> ToolStrategy:
    """The final call of a check, refused until every requirement has its records."""
    schema, answer = response_format.schema, response_format.handle_errors

    def recorded(decision: Any) -> Any:
        if problem := checklist.missing():
            raise ValueError(problem)
        return decision

    def refused(error: Exception) -> str:
        if problem := checklist.missing():
            return f"Error: {problem}"
        return answer(error) if callable(answer) else f"Error: {error}\n Please fix your mistakes."

    bound = pydantic.create_model(schema.__name__, __base__=schema, __doc__=schema.__doc__,
                                  __validators__={"recorded": pydantic.model_validator(mode="after")(recorded)})
    return ToolStrategy(bound, handle_errors=refused)


def _for_short_answers(model: Any) -> Any:
    limit = getattr(model, "max_tokens", None)
    if type(limit) is not int or limit <= MAX_COMPARISON_TOKENS or not isinstance(model, pydantic.BaseModel):
        return model
    return model.model_copy(update={"max_tokens": MAX_COMPARISON_TOKENS})


def _is_document(schema: type[pydantic.BaseModel], message: Any) -> bool:
    """Whether a reply without the tool call still holds the whole result."""
    try:
        schema.model_validate_json(message.text)
    except pydantic.ValidationError:
        return False
    return True


def _with_reminder(messages: list, reminder: str) -> list:
    """The transcript with its last reply reduced to text, since a server
    rejects a broken tool call sent back to it, and the reminder."""
    last = messages[-1]
    said = AIMessage(content=last.text or "(no text)", usage_metadata=last.usage_metadata)
    return [*messages[:-1], said, HumanMessage(reminder)]


def _missing_output(schema: type[pydantic.BaseModel], result: dict[str, Any] | None, draft: PlanDraft | None) -> str:
    """The reminder for a run that ended without its structured output."""
    if result and ("structured_response" in result or _is_document(schema, result["messages"][-1])):
        return ""
    if draft is not None:
        return draft.reminder()
    return (
        f"That reply contained no complete {schema.__name__} call, so nothing was recorded. "
        f"Return your result now by calling {schema.__name__}. Keep it short enough to finish in one reply."
    )


def build_agent_for_role(
    model: BaseChatModel, role: str | None, *, system_prompt: str | None = None, mcp_tools=None, level: str = "",
    response_format: Any = None, draft: PlanDraft | None = None, after_round: Callable[[], int] | None = None,
    checklist: Checklist | None = None,
) -> Any:
    """Build the LangGraph agent for `role`, resolving its tool set and
    response_format from ROLE_REGISTRY exactly once (D-11).

    A check records what it observes in `checklist`: the agent gets its tools, and the
    final call is refused until every requirement has its records.

    A planner sends its proposal through `draft`, the caller's or a new one:
    the agent gets the draft's tools and only the final call as its structured
    output, and its structured response is the whole validated proposal.

    Raises UnknownRoleError for any role that is not a registry key —
    including "" and None, which cover a malformed or absent envelope Role.
    Fail closed means NO TOOLS, never a superset: there is no
    default-to-verifier fallback and no tool-list union.

    Raises UnsupportedPlannerLevelError for a planner at any level other
    than "stage": the Stage proposal is the only planner contract.
    """
    if role not in ROLE_REGISTRY:
        raise UnknownRoleError(role)
    if role == "planner" and level != "stage":
        raise UnsupportedPlannerLevelError(level)
    tools, registered_format = ROLE_REGISTRY[role][0], _registered_format(role, level)
    if response_format is None:
        response_format = registered_format
    elif role == COMPARE and response_format.schema in (Comparison, Claim, Objection, Parties, Stated):
        pass  # its questions, each with its own form of answer
    elif not (level == "stage" and role in ("planner", "verifier") and isinstance(response_format, ToolStrategy)
              and isinstance(response_format.schema, type) and issubclass(response_format.schema, registered_format.schema)):
        # A dispatch may only narrow its own schema: a Stage outcome check to
        # its exact criteria, a planner to the evidence it really has.
        raise ValueError("response format override must narrow the Stage role's own schema")
    if checklist is not None:
        if role != "verifier":
            raise ValueError("only a check records observations")
        tools = [checklist.reading(tool) if tool is git_read else tool for tool in tools]
        tools, response_format = [*tools, *checklist.tools()], _after_records(response_format, checklist)
    if role == COMPARE:
        model = _for_short_answers(model)
    middleware = [_RepetitionGuard(response_format.schema.__name__ if response_format else "", role, after_round),
                  _UnreadReplies(response_format is not None), _RequestDeadline()]
    if role == "planner":
        draft = draft or PlanDraft(response_format.schema)
        tools = [*tools, *draft.tools.values()]
        response_format = ToolStrategy(FinalCall, handle_errors=draft.reason)
        middleware.append(_PlanCalls(draft))
    # An executor Job carries TIDE_GATE_COMMAND only when a gate is declared;
    # without one run_gate_command can only refuse, so it is not offered.
    if role == "executor" and not os.environ.get(GATE_COMMAND_ENV, ""):
        tools = [t for t in tools if t is not run_gate_command]
    if mcp_tools:
        if role in ("reduce", COMPARE) or {t.name for t in tools} & {t.name for t in mcp_tools}:
            raise ValueError("mcp role or tool name collision")
        tools = [*tools, *mcp_tools]
    return create_agent(
        model,
        tools=tools,
        system_prompt=system_prompt,
        middleware=middleware,
        response_format=response_format,
    )


def build_agent(model: BaseChatModel, *, system_prompt: str | None = None) -> Any:
    """Retained for compatibility: a thin `build_agent_for_role(model,
    "verifier", ...)` wrapper. New callers should prefer
    `build_agent_for_role` directly so the role that selected the tool set
    is explicit at the call site."""
    return build_agent_for_role(model, "verifier", system_prompt=system_prompt)


def _safe_int(value: Any) -> int:
    """Coerce `value` to a non-negative-by-construction int, contributing 0
    for anything that is not a plain int (including bool, which is a Python
    int subclass but never a valid token count here) AND for a negative int
    (an anomalous provider report must never subtract from aggregated
    usage, which would ride the sink into a negative estimatedCostCents
    the manager's budget accumulator deducts from recorded spend) — never
    raises."""
    if isinstance(value, int) and not isinstance(value, bool) and value >= 0:
        return value
    return 0


def add_usage(total: dict[str, Any], part: dict[str, Any]) -> None:
    """Add what one more `run_agent` call of the same dispatch used."""
    if not part:
        return
    known = total.get("usage_complete", True) is True and part.get("usage_complete") is True
    for key in ("input_tokens", "output_tokens", "cache_read_tokens", "cache_creation_tokens", "iterations"):
        total[key] = _safe_int(total.get(key)) + _safe_int(part.get(key))
    total["usage_complete"] = known


def _add_usage_entry(totals: dict[str, int], entry: Any) -> None:
    """Fold one UsageMetadata-shaped mapping into `totals` in place. Total:
    a non-dict entry, a missing key, a missing/non-dict `input_token_details`,
    or an unexpected value type contributes 0 for that piece rather than
    raising (T-64-17) — this runs inside the path that must still write a
    terminal envelope even when the agent loop itself failed."""
    if not isinstance(entry, dict):
        return
    totals["input_tokens"] += _safe_int(entry.get("input_tokens"))
    totals["output_tokens"] += _safe_int(entry.get("output_tokens"))
    details = entry.get("input_token_details")
    if isinstance(details, dict):
        # Anthropic populates both cache_read and cache_creation; OpenAI
        # populates cache_read only (it publishes no cache-write fee), so
        # cache_creation_tokens stays 0 for OpenAI dispatches by
        # construction here, never by vendor branching.
        totals["cache_read_tokens"] += _safe_int(details.get("cache_read"))
        totals["cache_creation_tokens"] += _safe_int(details.get("cache_creation"))


def _aggregate_usage(usage_metadata_by_model: Any, result: Any, replies_received: int = 0) -> dict[str, int]:
    """Total, provider-agnostic summation over every LLM invocation of one
    `run_agent` call (DEC-2b) — the flattened raw-usage contract
    `{input_tokens, output_tokens, cache_read_tokens, cache_creation_tokens,
    iterations}` plan 64-04's pricing consumer expects.

    Prefers `get_usage_metadata_callback()`'s capture (`cb.usage_metadata`,
    a dict keyed by model name): summed over `.values()` rather than a
    hardcoded model name, since this image builds exactly one model per pod
    (normally exactly one entry). Falls back to summing `usage_metadata`
    across the `AIMessage` entries of `result["messages"]` ONLY when the
    callback captured nothing (an empty dict — e.g. a fake/test model that
    never routes through LangChain's real callback-manager plumbing) —
    never takes only the LAST message, which would under-count every
    multi-round dispatch.

    `iterations` (DEC-3) is the count of `AIMessage` instances in
    `result["messages"]`, or `replies_received` when `result` is None because
    the invoke raised and left no transcript.

    Never raises: every lookup is defensively typed so a missing key, a
    None mapping, or an unexpected shape contributes 0 rather than crashing
    the terminal-envelope write path (T-64-17)."""
    totals = {
        "input_tokens": 0,
        "output_tokens": 0,
        "cache_read_tokens": 0,
        "cache_creation_tokens": 0,
    }
    if isinstance(usage_metadata_by_model, dict) and usage_metadata_by_model:
        for entry in usage_metadata_by_model.values():
            _add_usage_entry(totals, entry)
    elif isinstance(result, dict):
        for message in result.get("messages") or []:
            _add_usage_entry(totals, getattr(message, "usage_metadata", None))

    iterations = replies_received
    if isinstance(result, dict):
        messages = result.get("messages")
        if isinstance(messages, list):
            iterations = sum(1 for message in messages if isinstance(message, AIMessage))

    # Missing metadata on any model reply means monetary settlement remains
    # unknown even if earlier calls reported tokens. An exception has no
    # complete result transcript and is conservatively unsettled as well.
    replies = [m for m in (result.get("messages") or []) if isinstance(m, AIMessage)] if isinstance(result, dict) else []
    complete = bool(replies) and all(
        isinstance(m.usage_metadata, dict) and all(type(m.usage_metadata.get(k)) is int and m.usage_metadata[k] >= 0 for k in ("input_tokens", "output_tokens"))
        for m in replies
    )
    return {**totals, "iterations": iterations, "usage_complete": complete}


class _ModelProgress(BaseCallbackHandler):
    """Publish only request boundaries and the registered role to the Pod log,
    and count the replies."""

    def __init__(self, role: str) -> None:
        self.role = role if role in ROLE_REGISTRY else "agent"
        self.replies = 0

    def on_chat_model_start(self, serialized: Any, messages: Any, **kwargs: Any) -> None:
        print(f"started {self.role} model request", file=sys.stderr, flush=True)

    def on_llm_end(self, response: Any, **kwargs: Any) -> None:
        self.replies += 1
        print(f"received {self.role} model response", file=sys.stderr, flush=True)

    def on_llm_error(self, error: BaseException, **kwargs: Any) -> None:
        print(f"{self.role} model request failed", file=sys.stderr, flush=True)


def run_agent(
    model: BaseChatModel,
    prompt: str,
    role: str = "verifier",
    level: str = "",
    *,
    system_prompt: str | None = None,
    usage_sink: dict[str, Any] | None = None,
    mcp_grant: dict[str, Any] | None = None,
    mcp_receipts: list | None = None,
    response_format: Any = None,
    finish_problem: Callable[[], str] | None = None,
    after_round: Callable[[], int] | None = None,
    checklist: Checklist | None = None,
) -> str:
    """Invoke the agent for `role` and return its structured output as JSON,
    falling back to the final message's text.

    The happy path serializes `structured_response` (the ToolStrategy-
    validated instance of the role's response model — GateDecision for
    verifier, ReduceDecision for reduce, StagePlannerEmission for planner) with
    by_alias=True — byte-compatible with what each consumer parses. A run
    that ends without calling the synthesized structured-output tool leaves
    structured_response unset (verified at the pinned langchain==1.3.14: no
    retry, no raise). Unless its text is that document, it is asked again
    MAX_OUTPUT_REMINDERS times; after that the prose fallback is what a fail-closed caller (verdict.classify_verdict
    today; stage_emission.parse_emission for the planner) then classifies as unsuccessful
    — never a silent success. A planner sends its proposal child by child into
    a draft that lives as long as this call, reminders included; the
    StagePlannerEmission returned is the one the draft assembled and validated
    whole. The executor role's response_format is None
    (D-13, prose-only — see ROLE_REGISTRY), so it always takes the prose
    fallback path; __main__.py's executor branch never reads
    structured_response.

    finish_problem says what is wrong with the work of a role that has no
    structured output, once that role replies that it is done. The reply goes
    back with the problem, so the model can still fix it: MAX_OUTPUT_REMINDERS
    times with the same problem, and MAX_FINISH_REMINDERS times in all.

    checklist is the record of an independent check. Its contract is the system prompt,
    `prompt` and the first requirement go in as the user's messages.

    after_round runs after the tools of each round, before the next request. It
    returns how many rounds in a row left the role's files as they were.

    Passes `recursion_limit` in the config EXPLICITLY at invoke time — never
    rely on create_agent's framework default.

    The planner role splits the HOW from the WHAT (plan 57-20 ROOT fix):
    its system_prompt is the compiled-in Stage emission contract
    (`stage_emission.SYSTEM_PROMPT`), while the raw `prompt` (the immutable
    planning input) goes in as the user-turn message content, unchanged.
    `level` reaches [build_agent_for_role], which refuses a planner at any
    level other than "stage". The executor role (Phase 60 MIG-05) splits
    the same way using the compiled-in `render_executor_system_prompt()`
    (one contract, no level branching).

    The reduce role (Phase 63 plan 08) splits the same way, but this
    function has no access to the envelope's sibling table, so it cannot
    render the reduce prompt itself the way it renders the planner/executor
    ones. The CALLER (verifier.__main__, which does hold the envelope)
    renders it via `reduce_prompt.render_reduce_system_prompt` and threads
    the result in through the keyword-only `system_prompt` parameter; when
    role=="reduce" and a `system_prompt` is supplied, it is used verbatim.
    A reduce call made WITHOUT a `system_prompt` — or any other role —
    falls through to the unchanged `system_prompt=prompt` default (D-A4) —
    no emission or reduce contract leaks to verifier/planner/executor.

    usage_sink (D-1, plan 64-05): an optional keyword-only dict this
    function populates IN PLACE with the flattened raw-usage contract
    `{input_tokens, output_tokens, cache_read_tokens, cache_creation_tokens,
    iterations}` — never returned, so the return type/contract stays `-> str`
    unchanged (DEC-2: changing the return type to a tuple would break
    `main()`'s injected `run_agent_fn: Callable[..., str]` seam and roughly
    ten test doubles across four test files for no contract gain). Summed
    across EVERY LLM invocation of this call via
    `get_usage_metadata_callback()` (DEC-2b) — never sampled from only the
    last message, which would under-count any multi-round tool-calling
    dispatch. Populated via try/finally around the invoke, so a
    GraphRecursionError (a recursion-exhausted planner still burned tokens)
    still leaves the sink fully populated before re-raising — never
    partially written, never a KeyError for a downstream reader. `iterations`
    (DEC-3) counts LLM invocations, i.e. the number of `AIMessage` instances
    in the returned message list, or the replies received when the run raised — matching what "iterations" meant for the
    removed CLI runtime (one stream turn per iteration); it is informational
    only, no cap or gate reads it. When `usage_sink` is None (the default),
    this function behaves exactly as before D-1.
    """
    if role == "planner":
        resolved_system_prompt = STAGE_PLANNER_SYSTEM_PROMPT
    elif role == "executor":
        resolved_system_prompt = render_executor_system_prompt()
    elif role in ("reduce", COMPARE) and system_prompt is not None:
        resolved_system_prompt = system_prompt
    elif checklist is not None:
        resolved_system_prompt = CHECKER
    else:
        resolved_system_prompt = prompt
    connection = nullcontext(None)
    if mcp_grant is not None:
        # The MCP SDK costs seconds of CPU to import; only granted dispatches load it.
        from verifier.mcp_client import dispatch_tools, validate_grant
        connection = dispatch_tools(validate_grant(mcp_grant, role),
                                    mcp_receipts if mcp_receipts is not None else [])
    with connection as remote_tools:
        role_tools = list(remote_tools or [])
        if role == "executor":
            from verifier.memory_client import memory_tools
            role_tools.extend(memory_tools())
        kwargs = {"mcp_tools": role_tools} if role_tools else {}
        if role == "planner" or (role == "verifier" and level == "stage"):
            kwargs["level"] = level
        if response_format is not None:
            kwargs["response_format"] = response_format
        if after_round is not None:
            kwargs["after_round"] = after_round
        if checklist is not None:
            kwargs["checklist"] = checklist
        draft = None
        if role == "planner":
            draft = kwargs["draft"] = PlanDraft((response_format or _registered_format(role, level)).schema)
        compiled = build_agent_for_role(model, role, system_prompt=resolved_system_prompt, **kwargs)
        response_format = response_format or _registered_format(role, level)
        config: dict[str, Any] = {}
        if role == "executor":
            # The framework runs the calls of one reply at the same time. Two
            # edits of a file would each read it before the other has written
            # it, and one would be lost although both report success. With one
            # worker the calls run in their order, so a command sees the edits
            # that were sent before it.
            config["max_concurrency"] = 1
        messages: list = [{"role": "user", "content": prompt}]
        if checklist is not None:
            # A message of its own: the subject may end in a document that somebody parses.
            messages.append({"role": "user", "content": checklist.opening()})
        reminders = MAX_OUTPUT_REMINDERS
        problems: list[str] = []
        result: dict[str, Any] | None = None
        progress = _ModelProgress(role)
        with get_usage_metadata_callback() as usage_callback:
            try:
                try:
                    while True:
                        result = compiled.invoke(
                            {"messages": messages},
                            config={**config, "recursion_limit": recursion_limit(messages), "callbacks": [progress]},
                        )
                        if "structured_response" not in result:
                            last = result["messages"][-1]
                            if isinstance(last, ToolMessage):
                                # The framework stops after a refused structured output
                                # once the other tools of that reply have run.
                                messages, result = result["messages"], None
                                continue
                            ask = bool(reminders) and _can_answer(result["messages"])
                            if draft is not None and (completed := draft.complete_text(last.text, ask=ask)):
                                result["structured_response"] = completed
                        if not reminders or _rounds_used(result["messages"]) >= _model_rounds:
                            break
                        reminder = ""
                        if response_format:
                            reminder = _missing_output(response_format.schema, result, draft)
                            reminders -= 1
                        elif finish_problem and len(problems) < MAX_FINISH_REMINDERS:
                            reminder = finish_problem()
                            problems.append(reminder)
                            if problems[-MAX_OUTPUT_REMINDERS - 1:] == [reminder] * (MAX_OUTPUT_REMINDERS + 1):
                                break  # The model knows it and cannot or will not solve it.
                        if not reminder:
                            break
                        messages = _with_reminder(result["messages"], reminder)
                        # A failure from here on has no complete transcript.
                        result = None
                except LOOP_ENDED as exc:
                    if transcript := getattr(exc, "transcript", None):
                        result = {"messages": transcript}
                    if not isinstance(exc, GraphRecursionError):
                        raise
                    exhausted = f"used all {_model_rounds} model rounds (caps.iterations) without finishing"
                    if role == "planner":
                        # HARDENING (c): a schema-blind/non-converging planner
                        # loop must fail CLOSED as a structured emission miss,
                        # never crash as an opaque agent-error — see
                        # EmissionExhaustedError. An executor's recursion
                        # exhaustion is a DIFFERENT failure shape (no
                        # emission contract to miss) and keeps its type.
                        raise EmissionExhaustedError(exhausted) from exc
                    raise GraphRecursionError(exhausted) from exc
            except (Exception, run_budget.Interrupt):
                if draft is None or draft.asked is None:
                    raise
            finally:
                if usage_sink is not None:
                    usage_sink.update(_aggregate_usage(usage_callback.usage_metadata, result, progress.replies))
    if draft is not None and draft.asked is not None and _missing_output(response_format.schema, result, draft):
        # The plan was complete and valid before its planner was asked about it.
        result = {"structured_response": draft.asked}
    if response_format is not None:
        expected_type = response_format.schema
        structured = result.get("structured_response")
        if isinstance(structured, expected_type):
            return structured.model_dump_json(by_alias=True, exclude_none=(role == "planner"))
    return str(result["messages"][-1].text)
