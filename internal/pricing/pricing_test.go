/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package pricing

import (
	"encoding/json"
	"flag"
	"os"
	"reflect"
	"testing"
)

// updateGolden regenerates internal/pricing/testdata/pricing_table_golden.json
// from the compiled tables. Usage:
//
//	go test ./internal/pricing/... -run TestPricingTableGolden -update
//
// The regenerated golden must be committed alongside the price-table change
// that produced it, and cmd/tide-langgraph-verifier/verifier/pricing.py
// (the hand-ported Python mirror) must be updated in the SAME commit — see
// internal/pricing/testdata/README.md.
var updateGolden = flag.Bool("update", false, "regenerate internal/pricing/testdata/pricing_table_golden.json from the compiled tables")

const pricingGoldenPath = "testdata/pricing_table_golden.json"

// goldenPrice is the tagged, lowerCamelCase JSON mirror of ModelPrice used
// ONLY by the golden fixture — kept separate from ModelPrice (which
// deliberately carries no json tags) so the wire shape is independent of the
// Go struct's internal field names. Field order/types match ModelPrice
// exactly so a plain conversion (goldenPrice(p)) is legal.
type goldenPrice struct {
	InputCentsPerMTok      int64 `json:"inputCentsPerMTok"`
	OutputCentsPerMTok     int64 `json:"outputCentsPerMTok"`
	CacheReadCentsPerMTok  int64 `json:"cacheReadCentsPerMTok"`
	CacheWriteCentsPerMTok int64 `json:"cacheWriteCentsPerMTok"`
}

type goldenVendor struct {
	ConservativeTier goldenPrice            `json:"conservativeTier"`
	Models           map[string]goldenPrice `json:"models"`
}

type goldenTable struct {
	SchemaVersion          int                     `json:"schemaVersion"`
	CacheWriteMultNum      int64                   `json:"cacheWriteMultNum"`
	CacheWriteMultDen      int64                   `json:"cacheWriteMultDen"`
	GlobalConservativeTier goldenPrice             `json:"globalConservativeTier"`
	Vendors                map[string]goldenVendor `json:"vendors"`
}

// buildGoldenTable assembles the golden shape straight from the compiled
// tables via [Vendors], [Table], and [ConservativeTier] — never a
// hand-listed vendor pair — so the fixture can never silently omit a
// compiled vendor.
func buildGoldenTable() goldenTable {
	vendors := make(map[string]goldenVendor, len(Vendors()))
	for _, v := range Vendors() {
		tbl, _ := Table(v)
		models := make(map[string]goldenPrice, len(tbl))
		for model, p := range tbl {
			models[model] = goldenPrice(p)
		}
		vendors[v] = goldenVendor{
			ConservativeTier: goldenPrice(ConservativeTier(v)),
			Models:           models,
		}
	}
	return goldenTable{
		SchemaVersion:          1,
		CacheWriteMultNum:      CacheWriteMultNum,
		CacheWriteMultDen:      CacheWriteMultDen,
		GlobalConservativeTier: goldenPrice(globalConservativeTier),
		Vendors:                vendors,
	}
}

