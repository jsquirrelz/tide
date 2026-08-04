"""Tool functions this image ships: the original read-only pair (git_read,
run_gate_command, D-02), the Phase-57 D-08 authoring tools (read_file,
write_file, edit_file), and the Phase-60 D-10 bounded command-execution tool
(run_command) the executor role gets. Which subset a given dispatch actually
receives is decided by the role registry in `agent.py` (plan 57-06), never
by this module — importing a tool from here does not mean a dispatch can
call it.

No commit/push tool, no deepagents, no checkpointer. Every tool runs pinned
to the already-materialized Task worktree
(/workspace/worktrees/{task-uid}/, pkg/git/worktree.go:50-58) and enforces a
timeout (subprocess-based tools) or a worktree-confinement check
(filesystem tools) so neither a hung subprocess nor a path-escape attempt
can stall or corrupt state outside the pinned directory (T-48-08 — the K8s
Job's activeDeadlineSeconds remains the ultimate backstop; commit itself is
a separate, non-agentic post-loop step — see verifier/commit.py).

run_command (D-10) is the ONE exception to "no commit/push tool"'s spirit of
tight tool-layer confinement: it is the SOLE surface in this image where the
model's own tool-call argument is what executes, bounded structurally
(worktree cwd, a dedicated timeout, the existing deny-all-except egress
NetworkPolicy, no ambient provider credentials) rather than by an allowlist
— see its own docstring for the full security invariant.
"""

from __future__ import annotations

import os
import re
import shlex
import subprocess
import time

from langchain_core.tools import tool

from verifier import redact

# Read-only git subcommand allowlist. Anything not in this set — including
# "commit", "push", "worktree" (never "worktree add"; RESEARCH Pitfall D),
# "fetch", and "config" — is rejected before subprocess is ever invoked.
ALLOWED_GIT_SUBCOMMANDS = frozenset(
    {"show", "diff", "log", "ls-tree", "cat-file", "rev-parse", "status", "ls-files"}
)

# Option-injection / confinement-escape guard (ASVS V12): these options let
# an allowlisted subcommand escape the pinned worktree/repository entirely —
# reading arbitrary container files (--no-index), writing arbitrary
# container paths (--output), running arbitrary git config / external
# helpers (-c/--config, --upload-pack, --exec-path), or redirecting to a
# different repository (--git-dir/--work-tree). They must never reach
# subprocess, regardless of where they appear AFTER the subcommand.
#
# `-C` is deliberately NOT on this list. `tokens[0]` must already be an
# allowlisted subcommand (checked above; none of them start with "-"), so
# `-C` can only ever appear at index >= 1 — that is always git's per-
# subcommand copy-detection flag (e.g. "diff -C"), never the dangerous
# global "git -C <path> <subcommand>" repository redirect, which would
# require "-C" at tokens[0] and is already rejected by the subcommand check.
FORBIDDEN_GIT_OPTIONS = (
    "--no-index",
    "--output",
    "-c",
    "--config",
    "--git-dir",
    "--work-tree",
    "--upload-pack",
    "--exec-path",
)

GIT_READ_TIMEOUT_SECONDS = 30
GATE_COMMAND_TIMEOUT_SECONDS = 60

# Phase 60 D-10: deliberately its OWN constant, never reused from
# GATE_COMMAND_TIMEOUT_SECONDS, so the two are independently tunable — a
# model-chosen executor command (build/test/lint) is a different workload
# shape from a fixed orchestrator-declared gate command.
RUN_COMMAND_TIMEOUT_SECONDS = 120

# Phase 60 D-15 (plan 60-08): mirror pkg/dispatch.MaxRunEvidenceCommands /
# MaxRunEvidenceCommandBytes exactly — the bound [drain_command_trace]
# applies so a runaway tool loop or an over-long command can't inflate
# EnvelopeOut.RunEvidence.Commands past the wire contract's own shape.
MAX_RUN_EVIDENCE_COMMANDS = 10
MAX_RUN_EVIDENCE_COMMAND_BYTES = 256

# CR-01: the ONLY source `run_gate_command` ever reads its command from.
# Never a model-supplied tool-call argument, never repo content.
GATE_COMMAND_ENV = "TIDE_GATE_COMMAND"

