// Phase 60 MIG-05 (plan 60-08): one trivial, stdlib-only table test proving
// `go test ./...` actually runs to green inside the evaluator image as uid
// 1000 — not merely that `go version` prints. No third-party imports.
// Package main since 60-REVIEW.md WR-01 — see main.go's own comment for why
// the package kind is load-bearing for probe (d)'s representativeness.
package main

import "testing"

func TestAdd(t *testing.T) {
	cases := []struct {
		name       string
		a, b, want int
	}{
		{"positive", 2, 3, 5},
		{"zero", 0, 0, 0},
		{"negative", -2, -3, -5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Add(tc.a, tc.b); got != tc.want {
				t.Errorf("Add(%d, %d) = %d, want %d", tc.a, tc.b, got, tc.want)
			}
		})
	}
}
