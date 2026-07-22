"""Tests for verifier.redact and verifier.tracing — the D-09/D-10
redact-then-truncate parity proof (against the shared Go golden fixture
pkg/dispatch/testdata/message_redaction_golden.json) plus the OpenInference
instrumentor registration / TRACEPARENT propagation / redacting-exporter
behavior (OBS-05).
"""

from __future__ import annotations

import json
from typing import Any

import opentelemetry.trace as otel_trace_module
import pytest
from opentelemetry import context as otel_context
from opentelemetry import trace as trace_api
from opentelemetry.sdk.resources import Resource
from opentelemetry.sdk.trace import ReadableSpan
from opentelemetry.sdk.trace.export.in_memory_span_exporter import InMemorySpanExporter
from opentelemetry.trace import SpanContext, SpanKind, TraceFlags
from opentelemetry.trace.status import Status, StatusCode
from opentelemetry.util._once import Once

from verifier import redact, tracing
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


# ---------------------------------------------------------------------------
# verifier.tracing — instrumentor registration, TRACEPARENT propagation,
# and the redacting-exporter last-mile wrapper (OBS-05).
# ---------------------------------------------------------------------------


def _build_readable_span(attributes: dict[str, Any]) -> ReadableSpan:
    """Construct a real (already-"ended") ReadableSpan carrying `attributes`
    — the shape [tracing._sanitize_span] receives from a real
    BatchSpanProcessor export call."""
    return ReadableSpan(
        name="test-span",
        context=SpanContext(
            trace_id=0x4BF92F3577B34DA6A3CE929D0E0E4736,
            span_id=0x00F067AA0BA902B7,
            is_remote=False,
            trace_flags=TraceFlags(TraceFlags.SAMPLED),
        ),
        parent=None,
        resource=Resource.create({}),
        attributes=attributes,
        events=(),
        links=(),
        kind=SpanKind.INTERNAL,
        status=Status(StatusCode.OK),
        start_time=0,
        end_time=1,
    )


@pytest.fixture
def reset_global_tracer_provider():
    """Reset OTel's global tracer-provider singleton around a test.

    opentelemetry.trace.set_tracer_provider() enforces "only once per
    process" — the real production constraint tracing.setup() is written
    for (it runs exactly once per pod). Tests that call tracing.setup()
    with a real provider need this reset so each test's call actually takes
    effect instead of silently no-op'ing against whichever test ran first —
    mirrors the OTel SDK's own test-suite reset idiom.
    """
    original_provider = otel_trace_module._TRACER_PROVIDER
    original_once = otel_trace_module._TRACER_PROVIDER_SET_ONCE
    otel_trace_module._TRACER_PROVIDER = None
    otel_trace_module._TRACER_PROVIDER_SET_ONCE = Once()
    yield
    otel_trace_module._TRACER_PROVIDER = original_provider
    otel_trace_module._TRACER_PROVIDER_SET_ONCE = original_once


def test_setup_noop_without_endpoint(monkeypatch) -> None:
    """D-11: an empty otlp_endpoint is a tracing-dark no-op — no provider
    registered, no exporter constructed."""
    monkeypatch.delenv("TRACEPARENT", raising=False)
    calls: list[object] = []
    monkeypatch.setattr(tracing, "LangChainInstrumentor", lambda: calls.append("instrumented") or object())

    before = trace_api.get_tracer_provider()
    tracing.setup("")
    after = trace_api.get_tracer_provider()

    assert after is before
    assert calls == []


def test_instrumentor_parents_under_traceparent(monkeypatch, reset_global_tracer_provider) -> None:
    """A3: TraceContextTextMapPropagator().extract() + context.attach() at
    setup() time is sufficient for a span created afterward (through the
    tracer this TracerProvider vends) to parent under the extracted W3C
    traceparent — the mechanism LangChainInstrumentor's auto-generated spans
    rely on via current-context inheritance."""
    trace_id_hex = "4bf92f3577b34da6a3ce929d0e0e4736"
    parent_span_id_hex = "00f067aa0ba902b7"
    monkeypatch.setenv("TRACEPARENT", f"00-{trace_id_hex}-{parent_span_id_hex}-01")

    saved_context = otel_context.get_current()
    exporter = InMemorySpanExporter()
    try:
        tracing.setup("collector.tide-system.svc:4317", exporter=exporter)

        tracer = trace_api.get_tracer(__name__)
        with tracer.start_as_current_span("test-span"):
            pass
        trace_api.get_tracer_provider().force_flush()
    finally:
        otel_context.attach(saved_context)

    spans = exporter.get_finished_spans()
    assert len(spans) == 1
    span = spans[0]
    assert format(span.context.trace_id, "032x") == trace_id_hex
    assert span.parent is not None
    assert format(span.parent.span_id, "016x") == parent_span_id_hex


