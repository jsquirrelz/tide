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

// Package budget unit tests for cap.go: IsCapExceeded, IsBypassed, ConsumeBypass.
// Uses stdlib testing; constructs synthetic *tidev1alpha3.Project objects directly
// (no apiserver — these are pure-Go predicates).
package budget

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// ---- IsCapExceeded ----

func TestIsCapExceeded(t *testing.T) {
	cases := []struct {
		name  string
		cap   int64
		spent int64
		want  bool
	}{
		{"under cap", 10000, 5000, false},
		{"at cap (not exceeded)", 10000, 10000, false},
		{"exceeded by one cent", 10000, 10001, true},
		{"zero cap = unlimited", 0, 999999, false},
		{"negative cap treated as unlimited", -1, 999999, false},
		{"nil project", 0, 0, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "nil project" {
				got := IsCapExceeded(nil)
				if got != tc.want {
					t.Errorf("IsCapExceeded(nil) = %v; want %v", got, tc.want)
				}
				return
			}

			p := &tidev1alpha3.Project{
				Spec: tidev1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
					Budget: tidev1alpha3.BudgetConfig{AbsoluteCapCents: tc.cap},
				},
				Status: tidev1alpha3.ProjectStatus{
					Budget: tidev1alpha3.BudgetStatus{CostSpentCents: tc.spent},
				},
			}
			got := IsCapExceeded(p)
			if got != tc.want {
				t.Errorf("IsCapExceeded(%d cap, %d spent) = %v; want %v", tc.cap, tc.spent, got, tc.want)
			}
		})
	}
}

// TestIsCapExceeded_RollingCap verifies the rolling cap check added in Phase 04.1 P4.1.
// AbsoluteCapCents check is backward-compatible and unchanged.
func TestIsCapExceeded_RollingCap(t *testing.T) {
	cases := []struct {
		name        string
		absoluteCap int64
		rollingCap  int64
		spent       int64
		want        bool
	}{
		{
			name:        "absolute=0, rolling=100, spent=150 → exceeded by rolling",
			absoluteCap: 0,
			rollingCap:  100,
			spent:       150,
			want:        true,
		},
		{
			name:        "absolute=0, rolling=100, spent=50 → NOT exceeded",
			absoluteCap: 0,
			rollingCap:  100,
			spent:       50,
			want:        false,
		},
		{
			name:        "absolute=0, rolling=100, spent=100 → at cap, not exceeded",
			absoluteCap: 0,
			rollingCap:  100,
			spent:       100,
			want:        false,
		},
		{
			name:        "absolute=100, rolling=0, spent=150 → exceeded by absolute (existing behavior preserved)",
			absoluteCap: 100,
			rollingCap:  0,
			spent:       150,
			want:        true,
		},
		{
			name:        "absolute=100, rolling=200, both set, spent=150 → exceeded absolute not rolling",
			absoluteCap: 100,
			rollingCap:  200,
			spent:       150,
			want:        true,
		},
		{
			name:        "absolute=200, rolling=100, both set, spent=150 → exceeded rolling not absolute",
			absoluteCap: 200,
			rollingCap:  100,
			spent:       150,
			want:        true,
		},
		{
			name:        "both caps set, both exceeded, spent=300 → exceeded",
			absoluteCap: 100,
			rollingCap:  100,
			spent:       300,
			want:        true,
		},
		{
			name:        "nil project → NOT exceeded",
			absoluteCap: 0,
			rollingCap:  0,
			spent:       0,
			want:        false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "nil project → NOT exceeded" {
				got := IsCapExceeded(nil)
				if got != tc.want {
					t.Errorf("IsCapExceeded(nil) = %v; want %v", got, tc.want)
				}
				return
			}

			p := &tidev1alpha3.Project{
				Spec: tidev1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
					Budget: tidev1alpha3.BudgetConfig{
						AbsoluteCapCents:      tc.absoluteCap,
						RollingWindowCapCents: tc.rollingCap,
					},
				},
				Status: tidev1alpha3.ProjectStatus{
					Budget: tidev1alpha3.BudgetStatus{CostSpentCents: tc.spent},
				},
			}
			got := IsCapExceeded(p)
			if got != tc.want {
				t.Errorf("IsCapExceeded(absolute=%d, rolling=%d, spent=%d) = %v; want %v",
					tc.absoluteCap, tc.rollingCap, tc.spent, got, tc.want)
			}
		})
	}
}

