"""Tests for verifier.tools — the read-only pair (git_read,
run_gate_command, D-02) plus the Phase-57 D-08 authoring tools
(read_file, write_file, edit_file)."""

from __future__ import annotations

import os
import subprocess
from pathlib import Path

import pytest

from verifier import tools


@pytest.fixture(autouse=True)
def _pin_worktree(monkeypatch, fixture_worktree: Path) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    # Phase 60 D-15 (plan 60-08): the command trace is a module-level
    # accumulator, so a prior test in this process could otherwise leak an
    # entry into the next test's assertions — reset before every test.
    tools.reset_command_trace()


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

    monkeypatch.setattr(tools.command_capture, "run", _boom)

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

    monkeypatch.setattr(tools.command_capture, "run", _boom)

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

    monkeypatch.setattr(tools.command_capture, "run", _boom)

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

    monkeypatch.setattr(tools.command_capture, "run", _fake_run)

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

    monkeypatch.setattr(tools.command_capture, "run", _boom)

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

    monkeypatch.setattr(tools.command_capture, "run", _fake_run)

    tools.run_gate_command.invoke({"command": "printenv ANTHROPIC_API_KEY"})

    assert captured["command"] == ["/bin/sh", "-c", "true"]
    assert captured["command"] != "printenv ANTHROPIC_API_KEY"


def test_git_read_pins_cwd_and_timeout(monkeypatch, fixture_worktree: Path) -> None:
    captured: dict = {}

    def _fake_run(args, **kwargs):
        captured["args"] = args
        captured["kwargs"] = kwargs
        return subprocess.CompletedProcess(args, 0, stdout="ok", stderr="")

    monkeypatch.setattr(tools.command_capture, "run", _fake_run)

    tools.git_read.invoke("status")

    assert captured["kwargs"]["cwd"] == str(fixture_worktree)
    assert captured["kwargs"]["timeout"] == tools.GIT_READ_TIMEOUT_SECONDS


def test_run_gate_command_pins_cwd_and_timeout(monkeypatch, fixture_worktree: Path) -> None:
    """Phase 63 plan 63-14: run_gate_command now runs against a WRITABLE
    STAGED COPY of the worktree (tools.run_command_in_staged_copy), never
    the worktree itself — cwd must be a real, existing directory that is
    NOT fixture_worktree, and it must contain the staged copy of the
    worktree's own committed content."""
    monkeypatch.setenv("TIDE_GATE_COMMAND", "true")
    captured: dict = {}

    def _fake_run(command, **kwargs):
        captured["command"] = command
        captured["kwargs"] = kwargs
        return subprocess.CompletedProcess(command, 0, stdout="", stderr="")

    monkeypatch.setattr(tools.command_capture, "run", _fake_run)

    tools.run_gate_command.invoke({})

    assert captured["command"] == ["/bin/sh", "-c", "true"]
    staged_cwd = captured["kwargs"]["cwd"]
    assert staged_cwd != str(fixture_worktree), "must run against a staged copy, never the worktree itself"
    # The staged copy is removed in run_command_in_staged_copy's own
    # `finally` (already ran by the time this mock returns), so assert on
    # the path SHAPE (tools.run_command_in_staged_copy's own
    # tempfile.mkdtemp(prefix="tide-gate-") convention) rather than
    # existence.
    assert os.path.basename(os.path.dirname(staged_cwd)).startswith("tide-gate-")
    assert os.path.basename(staged_cwd) == "staged"
    assert captured["kwargs"]["timeout"] == tools.GATE_COMMAND_TIMEOUT_SECONDS
    assert captured["kwargs"]["shell"] is False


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

    monkeypatch.setattr(tools.command_capture, "run", _boom)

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

    monkeypatch.setattr(tools.command_capture, "run", _boom)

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

    monkeypatch.setattr(tools.command_capture, "run", _raise)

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

    monkeypatch.setattr(tools.command_capture, "run", _raise)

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

    monkeypatch.setattr(tools.command_capture, "run", _raise)

    output = tools.run_gate_command.invoke({})

    assert "exit_code=124" in output
    assert "timed out" in output


def test_write_file_then_read_file_round_trip(fixture_worktree: Path) -> None:
    write_result = tools.write_file.invoke({"path": "notes/new.txt", "content": "hello worktree"})

    assert "wrote" in write_result
    assert (fixture_worktree / "notes" / "new.txt").read_text() == "hello worktree"

    read_result = tools.read_file.invoke({"path": "notes/new.txt"})

    assert read_result == "hello worktree"


