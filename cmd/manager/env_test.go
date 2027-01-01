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

package main

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/jsquirrelz/tide/pkg/dispatch"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

func TestStagePlannerDeadlines(t *testing.T) {
	profiles := map[string]dispatch.InferenceEndpoint{"planning": {}, "execution": {}}
	none, err := stagePlannerDeadlines("", profiles)
	if err != nil || len(none) != 0 {
		t.Fatal("absent settings must keep defaults")
	}
	got, err := stagePlannerDeadlines(`{"planning":2700}`, profiles)
	if err != nil || got["planning"] != 2700 || len(got) != 1 {
		t.Fatal("expected a 45-minute override for one endpoint")
	}
	for _, bad := range []string{`null`, `[]`, `{"missing":2700}`, `{"execution":0}`, `{"execution":null}`,
		`{"execution":86401}`, `{"execution":3.5}`, `{"execution":"2700"}`, `{"execution":5,"execution":6}`, `{} {}`} {
		if _, err := stagePlannerDeadlines(bad, profiles); err == nil {
			t.Errorf("accepted invalid planner deadline %s", bad)
		}
	}
}

// Two unrelated installations: other services, protocols, models and budgets.
func TestUnrelatedConfigurationsStart(t *testing.T) {
	raw, err := os.ReadFile("../../pkg/dispatch/testdata/inference_configurations.json")
	if err != nil {
		t.Fatal(err)
	}
	var configurations map[string]struct {
		Endpoints      json.RawMessage
		PlannerSeconds json.RawMessage
	}
	if err := json.Unmarshal(raw, &configurations); err != nil || len(configurations) != 2 {
		t.Fatal("expected two configurations", err)
	}
	for name, own := range configurations {
		profiles, err := dispatch.ParseInferenceEndpoints(string(own.Endpoints))
		if err != nil {
			t.Fatal(name, err)
		}
		for other, c := range configurations {
			limits, err := stagePlannerDeadlines(string(c.PlannerSeconds), profiles)
			if (err == nil) != (other == name) || err == nil && len(limits) != 1 {
				t.Errorf("deadlines of %s with the endpoints of %s: %v", other, name, err)
			}
		}
	}
}

// TestEnvOrDefault_StringEnvSet verifies the env-set path returns the env value verbatim.
// Phase 3 plan 03-09 D-C4 — TIDE_PUSH_IMAGE / CLAUDE_SUBAGENT_IMAGE / TIDE_DEFAULT_MODEL_*
// flow through this helper.
func TestEnvOrDefault_StringEnvSet(t *testing.T) {
	t.Setenv("TIDE_PUSH_IMAGE", "ghcr.io/test/push:test")
	got := envOrDefault("TIDE_PUSH_IMAGE", "fallback-image")
	if got != "ghcr.io/test/push:test" {
		t.Fatalf("envOrDefault: got %q, want %q", got, "ghcr.io/test/push:test")
	}
}

// TestEnvOrDefault_StringEnvUnset verifies the env-unset path returns the default.
func TestEnvOrDefault_StringEnvUnset(t *testing.T) {
	// Setenv-then-Unsetenv keeps test isolation explicit.
	t.Setenv("TIDE_PUSH_IMAGE", "")
	got := envOrDefault("TIDE_PUSH_IMAGE", "fallback-image")
	if got != "fallback-image" {
		t.Fatalf("envOrDefault: got %q, want %q", got, "fallback-image")
	}
}

// TestAtoiOrDefault_Valid verifies an integer-parseable env value is parsed.
func TestAtoiOrDefault_Valid(t *testing.T) {
	t.Setenv("TIDE_LEADER_LEASE_SECONDS", "30")
	got := atoiOrDefault("TIDE_LEADER_LEASE_SECONDS", 15)
	if got != 30 {
		t.Fatalf("atoiOrDefault: got %d, want 30", got)
	}
}

// TestAtoiOrDefault_Empty verifies an unset env returns the default.
func TestAtoiOrDefault_Empty(t *testing.T) {
	t.Setenv("TIDE_LEADER_LEASE_SECONDS", "")
	got := atoiOrDefault("TIDE_LEADER_LEASE_SECONDS", 15)
	if got != 15 {
		t.Fatalf("atoiOrDefault: got %d, want 15", got)
	}
}

// TestAtoiOrDefault_Garbage verifies a non-integer env value falls back to default.
func TestAtoiOrDefault_Garbage(t *testing.T) {
	t.Setenv("TIDE_LEADER_LEASE_SECONDS", "not-a-number")
	got := atoiOrDefault("TIDE_LEADER_LEASE_SECONDS", 15)
	if got != 15 {
		t.Fatalf("atoiOrDefault: got %d, want 15 (garbage env falls back)", got)
	}
}

func TestResolvePerLevelModels(t *testing.T) {
	t.Setenv("TIDE_DEFAULT_MODEL_TASK", "")
	if got := resolvePerLevelModels(); len(got) != 1 || got["task"] != "claude-haiku-4-5" {
		t.Errorf("resolvePerLevelModels() = %v, want only task=claude-haiku-4-5", got)
	}
	t.Setenv("TIDE_DEFAULT_MODEL_TASK", "override-haiku")
	if got := resolvePerLevelModels()["task"]; got != "override-haiku" {
		t.Errorf("resolvePerLevelModels[task]: got %q, want override-haiku", got)
	}
}

