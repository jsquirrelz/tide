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

// Package pricing holds the compiled per-vendor LLM price tables and the
// vendor+model lookup/cost machinery shared by every provider implementation
// (Phase 63 PROV-04 relocation out of the anthropic-CLI runtime package,
// which was itself removed in the same phase's D-02).
//
// This package has NO imports outside the standard library — it must stay
// importable from any current or future provider implementation without
// becoming an LLM-SDK import site itself, which would reintroduce a
// provider-firewall violation (SUB-05 / Pitfall 14,
// tools/analyzers/providerfirewall). Token-usage plumbing (pkg/dispatch.Usage)
// stays out of this package for the same reason: [Cost] and [CacheSavings]
// take raw int64 token counts, not the pkg/dispatch type, so a caller unpacks
// its own Usage struct before calling in.
//
// Prices are in US cents per one million tokens (cents/MTok).
//
// Anthropic rows (relocated verbatim — same cents/MTok values, same sources):
//
//	claude-fable-5:   $10/M input, $50/M output
//	claude-opus-4-8:  $5/M input,  $25/M output
//	claude-opus-4-7:  $5/M input,  $25/M output
//	claude-opus-4-6:  $5/M input,  $25/M output
//	claude-sonnet-5:  $2/M input,  $10/M output (intro rate through 2026-08-31)
//	claude-sonnet-4-6: $3/M input, $15/M output
//	claude-haiku-4-5:  $1/M input,  $5/M output
//	Source: claude-api skill model table, verified 2026-06-11; drift-checked
//	weekly by hack/check-pricing-drift.sh.
//
// OpenAI rows (D-15: docs-sourced + drift-watched, no console-verified
// replay — a recorded operator override of PROV-04's "empirically probed"
// letter; see .planning/phases/63-*/63-CONTEXT.md D-15):
//
//	gpt-5.6-sol:   $5.00/M input, $0.50/M cached input, $30.00/M output
//	gpt-5.6-terra: $2.00/M input, $0.20/M cached input, $12.00/M output
//	gpt-5.6-luna:  $0.20/M input, $0.02/M cached input, $1.20/M output
//	gpt-5.5:       $5.00/M input, $0.50/M cached input, $30.00/M output
//	gpt-5.5-pro:   $30.00/M input, no published cached-input price, $180.00/M output
//	gpt-5.4:       $2.50/M input, $0.25/M cached input, $15.00/M output
//	gpt-5.4-mini:  $0.75/M input, $0.075/M cached input, $4.50/M output
//	gpt-5.4-nano:  $0.20/M input, $0.02/M cached input, $1.25/M output
//	Source: https://developers.openai.com/api/docs/pricing, transcribed
//	2026-08-08 (redirected from platform.openai.com/docs/pricing — the page
//	moved once already during this project's history; hack/check-pricing-drift-openai.sh
//	watches this URL weekly per D-15).
//
// Cache pricing for Anthropic follows the "Prompt Caching" rate schedule:
//   - cacheWrite: CacheWriteMultNum/CacheWriteMultDen x the base input price
//     per model (currently 1.25x — the 5-minute-TTL rate, probe-verified)
//   - cacheRead:  0.10x the base input price per model
//
// OpenAI publishes no separate cache-write charge (caching is automatic and
// free to create; the discount only applies to cached-input reads), so every
// OpenAI row's CacheWriteCentsPerMTok is 0 — never derived from the
// Anthropic-specific multiplier.
//
// Model lookup is exact-ID first, then one trailing -YYYYMMDD strip retry.
// Anything still unmatched bills at the vendor's conservative tier (or, for
// an unrecognized vendor, the single most expensive tier across every
// compiled vendor) — never a zero-value price.
package pricing

import (
	"maps"
	"regexp"
	"slices"
)

// CacheWriteMultNum / CacheWriteMultDen encode Anthropic's prompt-cache write
// premium as one exact rational: cacheWrite = input x CacheWriteMultNum /
// CacheWriteMultDen. Every Anthropic priceTable row's CacheWriteCentsPerMTok
// derives from this multiplier (locked by TestCacheWriteMultiplierConsistency);
// it is the ONE place to flip on the next TTL shift. Rule: 5m TTL -> 1.25x
// input; 1h TTL -> 2x input.
//
// Value 125/100 set from the COST-03 probe evidence, recorded verbatim in
// .planning/phases/38-small-independents-pricing-accuracy-promptfile-telemetry-nud/38-01-PROBE-RESULT.md.
// This multiplier is Anthropic-specific — OpenAI publishes no cache-write fee
// (see package doc), so OpenAI rows never derive from it.
const (
	CacheWriteMultNum = 125
	CacheWriteMultDen = 100
)

