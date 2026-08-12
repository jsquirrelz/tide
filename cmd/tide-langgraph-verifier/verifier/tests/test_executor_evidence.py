"""Tests for verifier.executor_evidence — Phase 60 MIG-05 plan 05's
deterministic, non-agentic pod-side executor-rung evidence pre-step.

Mirrors test_shadow_evidence.py's structure (env-var-gate no-op,
malformed-source degrade, truncation-boundary) — this module's DATA SOURCE
differs (a sibling's real git worktree + events.jsonl, not just out.json),
so the fixtures are worktree-shaped, not out.json-shaped.
"""

from __future__ import annotations

import json
import subprocess
from pathlib import Path

from verifier import executor_evidence, redact, tools


def _run_git(args: list[str], cwd: Path) -> None:
    subprocess.run(
        ["git", "-C", str(cwd)] + args,
        capture_output=True,
        text=True,
        check=True,
        timeout=30,
    )


def _write_sibling_worktree(workspace_root: Path, uid: str, *, extra_files: dict[str, str] | None = None) -> Path:
    """Build a real git repository at <workspace_root>/worktrees/<uid> —
    mirrors conftest.py's fixture_worktree, but at the nested
    worktrees/<uid> layout executor_evidence.py resolves sibling worktrees
    against (pkg/git/worktree.go:50-58), rather than a bare tmp_path root."""
    worktree_dir = workspace_root / "worktrees" / uid
    worktree_dir.mkdir(parents=True)

    _run_git(["init"], worktree_dir)
    _run_git(["config", "user.name", "tide-langgraph-verifier-test"], worktree_dir)
    _run_git(["config", "user.email", "verifier-test@example.invalid"], worktree_dir)

    (worktree_dir / "README.md").write_text("sibling worktree fixture\n")
    _run_git(["add", "README.md"], worktree_dir)
    _run_git(["commit", "-m", "initial commit"], worktree_dir)

    for path, content in (extra_files or {}).items():
        target = worktree_dir / path
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(content)
        _run_git(["add", path], worktree_dir)
        _run_git(["commit", "-m", f"add {path}"], worktree_dir)

    return worktree_dir


def _write_out_json(workspace_root: Path, uid: str, **fields) -> None:
    envelopes_dir = workspace_root / "envelopes" / uid
    envelopes_dir.mkdir(parents=True, exist_ok=True)
    doc: dict = {
        "apiVersion": "dispatch.tideproject.k8s/v1alpha1",
        "kind": "TaskEnvelopeOut",
        "exitCode": 0,
        "result": "done",
        "terminalReason": "completed",
    }
    doc.update(fields)
    (envelopes_dir / "out.json").write_text(json.dumps(doc))


def _write_events_jsonl(workspace_root: Path, uid: str, lines: list[dict]) -> None:
    envelopes_dir = workspace_root / "envelopes" / uid
    envelopes_dir.mkdir(parents=True, exist_ok=True)
    text = "\n".join(json.dumps(line) for line in lines) + "\n"
    (envelopes_dir / "events.jsonl").write_text(text)


def _executor_prompt() -> str:
    """A prompt shaped like system_shadow_executor.tmpl's rendered output —
    every one of the 8 evidence tokens present, mirroring
    test_shadow_evidence.py's _shadow_prompt() convention."""
    return (
        "Candidate under review (the LangGraph sibling):\n"
        f"  Fixture gate-command result: {executor_evidence.CANDIDATE_GATE_RESULT_TOKEN}\n"
        f"  Run evidence: {executor_evidence.CANDIDATE_RUN_EVIDENCE_TOKEN}\n"
        f"  Tool-loop trace: {executor_evidence.CANDIDATE_TOOL_LOOP_TRACE_TOKEN}\n"
        f"  Branch diff:\n  {executor_evidence.CANDIDATE_DIFF_TOKEN}\n"
        "Reference (the incumbent CLI sibling):\n"
        f"  Fixture gate-command result: {executor_evidence.REFERENCE_GATE_RESULT_TOKEN}\n"
        f"  Run evidence: {executor_evidence.REFERENCE_RUN_EVIDENCE_TOKEN}\n"
        f"  Tool-loop trace: {executor_evidence.REFERENCE_TOOL_LOOP_TRACE_TOKEN}\n"
        f"  Branch diff:\n  {executor_evidence.REFERENCE_DIFF_TOKEN}\n"
    )


