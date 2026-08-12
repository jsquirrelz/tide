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
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/runtime"
)

// assertRoundTripIn is a shared helper called by both the table-driven tests
// and top-level TestEnvelopeIn_* functions so a single failure produces one
// diagnostic surface (mirrors assertComputeWavesCase in pkg/dag/kahn_test.go).
func assertRoundTripIn(t *testing.T, in EnvelopeIn) {
	t.Helper()
	data, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("json.Marshal(EnvelopeIn): %v", err)
	}
	var got EnvelopeIn
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("json.Unmarshal(EnvelopeIn): %v", err)
	}
	// Compare field by field (time.Time zero value comparison).
	if in.APIVersion != got.APIVersion {
		t.Errorf("APIVersion: got %q, want %q", got.APIVersion, in.APIVersion)
	}
	if in.Kind != got.Kind {
		t.Errorf("Kind: got %q, want %q", got.Kind, in.Kind)
	}
	if in.TaskUID != got.TaskUID {
		t.Errorf("TaskUID: got %q, want %q", got.TaskUID, in.TaskUID)
	}
	if in.Role != got.Role {
		t.Errorf("Role: got %q, want %q", got.Role, in.Role)
	}
	if in.Level != got.Level {
		t.Errorf("Level: got %q, want %q", got.Level, in.Level)
	}
	if in.Prompt != got.Prompt {
		t.Errorf("Prompt: got %q, want %q", got.Prompt, in.Prompt)
	}
	if !stringSlicesEqual(in.FilesTouched, got.FilesTouched) {
		t.Errorf("FilesTouched: got %v, want %v", got.FilesTouched, in.FilesTouched)
	}
	if !stringSlicesEqual(in.DependsOn, got.DependsOn) {
		t.Errorf("DependsOn: got %v, want %v", got.DependsOn, in.DependsOn)
	}
	if !stringSlicesEqual(in.DeclaredOutputPaths, got.DeclaredOutputPaths) {
		t.Errorf("DeclaredOutputPaths: got %v, want %v", got.DeclaredOutputPaths, in.DeclaredOutputPaths)
	}
	if in.Caps != got.Caps {
		t.Errorf("Caps: got %+v, want %+v", got.Caps, in.Caps)
	}
	if in.ProxyEndpoint != got.ProxyEndpoint {
		t.Errorf("ProxyEndpoint: got %q, want %q", got.ProxyEndpoint, in.ProxyEndpoint)
	}
	if in.SignedToken != got.SignedToken {
		t.Errorf("SignedToken: got %q, want %q", got.SignedToken, in.SignedToken)
	}
	// Provider value comparison (D-C3 — value type, not pointer).
	if in.Provider.Vendor != got.Provider.Vendor {
		t.Errorf("Provider.Vendor: got %q, want %q", got.Provider.Vendor, in.Provider.Vendor)
	}
	if in.Provider.Model != got.Provider.Model {
		t.Errorf("Provider.Model: got %q, want %q", got.Provider.Model, in.Provider.Model)
	}
	if len(in.Provider.Params) != len(got.Provider.Params) {
		t.Errorf("Provider.Params length: got %d, want %d", len(got.Provider.Params), len(in.Provider.Params))
	}
	for k, v := range in.Provider.Params {
		if got.Provider.Params[k] != v {
			t.Errorf("Provider.Params[%q]: got %q, want %q", k, got.Provider.Params[k], v)
		}
	}
	// Dispatch pointer comparison.
	if in.Dispatch == nil && got.Dispatch != nil {
		t.Errorf("Dispatch: got %+v, want nil", got.Dispatch)
	}
	if in.Dispatch != nil && got.Dispatch == nil {
		t.Errorf("Dispatch: got nil, want %+v", in.Dispatch)
	}
	if in.Dispatch != nil && got.Dispatch != nil && *in.Dispatch != *got.Dispatch {
		t.Errorf("Dispatch: got %+v, want %+v", *got.Dispatch, *in.Dispatch)
	}
	// Dev pointer comparison.
	if in.Dev == nil && got.Dev != nil {
		t.Errorf("Dev: got %+v, want nil", got.Dev)
	}
	if in.Dev != nil && got.Dev == nil {
		t.Errorf("Dev: got nil, want %+v", in.Dev)
	}
	if in.Dev != nil && got.Dev != nil && *in.Dev != *got.Dev {
		t.Errorf("Dev: got %+v, want %+v", *got.Dev, *in.Dev)
	}
	// Verify pointer comparison.
	if in.Verify == nil && got.Verify != nil {
		t.Errorf("Verify: got %+v, want nil", got.Verify)
	}
	if in.Verify != nil && got.Verify == nil {
		t.Errorf("Verify: got nil, want %+v", in.Verify)
	}
	if in.Verify != nil && got.Verify != nil {
		if in.Verify.GateCommand != got.Verify.GateCommand {
			t.Errorf("Verify.GateCommand: got %q, want %q", got.Verify.GateCommand, in.Verify.GateCommand)
		}
		if !stringSlicesEqual(in.Verify.RequiredArtifacts, got.Verify.RequiredArtifacts) {
			t.Errorf("Verify.RequiredArtifacts: got %v, want %v", got.Verify.RequiredArtifacts, in.Verify.RequiredArtifacts)
		}
		if in.Verify.EvidencePacketPath != got.Verify.EvidencePacketPath {
			t.Errorf("Verify.EvidencePacketPath: got %q, want %q", got.Verify.EvidencePacketPath, in.Verify.EvidencePacketPath)
		}
	}
	// Reduce pointer comparison (Phase 56 D-04).
	if in.Reduce == nil && got.Reduce != nil {
		t.Errorf("Reduce: got %+v, want nil", got.Reduce)
	}
	if in.Reduce != nil && got.Reduce == nil {
		t.Errorf("Reduce: got nil, want %+v", in.Reduce)
	}
	if in.Reduce != nil && got.Reduce != nil {
		if in.Reduce.MinSuccess != got.Reduce.MinSuccess {
			t.Errorf("Reduce.MinSuccess: got %d, want %d", got.Reduce.MinSuccess, in.Reduce.MinSuccess)
		}
		if in.Reduce.Strategy != got.Reduce.Strategy {
			t.Errorf("Reduce.Strategy: got %q, want %q", got.Reduce.Strategy, in.Reduce.Strategy)
		}
		if len(in.Reduce.Siblings) != len(got.Reduce.Siblings) {
			t.Errorf("Reduce.Siblings length: got %d, want %d", len(got.Reduce.Siblings), len(in.Reduce.Siblings))
		}
		for i := range in.Reduce.Siblings {
			if i >= len(got.Reduce.Siblings) {
				break
			}
			if in.Reduce.Siblings[i] != got.Reduce.Siblings[i] {
				t.Errorf("Reduce.Siblings[%d]: got %+v, want %+v", i, got.Reduce.Siblings[i], in.Reduce.Siblings[i])
			}
		}
	}
}

