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
	"fmt"
	"strings"
)

// LevelVerifyDefault is a single dispatch level's chart-supplied verify
// posture default (D-01): whether verification is enabled by default at
// this level, and the LoopPolicy defaults (MaxIterations/OnExhaustion) to
// apply when no authored VerificationSpec overrides them.
//
// This type lives in pkg/dispatch (the provider-agnostic dispatch contract
// package, already imported by both cmd/manager and internal/controller) so
// the manager can validate the JSON at startup WITHOUT importing the
// controller package — the same provider-firewall reason PriceOverride
// lives here (D-C1). It is the transport schema for the chart's
// subagent.verify.levels map (D-01).
type LevelVerifyDefault struct {
	Enabled       bool   `json:"enabled"`
	MaxIterations int32  `json:"maxIterations,omitempty"`
	OnExhaustion  string `json:"onExhaustion,omitempty"`

	// Panel is the Task-level adversarial-verification judge-panel config
	// (Phase 58 FAN-03). Absent (nil) or K=1 is the degenerate
	// single-verifier case, byte-identical to today's behavior
	// (Assumption A3) — this field is purely additive on top of the
	// existing Enabled/MaxIterations/OnExhaustion validation above.
	Panel *VerifyPanel `json:"panel,omitempty"`
}

// maxVerifyPanelSeats is the compiled ceiling on a panel's K — the DoS/OOM
// guard for an unbounded operator-set seat count, a maxShape-equivalent cap
// (RESEARCH Security Domain, T-58-03) mirroring fanout.defaults.maxShape's
// discipline for tidepool fan-out.
const maxVerifyPanelSeats = 7

// Reduce strategy enum values. Deliberately NOT reusing Phase 56's
// ReduceSpec.Strategy values (quorum|judge) — that mechanism picks a
// winning sibling BRANCH among product-diverging siblings; this reduce
// folds K in-hand GateDecisions (opinions about ONE already-completed
// artifact) into one. Reusing the same enum strings would visually alias
// two structurally different mechanisms (Assumption A4).
const (
	ReducePanelStrategyDominance = "dominance"
	ReducePanelStrategyQuorum    = "quorum"
)

// VerifyPanel is a Task-level judge panel: K independent verifier seats
// whose GateDecisions are folded into one via Reduce (Phase 58 FAN-03).
type VerifyPanel struct {
	K      int               `json:"k"`
	Seats  []VerifyPanelSeat `json:"seats,omitempty"`
	Reduce VerifyPanelReduce `json:"reduce"`
}

// VerifyPanelSeat is one panel seat's diversity override — deliberately
// shaped like the existing DispatchOverride (api/v1alpha3/task_types.go)
// but landing as its own type per that field's own doc comment, which
// explicitly scope-fences FAN-03 diversity out of TidepoolSpec.SiblingOverrides.
type VerifyPanelSeat struct {
	Vendor string `json:"vendor,omitempty"`
	Model  string `json:"model,omitempty"`
	Lens   string `json:"lens,omitempty"`
}

// VerifyPanelReduce names the deterministic (in-controller, non-billable)
// rule that folds K GateDecisions into one.
type VerifyPanelReduce struct {
	Strategy   string `json:"strategy"`
	MinSuccess int    `json:"minSuccess"`
}

// verifyLevelKeys is the closed set of dispatch levels a verify-levels-json
// key may name. Unlike PriceOverride's open model-ID keyspace, this
// keyspace is closed — an unrecognized key is very likely a typo in a
// hand-authored Helm value and must be rejected, not silently ignored.
var verifyLevelKeys = map[string]bool{
	"task":      true,
	"plan":      true,
	"phase":     true,
	"milestone": true,
	"project":   true,
}

// verifyOnExhaustionValues is the closed set of legal OnExhaustion values,
// matching the kubebuilder enum on VerificationSpec.OnExhaustion
// (api/v1alpha3/task_types.go) plus the empty string (unset — the resolver
// applies its own per-level default).
var verifyOnExhaustionValues = map[string]bool{
	"":                true,
	"escalate":        true,
	"requireApproval": true,
}