// TestPricingTableGolden_MatchesCompiledTables serializes every compiled
// vendor table, each vendor's conservative tier, the global conservative
// tier, and the cache-write multiplier pair, then compares against
// internal/pricing/testdata/pricing_table_golden.json. A price-row edit
// without a golden regeneration fails this test with a message naming the
// drifted vendor and model.
func TestPricingTableGolden_MatchesCompiledTables(t *testing.T) {
	got := buildGoldenTable()

	if *updateGolden {
		data, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatalf("marshal golden: %v", err)
		}
		data = append(data, '\n')
		if err := os.WriteFile(pricingGoldenPath, data, 0o644); err != nil {
			t.Fatalf("write golden %s: %v", pricingGoldenPath, err)
		}
		return
	}

	raw, err := os.ReadFile(pricingGoldenPath)
	if err != nil {
		t.Fatalf("read golden %s: %v — regenerate with: go test ./internal/pricing/... -run TestPricingTableGolden -update (then update cmd/tide-langgraph-verifier/verifier/pricing.py in the SAME commit)", pricingGoldenPath, err)
	}

	var want goldenTable
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatalf("unmarshal golden %s: %v", pricingGoldenPath, err)
	}

	if reflect.DeepEqual(got, want) {
		return
	}

	const regen = "regenerate with: go test ./internal/pricing/... -run TestPricingTableGolden -update (then update cmd/tide-langgraph-verifier/verifier/pricing.py in the SAME commit)"

	if got.CacheWriteMultNum != want.CacheWriteMultNum || got.CacheWriteMultDen != want.CacheWriteMultDen {
		t.Fatalf("golden drift: cacheWriteMult compiled=%d/%d golden=%d/%d — %s",
			got.CacheWriteMultNum, got.CacheWriteMultDen, want.CacheWriteMultNum, want.CacheWriteMultDen, regen)
	}
	if got.GlobalConservativeTier != want.GlobalConservativeTier {
		t.Fatalf("golden drift: globalConservativeTier compiled=%+v golden=%+v — %s", got.GlobalConservativeTier, want.GlobalConservativeTier, regen)
	}
	for vendor, gv := range got.Vendors {
		wv, ok := want.Vendors[vendor]
		if !ok {
			t.Fatalf("golden drift: vendor %q is compiled but absent from the golden — %s", vendor, regen)
		}
		if gv.ConservativeTier != wv.ConservativeTier {
			t.Fatalf("golden drift: vendor %q conservativeTier compiled=%+v golden=%+v — %s", vendor, gv.ConservativeTier, wv.ConservativeTier, regen)
		}
		for model, p := range gv.Models {
			wp, ok := wv.Models[model]
			if !ok {
				t.Fatalf("golden drift: vendor %q model %q is compiled but absent from the golden — %s", vendor, model, regen)
			}
			if p != wp {
				t.Fatalf("golden drift: vendor %q model %q compiled=%+v golden=%+v — %s", vendor, model, p, wp, regen)
			}
		}
		for model := range wv.Models {
			if _, ok := gv.Models[model]; !ok {
				t.Fatalf("golden drift: vendor %q model %q is in the golden but no longer compiled — %s", vendor, model, regen)
			}
		}
	}
	for vendor := range want.Vendors {
		if _, ok := got.Vendors[vendor]; !ok {
			t.Fatalf("golden drift: vendor %q is in the golden but no longer compiled — %s", vendor, regen)
		}
	}
	t.Fatalf("golden drift detected between the compiled tables and %s — %s", pricingGoldenPath, regen)
}

// TestVendors_CoversEveryCompiledTable asserts Vendors() enumerates exactly
// the vendors that have a compiled table (Table succeeds, ConservativeTier
// is non-zero), and that the golden's vendors object carries exactly the
// same key set — so a future third vendor cannot ship without appearing in
// both.
func TestVendors_CoversEveryCompiledTable(t *testing.T) {
	vendors := Vendors()
	if len(vendors) == 0 {
		t.Fatalf("Vendors() returned no vendors")
	}

	seen := make(map[string]bool, len(vendors))
	for _, v := range vendors {
		seen[v] = true
		if _, ok := Table(v); !ok {
			t.Errorf("Vendors() includes %q but Table(%q) reports it unrecognized", v, v)
		}
		tier := ConservativeTier(v)
		if tier.InputCentsPerMTok <= 0 || tier.OutputCentsPerMTok <= 0 {
			t.Errorf("ConservativeTier(%q) is zero-value: %+v", v, tier)
		}
	}

	raw, err := os.ReadFile(pricingGoldenPath)
	if err != nil {
		t.Fatalf("read golden %s: %v", pricingGoldenPath, err)
	}
	var golden goldenTable
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatalf("unmarshal golden %s: %v", pricingGoldenPath, err)
	}

	for v := range golden.Vendors {
		if !seen[v] {
			t.Errorf("golden vendor %q not present in Vendors()", v)
		}
	}
	for v := range seen {
		if _, ok := golden.Vendors[v]; !ok {
			t.Errorf("Vendors() vendor %q not present in the golden's vendors object", v)
		}
	}
}

