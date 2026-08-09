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
	"testing"
)

// TestProviderRoute_LookupSelectsProviderByPrefix asserts that a prefixed
// path resolves to the matching provider's upstream, key-env, and stripped
// path — one lookup returning all three together (T-63-04-02).
func TestProviderRoute_LookupSelectsProviderByPrefix(t *testing.T) {
	tests := []struct {
		name         string
		path         string
		wantPrefix   string
		wantUpstream string
		wantKeyEnv   string
		wantStripped string
	}{
		{
			name:         "anthropic prefix",
			path:         "/anthropic/v1/messages",
			wantPrefix:   "/anthropic",
			wantUpstream: "https://api.anthropic.com",
			wantKeyEnv:   "ANTHROPIC_API_KEY",
			wantStripped: "/v1/messages",
		},
		{
			name:         "openai prefix",
			path:         "/openai/v1/chat/completions",
			wantPrefix:   "/openai",
			wantUpstream: "https://api.openai.com",
			wantKeyEnv:   "OPENAI_API_KEY",
			wantStripped: "/v1/chat/completions",
		},
		{
			name:         "openai responses path",
			path:         "/openai/v1/responses",
			wantPrefix:   "/openai",
			wantUpstream: "https://api.openai.com",
			wantKeyEnv:   "OPENAI_API_KEY",
			wantStripped: "/v1/responses",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			route, stripped, ok := lookupRoute(tt.path)
			if !ok {
				t.Fatalf("lookupRoute(%q) ok = false, want true", tt.path)
			}
			if route.Prefix != tt.wantPrefix {
				t.Errorf("Prefix = %q, want %q", route.Prefix, tt.wantPrefix)
			}
			if route.Upstream != tt.wantUpstream {
				t.Errorf("Upstream = %q, want %q", route.Upstream, tt.wantUpstream)
			}
			if route.KeyEnvVar != tt.wantKeyEnv {
				t.Errorf("KeyEnvVar = %q, want %q", route.KeyEnvVar, tt.wantKeyEnv)
			}
			if stripped != tt.wantStripped {
				t.Errorf("strippedPath = %q, want %q", stripped, tt.wantStripped)
			}
		})
	}
}

// TestProviderRoute_UnprefixedResolvesToAnthropicUnchanged asserts the
// back-compatibility leg (D-10): a path with no provider prefix (the bare
// pre-Phase-63 proxy-root shape) resolves to the anthropic route with the
// path left completely unchanged, so pods configured before this change
// keep working.
func TestProviderRoute_UnprefixedResolvesToAnthropicUnchanged(t *testing.T) {
	route, stripped, ok := lookupRoute("/v1/messages")
	if !ok {
		t.Fatal("lookupRoute(/v1/messages) ok = false, want true (back-compat leg)")
	}
	if route.Prefix != anthropicRoute.Prefix {
		t.Errorf("route = %q, want anthropic route %q", route.Prefix, anthropicRoute.Prefix)
	}
	if stripped != "/v1/messages" {
		t.Errorf("strippedPath = %q, want unchanged %q", stripped, "/v1/messages")
	}
}

// TestProviderRoute_UnknownProviderPrefixIsUnroutable asserts that a path
// whose first segment looks like a provider prefix but is not in the table
// (e.g. "/gemini/...") is reported as unroutable rather than silently
// falling through to anthropic — the cross-provider confusion T-63-04-02
// guards against.
func TestProviderRoute_UnknownProviderPrefixIsUnroutable(t *testing.T) {
	route, stripped, ok := lookupRoute("/gemini/v1/generateContent")
	if ok {
		t.Errorf("lookupRoute(/gemini/...) ok = true (route=%q, stripped=%q), want false — "+
			"unrecognized provider prefix must not fall through to anthropic", route.Prefix, stripped)
	}
}

// TestProviderRoute_AllowlistPerProvider asserts that each provider's
// allowlist is scoped to that provider only — neither provider's allowlist
// admits the other's endpoint shape.
func TestProviderRoute_AllowlistPerProvider(t *testing.T) {
	if !anthropicRoute.isAllowed(http.MethodPost, "/v1/messages") {
		t.Error("anthropic route should allow POST /v1/messages")
	}
	if !anthropicRoute.isAllowed(http.MethodPost, "/v1/messages/count_tokens") {
		t.Error("anthropic route should allow POST /v1/messages/count_tokens")
	}
	if anthropicRoute.isAllowed(http.MethodPost, "/v1/chat/completions") {
		t.Error("anthropic route should NOT allow the OpenAI-only /v1/chat/completions path")
	}

	if !openaiRoute.isAllowed(http.MethodPost, "/v1/chat/completions") {
		t.Error("openai route should allow POST /v1/chat/completions")
	}
	if !openaiRoute.isAllowed(http.MethodPost, "/v1/responses") {
		t.Error("openai route should allow POST /v1/responses")
	}
	if openaiRoute.isAllowed(http.MethodPost, "/v1/messages") {
		t.Error("openai route should NOT allow the Anthropic-only /v1/messages path")
	}
	if openaiRoute.isAllowed(http.MethodGet, "/v1/chat/completions") {
		t.Error("openai route should reject GET on a POST-only allowlisted path")
	}
}
