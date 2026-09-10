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

// tournament.go — Phase 61 FAN-05 tournament-selection reduce: the judging +
// budget + staging spine for the cost-gated bracket-selection reduce
// strategy. Bracket (O(n)) not round-robin: N candidates, each judged by an
// independent K-seat panel (N*K verifier Jobs total), zero head-to-head
// comparison Job ever dispatched (D-01). This file composes THREE existing,
// unmodified mechanisms rather than inventing a new one:
//
//  1. Per-candidate K-panel dispatch — Phase 59's dispatchTidepoolFilter
//     per-candidate loop (task_controller.go) composed with Phase 58's
//     dispatchVerifyPanel per-seat loop (task_controller.go) —
//     dispatchTournamentPanel below.
//  2. Per-candidate K-seat verdict fold — Phase 58's reduceGateDecisions
//     (verify_panel.go), reused UNMODIFIED, called once per candidate —
//     collectTournamentDecisions below.
//  3. Deterministic rank/tie-break — Phase 59's filterCandidateScore/
//     filterTidepoolIndex (tidepool.go), reused UNMODIFIED, generalized from
//     pickFilterWinner's single-winner selection to a ranked list so
//     runner-ups are recoverable as graft material — rankTournamentCandidates
//     below.
//
// The orchestration (dispatchTournamentReduce) runs generation (already
// dispatched by the ordinary rung-planner path before this reduce ever
// becomes ready) -> panel -> collect -> rank, then PARKS at the merge seam
// (ensureTournamentMerge) — this file is green through ranking; the merge
// stage (the "+1" in N*(1+K)+1) is plan 61-04.
package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/credproxy"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/owner"
	"github.com/jsquirrelz/tide/internal/subagent/common"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

