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

// tidepool_filter_test.go — Phase 59 Plan 05 (FAN-04 D-05/D-06) coverage:
//
//	Task 1: pickFilterWinner — pure, deterministic severity-weighted
//	selection (no client, no I/O).
//	Task 2: dispatchTidepoolReduce's "filter" case — N per-candidate K=1
//	ReadOnly filter-verifier Jobs, concurrency-capped, zero judge Jobs.
//	Task 3: handleTidepoolFilterCompletion — fold N landed verdicts into one
//	stamped winner (or a distinguishable zero-clear), settling exactly once.
package controller

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/owner"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// ============================================================
// Task 1: pickFilterWinner (pure function, no client)
// ============================================================

// filterSibling builds a minimal Succeeded/Failed sibling Task carrying
// LabelTidepoolIndex — the D-06 tiebreak key pickFilterWinner reads.
func filterSibling(name string, index int, phase string) tideprojectv1alpha3.Task {
	return tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:   name,
			Labels: map[string]string{owner.LabelTidepoolIndex: strconv.Itoa(index)},
		},
		Status: tideprojectv1alpha3.TaskStatus{Phase: phase},
	}
}

func blockerFindings(n int) []pkgdispatch.Finding {
	findings := make([]pkgdispatch.Finding, n)
	for i := range findings {
		findings[i] = pkgdispatch.Finding{Severity: gateCommandFindingSeverity}
	}
	return findings
}

func otherFindings(n int) []pkgdispatch.Finding {
	findings := make([]pkgdispatch.Finding, n)
	for i := range findings {
		findings[i] = pkgdispatch.Finding{Severity: "advisory"}
	}
	return findings
}

func TestPickFilterWinner_SingleFloorClearer_Wins(t *testing.T) {
	s0 := filterSibling("s0", 0, tideprojectv1alpha3.LevelPhaseSucceeded)
	decisions := map[string]pkgdispatch.GateDecision{
		"s0": {Verdict: pkgdispatch.VerdictApproved},
	}
	got := pickFilterWinner([]tideprojectv1alpha3.Task{s0}, decisions)
	if got == nil || got.Name != "s0" {
		t.Fatalf("pickFilterWinner: got %+v, want s0", got)
	}
}

func TestPickFilterWinner_TwoClearers_FewerBlockersWins(t *testing.T) {
	s0 := filterSibling("s0", 0, tideprojectv1alpha3.LevelPhaseSucceeded)
	s1 := filterSibling("s1", 1, tideprojectv1alpha3.LevelPhaseSucceeded)
	decisions := map[string]pkgdispatch.GateDecision{
		"s0": {Verdict: pkgdispatch.VerdictRepairable, Findings: blockerFindings(2)},
		"s1": {Verdict: pkgdispatch.VerdictRepairable, Findings: otherFindings(1)},
	}
	got := pickFilterWinner([]tideprojectv1alpha3.Task{s0, s1}, decisions)
	if got == nil || got.Name != "s1" {
		t.Fatalf("pickFilterWinner: got %+v, want s1 (1 other-finding beats 2 blockers)", got)
	}
}

// TestPickFilterWinner_TieBreak_LowerIndexWins_NotName proves the D-06
// tiebreak reads LabelTidepoolIndex, NOT sibling.Name (Pitfall 3): the
// lower-index sibling's NAME sorts LEXICOGRAPHICALLY AFTER the higher-index
// sibling's name, so a name-based tiebreak (pickQuorumWinner's own,
// deliberately wrong precedent for this strategy) would pick the WRONG one.
func TestPickFilterWinner_TieBreak_LowerIndexWins_NotName(t *testing.T) {
	sLowIndexHighName := filterSibling("z-candidate", 1, tideprojectv1alpha3.LevelPhaseSucceeded)
	sHighIndexLowName := filterSibling("a-candidate", 2, tideprojectv1alpha3.LevelPhaseSucceeded)
	decisions := map[string]pkgdispatch.GateDecision{
		"z-candidate": {Verdict: pkgdispatch.VerdictApproved},
		"a-candidate": {Verdict: pkgdispatch.VerdictApproved},
	}
	got := pickFilterWinner([]tideprojectv1alpha3.Task{sHighIndexLowName, sLowIndexHighName}, decisions)
	if got == nil || got.Name != "z-candidate" {
		t.Fatalf("pickFilterWinner: got %+v, want z-candidate (index 1, proves index tiebreak not name)", got)
	}
}

