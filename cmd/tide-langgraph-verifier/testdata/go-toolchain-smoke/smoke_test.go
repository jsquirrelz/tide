// Phase 60 MIG-05 (plan 60-08): one trivial, stdlib-only table test proving
// `go test ./...` actually runs to green inside the evaluator image as uid
// 1000 — not merely that `go version` prints. No third-party imports.
package smoke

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
			if got := tc.a + tc.b; got != tc.want {
				t.Errorf("%d + %d = %d, want %d", tc.a, tc.b, got, tc.want)
			}
		})
	}
}
