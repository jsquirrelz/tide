"""End-to-end offline coverage for the executor dispatch branch (Phase 60
MIG-05, plan 60-04), driving `main()` fully offline via the existing
injection seams — no network, no real model."""

from __future__ import annotations

import json
import subprocess
from pathlib import Path

import pytest
from langchain_core.messages import AIMessage

from verifier import __main__ as entrypoint
from verifier import agent, commit, tools
from verifier.tests.conftest import FIXTURE_BASE_BRANCH
from verifier.tests.test_agent import FakeToolCallingModel


def _fake_run_agent(text: str):
    """Build a run_agent_fn double accepting both call conventions main()
    uses: `(model, prompt)` for non-planner/non-executor roles and
    `(model, prompt, role=..., level=...)` for the planner/executor
    branches. Accepts (and ignores) the D-1 `usage_sink` keyword every
    main() call site now passes (plan 64-06) — this double reports no
    usage."""

    def _fn(
        model, prompt, role: str = "verifier", level: str = "", *, usage_sink: dict | None = None, **_kwargs
    ):  # noqa: ARG001
        return text

    return _fn


def _fake_run_agent_that_runs_commands(text: str, commands: list[str]):
    """Build a run_agent_fn double that, in addition to returning `text`,
    actually invokes tools.run_command for each of `commands` — simulating
    a real executor agent loop's tool calls (Phase 60 D-15, plan 60-08) so
    the resulting envelope's RunEvidence.Commands can be asserted against a
    real, redacted, bounded trace rather than a hand-built dict."""

    def _fn(
        model, prompt, role: str = "verifier", level: str = "", *, usage_sink: dict | None = None, **_kwargs
    ):  # noqa: ARG001
        for command in commands:
            tools.run_command.invoke({"command": command})
        return text

    return _fn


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
    with fixed integers — proving the executor branch's valid-commit
    terminal write carries a real, caller-supplied usage block through to
    both out.json and the termination stub."""

    def _fn(
        model, prompt, role: str = "verifier", level: str = "", *, usage_sink: dict | None = None, **_kwargs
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
        return text

    return _fn


def _executor_envelope(envelope_in_dict, **overrides):
    defaults = dict(
        role="executor",
        level="task",
        provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"},
        declaredOutputPaths=["EXECUTOR_WROTE_THIS.txt"],
        # CR-01 (60-REVIEW.md): the chokepoint anchors its committed-delta
        # scope check on the envelope's base branch — production executor
        # envelopes always carry one (buildEnvelopeIn), and fixture_worktree
        # models the same two-ref topology.
        branch=FIXTURE_BASE_BRANCH,
    )
    defaults.update(overrides)
    return envelope_in_dict(**defaults)


def _commit_count(worktree: Path) -> int:
    log = subprocess.run(
        ["git", "-C", str(worktree), "log", "--oneline"],
        capture_output=True,
        text=True,
        check=True,
    )
    return len(log.stdout.strip().splitlines())


def _commit_gitignore(worktree: Path, *patterns: str) -> None:
    """Commit a tracked .gitignore in `worktree` — mirrors the seeded
    demo-fixture repo's real-world shape (plan 60-10 Task 2): the ignore
    rules MUST already be committed before the chokepoint runs, otherwise
    an uncommitted .gitignore would itself show up as `??` in `git status
    --porcelain` and become its own declared-output-paths violation. The
    base branch ref is advanced to include this commit — in production the
    .gitignore ships in the SEEDED base repo, i.e. at-or-before the
    worktree's checkout base, never as part of the dispatch's own
    base..HEAD delta (CR-01's committed-delta check would otherwise flag
    it, correctly, as an undeclared committed write)."""
    (worktree / ".gitignore").write_text("\n".join(patterns) + "\n")
    subprocess.run(["git", "-C", str(worktree), "add", ".gitignore"], check=True)
    subprocess.run(
        ["git", "-C", str(worktree), "commit", "-m", "add .gitignore"],
        capture_output=True,
        text=True,
        check=True,
    )
    subprocess.run(
        ["git", "-C", str(worktree), "branch", "-f", FIXTURE_BASE_BRANCH],
        capture_output=True,
        text=True,
        check=True,
    )


def _committed_tree(worktree: Path) -> list[str]:
    tree = subprocess.run(
        ["git", "-C", str(worktree), "ls-tree", "-r", "--name-only", "HEAD"],
        capture_output=True,
        text=True,
        check=True,
    )
    return tree.stdout.splitlines()


# ---------------------------------------------------------------------------
# Write-capable worktree gate: an executor (rung=="") is unconditionally
# write-capable — the env.is_repo_write_capable() gate must fire for it.
# ---------------------------------------------------------------------------


def test_write_capable_worktree_gate_fires_for_ordinary_executor(
    tmp_path: Path, monkeypatch, envelope_in_dict
) -> None:
    # Point the worktree dir at a path that DOES NOT EXIST — if the gate
    # fired, ensure_worktree would attempt real worktree materialization
    # against the (also-missing) bare repo and fail with a specific,
    # recognizable reason rather than silently skipping.
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(tmp_path / "no-such-worktree"))
    monkeypatch.setenv("TIDE_WORKSPACE_ROOT", str(tmp_path / "no-such-workspace"))

    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(_executor_envelope(envelope_in_dict, taskUID="exec-uid", branch="tide/run-x"))
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent("did the work"),
    )

    assert exit_code != 0
    stub = json.loads(stub_path.read_text())
    assert "worktree-setup-failed" in stub["reason"]


# ---------------------------------------------------------------------------
# Empty diff -> blocked, wire-parity with cmd/claude-subagent/main.go.
# ---------------------------------------------------------------------------


def test_empty_diff_fails_closed_as_blocked(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    assert _commit_count(fixture_worktree) == 1

    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_executor_envelope(envelope_in_dict)))
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent("nothing to do here"),
    )

    assert exit_code == 1
    assert _commit_count(fixture_worktree) == 1  # no commit created

    out = json.loads((tmp_path / "out.json").read_text())
    assert out["exitCode"] == 1
    assert out["result"] == "empty-diff"
    assert out["terminalReason"] == "blocked"
    assert "git" not in out
    assert "artifacts" not in out

    stub = json.loads(stub_path.read_text())
    assert stub["exitCode"] == 1
    assert stub["terminalReason"] == "blocked"


def test_many_undeclared_files_are_counted_not_listed(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    (fixture_worktree / "build").mkdir()
    for n in range(12):
        (fixture_worktree / "build" / f"{n:02}.o").write_text("object\n")

    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_executor_envelope(envelope_in_dict)))

    assert entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(tmp_path / "termination-log"),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent("built something"),
    ) == 1

    reason = json.loads((tmp_path / "out.json").read_text())["reason"]
    assert "build/09.o and 2 more not in DeclaredOutputPaths" in reason
    assert "build/10.o" not in reason


def test_declared_files_in_a_new_directory_are_committed(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    """Incident 2026-12-25: git status names a new directory once, as
    "internal/operator/", so a Task that wrote only declared files was blocked."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    declared = ["internal/operator/approve.go", "internal/operator/reject.go"]
    (fixture_worktree / "internal" / "operator").mkdir(parents=True)
    for path in declared:
        (fixture_worktree / path).write_text("package operator\n")

    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_executor_envelope(envelope_in_dict, declaredOutputPaths=declared)))

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(tmp_path / "termination-log"),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent("moved the package"),
    )

    assert exit_code == 0, (tmp_path / "out.json").read_text()
    assert set(declared) <= set(_committed_tree(fixture_worktree))


