"""Tests for verifier.verdict — the Pydantic GateDecision/Finding pair + the
fail-closed classify_verdict classifier (D-02/D-04), proven against the
shared Go golden fixture pkg/dispatch/testdata/gate_decision_golden.json.

Also covers the `verify` extraction on EnvelopeIn and the verdict-carrying
write_termination_stub extension (D-03/D-05a) — both live here rather than
test_envelope.py per this plan's files_modified scope.
"""

from __future__ import annotations

import json
import os
import threading
from pathlib import Path

import pytest

from verifier import __main__ as entrypoint
from verifier import envelope, verdict
from verifier.tests.conftest import GOLDEN_FIXTURE


def test_golden_fixture_round_trip() -> None:
    """GateDecision.model_validate_json on the SAME
    pkg/dispatch/testdata/gate_decision_golden.json Plan 49-02 authored
    (D-02) — the cross-language parity proof. Value-equivalence, not a raw
    byte compare (key order differs across Go/Python serializers)."""
    golden_bytes = GOLDEN_FIXTURE.read_bytes()

    decoded = verdict.GateDecision.model_validate_json(golden_bytes)

    assert decoded.verdict == verdict.Verdict.REPAIRABLE
    assert decoded.summary
    assert len(decoded.findings) >= 1
    finding = decoded.findings[0]
    assert finding.dimension
    assert finding.severity
    assert finding.confidence
    assert finding.evidence
    assert finding.suggested_fix

    # Re-dump and re-validate to prove value-equivalence (NOT byte compare —
    # key order differs across Go/Python JSON serializers).
    redumped = decoded.model_dump_json(by_alias=True)
    reparsed = verdict.GateDecision.model_validate_json(redumped)
    assert reparsed == decoded


def test_gate_decision_dict_factory_produces_valid_decision(gate_decision_dict) -> None:
    payload = gate_decision_dict()

    decoded = verdict.GateDecision.model_validate(payload)

    assert decoded.verdict == verdict.Verdict.REPAIRABLE
    assert verdict.classify_verdict(json.dumps(payload)) == verdict.Verdict.REPAIRABLE


@pytest.mark.parametrize(
    "raw,want",
    [
        ("", verdict.Verdict.BLOCKED),
        ('{"summary":"looks fine","findings":[]}', verdict.Verdict.BLOCKED),
        ("{not valid json", verdict.Verdict.BLOCKED),
        ('{"verdict":"APPROVED","summary":"ok","findings":[]}', verdict.Verdict.APPROVED),
        # REPAIRABLE positive control — mirrors Go's ValidRepairable row (IN-03),
        # proving the classifier returns each terminal, not only APPROVED/BLOCKED.
        (
            '{"verdict":"REPAIRABLE","summary":"needs a fix","findings":[]}',
            verdict.Verdict.REPAIRABLE,
        ),
        # Recognized JSON, unknown verdict string → fails closed to BLOCKED via
        # the classifier's ValueError branch; mirrors Go's
        # TestClassifyVerdict_UnrecognizedVerdictField (IN-03).
        ('{"verdict":"REJECTED","summary":"stale vocabulary"}', verdict.Verdict.BLOCKED),
    ],
)
def test_classify_verdict_fails_closed(raw: str, want: verdict.Verdict) -> None:
    assert verdict.classify_verdict(raw) == want


def test_parse_gate_decision_preserves_summary_and_findings() -> None:
    raw = json.dumps(
        {
            "verdict": "REPAIRABLE",
            "summary": "one deviation found",
            "findings": [
                {
                    "dimension": "correctness",
                    "severity": "advisory",
                    "confidence": "medium",
                    "evidence": "model differs from baseline",
                    "suggestedFix": "re-run with the baseline model",
                }
            ],
        }
    )

    decoded = verdict.parse_gate_decision(raw)

    assert decoded.verdict == verdict.Verdict.REPAIRABLE
    assert decoded.summary == "one deviation found"
    assert len(decoded.findings) == 1
    assert decoded.findings[0].dimension == "correctness"


