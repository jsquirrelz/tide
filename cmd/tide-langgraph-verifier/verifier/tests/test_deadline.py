"""An executor that runs out of time: what it does with its last minutes, what it
says happened, and what becomes of the work. The clock is simulated."""

from __future__ import annotations

import json
import os
import signal
import subprocess
import time
from pathlib import Path

from types import SimpleNamespace

import httpx
import openai
import pytest
from langchain_core.messages import AIMessage

from verifier import __main__ as entrypoint
from verifier import agent, checkpoint, commit, failures, run_budget, tools
from verifier.tests.conftest import EXECUTION_REPORT_GOLDEN_FIXTURE
from verifier.tests.test_agent import FakeToolCallingModel
from verifier.tests.test_executor_dispatch import _committed_tree, _executor_envelope, _tool

ATTEMPT = "tide-stage-task-" + "a" * 40
WALL_SECONDS = 1200

# Seconds per reply and per command of a run that was cut off in the field, in
# round figures: a few long replies at first, then many short ones, and test runs
# of half a minute at the end.
INCIDENT_REPLIES = [13, 24, 7, 245, 7, 7, 49, 30, 22, 20, 18, 122, 16, 15, 14, 14, 28, 26, 12, 40, 49, 12, 54] + [2.4] * 56 + [20] * 40
INCIDENT_COMMANDS = {4: 38, 26: 16, 27: 12, 71: 21, 73: 23, 74: 28, 75: 27, 77: 18, 79: 28}


class Clock:
    def __init__(self) -> None:
        self.now = 1000.0

    def __call__(self) -> float:
        return self.now


class Provider(FakeToolCallingModel):
    """Answers after the scripted seconds, or raises the SDK's timeout once the
    request has used the time that the worker gave it."""

    clock: object
    seconds: object
    request_timeout: float = 600
    timeouts: list = []
    seen: list = []

    def bind_tools(self, tools, *, tool_choice=None, **kwargs):  # noqa: ARG002
        return self.bind(**kwargs)

    def _generate(self, messages, *args, timeout=None, **kwargs):
        self.timeouts.append(timeout)
        self.seen.append(messages)
        took = next(self.seconds)
        limit = self.request_timeout if timeout is None else timeout
        if took > limit:
            self.clock.now += limit
            raise openai.APITimeoutError(request=httpx.Request("POST", "https://provider.invalid")) from httpx.ReadTimeout("read timed out")
        self.clock.now += took
        return super()._generate(messages, *args, **kwargs)


@pytest.fixture
def clock(monkeypatch) -> Clock:
    simulated = Clock()
    monkeypatch.setattr(run_budget, "now", simulated)
    monkeypatch.setattr(run_budget, "pause", lambda seconds: setattr(simulated, "now", simulated.now + seconds))
    return simulated


def _dispatch(tmp_path: Path, envelope_in_dict, model, **overrides) -> tuple[int, dict]:
    overrides.setdefault("caps", {"wallClockSeconds": WALL_SECONDS, "iterations": 100})
    body = _executor_envelope(envelope_in_dict, attemptID=ATTEMPT, **overrides)
    body["loopRunID"] = body["taskUID"]
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(body))
    code = entrypoint.main(in_path=str(in_path), termination_message_path=str(tmp_path / "termination-log"), build_model=lambda env: model)
    return code, json.loads((tmp_path / "out.json").read_text())


def _incident(clock: Clock) -> tuple[list[AIMessage], Provider]:
    """79 replies: the file, then checks and small corrections of it."""
    replies = [_tool("write_file", path="EXECUTOR_WROTE_THIS.txt", content=f"version {n}\n") if n in (0, 30, 60) else _tool("run_command", command=f"check {n}")
               for n in range(len(INCIDENT_REPLIES))]
    for reply in replies:
        reply.usage_metadata = {"input_tokens": 1000, "output_tokens": 10, "total_tokens": 1010}
    return replies, Provider(messages=iter(replies), clock=clock, seconds=iter(INCIDENT_REPLIES), timeouts=[], seen=[])