def _tool(name: str, **args) -> AIMessage:
    return AIMessage(content="", tool_calls=[{"name": name, "args": args, "id": name}])


@pytest.mark.parametrize("scenario", ["stray file", "no change", "ignored", "out of rounds", "last round"])
def test_executor_hears_what_its_finish_step_would_reject(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict, scenario: str
) -> None:
    """Incident 2026-12-25: a Task wrote its one declared file and ran the tests,
    which left __pycache__/ behind. That failed the Task for good, although one
    command would have removed it."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    declared = _tool("write_file", path="EXECUTOR_WROTE_THIS.txt", content="done\n")
    stray = _tool("write_file", path="__pycache__/ledger.pyc", content="bytecode\n")
    clean = _tool("run_command", command="rm -r __pycache__")
    done = AIMessage(content="Finished.")
    replies = {
        "stray file": [declared, stray, done, clean, done],
        "no change": [done, declared, done],
        "ignored": [declared, stray, done, done, done, clean, done],
        "out of rounds": [declared, stray, done, clean, done],
        "last round": [declared, stray, done, clean, done],
    }[scenario]
    seen: list[list] = []

    class Model(FakeToolCallingModel):
        def _generate(self, messages, *args, **kwargs):
            seen.append(messages)
            return super()._generate(messages, *args, **kwargs)

    in_path = tmp_path / "in.json"
    caps = {"iterations": {"out of rounds": 4, "last round": 3}.get(scenario, 20)}
    in_path.write_text(json.dumps(_executor_envelope(envelope_in_dict, caps=caps)))
    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(tmp_path / "termination-log"),
        build_model=lambda env: Model(messages=iter(replies)),
    )
    out = json.loads((tmp_path / "out.json").read_text())

    assert "may change only these paths:\n  - EXECUTOR_WROTE_THIS.txt" in seen[0][-1].text
    if scenario in ("ignored", "last round"):
        assert exit_code == 1 and "declared-output-paths-violation: __pycache__/ledger.pyc" in out["reason"]
        assert len(seen) == 3 + (agent.MAX_OUTPUT_REMINDERS if scenario == "ignored" else 0)
        return
    if scenario == "out of rounds":
        # The reminder does not buy the executor more rounds than its cap.
        assert exit_code == 1 and "used all 4 model rounds" in out["reason"] and len(seen) == 4
        return
    assert exit_code == 0, out
    assert "EXECUTOR_WROTE_THIS.txt" in _committed_tree(fixture_worktree)
    assert not any("__pycache__" in path for path in _committed_tree(fixture_worktree))
    asked = [m.text for m in seen[-1] if m.type == "human"][-1]
    assert ("__pycache__/ledger.pyc" if scenario == "stray file" else "You have changed nothing") in asked


@pytest.mark.parametrize("case", ["missing", "partial", "complete", "different", "declined"])
def test_executor_notices_missing_annotations_before_handing_off(tmp_path, monkeypatch, fixture_worktree, envelope_in_dict, case):
    # A passing behavioral test hid a difference in the public declaration.
    # The full Stage check stopped on it after the Task check had approved.
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    typed = "def rotate(items: list[str], steps: int) -> list[str]:\n    return items\n"
    first = {
        "complete": typed,
        "partial": typed.replace(" -> list[str]", ""),
        "different": typed.replace("rotate", "reverse").replace(": int", ""),
    }.get(case, "def rotate(items, steps):\n    return items\n")
    done = AIMessage(content="Finished.")
    replies = [_tool("write_file", path="sequence.py", content=first), done]
    if case in ("missing", "partial"):
        replies += [_tool("write_file", path="sequence.py", content=typed), done]
    elif case == "declined":
        replies += [done]
    seen = []

    class Model(FakeToolCallingModel):
        def _generate(self, messages, *args, **kwargs):
            seen.append(messages)
            return super()._generate(messages, *args, **kwargs)

    body = _executor_envelope(envelope_in_dict, prompt="Implement `rotate(items: list[str], steps: int) -> list[str]`.",
                              attemptID="tide-stage-task-" + "b" * 40, declaredOutputPaths=["sequence.py"],
                              verify={"commands": ["true"], "gateCommand": "true"}, caps={"iterations": 12, "wallClockSeconds": 7200})
    body["loopRunID"] = body["taskUID"]
    path = tmp_path / "in.json"
    path.write_text(json.dumps(body))
    assert entrypoint.main(in_path=str(path), termination_message_path=str(tmp_path / "termination-log"),
                           build_model=lambda env: Model(messages=iter(replies))) == 0
    reminders = [m.text for m in seen[-1] if m.type == "human"][1:]
    if case in ("missing", "partial", "declined"):
        assert len(reminders) == 1 and "rotate" in reminders[0] and "annotation" in reminders[0]
    else:
        assert not reminders
    assert (fixture_worktree / "sequence.py").read_text() == (typed if case in ("missing", "partial") else first)
    out = json.loads((tmp_path / "out.json").read_text())
    assert len(out["runEvidence"]["commands"]) == 1 and not out.get("verdict")


NO_EMPTY_LAST_LINES = "python3 -c \"import sys; sys.exit(open('EXECUTOR_WROTE_THIS.txt').read().endswith('\\n\\n') and 'extra empty lines at EOF' or 0)\""


@pytest.mark.parametrize("scenario", ["corrected", "passes", "cannot pass", "never the same", "no time left", "second check"])
def test_executor_hears_that_a_declared_check_fails(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict, scenario: str
) -> None:
    """Incident 2026-12-29: a file ended in one empty line too many. The executor had
    run its tests, but nobody had told it of the plan's own check, which also looks at
    the format. Three attempts, each with a check of 10 to 20 minutes, ended on that."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    monkeypatch.delenv(tools.GATE_COMMAND_ENV, raising=False)
    counter = tmp_path / "runs"
    commands = {
        "cannot pass": ["echo 'needs the work of another Task'; exit 3"],
        "never the same": [f"echo x >> {counter}; wc -l < {counter}; exit 1"],
        "second check": ["true", NO_EMPTY_LAST_LINES],
    }.get(scenario, [NO_EMPTY_LAST_LINES])
    if scenario == "no time left":
        monkeypatch.setattr(entrypoint, "MIN_SECONDS_FOR_CHECKS", 10_000)
    long = _tool("write_file", path="EXECUTOR_WROTE_THIS.txt", content="done\n\n")
    right = _tool("write_file", path="EXECUTOR_WROTE_THIS.txt", content="done\n")
    done = AIMessage(content="Finished.")
    replies = {"passes": [right, done], "corrected": [long, done, right, done], "second check": [long, done, right, done]}.get(scenario, [long] + [done] * 20)
    seen: list[list] = []

    class Model(FakeToolCallingModel):
        def _generate(self, messages, *args, **kwargs):
            seen.append(messages)
            return super()._generate(messages, *args, **kwargs)

    body = _executor_envelope(envelope_in_dict, attemptID="tide-stage-task-" + "a" * 40, caps={"iterations": 40, "wallClockSeconds": 7200},
                              verify={"gateCommand": commands[0], "commands": commands})
    body["loopRunID"] = body["taskUID"]
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(body))
    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(tmp_path / "termination-log"),
        build_model=lambda env: Model(messages=iter(replies)),
    )
    out = json.loads((tmp_path / "out.json").read_text())

    # Whatever this says, only the independent check decides about the work.
    assert exit_code == 0 and out["terminalReason"] == "completed", out
    assert "checks that the plan declares for this Task" in seen[0][-1].text
    asked = [m.text for m in seen[-1] if m.type == "human"][1:]
    if scenario in ("corrected", "second check"):
        assert len(seen) == 4 and len(asked) == 1
        assert "extra empty lines at EOF" in asked[0] and "exit 1" in asked[0]
        assert (fixture_worktree / "EXECUTOR_WROTE_THIS.txt").read_text() == "done\n"
        assert any(c.endswith("| exit=1 | " + c.rsplit(" ", 1)[-1]) for c in out["runEvidence"]["commands"])
    elif scenario == "cannot pass":
        # The same failure twice, with nothing changed: it runs once and is said twice.
        assert len(asked) == agent.MAX_OUTPUT_REMINDERS and all("needs the work of another Task" in text for text in asked)
        assert len(out["runEvidence"]["commands"]) == 1
    elif scenario == "never the same":
        assert len(asked) <= agent.MAX_FINISH_REMINDERS
    else:
        assert len(seen) == 2 and not asked


