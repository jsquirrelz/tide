"""Deterministic, non-agentic post-loop commit — the Python port of
internal/harness/commit.go's CommitWorktree.

This module is NOT a LangChain tool (no `tool` decorator from
langchain_core.tools) and MUST NOT become one: the model may never trigger
a commit, and it may never influence the commit's author/committer
identity. This is one level stricter than `tools.run_gate_command`'s "the
model decides WHEN, never WHAT" invariant — here the model decides neither
WHEN (the entrypoint calls this function deterministically after the
agent loop exits, plan 57-08) nor WHAT identity is stamped (read
exclusively from env, below). This module never writes envelopes and
never touches os.environ beyond the two identity reads; the entrypoint
(plan 57-08) is what turns a CommitError into a fail-closed EnvelopeOut.
"""

from __future__ import annotations

import os
import subprocess

# Agent-identity source of truth — mirrors pkg/git/identity.go verbatim
# (DefaultAgentName / DefaultAgentEmail / EnvAgentName / EnvAgentEmail).
# Keeping the literal values byte-identical to the Go original means both
# commit sites (the harness task commit, and this pod-side commit) stamp
# the exact same fallback identity when the env vars are unset.
DEFAULT_AGENT_NAME = "TIDE Agent"
DEFAULT_AGENT_EMAIL = "tide-agent@tideproject.k8s"
ENV_AGENT_NAME = "TIDE_AGENT_NAME"
ENV_AGENT_EMAIL = "TIDE_AGENT_EMAIL"

COMMIT_TIMEOUT_SECONDS = 60


class CommitError(Exception):
    """Raised when a step of the four-step commit sequence fails: a
    non-zero git exit, a subprocess timeout, or an OSError. Carries the
    failing command and its stderr. A plain Exception subclass — this
    module never writes envelopes; the caller (plan 57-08's entrypoint) is
    what turns this into a fail-closed EnvelopeOut."""


def agent_identity() -> tuple[str, str]:
    """Return the (name, email) pair to stamp on a pod-side commit.

    Each field reads its own env var and falls back to the compiled
    default when the var is unset OR empty-string (matching
    pkg/git/identity.go's AgentIdentity: an empty Helm-value default must
    cleanly fall through rather than producing an empty identity). The two
    fields resolve independently.
    """
    name = os.environ.get(ENV_AGENT_NAME) or DEFAULT_AGENT_NAME
    email = os.environ.get(ENV_AGENT_EMAIL) or DEFAULT_AGENT_EMAIL
    return name, email


def _run(argv: list[str]) -> subprocess.CompletedProcess:
    try:
        result = subprocess.run(  # noqa: S603 — fixed argv, no shell
            argv,
            shell=False,
            capture_output=True,
            text=True,
            timeout=COMMIT_TIMEOUT_SECONDS,
            check=False,
        )
    except subprocess.TimeoutExpired as exc:
        raise CommitError(
            f"command {argv!r} timed out after {COMMIT_TIMEOUT_SECONDS}s"
        ) from exc
    except OSError as exc:
        raise CommitError(f"could not run {argv!r}: {exc}") from exc

    if result.returncode != 0:
        raise CommitError(
            f"command {argv!r} exited {result.returncode}: {result.stderr}"
        )
    return result


def ensure_worktree(task_uid: str, branch: str, worktree_dir: str) -> None:
    """Materialize the per-Task linked worktree the agent loop and
    commit_worktree both assume already exists — the Python-side
    counterpart to pkg/git/worktree.go's AddWorktree, called deterministically
    before the agent loop starts (not a LangChain tool, same non-agentic
    discipline as commit_worktree above).

    internal/harness/worktree.go's EnsureWorktree short-circuits (no
    worktree) for any envelope Role other than "executor" — a D-A4
    invariant from plan 03-07, when planners only ever emitted
    children/*.json and never touched the repo. That invariant no longer
    holds for THIS image: agent.ROLE_REGISTRY grants write_file/edit_file
    to role="planner" unconditionally (plan 57-06 D-08), so a planner
    dispatch here is write-capable and needs a real worktree before any
    tool call, not just at the final commit. The CLI subagent's own
    harness-side EnsureWorktree is untouched (a separate Go binary) —
    Claude Code's bash tool access lets it create a worktree ad hoc as an
    agentic action if its prompt calls for one; this image has no such
    escape hatch by design (git "worktree" is deliberately never in
    tools.ALLOWED_GIT_SUBCOMMANDS — Pitfall D), so materialization MUST
    happen here, deterministically.

    Idempotent: a re-call for a task_uid whose worktree_dir already has a
    `.git` entry is a no-op, mirroring EnsureWorktree's own idempotency
    check (safe for a re-spawned Pod after a chaos-resume restart).
    """
    if os.path.exists(os.path.join(worktree_dir, ".git")):
        return
    if not task_uid:
        raise CommitError("ensure_worktree: empty task_uid")
    if not branch:
        raise CommitError("ensure_worktree: empty branch")

    workspace_root = os.environ.get("TIDE_WORKSPACE_ROOT", "/workspace")
    repo_path = os.path.join(workspace_root, "repo.git")
    if not os.path.isdir(repo_path):
        raise CommitError(
            f"ensure_worktree: bare repo at {repo_path} missing — Project clone must complete first"
        )

    task_branch = "tide/wt-" + task_uid
    _run(["git", "-C", repo_path, "worktree", "add", "-b", task_branch, worktree_dir, branch])


def commit_worktree(worktree_dir: str, task_uid: str) -> tuple[str, bool]:
    """Stage and commit all changes in worktree_dir under the TIDE agent
    identity. Returns (head_sha, is_empty).

    Mirrors CommitWorktree's four-step sequence exactly:
      1. `git -C <dir> status --porcelain` — empty stdout means no diff;
         returns ("", True) immediately with NO commit created.
      2. `git -C <dir> add -A`.
      3. `git -c user.name=<name> -c user.email=<email> -C <dir> commit
         -m "tide: task <task_uid> authored"` — the -c flags MUST precede
         -C and the subcommand, exactly as the Go original documents.
      4. `git -C <dir> rev-parse HEAD` → returns (sha, False).
    """
    status = _run(["git", "-C", worktree_dir, "status", "--porcelain"])
    if status.stdout.strip() == "":
        return "", True

    _run(["git", "-C", worktree_dir, "add", "-A"])

    name, email = agent_identity()
    message = f"tide: task {task_uid} authored"
    # -c flags MUST precede -C and the subcommand, exactly as
    # internal/harness/commit.go documents.
    _run(
        [
            "git",
            "-c", "user.name=" + name,
            "-c", "user.email=" + email,
            "-C", worktree_dir,
            "commit", "-m", message,
        ]
    )

    head = _run(["git", "-C", worktree_dir, "rev-parse", "HEAD"])
    return head.stdout.strip(), False