def test_a_decision_reads_nested_values_sent_as_text() -> None:
    from verifier.stage_outcome_check import StageOutcomeDecision

    finding, criterion = {"severity": "blocker", "evidence": "x"}, {"id": "both", "verdict": "REPAIRABLE", "reason": "x"}
    body = {"verdict": "REPAIRABLE", "findings": [finding], "criteria": [criterion], "noWork": None}
    texts = body | {key: json.dumps(body[key]) for key in ("findings", "criteria", "noWork")}
    assert StageOutcomeDecision.model_validate(texts) == StageOutcomeDecision.model_validate(body)
    with pytest.raises(ValueError, match="not valid JSON"):
        StageOutcomeDecision.model_validate(body | {"findings": '[{"evidence": "says \\"no\\"}]'})


@pytest.mark.parametrize(
    "raw",
    [
        "",
        "{not valid json",
        '{"summary":"no verdict field","findings":[]}',
        '{"verdict":"REJECTED"}',
    ],
)
def test_parse_gate_decision_fails_closed_matches_classify_verdict(raw: str) -> None:
    """parse_gate_decision's verdict enum must NEVER diverge from
    classify_verdict on the same input — the fail-closed guarantee this
    phase's whole raison d'être depends on."""
    decoded = verdict.parse_gate_decision(raw)

    assert decoded.verdict == verdict.classify_verdict(raw)
    assert decoded.verdict == verdict.Verdict.BLOCKED
    assert decoded.summary == ""
    assert decoded.findings == []


def test_verify_extraction_round_trips(tmp_path: Path, envelope_in_dict) -> None:
    # gateCommand is a STRING on the Go wire contract (VerifyContext.GateCommand
    # is `string`, envelope.go:399; Go tests use "go test ./..."), not an argv
    # list — keep the Python fixture's encoded shape identical to Go (IN-02).
    payload = envelope_in_dict(verify={"gateCommand": "make test"})
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(payload))

    env = envelope.read_envelope_in(in_path)

    assert env.verify == {"gateCommand": "make test"}


def test_verify_missing_parses_fine(tmp_path: Path, envelope_in_dict) -> None:
    payload = envelope_in_dict()
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(payload))

    env = envelope.read_envelope_in(in_path)

    assert env.verify is None


@pytest.mark.parametrize("bad_verify", ["not-an-object", 42, ["verify"]])
def test_verify_rejects_non_object(tmp_path: Path, envelope_in_dict, bad_verify) -> None:
    """WR-01 fail-closed precedent applied to `verify`: a non-object value
    must raise EnvelopeError, never an uncaught AttributeError."""
    payload = envelope_in_dict(verify=bad_verify)
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(payload))

    with pytest.raises(envelope.EnvelopeError, match="verify"):
        envelope.read_envelope_in(in_path)


def test_read_envelope_in_still_tolerates_unknown_fields_with_verify(
    tmp_path: Path, envelope_in_dict
) -> None:
    """Adding `verify` must not weaken the accept-and-ignore contract for
    OTHER unknown top-level keys (test_envelope.py:78-86 stays green)."""
    payload = envelope_in_dict(futureField="something-phase-49-adds")
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(payload))

    env = envelope.read_envelope_in(in_path)

    assert env.raw["futureField"] == "something-phase-49-adds"


def test_write_termination_stub_with_verdict_fields_stays_small(tmp_path: Path) -> None:
    stub_path = tmp_path / "termination-log"

    envelope.write_termination_stub(
        stub_path,
        exit_code=0,
        gate_decision="REPAIRABLE",
        findings_count=3,
        high_severity_count=1,
    )

    data = stub_path.read_bytes()
    assert len(data) < envelope.TERMINATION_STUB_MAX_BYTES
    parsed = json.loads(data)
    assert parsed["gateDecision"] == "REPAIRABLE"
    assert parsed["findingsCount"] == 3
    assert parsed["highSeverityCount"] == 1