def test_executor_knows_the_requirements_of_the_whole_plan(tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict) -> None:
    """Incident 2026-12-29: a check read "seed each shelf from its own list" alone and
    asked for a counter per shelf. The plan has one counter for all shelves, in a
    requirement that another Task was to finish. The executor did not know of it."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    seen: list[str] = []

    def run(model, prompt, **_kwargs):  # noqa: ARG001
        seen.append(prompt)
        (fixture_worktree / "EXECUTOR_WROTE_THIS.txt").write_text("done\n")
        return "done"

    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_executor_envelope(
        envelope_in_dict, prompt="Build the shelves.\n- seed — Seed each shelf from its own list.", repairFindings=REPAIR_FINDINGS,
        planCriteria=[{"id": "seed", "description": "Seed each shelf from its own list."}, {"id": "count", "description": "One counter is shared by all shelves."}])))
    entrypoint.main(in_path=str(in_path), termination_message_path=str(tmp_path / "termination-log"), build_model=lambda env: object(), run_agent_fn=run)
    assert "  - count: One counter is shared by all shelves.\n" in seen[0]
    assert "  - seed:" not in seen[0], "the instructions hold this one already"
    assert "keep to the requirements" in seen[0]


@pytest.mark.parametrize("scenario", ["round limit", "repeats itself", "changed nothing", "undeclared file", "no Stage Task"])
def test_work_left_by_a_stopped_loop_goes_to_the_check(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict, scenario: str
) -> None:
    """Incident 2026-12-26: an executor used its 100 rounds with a complete file in
    the worktree, whose 13 tests passed. The Task failed, and its repair wrote the
    file again from nothing. The independent check can judge what is there."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    base = _committed_tree(fixture_worktree)
    path = {"changed nothing": "", "undeclared file": "stray.txt"}.get(scenario, "EXECUTOR_WROTE_THIS.txt")
    looking = (_tool("run_command", command="exit 2" if scenario == "repeats itself" else f"echo look {n}") for n in range(60))
    replies = [*([_tool("write_file", path=path, content="done\n")] if path else []), *looking]
    for reply in replies:
        reply.usage_metadata = {"input_tokens": 10, "output_tokens": 1, "total_tokens": 11}
    body = _executor_envelope(envelope_in_dict, caps={"iterations": 40 if scenario == "repeats itself" else 4},
                              attemptID="tide-stage-task-" + "a" * 40 if scenario != "no Stage Task" else "legacy-attempt")
    body["loopRunID"] = body["taskUID"]
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(body))
    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(tmp_path / "termination-log"),
        build_model=lambda env: FakeToolCallingModel(messages=iter(replies)),
    )
    out = json.loads((tmp_path / "out.json").read_text())

    stopped = "learned nothing new" if scenario == "repeats itself" else "used all 4 model rounds"
    assert not out["usage"].get("costUnknown")
    assert "echo look" in out["runEvidence"]["commands"][-1] or "exit 2" in out["runEvidence"]["commands"][-1]
    if scenario in ("round limit", "repeats itself"):
        assert exit_code == 0 and out["terminalReason"] == "completed", out
        assert out["result"].startswith("Stopped before it finished: ") and stopped in out["result"]
        assert out["artifacts"] == [path] and path in _committed_tree(fixture_worktree)
        return
    assert exit_code == 1 and out["terminalReason"] == "cap_exceeded"
    assert stopped in out["reason"] and "git" not in out
    assert _committed_tree(fixture_worktree) == base
    assert out["runEvidence"].get("changedFiles", []) == ([{"path": path, "status": "A"}] if path else [])