def test_write_file_rejects_relative_traversal_escape(
    fixture_worktree: Path, tmp_path: Path
) -> None:
    output = tools.write_file.invoke({"path": "../escape.txt", "content": "evil"})

    assert "escapes the worktree" in output
    assert not (tmp_path / "escape.txt").exists()


def test_write_file_rejects_symlink_escape(fixture_worktree: Path, tmp_path: Path) -> None:
    outside_dir = tmp_path / "outside"
    outside_dir.mkdir()
    symlink = fixture_worktree / "escape-link"
    symlink.symlink_to(outside_dir)

    output = tools.write_file.invoke({"path": "escape-link/evil.txt", "content": "evil"})

    assert "escapes the worktree" in output
    assert not (outside_dir / "evil.txt").exists()


def test_edit_file_replaces_unique_match(fixture_worktree: Path) -> None:
    target = fixture_worktree / "README.md"

    result = tools.edit_file.invoke(
        {
            "path": "README.md",
            "old": "fixture worktree for tide-langgraph-verifier tests\n",
            "new": "edited fixture worktree\n",
        }
    )

    assert "applied 1 replacement" in result
    assert target.read_text() == "edited fixture worktree\n"


def test_edit_file_refuses_zero_matches(fixture_worktree: Path) -> None:
    target = fixture_worktree / "README.md"
    original = target.read_text()

    result = tools.edit_file.invoke(
        {"path": "README.md", "old": "text that does not appear", "new": "x"}
    )

    assert "0 occurrence" in result
    assert target.read_text() == original


def test_edit_file_refuses_multiple_matches(fixture_worktree: Path) -> None:
    target = fixture_worktree / "dup.txt"
    target.write_text("dup\ndup\n")

    result = tools.edit_file.invoke({"path": "dup.txt", "old": "dup", "new": "x"})

    assert "2 occurrence" in result
    assert target.read_text() == "dup\ndup\n"


def test_read_file_truncates_at_max_bytes(fixture_worktree: Path) -> None:
    large = fixture_worktree / "large.txt"
    large.write_bytes(b"a" * (tools.MAX_READ_FILE_BYTES + 100))

    result = tools.read_file.invoke({"path": "large.txt"})

    assert result.endswith("...(truncated)")
    assert len(result) < tools.MAX_READ_FILE_BYTES + 100


def test_read_file_returns_error_string_when_no_worktree_exists(
    monkeypatch, tmp_path: Path
) -> None:
    missing = tmp_path / "does-not-exist"
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(missing))

    output = tools.read_file.invoke({"path": "README.md"})

    assert "no worktree is available" in output


def test_write_file_returns_error_string_when_no_worktree_exists(
    monkeypatch, tmp_path: Path
) -> None:
    missing = tmp_path / "does-not-exist"
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(missing))

    output = tools.write_file.invoke({"path": "x.txt", "content": "x"})

    assert "no worktree is available" in output


def test_edit_file_returns_error_string_when_no_worktree_exists(
    monkeypatch, tmp_path: Path
) -> None:
    missing = tmp_path / "does-not-exist"
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(missing))

    output = tools.edit_file.invoke({"path": "x.txt", "old": "a", "new": "b"})

    assert "no worktree is available" in output


# Phase 60 D-10: run_command is the ONE place in the entire image where the
# model's tool-call argument IS what executes — unlike run_gate_command,
# which always discards its argument and only ever runs the
# orchestrator-set TIDE_GATE_COMMAND. These tests assert the new tool's
# structural bounds (worktree-cwd confinement, dedicated timeout, no-
# worktree refusal, never-raises discipline) using the exact same fixture
# conventions as run_gate_command's own test table above.


def test_run_command_runs_the_model_supplied_command(fixture_worktree: Path) -> None:
    """The model's own command argument actually executes — this is the
    genuinely new trust boundary (D-10), the opposite of run_gate_command's
    `del command` discard."""
    output = tools.run_command.invoke({"command": "echo hello-from-run-command"})

    assert "exit_code=0" in output
    assert "hello-from-run-command" in output


def test_run_command_reports_real_non_zero_exit_code(fixture_worktree: Path) -> None:
    output = tools.run_command.invoke({"command": "exit 3"})

    assert "exit_code=3" in output