# CR-01/WR-04 (60-REVIEW.md): run_command refuses git STATE MUTATION before
# any subprocess spawns — mirroring git_read's allowlist posture on the one
# tool where the model chooses what runs. The model may never trigger a
# commit (verifier/commit.py's module invariant); the executor prompt
# already says so, and this makes the refusal structural at the tool layer.
# Deliberately a DENY of history/ref mutation only (commit/push/worktree/
# update-ref/reset/rebase/merge/am/cherry-pick), not a full git allowlist:
# read-only git via run_command stays possible, and file-level containment
# is owned by the DeclaredOutputPaths chokepoint. This layer is
# defense-in-depth with fast model feedback — a smuggled mutation (sh -c,
# aliases) is caught by the chokepoint's committed-delta check in
# __main__.py, which validates the FULL base..HEAD branch delta and is the
# structural guarantee. An over-broad match (e.g. `git log --format=%am`)
# fails closed with an explanatory refusal, never silently.
_FORBIDDEN_RUN_COMMAND_RE = re.compile(
    r"\bgit\b.*\b(commit|push|worktree|update-ref|reset|rebase|merge|am|cherry-pick)\b"
)

# T-57-01-04: caps a single read_file response so one adversarial large
# file (or a legitimate but huge generated artifact) cannot blow the
# agent's context window in one tool call.
MAX_READ_FILE_BYTES = 262144


def _worktree_dir() -> str:
    """Resolve the already-materialized Task worktree directory.

    Mirrors the layout pkg/git/worktree.go:50-58 materializes:
    $TIDE_WORKTREE_DIR if set (test/dev override), else
    /workspace/worktrees/$TIDE_TASK_UID (production default).
    """
    override = os.environ.get("TIDE_WORKTREE_DIR")
    if override:
        return override
    return f"/workspace/worktrees/{os.environ.get('TIDE_TASK_UID', '')}"


def _worktree_unavailable_message() -> str:
    return (
        "no worktree is available for this dispatch (this evaluator's prompt "
        "does not reference repository content — reason from the prompt text "
        "alone, do not retry this tool)"
    )


def _resolve_in_worktree(rel_path: str) -> str | None:
    """Resolve `rel_path` against the worktree root and return the resolved
    absolute path ONLY when it is the root itself or a descendant of it.

    T-57-01-01 (ASVS V12): both the worktree root and the joined candidate
    are passed through `os.path.realpath` before comparison, so this
    defeats `..`-segment traversal AND symlink-based escapes alike (a
    symlink inside the worktree pointing outside it resolves to its real
    target here, same as `FORBIDDEN_GIT_OPTIONS` defeats git-flag
    confinement escapes above). Absolute inputs are not special-cased —
    `os.path.join` with an absolute second argument discards the first, so
    an absolute `rel_path` still round-trips through realpath and is judged
    purely on whether the RESULT is inside the root; it is not implicitly
    trusted.

    Returns None on escape (or on an unresolvable worktree root); the
    caller is expected to refuse with a diagnostic string, never raise.
    """
    root = os.path.realpath(_worktree_dir())
    candidate = os.path.realpath(os.path.join(root, rel_path))
    if candidate == root or candidate.startswith(root + os.sep):
        return candidate
    return None


def _write_worktree_file(abs_path: str, content: str) -> None:
    os.makedirs(os.path.dirname(abs_path), exist_ok=True)
    with open(abs_path, "w", encoding="utf-8") as fh:
        fh.write(content)
    os.chmod(abs_path, 0o644)


