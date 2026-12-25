"""Tests for verifier.commit — Phase 57 MIG-01/D-08's deterministic,
non-agentic post-loop commit wrapper."""

from __future__ import annotations

import subprocess
import sys
from pathlib import Path

import pytest

from verifier import commit


def _run_git(args: list[str], cwd: Path) -> str:
    result = subprocess.run(
        ["git", "-C", str(cwd)] + args,
        capture_output=True,
        text=True,
        check=True,
        timeout=30,
    )
    return result.stdout


def _init_repo(tmp_path: Path) -> Path:
    repo = tmp_path / "repo"
    repo.mkdir()
    _run_git(["init"], repo)
    _run_git(["config", "user.name", "seed"], repo)
    _run_git(["config", "user.email", "seed@example.invalid"], repo)
    (repo / "README.md").write_text("seed\n")
    _run_git(["add", "README.md"], repo)
    _run_git(["commit", "-m", "seed commit"], repo)
    return repo


def test_commit_worktree_dirty_repo_uses_compiled_default_identity(
    tmp_path: Path, monkeypatch
) -> None:
    monkeypatch.delenv("TIDE_AGENT_NAME", raising=False)
    monkeypatch.delenv("TIDE_AGENT_EMAIL", raising=False)
    repo = _init_repo(tmp_path)
    (repo / "new.txt").write_text("authored content\n")

    sha, is_empty = commit.commit_worktree(str(repo), "task-uid-1")

    assert is_empty is False
    assert sha
    author_name = _run_git(["log", "-1", "--format=%an"], repo).strip()
    author_email = _run_git(["log", "-1", "--format=%ae"], repo).strip()
    assert author_name == commit.DEFAULT_AGENT_NAME
    assert author_email == commit.DEFAULT_AGENT_EMAIL
    subject = _run_git(["log", "-1", "--format=%s"], repo).strip()
    assert subject == "tide: task task-uid-1 authored"


def test_commit_worktree_honors_env_identity_override(tmp_path: Path, monkeypatch) -> None:
    monkeypatch.setenv("TIDE_AGENT_NAME", "Custom Agent")
    monkeypatch.setenv("TIDE_AGENT_EMAIL", "custom@example.invalid")
    repo = _init_repo(tmp_path)
    (repo / "new.txt").write_text("authored content\n")

    sha, is_empty = commit.commit_worktree(str(repo), "task-uid-2")

    assert is_empty is False
    assert sha
    author_name = _run_git(["log", "-1", "--format=%an"], repo).strip()
    author_email = _run_git(["log", "-1", "--format=%ae"], repo).strip()
    assert author_name == "Custom Agent"
    assert author_email == "custom@example.invalid"


def test_commit_worktree_empty_string_env_falls_back_to_default(
    tmp_path: Path, monkeypatch
) -> None:
    monkeypatch.setenv("TIDE_AGENT_NAME", "")
    monkeypatch.setenv("TIDE_AGENT_EMAIL", "")
    repo = _init_repo(tmp_path)
    (repo / "new.txt").write_text("authored content\n")

    commit.commit_worktree(str(repo), "task-uid-3")

    author_name = _run_git(["log", "-1", "--format=%an"], repo).strip()
    author_email = _run_git(["log", "-1", "--format=%ae"], repo).strip()
    assert author_name == commit.DEFAULT_AGENT_NAME
    assert author_email == commit.DEFAULT_AGENT_EMAIL


def test_commit_worktree_clean_repo_is_empty_noop(tmp_path: Path) -> None:
    repo = _init_repo(tmp_path)
    count_before = _run_git(["rev-list", "--count", "HEAD"], repo).strip()

    sha, is_empty = commit.commit_worktree(str(repo), "task-uid-4")

    assert is_empty is True
    assert sha == ""
    count_after = _run_git(["rev-list", "--count", "HEAD"], repo).strip()
    assert count_after == count_before


def test_agent_identity_reads_env_independently(monkeypatch) -> None:
    monkeypatch.setenv("TIDE_AGENT_NAME", "Only Name Set")
    monkeypatch.delenv("TIDE_AGENT_EMAIL", raising=False)

    name, email = commit.agent_identity()

    assert name == "Only Name Set"
    assert email == commit.DEFAULT_AGENT_EMAIL


@pytest.mark.parametrize("committed", [False, True], ids=["uncommitted", "committed"])
def test_changed_paths_name_each_file(tmp_path: Path, committed: bool) -> None:
    """The scope check compares these paths with the declared files, so each must
    be one file under its real name. Git shortens a new directory to "dir/",
    quotes a non-ASCII name, and reports a rename as its new name only."""
    repo = _init_repo(tmp_path)
    base = commit.worktree_head_sha(str(repo))
    (repo / "internal" / "new").mkdir(parents=True)
    (repo / "internal" / "new" / "a.go").write_text("package new\n")
    (repo / "internal" / "new" / "b c.go").write_text("package new\n")
    accented = chr(0xE9) + ".md"
    (repo / accented).write_text("accent\n")
    _run_git(["mv", "README.md", "RENAMED.md"], repo)
    if committed:
        _run_git(["add", "-A"], repo)
        _run_git(["commit", "-m", "by the agent"], repo)
        paths = commit.committed_delta_paths(str(repo), base)
    else:
        paths = commit.worktree_diff_paths(str(repo))

    assert sorted(paths) == [
        "README.md", "RENAMED.md", "internal/new/a.go", "internal/new/b c.go", accented,
    ]


def test_changed_file_manifest_keeps_whole_names(tmp_path: Path) -> None:
    repo = _init_repo(tmp_path)
    accented = chr(0xE9) + ".md"
    (repo / "b c.go").write_text("package new\n")
    (repo / accented).write_text("accent\n")
    commit.commit_worktree(str(repo), "task-uid-1")

    files, total = commit.changed_file_manifest(str(repo))

    assert (sorted(files), total) == ([("A", "b c.go"), ("A", accented)], 2)


def test_changed_paths_survive_a_name_that_is_not_utf8(tmp_path: Path, monkeypatch) -> None:
    listing = b"?? bad" + bytes([0xFF]) + b".txt" + bytes([0])
    real_run = subprocess.run

    def run(argv, **kwargs):
        return real_run([sys.executable, "-c", f"import os; os.write(1, {listing!r})"], **kwargs)

    monkeypatch.setattr(commit.subprocess, "run", run)
    assert commit.worktree_diff_paths(str(tmp_path)) == ["bad" + chr(0xFFFD) + ".txt"]