// dispatchTournamentReduce executes the tournament reduce CR's convergence
// once checkTidepoolReduceReadiness has determined ready=true (every
// candidate sibling has reached a terminal phase). Mirrors
// dispatchTidepoolFilter's return shape exactly.
//
// Orchestration: (1) resolve the seam level from Spec.Tidepool.Rung and the
// K-seat panel from Deps.TournamentDefaults; (2) CR-03/61-18 WR-02: if the
// panel already landed for this attempt (TournamentPanelLandedUID matches —
// ALONE, independent of whether settlement has run), reconstruct BOTH the
// fold and its summed usage from durable persisted state and skip straight
// to ranking — never re-dispatching the whole N*K panel just because a seat
// Job's TTL-GC'd out from under a later reconcile mid-merge, and never
// re-billing the panel on a reconcile that lands after a manager crash
// between the panel-landed and settlement markers; otherwise dispatch the
// N*K panel (dispatchTournamentPanel), park until every candidate's K seats
// are terminal, fold each candidate's K seats into one GateDecision
// (collectTournamentDecisions), and persist the panel-landed marker
// alongside the fold and its usage; (3) rank the floor-clearers
// (rankTournamentCandidates); (4) a zero-clear round routes STRAIGHT to the
// seam's onExhaustion terminal (routeTournamentZeroClear below) — a
// tournament round has NO regeneration lap, so it never silently re-runs as
// a filter round the operator did not opt into (WR-01, D-04, D-12), never a
// false Succeeded finalize; (5) a non-empty winner+graft set PARKS at the
// merge seam (ensureTournamentMerge) — plan 61-04 fills it.
func (r *TaskReconciler) dispatchTournamentReduce(ctx context.Context, task *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project, siblings []tideprojectv1alpha3.Task) (taskGateResult, error) {
	logger := logf.FromContext(ctx)
	level := task.Spec.Tidepool.Rung
	seats := r.resolveTournamentPanelSeats(project, level)

	// attemptKey is the SAME settle-key idiom the settlement marker below
	// already uses ("{taskUID}-{attempt}") — a genuine re-generation lap (a
	// fresh Attempt) re-runs the panel legitimately; a mid-merge reconcile
	// of the SAME attempt short-circuits.
	attemptKey := fmt.Sprintf("%s-%d", task.UID, task.Status.Attempt)
	panelLanded := task.Status.TournamentPanelLandedUID == attemptKey
	alreadySettled := task.Status.TidepoolWinnerSettledUID == attemptKey

	var decisions map[string]pkgdispatch.GateDecision
	var usage pkgdispatch.Usage

	if panelLanded {
		// CR-03 matched-marker path, generalized by Phase 61 61-18 WR-02 to
		// gate on TournamentPanelLandedUID ALONE: the panel landed for this
		// exact attempt on an earlier reconcile — reconstruct BOTH the rank
		// input (decisions) and the round's real spend (usage) from durable
		// persisted state, never re-reading (or re-dispatching) the panel's
		// own seat Jobs. TournamentPanelLandedUID and TidepoolWinnerSettledUID
		// are deliberately INDEPENDENT markers — landing gates the panel,
		// settlement (below) gates the budget roll-up/metrics — which is
		// exactly what makes a manager crash between them harmless: this
		// branch never depends on alreadySettled, so a crash before the
		// settlement patch ever ran still skips the panel on the next
		// reconcile and settles from the persisted usage (never a zero, never
		// a re-bill of the whole N*K panel).
		if len(task.Status.PersistedPanelDecisions) == 0 {
			// Fail-closed (T-61-13-03): a marker set with no usable
			// persisted decisions is an integrity bug, never a silent
			// re-dispatch that re-bills the whole panel.
			return taskGateResult{}, fmt.Errorf(
				"dispatchTournamentReduce: TournamentPanelLandedUID=%q is set but PersistedPanelDecisions is empty (integrity error, refusing to re-dispatch the panel)",
				attemptKey)
		}
		decisions = reconstructTournamentDecisions(task.Status.PersistedPanelDecisions)
		usage = usageFromPersisted(task.Status.PersistedPanelUsage)
	} else {
		allLanded, err := r.dispatchTournamentPanel(ctx, task, project, siblings, seats)
		if err != nil {
			return taskGateResult{}, err
		}
		if !allLanded {
			return r.parkTournamentReducePending(ctx, task)
		}

		panelStrategy, panelMinSuccess := tournamentPanelReduceConfig(project, level, r.Deps.TournamentDefaults)
		var collectErr error
		decisions, usage, collectErr = r.collectTournamentDecisions(ctx, project, siblings, len(seats), panelStrategy, panelMinSuccess)
		if collectErr != nil {
			// WR-04 (61-VERIFICATION.md gap 4): a transport/lag-class error
			// aborts here with NOTHING persisted — controller-runtime's
			// ordinary backoff retries the whole reconcile, re-collecting the
			// panel fresh next time, exactly the pre-61-13 self-healing
			// behavior for this one failure class.
			return taskGateResult{}, fmt.Errorf("dispatchTournamentReduce: %w", collectErr)
		}

		// Plan 61-13 (CR-03): durably record that the panel has landed for
		// THIS attempt, alongside the bounded fold AND its summed usage
		// (Phase 61 61-18 WR-02), exactly once — see
		// persistTournamentPanelDecisions' own doc comment (itself
		// idempotent: a no-op if this attempt's marker is already set). The
		// panel-landed marker is DISTINCT from (and fires earlier than) the
		// settlement marker below; a persist failure here fails the whole
		// reconcile closed (never a false "landed" belief carried forward
		// unpersisted).
		if pErr := r.persistTournamentPanelDecisions(ctx, task, attemptKey, siblings, decisions, usage); pErr != nil {
			return taskGateResult{}, fmt.Errorf("dispatchTournamentReduce: persist panel-landed marker: %w", pErr)
		}
	}

	// 61-12 CR-01: the round's real N*K panel spend settles into the budget
	// and every seat reservation releases EXACTLY ONCE, on both the
	// zero-clear and winner paths below — mirrors handleTidepoolFilterCompletion's
	// settlement block (task_controller.go) via the SAME attempt-keyed
	// TidepoolWinnerSettledUID marker, so a re-reconcile against the same
	// landed decisions never double-rolls usage or double-releases a slot.
	settleKey := attemptKey

	ranked := rankTournamentCandidates(siblings, decisions)
	if len(ranked) == 0 {
		if !alreadySettled {
			if mErr := r.stampTidepoolWinnerSettledUID(ctx, task, settleKey); mErr != nil {
				return taskGateResult{}, fmt.Errorf("dispatchTournamentReduce: stamp settled marker (zero-clear): %w", mErr)
			}
			if rErr := budget.RollUpUsage(ctx, r.Client, project, usage); rErr != nil {
				logger.Error(rErr, "failed to roll up budget usage (tournament reduce, zero-clear)", "task", task.Name)
			}
			releaseTournamentVerifierReservations(r.Deps.Reservations, siblings, len(seats))
			if fbErr := setPricingFallbackIfNeeded(ctx, r.Client, project, usage.PricingFallbackModel); fbErr != nil {
				logger.Error(fbErr, "setPricingFallbackIfNeeded failed (non-fatal)", "task", task.Name)
			}
			if bErr := setBudgetBlockedIfNeeded(ctx, r.Client, project, r.Deps.Reservations.TotalReserved()); bErr != nil {
				logger.Error(bErr, "setBudgetBlockedIfNeeded failed (non-fatal)", "task", task.Name)
			}
			// D-04/WARNING-3: zero floor-clearers is a failed verification
			// iteration of the candidates' own rung-level loop — routed
			// through routeTournamentZeroClear (below), never the
			// generate-and-filter path's own regeneration-capable zero-clear
			// router: a tournament round has no regeneration lap, so it
			// always escalates straight to the onExhaustion terminal
			// (WR-01), never a false Succeeded finalize.
			//
			// Phase 61 61-18 WR-06: firstDrive=true fires the router's
			// metric emission (spend + completion counter) exactly once, on
			// the SAME reconcile that stamped the settlement marker above —
			// a later reconcile of a requireApproval-parked (non-terminal)
			// round (the round's own N*K seat Jobs' 600s TTL-GC deletion
			// events, a cache resync, or a manager restart) re-enters below
			// with firstDrive=false, so a completion can never re-count.
			return r.routeTournamentZeroClear(ctx, task, project, siblings, usage, true)
		}
		// Re-entry against an already-settled attempt (round-3 review CR-02):
		// the settlement marker is durable, but the terminal routing that ran
		// on the settling reconcile may NOT have completed —
		// stampTidepoolWinnerSettledUID lands BEFORE the router runs, so a
		// router error (a resolve-seam Get, the seam's exhaustion patch, the
		// reduce's park patch) or a manager crash in that window would
		// otherwise convert one transient failure into a permanent silent
		// wedge: the seam never escalates, the reduce stays Pending with no
		// requeue, and the round's "+1" reservation (released only inside the
		// router's terminals) leaks forever. Re-drive the routing idempotently
		// unless the round already reached its durable terminal — the
		// requireApproval park marker on this reduce (the SAME
		// ConditionWaveOrLevelPaused marker escalateFilterSeamExhausted's own
		// re-entry guard reads) or a terminal reduce phase (the escalate leg's
		// failTidepoolGroup stamp). firstDrive=false keeps the WR-06 metric
		// emission once-only: a re-drive re-runs ONLY the routing.
		if task.Status.Phase == tideprojectv1alpha3.LevelPhaseFailed ||
			task.Status.Phase == tideprojectv1alpha3.LevelPhaseSucceeded ||
			meta.IsStatusConditionTrue(task.Status.Conditions, tideprojectv1alpha3.ConditionWaveOrLevelPaused) {
			return taskGateResult{shouldHalt: true, result: ctrl.Result{}}, nil
		}
		return r.routeTournamentZeroClear(ctx, task, project, siblings, usage, false)
	}

	winner := ranked[0]
	graftMaterial := ranked[1:]

	if !alreadySettled {
		if mErr := r.stampTidepoolWinnerSettledUID(ctx, task, settleKey); mErr != nil {
			return taskGateResult{}, fmt.Errorf("dispatchTournamentReduce: stamp settled marker: %w", mErr)
		}
		if rErr := budget.RollUpUsage(ctx, r.Client, project, usage); rErr != nil {
			logger.Error(rErr, "failed to roll up budget usage (tournament reduce)", "task", task.Name)
		}
		// The seat slots release here; the reduce's OWN merge-stage "+1" slot
		// (keyed on the bare reduce UID) is deliberately left held — it is
		// still owed to the graft-merge stage below and releases at that
		// stage's own close-out, never here.
		releaseTournamentVerifierReservations(r.Deps.Reservations, siblings, len(seats))
		if fbErr := setPricingFallbackIfNeeded(ctx, r.Client, project, usage.PricingFallbackModel); fbErr != nil {
			logger.Error(fbErr, "setPricingFallbackIfNeeded failed (non-fatal)", "task", task.Name)
		}
		if emitErr := r.emitTaskMetrics(ctx, task, project, usage, time.Now(), "", true); emitErr != nil {
			logger.Error(emitErr, "failed to emit task metrics (non-fatal)", "task", task.Name)
		}
		if bErr := setBudgetBlockedIfNeeded(ctx, r.Client, project, r.Deps.Reservations.TotalReserved()); bErr != nil {
			logger.Error(bErr, "setBudgetBlockedIfNeeded failed (non-fatal)", "task", task.Name)
		}
	}

	return r.ensureTournamentMerge(ctx, task, project, winner, graftMaterial, siblings, decisions)
}

// tournamentPanelReduceConfig resolves the K-seat fold strategy/minSuccess
// (pkgdispatch.ReducePanelStrategyDominance/Quorum) from the seam's
// tournament panel config — mirrors resolveVerifyPanelSeats' own chart-tier
// read, falling back to the dominance/1 default (a K=1 degenerate panel's
// only sane fold) when unconfigured, matching resolveTournamentPanelSeats'
// own defensive K=1 fallback below.
func tournamentPanelReduceConfig(project *tideprojectv1alpha3.Project, level string, tournamentDefaults map[string]pkgdispatch.TournamentLevelDefault) (strategy string, minSuccess int) {
	_ = project // reserved: no per-Project override exists for the panel reduce strategy today
	panel := tournamentDefaults[level].Panel
	if panel == nil {
		return pkgdispatch.ReducePanelStrategyDominance, 1
	}
	return panel.Reduce.Strategy, panel.Reduce.MinSuccess
}

