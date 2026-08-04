"""Deterministic, non-agentic pod-side executor-rung evidence pre-step
(Phase 60 MIG-05, plan 05, D-07).

This module is NOT a LangChain tool (no `tool` decorator from
langchain_core.tools) and MUST NEVER become one — mirrors shadow_evidence.py
and commit.py's discipline exactly. The model never triggers this step and
never influences its output; __main__.main() calls
`substitute_executor_evidence` deterministically, once, immediately after
prompt resolution and BEFORE the agent loop starts (the SAME point
shadow_evidence.substitute_shadow_evidence and
filter_evidence.substitute_filter_evidence are called).

The planner floor's zero-evidence posture does NOT transfer to the executor
floor (D-07): diff correctness needs the diff, tool-loop behavior needs the
trace. Unlike shadow_evidence.py — which reads a sibling's out.json ONLY —
this module ALSO reads each sibling's REAL git worktree
(/workspace/worktrees/<sibling-uid>/), a genuinely new evidence source with
no prior analog in this codebase (60-PATTERNS.md's own "No Analog Found"
table). Both siblings' worktrees are already materialized on the SAME
per-Project PVC this evaluator pod mounts (Phase 60 plan 04's D-11/D-12
in-pod commit) — pod-side, no manager cross-namespace read (quick task
260729-lge2's precedent).

Tool-loop-trace source is DELIBERATELY asymmetric per runtime — RESEARCH.md
Open Question 1's option (b), RESOLVED: the floor evaluator derives
DIFFERENT-shaped evidence per runtime and accepts structurally asymmetric
depth, rather than building a new "LangGraph writes its own trace file"
artifact (option (a), rejected as unneeded build cost). This is sound
because D-14's floor is absolute (never a head-to-head contest) — the judge
needs SUFFICIENT evidence per sibling, not SYMMETRIC evidence across both:
  - The CLI reference sibling's trace is reconstructed from its
    events.jsonl audit log (the anthropic-CLI runtime's own trace format,
    internal/subagent/anthropic/subagent.go), read at the SAME
    /workspace/envelopes/<uid>/ mount shadow_evidence.py already reads
    out.json from.
  - The LangGraph candidate sibling has no events.jsonl equivalent (its
    only instrumentation today is live OTel span export, Phase 54 OBS-05,
    not a local pod-readable artifact) — its trace is built from
    out.json's runEvidence.commands, falling back to the one-line result
    narration when Commands is empty (today's executor, plan 60-04, does
    not yet populate Commands — only changedFiles).

The fixture's gate command (Phase 60 D-06's diff-correctness MECHANICAL
half — the deterministic check the floor template tells the judge
"dominates") is run pod-side against a WRITABLE staged copy of EACH
sibling's own committed worktree (WR-01, 60-REVIEW.md: the worktrees are
mounted read-only in this pod, and a cwd-writing gate command like `go
build ./...` on a main-package fixture would otherwise FAIL on EROFS),
generalizing __main__.py's `_run_commands_out_of_band` shape
(this module cannot import from __main__, which imports this module) —
bounded by tools.GATE_COMMAND_TIMEOUT_SECONDS, exit 0 = PASS, non-zero or a
timeout (124) = FAIL, a missing command or unreachable worktree = a VISIBLE
"unavailable" placeholder. Fail-closed throughout: a red or unreachable
gate NEVER renders as PASS.
"""

from __future__ import annotations

import dataclasses
import json
import os
import shutil
import stat
import subprocess
import tempfile

from verifier import redact, tools

# Byte-match Task 1's Go literals (internal/dispatch/podjob/jobspec.go /
# internal/systemloop/experiment_controller.go) — the SAME
# TIDE_SHADOW_CANDIDATE_UID/TIDE_SHADOW_REFERENCE_UID env vars
# shadow_evidence.py already consumes. A task-rung dispatch and a
# planner-rung shadow-pair dispatch both carry these two env vars
# (deriveShadowFloorContext threads them for every rung); the TOKEN-PRESENCE
# check in substitute_executor_evidence below, not a separate env var, is
# what distinguishes "this is a task-rung dispatch" from "this is a
# planner-rung dispatch that happens to share the same transport env vars".
ENV_CANDIDATE_UID = "TIDE_SHADOW_CANDIDATE_UID"
ENV_REFERENCE_UID = "TIDE_SHADOW_REFERENCE_UID"