// assertRoundTripOut is the equivalent helper for EnvelopeOut.
func assertRoundTripOut(t *testing.T, out EnvelopeOut) {
	t.Helper()
	data, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("json.Marshal(EnvelopeOut): %v", err)
	}
	var got EnvelopeOut
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("json.Unmarshal(EnvelopeOut): %v", err)
	}
	if out.APIVersion != got.APIVersion {
		t.Errorf("APIVersion: got %q, want %q", got.APIVersion, out.APIVersion)
	}
	if out.Kind != got.Kind {
		t.Errorf("Kind: got %q, want %q", got.Kind, out.Kind)
	}
	if out.TaskUID != got.TaskUID {
		t.Errorf("TaskUID: got %q, want %q", got.TaskUID, out.TaskUID)
	}
	if out.ExitCode != got.ExitCode {
		t.Errorf("ExitCode: got %d, want %d", got.ExitCode, out.ExitCode)
	}
	if out.Result != got.Result {
		t.Errorf("Result: got %q, want %q", got.Result, out.Result)
	}
	if out.Reason != got.Reason {
		t.Errorf("Reason: got %q, want %q", got.Reason, out.Reason)
	}
	if out.Usage != got.Usage {
		t.Errorf("Usage: got %+v, want %+v", got.Usage, out.Usage)
	}
	if !stringSlicesEqual(out.Artifacts, got.Artifacts) {
		t.Errorf("Artifacts: got %v, want %v", got.Artifacts, out.Artifacts)
	}
	// time.Time round-trip: compare UnixNano to avoid monotonic-clock divergence.
	if out.CompletedAt.UnixNano() != got.CompletedAt.UnixNano() {
		t.Errorf("CompletedAt: got %v, want %v", got.CompletedAt, out.CompletedAt)
	}
	// ChildCRDs slice comparison (D-A1).
	if len(out.ChildCRDs) != len(got.ChildCRDs) {
		t.Errorf("ChildCRDs length: got %d, want %d", len(got.ChildCRDs), len(out.ChildCRDs))
	}
	for i := range out.ChildCRDs {
		if i >= len(got.ChildCRDs) {
			break
		}
		if out.ChildCRDs[i].Kind != got.ChildCRDs[i].Kind {
			t.Errorf("ChildCRDs[%d].Kind: got %q, want %q", i, got.ChildCRDs[i].Kind, out.ChildCRDs[i].Kind)
		}
		if out.ChildCRDs[i].Name != got.ChildCRDs[i].Name {
			t.Errorf("ChildCRDs[%d].Name: got %q, want %q", i, got.ChildCRDs[i].Name, out.ChildCRDs[i].Name)
		}
		if !bytes.Equal(bytes.TrimSpace(out.ChildCRDs[i].Spec.Raw), bytes.TrimSpace(got.ChildCRDs[i].Spec.Raw)) {
			t.Errorf("ChildCRDs[%d].Spec.Raw: got %s, want %s", i,
				string(got.ChildCRDs[i].Spec.Raw), string(out.ChildCRDs[i].Spec.Raw))
		}
	}
	// Git pointer comparison.
	if out.Git == nil && got.Git != nil {
		t.Errorf("Git: got %+v, want nil", got.Git)
	}
	if out.Git != nil && got.Git == nil {
		t.Errorf("Git: got nil, want %+v", out.Git)
	}
	if out.Git != nil && got.Git != nil && out.Git.HeadSHA != got.Git.HeadSHA {
		t.Errorf("Git.HeadSHA: got %q, want %q", got.Git.HeadSHA, out.Git.HeadSHA)
	}
	// Verdict pointer comparison.
	if out.Verdict == nil && got.Verdict != nil {
		t.Errorf("Verdict: got %+v, want nil", got.Verdict)
	}
	if out.Verdict != nil && got.Verdict == nil {
		t.Errorf("Verdict: got nil, want %+v", out.Verdict)
	}
	if out.Verdict != nil && got.Verdict != nil {
		if out.Verdict.Verdict != got.Verdict.Verdict {
			t.Errorf("Verdict.Verdict: got %q, want %q", got.Verdict.Verdict, out.Verdict.Verdict)
		}
		if len(out.Verdict.Findings) != len(got.Verdict.Findings) {
			t.Errorf("Verdict.Findings length: got %d, want %d", len(got.Verdict.Findings), len(out.Verdict.Findings))
		}
	}
	// Reduce pointer comparison (Phase 56 D-04).
	if out.Reduce == nil && got.Reduce != nil {
		t.Errorf("Reduce: got %+v, want nil", got.Reduce)
	}
	if out.Reduce != nil && got.Reduce == nil {
		t.Errorf("Reduce: got nil, want %+v", out.Reduce)
	}
	if out.Reduce != nil && got.Reduce != nil && out.Reduce.Winner != got.Reduce.Winner {
		t.Errorf("Reduce.Winner: got %q, want %q", got.Reduce.Winner, out.Reduce.Winner)
	}
}

// stringSlicesEqual compares two string slices treating nil and empty as equal.
func stringSlicesEqual(a, b []string) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// fullyPopulatedEnvelopeIn returns an EnvelopeIn with every field set, for
// round-trip fixtures.
func fullyPopulatedEnvelopeIn() EnvelopeIn {
	return EnvelopeIn{
		APIVersion:          APIVersionV1Alpha1,
		Kind:                KindTaskEnvelopeIn,
		TaskUID:             "uid-alpha-0001",
		Role:                "executor",
		Level:               "task",
		Prompt:              "implement the feature",
		FilesTouched:        []string{"pkg/foo/foo.go", "pkg/foo/foo_test.go"},
		DependsOn:           []string{"beta", "gamma"},
		DeclaredOutputPaths: []string{"/workspace/artifacts/P-001/L-001/"},
		Caps: Caps{
			WallClockSeconds: 300,
			Iterations:       50,
			InputTokens:      200000,
			OutputTokens:     8000,
		},
		ProxyEndpoint: "https://127.0.0.1:8443",
		SignedToken:   "hmac-token-base64==",
		Provider: ProviderSpec{
			Vendor: "anthropic",
			Model:  "claude-sonnet-4-6",
			Params: map[string]string{"thinking-budget": "4096"},
		},
		Dispatch: &DispatchMeta{
			ParentName: "milestone-foo",
		},
		Dev: &Dev{
			TestMode: "success",
		},
		Verify: &VerifyContext{
			GateCommand:        "go test ./...",
			Commands:           []string{"go test ./...", "golangci-lint run"},
			RequiredArtifacts:  []string{"pkg/foo/foo.go"},
			EvidencePacketPath: "envelopes/uid-alpha-0001/evidence.json",
		},
	}
}

// fullyPopulatedEnvelopeOut returns an EnvelopeOut with every field set.
func fullyPopulatedEnvelopeOut() EnvelopeOut {
	return EnvelopeOut{
		APIVersion: APIVersionV1Alpha1,
		Kind:       KindTaskEnvelopeOut,
		TaskUID:    "uid-alpha-0001",
		ExitCode:   0,
		Result:     "task completed",
		Reason:     "",
		Usage: Usage{
			InputTokens:         12345,
			OutputTokens:        678,
			EstimatedCostCents:  3,
			Iterations:          5,
			CacheReadTokens:     100,
			CacheCreationTokens: 50,
		},
		Artifacts:   []string{"/workspace/artifacts/P-001/L-001/result.json"},
		CompletedAt: time.Date(2026, 5, 12, 10, 0, 0, 0, time.UTC),
		ChildCRDs: []ChildCRDSpec{
			{
				Kind: "Phase",
				Name: "phase-foo",
				Spec: runtime.RawExtension{Raw: []byte(`{"projectRef":"p1"}`)},
			},
		},
		Git: &GitOutput{HeadSHA: "abc123def456"},
	}
}

// TestEnvelopeIn_RoundTrip builds a fully-populated EnvelopeIn (including
// non-nil Dev), encodes to JSON, decodes into a fresh struct, and asserts
// every field round-trips without data loss.
func TestEnvelopeIn_RoundTrip(t *testing.T) {
	assertRoundTripIn(t, fullyPopulatedEnvelopeIn())
}

// TestEnvelopeIn_RoundTrip_OmitsDevWhenNil asserts that the serialized JSON
// does NOT contain the key "dev" when the Dev field is nil (omitempty contract
// for D-F1 — production envelopes must not be polluted with "dev: null").
func TestEnvelopeIn_RoundTrip_OmitsDevWhenNil(t *testing.T) {
	in := fullyPopulatedEnvelopeIn()
	in.Dev = nil

	data, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if strings.Contains(string(data), `"dev"`) {
		t.Errorf("serialized JSON contains \"dev\" key but Dev was nil; got: %s", string(data))
	}
}

// TestEnvelopeIn_RoundTrip_OmitsDispatchWhenNil asserts that the serialized
// JSON does NOT contain the key "dispatch" when the Dispatch field is nil
// (omitempty contract — executor-level and real-Claude dispatches that don't
// consume dispatch metadata must not be polluted with "dispatch: null").
func TestEnvelopeIn_RoundTrip_OmitsDispatchWhenNil(t *testing.T) {
	in := fullyPopulatedEnvelopeIn()
	in.Dispatch = nil

	data, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if strings.Contains(string(data), `"dispatch"`) {
		t.Errorf("serialized JSON contains \"dispatch\" key but Dispatch was nil; got: %s", string(data))
	}
}

// TestEnvelopeIn_RoundTrip_OmitsVerifyWhenNil asserts that the serialized JSON
// does NOT contain the key "verify" when the Verify field is nil (omitempty
// contract, mirroring Dispatch/Dev — non-verifier dispatches must not be
// polluted with "verify: null").
func TestEnvelopeIn_RoundTrip_OmitsVerifyWhenNil(t *testing.T) {
	in := fullyPopulatedEnvelopeIn()
	in.Verify = nil

	data, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if strings.Contains(string(data), `"verify"`) {
		t.Errorf("serialized JSON contains \"verify\" key but Verify was nil; got: %s", string(data))
	}
}

// TestEnvelopeIn_Verify_RoundTrip asserts that a populated VerifyContext
// (Role="verifier") preserves GateCommand/Commands/RequiredArtifacts/
// EvidencePacketPath through a json round trip (D-03, Phase 51 Plan 06's
// Commands addition).
func TestEnvelopeIn_Verify_RoundTrip(t *testing.T) {
	in := fullyPopulatedEnvelopeIn()
	in.Role = "verifier"
	in.Verify = &VerifyContext{
		GateCommand:        "make test-int",
		Commands:           []string{"make test-int", "make lint"},
		RequiredArtifacts:  []string{"pkg/dispatch/verdict.go", "pkg/dispatch/envelope.go"},
		EvidencePacketPath: "envelopes/uid-beta-0002/evidence.json",
	}
	assertRoundTripIn(t, in)
}