FILE = "EXECUTOR_WROTE_THIS.txt"
DONE = AIMessage(content="Finished.")


def _git(worktree: Path, *args: str) -> str:
    return subprocess.run(["git", "-C", str(worktree), *args], capture_output=True, text=True, check=True).stdout.strip()


def _saved(worktree: Path, task_uid: str) -> str:
    """The commit of the attempt's checkpoint, or nothing."""
    done = subprocess.run(["git", "-C", str(worktree), "rev-parse", "--verify", "-q", checkpoint.reference(task_uid, ATTEMPT)], capture_output=True, text=True, check=False)
    return done.stdout.strip()


def _write(content: str = "done\n", path: str = FILE) -> AIMessage:
    return _tool("write_file", path=path, content=content)


def _provider(clock: Clock, replies, seconds, **fields) -> Provider:
    for reply in replies:
        reply.usage_metadata = {"input_tokens": 10, "output_tokens": 1, "total_tokens": 11}
    return Provider(messages=iter(replies), clock=clock, seconds=iter(seconds), timeouts=[], seen=[], **fields)


def _heard(provider: Provider) -> list[str]:
    return [m.text for m in provider.seen[-1] if m.type == "human"][1:]


def test_a_healthy_provider_is_not_blamed_for_the_workers_own_deadline(tmp_path, monkeypatch, fixture_worktree, envelope_in_dict, clock) -> None:
    """Incident 2026-12-27: an executor worked for 20 minutes and 79 replies. Its
    last request got the one second that was left. The timeout was reported as a
    provider failure, which allows no further attempt, and finished work was lost."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    _, provider = _incident(clock)

    def command(argv, **kwargs):
        clock.now += min(INCIDENT_COMMANDS.get(len(provider.seen), 0.1), kwargs["timeout"])
        return subprocess.CompletedProcess(argv, 0, "ok", "")

    monkeypatch.setattr(tools.command_capture, "run", command)
    code, out = _dispatch(tmp_path, envelope_in_dict, provider)

    # The independent check decides about the work, whether it is complete or not.
    assert code == 0 and out["terminalReason"] == "completed", out
    assert out["result"].startswith("Stopped before it finished: used 1") and FILE in _committed_tree(fixture_worktree)
    report = out["execution"]
    assert report["endedBy"] == "wall-clock" and report["wallClockSeconds"] == WALL_SECONDS and report["finishSeconds"] == 60
    # It stopped with the time to finish untouched, and no request got a hopeless rest.
    assert clock.now - 1000 <= WALL_SECONDS - 60 and min(provider.timeouts) >= run_budget.MIN_REQUEST_SECONDS
    assert 60 < report["rounds"] == len(provider.seen) < 80
    assert report["modelSeconds"] + report["toolSeconds"] == pytest.approx(report["elapsedSeconds"], abs=0.2)
    assert not out["usage"].get("costUnknown")
    # The model was told in time, once and then once more.
    assert [text.startswith("This is close to your last reply.") for text in _heard(provider)] == [False, True]
    assert "say what you changed and what is still missing" in _heard(provider)[0]


@pytest.mark.parametrize("scenario", ["edits", "no edits", "undeclared file too"])
def test_a_request_cut_off_by_the_workers_limit(tmp_path, monkeypatch, fixture_worktree, envelope_in_dict, clock, scenario) -> None:
    """The reply of a slow model does not come within the time that is left."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    base = _git(fixture_worktree, "rev-parse", "HEAD")
    first = {"edits": _write(), "no edits": _tool("git_read", git_args="status"), "undeclared file too": _write()}[scenario]
    replies = [first, _write("stray\n", "stray.txt") if scenario.startswith("undeclared") else _tool("git_read", git_args="log"), DONE]
    code, out = _dispatch(tmp_path, envelope_in_dict, _provider(clock, replies, [300, 300, 5000]))
    report, saved = out["execution"], _saved(fixture_worktree, out["taskUID"])

    assert report["endedBy"] == "wall-clock" and report["rounds"] == 2 and report["startCommit"] == base
    assert report["lastRequest"] == {"remainingSeconds": 600.0, "limitSeconds": 600, "timeoutSeconds": 540.0, "seconds": 540.0}
    if scenario == "edits":
        assert code == 0 and "got the 540 seconds that were left, not the 600" in out["result"]
        assert _git(fixture_worktree, "show", "HEAD:" + FILE) == "done"
        return
    assert code == 1 and out["terminalReason"] == "cap_exceeded" and out["reason"].startswith("wall-clock-exhausted: used 1140 of its 1200 seconds")
    assert _git(fixture_worktree, "rev-parse", "HEAD") == base
    if scenario == "no edits":
        assert not saved and "checkpoint" not in report and "checkpointProblem" not in report
        return
    # What the Task may change is kept. The other file is not, and is named.
    assert report["checkpoint"] == {"commit": saved, "savedAtSeconds": report["checkpoint"]["savedAtSeconds"], "files": 1, "bytes": 5, "saves": 1}
    assert _git(fixture_worktree, "diff", "--name-only", base, saved) == FILE
    assert {"path": "stray.txt", "status": "A"} in out["runEvidence"]["changedFiles"]