# Byte-match the substitution tokens
# internal/systemloop/experiment_controller.go's newExecutorShadowFloorContext
# sets as the literal VALUE of ExecutorShadowFloorContext's evidence fields —
# system_shadow_executor.tmpl renders them verbatim (Go template fields, not
# literal template tokens; see evaluator_prompt.go's own doc comment).
CANDIDATE_DIFF_TOKEN = "__CANDIDATE_DIFF__"
CANDIDATE_GATE_RESULT_TOKEN = "__CANDIDATE_GATE_RESULT__"
CANDIDATE_RUN_EVIDENCE_TOKEN = "__CANDIDATE_RUN_EVIDENCE__"
CANDIDATE_TOOL_LOOP_TRACE_TOKEN = "__CANDIDATE_TOOL_LOOP_TRACE__"
REFERENCE_DIFF_TOKEN = "__REFERENCE_DIFF__"
REFERENCE_GATE_RESULT_TOKEN = "__REFERENCE_GATE_RESULT__"
REFERENCE_RUN_EVIDENCE_TOKEN = "__REFERENCE_RUN_EVIDENCE__"
REFERENCE_TOOL_LOOP_TRACE_TOKEN = "__REFERENCE_TOOL_LOOP_TRACE__"

_ALL_TOKENS = (
    CANDIDATE_DIFF_TOKEN,
    CANDIDATE_GATE_RESULT_TOKEN,
    CANDIDATE_RUN_EVIDENCE_TOKEN,
    CANDIDATE_TOOL_LOOP_TRACE_TOKEN,
    REFERENCE_DIFF_TOKEN,
    REFERENCE_GATE_RESULT_TOKEN,
    REFERENCE_RUN_EVIDENCE_TOKEN,
    REFERENCE_TOOL_LOOP_TRACE_TOKEN,
)

# Deliberately its OWN constant, never reused from
# tools.GATE_COMMAND_TIMEOUT_SECONDS (that one bounds the gate-command
# subprocess below) — a `git show`/`git log` read is a different workload
# shape from a fixture's test/build command, so the two stay independently
# tunable (mirrors tools.py's RUN_COMMAND_TIMEOUT_SECONDS precedent of never
# reusing GATE_COMMAND_TIMEOUT_SECONDS for a different subprocess shape).
EVIDENCE_GIT_TIMEOUT_SECONDS = 30

# Bounds the raw events.jsonl tool-result snippet embedded per trace step —
# independent of the overall block's redact.MAX_MESSAGE_CONTENT_BYTES bound,
# so one outsized tool result cannot crowd out every other step's line
# before the overall bound ever kicks in (mirrors shadow_evidence.py's
# _SPEC_SNIPPET_MAX_CHARS precedent).
_TOOL_RESULT_SNIPPET_MAX_CHARS = 200


@dataclasses.dataclass(frozen=True)
class ExecutorFloorGateEvidence:
    """The RAW (pre-redaction) PASS/FAIL/unavailable gate-command result(s)
    `substitute_executor_evidence` captured while building the prompt —
    Phase 60 plan 12's structural-dominance capture (T-60-12-01/02).

    A field is `None` when that leg's sibling UID was absent from this
    dispatch (a candidate-only or reference-only executor-floor prompt).
    `substitute_executor_evidence` returns `None` for the WHOLE evidence
    value (never an instance with both fields None) on its two no-op
    early-returns, so a caller can trivially distinguish "not an
    executor-floor dispatch at all" from "an executor-floor dispatch that
    ran with one leg missing" — __main__.py's
    `_apply_executor_floor_gate_dominance` depends on exactly this
    distinction to leave every non-executor-floor `level=='system'`
    dispatch (plain SYS-01, planner-rung shadow-pair) byte-unchanged.

    Deliberately its OWN small frozen dataclass instead of a bare tuple:
    the two fields are semantically distinct (candidate vs reference), and
    a future reader must never have to remember positional order.
    """

    candidate_gate_result: str | None = None
    reference_gate_result: str | None = None