// resolveTournamentPanelSeats resolves the K-seat adversarial-verification
// panel for level's chart-configured tournament Panel
// (Deps.TournamentDefaults[level].Panel) — mirrors resolveVerifyPanelSeats'
// (dispatch_helpers.go) exact resolution shape, sourced from
// TournamentDefaults instead of VerifyDefaults so this plan touches zero
// lines of dispatch_helpers.go (Task 3's own file-scope discipline).
//
// No panel configured (nil) or K<=1 both resolve to exactly one seat —
// WR-02 (61-VERIFICATION.md gap 7): unlike resolveVerifyPanelSeats' own
// degenerate branch, NO caller here gates on len(seats)<=1 to skip reading
// the seat's fields — dispatchTournamentPanel always dispatches through
// this seat list, vendor gate included — so the single degenerate seat
// resolves the SAME resolveVerifierVendor/resolveVerifierModel fallback the
// K>1 branch applies per-seat below, never the bare zero-value
// VerifyPanelSeat{}: an empty Vendor is silently skipped by
// distinctSeatVendors (dispatch_helpers.go), letting the per-seat vendor
// gate never run at all. A real K>1 panel (already validated by
// pkgdispatch.ParseTournamentLevelDefaults/validateVerifyPanel at
// chart-parse time — every K>1 panel carries exactly K configured seats)
// has each seat's empty Vendor/Model fall through to the SAME fallback,
// keyed on the SEAM level (e.g. "plan"), not "task".
func (r *TaskReconciler) resolveTournamentPanelSeats(project *tideprojectv1alpha3.Project, level string) []pkgdispatch.VerifyPanelSeat {
	fallbackVendor := resolveVerifierVendor(project, level, r.Deps.VerifyDefaults, r.Deps.HelmProviderDefaults)
	fallbackModel := resolveVerifierModel(project, level, r.Deps.VerifyDefaults, r.Deps.HelmProviderDefaults)

	panel := r.Deps.TournamentDefaults[level].Panel
	if panel == nil || panel.K <= 1 {
		// Fail-closed (Task 2 action note): if the fallback resolvers
		// themselves return empty (a genuinely unconfigured vendor), the
		// seat still carries that empty value — the EXISTING vendor gate
		// (dispatchTournamentPanel's distinctSeatVendors loop) parks on it
		// exactly like any other unresolved vendor. This branch never papers
		// over an unresolvable vendor with a hard-coded default; it only
		// stops silently HIDING a resolvable one from the gate.
		return []pkgdispatch.VerifyPanelSeat{{Vendor: fallbackVendor, Model: fallbackModel}}
	}

	seats := make([]pkgdispatch.VerifyPanelSeat, panel.K)
	for i := 0; i < panel.K; i++ {
		var configured pkgdispatch.VerifyPanelSeat
		if i < len(panel.Seats) {
			configured = panel.Seats[i]
		}
		seat := configured
		if seat.Vendor == "" {
			seat.Vendor = fallbackVendor
		}
		if seat.Model == "" {
			seat.Model = fallbackModel
		}
		seats[i] = seat
	}
	return seats
}

// parkTournamentReducePending parks the tournament reduce CR Pending with a
// bounded 10s requeue while one or more candidates' K-seat panel Jobs have
// not yet reached a terminal phase — mirrors parkTidepoolFilterPending's
// (task_controller.go) identical not-ready shape, worded for the panel
// (not a single K=1 filter-verifier).
func (r *TaskReconciler) parkTournamentReducePending(ctx context.Context, task *tideprojectv1alpha3.Task) (taskGateResult, error) {
	patch := client.MergeFrom(task.DeepCopy())
	task.Status.Phase = tideprojectv1alpha3.LevelPhasePending
	meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionReconciling,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonAwaitingDispatch,
		Message:            fmt.Sprintf("tidepool %s: waiting for every candidate's tournament panel Job to reach a terminal phase", task.Name),
		LastTransitionTime: metav1.Now(),
	})
	if err := r.Status().Patch(ctx, task, patch); err != nil {
		return taskGateResult{}, fmt.Errorf("parkTournamentReducePending: patch reduce pending: %w", err)
	}
	return taskGateResult{shouldHalt: true, result: ctrl.Result{RequeueAfter: 10 * time.Second}}, nil
}

// routeTournamentZeroClear routes dispatchTournamentReduce's zero-clear
// branch (ranked==0) straight to the seam's onExhaustion terminal — a
// tournament round has NO regeneration lap (WR-01, 61-VERIFICATION.md gap
// 6). Unlike routeFilterZeroClear's generate-and-filter counterpart (which
// fires a fresh bounded round via triggerFilterRegeneration while the
// seam's rung-level MaxIterations policy has iterations left),
// routeTournamentZeroClear NEVER re-runs the round in any shape: re-running
// the tournament's own N*(1+K)+1 bracket automatically would itself be an
// unbudgeted cost (T-61-15-03, accepted), and silently substituting a
// cheaper FILTER round instead — the pre-fix behavior, inherited from
// calling routeFilterZeroClear directly — is a shape the operator never
// opted into (D-12 "never silently degrade a declared shape"). So a
// tournament zero-clear ALWAYS escalates on the FIRST zero-clear, exactly
// like phase/milestone/project's own hardcoded maxIterations:0 clamp,
// regardless of what the seam's rung-level policy would otherwise permit a
// generate-and-filter round to do.
//
// Mirrors routeFilterZeroClear's seam-resolution preamble (resolveRungWinnerParent
// + rungSeamPointers) and its emitMetrics(true) call exactly — this branch
// IS the round's genuine terminal, never a parked regeneration lap, so a
// completion counter always fires — but skips straight past the
// MaxIterations/iteration gate, calling exhaustFilterZeroClear directly.
//
// firstDrive (round-3 review CR-02) gates the metric emission: true ONLY on
// the reconcile that just stamped the settlement marker (the WR-06 once-only
// contract — both the six spend metrics and the completion counter fire
// exactly there); false on a settled re-entry RE-DRIVE, which re-runs ONLY
// the terminal routing below. The routing itself is safe to re-drive:
// escalateFilterSeamExhausted's requireApproval leg carries its own
// ConditionWaveOrLevelPaused re-entry guard, exhaustVerifyLoop's park patch
// is a plain idempotent status stamp, and releasing an already-released
// reservation key is a documented no-op.
//
// A
// Rung=="" sibling set (the D-A4 ordinary executor path, which has no seam
// CRD) falls back to the bare failTidepoolGroup, mirroring
// exhaustFilterHardFail's own defensive guard — unreachable in practice
// since checkTidepoolReduceReadiness only invokes the tournament reduce
// path when Tidepool.Rung != "", kept belt-and-braces for the same reason.
//
// routeFilterZeroClear / triggerFilterRegeneration themselves are left
// completely UNCHANGED — the generate-and-filter regen path's own behavior
// is untouched; only the tournament reduce's OWN route target changes.
func (r *TaskReconciler) routeTournamentZeroClear(ctx context.Context, task *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project, siblings []tideprojectv1alpha3.Task, usage pkgdispatch.Usage, firstDrive bool) (taskGateResult, error) {
	if firstDrive {
		if emitErr := r.emitTaskMetrics(ctx, task, project, usage, time.Now(), metricReasonInternal, true); emitErr != nil {
			logf.FromContext(ctx).Error(emitErr, "failed to emit task metrics (non-fatal)", "task", task.Name)
		}
	}

	rung := ""
	if len(siblings) > 0 {
		rung = siblings[0].Spec.Rung
	}
	if rung == "" {
		if fErr := r.failTidepoolGroup(ctx, task, siblings); fErr != nil {
			return taskGateResult{}, fErr
		}
		return taskGateResult{shouldHalt: true, result: ctrl.Result{}}, nil
	}

	_, _, parentObj, _, rErr := r.resolveRungWinnerParent(ctx, &siblings[0], project)
	if rErr != nil {
		return taskGateResult{}, fmt.Errorf("routeTournamentZeroClear: resolve seam: %w", rErr)
	}
	obj, ok := parentObj.(client.Object)
	if !ok {
		return taskGateResult{}, fmt.Errorf("routeTournamentZeroClear: resolved seam for rung %q is not a client.Object", rung)
	}
	conditions, phasePtr, loopStatus, ok := rungSeamPointers(obj)
	if !ok || loopStatus == nil {
		return taskGateResult{}, fmt.Errorf("routeTournamentZeroClear: rung %q has no seam LoopStatus shape", rung)
	}

	policy := ResolveLoopPolicy(project, nil, nil, rung, r.Deps.VerifyDefaults)
	return r.exhaustFilterZeroClear(ctx, task, project, obj, conditions, phasePtr, loopStatus, siblings, rung, policy)
}

