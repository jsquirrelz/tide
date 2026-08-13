"""Hand-ported price tables + cost formulas (Phase 64 D-1, DEC-1).

internal/pricing/pricing.go is the FROZEN source of truth — this module is
a field-for-field port (same model IDs, same four rates per row, same
lookup/cost/cache-savings formulas), because internal/pricing is
deliberately stdlib-Go-only and cannot be imported from this image (see its
own package doc). internal/pricing/testdata/pricing_table_golden.json pins
parity in BOTH directions: an emitted-Go-side value drifting from this
module fails test_pricing_table_matches_go_golden here, and an edited row
here without a matching Go-side change fails
TestPricingTableGolden_MatchesCompiledTables on the Go side.

A price change touches THREE things in ONE commit: the Go table
(internal/pricing/pricing.go), the golden (regenerated via `go test
./internal/pricing/... -run TestPricingTableGolden -update`), and this
module. The weekly hack/check-pricing-drift.sh /
hack/check-pricing-drift-openai.sh scripts remain the upstream (vendor
pricing page) drift watch — this golden is the cross-language (Go<->Python)
drift watch, a different concern.

Integer-only cost math throughout — no floats anywhere in the cost path,
matching internal/pricing/pricing.go's own int64 arithmetic exactly (ceiling
division for cost, truncating division for cache savings).
"""

from __future__ import annotations

import re
from typing import Any

# Price is a plain dict with the same four lowerCamelCase keys the Go-emitted
# golden fixture uses (internal/pricing/testdata/pricing_table_golden.json) —
# never ModelPrice's untagged Go field names, so the wire/golden shape and
# this in-memory representation are the same dict shape end to end.
Price = dict[str, int]


def _price(
    input_cents_per_mtok: int,
    output_cents_per_mtok: int,
    cache_read_cents_per_mtok: int,
    cache_write_cents_per_mtok: int,
) -> Price:
    return {
        "inputCentsPerMTok": input_cents_per_mtok,
        "outputCentsPerMTok": output_cents_per_mtok,
        "cacheReadCentsPerMTok": cache_read_cents_per_mtok,
        "cacheWriteCentsPerMTok": cache_write_cents_per_mtok,
    }


# CACHE_WRITE_MULT_NUM / CACHE_WRITE_MULT_DEN encode Anthropic's prompt-cache
# write premium as one exact rational: cacheWrite = input * MULT_NUM //
# MULT_DEN. Mirrors internal/pricing/pricing.go's CacheWriteMultNum/Den
# exactly (125/100, the 5-minute-TTL rate). OpenAI publishes no cache-write
# fee, so OpenAI rows never derive from this multiplier (see each row below).
CACHE_WRITE_MULT_NUM = 125
CACHE_WRITE_MULT_DEN = 100

VENDOR_ANTHROPIC = "anthropic"
VENDOR_OPENAI = "openai"

# Transcribed verbatim from internal/pricing/pricing.go's anthropicTable —
# same model IDs, same four rates per row. See that file's package doc for
# sourcing notes; do not add sourcing commentary here that could drift from
# the Go doc comment being the single source of truth.
ANTHROPIC_TABLE: dict[str, Price] = {
    "claude-fable-5": _price(1000, 5000, 100, 1250),
    "claude-opus-4-8": _price(500, 2500, 50, 625),
    "claude-opus-4-7": _price(500, 2500, 50, 625),
    "claude-opus-4-6": _price(500, 2500, 50, 625),
    "claude-sonnet-5": _price(200, 1000, 20, 250),
    "claude-sonnet-4-6": _price(300, 1500, 30, 375),
    "claude-haiku-4-5": _price(100, 500, 10, 125),
}

# Transcribed verbatim from internal/pricing/pricing.go's openaiTable.
# CacheWriteCentsPerMTok is always 0 — OpenAI publishes no separate
# cache-write charge.
OPENAI_TABLE: dict[str, Price] = {
    "gpt-5.6-sol": _price(500, 3000, 50, 0),
    "gpt-5.6-terra": _price(200, 1200, 20, 0),
    "gpt-5.6-luna": _price(20, 120, 2, 0),
    "gpt-5.5": _price(500, 3000, 50, 0),
    # gpt-5.5-pro has no published cached-input price — priced at the full
    # input rate (never a discount), matching the Go table's own comment.
    "gpt-5.5-pro": _price(3000, 18000, 3000, 0),
    "gpt-5.4": _price(250, 1500, 25, 0),
    "gpt-5.4-mini": _price(75, 450, 8, 0),
    "gpt-5.4-nano": _price(20, 125, 2, 0),
}

# TABLES is the per-vendor compiled price table. A vendor absent from this
# dict is unrecognized by this module — table/conservative_tier/lookup all
# handle that case without raising.
TABLES: dict[str, dict[str, Price]] = {
    VENDOR_ANTHROPIC: ANTHROPIC_TABLE,
    VENDOR_OPENAI: OPENAI_TABLE,
}

# CONSERVATIVE_TIERS is each vendor's most expensive known row — the
# per-vendor fallback price for a table miss, so a missing entry never
# under-counts budget spend.
CONSERVATIVE_TIERS: dict[str, Price] = {
    VENDOR_ANTHROPIC: ANTHROPIC_TABLE["claude-fable-5"],
    VENDOR_OPENAI: OPENAI_TABLE["gpt-5.5-pro"],
}

# GLOBAL_CONSERVATIVE_TIER is the single most expensive tier across every
# compiled vendor — the fallback for a vendor this module does not
# recognize at all.
GLOBAL_CONSERVATIVE_TIER: Price = CONSERVATIVE_TIERS[VENDOR_OPENAI]

