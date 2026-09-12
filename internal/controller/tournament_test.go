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
//	to routeTournamentZeroClear (tournament.go) — a tournament round has NO
//	regeneration lap, so it always escalates straight to onExhaustion (WR-01),
//	never the generate-and-filter path's own regeneration-capable zero-clear
//	router (tidepool.go, itself unchanged; the tournament path never calls it,
//	61-15).
//	Task 3: dispatchTournamentPanel — N*K whole-shape atomic admission, zero
//	head-to-head Jobs, idempotent re-reconcile.
package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	tidemetrics "github.com/jsquirrelz/tide/internal/metrics"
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

	decisions, _, err := r.collectTournamentDecisions(context.Background(), project,
		[]tideprojectv1alpha3.Task{*s0, *s1, *s2, *s3}, 2, pkgdispatch.ReducePanelStrategyDominance, 1)
	if err != nil {
		t.Fatalf("collectTournamentDecisions: %v (this fixture's s2 error is a genuine integrity failure, not a transport blip — it must fold BLOCKED, not abort)", err)
	}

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

// TestCollectTournamentDecisions_TransientTransportError_NeverPersistsBlocked
// proves WR-04 (61-VERIFICATION.md gap 4, Phase 61 Plan 61-20): a transient
// transport/config failure at the panel-read boundary — the
// ErrPanelSeatsUnreadable and ErrPanelSeatsIncomplete classes — must abort
// the collect and propagate as an ordinary error, never fold into a durable
// BLOCKED verdict that persistTournamentPanelDecisions then makes permanent.
// Pre-61-13 a hiccup at this moment was self-healing (the next reconcile
// re-collected); post-61-13 the SAME reconcile persists the fold and every
// later reconcile reconstructs from it, so a network blip could durably
// block a candidate carrying a real APPROVED verdict — or, at N candidates,
// zero-clear a fully-paid round.
func TestCollectTournamentDecisions_TransientTransportError_NeverPersistsBlocked(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{"transport-unreadable", fmt.Errorf("wrap: %w", podjob.ErrPanelSeatsUnreadable)},
		{"seats-incomplete", fmt.Errorf("wrap: %w", podjob.ErrPanelSeatsIncomplete)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := fakeSchemeWithAll(t)
			project := newTournamentTestProject("tourn-transient-proj-" + tc.name)
			targetPhase := &tideprojectv1alpha3.Phase{
				ObjectMeta: metav1.ObjectMeta{Name: "target-phase-tourn-transient-" + tc.name, Namespace: "default", UID: types.UID("target-phase-tourn-transient-" + tc.name + "-uid")},
			}
			hostPlan := &tideprojectv1alpha3.Plan{
				ObjectMeta: metav1.ObjectMeta{Name: "host-plan-tourn-transient-" + tc.name, Namespace: "default", UID: types.UID("host-plan-tourn-transient-" + tc.name + "-uid")},
				Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "target-phase-tourn-transient-" + tc.name},
			}
			reduce := newTournamentReduceFixture("reduce-tourn-transient-"+tc.name, 1)
			reduce.Spec.Tidepool.Rung = "phase"
			sib0 := newTournamentCandidateFixture("reduce-tourn-transient-"+tc.name+"-s0", 0)
			sib0.Spec.Rung = "phase"
			sib0.Spec.PlanRef = hostPlan.Name

			seatJobName := tournamentPanelSeatJobName(string(sib0.UID), 0)
			seatJob := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: seatJobName, Namespace: "default"}}

			c := fake.NewClientBuilder().WithScheme(s).
				WithObjects(project, targetPhase, hostPlan, reduce, sib0, seatJob).
				WithStatusSubresource(targetPhase, reduce, sib0, project, seatJob).
				Build()
			markJobComplete(t, c, seatJobName)

			envReader := newPanelMapEnvReader()
			envReader.SetPanelErr(string(sib0.UID), tc.err)

			r := newTournamentTestReconciler(c, s, envReader)
			siblings := []tideprojectv1alpha3.Task{*sib0}

			_, dispatchErr := r.dispatchTournamentReduce(context.Background(), reduce, project, siblings)
			if dispatchErr == nil {
				t.Fatal("dispatchTournamentReduce() error = nil, want a non-nil error so controller-runtime retries")
			}

			var gotReduce tideprojectv1alpha3.Task
			if getErr := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce); getErr != nil {
				t.Fatalf("get reduce: %v", getErr)
			}
			if gotReduce.Status.TournamentPanelLandedUID != "" {
				t.Errorf("TournamentPanelLandedUID = %q, want empty — a transport error must never persist the panel-landed marker", gotReduce.Status.TournamentPanelLandedUID)
			}
			if len(gotReduce.Status.PersistedPanelDecisions) != 0 {
				t.Errorf("PersistedPanelDecisions = %+v, want empty — a transport error must never persist a fold", gotReduce.Status.PersistedPanelDecisions)
			}
			if gotReduce.Status.Phase == tideprojectv1alpha3.LevelPhaseFailed || gotReduce.Status.Phase == tideprojectv1alpha3.LevelPhaseSucceeded {
				t.Errorf("reduce Status.Phase = %q, want NOT a terminal phase — a retryable error must never terminalize the round", gotReduce.Status.Phase)
			}
		})
	}
}

// TestCollectTournamentDecisions_GenuineIntegrityFailures_StillFoldBlocked
// proves the GREEN-guard half of WR-04: an unparseable seat envelope and a
// duplicated seat label remain genuinely fail-closed to VerdictBlocked and
// do NOT abort the whole collect — only the transport/incomplete classes
// above become retryable.
func TestCollectTournamentDecisions_GenuineIntegrityFailures_StillFoldBlocked(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newTournamentTestProject("tourn-integrity-proj")

	s0 := newTournamentCandidateFixture("s0-integrity", 0) // unparseable envelope
	s1 := newTournamentCandidateFixture("s1-integrity", 1) // duplicated seat label
	s2 := newTournamentCandidateFixture("s2-integrity", 2) // zero-seat read (no entry registered)

	envReader := newPanelMapEnvReader()
	envReader.SetPanelErr(string(s0.UID), fmt.Errorf("wrap: %w", errors.New("json: unexpected end of JSON input")))
	envReader.SetPanelErr(string(s1.UID), fmt.Errorf("wrap: %w", podjob.ErrPanelSeatLabelDuplicated))

	c := fake.NewClientBuilder().WithScheme(s).Build()
	r := &TaskReconciler{
		Client: c,
		Deps: TaskReconcilerDeps{
			EnvReader:    envReader,
			Reservations: budget.NewReservationStore(),
		},
	}

	decisions, _, err := r.collectTournamentDecisions(context.Background(), project,
		[]tideprojectv1alpha3.Task{*s0, *s1, *s2}, 1, pkgdispatch.ReducePanelStrategyDominance, 1)
	if err != nil {
		t.Fatalf("collectTournamentDecisions: %v, want no error — genuine integrity failures fold per-candidate, they don't abort the collect", err)
	}
	for _, name := range []string{"s0-integrity", "s1-integrity", "s2-integrity"} {
		if got := decisions[name].Verdict; got != pkgdispatch.VerdictBlocked {
			t.Errorf("decisions[%q].Verdict = %q, want BLOCKED (genuine integrity failure, fail-closed)", name, got)
		}
	}
}

// ============================================================
// Task 2: zero-clear routing — dispatchTournamentReduce hands a zero-clear
// round to routeTournamentZeroClear (tournament.go), which resolves the
// seam with the SAME seam-resolution preamble the generate-and-filter zero-clear
// router uses (tidepool.go, itself unchanged) but skips straight to the
// onExhaustion terminal — proven via the phase seam, whose ResolveLoopPolicy
// default hardcodes MaxIterations=0 (immediate onExhaustion, mirroring
// TestGenerateFilterZeroClear_PhaseSeam_Exhausted_OnIteration1's exact
// shape).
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
	seatJobName := tournamentPanelSeatJobName(string(sib0.UID), 0)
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