def _write_stub_with_timeout(timeout: float = 8.0, **kwargs) -> bool:
    """Run write_termination_stub on a daemon thread and join with a timeout.

    Returns True if it returned, False if it was still running at `timeout` —
    the direct regression proof for WR-01 (a spinning truncation loop never
    joins). No pytest-timeout plugin is in the lockfiles, so a bare hang would
    stall the whole suite; the daemon thread lets a regression fail fast
    instead (the abandoned thread dies with the interpreter)."""
    done = threading.Event()

    def _run() -> None:
        envelope.write_termination_stub(**kwargs)
        done.set()

    worker = threading.Thread(target=_run, daemon=True)
    worker.start()
    worker.join(timeout)
    return done.is_set()


def test_write_termination_stub_does_not_hang_on_oversized_bounded_field(
    tmp_path: Path,
) -> None:
    """WR-01 regression: when a NON-reason field (gateDecision) alone exceeds
    the 4 KB cap, the truncation loop must not spin forever. reason is dropped
    entirely once the "...(truncated)" marker can no longer fit, which trips
    the `and reason` guard so the finalizer returns — a hung finalizer never
    writes the termination message. The doc itself can still exceed the cap
    here (gateDecision alone overflows — an upstream-misuse case K8s
    truncates), so this asserts graceful termination + reason-drop, not the
    <4096 bound."""
    stub_path = tmp_path / "termination-log"

    returned = _write_stub_with_timeout(
        path=stub_path,
        exit_code=1,
        reason="short",
        gate_decision="Z" * 5000,  # bounded enum by contract; oversized here to prove the guard
        findings_count=1,
        high_severity_count=1,
    )

    assert returned, "write_termination_stub hung (WR-01 infinite truncation loop)"
    parsed = json.loads(stub_path.read_bytes())
    assert parsed["reason"] == ""  # dropped entirely once the marker no longer fits


def test_write_termination_stub_truncates_huge_reason_strictly_under_cap(
    tmp_path: Path,
) -> None:
    """WR-02 parity + boundary: a huge reason with a bounded gateDecision is
    truncated until the doc is STRICTLY < 4096 bytes — matching Go's
    TestNewTerminationStub_StaysSmall (`len(data) < 4096`), never the exact
    4096 the old `> 4096` condition permitted."""
    stub_path = tmp_path / "termination-log"

    returned = _write_stub_with_timeout(
        path=stub_path,
        exit_code=1,
        reason="X" * 20_000,
        gate_decision="REPAIRABLE",
        findings_count=3,
        high_severity_count=1,
    )

    assert returned, "write_termination_stub hung (WR-01/WR-02 truncation loop)"
    data = stub_path.read_bytes()
    # Strictly under, not <= : the one-byte parity fix with Go's < 4096.
    assert len(data) < envelope.TERMINATION_STUB_MAX_BYTES
    assert len(data) != envelope.TERMINATION_STUB_MAX_BYTES


# ---------------------------------------------------------------------------
# T-51-02: deterministic out-of-band gate-command dominance (Phase 51 D-06).
# ---------------------------------------------------------------------------


def _approved_llm_result(summary: str = "LLM says fine") -> str:
    return json.dumps({"verdict": "APPROVED", "summary": summary, "findings": []})


