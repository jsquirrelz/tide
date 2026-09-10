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

package v1alpha3

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// oversight_types.go declares the Oversight command surface (Phase 62
// OVR-01/OVR-02/OVR-03): the human's cull, rescope, and budget-allocation
// verbs as DECLARATIVE spec fields, not an imperative decision log or a
// stored verb queue. `tide cull`/`tide rescope`/`tide budget` are CLI
// patch-sugar over these fields — the controller reconciles off the
// marker's presence/shape, never off a recorded command. Evidence informs,
// the human decides (Oversight reframe doctrine); nothing here is an
// adaptive or auto-adjusting gate.

// CullMarker declares that a human has permanently ended the marked node's
// subtree (Phase 62 OVR-01). Presence alone is the signal — the controller
// reconciles the eager cascade (kill in-flight pods, mark transitive
// dependents Culled, refund allocated-minus-spent to the parent envelope)
// off this field, not off any recorded command.
//
// Irreversible once set (D-06): Culled is terminal, exactly like Failed.
// The per-spec CEL rule landed in Task 2 rejects both removing the marker
// and mutating it once present — a killed+refunded subtree cannot be
// silently resurrected. Recovery from a wrong cull is `tide rescope` on the
// parent (re-plans a fresh subtree through the descent gate), never an
// un-cull.
type CullMarker struct {
	// Reason is an optional operator note explaining the cull decision.
	// Free text, never interpreted by the controller.
	// +optional
	Reason string `json:"reason,omitempty"`

	// RequestedAt is when the operator set this marker. Combined with the
	// node's UID it forms the idempotency keys (CullCascadeKey/
	// CullRefundKey, Task 2) that make the cascade and refund fire exactly
	// once.
	RequestedAt metav1.Time `json:"requestedAt"`
}

// RescopeMarker declares that a human has revised the goal governing the
// marked node's subtree (Phase 62 OVR-02). The addressed node IS the
// rescope radius (D-62-01a): D-09 locks kind/name CLI addressing
// (`tide rescope milestone/7-foo`), so naming the node already names the
// blast radius — its own subtree. There is deliberately NO separate radius
// enum; that would be a new field with exactly one possible value, the dead
// -config class OVR-04 exists to delete.
//
// Goal text itself lives in the artifact the re-run planner reads (D-03) —
// MILESTONE.md section, phase brief, or PLAN.md, the same place the human
// already reviews at gates — never in this marker. This struct carries only
// the thin declarative signal the controller watches to trigger
// hold -> kill -> re-plan -> park.
type RescopeMarker struct {
	// Revision is the monotonically increasing invocation counter for this
	// node's rescope history. The per-spec CEL rule landed in Task 2
	// rejects a revision that moves backwards, so a stale replay cannot
	// re-trigger an already-applied hold/kill cycle.
	// +kubebuilder:validation:Minimum=1
	Revision int64 `json:"revision"`

	// Note is an optional operator note explaining the rescope. Free text,
	// never interpreted by the controller — the actual goal edit lives in
	// the artifact (D-03), not here.
	// +optional
	Note string `json:"note,omitempty"`

	// RequestedAt is when the operator set this marker.
	RequestedAt metav1.Time `json:"requestedAt"`
}

// BudgetEnvelope declares an optional per-node spend ceiling (Phase 62
// OVR-03). Envelopes are independent CEILINGS, not a partitioned budget
// (D-12b): children's envelopes may sum past the parent's or the project
// cap, and every dispatch checks the full ancestor chain — the tightest
// binds first. There is deliberately no cross-object sum validation (it
// cannot live in CEL, and it would race with concurrent edits).
//
// AllocatedCents is the only field: no rolling window (that stays a
// project-wide-only feature) and no spentCents mirror — subtree spend is
// DERIVED at read time against the shared ReservationStore (D-10), never
// cached here (PERSIST-02). Cents internally, USD at display, matching
// BudgetConfig's existing convention.
//
// SCOPE — an envelope meters LEAF EXECUTOR spend, not total subtree spend
// (WR-03). "Committed" is settled + reserved, where settled is the sum of
// descendant Task.Status.LoopStatus.CostCents (budget.SubtreeSettledCents)
// and reserved is those same Tasks' live ReservationStore entries. Two
// tiers of real spend are structurally invisible to that derivation:
//
//   - the VERIFY/PANEL/REDUCE tier — verifier Jobs, verify panels,
//     tournament panels, and judge-reduce roll their usage into
//     Project.Status.Budget.CostSpentCents via budget.RollUpUsage but never
//     into any Task leaf; only the three executor terminal branches commit
//     to LoopStatus.CostCents.
//   - LEVEL PLANNER spend — a Milestone/Phase/Plan/Project planner Job has
//     no Task leaf to attribute to at all.
//
// So an envelope always meters a SUBSET of what the project-wide cap sees,
// and on a verify-heavy or tournament-heavy run that subset can be a small
// fraction. This is a deliberate, recorded scope, not a silent discrepancy:
// closing it needs an attribution surface for level spend that no current
// field expresses and that `make verify-no-aggregates` forbids caching per
// node (tracked in the phase's deferred-items.md). Read an envelope as
// "cap the executor work under this node"; the project-wide BudgetConfig
// cap remains the only total-spend ceiling.
type BudgetEnvelope struct {
	// AllocatedCents is this node's LEAF-EXECUTOR spend ceiling in USD
	// cents — see the type doc's SCOPE note: verify/panel/reduce and level
	// planner spend are NOT metered against it. A breach parks exactly this
	// subtree (the scoped BudgetExhausted condition, mirroring the
	// project-wide BillingHalt/EvalBudgetHalt class) — it never blocks
	// dispatch elsewhere in the tree.
	// +kubebuilder:validation:Minimum=0
	AllocatedCents int64 `json:"allocatedCents"`
}