def _set_shadow_env(
    monkeypatch, *, candidate_uid: str | None = "candidate-uid", reference_uid: str | None = "reference-uid"
) -> None:
    """Set (or, when None, explicitly delete) the two shadow-pair transport
    env vars. A None value means "this sibling is not part of the test" —
    deleted rather than set-to-empty, so a test exercising only the
    candidate leg never spuriously threads a reference UID."""
    if candidate_uid is None:
        monkeypatch.delenv(executor_evidence.ENV_CANDIDATE_UID, raising=False)
    else:
        monkeypatch.setenv(executor_evidence.ENV_CANDIDATE_UID, candidate_uid)
    if reference_uid is None:
        monkeypatch.delenv(executor_evidence.ENV_REFERENCE_UID, raising=False)
    else:
        monkeypatch.setenv(executor_evidence.ENV_REFERENCE_UID, reference_uid)


# ---------------------------------------------------------------------------
# Env-var gating / token-presence no-op.
# ---------------------------------------------------------------------------


def test_both_env_vars_absent_returns_prompt_unchanged(tmp_path: Path, monkeypatch) -> None:
    monkeypatch.delenv(executor_evidence.ENV_CANDIDATE_UID, raising=False)
    monkeypatch.delenv(executor_evidence.ENV_REFERENCE_UID, raising=False)

    prompt = _executor_prompt()
    out, gate_evidence = executor_evidence.substitute_executor_evidence(prompt, str(tmp_path))

    assert out == prompt
    assert gate_evidence is None


def test_env_vars_present_but_no_executor_tokens_is_a_no_op(tmp_path: Path, monkeypatch) -> None:
    """A planner-rung shadow-pair dispatch carries the SAME
    TIDE_SHADOW_CANDIDATE_UID/TIDE_SHADOW_REFERENCE_UID env vars
    (deriveShadowFloorContext threads them for every rung), but its prompt
    (the planner floor template) never carries any of the 8 executor
    tokens — must stay a true no-op, no subprocess ever attempted (no
    worktree fixture is created for this test; if a subprocess DID run
    against a nonexistent worktree it would still degrade gracefully, but
    the assertion below proves it never even tried)."""
    _set_shadow_env(monkeypatch)

    planner_floor_prompt = (
        "Candidate under review (the LangGraph sibling):\n"
        "  Branch: tide/wt-candidate-uid\n"
        "  __CANDIDATE_CHILD_EVIDENCE__\n"
    )
    out, gate_evidence = executor_evidence.substitute_executor_evidence(planner_floor_prompt, str(tmp_path))

    assert out == planner_floor_prompt
    assert gate_evidence is None


# ---------------------------------------------------------------------------
# Real worktree diff + gate-command PASS.
# ---------------------------------------------------------------------------


def test_valid_worktrees_and_passing_gate_command_substitute_real_evidence(tmp_path: Path, monkeypatch) -> None:
    _set_shadow_env(monkeypatch)
    monkeypatch.setenv(tools.GATE_COMMAND_ENV, "true")

    _write_sibling_worktree(tmp_path, "candidate-uid", extra_files={"main.go": "package main\n"})
    _write_sibling_worktree(tmp_path, "reference-uid")

    out, gate_evidence = executor_evidence.substitute_executor_evidence(_executor_prompt(), str(tmp_path))

    for token in executor_evidence._ALL_TOKENS:
        assert token not in out, f"{token} was not substituted"

    idx_candidate = out.index("Candidate under review")
    idx_reference = out.index("Reference (the incumbent")
    candidate_section = out[idx_candidate:idx_reference]
    reference_section = out[idx_reference:]

    assert "PASS" in candidate_section
    assert "PASS" in reference_section
    assert "add main.go" in candidate_section  # the candidate's real commit message
    assert "add main.go" not in reference_section  # reference never touched main.go

    # T-60-12-01 capture: the SAME gate result substituted into the prompt is
    # returned raw, once per sibling, for the caller's dominance check.
    assert gate_evidence.candidate_gate_result == "PASS"
    assert gate_evidence.reference_gate_result == "PASS"


