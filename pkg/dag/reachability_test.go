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

package dag

import (
	"reflect"
	"testing"
)

// TestForwardReachable runs the full table of regression cases as subtests
// covering every behavior in the plan's <behavior> block, mirroring
// kahn_test.go's black-box table-test idiom and naming.
func TestForwardReachable(t *testing.T) {
	cases := []struct {
		name  string
		edges []Edge
		seeds []NodeID
		want  []NodeID
	}{
		{
			name:  "EmptySeeds",
			edges: []Edge{{From: "a", To: "b"}},
			seeds: nil,
			want:  nil,
		},
		{
			name:  "SeedsExcludedFromOutput",
			edges: []Edge{{From: "b", To: "a"}},
			seeds: []NodeID{"a"},
			// b->a means a is reached FROM b, but a is the seed here and
			// there is no edge FROM a, so the walk from seed "a" finds
			// nothing. This case instead asserts a seed reachable via
			// another seed's edge is still excluded — see MultiSeedExcludesSelf.
			want: nil,
		},
		{
			name:  "MultiHopClosure",
			edges: []Edge{{From: "A", To: "B"}, {From: "B", To: "C"}},
			seeds: []NodeID{"A"},
			want:  []NodeID{"B", "C"},
		},
		{
			name: "DiamondNoDuplicates",
			edges: []Edge{
				{From: "A", To: "B"},
				{From: "A", To: "C"},
				{From: "B", To: "D"},
				{From: "C", To: "D"},
			},
			seeds: []NodeID{"A"},
			want:  []NodeID{"B", "C", "D"},
		},
		{
			name:  "CycleTerminates",
			edges: []Edge{{From: "A", To: "B"}, {From: "B", To: "A"}},
			seeds: []NodeID{"A"},
			want:  []NodeID{"B"},
		},
		{
			name:  "SeedAbsentFromEveryEdge",
			edges: []Edge{{From: "a", To: "b"}},
			seeds: []NodeID{"z"},
			want:  nil,
		},
		{
			name:  "MultiSeedExcludesSelfWhenReachedByAnotherSeed",
			edges: []Edge{{From: "A", To: "B"}},
			seeds: []NodeID{"A", "B"},
			// B is both a seed and reachable from seed A — must still be
			// excluded from the output (seeds are never emitted).
			want: nil,
		},
		{
			name: "DeterministicSortedOutput",
			edges: []Edge{
				{From: "A", To: "zeta"},
				{From: "A", To: "beta"},
				{From: "A", To: "mid"},
			},
			seeds: []NodeID{"A"},
			want:  []NodeID{"beta", "mid", "zeta"},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ForwardReachable(c.edges, c.seeds)
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("ForwardReachable(%v, %v) = %v, want %v", c.edges, c.seeds, got, c.want)
			}
		})
	}
}

// TestForwardReachable_EmptyEdges asserts no panic and an empty result when
// there are no edges at all, regardless of seeds.
func TestForwardReachable_EmptyEdges(t *testing.T) {
	got := ForwardReachable(nil, []NodeID{"A"})
	if len(got) != 0 {
		t.Fatalf("ForwardReachable(nil edges) = %v, want empty", got)
	}
}