// TestIsCapExceeded_NoBaselineAwareness documents that IsCapExceeded has NO
// knowledge of BypassBaselineCents — it evaluates both caps unconditionally
// against the current CostSpentCents. The acknowledged-spend baseline logic
// for BYPASS-04 lives in handleBudgetGate, not here (D-04 / Pitfall 4).
func TestIsCapExceeded_NoBaselineAwareness(t *testing.T) {
	t.Run("true when only rolling-window cap is exceeded (no absolute cap set)", func(t *testing.T) {
		p := &tidev1alpha3.Project{
			Spec: tidev1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
				Budget: tidev1alpha3.BudgetConfig{
					AbsoluteCapCents:      0,
					RollingWindowCapCents: 100,
				},
			},
			Status: tidev1alpha3.ProjectStatus{
				Budget: tidev1alpha3.BudgetStatus{CostSpentCents: 150},
			},
		}
		if !IsCapExceeded(p) {
			t.Error("IsCapExceeded should return true when only rolling-window cap is exceeded")
		}
	})
	t.Run("true when only absolute cap is exceeded (no rolling cap set)", func(t *testing.T) {
		p := &tidev1alpha3.Project{
			Spec: tidev1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
				Budget: tidev1alpha3.BudgetConfig{
					AbsoluteCapCents:      100,
					RollingWindowCapCents: 0,
				},
			},
			Status: tidev1alpha3.ProjectStatus{
				Budget: tidev1alpha3.BudgetStatus{CostSpentCents: 150},
			},
		}
		if !IsCapExceeded(p) {
			t.Error("IsCapExceeded should return true when only absolute cap is exceeded")
		}
	})
	t.Run("false when neither cap is exceeded", func(t *testing.T) {
		p := &tidev1alpha3.Project{
			Spec: tidev1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
				Budget: tidev1alpha3.BudgetConfig{
					AbsoluteCapCents:      200,
					RollingWindowCapCents: 300,
				},
			},
			Status: tidev1alpha3.ProjectStatus{
				Budget: tidev1alpha3.BudgetStatus{CostSpentCents: 100},
			},
		}
		if IsCapExceeded(p) {
			t.Error("IsCapExceeded should return false when neither cap is exceeded")
		}
	})
	t.Run("IsCapExceeded ignores BypassBaselineCents (no baseline-awareness in predicate)", func(t *testing.T) {
		// Even when BypassBaselineCents == CostSpentCents (post-bypass snapshot),
		// IsCapExceeded still returns true if the cap is exceeded — the baseline
		// comparison is in handleBudgetGate, not in this predicate.
		p := &tidev1alpha3.Project{
			Spec: tidev1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
				Budget: tidev1alpha3.BudgetConfig{
					AbsoluteCapCents:      100,
					RollingWindowCapCents: 100,
				},
			},
			Status: tidev1alpha3.ProjectStatus{
				Budget: tidev1alpha3.BudgetStatus{
					CostSpentCents:      150,
					BypassBaselineCents: 150, // same as current spend — baseline set at bypass
				},
			},
		}
		// IsCapExceeded still returns true; handleBudgetGate is responsible for the baseline guard.
		if !IsCapExceeded(p) {
			t.Error("IsCapExceeded must return true regardless of BypassBaselineCents (no baseline awareness in predicate)")
		}
	})
}

// ---- IsBypassed ----

