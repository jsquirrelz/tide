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

package anthropic

import (
	"testing"

	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// TestEstimatedCostCents_Delegation covers the delegating methods
// (lookupPrice/estimatedCostCents/cacheSavingsCents) against internal/pricing
// (Phase 63 PROV-04 relocation). The compiled table + lookup-ladder +
// arithmetic assertions themselves now live in internal/pricing/pricing_test.go;
// this file keeps only what proves the delegation surface itself — a plain
// hit still resolves — plus every PricingOverrides-specific case, which is
// still owned by this package (Options.PricingOverrides is Anthropic-subagent
// config, not a pricing-package concern).
func TestEstimatedCostCents_Delegation(t *testing.T) {
	a := New(Options{})

	t.Run("known_model_resolves", func(t *testing.T) {
		// claude-haiku-4-5: input=100 cents/MTok.
		u := pkgdispatch.Usage{InputTokens: 1_000_000}
		got := a.estimatedCostCents("claude-haiku-4-5", u)
		if got != 100 {
			t.Errorf("haiku input=1M: want 100 cents, got %d", got)
		}
	})

	t.Run("unknown_model_conservative_nonzero", func(t *testing.T) {
		u := pkgdispatch.Usage{InputTokens: 1_000_000, OutputTokens: 1_000_000}
		got := a.estimatedCostCents("claude-unknown-future-model", u)
		if got <= 0 {
			t.Errorf("unknown model must return non-zero conservative estimate, got %d", got)
		}
	})

	t.Run("cache_savings_known_model", func(t *testing.T) {
		// haiku: input=100 cents/MTok, cacheRead=10 cents/MTok
		// savings = 1_000_000 × (100 − 10) / 1_000_000 = 90 cents
		u := pkgdispatch.Usage{CacheReadTokens: 1_000_000}
		got := a.cacheSavingsCents("claude-haiku-4-5", u)
		if got != 90 {
			t.Errorf("haiku cacheRead=1M: want 90 cents, got %d", got)
		}
	})

	t.Run("override_merge", func(t *testing.T) {
		// D-02: build an Anthropic with a PricingOverrides that replaces haiku's price.
		// Verify the override is used; then verify the default instance is unaffected
		// (internal/pricing's compiled table untouched, T-14-02).
		overrideHaikuInput := int64(200)
		overrideHaikuOutput := int64(1000)
		aOverride := New(Options{
			PricingOverrides: map[string]pkgdispatch.PriceOverride{
				"claude-haiku-4-5": {
					InputCentsPerMTok:  overrideHaikuInput,
					OutputCentsPerMTok: overrideHaikuOutput,
				},
			},
		})
		// Overridden instance should use new rates.
		uIn := pkgdispatch.Usage{InputTokens: 1_000_000}
		got := aOverride.estimatedCostCents("claude-haiku-4-5", uIn)
		if got != overrideHaikuInput {
			t.Errorf("override_merge: overridden haiku input=1M: want %d cents, got %d", overrideHaikuInput, got)
		}
		// Default instance (a) must still use the compiled haiku rate (100 cents/MTok input).
		gotDefault := a.estimatedCostCents("claude-haiku-4-5", uIn)
		if gotDefault != 100 {
			t.Errorf("override_merge: default instance haiku input=1M: want 100 cents, got %d (package var mutated? T-14-02)", gotDefault)
		}
	})

	t.Run("new_model_via_override", func(t *testing.T) {
		// D-02: an unknown-to-table model present in overrides prices at override rates.
		// Cache fields are auto-derived (read=input/10, write=input*125/100) when omitted.
		aNew := New(Options{
			PricingOverrides: map[string]pkgdispatch.PriceOverride{
				"claude-future-model": {
					InputCentsPerMTok:  400,
					OutputCentsPerMTok: 2000,
					// CacheRead/Write omitted → auto-derived
				},
			},
		})
		uIn := pkgdispatch.Usage{InputTokens: 1_000_000}
		gotIn := aNew.estimatedCostCents("claude-future-model", uIn)
		if gotIn != 400 {
			t.Errorf("new model via override input=1M: want 400 cents, got %d", gotIn)
		}
		uOut := pkgdispatch.Usage{OutputTokens: 1_000_000}
		gotOut := aNew.estimatedCostCents("claude-future-model", uOut)
		if gotOut != 2000 {
			t.Errorf("new model via override output=1M: want 2000 cents, got %d", gotOut)
		}
		// Cache read: derived as input/10 = 40 cents/MTok
		uCR := pkgdispatch.Usage{CacheReadTokens: 1_000_000}
		gotCR := aNew.estimatedCostCents("claude-future-model", uCR)
		if gotCR != 40 {
			t.Errorf("new model via override cacheRead=1M: want 40 cents (input/10), got %d", gotCR)
		}
		// Cache write: derived as input*125/100 = 500 cents/MTok
		uCW := pkgdispatch.Usage{CacheCreationTokens: 1_000_000}
		gotCW := aNew.estimatedCostCents("claude-future-model", uCW)
		if gotCW != 500 {
			t.Errorf("new model via override cacheWrite=1M: want 500 cents (input*1.25), got %d", gotCW)
		}
	})

	t.Run("override_resolves_through_normalizer", func(t *testing.T) {
		// The normalizer resolves against a.prices (the per-instance merged
		// clone, T-14-02) — so a dated ID picks up the sonnet-5 override.
		aOverride := New(Options{
			PricingOverrides: map[string]pkgdispatch.PriceOverride{
				"claude-sonnet-5": {
					InputCentsPerMTok:  700,
					OutputCentsPerMTok: 3500,
				},
			},
		})
		u := pkgdispatch.Usage{InputTokens: 1_000_000}
		got := aOverride.estimatedCostCents("claude-sonnet-5-20260514", u)
		if got != 700 {
			t.Errorf("dated sonnet-5 with override input=1M: want 700 cents (override rate via normalizer), got %d", got)
		}
	})
}

// TestCacheWriteMultiplierConsistency_OverrideDerivePath guards New()'s
// override-derive path against the D-08 multiplier drift: an override
// omitting cache fields must derive cacheWrite from
// pricing.CacheWriteMultNum/Den, not a hardcoded ratio, so a future flip
// moves compiled and override-derived rows together. The compiled-row half
// of this invariant now lives in internal/pricing/pricing_test.go
// (TestCacheWriteMultiplierConsistency).
func TestCacheWriteMultiplierConsistency_OverrideDerivePath(t *testing.T) {
	const overrideInput = int64(700)
	a := New(Options{
		PricingOverrides: map[string]pkgdispatch.PriceOverride{
			"claude-derive-check": {
				InputCentsPerMTok:  overrideInput,
				OutputCentsPerMTok: 3500,
				// CacheWrite omitted → must derive from the D-08 constant.
			},
		},
	})
	got := a.prices["claude-derive-check"].CacheWriteCentsPerMTok
	want := overrideInput * 125 / 100 // pricing.CacheWriteMultNum / pricing.CacheWriteMultDen
	if got != want {
		t.Errorf("override-derived CacheWriteCentsPerMTok=%d, want %d (input %d × 125/100 — D-08 multiplier drift in New())",
			got, want, overrideInput)
	}
}