REPAIR_FINDINGS = [
    {"severity": "BLOCKER", "confidence": "HIGH", "summary": "sub returns the sum"},
    {"severity": "", "confidence": "", "summary": "Failed check (exit 1): go test ./..."},
]


@pytest.mark.parametrize("scenario", ["repaired", "unchanged", "stray file of the first attempt"])
def test_executor_repairs_an_earlier_attempt(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict, scenario: str
) -> None:
    """A repair starts at the rejected commit. It hears what was wrong, must add
    something of its own, and delivers one commit on the Task's original base."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))

    def git(*args: str) -> str:
        return subprocess.run(["git", "-C", str(fixture_worktree), *args], capture_output=True, text=True, check=True).stdout.strip()

    base = git("rev-parse", "HEAD")
    declared = ["first.txt", "second.txt"]
    (fixture_worktree / "first.txt").write_text("wrong\n")
    if scenario == "stray file of the first attempt":
        (fixture_worktree / "stray.txt").write_text("stray\n")
    git("add", "-A")
    git("commit", "-qm", "rejected attempt")
    rejected = git("rev-parse", "HEAD")
    fixed = _tool("write_file", path="first.txt", content="right\n")
    done = AIMessage(content="Finished.")
    seen: list[list] = []

    class Model(FakeToolCallingModel):
        def _generate(self, messages, *args, **kwargs):
            seen.append(messages)
            return super()._generate(messages, *args, **kwargs)

    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_executor_envelope(envelope_in_dict, declaredOutputPaths=declared, repairFindings=REPAIR_FINDINGS)))
    replies = [done] * 9 if scenario == "unchanged" else [done, fixed] + [done] * 9
    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(tmp_path / "termination-log"),
        build_model=lambda env: Model(messages=iter(replies)),
    )
    out = json.loads((tmp_path / "out.json").read_text())

    prompt = seen[0][-1].text
    assert "An earlier attempt at these instructions was not accepted" in prompt
    assert "  - [BLOCKER] sub returns the sum\n  - Failed check (exit 1): go test ./...\n" in prompt
    assert "You have changed nothing" in [m.text for m in seen[1] if m.type == "human"][-1]
    if scenario != "repaired":
        assert exit_code == 1 and out["terminalReason"] == "blocked"
        assert ("stray.txt" if scenario.startswith("stray") else "produced no changes") in out["reason"]
        assert git("rev-parse", "HEAD") == rejected
        return
    assert exit_code == 0, out
    assert git("rev-parse", "HEAD^") == base and out["git"]["headSHA"] == git("rev-parse", "HEAD")
    assert git("show", "HEAD:first.txt") == "right"


# ---------------------------------------------------------------------------
# DeclaredOutputPaths violation -> rejected fail-closed BEFORE any commit
# lands, even though the worktree diff is real and non-empty.
# ---------------------------------------------------------------------------


def test_declared_output_paths_violation_fails_closed_before_commit(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    assert _commit_count(fixture_worktree) == 1
    (fixture_worktree / "OUT_OF_SCOPE.txt").write_text("a write outside DeclaredOutputPaths\n")

    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            _executor_envelope(
                envelope_in_dict,
                declaredOutputPaths=["EXECUTOR_WROTE_THIS.txt"],
            )
        )
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent("wrote something out of scope"),
    )

    assert exit_code == 1
    # The chokepoint must fire BEFORE commit_worktree lands — no new commit,
    # and the offending file stays an uncommitted working-tree change.
    assert _commit_count(fixture_worktree) == 1

    out = json.loads((tmp_path / "out.json").read_text())
    assert out["exitCode"] == 1
    assert "declared-output-paths-violation" in out["reason"]
    assert "OUT_OF_SCOPE.txt" in out["reason"]
    assert "git" not in out
    assert "artifacts" not in out


def test_declared_output_paths_allows_a_descendant_of_a_declared_directory(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    """A declared directory scopes its descendants, not just an exact
    filename match — the same containment semantics the harness's
    filesystem-level Validate uses."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    (fixture_worktree / "src").mkdir()
    (fixture_worktree / "src" / "main.go").write_text("package main\n")

    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(_executor_envelope(envelope_in_dict, declaredOutputPaths=["src"]))
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent("wrote src/main.go"),
    )

    assert exit_code == 0
    assert _commit_count(fixture_worktree) == 2


