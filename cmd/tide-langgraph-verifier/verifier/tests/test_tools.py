"""Tests for verifier.tools — git_read + run_gate_command, the only two
tools this image ships (D-02)."""

from __future__ import annotations

import subprocess
from pathlib import Path

import pytest

from verifier import tools


@pytest.fixture(autouse=True)
def _pin_worktree(monkeypatch, fixture_worktree: Path) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))


def test_git_read_log_oneline(fixture_worktree: Path) -> None:
    output = tools.git_read.invoke("log --oneline -1")

    assert "initial commit" in output


def test_git_read_show_tracked_file(fixture_worktree: Path) -> None:
    output = tools.git_read.invoke("show HEAD:README.md")

    assert "fixture worktree for tide-langgraph-verifier tests" in output


@pytest.mark.parametrize(
    "git_args",
    [
        "commit -m evil",
        "push origin main",
        "worktree add ../evil",
        "config user.email evil@example.com",
        "fetch origin",
    ],
)
def test_git_read_rejects_mutating_subcommands(monkeypatch, git_args: str) -> None:
    def _boom(*args, **kwargs):
        raise AssertionError("subprocess must never be spawned for a rejected subcommand")

    monkeypatch.setattr(tools.subprocess, "run", _boom)

    output = tools.git_read.invoke(git_args)

    assert "not allowed" in output


@pytest.mark.parametrize(
    "git_args",
    [
        "-C /etc show HEAD",
        "--git-dir=/etc/passwd log",
        "--work-tree=/tmp show HEAD",
    ],
)
def test_git_read_rejects_option_injection(monkeypatch, git_args: str) -> None:
    def _boom(*args, **kwargs):
        raise AssertionError("subprocess must never be spawned for an injected option")

    monkeypatch.setattr(tools.subprocess, "run", _boom)

    output = tools.git_read.invoke(git_args)

    assert "not allowed" in output


@pytest.mark.parametrize(
    "git_args",
    [
        "diff --no-index /etc/hostname /dev/null",
        "diff --output=/scratch/x HEAD~1",
        "log -p --output=/scratch/x",
        "diff -c core.fsmonitor=false HEAD~1",
        "show --config=/tmp/evil HEAD",
        "log --upload-pack=/tmp/evil",
        "diff --exec-path=/tmp/evil HEAD~1",
    ],
)
def test_git_read_rejects_confinement_escape_options(monkeypatch, git_args: str) -> None:
    """CR-02 regression: these options let an allowlisted subcommand escape
    the pinned worktree (arbitrary file read/write, external config/helper
    execution) and must be rejected before subprocess is ever invoked."""

    def _boom(*args, **kwargs):
        raise AssertionError("subprocess must never be spawned for a confinement-escape option")

    monkeypatch.setattr(tools.subprocess, "run", _boom)

    output = tools.git_read.invoke(git_args)

    assert "not allowed" in output


def test_git_read_allows_diff_copy_detection_after_subcommand(
    monkeypatch, fixture_worktree: Path
) -> None:
    """CR-02: `-C` AFTER the subcommand is git's legitimate copy-detection
    flag (e.g. `git diff -C`), not the dangerous global `-C <path>`
    repository redirect — must not be blocked."""
    captured: dict = {}

    def _fake_run(args, **kwargs):
        captured["args"] = args
        return subprocess.CompletedProcess(args, 0, stdout="ok", stderr="")

    monkeypatch.setattr(tools.subprocess, "run", _fake_run)

    output = tools.git_read.invoke("diff -C HEAD~1")

    assert "not allowed" not in output
    assert captured["args"] == ["git", "diff", "-C", "HEAD~1"]


def test_run_gate_command_success(monkeypatch) -> None:
    monkeypatch.setenv("TIDE_GATE_COMMAND", "true")

    output = tools.run_gate_command.invoke({})

    assert "exit_code=0" in output


def test_run_gate_command_failure(monkeypatch) -> None:
    monkeypatch.setenv("TIDE_GATE_COMMAND", "false")

    output = tools.run_gate_command.invoke({})

    assert "exit_code=1" in output


def test_run_gate_command_fails_closed_when_env_unset(monkeypatch) -> None:
    """CR-01: with no orchestrator-set TIDE_GATE_COMMAND, no subprocess is
    ever spawned — the tool fails closed instead."""
    monkeypatch.delenv("TIDE_GATE_COMMAND", raising=False)

    def _boom(*args, **kwargs):
        raise AssertionError("subprocess must never be spawned when TIDE_GATE_COMMAND is unset")

    monkeypatch.setattr(tools.subprocess, "run", _boom)

    output = tools.run_gate_command.invoke({})

    assert "exit_code=1" in output


def test_run_gate_command_ignores_model_supplied_command(monkeypatch) -> None:
    """CR-01 regression: the model can call this tool (decide WHEN) but
    cannot choose WHAT runs — a model-emitted `command` tool-call argument
    (e.g. a prompt-injection attempt to exfiltrate the signed token) is
    always discarded; only TIDE_GATE_COMMAND ever reaches subprocess."""
    monkeypatch.setenv("TIDE_GATE_COMMAND", "true")
    captured: dict = {}

    def _fake_run(command, **kwargs):
        captured["command"] = command
        return subprocess.CompletedProcess(command, 0, stdout="", stderr="")

    monkeypatch.setattr(tools.subprocess, "run", _fake_run)

    tools.run_gate_command.invoke({"command": "printenv ANTHROPIC_API_KEY"})

    assert captured["command"] == "true"
    assert captured["command"] != "printenv ANTHROPIC_API_KEY"


