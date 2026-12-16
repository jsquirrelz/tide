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

// TestParseGenerateFilterLevelDefaults covers the fail-closed per-level
// generate-filter config parser (Phase 59 D-02/D-14/D-15 chart transport
// schema), mirroring TestParseVerifyLevelDefaults' shape in
// verify_defaults_test.go.
func TestParseGenerateFilterLevelDefaults(t *testing.T) {
	t.Run("stage has independent candidate defaults", func(t *testing.T) {
		got, err := ParseGenerateFilterLevelDefaults(`{"stage":{"enabled":true,"n":3},"plan":{"enabled":false,"n":2}}`)
		if err != nil || got["stage"] != (GenerateFilterLevelDefault{Enabled: true, N: 3}) || got["plan"] != (GenerateFilterLevelDefault{N: 2}) {
			t.Fatalf("unexpected Stage and Plan defaults: %+v, %v", got, err)
		}
		if _, err := ParseGenerateFilterLevelDefaults(`{"stage":{"enabled":true,"n":1}}`); err == nil {
			t.Fatal("accepted a Stage filter with too few candidates")
		}
	})

	t.Run("empty_string", func(t *testing.T) {
		got, err := ParseGenerateFilterLevelDefaults("")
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
		got, err := ParseGenerateFilterLevelDefaults("{}")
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

	t.Run("valid_plan_and_phase", func(t *testing.T) {
		s := `{"plan":{"enabled":true,"n":3},"phase":{"enabled":false,"n":3}}`
		got, err := ParseGenerateFilterLevelDefaults(s)
		if err != nil {
			t.Fatalf("valid config: want nil error, got %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("valid config: want 2 entries, got %d", len(got))
		}

		plan, ok := got["plan"]
		if !ok {
			t.Fatal("valid config: expected plan key in result")
		}
		if !plan.Enabled || plan.N != 3 {
			t.Errorf("plan = %+v; want {Enabled:true N:3}", plan)
		}

		phase, ok := got["phase"]
		if !ok {
			t.Fatal("valid config: expected phase key in result")
		}
		if phase.Enabled || phase.N != 3 {
			t.Errorf("phase = %+v; want {Enabled:false N:3}", phase)
		}
	})

	t.Run("unknown_level_task_rejected", func(t *testing.T) {
		_, err := ParseGenerateFilterLevelDefaults(`{"task":{"enabled":true,"n":3}}`)
		if err == nil {
			t.Fatal("unknown level 'task': want error, got nil")
		}
		if !strings.Contains(err.Error(), "task") {
			t.Errorf("error should name the offending key 'task', got: %v", err)
		}
	})

	t.Run("unknown_level_bogus_rejected", func(t *testing.T) {
		_, err := ParseGenerateFilterLevelDefaults(`{"bogus":{"enabled":true,"n":3}}`)
		if err == nil {
			t.Fatal("unknown level 'bogus': want error, got nil")
		}
		if !strings.Contains(err.Error(), "bogus") {
			t.Errorf("error should name the offending key 'bogus', got: %v", err)
		}
	})

	t.Run("n_below_floor_rejected", func(t *testing.T) {
		_, err := ParseGenerateFilterLevelDefaults(`{"plan":{"enabled":true,"n":1}}`)
		if err == nil {
			t.Fatal("n=1: want error, got nil")
		}
		if !strings.Contains(err.Error(), "plan") {
			t.Errorf("error should name the offending level 'plan', got: %v", err)
		}
		if !strings.Contains(err.Error(), "1") {
			t.Errorf("error should name the offending value '1', got: %v", err)
		}
	})

	t.Run("malformed_json_rejected", func(t *testing.T) {
		_, err := ParseGenerateFilterLevelDefaults(`{"plan":invalid}`)
		if err == nil {
			t.Fatal("malformed JSON: want error, got nil")
		}
		if !strings.Contains(err.Error(), "invalid JSON") {
			t.Errorf("error should contain %q, got: %v", "invalid JSON", err)
		}
	})

	t.Run("disabled_with_valid_n_accepted", func(t *testing.T) {
		got, err := ParseGenerateFilterLevelDefaults(`{"milestone":{"enabled":false,"n":3}}`)
		if err != nil {
			t.Fatalf("disabled with n=3: want nil error, got %v", err)
		}
		milestone, ok := got["milestone"]
		if !ok {
			t.Fatal("disabled with n=3: expected milestone key in result")
		}
		if milestone.Enabled {
			t.Error("disabled with n=3: Enabled = true, want false")
		}
		if milestone.N != 3 {
			t.Errorf("disabled with n=3: N = %d, want 3", milestone.N)
		}
	})

	t.Run("whitespace_around_empty_object", func(t *testing.T) {
		got, err := ParseGenerateFilterLevelDefaults("  {}  ")
		if err != nil {
			t.Fatalf("whitespace-padded empty: want nil error, got %v", err)
		}
		if len(got) != 0 {
			t.Errorf("whitespace-padded empty: want empty map, got len=%d", len(got))
		}
	})
}