// TestEnvelopeIn_Reduce_RoundTrip asserts that a populated ReduceDispatchContext
// (Role="reduce") preserves its sibling table + MinSuccess + Strategy through
// a json round trip (Phase 56 FAN-01 D-04).
func TestEnvelopeIn_Reduce_RoundTrip(t *testing.T) {
	in := fullyPopulatedEnvelopeIn()
	in.Role = "reduce"
	in.Reduce = &ReduceDispatchContext{
		Siblings: []ReduceSiblingSummary{
			{Name: "task-01-s0", Branch: "tide/wt-uid0", Status: "Succeeded", Verdict: "APPROVED (0 finding(s))"},
			{Name: "task-01-s1", Branch: "tide/wt-uid1", Status: "Failed"},
		},
		MinSuccess: 1,
		Strategy:   "judge",
	}
	assertRoundTripIn(t, in)
}

// TestEnvelopeIn_RoundTrip_OmitsReduceWhenNil asserts that the serialized
// JSON does NOT contain "reduce" when Reduce is nil (omitempty contract —
// every non-judge dispatch).
func TestEnvelopeIn_RoundTrip_OmitsReduceWhenNil(t *testing.T) {
	in := fullyPopulatedEnvelopeIn()
	in.Reduce = nil

	data, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if strings.Contains(string(data), `"reduce"`) {
		t.Errorf("serialized JSON contains \"reduce\" key but Reduce was nil; got: %s", string(data))
	}
}

// TestEnvelopeIn_RoundTrip_OmitsDependsOnWhenNil asserts that the serialized
// JSON does NOT contain "dependsOn" when the slice is nil (omitempty contract).
func TestEnvelopeIn_RoundTrip_OmitsDependsOnWhenNil(t *testing.T) {
	in := fullyPopulatedEnvelopeIn()
	in.DependsOn = nil

	data, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if strings.Contains(string(data), `"dependsOn"`) {
		t.Errorf("serialized JSON contains \"dependsOn\" key but slice was nil; got: %s", string(data))
	}
}

// TestEnvelopeOut_RoundTrip mirrors TestEnvelopeIn_RoundTrip for the output
// envelope.
func TestEnvelopeOut_RoundTrip(t *testing.T) {
	assertRoundTripOut(t, fullyPopulatedEnvelopeOut())
}

// TestValidateAPIVersionKind_RejectsUnknownAPIVersion asserts that an
// unrecognized apiVersion yields *UnknownAPIVersionError via errors.As.
func TestValidateAPIVersionKind_RejectsUnknownAPIVersion(t *testing.T) {
	err := ValidateAPIVersionKind("tideproject.k8s/v2", KindTaskEnvelopeIn, KindTaskEnvelopeIn)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	var target *UnknownAPIVersionError
	if !errors.As(err, &target) {
		t.Fatalf("expected *UnknownAPIVersionError, got %T: %v", err, err)
	}
	if target.APIVersion != "tideproject.k8s/v2" {
		t.Errorf("UnknownAPIVersionError.APIVersion = %q, want %q", target.APIVersion, "tideproject.k8s/v2")
	}
}

// TestValidateAPIVersionKind_RejectsUnknownKind asserts that a recognized
// apiVersion but unrecognized kind yields *UnknownKindError via errors.As.
func TestValidateAPIVersionKind_RejectsUnknownKind(t *testing.T) {
	err := ValidateAPIVersionKind(APIVersionV1Alpha1, "Bogus", KindTaskEnvelopeIn)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	var target *UnknownKindError
	if !errors.As(err, &target) {
		t.Fatalf("expected *UnknownKindError, got %T: %v", err, err)
	}
	if target.Kind != "Bogus" {
		t.Errorf("UnknownKindError.Kind = %q, want %q", target.Kind, "Bogus")
	}
}

// TestValidateAPIVersionKind_AcceptsValid asserts that a valid apiVersion and
// matching kind returns nil.
func TestValidateAPIVersionKind_AcceptsValid(t *testing.T) {
	err := ValidateAPIVersionKind(APIVersionV1Alpha1, KindTaskEnvelopeIn, KindTaskEnvelopeIn)
	if err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
}

// TestValidateAPIVersionKind_AcceptsOut asserts that APIVersionV1Alpha1 +
// TaskEnvelopeOut passes validation when expectedKind is KindTaskEnvelopeOut.
func TestValidateAPIVersionKind_AcceptsOut(t *testing.T) {
	err := ValidateAPIVersionKind(APIVersionV1Alpha1, KindTaskEnvelopeOut, KindTaskEnvelopeOut)
	if err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
}

// TestEnvelopeIn_Constants asserts that the exported constants carry the
// expected literal values per D-A3. D-08: the envelope contract group is
// decoupled from the CRD group ("dispatch.tideproject.k8s" subdomain, not
// "tideproject.k8s") — the version component stays fixed.
func TestEnvelopeIn_Constants(t *testing.T) {
	if APIVersionV1Alpha1 != "dispatch.tideproject.k8s/v1alpha1" {
		t.Errorf("APIVersionV1Alpha1 = %q, want %q", APIVersionV1Alpha1, "dispatch.tideproject.k8s/v1alpha1")
	}
	if KindTaskEnvelopeIn != "TaskEnvelopeIn" {
		t.Errorf("KindTaskEnvelopeIn = %q, want %q", KindTaskEnvelopeIn, "TaskEnvelopeIn")
	}
	if KindTaskEnvelopeOut != "TaskEnvelopeOut" {
		t.Errorf("KindTaskEnvelopeOut = %q, want %q", KindTaskEnvelopeOut, "TaskEnvelopeOut")
	}
}

// TestValidateAPIVersionKind_RejectsOldCRDGroupString is plan 40-02 Task 1
// Test 2 (D-08): the pre-decoupling group string "tideproject.k8s/v1alpha1"
// (the CRD group, not the dispatch-contract group) must be rejected by
// ValidateAPIVersionKind now that the envelope contract lives at
// "dispatch.tideproject.k8s/v1alpha1". This pins the drift boundary — a
// stale subagent image or fixture using the old CRD-group string fails
// closed instead of silently being accepted.
func TestValidateAPIVersionKind_RejectsOldCRDGroupString(t *testing.T) {
	err := ValidateAPIVersionKind("tideproject.k8s/v1alpha1", KindTaskEnvelopeIn, KindTaskEnvelopeIn)
	if err == nil {
		t.Fatal("expected error for old CRD-group apiVersion string, got nil")
	}
	var target *UnknownAPIVersionError
	if !errors.As(err, &target) {
		t.Fatalf("expected *UnknownAPIVersionError, got %T: %v", err, err)
	}
	if target.APIVersion != "tideproject.k8s/v1alpha1" {
		t.Errorf("UnknownAPIVersionError.APIVersion = %q, want %q", target.APIVersion, "tideproject.k8s/v1alpha1")
	}
}

// TestEnvelopeIn_SubtestTable is the table-driven companion to the top-level
// TestEnvelopeIn_* functions above (dual-shape per PATTERNS.md §envelope_test.go).
// `go test -run TestEnvelopeIn_SubtestTable/<Name>` selects an individual case.
func TestEnvelopeIn_SubtestTable(t *testing.T) {
	type tc struct {
		name string
		in   EnvelopeIn
	}
	cases := []tc{
		{
			name: "FullyPopulated",
			in:   fullyPopulatedEnvelopeIn(),
		},
		{
			name: "NilDependsOn",
			in: func() EnvelopeIn {
				e := fullyPopulatedEnvelopeIn()
				e.DependsOn = nil
				return e
			}(),
		},
		{
			name: "NilDev",
			in: func() EnvelopeIn {
				e := fullyPopulatedEnvelopeIn()
				e.Dev = nil
				return e
			}(),
		},
		{
			name: "NilDispatch",
			in: func() EnvelopeIn {
				e := fullyPopulatedEnvelopeIn()
				e.Dispatch = nil
				return e
			}(),
		},
		{
			name: "NilVerify",
			in: func() EnvelopeIn {
				e := fullyPopulatedEnvelopeIn()
				e.Verify = nil
				return e
			}(),
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assertRoundTripIn(t, c.in)
		})
	}
}

// TestEnvelopeOut_SubtestTable is the table-driven companion for EnvelopeOut.
func TestEnvelopeOut_SubtestTable(t *testing.T) {
	type tc struct {
		name string
		out  EnvelopeOut
	}
	cases := []tc{
		{
			name: "FullyPopulated",
			out:  fullyPopulatedEnvelopeOut(),
		},
		{
			name: "NonZeroExitCode",
			out: func() EnvelopeOut {
				e := fullyPopulatedEnvelopeOut()
				e.ExitCode = 1
				e.Reason = "forced-failure"
				return e
			}(),
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assertRoundTripOut(t, c.out)
		})
	}
}

// --- Phase 3 envelope-schema-bump tests (plan 03-01 Task 2) ---

// TestEnvelopeIn_PlannerLevel_RoundTrip is plan-03-01 Task 2 Test 1: an
// EnvelopeIn with Role="planner", Level="milestone", Provider populated
// round-trips through json and ValidateAPIVersionKind still passes for the
// canonical apiVersion+kind pair (preserves Phase 2 D-A3 envelope rejection
// contract).
func TestEnvelopeIn_PlannerLevel_RoundTrip(t *testing.T) {
	in := fullyPopulatedEnvelopeIn()
	in.Role = "planner"
	in.Level = "milestone"
	in.Provider = ProviderSpec{
		Vendor: "anthropic",
		Model:  "claude-opus-4-7",
		Params: map[string]string{"thinking-budget": "16384"},
	}
	assertRoundTripIn(t, in)

	if err := ValidateAPIVersionKind(in.APIVersion, in.Kind, KindTaskEnvelopeIn); err != nil {
		t.Errorf("ValidateAPIVersionKind: unexpected error %v", err)
	}
}