def test_failing_gate_command_renders_fail_never_pass(tmp_path: Path, monkeypatch) -> None:
    _set_shadow_env(monkeypatch, reference_uid=None)
    monkeypatch.setenv(tools.GATE_COMMAND_ENV, "exit 1")

    _write_sibling_worktree(tmp_path, "candidate-uid")

    out, gate_evidence = executor_evidence.substitute_executor_evidence(_executor_prompt(), str(tmp_path))

    idx_candidate = out.index("Candidate under review")
    idx_reference = out.index("Reference (the incumbent")
    candidate_section = out[idx_candidate:idx_reference]

    assert "FAIL (exit_code=1)" in candidate_section
    assert "PASS" not in candidate_section, "a failing gate must NEVER render as PASS"

    # T-60-12-01 capture: a failing gate's raw result is captured for the
    # dominance check exactly as substituted; the absent reference leg
    # captures None (never a fabricated PASS/FAIL).
    assert gate_evidence.candidate_gate_result == "FAIL (exit_code=1)"
    assert gate_evidence.reference_gate_result is None


def test_gate_command_timeout_renders_fail_124(tmp_path: Path, monkeypatch) -> None:
    _set_shadow_env(monkeypatch, reference_uid=None)
    monkeypatch.setenv(tools.GATE_COMMAND_ENV, "sleep 5")
    monkeypatch.setattr(tools, "GATE_COMMAND_TIMEOUT_SECONDS", 1)

    _write_sibling_worktree(tmp_path, "candidate-uid")

    out, gate_evidence = executor_evidence.substitute_executor_evidence(_executor_prompt(), str(tmp_path))

    idx_candidate = out.index("Candidate under review")
    idx_reference = out.index("Reference (the incumbent")
    candidate_section = out[idx_candidate:idx_reference]

    assert "exit_code=124" in candidate_section
    assert "FAIL" in candidate_section
    assert "PASS" not in candidate_section, "a timed-out gate must NEVER render as PASS"


def test_missing_gate_command_is_a_visible_placeholder_never_pass(tmp_path: Path, monkeypatch) -> None:
    _set_shadow_env(monkeypatch, reference_uid=None)
    monkeypatch.delenv(tools.GATE_COMMAND_ENV, raising=False)

    _write_sibling_worktree(tmp_path, "candidate-uid")

    out, gate_evidence = executor_evidence.substitute_executor_evidence(_executor_prompt(), str(tmp_path))

    idx_candidate = out.index("Candidate under review")
    idx_reference = out.index("Reference (the incumbent")
    candidate_section = out[idx_candidate:idx_reference]

    assert "unavailable" in candidate_section
    assert "no fixture gate command" in candidate_section
    assert "PASS" not in candidate_section


# ---------------------------------------------------------------------------
# WR-01 (60-REVIEW.md): the evaluator pod mounts every sibling worktree
# READ-ONLY (jobspec.go opts.ReadOnly), but the real fixture's gate command
# (`go build ./...` against a single-main-package module) writes its output
# binary into cwd. The gate command must therefore run against a WRITABLE
# staged copy — never with cwd inside the read-only worktree — or a
# functionally correct candidate reads FAIL on an environmental artifact.
# ---------------------------------------------------------------------------


def test_gate_command_that_writes_into_cwd_passes_against_a_read_only_worktree(
    tmp_path: Path, monkeypatch
) -> None:
    """A cwd-writing gate command (the `go build ./...` binary-write shape)
    against a read-only sibling worktree must be judged on its REAL exit
    code — PASS — with the read-only worktree itself left untouched."""
    _set_shadow_env(monkeypatch, reference_uid=None)
    monkeypatch.setenv(tools.GATE_COMMAND_ENV, "touch gate-output.bin")

    worktree = _write_sibling_worktree(tmp_path, "candidate-uid")
    worktree.chmod(0o555)  # the evaluator's ReadOnly mount, modeled locally
    try:
        out, gate_evidence = executor_evidence.substitute_executor_evidence(_executor_prompt(), str(tmp_path))
    finally:
        worktree.chmod(0o755)

    idx_candidate = out.index("Candidate under review")
    idx_reference = out.index("Reference (the incumbent")
    candidate_section = out[idx_candidate:idx_reference]

    assert "PASS" in candidate_section
    assert "FAIL" not in candidate_section
    # The staged-copy discipline: the gate command's write never lands in
    # the sibling's own (read-only in production) worktree.
    assert not (worktree / "gate-output.bin").exists()


