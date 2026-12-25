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
	"encoding/json"
	"os"
	"testing"
)

const billingHaltGolden = "testdata/billing_halt_golden.json"

type billingHaltCase struct {
	Name     string `json:"name"`
	ExitCode int    `json:"exitCode"`
	Reason   string `json:"reason"`
	Billing  bool   `json:"billing"`
	Provider bool   `json:"provider"`
}

type billingHaltFixture struct {
	Header         string            `json:"header"`
	HeaderValue    string            `json:"headerValue"`
	ReasonPrefix   string            `json:"reasonPrefix"`
	ProviderPrefix string            `json:"providerPrefix"`
	Cases          []billingHaltCase `json:"cases"`
}

// The worker reads this golden to emit the same header check and reason
// prefixes the controller classifies. Regenerate with
// TIDE_UPDATE_BILLING_HALT_GOLDEN=1.
func TestBillingHaltGolden(t *testing.T) {
	want := billingHaltFixture{Header: BillingHaltHeader, HeaderValue: "true", ReasonPrefix: BillingHaltReasonPrefix, ProviderPrefix: ProviderFailureReasonPrefix, Cases: []billingHaltCase{
		{Name: "marked failure", ExitCode: 1, Reason: BillingHaltReasonPrefix + " agent-error: Error code: 400", Billing: true, Provider: true},
		{Name: "provider text without the marker", ExitCode: 1, Reason: "agent-error: Your credit balance is too low", Billing: false},
		{Name: "marker after other text", ExitCode: 1, Reason: "agent-error: " + BillingHaltReasonPrefix, Billing: false},
		{Name: "marked success", ExitCode: 0, Reason: BillingHaltReasonPrefix + " stale", Billing: false},
		{Name: "provider failure", ExitCode: 1, Reason: ProviderFailureReasonPrefix + " agent-error: Error code: 503", Provider: true},
		{Name: "provider text after other text", ExitCode: 1, Reason: "agent-error: " + ProviderFailureReasonPrefix},
		{Name: "provider marker on success", ExitCode: 0, Reason: ProviderFailureReasonPrefix + " stale"},
	}}
	raw, err := json.MarshalIndent(want, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, '\n')
	if os.Getenv("TIDE_UPDATE_BILLING_HALT_GOLDEN") == "1" {
		if err := os.WriteFile(billingHaltGolden, raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	stored, err := os.ReadFile(billingHaltGolden)
	if err != nil {
		t.Fatal(err)
	}
	if string(stored) != string(raw) {
		t.Fatalf("%s is stale; regenerate with TIDE_UPDATE_BILLING_HALT_GOLDEN=1", billingHaltGolden)
	}
	for _, c := range want.Cases {
		out := EnvelopeOut{ExitCode: c.ExitCode, Reason: c.Reason}
		if got := IsBillingExhaustion(out); got != c.Billing {
			t.Errorf("%s: IsBillingExhaustion = %v, want %v", c.Name, got, c.Billing)
		}
		if got := IsProviderFailure(out); got != c.Provider {
			t.Errorf("%s: IsProviderFailure = %v, want %v", c.Name, got, c.Provider)
		}
	}
}