// TestPickFilterWinner_EqualScoreTie_S1BeatsS2 mirrors the plan's own AC
// literally: equal score between index-2 "s2" and index-1 "s1" picks s1.
func TestPickFilterWinner_EqualScoreTie_S1BeatsS2(t *testing.T) {
	s2 := filterSibling("s2", 2, tideprojectv1alpha3.LevelPhaseSucceeded)
	s1 := filterSibling("s1", 1, tideprojectv1alpha3.LevelPhaseSucceeded)
	decisions := map[string]pkgdispatch.GateDecision{
		"s2": {Verdict: pkgdispatch.VerdictApproved},
		"s1": {Verdict: pkgdispatch.VerdictApproved},
	}
	got := pickFilterWinner([]tideprojectv1alpha3.Task{s2, s1}, decisions)
	if got == nil || got.Name != "s1" {
		t.Fatalf("pickFilterWinner: got %+v, want s1 (lower index)", got)
	}
}

func TestPickFilterWinner_BlockedCandidate_ExcludedEvenWithFewerFindings(t *testing.T) {
	s0 := filterSibling("s0", 0, tideprojectv1alpha3.LevelPhaseSucceeded)
	s1 := filterSibling("s1", 1, tideprojectv1alpha3.LevelPhaseSucceeded)
	decisions := map[string]pkgdispatch.GateDecision{
		"s0": {Verdict: pkgdispatch.VerdictBlocked}, // zero findings, but BLOCKED never floor-clears
		"s1": {Verdict: pkgdispatch.VerdictRepairable, Findings: otherFindings(5)},
	}
	got := pickFilterWinner([]tideprojectv1alpha3.Task{s0, s1}, decisions)
	if got == nil || got.Name != "s1" {
		t.Fatalf("pickFilterWinner: got %+v, want s1 (BLOCKED s0 excluded despite fewer findings)", got)
	}
}

func TestPickFilterWinner_ZeroClearers_ReturnsNil(t *testing.T) {
	s0 := filterSibling("s0", 0, tideprojectv1alpha3.LevelPhaseSucceeded)
	s1 := filterSibling("s1", 1, tideprojectv1alpha3.LevelPhaseFailed)
	decisions := map[string]pkgdispatch.GateDecision{
		"s0": {Verdict: pkgdispatch.VerdictBlocked},
		// s1 never verified (Failed) — no decision entry at all.
	}
	if got := pickFilterWinner([]tideprojectv1alpha3.Task{s0, s1}, decisions); got != nil {
		t.Errorf("pickFilterWinner: got %+v, want nil (zero floor-clearers)", got)
	}
}

// ============================================================
// Task 2: dispatchTidepoolReduce's "filter" case (fake client)
// ============================================================

func newFilterReduceFixture(name string, n int32) *tideprojectv1alpha3.Task {
	return &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", UID: types.UID(name + "-uid")},
		Spec: tideprojectv1alpha3.TaskSpec{
			Tidepool: &tideprojectv1alpha3.TidepoolSpec{
				N:      n,
				Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: reduceStrategyFilter, MinSuccess: 1},
			},
		},
	}
}

func newFilterCandidateFixture(name string, index int) *tideprojectv1alpha3.Task {
	return &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			UID:       types.UID(name + "-uid"),
			Labels:    map[string]string{owner.LabelTidepoolIndex: strconv.Itoa(index)},
		},
		Spec:   tideprojectv1alpha3.TaskSpec{},
		Status: tideprojectv1alpha3.TaskStatus{Phase: tideprojectv1alpha3.LevelPhaseSucceeded},
	}
}

func newFilterTestProject(name string) *tideprojectv1alpha3.Project {
	return &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", UID: types.UID(name + "-uid")},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
		},
	}
}

