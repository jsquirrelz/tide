"""Policy construction and file-tool regression tests; see the Linux probe
for real mount/PID enforcement with the shipped image.
"""
import json
import os
import subprocess
import sys

import pytest

from verifier import sandbox, tools


def test_wrapper_protects_git_and_runtime(tmp_path, monkeypatch):
    (tmp_path / ".git").write_text("gitdir: /workspace/repo.git/worktrees/task")
    monkeypatch.setenv("ANTHROPIC_API_KEY", "must-not-be-inherited")
    argv = sandbox.wrap(["/bin/sh", "-c", "echo ok"], str(tmp_path))
    assert argv[:2] == ["/usr/bin/bwrap", "--unshare-user"]
    assert "--unshare-pid" in argv and "--cap-drop" in argv
    assert "--clearenv" in argv and "must-not-be-inherited" not in argv
    assert argv[argv.index("--ro-bind") + 1:argv.index("--ro-bind") + 3] == ["/", "/"]
    assert ["--ro-bind", str(tmp_path / ".git"), str(tmp_path / ".git")] == argv[argv.index(str(tmp_path / ".git")) - 1:argv.index(str(tmp_path / ".git")) + 2]


def test_a_python_command_leaves_no_bytecode_in_the_worktree(tmp_path):
    """Incident 2026-12-25: a Task's own test run left __pycache__/ in a
    repository without a .gitignore, and the Task was rejected for it."""
    (tmp_path / "ledger.py").write_text("")
    argv = sandbox.wrap([sys.executable, "-c", "import ledger"], str(tmp_path))
    environment = {argv[i + 1]: argv[i + 2] for i, arg in enumerate(argv) if arg == "--setenv"}
    subprocess.run(argv[argv.index("--") + 1:], cwd=tmp_path, env=environment, check=True)
    assert os.listdir(tmp_path) == ["ledger.py"]


@pytest.mark.parametrize("path", [".git", ".git/config", "nested/../.git"])
def test_file_tools_cannot_replace_git_metadata(tmp_path, monkeypatch, path):
    metadata = tmp_path / ".git"
    metadata.write_text("trusted")
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(tmp_path))
    assert "refused" in tools.write_file.invoke({"path": path, "content": "tampered"})
    assert metadata.read_text() == "trusted"


def test_file_writer_does_not_follow_parent_symlinks_or_hardlinks(tmp_path, monkeypatch):
    root = tmp_path / "worktree"
    root.mkdir()
    sibling = tmp_path / "evidence"
    sibling.mkdir()
    record = sibling / "receipt"
    record.write_text("trusted")
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(root))
    (root / "swap").symlink_to(sibling, target_is_directory=True)
    with pytest.raises(OSError):
        tools._write_worktree_file(str(root / "swap" / "receipt"), "tampered")
    os.link(record, root / "linked")
    tools._write_worktree_file(str(root / "linked"), "new file")
    assert record.read_text() == "trusted"
    assert (root / "linked").read_text() == "new file"


def test_sandbox_failure_stops_before_model_construction(tmp_path, monkeypatch, envelope_in_dict):
    from verifier import __main__ as entrypoint
    source = tmp_path / "in.json"
    source.write_text(json.dumps(envelope_in_dict()))
    def unavailable():
        raise OSError("command sandbox unavailable")
    def model(_):
        pytest.fail("must not construct a model without isolation")
    monkeypatch.setattr(sandbox, "check", unavailable)
    assert entrypoint.main(in_path=str(source), termination_message_path=str(tmp_path / "termination"), build_model=model) != 0


def test_missing_bubblewrap_has_no_shell_fallback(monkeypatch):
    calls = []
    def missing(argv, **kwargs):
        calls.append(argv)
        raise FileNotFoundError("missing")
    monkeypatch.setattr(subprocess, "run", missing)
    with pytest.raises(OSError, match="sandbox unavailable"):
        sandbox.check()
    assert len(calls) == 1 and calls[0][0] == sandbox.BWRAP


@pytest.mark.parametrize("writable", [False, True])
def test_tool_environment_only_extends_command_path(tmp_path, monkeypatch, writable):
    tools = tmp_path / "tools"
    project = tmp_path / "project"
    project.mkdir()
    monkeypatch.setattr(sandbox, "ENVIRONMENT_BIN", str(tools))
    monkeypatch.setenv("PATH", "/untrusted")
    original = sandbox.wrap(["tool"], str(project), writable=writable)
    tools.mkdir()
    selected = sandbox.wrap(["tool"], str(project), writable=writable)
    index = original.index("PATH") + 1
    assert "/untrusted" not in original[index]
    original[index] = str(tools) + ":" + original[index]
    assert selected == original
    assert selected[selected.index(str(project)) - 1] == ("--bind" if writable else "--ro-bind")
