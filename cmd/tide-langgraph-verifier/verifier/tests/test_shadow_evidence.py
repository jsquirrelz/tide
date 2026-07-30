"""Tests for verifier.shadow_evidence — quick task 260729-lge2's
deterministic, non-agentic pod-side shadow-pair evidence pre-step.

Root-fixes the LIVE-CONFIRMED Phase 57 defect: the shadow-pair floor
evaluator's child evidence was gathered by the MANAGER reading a sibling's
out.json cross-namespace (always fails in a real multi-namespace
deployment); this module moves that read INTO the evaluator pod, which
already mounts the sibling's OWN project-namespace PVC at /workspace.
"""

from __future__ import annotations

import json
from pathlib import Path

from verifier import shadow_evidence


def _write_out_json(workspace_root: Path, uid: str, child_crds: list[dict]) -> None:
    """Write a minimal, wire-shape out.json for sibling uid under
    workspace_root/envelopes/<uid>/out.json — mirrors
    verifier.envelope.write_envelope_out's childCRDs/childCount joint-omit
    contract (both keys present together, never one without the other)."""
    envelopes_dir = workspace_root / "envelopes" / uid
    envelopes_dir.mkdir(parents=True, exist_ok=True)
    doc = {
        "apiVersion": "dispatch.tideproject.k8s/v1alpha1",
        "kind": "TaskEnvelopeOut",
        "exitCode": 0,
        "result": "done",
        "terminalReason": "completed",
        "childCRDs": child_crds,
        "childCount": len(child_crds),
    }
    (envelopes_dir / "out.json").write_text(json.dumps(doc))


def _shadow_prompt() -> str:
    """A prompt shaped like system_shadow.tmpl's rendered output: each
    token on its own 2-space-indented line, with a distinguishable marker
    line before each so tests can slice candidate vs. reference sections."""
    return (
        "Candidate under review (the LangGraph sibling):\n"
        f"  {shadow_evidence.CANDIDATE_TOKEN}\n"
        "Reference (the incumbent CLI sibling):\n"
        f"  {shadow_evidence.REFERENCE_TOKEN}\n"
    )


def test_both_siblings_readable_substitutes_real_evidence(tmp_path: Path, monkeypatch) -> None:
    """Behavior 1: both env vars present + both out.json readable → each
    token is replaced with a real Child count + per-child kind/name block.
    Also covers behavior 3 (a genuinely-zero-child sibling renders a REAL,
    visible "Child count: 0" — distinct from the unreadable case) via the
    reference sibling below."""
    monkeypatch.setenv(shadow_evidence.ENV_CANDIDATE_UID, "candidate-uid")
    monkeypatch.setenv(shadow_evidence.ENV_REFERENCE_UID, "reference-uid")

    _write_out_json(
        tmp_path,
        "candidate-uid",
        [
            {"kind": "Task", "name": "add-farewell-function", "spec": {"promptPath": "children/1.json"}},
            {"kind": "Task", "name": "add-farewell-test", "spec": {"promptPath": "children/2.json"}},
        ],
    )
    # Reference sibling emits ZERO children — a real, visible zero (childCRDs
    # key present, empty list), never the fail-visible "unavailable" shape.
    _write_out_json(tmp_path, "reference-uid", [])

    out = shadow_evidence.substitute_shadow_evidence(_shadow_prompt(), str(tmp_path))

    assert shadow_evidence.CANDIDATE_TOKEN not in out
    assert shadow_evidence.REFERENCE_TOKEN not in out

    idx_candidate = out.index("Candidate under review")
    idx_reference = out.index("Reference (the incumbent")
    candidate_section = out[idx_candidate:idx_reference]
    reference_section = out[idx_reference:]

    assert "Child count: 2" in candidate_section
    assert "Task/add-farewell-function" in candidate_section
    assert "Task/add-farewell-test" in candidate_section

    assert "Child count: 0" in reference_section
    assert "unreadable" not in reference_section


def test_missing_sibling_out_json_is_fail_visible_other_sibling_still_renders_real_count(
    tmp_path: Path, monkeypatch
) -> None:
    """Behavior 2: a sibling whose out.json is missing/unreadable produces a
    fail-visible "envelope unreadable" block, NEVER a silent "Child count:
    0" — while the other sibling's real count still renders normally."""
    monkeypatch.setenv(shadow_evidence.ENV_CANDIDATE_UID, "candidate-uid")
    monkeypatch.setenv(shadow_evidence.ENV_REFERENCE_UID, "reference-uid")

    # candidate-uid deliberately has NO out.json (crashed before writing).
    _write_out_json(tmp_path, "reference-uid", [{"kind": "Task", "name": "reference-child", "spec": {}}])

    out = shadow_evidence.substitute_shadow_evidence(_shadow_prompt(), str(tmp_path))

    idx_candidate = out.index("Candidate under review")
    idx_reference = out.index("Reference (the incumbent")
    candidate_section = out[idx_candidate:idx_reference]
    reference_section = out[idx_reference:]

    assert "envelope unreadable" in candidate_section
    assert "Child count: 0" not in candidate_section, (
        "a missing out.json must NEVER render as a silent Child count: 0"
    )
    assert "Child count: 1" in reference_section
    assert "Task/reference-child" in reference_section


def test_both_env_vars_absent_returns_prompt_unchanged(tmp_path: Path, monkeypatch) -> None:
    """Behavior 4: when both env vars are absent (every non-shadow
    dispatch), the prompt is returned byte-for-byte unchanged — the
    pre-step is a true no-op, never touching a plain SYS-01 prompt that
    carries no tokens at all."""
    monkeypatch.delenv(shadow_evidence.ENV_CANDIDATE_UID, raising=False)
    monkeypatch.delenv(shadow_evidence.ENV_REFERENCE_UID, raising=False)

    prompt = "Run the declared read-only gate command and report the result."
    out = shadow_evidence.substitute_shadow_evidence(prompt, str(tmp_path))

    assert out == prompt


def test_oversized_child_list_bounds_block_to_max_evidence_bytes(tmp_path: Path, monkeypatch) -> None:
    """An oversized childCRDs list must not blow past
    MAX_EVIDENCE_BLOCK_BYTES — T-lge2-01's tampering mitigation (an
    artifact-derived string bounded before interpolation into the judge's
    prompt)."""
    monkeypatch.setenv(shadow_evidence.ENV_CANDIDATE_UID, "candidate-uid")
    monkeypatch.delenv(shadow_evidence.ENV_REFERENCE_UID, raising=False)

    many_children = [
        {"kind": "Task", "name": f"child-{i:04d}-with-a-long-descriptive-name", "spec": {"promptPath": f"children/{i}.json", "note": "x" * 200}}
        for i in range(500)
    ]
    _write_out_json(tmp_path, "candidate-uid", many_children)

    out = shadow_evidence.substitute_shadow_evidence(_shadow_prompt(), str(tmp_path))

    idx_candidate = out.index("Candidate under review")
    idx_reference = out.index("Reference (the incumbent")
    candidate_section = out[idx_candidate:idx_reference]

    # The token line itself was 2-space-indented; the substituted block's
    # first line inherits that. Measure just the substituted block's own
    # byte length — strip the ONE trailing newline the template's own
    # "  {token}\n" line contributes after the token, which the block
    # itself never appends.
    block_start = candidate_section.index("Child count:")
    block = candidate_section[block_start:].rstrip("\n")
    assert len(block.encode("utf-8")) <= shadow_evidence.MAX_EVIDENCE_BLOCK_BYTES