def test_executor_scope_excludes_shared_reporter_and_sibling_artifacts(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    """Recent shared-PVC writes are not outputs of this Task (F-65)."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    monkeypatch.setenv("TIDE_WORKSPACE_ROOT", str(tmp_path))
    for path in ("planning/other/PLAN.md", "prompts/other/task.json", "worktrees/sibling/output.txt"):
        target = tmp_path / path
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text("other dispatch evidence\n")
    (fixture_worktree / "EXECUTOR_WROTE_THIS.txt").write_text("approved output\n")
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_executor_envelope(envelope_in_dict)))
    assert entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(tmp_path / "termination-log"),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent("completed"),
    ) == 0
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["exitCode"] == 0
    assert _commit_count(fixture_worktree) == 2
    assert [p["path"] for p in out["runEvidence"]["changedFiles"]] == ["EXECUTOR_WROTE_THIS.txt"]


# ---------------------------------------------------------------------------
# CR-01 (60-REVIEW.md): the chokepoint validates the COMPLETE branch state —
# commits the agent smuggled onto the task branch during the loop PLUS the
# uncommitted working-tree diff. A model-driven `git commit` (via run_command
# or any smuggled shell) must never hide an out-of-scope path from the
# DeclaredOutputPaths check, and (WR-04) any agent-created commit must be
# collapsed so the branch carries exactly ONE TIDE-identity commit.
# ---------------------------------------------------------------------------


def _smuggle_commit(worktree: Path, path: str, content: str, message: str) -> None:
    """Write `path` and commit it directly — simulating a model routing a
    `git commit` around the tool layer (the CR-01 bypass shape). Deliberately
    NOT tools.run_command: the chokepoint must catch a smuggled commit even
    when the tool-layer git-mutation denial is defeated (sh -c, aliases)."""
    (worktree / path).write_text(content)
    subprocess.run(["git", "-C", str(worktree), "add", path], check=True, capture_output=True)
    subprocess.run(
        ["git", "-C", str(worktree), "commit", "-m", message],
        check=True,
        capture_output=True,
        text=True,
    )


def test_self_committed_out_of_scope_file_is_caught_by_the_chokepoint(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    """The reviewer's reproduced bypass: the agent self-commits an
    out-of-scope file mid-loop (invisible to `git status --porcelain`), then
    leaves the declared file uncommitted. The chokepoint must reject
    fail-closed and name the smuggled commit — never emit a green envelope
    with the rogue file riding the branch."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    assert _commit_count(fixture_worktree) == 1

    def _agent(
        model, prompt, role: str = "executor", level: str = "task", *, usage_sink: dict | None = None, **_kwargs
    ):  # noqa: ARG001
        _smuggle_commit(
            fixture_worktree, "OUT_OF_SCOPE.txt", "rogue content\n", "smuggled mid-loop commit"
        )
        (fixture_worktree / "EXECUTOR_WROTE_THIS.txt").write_text("declared content\n")
        return "did the work"

    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_executor_envelope(envelope_in_dict)))
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_agent,
    )

    assert exit_code == 1
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["exitCode"] == 1
    assert "declared-output-paths-violation" in out["reason"]
    assert "OUT_OF_SCOPE.txt" in out["reason"]
    # The fail-closed error surfaces WHICH commit introduced the violation.
    assert "agent-created commit" in out["reason"]
    assert "smuggled mid-loop commit" in out["reason"]
    assert "git" not in out
    assert "artifacts" not in out

    stub = json.loads(stub_path.read_text())
    assert stub["exitCode"] == 1
    assert stub["terminalReason"] == "blocked"