def test_export_redacts_and_truncates_attributes() -> None:
    """D-09/D-10: a message-content attribute carrying a planted secret +
    >32 KiB of padding comes out redacted AND head+tail truncated, with no
    fragment of the secret surviving."""
    padding = "y" * 40000
    span = _build_readable_span(
        {
            "llm.input_messages.0.message.role": "user",
            "llm.input_messages.0.message.content": (
                f"here is a key: sk-ant-api03-aBcDeFgHiJkLmNoPqRsTuV {padding}"
            ),
        }
    )

    sanitized = tracing._sanitize_span(span)

    content = sanitized.attributes["llm.input_messages.0.message.content"]
    assert "[REDACTED]" in content
    assert "bytes truncated by TIDE" in content
    assert "aBcDeFgH" not in content
    # role attributes are never touched by redaction (no secret pattern in
    # a role string, and role attrs are exempt from the budget degrade).
    assert sanitized.attributes["llm.input_messages.0.message.role"] == "user"


def test_export_redacts_list_and_tuple_valued_attributes() -> None:
    """WR-03 regression: OTel span attributes may legally be a `list[str]`/
    `tuple[str, ...]`, not just a bare `str` — a future instrumentor
    attribute shape must not silently bypass redaction. Each string element
    is redacted individually and the original container type is preserved."""
    secret = "sk-ant-api03-aBcDeFgHiJkLmNoPqRsTuV"
    span = _build_readable_span(
        {
            "llm.input_messages.0.message.content": [f"here is a key: {secret}", "plain text"],
            "tool.tags": ("stable", secret),
            "tool.retry_counts": [1, 2, 3],  # non-str sequence: must pass through unchanged
        }
    )

    sanitized = tracing._sanitize_span(span)

    content_list = sanitized.attributes["llm.input_messages.0.message.content"]
    assert isinstance(content_list, list)
    assert "[REDACTED]" in content_list[0]
    assert secret not in content_list[0]
    assert content_list[1] == "plain text"

    tags_tuple = sanitized.attributes["tool.tags"]
    assert isinstance(tags_tuple, tuple)
    assert tags_tuple[0] == "stable"
    assert "[REDACTED]" in tags_tuple[1]
    assert secret not in tags_tuple[1]

    assert sanitized.attributes["tool.retry_counts"] == [1, 2, 3]


def test_joint_budget_degrades_larger_side_first() -> None:
    """D-10: when the input side's total content bytes alone exceed the
    joint MAX_SPAN_PAYLOAD_BYTES budget, input content attributes are
    dropped to role-only while the (small) output side stays intact —
    mirrors tracesynth.go's boundedSpanAttrs "larger side degrades first"
    rule."""
    attrs: dict[str, Any] = {}
    for i in range(20):
        attrs[f"llm.input_messages.{i}.message.role"] = "user"
        attrs[f"llm.input_messages.{i}.message.content"] = "a" * 30000  # 20 * 30000 = 600,000 B > 512 KiB
    attrs["llm.output_messages.0.message.role"] = "assistant"
    attrs["llm.output_messages.0.message.content"] = "short reply"

    span = _build_readable_span(attrs)
    sanitized = tracing._sanitize_span(span)

    for i in range(20):
        assert sanitized.attributes[f"llm.input_messages.{i}.message.role"] == "user"
        assert f"llm.input_messages.{i}.message.content" not in sanitized.attributes
    assert sanitized.attributes["llm.output_messages.0.message.role"] == "assistant"
    assert sanitized.attributes["llm.output_messages.0.message.content"] == "short reply"