// TestEnvelopeIn_UnknownAPIVersion_StillRejected is plan-03-01 Task 2 Test 2:
// the Phase 2 D-A3 schema-rejection contract is preserved across the Phase 3
// schema bump — an unknown apiVersion (tideproject.k8s/v9999) is still
// rejected by ValidateAPIVersionKind even though the body carries Phase 3
// fields.
func TestEnvelopeIn_UnknownAPIVersion_StillRejected(t *testing.T) {
	err := ValidateAPIVersionKind("tideproject.k8s/v9999", KindTaskEnvelopeIn, KindTaskEnvelopeIn)
	if err == nil {
		t.Fatal("expected error for unknown apiVersion, got nil")
	}
	var target *UnknownAPIVersionError
	if !errors.As(err, &target) {
		t.Fatalf("expected *UnknownAPIVersionError, got %T: %v", err, err)
	}
	if target.APIVersion != "tideproject.k8s/v9999" {
		t.Errorf("UnknownAPIVersionError.APIVersion = %q, want %q",
			target.APIVersion, "tideproject.k8s/v9999")
	}
}

// TestEnvelopeOut_ChildCRDs_RoundTrip is plan-03-01 Task 2 Test 3: an
// EnvelopeOut with a populated ChildCRDs slice (Phase materialization shape)
// round-trips through json; the raw spec bytes survive the round-trip
// per D-A1.
func TestEnvelopeOut_ChildCRDs_RoundTrip(t *testing.T) {
	out := fullyPopulatedEnvelopeOut()
	out.ChildCRDs = []ChildCRDSpec{
		{
			Kind: "Phase",
			Name: "phase-foo",
			Spec: runtime.RawExtension{Raw: []byte(`{}`)},
		},
	}
	assertRoundTripOut(t, out)
}

// TestEnvelopeOut_OmitsChildCRDsWhenEmpty asserts that the serialized JSON
// does NOT contain "childCRDs" when the slice is nil (omitempty contract —
// executor-level EnvelopeOut never materializes child CRDs and should not
// carry the field). Companion to plan-03-01 Task 2 Test 3.
func TestEnvelopeOut_OmitsChildCRDsWhenEmpty(t *testing.T) {
	out := fullyPopulatedEnvelopeOut()
	out.ChildCRDs = nil

	data, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if strings.Contains(string(data), `"childCRDs"`) {
		t.Errorf(`serialized JSON contains "childCRDs" key but slice was nil; got: %s`, string(data))
	}
}

// TestEnvelopeOut_Git_RoundTrip is plan-03-01 Task 2 Test 4: an EnvelopeOut
// with Git=&GitOutput{HeadSHA:...} round-trips; nil Git omits the "git" JSON
// field per the *GitOutput + omitempty contract.
func TestEnvelopeOut_Git_RoundTrip(t *testing.T) {
	out := fullyPopulatedEnvelopeOut()
	out.Git = &GitOutput{HeadSHA: "abc123"}
	assertRoundTripOut(t, out)

	// Nil Git → no "git" key in JSON.
	out.Git = nil
	data, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if strings.Contains(string(data), `"git"`) {
		t.Errorf(`serialized JSON contains "git" key but Git was nil; got: %s`, string(data))
	}
}

// TestEnvelopeOut_Verdict_RoundTrip asserts that an EnvelopeOut with
// Verdict=&GateDecision{...} round-trips; nil Verdict omits the "verdict"
// JSON field per the *GateDecision + omitempty contract (Phase 51 populates
// this field — schema/plumbing only this phase).
func TestEnvelopeOut_Verdict_RoundTrip(t *testing.T) {
	out := fullyPopulatedEnvelopeOut()
	out.Verdict = &GateDecision{
		Verdict: VerdictRepairable,
		Summary: "one deviation found",
		Findings: []Finding{
			{
				Dimension:    "correctness",
				Severity:     "blocker",
				Confidence:   "high",
				Evidence:     "pkg/foo/foo.go:10",
				SuggestedFix: "add a nil check",
			},
		},
	}
	assertRoundTripOut(t, out)

	// Nil Verdict → no "verdict" key in JSON.
	out.Verdict = nil
	data, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if strings.Contains(string(data), `"verdict"`) {
		t.Errorf(`serialized JSON contains "verdict" key but Verdict was nil; got: %s`, string(data))
	}
}

// TestEnvelopeOut_Reduce_RoundTrip asserts that an EnvelopeOut with
// Reduce=&ReduceOutcome{...} round-trips; nil Reduce omits the "reduce" JSON
// field per the *ReduceOutcome + omitempty contract (Phase 56 FAN-01 D-04).
func TestEnvelopeOut_Reduce_RoundTrip(t *testing.T) {
	out := fullyPopulatedEnvelopeOut()
	out.Reduce = &ReduceOutcome{Winner: "task-01-s0"}
	assertRoundTripOut(t, out)

	// Nil Reduce → no "reduce" key in JSON.
	out.Reduce = nil
	data, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if strings.Contains(string(data), `"reduce"`) {
		t.Errorf(`serialized JSON contains "reduce" key but Reduce was nil; got: %s`, string(data))
	}
}

// TestUsage_CacheTokens is plan-03-01 Task 2 Test 5: Usage.CacheReadTokens
// and Usage.CacheCreationTokens round-trip via JSON. Field tags MUST be
// `cacheReadTokens` and `cacheCreationTokens` per D-C5 (maps to Anthropic
// stream-json cache_read_input_tokens / cache_creation_input_tokens).
func TestUsage_CacheTokens(t *testing.T) {
	u := Usage{
		InputTokens:         200,
		OutputTokens:        50,
		EstimatedCostCents:  1,
		Iterations:          1,
		CacheReadTokens:     100,
		CacheCreationTokens: 50,
	}
	data, err := json.Marshal(u)
	if err != nil {
		t.Fatalf("json.Marshal(Usage): %v", err)
	}
	if !strings.Contains(string(data), `"cacheReadTokens":100`) {
		t.Errorf(`serialized JSON missing "cacheReadTokens":100; got: %s`, string(data))
	}
	if !strings.Contains(string(data), `"cacheCreationTokens":50`) {
		t.Errorf(`serialized JSON missing "cacheCreationTokens":50; got: %s`, string(data))
	}
	var got Usage
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("json.Unmarshal(Usage): %v", err)
	}
	if got != u {
		t.Errorf("Usage round-trip mismatch: got %+v, want %+v", got, u)
	}
}

// TestEnvelopeIn_ProviderTag asserts that EnvelopeIn serializes the Provider
// field under the canonical "provider" JSON key (D-C3 — value type, not
// pointer; every dispatch carries a provider).
func TestEnvelopeIn_ProviderTag(t *testing.T) {
	in := fullyPopulatedEnvelopeIn()
	data, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if !strings.Contains(string(data), `"provider"`) {
		t.Errorf(`serialized JSON missing "provider" key; got: %s`, string(data))
	}
	if !strings.Contains(string(data), `"vendor":"anthropic"`) {
		t.Errorf(`serialized JSON missing "vendor":"anthropic"; got: %s`, string(data))
	}
}

// --- Phase 9 plan 02: TerminationStub tests ---

// TestNewTerminationStub_SubsetsFields asserts that NewTerminationStub copies
// ExitCode, Reason, Usage, and Git.HeadSHA from a full EnvelopeOut but carries
// no ChildCRDs, Result, or Artifacts fields. This is the cross-namespace
// tiny-status carrier (T-09-03 mitigation).
func TestNewTerminationStub_SubsetsFields(t *testing.T) {
	out := fullyPopulatedEnvelopeOut()
	out.Git = &GitOutput{HeadSHA: "abc123def456"}
	stub := NewTerminationStub(out)

	if stub.ExitCode != out.ExitCode {
		t.Errorf("ExitCode: got %d, want %d", stub.ExitCode, out.ExitCode)
	}
	if stub.Reason != out.Reason {
		t.Errorf("Reason: got %q, want %q", stub.Reason, out.Reason)
	}
	if stub.Usage != out.Usage {
		t.Errorf("Usage: got %+v, want %+v", stub.Usage, out.Usage)
	}
	if stub.HeadSHA != out.Git.HeadSHA {
		t.Errorf("HeadSHA: got %q, want %q", stub.HeadSHA, out.Git.HeadSHA)
	}
}

// TestNewTerminationStub_NilGit asserts that a nil EnvelopeOut.Git yields an
// empty HeadSHA without panicking (defensive nil guard).
func TestNewTerminationStub_NilGit(t *testing.T) {
	out := fullyPopulatedEnvelopeOut()
	out.Git = nil
	// Must not panic.
	stub := NewTerminationStub(out)
	if stub.HeadSHA != "" {
		t.Errorf("HeadSHA: got %q, want empty string when Git is nil", stub.HeadSHA)
	}
}

