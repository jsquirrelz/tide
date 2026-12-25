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

package credproxy

import (
	"net/http"
	"strings"
)

// providerRoute is one entry in the provider route table (Phase 63 D-09).
// Each entry fully determines how a request under its URL path prefix is
// handled: which upstream it forwards to, which environment variable holds
// its real API key, which (method, path-prefix) tuples it allows, and how to
// classify a billing-exhaustion response from that specific upstream.
//
// lookupRoute is the SOLE lookup that resolves all of these together —
// upstream, key, allowlist, and classifier never resolve independently, so
// no code path can attach the wrong key to the wrong upstream
// (T-63-04-02 mitigate).
type providerRoute struct {
	// Prefix is the URL path prefix that selects this route, e.g.
	// "/anthropic" or "/openai". Always starts with "/" and carries no
	// trailing slash.
	Prefix string

	// Upstream is the real provider API base URL this route forwards to,
	// e.g. "https://api.anthropic.com".
	Upstream string

	// KeyEnvVar is the NAME of the environment variable this route's real
	// API key is read from (e.g. "ANTHROPIC_API_KEY", "OPENAI_API_KEY") —
	// never the key value itself, so it can be logged safely
	// (T-63-04-03 mitigate).
	KeyEnvVar string

	// Allowlist is this route's own (method, path-prefix) allowlist — the
	// narrow SDK surface legitimately used against this specific upstream.
	// A Project-supplied ExtraAllowedRoutes entry bound to this same
	// provider extends it additively (T-63-04-05 mitigate).
	Allowlist []RouteSpec

	// IsBillingExhaustion classifies an upstream response as genuine
	// billing/quota exhaustion (as opposed to a routine failure). Called
	// with the upstream's status code and response body; must return false
	// on any unrecognized shape — fail-closed, since a false positive here
	// halts the entire Project (D-11 / T-63-04-04 mitigate).
	IsBillingExhaustion func(statusCode int, body []byte) bool
}

// isAllowed returns true iff (method, path) matches this route's own
// allowlist. path is expected to already be prefix-stripped (the bare
// upstream-facing path), matching Allowlist entries like "/v1/messages".
func (r providerRoute) isAllowed(method, path string) bool {
	for _, e := range r.Allowlist {
		if method != e.Method {
			continue
		}
		if path == e.PathPrefix || strings.HasPrefix(path, e.PathPrefix+"/") {
			return true
		}
	}
	return false
}

// anthropicMessagesPath is the bare Messages-API path — the anthropic
// route's primary allowlist entry AND the CACHE-01 tee-body trigger path
// (server.go), so the two sites can never drift.
const anthropicMessagesPath = "/v1/messages"

// openAIChatPath is the only inference path of an OpenAI-compatible endpoint
// profile and one of the OpenAI route's allowed paths.
const openAIChatPath = "/v1/chat/completions"

// anthropicRoute is the /anthropic provider route. Its allowlist and billing
// classifier are byte-identical in effect to the pre-Phase-63 single-upstream
// baseline (the legacy allowedRoutes pair + isCreditExhaustion, guarded to
// HTTP 400) — this route generalizes that baseline, it does not change it.
var anthropicRoute = providerRoute{
	Prefix:    "/anthropic",
	Upstream:  "https://api.anthropic.com",
	KeyEnvVar: "ANTHROPIC_API_KEY",
	Allowlist: []RouteSpec{
		{Method: http.MethodPost, PathPrefix: anthropicMessagesPath},
		{Method: http.MethodPost, PathPrefix: anthropicMessagesPath + "/count_tokens"},
	},
	IsBillingExhaustion: func(statusCode int, body []byte) bool {
		// Anthropic signals credit exhaustion via HTTP 400 + a "credit
		// balance" substring (isCreditExhaustion, unchanged). Guarding on
		// the status code here keeps this classifier's semantics identical
		// to the baseline it replaces.
		return statusCode == http.StatusBadRequest && isCreditExhaustion(body)
	},
}