def test_gate_command_dominance_forces_non_approved_on_red_command(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    """T-51-02, the milestone's raison d'être: a red gate on ONE of several
    resolved pass-criterion commands ALWAYS dominates an LLM APPROVED,
    proven by injecting a fake LLM that unconditionally returns APPROVED
    alongside one real failing shell command among several passing ones."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    # main() mutates os.environ["TIDE_GATE_COMMAND"] directly (a real,
    # process-wide side effect — it must, to be visible to the agent's own
    # subprocess calls). setenv (not delenv) here guarantees monkeypatch
    # registers a restore action regardless of whether the key was already
    # absent, so main()'s internal mutation cannot leak into later tests.
    monkeypatch.setenv("TIDE_GATE_COMMAND", "pytest-leak-guard")
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            envelope_in_dict(
                provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"},
                verify={"gateCommand": "true", "commands": ["true", "false", "true"]},
            )
        )
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=lambda model, prompt, *, usage_sink=None: _approved_llm_result(),
    )

    assert exit_code == 0  # the verifier process itself ran to completion
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["verdict"]["verdict"] in ("REPAIRABLE", "BLOCKED")
    gate_findings = [f for f in out["verdict"]["findings"] if f["dimension"] == "gate-command"]
    assert len(gate_findings) == 1
    assert gate_findings[0]["severity"] == "blocker"
    assert "exit_code=1" in gate_findings[0]["evidence"]

    stub = json.loads(stub_path.read_text())
    assert stub["gateDecision"] in ("REPAIRABLE", "BLOCKED")
    assert stub["highSeverityCount"] == 1


def test_gate_command_all_green_plus_llm_approved_stays_approved(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    """The counterpart to the dominance case: when every resolved command
    exits zero AND the LLM judge returns APPROVED, the assembled verdict
    stays APPROVED — dominance only ever pulls a verdict down, never up."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    monkeypatch.setenv("TIDE_GATE_COMMAND", "pytest-leak-guard")  # see leak-guard note above
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            envelope_in_dict(
                provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"},
                verify={"gateCommand": "true", "commands": ["true", "true"]},
            )
        )
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=lambda model, prompt, *, usage_sink=None: _approved_llm_result("all clear"),
    )

    assert exit_code == 0
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["verdict"]["verdict"] == "APPROVED"
    assert out["verdict"]["findings"] == []

    stub = json.loads(stub_path.read_text())
    assert stub["gateDecision"] == "APPROVED"
    assert stub["highSeverityCount"] == 0