// TestTournamentZeroClearRouting_PlanSeam_NeverRegeneratesAsFilterRound is
// the WR-01 RED-first regression (61-15, 61-VERIFICATION.md gap 6): a
// zero-clear tournament round on a PLAN-rung seam — whose ResolveLoopPolicy
// default is MaxIterations=1, a real bounded lap available — must NOT fire
// the generate-and-filter zero-clear router's own regeneration trigger
// (which would hard-code a FRESH generate-filter/ round, a shape the
// operator never opted into, D-12). It must escalate through the SAME
// onExhaustion terminal as an already-exhausted round, consuming no regen
// lap at all. Against pre-fix source (dispatchTournamentReduce still
// calling the generate-and-filter zero-clear router directly) this FAILS: a
// "...-regen1" filter seed Task is created and the target plan never
// reaches VerifyHalted on the first zero-clear.
func TestTournamentZeroClearRouting_PlanSeam_NeverRegeneratesAsFilterRound(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newTournamentTestProject("tourn-zeroclear-plan-proj")
	targetPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "target-plan-tourn", Namespace: "default", UID: types.UID("target-plan-tourn-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "some-phase-tourn"},
	}
	reduce := newTournamentReduceFixture("tide-tourn-plan-target-plan-tourn-uid", 1)
	reduce.Spec.Tidepool.Rung = "plan"
	sib0 := newTournamentCandidateFixture("tide-tourn-plan-target-plan-tourn-uid-s0", 0)
	sib0.Spec.Rung = "plan"
	sib0.Spec.PlanRef = "target-plan-tourn"

	// A pre-terminal K=1 seat-0 Job so dispatchTournamentPanel observes
	// allLanded=true without dispatching anything new this reconcile.
	seatJobName := tournamentPanelSeatJobName(string(sib0.UID), 0)
	seatJob := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: seatJobName, Namespace: "default"}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPlan, reduce, sib0, seatJob).
		WithStatusSubresource(targetPlan, reduce, sib0, project, seatJob).
		Build()
	markJobComplete(t, c, seatJobName)

	// A plain empty mapEnvReader: every candidate's panel read fails closed
	// to BLOCKED (Pitfall 6), so this round zero-clears deterministically.
	r := newTournamentTestReconciler(c, s, nil)
	siblings := []tideprojectv1alpha3.Task{*sib0}

	if _, err := r.dispatchTournamentReduce(context.Background(), reduce, project, siblings); err != nil {
		t.Fatalf("dispatchTournamentReduce: %v", err)
	}

	// (a) NO filter regen seed Task was created — no Task anywhere carries
	// Reduce.Strategy==filter or a generate-filter/ PromptPath.
	var taskList tideprojectv1alpha3.TaskList
	if err := c.List(context.Background(), &taskList, client.InNamespace("default")); err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	for i := range taskList.Items {
		tk := &taskList.Items[i]
		if tk.Spec.Tidepool != nil && tk.Spec.Tidepool.Reduce != nil && tk.Spec.Tidepool.Reduce.Strategy == reduceStrategyFilter {
			t.Errorf("task %q carries Reduce.Strategy=filter — a tournament zero-clear must never regenerate as a filter round (WR-01)", tk.Name)
		}
		if strings.HasPrefix(tk.Spec.PromptPath, "generate-filter/") {
			t.Errorf("task %q carries a generate-filter/ PromptPath — a tournament zero-clear must never regenerate as a filter round (WR-01)", tk.Name)
		}
	}

	// (b) the seam reaches the onExhaustion terminal on the FIRST zero-clear
	// (never a regen lap) — plan-level default escalation=escalate, so the
	// target plan lands VerifyHalted with ExitEscalated, exactly like an
	// ALREADY-exhausted round would (mirrors
	// TestGenerateFilterZeroClear_PlanSeam_Exhausted_RoutesToOnExhaustion's
	// terminal shape, but on iteration 0 instead of iteration 1).
	var gotPlan tideprojectv1alpha3.Plan
	if err := c.Get(context.Background(), types.NamespacedName{Name: "target-plan-tourn", Namespace: "default"}, &gotPlan); err != nil {
		t.Fatalf("get target plan: %v", err)
	}
	if gotPlan.Status.Phase != tideprojectv1alpha3.LevelPhaseVerifyHalted {
		t.Errorf("target plan Phase = %q, want %q (a tournament zero-clear consumes no regen lap, escalates immediately)",
			gotPlan.Status.Phase, tideprojectv1alpha3.LevelPhaseVerifyHalted)
	}
	if gotPlan.Status.LoopStatus.ExitReason != tideprojectv1alpha3.ExitEscalated {
		t.Errorf("target plan LoopStatus.ExitReason = %q, want %q", gotPlan.Status.LoopStatus.ExitReason, tideprojectv1alpha3.ExitEscalated)
	}

	var gotProject tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Name: project.Name, Namespace: "default"}, &gotProject); err != nil {
		t.Fatalf("get project: %v", err)
	}
	if !meta.IsStatusConditionTrue(gotProject.Status.Conditions, tideprojectv1alpha3.ConditionVerifyHalt) {
		t.Errorf("project ConditionVerifyHalt not raised: %+v", gotProject.Status.Conditions)
	}

	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	if gotReduce.Status.Phase != tideprojectv1alpha3.LevelPhaseFailed {
		t.Errorf("reduce phase = %q, want Failed (final exhaustion terminal, no regen lap ever fires for tournament)", gotReduce.Status.Phase)
	}
}

// ============================================================
// 61-12 CR-01: settlement — dispatchTournamentReduce rolls up the round's
// real panel spend and releases every seat reservation exactly once, on
// BOTH the winner and zero-clear paths, mirroring
// handleTidepoolFilterCompletion's own settlement block (task_controller.go).
// ============================================================

// TestDispatchTournamentReduce_Winner_SettlesUsageAndReleasesSeatsOnce proves
// a winning round rolls up its real K-seat panel spend into
// Project.Status.Budget.CostSpentCents and releases every
// filterVerifierReservationKey(uid)+"-seat"+i slot exactly once — the
// reduce's own still-owed merge-stage slot (bare UID key) is left held, and
// a second reconcile against the same landed decisions must not double the
// roll-up (the TidepoolWinnerSettledUID marker).
func TestDispatchTournamentReduce_Winner_SettlesUsageAndReleasesSeatsOnce(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newTournamentTestProject("tourn-settle-win-proj")
	targetPhase := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "target-phase-tourn-settle-win", Namespace: "default", UID: types.UID("target-phase-tourn-settle-win-uid")},
	}
	hostPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "host-plan-tourn-settle-win", Namespace: "default", UID: types.UID("host-plan-tourn-settle-win-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "target-phase-tourn-settle-win"},
	}
	reduce := newTournamentReduceFixture("reduce-tourn-settle-win", 1)
	reduce.Spec.Tidepool.Rung = "phase"
	sib0 := newTournamentCandidateFixture("reduce-tourn-settle-win-s0", 0)
	sib0.Spec.Rung = "phase"
	sib0.Spec.PlanRef = "host-plan-tourn-settle-win"

	seatJob0Name := tournamentPanelSeatJobName(string(sib0.UID), 0)
	seatJob1Name := tournamentPanelSeatJobName(string(sib0.UID), 1)
	seatJob0 := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: seatJob0Name, Namespace: "default"}}
	seatJob1 := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: seatJob1Name, Namespace: "default"}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPhase, hostPlan, reduce, sib0, seatJob0, seatJob1).
		WithStatusSubresource(targetPhase, reduce, sib0, project, seatJob0, seatJob1).
		Build()
	markJobComplete(t, c, seatJob0Name)
	markJobComplete(t, c, seatJob1Name)

	envReader := newPanelMapEnvReader()
	envReader.SetPanelResults(string(sib0.UID), []podjob.PanelSeatResult{
		{Decision: pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictApproved}, Usage: pkgdispatch.Usage{EstimatedCostCents: 250}},
		{Decision: pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictApproved}, Usage: pkgdispatch.Usage{EstimatedCostCents: 250}},
	})

	r := newTournamentTestReconciler(c, s, envReader)
	r.Deps.TournamentDefaults = map[string]pkgdispatch.TournamentLevelDefault{
		"phase": {Enabled: true, Panel: &pkgdispatch.VerifyPanel{K: 2, Reduce: pkgdispatch.VerifyPanelReduce{Strategy: pkgdispatch.ReducePanelStrategyDominance, MinSuccess: 1}}},
	}
	seatKey0 := filterVerifierReservationKey(string(sib0.UID)) + "-seat0"
	seatKey1 := filterVerifierReservationKey(string(sib0.UID)) + "-seat1"
	r.Deps.Reservations.Reserve(seatKey0, 100)
	r.Deps.Reservations.Reserve(seatKey1, 100)
	r.Deps.Reservations.Reserve(string(reduce.UID), 100) // the merge-stage "+1" slot — must survive settlement

	siblings := []tideprojectv1alpha3.Task{*sib0}

	if _, err := r.dispatchTournamentReduce(context.Background(), reduce, project, siblings); err != nil {
		t.Fatalf("dispatchTournamentReduce: %v", err)
	}

	if got := r.Deps.Reservations.ReservedFor(seatKey0); got != 0 {
		t.Errorf("seat0 reservation = %d after settlement, want 0 (released, CR-01)", got)
	}
	if got := r.Deps.Reservations.ReservedFor(seatKey1); got != 0 {
		t.Errorf("seat1 reservation = %d after settlement, want 0 (released, CR-01)", got)
	}
	if got := r.Deps.Reservations.ReservedFor(string(reduce.UID)); got != 100 {
		t.Errorf("reduce merge-stage slot = %d after settlement, want 100 (still owed to the merge stage, must not be released here)", got)
	}

	var gotProject tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Name: project.Name, Namespace: "default"}, &gotProject); err != nil {
		t.Fatalf("get project: %v", err)
	}
	if gotProject.Status.Budget.CostSpentCents != 500 {
		t.Errorf("CostSpentCents = %d, want 500 (2 real panel seats rolled up, CR-01)", gotProject.Status.Budget.CostSpentCents)
	}

	// Re-fetch and re-run against the SAME landed decisions: the
	// TidepoolWinnerSettledUID marker must prevent a second roll-up.
	var reduceLatest tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &reduceLatest); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	var sibLatest tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: sib0.Name, Namespace: "default"}, &sibLatest); err != nil {
		t.Fatalf("get sib0: %v", err)
	}
	if _, err := r.dispatchTournamentReduce(context.Background(), &reduceLatest, &gotProject, []tideprojectv1alpha3.Task{sibLatest}); err != nil {
		t.Fatalf("dispatchTournamentReduce (2nd): %v", err)
	}
	var gotProject2 tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Name: project.Name, Namespace: "default"}, &gotProject2); err != nil {
		t.Fatalf("get project (2nd): %v", err)
	}
	if gotProject2.Status.Budget.CostSpentCents != 500 {
		t.Errorf("CostSpentCents after 2nd call = %d, want 500 unchanged (once-only settle marker must hold)", gotProject2.Status.Budget.CostSpentCents)
	}
}

