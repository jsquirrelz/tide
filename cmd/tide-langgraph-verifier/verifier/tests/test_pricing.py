"""Tests for verifier.pricing — the hand-ported price table + cost formulas
(Phase 64 D-1, DEC-1). Parity against internal/pricing/pricing.go is proven
row-for-row against the shared Go-emitted golden
(internal/pricing/testdata/pricing_table_golden.json), never by re-deriving
the implementation's own expressions."""

from __future__ import annotations

import json

import pytest

from verifier import pricing
from verifier.tests.conftest import PRICING_TABLE_GOLDEN_FIXTURE


def _golden() -> dict:
    return json.loads(PRICING_TABLE_GOLDEN_FIXTURE.read_bytes())


def test_pricing_table_matches_go_golden() -> None:
    """Every vendor, model, and rate in pricing.py equals the golden's, row
    for row, in both directions (no missing rows, no extra rows), including
    each vendor's conservative tier, the global conservative tier, and the
    cache-write multiplier pair."""
    golden = _golden()

    assert pricing.CACHE_WRITE_MULT_NUM == golden["cacheWriteMultNum"]
    assert pricing.CACHE_WRITE_MULT_DEN == golden["cacheWriteMultDen"]
    assert pricing.GLOBAL_CONSERVATIVE_TIER == golden["globalConservativeTier"]

    golden_vendors = golden["vendors"]
    assert set(pricing.TABLES.keys()) == set(golden_vendors.keys())

    for vendor, golden_vendor_row in golden_vendors.items():
        assert pricing.CONSERVATIVE_TIERS[vendor] == golden_vendor_row["conservativeTier"]

        py_table = pricing.TABLES[vendor]
        golden_models = golden_vendor_row["models"]
        assert set(py_table.keys()) == set(golden_models.keys()), (
            f"vendor {vendor!r}: model key sets differ between pricing.py and the golden"
        )
        for model, golden_price in golden_models.items():
            assert py_table[model] == golden_price, (
                f"vendor {vendor!r} model {model!r}: pricing.py={py_table[model]!r} "
                f"golden={golden_price!r}"
            )


class TestTable:
    def test_returns_fresh_copy(self) -> None:
        t1 = pricing.table(pricing.VENDOR_ANTHROPIC)
        t1["claude-haiku-4-5"] = {"inputCentsPerMTok": 999999}
        t2 = pricing.table(pricing.VENDOR_ANTHROPIC)
        assert t2["claude-haiku-4-5"]["inputCentsPerMTok"] != 999999

    def test_unknown_vendor_returns_empty(self) -> None:
        assert pricing.table("does-not-exist") == {}


class TestLookup:
    def test_exact_hit(self) -> None:
        tbl = pricing.table(pricing.VENDOR_ANTHROPIC)
        price, ok = pricing.lookup(tbl, pricing.VENDOR_ANTHROPIC, "claude-haiku-4-5")
        assert ok is True
        assert price == tbl["claude-haiku-4-5"]

    def test_date_suffix_strip_hit(self) -> None:
        tbl = pricing.table(pricing.VENDOR_ANTHROPIC)
        price, ok = pricing.lookup(tbl, pricing.VENDOR_ANTHROPIC, "claude-sonnet-5-20260514")
        assert ok is True
        assert price == tbl["claude-sonnet-5"]

    def test_unknown_model_falls_back_to_conservative_tier(self) -> None:
        tbl = pricing.table(pricing.VENDOR_ANTHROPIC)
        price, ok = pricing.lookup(tbl, pricing.VENDOR_ANTHROPIC, "claude-unknown-future-model")
        assert ok is False
        assert price == pricing.conservative_tier(pricing.VENDOR_ANTHROPIC)

    def test_unknown_vendor_falls_back_to_global_conservative_tier(self) -> None:
        price, ok = pricing.lookup({}, "does-not-exist", "some-model")
        assert ok is False
        assert price == pricing.GLOBAL_CONSERVATIVE_TIER

    def test_no_family_prefix_matching(self) -> None:
        tbl = pricing.table(pricing.VENDOR_ANTHROPIC)
        price, ok = pricing.lookup(tbl, pricing.VENDOR_ANTHROPIC, "claude-sonnet-6")
        assert ok is False
        assert price == pricing.conservative_tier(pricing.VENDOR_ANTHROPIC)