def substitute_executor_evidence(prompt: str, workspace_root: str) -> tuple[str, ExecutorFloorGateEvidence | None]:
    """Substitute the 8 executor-floor evidence tokens in `prompt` with each
    sibling's REAL branch diff, fixture gate-command result, run evidence,
    and tool-loop trace. Returns a `(prompt, gate_evidence)` tuple.

    Returns `(prompt, None)`, `prompt` UNCHANGED byte-for-byte, in two cases:
      1. Neither TIDE_SHADOW_CANDIDATE_UID nor TIDE_SHADOW_REFERENCE_UID is
         set — every non-shadow-pair dispatch (plain SYS-01, ordinary
         task/plan verify, etc.).
      2. Both env vars ARE set (an ordinary planner-rung shadow-pair
         dispatch, which threads the SAME two env vars) but `prompt` carries
         NONE of the 8 executor-floor tokens — the planner floor template
         never renders them, so there is nothing to substitute; skipped
         BEFORE any subprocess runs (git diff/log, the fixture gate command)
         so a planner-rung floor evaluation never pays this module's cost.

    Otherwise `gate_evidence` is an `ExecutorFloorGateEvidence` carrying the
    RAW (pre-redaction) candidate/reference gate-command result string(s) —
    Phase 60 plan 12's structural-dominance capture (T-60-12-01/02):
    __main__.py's `_apply_executor_floor_gate_dominance` uses this captured
    value to force the floor verdict down whenever it isn't exactly "PASS",
    so a deterministic gate result can never be silently narrated over by
    the LLM judge (the exact gap relap-5 hit live). The gate command runs
    EXACTLY ONCE per sibling — the same `_run_gate_command_against_sibling`
    call whose (redacted) return value is substituted into the prompt is
    reused for the capture, never re-run.

    Each sibling's UID is confined to /workspace/worktrees/<uid>/ via a
    realpath double-check (T-60-05-02) before any subprocess touches it.
    Every evidence value is bounded via redact.redact_truncate (D-09: redact
    BEFORE truncate) immediately before substitution — the single chokepoint
    for this module, mirroring the codebase's "redact-then-truncate at ONE
    chokepoint" convention (PROJECT.md Key Decisions). The captured
    evidence returned for dominance is the raw, pre-redaction PASS/FAIL/
    unavailable summary string — never raw gate stdout, which this function
    never receives from `_run_gate_command_against_sibling` in the first
    place.
    """
    candidate_uid = os.environ.get(ENV_CANDIDATE_UID, "")
    reference_uid = os.environ.get(ENV_REFERENCE_UID, "")
    if not candidate_uid and not reference_uid:
        return prompt, None
    if not any(token in prompt for token in _ALL_TOKENS):
        return prompt, None

    gate_command = os.environ.get(tools.GATE_COMMAND_ENV, "")

    candidate_gate_result: str | None = None
    reference_gate_result: str | None = None

    out = prompt
    if candidate_uid:
        out = out.replace(CANDIDATE_DIFF_TOKEN, redact.redact_truncate(_read_sibling_diff(workspace_root, candidate_uid)))
        candidate_gate_result = _run_gate_command_against_sibling(workspace_root, candidate_uid, gate_command)
        out = out.replace(CANDIDATE_GATE_RESULT_TOKEN, redact.redact_truncate(candidate_gate_result))
        out = out.replace(
            CANDIDATE_RUN_EVIDENCE_TOKEN, redact.redact_truncate(_read_sibling_run_evidence(workspace_root, candidate_uid))
        )
        out = out.replace(
            CANDIDATE_TOOL_LOOP_TRACE_TOKEN,
            redact.redact_truncate(_read_candidate_tool_loop_trace(workspace_root, candidate_uid)),
        )
    if reference_uid:
        out = out.replace(REFERENCE_DIFF_TOKEN, redact.redact_truncate(_read_sibling_diff(workspace_root, reference_uid)))
        reference_gate_result = _run_gate_command_against_sibling(workspace_root, reference_uid, gate_command)
        out = out.replace(REFERENCE_GATE_RESULT_TOKEN, redact.redact_truncate(reference_gate_result))
        out = out.replace(
            REFERENCE_RUN_EVIDENCE_TOKEN, redact.redact_truncate(_read_sibling_run_evidence(workspace_root, reference_uid))
        )
        out = out.replace(
            REFERENCE_TOOL_LOOP_TRACE_TOKEN,
            redact.redact_truncate(_read_reference_tool_loop_trace(workspace_root, reference_uid)),
        )
    return out, ExecutorFloorGateEvidence(
        candidate_gate_result=candidate_gate_result, reference_gate_result=reference_gate_result
    )


