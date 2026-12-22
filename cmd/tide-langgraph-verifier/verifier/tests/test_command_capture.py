"""Real subprocess regressions; mount isolation is proved by the Linux probe."""
import os
import subprocess
import sys
import time

import pytest

from verifier import tools


@pytest.mark.parametrize("stream", ["stdout", "stderr", "both"])
def test_noisy_command_fails_with_bounded_output(tmp_path, monkeypatch, stream):
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(tmp_path))
    target = {"stdout": "1", "stderr": "2", "both": "1; echo noisy >&2"}[stream]
    output = tools.run_command.invoke({"command": f"while :; do echo noisy >&{target}; done"})
    assert "exit_code=125" in output
    assert "output limit exceeded" in output
    assert len(output.encode()) < 1_050_000


def test_staged_gate_overflow_cannot_pass(tmp_path):
    code, output = tools.run_command_in_staged_copy("head -c 2097152 /dev/zero", str(tmp_path), 3)
    assert code == 125 and "output limit exceeded" in output


def test_git_read_overflow_is_explicit(tmp_path, monkeypatch):
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(tmp_path))
    subprocess.run(["git", "init", "-q", str(tmp_path)], check=True)
    (tmp_path / "large").write_bytes(b"x" * 2097152)
    subprocess.run(["git", "add", "large"], cwd=tmp_path, check=True)
    result = tools.git_read.invoke("diff --cached")
    assert "output limit exceeded" in result


def test_capture_handles_binary_and_exact_limit(tmp_path):
    from verifier.command_capture import run, OUTPUT_LIMIT_BYTES
    result = run([sys.executable, "-c", f"import os; os.write(1, b'x' * {OUTPUT_LIMIT_BYTES})"], cwd=str(tmp_path), timeout=5)
    assert result.returncode == 0 and len(result.stdout) == OUTPUT_LIMIT_BYTES
    result = run([sys.executable, "-c", "import os; os.write(2,b'\\xff')"], cwd=str(tmp_path), timeout=5)
    assert result.returncode == 0 and result.stderr == "\ufffd"


def test_timeout_cleans_child_holding_pipes(tmp_path):
    from verifier.command_capture import run
    marker = tmp_path / "survived"
    started = time.monotonic()
    with pytest.raises(subprocess.TimeoutExpired):
        run(["/bin/sh", "-c", f"(sleep 1; touch {marker}) & wait"], cwd=str(tmp_path), timeout=0.1)
    assert time.monotonic() - started < 1
    time.sleep(1.1)
    assert not marker.exists()


def test_closed_pipes_do_not_disable_timeout(tmp_path):
    from verifier.command_capture import run
    with pytest.raises(subprocess.TimeoutExpired):
        run(["/bin/sh", "-c", "exec 1>&- 2>&-; sleep 5"], cwd=str(tmp_path), timeout=0.1)


def test_capture_survives_a_group_that_refuses_signals_after_exit(tmp_path, monkeypatch):
    """macOS answers killpg with EPERM, not ESRCH, while a finished group is
    still being torn down; the command's real exit status must survive it."""
    from verifier import command_capture

    def refuse(pgid, sig):
        raise PermissionError(1, "Operation not permitted")

    monkeypatch.setattr(command_capture.os, "killpg", refuse)
    result = command_capture.run(["/bin/sh", "-c", "echo done; exit 3"], cwd=str(tmp_path), timeout=5)
    assert result.returncode == 3 and result.stdout == "done\n"