func newFilterTestReconciler(c client.Client, scheme *runtime.Scheme) *TaskReconciler {
	return &TaskReconciler{
		Client: c,
		Scheme: scheme,
		Deps: TaskReconcilerDeps{
			VerifierImage:  "tide-langgraph-verifier:test",
			CredproxyImage: testCredproxyImage,
			SigningKey:     testSigningKey,
			EnvReader:      newMapEnvReader(),
			Reservations:   budget.NewReservationStore(),
		},
	}
}

// markJobComplete patches job's Status.Conditions with a terminal
// JobComplete=True condition — a fake-client stand-in for a Job the
// (non-existent, in a unit test) kubelet/job-controller would otherwise
// mark terminal on its own.
func markJobComplete(t *testing.T, c client.Client, name string) {
	t.Helper()
	var job batchv1.Job
	if err := c.Get(context.Background(), types.NamespacedName{Name: name, Namespace: "default"}, &job); err != nil {
		t.Fatalf("get job %s: %v", name, err)
	}
	job.Status.Conditions = append(job.Status.Conditions, batchv1.JobCondition{
		Type:   batchv1.JobComplete,
		Status: corev1.ConditionTrue,
	})
	if err := c.Status().Update(context.Background(), &job); err != nil {
		t.Fatalf("mark job %s complete: %v", name, err)
	}
}