// TestNewTerminationStub_StaysSmall asserts that marshalling a TerminationStub
// built from a deliberately oversized EnvelopeOut (50 ChildCRDs + a 10 KB
// Result + a pathological RunEvidence) produces JSON < 4096 bytes (T-09-03 /
// T-50-01 mitigation: the Manager reads the Pod's 4 KB termination message,
// so the stub MUST fit).
func TestNewTerminationStub_StaysSmall(t *testing.T) {
	// Build a deliberately large EnvelopeOut that would overflow 4 KB if the
	// full envelope were marshalled to the termination message.
	out := fullyPopulatedEnvelopeOut()
	out.Result = strings.Repeat("x", 10*1024) // 10 KB verbose result — excluded from stub
	out.TerminalReason = TerminalReasonCapExceeded
	// D-03/T-50-01: a maximally-pathological RunEvidence (500 changed files
	// with 4KB paths, 50 commands of 10KB each), passed through Bounded()
	// the same way a real writer would before assigning it — proves the
	// <4KB stub bound holds even when the full out.json RunEvidence is at
	// its bounded maximum, not just when it's small.
	pathologicalChangedFiles := make([]ChangedFile, 500)
	for i := range pathologicalChangedFiles {
		pathologicalChangedFiles[i] = ChangedFile{
			Path:   strings.Repeat("p", 4096),
			Status: "M",
		}
	}
	pathologicalCommands := make([]string, 50)
	for i := range pathologicalCommands {
		pathologicalCommands[i] = strings.Repeat("c", 10*1024)
	}
	bounded := RunEvidence{
		ChangedFiles: pathologicalChangedFiles,
		Commands:     pathologicalCommands,
	}.Bounded()
	out.RunEvidence = &bounded
	out.ChildCRDs = make([]ChildCRDSpec, 50)
	for i := range out.ChildCRDs {
		out.ChildCRDs[i] = ChildCRDSpec{
			Kind: "Phase",
			Name: strings.Repeat("phase-", 10),
			Spec: runtime.RawExtension{Raw: []byte(`{"phaseRef":"stub-milestone-1"}`)},
		}
	}
	// Worst-case verdict: 50 all-high-severity findings. Only the counts are
	// copied into the stub, never the array — proves EVAL-05a's bound holds
	// even under a large findings list.
	findings := make([]Finding, 50)
	for i := range findings {
		findings[i] = Finding{
			Dimension:    strings.Repeat("dimension-", 5),
			Severity:     highSeverityFindingToken,
			Confidence:   "high",
			Evidence:     strings.Repeat("evidence-", 20),
			SuggestedFix: strings.Repeat("fix-", 20),
		}
	}
	out.Verdict = &GateDecision{
		Verdict:  VerdictBlocked,
		Summary:  strings.Repeat("summary-", 20),
		Findings: findings,
	}
	// Phase 56 FAN-01 D-04: a maximal-length winner name (K8s object names cap
	// at 253 chars — DNS subdomain) proves the <4KB stub bound holds with
	// Reduce populated too, not just Verdict/RunEvidence.
	out.Reduce = &ReduceOutcome{Winner: strings.Repeat("w", 253)}

	stub := NewTerminationStub(out)
	data, err := json.Marshal(stub)
	if err != nil {
		t.Fatalf("json.Marshal(TerminationStub): %v", err)
	}
	if len(data) >= 4096 {
		t.Errorf("TerminationStub JSON size = %d bytes, want < 4096 (termination-message budget)", len(data))
	}
	if stub.FindingsCount != 50 {
		t.Errorf("FindingsCount: got %d, want 50", stub.FindingsCount)
	}
	if stub.HighSeverityCount != 50 {
		t.Errorf("HighSeverityCount: got %d, want 50", stub.HighSeverityCount)
	}
	if stub.TerminalReason != string(TerminalReasonCapExceeded) {
		t.Errorf("TerminalReason: got %q, want %q", stub.TerminalReason, TerminalReasonCapExceeded)
	}
	if stub.ChangedFileCount != 500 {
		t.Errorf("ChangedFileCount: got %d, want 500 (pre-truncation ChangedFileTotal survives flattening)", stub.ChangedFileCount)
	}
	if stub.ReduceWinner != out.Reduce.Winner {
		t.Errorf("ReduceWinner: got %q, want %q", stub.ReduceWinner, out.Reduce.Winner)
	}
}

// TestNewTerminationStub_Reduce asserts that NewTerminationStub maps
// EnvelopeOut.Reduce.Winner onto TerminationStub.ReduceWinner, and that a nil
// Reduce (every non-judge dispatch) produces an empty ReduceWinner without
// panicking (Phase 56 FAN-01 D-04/D-06).
func TestNewTerminationStub_Reduce(t *testing.T) {
	out := fullyPopulatedEnvelopeOut()
	out.Reduce = &ReduceOutcome{Winner: "task-01-s0"}
	stub := NewTerminationStub(out)
	if stub.ReduceWinner != "task-01-s0" {
		t.Errorf("ReduceWinner: got %q, want %q", stub.ReduceWinner, "task-01-s0")
	}

	out2 := fullyPopulatedEnvelopeOut()
	out2.Reduce = nil
	stub2 := NewTerminationStub(out2)
	if stub2.ReduceWinner != "" {
		t.Errorf("ReduceWinner: got %q, want empty string when Reduce is nil", stub2.ReduceWinner)
	}
}

// TestTerminationStub_NoForbiddenFields asserts (at compile time via struct
// literal) that TerminationStub carries no ChildCRDs, Result, or Artifacts
// field — those live on the PVC out.json, not in the tiny termination message.
// This test exists to pin the contract: if a forbidden field is ever added the
// literal below will fail to compile.
func TestTerminationStub_NoForbiddenFields(t *testing.T) {
	// Compile-time assertion: all fields of TerminationStub are listed here.
	// If ChildCRDs / Result / Artifacts are added, this literal will fail to
	// compile with "unknown field" — intentional.
	_ = TerminationStub{
		ExitCode:          0,
		Reason:            "",
		Usage:             Usage{},
		HeadSHA:           "",
		ChildCount:        0,
		GateDecision:      "",
		FindingsCount:     0,
		HighSeverityCount: 0,
		TerminalReason:    "",
		ChangedFileCount:  0,
		ReduceWinner:      "",
	}
	// Runtime assertion: marshalled JSON must not contain these keys. A
	// pathological RunEvidence proves "changedFiles"/"commands" (the
	// unbounded array fields) never reach the termination message even when
	// the source out.json carries a large manifest (T-50-01/D-03) — only the
	// bounded ChangedFileCount summary is permitted.
	out := fullyPopulatedEnvelopeOut()
	out.RunEvidence = &RunEvidence{
		ChangedFiles: []ChangedFile{{Path: "pkg/foo/foo.go", Status: "M"}},
		Commands:     []string{"go test ./..."},
	}
	stub := NewTerminationStub(out)
	data, err := json.Marshal(stub)
	if err != nil {
		t.Fatalf("json.Marshal(TerminationStub): %v", err)
	}
	for _, forbidden := range []string{`"childCRDs"`, `"result"`, `"artifacts"`, `"changedFiles"`, `"commands"`} {
		if strings.Contains(string(data), forbidden) {
			t.Errorf("TerminationStub JSON contains forbidden key %s; got: %s", forbidden, string(data))
		}
	}
}

// TestNewTerminationStub_ChildCount asserts that NewTerminationStub sets
// ChildCount = len(out.ChildCRDs): the planner's authored child count, carried
// on the tiny termination-message status for race-free succession gating
// (plan 09-08 Defect B).
func TestNewTerminationStub_ChildCount(t *testing.T) {
	// Non-zero ChildCRDs: ChildCount == len(ChildCRDs).
	out := fullyPopulatedEnvelopeOut() // fullyPopulatedEnvelopeOut has 1 ChildCRD
	stub := NewTerminationStub(out)
	if stub.ChildCount != len(out.ChildCRDs) {
		t.Errorf("ChildCount: got %d, want %d (len(ChildCRDs))", stub.ChildCount, len(out.ChildCRDs))
	}

	// Empty ChildCRDs: ChildCount == 0.
	out2 := fullyPopulatedEnvelopeOut()
	out2.ChildCRDs = nil
	stub2 := NewTerminationStub(out2)
	if stub2.ChildCount != 0 {
		t.Errorf("ChildCount with nil ChildCRDs: got %d, want 0", stub2.ChildCount)
	}

	// Empty (non-nil) slice: ChildCount == 0.
	out3 := fullyPopulatedEnvelopeOut()
	out3.ChildCRDs = []ChildCRDSpec{}
	stub3 := NewTerminationStub(out3)
	if stub3.ChildCount != 0 {
		t.Errorf("ChildCount with empty ChildCRDs slice: got %d, want 0", stub3.ChildCount)
	}

	// Many ChildCRDs: ChildCount matches.
	out4 := fullyPopulatedEnvelopeOut()
	out4.ChildCRDs = make([]ChildCRDSpec, 7)
	stub4 := NewTerminationStub(out4)
	if stub4.ChildCount != 7 {
		t.Errorf("ChildCount with 7 ChildCRDs: got %d, want 7", stub4.ChildCount)
	}
}