func TestIsBypassed(t *testing.T) {
	future := time.Now().Add(1 * time.Hour).UTC().Format(time.RFC3339)
	past := time.Now().Add(-1 * time.Hour).UTC().Format(time.RFC3339)

	cases := []struct {
		name        string
		annotations map[string]string
		want        bool
	}{
		{
			name:        "no annotation",
			annotations: nil,
			want:        false,
		},
		{
			name:        "bypass-budget=true",
			annotations: map[string]string{"tideproject.k8s/bypass-budget": "true"},
			want:        true,
		},
		{
			name:        "bypass-budget=false (explicit false)",
			annotations: map[string]string{"tideproject.k8s/bypass-budget": "false"},
			want:        false,
		},
		{
			name:        "bypass-budget-until=future",
			annotations: map[string]string{"tideproject.k8s/bypass-budget-until": future},
			want:        true,
		},
		{
			name:        "bypass-budget-until=past",
			annotations: map[string]string{"tideproject.k8s/bypass-budget-until": past},
			want:        false,
		},
		{
			name:        "bypass-budget-until=invalid timestamp",
			annotations: map[string]string{"tideproject.k8s/bypass-budget-until": "not-a-date"},
			want:        false,
		},
		{
			name: "both annotations set — TTL future wins",
			annotations: map[string]string{
				"tideproject.k8s/bypass-budget":       "true",
				"tideproject.k8s/bypass-budget-until": future,
			},
			want: true,
		},
	}

	now := time.Now()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := &tidev1alpha3.Project{
				ObjectMeta: metav1.ObjectMeta{
					Annotations: tc.annotations,
				},
			}
			got := IsBypassed(p, now)
			if got != tc.want {
				t.Errorf("IsBypassed(%v) = %v; want %v", tc.annotations, got, tc.want)
			}
		})
	}
}

// TestIsBypassed_NilProject ensures nil receiver is handled gracefully.
func TestIsBypassed_NilProject(t *testing.T) {
	if IsBypassed(nil, time.Now()) {
		t.Errorf("IsBypassed(nil) should return false")
	}
}

// ---- ConsumeBypass ----

func TestConsumeBypass(t *testing.T) {
	t.Run("removes bypass-budget annotation", func(t *testing.T) {
		p := &tidev1alpha3.Project{
			ObjectMeta: metav1.ObjectMeta{
				Annotations: map[string]string{
					"tideproject.k8s/bypass-budget": "true",
					"other-key":                     "other-value",
				},
			},
		}
		out := ConsumeBypass(p)
		if _, ok := out["tideproject.k8s/bypass-budget"]; ok {
			t.Errorf("ConsumeBypass: bypass-budget key should be removed")
		}
		if out["other-key"] != "other-value" {
			t.Errorf("ConsumeBypass: other-key should be preserved; got %q", out["other-key"])
		}
	})

	t.Run("does not remove bypass-budget-until", func(t *testing.T) {
		until := time.Now().Add(1 * time.Hour).UTC().Format(time.RFC3339)
		p := &tidev1alpha3.Project{
			ObjectMeta: metav1.ObjectMeta{
				Annotations: map[string]string{
					"tideproject.k8s/bypass-budget":       "true",
					"tideproject.k8s/bypass-budget-until": until,
				},
			},
		}
		out := ConsumeBypass(p)
		if _, ok := out["tideproject.k8s/bypass-budget"]; ok {
			t.Errorf("bypass-budget key should be removed")
		}
		if got := out["tideproject.k8s/bypass-budget-until"]; got != until {
			t.Errorf("bypass-budget-until should be preserved; got %q", got)
		}
	})

	t.Run("nil project returns nil", func(t *testing.T) {
		if ConsumeBypass(nil) != nil {
			t.Errorf("ConsumeBypass(nil) should return nil")
		}
	})

	t.Run("empty annotations returns empty map", func(t *testing.T) {
		p := &tidev1alpha3.Project{}
		out := ConsumeBypass(p)
		if out == nil {
			t.Errorf("ConsumeBypass on project with nil annotations should return non-nil empty map")
		}
		if len(out) != 0 {
			t.Errorf("expected empty map; got len=%d", len(out))
		}
	})
}