def _confined_sibling_worktree_dir(workspace_root: str, sibling_uid: str) -> str | None:
    """Resolve <workspace_root>/worktrees/<sibling_uid> and confirm the
    result is genuinely INSIDE the worktrees root, defeating a
    `..`-segment or symlink escape in sibling_uid.

    Mirrors tools.py's _resolve_in_worktree double-realpath discipline
    (T-60-05-02), applied to the worktrees ROOT rather than a single
    already-pinned worktree — sibling_uid is controller-set via a trusted
    env var, not model input, but this confinement is defense-in-depth
    (ASVS V4/V12), not a response to a specific untrusted-input threat.

    Returns None on escape (or an unresolvable root); every caller treats
    None as "unavailable", never raises.
    """
    root = os.path.realpath(os.path.join(workspace_root, "worktrees"))
    candidate = os.path.realpath(os.path.join(root, sibling_uid))
    if candidate == root or candidate.startswith(root + os.sep):
        return candidate
    return None


def _read_sibling_diff(workspace_root: str, sibling_uid: str) -> str:
    """Read sibling_uid's REAL committed diff (`git show HEAD`) from its own
    worktree at /workspace/worktrees/<sibling_uid>/ — D-06's diff-correctness
    evidence and commit-protocol fidelity evidence combined (the LLM judge
    reads both the diff content and, separately, CandidateRunEvidence's
    git.headSHA to cross-check "a real commit exists ... git.headSHA
    matches the branch head").

    Never raises: a missing/unreadable worktree, a timed-out or failing git
    invocation all degrade to a VISIBLE placeholder string, matching
    shadow_evidence.py's _read_child_evidence discipline exactly.
    """
    worktree_dir = _confined_sibling_worktree_dir(workspace_root, sibling_uid)
    if worktree_dir is None:
        return "diff unavailable — sibling UID resolves outside the worktrees root; refused"
    if not os.path.isdir(worktree_dir):
        return f"diff unavailable — no worktree materialized at {worktree_dir!r} for this sibling"
    try:
        result = subprocess.run(  # noqa: S603,S607 — fixed argv, no shell, cwd confined above
            ["git", "show", "HEAD"],
            cwd=worktree_dir,
            capture_output=True,
            text=True,
            timeout=EVIDENCE_GIT_TIMEOUT_SECONDS,
            check=False,
        )
    except subprocess.TimeoutExpired:
        # TimeoutExpired is a SubprocessError, NOT an OSError — uncaught it
        # would crash the whole agent loop (mirrors tools.py's git_read /
        # run_gate_command identical guard).
        return f"diff unavailable — git show timed out after {EVIDENCE_GIT_TIMEOUT_SECONDS}s"
    except OSError as exc:
        return f"diff unavailable — could not run git in {worktree_dir!r}: {exc}"
    if result.returncode != 0:
        return f"diff unavailable — git show exited {result.returncode}: {(result.stderr or '').strip()}"
    return result.stdout or "(empty diff — HEAD has no changes relative to its parent)"


