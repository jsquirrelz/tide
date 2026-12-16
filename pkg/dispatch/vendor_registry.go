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

package dispatch

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// vendor_registry.go is the D-05 tier-3 compiled registry — the
// resolution-time gate that sits behind CRD admission (tier 1) and manager
// startup validation (tier 2). recognizedVendors and enabledVendors are
// deliberately DISTINCT closed sets, mirroring verifyLevelKeys' map[string]bool
// shape (verify_defaults.go):
//
//   - recognizedVendors is the full CRD enum membership — the LLM provider
//     ENTITIES TIDE knows about (D-01: LangGraph is a framework, never a
//     vendor). A recognized-but-not-enabled value is admission-valid (a typo
//     is rejected at `kubectl apply`, but "amazon" is not a typo).
//   - enabledVendors is the subset that actually dispatches TODAY.
//     "anthropic" and "openai" are enabled (Phase 63 PROV-03: OpenAI's
//     conformance suite passed live, test/conformance/records/openai.md,
//     landed in this same commit per D-13). "amazon"/"google"/"xai" remain
//     recognized-but-not-enabled — no conformance record exists for them
//     yet, and Gemini is explicitly out of scope this milestone. Enabling a
//     new vendor is a registry edit, never a schema bump (D-05).
//
// This split is the resolution-time defense-in-depth leg: CRD admission
// alone is not relied on (a Project authored before a vendor was recognized,
// or one that bypasses admission via direct etcd write, still gets caught
// here before a Job dispatches).
var recognizedVendors = map[string]bool{
	"anthropic": true,
	"openai":    true,
	"amazon":    true,
	"google":    true,
	"xai":       true,
}

var enabledVendors = map[string]bool{
	"anthropic": true,
	"openai":    true,
}

// IsRecognizedVendor reports whether v is one of the CRD-enum-admitted
// provider entities. A recognized vendor may still be disabled (see
// IsEnabledVendor) — recognized only means "not a typo."
func IsRecognizedVendor(v string) bool {
	return recognizedVendors[v]
}

// IsEnabledVendor reports whether v is enabled to dispatch TODAY —
// "anthropic" and "openai" (Phase 63 PROV-03).
func IsEnabledVendor(v string) bool {
	return enabledVendors[v]
}

// EnabledVendorNames lists dispatchable providers in stable order for operator messages.
func EnabledVendorNames() string {
	return strings.Join(slices.Sorted(maps.Keys(enabledVendors)), ", ")
}

// ValidateVendor returns nil when v is enabled, or an error naming the
// offending value and the recognized set when v is not — mirroring
// ParseVerifyLevelDefaults' "unknown level %q (must be one of ...)"
// error-string discipline (verify_defaults.go) so a chart-supplied
// TIDE_DEFAULT_VENDOR_* typo is mechanically fixable from the error alone.
func ValidateVendor(v string) error {
	if IsEnabledVendor(v) {
		return nil
	}
	if IsRecognizedVendor(v) {
		return fmt.Errorf(
			"vendor %q is recognized but not enabled (must be one of %s; "+
				"enabled set grows via a conformance-record-gated registry edit, never a schema bump)",
			v, EnabledVendorNames())
	}
	return fmt.Errorf(
		"vendor %q is not recognized (must be one of anthropic|openai|amazon|google|xai)",
		v)
}