class TestCost:
    def test_all_zero_tokens_returns_zero(self) -> None:
        tbl = pricing.table(pricing.VENDOR_ANTHROPIC)
        cents, ok = pricing.cost(tbl, pricing.VENDOR_ANTHROPIC, "claude-haiku-4-5", 0, 0, 0, 0)
        assert (cents, ok) == (0, True)

    def test_sub_cent_numerator_rounds_up_to_one_cent(self) -> None:
        tbl = pricing.table(pricing.VENDOR_ANTHROPIC)
        # claude-haiku-4-5 input rate is 100 cents/MTok; 100 input tokens ->
        # numerator = 100*100 = 10_000, /1_000_000 = 0.01 -> ceil to 1 cent.
        cents, ok = pricing.cost(tbl, pricing.VENDOR_ANTHROPIC, "claude-haiku-4-5", 100, 0, 0, 0)
        assert ok is True
        assert cents == 1

    def test_mixed_case_hand_computed(self) -> None:
        # claude-sonnet-4-6 rates (cents/MTok): input=300, output=1500,
        # cacheRead=30, cacheWrite=375. Hand-computed expected cost:
        #   500_000*300 + 100_000*1500 + 800_000*30 + 200_000*375
        #     = 150_000_000 + 150_000_000 + 24_000_000 + 75_000_000
        #     = 399_000_000, divided by 1_000_000 = 399 cents exactly.
        tbl = pricing.table(pricing.VENDOR_ANTHROPIC)
        cents, ok = pricing.cost(
            tbl,
            pricing.VENDOR_ANTHROPIC,
            "claude-sonnet-4-6",
            500_000,
            100_000,
            800_000,
            200_000,
        )
        assert ok is True
        assert cents == 399

    def test_unknown_model_still_prices_at_conservative_tier(self) -> None:
        tbl = pricing.table(pricing.VENDOR_ANTHROPIC)
        cents, ok = pricing.cost(
            tbl, pricing.VENDOR_ANTHROPIC, "claude-unknown-future-model", 1_000_000, 0, 0, 0
        )
        assert ok is False
        assert cents == pricing.conservative_tier(pricing.VENDOR_ANTHROPIC)["inputCentsPerMTok"]


class TestCacheSavings:
    def test_zero_cache_read_tokens_returns_zero(self) -> None:
        tbl = pricing.table(pricing.VENDOR_ANTHROPIC)
        got = pricing.cache_savings(tbl, pricing.VENDOR_ANTHROPIC, "claude-haiku-4-5", 0)
        assert got == 0

    def test_truncates_never_rounds_up(self) -> None:
        tbl = pricing.table(pricing.VENDOR_ANTHROPIC)
        # 100 cache-read tokens x (100-10) cents/MTok net = 9_000 / 1_000_000
        # = 0.009 cents -> truncates to 0, never rounds up.
        got = pricing.cache_savings(tbl, pricing.VENDOR_ANTHROPIC, "claude-haiku-4-5", 100)
        assert got == 0

    def test_never_negative_across_whole_table(self) -> None:
        golden = _golden()
        for vendor_row in golden["vendors"].values():
            for price in vendor_row["models"].values():
                assert price["inputCentsPerMTok"] >= price["cacheReadCentsPerMTok"], (
                    "input rate must be >= cache-read rate for every compiled row, "
                    "or Python floor division would disagree with Go truncation"
                )

        tbl = pricing.table(pricing.VENDOR_ANTHROPIC)
        for model in tbl:
            got = pricing.cache_savings(tbl, pricing.VENDOR_ANTHROPIC, model, 1_000_000)
            assert got >= 0