def _run_gate_command_against_sibling(workspace_root: str, sibling_uid: str, gate_command: str) -> str:
    """Run gate_command against a WRITABLE staged copy of sibling_uid's own
    committed worktree and return a PASS/FAIL/unavailable summary — the D-06
    diff-correctness MECHANICAL half, substituted verbatim into the floor
    template's CandidateGateResult/ReferenceGateResult fields, which the
    template tells the judge "dominates" any narrative diff review.

    WR-01 (60-REVIEW.md): this evaluator pod mounts /workspace — and every
    sibling worktree under it — READ-ONLY (jobspec.go, opts.ReadOnly). The
    real fixture's gate command (`go build ./...` against a single-main-
    package module) writes its output binary into cwd, which fails EROFS on
    the read-only mount, mis-rendering a functionally correct candidate as
    FAIL on an environmental artifact. The copy is staged under TMPDIR
    (/scratch in the evaluator pod, the sole writable path) via
    tempfile.mkdtemp + shutil.copytree, the command runs with cwd inside the
    copy, and the copy is removed afterward — the sibling's worktree itself
    is never the subprocess cwd and is never written. Copying (rather than
    a go-specific `-o /scratch` flag) keeps the fix command-agnostic: ANY
    cwd-writing gate command class works. hack/scripts/test-verifier-
    readonly.sh probe (d) mirrors exactly this copy-then-run shape against
    a representative `package main` fixture.

    Fail-closed: a missing command, an unreachable worktree, a failed
    staging copy, a timeout, or a non-zero exit ALL render something OTHER
    than "PASS" — never a silent or fabricated PASS (T-60-05-05's DoS
    mitigation: bounded subprocess, never raises).
    """
    if not gate_command:
        return "unavailable — no fixture gate command was resolved for this rung"
    worktree_dir = _confined_sibling_worktree_dir(workspace_root, sibling_uid)
    if worktree_dir is None:
        return "unavailable — sibling UID resolves outside the worktrees root; refused"
    if not os.path.isdir(worktree_dir):
        return f"unavailable — no worktree materialized at {worktree_dir!r} for this sibling"

    staged_root: str | None = None
    try:
        staged_root = tempfile.mkdtemp(prefix="tide-gate-")
        staged_worktree = os.path.join(staged_root, "worktree")
        # symlinks=True copies links as links rather than following them —
        # a link pointing outside the worktree must not pull external
        # content into the staged copy.
        shutil.copytree(worktree_dir, staged_worktree, symlinks=True)
        # copytree preserves mode bits, so read-only modes on the source
        # would yield a read-only STAGED copy — defeating the whole point
        # of staging (production read-only-ness is mount-level, but
        # file-mode read-only-ness must not matter either).
        _ensure_owner_writable(staged_worktree)
        result = subprocess.run(  # noqa: S602 — gate_command is the fixture's orchestrator-resolved, CEL-immutable-once-Locked VerificationSpec.gateCommand, never model-supplied (same CR-01 posture as tools.run_gate_command)
            gate_command,
            shell=True,
            cwd=staged_worktree,
            capture_output=True,
            text=True,
            timeout=tools.GATE_COMMAND_TIMEOUT_SECONDS,
            check=False,
        )
    except subprocess.TimeoutExpired:
        return f"FAIL (exit_code=124, timed out after {tools.GATE_COMMAND_TIMEOUT_SECONDS}s)"
    except (OSError, shutil.Error) as exc:
        return f"unavailable — could not run gate command against a writable copy of {worktree_dir!r}: {exc}"
    finally:
        if staged_root is not None:
            shutil.rmtree(staged_root, ignore_errors=True)
    if result.returncode == 0:
        return "PASS"
    return f"FAIL (exit_code={result.returncode})"


def _ensure_owner_writable(root: str) -> None:
    """Add owner-write to every directory and regular file under root — the
    staged gate-command copy must be genuinely writable regardless of the
    mode bits shutil.copytree preserved from the (read-only-mounted) source
    worktree. Symlinks are skipped: chmod would follow them, and a link's
    TARGET may live outside the staged copy."""
    for dirpath, _dirnames, filenames in os.walk(root):
        os.chmod(dirpath, os.stat(dirpath).st_mode | stat.S_IWUSR)
        for name in filenames:
            path = os.path.join(dirpath, name)
            if os.path.islink(path):
                continue
            os.chmod(path, os.stat(path).st_mode | stat.S_IWUSR)


def _read_sibling_run_evidence(workspace_root: str, sibling_uid: str) -> str:
    """Read sibling_uid's out.json and build a bounded RunEvidence/
    TerminalReason/git.headSHA summary — D-06's commit-protocol deterministic
    half: "a real commit exists ..., git.headSHA matches the branch head,
    ... (an empty diff or a headSHA mismatch fails the floor regardless of
    narrative)".

    Never raises: a missing/unreadable/malformed out.json degrades to a
    VISIBLE "unreadable" placeholder, matching shadow_evidence.py's
    _read_child_evidence discipline (this part explicitly CAN reuse that
    module's out.json-read shape, per 60-PATTERNS.md's own framing — this is
    a fresh, narrower implementation reading different keys from the SAME
    file, not an import of shadow_evidence's child-CRD-specific helper).
    """
    doc = _read_out_json(workspace_root, sibling_uid)
    if doc is None:
        return "run evidence unavailable — envelope unreadable"

    terminal_reason = doc.get("terminalReason") or "(unset)"
    head_sha = (doc.get("git") or {}).get("headSHA") or "(none — no commit recorded)"
    changed_total = (doc.get("runEvidence") or {}).get("changedFileTotal", 0)
    return f"terminalReason={terminal_reason}, git.headSHA={head_sha}, changedFileTotal={changed_total}"