// TestDispatchTournamentReduce_ZeroClear_SettlesUsageAndReleasesSeatsOnce
// mirrors the winner-path proof above for the ranked==0 zero-clear branch:
// even a round with no floor-clearer still spent real K-seat panel tokens,
// and that spend must roll up + release its seat slot exactly once before
// routing through routeTournamentZeroClear.
func TestDispatchTournamentReduce_ZeroClear_SettlesUsageAndReleasesSeatsOnce(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newTournamentTestProject("tourn-settle-zc-proj")
	targetPhase := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "target-phase-tourn-settle-zc", Namespace: "default", UID: types.UID("target-phase-tourn-settle-zc-uid")},
	}
	hostPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "host-plan-tourn-settle-zc", Namespace: "default", UID: types.UID("host-plan-tourn-settle-zc-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "target-phase-tourn-settle-zc"},
	}
	reduce := newTournamentReduceFixture("tide-tourn-phase-target-phase-tourn-settle-zc-uid", 1)
	reduce.Spec.Tidepool.Rung = "phase"
	sib0 := newTournamentCandidateFixture("tide-tourn-phase-target-phase-tourn-settle-zc-uid-s0", 0)
	sib0.Spec.Rung = "phase"
	sib0.Spec.PlanRef = "host-plan-tourn-settle-zc"

	// A pre-terminal K=1 seat-0 Job (resolveTournamentPanelSeats' own
	// degenerate default — no tournament chart config wired into Deps).
	seatJobName := tournamentPanelSeatJobName(string(sib0.UID), 0)
	seatJob := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: seatJobName, Namespace: "default"}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPhase, hostPlan, reduce, sib0, seatJob).
		WithStatusSubresource(targetPhase, reduce, sib0, project, seatJob).
		Build()
	markJobComplete(t, c, seatJobName)

	// The seat carries real Usage but a BLOCKED verdict, so the round
	// zero-clears (D-04) — CR-01 requires the real spend to roll up anyway.
	envReader := newPanelMapEnvReader()
	envReader.SetPanelResults(string(sib0.UID), []podjob.PanelSeatResult{
		{Decision: pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictBlocked}, Usage: pkgdispatch.Usage{EstimatedCostCents: 75}},
	})

	r := newTournamentTestReconciler(c, s, envReader)
	seatKey0 := filterVerifierReservationKey(string(sib0.UID)) + "-seat0"
	r.Deps.Reservations.Reserve(seatKey0, 100)
	siblings := []tideprojectv1alpha3.Task{*sib0}

	if _, err := r.dispatchTournamentReduce(context.Background(), reduce, project, siblings); err != nil {
		t.Fatalf("dispatchTournamentReduce: %v", err)
	}

	if got := r.Deps.Reservations.ReservedFor(seatKey0); got != 0 {
		t.Errorf("seat0 reservation = %d after zero-clear settlement, want 0 (released, CR-01)", got)
	}

	var gotProject tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Name: project.Name, Namespace: "default"}, &gotProject); err != nil {
		t.Fatalf("get project: %v", err)
	}
	if gotProject.Status.Budget.CostSpentCents != 75 {
		t.Errorf("CostSpentCents = %d, want 75 (zero-clear round's real panel spend still rolled up, CR-01)", gotProject.Status.Budget.CostSpentCents)
	}

	// Re-fetch and re-run: the settle marker must prevent double roll-up even
	// on the zero-clear path.
	var reduceLatest tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &reduceLatest); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	var sibLatest tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: sib0.Name, Namespace: "default"}, &sibLatest); err != nil {
		t.Fatalf("get sib0: %v", err)
	}
	if _, err := r.dispatchTournamentReduce(context.Background(), &reduceLatest, &gotProject, []tideprojectv1alpha3.Task{sibLatest}); err != nil {
		t.Fatalf("dispatchTournamentReduce (2nd): %v", err)
	}
	var gotProject2 tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Name: project.Name, Namespace: "default"}, &gotProject2); err != nil {
		t.Fatalf("get project (2nd): %v", err)
	}
	if gotProject2.Status.Budget.CostSpentCents != 75 {
		t.Errorf("CostSpentCents after 2nd call = %d, want 75 unchanged (once-only settle marker must hold)", gotProject2.Status.Budget.CostSpentCents)
	}
}

// TestDispatchTournamentReduce_ZeroClear_ParkedReEntry_EmitsCompletionOnce
// is the Phase 61 61-18 WR-06 RED-first regression: on the requireApproval
// leg (the phase seam's own default), a zero-clear round's reduce PARKS
// Pending rather than reaching a terminal Failed — so every later reconcile
// of that dormant reduce (the round's own seat Jobs' 600s TTL-GC deletion
// events, a cache resync, a manager restart) re-enters
// dispatchTournamentReduce against the SAME already-settled attempt.
// routeTournamentZeroClear is called UNCONDITIONALLY on current source
// (outside the settlement's own !alreadySettled guard), and its first
// action is emitTaskMetrics(..., countCompletion=true) — so a parked
// zero-clear round's completion counter inflates on every re-entry, even
// though the seam itself is correctly guarded against re-escalation
// (escalateFilterSeamExhausted's own ConditionWaveOrLevelPaused check). The
// FILTER path already guards exactly this shape
// (task_controller.go:handleTidepoolFilterCompletion): its own zero-clear
// router call is the LAST statement INSIDE the !alreadySettled block, and
// re-entry falls through to a bare park. Drives dispatchTournamentReduce
// TWICE against the same attempt; against current source the completion
// counter increments on BOTH calls (total 2), not once.
func TestDispatchTournamentReduce_ZeroClear_ParkedReEntry_EmitsCompletionOnce(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newTournamentTestProject("tourn-zc-reentry-proj")
	targetPhase := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "target-phase-tourn-zc-reentry", Namespace: "default", UID: types.UID("target-phase-tourn-zc-reentry-uid")},
	}
	hostPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "host-plan-tourn-zc-reentry", Namespace: "default", UID: types.UID("host-plan-tourn-zc-reentry-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "target-phase-tourn-zc-reentry"},
	}
	reduce := newTournamentReduceFixture("reduce-tourn-zc-reentry", 1)
	reduce.Spec.Tidepool.Rung = "phase"
	sib0 := newTournamentCandidateFixture("reduce-tourn-zc-reentry-s0", 0)
	sib0.Spec.Rung = "phase"
	sib0.Spec.PlanRef = "host-plan-tourn-zc-reentry"

	seatJobName := tournamentPanelSeatJobName(string(sib0.UID), 0)
	seatJob := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: seatJobName, Namespace: "default"}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPhase, hostPlan, reduce, sib0, seatJob).
		WithStatusSubresource(targetPhase, reduce, sib0, project, seatJob).
		Build()
	markJobComplete(t, c, seatJobName)

	// The seat lands a BLOCKED verdict — a real, non-floor-clearing spend —
	// so the round zero-clears deterministically (D-04).
	envReader := newPanelMapEnvReader()
	envReader.SetPanelResults(string(sib0.UID), []podjob.PanelSeatResult{
		{Decision: pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictBlocked}, Usage: pkgdispatch.Usage{EstimatedCostCents: 42}},
	})

	r := newTournamentTestReconciler(c, s, envReader)
	siblings := []tideprojectv1alpha3.Task{*sib0}

	// project/phase resolve to "unknown" (reduce carries no PlanRef of its
	// own) — the SAME label shape tidepool_filter_test.go's own
	// TasksFailedTotal assertions use.
	before := testutil.ToFloat64(tidemetrics.TasksFailedTotal.WithLabelValues(project.Name, "unknown", "unknown", metricReasonInternal))

	if _, err := r.dispatchTournamentReduce(context.Background(), reduce, project, siblings); err != nil {
		t.Fatalf("dispatchTournamentReduce (1st): %v", err)
	}

	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce (after 1st): %v", err)
	}
	if gotReduce.Status.Phase == tideprojectv1alpha3.LevelPhaseFailed {
		t.Fatalf("reduce phase = Failed after 1st call, want Pending (requireApproval parks rather than failing)")
	}
	wantAttemptKey := fmt.Sprintf("%s-%d", reduce.UID, reduce.Status.Attempt)
	if gotReduce.Status.TidepoolWinnerSettledUID != wantAttemptKey {
		t.Fatalf("TidepoolWinnerSettledUID after 1st call = %q, want %q", gotReduce.Status.TidepoolWinnerSettledUID, wantAttemptKey)
	}

	var gotProjectAfterFirst tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Name: project.Name, Namespace: "default"}, &gotProjectAfterFirst); err != nil {
		t.Fatalf("get project (after 1st): %v", err)
	}

	// Second reconcile against the SAME attempt — the live re-entry shape (a
	// seat Job's own TTL-GC deletion event, a cache resync, or a manager
	// restart against the still-Pending parked reduce).
	gate, err := r.dispatchTournamentReduce(context.Background(), &gotReduce, &gotProjectAfterFirst, siblings)
	if err != nil {
		t.Fatalf("dispatchTournamentReduce (2nd): %v", err)
	}
	if !gate.shouldHalt {
		t.Error("2nd call: shouldHalt = false, want true (bare park re-entry)")
	}
	if gate.result != (ctrl.Result{}) {
		t.Errorf("2nd call: result = %+v, want empty ctrl.Result{} (bare park, no further requeue)", gate.result)
	}

	var gotReduce2 tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce2); err != nil {
		t.Fatalf("get reduce (after 2nd): %v", err)
	}
	if gotReduce2.Status.TidepoolWinnerSettledUID != wantAttemptKey {
		t.Errorf("TidepoolWinnerSettledUID after 2nd call = %q, want unchanged %q (no re-settlement)", gotReduce2.Status.TidepoolWinnerSettledUID, wantAttemptKey)
	}

	var gotProject2 tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Name: project.Name, Namespace: "default"}, &gotProject2); err != nil {
		t.Fatalf("get project (after 2nd): %v", err)
	}
	if gotProject2.Status.Budget.CostSpentCents != gotProjectAfterFirst.Status.Budget.CostSpentCents {
		t.Errorf("CostSpentCents after 2nd call = %d, want unchanged %d (no re-roll-up)",
			gotProject2.Status.Budget.CostSpentCents, gotProjectAfterFirst.Status.Budget.CostSpentCents)
	}

	after := testutil.ToFloat64(tidemetrics.TasksFailedTotal.WithLabelValues(project.Name, "unknown", "unknown", metricReasonInternal))
	if got := after - before; got != 1 {
		t.Errorf("completion counter incremented by %v across both reconciles, want exactly 1 (a parked zero-clear round must count one completion, ever)", got)
	}
}