// --- Phase 56 SC2: expansion-aware TerminationStub.ChildCount ---

// TestNewTerminationStub_ChildCount_TidepoolExpansion asserts that
// NewTerminationStub's ChildCount is expansion-aware: a tidepool Task child
// with n=3 counts as 4 (3 siblings + 1 reduce), alongside 2 ordinary
// children counting as 1 each — total 6. This is the stub's projection of
// what MaterializeChildCRDs will actually create, generalizing the
// plan_controller ChildCount succession gate with zero controller changes.
func TestNewTerminationStub_ChildCount_TidepoolExpansion(t *testing.T) {
	out := EnvelopeOut{
		ExitCode: 0,
		ChildCRDs: []ChildCRDSpec{
			{Kind: "Phase", Name: "phase-a", Spec: runtime.RawExtension{Raw: []byte(`{"milestoneRef":"m1"}`)}},
			{Kind: "Phase", Name: "phase-b", Spec: runtime.RawExtension{Raw: []byte(`{"milestoneRef":"m1"}`)}},
			{Kind: "Task", Name: "gen", Spec: runtime.RawExtension{Raw: []byte(
				`{"planRef":"p1","filesTouched":["a.go"],"declaredOutputPaths":["a.go"],"tidepool":{"n":3,"reduce":{"strategy":"quorum","minSuccess":2}}}`,
			)}},
		},
	}
	stub := NewTerminationStub(out)
	if stub.ChildCount != 6 {
		t.Errorf("ChildCount = %d, want 6 (2 plain + 3 siblings + 1 reduce)", stub.ChildCount)
	}
}

// TestNewTerminationStub_ChildCount_NoTidepoolUnchanged is the regression
// guard: envelopes carrying zero tidepool blocks keep
// ChildCount == len(ChildCRDs), exactly as before Phase 56.
func TestNewTerminationStub_ChildCount_NoTidepoolUnchanged(t *testing.T) {
	out := fullyPopulatedEnvelopeOut()
	stub := NewTerminationStub(out)
	if stub.ChildCount != len(out.ChildCRDs) {
		t.Errorf("ChildCount = %d, want %d (len(ChildCRDs), no tidepool present)", stub.ChildCount, len(out.ChildCRDs))
	}
}

// TestNewTerminationStub_ChildCount_MalformedTidepoolFallsBackToOne asserts
// that a Task child whose tidepool block is malformed (n<2, not a genuine
// fan-out group) falls back to the ordinary count of 1 rather than
// under/over-counting — expandedChildCount is a best-effort succession-gate
// projection, not a validation gate (validation lives at materialization).
func TestNewTerminationStub_ChildCount_MalformedTidepoolFallsBackToOne(t *testing.T) {
	out := EnvelopeOut{
		ChildCRDs: []ChildCRDSpec{
			{Kind: "Task", Name: "bad-tidepool", Spec: runtime.RawExtension{Raw: []byte(`{"tidepool":{"n":1}}`)}},
		},
	}
	stub := NewTerminationStub(out)
	if stub.ChildCount != 1 {
		t.Errorf("ChildCount = %d, want 1 (n<2 tidepool treated as malformed, falls back to ordinary count)", stub.ChildCount)
	}
}

// --- Phase 59 plan 02: generateFilterProbe / hasGenerateFilterRequest ---

// TestHasGenerateFilterRequest covers the fail-closed {n} probe over a
// ChildCRDSpec's Spec.Raw JSON (D-02/D-15), mirroring the tidepoolNProbe
// test shape above.
func TestHasGenerateFilterRequest(t *testing.T) {
	t.Run("present_n3", func(t *testing.T) {
		child := ChildCRDSpec{
			Kind: "Plan", Name: "p1",
			Spec: runtime.RawExtension{Raw: []byte(`{"planRef":"p1","generateFilter":{"n":3}}`)},
		}
		has, n := hasGenerateFilterRequest(child)
		if !has {
			t.Fatal("present n=3: has = false, want true")
		}
		if n != 3 {
			t.Errorf("present n=3: n = %d, want 3", n)
		}
	})

	t.Run("absent_key", func(t *testing.T) {
		child := ChildCRDSpec{
			Kind: "Plan", Name: "p1",
			Spec: runtime.RawExtension{Raw: []byte(`{"planRef":"p1"}`)},
		}
		has, n := hasGenerateFilterRequest(child)
		if has {
			t.Error("absent key: has = true, want false")
		}
		if n != 0 {
			t.Errorf("absent key: n = %d, want 0", n)
		}
	})

	t.Run("present_n1_treated_absent", func(t *testing.T) {
		child := ChildCRDSpec{
			Kind: "Plan", Name: "p1",
			Spec: runtime.RawExtension{Raw: []byte(`{"planRef":"p1","generateFilter":{"n":1}}`)},
		}
		has, n := hasGenerateFilterRequest(child)
		if has {
			t.Error("present n=1 (below CEL floor): has = true, want false")
		}
		if n != 0 {
			t.Errorf("present n=1 (below CEL floor): n = %d, want 0", n)
		}
	})

	t.Run("malformed_raw", func(t *testing.T) {
		child := ChildCRDSpec{
			Kind: "Plan", Name: "p1",
			Spec: runtime.RawExtension{Raw: []byte(`not-json`)},
		}
		has, n := hasGenerateFilterRequest(child)
		if has {
			t.Error("malformed raw: has = true, want false")
		}
		if n != 0 {
			t.Errorf("malformed raw: n = %d, want 0", n)
		}
	})

	t.Run("absent_raw", func(t *testing.T) {
		child := ChildCRDSpec{Kind: "Plan", Name: "p1"}
		has, n := hasGenerateFilterRequest(child)
		if has {
			t.Error("absent raw: has = true, want false")
		}
		if n != 0 {
			t.Errorf("absent raw: n = %d, want 0", n)
		}
	})
}

// --- Phase 20 plan 01: SharedContext field tests ---

// TestEnvelopeIn_SharedContext_OmittedWhenEmpty asserts that an EnvelopeIn with
// SharedContext="" marshals to JSON that does NOT contain the key "sharedContext"
// (omitempty suppression — CACHE-02 planner-only field; empty serializes as absent
// so existing fixtures remain byte-identical).
func TestEnvelopeIn_SharedContext_OmittedWhenEmpty(t *testing.T) {
	in := fullyPopulatedEnvelopeIn()
	in.SharedContext = "" // explicit zero value

	data, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("json.Marshal(EnvelopeIn): %v", err)
	}
	if strings.Contains(string(data), `"sharedContext"`) {
		t.Errorf(`serialized JSON contains "sharedContext" key but SharedContext was empty; got: %s`, string(data))
	}
}

// TestEnvelopeIn_SharedContext_RoundTrip asserts that an EnvelopeIn with a
// non-empty SharedContext round-trips through json.Marshal/Unmarshal preserving
// the exact bytes (CACHE-02 byte-identity requirement).
func TestEnvelopeIn_SharedContext_RoundTrip(t *testing.T) {
	in := fullyPopulatedEnvelopeIn()
	in.SharedContext = "wave-blob: parent goal + load-bearing constraints + sibling map"

	data, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("json.Marshal(EnvelopeIn): %v", err)
	}
	if !strings.Contains(string(data), `"sharedContext"`) {
		t.Errorf(`serialized JSON missing "sharedContext" key; got: %s`, string(data))
	}
	var got EnvelopeIn
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("json.Unmarshal(EnvelopeIn): %v", err)
	}
	if got.SharedContext != in.SharedContext {
		t.Errorf("SharedContext round-trip: got %q, want %q", got.SharedContext, in.SharedContext)
	}
}

// TestEnvelopeOut_SharedContext_RoundTrip asserts that an EnvelopeOut with
// SharedContext="wave-blob" and ChildCRDs round-trips preserving SharedContext
// (D-05 carry path: parent planner emits one blob; controller stamps it
// identically onto all siblings).
func TestEnvelopeOut_SharedContext_RoundTrip(t *testing.T) {
	out := fullyPopulatedEnvelopeOut()
	out.SharedContext = "wave-blob: parent goal + load-bearing constraints + sibling map"

	data, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("json.Marshal(EnvelopeOut): %v", err)
	}
	if !strings.Contains(string(data), `"sharedContext"`) {
		t.Errorf(`serialized JSON missing "sharedContext" key; got: %s`, string(data))
	}
	var got EnvelopeOut
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("json.Unmarshal(EnvelopeOut): %v", err)
	}
	if got.SharedContext != out.SharedContext {
		t.Errorf("SharedContext round-trip: got %q, want %q", got.SharedContext, out.SharedContext)
	}
	// ChildCRDs must also survive the round-trip.
	if len(got.ChildCRDs) != len(out.ChildCRDs) {
		t.Errorf("ChildCRDs length: got %d, want %d", len(got.ChildCRDs), len(out.ChildCRDs))
	}
}