@pytest.mark.parametrize("scenario", ["plenty of time", "never answered"])
def test_a_provider_that_times_out_is_still_blamed(tmp_path, monkeypatch, fixture_worktree, envelope_in_dict, clock, scenario) -> None:
    """The provider had its full time, or gave no sign of life in the whole run."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    late = scenario == "never answered"
    provider = _provider(clock, [_write(), DONE], [5000] if late else [10, 5000], request_timeout=3000 if late else 600)
    code, out = _dispatch(tmp_path, envelope_in_dict, provider)

    assert code == 1 and out["reason"].startswith("provider-failure: agent-error: ") and out["terminalReason"] == "tool_failure"
    assert out["execution"]["endedBy"] == "provider-timeout" and "git" not in out
    # Nothing repairs it by itself. The work is there for whoever decides.
    saved = _saved(fixture_worktree, out["taskUID"])
    assert out["execution"].get("checkpoint", {}).get("commit", "") == saved and bool(saved) != late


class _Refusal(Exception):
    def __init__(self, status: int, **headers: str) -> None:
        super().__init__(f"Error code: {status}")
        self.response = SimpleNamespace(status_code=status, headers=headers)


@pytest.mark.parametrize("refusal,sent,ended", [
    (_Refusal(503), 2, "finished"), (_Refusal(429, **{"retry-after": "30"}), 2, "finished"), (httpx.ConnectError("refused"), 2, "finished"),
    (_Refusal(503), 9, "provider-unavailable"), (_Refusal(500), 1, "provider-unavailable"), (httpx.ReadError("reset"), 1, "provider-unavailable"),
    (_Refusal(429, **{"X-Tide-Billing-Halt": "true"}), 1, "billing"), (_Refusal(400), 1, "error"),
], ids=["busy", "rate limit", "not listening", "down", "server error", "lost connection", "out of credit", "refused request"])
def test_only_a_request_that_was_never_served_is_sent_again(tmp_path, monkeypatch, fixture_worktree, envelope_in_dict, clock, refusal, sent, ended) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    refusals = iter([refusal] * (1 if ended == "finished" else 99))
    calls = []

    class Busy(Provider):
        def _generate(self, *args, **kwargs):
            if self.seen:
                calls.append(clock.now)
                if (error := next(refusals, None)) is not None:
                    raise error
            return super()._generate(*args, **kwargs)

    provider = Busy(messages=iter([_write(), DONE]), clock=clock, seconds=iter([10] * 9), timeouts=[], seen=[])
    code, out = _dispatch(tmp_path, envelope_in_dict, provider)

    assert out["execution"]["endedBy"] == ended and code == (0 if ended == "finished" else 1), out
    assert len(calls) == (1 + len(agent.REFUSED_REQUEST_WAITS) if ended == "provider-unavailable" and sent == 9 else sent)
    assert out["execution"].get("waitedSeconds", 0) == {2: 30 if isinstance(refusal, _Refusal) and refusal.response.headers else 5, 9: 65}.get(sent, 0)
    prefix = {"billing": "billing-halt:", "provider-unavailable": "provider-failure:", "error": "agent-error:"}.get(ended, "")
    assert out.get("reason", "").startswith(prefix)
    assert ended == "finished" or _saved(fixture_worktree, out["taskUID"])


def test_a_command_ends_before_the_run_does(tmp_path, monkeypatch, fixture_worktree, envelope_in_dict, clock) -> None:
    """A test run of two minutes in the last minute outlived the Job, and
    Kubernetes killed the worker before it could write anything."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    given = []

    def command(argv, *, timeout, **kwargs):
        given.append(timeout)
        clock.now += timeout
        raise subprocess.TimeoutExpired(argv, timeout)

    monkeypatch.setattr(tools.command_capture, "run", command)
    tests = [_tool("run_command", command=f"test {n}") for n in range(3)]
    reading = [_tool("read_file", path=f"{n}.txt") for n in range(3)]
    provider = _provider(clock, [_write(), *reading, *tests, DONE], [20, 400, 400, 20, 10, 10, 10, 1])
    code, out = _dispatch(tmp_path, envelope_in_dict, provider)

    assert given == [120, 120, 30.0] and out["runEvidence"]["commands"][-1].startswith("test 2 | exit=124")
    assert code == 0 and out["execution"]["endedBy"] == "wall-clock" and clock.now - 1000 == WALL_SECONDS - 60


