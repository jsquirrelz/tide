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

package dispatch

import (
	"encoding/json"
	"fmt"
)

// ReduceGateDecisions folds K independent verifier seats' GateDecisions
// into ONE, per strategy (ReducePanelStrategyDominance or
// ReducePanelStrategyQuorum):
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
func ReduceGateDecisions(decisions []GateDecision, strategy string, minSuccess int) GateDecision {
	if len(decisions) == 0 {
		return GateDecision{
			Verdict: VerdictBlocked,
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
	canonicalDecisions := make([]GateDecision, len(decisions))
	for i, d := range decisions {
		raw, err := json.Marshal(d)
		if err != nil {
			d.Verdict = VerdictBlocked
		} else {
			d.Verdict = ClassifyVerdict(raw)
		}
		canonicalDecisions[i] = d
	}

	switch strategy {
	case ReducePanelStrategyDominance:
		return mergePanel(dominanceVerdict(canonicalDecisions), strategy, canonicalDecisions)
	case ReducePanelStrategyQuorum:
		return mergePanel(quorumVerdict(canonicalDecisions, minSuccess), strategy, canonicalDecisions)
	default:
		return GateDecision{
			Verdict: VerdictBlocked,
			Summary: fmt.Sprintf("panel reduce: unknown reduce strategy %q (fail-closed)", strategy),
		}
	}
}

// dominanceVerdict generalizes hasDeterministicFailure's (task_controller.go)
// single-judge dominance idea across K judges: any BLOCKED seat dominates
// outright; else any REPAIRABLE seat beats APPROVED; else all APPROVED.
func dominanceVerdict(decisions []GateDecision) Verdict {
	sawRepairable := false
	for _, d := range decisions {
		if d.Verdict == VerdictBlocked {
			return VerdictBlocked
		}
		if d.Verdict == VerdictRepairable {
			sawRepairable = true
		}
	}
	if sawRepairable {
		return VerdictRepairable
	}
	return VerdictApproved
}

// quorumVerdict generalizes countQuorumApprovals' (tidepool.go) vote-
// counting logic with the Task-CR indirection removed: it counts
// d.Verdict == APPROVED directly over the in-hand decisions slice. At least
// minSuccess approvals -> APPROVED; otherwise the fold fails closed to the
// worst verdict present, never collapsing to APPROVED below quorum.
func quorumVerdict(decisions []GateDecision, minSuccess int) Verdict {
	approvals := 0
	for _, d := range decisions {
		if d.Verdict == VerdictApproved {
			approvals++
		}
	}
	if approvals >= minSuccess {
		return VerdictApproved
	}
	return worstVerdict(decisions)
}

// worstVerdict returns the worst (least-approved) verdict present among
// decisions: BLOCKED > REPAIRABLE > APPROVED.
func worstVerdict(decisions []GateDecision) Verdict {
	worst := VerdictApproved
	for _, d := range decisions {
		if d.Verdict == VerdictBlocked {
			return VerdictBlocked
		}
		if d.Verdict == VerdictRepairable {
			worst = VerdictRepairable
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
func mergePanel(verdict Verdict, strategy string, decisions []GateDecision) GateDecision {
	return GateDecision{
		Verdict:  verdict,
		Summary:  summarizePanel(verdict, strategy, decisions),
		Findings: unionFindings(decisions),
	}
}

// summarizePanel renders a short human-readable rollup naming the strategy
// and the vote tally (e.g. "panel reduce (quorum): 2/3 seats APPROVED ->
// APPROVED").
func summarizePanel(verdict Verdict, strategy string, decisions []GateDecision) string {
	approvals := 0
	for _, d := range decisions {
		if d.Verdict == VerdictApproved {
			approvals++
		}
	}
	return fmt.Sprintf("panel reduce (%s): %d/%d seats APPROVED -> %s", strategy, approvals, len(decisions), verdict)
}

// unionFindings merges every decision's Findings, in seat order. This is a
// union of REPORTS, not a dedup by content — two independent judges
// reporting the SAME real issue is itself corroborating signal, not
// redundancy to collapse.
func unionFindings(decisions []GateDecision) []Finding {
	var all []Finding
	for _, d := range decisions {
		all = append(all, d.Findings...)
	}
	return all
}
