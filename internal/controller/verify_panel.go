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

// verify_panel.go — Phase 58 FAN-03 adversarial-verification judge-panel
// reduce:
//
//  1. reduceGateDecisions — the deterministic (in-controller, non-billable)
//     K->1 fold of K independent verifier seats' GateDecisions into ONE,
//     under the dominance or quorum strategy.
//  2. dominanceVerdict / quorumVerdict — the per-strategy verdict logic,
//     each a straight generalization of an EXISTING single-instance
//     primitive from "one" to "K": dominanceVerdict generalizes
//     hasDeterministicFailure (task_controller.go, "a red gate-command
//     Finding dominates even a top-level APPROVED verdict") across K
//     judges' Verdict values; quorumVerdict generalizes countQuorumApprovals
//     (tidepool.go) with the Task-CR indirection removed — voting directly
//     over the K in-hand GateDecision.Verdict values already in hand,
//     rather than reading them back off sibling Tasks' Status.
//  3. mergePanel / unionFindings — the merge step that ALWAYS unions
//     Findings across ALL K decisions, in every branch. This is the
//     load-bearing coverage-not-conservatism guarantee (T-58-02): a
//     dissenting seat's finding must survive the fold so the EXISTING
//     post-reduce hasDeterministicFailure check can still see a
//     gate-command blocker, and so the panel's adversarial signal is never
//     silently discarded the moment the panel converges.
//
// Structurally SEPARATE from tidepool.go, on purpose. tidepool.go's
// convergence semantics are PRODUCT-DIVERGING: K sibling Task CRs each
// independently attempt the SAME work, and D-07/D-A4's winner-carry
// machinery picks ONE winning branch to carry forward. A judge panel is
// OPINION-CONVERGING: there is only ONE product (the executor's
// already-completed artifact) and K judges' opinions ABOUT it — there is no
// winning branch to carry, only a vote to fold into one GateDecision.
// Forcing tidepool.go's Task-CR-indirected readiness/quorum machinery onto
// this shape would mean inventing a synthetic no-op sibling Task per seat
// just to hang a verdict off it; reduceGateDecisions instead operates
// directly on the K GateDecision Go values already in hand by the time a
// caller has read back all K seats' termination envelopes — no CRD
// read-back, no Task-CR fan-out at all.
package controller

