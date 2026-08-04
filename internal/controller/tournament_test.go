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

// tournament_test.go — Phase 61 FAN-05 coverage, mirroring
// tidepool_filter_test.go's table/fixture shape (extend the sibling
// precedent, don't fork a new style):
//
//	Task 2: rankTournamentCandidates (pure, no client) + collectTournamentDecisions
//	(fake client + panelMapEnvReader, fail-closed) + the zero-clear routing
//	handoff to the EXISTING routeFilterZeroClear (tidepool.go, UNMODIFIED).
//	Task 3 (this file, appended below by its own commit): dispatchTournamentPanel
//	— N*K whole-shape atomic admission, zero head-to-head Jobs, idempotent
//	re-reconcile.
package controller

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/owner"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// ============================================================
// Fixtures — mirror tidepool_filter_test.go's newFilter* precedent, scoped
// to the tournament strategy.
// ============================================================

func newTournamentReduceFixture(name string, n int32) *tideprojectv1alpha3.Task {
	return &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", UID: types.UID(name + "-uid")},
		Spec: tideprojectv1alpha3.TaskSpec{
			Tidepool: &tideprojectv1alpha3.TidepoolSpec{
				N:      n,
				Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: reduceStrategyTournament, MinSuccess: 1},
			},
		},
	}
}

func newTournamentCandidateFixture(name string, index int) *tideprojectv1alpha3.Task {
	return &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			UID:       types.UID(name + "-uid"),
			Labels:    map[string]string{owner.LabelTidepoolIndex: strconv.Itoa(index)},
		},
		Status: tideprojectv1alpha3.TaskStatus{Phase: tideprojectv1alpha3.LevelPhaseSucceeded},
	}
}

func newTournamentTestProject(name string) *tideprojectv1alpha3.Project {
	return &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", UID: types.UID(name + "-uid")},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
		},
	}
}

// newTournamentTestReconciler mirrors newFilterTestReconciler; envReader
// defaults to a plain empty mapEnvReader (every candidate's read fails
// closed) when nil is passed.
func newTournamentTestReconciler(c client.Client, scheme *runtime.Scheme, envReader podjob.EnvelopeReader) *TaskReconciler {
	if envReader == nil {
		envReader = newMapEnvReader()
	}
	return &TaskReconciler{
		Client: c,
		Scheme: scheme,
		Deps: TaskReconcilerDeps{
			VerifierImage:  "tide-langgraph-verifier:test",
			CredproxyImage: testCredproxyImage,
			SigningKey:     testSigningKey,
			EnvReader:      envReader,
			Reservations:   budget.NewReservationStore(),
		},
	}
}

func namesOf(ranked []*tideprojectv1alpha3.Task) []string {
	names := make([]string, len(ranked))
	for i, t := range ranked {
		names[i] = t.Name
	}
	return names
}

// ============================================================
// Task 2: rankTournamentCandidates (pure function, no client)
// ============================================================

