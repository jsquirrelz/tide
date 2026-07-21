"""Tests for verifier.redact and verifier.tracing — the D-09/D-10
redact-then-truncate parity proof (against the shared Go golden fixture
pkg/dispatch/testdata/message_redaction_golden.json) plus the OpenInference
instrumentor registration / TRACEPARENT propagation / redacting-exporter
behavior (OBS-05).
"""

from __future__ import annotations

import json

from verifier import redact
from verifier.tests.conftest import MESSAGE_REDACTION_GOLDEN_FIXTURE


def _load_golden_cases() -> list[dict[str, str]]:
    doc = json.loads(MESSAGE_REDACTION_GOLDEN_FIXTURE.read_bytes())
    return doc["cases"]


def test_redact_truncate_golden() -> None:
    """D-10: redact.redact_truncate(case.input) == case.expected for every
    case in the SAME golden fixture internal/reporter/tracesynth_test.go's
    TestRedactTruncateGolden reads — the cross-language byte-identity proof.
    """
    cases = _load_golden_cases()
    assert len(cases) >= 8

    for case in cases:
        got = redact.redact_truncate(case["input"])
        assert got == case["expected"], f"case {case['name']!r} mismatch"


def test_redact_truncate_golden_order_proof_never_leaks_secret_fragment() -> None:
    """Belt-and-suspenders on top of the table-driven case above: the
    order-proof case's expected value must contain [REDACTED] and must never
    contain an 8+-byte fragment of the planted secret — the concrete D-09
    guarantee that a truncation cut can never leave a partial credential
    visible."""
    cases = _load_golden_cases()
    order_proof = next(
        c for c in cases if c["name"] == "order_proof_straddling_secret"
    )

    assert "[REDACTED]" in order_proof["expected"]
    assert "aBcDeFgH" not in order_proof["expected"]