// TestDispatchTidepoolReduce_Filter_CreatesThreeReadOnlyVerifierJobs proves
// N=3 succeeded siblings each get their OWN K=1 ReadOnly filter-verifier Job
// (FilterCandidateUID set to their own UID) and ZERO judge Jobs are ever
// dispatched. defaultVerifierConcurrencyCap=2 means only 2 of 3 dispatch in
// the first reconcile pass (D-16, proven by TestFilterVerifierConcurrency_
// CapHit_Defers below) — this test drives a second pass, after the first
// wave's Jobs land terminal, to observe all 3 real filter-verifier Jobs.
func TestDispatchTidepoolReduce_Filter_CreatesThreeReadOnlyVerifierJobs(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newFilterTestProject("filter-proj-1")
	reduce := newFilterReduceFixture("reduce-filter-1", 3)
	cands := []*tideprojectv1alpha3.Task{
		newFilterCandidateFixture("reduce-filter-1-s0", 0),
		newFilterCandidateFixture("reduce-filter-1-s1", 1),
		newFilterCandidateFixture("reduce-filter-1-s2", 2),
	}
	objs := []client.Object{project, reduce}
	for _, c := range cands {
		objs = append(objs, c)
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(objs...).WithStatusSubresource(reduce).Build()

	r := newFilterTestReconciler(c, s)
	siblings := []tideprojectv1alpha3.Task{*cands[0], *cands[1], *cands[2]}

	if _, err := r.dispatchTidepoolReduce(context.Background(), reduce, project, siblings); err != nil {
		t.Fatalf("dispatchTidepoolReduce (1st pass): %v", err)
	}
	var firstWave batchv1.JobList
	if err := c.List(context.Background(), &firstWave, client.InNamespace("default")); err != nil {
		t.Fatalf("list jobs after 1st pass: %v", err)
	}
	if len(firstWave.Items) != defaultVerifierConcurrencyCap {
		t.Fatalf("got %d jobs after 1st pass, want exactly %d (D-16 concurrency cap)", len(firstWave.Items), defaultVerifierConcurrencyCap)
	}
	for i := range firstWave.Items {
		markJobComplete(t, c, firstWave.Items[i].Name)
	}

	if _, err := r.dispatchTidepoolReduce(context.Background(), reduce, project, siblings); err != nil {
		t.Fatalf("dispatchTidepoolReduce (2nd pass): %v", err)
	}

	var jobs batchv1.JobList
	if err := c.List(context.Background(), &jobs, client.InNamespace("default")); err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	if len(jobs.Items) != 3 {
		t.Fatalf("got %d jobs, want 3 (one K=1 filter-verifier per succeeded sibling)", len(jobs.Items))
	}

	seenCandidateUIDs := make(map[string]bool, 3)
	for i := range jobs.Items {
		job := &jobs.Items[i]
		if job.Labels["tideproject.k8s/role"] != "verifier" {
			t.Errorf("job %s role label = %q, want verifier (zero judge jobs)", job.Name, job.Labels["tideproject.k8s/role"])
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
		var candidateUID string
		for _, ev := range subagent.Env {
			if ev.Name == "TIDE_FILTER_CANDIDATE_UID" {
				candidateUID = ev.Value
			}
		}
		if candidateUID == "" {
			t.Errorf("job %s: TIDE_FILTER_CANDIDATE_UID env var missing/empty", job.Name)
		}
		seenCandidateUIDs[candidateUID] = true

		var workspaceMount *corev1.VolumeMount
		for k := range subagent.VolumeMounts {
			if subagent.VolumeMounts[k].Name == "project-workspace" && subagent.VolumeMounts[k].MountPath == "/workspace" {
				workspaceMount = &subagent.VolumeMounts[k]
			}
		}
		if workspaceMount == nil || !workspaceMount.ReadOnly {
			t.Errorf("job %s: /workspace mount not ReadOnly (got %+v)", job.Name, workspaceMount)
		}
	}
	for _, c := range cands {
		if !seenCandidateUIDs[string(c.UID)] {
			t.Errorf("no filter-verifier job carried FilterCandidateUID=%s", c.UID)
		}
	}
}

// TestFilterVerifierConcurrency_CapHit_Defers proves a filter-verifier
// dispatch that would exceed defaultVerifierConcurrencyCap holds (requeues)
// instead of over-dispatching — mirrors TestLevelVerifyMaybeRun_CapHit_Requeues'
// filler-job fixture shape.
func TestFilterVerifierConcurrency_CapHit_Defers(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newFilterTestProject("filter-proj-cap")
	reduce := newFilterReduceFixture("reduce-filter-cap", 3)
	cands := []*tideprojectv1alpha3.Task{
		newFilterCandidateFixture("reduce-filter-cap-s0", 0),
		newFilterCandidateFixture("reduce-filter-cap-s1", 1),
		newFilterCandidateFixture("reduce-filter-cap-s2", 2),
	}

	fillerJobs := make([]client.Object, 0, defaultVerifierConcurrencyCap)
	for i := range defaultVerifierConcurrencyCap {
		fillerJobs = append(fillerJobs, &batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{
				Name:      fmt.Sprintf("filler-verifier-%d", i),
				Namespace: "default",
				Labels: map[string]string{
					"tideproject.k8s/role": "verifier",
					owner.LabelProject:     project.Name,
				},
			},
			// Non-terminal: no JobComplete/JobFailed condition — still in flight.
		})
	}

	objs := []client.Object{project, reduce}
	for _, c := range cands {
		objs = append(objs, c)
	}
	objs = append(objs, fillerJobs...)
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(objs...).WithStatusSubresource(reduce).Build()

	r := newFilterTestReconciler(c, s)
	siblings := []tideprojectv1alpha3.Task{*cands[0], *cands[1], *cands[2]}

	res, err := r.dispatchTidepoolReduce(context.Background(), reduce, project, siblings)
	if err != nil {
		t.Fatalf("dispatchTidepoolReduce: %v", err)
	}
	if !res.shouldHalt {
		t.Error("dispatchTidepoolReduce: shouldHalt = false, want true (cap-hit park)")
	}

	var jobs batchv1.JobList
	if err := c.List(context.Background(), &jobs, client.InNamespace("default")); err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	if len(jobs.Items) != defaultVerifierConcurrencyCap {
		t.Fatalf("got %d jobs, want exactly %d (the fillers only — no candidate dispatched past the cap)", len(jobs.Items), defaultVerifierConcurrencyCap)
	}
}

// ============================================================
// Task 3: handleTidepoolFilterCompletion (fake client + mapEnvReader)
// ============================================================

func newFilterCompletionReconciler(c client.Client, envReader *mapEnvReader) *TaskReconciler {
	return &TaskReconciler{
		Client: c,
		Deps: TaskReconcilerDeps{
			EnvReader:    envReader,
			Reservations: budget.NewReservationStore(),
		},
	}
}

func TestHandleTidepoolFilterCompletion_TwoClearers_LowerScoreWins_CarriesOnlyWinner(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newFilterTestProject("filter-complete-proj")
	reduce := newFilterReduceFixture("reduce-filter-complete", 3)
	sib0 := newFilterCandidateFixture("reduce-filter-complete-s0", 0) // more blockers — loses
	sib1 := newFilterCandidateFixture("reduce-filter-complete-s1", 1) // fewer findings — wins
	sib2 := newFilterCandidateFixture("reduce-filter-complete-s2", 2)
	sib2.Status.Phase = tideprojectv1alpha3.LevelPhaseFailed // never verified

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, reduce, sib0, sib1, sib2).
		WithStatusSubresource(reduce, sib0, sib1, sib2).
		Build()

	envReader := newMapEnvReader()
	envReader.SetOut(string(sib0.UID), pkgdispatch.EnvelopeOut{
		Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictRepairable, Findings: blockerFindings(2)},
	})
	envReader.SetOut(string(sib1.UID), pkgdispatch.EnvelopeOut{
		Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictRepairable, Findings: otherFindings(1)},
	})

	r := newFilterCompletionReconciler(c, envReader)
	siblings := []tideprojectv1alpha3.Task{*sib0, *sib1, *sib2}

	gate, err := r.handleTidepoolFilterCompletion(context.Background(), reduce, project, siblings)
	if err != nil {
		t.Fatalf("handleTidepoolFilterCompletion: %v", err)
	}
	if !gate.shouldHalt {
		t.Error("handleTidepoolFilterCompletion: shouldHalt = false, want true")
	}

	var gotWinner tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: sib1.Name, Namespace: "default"}, &gotWinner); err != nil {
		t.Fatalf("get s1: %v", err)
	}
	if gotWinner.Labels[owner.LabelTidepoolWinner] != "true" {
		t.Errorf("expected LabelTidepoolWinner=true on s1 (fewer findings); got labels %v", gotWinner.Labels)
	}

	var gotLoser tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: sib0.Name, Namespace: "default"}, &gotLoser); err != nil {
		t.Fatalf("get s0: %v", err)
	}
	if gotLoser.Labels[owner.LabelTidepoolWinner] == "true" {
		t.Errorf("expected s0 (more blockers) to carry no winner label; got labels %v", gotLoser.Labels)
	}

	// s1 (winner) carries Rung=="" (D-A4 executor path) — ensureRungWinnerCarried
	// returns carryViaBranch immediately, so the reduce reaches Succeeded
	// directly through finalizeTidepoolQuorumSucceeded ONLY when
	// ensureRungWinnerCarried was genuinely invoked for the winner.
	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	if gotReduce.Status.Phase != tideprojectv1alpha3.LevelPhaseSucceeded {
		t.Errorf("reduce phase = %q, want Succeeded (ensureRungWinnerCarried invoked for the winner only)", gotReduce.Status.Phase)
	}
}