def test_empty_commands_list_stays_fail_closed_never_approved(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    """Empty/absent env.verify.commands (no authored pass-criteria) stays
    fail-closed — no gate ran, so the verdict can never be APPROVED, even
    when the LLM judge says APPROVED (mirrors tools.py's
    fail-closed-if-empty discipline)."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            envelope_in_dict(
                provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"},
                verify={"gateCommand": "", "commands": []},
            )
        )
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=lambda model, prompt, *, usage_sink=None: _approved_llm_result("nothing to check"),
    )

    assert exit_code == 0
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["verdict"]["verdict"] != "APPROVED"


def test_system_level_dispatch_with_no_verify_writes_llm_verdict_directly(
    tmp_path: Path, envelope_in_dict
) -> None:
    """Phase 55 SC1 regression: a System-loop dispatch (role=verifier,
    level=system, NO env.verify — internal/systemloop/experiment_controller.go
    never sets EnvelopeIn.Verify) must have its LLM judgment actually
    written, not silently dropped. Before this fix, verdict_out stayed None
    unconditionally whenever command_results was None, so `out.json` never
    carried a "verdict" key at all and the Go-side ClassifyVerdict fail-closed
    every System-loop dispatch to BLOCKED regardless of the LLM's real
    judgment (found live on kind: a real APPROVED-worthy candidate came back
    BLOCKED with an empty gateDecision)."""
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            envelope_in_dict(
                role="verifier",
                level="system",
                provider={"vendor": "anthropic", "model": "claude-opus-4-8"},
            )
        )
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=lambda model, prompt, *, usage_sink=None: _approved_llm_result("candidate meets baseline"),
    )

    assert exit_code == 0
    out = json.loads((tmp_path / "out.json").read_text())
    assert "verdict" in out
    assert out["verdict"]["verdict"] == "APPROVED"
    assert out["verdict"]["summary"] == "candidate meets baseline"

    stub = json.loads(stub_path.read_text())
    assert stub["gateDecision"] == "APPROVED"


def test_system_level_dispatch_stays_fail_closed_on_unparseable_llm_output(
    tmp_path: Path, envelope_in_dict
) -> None:
    """The System-loop pure-judgment path is fail-closed exactly like every
    other verdict path: prose (no structured_response) never becomes a
    silent APPROVED."""
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            envelope_in_dict(
                role="verifier",
                level="system",
                provider={"vendor": "anthropic", "model": "claude-opus-4-8"},
            )
        )
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=lambda model, prompt, *, usage_sink=None: "I think this looks fine.",
    )

    assert exit_code == 0
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["verdict"]["verdict"] == "BLOCKED"


# ---------------------------------------------------------------------------
# Phase 60 plan 12 (T-60-12-01/02/03): structural executor-floor gate
# dominance. relap-5's exact live shape — a level=='system' floor dispatch
# whose captured candidate gate result could only have read FAIL/unavailable,
# but whose LLM narrated "passing gate result" and the verdict was written
# APPROVED anyway, because __main__.py trusted the LLM's GateDecision
# directly with no code-level cross-check. These tests inject the captured
# gate result by monkeypatching executor_evidence.substitute_executor_evidence
# (isolating the __main__ dominance logic from the worktree/subprocess
# machinery, which test_executor_evidence.py covers directly).
# ---------------------------------------------------------------------------


def test_executor_floor_gate_dominance_forces_non_approved_on_red_candidate_gate(
    tmp_path: Path, monkeypatch, envelope_in_dict
) -> None:
    """RED (the relap-5 shape): a captured candidate gate result that is NOT
    exactly PASS must structurally downgrade an LLM APPROVED to REPAIRABLE
    with an explicit gate-command blocker finding — code-enforced, not
    prompt-encouraged. Fails against HEAD (pre-plan-60-12), which trusts the
    LLM's GateDecision directly and writes APPROVED."""
    monkeypatch.setattr(
        entrypoint.executor_evidence,
        "substitute_executor_evidence",
        lambda prompt, workspace_root: (
            prompt,
            entrypoint.executor_evidence.ExecutorFloorGateEvidence(
                candidate_gate_result="FAIL (exit_code=1)", reference_gate_result="PASS"
            ),
        ),
    )
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            envelope_in_dict(
                role="verifier",
                level="system",
                provider={"vendor": "anthropic", "model": "claude-opus-4-8"},
            )
        )
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=lambda model, prompt, *, usage_sink=None: _approved_llm_result(
            "diff correctly implements the task with passing gate result"
        ),
    )

    assert exit_code == 0
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["verdict"]["verdict"] == "REPAIRABLE"
    gate_findings = [f for f in out["verdict"]["findings"] if f["dimension"] == "gate-command"]
    assert len(gate_findings) == 1
    assert gate_findings[0]["severity"] == "blocker"
    assert "FAIL (exit_code=1)" in gate_findings[0]["evidence"]
    # T-60-12-02 auditability: the captured gate result is persisted into
    # the verdict's own summary, not just the finding.
    assert "candidate=FAIL (exit_code=1)" in out["verdict"]["summary"]

    stub = json.loads(stub_path.read_text())
    assert stub["gateDecision"] == "REPAIRABLE"
    assert stub["highSeverityCount"] == 1


def test_executor_floor_gate_dominance_never_pulls_blocked_back_up(
    tmp_path: Path, monkeypatch, envelope_in_dict
) -> None:
    """RED variant: when the LLM itself already returned BLOCKED, a red
    candidate gate result must not soften it to REPAIRABLE — dominance only
    ever pulls a verdict DOWN, never up past what the LLM itself already
    said. BLOCKED stays BLOCKED, still carrying the gate-command blocker
    finding."""
    monkeypatch.setattr(
        entrypoint.executor_evidence,
        "substitute_executor_evidence",
        lambda prompt, workspace_root: (
            prompt,
            entrypoint.executor_evidence.ExecutorFloorGateEvidence(
                candidate_gate_result="unavailable — no fixture gate command was resolved for this rung",
                reference_gate_result="PASS",
            ),
        ),
    )
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            envelope_in_dict(
                role="verifier",
                level="system",
                provider={"vendor": "anthropic", "model": "claude-opus-4-8"},
            )
        )
    )
    stub_path = tmp_path / "termination-log"
    blocked_llm_result = json.dumps(
        {"verdict": "BLOCKED", "summary": "candidate diverges materially", "findings": []}
    )

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=lambda model, prompt, *, usage_sink=None: blocked_llm_result,
    )

    assert exit_code == 0
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["verdict"]["verdict"] == "BLOCKED"
    gate_findings = [f for f in out["verdict"]["findings"] if f["dimension"] == "gate-command"]
    assert len(gate_findings) == 1
    assert gate_findings[0]["severity"] == "blocker"

    stub = json.loads(stub_path.read_text())
    assert stub["gateDecision"] == "BLOCKED"


