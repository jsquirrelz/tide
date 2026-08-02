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

// GenerateFilterLevelDefault is a single planner level's chart-supplied
// generate-and-filter posture default (Phase 59 D-02/D-14/D-15): whether
// the generate-filter round is enabled by default at this level, and the N
// (candidate count) to apply when no authored request overrides it. Mirrors
// LevelVerifyDefault's shape and doc-comment style (verify_defaults.go) —
// the transport schema for the chart's subagent.generateFilter.levels map.
//
// N carries no omitempty: a declared level entry (present in the map) MUST
// name a well-formed N even when Enabled is false (a disabled level's N is
// inert but must still validate) — the chart always emits both keys
// together, and a hand-edited override that drops n is very likely a typo,
// never a silent "fall back to some other default" (ParseGenerateFilterLevelDefaults
// rejects it, mirroring verifyLevelKeys' reject-don't-ignore doctrine).
type GenerateFilterLevelDefault struct {
	Enabled bool  `json:"enabled"`
	N       int32 `json:"n"`
}

// generateFilterLevelKeys is the closed set of dispatch levels a
// generate-filter-levels-json key may name. Deliberately NO "task" key:
// the generate-and-filter round fans out PLANNER dispatches (plan
// decomposition, phase brief authoring, milestone/project authoring) —
// Task is execution, not planning, and is not a generate-filter level
// (mirrors verifyLevelKeys' reject-don't-ignore doctrine for an
// unrecognized/mistyped Helm value).
var generateFilterLevelKeys = map[string]bool{
	"plan":      true,
	"phase":     true,
	"milestone": true,
	"project":   true,
}

// generateFilterMinN is the CEL-floor-equivalent minimum candidate count —
// a generate-filter round below N=2 is not a round at all (nothing to
// filter among). Mirrors maxVerifyPanelSeats' role as a named compiled
// constant rather than a magic literal at the validation call site.
const generateFilterMinN = 2

// ParseGenerateFilterLevelDefaults unmarshals s (empty or "{}" -> empty
// map, nil error) and validates: every key MUST be one of
// plan|phase|milestone|project; N, when set, MUST be >= generateFilterMinN
// (2) — a disabled level's N is inert but still must be well-formed.
//
// Validation per ASVS V5 / T-59-02-01: reject malformed JSON, unknown
// level keys, and a below-floor N, with the level and offending value
// named in the error string so the operator's fix is mechanical (the
// verify_defaults.go doc-comment convention). Fail-closed: the manager
// validates this at startup (cmd/manager/main.go) and os.Exit(1)s on error
// rather than starting with a silently-broken generate-filter posture.
func ParseGenerateFilterLevelDefaults(s string) (map[string]GenerateFilterLevelDefault, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "{}" {
		return map[string]GenerateFilterLevelDefault{}, nil
	}

	var raw map[string]GenerateFilterLevelDefault
	if err := json.Unmarshal([]byte(s), &raw); err != nil {
		return nil, fmt.Errorf("generate-filter level defaults: invalid JSON: %w", err)
	}

	for level, d := range raw {
		if !generateFilterLevelKeys[level] {
			return nil, fmt.Errorf(
				"generate-filter level defaults: unknown level %q (must be one of plan|phase|milestone|project)",
				level)
		}
		if d.N < generateFilterMinN {
			return nil, fmt.Errorf(
				"generate-filter level defaults: level %q has invalid n %d (must be >= %d)",
				level, d.N, generateFilterMinN)
		}
	}

	return raw, nil
}