// ensureTournamentMerge (the Phase 61 D-05 merge-seam HANDOFF POINT) is
// implemented in tournament_merge.go — a synthetic tidepool member carrying
// Spec.Rung=<level>, dispatched through the ordinary rung-planner path so
// ensureRungWinnerCarried's winner-carry tail applies to its output with
// zero new materialization code (61-RESEARCH.md Pattern 3). The 61-03 stub
// that parked the reduce here is DELETED (plan 61-04) — defining it in both
// files would be a duplicate-declaration compile error.

// ============================================================
// Task 2: deterministic rank/tie-break + per-candidate verdict collection
// ============================================================

// blockerCount extracts the "blocker"-severity Finding count from d —
// extracted from filterCandidateScore's own loop body (tidepool.go) so
// rankTournamentCandidates' D-03 tie-break chain and filterCandidateScore's
// own scoring share the SAME severity classification, never a second,
// subtly different weighting scheme (RESEARCH Assumption A2: only "blocker"
// is an enforced severity token today).
func blockerCount(d pkgdispatch.GateDecision) int {
	n := 0
	for _, f := range d.Findings {
		if f.Severity == gateCommandFindingSeverity {
			n++
		}
	}
	return n
}

// rankTournamentCandidates keeps only Succeeded siblings whose folded
// decision is APPROVED (D-04 floor — REPAIRABLE/BLOCKED never clear, exactly
// like pickFilterWinner's own floor), then ranks the floor-clearers by the
// D-03 deterministic key chain: severity-weighted score (filterCandidateScore,
// tidepool.go, UNMODIFIED) -> fewer blockers (blockerCount) -> fewer total
// findings -> lowest LabelTidepoolIndex (filterTidepoolIndex, tidepool.go,
// UNMODIFIED). Generalizes pickFilterWinner's single-winner selection to a
// ranked LIST so runner-ups are recoverable as graft material (D-07):
// clearers[0] is the winner, clearers[1:] is the graft material. Zero
// floor-clearers returns an empty (nil) slice — the caller
// (dispatchTournamentReduce) routes that through the D-04 zero-clear path,
// never a guessed default winner.
func rankTournamentCandidates(siblings []tideprojectv1alpha3.Task, decisions map[string]pkgdispatch.GateDecision) []*tideprojectv1alpha3.Task {
	var clearers []*tideprojectv1alpha3.Task
	for i := range siblings {
		s := &siblings[i]
		if s.Status.Phase != tideprojectv1alpha3.LevelPhaseSucceeded {
			continue
		}
		d, ok := decisions[s.Name]
		if !ok || d.Verdict != pkgdispatch.VerdictApproved {
			continue // no landed decision, or not floor-clearing (only APPROVED clears)
		}
		clearers = append(clearers, s)
	}
	sort.Slice(clearers, func(i, j int) bool {
		di, dj := decisions[clearers[i].Name], decisions[clearers[j].Name]
		if si, sj := filterCandidateScore(di), filterCandidateScore(dj); si != sj {
			return si < sj // D-03 key 1: severity-weighted score, lower better
		}
		if bi, bj := blockerCount(di), blockerCount(dj); bi != bj {
			return bi < bj // D-03 key 2: fewer blockers
		}
		if fi, fj := len(di.Findings), len(dj.Findings); fi != fj {
			return fi < fj // D-03 key 3: fewer total findings
		}
		return filterTidepoolIndex(clearers[i]) < filterTidepoolIndex(clearers[j]) // D-03 key 4: lowest index
	})
	return clearers
}

