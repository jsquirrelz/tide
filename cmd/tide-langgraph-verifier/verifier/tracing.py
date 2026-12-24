"""OpenInference LangChain instrumentation + redacting OTLP export (OBS-05).

The shared module (D-09) the forthcoming unified authoring image (Phase 58)
inherits: registers `LangChainInstrumentor` against a `TracerProvider` wired
to an OTLP gRPC exporter, extracts the already-stamped `TRACEPARENT` env var
(Phase 43 PROP-01, podjob/jobspec.go:538) so native spans parent under the
manager's dispatch-span tree, and applies the D-10 redact-then-truncate
chokepoint (verifier/redact.py, a character-for-character port of
internal/harness/redact's secret patterns and the redact-then-truncate
shape) to every
exported span's string attribute content before it ever leaves the pod.

# No-op posture (D-11)

`setup()` is a no-op when `otlp_endpoint` is empty — mirrors
internal/otelinit's tracing-dark fallback (internal/otelinit/doc.go): no
TracerProvider is registered, no exporter is constructed, `python -m
verifier` behaves exactly as it does today. Call `setup()` exactly once,
early in `__main__.main()`, before any agent/model construction.
"""

from __future__ import annotations

import os
from collections.abc import Sequence
from typing import Any

from opentelemetry import context as otel_context
from opentelemetry import trace as trace_api
from opentelemetry.exporter.otlp.proto.grpc.trace_exporter import OTLPSpanExporter
from opentelemetry.sdk.trace import ReadableSpan, TracerProvider
from opentelemetry.sdk.trace.export import BatchSpanProcessor, SpanExporter
from opentelemetry.trace.propagation.tracecontext import TraceContextTextMapPropagator
from openinference.instrumentation.langchain import LangChainInstrumentor

from verifier import redact

_provider: TracerProvider | None = None

# OpenInference attribute-key prefixes (openinference.semconv.trace's
# SpanAttributes.LLM_INPUT_MESSAGES/LLM_OUTPUT_MESSAGES/INPUT_VALUE/
# OUTPUT_VALUE — spelled as literals here, mirroring the RESEARCH.md code
# example, since the semconv package is already a transitive dependency of
# openinference-instrumentation-langchain and this module needs only these
# four string shapes). Per-message attributes are flattened by the
# instrumentor as "llm.input_messages.<i>.message.<field>".
_INPUT_MESSAGES_PREFIX = "llm.input_messages."
_OUTPUT_MESSAGES_PREFIX = "llm.output_messages."
_INPUT_VALUE_KEY = "input.value"
_OUTPUT_VALUE_KEY = "output.value"
_ROLE_SUFFIX = ".message.role"


class RedactingOTLPSpanExporter(OTLPSpanExporter):
    """Last-mile redact-then-truncate wrapper (D-10).

    Overrides [export], never a span-processor end-of-span mutation hook —
    OpenInference's own documented last-mile pattern for span-content
    transformation, because a finished ReadableSpan's attributes are a
    frozen `BoundedAttributes` mapping on the pinned opentelemetry-sdk
    (confirmed this session: mutating it in place raises TypeError once a
    span has ended — RESEARCH.md Assumption A2, resolved). [_sanitize_span]
    therefore builds a NEW ReadableSpan per span carrying sanitized
    attributes rather than mutating the original.
    """

    def export(self, spans: Sequence[ReadableSpan]) -> Any:
        sanitized = [_sanitize_span(span) for span in spans]
        return super().export(sanitized)


def _sanitize_value(value: Any) -> Any:
    """Redact-truncate a single span attribute value through
    [redact.redact_truncate]. OTel span attributes are legally `str`,
    `bool`, `int`, `float`, or a homogeneous sequence of one of those
    (SpanAttributes semconv) — a bare `isinstance(value, str)` check misses
    the sequence case entirely, silently passing a `list[str]`/`tuple[str,
    ...]` value through unredacted (WR-03). Every `str` element of a
    `list`/`tuple` is redacted individually, preserving the original
    container type; non-`str` scalars and non-`str` sequence elements pass
    through unchanged (no secret pattern can live in a bool/int/float).
    Fails toward redaction: an unrecognized-but-string-bearing shape must
    never silently skip past this function."""
    if isinstance(value, str):
        return redact.redact_truncate(value)
    if isinstance(value, (list, tuple)):
        return type(value)(_sanitize_value(item) for item in value)
    return value


