"""Unfinished work of an executor, kept where its next attempt can start from it.

A checkpoint is one commit on the attempt's start commit with the declared files
as they are now. The worker makes it with Git alone: it asks no model, and it
touches neither the worktree, its index nor its branch. A private reference names
the last one, refs/tide/task-progress/<Task>/<attempt>, so an attempt keeps one
commit whatever happens to its process.

It is no result. Nothing integrates it, and no check has seen it. The controller
reads the reference again after the Job stopped and refuses a commit that is not
exactly this (internal/stage/task_progress.go).

Not a LangChain tool, for the reason that verifier/commit.py gives.
"""

from __future__ import annotations

import hashlib
import os
import re
import stat
import subprocess
import tempfile
from collections.abc import Callable
from typing import Any

from verifier import commit, run_budget

# Edits come in quick rounds. Within this time only the end of the run saves.
MIN_SECONDS_BETWEEN = 30
MAX_FILES = 1000
MAX_BYTES = 32 * 1024 * 1024  # of one checkpoint
# Each save leaves the files of the last one behind as unreachable objects.
MAX_WRITTEN_BYTES = 128 * 1024 * 1024
GIT_SECONDS = 15

# Only what cannot be anything else. A test may well hold a made-up token or key.
_CREDENTIALS = re.compile(
    rb"(?<![A-Za-z0-9_-])(?:sk-ant-(?:api|oat)\d\d-[A-Za-z0-9_-]{40,}|gh[pousr]_[A-Za-z0-9]{36}|github_pat_[A-Za-z0-9_]{50,}"
    rb"|(?:AKIA|ASIA)(?![A-Z0-9]*EXAMPLE)[A-Z0-9]{16})(?![A-Za-z0-9])")


class _Refused(Exception):
    """The worktree holds something that no checkpoint may."""


def reference(task_uid: str, attempt_id: str) -> str:
    """pkg/dispatch.TaskProgressReference."""
    owner, attempt = (hashlib.sha256(name.encode()).hexdigest() for name in (task_uid, attempt_id))
    return f"refs/tide/task-progress/{owner}/{attempt}"


