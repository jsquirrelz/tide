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

// verify_panel_test.go — Phase 58 FAN-03 coverage for reduceGateDecisions,
// mirroring tidepool_test.go's Part A plain-Go *testing.T style (fast
// pure-function tests, no fake client/envtest needed since the K decisions
// are already in-hand Go values by the time reduceGateDecisions runs).
package controller

import (
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

func approvedDecision(findings ...pkgdispatch.Finding) pkgdispatch.GateDecision {
	return pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictApproved, Findings: findings}
}

func repairableDecision(findings ...pkgdispatch.Finding) pkgdispatch.GateDecision {
	return pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictRepairable, Findings: findings}
}

func blockedDecision(findings ...pkgdispatch.Finding) pkgdispatch.GateDecision {
	return pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictBlocked, Findings: findings}
}

func TestReduceGateDecisions_Dominance_AnyBlockedWins(t *testing.T) {
	blockedFinding := pkgdispatch.Finding{Dimension: "security", Severity: "blocker", Evidence: "seat-2 flagged an injection risk"}
	decisions := []pkgdispatch.GateDecision{
		approvedDecision(),
		approvedDecision(),
		blockedDecision(blockedFinding),
	}

	got := reduceGateDecisions(decisions, pkgdispatch.ReducePanelStrategyDominance, 2)

	if got.Verdict != pkgdispatch.VerdictBlocked {
		t.Fatalf("Verdict = %q, want BLOCKED (any BLOCKED seat dominates)", got.Verdict)
	}
	if len(got.Findings) != 1 || got.Findings[0] != blockedFinding {
		t.Errorf("Findings = %+v, want the dissenting seat's finding preserved", got.Findings)
	}
}

func TestReduceGateDecisions_Dominance_RepairableBeatsApproved(t *testing.T) {
	decisions := []pkgdispatch.GateDecision{
		approvedDecision(),
		repairableDecision(pkgdispatch.Finding{Dimension: "test-coverage", Severity: "advisory"}),
	}

	got := reduceGateDecisions(decisions, pkgdispatch.ReducePanelStrategyDominance, 1)

	if got.Verdict != pkgdispatch.VerdictRepairable {
		t.Fatalf("Verdict = %q, want REPAIRABLE (any REPAIRABLE beats APPROVED, no BLOCKED present)", got.Verdict)
	}
}

func TestReduceGateDecisions_Quorum_MeetsThreshold(t *testing.T) {
	decisions := []pkgdispatch.GateDecision{
		approvedDecision(),
		approvedDecision(),
		repairableDecision(),
	}

	got := reduceGateDecisions(decisions, pkgdispatch.ReducePanelStrategyQuorum, 2)

	if got.Verdict != pkgdispatch.VerdictApproved {
		t.Fatalf("Verdict = %q, want APPROVED (2/3 seats APPROVED meets minSuccess=2)", got.Verdict)
	}
}

func TestReduceGateDecisions_Quorum_BelowThreshold_FailsClosed(t *testing.T) {
	decisions := []pkgdispatch.GateDecision{
		approvedDecision(),
		repairableDecision(),
		blockedDecision(),
	}

	got := reduceGateDecisions(decisions, pkgdispatch.ReducePanelStrategyQuorum, 3)

	if got.Verdict == pkgdispatch.VerdictApproved {
		t.Fatalf("Verdict = APPROVED, want a non-approved verdict below quorum (1/3 < minSuccess=3, fail-closed)")
	}
	if got.Verdict != pkgdispatch.VerdictBlocked {
		t.Errorf("Verdict = %q, want BLOCKED (worst verdict present among the three)", got.Verdict)
	}
}

// TestReduceGateDecisions_FindingsUnion_AllKPreserved is the plan's own
// acceptance scenario: a 2-APPROVED/1-BLOCKED set folds to APPROVED under
// quorum(minSuccess=2) yet the BLOCKED seat's finding survives the union —
// and the SAME three decisions fold to BLOCKED under dominance, proving the
// two strategies diverge on identical input exactly as designed.
func TestReduceGateDecisions_FindingsUnion_AllKPreserved(t *testing.T) {
	dissentFinding := pkgdispatch.Finding{Dimension: "correctness", Severity: "blocker", Evidence: "seat-2 found a real bug the other two missed"}
	decisions := []pkgdispatch.GateDecision{
		approvedDecision(pkgdispatch.Finding{Dimension: "style", Severity: "advisory"}),
		approvedDecision(),
		blockedDecision(dissentFinding),
	}

	quorum := reduceGateDecisions(decisions, pkgdispatch.ReducePanelStrategyQuorum, 2)
	if quorum.Verdict != pkgdispatch.VerdictApproved {
		t.Fatalf("quorum Verdict = %q, want APPROVED (2/3 seats APPROVED meets minSuccess=2)", quorum.Verdict)
	}
	if len(quorum.Findings) != 2 {
		t.Fatalf("quorum Findings has %d entries, want 2 (union of all 3 seats' findings, one seat empty)", len(quorum.Findings))
	}
	found := false
	for _, f := range quorum.Findings {
		if f == dissentFinding {
			found = true
		}
	}
	if !found {
		t.Errorf("quorum Findings = %+v, want the dissenting BLOCKED seat's finding preserved on convergence", quorum.Findings)
	}

	dominance := reduceGateDecisions(decisions, pkgdispatch.ReducePanelStrategyDominance, 2)
	if dominance.Verdict != pkgdispatch.VerdictBlocked {
		t.Fatalf("dominance Verdict = %q, want BLOCKED (same 3 decisions, dominance strategy)", dominance.Verdict)
	}
}