def test_gate_command_staging_failure_degrades_to_visible_unavailable_never_pass(
    tmp_path: Path, monkeypatch
) -> None:
    """Phase 63 plan 63-14: the staging implementation moved to
    tools.run_command_in_staged_copy (this function's original sole call
    site) — patch shutil.copytree via the `tools` module's binding, the
    SAME global shutil module object executor_evidence's own call
    ultimately runs through."""
    _set_shadow_env(monkeypatch, reference_uid=None)
    monkeypatch.setenv(tools.GATE_COMMAND_ENV, "true")
    _write_sibling_worktree(tmp_path, "candidate-uid")

    def _boom(*args, **kwargs):
        raise OSError("simulated copy failure")

    monkeypatch.setattr(tools.shutil, "copytree", _boom)

    out, gate_evidence = executor_evidence.substitute_executor_evidence(_executor_prompt(), str(tmp_path))

    idx_candidate = out.index("Candidate under review")
    idx_reference = out.index("Reference (the incumbent")
    candidate_section = out[idx_candidate:idx_reference]

    assert "unavailable" in candidate_section
    assert "PASS" not in candidate_section


# ---------------------------------------------------------------------------
# Missing/unreachable worktree degrades to a visible placeholder.
# ---------------------------------------------------------------------------


def test_missing_sibling_worktree_degrades_diff_and_gate_result_to_visible_placeholder(
    tmp_path: Path, monkeypatch
) -> None:
    _set_shadow_env(monkeypatch, reference_uid=None)
    monkeypatch.setenv(tools.GATE_COMMAND_ENV, "true")
    # Deliberately no _write_sibling_worktree call — candidate-uid's worktree
    # directory never exists.

    out, gate_evidence = executor_evidence.substitute_executor_evidence(_executor_prompt(), str(tmp_path))

    idx_candidate = out.index("Candidate under review")
    idx_reference = out.index("Reference (the incumbent")
    candidate_section = out[idx_candidate:idx_reference]

    assert "no worktree materialized" in candidate_section
    assert "PASS" not in candidate_section


# ---------------------------------------------------------------------------
# Realpath confinement — a traversal-shaped sibling UID must never escape
# the worktrees root.
# ---------------------------------------------------------------------------


def test_realpath_confinement_refuses_traversal_sibling_uid(tmp_path: Path, monkeypatch) -> None:
    (tmp_path / "worktrees").mkdir()
    secret_outside = tmp_path / "OUTSIDE_SECRET.txt"
    secret_outside.write_text("must never be read by executor_evidence\n")

    monkeypatch.setenv(executor_evidence.ENV_CANDIDATE_UID, "../")
    monkeypatch.delenv(executor_evidence.ENV_REFERENCE_UID, raising=False)
    monkeypatch.setenv(tools.GATE_COMMAND_ENV, "true")

    out, gate_evidence = executor_evidence.substitute_executor_evidence(_executor_prompt(), str(tmp_path))

    idx_candidate = out.index("Candidate under review")
    idx_reference = out.index("Reference (the incumbent")
    candidate_section = out[idx_candidate:idx_reference]

    assert "resolves outside the worktrees root; refused" in candidate_section
    assert "must never be read" not in out


# ---------------------------------------------------------------------------
# Oversized diff bounds to redact.MAX_MESSAGE_CONTENT_BYTES; secrets in the
# diff are redacted BEFORE truncation (D-09).
# ---------------------------------------------------------------------------


