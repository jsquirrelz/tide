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
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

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

// TestVendorRegistry_OpenAI_RecognizedAndEnabled proves openai is the
// second vendor enabled to dispatch (Phase 63 PROV-03: its conformance
// suite passed live, test/conformance/records/openai.md, landed in the same
// commit as this flip per D-13).
func TestVendorRegistry_OpenAI_RecognizedAndEnabled(t *testing.T) {
	if !IsRecognizedVendor("openai") {
		t.Error("IsRecognizedVendor(openai) = false, want true")
	}
	if !IsEnabledVendor("openai") {
		t.Error("IsEnabledVendor(openai) = false, want true")
	}
	if err := ValidateVendor("openai"); err != nil {
		t.Errorf("ValidateVendor(openai) = %v, want nil", err)
	}
}

// TestVendorRegistry_RecognizedNotEnabled proves amazon/google/xai are
// recognized (admission-valid, D-06) but not yet enabled to dispatch —
// each needs its own conformance record before its own registry edit.
func TestVendorRegistry_RecognizedNotEnabled(t *testing.T) {
	for _, v := range []string{"amazon", "google", "xai"} {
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

// conformanceRecordsDir resolves test/conformance/records/ relative to THIS
// test file's own location (runtime.Caller), never relative to the test
// binary's working directory — `go test` invocation cwd varies. pkg/dispatch
// is import-firewalled (make verify-dispatch-imports, SUB-01): this helper
// uses ONLY the standard library, no YAML/Markdown parser.
func conformanceRecordsDir(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed to resolve this test file's own path")
	}
	// thisFile is .../pkg/dispatch/vendor_registry_test.go — repo root is
	// two directories up.
	repoRoot := filepath.Join(filepath.Dir(thisFile), "..", "..")
	return filepath.Join(repoRoot, "test", "conformance", "records")
}

// conformanceLegs is the three D-14-named legs every conformance record must
// carry a RESULT: PASS line for (Phase 63 PROV-03): the Phase-49 golden
// verdict fixture (verifier), the MIG-02 child-CRD emission round-trip
// (planner), and the executor tool-loop + commit chokepoint (executor
// smoke). Keys must match hack/scripts/conformance-provider.sh's own LEG
// naming verbatim — the record format both the driver and this gate share.
var conformanceLegs = []string{
	"verifier-golden-verdict",
	"planner-child-crd-roundtrip",
	"executor-smoke",
}

// TestEnabledVendorsHaveConformanceRecord implements D-13's same-commit
// coupling mechanically (Phase 63 PROV-03, plan 63-09): every vendor in
// enabledVendors must have a committed test/conformance/records/<vendor>.md
// record carrying a `RESULT: PASS` line for each of conformanceLegs. A
// vendor added to enabledVendors with no record file fails with a message
// naming the missing path; a record whose any leg is not PASS fails with a
// message naming the failing leg — converting D-13's "an ungated widening is
// structurally visible in review" from a review convention into a mechanical
// gate. A record file for a vendor that is NOT enabled does not fail this
// test (a record may precede enablement in the same commit's review, and a
// later disablement must not break the build).
func TestEnabledVendorsHaveConformanceRecord(t *testing.T) {
	recordsDir := conformanceRecordsDir(t)

	for vendor, enabled := range enabledVendors {
		if !enabled {
			continue
		}
		t.Run(vendor, func(t *testing.T) {
			recordPath := filepath.Join(recordsDir, vendor+".md")
			raw, err := os.ReadFile(recordPath) //nolint:gosec // vendor is a compiled map key, not user input
			if err != nil {
				t.Fatalf("vendor %q is enabled but has no conformance record: expected %s to exist (%v)", vendor, recordPath, err)
			}

			legResult := make(map[string]string, len(conformanceLegs))
			var currentLeg string
			for line := range strings.SplitSeq(string(raw), "\n") {
				trimmed := strings.TrimSpace(line)
				switch {
				case strings.HasPrefix(trimmed, "LEG:"):
					currentLeg = strings.TrimSpace(strings.TrimPrefix(trimmed, "LEG:"))
				case strings.HasPrefix(trimmed, "RESULT:") && currentLeg != "":
					legResult[currentLeg] = strings.TrimSpace(strings.TrimPrefix(trimmed, "RESULT:"))
					currentLeg = ""
				}
			}

			for _, leg := range conformanceLegs {
				result, seen := legResult[leg]
				if !seen {
					t.Errorf("vendor %q record %s has no LEG: %s entry", vendor, recordPath, leg)
					continue
				}
				if result != "PASS" {
					t.Errorf("vendor %q record %s leg %q is not PASS (got %q)", vendor, recordPath, leg, result)
				}
			}
		})
	}
}