// collectTournamentDecisions reads every terminal-Succeeded candidate's own
// K-seat panel verdict via the EXISTING readVerifierPanelEnvelopes seam
// (task_controller.go, Phase 58, reused UNMODIFIED) called with the
// CANDIDATE's own UID as taskUID — dispatchTournamentPanel stamps every seat
// Job with task-uid=candidateUID + owner.LabelVerifySeat=<i>, the SAME
// convention readVerifierPanelEnvelopes/ReadVerifierPanelOut already groups
// by for a Task-level K>1 verify panel (Pattern 2's "composing the existing
// EnvelopeSeatSuffix convention" reuse — a NEW caller of existing plumbing,
// not a new interface). Each candidate's K seats fold to ONE GateDecision via
// reduceGateDecisions (verify_panel.go, Phase 58, UNMODIFIED), reused ONCE
// per candidate.
//
// FAIL-CLOSED (Pitfall 6) vs RETRYABLE (WR-04, 61-VERIFICATION.md gap 4,
// Phase 61 Plan 61-20) — TWO distinct error classes at the read boundary,
// deliberately handled differently:
//   - TRANSPORT/CONFIG (errors.Is podjob.ErrPanelSeatsUnreadable — no
//     client, a failed pod List) or LAG (errors.Is
//     podjob.ErrPanelSeatsIncomplete — pod status hasn't caught up to the
//     Job's own terminal state yet) are evidence about the CLUSTER, never
//     about a candidate's quality. Either ABORTS the whole collect and
//     returns the error to the caller — never a partial map, never a
//     persisted fold — so dispatchTournamentReduce propagates it and
//     controller-runtime performs its ordinary backoff retry. Making a
//     network blip durable (via dispatchTournamentReduce's own
//     persistTournamentPanelDecisions, Plan 61-13) would permanently convert
//     a paid, genuinely-APPROVED candidate into a BLOCKED one.
//   - Every OTHER error (a genuinely unparseable seat envelope, a duplicated
//     seat label) and a zero-seat read all still fold THAT candidate's
//     decision to VerdictBlocked via reduceGateDecisions' own empty-slice
//     branch — a plumbing bug can never masquerade as a false APPROVED. The
//     non-panel readVerifierEnvelope fallback path (readVerifierPanelEnvelopes'
//     own doc comment) carries no panel sentinel and therefore keeps this
//     fail-closed behavior unchanged too.
//
// Also sums every landed candidate's real seat Usage (sumPanelUsage,
// task_controller.go) for the caller's once-only budget roll-up — these are
// real billable K-seat Jobs, not the zero-spend quorum class.
func (r *TaskReconciler) collectTournamentDecisions(ctx context.Context, project *tideprojectv1alpha3.Project, candidates []tideprojectv1alpha3.Task, k int, reduceStrategy string, minSuccess int) (map[string]pkgdispatch.GateDecision, pkgdispatch.Usage, error) {
	decisions := make(map[string]pkgdispatch.GateDecision, len(candidates))
	var allSeats []podjob.PanelSeatResult
	for i := range candidates {
		c := &candidates[i]
		if c.Status.Phase != tideprojectv1alpha3.LevelPhaseSucceeded {
			continue // never verified — never a candidate (mirrors collectFilterDecisions)
		}
		results, err := readVerifierPanelEnvelopes(ctx, r.Deps.EnvReader, string(project.UID), string(c.UID), k)
		if err != nil {
			if errors.Is(err, podjob.ErrPanelSeatsUnreadable) || errors.Is(err, podjob.ErrPanelSeatsIncomplete) {
				return nil, pkgdispatch.Usage{}, fmt.Errorf("collectTournamentDecisions: candidate %q: %w", c.Name, err)
			}
			decisions[c.Name] = pkgdispatch.GateDecision{
				Verdict: pkgdispatch.VerdictBlocked,
				Summary: "tournament panel envelope unreadable or carried zero seats (fail-closed BLOCKED)",
			}
			continue
		}
		if len(results) == 0 {
			decisions[c.Name] = pkgdispatch.GateDecision{
				Verdict: pkgdispatch.VerdictBlocked,
				Summary: "tournament panel envelope unreadable or carried zero seats (fail-closed BLOCKED)",
			}
			continue
		}
		seatDecisions := make([]pkgdispatch.GateDecision, len(results))
		for j, res := range results {
			seatDecisions[j] = res.Decision
			allSeats = append(allSeats, res)
		}
		decisions[c.Name] = reduceGateDecisions(seatDecisions, reduceStrategy, minSuccess)
	}
	return decisions, sumPanelUsage(allSeats), nil
}

// ============================================================
// Plan 61-13 (CR-03): durable panel-landed marker + bounded persisted
// decisions. Once every candidate's K seats are folded, the fold is
// persisted exactly once (persistTournamentPanelDecisions); a matched
// TournamentPanelLandedUID on a later reconcile of the SAME attempt
// reconstructs the SAME map[string]pkgdispatch.GateDecision
// (reconstructTournamentDecisions) instead of re-reading the panel
// envelopes — so a seat Job TTL-GC'd during the long merge/salvage stage
// can never trigger a re-dispatch (re-bill) of the whole N*K panel, and the
// winner/provenance stay stable across that stage.
// ============================================================

// tournamentPanelDecisionOtherSeverity is the placeholder Severity value
// reconstructTournamentDecisions' synthesized non-blocker Finding stand-ins
// carry. Only the COUNT (BlockerCount/FindingCount) round-trips through
// TaskStatus.PersistedPanelDecisions — never the per-finding free-text
// detail (Dimension/Evidence/SuggestedFix), which lives on the candidate's
// own panel-seat envelope/trace, not CRD status (PERSIST-02 discipline).
// Deliberately distinct from gateCommandFindingSeverity ("blocker") so a
// reconstructed decision's synthesized findings can never be
// mis-classified as a real blocker by a caller that inspects Severity
// directly instead of using blockerCount/filterCandidateScore.
const tournamentPanelDecisionOtherSeverity = "reconstructed-other"

// persistTournamentPanelDecisions durably records that dispatchTournamentReduce's
// tournament panel has landed for landedKey ("{taskUID}-{attempt}") —
// TournamentPanelLandedUID — alongside the bounded per-candidate fold
// (PersistedPanelDecisions) reconstructTournamentDecisions later rebuilds
// from, and the round's summed panel spend (PersistedPanelUsage, Phase 61
// 61-18 WR-02) usageFromPersisted later rebuilds from. Mirrors
// stampTidepoolWinnerSettledUID's RetryOnConflict + optimistic-lock +
// re-Get-and-compare idempotency shape (task_controller.go) exactly,
// generalized to also carry the decisions + usage payload in the SAME patch
// — a torn write (marker set, decisions or usage missing) must never be
// observable to a concurrent reconciler. Returns the patch error to the
// caller: an unpersisted marker must never let the caller believe the panel
// landed durably (fail-closed — the next reconcile just re-collects, never
// a false skip).
func (r *TaskReconciler) persistTournamentPanelDecisions(ctx context.Context, task *tideprojectv1alpha3.Task, landedKey string, siblings []tideprojectv1alpha3.Task, decisions map[string]pkgdispatch.GateDecision, usage pkgdispatch.Usage) error {
	persisted := make([]tideprojectv1alpha3.TournamentPanelDecision, 0, len(decisions))
	for i := range siblings {
		s := &siblings[i]
		d, ok := decisions[s.Name]
		if !ok {
			continue
		}
		persisted = append(persisted, tideprojectv1alpha3.TournamentPanelDecision{
			CandidateName: s.Name,
			Verdict:       string(d.Verdict),
			BlockerCount:  blockerCount(d),
			FindingCount:  len(d.Findings),
			Summary:       salvageBoundText(d.Summary),
		})
	}
	persistedUsage := usageToPersisted(usage)
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		latest := &tideprojectv1alpha3.Task{}
		if err := r.Get(ctx, client.ObjectKeyFromObject(task), latest); err != nil {
			return err
		}
		if latest.Status.TournamentPanelLandedUID == landedKey {
			return nil // already persisted by a concurrent reconcile — idempotent, no re-patch
		}
		patch := client.MergeFromWithOptions(latest.DeepCopy(), client.MergeFromWithOptimisticLock{})
		latest.Status.TournamentPanelLandedUID = landedKey
		latest.Status.PersistedPanelDecisions = persisted
		latest.Status.PersistedPanelUsage = persistedUsage
		return r.Status().Patch(ctx, latest, patch)
	})
}