// ParseVerifyLevelDefaults unmarshals s (empty or "{}" -> empty map, nil
// error) and validates: every key MUST be one of task|plan|phase|milestone|
// project; MaxIterations MUST be >= 0; OnExhaustion MUST be one of
// ""|escalate|requireApproval.
//
// Validation per ASVS V5 / T-53-03: reject malformed JSON, unknown level
// keys, negative MaxIterations, and unrecognized OnExhaustion values, with
// the level and offending value named in the error string so the
// operator's fix is mechanical (the pricing.go doc-comment convention).
// Fail-closed: the manager validates this at startup (cmd/manager/main.go)
// and os.Exit(1)s on error rather than starting with a silently-broken or
// overly-permissive verify posture.
func ParseVerifyLevelDefaults(s string) (map[string]LevelVerifyDefault, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "{}" {
		return map[string]LevelVerifyDefault{}, nil
	}

	var raw map[string]LevelVerifyDefault
	if err := json.Unmarshal([]byte(s), &raw); err != nil {
		return nil, fmt.Errorf("verify level defaults: invalid JSON: %w", err)
	}

	for level, d := range raw {
		if !verifyLevelKeys[level] {
			return nil, fmt.Errorf(
				"verify level defaults: unknown level %q (must be one of task|plan|phase|milestone|project)",
				level)
		}
		if d.MaxIterations < 0 {
			return nil, fmt.Errorf(
				"verify level defaults: level %q has invalid maxIterations %d (must be >= 0)",
				level, d.MaxIterations)
		}
		if !verifyOnExhaustionValues[d.OnExhaustion] {
			return nil, fmt.Errorf(
				"verify level defaults: level %q has invalid onExhaustion %q (must be one of \"\"|escalate|requireApproval)",
				level, d.OnExhaustion)
		}
		if d.Panel != nil {
			if err := validateVerifyPanel(level, d.Panel); err != nil {
				return nil, err
			}
		}
	}

	return raw, nil
}

// validateVerifyPanel enforces the panel sub-block's fail-closed rules
// (Phase 58 FAN-03, T-58-06): k must be in [1, maxVerifyPanelSeats]; a
// K=1 panel must declare no seats (IN-02, Phase 58 code review — a
// configured seat a K=1 panel can never apply is very likely a typo,
// mirroring verifyLevelKeys' own reject-don't-ignore doctrine); a k>1
// panel must declare exactly k seats and they must not all be byte-identical
// (SC1 "not K clones"); reduce.strategy must be dominance|quorum;
// reduce.minSuccess must be in [1, k]. Every error names the level and the
// offending value (the pricing.go doc-comment convention).
func validateVerifyPanel(level string, p *VerifyPanel) error {
	if p.K < 1 || p.K > maxVerifyPanelSeats {
		return fmt.Errorf(
			"verify level defaults: level %q panel has invalid k %d (must be between 1 and %d)",
			level, p.K, maxVerifyPanelSeats)
	}
	if p.K == 1 && len(p.Seats) > 0 {
		return fmt.Errorf(
			"verify level defaults: level %q panel k=1 has %d seat(s) configured but a K=1 panel never applies "+
				"per-seat overrides (resolveVerifyPanelSeats ignores them) — raise k or remove the seats block",
			level, len(p.Seats))
	}
	if p.K > 1 {
		if len(p.Seats) != p.K {
			return fmt.Errorf(
				"verify level defaults: level %q panel k=%d requires exactly %d seats, got %d",
				level, p.K, p.K, len(p.Seats))
		}
		if allSeatsIdentical(p.Seats) {
			return fmt.Errorf(
				"verify level defaults: level %q panel k=%d has %d byte-identical seats "+
					"(at least one of vendor/model/lens must differ across the set)",
				level, p.K, len(p.Seats))
		}
	}
	if p.Reduce.Strategy != ReducePanelStrategyDominance && p.Reduce.Strategy != ReducePanelStrategyQuorum {
		return fmt.Errorf(
			"verify level defaults: level %q panel has invalid reduce.strategy %q (must be one of dominance|quorum)",
			level, p.Reduce.Strategy)
	}
	if p.Reduce.MinSuccess < 1 || p.Reduce.MinSuccess > p.K {
		return fmt.Errorf(
			"verify level defaults: level %q panel has invalid reduce.minSuccess %d (must be between 1 and k=%d)",
			level, p.Reduce.MinSuccess, p.K)
	}
	return nil
}

// allSeatsIdentical reports whether every seat in seats is byte-identical
// to the first (SC1 "not K clones" — VerifyPanelSeat is a comparable
// all-string struct so == is exact field-by-field equality).
func allSeatsIdentical(seats []VerifyPanelSeat) bool {
	if len(seats) == 0 {
		return true
	}
	first := seats[0]
	for _, s := range seats[1:] {
		if s != first {
			return false
		}
	}
	return true
}