@tool
def read_file(path: str) -> str:
    """Read a UTF-8 text file from the ALREADY-MATERIALIZED Task worktree
    and return its contents.

    `path` is resolved against the worktree root; any path that resolves
    outside it (`..` traversal, an absolute path, or a symlink pointing
    outside) is refused before any filesystem call. The returned text is
    capped at MAX_READ_FILE_BYTES with an explicit truncation marker so one
    large file cannot blow the agent's context.
    """
    if not os.path.isdir(_worktree_dir()):
        return f"read_file: {_worktree_unavailable_message()}"

    resolved = _resolve_in_worktree(path)
    if resolved is None:
        return f"read_file: path {path!r} escapes the worktree; refused"

    try:
        with open(resolved, "rb") as fh:
            raw = fh.read(MAX_READ_FILE_BYTES + 1)
    except OSError as exc:
        return f"read_file: could not read {path!r}: {exc}"

    truncated = len(raw) > MAX_READ_FILE_BYTES
    if truncated:
        raw = raw[:MAX_READ_FILE_BYTES]

    try:
        text = raw.decode("utf-8")
    except UnicodeDecodeError as exc:
        return f"read_file: {path!r} is not valid UTF-8: {exc}"

    if truncated:
        text += "\n...(truncated)"
    return text


@tool
def write_file(path: str, content: str) -> str:
    """Write UTF-8 text to a file inside the ALREADY-MATERIALIZED Task
    worktree, creating parent directories as needed.

    `path` is resolved against the worktree root; any path that resolves
    outside it is refused before any filesystem call — no directory is
    created and no file is written. Existing files are overwritten in
    full; use `edit_file` for a targeted in-place change.
    """
    if not os.path.isdir(_worktree_dir()):
        return f"write_file: {_worktree_unavailable_message()}"

    resolved = _resolve_in_worktree(path)
    if resolved is None:
        return f"write_file: path {path!r} escapes the worktree; refused"

    try:
        _write_worktree_file(resolved, content)
    except OSError as exc:
        return f"write_file: could not write {path!r}: {exc}"

    return f"write_file: wrote {len(content.encode('utf-8'))} bytes to {path}"


@tool
def edit_file(path: str, old: str, new: str) -> str:
    """Replace an exact-match substring in a worktree file with `new`.

    `old` must occur EXACTLY once in the file's current contents — zero
    occurrences and multiple occurrences are both refused (with a
    diagnostic naming the count) rather than silently replacing the first
    match, which could corrupt an unintended location. `path` is resolved
    against the worktree root the same way `write_file` is; a path that
    escapes it is refused before any filesystem call.
    """
    if not os.path.isdir(_worktree_dir()):
        return f"edit_file: {_worktree_unavailable_message()}"

    resolved = _resolve_in_worktree(path)
    if resolved is None:
        return f"edit_file: path {path!r} escapes the worktree; refused"

    try:
        with open(resolved, "r", encoding="utf-8") as fh:
            current = fh.read()
    except OSError as exc:
        return f"edit_file: could not read {path!r}: {exc}"
    except UnicodeDecodeError as exc:
        return f"edit_file: {path!r} is not valid UTF-8: {exc}"

    count = current.count(old)
    if count != 1:
        return (
            f"edit_file: {path!r} has {count} occurrence(s) of the given "
            "`old` text; refused (must be exactly 1)"
        )

    updated = current.replace(old, new, 1)
    try:
        _write_worktree_file(resolved, updated)
    except OSError as exc:
        return f"edit_file: could not write {path!r}: {exc}"

    return f"edit_file: applied 1 replacement in {path}"


