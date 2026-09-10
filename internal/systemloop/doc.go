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

// Package systemloop implements the System loop's eval-gated promotion
// machinery — SYS-01 (candidate-vs-baseline evidence packet parked at the
// existing approval gate), SYS-03 (structural anti-gaming manifest
// intersection), and SYS-04 (a capped eval-budget pool distinct from
// production spend). It is the runtime layer beside internal/eval, not a
// growth of internal/eval's package.
//
// Import boundary — the INVERSE of internal/eval/doc.go's firewall. This
// package freely imports:
//   - api/v1alpha3                     (SystemCandidate/SystemExperiment
//     types, Conditions, BudgetConfig)
//   - internal/gates                   (CheckApprove/ConsumeApprove, level="system")
//   - internal/budget                  (a SECOND, independent
//     ReservationStore instance for eval spend — never the Project's
//     production store)
//   - internal/owner                   (LabelProject filtering)
//   - internal/finalizer
//   - internal/dispatch/podjob
//   - internal/credproxy
//   - pkg/dispatch
//
// This package MUST NOT import internal/eval, and internal/eval MUST NOT
// import this package. internal/eval is the offline, deterministic CI
// regression layer (template-byte ratchets, golden-file prompt render
// checks) invoked by `go test ./internal/eval/...` and `make eval`; its own
// doc.go documents an import-boundary firewall against internal/controller,
// internal/budget, internal/metrics, and api/v1alpha3 specifically to avoid
// an import cycle (controller -> subagent -> eval). internal/systemloop is a
// real K8s CRD/controller subsystem sitting beside that offline harness, not
// an extension of its package — "extends internal/eval's reach/purpose" does
// not mean "extends internal/eval's package" (RESEARCH.md Pitfall 2).
//
// ConditionEvalBudgetHalt (SYS-04) is deliberately NOT part of
// internal/controller/dispatch_helpers.go's checkDispatchHolds. That
// function is the shared dispatch-hold chokepoint for BillingHalt,
// FailureHalt, and VerifyHalt across every planner-tier reconciler and
// TaskReconciler; folding the eval-budget halt in would stop PRODUCTION
// dispatch whenever the (unrelated) eval-budget pool is exhausted, violating
// SC4's "exhausting it halts experiments without touching production
// dispatch." A future refactor that "cleans up" this divergence by adding
// ConditionEvalBudgetHalt to checkDispatchHolds is a regression, not a
// simplification (RESEARCH.md Pitfall 1; api/v1alpha3/shared_types.go's own
// doc comment on the constant repeats this warning). checkDispatchHolds must
// stay off-limits to this condition; the SystemExperiment controller's own
// dispatch path is the sole check/set/clear site.
package systemloop
