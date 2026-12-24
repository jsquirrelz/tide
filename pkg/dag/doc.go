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

// Package dag is a pure-Go, stdlib-only implementation of Kahn's algorithm
// in layered form. internal/stage uses it to reject cycles in Stage and Task
// dependency graphs and to derive execution waves: each wave is a set of
// nodes whose dependencies all lie in earlier waves, so its members may run
// in parallel. Waves are derived on demand, never stored.
//
// Per DAG-05, this package MUST NOT import:
//   - k8s.io/*       (any)
//   - sigs.k8s.io/*  (any)
//   - github.com/anthropics/* (any)
//
// Enforced by the `make verify-dag-imports` Makefile target wired into CI.
//
// Worked example (DAG-04 regression fixture, matches README.md spec):
//
//	Nodes: alpha,beta,gamma,delta,epsilon,zeta,eta,theta
//	Edges: alpha->delta, beta->delta, gamma->eta, zeta->eta,
//	       delta->epsilon, eta->theta
//	Waves: [{alpha,beta,gamma,zeta}, {delta,eta}, {epsilon,theta}]
//
// Complexity: O(V + E) — re-derived on every reconcile per the spec's
// "schedule is derived, not cached" principle.
package dag