// TestDispatchTournamentReduce_ZeroClear_InterruptedRouter_ReEntryCompletesTerminalRouting
// is the round-3 CR-02 RED-first regression: stampTidepoolWinnerSettledUID
// lands BEFORE routeTournamentZeroClear runs, so a router failure in that
// window (here: resolveRungWinnerParent's target-Phase Get — the object does
// not exist yet on call 1) leaves the settle marker durably stamped with the
// round's terminal routing NEVER completed. The 61-18 WR-06 re-entry leg was
// a bare shouldHalt, so every later reconcile short-circuited: the seam
// never received its exhaustion park, the reduce stayed Pending with no
// requeue, and the reduce's own "+1" reservation leaked permanently (it is
// released only inside the router's terminals). The re-entry must RE-DRIVE
// the routing idempotently — escalateFilterSeamExhausted's own
// ConditionWaveOrLevelPaused guard makes that safe — while the completion
// metric stays once-only (the WR-06 fix, pinned by the sibling test above,
// must NOT regress).
func TestDispatchTournamentReduce_ZeroClear_InterruptedRouter_ReEntryCompletesTerminalRouting(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newTournamentTestProject("tourn-zc-redrive-proj")
	// The target Phase is deliberately ABSENT at build time — call 1's router
	// fails at resolveRungWinnerParent's Phase Get AFTER the settle marker
	// stamps, reproducing the interrupted-router window.
	hostPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "host-plan-tourn-zc-redrive", Namespace: "default", UID: types.UID("host-plan-tourn-zc-redrive-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "target-phase-tourn-zc-redrive"},
	}
	reduce := newTournamentReduceFixture("reduce-tourn-zc-redrive", 1)
	reduce.Spec.Tidepool.Rung = "phase"
	sib0 := newTournamentCandidateFixture("reduce-tourn-zc-redrive-s0", 0)
	sib0.Spec.Rung = "phase"
	sib0.Spec.PlanRef = "host-plan-tourn-zc-redrive"

	// Declared here (for the fake client's status-subresource GVK
	// registration) but NOT added to WithObjects — it is Created only after
	// call 1, clearing the transient failure.
	targetPhase := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "target-phase-tourn-zc-redrive", Namespace: "default", UID: types.UID("target-phase-tourn-zc-redrive-uid")},
	}

	seatJobName := tournamentPanelSeatJobName(string(sib0.UID), 0)
	seatJob := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: seatJobName, Namespace: "default"}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, hostPlan, reduce, sib0, seatJob).
		WithStatusSubresource(targetPhase, reduce, sib0, project, seatJob).
		Build()
	markJobComplete(t, c, seatJobName)

	// A BLOCKED verdict with real spend: the round zero-clears (D-04).
	envReader := newPanelMapEnvReader()
	envReader.SetPanelResults(string(sib0.UID), []podjob.PanelSeatResult{
		{Decision: pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictBlocked}, Usage: pkgdispatch.Usage{EstimatedCostCents: 42}},
	})

	r := newTournamentTestReconciler(c, s, envReader)
	// The reduce's own merge-stage "+1" slot — released only inside the
	// router's terminals, so the interrupted router leaks it pre-fix.
	r.Deps.Reservations.Reserve(string(reduce.UID), 100)
	siblings := []tideprojectv1alpha3.Task{*sib0}

	before := testutil.ToFloat64(tidemetrics.TasksFailedTotal.WithLabelValues(project.Name, "unknown", "unknown", metricReasonInternal))

	// Call 1: settles, then the router fails resolving the (absent) target
	// Phase — the reconcile errors out with the settle marker already durable.
	if _, err := r.dispatchTournamentReduce(context.Background(), reduce, project, siblings); err == nil {
		t.Fatal("dispatchTournamentReduce (1st) error = nil, want a non-nil resolve-seam error (the interrupted-router window)")
	}

	var gotReduce1 tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce1); err != nil {
		t.Fatalf("get reduce (after 1st): %v", err)
	}
	wantAttemptKey := fmt.Sprintf("%s-%d", reduce.UID, reduce.Status.Attempt)
	if gotReduce1.Status.TidepoolWinnerSettledUID != wantAttemptKey {
		t.Fatalf("TidepoolWinnerSettledUID after 1st call = %q, want %q (the wedge precondition: settled but never routed)", gotReduce1.Status.TidepoolWinnerSettledUID, wantAttemptKey)
	}

	// The transient failure clears: the target Phase now exists.
	if err := c.Create(context.Background(), targetPhase); err != nil {
		t.Fatalf("create target phase: %v", err)
	}

	// Call 2 (re-entry against the settled attempt): must RE-DRIVE the
	// terminal routing, never a bare halt that wedges the round forever.
	gate2, err := r.dispatchTournamentReduce(context.Background(), &gotReduce1, project, siblings)
	if err != nil {
		t.Fatalf("dispatchTournamentReduce (2nd): %v", err)
	}
	if !gate2.shouldHalt {
		t.Error("2nd call: shouldHalt = false, want true")
	}

	var gotPhase tideprojectv1alpha3.Phase
	if err := c.Get(context.Background(), types.NamespacedName{Name: "target-phase-tourn-zc-redrive", Namespace: "default"}, &gotPhase); err != nil {
		t.Fatalf("get target phase: %v", err)
	}
	if gotPhase.Status.Phase != tideprojectv1alpha3.LevelPhaseAwaitingApproval {
		t.Errorf("target phase Phase after re-entry = %q, want %q — the re-entry must complete the seam's terminal routing (CR-02: a transient router error must never permanently lose the escalation)",
			gotPhase.Status.Phase, tideprojectv1alpha3.LevelPhaseAwaitingApproval)
	}

	var gotReduce2 tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce2); err != nil {
		t.Fatalf("get reduce (after 2nd): %v", err)
	}
	if !meta.IsStatusConditionTrue(gotReduce2.Status.Conditions, tideprojectv1alpha3.ConditionWaveOrLevelPaused) {
		t.Errorf("reduce ConditionWaveOrLevelPaused not True after re-entry — the requireApproval park (the round's durable terminal) must land: %+v", gotReduce2.Status.Conditions)
	}
	if got := r.Deps.Reservations.ReservedFor(string(reduce.UID)); got != 0 {
		t.Errorf("reduce merge-stage slot = %d after re-entry, want 0 — the \"+1\" reservation releases only inside the router's terminals, so an unrouted round leaks it permanently", got)
	}

	// Call 3 (re-entry AFTER the park landed): the durable terminal now
	// short-circuits — no re-park, no further routing.
	gate3, err := r.dispatchTournamentReduce(context.Background(), &gotReduce2, project, siblings)
	if err != nil {
		t.Fatalf("dispatchTournamentReduce (3rd): %v", err)
	}
	if !gate3.shouldHalt || gate3.result != (ctrl.Result{}) {
		t.Errorf("3rd call: got (shouldHalt=%v, result=%+v), want a bare halt against the parked terminal", gate3.shouldHalt, gate3.result)
	}

	// WR-06 must not regress: exactly ONE completion counted across all three
	// reconciles (call 1's first drive emitted it before the router failed;
	// the re-drive re-runs ONLY the routing).
	after := testutil.ToFloat64(tidemetrics.TasksFailedTotal.WithLabelValues(project.Name, "unknown", "unknown", metricReasonInternal))
	if got := after - before; got != 1 {
		t.Errorf("completion counter incremented by %v across three reconciles, want exactly 1 (re-driving the routing must never re-count the completion)", got)
	}
}

// ============================================================
// Plan 61-13 Task 1 (CR-03): TournamentPanelLandedUID marker + persisted
// panel decisions.
// ============================================================