@pytest.mark.parametrize("during", ["a request", "a command", "a checkpoint", "nothing yet"])
def test_kubernetes_stops_the_worker(tmp_path, monkeypatch, fixture_worktree, envelope_in_dict, during) -> None:
    """Python ignores SIGTERM as a container's first process, so the worker used to
    be killed half a minute later with everything it had."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    monkeypatch.setattr(checkpoint, "MIN_SECONDS_BETWEEN", 0)
    stop = lambda: os.kill(os.getpid(), signal.SIGTERM)  # noqa: E731
    started = time.monotonic()

    class Model(FakeToolCallingModel):
        asked: list = []

        def _generate(self, *args, **kwargs):
            self.asked.append(1)
            if during == "a request" and len(self.asked) == 2:
                stop()
                time.sleep(20)
            return super()._generate(*args, **kwargs)

    writes = []
    if during == "a checkpoint":
        save = checkpoint.Progress._save

        def stopped_save(self):
            writes.append("begun")
            stop()
            save(self)
            writes.append(self.saved["commit"])

        monkeypatch.setattr(checkpoint.Progress, "_save", stopped_save)
    slow = _tool("run_command", command=f"echo half >> {FILE}; kill -TERM {os.getpid()}; sleep 20; echo late >> {FILE}")
    replies = [_write(), slow if during == "a command" else _tool("git_read", git_args="log"), DONE]
    model = Model(messages=iter(replies), asked=[])

    def build(env):
        if during == "nothing yet":
            stop()
        return model

    body = _executor_envelope(envelope_in_dict, attemptID=ATTEMPT, caps={"wallClockSeconds": WALL_SECONDS, "iterations": 100})
    body["loopRunID"] = body["taskUID"]
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(body))
    before = signal.getsignal(signal.SIGTERM)
    code = entrypoint.main(in_path=str(in_path), termination_message_path=str(tmp_path / "termination-log"), build_model=build)
    out = json.loads((tmp_path / "out.json").read_text())

    assert time.monotonic() - started < 15 and signal.getsignal(signal.SIGTERM) == before
    # Whoever stopped it may not want the work handed in, so it is only kept.
    assert code == 1 and out["reason"].startswith("terminated: stopped from outside") and out["execution"]["endedBy"] == "terminated" and "git" not in out
    saved = _saved(fixture_worktree, out["taskUID"])
    if during == "nothing yet":
        assert not saved and out["execution"]["rounds"] == 0
        return
    assert _git(fixture_worktree, "show", f"{saved}:{FILE}") == ("done\nhalf" if during == "a command" else "done")
    # A Git write that stopped halfway would leave its lock behind, and the next one would fail.
    assert writes == (["begun", saved] if during == "a checkpoint" else []) and out["execution"]["rounds"] == (2 if during == "a command" else 1)
    assert not list(Path(_git(fixture_worktree, "rev-parse", "--absolute-git-dir")).rglob("*.lock"))


def test_the_clock_interrupts_what_ignores_its_limit(monkeypatch) -> None:
    """An SDK retries and restarts its timeout with every byte, so a request can
    outlive the time that it was given."""
    monkeypatch.setattr(run_budget, "OVERRUN_SECONDS", 0)
    budget = run_budget.begin(2, 1)
    started = time.monotonic()
    with run_budget.signals(), pytest.raises(run_budget.Interrupt) as stopped, run_budget.interruptible():
        budget.asking(600, 1)
        try:
            time.sleep(20)
        except Exception as exc:  # what an SDK does around a request
            raise ConnectionError from exc
    assert time.monotonic() - started < 10 and failures.ended_by(stopped.value.error) == "wall-clock"
    # The report must not blame a command for the time that the request took.
    assert budget.model_seconds == budget.last_request["seconds"] > 0.5 and budget.tool_seconds < 0.1 and not budget.replies


def test_a_run_that_changes_nothing_ends(tmp_path, monkeypatch, fixture_worktree, envelope_in_dict, clock) -> None:
    """Rounds and time bound a run that works. One that only looks around ends
    much earlier, and a change made through a shell counts as one."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    monkeypatch.setattr(agent, "IDLE_ROUNDS_PER_REMINDER", 5)
    looking = [_tool("run_command", command=f"echo {n}") for n in range(40)]
    replies = [*looking[:4], _tool("run_command", command=f"echo by-hand > {FILE}"), *looking[4:]]
    provider = _provider(clock, replies, [1] * 60)
    code, out = _dispatch(tmp_path, envelope_in_dict, provider)

    assert out["execution"]["endedBy"] == "no-progress" and len(provider.seen) == 5 + 10
    assert [text.startswith("Your last 5 replies changed none of the files") for text in _heard(provider)] == [True]
    assert code == 0 and "changed none of its declared files in its last 10 replies" in out["result"]
    assert _git(fixture_worktree, "show", "HEAD:" + FILE) == "by-hand"