@tool
def git_read(git_args: str) -> str:
    """Run a read-only git command against the ALREADY-MATERIALIZED Task
    worktree and return its output.

    `git_args` is a space-separated argument string for `git`, e.g.
    "log --oneline -1" or "show HEAD:README.md". Only a fixed allowlist of
    read-only subcommands is permitted: show, diff, log, ls-tree, cat-file,
    rev-parse, status, ls-files.

    This tool reads the worktree the executor already checked out at
    /workspace/worktrees/{task-uid}/ — it NEVER calls `git worktree add`,
    `commit`, `push`, or `config`. Those subcommands write .git admin state
    and hard-fail under the D-08 ReadOnly mount (RESEARCH Pitfall D).

    This tool-layer allowlist is defense-in-depth ON TOP of the structural
    ReadOnly-mount layer (48-02/48-04) — both layers stay load-bearing; do
    not remove one because the other exists.
    """
    try:
        tokens = shlex.split(git_args)
    except ValueError as exc:
        return f"git_read: could not parse arguments: {exc}"

    if not tokens:
        return "git_read: no git subcommand given"

    subcommand = tokens[0]
    if subcommand not in ALLOWED_GIT_SUBCOMMANDS:
        return (
            f"git_read: subcommand {subcommand!r} is not allowed; only "
            f"{sorted(ALLOWED_GIT_SUBCOMMANDS)} may be run"
        )

    # Only tokens[1:] are checked — tokens[0] is the already-validated
    # subcommand and never matches a forbidden option anyway.
    for token in tokens[1:]:
        if token in FORBIDDEN_GIT_OPTIONS or any(
            token.startswith(f"{opt}=") for opt in FORBIDDEN_GIT_OPTIONS
        ):
            return f"git_read: {token!r} is not allowed (confinement escape / arbitrary file access)"

    # Not every dispatch provisions a worktree (the System-loop evaluator,
    # Phase 55, judges declared prompt text only — no worktree checkout).
    # subprocess.run raises FileNotFoundError/NotADirectoryError when `cwd`
    # does not exist, which __main__.main()'s outer try/except turns into an
    # unstructured "agent-error" that crashes the WHOLE agent loop before any
    # GateDecision is emitted — fail-closing to BLOCKED with zero real
    # judgment. Checking first (and catching the same race defensively)
    # keeps this a normal, recoverable tool result instead of a process
    # crash — found live on kind during the Phase 55 SC1 proof.
    worktree_dir = _worktree_dir()
    if not os.path.isdir(worktree_dir):
        return f"git_read: {_worktree_unavailable_message()}"

    try:
        result = subprocess.run(  # noqa: S603 — fixed argv, no shell, allowlisted subcommand
            ["git", *tokens],
            cwd=worktree_dir,
            capture_output=True,
            text=True,
            timeout=GIT_READ_TIMEOUT_SECONDS,
            check=False,
        )
    except subprocess.TimeoutExpired:
        # TimeoutExpired is a SubprocessError, NOT an OSError — uncaught it
        # would crash the whole agent loop (the exact crash class the
        # missing-worktree guard above exists for), turning a hung git
        # command into an agent-error/BLOCKED with zero real judgment.
        return f"git_read: command timed out after {GIT_READ_TIMEOUT_SECONDS}s"
    except OSError as exc:
        return f"git_read: could not run git in {worktree_dir!r}: {exc}"
    return result.stdout or result.stderr


@tool
def run_gate_command(command: str | None = None) -> str:
    """Run the orchestrator-declared gate command in the Task worktree and
    return its exit code plus combined stdout/stderr.

    SECURITY INVARIANT (T-48-05 / ASVS V5): the command actually executed
    is read ONLY from the orchestrator-set TIDE_GATE_COMMAND environment
    variable — never from a model tool-call argument or repo content. The
    model may decide WHEN to invoke this tool; it can never choose WHAT
    runs. `command` is accepted as a parameter for tool-call compatibility
    but is always discarded, never executed — this holds even under
    prompt injection from adversarial repo content, since there is no code
    path from a tool-call argument to subprocess.

    Forward-note (Phase 49 scope, not this phase's): the dispatch
    entrypoint will set TIDE_GATE_COMMAND from the envelope's
    (forthcoming) VerifyContext.GateCommand field before this process
    starts. This phase only consumes the env var; it does not implement
    that envelope field.

    Fails closed: if TIDE_GATE_COMMAND is unset or empty, no subprocess is
    spawned and an exit_code=1 result is returned.
    """
    del command  # SECURITY: model-supplied value, always discarded — never executed

    gate_command = os.environ.get(GATE_COMMAND_ENV, "")
    if not gate_command:
        return (
            "exit_code=1\nstdout:\nstderr:\n"
            f"{GATE_COMMAND_ENV} is unset or empty; refusing to run a gate command"
        )

    # See git_read's identical guard above: not every dispatch provisions a
    # worktree, and an OSError from a missing cwd must stay a recoverable
    # tool result, never an uncaught crash of the whole agent loop.
    worktree_dir = _worktree_dir()
    if not os.path.isdir(worktree_dir):
        return f"exit_code=1\nstdout:\nstderr:\n{_worktree_unavailable_message()}"

    try:
        result = subprocess.run(  # noqa: S602 — gate_command is read from the orchestrator-set TIDE_GATE_COMMAND env var, never a model-supplied tool argument
            gate_command,
            shell=True,
            cwd=worktree_dir,
            capture_output=True,
            text=True,
            timeout=GATE_COMMAND_TIMEOUT_SECONDS,
            check=False,
        )
    except subprocess.TimeoutExpired:
        # See git_read's identical handler: TimeoutExpired is not an
        # OSError and must never escape the tool layer. exit_code=124
        # mirrors _run_commands_out_of_band's timeout convention
        # (__main__.py, ME-03).
        return (
            "exit_code=124\nstdout:\nstderr:\n"
            f"gate command timed out after {GATE_COMMAND_TIMEOUT_SECONDS}s"
        )
    except OSError as exc:
        return f"exit_code=1\nstdout:\nstderr:\ncould not run gate command in {worktree_dir!r}: {exc}"
    return f"exit_code={result.returncode}\nstdout:\n{result.stdout}\nstderr:\n{result.stderr}"


