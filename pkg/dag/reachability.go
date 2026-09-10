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

import "sort"

// ForwardReachable returns every node transitively DEPENDENT ON at least one
// seed — the forward transitive closure over edges, starting from seeds.
//
// Edge direction semantics match ComputeWaves: Edge{From: A, To: B} means "A
// must complete before B", i.e. B depends on A. So a node reachable by
// following edges FORWARD from a seed A (A->x, x->y, ...) is exactly the set
// of nodes transitively dependent on A. Seeds themselves are excluded from
// the result, even when another seed's forward walk reaches them.
//
// Complexity: O(V + E) — a single breadth-first walk over the adjacency map
// built from edges. Per the spec's "derived on every reconcile, never
// cached" principle (matching ComputeWaves), callers re-derive this on
// demand rather than persisting the result.
//
// The output is sorted lexicographically for deterministic logging and
// testing. A cyclic edge list does not hang the walk — a visited set means
// every node is enqueued at most once.
func ForwardReachable(edges []Edge, seeds []NodeID) []NodeID {
	if len(seeds) == 0 {
		return nil
	}

	succ := make(map[NodeID][]NodeID, len(edges))
	for _, e := range edges {
		succ[e.From] = append(succ[e.From], e.To)
	}

	visited := make(map[NodeID]struct{}, len(seeds))
	for _, s := range seeds {
		visited[s] = struct{}{}
	}

	var out []NodeID
	queue := append([]NodeID{}, seeds...)
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		for _, next := range succ[n] {
			if _, ok := visited[next]; ok {
				continue
			}
			visited[next] = struct{}{}
			out = append(out, next)
			queue = append(queue, next)
		}
	}

	sort.Strings(out)
	return out
}