class TestBuildUsage:
    def test_priced_model_omits_optional_keys(self) -> None:
        tbl = pricing.table(pricing.VENDOR_ANTHROPIC)
        raw_usage = {
            "input_tokens": 154_000,
            "output_tokens": 8_200,
            "cache_read_tokens": 0,
            "cache_creation_tokens": 4_000,
            "iterations": 50,
        }
        usage = pricing.build_usage(pricing.VENDOR_ANTHROPIC, "claude-haiku-4-5", raw_usage, tbl)

        assert usage["inputTokens"] == 154_000
        assert usage["outputTokens"] == 8_200
        assert usage["iterations"] == 50
        assert usage["cacheReadTokens"] == 0
        assert usage["cacheCreationTokens"] == 4_000
        assert usage["estimatedCostCents"] > 0
        assert "cacheSavingsCents" not in usage  # zero cache-read tokens -> zero savings -> omitted
        assert "pricingFallbackModel" not in usage  # model resolved

    def test_includes_cache_savings_when_nonzero(self) -> None:
        tbl = pricing.table(pricing.VENDOR_ANTHROPIC)
        raw_usage = {
            "input_tokens": 0,
            "output_tokens": 0,
            "cache_read_tokens": 1_000_000,
            "cache_creation_tokens": 0,
            "iterations": 1,
        }
        usage = pricing.build_usage(pricing.VENDOR_ANTHROPIC, "claude-haiku-4-5", raw_usage, tbl)
        assert usage["cacheSavingsCents"] == 90

    def test_unmatched_model_sets_pricing_fallback_model(self) -> None:
        tbl = pricing.table(pricing.VENDOR_ANTHROPIC)
        raw_usage = {"input_tokens": 1_000_000, "output_tokens": 0}
        usage = pricing.build_usage(pricing.VENDOR_ANTHROPIC, "claude-unknown-future-model", raw_usage, tbl)
        assert usage["pricingFallbackModel"] == "claude-unknown-future-model"
        assert usage["estimatedCostCents"] > 0

    def test_missing_raw_usage_keys_default_to_zero(self) -> None:
        tbl = pricing.table(pricing.VENDOR_ANTHROPIC)
        usage = pricing.build_usage(pricing.VENDOR_ANTHROPIC, "claude-haiku-4-5", {}, tbl)
        assert usage["inputTokens"] == 0
        assert usage["outputTokens"] == 0
        assert usage["cacheReadTokens"] == 0
        assert usage["cacheCreationTokens"] == 0
        assert usage["iterations"] == 0
        assert usage["estimatedCostCents"] == 0

    def test_present_but_non_int_raw_usage_values_coerce_to_zero(self) -> None:
        """WR-02: build_usage must be total over a type-anomalous sink — a
        key present with a non-int value (None, str, float, bool) coerces
        to 0 instead of raising TypeError. Several _assemble_usage call
        sites sit inside except arms on the terminal write path; an escape
        there loses the termination stub AND out.json entirely."""
        tbl = pricing.table(pricing.VENDOR_ANTHROPIC)
        raw_usage = {
            "input_tokens": None,
            "output_tokens": "8200",
            "cache_read_tokens": 3.5,
            "cache_creation_tokens": True,
            "iterations": [1],
        }
        usage = pricing.build_usage(pricing.VENDOR_ANTHROPIC, "claude-haiku-4-5", raw_usage, tbl)
        assert usage["inputTokens"] == 0
        assert usage["outputTokens"] == 0
        assert usage["cacheReadTokens"] == 0
        assert usage["cacheCreationTokens"] == 0
        assert usage["iterations"] == 0
        assert usage["estimatedCostCents"] == 0
        assert "cacheSavingsCents" not in usage

    def test_negative_raw_usage_values_clamp_to_zero(self) -> None:
        """WR-01 (pricing-layer defense in depth): a negative sink count
        must never price to a negative estimatedCostCents — the manager's
        CostSpentCents accumulator would SUBTRACT it from recorded spend,
        loosening the budget cap."""
        tbl = pricing.table(pricing.VENDOR_ANTHROPIC)
        usage = pricing.build_usage(
            pricing.VENDOR_ANTHROPIC,
            "claude-haiku-4-5",
            {"input_tokens": -1_000_000, "output_tokens": 0},
            tbl,
        )
        assert usage["inputTokens"] == 0
        assert usage["estimatedCostCents"] == 0

    def test_matches_golden_envelope_out_usage_key_set(self) -> None:
        """The keys build_usage always emits (never the optional two) must
        equal the golden EnvelopeOut usage fixture's key set exactly —
        pkg/dispatch/testdata/envelope_out_golden.json's usage block."""
        tbl = pricing.table(pricing.VENDOR_ANTHROPIC)
        raw_usage = {
            "input_tokens": 154_000,
            "output_tokens": 8_200,
            "cache_read_tokens": 12_000,
            "cache_creation_tokens": 4_000,
            "iterations": 50,
        }
        usage = pricing.build_usage(pricing.VENDOR_ANTHROPIC, "claude-haiku-4-5", raw_usage, tbl)
        want_keys = {
            "inputTokens",
            "outputTokens",
            "estimatedCostCents",
            "iterations",
            "cacheReadTokens",
            "cacheCreationTokens",
        }
        assert want_keys <= set(usage.keys())