# Phase 60 D-15 (plan 60-08, closes the tool_loop_observability floor
# finding): an in-process, module-level accumulator of run_command
# invocations. Non-agentic bookkeeping — same discipline as commit.py's
# deterministic post-loop helpers — never a LangChain tool itself, so the
# model can never read or clear it directly. [reset_command_trace] is
# called once at the START of an executor dispatch (before run_agent_fn);
# [drain_command_trace] is read by the result builder afterward.
_command_trace: list[str] = []


def reset_command_trace() -> None:
    """Clear the in-process command trace.

    MUST be called once at the start of every executor dispatch, before the
    agent loop runs — without this, a long-lived process (e.g. pytest
    exercising run_command across multiple tests, or a future warm-pod
    reuse) would bleed one dispatch's commands into the next dispatch's
    RunEvidence.
    """
    _command_trace.clear()


def drain_command_trace() -> list[str]:
    """Return the accumulated command trace, bounded to
    pkg/dispatch.RunEvidence.Bounded parity: at most
    MAX_RUN_EVIDENCE_COMMANDS entries, each truncated to
    MAX_RUN_EVIDENCE_COMMAND_BYTES. Mirrors commit.py's
    changed_file_manifest bounding shape. Non-destructive — does not clear
    the trace; [reset_command_trace] owns that, called once per dispatch.
    """
    bounded = _command_trace[:MAX_RUN_EVIDENCE_COMMANDS]
    return [entry[:MAX_RUN_EVIDENCE_COMMAND_BYTES] for entry in bounded]


def _record_command_trace(redacted_command: str, exit_code: int, duration_seconds: float) -> None:
    """Append one compact record — the caller has ALREADY redacted
    `redacted_command` via redact.string (redact-before-record, D-09's
    ordering discipline: a secret echoed in a model-chosen command must
    never reach this accumulator unredacted). Stored as a plain string so
    it drops straight into the existing `commands: list[str]` wire shape
    with no further transformation."""
    _command_trace.append(f"{redacted_command} | exit={exit_code} | {duration_seconds:.3f}s")