// reconstructTournamentDecisions rebuilds the map[string]pkgdispatch.GateDecision
// rankTournamentCandidates/renderTournamentMergePrompt/buildSalvageRecord all
// consume from persisted (TaskStatus.PersistedPanelDecisions) — the CR-03
// matched-marker path's SOLE rank input, so the bracket winner and
// runner-up ordering can never drift from what the merge member was built
// against. Each candidate's Findings list is SYNTHESIZED, not
// round-tripped: exactly BlockerCount gateCommandFindingSeverity
// placeholders followed by (FindingCount-BlockerCount)
// tournamentPanelDecisionOtherSeverity placeholders — this reproduces
// filterCandidateScore/blockerCount/len(Findings) identically to the live
// fold that produced persisted, while the per-finding free-text detail
// stays out of CRD status. D-03's final tie-break key (lowest
// owner.LabelTidepoolIndex) is NOT reconstructed here — rankTournamentCandidates
// re-reads it from the live sibling's own label (filterTidepoolIndex), which
// a matched-marker reconcile always has on hand from its own siblings list.
func reconstructTournamentDecisions(persisted []tideprojectv1alpha3.TournamentPanelDecision) map[string]pkgdispatch.GateDecision {
	decisions := make(map[string]pkgdispatch.GateDecision, len(persisted))
	for _, p := range persisted {
		findings := make([]pkgdispatch.Finding, 0, p.FindingCount)
		for i := 0; i < p.BlockerCount; i++ {
			findings = append(findings, pkgdispatch.Finding{Severity: gateCommandFindingSeverity})
		}
		for i := p.BlockerCount; i < p.FindingCount; i++ {
			findings = append(findings, pkgdispatch.Finding{Severity: tournamentPanelDecisionOtherSeverity})
		}
		decisions[p.CandidateName] = pkgdispatch.GateDecision{
			Verdict:  pkgdispatch.Verdict(p.Verdict),
			Summary:  p.Summary,
			Findings: findings,
		}
	}
	return decisions
}

// usageToPersisted folds a live pkgdispatch.Usage into its bounded
// TournamentPanelUsage persisted form (Phase 61 61-18 WR-02) — a
// field-for-field copy, carrying exactly the subset the settlement path
// consumes (budget.RollUpUsage + setPricingFallbackIfNeeded).
func usageToPersisted(u pkgdispatch.Usage) *tideprojectv1alpha3.TournamentPanelUsage {
	return &tideprojectv1alpha3.TournamentPanelUsage{
		EndpointName: u.EndpointName, EndpointDigest: u.EndpointDigest, CostSource: u.CostSource, CostUnknown: u.CostUnknown,
		InputTokens:          u.InputTokens,
		OutputTokens:         u.OutputTokens,
		EstimatedCostCents:   u.EstimatedCostCents,
		CacheSavingsCents:    u.CacheSavingsCents,
		CacheReadTokens:      u.CacheReadTokens,
		CacheCreationTokens:  u.CacheCreationTokens,
		Iterations:           u.Iterations,
		PricingFallbackModel: u.PricingFallbackModel,
	}
}

// usageFromPersisted is usageToPersisted's inverse (Phase 61 61-18 WR-02):
// nil-safe — a nil persisted usage (never populated, or a pre-61-18 attempt)
// rebuilds the zero pkgdispatch.Usage, exactly the value the panel-landed
// skip used before this fix, so a matched-marker reconcile against a
// legacy/never-persisted record degrades to the OLD (zero-usage) behavior
// rather than panicking on a nil dereference.
func usageFromPersisted(p *tideprojectv1alpha3.TournamentPanelUsage) pkgdispatch.Usage {
	if p == nil {
		return pkgdispatch.Usage{}
	}
	return pkgdispatch.Usage{
		EndpointName: p.EndpointName, EndpointDigest: p.EndpointDigest, CostSource: p.CostSource, CostUnknown: p.CostUnknown,
		InputTokens:          p.InputTokens,
		OutputTokens:         p.OutputTokens,
		EstimatedCostCents:   p.EstimatedCostCents,
		CacheSavingsCents:    p.CacheSavingsCents,
		CacheReadTokens:      p.CacheReadTokens,
		CacheCreationTokens:  p.CacheCreationTokens,
		Iterations:           p.Iterations,
		PricingFallbackModel: p.PricingFallbackModel,
	}
}

// ============================================================
// Task 3: per-candidate K-seat panel dispatch (whole-N*K atomic admission)
// ============================================================

// tournamentPanelSeatDispatch pairs one not-yet-dispatched seat Job with the
// candidate + seat index it belongs to — the unit dispatchTournamentPanel
// admits/creates atomically across the WHOLE round (never per-candidate).
type tournamentPanelSeatDispatch struct {
	candidate *tideprojectv1alpha3.Task
	seatIdx   int
	jobName   string
}

// tournamentPanelSeatJobName is a DEDICATED (not VerifierJobName-derived)
// job name for a tournament panel seat. K8s auto-derives a "job-name" pod
// label from a Job's own .metadata.name (job-controller admission), and
// label VALUES are capped at 63 characters — VerifierJobName(filterVerifier
// JobLevel, candidateUID, 1) + "-seat<N>" (Phase 59's own filter-verifier
// naming, reused here) is "tide-verifier-filter-" (21) + a 36-char UUID +
// "-1-seatN" (8) = 65 chars, one keystroke over the cap for ANY seat index —
// this is exactly the shape Phase 59's OWN filter verifier (K=1, no "-seatN"
// suffix, 59 chars) never needed to account for. A shorter, still
// deterministic and collision-free prefix keeps every candidate+seat name
// well under the cap regardless of UID/seat-index length.
func tournamentPanelSeatJobName(candidateUID string, seatIdx int) string {
	return fmt.Sprintf("tide-tourn-panel-%s-s%d", candidateUID, seatIdx)
}