@pytest.mark.parametrize("scenario", ["complete", "finished now"])
def test_an_attempt_continues_unchecked_work(tmp_path, monkeypatch, fixture_worktree, envelope_in_dict, clock, scenario) -> None:
    """The checkpoint of a stopped attempt may already be all that was asked for.
    Unlike work that a check rejected, it may be handed in as it is."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    base = _git(fixture_worktree, "rev-parse", "HEAD")
    (fixture_worktree / FILE).write_text("first half\n")
    _git(fixture_worktree, "add", "-A")
    _git(fixture_worktree, "commit", "-qm", "checkpoint of attempt 1")
    provider = _provider(clock, [DONE] if scenario == "complete" else [_write("first half\nsecond half\n"), DONE], [5] * 9)
    findings = [{"severity": "", "confidence": "", "summary": "The previous attempt ran out of time"}]
    code, out = _dispatch(tmp_path, envelope_in_dict, provider, repairFindings=findings, startUnchecked=True)

    prompt = provider.seen[0][-1].text
    assert "stopped before it finished" in prompt and "Do not start over" in prompt and "The previous attempt ran out of time" in prompt
    assert "This run has about 19 minutes and at most 100 replies" in prompt
    assert code == 0 and len(provider.seen) == (1 if scenario == "complete" else 2), out
    # One commit on the Task's base: the checkpoint is no part of the history.
    assert _git(fixture_worktree, "rev-parse", "HEAD^") == base and out["git"]["headSHA"] == _git(fixture_worktree, "rev-parse", "HEAD")
    assert _git(fixture_worktree, "show", "HEAD:" + FILE).splitlines() == ["first half", "second half"][:1 if scenario == "complete" else 2]


def _plan(tmp_path, worktree: Path, envelope_in_dict, provider: Provider, caps: dict) -> tuple[int, dict]:
    base = _git(worktree, "rev-parse", "HEAD")
    prompt = "Author the Stage proposal:\n" + json.dumps({"baseCommit": base, "scope": {"projectRef": {"uid": "project-uid"}, "goal": "Write it."}})
    body = envelope_in_dict(role="planner", level="stage", provider={"vendor": "openai", "model": "m"}, prompt=prompt, caps=caps, attemptID="tide-stage-plan-" + "a" * 40)
    body["loopRunID"] = body["taskUID"]
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(body))
    code = entrypoint.main(in_path=str(in_path), termination_message_path=str(tmp_path / "termination-log"), build_model=lambda env: provider)
    return code, json.loads((tmp_path / "out.json").read_text())


def test_a_planner_out_of_time_is_no_provider_failure(tmp_path, monkeypatch, fixture_worktree, envelope_in_dict, clock) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    provider = _provider(clock, [_tool("git_read", git_args="log"), DONE], [500, 5000])
    code, out = _plan(tmp_path, fixture_worktree, envelope_in_dict, provider, caps={"wallClockSeconds": 900, "iterations": 50})
    assert code == 1 and out["reason"].startswith("wall-clock-exhausted: ") and out["terminalReason"] == "cap_exceeded" and out["execution"]["endedBy"] == "wall-clock"


@pytest.mark.parametrize("wall,configured,role,kept", [
    (1200, None, "executor", 60), (3600, None, "executor", 60), (300, None, "executor", 15), (60, None, "executor", 10), (10, None, "executor", 5),
    (1200, 180, "executor", 180), (100, 90, "executor", 50), (1200, None, "verifier", 0), (1200, 30, "planner", 30), (None, 30, "executor", 0), (0, None, "executor", 0),
])
def test_the_time_kept_to_finish(wall, configured, role, kept) -> None:
    assert run_budget.finish_seconds(wall, configured, role) == kept


# --- money and tokens --------------------------------------------------------


@pytest.mark.parametrize("limit,caps,ended,said", [
    # A reply costs 11 tokens, priced below at 10 cents.
    ("money", {"costCents": 65}, "budget", "used 60 of the 65 cents"),
    ("input tokens", {"inputTokens": 65}, "token-limit", "used 60 of its 65 input tokens (caps.inputTokens)"),
    ("output tokens", {"outputTokens": 6}, "token-limit", "used 6 of its 6 output tokens (caps.outputTokens)"),
    ("unknown price", {"costCents": 65}, "finished", ""),
    ("enough", {"costCents": 5000, "inputTokens": 5000, "outputTokens": 5000}, "finished", ""),
])
def test_a_run_ends_before_it_spends_more_than_it_may(tmp_path, monkeypatch, fixture_worktree, envelope_in_dict, clock, limit, caps, ended, said) -> None:
    """The Project's budget was only compared when an attempt was admitted. One that
    ran could spend any amount, and the token limits were recorded and ignored."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    price = lambda env, raw: {"estimatedCostCents": raw.get("input_tokens", 0), "costUnknown": limit == "unknown price"}  # noqa: E731
    monkeypatch.setattr(entrypoint, "_assemble_usage", price)
    replies = [_write(), *[_tool("read_file", path=f"{n}.txt") for n in range(9)], DONE]
    provider = _provider(clock, replies, [1] * 20)
    code, out = _dispatch(tmp_path, envelope_in_dict, provider, caps={"wallClockSeconds": WALL_SECONDS, "iterations": 100, **caps})

    assert code == 0 and out["execution"]["endedBy"] == ended and said in out["result"], out
    assert len(provider.seen) == (11 if ended == "finished" else 6)
    # The work is kept and judged. More of it waits for more money by itself.
    assert _git(fixture_worktree, "show", "HEAD:" + FILE) == "done"
    assert bool(_heard(provider)) == (ended != "finished")
    assert out["execution"].get("costLimitCents") == caps.get("costCents")