// TestDispatchTournamentReduce_PersistsPanelLandedMarker_RoundTripsToSameWinner
// proves CR-03's Task 1 half: once every candidate's panel seat lands,
// dispatchTournamentReduce durably stamps TournamentPanelLandedUID +
// PersistedPanelDecisions exactly once (a second reconcile of the same
// attempt does not grow the slice), and reconstructTournamentDecisions
// rebuilds a map that rankTournamentCandidates ranks IDENTICALLY to the
// live fold — same winner, same runner-up ordering — the property Task 2's
// matched-marker skip depends on.
func TestDispatchTournamentReduce_PersistsPanelLandedMarker_RoundTripsToSameWinner(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newTournamentTestProject("tourn-persist-proj")
	targetPhase := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "target-phase-tourn-persist", Namespace: "default", UID: types.UID("target-phase-tourn-persist-uid")},
	}
	hostPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "host-plan-tourn-persist", Namespace: "default", UID: types.UID("host-plan-tourn-persist-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "target-phase-tourn-persist"},
	}
	reduce := newTournamentReduceFixture("reduce-tourn-persist", 2)
	reduce.Spec.Tidepool.Rung = "phase"
	sib0 := newTournamentCandidateFixture("reduce-tourn-persist-s0", 0)
	sib0.Spec.Rung = "phase"
	sib0.Spec.PlanRef = "host-plan-tourn-persist"
	sib1 := newTournamentCandidateFixture("reduce-tourn-persist-s1", 1)
	sib1.Spec.Rung = "phase"
	sib1.Spec.PlanRef = "host-plan-tourn-persist"

	seatJob0Name := tournamentPanelSeatJobName(string(sib0.UID), 0)
	seatJob1Name := tournamentPanelSeatJobName(string(sib1.UID), 0)
	seatJob0 := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: seatJob0Name, Namespace: "default"}}
	seatJob1 := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: seatJob1Name, Namespace: "default"}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPhase, hostPlan, reduce, sib0, sib1, seatJob0, seatJob1).
		WithStatusSubresource(targetPhase, reduce, sib0, sib1, project, seatJob0, seatJob1).
		Build()
	markJobComplete(t, c, seatJob0Name)
	markJobComplete(t, c, seatJob1Name)

	envReader := newPanelMapEnvReader()
	envReader.SetPanelResults(string(sib0.UID), []podjob.PanelSeatResult{
		{Decision: pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictApproved, Findings: otherFindings(1), Summary: "s0 one advisory finding"}},
	})
	envReader.SetPanelResults(string(sib1.UID), []podjob.PanelSeatResult{
		{Decision: pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictApproved, Summary: "s1 clean"}},
	})

	r := newTournamentTestReconciler(c, s, envReader)
	siblings := []tideprojectv1alpha3.Task{*sib0, *sib1}

	// The LIVE fold, computed independently (a pure call, no side effects) —
	// the baseline this test's persisted-form reconstruction must match.
	liveDecisions, _, liveErr := r.collectTournamentDecisions(context.Background(), project, siblings, 1,
		pkgdispatch.ReducePanelStrategyDominance, 1)
	if liveErr != nil {
		t.Fatalf("collectTournamentDecisions: %v (this fixture carries no transport-class error)", liveErr)
	}
	liveRanked := rankTournamentCandidates(siblings, liveDecisions)
	if len(liveRanked) != 2 {
		t.Fatalf("live ranked = %v, want 2 floor-clearers", namesOf(liveRanked))
	}

	if _, err := r.dispatchTournamentReduce(context.Background(), reduce, project, siblings); err != nil {
		t.Fatalf("dispatchTournamentReduce: %v", err)
	}

	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	wantLandedKey := fmt.Sprintf("%s-%d", reduce.UID, reduce.Status.Attempt)
	if gotReduce.Status.TournamentPanelLandedUID != wantLandedKey {
		t.Fatalf("TournamentPanelLandedUID = %q, want %q", gotReduce.Status.TournamentPanelLandedUID, wantLandedKey)
	}
	if len(gotReduce.Status.PersistedPanelDecisions) != 2 {
		t.Fatalf("PersistedPanelDecisions has %d entries, want 2", len(gotReduce.Status.PersistedPanelDecisions))
	}

	reconstructed := reconstructTournamentDecisions(gotReduce.Status.PersistedPanelDecisions)
	reconstructedRanked := rankTournamentCandidates(siblings, reconstructed)

	got, want := namesOf(reconstructedRanked), namesOf(liveRanked)
	if len(got) != len(want) {
		t.Fatalf("reconstructed ranked = %v, want %v (same length as the live fold)", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("reconstructed ranked = %v, want %v (same winner + runner-up ordering as the live fold)", got, want)
		}
	}

	// Re-reconcile against the SAME attempt: the marker must not re-patch
	// (persistTournamentPanelDecisions' own idempotency guard) — the
	// persisted slice must stay exactly as it was.
	var reduceLatest tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &reduceLatest); err != nil {
		t.Fatalf("get reduce (before 2nd): %v", err)
	}
	if _, err := r.dispatchTournamentReduce(context.Background(), &reduceLatest, project, siblings); err != nil {
		t.Fatalf("dispatchTournamentReduce (2nd): %v", err)
	}
	var gotReduce2 tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce2); err != nil {
		t.Fatalf("get reduce (2nd): %v", err)
	}
	if gotReduce2.Status.TournamentPanelLandedUID != wantLandedKey {
		t.Errorf("TournamentPanelLandedUID after 2nd reconcile = %q, want unchanged %q", gotReduce2.Status.TournamentPanelLandedUID, wantLandedKey)
	}
	if len(gotReduce2.Status.PersistedPanelDecisions) != 2 {
		t.Errorf("PersistedPanelDecisions after 2nd reconcile has %d entries, want unchanged 2", len(gotReduce2.Status.PersistedPanelDecisions))
	}
}

// ============================================================
// Plan 61-13 Task 2 (CR-03): the durable TTL-GC-survives regression.
// ============================================================

// TestDispatchTournamentReduce_TTLGCdSeatJob_DoesNotReDispatch is the CR-03
// RED-first regression: with the panel already landed
// (TournamentPanelLandedUID stamped, Task 1) and a seat Job deleted
// (simulating the seat's 600s TTL-GC,
// internal/dispatch/podjob/jobspec.go DefaultTTLSecondsAfterFinished,
// firing mid-merge), a further reconcile of dispatchTournamentReduce must
// NOT re-Create the seat Job (no re-bill of the N*K panel) and must proceed
// to the merge seam using the persisted decisions. Against pre-Task-2
// source this FAILS: dispatchTournamentPanel's NotFound branch
// re-admits/re-Creates the seat unconditionally.
func TestDispatchTournamentReduce_TTLGCdSeatJob_DoesNotReDispatch(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newTournamentTestProject("tourn-ttlgc-proj")
	targetPhase := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "target-phase-tourn-ttlgc", Namespace: "default", UID: types.UID("target-phase-tourn-ttlgc-uid")},
	}
	hostPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "host-plan-tourn-ttlgc", Namespace: "default", UID: types.UID("host-plan-tourn-ttlgc-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "target-phase-tourn-ttlgc"},
	}
	reduce := newTournamentReduceFixture("reduce-tourn-ttlgc", 1)
	reduce.Spec.Tidepool.Rung = "phase"
	sib0 := newTournamentCandidateFixture("reduce-tourn-ttlgc-s0", 0)
	sib0.Spec.Rung = "phase"
	sib0.Spec.PlanRef = "host-plan-tourn-ttlgc"

	seatJobName := tournamentPanelSeatJobName(string(sib0.UID), 0)
	seatJob := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: seatJobName, Namespace: "default"}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPhase, hostPlan, reduce, sib0, seatJob).
		WithStatusSubresource(targetPhase, reduce, sib0, project, seatJob).
		Build()
	markJobComplete(t, c, seatJobName)

	envReader := newPanelMapEnvReader()
	envReader.SetPanelResults(string(sib0.UID), []podjob.PanelSeatResult{
		{Decision: pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictApproved, Summary: "s0 clean"}},
	})

	r := newTournamentTestReconciler(c, s, envReader)
	siblings := []tideprojectv1alpha3.Task{*sib0}

	// First reconcile: panel lands, marker persists.
	if _, err := r.dispatchTournamentReduce(context.Background(), reduce, project, siblings); err != nil {
		t.Fatalf("dispatchTournamentReduce (1st): %v", err)
	}

	var afterFirst tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &afterFirst); err != nil {
		t.Fatalf("get reduce after 1st: %v", err)
	}
	if afterFirst.Status.TournamentPanelLandedUID == "" {
		t.Fatalf("TournamentPanelLandedUID not stamped after the panel landed")
	}

	// Simulate the seat Job's 600s TTL-GC mid-merge.
	var seatJobLatest batchv1.Job
	if err := c.Get(context.Background(), types.NamespacedName{Name: seatJobName, Namespace: "default"}, &seatJobLatest); err != nil {
		t.Fatalf("get seat job before delete: %v", err)
	}
	if err := c.Delete(context.Background(), &seatJobLatest); err != nil {
		t.Fatalf("delete seat job (simulate TTL-GC): %v", err)
	}

	var sib0Latest tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: sib0.Name, Namespace: "default"}, &sib0Latest); err != nil {
		t.Fatalf("get sib0: %v", err)
	}

	// Second reconcile against the SAME attempt, after the TTL-GC.
	if _, err := r.dispatchTournamentReduce(context.Background(), &afterFirst, project, []tideprojectv1alpha3.Task{sib0Latest}); err != nil {
		t.Fatalf("dispatchTournamentReduce (2nd, post-TTL-GC): %v", err)
	}

	var jobs batchv1.JobList
	if err := c.List(context.Background(), &jobs, client.InNamespace("default")); err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	for _, j := range jobs.Items {
		if j.Name == seatJobName {
			t.Fatalf("seat job %q was RE-CREATED after TTL-GC — the whole N*K panel re-dispatched (re-billed)", seatJobName)
		}
	}
}