// dispatchTournamentPanel dispatches EVERY Succeeded candidate's K-seat panel
// as ONE whole-N*K atomic admission (Pitfall 1: never a partial panel — some
// seats up, some deferred). Composes dispatchOneFilterVerifier's
// per-candidate Job-build idiom (task_controller.go, FilterCandidateUID +
// EnvelopeSeatSuffix, ReadOnly, owned by the REDUCE task) with
// dispatchVerifyPanel's per-seat loop (task_controller.go, seat vendor/model,
// owner.LabelVerifySeat) — cited here as both origin functions per the
// plan's doc-comment instruction.
//
// Returns allLanded=true only when EVERY Succeeded candidate's EVERY seat Job
// has reached a terminal phase — mirrors dispatchTidepoolFilter's own
// allLanded contract exactly, so the caller's park/proceed decision is
// identical in shape.
func (r *TaskReconciler) dispatchTournamentPanel(ctx context.Context, task *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project, candidates []tideprojectv1alpha3.Task, seats []pkgdispatch.VerifyPanelSeat) (allLanded bool, err error) {
	logger := logf.FromContext(ctx)

	if r.Deps.VerifierImage == "" {
		// LO-01 (mirrors dispatchTidepoolFilter/dispatchVerifier): no
		// verifier image configured — leave the reduce benignly parked
		// rather than build a Job with an empty image ref.
		logger.Info("verifier image not configured (TIDE_VERIFIER_IMAGE empty); leaving tournament panel parked without dispatching",
			"task", task.Name)
		return false, nil
	}

	// WR-03 (Phase 58 code review, generalized), extended with the D-06
	// explicit-model half by WR-01 (Phase 63 code review): gate EVERY seat
	// before reserving/dispatching, not only the panel's base resolved
	// vendor — an unsupported per-seat override, or a non-default seat
	// vendor riding the BORROWED fallback model (seat.Model equal to the
	// shared resolveVerifierModel fallback → seatExplicitModel=""), must
	// park BEFORE any seat Job is created.
	seatFallbackModel := resolveVerifierModel(project, task.Spec.Tidepool.Rung, r.Deps.VerifyDefaults, r.Deps.HelmProviderDefaults)
	for _, seat := range seats {
		seatModel := seat.Model
		if seatModel == seatFallbackModel {
			seatModel = ""
		}
		if parked, _, gErr := verifierSeatVendorGate(ctx, r.Client, r.Deps.Recorder, task, &task.Status.Conditions, project, task.Spec.Tidepool.Rung, seat.Vendor, seatModel, r.Deps.VerifyDefaults, r.Deps.HelmProviderDefaults); gErr != nil {
			return false, gErr
		} else if parked {
			return false, nil
		}
	}

	allLanded = true
	var pending []tournamentPanelSeatDispatch
	for i := range candidates {
		c := &candidates[i]
		if c.Status.Phase != tideprojectv1alpha3.LevelPhaseSucceeded {
			// A Failed candidate is never verified — it can never be a
			// floor-clearer (rankTournamentCandidates only considers a
			// landed decision, and collectTournamentDecisions never
			// collects one for a non-Succeeded candidate).
			continue
		}
		for seatIdx := range seats {
			jobName := tournamentPanelSeatJobName(string(c.UID), seatIdx)
			var existing batchv1.Job
			getErr := r.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: jobName}, &existing)
			switch {
			case getErr == nil:
				if !isJobTerminal(&existing) {
					allLanded = false
				}
			case apierrors.IsNotFound(getErr):
				allLanded = false
				pending = append(pending, tournamentPanelSeatDispatch{candidate: c, seatIdx: seatIdx, jobName: jobName})
			default:
				return false, fmt.Errorf("dispatchTournamentPanel: get panel seat job %s: %w", jobName, getErr)
			}
		}
	}

	if len(pending) == 0 {
		return allLanded, nil
	}

	// Pitfall 1/3: admit the WHOLE remaining N*K shape atomically — if the
	// concurrency cap cannot admit every pending seat this reconcile,
	// dispatch NOTHING (no partial panel), requeue. Budget headroom is
	// ALREADY secured at group admission (ensureTidepoolGroupReservation,
	// tidepool_rails.go) — this function makes no reservation-store call of
	// its own (concurrency-cap admission only, a distinct gate from budget).
	admissionCap := effectiveVerifierConcurrencyCap(len(pending))
	otherInFlight, cErr := tournamentPanelAdmissionInFlight(ctx, r.Client, task.Namespace, project.Name, task.UID)
	if cErr != nil {
		return false, fmt.Errorf("dispatchTournamentPanel: admission in-flight count: %w", cErr)
	}
	if otherInFlight+len(pending) > admissionCap {
		logger.V(1).Info("tournament panel dispatch deferred: whole-shape concurrency cap not clear",
			"otherInFlight", otherInFlight, "pending", len(pending), "cap", admissionCap, "task", task.Name)
		return false, nil
	}

	for _, p := range pending {
		if dErr := r.dispatchOneTournamentPanelSeat(ctx, task, project, p.candidate, seats[p.seatIdx], p.seatIdx, p.jobName); dErr != nil {
			return false, dErr
		}
	}
	return false, nil // just dispatched new seats — never terminal same reconcile
}

// tournamentPanelAdmissionInFlight counts every in-flight (non-terminal,
// non-deleting) project verifier Job EXCLUDING this reduce's OWN tournament
// panel seats (Jobs it owns, via OwnerReferences) — generalizes
// panelAdmissionInFlight's (dispatch_helpers.go) single-sharedPrefix
// exclusion, which only fits ONE Task's own K seats sharing one name prefix,
// to a WHOLE tournament round spanning N distinct candidate UIDs (each with
// its OWN VerifierJobName prefix) — Pitfall 1: never a partial N*K panel
// dispatch. Every tournament panel seat Job is owned by the REDUCE task
// (dispatchOneTournamentPanelSeat), so ownership — not a name prefix — is
// the correct "is this MY round's own seat" test here.
func tournamentPanelAdmissionInFlight(ctx context.Context, c client.Client, ns, projectName string, reduceUID types.UID) (int, error) {
	var jobs batchv1.JobList
	if err := c.List(ctx, &jobs,
		client.InNamespace(ns),
		client.MatchingLabels{
			"tideproject.k8s/role": "verifier",
			owner.LabelProject:     projectName,
		},
	); err != nil {
		return 0, err
	}
	n := 0
	for i := range jobs.Items {
		job := &jobs.Items[i]
		if job.DeletionTimestamp != nil {
			continue
		}
		ownedByThisReduce := false
		for _, ref := range job.OwnerReferences {
			if ref.UID == reduceUID {
				ownedByThisReduce = true
				break
			}
		}
		if ownedByThisReduce {
			continue
		}
		if isJobTerminal(job) {
			continue
		}
		n++
	}
	return n, nil
}