def test_oversized_diff_truncation_boundary(tmp_path: Path, monkeypatch) -> None:
    _set_shadow_env(monkeypatch, reference_uid=None)
    monkeypatch.delenv(tools.GATE_COMMAND_ENV, raising=False)

    huge_content = "x" * (redact.MAX_MESSAGE_CONTENT_BYTES * 2)
    _write_sibling_worktree(tmp_path, "candidate-uid", extra_files={"big.txt": huge_content})

    out, gate_evidence = executor_evidence.substitute_executor_evidence(_executor_prompt(), str(tmp_path))

    idx_candidate = out.index("Candidate under review")
    idx_reference = out.index("Reference (the incumbent")
    candidate_section = out[idx_candidate:idx_reference]

    diff_start = candidate_section.index("Branch diff:\n  ") + len("Branch diff:\n  ")
    diff_block = candidate_section[diff_start:]
    assert len(diff_block.encode("utf-8")) <= redact.MAX_MESSAGE_CONTENT_BYTES + 64, (
        "the substituted diff block must be bounded to redact.py's MAX_MESSAGE_CONTENT_BYTES"
    )


def test_diff_secret_is_redacted_before_truncation(tmp_path: Path, monkeypatch) -> None:
    _set_shadow_env(monkeypatch, reference_uid=None)
    monkeypatch.delenv(tools.GATE_COMMAND_ENV, raising=False)

    leaked_key = "sk-ant-api03-" + "a" * 40
    _write_sibling_worktree(tmp_path, "candidate-uid", extra_files={"leak.txt": f"token={leaked_key}\n"})

    out, gate_evidence = executor_evidence.substitute_executor_evidence(_executor_prompt(), str(tmp_path))

    assert leaked_key not in out
    idx_candidate = out.index("Candidate under review")
    idx_reference = out.index("Reference (the incumbent")
    assert "[REDACTED]" in out[idx_candidate:idx_reference]


# ---------------------------------------------------------------------------
# Run evidence (terminalReason / git.headSHA / changedFileTotal).
# ---------------------------------------------------------------------------


def test_run_evidence_reads_terminal_reason_head_sha_and_changed_file_total(tmp_path: Path, monkeypatch) -> None:
    _set_shadow_env(monkeypatch, reference_uid=None)
    monkeypatch.delenv(tools.GATE_COMMAND_ENV, raising=False)

    _write_out_json(
        tmp_path,
        "candidate-uid",
        terminalReason="completed",
        git={"headSHA": "abc1234"},
        runEvidence={"changedFileTotal": 3},
    )

    out, gate_evidence = executor_evidence.substitute_executor_evidence(_executor_prompt(), str(tmp_path))

    idx_candidate = out.index("Candidate under review")
    idx_reference = out.index("Reference (the incumbent")
    candidate_section = out[idx_candidate:idx_reference]

    assert "terminalReason=completed" in candidate_section
    assert "git.headSHA=abc1234" in candidate_section
    assert "changedFileTotal=3" in candidate_section


def test_run_evidence_missing_out_json_degrades_to_visible_placeholder(tmp_path: Path, monkeypatch) -> None:
    _set_shadow_env(monkeypatch, reference_uid=None)
    monkeypatch.delenv(tools.GATE_COMMAND_ENV, raising=False)
    # Deliberately no _write_out_json call.

    out, gate_evidence = executor_evidence.substitute_executor_evidence(_executor_prompt(), str(tmp_path))

    idx_candidate = out.index("Candidate under review")
    idx_reference = out.index("Reference (the incumbent")
    candidate_section = out[idx_candidate:idx_reference]

    assert "run evidence unavailable" in candidate_section
    assert "envelope unreadable" in candidate_section


# ---------------------------------------------------------------------------
# Tool-loop trace — deliberately asymmetric per runtime (D-14/Open Q1).
# ---------------------------------------------------------------------------


def test_candidate_tool_loop_trace_uses_run_evidence_commands_when_present(tmp_path: Path, monkeypatch) -> None:
    _set_shadow_env(monkeypatch, reference_uid=None)
    monkeypatch.delenv(tools.GATE_COMMAND_ENV, raising=False)

    _write_out_json(
        tmp_path,
        "candidate-uid",
        runEvidence={"commands": ["go build ./...", "go test ./..."]},
    )

    out, gate_evidence = executor_evidence.substitute_executor_evidence(_executor_prompt(), str(tmp_path))

    idx_candidate = out.index("Candidate under review")
    idx_reference = out.index("Reference (the incumbent")
    candidate_section = out[idx_candidate:idx_reference]

    assert "command: go build ./..." in candidate_section
    assert "command: go test ./..." in candidate_section