def _read_candidate_tool_loop_trace(workspace_root: str, sibling_uid: str) -> str:
    """Build a bounded tool-loop trace summary for the LangGraph candidate
    sibling from its RunEvidence.Commands (D-14/Open Question 1's DELIBERATE
    per-runtime asymmetry — see this module's own doc comment).

    Falls back to the one-line result narration when Commands is empty
    (today's executor, plan 60-04, only stamps changedFiles — Commands is a
    Phase 51 field defined-but-not-yet-populated on this path); the fallback
    is itself visible evidence, never a silent empty string, so the judge
    can tell "no detailed trace was recorded" from "the candidate did
    nothing".
    """
    doc = _read_out_json(workspace_root, sibling_uid)
    if doc is None:
        return "tool-loop trace unavailable — envelope unreadable"

    commands = (doc.get("runEvidence") or {}).get("commands") or []
    if commands:
        return "\n".join(f"command: {c}" for c in commands)

    result_text = doc.get("result") or "(no result narration recorded)"
    return (
        "(no per-command trace recorded — this runtime's RunEvidence.Commands "
        f"is empty; final result narration: {result_text})"
    )


def _read_reference_tool_loop_trace(workspace_root: str, sibling_uid: str) -> str:
    """Build a bounded tool-loop trace summary for the CLI reference sibling
    from its events.jsonl audit log (D-14/Open Question 1's DELIBERATE
    per-runtime asymmetry — see this module's own doc comment), read at the
    SAME /workspace/envelopes/<uid>/ mount shadow_evidence.py reads out.json
    from.

    Never raises: a missing/unreadable/malformed events.jsonl degrades to a
    VISIBLE placeholder; each line is parsed independently, so one malformed
    JSONL line is skipped rather than aborting the whole reconstruction.
    """
    events_path = os.path.join(workspace_root, "envelopes", sibling_uid, "events.jsonl")
    try:
        with open(events_path, encoding="utf-8") as f:
            raw_lines = f.readlines()
    except OSError as exc:
        return f"tool-loop trace unavailable — events.jsonl unreadable: {exc}"

    steps: list[str] = []
    for raw_line in raw_lines:
        raw_line = raw_line.strip()
        if not raw_line:
            continue
        try:
            event = json.loads(raw_line)
        except json.JSONDecodeError:
            continue
        event_type = event.get("type", "")
        message = event.get("message") or {}
        for block in message.get("content") or []:
            if not isinstance(block, dict):
                continue
            block_type = block.get("type", "")
            if event_type == "assistant" and block_type == "tool_use":
                steps.append(f"tool_use: {block.get('name', '?')}")
            elif event_type == "user" and block_type == "tool_result":
                steps.append(f"tool_result: {_tool_result_snippet(block.get('content'))}")

    if not steps:
        return "(no tool calls recorded in events.jsonl)"
    return "\n".join(steps)


def _tool_result_snippet(content: object) -> str:
    """Compact, single-line rendering of a tool_result content block —
    events.jsonl sends it as either a plain string or a list of
    {type,text} blocks (mirrors internal/reporter/tracesynth.go's
    stringifyToolResultContent, re-implemented here rather than imported —
    this Python image cannot import the Go package). Never raises — an
    unrecognized shape stringifies via str() rather than crashing
    reconstruction.

    WR-02 (60-REVIEW.md): redact.string runs on the FULL text BEFORE the
    inner snippet truncation — D-09's locked redact-then-truncate ordering
    holds at EVERY truncation site, not just the outer redact_truncate
    chokepoint. Truncating first can split a secret across the 200-char
    cut so the kept head fragment no longer matches the secret regex,
    leaking partial key material from the CLI sibling's own tool output (an
    untrusted-content source) into the evaluator prompt. The outer
    chokepoint re-redacting the already-redacted text is a harmless no-op."""
    if isinstance(content, str):
        text = content
    elif isinstance(content, list):
        parts = [block.get("text", "") for block in content if isinstance(block, dict)]
        text = " ".join(p for p in parts if p)
    elif content is None:
        text = ""
    else:
        text = str(content)
    text = redact.string(" ".join(text.split()))
    if len(text) > _TOOL_RESULT_SNIPPET_MAX_CHARS:
        return text[:_TOOL_RESULT_SNIPPET_MAX_CHARS] + "…(truncated)"
    return text


def _read_out_json(workspace_root: str, sibling_uid: str) -> dict | None:
    """Read sibling_uid's out.json and return the parsed document, or None
    on any read/parse failure — the shared fail-visible-degrade primitive
    _read_sibling_run_evidence and _read_candidate_tool_loop_trace both
    build their own placeholder text around."""
    out_path = os.path.join(workspace_root, "envelopes", sibling_uid, "out.json")
    try:
        with open(out_path, encoding="utf-8") as f:
            return json.load(f)
    except (FileNotFoundError, OSError, json.JSONDecodeError, TypeError):
        return None
