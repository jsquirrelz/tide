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