// TestDispatchTournamentReduce_CrashWindow_PanelLandedNotSettled_NeverReDispatches
// is the Phase 61 61-18 WR-02 RED-first regression: the panel-landed marker
// (TournamentPanelLandedUID + PersistedPanelDecisions) is durable, but a
// manager crash BEFORE the settlement patch (TidepoolWinnerSettledUID) ever
// lands leaves the reduce in a state the pre-fix CR-03 gate
// (panelLanded && alreadySettled) cannot skip on — it falls through to a
// fresh dispatchTournamentPanel, which re-Creates every seat Job the
// crash-window's own TTL-GC already reaped (a re-bill of the whole N*K
// panel). Constructed directly in the post-crash state (no first pass, no
// simulated crash mid-call) — TournamentPanelLandedUID/PersistedPanelDecisions
// set, TidepoolWinnerSettledUID empty, zero seat Jobs present — exactly the
// live incident shape. Against current source a seat Job IS re-Created.
func TestDispatchTournamentReduce_CrashWindow_PanelLandedNotSettled_NeverReDispatches(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newTournamentTestProject("tourn-crash-proj")
	targetPhase := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "target-phase-tourn-crash", Namespace: "default", UID: types.UID("target-phase-tourn-crash-uid")},
	}
	hostPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "host-plan-tourn-crash", Namespace: "default", UID: types.UID("host-plan-tourn-crash-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "target-phase-tourn-crash"},
	}
	reduce := newTournamentReduceFixture("reduce-tourn-crash", 1)
	reduce.Spec.Tidepool.Rung = "phase"
	sib0 := newTournamentCandidateFixture("reduce-tourn-crash-s0", 0)
	sib0.Spec.Rung = "phase"
	sib0.Spec.PlanRef = "host-plan-tourn-crash"

	// The post-crash state: the panel landed and its fold was durably
	// persisted, but the manager crashed before the settlement patch ever
	// ran — TidepoolWinnerSettledUID stays empty. Every seat Job is gone
	// (TTL-GC'd during the crash window).
	attemptKey := fmt.Sprintf("%s-%d", reduce.UID, reduce.Status.Attempt)
	reduce.Status.TournamentPanelLandedUID = attemptKey
	reduce.Status.PersistedPanelDecisions = []tideprojectv1alpha3.TournamentPanelDecision{
		{CandidateName: sib0.Name, Verdict: string(pkgdispatch.VerdictApproved)},
	}
	reduce.Status.PersistedPanelUsage = &tideprojectv1alpha3.TournamentPanelUsage{EstimatedCostCents: 812}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPhase, hostPlan, reduce, sib0).
		WithStatusSubresource(targetPhase, reduce, sib0, project).
		Build()

	// A fail-closed empty envReader: post-fix the panel is never re-read at
	// all (skipped straight from the persisted state), so any real read
	// attempt here would signal the fix regressed.
	r := newTournamentTestReconciler(c, s, nil)
	siblings := []tideprojectv1alpha3.Task{*sib0}

	if _, err := r.dispatchTournamentReduce(context.Background(), reduce, project, siblings); err != nil {
		t.Fatalf("dispatchTournamentReduce: %v", err)
	}

	var jobs batchv1.JobList
	if err := c.List(context.Background(), &jobs, client.InNamespace("default")); err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	for _, j := range jobs.Items {
		if strings.HasPrefix(j.Name, "tide-tourn-panel-") {
			t.Fatalf("seat job %q was Created after a crash-window reconcile — the panel-landed marker alone must short-circuit the panel, never re-bill it", j.Name)
		}
	}

	var gotProject tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Name: project.Name, Namespace: "default"}, &gotProject); err != nil {
		t.Fatalf("get project: %v", err)
	}
	if gotProject.Status.Budget.CostSpentCents != 812 {
		t.Errorf("CostSpentCents = %d, want 812 (settled from the persisted panel usage, never a zero re-collection)", gotProject.Status.Budget.CostSpentCents)
	}

	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	if gotReduce.Status.TidepoolWinnerSettledUID != attemptKey {
		t.Errorf("TidepoolWinnerSettledUID = %q, want %q — the crash window must still settle exactly once", gotReduce.Status.TidepoolWinnerSettledUID, attemptKey)
	}
}

// ============================================================
// Task 3: dispatchTournamentPanel — whole-N*K atomic admission
// ============================================================

func TestDispatchTournamentPanel_CreatesNTimesKReadOnlyVerifierJobs(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newTournamentTestProject("tourn-panel-proj")
	reduce := newTournamentReduceFixture("reduce-tourn-1", 2)
	cands := []*tideprojectv1alpha3.Task{
		newTournamentCandidateFixture("reduce-tourn-1-s0", 0),
		newTournamentCandidateFixture("reduce-tourn-1-s1", 1),
	}
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, reduce, cands[0], cands[1]).
		WithStatusSubresource(reduce).
		Build()

	r := newTournamentTestReconciler(c, s, nil)
	seats := []pkgdispatch.VerifyPanelSeat{{Vendor: "anthropic", Model: "m1"}, {Vendor: "anthropic", Model: "m2"}}
	siblings := []tideprojectv1alpha3.Task{*cands[0], *cands[1]}

	allLanded, err := r.dispatchTournamentPanel(context.Background(), reduce, project, siblings, seats)
	if err != nil {
		t.Fatalf("dispatchTournamentPanel: %v", err)
	}
	if allLanded {
		t.Error("allLanded = true immediately after first dispatch, want false (just-created Jobs are non-terminal)")
	}

	var jobs batchv1.JobList
	if err := c.List(context.Background(), &jobs, client.InNamespace("default")); err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	wantN := len(cands) * len(seats)
	if len(jobs.Items) != wantN {
		t.Fatalf("got %d jobs, want %d (N*K, O(n) — no head-to-head)", len(jobs.Items), wantN)
	}

	seenPairs := make(map[string]bool, wantN)
	for i := range jobs.Items {
		job := &jobs.Items[i]
		if job.Labels[owner.LabelFilterVerifier] != "true" {
			t.Errorf("job %s missing %s=true", job.Name, owner.LabelFilterVerifier)
		}
		seat, ok := job.Labels[owner.LabelVerifySeat]
		if !ok {
			t.Errorf("job %s missing %s label", job.Name, owner.LabelVerifySeat)
		}
		var subagent *corev1.Container
		for j := range job.Spec.Template.Spec.Containers {
			if job.Spec.Template.Spec.Containers[j].Name == "subagent" {
				subagent = &job.Spec.Template.Spec.Containers[j]
			}
		}
		if subagent == nil {
			t.Fatalf("job %s has no subagent container", job.Name)
		}
		// Enforce single-candidate-per-Job (never a head-to-head comparison
		// Job): exactly one TIDE_FILTER_CANDIDATE_UID env entry.
		var candidateUID string
		count := 0
		for _, ev := range subagent.Env {
			if ev.Name == "TIDE_FILTER_CANDIDATE_UID" {
				candidateUID = ev.Value
				count++
			}
		}
		if count != 1 || candidateUID == "" {
			t.Errorf("job %s carries %d TIDE_FILTER_CANDIDATE_UID env entries (value %q), want exactly 1 non-empty — no Job may reference two candidates",
				job.Name, count, candidateUID)
		}
		pairKey := candidateUID + "-seat" + seat
		if seenPairs[pairKey] {
			t.Errorf("duplicate candidate+seat pair %s", pairKey)
		}
		seenPairs[pairKey] = true
	}
	if len(seenPairs) != wantN {
		t.Errorf("got %d distinct candidate+seat pairs, want %d", len(seenPairs), wantN)
	}

	// Re-reconcile: idempotent, no duplicates (a partial K-loop retry must
	// not fail re-creating earlier seats, and a terminal-not-yet retry must
	// never double-dispatch).
	allLanded2, err := r.dispatchTournamentPanel(context.Background(), reduce, project, siblings, seats)
	if err != nil {
		t.Fatalf("dispatchTournamentPanel (2nd pass): %v", err)
	}
	if allLanded2 {
		t.Error("allLanded = true on 2nd pass before any Job terminated, want false")
	}
	var jobs2 batchv1.JobList
	if err := c.List(context.Background(), &jobs2, client.InNamespace("default")); err != nil {
		t.Fatalf("list jobs after 2nd pass: %v", err)
	}
	if len(jobs2.Items) != wantN {
		t.Fatalf("got %d jobs after re-reconcile, want %d (idempotent, no duplicates)", len(jobs2.Items), wantN)
	}
}

// TestDispatchTournamentPanel_TightCap_WholeShapeAtomicAdmission proves
// Pitfall 1: when the concurrency cap cannot admit the FULL remaining N*K
// shape, dispatch NOTHING — not even candidate 0's seat 0 — mirroring
// TestFilterVerifierConcurrency_CapHit_Defers' filler-job technique.
func TestDispatchTournamentPanel_TightCap_WholeShapeAtomicAdmission(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newTournamentTestProject("tourn-panel-cap-proj")
	reduce := newTournamentReduceFixture("reduce-tourn-cap", 2)
	cands := []*tideprojectv1alpha3.Task{
		newTournamentCandidateFixture("reduce-tourn-cap-s0", 0),
		newTournamentCandidateFixture("reduce-tourn-cap-s1", 1),
	}

	// N=2, K=2 -> 4 pending seats; effectiveVerifierConcurrencyCap grows the
	// ceiling to accommodate the round's OWN size (max(default, pending)), so
	// only OTHER in-flight project verifier Jobs can push it over — a handful
	// of filler Jobs (not owned by this reduce) do exactly that.
	fillerJobs := make([]client.Object, 0, defaultVerifierConcurrencyCap+3)
	for i := range defaultVerifierConcurrencyCap + 3 {
		fillerJobs = append(fillerJobs, &batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{
				Name:      fmt.Sprintf("filler-verifier-tourn-%d", i),
				Namespace: "default",
				Labels: map[string]string{
					"tideproject.k8s/role": "verifier",
					owner.LabelProject:     project.Name,
				},
			},
		})
	}

	objs := make([]client.Object, 0, 4+len(fillerJobs))
	objs = append(objs, project, reduce, cands[0], cands[1])
	objs = append(objs, fillerJobs...)
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(objs...).WithStatusSubresource(reduce).Build()

	r := newTournamentTestReconciler(c, s, nil)
	seats := []pkgdispatch.VerifyPanelSeat{{Vendor: "anthropic"}, {Vendor: "anthropic"}}
	siblings := []tideprojectv1alpha3.Task{*cands[0], *cands[1]}

	allLanded, err := r.dispatchTournamentPanel(context.Background(), reduce, project, siblings, seats)
	if err != nil {
		t.Fatalf("dispatchTournamentPanel: %v", err)
	}
	if allLanded {
		t.Error("allLanded = true under a tight cap, want false (deferred)")
	}

	var jobs batchv1.JobList
	if err := c.List(context.Background(), &jobs, client.InNamespace("default")); err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	if len(jobs.Items) != len(fillerJobs) {
		t.Fatalf("got %d jobs, want exactly %d (the fillers only — zero partial panel dispatch, not even candidate 0 seat 0)",
			len(jobs.Items), len(fillerJobs))
	}
}