# Matches a trailing dash + 8-digit date suffix on a model ID (e.g.
# "claude-sonnet-5-20260514" -> strip "-20260514"). Anchored at end so only
# one dated alias per row is ever implied — mirrors
# internal/pricing/pricing.go's dateSuffixRe exactly.
_DATE_SUFFIX_RE = re.compile(r"-\d{8}$")


def table(vendor: str) -> dict[str, Price]:
    """Return a fresh top-level copy of vendor's compiled price table, or an
    empty dict if vendor is not one of the compiled vendors. The returned
    dict's Price values are never mutated in place by any function in this
    module (effective_table always builds a new Price dict for an
    overridden row), so a shallow copy here is sufficient to keep the
    module-level compiled tables immutable from a caller's perspective."""
    t = TABLES.get(vendor)
    if t is None:
        return {}
    return dict(t)


def conservative_tier(vendor: str) -> Price:
    """Return vendor's most expensive known row. An unrecognized vendor
    returns GLOBAL_CONSERVATIVE_TIER, so a table miss never resolves to a
    zero-value price."""
    return CONSERVATIVE_TIERS.get(vendor, GLOBAL_CONSERVATIVE_TIER)


def lookup(price_table: dict[str, Price], vendor: str, model: str) -> tuple[Price, bool]:
    """Resolve model against price_table: exact hit first, then — if model
    carries a trailing -YYYYMMDD date suffix — exactly one strip retry. A
    miss returns (conservative_tier(vendor), False).

    Deliberately NO prefix/family matching: a genuinely unknown model must
    never silently inherit an older, cheaper family rate."""
    if model in price_table:
        return price_table[model], True
    stripped = _DATE_SUFFIX_RE.sub("", model)
    if stripped != model and stripped in price_table:
        return price_table[stripped], True
    return conservative_tier(vendor), False


def cost(
    price_table: dict[str, Price],
    vendor: str,
    model: str,
    input_tokens: int,
    output_tokens: int,
    cache_read_tokens: int,
    cache_creation_tokens: int,
) -> tuple[int, bool]:
    """Return the estimated cost in US cents (rounded up to the nearest
    whole cent) for vendor/model given raw token counts, resolved through
    lookup against price_table. ok reports whether model resolved to a real
    table row — False on a table miss, in which case cost is computed at
    vendor's conservative tier (never zero on a nonzero token count)."""
    price, ok = lookup(price_table, vendor, model)

    numerator = (
        input_tokens * price["inputCentsPerMTok"]
        + output_tokens * price["outputCentsPerMTok"]
        + cache_read_tokens * price["cacheReadCentsPerMTok"]
        + cache_creation_tokens * price["cacheWriteCentsPerMTok"]
    )

    if numerator == 0:
        return 0, ok

    million = 1_000_000
    return (numerator + million - 1) // million, ok


def cache_savings(
    price_table: dict[str, Price], vendor: str, model: str, cache_read_tokens: int
) -> int:
    """Return the realized savings in US cents from cache_read_tokens cache
    reads for vendor/model, resolved through lookup against price_table.

    Formula: savings = cache_read_tokens * (inputRate - cacheReadRate) //
    1_000_000. Truncating division (never ceiling) — conservative for
    savings, never over-reports. Returns 0 immediately when
    cache_read_tokens == 0."""
    if cache_read_tokens == 0:
        return 0

    price, _ = lookup(price_table, vendor, model)

    savings = cache_read_tokens * (price["inputCentsPerMTok"] - price["cacheReadCentsPerMTok"])

    million = 1_000_000
    return savings // million


def build_usage(
    vendor: str, model: str, raw_usage: dict[str, Any], price_table: dict[str, Price]
) -> dict[str, Any]:
    """Assemble the EnvelopeOut usage dict from raw_usage (the flattened
    LangChain UsageMetadata shape: input_tokens, output_tokens,
    cache_read_tokens, cache_creation_tokens, iterations — see this plan's
    <interfaces> block), pricing the result against price_table.

    Missing raw_usage keys default to 0 so a partial aggregation can never
    raise inside the terminal write path. Emits the golden EnvelopeOut
    usage keys (inputTokens, outputTokens, estimatedCostCents, iterations,
    cacheReadTokens, cacheCreationTokens) always; cacheSavingsCents only
    when nonzero, and pricingFallbackModel only when lookup missed —
    mirroring write_envelope_out's existing omit-when-absent discipline for
    optional fields."""
    input_tokens = raw_usage.get("input_tokens", 0)
    output_tokens = raw_usage.get("output_tokens", 0)
    cache_read_tokens = raw_usage.get("cache_read_tokens", 0)
    cache_creation_tokens = raw_usage.get("cache_creation_tokens", 0)
    iterations = raw_usage.get("iterations", 0)

    cents, ok = cost(
        price_table, vendor, model, input_tokens, output_tokens, cache_read_tokens, cache_creation_tokens
    )
    savings = cache_savings(price_table, vendor, model, cache_read_tokens)

    usage: dict[str, Any] = {
        "inputTokens": input_tokens,
        "outputTokens": output_tokens,
        "estimatedCostCents": cents,
        "iterations": iterations,
        "cacheReadTokens": cache_read_tokens,
        "cacheCreationTokens": cache_creation_tokens,
    }
    if savings:
        usage["cacheSavingsCents"] = savings
    if not ok:
        usage["pricingFallbackModel"] = model
    return usage