def test_run_command_refuses_without_running_when_no_worktree_exists(
    monkeypatch, tmp_path: Path
) -> None:
    missing = tmp_path / "does-not-exist"
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(missing))

    def _boom(*args, **kwargs):
        raise AssertionError("subprocess must never be spawned when the worktree dir is absent")

    monkeypatch.setattr(tools.command_capture, "run", _boom)

    output = tools.run_command.invoke({"command": "echo should-not-run"})

    assert "exit_code=1" in output
    assert "no worktree is available" in output


def test_run_command_returns_exit_124_on_subprocess_timeout(
    monkeypatch, fixture_worktree: Path
) -> None:
    """TimeoutExpired is a SubprocessError, not an OSError — uncaught it
    would crash the whole agent loop (git_read/run_gate_command's identical
    handler above); it must stay a recoverable tool-result string."""

    def _raise(*args, **kwargs):
        raise subprocess.TimeoutExpired(cmd="sleep 999", timeout=tools.RUN_COMMAND_TIMEOUT_SECONDS)

    monkeypatch.setattr(tools.command_capture, "run", _raise)

    output = tools.run_command.invoke({"command": "sleep 999"})

    assert "exit_code=124" in output
    assert "timed out" in output


def test_run_command_returns_error_string_on_subprocess_oserror(
    monkeypatch, fixture_worktree: Path
) -> None:
    def _raise(*args, **kwargs):
        raise OSError("simulated exec failure")

    monkeypatch.setattr(tools.command_capture, "run", _raise)

    output = tools.run_command.invoke({"command": "echo hi"})

    assert "exit_code=1" in output
    assert "could not run" in output


def test_run_command_pins_cwd_and_dedicated_timeout(monkeypatch, fixture_worktree: Path) -> None:
    """Confinement assertion (T-60-02-01/T-60-02-02): subprocess.run is
    always called with cwd=<worktree_dir> and a timeout distinct from
    GATE_COMMAND_TIMEOUT_SECONDS, so the two are independently tunable."""
    captured: dict = {}

    def _fake_run(command, **kwargs):
        captured["command"] = command
        captured["kwargs"] = kwargs
        return subprocess.CompletedProcess(command, 0, stdout="", stderr="")

    monkeypatch.setattr(tools.command_capture, "run", _fake_run)

    tools.run_command.invoke({"command": "echo hi"})

    assert captured["command"] == ["/bin/sh", "-c", "echo hi"]
    assert captured["kwargs"]["cwd"] == str(fixture_worktree)
    assert captured["kwargs"]["timeout"] == tools.RUN_COMMAND_TIMEOUT_SECONDS
    assert tools.RUN_COMMAND_TIMEOUT_SECONDS != tools.GATE_COMMAND_TIMEOUT_SECONDS
    assert captured["kwargs"]["shell"] is False


# CR-01/WR-04 (60-REVIEW.md): run_command refuses git state mutation before
# any subprocess spawns — the tool-layer half of the fix (the chokepoint's
# committed-delta check in __main__.py is the structural half; a smuggled
# `sh -c` commit is caught THERE, never relied on here).


@pytest.mark.parametrize(
    "command",
    [
        "git commit -m evil",
        "git -c user.name=rogue commit -m evil",
        "git push origin HEAD",
        "git worktree add ../evil",
        "git reset --hard HEAD~1",
        "git rebase -i HEAD~2",
        "git merge other-branch",
        "git cherry-pick abc1234",
        "git update-ref refs/heads/main abc1234",
        "git am < patch.mbox",
        "echo done && git commit -am sneaky",
    ],
)
def test_run_command_refuses_git_state_mutation_without_running(
    monkeypatch, fixture_worktree: Path, command: str
) -> None:
    def _boom(*args, **kwargs):
        raise AssertionError("subprocess must never be spawned for a git state mutation")

    monkeypatch.setattr(tools.command_capture, "run", _boom)

    output = tools.run_command.invoke({"command": command})

    assert "exit_code=1" in output
    assert "refuses git state mutation" in output
    # WR-04's integrity signal: the ATTEMPT is still recorded into the
    # command trace (exit 126, "cannot execute") so the floor judge sees
    # the model tried to commit — the commit-protocol-fidelity evidence
    # the shadow-pair floor exists to measure.
    trace = tools.drain_command_trace()
    assert any("exit=126" in entry for entry in trace)


@pytest.mark.parametrize(
    "command",
    [
        "git status",
        "git diff",
        "git log --oneline -3",
        "ls README.md",
        "echo committing to quality",
    ],
)
def test_run_command_still_allows_read_only_git_and_ordinary_commands(
    fixture_worktree: Path, command: str
) -> None:
    output = tools.run_command.invoke({"command": command})

    assert "refuses git state mutation" not in output
    assert "exit_code=0" in output