// TestCost_Anthropic ports the anthropic-CLI package's own pricing_test.go
// TestEstimatedCostCents assertions (that package, and its delegating-method
// test coverage, were removed in Phase 63 D-02 — this port is now the sole
// coverage for these assertions).
func TestCost_Anthropic(t *testing.T) {
	tbl, ok := Table(VendorAnthropic)
	if !ok {
		t.Fatalf("Table(%q) = false, want true", VendorAnthropic)
	}

	t.Run("haiku_input_only", func(t *testing.T) {
		got, ok := Cost(tbl, VendorAnthropic, "claude-haiku-4-5", 1_000_000, 0, 0, 0)
		if !ok || got != 100 {
			t.Errorf("haiku input=1M: want (100, true), got (%d, %v)", got, ok)
		}
	})

	t.Run("haiku_output_only", func(t *testing.T) {
		got, ok := Cost(tbl, VendorAnthropic, "claude-haiku-4-5", 0, 1_000_000, 0, 0)
		if !ok || got != 500 {
			t.Errorf("haiku output=1M: want (500, true), got (%d, %v)", got, ok)
		}
	})

	t.Run("haiku_cache_read", func(t *testing.T) {
		got, ok := Cost(tbl, VendorAnthropic, "claude-haiku-4-5", 0, 0, 1_000_000, 0)
		if !ok || got != 10 {
			t.Errorf("haiku cacheRead=1M: want (10, true), got (%d, %v)", got, ok)
		}
	})

	t.Run("haiku_cache_creation", func(t *testing.T) {
		got, ok := Cost(tbl, VendorAnthropic, "claude-haiku-4-5", 0, 0, 0, 1_000_000)
		if !ok || got != 125 {
			t.Errorf("haiku cacheCreation=1M: want (125, true), got (%d, %v)", got, ok)
		}
	})

	t.Run("ceil_sub_cent", func(t *testing.T) {
		got, _ := Cost(tbl, VendorAnthropic, "claude-haiku-4-5", 100, 0, 0, 0)
		if got < 1 {
			t.Errorf("sub-cent should ceil to >=1, got %d", got)
		}
	})

	t.Run("unknown_model_nonzero", func(t *testing.T) {
		got, ok := Cost(tbl, VendorAnthropic, "claude-unknown-future-model", 1_000_000, 1_000_000, 0, 0)
		if ok {
			t.Errorf("unknown model must report ok=false, got true")
		}
		if got <= 0 {
			t.Errorf("unknown model must return non-zero conservative estimate, got %d", got)
		}
	})

	t.Run("unknown_model_conservative_ge_haiku", func(t *testing.T) {
		haiku, _ := Cost(tbl, VendorAnthropic, "claude-haiku-4-5", 1_000_000, 1_000_000, 0, 0)
		unknown, _ := Cost(tbl, VendorAnthropic, "some-unknown-model", 1_000_000, 1_000_000, 0, 0)
		if unknown < haiku {
			t.Errorf("unknown model conservative estimate %d < haiku %d", unknown, haiku)
		}
	})

	t.Run("sonnet_present", func(t *testing.T) {
		got, ok := Cost(tbl, VendorAnthropic, "claude-sonnet-4-6", 1_000_000, 0, 0, 0)
		if !ok || got <= 0 {
			t.Errorf("sonnet-4-6: want (>0, true), got (%d, %v)", got, ok)
		}
	})

	t.Run("opus_present", func(t *testing.T) {
		got, ok := Cost(tbl, VendorAnthropic, "claude-opus-4-7", 0, 1_000_000, 0, 0)
		if !ok || got <= 0 {
			t.Errorf("opus-4-7: want (>0, true), got (%d, %v)", got, ok)
		}
	})

	t.Run("zero_tokens_zero_cents", func(t *testing.T) {
		got, ok := Cost(tbl, VendorAnthropic, "claude-haiku-4-5", 0, 0, 0, 0)
		if !ok || got != 0 {
			t.Errorf("zero tokens should cost (0, true), got (%d, %v)", got, ok)
		}
	})

	t.Run("fable5_input_output", func(t *testing.T) {
		got, ok := Cost(tbl, VendorAnthropic, "claude-fable-5", 1_000_000, 1_000_000, 0, 0)
		if !ok || got != 6000 {
			t.Errorf("fable-5 input+output=1M each: want (6000, true), got (%d, %v)", got, ok)
		}
	})

	t.Run("opus47_corrected", func(t *testing.T) {
		got, _ := Cost(tbl, VendorAnthropic, "claude-opus-4-7", 0, 1_000_000, 0, 0)
		if got != 2500 {
			t.Errorf("opus-4-7 output=1M: want 2500 cents, got %d (regression: old value was 7500)", got)
		}
	})

	t.Run("opus48_present", func(t *testing.T) {
		got, _ := Cost(tbl, VendorAnthropic, "claude-opus-4-8", 0, 1_000_000, 0, 0)
		if got != 2500 {
			t.Errorf("opus-4-8 output=1M: want 2500 cents, got %d", got)
		}
	})

	t.Run("opus46_present", func(t *testing.T) {
		got, _ := Cost(tbl, VendorAnthropic, "claude-opus-4-6", 0, 1_000_000, 0, 0)
		if got != 2500 {
			t.Errorf("opus-4-6 output=1M: want 2500 cents, got %d", got)
		}
	})

	t.Run("conservative_tier_is_fable5", func(t *testing.T) {
		got, ok := Cost(tbl, VendorAnthropic, "unknown-model-xyz", 0, 1_000_000, 0, 0)
		if ok {
			t.Errorf("unknown model must report ok=false, got true")
		}
		if got != 5000 {
			t.Errorf("unknown model conservative tier: want 5000 cents (fable-5 output rate), got %d", got)
		}
	})

	t.Run("fable5_cache_rates", func(t *testing.T) {
		gotRead, _ := Cost(tbl, VendorAnthropic, "claude-fable-5", 0, 0, 1_000_000, 0)
		if gotRead != 100 {
			t.Errorf("fable-5 cacheRead=1M: want 100 cents, got %d", gotRead)
		}
		gotWrite, _ := Cost(tbl, VendorAnthropic, "claude-fable-5", 0, 0, 0, 1_000_000)
		if gotWrite != 1250 {
			t.Errorf("fable-5 cacheWrite=1M: want 1250 cents, got %d", gotWrite)
		}
	})
}