func TestReduceGateDecisions_UnknownStrategy_Blocked(t *testing.T) {
	decisions := []pkgdispatch.GateDecision{approvedDecision(), approvedDecision()}

	got := reduceGateDecisions(decisions, "judge", 1)

	if got.Verdict != pkgdispatch.VerdictBlocked {
		t.Fatalf("Verdict = %q, want BLOCKED (unknown strategy fails closed, mirrors dispatchTidepoolReduce's default case)", got.Verdict)
	}
	if got.Summary == "" {
		t.Error("Summary is empty, want it to name the unknown strategy")
	}
}

func TestReduceGateDecisions_EmptyDecisions_Blocked(t *testing.T) {
	got := reduceGateDecisions(nil, pkgdispatch.ReducePanelStrategyDominance, 1)

	if got.Verdict != pkgdispatch.VerdictBlocked {
		t.Fatalf("Verdict = %q, want BLOCKED (zero decisions present is never a false APPROVED)", got.Verdict)
	}
}

// TestReduceGateDecisions_NonCanonicalVerdict_NeverApproved is audit item
// F1's defense-in-depth fold invariant: a decision carrying a non-canonical
// Verdict string (pkgdispatch.Verdict("approved"), lowercase — distinct
// from the canonical VerdictApproved constant "APPROVED") must never fold
// to APPROVED under either strategy reduceGateDecisions actually dispatches
// on. Both dominanceVerdict and worstVerdict compare only against
// VerdictBlocked/VerdictRepairable, so a value matching neither previously
// fell through as an implicit approved-equivalent default — this pins that
// it no longer does, for either fold path.
//
// "worst" is NOT a third selectable strategy: worstVerdict is an internal
// helper reachable only through quorumVerdict's below-threshold branch. It
// is covered here via a minSuccess greater than the number of
// canonically-APPROVED decisions present, not by naming a "worst" strategy
// string (which the switch would route to its unknown-strategy default and
// prove nothing about worstVerdict).
func TestReduceGateDecisions_NonCanonicalVerdict_NeverApproved(t *testing.T) {
	nonCanonical := pkgdispatch.GateDecision{Verdict: pkgdispatch.Verdict("approved")}
	decisions := []pkgdispatch.GateDecision{nonCanonical, approvedDecision()}

	t.Run("dominance", func(t *testing.T) {
		got := reduceGateDecisions(decisions, pkgdispatch.ReducePanelStrategyDominance, 1)
		if got.Verdict == pkgdispatch.VerdictApproved {
			t.Fatalf("dominance Verdict = APPROVED, want the non-canonical seat to never launder into an approved fold")
		}
	})

	t.Run("quorum below threshold exercises worstVerdict", func(t *testing.T) {
		// Only 1 of the 2 decisions is canonically APPROVED; minSuccess=2 is
		// higher, so quorumVerdict falls through to its below-threshold
		// worstVerdict branch.
		got := reduceGateDecisions(decisions, pkgdispatch.ReducePanelStrategyQuorum, 2)
		if got.Verdict == pkgdispatch.VerdictApproved {
			t.Fatalf("quorum (below threshold) Verdict = APPROVED, want the non-canonical seat to never launder into an approved fold via worstVerdict")
		}
	})
}

// ---------- Phase 58 code review WR-02: panel seat Usage roll-up + ----------
// ---------- representative-Job failure-classification zeroing ----------

// TestSumPanelUsage_SumsAcrossSeats proves the panel consume path's Usage
// roll-up folds every seat's real spend, not the always-zero synthesized
// envelope the k<=1 path never produces (backend.go's "ExitCode/Reason/
// Usage share JSON keys across both types" comment) — before this, a
// panel's K seats' real token spend was structurally invisible to
// settleVerifierSpend's budget roll-up.
func TestSumPanelUsage_SumsAcrossSeats(t *testing.T) {
	results := []podjob.PanelSeatResult{
		{Usage: pkgdispatch.Usage{InputTokens: 100, OutputTokens: 50, EstimatedCostCents: 3, CacheSavingsCents: 1, CacheReadTokens: 5, CacheCreationTokens: 2, Iterations: 2}},
		{Usage: pkgdispatch.Usage{InputTokens: 200, OutputTokens: 75, EstimatedCostCents: 5, PricingFallbackModel: "claude-x", Iterations: 3}},
		{Usage: pkgdispatch.Usage{InputTokens: 150, OutputTokens: 60, EstimatedCostCents: 4, Iterations: 1}},
	}

	got := sumPanelUsage(results)

	if got.InputTokens != 450 {
		t.Errorf("InputTokens = %d, want 450 (sum of all 3 seats)", got.InputTokens)
	}
	if got.OutputTokens != 185 {
		t.Errorf("OutputTokens = %d, want 185", got.OutputTokens)
	}
	if got.EstimatedCostCents != 12 {
		t.Errorf("EstimatedCostCents = %d, want 12 (3+5+4) — the K seats' real spend must roll up, not vanish as zero", got.EstimatedCostCents)
	}
	if got.CacheSavingsCents != 1 || got.CacheReadTokens != 5 || got.CacheCreationTokens != 2 {
		t.Errorf("cache fields = %+v, want the single non-zero seat's values summed through", got)
	}
	if got.Iterations != 6 {
		t.Errorf("Iterations = %d, want 6 (2+3+1)", got.Iterations)
	}
	if got.PricingFallbackModel != "claude-x" {
		t.Errorf("PricingFallbackModel = %q, want %q (first non-empty seat value — not a summable quantity)", got.PricingFallbackModel, "claude-x")
	}
}