func TestHandleTidepoolFilterCompletion_UnparseableVerdict_ClassifiesBlocked_NeverWins(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newFilterTestProject("filter-unparseable-proj")
	reduce := newFilterReduceFixture("reduce-filter-unparseable", 1)
	sib0 := newFilterCandidateFixture("reduce-filter-unparseable-s0", 0)

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, reduce, sib0).
		WithStatusSubresource(reduce, sib0).
		Build()

	envReader := newMapEnvReader()
	// An unrecognized verdict string — ClassifyVerdict's fail-closed default
	// (never one of APPROVED/REPAIRABLE/BLOCKED) must collapse to BLOCKED.
	envReader.SetOut(string(sib0.UID), pkgdispatch.EnvelopeOut{
		Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.Verdict("not-a-real-verdict")},
	})

	r := newFilterCompletionReconciler(c, envReader)
	siblings := []tideprojectv1alpha3.Task{*sib0}

	if _, err := r.handleTidepoolFilterCompletion(context.Background(), reduce, project, siblings); err != nil {
		t.Fatalf("handleTidepoolFilterCompletion: %v", err)
	}

	var gotSib tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: sib0.Name, Namespace: "default"}, &gotSib); err != nil {
		t.Fatalf("get s0: %v", err)
	}
	if gotSib.Labels[owner.LabelTidepoolWinner] == "true" {
		t.Errorf("an unparseable verdict must never win; s0 carries LabelTidepoolWinner=true")
	}

	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	if gotReduce.Status.Phase != tideprojectv1alpha3.LevelPhaseFailed {
		t.Errorf("reduce phase = %q, want Failed (zero floor-clearers placeholder terminal)", gotReduce.Status.Phase)
	}
}