// Vendor sentinels — the identical strings pkg/dispatch.IsRecognizedVendor
// accepts (Phase 54 D-05). Kept as local string constants (not an import of
// pkg/dispatch) so this package stays stdlib-only.
const (
	VendorAnthropic = "anthropic"
	VendorOpenAI    = "openai"
)

// ModelPrice holds per-model billing rates in US cents per one million tokens.
type ModelPrice struct {
	InputCentsPerMTok      int64
	OutputCentsPerMTok     int64
	CacheReadCentsPerMTok  int64
	CacheWriteCentsPerMTok int64
}

// anthropicTable is keyed on the exact resolved model string the orchestrator
// places in EnvelopeIn.Provider.Model when Provider.Vendor == "anthropic".
// Key strings must match the values in examples/projects/medium/project.yaml
// (subagent.model) and charts/tide/values.yaml (subagent per-level model
// defaults). Relocated verbatim from the anthropic-CLI package's own
// pricing.go (removed in Phase 63 D-02) — every cents/MTok value is
// unchanged (a changed number here would be a billing-math regression).
var anthropicTable = map[string]ModelPrice{
	// Most expensive Anthropic tier — serves as this vendor's conservative
	// fallback. $10/M input, $50/M output.
	"claude-fable-5": {
		InputCentsPerMTok:      1000,
		OutputCentsPerMTok:     5000,
		CacheReadCentsPerMTok:  100,
		CacheWriteCentsPerMTok: 1250,
	},

	// Opus 4.8 — $5/M input, $25/M output (verified 2026-06-11).
	"claude-opus-4-8": {
		InputCentsPerMTok:      500,
		OutputCentsPerMTok:     2500,
		CacheReadCentsPerMTok:  50,
		CacheWriteCentsPerMTok: 625,
	},

	// Opus 4.7 — $5/M input, $25/M output.
	"claude-opus-4-7": {
		InputCentsPerMTok:      500,
		OutputCentsPerMTok:     2500,
		CacheReadCentsPerMTok:  50,
		CacheWriteCentsPerMTok: 625,
	},

	// Opus 4.6 — $5/M input, $25/M output (verified 2026-06-11).
	"claude-opus-4-6": {
		InputCentsPerMTok:      500,
		OutputCentsPerMTok:     2500,
		CacheReadCentsPerMTok:  50,
		CacheWriteCentsPerMTok: 625,
	},

	// Claude Sonnet 5 — intro rates $2/M input, $10/M output (live pricing
	// page, verified 2026-07-21), billed through 2026-08-31. The weekly
	// hack/check-pricing-drift.sh automation re-reddens the gate the moment
	// the live page flips back to sticker pricing.
	"claude-sonnet-5": {
		InputCentsPerMTok:      200,
		OutputCentsPerMTok:     1000,
		CacheReadCentsPerMTok:  20,
		CacheWriteCentsPerMTok: 250, // input x 125/100
	},

	// Chart per-level defaults for phase, plan, and top-level fallback.
	// $3/M input, $15/M output.
	"claude-sonnet-4-6": {
		InputCentsPerMTok:      300,
		OutputCentsPerMTok:     1500,
		CacheReadCentsPerMTok:  30,
		CacheWriteCentsPerMTok: 375,
	},

	// DoD model (medium sample per-Project default, chart task-level default).
	// $1/M input, $5/M output.
	"claude-haiku-4-5": {
		InputCentsPerMTok:      100,
		OutputCentsPerMTok:     500,
		CacheReadCentsPerMTok:  10,
		CacheWriteCentsPerMTok: 125,
	},
}