// dispatchOneTournamentPanelSeat creates ONE candidate's ONE panel seat
// verifier Job. Mirrors dispatchOneFilterVerifier's Job-build shape
// (task_controller.go) — ReadOnly, FilterCandidateUID, owned by the REDUCE
// task, idempotent AlreadyExists-is-success — composed with
// dispatchVerifyPanel's per-seat vendor/model + owner.LabelVerifySeat
// stamping (task_controller.go). No fresh budget reservation is taken here:
// the round's whole-shape up-front reservation (ensureTidepoolGroupReservation,
// tidepool_rails.go) already covers this slot.
func (r *TaskReconciler) dispatchOneTournamentPanelSeat(ctx context.Context, task *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project, candidate *tideprojectv1alpha3.Task, seat pkgdispatch.VerifyPanelSeat, seatIdx int, jobName string) error {
	verifierCaps := podjob.DefaultCaps(nil, podjob.JobKindVerifier)
	wallClock := verifierCaps.WallClockSeconds
	token, sErr := credproxy.Sign(r.Deps.SigningKey, string(candidate.UID),
		time.Duration(wallClock+podjob.DefaultWallClockGraceSeconds)*time.Second)
	if sErr != nil {
		return fmt.Errorf("dispatchOneTournamentPanelSeat: mint tournament panel signed token: %w", sErr)
	}

	_, envInJSON, bErr := r.buildTournamentVerifierEnvelopeIn(task, candidate, project, token, seat)
	if bErr != nil {
		return bErr
	}

	var secretUID string
	if project.Spec.ProviderSecretRef != "" {
		var secret corev1.Secret
		if gErr := r.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: project.Spec.ProviderSecretRef}, &secret); gErr == nil {
			secretUID = string(secret.UID)
		}
	}
	agentName, agentEmail := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)

	var parentPlanSpanHex string
	if task.Spec.PlanRef != "" {
		var parentPlan tideprojectv1alpha3.Plan
		if gErr := r.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: task.Spec.PlanRef}, &parentPlan); gErr == nil {
			parentPlanSpanHex = parentPlan.Status.PlanTraceSpanID
		}
	}

	job, buildErr := podjob.BuildJobSpecChecked(podjob.BuildOptions{
		Kind:           podjob.JobKindVerifier,
		ParentObj:      candidate,
		Level:          filterVerifierJobLevel,
		Project:        project,
		Attempt:        1,
		SignedToken:    token,
		EnvelopeInJSON: envInJSON,
		SubagentImage:  r.Deps.VerifierImage,
		AgentName:      agentName,
		AgentEmail:     agentEmail,
		CredproxyImage: r.Deps.CredproxyImage,
		SecretUID:      secretUID,
		PVCName:        r.sharedPVCName(),
		ProjectUID:     string(project.UID),
		ReadOnly:       true,
		// FilterCandidateUID (composed from Phase 59 FAN-04/D-05): the ONE
		// candidate THIS seat judges — the pod-side filter_evidence.py
		// substitution reads THIS candidate's own out.json, never another's.
		FilterCandidateUID: string(candidate.UID),
		// EnvelopeSeatSuffix (composed from Phase 58 FAN-03): keeps THIS
		// seat's own in.json/out.json distinct from both the candidate's
		// own product AND every other seat's envelope directory.
		EnvelopeSeatSuffix: filterVerifierEnvelopeSuffix + "-seat" + strconv.Itoa(seatIdx),
		EstimatedCostCents: r.Deps.ReserveEstimateCents,
		TraceParent:        traceparentForLevel(project, parentPlanSpanHex, true),
	})
	if buildErr != nil {
		return buildErr
	}
	job.Name = jobName
	job.Labels[owner.LabelProject] = project.Name
	job.Labels[owner.LabelFilterVerifier] = "true"
	job.Labels[owner.LabelVerifySeat] = strconv.Itoa(seatIdx)
	if job.Spec.Template.Labels == nil {
		job.Spec.Template.Labels = map[string]string{}
	}
	job.Spec.Template.Labels[owner.LabelProject] = project.Name
	job.Spec.Template.Labels[owner.LabelFilterVerifier] = "true"
	job.Spec.Template.Labels[owner.LabelVerifySeat] = strconv.Itoa(seatIdx)

	// Owned by the REDUCE task (not the candidate): TaskReconciler's watch
	// re-enqueues the reduce CR — not the already-terminal candidate — on
	// this Job's completion, mirroring dispatchOneFilterVerifier's identical
	// rationale (task_controller.go).
	if oErr := owner.EnsureOwnerRef(job, task, r.Scheme); oErr != nil {
		return fmt.Errorf("dispatchOneTournamentPanelSeat: ensure owner ref: %w", oErr)
	}
	if cErr := r.Deps.EndpointAdmission.Create(ctx, r.Client, job); cErr != nil {
		if !apierrors.IsAlreadyExists(cErr) {
			return fmt.Errorf("dispatchOneTournamentPanelSeat: create tournament panel seat job %s: %w", jobName, cErr)
		}
		// AlreadyExists: idempotent success — watch-lag race, or a retry
		// after a prior cap-hit deferred dispatch.
		logf.FromContext(ctx).Info("tournament panel seat job already exists; treating as successful dispatch", "job", jobName)
	}
	logf.FromContext(ctx).Info("dispatched tournament panel seat", "candidate", candidate.Name, "job", jobName, "seat", seatIdx)
	return nil
}

// buildTournamentVerifierEnvelopeIn constructs and marshals the EnvelopeIn
// for ONE candidate's ONE panel seat: a K=1-per-seat, candidate-blind
// judgment dispatch — mirrors buildFilterVerifierEnvelopeIn's (Phase 59,
// task_controller.go) exact shape (Role="verifier", Level="system", Verify:
// nil — no worktree/gate-command, D-05's "pure declared-summary judgment")
// with buildVerifierSeatEnvelopeIn's (Phase 58, task_controller.go) per-seat
// Provider.Vendor/Model override composed in. Reuses filterVerifierRenderData
// and filterSeamSpecPlaceholder (task_controller.go) UNMODIFIED — the SAME
// "filter"/"system" prompt template judges a tournament panel seat, since a
// panel seat judges its candidate blind against the seam's spec exactly like
// a filter verifier does (Pattern 2; no new template authored this plan).
func (r *TaskReconciler) buildTournamentVerifierEnvelopeIn(task *tideprojectv1alpha3.Task, sibling *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project, token string, seat pkgdispatch.VerifyPanelSeat) (pkgdispatch.EnvelopeIn, []byte, error) {
	uid := string(sibling.UID)
	envIn := pkgdispatch.EnvelopeIn{
		APIVersion:    pkgdispatch.APIVersionV1Alpha1,
		Kind:          pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:       uid,
		Role:          "verifier",
		Level:         "system",
		Rung:          sibling.Spec.Rung,
		LoopRunID:     uid,
		AttemptID:     fmt.Sprintf("%s-1", uid),
		Provider:      resolveVerifierSeatProvider(project, "task", seat, r.Deps.HelmProviderDefaults),
		ProxyEndpoint: credproxyEndpoint,
		SignedToken:   token,
		// Verify: intentionally nil — no gate command/worktree for this
		// dispatch (mirrors buildFilterVerifierEnvelopeIn's own doc comment).
	}

	tmpl, tErr := common.LoadPromptTemplate("filter", "system")
	if tErr != nil {
		return pkgdispatch.EnvelopeIn{}, nil, fmt.Errorf("load tournament panel prompt template: %w", tErr)
	}
	renderData := filterVerifierRenderData{
		EnvelopeIn:      envIn,
		SeamSpec:        filterSeamSpecPlaceholder(task, sibling),
		CandidateBranch: pkggit.TaskBranchName(uid),
		CandidateImage:  resolveTaskImage(project, sibling, r.Deps.HelmProviderDefaults),
	}
	var promptBuf bytes.Buffer
	if xErr := tmpl.Execute(&promptBuf, renderData); xErr != nil {
		return pkgdispatch.EnvelopeIn{}, nil, fmt.Errorf("render tournament panel prompt template: %w", xErr)
	}
	envIn.Prompt = promptBuf.String()

	data, mErr := json.Marshal(envIn)
	if mErr != nil {
		return pkgdispatch.EnvelopeIn{}, nil, fmt.Errorf("marshal tournament panel seat envelope: %w", mErr)
	}
	return envIn, data, nil
}
