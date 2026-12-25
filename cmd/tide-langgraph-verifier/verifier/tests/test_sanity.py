"""Sanity checks that the shared fixtures build correctly.

Ensures the suite collects >=1 test this wave (VALIDATION.md Wave 0
requirement) and gives every downstream plan a template for using
`fixture_worktree` / `envelope_in_dict`.
"""

from __future__ import annotations

import subprocess
from pathlib import Path
from typing import Any, Callable

from verifier.tests.conftest import API_VERSION, FIXTURE_BASE_BRANCH, FIXTURE_TASK_BRANCH, KIND_TASK_ENVELOPE_IN


def test_fixture_worktree_builds_a_committed_git_repo(fixture_worktree: Path) -> None:
    assert (fixture_worktree / ".git").is_dir()
    assert (fixture_worktree / "README.md").is_file()

    log = subprocess.run(
        ["git", "-C", str(fixture_worktree), "log", "--oneline"],
        capture_output=True,
        text=True,
        check=True,
    )
    assert log.stdout.strip() != ""


def test_fixture_worktree_copies_are_independent(
    fixture_worktree: Path, _fixture_worktree_template: Path
) -> None:
    def git(repo: Path, *args: str) -> str:
        return subprocess.run(
            ["git", "-C", str(repo), *args], capture_output=True, text=True, check=True
        ).stdout.strip()

    assert fixture_worktree != _fixture_worktree_template
    assert git(fixture_worktree, "rev-parse", "--abbrev-ref", "HEAD") == FIXTURE_TASK_BRANCH
    assert git(fixture_worktree, "rev-parse", FIXTURE_BASE_BRANCH) == git(fixture_worktree, "rev-parse", "HEAD")
    assert git(fixture_worktree, "status", "--porcelain") == ""

    (fixture_worktree / "README.md").write_text("changed by one test\n")
    git(fixture_worktree, "commit", "-qam", "test-local commit")

    assert git(_fixture_worktree_template, "rev-list", "--count", "HEAD") == "1"
    assert git(_fixture_worktree_template, "status", "--porcelain") == ""


def test_envelope_in_dict_builds_a_valid_task_envelope_in(
    envelope_in_dict: Callable[..., dict[str, Any]],
) -> None:
    envelope = envelope_in_dict()

    assert envelope["apiVersion"] == API_VERSION
    assert envelope["kind"] == KIND_TASK_ENVELOPE_IN
    assert envelope["provider"]["vendor"] == "anthropic"


def test_envelope_in_dict_accepts_overrides(
    envelope_in_dict: Callable[..., dict[str, Any]],
) -> None:
    envelope = envelope_in_dict(role="planner", level="stage")

    assert envelope["role"] == "planner"
    assert envelope["level"] == "stage"
    # Overrides must not clobber the discriminator fields.
    assert envelope["apiVersion"] == API_VERSION


def test_the_image_copies_every_worker_module():
    """The Dockerfile lists the shipped modules one by one, and these tests
    import from the source tree, so an unlisted module fails only in the image."""
    root = Path(__file__).parents[2]
    dockerfile = (root / "Dockerfile").read_text()
    modules = sorted(path.name for path in (root / "verifier").glob("*.py"))
    assert modules
    assert [name for name in modules if f"cmd/tide-langgraph-verifier/verifier/{name}" not in dockerfile] == []