// openaiTable is keyed on the exact resolved model string the orchestrator
// places in EnvelopeIn.Provider.Model when Provider.Vendor == "openai".
//
// D-15: docs-sourced from https://developers.openai.com/api/docs/pricing,
// transcribed 2026-08-08 (MEDIUM confidence — no visible last-updated date on
// the page; the weekly hack/check-pricing-drift-openai.sh mechanism is the
// self-correcting fix for staleness, not a one-time verification). No
// console-verified live replay was performed before these rows shipped — a
// recorded operator override of PROV-04's "empirically probed" letter.
var openaiTable = map[string]ModelPrice{
	"gpt-5.6-sol": {
		InputCentsPerMTok:      500,
		OutputCentsPerMTok:     3000,
		CacheReadCentsPerMTok:  50,
		CacheWriteCentsPerMTok: 0, // OpenAI publishes no cache-write fee (see package doc)
	},
	"gpt-5.6-terra": {
		InputCentsPerMTok:      200,
		OutputCentsPerMTok:     1200,
		CacheReadCentsPerMTok:  20,
		CacheWriteCentsPerMTok: 0,
	},
	"gpt-5.6-luna": {
		InputCentsPerMTok:      20,
		OutputCentsPerMTok:     120,
		CacheReadCentsPerMTok:  2,
		CacheWriteCentsPerMTok: 0,
	},
	"gpt-5.5": {
		InputCentsPerMTok:      500,
		OutputCentsPerMTok:     3000,
		CacheReadCentsPerMTok:  50,
		CacheWriteCentsPerMTok: 0,
	},
	// gpt-5.5-pro — the published page shows NO cached-input price ("—") for
	// this tier. Recorded explicitly as absent by pricing the cached-input
	// dimension at the full (undiscounted) input rate rather than 0 — a 0
	// cached-read price would silently under-bill every cached-input token;
	// this vendor's most expensive row also serves as the OpenAI conservative
	// tier.
	"gpt-5.5-pro": {
		InputCentsPerMTok:      3000,
		OutputCentsPerMTok:     18000,
		CacheReadCentsPerMTok:  3000, // absent on the page — no discount applied, never 0
		CacheWriteCentsPerMTok: 0,
	},
	"gpt-5.4": {
		InputCentsPerMTok:      250,
		OutputCentsPerMTok:     1500,
		CacheReadCentsPerMTok:  25,
		CacheWriteCentsPerMTok: 0,
	},
	// gpt-5.4-mini's published cached-input price is $0.075/MTok = 7.5
	// cents/MTok — not a whole cent. Rounded UP to 8 cents/MTok (ceiling, not
	// truncation) so the compiled table never under-bills a sub-cent rate.
	"gpt-5.4-mini": {
		InputCentsPerMTok:      75,
		OutputCentsPerMTok:     450,
		CacheReadCentsPerMTok:  8,
		CacheWriteCentsPerMTok: 0,
	},
	"gpt-5.4-nano": {
		InputCentsPerMTok:      20,
		OutputCentsPerMTok:     125,
		CacheReadCentsPerMTok:  2,
		CacheWriteCentsPerMTok: 0,
	},
}

// tables is the per-vendor compiled price table. A vendor absent from this
// map is unrecognized by the pricing package — [Table], [ConservativeTier],
// and [Lookup] all handle that case without panicking.
var tables = map[string]map[string]ModelPrice{
	VendorAnthropic: anthropicTable,
	VendorOpenAI:    openaiTable,
}

// conservativeTiers is each vendor's most expensive known row — the
// per-vendor fallback price for a table miss (T-09-01 / Pitfall 4): using the
// most expensive known tier means a missing entry never under-counts budget
// spend.
var conservativeTiers = map[string]ModelPrice{
	VendorAnthropic: anthropicTable["claude-fable-5"],
	VendorOpenAI:    openaiTable["gpt-5.5-pro"],
}

// globalConservativeTier is the single most expensive tier across every
// compiled vendor (today: OpenAI's gpt-5.5-pro row, at $30/M input and
// $180/M output — pricier than Anthropic's claude-fable-5 on both
// dimensions). Used as the fallback for a vendor this package does not
// recognize at all, so an unknown vendor still resolves to a real,
// non-zero conservative price rather than panicking or zero-costing the
// dispatch.
var globalConservativeTier = conservativeTiers[VendorOpenAI]

// dateSuffixRe matches a trailing dash + 8-digit date suffix on a model ID
// (e.g. "claude-sonnet-5-20260514" -> strip "-20260514"). Anchored at end so
// only one dated alias per row is ever implied.
var dateSuffixRe = regexp.MustCompile(`-\d{8}$`)

// Vendors returns the compiled vendor keys in sorted order. It is the
// authoritative enumeration of every vendor this package compiles a table
// for — the golden emitter (internal/pricing/pricing_test.go) and the
// drift test build the fixture's vendor set FROM this function rather than
// a hand-listed pair, so a future third vendor cannot ship a compiled table
// without also appearing in the cross-language golden.
func Vendors() []string {
	vendors := slices.Collect(maps.Keys(tables))
	slices.Sort(vendors)
	return vendors
}