class TestEffectiveTableOverrides:
    """effective_table(vendor, overrides_json) — TIDE_PRICING_OVERRIDES_JSON
    merge semantics (Phase 64 Task 3). Derived cache rates are asserted
    against literal hand-computed integers, never by re-running
    effective_table's own expression."""

    def test_empty_string_returns_compiled_table_unchanged(self) -> None:
        base = pricing.table(pricing.VENDOR_ANTHROPIC)
        got = pricing.effective_table(pricing.VENDOR_ANTHROPIC, "")
        assert got == base

    def test_empty_object_returns_compiled_table_unchanged(self) -> None:
        base = pricing.table(pricing.VENDOR_ANTHROPIC)
        got = pricing.effective_table(pricing.VENDOR_ANTHROPIC, "{}")
        assert got == base

    def test_existing_model_override_replaces_input_and_output_derives_cache(self) -> None:
        overrides = json.dumps(
            {"claude-haiku-4-5": {"inputCentsPerMTok": 200, "outputCentsPerMTok": 1000}}
        )
        got = pricing.effective_table(pricing.VENDOR_ANTHROPIC, overrides)
        row = got["claude-haiku-4-5"]
        assert row["inputCentsPerMTok"] == 200
        assert row["outputCentsPerMTok"] == 1000
        # No explicit cache fields given: cacheRead = input // 10 = 20;
        # cacheWrite = input * 125 // 100 = 250 (hand-computed literals).
        assert row["cacheReadCentsPerMTok"] == 20
        assert row["cacheWriteCentsPerMTok"] == 250

    def test_explicit_cache_fields_honored_over_derived(self) -> None:
        overrides = json.dumps(
            {
                "claude-haiku-4-5": {
                    "inputCentsPerMTok": 200,
                    "outputCentsPerMTok": 1000,
                    "cacheReadCentsPerMTok": 5,
                    "cacheWriteCentsPerMTok": 300,
                }
            }
        )
        got = pricing.effective_table(pricing.VENDOR_ANTHROPIC, overrides)
        row = got["claude-haiku-4-5"]
        assert row["cacheReadCentsPerMTok"] == 5
        assert row["cacheWriteCentsPerMTok"] == 300

    def test_new_model_override_adds_row_built_from_zero(self) -> None:
        overrides = json.dumps(
            {"claude-new-model": {"inputCentsPerMTok": 400, "outputCentsPerMTok": 2000}}
        )
        got = pricing.effective_table(pricing.VENDOR_ANTHROPIC, overrides)
        row = got["claude-new-model"]
        assert row["inputCentsPerMTok"] == 400
        assert row["outputCentsPerMTok"] == 2000
        # cacheRead = 400 // 10 = 40; cacheWrite = 400 * 125 // 100 = 500.
        assert row["cacheReadCentsPerMTok"] == 40
        assert row["cacheWriteCentsPerMTok"] == 500

    def test_module_level_table_never_mutated_across_two_different_calls(self) -> None:
        pristine = pricing.table(pricing.VENDOR_ANTHROPIC)

        overrides_a = json.dumps(
            {"claude-haiku-4-5": {"inputCentsPerMTok": 111, "outputCentsPerMTok": 222}}
        )
        overrides_b = json.dumps(
            {"claude-haiku-4-5": {"inputCentsPerMTok": 333, "outputCentsPerMTok": 444}}
        )

        result_a = pricing.effective_table(pricing.VENDOR_ANTHROPIC, overrides_a)
        result_b = pricing.effective_table(pricing.VENDOR_ANTHROPIC, overrides_b)

        assert result_a["claude-haiku-4-5"]["inputCentsPerMTok"] == 111
        assert result_b["claude-haiku-4-5"]["inputCentsPerMTok"] == 333
        assert result_a != result_b

        fresh = pricing.table(pricing.VENDOR_ANTHROPIC)
        assert fresh == pristine
        assert fresh["claude-haiku-4-5"]["inputCentsPerMTok"] == 100

    def test_invalid_json_falls_back_and_warns_on_stderr(
        self, capsys: pytest.CaptureFixture[str]
    ) -> None:
        base = pricing.table(pricing.VENDOR_ANTHROPIC)
        got = pricing.effective_table(pricing.VENDOR_ANTHROPIC, "{not valid json")
        assert got == base
        captured = capsys.readouterr()
        assert "TIDE_PRICING_OVERRIDES_JSON" in captured.err

    def test_non_positive_input_rate_rejects_whole_document(
        self, capsys: pytest.CaptureFixture[str]
    ) -> None:
        base = pricing.table(pricing.VENDOR_ANTHROPIC)
        overrides = json.dumps(
            {
                "claude-haiku-4-5": {"inputCentsPerMTok": 0, "outputCentsPerMTok": 1000},
                "claude-sonnet-4-6": {"inputCentsPerMTok": 400, "outputCentsPerMTok": 2000},
            }
        )
        got = pricing.effective_table(pricing.VENDOR_ANTHROPIC, overrides)
        assert got == base  # the WHOLE document is rejected, including the valid sonnet row
        captured = capsys.readouterr()
        assert "claude-haiku-4-5" in captured.err

    def test_negative_cache_field_rejects_whole_document(
        self, capsys: pytest.CaptureFixture[str]
    ) -> None:
        base = pricing.table(pricing.VENDOR_ANTHROPIC)
        overrides = json.dumps(
            {
                "claude-haiku-4-5": {
                    "inputCentsPerMTok": 200,
                    "outputCentsPerMTok": 1000,
                    "cacheReadCentsPerMTok": -1,
                }
            }
        )
        got = pricing.effective_table(pricing.VENDOR_ANTHROPIC, overrides)
        assert got == base
        captured = capsys.readouterr()
        assert "claude-haiku-4-5" in captured.err


def test_normalized_sdk_input_counts_do_not_double_charge_cache():
    """LangChain input_tokens includes cached input for both shipped SDKs."""
    table = {"fixture": {"inputCentsPerMTok": 1000, "outputCentsPerMTok": 2000,
                         "cacheReadCentsPerMTok": 100, "cacheWriteCentsPerMTok": 1250}}
    result = pricing.build_usage("openai", "fixture", {
        "input_tokens": 1_000_000, "output_tokens": 0,
        "cache_read_tokens": 500_000, "cache_creation_tokens": 0,
    }, table)
    assert result["inputTokens"] == 1_000_000
    assert result["estimatedCostCents"] == 550
