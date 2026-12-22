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
	"strings"
	"testing"
)

// TestParseTournamentLevelDefaults covers the fail-closed per-level
// tournament-selection config parser (Phase 61 D-03/D-11 chart transport
// schema), mirroring TestParseGenerateFilterLevelDefaults' shape in
// generate_filter_defaults_test.go and reusing VerifyPanel/validateVerifyPanel
// (Phase 58) verbatim for the K-panel sub-block.
func TestParseTournamentLevelDefaults(t *testing.T) {
	t.Run("stage requires an explicit independent panel", func(t *testing.T) {
		cfg := `{"stage":{"enabled":true,"n":3,"panel":{"k":2,
			"seats":[{"model":"m1"},{"model":"m2"}],"reduce":{"strategy":"dominance","minSuccess":1}}}}`
		got, err := ParseTournamentLevelDefaults(cfg)
		stage := got["stage"]
		if err != nil || !stage.Enabled || stage.N != 3 || stage.Panel == nil || stage.Panel.K != 2 || len(got) != 1 {
			t.Fatalf("unexpected Stage tournament defaults: %+v, %v", got, err)
		}
		if _, err := ParseTournamentLevelDefaults(`{"stage":{"enabled":true,"n":3}}`); err == nil {
			t.Fatal("enabled a Stage tournament without a panel")
		}
	})

	t.Run("empty_string", func(t *testing.T) {
		got, err := ParseTournamentLevelDefaults("")
		if err != nil {
			t.Fatalf("empty string: want nil error, got %v", err)
		}
		if got == nil {
			t.Fatal("empty string: want non-nil map, got nil")
		}
		if len(got) != 0 {
			t.Errorf("empty string: want empty map, got len=%d", len(got))
		}
	})

	t.Run("empty_object", func(t *testing.T) {
		got, err := ParseTournamentLevelDefaults("{}")
		if err != nil {
			t.Fatalf("empty object: want nil error, got %v", err)
		}
		if got == nil {
			t.Fatal("empty object: want non-nil map, got nil")
		}
		if len(got) != 0 {
			t.Errorf("empty object: want empty map, got len=%d", len(got))
		}
	})

	t.Run("whitespace_around_empty_object", func(t *testing.T) {
		got, err := ParseTournamentLevelDefaults("  {}  ")
		if err != nil {
			t.Fatalf("whitespace-padded empty: want nil error, got %v", err)
		}
		if len(got) != 0 {
			t.Errorf("whitespace-padded empty: want empty map, got len=%d", len(got))
		}
	})

	t.Run("malformed_json_rejected", func(t *testing.T) {
		_, err := ParseTournamentLevelDefaults(`{"stage":invalid}`)
		if err == nil {
			t.Fatal("malformed JSON: want error, got nil")
		}
		if !strings.Contains(err.Error(), "invalid JSON") {
			t.Errorf("error should contain %q, got: %v", "invalid JSON", err)
		}
	})

	t.Run("unknown_level_task_rejected", func(t *testing.T) {
		_, err := ParseTournamentLevelDefaults(`{"task":{"enabled":false,"n":3}}`)
		if err == nil {
			t.Fatal("unknown level 'task': want error, got nil")
		}
		if !strings.Contains(err.Error(), "task") {
			t.Errorf("error should name the offending key 'task', got: %v", err)
		}
		if !strings.Contains(err.Error(), "must be stage") {
			t.Errorf("error should name the allowed set, got: %v", err)
		}
	})

	t.Run("removed_level_keys_rejected", func(t *testing.T) {
		for _, level := range []string{"plan", "phase", "milestone", "project"} {
			_, err := ParseTournamentLevelDefaults(`{"` + level + `":{"enabled":false,"n":3}}`)
			if err == nil {
				t.Fatalf("level %q: want error, got nil", level)
			}
			if !strings.Contains(err.Error(), level) || !strings.Contains(err.Error(), "must be stage") {
				t.Errorf("level %q: error should name the key and the allowed set, got: %v", level, err)
			}
		}
	})

	t.Run("unknown_level_bogus_rejected", func(t *testing.T) {
		_, err := ParseTournamentLevelDefaults(`{"bogus":{"enabled":false,"n":3}}`)
		if err == nil {
			t.Fatal("unknown level 'bogus': want error, got nil")
		}
		if !strings.Contains(err.Error(), "bogus") {
			t.Errorf("error should name the offending key 'bogus', got: %v", err)
		}
	})

	t.Run("n_below_floor_rejected", func(t *testing.T) {
		_, err := ParseTournamentLevelDefaults(`{"stage":{"enabled":false,"n":1}}`)
		if err == nil {
			t.Fatal("n=1: want error, got nil")
		}
		if !strings.Contains(err.Error(), "stage") {
			t.Errorf("error should name the offending level 'stage', got: %v", err)
		}
		if !strings.Contains(err.Error(), "1") {
			t.Errorf("error should name the offending value '1', got: %v", err)
		}
	})

	t.Run("disabled_with_valid_n_and_no_panel_accepted", func(t *testing.T) {
		got, err := ParseTournamentLevelDefaults(`{"stage":{"enabled":false,"n":3}}`)
		if err != nil {
			t.Fatalf("disabled with n=3: want nil error, got %v", err)
		}
		stage, ok := got["stage"]
		if !ok {
			t.Fatal("disabled with n=3: expected stage key in result")
		}
		if stage.Enabled {
			t.Error("disabled with n=3: Enabled = true, want false")
		}
		if stage.N != 3 {
			t.Errorf("disabled with n=3: N = %d, want 3", stage.N)
		}
		if stage.Panel != nil {
			t.Errorf("disabled with n=3: Panel = %+v, want nil", stage.Panel)
		}
	})

	// D-03: an enabled tournament MUST declare its K-panel — no silent
	// degrade to K=1 (Task 1 behavior block).
	t.Run("enabled_without_panel_rejected", func(t *testing.T) {
		_, err := ParseTournamentLevelDefaults(`{"stage":{"enabled":true,"n":3}}`)
		if err == nil {
			t.Fatal("enabled without panel: want error, got nil")
		}
		if !strings.Contains(err.Error(), "stage") {
			t.Errorf("error should name the offending level 'stage', got: %v", err)
		}
		if !strings.Contains(err.Error(), "panel") {
			t.Errorf("error should mention the missing panel, got: %v", err)
		}
	})

	// Pitfall 2 / validateVerifyPanel reuse: K>1 with byte-identical seats
	// must fail closed exactly as it does for the verify-tier panel.
	t.Run("panel_k2_cloned_seats_rejected", func(t *testing.T) {
		s := `{"stage":{"enabled":true,"n":3,"panel":{"k":2,"seats":[{"vendor":"anthropic","model":"m1"},{"vendor":"anthropic","model":"m1"}],"reduce":{"strategy":"dominance","minSuccess":1}}}}`
		_, err := ParseTournamentLevelDefaults(s)
		if err == nil {
			t.Fatal("panel k=2 with 2 identical seats: want error, got nil")
		}
		if !strings.Contains(err.Error(), "stage") {
			t.Errorf("error should name the offending level 'stage', got: %v", err)
		}
	})

	t.Run("panel_k_seats_length_mismatch_rejected", func(t *testing.T) {
		s := `{"stage":{"enabled":true,"n":3,"panel":{"k":2,"seats":[{"vendor":"anthropic"}],"reduce":{"strategy":"dominance","minSuccess":1}}}}`
		_, err := ParseTournamentLevelDefaults(s)
		if err == nil {
			t.Fatal("panel k=2/seats=1: want error, got nil")
		}
	})

	t.Run("well_formed_enabled_level_accepted", func(t *testing.T) {
		s := `{"stage":{"enabled":true,"n":3,"panel":{"k":2,"seats":[{"vendor":"anthropic","model":"m1"},{"vendor":"openai","model":"m2"}],"reduce":{"strategy":"dominance","minSuccess":1}}}}`
		got, err := ParseTournamentLevelDefaults(s)
		if err != nil {
			t.Fatalf("well-formed enabled level: want nil error, got %v", err)
		}
		stage, ok := got["stage"]
		if !ok {
			t.Fatal("well-formed enabled level: expected stage key in result")
		}
		if !stage.Enabled {
			t.Error("well-formed enabled level: Enabled = false, want true")
		}
		if stage.N != 3 {
			t.Errorf("well-formed enabled level: N = %d, want 3", stage.N)
		}
		if stage.Panel == nil {
			t.Fatal("well-formed enabled level: Panel = nil, want non-nil")
		}
		if stage.Panel.K != 2 {
			t.Errorf("well-formed enabled level: Panel.K = %d, want 2", stage.Panel.K)
		}
		if len(stage.Panel.Seats) != 2 {
			t.Errorf("well-formed enabled level: len(Panel.Seats) = %d, want 2", len(stage.Panel.Seats))
		}
		if stage.Panel.Reduce.Strategy != ReducePanelStrategyDominance {
			t.Errorf("well-formed enabled level: Panel.Reduce.Strategy = %q, want %q",
				stage.Panel.Reduce.Strategy, ReducePanelStrategyDominance)
		}
		if stage.Panel.Reduce.MinSuccess != 1 {
			t.Errorf("well-formed enabled level: Panel.Reduce.MinSuccess = %d, want 1", stage.Panel.Reduce.MinSuccess)
		}
	})
}