func TestResolvePerLevelVendors(t *testing.T) {
	t.Setenv("TIDE_DEFAULT_VENDOR_TASK", "")
	if got := resolvePerLevelVendors(); len(got) != 1 || got["task"] != "anthropic" {
		t.Errorf("resolvePerLevelVendors() = %v, want only task=anthropic", got)
	}
	t.Setenv("TIDE_DEFAULT_VENDOR_TASK", "openai")
	if got := resolvePerLevelVendors()["task"]; got != "openai" {
		t.Errorf("resolvePerLevelVendors[task]: got %q, want openai", got)
	}
}

// TestResolveLeaderElectionTiming verifies the leader-election durations are
// composed from env vars with controller-runtime-compatible defaults (D-D1).
// Plan 03-09 commit-time defaults: lease=15s renew=10s retry=2s.
func TestResolveLeaderElectionTiming_Defaults(t *testing.T) {
	t.Setenv("TIDE_LEADER_LEASE_SECONDS", "")
	t.Setenv("TIDE_LEADER_RENEW_SECONDS", "")
	t.Setenv("TIDE_LEADER_RETRY_SECONDS", "")
	lease, renew, retry := resolveLeaderElectionTiming()
	if lease != 15*time.Second {
		t.Errorf("lease: got %v, want 15s", lease)
	}
	if renew != 10*time.Second {
		t.Errorf("renew: got %v, want 10s", renew)
	}
	if retry != 2*time.Second {
		t.Errorf("retry: got %v, want 2s", retry)
	}
}

// TestResolveLeaderElectionTiming_EnvOverride verifies overrides land.
func TestResolveLeaderElectionTiming_EnvOverride(t *testing.T) {
	t.Setenv("TIDE_LEADER_LEASE_SECONDS", "60")
	t.Setenv("TIDE_LEADER_RENEW_SECONDS", "45")
	t.Setenv("TIDE_LEADER_RETRY_SECONDS", "5")
	lease, renew, retry := resolveLeaderElectionTiming()
	if lease != 60*time.Second {
		t.Errorf("lease: got %v, want 60s", lease)
	}
	if renew != 45*time.Second {
		t.Errorf("renew: got %v, want 45s", renew)
	}
	if retry != 5*time.Second {
		t.Errorf("retry: got %v, want 5s", retry)
	}
}

// TestTideHelmProviderDefaults_AgentIdentitySet verifies the chart-tier agent
// identity env vars (TIDE_AGENT_NAME/TIDE_AGENT_EMAIL) round-trip into
// ProviderDefaults (SIGN-01 / D-03 middle tier).
func TestTideHelmProviderDefaults_AgentIdentitySet(t *testing.T) {
	t.Setenv(pkggit.EnvAgentName, "Chart Agent")
	t.Setenv(pkggit.EnvAgentEmail, "chart@example.com")
	got := tideHelmProviderDefaults("ghcr.io/test/claude:test")
	if got.AgentName != "Chart Agent" {
		t.Errorf("AgentName: got %q, want %q", got.AgentName, "Chart Agent")
	}
	if got.AgentEmail != "chart@example.com" {
		t.Errorf("AgentEmail: got %q, want %q", got.AgentEmail, "chart@example.com")
	}
}

// TestTideHelmProviderDefaults_AgentIdentityUnset verifies that an unset chart
// tier stays EMPTY — the manager must not collapse it into the compiled
// default. Defaulting happens exactly once, in resolveAgentIdentity (D-03).
func TestTideHelmProviderDefaults_AgentIdentityUnset(t *testing.T) {
	t.Setenv(pkggit.EnvAgentName, "")
	t.Setenv(pkggit.EnvAgentEmail, "")
	got := tideHelmProviderDefaults("ghcr.io/test/claude:test")
	if got.AgentName != "" {
		t.Errorf("AgentName: got %q, want empty (chart tier unset, NOT defaulted)", got.AgentName)
	}
	if got.AgentEmail != "" {
		t.Errorf("AgentEmail: got %q, want empty (chart tier unset, NOT defaulted)", got.AgentEmail)
	}
}

func TestStagePlannerRequestBudget(t *testing.T) {
	profiles := map[string]dispatch.InferenceEndpoint{"a": {Protocol: dispatch.ProtocolOpenAIChat}, "b": {Protocol: "anthropic"}}
	for _, bad := range []string{`null`, `[]`, `{"missing":8000}`, `{"a":0}`, `{"b":8192}`, `{"a":4096,"a":4097}`, `{"a":2097153}`, `{"a":"8000"}`} {
		if _, err := stagePlannerRequestBytes(bad, profiles); err == nil {
			t.Errorf("accepted invalid budget %s", bad)
		}
	}
	if got, err := stagePlannerRequestBytes(`{"a":200000}`, profiles); err != nil || len(got) != 1 || got["a"] != 200000 {
		t.Fatal("incorrect endpoint budget", err)
	}
	if got, err := stagePlannerRequestBytes("", profiles); err != nil || got != nil {
		t.Fatal("non-opted endpoint changed")
	}
}