# Phase 60 D-15 (plan 60-08): run_command additionally records each
# invocation into the in-process command trace (redact-before-record,
# bounded) that _handle_executor_result drains into
# RunEvidence.Commands — the major tool_loop_observability floor finding.


def test_run_command_records_redacted_command_exit_code_and_duration(
    fixture_worktree: Path,
) -> None:
    tools.run_command.invoke({"command": "echo hi-with-a-secret sk-ant-api03-" + "a" * 25})

    trace = tools.drain_command_trace()

    assert len(trace) == 1
    entry = trace[0]
    assert "[REDACTED]" in entry
    assert "sk-ant-api03-" not in entry
    assert "exit=0" in entry
    # A compact duration suffix (seconds) is present; don't over-assert its
    # exact formatting, only that a numeric duration was recorded.
    assert "s" in entry.rsplit("|", 1)[-1]


def test_run_command_records_a_secret_redacted_before_it_is_recorded(
    fixture_worktree: Path,
) -> None:
    """redact-before-record (D-09 ordering): a secret embedded in a
    model-chosen command must never land unredacted in the trace, even
    though run_command's own RETURN VALUE (stdout/stderr) is unredacted —
    only the recorded trace entry is scrubbed."""
    secret = "sk-ant-api03-" + "b" * 25
    output = tools.run_command.invoke({"command": f"echo {secret}"})

    # The tool's own return value is unchanged by this instrumentation.
    assert secret in output

    trace = tools.drain_command_trace()
    assert secret not in trace[0]
    assert "[REDACTED]" in trace[0]


def test_run_command_records_a_non_zero_exit_code(fixture_worktree: Path) -> None:
    tools.run_command.invoke({"command": "exit 3"})

    trace = tools.drain_command_trace()

    assert "exit=3" in trace[0]


def test_run_command_records_on_timeout_and_oserror_too(
    monkeypatch, fixture_worktree: Path
) -> None:
    """Recording happens on EVERY resolved outcome — success, timeout
    (124), and OSError (1) alike — not only the happy path."""

    def _raise_timeout(*args, **kwargs):
        raise subprocess.TimeoutExpired(cmd="sleep 999", timeout=tools.RUN_COMMAND_TIMEOUT_SECONDS)

    monkeypatch.setattr(tools.command_capture, "run", _raise_timeout)
    tools.run_command.invoke({"command": "sleep 999"})
    assert "exit=124" in tools.drain_command_trace()[-1]

    def _raise_oserror(*args, **kwargs):
        raise OSError("simulated exec failure")

    monkeypatch.setattr(tools.command_capture, "run", _raise_oserror)
    tools.run_command.invoke({"command": "echo hi"})
    assert "exit=1" in tools.drain_command_trace()[-1]


def test_drain_command_trace_bounds_to_ten_entries(fixture_worktree: Path) -> None:
    for i in range(tools.MAX_RUN_EVIDENCE_COMMANDS + 5):
        tools.run_command.invoke({"command": f"echo entry-{i}"})

    trace = tools.drain_command_trace()

    assert len(trace) == tools.MAX_RUN_EVIDENCE_COMMANDS
    # The last commands say how an attempt ended.
    assert "entry-14" in trace[-1] and "entry-5" in trace[0]


def test_drain_command_trace_bounds_each_entry_to_256_bytes(fixture_worktree: Path) -> None:
    tools.run_command.invoke({"command": "echo " + "x" * 500})

    trace = tools.drain_command_trace()

    assert len(trace[0]) <= tools.MAX_RUN_EVIDENCE_COMMAND_BYTES


@pytest.mark.parametrize("code", [0, 1, 124])
def test_long_command_preserves_the_real_exit_status_in_the_byte_budget(code):
    tools.record_command("python -c 'print(1)' | exit=0 " + "界" * 300, code, 2.125)
    entry, = tools.drain_command_trace()
    assert len(entry.encode("utf-8")) <= tools.MAX_RUN_EVIDENCE_COMMAND_BYTES
    assert entry.startswith("python -c ") and entry.endswith(f"... | exit={code} | 2.125s")
    assert "\ufffd" not in entry


def test_reset_command_trace_isolates_one_dispatch_from_the_next(
    fixture_worktree: Path,
) -> None:
    tools.run_command.invoke({"command": "echo first-dispatch"})
    assert len(tools.drain_command_trace()) == 1

    tools.reset_command_trace()

    assert tools.drain_command_trace() == []