def test_executor_floor_gate_dominance_preserves_genuine_pass_approved(
    tmp_path: Path, monkeypatch, envelope_in_dict
) -> None:
    """NEGATIVE (must never over-downgrade, T-60-12-03): a candidate gate
    result of exactly PASS leaves the LLM's APPROVED untouched — dominance
    only ever pulls a verdict down, never converts a legitimate approval."""
    monkeypatch.setattr(
        entrypoint.executor_evidence,
        "substitute_executor_evidence",
        lambda prompt, workspace_root: (
            prompt,
            entrypoint.executor_evidence.ExecutorFloorGateEvidence(
                candidate_gate_result="PASS", reference_gate_result="PASS"
            ),
        ),
    )
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            envelope_in_dict(
                role="verifier",
                level="system",
                provider={"vendor": "anthropic", "model": "claude-opus-4-8"},
            )
        )
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=lambda model, prompt, *, usage_sink=None: _approved_llm_result("candidate meets baseline"),
    )

    assert exit_code == 0
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["verdict"]["verdict"] == "APPROVED"
    gate_findings = [f for f in out["verdict"]["findings"] if f["dimension"] == "gate-command"]
    assert gate_findings == []
    # Auditable even on the PASS path — the summary carries the annotation,
    # never just a silent pass-through.
    assert "candidate=PASS" in out["verdict"]["summary"]

    stub = json.loads(stub_path.read_text())
    assert stub["gateDecision"] == "APPROVED"
    assert stub["highSeverityCount"] == 0


def test_run_commands_out_of_band_records_timeout_as_nonzero(
    monkeypatch, fixture_worktree: Path
) -> None:
    """ME-03: a gate command that exceeds GATE_COMMAND_TIMEOUT_SECONDS raises
    subprocess.TimeoutExpired. The call site is OUTSIDE main()'s try/except, so
    an uncaught timeout would abort main() with a traceback before a structured
    verdict/stub is written. _run_commands_out_of_band must instead record the
    timed-out command as a non-zero (124) so _assemble_verdict emits the
    deterministic gate-command blocker finding.

    Phase 63 plan 63-14: the return element widened from a two-tuple
    (command, exit_code) to a three-tuple (command, exit_code, output) — a
    timed-out command's output is an explicit timeout marker, never empty."""
    # Shrink the timeout so a hanging command trips it fast, yet leave a
    # loaded host room to start a shell for the command that finishes.
    monkeypatch.setattr(entrypoint.tools, "GATE_COMMAND_TIMEOUT_SECONDS", 2.5)

    results = entrypoint._run_commands_out_of_band(
        ["true", "sleep 30"], str(fixture_worktree)
    )

    assert len(results) == 2
    assert results[0][0] == "true"
    assert results[0][1] == 0
    assert results[1][0] == "sleep 30"
    assert results[1][1] == 124
    assert "timed out after 2.5s" in results[1][2]

    # And the timed-out command forces a non-APPROVED verdict with a
    # gate-command blocker finding (structured, not a crash).
    decision = entrypoint._assemble_verdict("gate_decision: APPROVED", results)
    assert decision.verdict in (verdict.Verdict.REPAIRABLE, verdict.Verdict.BLOCKED)
    gate_findings = [f for f in decision.findings if f.dimension == "gate-command"]
    assert len(gate_findings) == 1
    assert "exit_code=124" in gate_findings[0].evidence
    assert "timed out after 2.5s" in gate_findings[0].evidence