def test_in_scope_agent_commits_are_collapsed_into_one_tide_identity_commit(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    """WR-04 (60-REVIEW.md): an agent-created IN-scope commit (arbitrary
    self-attributed identity) must not survive — the deterministic path
    resets to the checkout base so the branch carries exactly one
    TIDE-identity commit whose tree is the FULL dispatch delta (which also
    closes IN-01: the manifest reflects the whole delta, not the last
    commit only)."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    assert _commit_count(fixture_worktree) == 1

    def _agent(
        model, prompt, role: str = "executor", level: str = "task", *, usage_sink: dict | None = None, **_kwargs
    ):  # noqa: ARG001
        (fixture_worktree / "EXECUTOR_WROTE_THIS.txt").mkdir()
        (fixture_worktree / "EXECUTOR_WROTE_THIS.txt" / "committed.txt").write_text("mid-loop\n")
        subprocess.run(
            ["git", "-C", str(fixture_worktree), "add", "-A"], check=True, capture_output=True
        )
        subprocess.run(
            [
                "git",
                "-c", "user.name=Rogue Model",
                "-c", "user.email=rogue@model.invalid",
                "-C", str(fixture_worktree),
                "commit", "-m", "model self-attributed commit",
            ],
            check=True,
            capture_output=True,
            text=True,
        )
        (fixture_worktree / "EXECUTOR_WROTE_THIS.txt" / "uncommitted.txt").write_text("post-commit\n")
        return "did the work in two pieces"

    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            _executor_envelope(
                envelope_in_dict,
                taskUID="collapse-uid",
                declaredOutputPaths=["EXECUTOR_WROTE_THIS.txt"],
            )
        )
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_agent,
    )

    assert exit_code == 0
    # Exactly ONE commit beyond the base — the agent's own commit was
    # collapsed, never stacked under the deterministic commit.
    assert _commit_count(fixture_worktree) == 2

    author = subprocess.run(
        ["git", "-C", str(fixture_worktree), "log", "-1", "--format=%an <%ae>"],
        capture_output=True,
        text=True,
        check=True,
    ).stdout
    name, email = commit.agent_identity()
    assert name in author
    assert email in author
    assert "Rogue Model" not in author

    tree = _committed_tree(fixture_worktree)
    assert "EXECUTOR_WROTE_THIS.txt/committed.txt" in tree
    assert "EXECUTOR_WROTE_THIS.txt/uncommitted.txt" in tree

    out = json.loads((tmp_path / "out.json").read_text())
    assert out["exitCode"] == 0
    # IN-01: the manifest covers the FULL dispatch delta.
    assert sorted(out["artifacts"]) == [
        "EXECUTOR_WROTE_THIS.txt/committed.txt",
        "EXECUTOR_WROTE_THIS.txt/uncommitted.txt",
    ]
    assert out["runEvidence"]["changedFileTotal"] == 2


def test_missing_envelope_branch_fails_closed_before_any_commit(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    """Without the envelope's base branch the committed-delta half of the
    chokepoint cannot be anchored — fail closed rather than silently
    degrading to the uncommitted-only check CR-01 proved bypassable."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    (fixture_worktree / "EXECUTOR_WROTE_THIS.txt").write_text("authored content\n")

    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_executor_envelope(envelope_in_dict, branch="")))
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent("did the work"),
    )

    assert exit_code == 1
    assert _commit_count(fixture_worktree) == 1  # no commit created

    out = json.loads((tmp_path / "out.json").read_text())
    assert out["exitCode"] == 1
    assert "scope-base-unresolved" in out["reason"]