// openaiRoute is the /openai provider route (PROV-02). OpenAI has no
// server-side count-tokens endpoint — langchain-openai counts client-side via
// tiktoken — so its allowlist carries no count_tokens-equivalent entry.
var openaiRoute = providerRoute{
	Prefix:    "/openai",
	Upstream:  "https://api.openai.com",
	KeyEnvVar: "OPENAI_API_KEY",
	Allowlist: []RouteSpec{
		{Method: http.MethodPost, PathPrefix: openAIChatPath},
		{Method: http.MethodPost, PathPrefix: "/v1/responses"},
	},
	IsBillingExhaustion: isOpenAIQuotaExhaustion,
}

// providerRoutes is the compiled route table (D-09). Order does not affect
// lookupRoute's correctness (prefixes are disjoint by construction) but is
// kept stable for readability.
var providerRoutes = []providerRoute{anthropicRoute, openaiRoute}

// ProviderRouteInfo is the minimal per-route information an entrypoint (e.g.
// cmd/credproxy) needs to resolve keys and report startup status, without
// reaching into the unexported route table directly. Exists so the set of
// provider routes stays a single source of truth in this file — an
// entrypoint iterates ProviderRoutesInfo() instead of hardcoding provider
// names/env-var strings a second time (Phase 63 D-09).
type ProviderRouteInfo struct {
	Prefix    string
	KeyEnvVar string
}

// ProviderRoutesInfo returns Prefix+KeyEnvVar for every compiled provider
// route, in table order.
func ProviderRoutesInfo() []ProviderRouteInfo {
	infos := make([]ProviderRouteInfo, len(providerRoutes))
	for i, r := range providerRoutes {
		infos[i] = ProviderRouteInfo{Prefix: r.Prefix, KeyEnvVar: r.KeyEnvVar}
	}
	return infos
}

// firstPathSegment returns the first "/"-delimited segment of path, with no
// leading or trailing slash. "/anthropic/v1/messages" -> "anthropic";
// "/v1/messages" -> "v1"; "/" or "" -> "".
func firstPathSegment(path string) string {
	trimmed := strings.TrimPrefix(path, "/")
	if seg, _, found := strings.Cut(trimmed, "/"); found {
		return seg
	}
	return trimmed
}

// lookupRoute resolves path to its providerRoute and the upstream-facing
// path with that route's prefix stripped. This is the SOLE lookup that picks
// the upstream, the key, the allowlist, and the billing classifier together
// (T-63-04-02 mitigate).
//
// Three outcomes:
//
//  1. path starts with a registered provider prefix ("/anthropic",
//     "/openai") -> that route, prefix stripped, ok=true.
//
//  2. path carries NO recognized provider prefix at all — its first segment
//     is "v1", i.e. the bare pre-Phase-63 proxy-root shape like
//     "/v1/messages" -> the anthropic route, path UNCHANGED, ok=true. This
//     is the back-compatibility leg (D-10): pods and Projects configured
//     before this change point ANTHROPIC_BASE_URL at the bare proxy root
//     and must keep working unmodified.
//
//  3. path's first segment looks like a provider prefix (any other
//     identifier, e.g. "/gemini/v1/...") but is not in the table ->
//     ok=false. This must NOT fall through to anthropic — silently sending
//     a request intended for an unconfigured provider to Anthropic with the
//     Anthropic key is exactly the cross-provider confusion this table
//     exists to prevent (T-63-04-02 mitigate).
func lookupRoute(path string) (route providerRoute, strippedPath string, ok bool) {
	seg := firstPathSegment(path)
	for _, r := range providerRoutes {
		if seg == strings.TrimPrefix(r.Prefix, "/") {
			stripped := strings.TrimPrefix(path, r.Prefix)
			if stripped == "" {
				stripped = "/"
			}
			return r, stripped, true
		}
	}
	if seg == "v1" {
		return anthropicRoute, path, true
	}
	return providerRoute{}, "", false
}