class Progress:
    """The checkpoints of one attempt."""

    def __init__(self, worktree: str, task_uid: str, attempt_id: str, declared: list[str], touched: Callable[[], bool], secrets: list[str]) -> None:
        """touched says whether a tool that can write ran since it was last asked."""
        self.worktree, self.declared, self.touched = worktree, declared, touched
        self.reference = reference(task_uid, attempt_id)
        self.attempt_id = attempt_id
        self.secrets = [secret.encode() for secret in secrets if len(secret) >= 16]
        self.start = commit.worktree_head_sha(worktree)
        self.saved: dict[str, Any] = {}
        self.problem = ""
        self.idle = 0
        self._seen = self._look()
        self._tree = self._git("rev-parse", self.start + "^{tree}")
        self._first_tree, self._pending, self._last, self._written = self._tree, False, float("-inf"), 0

    def _git(self, *args: str, index: str = "", stdin: bytes = b"") -> str:
        environment = {**os.environ, "GIT_OPTIONAL_LOCKS": "0", **({"GIT_INDEX_FILE": index} if index else {})}
        try:
            done = subprocess.run(  # noqa: S603 — fixed argv, no shell
                ["git", "--literal-pathspecs", "-C", self.worktree, *args], input=stdin, env=environment, capture_output=True, timeout=GIT_SECONDS, check=False)
        except (OSError, subprocess.TimeoutExpired) as exc:
            raise commit.CommitError(f"git {args[0]}: {exc}") from exc
        if done.returncode:
            raise commit.CommitError(f"git {args[0]} exited {done.returncode}: {done.stderr.decode(errors='replace').strip()[:300]}")
        return done.stdout.decode("utf-8", "surrogateescape").rstrip("\n")

    def _status(self) -> list[str]:
        """The declared files that differ from the start commit, as git status names them."""
        if not self.declared:
            return []
        status = self._git("status", "--porcelain=v1", "-z", "--untracked-files=all", "--no-renames", "--", *self.declared)
        return [entry for entry in status.split("\0") if entry]

    def _look(self) -> list[tuple]:
        seen = []
        for entry in self._status():
            try:
                found = os.lstat(os.path.join(self.worktree, entry[3:]))
                seen.append((entry, found.st_mtime_ns, found.st_size))
            except OSError:
                seen.append((entry,))
        return seen

    def state(self) -> list[tuple] | None:
        """The declared files as they are now, to compare with a later look, or nothing."""
        try:
            return self._look()
        except commit.CommitError:
            return None

    def _changed(self) -> bool:
        """Whether the declared files changed since this was last asked."""
        if not self.touched():
            return False
        try:
            seen = self._look()
        except commit.CommitError:
            self._pending = True
            return True
        changed, self._seen = seen != self._seen, seen
        self._pending = self._pending or changed
        return changed

    def after_round(self) -> int:
        """Save what the round did. Returns the rounds in a row that did nothing
        to the declared files, whichever tool they used."""
        self.idle = 0 if self._changed() else self.idle + 1
        self.save()
        return self.idle

    def _changed_files(self) -> tuple[list[str], int]:
        """The declared files that differ from the start commit, and their size."""
        paths = [entry[3:] for entry in self._status()]
        if len(paths) > MAX_FILES:
            raise _Refused(f"{len(paths)} files changed, more than {MAX_FILES}")
        size = 0
        for path in paths:
            full = os.path.join(self.worktree, path)
            try:
                entry = os.lstat(full)
            except FileNotFoundError:
                continue  # deleted
            if not stat.S_ISREG(entry.st_mode):
                raise _Refused(f"{path!r} is not a regular file")
            size += entry.st_size
            if size > MAX_BYTES:
                raise _Refused(f"the changed files hold more than {MAX_BYTES} bytes")
            with open(full, "rb") as file:
                content = file.read()
            if _CREDENTIALS.search(content) or any(secret in content for secret in self.secrets):
                raise _Refused(f"{path!r} holds what looks like a credential")
        return paths, size

    def save(self, *, final: bool = False) -> None:
        """Keep the declared files as they are now, unless nothing changed. Never
        raises: a run must not end because its checkpoint failed."""
        if final:
            self._changed()
        if not self._pending or not final and (run_budget.now() - self._last < MIN_SECONDS_BETWEEN or self._written > MAX_WRITTEN_BYTES):
            return
        try:
            with run_budget.uninterrupted():
                self._save()
                self.problem, self._pending = "", False
        except _Refused as exc:
            self.problem = str(exc)
        except (commit.CommitError, OSError) as exc:
            self.problem = f"could not be written: {exc}"
        self._last = run_budget.now()

    def _save(self) -> None:
        paths, size = self._changed_files()
        with tempfile.TemporaryDirectory(prefix="tide-checkpoint-") as directory:
            index = os.path.join(directory, "index")
            self._git("read-tree", self.start, index=index)
            names = b"".join(path.encode("utf-8", "surrogateescape") + b"\0" for path in paths)
            self._git("update-index", "--add", "--remove", "-z", "--stdin", index=index, stdin=names)
            tree = self._git("write-tree", index=index)
        self._written += size
        if tree == self._tree:
            return
        if tree == self._first_tree:
            self._git("update-ref", "-d", self.reference)
            self._tree, self.saved = tree, {}
            return
        name, email = commit.agent_identity()
        made = self._git("-c", "user.name=" + name, "-c", "user.email=" + email, "commit-tree", tree, "-p", self.start,
                         "-m", f"tide: unfinished work of {self.attempt_id}\n\nNot checked and not accepted.")
        self._git("update-ref", self.reference, made)
        self._tree = tree
        self.saved = {"commit": made, "savedAtSeconds": round(run_budget.current().elapsed(), 1), "files": len(paths), "bytes": size,
                      "saves": self.saved.get("saves", 0) + 1}