// Table returns a fresh clone of vendor's compiled price table, or (nil,
// false) if vendor is not one of the compiled vendors. Callers that need a
// mutable per-instance table (e.g. to merge operator-supplied pricing
// overrides) start from this clone — the package-level compiled tables are
// never mutated.
func Table(vendor string) (map[string]ModelPrice, bool) {
	t, ok := tables[vendor]
	if !ok {
		return nil, false
	}
	return maps.Clone(t), true
}

// ConservativeTier returns vendor's most expensive known row. An
// unrecognized vendor returns [globalConservativeTier], the single most
// expensive tier across every compiled vendor, so a table miss NEVER
// resolves to a zero-value price.
func ConservativeTier(vendor string) ModelPrice {
	if t, ok := conservativeTiers[vendor]; ok {
		return t
	}
	return globalConservativeTier
}

// Lookup resolves model against table: exact hit first, then — if model
// carries a trailing -YYYYMMDD date suffix (e.g. "claude-sonnet-5-20260514")
// — exactly one strip retry. A miss returns (ConservativeTier(vendor), false).
//
// table is typically the result of [Table] (optionally with per-instance
// overrides merged on top); vendor selects the correct conservative-tier
// fallback on a miss and MUST match the table's true vendor. table may be nil
// (e.g. an unrecognized vendor's [Table] call) — map reads on a nil map are
// safe in Go and simply miss, so this never panics.
//
// Deliberately NO prefix/family matching: a genuinely unknown model (e.g.
// "claude-sonnet-6") must never silently inherit an older, cheaper family
// rate — it falls to the vendor's most expensive known tier so budget
// tracking never under-counts spend.
func Lookup(table map[string]ModelPrice, vendor, model string) (ModelPrice, bool) {
	if price, ok := table[model]; ok {
		return price, true
	}
	if stripped := dateSuffixRe.ReplaceAllString(model, ""); stripped != model {
		if price, ok := table[stripped]; ok {
			return price, true
		}
	}
	return ConservativeTier(vendor), false
}

// Cost returns the estimated cost in US cents (rounded up to the nearest
// whole cent) for vendor/model given raw token counts, resolved through
// [Lookup] against table. ok reports whether model resolved to a real table
// row — false on a table miss, in which case cost is computed at vendor's
// conservative tier (never zero on a nonzero token count). A zero-token
// usage for a known model returns (0, true).
//
// Division by 1_000_000 converts from "cents per million" to actual cents;
// the numerator is computed first to preserve precision, then ceiling
// division rounds any sub-cent fraction up to 1 cent (ceil(n/d) = (n + d -
// 1) / d).
func Cost(table map[string]ModelPrice, vendor, model string, inputTokens, outputTokens, cacheReadTokens, cacheCreationTokens int64) (cents int64, ok bool) {
	price, ok := Lookup(table, vendor, model)

	numerator := inputTokens*price.InputCentsPerMTok +
		outputTokens*price.OutputCentsPerMTok +
		cacheReadTokens*price.CacheReadCentsPerMTok +
		cacheCreationTokens*price.CacheWriteCentsPerMTok

	if numerator == 0 {
		return 0, ok
	}

	const million = int64(1_000_000)
	return (numerator + million - 1) / million, ok
}

// CacheSavings returns the realized savings in US cents from cacheReadTokens
// cache reads for vendor/model, resolved through [Lookup] against table.
//
// Formula: savings = cacheReadTokens x (inputRate - cacheReadRate) /
// 1_000_000. Division is truncation (not ceiling) — conservative for
// savings, never over-reports what was saved.
//
// On a table miss this falls back silently to the conservative tier (the
// caller decides whether a miss is worth surfacing via [Lookup]/[Cost]
// separately) — a savings mis-estimate is less critical than a cost
// mis-estimate. Returns 0 immediately when cacheReadTokens == 0.
func CacheSavings(table map[string]ModelPrice, vendor, model string, cacheReadTokens int64) int64 {
	if cacheReadTokens == 0 {
		return 0
	}

	price, _ := Lookup(table, vendor, model)

	savings := cacheReadTokens * (price.InputCentsPerMTok - price.CacheReadCentsPerMTok)

	const million = int64(1_000_000)
	return savings / million
}