import (
	"encoding/json"
	"fmt"

	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// reduceGateDecisions folds K independent verifier seats' GateDecisions
// into ONE, per strategy (pkgdispatch.ReducePanelStrategyDominance or
// pkgdispatch.ReducePanelStrategyQuorum):
//
//   - dominance: any BLOCKED decision dominates -> BLOCKED; else any
//     REPAIRABLE decision dominates -> REPAIRABLE; else all APPROVED ->
//     APPROVED.
//   - quorum: >= minSuccess APPROVED decisions -> APPROVED; below quorum
//     NEVER collapses to APPROVED (fail-closed) -> the worst verdict
//     present (BLOCKED > REPAIRABLE > APPROVED).
//
// Both strategies ALWAYS set the result's Findings to the union of every
// decision's Findings (mergePanel) — a dissenting seat's evidence is never
// dropped on convergence.
//
// An empty decisions slice or an unknown strategy both fail closed to
// BLOCKED without unioning findings (there is nothing to union, and an
// unknown strategy mirrors dispatchTidepoolReduce's own default case,
// tidepool.go) — a zero-seat reduce or a misconfigured strategy is never a
// false APPROVED.
func reduceGateDecisions(decisions []pkgdispatch.GateDecision, strategy string, minSuccess int) pkgdispatch.GateDecision {
	if len(decisions) == 0 {
		return pkgdispatch.GateDecision{
			Verdict: pkgdispatch.VerdictBlocked,
			Summary: "panel reduce: zero decisions present (fail-closed)",
		}
	}

	// F1 (second instance, code review 2026-08-13): re-derive every
	// decision's Verdict through the canonical fail-closed ClassifyVerdict
	// before folding. Without this, a non-canonical wire string (matching
	// neither == VerdictBlocked nor == VerdictRepairable) falls through
	// dominanceVerdict's and worstVerdict's exhaustive-elimination
	// comparisons as an implicit approved-equivalent default — laundering it
	// into APPROVED. Classifying once, here, at the fold's entry closes both
	// paths at the source instead of special-casing the string in each fold.
	canonicalDecisions := make([]pkgdispatch.GateDecision, len(decisions))
	for i, d := range decisions {
		raw, err := json.Marshal(d)
		if err != nil {
			d.Verdict = pkgdispatch.VerdictBlocked
		} else {
			d.Verdict = pkgdispatch.ClassifyVerdict(raw)
		}
		canonicalDecisions[i] = d
	}

	switch strategy {
	case pkgdispatch.ReducePanelStrategyDominance:
		return mergePanel(dominanceVerdict(canonicalDecisions), strategy, canonicalDecisions)
	case pkgdispatch.ReducePanelStrategyQuorum:
		return mergePanel(quorumVerdict(canonicalDecisions, minSuccess), strategy, canonicalDecisions)
	default:
		return pkgdispatch.GateDecision{
			Verdict: pkgdispatch.VerdictBlocked,
			Summary: fmt.Sprintf("panel reduce: unknown reduce strategy %q (fail-closed)", strategy),
		}
	}
}

// dominanceVerdict generalizes hasDeterministicFailure's (task_controller.go)
// single-judge dominance idea across K judges: any BLOCKED seat dominates
// outright; else any REPAIRABLE seat beats APPROVED; else all APPROVED.
func dominanceVerdict(decisions []pkgdispatch.GateDecision) pkgdispatch.Verdict {
	sawRepairable := false
	for _, d := range decisions {
		if d.Verdict == pkgdispatch.VerdictBlocked {
			return pkgdispatch.VerdictBlocked
		}
		if d.Verdict == pkgdispatch.VerdictRepairable {
			sawRepairable = true
		}
	}
	if sawRepairable {
		return pkgdispatch.VerdictRepairable
	}
	return pkgdispatch.VerdictApproved
}

// quorumVerdict generalizes countQuorumApprovals' (tidepool.go) vote-
// counting logic with the Task-CR indirection removed: it counts
// d.Verdict == APPROVED directly over the in-hand decisions slice. At least
// minSuccess approvals -> APPROVED; otherwise the fold fails closed to the
// worst verdict present, never collapsing to APPROVED below quorum.
func quorumVerdict(decisions []pkgdispatch.GateDecision, minSuccess int) pkgdispatch.Verdict {
	approvals := 0
	for _, d := range decisions {
		if d.Verdict == pkgdispatch.VerdictApproved {
			approvals++
		}
	}
	if approvals >= minSuccess {
		return pkgdispatch.VerdictApproved
	}
	return worstVerdict(decisions)
}

// worstVerdict returns the worst (least-approved) verdict present among
// decisions: BLOCKED > REPAIRABLE > APPROVED.
func worstVerdict(decisions []pkgdispatch.GateDecision) pkgdispatch.Verdict {
	worst := pkgdispatch.VerdictApproved
	for _, d := range decisions {
		if d.Verdict == pkgdispatch.VerdictBlocked {
			return pkgdispatch.VerdictBlocked
		}
		if d.Verdict == pkgdispatch.VerdictRepairable {
			worst = pkgdispatch.VerdictRepairable
		}
	}
	return worst
}

// mergePanel builds the reduced GateDecision for verdict under strategy,
// ALWAYS setting Findings to unionFindings(decisions) — the load-bearing
// coverage-not-conservatism guarantee (T-58-02): a dissenting seat's
// finding must survive the fold regardless of which verdict wins, so the
// EXISTING post-reduce hasDeterministicFailure check (task_controller.go)
// can still see a gate-command blocker even when the panel converges on
// APPROVED.
func mergePanel(verdict pkgdispatch.Verdict, strategy string, decisions []pkgdispatch.GateDecision) pkgdispatch.GateDecision {
	return pkgdispatch.GateDecision{
		Verdict:  verdict,
		Summary:  summarizePanel(verdict, strategy, decisions),
		Findings: unionFindings(decisions),
	}
}

// summarizePanel renders a short human-readable rollup naming the strategy
// and the vote tally (e.g. "panel reduce (quorum): 2/3 seats APPROVED ->
// APPROVED").
func summarizePanel(verdict pkgdispatch.Verdict, strategy string, decisions []pkgdispatch.GateDecision) string {
	approvals := 0
	for _, d := range decisions {
		if d.Verdict == pkgdispatch.VerdictApproved {
			approvals++
		}
	}
	return fmt.Sprintf("panel reduce (%s): %d/%d seats APPROVED -> %s", strategy, approvals, len(decisions), verdict)
}

// unionFindings merges every decision's Findings, in seat order. This is a
// union of REPORTS, not a dedup by content — two independent judges
// reporting the SAME real issue is itself corroborating signal, not
// redundancy to collapse.
func unionFindings(decisions []pkgdispatch.GateDecision) []pkgdispatch.Finding {
	var all []pkgdispatch.Finding
	for _, d := range decisions {
		all = append(all, d.Findings...)
	}
	return all
}