func TestRankTournamentCandidates(t *testing.T) {
	t.Run("single floor clearer wins, REPAIRABLE excluded", func(t *testing.T) {
		s0 := newTournamentCandidateFixture("s0", 0)
		s1 := newTournamentCandidateFixture("s1", 1)
		decisions := map[string]pkgdispatch.GateDecision{
			"s0": {Verdict: pkgdispatch.VerdictApproved},
			"s1": {Verdict: pkgdispatch.VerdictRepairable},
		}
		ranked := rankTournamentCandidates([]tideprojectv1alpha3.Task{*s0, *s1}, decisions)
		if got := namesOf(ranked); len(got) != 1 || got[0] != "s0" {
			t.Fatalf("ranked = %v, want [s0]", got)
		}
	})

	t.Run("fewer blockers ranks higher (lower severity-weighted score)", func(t *testing.T) {
		s0 := newTournamentCandidateFixture("s0", 0)
		s1 := newTournamentCandidateFixture("s1", 1)
		decisions := map[string]pkgdispatch.GateDecision{
			"s0": {Verdict: pkgdispatch.VerdictApproved, Findings: blockerFindings(1)},
			"s1": {Verdict: pkgdispatch.VerdictApproved, Findings: otherFindings(5)},
		}
		ranked := rankTournamentCandidates([]tideprojectv1alpha3.Task{*s0, *s1}, decisions)
		if got := namesOf(ranked); len(got) != 2 || got[0] != "s1" || got[1] != "s0" {
			t.Fatalf("ranked = %v, want [s1 s0] (s1's 5 advisory findings still beat s0's 1 blocker)", got)
		}
	})

	t.Run("equal score+blockers+findings ties to lower LabelTidepoolIndex, never sibling.Name", func(t *testing.T) {
		// Names deliberately reversed from index so a name-based tiebreak
		// (Pitfall 3's pickQuorumWinner precedent — the WRONG one here)
		// would pick the opposite winner from the index-based one under test.
		zLater := newTournamentCandidateFixture("zzz-later-name", 0)
		aFirst := newTournamentCandidateFixture("aaa-first-name", 1)
		decisions := map[string]pkgdispatch.GateDecision{
			"zzz-later-name": {Verdict: pkgdispatch.VerdictApproved, Findings: otherFindings(1)},
			"aaa-first-name": {Verdict: pkgdispatch.VerdictApproved, Findings: otherFindings(1)},
		}
		ranked := rankTournamentCandidates([]tideprojectv1alpha3.Task{*zLater, *aFirst}, decisions)
		if got := namesOf(ranked); len(got) != 2 || got[0] != "zzz-later-name" {
			t.Fatalf("ranked[0] = %v, want zzz-later-name first (LabelTidepoolIndex=0, despite lexically-later name)", got)
		}
	})

	t.Run("winner + graft material ordering across N clearers", func(t *testing.T) {
		s0 := newTournamentCandidateFixture("s0", 0)
		s1 := newTournamentCandidateFixture("s1", 1)
		s2 := newTournamentCandidateFixture("s2", 2)
		decisions := map[string]pkgdispatch.GateDecision{
			"s0": {Verdict: pkgdispatch.VerdictApproved, Findings: blockerFindings(2)},
			"s1": {Verdict: pkgdispatch.VerdictApproved, Findings: blockerFindings(0)},
			"s2": {Verdict: pkgdispatch.VerdictApproved, Findings: blockerFindings(1)},
		}
		ranked := rankTournamentCandidates([]tideprojectv1alpha3.Task{*s0, *s1, *s2}, decisions)
		got := namesOf(ranked)
		want := []string{"s1", "s2", "s0"}
		if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
			t.Fatalf("ranked = %v, want %v (winner=clearers[0], graft material=clearers[1:])", got, want)
		}
	})

	t.Run("zero floor-clearers returns empty (D-04, never a guessed winner)", func(t *testing.T) {
		s0 := newTournamentCandidateFixture("s0", 0)
		decisions := map[string]pkgdispatch.GateDecision{"s0": {Verdict: pkgdispatch.VerdictBlocked}}
		ranked := rankTournamentCandidates([]tideprojectv1alpha3.Task{*s0}, decisions)
		if len(ranked) != 0 {
			t.Errorf("ranked = %v, want empty", namesOf(ranked))
		}
	})

	t.Run("a non-Succeeded sibling with a stray decision entry never clears", func(t *testing.T) {
		failed := newTournamentCandidateFixture("s0", 0)
		failed.Status.Phase = tideprojectv1alpha3.LevelPhaseFailed
		decisions := map[string]pkgdispatch.GateDecision{"s0": {Verdict: pkgdispatch.VerdictApproved}}
		ranked := rankTournamentCandidates([]tideprojectv1alpha3.Task{*failed}, decisions)
		if len(ranked) != 0 {
			t.Errorf("ranked = %v, want empty (Failed sibling is never a candidate)", namesOf(ranked))
		}
	})
}

// ============================================================
// Task 2: collectTournamentDecisions (fake client + panelMapEnvReader)
// ============================================================

// TestCollectTournamentDecisions_FailClosed proves Pitfall 6: a missing,
// errored, or zero-seat panel read all fold that candidate's decision to
// VerdictBlocked — a plumbing bug can never masquerade as APPROVED — while a
// real K-seat fixture folds via reduceGateDecisions (Phase 58, UNMODIFIED) to
// the expected verdict, and a Failed candidate is never collected at all.
func TestCollectTournamentDecisions_FailClosed(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newTournamentTestProject("tourn-collect-proj")

	s0 := newTournamentCandidateFixture("s0", 0) // real 2-seat dominance fold -> APPROVED
	s1 := newTournamentCandidateFixture("s1", 1) // no panel entry registered -> BLOCKED
	s2 := newTournamentCandidateFixture("s2", 2) // registered read error -> BLOCKED
	s3 := newTournamentCandidateFixture("s3", 3)
	s3.Status.Phase = tideprojectv1alpha3.LevelPhaseFailed // never verified, never collected

	envReader := newPanelMapEnvReader()
	envReader.SetPanelOut(string(s0.UID), []pkgdispatch.GateDecision{
		{Verdict: pkgdispatch.VerdictApproved},
		{Verdict: pkgdispatch.VerdictApproved},
	})
	envReader.SetPanelErr(string(s2.UID), fmt.Errorf("boom: panel read failed"))

	c := fake.NewClientBuilder().WithScheme(s).Build()
	r := &TaskReconciler{
		Client: c,
		Deps: TaskReconcilerDeps{
			EnvReader:    envReader,
			Reservations: budget.NewReservationStore(),
		},
	}

	decisions, _ := r.collectTournamentDecisions(context.Background(), project,
		[]tideprojectv1alpha3.Task{*s0, *s1, *s2, *s3}, 2, pkgdispatch.ReducePanelStrategyDominance, 1)

	if got := decisions["s0"].Verdict; got != pkgdispatch.VerdictApproved {
		t.Errorf("s0 verdict = %q, want APPROVED (2/2 real seats dominance-fold)", got)
	}
	if got := decisions["s1"].Verdict; got != pkgdispatch.VerdictBlocked {
		t.Errorf("s1 verdict = %q, want BLOCKED (zero readable seats, fail-closed)", got)
	}
	if got := decisions["s2"].Verdict; got != pkgdispatch.VerdictBlocked {
		t.Errorf("s2 verdict = %q, want BLOCKED (panel read error, fail-closed)", got)
	}
	if _, ok := decisions["s3"]; ok {
		t.Errorf("Failed candidate s3 got a decision entry; want none (never verified, never collected)")
	}
}