// TestEstimatedCostCents_Sonnet5Row pins the claude-sonnet-5 price row
// (COST-01): intro rates through 2026-08-31.
func TestEstimatedCostCents_Sonnet5Row(t *testing.T) {
	tbl, _ := Table(VendorAnthropic)

	cases := []struct {
		name                                                          string
		inputTokens, outputTokens, cacheReadTokens, cacheCreateTokens int64
		want                                                          int64
	}{
		{"input", 1_000_000, 0, 0, 0, 200},
		{"output", 0, 1_000_000, 0, 0, 1000},
		{"cache_read", 0, 0, 1_000_000, 0, 20},
		{"cache_write", 0, 0, 0, 1_000_000, 250},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := Cost(tbl, VendorAnthropic, "claude-sonnet-5", tc.inputTokens, tc.outputTokens, tc.cacheReadTokens, tc.cacheCreateTokens)
			if !ok || got != tc.want {
				t.Errorf("sonnet-5 %s=1M: want (%d, true), got (%d, %v)", tc.name, tc.want, got, ok)
			}
		})
	}
}

// TestCacheSavings_Anthropic ports the anthropic-CLI package's own
// pricing_test.go TestCacheSavingsCents assertions (that package was removed
// in Phase 63 D-02).
func TestCacheSavings_Anthropic(t *testing.T) {
	tbl, _ := Table(VendorAnthropic)

	t.Run("haiku_1M_read_tokens", func(t *testing.T) {
		got := CacheSavings(tbl, VendorAnthropic, "claude-haiku-4-5", 1_000_000)
		if got != 90 {
			t.Errorf("haiku cacheRead=1M: want 90 cents, got %d", got)
		}
	})

	t.Run("sonnet_1M_read_tokens", func(t *testing.T) {
		got := CacheSavings(tbl, VendorAnthropic, "claude-sonnet-4-6", 1_000_000)
		if got != 270 {
			t.Errorf("sonnet cacheRead=1M: want 270 cents, got %d", got)
		}
	})

	t.Run("zero_read_tokens", func(t *testing.T) {
		got := CacheSavings(tbl, VendorAnthropic, "claude-haiku-4-5", 0)
		if got != 0 {
			t.Errorf("zero CacheReadTokens: want 0 cents, got %d", got)
		}
	})

	t.Run("truncation_not_ceiling", func(t *testing.T) {
		// 100 cache-read tokens x 90 cents/MTok (haiku net) = 0.009 cents -> truncates to 0.
		got := CacheSavings(tbl, VendorAnthropic, "claude-haiku-4-5", 100)
		if got != 0 {
			t.Errorf("100 read tokens haiku: want 0 (truncation), got %d", got)
		}
	})

	t.Run("unknown_model_uses_conservative", func(t *testing.T) {
		got := CacheSavings(tbl, VendorAnthropic, "claude-unknown-model", 1_000_000)
		if got != 900 {
			t.Errorf("unknown model cacheRead=1M: want 900 cents (conservative tier), got %d", got)
		}
	})

	t.Run("dated_sonnet5_shares_normalizer", func(t *testing.T) {
		got := CacheSavings(tbl, VendorAnthropic, "claude-sonnet-5-20260514", 1_000_000)
		if got != 180 {
			t.Errorf("dated sonnet-5 cacheRead=1M: want 180 cents (sonnet-5 rates via normalizer), got %d", got)
		}
	})
}