def test_candidate_tool_loop_trace_falls_back_to_result_narration_when_commands_empty(
    tmp_path: Path, monkeypatch
) -> None:
    _set_shadow_env(monkeypatch, reference_uid=None)
    monkeypatch.delenv(tools.GATE_COMMAND_ENV, raising=False)

    _write_out_json(tmp_path, "candidate-uid", result="wrote the declared file")

    out, gate_evidence = executor_evidence.substitute_executor_evidence(_executor_prompt(), str(tmp_path))

    idx_candidate = out.index("Candidate under review")
    idx_reference = out.index("Reference (the incumbent")
    candidate_section = out[idx_candidate:idx_reference]

    assert "no per-command trace recorded" in candidate_section
    assert "wrote the declared file" in candidate_section


def test_reference_tool_loop_trace_reconstructs_from_events_jsonl(tmp_path: Path, monkeypatch) -> None:
    _set_shadow_env(monkeypatch, candidate_uid=None)
    monkeypatch.delenv(tools.GATE_COMMAND_ENV, raising=False)

    _write_events_jsonl(
        tmp_path,
        "reference-uid",
        [
            {
                "type": "assistant",
                "message": {"content": [{"type": "tool_use", "name": "write_file", "input": {"path": "main.go"}}]},
            },
            {
                "type": "user",
                "message": {"content": [{"type": "tool_result", "content": "write_file: wrote 42 bytes to main.go"}]},
            },
        ],
    )

    out, gate_evidence = executor_evidence.substitute_executor_evidence(_executor_prompt(), str(tmp_path))

    idx_reference = out.index("Reference (the incumbent")
    reference_section = out[idx_reference:]

    assert "tool_use: write_file" in reference_section
    assert "tool_result: write_file: wrote 42 bytes to main.go" in reference_section


def test_tool_result_snippet_secret_straddling_truncation_boundary_is_redacted(
    tmp_path: Path, monkeypatch
) -> None:
    """WR-02 (60-REVIEW.md): _tool_result_snippet must redact BEFORE its
    inner 200-char truncation (D-09's locked ordering). A secret straddling
    the snippet boundary would otherwise be split: the kept head fragment no
    longer matches the secret regex, so the outer redact_truncate chokepoint
    misses it and partial key material leaks into the evaluator prompt.
    events.jsonl is the CLI sibling's own tool output — untrusted content."""
    _set_shadow_env(monkeypatch, candidate_uid=None)
    monkeypatch.delenv(tools.GATE_COMMAND_ENV, raising=False)

    secret = "sk-ant-api03-" + "b" * 30
    # 185 filler chars put the secret's start before the 200-char cut and
    # its tail after it — the exact straddle shape the review describes.
    straddling_content = "y" * 185 + " " + secret
    _write_events_jsonl(
        tmp_path,
        "reference-uid",
        [
            {
                "type": "user",
                "message": {"content": [{"type": "tool_result", "content": straddling_content}]},
            },
        ],
    )

    out, gate_evidence = executor_evidence.substitute_executor_evidence(_executor_prompt(), str(tmp_path))

    assert secret not in out
    # No fragment of the secret may survive the cut either — the redaction
    # must run on the FULL text before any truncation.
    assert "sk-ant-api03-" not in out
    idx_reference = out.index("Reference (the incumbent")
    assert "[REDACTED]" in out[idx_reference:]


def test_reference_tool_loop_trace_missing_events_jsonl_degrades_to_visible_placeholder(
    tmp_path: Path, monkeypatch
) -> None:
    _set_shadow_env(monkeypatch, candidate_uid=None)
    monkeypatch.delenv(tools.GATE_COMMAND_ENV, raising=False)
    # Deliberately no _write_events_jsonl call.

    out, gate_evidence = executor_evidence.substitute_executor_evidence(_executor_prompt(), str(tmp_path))

    idx_reference = out.index("Reference (the incumbent")
    reference_section = out[idx_reference:]

    assert "tool-loop trace unavailable" in reference_section
    assert "events.jsonl unreadable" in reference_section