def test_a_planner_ends_before_it_spends_more_than_it_may(tmp_path, monkeypatch, fixture_worktree, envelope_in_dict, clock) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    provider = _provider(clock, [_tool("git_read", git_args=f"log -{n}") for n in range(1, 9)], [1] * 9)
    code, out = _plan(tmp_path, fixture_worktree, envelope_in_dict, provider, caps={"wallClockSeconds": 900, "iterations": 50, "inputTokens": 35})
    assert code == 1 and out["reason"].startswith("limit-exhausted: used 30 of its 35 input tokens") and out["terminalReason"] == "cap_exceeded"
    assert out["execution"]["endedBy"] == "token-limit" and len(provider.seen) == 3


# --- checkpoints -------------------------------------------------------------


def _progress(worktree: Path, declared=(FILE,), secrets=()) -> checkpoint.Progress:
    return checkpoint.Progress(str(worktree), "task-uid", ATTEMPT, list(declared), lambda: True, list(secrets))


def test_a_checkpoint_leaves_the_run_alone(fixture_worktree: Path, clock) -> None:
    start = _git(fixture_worktree, "rev-parse", "HEAD")
    tracked = _git(fixture_worktree, "ls-files").splitlines()[0]
    progress = _progress(fixture_worktree, (FILE, tracked))
    (fixture_worktree / FILE).write_text("one\n")
    (fixture_worktree / tracked).unlink()
    before = _git(fixture_worktree, "status", "--porcelain")
    assert progress.after_round() == 0
    first = _saved(fixture_worktree, "task-uid")

    assert _git(fixture_worktree, "rev-parse", "HEAD") == start and _git(fixture_worktree, "status", "--porcelain") == before
    assert _git(fixture_worktree, "rev-parse", first + "^") == start
    assert set(_git(fixture_worktree, "diff", "--name-status", "--no-renames", start, first).splitlines()) == {f"A\t{FILE}", f"D\t{tracked}"}
    # Quick rounds are saved together, and each checkpoint replaces the last one.
    (fixture_worktree / FILE).write_text("one\ntwo\n")
    assert progress.after_round() == 0 and _saved(fixture_worktree, "task-uid") == first
    clock.now += checkpoint.MIN_SECONDS_BETWEEN
    assert progress.after_round() == 1
    second = _saved(fixture_worktree, "task-uid")
    assert second != first and _git(fixture_worktree, "rev-parse", second + "^") == start and progress.saved["saves"] == 2
    clock.now += checkpoint.MIN_SECONDS_BETWEEN
    assert progress.after_round() == 2 and progress.saved["commit"] == second
    # Work that was taken back leaves nothing to start from.
    (fixture_worktree / FILE).unlink()
    _git(fixture_worktree, "checkout", "-q", "--", tracked)
    progress.save(final=True)
    assert not _saved(fixture_worktree, "task-uid") and not progress.saved