// ---- chart-tier defaults (260913-ppr) ----

// charts/tide/values.yaml documents budget.defaults.{absoluteCapCents,
// rollingWindowCapCents} as install-wide caps "applied to all Projects that do
// not specify per-Project caps". Nothing consumed them, so an operator who
// lowered the chart default to bound a first production run got no enforcement
// at all — on the one surface whose failure mode is real money.
func TestEffectiveCapsAppliesChartDefaults(t *testing.T) {
	proj := func(abs, roll int64) *tidev1alpha3.Project {
		p := &tidev1alpha3.Project{}
		p.Spec.Budget.AbsoluteCapCents, p.Spec.Budget.RollingWindowCapCents = abs, roll
		return p
	}
	for _, tc := range []struct {
		name              string
		project           *tidev1alpha3.Project
		defaults          Defaults
		wantAbs, wantRoll int64
		spent             int64
		wantExceeded      bool
	}{
		{name: "authored cap wins over a lower default", project: proj(50000, 0),
			defaults: Defaults{AbsoluteCapCents: 10000}, wantAbs: 50000, spent: 20000, wantExceeded: false},
		{name: "authored cap wins over a higher default", project: proj(100, 0),
			defaults: Defaults{AbsoluteCapCents: 10000}, wantAbs: 100, spent: 500, wantExceeded: true},
		{name: "chart default binds an unset project cap", project: proj(0, 0),
			defaults: Defaults{AbsoluteCapCents: 10000}, wantAbs: 10000, spent: 10001, wantExceeded: true},
		{name: "chart rolling default binds independently", project: proj(0, 0),
			defaults: Defaults{RollingWindowCapCents: 5000}, wantRoll: 5000, spent: 5001, wantExceeded: true},
		{name: "per-field precedence: authored absolute + default rolling", project: proj(80000, 0),
			defaults: Defaults{AbsoluteCapCents: 10000, RollingWindowCapCents: 5000},
			wantAbs:  80000, wantRoll: 5000, spent: 6000, wantExceeded: true},
		{name: "no cap anywhere stays unlimited", project: proj(0, 0),
			defaults: Defaults{}, spent: 1 << 40, wantExceeded: false},
		{name: "nil project is unlimited", project: nil,
			defaults: Defaults{AbsoluteCapCents: 1}, wantExceeded: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			abs, roll := EffectiveCaps(tc.project, tc.defaults)
			if abs != tc.wantAbs || roll != tc.wantRoll {
				t.Errorf("EffectiveCaps = (%d,%d), want (%d,%d)", abs, roll, tc.wantAbs, tc.wantRoll)
			}
			if tc.project != nil {
				tc.project.Status.Budget.CostSpentCents = tc.spent
			}
			if got := IsCapExceededWith(tc.project, tc.defaults); got != tc.wantExceeded {
				t.Errorf("IsCapExceededWith = %v, want %v (spent=%d)", got, tc.wantExceeded, tc.spent)
			}
		})
	}
}

// The reservation gate must bound in-flight estimates against the SAME
// effective caps as the halt predicate; otherwise a chart default halts
// spending only after roll-up instead of refusing the dispatch.
func TestHasHeadroomHonorsChartDefaults(t *testing.T) {
	p := &tidev1alpha3.Project{}
	p.Status.Budget.CostSpentCents = 9950
	s := NewReservationStore()
	if !s.HasHeadroom(p, 100) {
		t.Fatal("no cap configured anywhere must stay permissive")
	}
	s.Defaults = Defaults{AbsoluteCapCents: 10000}
	if s.HasHeadroom(p, 100) {
		t.Error("chart default cap must bound the reservation gate")
	}
}
