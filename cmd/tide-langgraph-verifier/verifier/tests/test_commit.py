"""Tests for verifier.commit — Phase 57 MIG-01/D-08's deterministic,
non-agentic post-loop commit wrapper."""

from __future__ import annotations

import subprocess
from pathlib import Path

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