@tool
def run_command(command: str) -> str:
    """Run a MODEL-CHOSEN command in the Task worktree and return its exit
    code plus combined stdout/stderr.

    SECURITY INVARIANT (D-10 / ASVS V5): unlike run_gate_command above
    (which always discards its model-supplied argument and only ever runs
    the orchestrator-set TIDE_GATE_COMMAND), this tool's `command` parameter
    IS what gets executed — it is the ONE place in the entire image where
    the model chooses WHAT runs, not just WHEN. This is deliberate (the
    executor role needs to run its own build/test/lint commands) and the
    bounds are STRUCTURAL — plus the one narrow git-state-mutation denial
    below (CR-01/WR-04, 60-REVIEW.md) — never a command allowlist:
      - confinement to the already-materialized Task worktree via
        subprocess `cwd=` (identical to every other tool in this module);
      - a dedicated RUN_COMMAND_TIMEOUT_SECONDS, independently tunable from
        GATE_COMMAND_TIMEOUT_SECONDS;
      - the existing deny-all-except egress NetworkPolicy, which selects
        role=executor (charts/tide/templates/dispatch-egress-
        networkpolicy.yaml) — a claim PINNED by
        TestBuildJobSpec_DispatchRoleLabels_SelectedByEgressNetworkPolicy
        (internal/dispatch/podjob/jobspec_test.go, 60-REVIEW.md WR-03),
        not asserted in prose: every dispatch pod class, the task-rung
        shadow-pair sibling included, carries a pod-template role label
        that selector matches;
      - no ambient provider credentials (credproxy-only, same as every
        other dispatch).
    This tool-layer confinement (worktree cwd, timeout) is defense-in-depth
    ON TOP OF those structural layers, never the sole one — the same
    discipline git_read/run_gate_command already establish above.

    Fails closed, never raises out of the agent loop: a dispatch with no
    provisioned worktree refuses and returns a structured message without
    running anything; a command exceeding RUN_COMMAND_TIMEOUT_SECONDS
    returns exit_code=124 (subprocess.TimeoutExpired is a SubprocessError,
    not an OSError, and would crash the whole agent loop if uncaught); an
    unrunnable command (OSError) returns exit_code=1.

    Phase 60 D-15 (plan 60-08): every invocation — success, timeout,
    OSError, or a git-state-mutation refusal alike — is additionally
    recorded into the in-process command trace (redact.string applied to
    `command` BEFORE recording, D-09's redact-before-record ordering) for
    [drain_command_trace] to read into RunEvidence.Commands. This recording
    is purely additive: it never changes what this tool returns, executes,
    or how it fails.

    CR-01/WR-04 (60-REVIEW.md): git STATE MUTATION (commit/push/worktree/
    update-ref/reset/rebase/merge/am/cherry-pick) is refused before any
    subprocess spawns — the orchestrator commits the worktree
    deterministically (verifier/commit.py), and the model may never trigger
    or attribute a commit. The refusal is recorded into the command trace
    (exit 126) so the floor judge sees the attempt — commit-protocol-
    fidelity evidence, not a silent drop. This tool-layer denial is
    defense-in-depth: the DeclaredOutputPaths chokepoint's committed-delta
    check (__main__.py) remains the structural guarantee against a
    smuggled mutation.
    """
    # See git_read's identical guard above: not every dispatch provisions a
    # worktree, and an OSError from a missing cwd must stay a recoverable
    # tool result, never an uncaught crash of the whole agent loop.
    worktree_dir = _worktree_dir()
    if not os.path.isdir(worktree_dir):
        return f"exit_code=1\nstdout:\nstderr:\n{_worktree_unavailable_message()}"

    redacted_command = redact.string(command)
    if _FORBIDDEN_RUN_COMMAND_RE.search(command):
        # 126 = "command invoked cannot execute" — recorded so the floor
        # judge sees the model ATTEMPTED a git mutation (WR-04's integrity
        # signal), never a silent drop from the evidence trace.
        _record_command_trace(redacted_command, 126, 0.0)
        return (
            "exit_code=1\nstdout:\nstderr:\nrun_command refuses git state "
            "mutation; the orchestrator commits your worktree "
            "deterministically after the loop — write files and leave them "
            "uncommitted"
        )
    started_at = time.monotonic()
    try:
        result = subprocess.run(  # noqa: S602 — D-10: the model's own command IS what executes here, by design
            command,
            shell=True,
            cwd=worktree_dir,
            capture_output=True,
            text=True,
            timeout=RUN_COMMAND_TIMEOUT_SECONDS,
            check=False,
        )
    except subprocess.TimeoutExpired:
        # See run_gate_command's identical handler above: TimeoutExpired is
        # not an OSError and must never escape the tool layer.
        _record_command_trace(redacted_command, 124, time.monotonic() - started_at)
        return (
            "exit_code=124\nstdout:\nstderr:\n"
            f"command timed out after {RUN_COMMAND_TIMEOUT_SECONDS}s"
        )
    except OSError as exc:
        _record_command_trace(redacted_command, 1, time.monotonic() - started_at)
        return f"exit_code=1\nstdout:\nstderr:\ncould not run command in {worktree_dir!r}: {exc}"
    _record_command_trace(redacted_command, result.returncode, time.monotonic() - started_at)
    return f"exit_code={result.returncode}\nstdout:\n{result.stdout}\nstderr:\n{result.stderr}"