@pytest.mark.parametrize("unsafe", ["own token", "provider key", "symbolic link", "too large", "too many"])
def test_what_no_checkpoint_may_hold(fixture_worktree: Path, tmp_path, monkeypatch, clock, unsafe) -> None:
    token = "dispatch-token-0123456789abcdef"
    progress = _progress(fixture_worktree, ("src", FILE), [token])
    (fixture_worktree / FILE).write_text("good\n")
    progress.save(final=True)
    good = _saved(fixture_worktree, "task-uid")
    (fixture_worktree / "src").mkdir()
    bad = fixture_worktree / "src" / "bad.txt"
    if unsafe == "symbolic link":
        bad.symlink_to("/etc/passwd")
    elif unsafe == "too many":
        monkeypatch.setattr(checkpoint, "MAX_FILES", 1)
        bad.write_text("x")
    else:
        monkeypatch.setattr(checkpoint, "MAX_BYTES", 100)
        bad.write_text({"own token": f"key={token}\n", "provider key": "ghp_" + "a1B2" * 9, "too large": "x" * 101}[unsafe])
    progress.save(final=True)
    # The last safe one stays, and the report says why there is no newer one.
    assert _saved(fixture_worktree, "task-uid") == good and progress.problem and token not in progress.problem
    bad.unlink()
    (fixture_worktree / FILE).write_text("better\n")
    progress.save(final=True)
    assert _git(fixture_worktree, "show", f"{_saved(fixture_worktree, 'task-uid')}:{FILE}") == "better" and not progress.problem