// TestTournamentPanelSeatJobName_FitsK8sLabelValueLimit is a RED-first
// regression for a live kind-lap defect (61-07): K8s auto-derives a
// "job-name" pod-template label from a Job's own .metadata.name (job
// admission), and label VALUES are capped at 63 characters
// (validation.IsValidLabelValue). VerifierJobName(filterVerifierJobLevel,
// candidateUID, 1) + "-seat<N>" — Phase 59's own filter-verifier naming,
// reused verbatim for the tournament panel's first cut — is "tide-verifier-
// filter-" (21) + a 36-char UUID + "-1-seatN" (8) = 65 chars, one over the
// cap for EVERY seat index; a live kind run hit this immediately
// (dispatchOneTournamentPanelSeat: create tournament panel seat job ...:
// spec.template.labels: Invalid value ...: must be no more than 63
// characters). tournamentPanelSeatJobName is the fix — proven here against
// both a real (36-char) UUID and a double-digit seat index, so a future K
// bump past 9 can't silently regress this.
func TestTournamentPanelSeatJobName_FitsK8sLabelValueLimit(t *testing.T) {
	realUUID := "9082de81-abf3-466b-9fa5-3a7c0b213257" // a real UID observed in the failing kind run
	for _, seatIdx := range []int{0, 1, 2, 9, 10, 99} {
		name := tournamentPanelSeatJobName(realUUID, seatIdx)
		if errs := validation.IsValidLabelValue(name); len(errs) != 0 {
			t.Errorf("tournamentPanelSeatJobName(%q, %d) = %q is not a valid K8s label value: %v", realUUID, seatIdx, name, errs)
		}
		if len(name) > 63 {
			t.Errorf("tournamentPanelSeatJobName(%q, %d) = %q is %d chars, want <= 63", realUUID, seatIdx, name, len(name))
		}
	}
}

// ============================================================
// WR-02 (61-15 Task 2): resolveTournamentPanelSeats' degenerate branch
// (Panel nil or K<=1) must resolve a real vendor/model via the SAME
// fallback the K>1 branch uses — never an empty-vendor seat that skips
// dispatchTournamentPanel's per-seat vendor gate (distinctSeatVendors
// silently drops an empty-string vendor, so an empty seat's vendor is
// never gated at all).
// ============================================================

// TestResolveTournamentPanelSeats_DegenerateBranch_ResolvesRealVendorModel
// is the WR-02 RED-first regression (61-15, 61-VERIFICATION.md gap 7):
// against pre-fix source the degenerate branch (Panel==nil or K<=1) returns
// the bare zero-value VerifyPanelSeat{} — empty Vendor/Model — so this
// FAILS. After the fix the single seat carries the SAME
// resolveVerifierVendor/resolveVerifierModel fallback the K>1 branch
// already applies per-seat.
func TestResolveTournamentPanelSeats_DegenerateBranch_ResolvesRealVendorModel(t *testing.T) {
	project := newTournamentTestProject("tourn-degenerate-proj")
	r := &TaskReconciler{
		Deps: TaskReconcilerDeps{
			VerifyDefaults: VerifyDefaults{Model: "claude-sonnet-4-6"},
		},
	}

	wantVendor := resolveVerifierVendor(project, "plan", r.Deps.VerifyDefaults, r.Deps.HelmProviderDefaults)
	wantModel := resolveVerifierModel(project, "plan", r.Deps.VerifyDefaults, r.Deps.HelmProviderDefaults)
	if wantVendor == "" || wantModel == "" {
		t.Fatalf("test fixture invalid: fallback resolution itself returned empty (vendor=%q model=%q)", wantVendor, wantModel)
	}

	t.Run("no panel configured (nil)", func(t *testing.T) {
		seats := r.resolveTournamentPanelSeats(project, "plan")
		if len(seats) != 1 {
			t.Fatalf("got %d seats, want 1 (the degenerate single-verifier case)", len(seats))
		}
		if seats[0].Vendor != wantVendor {
			t.Errorf("seat.Vendor = %q, want %q (same fallback the K>1 branch uses)", seats[0].Vendor, wantVendor)
		}
		if seats[0].Model != wantModel {
			t.Errorf("seat.Model = %q, want %q (same fallback the K>1 branch uses)", seats[0].Model, wantModel)
		}
	})

	t.Run("configured but K<=1", func(t *testing.T) {
		r.Deps.TournamentDefaults = map[string]pkgdispatch.TournamentLevelDefault{
			"plan": {Enabled: true, Panel: &pkgdispatch.VerifyPanel{K: 1}},
		}
		seats := r.resolveTournamentPanelSeats(project, "plan")
		if len(seats) != 1 {
			t.Fatalf("got %d seats, want 1", len(seats))
		}
		if seats[0].Vendor != wantVendor {
			t.Errorf("seat.Vendor = %q, want %q (same fallback the K>1 branch uses)", seats[0].Vendor, wantVendor)
		}
	})
}

// TestResolveTournamentPanelSeats_DegenerateBranch_VendorGateRunsOnRealVendor
// proves the WR-02 fix's actual consequence: dispatchTournamentPanel's
// per-seat vendor gate (distinctSeatVendors) now sees the degenerate seat's
// real (non-empty) vendor — an unsupported/unconfigured vendor still parks
// (fail-closed); it is never silently skipped the way an empty-string
// vendor was before this fix.
func TestResolveTournamentPanelSeats_DegenerateBranch_VendorGateRunsOnRealVendor(t *testing.T) {
	project := newTournamentTestProject("tourn-degenerate-gate-proj")
	r := &TaskReconciler{Deps: TaskReconcilerDeps{}}

	seats := r.resolveTournamentPanelSeats(project, "plan")
	if len(seats) != 1 {
		t.Fatalf("got %d seats, want 1", len(seats))
	}
	got := distinctSeatVendors(seats)
	if len(got) != 1 || got[0] == "" {
		t.Fatalf("distinctSeatVendors(degenerate seat) = %v, want exactly one non-empty vendor (the vendor gate must see it, not skip it)", got)
	}
}

func TestTournamentCompletionUsesPinnedCohort(t *testing.T) {
	ctx := context.Background()
	p := newTournamentTestProject("pinned-project")
	reduce := newTournamentReduceFixture("pinned-reduce", 1)
	candidate := newTournamentCandidateFixture("pinned-candidate", 0)
	candidate.Labels[owner.LabelTidepoolGroup] = reduce.Name
	seats := []pkgdispatch.VerifyPanelSeat{{Vendor: "anthropic", Model: "fixture", Lens: "one"}, {Vendor: "anthropic", Model: "fixture", Lens: "two"}, {Vendor: "anthropic", Model: "fixture", Lens: "three"}}
	raw, err := json.Marshal(map[string]any{"sourceUID": string(reduce.UID), "projectUID": string(p.UID), "attempt": reduce.Status.Attempt, "rung": "", "seats": seats, "reduce": pkgdispatch.VerifyPanelReduce{Strategy: "dominance", MinSuccess: 3}, "candidates": []map[string]string{{"name": candidate.Name, "uid": string(candidate.UID), "phase": candidate.Status.Phase}}})
	if err != nil {
		t.Fatal(err)
	}
	reduce.Annotations = map[string]string{"tideproject.k8s/tournament-cohort": string(raw)}
	objects := make([]client.Object, 0, 9)
	objects = append(objects, p, reduce, candidate)
	for i := range 3 {
		name := tournamentPanelSeatJobName(string(candidate.UID), i)
		job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: reduce.Namespace, UID: types.UID(fmt.Sprintf("seat-job-%d", i)), OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(reduce, tideprojectv1alpha3.GroupVersion.WithKind("Task"))}, Labels: map[string]string{"tideproject.k8s/task-uid": string(candidate.UID), "tideproject.k8s/project-uid": string(p.UID), "tideproject.k8s/role": "verifier", "tideproject.k8s/attempt": "1", "tideproject.k8s/estimated-cost": "25", owner.LabelFilterVerifier: "true", owner.LabelVerifySeat: strconv.Itoa(i)}}, Status: batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}}}
		pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name + "-pod", Namespace: reduce.Namespace, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(job, batchv1.SchemeGroupVersion.WithKind("Job"))}}, Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: podjob.ContainerNameSubagent, State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Message: `{"exitCode":0,"gateDecision":"BLOCKED","usage":{"estimatedCostCents":7}}`}}}}}}
		objects = append(objects, job, pod)
	}
	scheme := fakeSchemeWithAll(t)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).WithStatusSubresource(p, reduce, candidate).Build()
	r := newTournamentTestReconciler(c, scheme, &podjob.PodStatusEnvelopeReader{Client: c})
	r.Deps.CompletionReader = c
	r.Deps.HelmProviderDefaults = ProviderDefaults{Models: map[string]string{"": "fixture"}}
	_, err = r.dispatchTournamentReduce(ctx, reduce, p, []tideprojectv1alpha3.Task{*candidate})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
		t.Fatal(err)
	}
	if p.Status.Budget.CostSpentCents != 21 {
		t.Fatalf("changed defaults discarded original seats: spent=%d want 21", p.Status.Budget.CostSpentCents)
	}
}

