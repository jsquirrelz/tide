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

// TournamentLevelDefault is a single planner level's chart-supplied
// tournament-selection posture default (Phase 61 D-03/D-11): whether a
// cost-gated tournament round is enabled by default at this level, the N
// (bracket candidate count) to apply when no authored request overrides it,
// and the K-panel diversity sub-block (VerifyPanel, reused verbatim from
// Phase 58) each bracket candidate is judged by. Mirrors
// GenerateFilterLevelDefault's shape and doc-comment style
// (generate_filter_defaults.go) — the transport schema for the chart's
// subagent.tournament.levels map.
//
// Enabled MUST NOT pair with a nil Panel: an enabled tournament silently
// degrading to a K=1 judge is a cost/correctness shape the operator never
// opted into (mirrors validateVerifyPanel's own K=1-forbids-seats
// reject-don't-ignore doctrine at the sibling verify-tier layer).
type TournamentLevelDefault struct {
	Enabled bool         `json:"enabled"`
	N       int32        `json:"n"`
	Panel   *VerifyPanel `json:"panel,omitempty"`
}

// tournamentLevelKeys is the closed set of dispatch levels a
// tournament-levels-json key may name. Deliberately NO "task" key:
// task-seam (executor) tournament is explicitly out of scope this phase
// (61-CONTEXT D-09) — tournament fans out PLANNER dispatches only, mirroring
// generateFilterLevelKeys' reject-don't-ignore doctrine for an
// unrecognized/mistyped Helm value.
var tournamentLevelKeys = map[string]bool{
	"plan":      true,
	"phase":     true,
	"milestone": true,
	"project":   true,
}

// tournamentMinN is the CEL-floor-equivalent minimum bracket candidate
// count — a tournament below N=2 has nothing to bracket. Mirrors
// generateFilterMinN's role as a named compiled constant rather than a
// magic literal at the validation call site.
const tournamentMinN = 2

// ParseTournamentLevelDefaults unmarshals s (empty or "{}" -> empty map, nil
// error) and validates: every key MUST be one of
// plan|phase|milestone|project; N, when set, MUST be >= tournamentMinN (2)
// — a disabled level's N is inert but still must be well-formed; an
// Enabled level MUST declare a non-nil Panel (D-03 fail-closed opt-in — no
// silent K=1 degrade); a declared Panel is validated by the existing
// validateVerifyPanel (Phase 58, reused verbatim, not reimplemented).
//
// Validation per ASVS V5 / T-61-06: reject malformed JSON, unknown level
// keys, a below-floor N, an enabled level with no panel, and a malformed
// panel, with the level and offending value named in the error string so
// the operator's fix is mechanical (the verify_defaults.go/
// generate_filter_defaults.go doc-comment convention). Fail-closed: the
// manager validates this at startup (cmd/manager/main.go) and os.Exit(1)s
// on error rather than starting with a silently-broken tournament posture
// (T-61-06).
func ParseTournamentLevelDefaults(s string) (map[string]TournamentLevelDefault, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "{}" {
		return map[string]TournamentLevelDefault{}, nil
	}

	var raw map[string]TournamentLevelDefault
	if err := json.Unmarshal([]byte(s), &raw); err != nil {
		return nil, fmt.Errorf("tournament level defaults: invalid JSON: %w", err)
	}

	for level, d := range raw {
		if !tournamentLevelKeys[level] {
			return nil, fmt.Errorf(
				"tournament level defaults: unknown level %q (must be one of plan|phase|milestone|project)",
				level)
		}
		if d.N < tournamentMinN {
			return nil, fmt.Errorf(
				"tournament level defaults: level %q has invalid n %d (must be >= %d)",
				level, d.N, tournamentMinN)
		}
		if d.Enabled && d.Panel == nil {
			return nil, fmt.Errorf(
				"tournament level defaults: enabled tournament at level %q must declare a panel",
				level)
		}
		if d.Panel != nil {
			if err := validateVerifyPanel(level, d.Panel); err != nil {
				return nil, err
			}
		}
	}

	return raw, nil
}
