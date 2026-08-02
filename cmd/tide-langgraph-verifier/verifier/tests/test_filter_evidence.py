"""Tests for verifier.filter_evidence — Phase 59 FAN-04's deterministic,
non-agentic pod-side generate-and-filter evidence pre-step.

Mirrors test_shadow_evidence.py's proven shape for the SINGLE-candidate,
no-reference-leg case: a K=1 filter-verifier judges one candidate blind
against the seam spec, reading that ONE candidate's real product from its
own mounted project-namespace PVC.
"""

from __future__ import annotations

import json
from pathlib import Path

from verifier import filter_evidence


def _write_out_json(workspace_root: Path, uid: str, child_crds: list[dict]) -> None:
    """Write a minimal, wire-shape out.json for candidate uid under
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


def _filter_prompt() -> str:
    """A prompt shaped like system_filter.tmpl's rendered output: the ONE
    token on its own 2-space-indented line, with a distinguishable marker
    line before it — no reference leg (single-candidate, unlike the shadow
    prompt's candidate+reference pair)."""
    return (
        "Candidate under review (judge this planner's artifact blind):\n"
        f"  {filter_evidence.CANDIDATE_TOKEN}\n"
    )


def test_env_unset_returns_prompt_unchanged(tmp_path: Path, monkeypatch) -> None:
    """Behavior: with TIDE_FILTER_CANDIDATE_UID unset, substitute_filter_evidence
    returns the prompt unchanged — the no-op path every non-filter dispatch
    takes."""
    monkeypatch.delenv(filter_evidence.ENV_CANDIDATE_UID, raising=False)

    prompt = "Run the declared read-only gate command and report the result."
    out = filter_evidence.substitute_filter_evidence(prompt, str(tmp_path))

    assert out == prompt


def test_valid_out_json_substitutes_real_child_evidence(tmp_path: Path, monkeypatch) -> None:
    """Behavior: with the env set and envelopes/<uid>/out.json present and
    valid, the token is replaced by a bounded child-count/children summary
    read from that ONE uid's out.json."""
    monkeypatch.setenv(filter_evidence.ENV_CANDIDATE_UID, "candidate-uid")

    _write_out_json(
        tmp_path,
        "candidate-uid",
        [
            {"kind": "Task", "name": "add-farewell-function", "spec": {"promptPath": "children/1.json"}},
            {"kind": "Task", "name": "add-farewell-test", "spec": {"promptPath": "children/2.json"}},
        ],
    )

    out = filter_evidence.substitute_filter_evidence(_filter_prompt(), str(tmp_path))

    assert filter_evidence.CANDIDATE_TOKEN not in out
    assert "Child count: 2" in out
    assert "Task/add-farewell-function" in out
    assert "Task/add-farewell-test" in out


def test_zero_children_renders_real_visible_zero(tmp_path: Path, monkeypatch) -> None:
    """A candidate that completed and emitted nothing is NOT an error — it
    renders a real "Child count: 0", distinct from the unreadable case."""
    monkeypatch.setenv(filter_evidence.ENV_CANDIDATE_UID, "candidate-uid")
    _write_out_json(tmp_path, "candidate-uid", [])

    out = filter_evidence.substitute_filter_evidence(_filter_prompt(), str(tmp_path))

    assert "Child count: 0" in out
    assert "unreadable" not in out


def test_missing_out_json_is_fail_visible_never_crashes(tmp_path: Path, monkeypatch) -> None:
    """Behavior: a missing out.json substitutes an "envelope unreadable"
    block, never raises, never reads any other uid."""
    monkeypatch.setenv(filter_evidence.ENV_CANDIDATE_UID, "candidate-uid")
    # Deliberately no out.json written for candidate-uid (crashed before
    # writing) — and no sibling directory exists at all, so a bug that
    # somehow read a different uid would also fail-visible, not silently
    # substitute a wrong count.

    out = filter_evidence.substitute_filter_evidence(_filter_prompt(), str(tmp_path))

    assert "envelope unreadable" in out
    assert "Child count: 0" not in out, (
        "a missing out.json must NEVER render as a silent Child count: 0"
    )


def test_malformed_json_is_fail_visible_never_crashes(tmp_path: Path, monkeypatch) -> None:
    """Behavior: malformed JSON substitutes an "envelope unreadable" block,
    never raises."""
    monkeypatch.setenv(filter_evidence.ENV_CANDIDATE_UID, "candidate-uid")
    envelopes_dir = tmp_path / "envelopes" / "candidate-uid"
    envelopes_dir.mkdir(parents=True)
    (envelopes_dir / "out.json").write_text("{not valid json")

    out = filter_evidence.substitute_filter_evidence(_filter_prompt(), str(tmp_path))

    assert "envelope unreadable" in out
    assert "Child count: 0" not in out


def test_never_reads_a_different_sibling_uid(tmp_path: Path, monkeypatch) -> None:
    """Behavior: the reader is scoped to the ONE candidate UID set in the
    env — a sibling directory existing under a DIFFERENT uid must never be
    read, even when the candidate's own out.json is missing."""
    monkeypatch.setenv(filter_evidence.ENV_CANDIDATE_UID, "candidate-uid")
    # A DIFFERENT uid has a real, non-empty out.json — this must never leak
    # into the candidate's evidence block.
    _write_out_json(tmp_path, "some-other-sibling-uid", [{"kind": "Task", "name": "not-mine", "spec": {}}])

    out = filter_evidence.substitute_filter_evidence(_filter_prompt(), str(tmp_path))

    assert "not-mine" not in out
    assert "envelope unreadable" in out


def test_oversized_child_list_bounds_block_to_max_evidence_bytes(tmp_path: Path, monkeypatch) -> None:
    """Output is bounded to MAX_EVIDENCE_BLOCK_BYTES — mirrors
    shadow_evidence's identical tampering mitigation for this
    single-candidate seam."""
    monkeypatch.setenv(filter_evidence.ENV_CANDIDATE_UID, "candidate-uid")

    many_children = [
        {"kind": "Task", "name": f"child-{i:04d}-with-a-long-descriptive-name", "spec": {"promptPath": f"children/{i}.json", "note": "x" * 200}}
        for i in range(500)
    ]
    _write_out_json(tmp_path, "candidate-uid", many_children)

    out = filter_evidence.substitute_filter_evidence(_filter_prompt(), str(tmp_path))

    # The token line itself was 2-space-indented; the substituted block's
    # first line inherits that. Measure just the substituted block's own
    # byte length — strip the ONE trailing newline the template's own
    # "  {token}\n" line contributes after the token, which the block
    # itself never appends.
    block_start = out.index("Child count:")
    block = out[block_start:].rstrip("\n")
    assert len(block.encode("utf-8")) <= filter_evidence.MAX_EVIDENCE_BLOCK_BYTES
