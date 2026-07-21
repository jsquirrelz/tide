"""Python re-implementation of the TIDE redact-then-truncate chokepoint.

Character-for-character port of internal/harness/redact/patterns.go's 6
secret regexes plus internal/reporter/tracesynth.go's constants and
truncate_head_tail/redact_truncate ordering (D-09/D-10). The Python image
cannot import the Go packages (import-firewalled), so this module
independently re-implements the pattern set and truncation shape — the
shared golden fixture (pkg/dispatch/testdata/message_redaction_golden.json)
is the cross-language proof this re-implementation stays byte-identical to
the Go source of truth.

D-09 (locked, non-negotiable): callers MUST call [string] BEFORE any
truncation step — see [redact_truncate], the sole sanctioned ordering.
Truncating first can split a secret across the cut so the pattern no longer
matches, leaving a partial credential visible in emitted span content.

Pure stdlib, no OTel imports — verifier/tracing.py imports this module for
its exporter wrapper, never the other way around.
"""

from __future__ import annotations

import re

# SECRET_PATTERNS mirrors internal/harness/redact/patterns.go's SecretPatterns
# verbatim (:38-45) — do not re-derive these patterns from scratch; any
# drift between the Go and Python pattern sets is a silent leak vector on
# whichever language's patterns are weaker.
#
# Pattern set sources (identical to the Go source comment):
#   - Anthropic API key     - the sk-ant- prefixed variant, 20+ alphanum tail
#   - Generic sk- key       - sk-<20+ alphanum> (OpenAI-style)
#   - GitHub PAT/server     - ghp_<36 alphanum> or ghs_<36 alphanum>
#   - Slack token           - xoxa-*, xoxb-*, xoxp-* (user/bot/app tokens)
#   - AWS access key ID     - AKIA<16 upper alphanum>
#   - JWT (3-part base64)   - eyJ...<base64url>.<base64url>.<base64url>
SECRET_PATTERNS: list[re.Pattern[str]] = [
    re.compile(r"sk-ant-api03-[A-Za-z0-9\-_]{20,}"),
    re.compile(r"sk-[A-Za-z0-9]{20,}"),
    re.compile(r"gh[ps]_[A-Za-z0-9]{36}"),
    re.compile(r"xox[abp]-[A-Za-z0-9\-]+"),
    re.compile(r"AKIA[A-Z0-9]{16}"),
    re.compile(r"eyJ[A-Za-z0-9_\-]+\.[A-Za-z0-9_\-]+\.[A-Za-z0-9_\-]+"),
]

# MAX_MESSAGE_CONTENT_BYTES mirrors tracesynth.go's maxMessageContentBytes
# (:56-62) — the per-message truncation floor.
MAX_MESSAGE_CONTENT_BYTES = 32 * 1024

# MAX_SPAN_PAYLOAD_BYTES mirrors tracesynth.go's maxSpanPayloadBytes (:64-71)
# — the whole-span secondary backstop bounding the SUM of one span's
# input+output message attribute bytes.
MAX_SPAN_PAYLOAD_BYTES = 512 * 1024

# TRUNCATION_HALF mirrors tracesynth.go's truncationHalf (:73-75) — the
# head/tail split: keep the first and last half of
# MAX_MESSAGE_CONTENT_BYTES, eliding the middle with an explicit marker.
TRUNCATION_HALF = MAX_MESSAGE_CONTENT_BYTES // 2


def string(s: str) -> str:
    """Replace every SECRET_PATTERNS match in s with the literal
    "[REDACTED]". Mirrors internal/harness/redact/redact.go's String
    (:104-124) — all patterns applied in order, single pass each."""
    for pattern in SECRET_PATTERNS:
        s = pattern.sub("[REDACTED]", s)
    return s


def truncate_head_tail(s: str, limit: int) -> str:
    """Return s unchanged when its UTF-8 byte length is <= limit; otherwise
    return the first TRUNCATION_HALF bytes + an explicit marker citing the
    elided byte count + the last TRUNCATION_HALF bytes.

    Mirrors tracesynth.go's truncateHeadTail (:455-472) exactly, including
    operating on UTF-8 BYTES rather than code points — Go strings are raw
    byte sequences and truncateHeadTail slices them positionally, so this
    function encodes to UTF-8 bytes first rather than slicing Python's
    (code-point-indexed) str directly. A cut may land mid-UTF-8-rune on
    pathological input; this is an accepted backstop for content that almost
    never triggers on real conversational text (mirrors the Go docstring's
    own acknowledgment), and surrogateescape round-trips any resulting
    invalid byte sequence back through Python's str type without raising.

    MUST only ever be called AFTER [string] on the same string (D-09,
    locked, non-negotiable) — see [redact_truncate], the sole call-site
    wrapper.
    """
    data = s.encode("utf-8", errors="surrogateescape")
    if len(data) <= limit:
        return s
    head = data[:TRUNCATION_HALF]
    tail = data[len(data) - TRUNCATION_HALF :]
    elided = len(data) - 2 * TRUNCATION_HALF
    marker = f"[... {elided} bytes truncated by TIDE ...]".encode("ascii")
    return (head + marker + tail).decode("utf-8", errors="surrogateescape")


def redact_truncate(s: str) -> str:
    """The sole call-site for the D-09 locked ordering: [string] FIRST, then
    [truncate_head_tail] SECOND. Truncating first can split a secret across
    the cut so the pattern no longer matches, leaving a partial credential
    visible — never reverse this order. Mirrors tracesynth.go's
    redactTruncate (:474-482)."""
    return truncate_head_tail(string(s), MAX_MESSAGE_CONTENT_BYTES)