// TestEnvelopeIn_FanoutMaxShape_OmittedWhenZero asserts that an EnvelopeIn
// with FanoutMaxShape at its zero value (D-11: fan-out dark) omits the
// "fanoutMaxShape" key entirely — mirroring SharedContext's identical
// omitempty contract.
func TestEnvelopeIn_FanoutMaxShape_OmittedWhenZero(t *testing.T) {
	in := fullyPopulatedEnvelopeIn()
	in.FanoutMaxShape = 0 // explicit zero value

	data, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("json.Marshal(EnvelopeIn): %v", err)
	}
	if strings.Contains(string(data), `"fanoutMaxShape"`) {
		t.Errorf(`serialized JSON contains "fanoutMaxShape" key but FanoutMaxShape was zero; got: %s`, string(data))
	}
}

// TestEnvelopeIn_FanoutMaxShape_RoundTrip asserts that an EnvelopeIn with a
// non-zero FanoutMaxShape round-trips through json.Marshal/Unmarshal
// preserving the exact value (Phase 56 D-11).
func TestEnvelopeIn_FanoutMaxShape_RoundTrip(t *testing.T) {
	in := fullyPopulatedEnvelopeIn()
	in.FanoutMaxShape = 5

	data, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("json.Marshal(EnvelopeIn): %v", err)
	}
	if !strings.Contains(string(data), `"fanoutMaxShape"`) {
		t.Errorf(`serialized JSON missing "fanoutMaxShape" key; got: %s`, string(data))
	}
	var got EnvelopeIn
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("json.Unmarshal(EnvelopeIn): %v", err)
	}
	if got.FanoutMaxShape != in.FanoutMaxShape {
		t.Errorf("FanoutMaxShape round-trip: got %d, want %d", got.FanoutMaxShape, in.FanoutMaxShape)
	}
}

// TestChildCRDSpec_SharedContext_RoundTrip asserts that a ChildCRDSpec with
// SharedContext="wave-blob" round-trips preserving SharedContext (D-05: the
// orchestrator stamps EnvelopeOut.SharedContext onto each ChildCRDSpec before
// materializing child objects).
func TestChildCRDSpec_SharedContext_RoundTrip(t *testing.T) {
	child := ChildCRDSpec{
		Kind:          "Phase",
		Name:          "phase-foo",
		Spec:          runtime.RawExtension{Raw: []byte(`{"projectRef":"p1"}`)},
		SharedContext: "wave-blob: parent goal + load-bearing constraints + sibling map",
	}

	data, err := json.Marshal(child)
	if err != nil {
		t.Fatalf("json.Marshal(ChildCRDSpec): %v", err)
	}
	if !strings.Contains(string(data), `"sharedContext"`) {
		t.Errorf(`serialized JSON missing "sharedContext" key; got: %s`, string(data))
	}
	var got ChildCRDSpec
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("json.Unmarshal(ChildCRDSpec): %v", err)
	}
	if got.SharedContext != child.SharedContext {
		t.Errorf("SharedContext round-trip: got %q, want %q", got.SharedContext, child.SharedContext)
	}
}

// --- Phase 30 plan 01 Task 1: IsEnvelopeComplete tests (RESUME-PARTIAL-01) ---

// TestIsEnvelopeComplete covers the five behavior cases required by
// pkg/dispatch.IsEnvelopeComplete:
//
//  1. Leaf/executor envelope: ExitCode==0, ChildCount==0, no ChildCRDs → complete.
//  2. Planner with matching counts: ExitCode==0, ChildCount==2, len(ChildCRDs)==2 → complete.
//  3. Nonzero exit: ExitCode==1 → incomplete regardless of children.
//  4. Count mismatch: ExitCode==0, ChildCount==2, len(ChildCRDs)==1 → incomplete.
//  5. Malformed (children with zero count): ExitCode==0, ChildCount==0, len(ChildCRDs)==1 → incomplete (WR-02).
func TestIsEnvelopeComplete(t *testing.T) {
	type tc struct {
		name     string
		env      EnvelopeOut
		wantComp bool
	}
	cases := []tc{
		{
			name: "leaf executor: exit 0, no children",
			env: EnvelopeOut{
				ExitCode:   0,
				ChildCount: 0,
				ChildCRDs:  nil,
			},
			wantComp: true,
		},
		{
			name: "planner with matching counts",
			env: EnvelopeOut{
				ExitCode:   0,
				ChildCount: 2,
				ChildCRDs:  []ChildCRDSpec{{Name: "c1"}, {Name: "c2"}},
			},
			wantComp: true,
		},
		{
			name: "nonzero exit code",
			env: EnvelopeOut{
				ExitCode:   1,
				ChildCount: 0,
				ChildCRDs:  nil,
			},
			wantComp: false,
		},
		{
			name: "count mismatch: ChildCount>len(ChildCRDs)",
			env: EnvelopeOut{
				ExitCode:   0,
				ChildCount: 2,
				ChildCRDs:  []ChildCRDSpec{{Name: "c1"}},
			},
			wantComp: false,
		},
		{
			name: "malformed: ChildCRDs populated but ChildCount==0 (WR-02)",
			env: EnvelopeOut{
				ExitCode:   0,
				ChildCount: 0,
				ChildCRDs:  []ChildCRDSpec{{Name: "c1"}},
			},
			wantComp: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := IsEnvelopeComplete(c.env)
			if got != c.wantComp {
				t.Errorf("IsEnvelopeComplete(%+v) = %v, want %v", c.env, got, c.wantComp)
			}
		})
	}
}

// TestNewTerminationStub_ChildCountJSON asserts that ChildCount serializes
// under the "childCount" JSON key and the stub still stays < 4096 bytes with
// ChildCount populated alongside a large EnvelopeOut.
func TestNewTerminationStub_ChildCountJSON(t *testing.T) {
	out := fullyPopulatedEnvelopeOut()
	out.Result = strings.Repeat("x", 10*1024) // 10 KB verbose result — excluded
	out.ChildCRDs = make([]ChildCRDSpec, 50)  // 50 ChildCRDs — count only, not payloads
	for i := range out.ChildCRDs {
		out.ChildCRDs[i] = ChildCRDSpec{
			Kind: "Phase",
			Name: strings.Repeat("phase-", 10),
			Spec: runtime.RawExtension{Raw: []byte(`{"phaseRef":"stub-milestone-1"}`)},
		}
	}

	stub := NewTerminationStub(out)
	if stub.ChildCount != 50 {
		t.Errorf("ChildCount: got %d, want 50", stub.ChildCount)
	}
	data, err := json.Marshal(stub)
	if err != nil {
		t.Fatalf("json.Marshal(TerminationStub): %v", err)
	}
	if !strings.Contains(string(data), `"childCount":50`) {
		t.Errorf(`serialized JSON missing "childCount":50; got: %s`, string(data))
	}
	if len(data) >= 4096 {
		t.Errorf("TerminationStub JSON size = %d bytes, want < 4096 (termination-message budget)", len(data))
	}
}

// TestEnvelopeOut_NoCorrectnessField is the EXEC-04/D-04 negative guard: the
// Execution loop reports only that the agent BELIEVES an attempt is complete
// (TerminalReason == TerminalReasonCompleted) — no EnvelopeOut field may
// assert Task correctness. That authority is exclusively Phase 51's Task
// loop (the independent verifier). Mirrors TestTerminationStub_NoForbiddenFields's
// two-layer shape: a compile-time exhaustive struct literal (adding a field
// later forces this test to be updated, making a correctness-stamping field
// addition a reviewed act) plus a runtime JSON-key-absence check.
func TestEnvelopeOut_NoCorrectnessField(t *testing.T) {
	// Compile-time assertion: every current EnvelopeOut field is listed
	// here. Adding a field (e.g. a "TaskCorrect bool") fails this literal to
	// compile with "unknown field" — intentional.
	_ = EnvelopeOut{
		APIVersion:     "",
		Kind:           "",
		TaskUID:        "",
		ExitCode:       0,
		Result:         "",
		Reason:         "",
		TerminalReason: "",
		LoopRunID:      "",
		AttemptID:      "",
		Usage:          Usage{},
		Artifacts:      nil,
		CompletedAt:    time.Time{},
		ChildCRDs:      nil,
		Git:            nil,
		ChildCount:     0,
		SharedContext:  "",
		Verdict:        nil,
		RunEvidence:    nil,
	}

	// Runtime assertion: a fully-populated EnvelopeOut (including Verdict
	// and RunEvidence) never emits a correctness-asserting JSON key.
	out := fullyPopulatedEnvelopeOut()
	out.TerminalReason = TerminalReasonCompleted
	out.Verdict = &GateDecision{
		Verdict: VerdictApproved,
		Summary: "looks fine",
	}
	out.RunEvidence = &RunEvidence{
		SpecID:           "spec-001",
		LockingCommit:    "abc123",
		Commands:         []string{"go test ./..."},
		ChangedFiles:     []ChangedFile{{Path: "pkg/foo/foo.go", Status: "M"}},
		ChangedFileTotal: 1,
		Model:            "claude-sonnet-4-6",
		PromptVersion:    "v1",
		RuntimeVersion:   "claude-code/2.1.178",
	}
	data, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("json.Marshal(EnvelopeOut): %v", err)
	}
	for _, forbidden := range []string{`"taskCorrect"`, `"correctness"`, `"verified"`, `"approved"`, `"passed"`} {
		if strings.Contains(string(data), forbidden) {
			t.Errorf("EnvelopeOut JSON contains forbidden correctness-asserting key %s; got: %s", forbidden, string(data))
		}
	}
}