def _sanitize_span(span: ReadableSpan) -> ReadableSpan:
    """Return a new ReadableSpan with every string (and string-sequence)
    attribute value passed through [redact.redact_truncate] (D-09: redact
    FIRST, truncate SECOND — applies uniformly to message content, tool-call
    arguments, and the input.value/output.value blobs the instrumentor
    emits), followed by the D-10 joint whole-span budget degrade (mirrors
    tracesynth.go's boundedSpanAttrs, :534-567)."""
    attrs: dict[str, Any] = {key: _sanitize_value(value) for key, value in span.attributes.items()}
    attrs = _apply_joint_budget(attrs)
    return ReadableSpan(
        name=span.name,
        context=span.context,
        parent=span.parent,
        resource=span.resource,
        attributes=attrs,
        events=span.events,
        links=span.links,
        kind=span.kind,
        instrumentation_scope=span.instrumentation_scope,
        status=span.status,
        start_time=span.start_time,
        end_time=span.end_time,
    )


def _side_of(key: str) -> str | None:
    """Classify an attribute key as belonging to the "input" side, the
    "output" side, or neither — mirrors the two attribute groups
    boundedSpanAttrs bounds jointly (LLMInputMessages+LLMOutputMessages,
    tracesynth.go :534-542): the flattened llm.input_messages.*/
    llm.output_messages.* message-array attributes plus the input.value/
    output.value pair."""
    if key.startswith(_INPUT_MESSAGES_PREFIX) or key == _INPUT_VALUE_KEY:
        return "input"
    if key.startswith(_OUTPUT_MESSAGES_PREFIX) or key == _OUTPUT_VALUE_KEY:
        return "output"
    return None


def _is_role_key(key: str) -> bool:
    return key.endswith(_ROLE_SUFFIX)


def _side_total_bytes(attrs: dict[str, Any], side: str) -> int:
    total = 0
    for key, value in attrs.items():
        if _side_of(key) != side or _is_role_key(key):
            continue
        if isinstance(value, str):
            total += len(value.encode("utf-8"))
    return total


def _degrade_side(attrs: dict[str, Any], side: str) -> dict[str, Any]:
    """The role-only degrade floor (mirrors tracesynth.go's
    roleOnlyMessages, :522-532): drop every content-bearing attribute on
    `side`, keeping only its `.message.role` attributes."""
    return {key: value for key, value in attrs.items() if _side_of(key) != side or _is_role_key(key)}


def _apply_joint_budget(attrs: dict[str, Any]) -> dict[str, Any]:
    """Bound BOTH sides of one span under a SINGLE joint byte budget
    (MAX_SPAN_PAYLOAD_BYTES) — mirrors tracesynth.go's boundedSpanAttrs
    (:543-567) exactly: when the joint budget is exceeded, the LARGER side
    degrades to role-only first; if the remaining side alone still exceeds
    the budget, it degrades too."""
    input_total = _side_total_bytes(attrs, "input")
    output_total = _side_total_bytes(attrs, "output")
    input_degraded = False

    if input_total + output_total > redact.MAX_SPAN_PAYLOAD_BYTES:
        if input_total >= output_total:
            attrs = _degrade_side(attrs, "input")
            input_total = 0
            input_degraded = True
        else:
            attrs = _degrade_side(attrs, "output")
            output_total = 0

    if input_total + output_total > redact.MAX_SPAN_PAYLOAD_BYTES:
        attrs = _degrade_side(attrs, "output" if input_degraded else "input")

    return attrs


def setup(otlp_endpoint: str, exporter: SpanExporter | None = None) -> None:
    """Register OpenInference LangChain instrumentation + a redacting OTLP
    gRPC exporter. Call exactly once, early in `__main__.main()`, before any
    agent/model construction — spans created after this call parent under
    the extracted TRACEPARENT context (Pattern 5).

    `otlp_endpoint` empty -> tracing-dark no-op (D-11): no TracerProvider is
    registered, no exporter is constructed. `exporter` is a test-only seam
    (pass an InMemorySpanExporter); production callers pass None and get a
    [RedactingOTLPSpanExporter] against `otlp_endpoint`.
    """
    if not otlp_endpoint:
        return

    traceparent = os.environ.get("TRACEPARENT", "")
    if traceparent:
        ctx = TraceContextTextMapPropagator().extract(carrier={"traceparent": traceparent})
        otel_context.attach(ctx)

    global _provider
    provider = TracerProvider()
    trace_api.set_tracer_provider(provider)
    _provider = provider

    span_exporter = exporter if exporter is not None else RedactingOTLPSpanExporter(endpoint=otlp_endpoint, insecure=True)
    provider.add_span_processor(BatchSpanProcessor(span_exporter))

    LangChainInstrumentor().instrument(tracer_provider=provider)


def shutdown() -> None:
    """Export every batched span and stop the exporter. The entrypoint exits
    without running atexit handlers, so it calls this instead of relying on
    the provider's own exit hook. A no-op when tracing is dark."""
    if _provider is not None:
        _provider.shutdown()
