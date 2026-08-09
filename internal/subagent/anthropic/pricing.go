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

// pricing.go is a thin delegation onto internal/pricing (Phase 63 PROV-04
// relocation). The compiled per-model Anthropic price table no longer lives
// in this package — internal/pricing/pricing.go is its single authority, so
// this file's job is only to call in with vendorSentinel ("anthropic") and
// this instance's effective (override-merged) price table.
//
// This file — and the rest of internal/subagent/anthropic — disappears
// entirely in the later CLI-removal plan (Phase 63 D-02); delegation instead
// of duplication keeps that deletion a pure subtraction, since no billing
// math lives here to lose.

import (
	"fmt"
	"os"

	"github.com/jsquirrelz/tide/internal/pricing"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// lookupPrice resolves model against a.prices (the per-instance effective
// price table built by New() — T-14-02) by delegating to
// pricing.Lookup(a.prices, "anthropic", model): exact-then-date-strip-retry,
// falling back to internal/pricing's Anthropic conservative tier on a miss.
func (a *Anthropic) lookupPrice(model string) (pricing.ModelPrice, bool) {
	return pricing.Lookup(a.prices, vendorSentinel, model)
}

// cacheSavingsCents returns the realized savings in US cents from prompt-cache
// reads for the given model and token usage (Phase 21 OBSV-02), delegating
// the formula and lookup to pricing.CacheSavings.
func (a *Anthropic) cacheSavingsCents(model string, u pkgdispatch.Usage) int64 {
	return pricing.CacheSavings(a.prices, vendorSentinel, model, u.CacheReadTokens)
}

// estimatedCostCents returns the estimated cost in US cents (rounded up to
// the nearest whole cent) for the given model and token usage, delegating
// the arithmetic and lookup to pricing.Cost. On a table miss it preserves the
// original loud, operator-visible stderr warning (T-09-01 / Pitfall 4) —
// never a silent zero-cost dispatch.
func (a *Anthropic) estimatedCostCents(model string, u pkgdispatch.Usage) int64 {
	cents, ok := pricing.Cost(a.prices, vendorSentinel, model,
		u.InputTokens, u.OutputTokens, u.CacheReadTokens, u.CacheCreationTokens)
	if !ok {
		fmt.Fprintf(os.Stderr, "pricing: unknown model %q, using conservative default (most-expensive known tier)\n", model)
	}
	return cents
}