// TestLookupNormalizer_Anthropic ports the anthropic-CLI package's own
// pricing_test.go TestLookupPriceNormalizer non-override assertions (that
// package was removed in Phase 63 D-02): exact lookup first, then
// exactly one trailing -YYYYMMDD strip retry, then the conservative tier. NO
// family prefix-matching — a genuinely unknown model must never inherit an
// old cheaper family rate.
func TestLookupNormalizer_Anthropic(t *testing.T) {
	tbl, _ := Table(VendorAnthropic)

	t.Run("dated_sonnet5_prices_as_sonnet5", func(t *testing.T) {
		dated, _ := Cost(tbl, VendorAnthropic, "claude-sonnet-5-20260514", 500_000, 100_000, 800_000, 200_000)
		bare, _ := Cost(tbl, VendorAnthropic, "claude-sonnet-5", 500_000, 100_000, 800_000, 200_000)
		if dated != bare {
			t.Errorf("dated sonnet-5: want %d cents (same as bare ID), got %d", bare, dated)
		}
	})

	t.Run("dated_haiku_prices_as_haiku", func(t *testing.T) {
		dated, _ := Cost(tbl, VendorAnthropic, "claude-haiku-4-5-20250101", 1_000_000, 1_000_000, 0, 0)
		bare, _ := Cost(tbl, VendorAnthropic, "claude-haiku-4-5", 1_000_000, 1_000_000, 0, 0)
		if dated != bare {
			t.Errorf("dated haiku: want %d cents (same as bare ID), got %d", bare, dated)
		}
	})

	t.Run("no_family_matching_sonnet6", func(t *testing.T) {
		got, ok := Cost(tbl, VendorAnthropic, "claude-sonnet-6", 0, 1_000_000, 0, 0)
		if ok || got != 5000 {
			t.Errorf("claude-sonnet-6 output=1M: want (5000, false) (conservative tier, no family matching), got (%d, %v)", got, ok)
		}
	})

	t.Run("no_family_matching_bare_sonnet", func(t *testing.T) {
		got, _ := Cost(tbl, VendorAnthropic, "claude-sonnet", 0, 1_000_000, 0, 0)
		if got != 5000 {
			t.Errorf("claude-sonnet output=1M: want 5000 cents (conservative tier, no family matching), got %d", got)
		}
	})

	t.Run("unknown_model_with_date_suffix", func(t *testing.T) {
		got, _ := Cost(tbl, VendorAnthropic, "claude-nova-9-20270101", 0, 1_000_000, 0, 0)
		if got != 5000 {
			t.Errorf("claude-nova-9-20270101 output=1M: want 5000 cents (conservative tier), got %d", got)
		}
	})
}

