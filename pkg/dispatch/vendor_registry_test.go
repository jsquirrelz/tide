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

import "testing"

// TestVendorRegistry_Anthropic_RecognizedAndEnabled proves anthropic is the
// one vendor enabled to dispatch today (D-05).
func TestVendorRegistry_Anthropic_RecognizedAndEnabled(t *testing.T) {
	if !IsRecognizedVendor("anthropic") {
		t.Error("IsRecognizedVendor(anthropic) = false, want true")
	}
	if !IsEnabledVendor("anthropic") {
		t.Error("IsEnabledVendor(anthropic) = false, want true")
	}
	if err := ValidateVendor("anthropic"); err != nil {
		t.Errorf("ValidateVendor(anthropic) = %v, want nil", err)
	}
}

// TestVendorRegistry_RecognizedNotEnabled proves openai/amazon/google/xai are
// recognized (admission-valid, D-06) but not yet enabled to dispatch
// (Phase 65 PROV-03 grows this set).
func TestVendorRegistry_RecognizedNotEnabled(t *testing.T) {
	for _, v := range []string{"openai", "amazon", "google", "xai"} {
		if !IsRecognizedVendor(v) {
			t.Errorf("IsRecognizedVendor(%q) = false, want true", v)
		}
		if IsEnabledVendor(v) {
			t.Errorf("IsEnabledVendor(%q) = true, want false", v)
		}
		if err := ValidateVendor(v); err == nil {
			t.Errorf("ValidateVendor(%q) = nil, want error (recognized but not enabled)", v)
		}
	}
}

// TestVendorRegistry_Langgraph_NotRecognized proves "langgraph" is NOT a
// recognized vendor value (D-01: LangGraph is a framework, never a vendor —
// framework/runtime selection is carried by Image, not Vendor).
func TestVendorRegistry_Langgraph_NotRecognized(t *testing.T) {
	if IsRecognizedVendor("langgraph") {
		t.Error("IsRecognizedVendor(langgraph) = true, want false (langgraph is a framework, not a vendor)")
	}
	if IsEnabledVendor("langgraph") {
		t.Error("IsEnabledVendor(langgraph) = true, want false")
	}
	err := ValidateVendor("langgraph")
	if err == nil {
		t.Fatal("ValidateVendor(langgraph) = nil, want error")
	}
	if got := err.Error(); got == "" {
		t.Error("ValidateVendor(langgraph) error message is empty, want the offending value named")
	}
}

// TestVendorRegistry_EmptyString_NotRecognized proves the empty string is not
// a recognized vendor — callers must resolve through the precedence chain
// before ever calling ValidateVendor with a caller-facing value.
func TestVendorRegistry_EmptyString_NotRecognized(t *testing.T) {
	if IsRecognizedVendor("") {
		t.Error(`IsRecognizedVendor("") = true, want false`)
	}
	if err := ValidateVendor(""); err == nil {
		t.Error(`ValidateVendor("") = nil, want error`)
	}
}
