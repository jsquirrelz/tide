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

// Env-variable helpers for Helm-driven configuration (Phase 3 plan 03-09).
//
// These helpers exist as testable units (cmd/manager/env_test.go) because
// the main() function itself is not unit-testable (it constructs the
// controller-runtime Manager and blocks on mgr.Start). Helpers cover the
// per-level model defaults (D-C4) and leader-election tuning (D-D1).
package main

import (
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"time"

	"github.com/jsquirrelz/tide/internal/controller"
	"github.com/jsquirrelz/tide/internal/credproxy"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

// Keep runtime budgets separate from wire profiles so a deadline change
// invalidates the planner input without changing executor or verifier pins.
func stagePlannerDeadlines(raw string, endpoints map[string]dispatch.InferenceEndpoint) (map[string]int32, error) {
	if raw == "" {
		return nil, nil
	}
	var limits map[string]int32
	if len(raw) > 65536 || dispatch.RejectDuplicateJSONKeys([]byte(raw)) != nil ||
		json.Unmarshal([]byte(raw), &limits) != nil || limits == nil {
		return nil, errors.New("expected a JSON object of planner seconds by endpoint")
	}
	for name, seconds := range limits {
		if _, ok := endpoints[name]; !ok || seconds < 1 || seconds > 86400 {
			return nil, errors.New("expected registered endpoints and planner seconds in 1..86400")
		}
	}
	return limits, nil
}

// stagePlannerRequestBytes bounds outbound planner requests independently of
// cumulative usage caps. Unconfigured endpoints retain their existing transport.
func stagePlannerRequestBytes(raw string, endpoints map[string]dispatch.InferenceEndpoint) (map[string]int, error) {
	if raw == "" {
		return nil, nil
	}
	var limits map[string]int
	if len(raw) > 65536 || dispatch.RejectDuplicateJSONKeys([]byte(raw)) != nil ||
		json.Unmarshal([]byte(raw), &limits) != nil || limits == nil {
		return nil, errors.New("expected a JSON object of planner request bytes by endpoint")
	}
	for name, n := range limits {
		ep := endpoints[name]
		if _, err := credproxy.PlannerRequestLimit(strconv.Itoa(n), &ep); err != nil {
			return nil, err
		}
	}
	return limits, nil
}

// envOrDefault returns the value of the env var named key, or fallback when
// the env var is unset or empty. Empty-string is treated as unset so a Helm
// value left at its zero default (e.g. `value: ""`) cleanly falls through to
// the binary's compile-time default rather than overriding it with "".
func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// atoiOrDefault returns the integer value of the env var named key, or
// fallback when the env var is unset, empty, or not an integer.
// Non-integer values are tolerated (return fallback) so a stray non-numeric
// value in the Helm chart cannot crash-loop the controller.
func atoiOrDefault(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

// resolvePerLevelModels returns the map from level name to the model
// identifier used as the last-fallback in dispatch_helpers.ResolveProvider
// (D-C2). Only "task" carries a chart default (claude-haiku-4-5: highest
// fan-out, cost-bounded), overridable via TIDE_DEFAULT_MODEL_TASK (Helm
// values.yaml subagent.levels.task.model).
func resolvePerLevelModels() map[string]string {
	return map[string]string{
		"task": envOrDefault("TIDE_DEFAULT_MODEL_TASK", "claude-haiku-4-5"),
	}
}

// resolvePerLevelVendors returns the map from level name to the vendor
// identifier used as the last-fallback in dispatch_helpers.resolveVendor
// (Phase 54 MIG-03 D-02). "task" defaults to "anthropic", overridable via
// TIDE_DEFAULT_VENDOR_TASK (Helm values.yaml subagent.levels.task.vendor).
func resolvePerLevelVendors() map[string]string {
	return map[string]string{
		"task": envOrDefault("TIDE_DEFAULT_VENDOR_TASK", "anthropic"),
	}
}

// resolveFanoutDefaults builds the controller.FanoutDefaults struct (Phase 56
// FAN-02 last-fallback tier in ResolveTidepoolRails) from the chart-supplied
// TIDE_FANOUT_* env vars, mirroring resolvePerLevelModels' shape.
//
// MaxShapes carries only "task" this phase (grow-per-consumer, OQ-2 —
// TidepoolLevelOverrides itself is Task-only). AggregateCap is a single
// project-wide value (D-12), not per-level.
//
// Override via env vars (set by the manager Deployment from Helm
// values.yaml fanout.levels.task.maxShape / fanout.defaults.aggregateCap):
//
//	TIDE_FANOUT_MAXSHAPE_TASK
//	TIDE_FANOUT_AGGREGATE_CAP
//
// Unset or non-integer values fall through to the compiled defaults (5 / 10)
// via atoiOrDefault — a stray non-numeric chart value cannot crash-loop the
// controller.
func resolveFanoutDefaults() controller.FanoutDefaults {
	return controller.FanoutDefaults{
		MaxShapes: map[string]int{
			"task": atoiOrDefault("TIDE_FANOUT_MAXSHAPE_TASK", 5),
		},
		AggregateCap: atoiOrDefault("TIDE_FANOUT_AGGREGATE_CAP", 10),
	}
}

// tideHelmProviderDefaults builds the controller.ProviderDefaults struct
// (D-C2 last-fallback in ResolveProvider) from the Helm-chart subagent image
// + per-level model map. claudeImage is the default subagent image
// (CLAUDE_SUBAGENT_IMAGE env var); per-level models come from
// resolvePerLevelModels (TIDE_DEFAULT_MODEL_* env vars).
//
// Called once at Manager startup; the result is stamped onto
// PlannerReconcilerDeps.HelmProviderDefaults (Project and Stage reconcilers).
func tideHelmProviderDefaults(claudeImage string) controller.ProviderDefaults {
	return controller.ProviderDefaults{
		Image:           claudeImage,
		Models:          resolvePerLevelModels(),
		PerLevelVendors: resolvePerLevelVendors(),
		// Chart tier of the D-03 agent-identity chain. The "" fallback is
		// load-bearing (envOrDefault empty-is-unset convention): an unset chart
		// value must stay empty so resolveAgentIdentity falls through to the
		// pkg/git compiled default — the manager must not collapse the chart
		// tier into the compiled tier. Using the pkggit constants keeps the
		// env-var names single-sourced with the commit sites.
		AgentName:  envOrDefault(pkggit.EnvAgentName, ""),
		AgentEmail: envOrDefault(pkggit.EnvAgentEmail, ""),
	}
}

// resolveLeaderElectionTiming returns the (lease, renew, retry) durations
// for controller-runtime's LeaderElection block (D-D1 / Phase 3 chaos-resume).
//
// Defaults pin to common controller-runtime production values
// (lease=15s, renew=10s, retry=2s) which give a single-pod restart ≤25s
// failover ceiling, with the invariant lease > renew > retry preserved.
// Override via env vars (set by manager Deployment from Helm values.yaml
// leaderElection.*):
//
//	TIDE_LEADER_LEASE_SECONDS  (default 15)
//	TIDE_LEADER_RENEW_SECONDS  (default 10)
//	TIDE_LEADER_RETRY_SECONDS  (default 2)
func resolveLeaderElectionTiming() (lease, renew, retry time.Duration) {
	lease = time.Duration(atoiOrDefault("TIDE_LEADER_LEASE_SECONDS", 15)) * time.Second
	renew = time.Duration(atoiOrDefault("TIDE_LEADER_RENEW_SECONDS", 10)) * time.Second
	retry = time.Duration(atoiOrDefault("TIDE_LEADER_RETRY_SECONDS", 2)) * time.Second
	return lease, renew, retry
}