def test_assembled_verdict_keeps_what_the_verifier_found() -> None:
    """Incident 2026-12-25: a rejected Task's receipt had no findings, and its
    summary held the verifier's whole JSON document as one line."""
    found = {"dimension": "correctness", "severity": "major", "confidence": "high",
             "evidence": "ledger.py:12 drops the last record", "suggestedFix": "flush at end of input"}
    said = json.dumps({"verdict": "REPAIRABLE", "summary": "one record is lost", "findings": [found]})

    passed = entrypoint._assemble_verdict(said, [("make test", 0, "")])
    assert (passed.verdict, passed.summary) == (verdict.Verdict.REPAIRABLE, "one record is lost")
    assert [f.model_dump(by_alias=True) for f in passed.findings] == [found]

    failed = entrypoint._assemble_verdict(said, [("make test", 2, "boom")])
    assert [f.dimension for f in failed.findings] == ["gate-command", "correctness"]
    assert failed.summary == "1 of 1 gate command(s) failed"

    prose = entrypoint._assemble_verdict("it looks fine\nto me", [("make test", 0, "")])
    assert (prose.verdict, prose.summary, prose.findings) == (verdict.Verdict.BLOCKED, "it looks fine to me", [])


def test_timed_out_gate_command_writes_structured_verdict_not_crash(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    """ME-03 end-to-end: a hanging gate command drives main() to a clean exit
    with a structured out.json + termination stub — not an unhandled
    TimeoutExpired traceback that loses the deterministic finding."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    monkeypatch.setenv("TIDE_GATE_COMMAND", "pytest-leak-guard")
    monkeypatch.setattr(entrypoint.tools, "GATE_COMMAND_TIMEOUT_SECONDS", 0.2)
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            envelope_in_dict(
                provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"},
                verify={"gateCommand": "sleep 5", "commands": ["sleep 5"]},
            )
        )
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=lambda model, prompt, *, usage_sink=None: _approved_llm_result(),
    )

    assert exit_code == 0  # the verifier process ran to completion, no traceback
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["verdict"]["verdict"] in ("REPAIRABLE", "BLOCKED")
    gate_findings = [f for f in out["verdict"]["findings"] if f["dimension"] == "gate-command"]
    assert len(gate_findings) == 1
    assert "exit_code=124" in gate_findings[0]["evidence"]

    stub = json.loads(stub_path.read_text())
    assert stub["gateDecision"] in ("REPAIRABLE", "BLOCKED")


def _run_verifier(tmp_path: Path, envelope_in_dict, run_agent_fn, **overrides) -> dict:
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(envelope_in_dict(
        provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"}, **overrides,
    )))
    assert entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(tmp_path / "termination-log"),
        build_model=lambda env: object(),
        run_agent_fn=run_agent_fn,
    ) == 0
    return json.loads((tmp_path / "out.json").read_text())


def test_verifier_tool_returns_the_recorded_gate_result(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    """A verifier's worktree cannot change, so the model must see the recorded
    run. A second run can only spend time or, by timing out, contradict the
    evidence (live coding pass, 2026-12-24: recorded exit 0, the tool's own run
    exit 124, correct work rejected)."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    monkeypatch.setenv("TIDE_GATE_COMMAND", "leak-guard")
    runs = tmp_path / "runs"
    command = f"echo ran >> {runs}; echo recorded-output"
    seen: list[str] = []

    def _judge(model, prompt, *, usage_sink=None) -> str:  # noqa: ARG001
        seen.append(entrypoint.tools.run_gate_command.invoke({}))
        return _approved_llm_result()

    out = _run_verifier(tmp_path, envelope_in_dict, _judge, verify={"gateCommand": command, "commands": [command]})

    assert runs.read_text().splitlines() == ["ran"]
    assert "exit_code=0" in seen[0] and "recorded-output" in seen[0]
    assert out["verdict"]["verdict"] == "APPROVED"


@pytest.mark.parametrize("wall_clock, bounds_expected", [
    (3600, [2400, 1900, 1400]), (900, [600, 100, 60]), (300, [120, 60, 60]),
])
def test_gate_commands_may_use_the_job_wall_clock(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict, wall_clock, bounds_expected
) -> None:
    """A test suite longer than a minute must be verifiable: the commands get
    the Job's wall clock less what the model needs, and share it in turn."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    monkeypatch.setenv("TIDE_GATE_COMMAND", "leak-guard")
    clock = [1000.0]
    monkeypatch.setattr(entrypoint.tools.time, "monotonic", lambda: clock[0])
    bounds: list[float] = []

    def _staged(command, source_dir, timeout):  # noqa: ARG001
        bounds.append(timeout)
        clock[0] += 500
        return 0, "exit_code=0"

    monkeypatch.setattr(entrypoint.tools, "run_command_in_staged_copy", _staged)
    _run_verifier(
        tmp_path, envelope_in_dict, lambda model, prompt, *, usage_sink=None: _approved_llm_result(),
        caps={"wallClockSeconds": wall_clock, "iterations": 10, "inputTokens": 1, "outputTokens": 1},
        verify={"gateCommand": "first", "commands": ["first", "second", "third"]},
    )

    assert bounds == bounds_expected


def test_the_envelope_bounds_the_model_rounds(tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    limits: list[int] = []

    def _spy_run_agent(model, prompt, *, usage_sink=None) -> str:  # noqa: ARG001
        limits.append(entrypoint.agent.recursion_limit())
        return _approved_llm_result()

    for iterations in (10, 20):
        _run_verifier(
            tmp_path, envelope_in_dict, _spy_run_agent,
            caps={"wallClockSeconds": 900, "iterations": iterations, "inputTokens": 1, "outputTokens": 1},
            verify={"gateCommand": "true", "commands": ["true"]},
        )
    # One step beyond the rounds lets the loop end itself.
    assert limits[1] - 1 == 2 * (limits[0] - 1)


@pytest.mark.parametrize("caps", [None, {}, {"wallClockSeconds": 0}, {"wallClockSeconds": "900"}, {"wallClockSeconds": True}])
def test_gate_timeout_without_a_usable_wall_clock_is_the_floor(caps) -> None:
    entrypoint.tools.begin_gate_commands((caps or {}).get("wallClockSeconds"))
    assert entrypoint.tools.gate_command_timeout() == entrypoint.tools.GATE_COMMAND_TIMEOUT_SECONDS


def test_tide_gate_command_env_set_from_canonical_gate_command_before_agent_runs(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    """TIDE_GATE_COMMAND is set from env.verify.gateCommand (the canonical
    primary) before the agent runs, so the LLM's run_gate_command tool still
    functions as advisory narration. Pre-seeding a stale sentinel (via
    setenv, not delenv — see leak-guard note above) proves main() actually
    OVERWRITES it, not merely that it happens to be present."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    monkeypatch.setenv("TIDE_GATE_COMMAND", "stale-value-should-be-overwritten")
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            envelope_in_dict(
                provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"},
                verify={"gateCommand": "make test", "commands": ["true"]},
            )
        )
    )
    stub_path = tmp_path / "termination-log"
    seen: dict[str, str] = {}

    def _spy_run_agent(model, prompt, *, usage_sink: dict | None = None) -> str:  # noqa: ARG001
        seen["gate_command_env"] = os.environ.get("TIDE_GATE_COMMAND", "")
        return _approved_llm_result()

    entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_spy_run_agent,
    )

    assert seen["gate_command_env"] == "make test"


def test_main_rejects_verify_dispatch_from_wrong_vendor(
    tmp_path: Path, envelope_in_dict
) -> None:
    """Phase 63 D-08/PROV-01: SUPPORTED_VENDORS is the IMAGE-CAPABILITY gate
    ({"anthropic", "openai"} as of this plan) — the image refuses any vendor
    outside that set ("google" here, a recognized-but-not-yet-enabled
    vendor per pkg/dispatch.enabledVendors; Gemini is out of scope this
    milestone) at startup, before any gate-command work happens."""
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            envelope_in_dict(
                provider={"vendor": "google", "model": "gemini-x"},
                verify={"gateCommand": "true", "commands": ["true"]},
            )
        )
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(in_path=str(in_path), termination_message_path=str(stub_path))

    assert exit_code != 0
    stub = json.loads(stub_path.read_text())
    assert "vendor" in stub["reason"]