func TestTournamentCohortCheckpoint(t *testing.T) {
	for _, fault := range []string{"none", "write_failed", "response_lost", "read_failed", "source_replaced", "attempt_changed", "legacy_jobs", "invalid_pin", "oversized_pin", "candidate_replaced", "candidate_phase_changed", "wrong_project", "membership_changed"} {
		t.Run(fault, func(t *testing.T) {
			ctx := context.Background()
			p := newTournamentTestProject("checkpoint-project")
			reduce := newTournamentReduceFixture("checkpoint-reduce", 2)
			a, b := newTournamentCandidateFixture("candidate-a", 0), newTournamentCandidateFixture("candidate-b", 1)
			a.Labels[owner.LabelTidepoolGroup], b.Labels[owner.LabelTidepoolGroup] = reduce.Name, reduce.Name
			b.Status.Phase = tideprojectv1alpha3.LevelPhaseFailed
			candidates := []tideprojectv1alpha3.Task{*b, *a} // API/list order is not identity.
			scheme := fakeSchemeWithAll(t)
			base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(p, reduce, a, b).WithStatusSubresource(reduce, a, b, p).Build()
			if fault == "source_replaced" || fault == "attempt_changed" {
				changed := reduce.DeepCopy()
				if fault == "source_replaced" {
					changed.UID = "replacement"
					if err := base.Update(ctx, changed); err != nil {
						t.Fatal(err)
					}
				} else {
					changed.Status.Attempt++
					if err := base.Status().Update(ctx, changed); err != nil {
						t.Fatal(err)
					}
				}
			}
			if fault == "legacy_jobs" {
				job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "legacy", Namespace: reduce.Namespace, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(reduce, tideprojectv1alpha3.GroupVersion.WithKind("Task"))}, Labels: map[string]string{"tideproject.k8s/role": "verifier"}}}
				if err := base.Create(ctx, job); err != nil {
					t.Fatal(err)
				}
			}
			if fault == "invalid_pin" || fault == "oversized_pin" {
				raw := "broken"
				if fault == "oversized_pin" {
					encoded, err := json.Marshal(tournamentCohort{
						SourceUID: string(reduce.UID), ProjectUID: string(p.UID), Attempt: reduce.Status.Attempt,
						Seats:      []pkgdispatch.VerifyPanelSeat{{Lens: strings.Repeat("x", maxTournamentCohortBytes)}},
						Reduce:     pkgdispatch.VerifyPanelReduce{Strategy: "dominance", MinSuccess: 1},
						Candidates: []tournamentCandidateIdentity{{Name: a.Name, UID: string(a.UID), Phase: a.Status.Phase}, {Name: b.Name, UID: string(b.UID), Phase: b.Status.Phase}},
					})
					if err != nil {
						t.Fatal(err)
					}
					raw = string(encoded)
				}
				reduce.Annotations = map[string]string{tournamentCohortAnnotation: raw}
				if err := base.Update(ctx, reduce); err != nil {
					t.Fatal(err)
				}
			}
			injected := false
			c := interceptor.NewClient(base, interceptor.Funcs{
				Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
					if fault == "read_failed" && !injected {
						injected = true
						return errors.New("fixture read unavailable")
					}
					return cl.Get(ctx, key, obj, opts...)
				},
				Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
					if !injected && (fault == "write_failed" || fault == "response_lost") {
						injected = true
						if fault == "response_lost" {
							if err := cl.Patch(ctx, obj, patch, opts...); err != nil {
								return err
							}
						}
						return errors.New("fixture checkpoint response unavailable")
					}
					return cl.Patch(ctx, obj, patch, opts...)
				},
			})
			r := newTournamentTestReconciler(c, scheme, &podjob.PodStatusEnvelopeReader{Client: c})
			r.Deps.CompletionReader = c
			r.Deps.TournamentDefaults = map[string]pkgdispatch.TournamentLevelDefault{"": {Panel: &pkgdispatch.VerifyPanel{K: 3, Seats: []pkgdispatch.VerifyPanelSeat{{Lens: "one"}, {Lens: "two"}, {Lens: "three"}}, Reduce: pkgdispatch.VerifyPanelReduce{Strategy: "quorum", MinSuccess: 2}}}}
			saved, current, err := r.pinTournamentCohort(ctx, reduce, p, candidates)
			switch fault {
			case "source_replaced", "attempt_changed", "legacy_jobs", "invalid_pin", "oversized_pin":
				if err == nil {
					t.Fatalf("invalid cohort accepted: %+v", saved)
				}
				return
			case "write_failed", "response_lost", "read_failed":
				if err == nil {
					t.Fatal("failed checkpoint authorized dispatch")
				}
				if fault == "response_lost" {
					r.Deps.TournamentDefaults = nil
				}
				saved, current, err = r.pinTournamentCohort(ctx, reduce, p, candidates)
			}
			if err != nil || len(saved.Seats) != 3 || saved.Reduce.Strategy != "quorum" || saved.Reduce.MinSuccess != 2 || len(current) != 2 {
				t.Fatalf("checkpoint failed: %+v %v", saved, err)
			}
			r.Deps.TournamentDefaults = nil
			candidates[0], candidates[1] = candidates[1], candidates[0]
			switch fault {
			case "candidate_replaced":
				b.UID = "replacement"
				if err := base.Update(ctx, b); err != nil {
					t.Fatal(err)
				}
			case "candidate_phase_changed":
				b.Status.Phase = tideprojectv1alpha3.LevelPhaseSucceeded
				if err := base.Status().Update(ctx, b); err != nil {
					t.Fatal(err)
				}
			case "wrong_project":
				p.UID = "other-project"
			case "membership_changed":
				candidates = candidates[:1]
			}
			again, _, err := r.pinTournamentCohort(ctx, reduce, p, candidates)
			if fault == "candidate_replaced" || fault == "candidate_phase_changed" || fault == "wrong_project" || fault == "membership_changed" {
				if err == nil {
					t.Fatal("original electorate changed")
				}
				return
			}
			if err != nil || !reflect.DeepEqual(saved, again) {
				t.Fatalf("configuration changed after checkpoint: %+v %v", again, err)
			}
		})
	}
}

func TestReduceVerifierDispatchPreservesEgressProxy(t *testing.T) {
	for _, strategy := range []string{"filter", "tournament"} {
		for _, endpoint := range []string{"", "http://egress.default.svc:3128"} {
			t.Run(strategy+"/"+endpoint, func(t *testing.T) {
				s := fakeSchemeWithAll(t)
				project := newTournamentTestProject("proxy-project")
				project.Spec.ProviderSecretRef = "provider-key"
				reduce := newTournamentReduceFixture("proxy-reduce", 2)
				reduce.Spec.Tidepool.Reduce.Strategy = strategy
				candidate := newTournamentCandidateFixture("proxy-candidate", 0)
				secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "provider-key", Namespace: "default", UID: "provider-key-uid"}}
				c := fake.NewClientBuilder().WithScheme(s).WithObjects(project, reduce, candidate, secret).WithStatusSubresource(reduce).Build()
				r := newTournamentTestReconciler(c, s, nil)
				r.Deps.EgressProxyEndpoint = endpoint
				var err error
				if strategy == "filter" {
					err = r.dispatchOneFilterVerifier(context.Background(), reduce, project, candidate, podjob.VerifierJobName(filterVerifierJobLevel, string(candidate.UID), 1))
				} else {
					err = r.dispatchOneTournamentPanelSeat(context.Background(), reduce, project, candidate, pkgdispatch.VerifyPanelSeat{Vendor: "anthropic", Model: "fixture"}, 0, tournamentPanelSeatJobName(string(candidate.UID), 0))
				}
				if err != nil {
					t.Fatal(err)
				}
				var jobs batchv1.JobList
				if err := c.List(context.Background(), &jobs); err != nil {
					t.Fatal(err)
				}
				if len(jobs.Items) != 1 {
					t.Fatalf("got %d Jobs, want one", len(jobs.Items))
				}
				pod := jobs.Items[0].Spec.Template.Spec
				containers := append(append([]corev1.Container{}, pod.InitContainers...), pod.Containers...)
				found := 0
				for _, container := range containers {
					if container.Name != "tide-credproxy" && container.Name != "subagent" {
						continue
					}
					found++
					env := map[string]string{}
					for _, variable := range container.Env {
						env[variable.Name] = variable.Value
					}
					for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
						if env[key] != endpoint {
							t.Errorf("%s %s = %q, want %q", container.Name, key, env[key], endpoint)
						}
					}
					if endpoint != "" && (!strings.Contains(env["NO_PROXY"], "127.0.0.1") || env["NO_PROXY"] != env["no_proxy"]) {
						t.Errorf("%s lost loopback proxy exemption", container.Name)
					}
				}
				if found != 2 {
					t.Fatalf("checked %d containers, want runtime and credential proxy", found)
				}
			})
		}
	}
}