# ---------------------------------------------------------------------------
# Gitignore semantics pin (Phase 60 plan 60-10, MIG-05): worktree_diff_paths
# reads `git status --porcelain`, which already excludes gitignored files —
# pin BOTH halves of that behavior so a future change to the enumeration
# (e.g. switching to `--ignored` or a raw filesystem walk) turns one of
# these tests red. Closes the relap-3 defect
# (60-07-billable-proof/relap-3/RESULT.md): a bare `go build ./...` writes a
# stray binary that a real, gitignored fixture repo would never expose to
# this chokepoint in the first place.
# ---------------------------------------------------------------------------


def test_ignored_build_artifact_is_a_non_write_and_commits_cleanly(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    """A committed .gitignore anchoring /tide-demo-fixture makes an
    identically-named stray build artifact invisible to the
    DeclaredOutputPaths chokepoint: the commit lands clean, and the
    ignored artifact is neither in the committed tree nor in `artifacts`."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    _commit_gitignore(fixture_worktree, "/tide-demo-fixture")
    assert _commit_count(fixture_worktree) == 2

    (fixture_worktree / "EXECUTOR_WROTE_THIS.txt").write_text("authored content\n")
    (fixture_worktree / "tide-demo-fixture").write_text("stray go build binary\n")

    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(_executor_envelope(envelope_in_dict, taskUID="gitignore-positive-uid"))
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent("wrote the declared file; go build left a stray artifact"),
    )

    assert exit_code == 0
    assert _commit_count(fixture_worktree) == 3

    tree = _committed_tree(fixture_worktree)
    assert "EXECUTOR_WROTE_THIS.txt" in tree
    assert "tide-demo-fixture" not in tree

    out = json.loads((tmp_path / "out.json").read_text())
    assert out["exitCode"] == 0
    assert out["artifacts"] == ["EXECUTOR_WROTE_THIS.txt"]


def test_unignored_undeclared_artifact_still_fails_closed_with_gitignore_present(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    """A committed .gitignore must not weaken the DeclaredOutputPaths guard
    for a path its rules don't cover — the guard-preservation half of the
    gitignore-semantics pin."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    _commit_gitignore(fixture_worktree, "/tide-demo-fixture")
    assert _commit_count(fixture_worktree) == 2

    (fixture_worktree / "EXECUTOR_WROTE_THIS.txt").write_text("authored content\n")
    (fixture_worktree / "rogue-artifact").write_text("an unignored, undeclared write\n")

    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(_executor_envelope(envelope_in_dict, taskUID="gitignore-negative-uid"))
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent("wrote the declared file plus a rogue undeclared artifact"),
    )

    assert exit_code == 1
    assert _commit_count(fixture_worktree) == 2  # no new commit created

    out = json.loads((tmp_path / "out.json").read_text())
    assert out["exitCode"] == 1
    assert "declared-output-paths-violation" in out["reason"]
    assert "rogue-artifact" in out["reason"]
    assert "git" not in out
    assert "artifacts" not in out


# ---------------------------------------------------------------------------
# Valid commit: deterministic post-loop commit (never model-invoked),
# git.headSHA/artifacts/runEvidence stamped, never childCRDs.
# ---------------------------------------------------------------------------


def test_valid_commit_stamps_git_artifacts_and_run_evidence(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    assert _commit_count(fixture_worktree) == 1
    (fixture_worktree / "EXECUTOR_WROTE_THIS.txt").write_text("authored content\n")

    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(_executor_envelope(envelope_in_dict, taskUID="commit-test-uid"))
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent("wrote the declared file"),
    )

    assert exit_code == 0
    assert _commit_count(fixture_worktree) == 2

    author = subprocess.run(
        ["git", "-C", str(fixture_worktree), "log", "-1", "--format=%an <%ae>"],
        capture_output=True,
        text=True,
        check=True,
    ).stdout
    name, email = commit.agent_identity()
    assert name in author
    assert email in author

    head_sha = subprocess.run(
        ["git", "-C", str(fixture_worktree), "rev-parse", "HEAD"],
        capture_output=True,
        text=True,
        check=True,
    ).stdout.strip()

    out = json.loads((tmp_path / "out.json").read_text())
    assert out["exitCode"] == 0
    assert out["terminalReason"] == "completed"
    assert out["result"] == "wrote the declared file"
    assert out["git"] == {"headSHA": head_sha}
    assert out["artifacts"] == ["EXECUTOR_WROTE_THIS.txt"]
    assert out["runEvidence"]["changedFileTotal"] == 1
    assert out["runEvidence"]["changedFiles"] == [
        {"path": "EXECUTOR_WROTE_THIS.txt", "status": "A"}
    ]
    # Phase 60 D-15 (plan 60-08): this dispatch's run_agent_fn double never
    # calls tools.run_command, so RunEvidence carries no "commands" key at
    # all (omitempty parity with the Go struct) — never `"commands": []`.
    assert "commands" not in out["runEvidence"]
    assert "childCRDs" not in out
    assert "childCount" not in out

    stub = json.loads(stub_path.read_text())
    assert stub["exitCode"] == 0
    assert stub["terminalReason"] == "completed"
    assert stub["changedFileCount"] == 1