// TestCacheWriteMultiplierConsistency asserts every compiled Anthropic price
// row derives its cache-write rate from the single CacheWriteMultNum/Den
// multiplier: cacheWrite = input x CacheWriteMultNum / CacheWriteMultDen. One
// place to change on the next TTL shift; this test catches any row drifting
// from it. Scoped to the Anthropic table only — OpenAI publishes no
// cache-write fee (see package doc), so its rows are deliberately exempt.
func TestCacheWriteMultiplierConsistency(t *testing.T) {
	for model, price := range anthropicTable {
		want := price.InputCentsPerMTok * CacheWriteMultNum / CacheWriteMultDen
		if price.CacheWriteCentsPerMTok != want {
			t.Errorf("%s: CacheWriteCentsPerMTok=%d, want %d (input %d x %d/%d)",
				model, price.CacheWriteCentsPerMTok, want,
				price.InputCentsPerMTok, CacheWriteMultNum, CacheWriteMultDen)
		}
	}
}

// TestCost_OpenAI covers the OpenAI rows added under D-15 (docs-sourced,
// drift-watched — see package doc).
func TestCost_OpenAI(t *testing.T) {
	tbl, ok := Table(VendorOpenAI)
	if !ok {
		t.Fatalf("Table(%q) = false, want true", VendorOpenAI)
	}

	t.Run("nano_input_only", func(t *testing.T) {
		got, ok := Cost(tbl, VendorOpenAI, "gpt-5.4-nano", 1_000_000, 0, 0, 0)
		if !ok || got != 20 {
			t.Errorf("gpt-5.4-nano input=1M: want (20, true), got (%d, %v)", got, ok)
		}
	})

	t.Run("nano_output_only", func(t *testing.T) {
		got, ok := Cost(tbl, VendorOpenAI, "gpt-5.4-nano", 0, 1_000_000, 0, 0)
		if !ok || got != 125 {
			t.Errorf("gpt-5.4-nano output=1M: want (125, true), got (%d, %v)", got, ok)
		}
	})

	t.Run("luna_cache_read", func(t *testing.T) {
		got, ok := Cost(tbl, VendorOpenAI, "gpt-5.6-luna", 0, 0, 1_000_000, 0)
		if !ok || got != 2 {
			t.Errorf("gpt-5.6-luna cacheRead=1M: want (2, true), got (%d, %v)", got, ok)
		}
	})

	t.Run("mini_rounded_cache_read", func(t *testing.T) {
		// Published $0.075/MTok = 7.5 cents/MTok, rounded UP to 8 (never
		// under-bill a sub-cent published rate).
		got, ok := Cost(tbl, VendorOpenAI, "gpt-5.4-mini", 0, 0, 1_000_000, 0)
		if !ok || got != 8 {
			t.Errorf("gpt-5.4-mini cacheRead=1M: want (8, true), got (%d, %v)", got, ok)
		}
	})

	t.Run("pro_absent_cached_input_bills_at_full_input_rate", func(t *testing.T) {
		// gpt-5.5-pro has no published cached-input price. It must be priced
		// at the full input rate (never 0 — that would under-bill).
		gotCacheRead, ok := Cost(tbl, VendorOpenAI, "gpt-5.5-pro", 0, 0, 1_000_000, 0)
		if !ok || gotCacheRead != 3000 {
			t.Errorf("gpt-5.5-pro cacheRead=1M (absent, priced at full input rate): want (3000, true), got (%d, %v)", gotCacheRead, ok)
		}
		gotInput, ok := Cost(tbl, VendorOpenAI, "gpt-5.5-pro", 1_000_000, 0, 0, 0)
		if !ok || gotInput != 3000 {
			t.Errorf("gpt-5.5-pro input=1M: want (3000, true), got (%d, %v)", gotInput, ok)
		}
		if gotCacheRead != gotInput {
			t.Errorf("gpt-5.5-pro: absent cached-input price (%d) must equal the full input rate (%d), never a discount", gotCacheRead, gotInput)
		}
	})

	t.Run("unknown_openai_model_nonzero", func(t *testing.T) {
		got, ok := Cost(tbl, VendorOpenAI, "gpt-unknown-future-model", 1_000_000, 1_000_000, 0, 0)
		if ok {
			t.Errorf("unknown model must report ok=false, got true")
		}
		if got <= 0 {
			t.Errorf("unknown OpenAI model must return non-zero conservative estimate, got %d", got)
		}
	})

	t.Run("conservative_tier_is_gpt55pro", func(t *testing.T) {
		got, ok := Cost(tbl, VendorOpenAI, "gpt-unknown-model-xyz", 0, 1_000_000, 0, 0)
		if ok || got != 18000 {
			t.Errorf("unknown OpenAI model output=1M: want (18000, false) (gpt-5.5-pro conservative tier), got (%d, %v)", got, ok)
		}
	})
}