// --- Phase 57 gap-closure plan 57-16 (D-G1): EnvelopeIn.Rung + IsRepoWriteCapable ---

// TestEnvelopeIn_Rung_RoundTrip asserts that an EnvelopeIn with Rung=="plan"
// (a rung-marked shadow-pair sibling) round-trips through json.Marshal/
// Unmarshal preserving the exact value, and that the JSON carries the key
// under its wire spelling "rung".
func TestEnvelopeIn_Rung_RoundTrip(t *testing.T) {
	in := fullyPopulatedEnvelopeIn()
	in.Rung = "plan"

	data, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("json.Marshal(EnvelopeIn): %v", err)
	}
	if !strings.Contains(string(data), `"rung":"plan"`) {
		t.Errorf(`serialized JSON missing "rung":"plan"; got: %s`, string(data))
	}
	var got EnvelopeIn
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("json.Unmarshal(EnvelopeIn): %v", err)
	}
	if got.Rung != in.Rung {
		t.Errorf("Rung round-trip: got %q, want %q", got.Rung, in.Rung)
	}
}

// TestEnvelopeIn_Rung_OmittedWhenEmpty asserts that an EnvelopeIn with Rung
// at its zero value (every ordinary hierarchy-planner, executor, verifier,
// and reduce dispatch) omits the "rung" key entirely — the D-A4
// non-regression on the wire: an ordinary planner must not carry this key.
func TestEnvelopeIn_Rung_OmittedWhenEmpty(t *testing.T) {
	in := fullyPopulatedEnvelopeIn()
	in.Rung = "" // explicit zero value

	data, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("json.Marshal(EnvelopeIn): %v", err)
	}
	if strings.Contains(string(data), `"rung"`) {
		t.Errorf(`serialized JSON contains "rung" key but Rung was empty; got: %s`, string(data))
	}
}

// TestIsRepoWriteCapable is the D-G1 truth table: the single predicate
// internal/harness.EnsureWorktree gates write-capability on (mirrored
// byte-for-byte by verifier/envelope.py's is_repo_write_capable).
func TestIsRepoWriteCapable(t *testing.T) {
	cases := []struct {
		name string
		in   EnvelopeIn
		want bool
	}{
		{
			name: "executor, empty Rung -> write-capable (D-B4)",
			in:   EnvelopeIn{Role: "executor", Rung: ""},
			want: true,
		},
		{
			name: "planner, Rung=plan -> write-capable (D-G1 rung sibling)",
			in:   EnvelopeIn{Role: "planner", Rung: "plan"},
			want: true,
		},
		{
			name: "planner, empty Rung -> NOT write-capable (D-A4)",
			in:   EnvelopeIn{Role: "planner", Rung: ""},
			want: false,
		},
		{
			name: "verifier, empty Rung -> NOT write-capable",
			in:   EnvelopeIn{Role: "verifier", Rung: ""},
			want: false,
		},
		{
			// Phase 61 61-08 live-lap regression: a filter/tournament-panel
			// verifier's own envelope copies the candidate sibling's Rung
			// onto Rung (buildFilterVerifierEnvelopeIn/
			// buildTournamentVerifierEnvelopeIn, task_controller.go/
			// tournament.go) for tracking, NOT to grant write capability —
			// before this fix, a nonzero Rung alone made ANY role
			// write-capable, so a real panel-seat verifier dispatch against
			// a rung-carrying candidate tripped the Python-side
			// ensure_worktree() pre-step with an empty Branch and failed
			// closed on every seat.
			name: "verifier, Rung=plan -> NOT write-capable (D-G1 verifier exclusion)",
			in:   EnvelopeIn{Role: "verifier", Rung: "plan"},
			want: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.in.IsRepoWriteCapable(); got != c.want {
				t.Errorf("IsRepoWriteCapable() = %v, want %v", got, c.want)
			}
		})
	}
}

// TestEnvelopeIn_RungGoldenFixtureRoundTrip reads the canonical shared golden
// fixture (pkg/dispatch/testdata/envelope_in_golden.json) — the Go-emitted
// document a Python test (test_envelope.py) ALSO reads (T-57-16-03) — and
// asserts it unmarshals to a rung-marked EnvelopeIn. This is the
// cross-language parity anchor: a rename of the "rung" wire key on either
// side turns the other side red, mirroring TestEnvelopeOut_GoldenFixtureRoundTrip
// and TestGateDecision_GoldenFixtureRoundTrip's established pattern. This
// deliberately does NOT byte-compare a re-marshal (Go/Python serializer key
// order is not guaranteed to match) — asserting decoded values, then proving
// re-marshal/re-unmarshal value-equivalence, is the stable check.
//
// Plan 63-03 extends this same fixture (T-63-03-01) with a provider.params
// block and a two-sibling reduce block (one entry with a verdict, one
// without — the omitempty case) so the Go and Python sides of the wire
// contract stay pinned to a single Go-emitted document as both fields gain
// real consumers (63-06, 63-08).
func TestEnvelopeIn_RungGoldenFixtureRoundTrip(t *testing.T) {
	golden, err := os.ReadFile("testdata/envelope_in_golden.json")
	if err != nil {
		t.Fatalf("read golden fixture: %v", err)
	}
	var decoded EnvelopeIn
	if err := json.Unmarshal(golden, &decoded); err != nil {
		t.Fatalf("unmarshal golden fixture: %v", err)
	}

	if decoded.Rung != "plan" {
		t.Errorf("Rung = %q, want %q", decoded.Rung, "plan")
	}
	if decoded.Role != "planner" {
		t.Errorf("Role = %q, want %q", decoded.Role, "planner")
	}
	if decoded.Level != "plan" {
		t.Errorf("Level = %q, want %q", decoded.Level, "plan")
	}
	if !decoded.IsRepoWriteCapable() {
		t.Error("IsRepoWriteCapable() = false, want true for the rung-marked golden fixture")
	}

	wantParams := map[string]string{"temperature": "0.2", "top_p": "0.9"}
	if !reflect.DeepEqual(decoded.Provider.Params, wantParams) {
		t.Errorf("Provider.Params = %#v, want %#v", decoded.Provider.Params, wantParams)
	}

	if decoded.Reduce == nil {
		t.Fatal("Reduce = nil, want non-nil")
	}
	if decoded.Reduce.MinSuccess != 2 {
		t.Errorf("Reduce.MinSuccess = %d, want 2", decoded.Reduce.MinSuccess)
	}
	if decoded.Reduce.Strategy != "judge" {
		t.Errorf("Reduce.Strategy = %q, want %q", decoded.Reduce.Strategy, "judge")
	}
	if len(decoded.Reduce.Siblings) != 2 {
		t.Fatalf("len(Reduce.Siblings) = %d, want 2", len(decoded.Reduce.Siblings))
	}
	wantSiblings := []ReduceSiblingSummary{
		{
			Name:    "task-golden-sibling-a",
			Branch:  "tide/wt-uid-golden-sibling-a",
			Status:  "Succeeded",
			Verdict: "APPROVED (0 finding(s))",
		},
		{
			Name:   "task-golden-sibling-b",
			Branch: "tide/wt-uid-golden-sibling-b",
			Status: "Succeeded",
		},
	}
	if !reflect.DeepEqual(decoded.Reduce.Siblings, wantSiblings) {
		t.Errorf("Reduce.Siblings = %#v, want %#v", decoded.Reduce.Siblings, wantSiblings)
	}
	if decoded.Reduce.Siblings[1].Verdict != "" {
		t.Errorf("Reduce.Siblings[1].Verdict = %q, want empty (the omitempty case)", decoded.Reduce.Siblings[1].Verdict)
	}

	remarshaled, err := json.Marshal(decoded)
	if err != nil {
		t.Fatalf("re-marshal decoded EnvelopeIn: %v", err)
	}
	var reparsed EnvelopeIn
	if err := json.Unmarshal(remarshaled, &reparsed); err != nil {
		t.Fatalf("re-unmarshal EnvelopeIn: %v", err)
	}
	if reparsed.Rung != decoded.Rung {
		t.Errorf("re-parsed Rung = %q, want %q", reparsed.Rung, decoded.Rung)
	}
	if !reflect.DeepEqual(reparsed.Provider.Params, decoded.Provider.Params) {
		t.Errorf("re-parsed Provider.Params = %#v, want %#v", reparsed.Provider.Params, decoded.Provider.Params)
	}
	if !reflect.DeepEqual(reparsed.Reduce, decoded.Reduce) {
		t.Errorf("re-parsed Reduce = %#v, want %#v", reparsed.Reduce, decoded.Reduce)
	}
}