def test_git_read_pins_cwd_and_timeout(monkeypatch, fixture_worktree: Path) -> None:
    captured: dict = {}

    def _fake_run(args, **kwargs):
        captured["args"] = args
        captured["kwargs"] = kwargs
        return subprocess.CompletedProcess(args, 0, stdout="ok", stderr="")

    monkeypatch.setattr(tools.subprocess, "run", _fake_run)

    tools.git_read.invoke("status")

    assert captured["kwargs"]["cwd"] == str(fixture_worktree)
    assert captured["kwargs"]["timeout"] == tools.GIT_READ_TIMEOUT_SECONDS


def test_run_gate_command_pins_cwd_and_timeout(monkeypatch, fixture_worktree: Path) -> None:
    monkeypatch.setenv("TIDE_GATE_COMMAND", "true")
    captured: dict = {}

    def _fake_run(command, **kwargs):
        captured["command"] = command
        captured["kwargs"] = kwargs
        return subprocess.CompletedProcess(command, 0, stdout="", stderr="")

    monkeypatch.setattr(tools.subprocess, "run", _fake_run)

    tools.run_gate_command.invoke({})

    assert captured["command"] == "true"
    assert captured["kwargs"]["cwd"] == str(fixture_worktree)
    assert captured["kwargs"]["timeout"] == tools.GATE_COMMAND_TIMEOUT_SECONDS
    assert captured["kwargs"]["shell"] is True


def test_git_read_returns_error_string_when_no_worktree_exists(
    monkeypatch, tmp_path: Path
) -> None:
    """Phase 55 SC1 live-proof regression: dispatches with no materialized
    worktree (the System-loop evaluator, which judges declared prompt text
    only) must get a normal recoverable tool-result string — never an
    uncaught FileNotFoundError that crashes the whole agent loop and
    fail-closes the verdict to BLOCKED with zero real judgment. Found live
    on kind (agent-error: [Errno 2] No such file or directory)."""
    missing = tmp_path / "does-not-exist"
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(missing))

    def _boom(*args, **kwargs):
        raise AssertionError("subprocess must never be spawned when the worktree dir is absent")

    monkeypatch.setattr(tools.subprocess, "run", _boom)

    output = tools.git_read.invoke("log --oneline -1")

    assert "no worktree is available" in output


def test_run_gate_command_returns_error_string_when_no_worktree_exists(
    monkeypatch, tmp_path: Path
) -> None:
    """Same regression as git_read above, for run_gate_command's identical
    cwd-existence dependency."""
    missing = tmp_path / "does-not-exist"
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(missing))
    monkeypatch.setenv("TIDE_GATE_COMMAND", "true")

    def _boom(*args, **kwargs):
        raise AssertionError("subprocess must never be spawned when the worktree dir is absent")

    monkeypatch.setattr(tools.subprocess, "run", _boom)

    output = tools.run_gate_command.invoke({})

    assert "exit_code=1" in output
    assert "no worktree is available" in output


def test_git_read_returns_error_string_on_subprocess_oserror(
    monkeypatch, fixture_worktree: Path
) -> None:
    """Defense-in-depth: even with an existing worktree dir, any OSError
    subprocess.run raises (e.g. a TOCTOU race, permissions) must stay a
    recoverable tool-result string, never an uncaught exception."""

    def _raise(*args, **kwargs):
        raise OSError("simulated exec failure")

    monkeypatch.setattr(tools.subprocess, "run", _raise)

    output = tools.git_read.invoke("log --oneline -1")

    assert "could not run git" in output


def test_git_read_returns_error_string_on_subprocess_timeout(
    monkeypatch, fixture_worktree: Path
) -> None:
    """A hung git subprocess raises subprocess.TimeoutExpired on expiry — a
    SubprocessError, NOT an OSError. Uncaught it crashes the whole agent
    loop (the same crash class as the missing-worktree FileNotFoundError
    found live in Phase 55) and fail-closes the verdict to BLOCKED with
    zero real judgment; it must stay a recoverable tool-result string."""

    def _raise(*args, **kwargs):
        raise subprocess.TimeoutExpired(
            cmd="git log", timeout=tools.GIT_READ_TIMEOUT_SECONDS
        )

    monkeypatch.setattr(tools.subprocess, "run", _raise)

    output = tools.git_read.invoke("log --oneline -1")

    assert "timed out" in output


def test_run_gate_command_returns_exit_124_on_subprocess_timeout(
    monkeypatch, fixture_worktree: Path
) -> None:
    """Same class as git_read's timeout above; the result string records
    exit_code=124, mirroring _run_commands_out_of_band's out-of-band
    timeout convention (ME-03)."""
    monkeypatch.setenv("TIDE_GATE_COMMAND", "sleep 999")

    def _raise(*args, **kwargs):
        raise subprocess.TimeoutExpired(
            cmd="sleep 999", timeout=tools.GATE_COMMAND_TIMEOUT_SECONDS
        )

    monkeypatch.setattr(tools.subprocess, "run", _raise)

    output = tools.run_gate_command.invoke({})

    assert "exit_code=124" in output
    assert "timed out" in output