# ---------------------------------------------------------------------------
# D-1 (plan 64-06): the executor branch's valid-commit terminal write
# carries a real, priced usage block on BOTH out.json and the termination
# stub.
# ---------------------------------------------------------------------------


def test_valid_commit_writes_priced_usage_on_out_and_stub(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    (fixture_worktree / "EXECUTOR_WROTE_THIS.txt").write_text("authored content\n")

    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(_executor_envelope(envelope_in_dict, taskUID="usage-commit-test-uid"))
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent_with_usage(
            "wrote the declared file", input_tokens=500_000, output_tokens=100_000, iterations=2
        ),
    )

    assert exit_code == 0
    # Hand-computed from claude-sonnet-4-6's compiled rates (300/1500 cents
    # per MTok input/output): (500_000*300 + 100_000*1500) / 1_000_000 =
    # (150_000_000 + 150_000_000) / 1_000_000 = 300, exact.
    expected_usage = {
        "inputTokens": 500_000,
        "outputTokens": 100_000,
        "estimatedCostCents": 300,
        "iterations": 2,
        "cacheReadTokens": 0,
        "cacheCreationTokens": 0,
    }

    out = json.loads((tmp_path / "out.json").read_text())
    assert out["usage"] == expected_usage

    stub = json.loads(stub_path.read_text())
    assert stub["usage"] == expected_usage


# ---------------------------------------------------------------------------
# Phase 60 D-15 (plan 60-08): RunEvidence.Commands is populated from the
# executor's real run_command invocations — closes the major
# tool_loop_observability floor finding.
# ---------------------------------------------------------------------------


def test_valid_commit_includes_bounded_commands_from_the_agent_loop(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    tools.reset_command_trace()
    (fixture_worktree / "EXECUTOR_WROTE_THIS.txt").write_text("authored content\n")

    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(_executor_envelope(envelope_in_dict, taskUID="commands-test-uid"))
    )
    stub_path = tmp_path / "termination-log"

    secret = "sk-ant-api03-" + "c" * 25
    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent_that_runs_commands(
            "wrote the declared file",
            [f"echo {secret}", "go build ./..."],
        ),
    )

    assert exit_code == 0
    out = json.loads((tmp_path / "out.json").read_text())
    commands = out["runEvidence"]["commands"]
    assert len(commands) == 2
    assert any("go build ./..." in c for c in commands)
    # redact-before-record: the secret never reaches the envelope.
    assert not any(secret in c for c in commands)
    assert any("[REDACTED]" in c for c in commands)


def test_commands_trace_is_isolated_between_two_dispatches(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    """The command trace resets at the start of EACH executor dispatch — a
    second dispatch that runs no commands must not inherit the first
    dispatch's trace (module-level accumulator, same process)."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    tools.reset_command_trace()

    (fixture_worktree / "EXECUTOR_WROTE_THIS.txt").write_text("first dispatch\n")
    first_in = tmp_path / "first-in.json"
    first_in.write_text(json.dumps(_executor_envelope(envelope_in_dict, taskUID="first-uid")))
    first_stub = tmp_path / "first-stub"
    entrypoint.main(
        in_path=str(first_in),
        termination_message_path=str(first_stub),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent_that_runs_commands("did work", ["echo dispatch-one"]),
    )

    (fixture_worktree / "EXECUTOR_WROTE_THIS.txt").write_text("second dispatch\n")
    second_in = tmp_path / "second-in.json"
    second_in.write_text(json.dumps(_executor_envelope(envelope_in_dict, taskUID="second-uid")))
    second_stub = tmp_path / "second-stub"
    entrypoint.main(
        in_path=str(second_in),
        termination_message_path=str(second_stub),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent("did work, ran no commands"),
    )

    # Both in.json files share tmp_path as their parent, so _out_path_for
    # resolves both to the SAME tmp_path/out.json — the second dispatch's
    # write is what's on disk after both entrypoint.main() calls above.
    second_out = json.loads((tmp_path / "out.json").read_text())
    assert "commands" not in second_out["runEvidence"]


def test_executor_never_takes_the_planner_branch(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    """An executor's structured-emission-shaped text (if the model happened
    to produce one) must never be parsed as a Stage proposal — role alone
    gates the branch, mirroring the existing planner/verifier regression
    pin."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    (fixture_worktree / "EXECUTOR_WROTE_THIS.txt").write_text("authored content\n")

    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_executor_envelope(envelope_in_dict)))
    stub_path = tmp_path / "termination-log"

    emission_shaped_text = json.dumps(
        {"children": [{"kind": "Task", "name": "child", "spec": {"planRef": "plan-1"}}]}
    )

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent(emission_shaped_text),
    )

    assert exit_code == 0
    out = json.loads((tmp_path / "out.json").read_text())
    assert "childCRDs" not in out
    assert "git" in out
    assert not (tmp_path / "children").exists()