func TestSumPanelUsage_Empty(t *testing.T) {
	got := sumPanelUsage(nil)
	if got != (pkgdispatch.Usage{}) {
		t.Errorf("sumPanelUsage(nil) = %+v, want the zero value", got)
	}
}

// dummySeatJob builds a *batchv1.Job carrying a JobFailed/DeadlineExceeded
// condition — the shape a wall-clock-capped verify-panel seat Job has.
func dummySeatJob() *batchv1.Job {
	return &batchv1.Job{
		Status: batchv1.JobStatus{
			Conditions: []batchv1.JobCondition{
				{Type: batchv1.JobFailed, Status: corev1.ConditionTrue, Reason: jobReasonDeadlineExceeded},
			},
		},
	}
}

// TestSynthesizePanelTerminalEnvelope_ClearsDeadSeatClassificationOnApproved
// proves an APPROVED panel reduce never inherits a nondeterministically-
// chosen representative seat Job's own failure classification —
// checkVerifyingPanelState hands handleVerifierCompletion "a representative
// terminal seat Job" (task_controller.go) purely for span-parenting
// metadata, picked by List order, not by relevance to the reduce's own
// outcome. Before this fix, a Task could markVerifiedSucceeded while its
// recorded envelope carried TerminalReason=cap_exceeded from a dead SIBLING
// seat.
func TestSynthesizePanelTerminalEnvelope_ClearsDeadSeatClassificationOnApproved(t *testing.T) {
	task := &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{UID: "task-uid-panel-classify-approved"}}
	reduced := pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictApproved, Summary: "panel reduce (dominance): 3/3 seats APPROVED -> APPROVED"}

	out := synthesizePanelTerminalEnvelope(task, dummySeatJob(), reduced, pkgdispatch.Usage{})

	if out.TerminalReason != "" {
		t.Errorf("TerminalReason = %q, want empty — an APPROVED panel reduce must never inherit the representative seat Job's own DeadlineExceeded classification", out.TerminalReason)
	}
	if out.Reason != "" {
		t.Errorf("Reason = %q, want empty", out.Reason)
	}
	if out.Verdict == nil || out.Verdict.Verdict != pkgdispatch.VerdictApproved {
		t.Errorf("Verdict = %+v, want the reduced APPROVED decision carried through", out.Verdict)
	}
}

// TestSynthesizePanelTerminalEnvelope_PreservesClassificationOnNonApproved
// proves the representative Job's real failure classification is preserved
// on a non-APPROVED reduce — the zeroing is scoped to the APPROVED success
// path only; it must never mask a genuine dispatch-level failure signal on
// a REPAIRABLE/BLOCKED outcome.
func TestSynthesizePanelTerminalEnvelope_PreservesClassificationOnNonApproved(t *testing.T) {
	task := &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{UID: "task-uid-panel-classify-blocked"}}
	reduced := pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictBlocked, Summary: "panel reduce: 1/3 seats APPROVED -> BLOCKED"}

	out := synthesizePanelTerminalEnvelope(task, dummySeatJob(), reduced, pkgdispatch.Usage{})

	if out.TerminalReason != pkgdispatch.TerminalReasonCapExceeded {
		t.Errorf("TerminalReason = %q, want %q on a non-APPROVED reduce (a real failure classification is legitimate signal here)", out.TerminalReason, pkgdispatch.TerminalReasonCapExceeded)
	}
}

// TestSynthesizePanelTerminalEnvelope_CarriesSummedUsage proves the
// synthesized envelope carries the summed Usage settleVerifierSpend rolls
// up, not the always-zero value synthesizeNoEnvelopeOut alone produces.
func TestSynthesizePanelTerminalEnvelope_CarriesSummedUsage(t *testing.T) {
	task := &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{UID: "task-uid-panel-usage"}}
	reduced := pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictApproved}
	usage := pkgdispatch.Usage{InputTokens: 300, OutputTokens: 120, EstimatedCostCents: 9}

	out := synthesizePanelTerminalEnvelope(task, dummySeatJob(), reduced, usage)

	if out.Usage != usage {
		t.Errorf("Usage = %+v, want the summed panel usage %+v carried through", out.Usage, usage)
	}
}