func TestHandleTidepoolFilterCompletion_ZeroFloorClearers_NoWinnerStamped(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newFilterTestProject("filter-zero-clear-proj")
	reduce := newFilterReduceFixture("reduce-filter-zero-clear", 1)
	sib0 := newFilterCandidateFixture("reduce-filter-zero-clear-s0", 0)

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, reduce, sib0).
		WithStatusSubresource(reduce, sib0).
		Build()

	envReader := newMapEnvReader()
	envReader.SetOut(string(sib0.UID), pkgdispatch.EnvelopeOut{
		Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictBlocked},
	})

	r := newFilterCompletionReconciler(c, envReader)
	siblings := []tideprojectv1alpha3.Task{*sib0}

	gate, err := r.handleTidepoolFilterCompletion(context.Background(), reduce, project, siblings)
	if err != nil {
		t.Fatalf("handleTidepoolFilterCompletion: %v", err)
	}
	if !gate.shouldHalt {
		t.Error("handleTidepoolFilterCompletion: shouldHalt = false, want true")
	}

	var gotSib tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: sib0.Name, Namespace: "default"}, &gotSib); err != nil {
		t.Fatalf("get s0: %v", err)
	}
	if _, ok := gotSib.Labels[owner.LabelTidepoolWinner]; ok {
		t.Errorf("zero floor-clearers must stamp NO winner; s0 labels = %v", gotSib.Labels)
	}
}

// TestHandleTidepoolFilterCompletion_ReReconcile_DoesNotResettle proves the
// TidepoolWinnerSettledUID once-only marker holds: a second call against the
// SAME landed decisions must not double the budget roll-up.
func TestHandleTidepoolFilterCompletion_ReReconcile_DoesNotResettle(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newFilterTestProject("filter-resettle-proj")
	reduce := newFilterReduceFixture("reduce-filter-resettle", 1)
	sib0 := newFilterCandidateFixture("reduce-filter-resettle-s0", 0)

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, reduce, sib0).
		WithStatusSubresource(project, reduce, sib0).
		Build()

	envReader := newMapEnvReader()
	envReader.SetOut(string(sib0.UID), pkgdispatch.EnvelopeOut{
		Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictApproved},
		Usage:   pkgdispatch.Usage{EstimatedCostCents: 500},
	})

	r := newFilterCompletionReconciler(c, envReader)
	siblings := []tideprojectv1alpha3.Task{*sib0}

	if _, err := r.handleTidepoolFilterCompletion(context.Background(), reduce, project, siblings); err != nil {
		t.Fatalf("handleTidepoolFilterCompletion (1st): %v", err)
	}

	var afterFirst tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Name: project.Name, Namespace: "default"}, &afterFirst); err != nil {
		t.Fatalf("get project after 1st call: %v", err)
	}
	if afterFirst.Status.Budget.CostSpentCents != 500 {
		t.Fatalf("CostSpentCents after 1st call = %d, want 500", afterFirst.Status.Budget.CostSpentCents)
	}

	// Re-fetch reduce + sibling, mirroring a genuine re-reconcile reading the
	// latest persisted state before calling the handler again.
	var reduceLatest tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &reduceLatest); err != nil {
		t.Fatalf("get reduce after 1st call: %v", err)
	}
	var sibLatest tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: sib0.Name, Namespace: "default"}, &sibLatest); err != nil {
		t.Fatalf("get s0 after 1st call: %v", err)
	}

	if _, err := r.handleTidepoolFilterCompletion(context.Background(), &reduceLatest, &afterFirst, []tideprojectv1alpha3.Task{sibLatest}); err != nil {
		t.Fatalf("handleTidepoolFilterCompletion (2nd): %v", err)
	}

	var afterSecond tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Name: project.Name, Namespace: "default"}, &afterSecond); err != nil {
		t.Fatalf("get project after 2nd call: %v", err)
	}
	if afterSecond.Status.Budget.CostSpentCents != 500 {
		t.Errorf("CostSpentCents after 2nd (re-reconcile) call = %d, want 500 unchanged (once-only marker must hold)", afterSecond.Status.Budget.CostSpentCents)
	}
}