def test_made_up_credentials_in_tests_are_no_obstacle(fixture_worktree: Path, clock) -> None:
    progress = _progress(fixture_worktree)
    (fixture_worktree / FILE).write_text("token = 'sk-test-canary'\nAKIAIOSFODNN7EXAMPLE\n/work/tide-stage-task-" + "a" * 40 + "\n-----BEGIN PRIVATE KEY-----\nAAAA\n")
    progress.save(final=True)
    assert _saved(fixture_worktree, "task-uid") and not progress.problem


def test_a_checkpoint_that_fails_ends_nothing(fixture_worktree: Path, monkeypatch, clock) -> None:
    progress = _progress(fixture_worktree)
    (fixture_worktree / FILE).write_text("work\n")

    def broken(self, *args, **kwargs):
        raise commit.CommitError("git write-tree exited 128: no space left on device")

    with monkeypatch.context() as patched:
        patched.setattr(checkpoint.Progress, "_git", broken)
        assert progress.after_round() == 0 and "no space left" in progress.problem
    clock.now += checkpoint.MIN_SECONDS_BETWEEN
    progress.after_round()
    assert _saved(fixture_worktree, "task-uid") and not progress.problem


def test_checkpoints_write_a_bounded_amount(fixture_worktree: Path, monkeypatch, clock) -> None:
    monkeypatch.setattr(checkpoint, "MAX_WRITTEN_BYTES", 10)
    progress = _progress(fixture_worktree)
    for n in range(6):
        (fixture_worktree / FILE).write_text(f"{n} five\n")
        clock.now += checkpoint.MIN_SECONDS_BETWEEN
        progress.after_round()
    assert progress.saved["saves"] == 2
    progress.save(final=True)
    assert progress.saved["saves"] == 3 and _git(fixture_worktree, "show", f"{progress.saved['commit']}:{FILE}") == "5 five"


def test_the_report_matches_what_the_manager_reads(tmp_path, monkeypatch, fixture_worktree, envelope_in_dict, clock) -> None:
    """The manager refuses an output with a field that it does not know."""
    golden = json.loads(EXECUTION_REPORT_GOLDEN_FIXTURE.read_text())
    assert checkpoint.reference(golden["taskUID"], golden["attemptID"]) == golden["progressReference"]
    names = {value for name, value in vars(failures).items() if name.isupper() and isinstance(value, str) and not name.endswith(("PREFIX", "HEADER"))}
    assert names == set(golden["endedBy"])

    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    refusals = iter([_Refusal(503)])

    class Busy(Provider):
        def _generate(self, *args, **kwargs):
            if self.seen and (error := next(refusals, None)) is not None:
                raise error
            return super()._generate(*args, **kwargs)

    def save_then_refuse(self, *, final=False, save=checkpoint.Progress.save):
        save(self, final=final)
        if final:
            self.problem = "'src/link' is not a regular file"

    monkeypatch.setattr(checkpoint.Progress, "save", save_then_refuse)
    provider = Busy(messages=iter([_write(), _write("stray\n", "stray.txt"), DONE]), clock=clock, seconds=iter([100, 100, 5000]), timeouts=[], seen=[])
    _, out = _dispatch(tmp_path, envelope_in_dict, provider, caps={"wallClockSeconds": WALL_SECONDS, "iterations": 100, "costCents": 500})

    def shape(value):
        return {key: shape(entry) for key, entry in value.items()} if isinstance(value, dict) else type(value) is str

    assert shape(out["execution"]) == shape(golden["execution"])
