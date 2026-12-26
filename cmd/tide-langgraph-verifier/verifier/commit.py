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
            encoding="utf-8",
            errors="replace",  # a file name need not be UTF-8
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

    __main__.main calls it only for a write-capable dispatch
    (EnvelopeIn.is_repo_write_capable, i.e. an executor), which needs a
    real worktree before any tool call, not just at the final commit. A
    Stage planner and every verifier stay read-only-of-repo (D-A4). This
    image has no agentic way to create a worktree by design (git
    "worktree" is deliberately never in tools.ALLOWED_GIT_SUBCOMMANDS —
    Pitfall D), so materialization MUST happen here, deterministically.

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
      1. `git -C <dir> status --porcelain=v1` — empty stdout means no diff;
         returns ("", True) immediately with NO commit created (the `=v1`
         pin mirrors [worktree_diff_paths], IN-02).
      2. `git -C <dir> add -A`.
      3. `git -c user.name=<name> -c user.email=<email> -C <dir> commit
         -m "tide: task <task_uid> authored"` — the -c flags MUST precede
         -C and the subcommand, exactly as the Go original documents.
      4. `git -C <dir> rev-parse HEAD` → returns (sha, False).
    """
    status = _run(["git", "-C", worktree_dir, "status", "--porcelain=v1"])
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


def worktree_diff_paths(worktree_dir: str) -> list[str]:
    """Return the repo-relative paths with uncommitted changes in
    worktree_dir — staged, unstaged, and untracked — read via `git status
    --porcelain=v1` BEFORE any commit is made.

    Phase 60 MIG-05/D-11: `__main__.py`'s executor branch calls this BEFORE
    [commit_worktree] so its DeclaredOutputPaths commit chokepoint can
    reject fail-closed on a scope violation before anything lands, and so
    an empty result here can be classified as an empty-diff failure without
    creating (and then having to notice) an empty commit. This is the
    UNCOMMITTED half of the chokepoint only — commits the agent smuggled
    onto the branch mid-loop are invisible to `git status` and are covered
    by [committed_delta_paths] (CR-01, 60-REVIEW.md). The `=v1` pin
    (IN-02) decouples the parse below from any status.short/porcelain-v2
    git config the image might ever grow: v1's short format is a fixed
    2-character status code, a single space, then the path.

    Every path is one file under its real name, because the caller compares
    it with the declared files: a new directory is listed file by file, `-z`
    leaves names unquoted, and a rename reports both the old and the new path.
    """
    status = _run(
        ["git", "-C", worktree_dir, "status", "--porcelain=v1", "-z",
         "--untracked-files=all", "--no-renames"]
    )
    return [entry[3:] for entry in status.stdout.split("\0") if entry]


def worktree_manifest(worktree_dir: str, base_sha: str) -> tuple[list[tuple[str, str]], int]:
    """[changed_file_manifest] for work that has no commit: every file that
    differs from base_sha, whether it was committed since or not."""
    fields = _run(
        ["git", "-C", worktree_dir, "diff", "--name-status", "-z", "--no-renames", base_sha]
    ).stdout.split("\0")
    files = list(zip(fields[::2], fields[1::2]))
    untracked = _run(["git", "-C", worktree_dir, "ls-files", "--others", "--exclude-standard", "-z"])
    files += [("A", path) for path in untracked.stdout.split("\0") if path]
    return [(status, path[:MAX_CHANGED_FILE_PATH_BYTES]) for status, path in files[:MAX_CHANGED_FILES]], len(files)


def worktree_head_sha(worktree_dir: str) -> str:
    """Return worktree_dir's current HEAD SHA — read BEFORE [commit_worktree]
    so the executor chokepoint can tell whether the agent created commits
    during the loop (HEAD != base) without re-running rev-parse inline."""
    return _run(["git", "-C", worktree_dir, "rev-parse", "HEAD"]).stdout.strip()


def worktree_base_sha(worktree_dir: str, branch: str) -> str:
    """Resolve the commit this worktree was checked out FROM — the anchor of
    the CR-01 committed-delta scope check (60-REVIEW.md).

    `branch` is the envelope's manager-authored base branch ([ensure_worktree]
    created the task branch from it), never a model-supplied value. The base
    is `git merge-base <branch> HEAD`, not `git rev-parse <branch>`: if the
    base branch advanced concurrently mid-dispatch, merge-base still yields
    the fork point this worktree actually started from, while a plain
    rev-parse would mis-anchor the delta at the branch's NEW tip.

    Fail-closed: an empty branch (or an unresolvable ref) raises CommitError
    — the chokepoint must never silently degrade to the uncommitted-only
    check CR-01 proved bypassable.
    """
    if not branch:
        raise CommitError(
            "worktree_base_sha: empty branch — cannot anchor the DeclaredOutputPaths scope check"
        )
    return _run(["git", "-C", worktree_dir, "merge-base", branch, "HEAD"]).stdout.strip()


def committed_delta_paths(worktree_dir: str, base_sha: str) -> list[str]:
    """Return the repo-relative paths changed by commits the worktree branch
    carries beyond base_sha — the COMMITTED half of the CR-01 chokepoint
    (60-REVIEW.md): a model-driven `git commit` routed through run_command
    (or any smuggled shell) hides its paths from `git status --porcelain`,
    but not from a base..HEAD tree diff. Rename detection is off, so a
    rename reports BOTH the old and the new path — stricter, fail-closed
    scoping. `-z` leaves names unquoted."""
    result = _run(
        ["git", "-C", worktree_dir, "diff", "--name-only", "-z", "--no-renames", base_sha, "HEAD"]
    )
    return [path for path in result.stdout.split("\0") if path]


def agent_commits(worktree_dir: str, base_sha: str) -> list[str]:
    """Return one "sha subject" line per commit on base_sha..HEAD — the
    commits the AGENT created during the loop (the deterministic
    [commit_worktree] has not run yet at every call site). Used to surface
    WHICH commit introduced a DeclaredOutputPaths violation in the
    fail-closed error (CR-01, 60-REVIEW.md)."""
    result = _run(["git", "-C", worktree_dir, "log", "--format=%h %s", base_sha + "..HEAD"])
    return [line for line in result.stdout.splitlines() if line.strip()]


def reset_to_base(worktree_dir: str, base_sha: str) -> None:
    """Mixed-reset the worktree branch back to base_sha, keeping every file
    change (including changes from agent-created commits) in the working
    tree so [commit_worktree]'s `add -A` stages ALL of it as the ONE
    TIDE-identity commit — WR-04's guarantee (60-REVIEW.md) that no
    model-self-attributed commit ever survives onto the branch, and IN-01's
    guarantee that the post-commit manifest (`git show HEAD`) reflects the
    FULL dispatch delta. Same non-agentic discipline as the rest of this
    module: called deterministically by the entrypoint, never a tool."""
    _run(["git", "-C", worktree_dir, "reset", "--mixed", "-q", base_sha])


# Mirrors pkg/dispatch.MaxRunEvidencePathBytes — the per-path truncation
# bound [RunEvidence.Bounded] applies on the Go side, so a single
# pathological worktree path can't blow past the envelope's expected shape
# (T-50-01). Callers are documented (envelope.py's write_envelope_out
# docstring) to bound run_evidence themselves before passing it in; this is
# that bounding, applied at the source.
MAX_CHANGED_FILE_PATH_BYTES = 256
MAX_CHANGED_FILES = 100


def changed_file_manifest(
    worktree_dir: str, max_files: int = MAX_CHANGED_FILES
) -> tuple[list[tuple[str, str]], int]:
    """Return the bounded git `--name-status` manifest for worktree_dir's
    HEAD commit (the commit [commit_worktree] just created) as a list of
    (status, path) pairs, plus the pre-truncation total count.

    The Python port of internal/harness/commit.go's ChangedFileManifest —
    called deterministically after a successful [commit_worktree] (never a
    LangChain tool, same non-agentic discipline as the rest of this
    module). Rename lines ("R100  old  new") use the new path — the
    manifest reports current file identity, not history. Only path +
    status letter are returned, never a diff (T-50-01: the manifest must
    stay small by construction, never carry content).

    Bounded exactly like pkg/dispatch.RunEvidence.Bounded: at most max_files
    entries, each path truncated to MAX_CHANGED_FILE_PATH_BYTES — a
    pathological worktree (many files, or one absurdly deep/long path)
    can't inflate the envelope past a predictable size. `total` is always
    the PRE-truncation count, so a caller can observe truncation even when
    the returned list itself was cut.
    """
    result = _run(
        ["git", "-c", "core.quotePath=off", "-C", worktree_dir, "show", "--name-status", "--format="]
    )
    all_files: list[tuple[str, str]] = []
    for line in result.stdout.rstrip("\n").splitlines():
        line = line.strip()
        if not line:
            continue
        fields = line.split("\t")
        if len(fields) < 2:
            continue
        # Rename/copy lines are "R100\told\tnew" (or M/A/D "M\tpath") — the
        # last field is always the current path.
        all_files.append((fields[0], fields[-1]))

    total = len(all_files)
    if max_files > 0 and len(all_files) > max_files:
        all_files = all_files[:max_files]
    return [(status, path[:MAX_CHANGED_FILE_PATH_BYTES]) for status, path in all_files], total