// TestVendorIsolation asserts a known model from one vendor is NOT reachable
// through the other vendor's table (behavior bullet 3): looking it up against
// the wrong table is indistinguishable from an unknown model — it falls to
// that table's conservative tier, never panics, never finds a cross-vendor
// row.
func TestVendorIsolation(t *testing.T) {
	anthropicTbl, _ := Table(VendorAnthropic)
	openaiTbl, _ := Table(VendorOpenAI)

	t.Run("openai_model_not_reachable_from_anthropic_table", func(t *testing.T) {
		_, ok := Lookup(anthropicTbl, VendorAnthropic, "gpt-5.4-nano")
		if ok {
			t.Errorf("gpt-5.4-nano must not resolve against the anthropic table")
		}
	})

	t.Run("anthropic_model_not_reachable_from_openai_table", func(t *testing.T) {
		_, ok := Lookup(openaiTbl, VendorOpenAI, "claude-haiku-4-5")
		if ok {
			t.Errorf("claude-haiku-4-5 must not resolve against the openai table")
		}
	})
}

// TestUnknownVendor asserts an unrecognized vendor resolves to the globally
// most expensive conservative tier — never panics, never a zero-value price
// (behavior bullet 5).
func TestUnknownVendor(t *testing.T) {
	t.Run("table_miss", func(t *testing.T) {
		tbl, ok := Table("does-not-exist")
		if ok || tbl != nil {
			t.Errorf(`Table("does-not-exist") = (%v, %v), want (nil, false)`, tbl, ok)
		}
	})

	t.Run("conservative_tier_is_global", func(t *testing.T) {
		got := ConservativeTier("does-not-exist")
		if got != globalConservativeTier {
			t.Errorf("ConservativeTier for unknown vendor = %+v, want globalConservativeTier %+v", got, globalConservativeTier)
		}
		if got.InputCentsPerMTok <= 0 || got.OutputCentsPerMTok <= 0 {
			t.Errorf("ConservativeTier for unknown vendor must be non-zero, got %+v", got)
		}
	})

	t.Run("lookup_nil_table_never_panics", func(t *testing.T) {
		// A nil table (e.g. from an unrecognized vendor's Table() call) must
		// resolve safely to the conservative tier, never panic.
		got, ok := Lookup(nil, "does-not-exist", "some-model")
		if ok {
			t.Errorf("Lookup against a nil table must report ok=false, got true")
		}
		if got.InputCentsPerMTok <= 0 {
			t.Errorf("Lookup against a nil table for an unknown vendor must return a non-zero conservative price, got %+v", got)
		}
	})

	t.Run("cost_unknown_vendor_nonzero", func(t *testing.T) {
		got, ok := Cost(nil, "does-not-exist", "some-model", 1_000_000, 1_000_000, 0, 0)
		if ok {
			t.Errorf("Cost against an unknown vendor must report ok=false, got true")
		}
		if got <= 0 {
			t.Errorf("Cost against an unknown vendor must return a non-zero conservative estimate, got %d", got)
		}
	})
}