// ============================================================
// Task 2: zero-clear routing — dispatchTournamentReduce hands a zero-clear
// round to the EXISTING routeFilterZeroClear (tidepool.go, reused
// UNMODIFIED) — proven via the phase seam, whose ResolveLoopPolicy default
// hardcodes MaxIterations=0 (immediate onExhaustion, mirroring
// TestGenerateFilterZeroClear_PhaseSeam_Exhausted_OnIteration1's exact
// shape) so the assertion is stable regardless of the regen-lap's own
// strategy-preservation correctness, which is out of this plan's declared
// scope.
// ============================================================

func TestTournamentZeroClearRouting(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newTournamentTestProject("tourn-zeroclear-proj")
	targetPhase := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "target-phase-tourn", Namespace: "default", UID: types.UID("target-phase-tourn-uid")},
	}
	hostPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "host-plan-tourn", Namespace: "default", UID: types.UID("host-plan-tourn-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "target-phase-tourn"},
	}
	reduce := newTournamentReduceFixture("tide-tourn-phase-target-phase-tourn-uid", 1)
	reduce.Spec.Tidepool.Rung = "phase"
	sib0 := newTournamentCandidateFixture("tide-tourn-phase-target-phase-tourn-uid-s0", 0)
	sib0.Spec.Rung = "phase"
	sib0.Spec.PlanRef = "host-plan-tourn"

	// A pre-terminal K=1 seat-0 Job for sib0 so dispatchTournamentPanel
	// observes allLanded=true on this reconcile without dispatching anything
	// new (K=1 is resolveTournamentPanelSeats' own degenerate default — no
	// tournament chart config is wired into this fixture's Deps).
	seatJobName := podjob.VerifierJobName(filterVerifierJobLevel, string(sib0.UID), 1) + "-seat0"
	seatJob := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: seatJobName, Namespace: "default"}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPhase, hostPlan, reduce, sib0, seatJob).
		WithStatusSubresource(targetPhase, reduce, sib0, project, seatJob).
		Build()
	markJobComplete(t, c, seatJobName)

	// A plain empty mapEnvReader: every candidate's panel read fails closed
	// to BLOCKED (Pitfall 6), so this round zero-clears deterministically.
	r := newTournamentTestReconciler(c, s, nil)
	siblings := []tideprojectv1alpha3.Task{*sib0}

	if _, err := r.dispatchTournamentReduce(context.Background(), reduce, project, siblings); err != nil {
		t.Fatalf("dispatchTournamentReduce: %v", err)
	}

	var gotPhase tideprojectv1alpha3.Phase
	if err := c.Get(context.Background(), types.NamespacedName{Name: "target-phase-tourn", Namespace: "default"}, &gotPhase); err != nil {
		t.Fatalf("get target phase: %v", err)
	}
	if gotPhase.Status.Phase != tideprojectv1alpha3.LevelPhaseAwaitingApproval {
		t.Errorf("target phase Phase = %q, want %q (phase-level default onExhaustion=requireApproval)",
			gotPhase.Status.Phase, tideprojectv1alpha3.LevelPhaseAwaitingApproval)
	}
	if gotPhase.Status.Phase == tideprojectv1alpha3.LevelPhaseSucceeded {
		t.Error("target phase Phase = Succeeded, want never on a zero-clear (no false success)")
	}

	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	if gotReduce.Status.Phase == tideprojectv1alpha3.LevelPhaseSucceeded {
		t.Error("reduce phase = Succeeded, want never on a zero-clear")
	}
	for _, cond := range gotReduce.Status.Conditions {
		if strings.Contains(cond.Message, "graft-merge stage") {
			t.Errorf("reduce carries a graft-merge-stage condition — the merge stub must NEVER be invoked on a zero-clear round: %+v", cond)
		}
	}
}
