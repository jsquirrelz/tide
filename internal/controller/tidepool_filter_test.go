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
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	tidemetrics "github.com/jsquirrelz/tide/internal/metrics"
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
		"s0": {Verdict: pkgdispatch.VerdictApproved, Findings: blockerFindings(2)},
		"s1": {Verdict: pkgdispatch.VerdictApproved, Findings: otherFindings(1)},
	}
	got := pickFilterWinner([]tideprojectv1alpha3.Task{s0, s1}, decisions)
	if got == nil || got.Name != "s1" {
		t.Fatalf("pickFilterWinner: got %+v, want s1 (1 other-finding beats 2 blockers)", got)
	}
}

// TestPickFilterWinner_RepairableOnly_ReturnsNil pins the Phase 59 code
// review WR-01 fix: system_filter.tmpl defines the floor as ALL FOUR criteria
// passing (verdict APPROVED) and REPAIRABLE as "falls short of the floor" —
// so an all-REPAIRABLE round has ZERO floor-clearers and must return nil,
// routing through the D-07 zero-clear regeneration/exhaustion path rather
// than materializing a below-floor "winner".
func TestPickFilterWinner_RepairableOnly_ReturnsNil(t *testing.T) {
	s0 := filterSibling("s0", 0, tideprojectv1alpha3.LevelPhaseSucceeded)
	s1 := filterSibling("s1", 1, tideprojectv1alpha3.LevelPhaseSucceeded)
	decisions := map[string]pkgdispatch.GateDecision{
		"s0": {Verdict: pkgdispatch.VerdictRepairable},
		"s1": {Verdict: pkgdispatch.VerdictRepairable, Findings: otherFindings(1)},
	}
	if got := pickFilterWinner([]tideprojectv1alpha3.Task{s0, s1}, decisions); got != nil {
		t.Errorf("pickFilterWinner: got %+v, want nil (REPAIRABLE falls short of the floor — template's own definition)", got)
	}
}

// TestPickFilterWinner_RepairableNeverBeatsApproved: a REPAIRABLE candidate
// with a BETTER findings score than an APPROVED sibling still never wins —
// the severity-weighted score ranks only floor-clearing (APPROVED)
// candidates (WR-01).
func TestPickFilterWinner_RepairableNeverBeatsApproved(t *testing.T) {
	s0 := filterSibling("s0", 0, tideprojectv1alpha3.LevelPhaseSucceeded)
	s1 := filterSibling("s1", 1, tideprojectv1alpha3.LevelPhaseSucceeded)
	decisions := map[string]pkgdispatch.GateDecision{
		"s0": {Verdict: pkgdispatch.VerdictRepairable}, // zero findings — lowest possible score
		"s1": {Verdict: pkgdispatch.VerdictApproved, Findings: otherFindings(3)},
	}
	got := pickFilterWinner([]tideprojectv1alpha3.Task{s0, s1}, decisions)
	if got == nil || got.Name != "s1" {
		t.Fatalf("pickFilterWinner: got %+v, want s1 (only APPROVED clears the floor, whatever the scores)", got)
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
		"s1": {Verdict: pkgdispatch.VerdictApproved, Findings: otherFindings(5)},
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

// markJobFailed mirrors markJobComplete for the terminal-failure case.
func markJobFailed(t *testing.T, c client.Client, name string) {
	t.Helper()
	var job batchv1.Job
	if err := c.Get(context.Background(), types.NamespacedName{Name: name, Namespace: "default"}, &job); err != nil {
		t.Fatalf("get job %s: %v", name, err)
	}
	job.Status.Conditions = append(job.Status.Conditions, batchv1.JobCondition{
		Type:   batchv1.JobFailed,
		Status: corev1.ConditionTrue,
	})
	if err := c.Status().Update(context.Background(), &job); err != nil {
		t.Fatalf("mark job %s failed: %v", name, err)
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
	objs := make([]client.Object, 0, 2+len(cands))
	objs = append(objs, project, reduce)
	for _, c := range cands {
		objs = append(objs, c)
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(objs...).WithStatusSubresource(reduce).Build()

	r := newFilterTestReconciler(c, s)
	r.Deps.ReserveEstimateCents = 10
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

	// Kubernetes assigns these UIDs on create; the fake client does not.
	for i := range jobs.Items {
		jobs.Items[i].UID = types.UID(fmt.Sprintf("filter-job-%d", i))
		if err := c.Update(context.Background(), &jobs.Items[i]); err != nil {
			t.Fatal(err)
		}
	}
	recovered := budget.NewRecoveringReservationStore()
	if err := budget.RederiveReservations(context.Background(), c, recovered); err != nil {
		t.Fatalf("original reducer attempt zero did not recover: %v", err)
	}
	if recovered.TotalReservedForProject(project) != 30 {
		t.Fatalf("queued and terminal-unsettled filter Jobs lost reservations: %d", recovered.TotalReservedForProject(project))
	}

	seenCandidateUIDs := make(map[string]bool, 3)
	for i := range jobs.Items {
		job := &jobs.Items[i]
		if job.Labels["tideproject.k8s/role"] != "verifier" {
			t.Errorf("job %s role label = %q, want verifier (zero judge jobs)", job.Name, job.Labels["tideproject.k8s/role"])
		}
		// WR-02: the disambiguating stamp — without it this Job's pod is
		// label-identical to the candidate's own task-verify pod.
		if job.Labels[owner.LabelFilterVerifier] != "true" {
			t.Errorf("job %s missing %s=true Job label (WR-02)", job.Name, owner.LabelFilterVerifier)
		}
		if job.Spec.Template.Labels[owner.LabelFilterVerifier] != "true" {
			t.Errorf("job %s missing %s=true POD template label — the read path selects on pod labels (WR-02)", job.Name, owner.LabelFilterVerifier)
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

	objs := make([]client.Object, 0, 2+len(cands)+len(fillerJobs))
	objs = append(objs, project, reduce)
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
		WithStatusSubresource(project, reduce, sib0, sib1, sib2).
		Build()

	envReader := newMapEnvReader()
	envReader.SetOut(string(sib0.UID), pkgdispatch.EnvelopeOut{
		Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictApproved, Findings: blockerFindings(2)},
	})
	envReader.SetOut(string(sib1.UID), pkgdispatch.EnvelopeOut{
		Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictApproved, Findings: otherFindings(1)},
	})

	r := newFilterCompletionReconciler(c, envReader)
	siblings := []tideprojectv1alpha3.Task{*sib0, *sib1, *sib2}

	// WR-06: the round's per-candidate filter-verifier reservation slots
	// (distinct "-filter" keys, held since admission) must be released at the
	// round's once-only settlement — the verifiers' real spend rolls up here.
	for i := range siblings {
		r.Deps.Reservations.Reserve(string(siblings[i].UID)+"-filter", 100)
	}

	gate, err := r.handleTidepoolFilterCompletion(context.Background(), reduce, project, siblings)
	if err != nil {
		t.Fatalf("handleTidepoolFilterCompletion: %v", err)
	}
	if !gate.shouldHalt {
		t.Error("handleTidepoolFilterCompletion: shouldHalt = false, want true")
	}

	for i := range siblings {
		if got := r.Deps.Reservations.ReservedFor(string(siblings[i].UID) + "-filter"); got != 0 {
			t.Errorf("sibling %s filter-verifier reservation = %d after round settlement, want 0 (released, WR-06)", siblings[i].Name, got)
		}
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
		WithStatusSubresource(project, reduce, sib0).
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
		WithStatusSubresource(project, reduce, sib0).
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

// dualSeamEnvReader implements BOTH the plain role-aware seam
// (ReadVerifierOut, returning the candidate's own task-verify verdict) and
// the filter-aware seam (ReadFilterVerifierOut, returning the round's blind
// seam judgment) with DIFFERENT verdicts — proving which seam
// collectFilterDecisions consults (WR-02).
type dualSeamEnvReader struct {
	taskVerify   pkgdispatch.EnvelopeOut
	filterVerify pkgdispatch.EnvelopeOut
}

func (d *dualSeamEnvReader) ReadOut(_ context.Context, _, _ string) (pkgdispatch.EnvelopeOut, error) {
	return d.taskVerify, nil
}

func (d *dualSeamEnvReader) ReadVerifierOut(_ context.Context, _, _ string) (pkgdispatch.EnvelopeOut, error) {
	return d.taskVerify, nil
}

func (d *dualSeamEnvReader) ReadFilterVerifierOut(_ context.Context, _, _ string) (pkgdispatch.EnvelopeOut, error) {
	return d.filterVerify, nil
}

// TestCollectFilterDecisions_PrefersFilterAwareSeam pins the WR-02 wiring:
// when the reader provides the filter-aware seam, collectFilterDecisions
// must consume the FILTER verdict, never the candidate's own task-verify
// verdict that shares the pod-label triple.
func TestCollectFilterDecisions_PrefersFilterAwareSeam(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newFilterTestProject("filter-seam-pref-proj")
	sib0 := newFilterCandidateFixture("seam-pref-s0", 0)
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(project, sib0).Build()

	reader := &dualSeamEnvReader{
		taskVerify: pkgdispatch.EnvelopeOut{
			Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictApproved, Summary: "the candidate's OWN task-verify verdict"},
		},
		filterVerify: pkgdispatch.EnvelopeOut{
			Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictBlocked, Summary: "the round's blind seam judgment"},
		},
	}
	r := &TaskReconciler{
		Client: c,
		Deps: TaskReconcilerDeps{
			EnvReader:    reader,
			Reservations: budget.NewReservationStore(),
		},
	}

	decisions, _, err := r.collectFilterDecisions(context.Background(), project, []tideprojectv1alpha3.Task{*sib0})
	if err != nil {
		t.Fatal(err)
	}
	got, ok := decisions[sib0.Name]
	if !ok {
		t.Fatalf("no decision collected for %s", sib0.Name)
	}
	if got.Verdict != pkgdispatch.VerdictBlocked {
		t.Errorf("collectFilterDecisions verdict = %q, want BLOCKED from the filter-aware seam — never the task-verify APPROVED (WR-02)", got.Verdict)
	}
}

// ============================================================
// Phase 59 Plan 08: D-07 zero-clear routing through ResolveLoopPolicy
// ============================================================

// newRungCandidateFixture builds a Succeeded rung-carrying candidate Task —
// mirrors newFilterCandidateFixture but stamps Spec.Rung/Spec.PlanRef so
// resolveRungWinnerParent's walk resolves a real seam.
func newRungCandidateFixture(name string, index int, rung, planRef string) *tideprojectv1alpha3.Task {
	task := newFilterCandidateFixture(name, index)
	task.Spec.Rung = rung
	task.Spec.PlanRef = planRef
	return task
}

// TestGenerateFilterZeroClear_PlanSeam_IterationsRemaining_FiresFreshRoundWithFeedback
// proves the plan seam's D-07 bounded re-generation lap: a zero-clear round
// at rung="plan" with iterations remaining (ResolveLoopPolicy's default
// maxIterations=1, iteration 0 < 1) fires a FRESH seed Task carrying the
// losing candidates' findings as SharedContext feedback — never a false
// success, never Failed (which would raise a conservative-profile
// FailureHalt and block the very round it just triggered).
func TestGenerateFilterZeroClear_PlanSeam_IterationsRemaining_FiresFreshRoundWithFeedback(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newFilterTestProject("genfilter-plan-proj")
	targetPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "target-plan", Namespace: "default", UID: types.UID("target-plan-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "some-phase"},
	}
	reduce := newFilterReduceFixture("tide-genfilter-plan-target-plan-uid", 2)
	sib0 := newRungCandidateFixture("tide-genfilter-plan-target-plan-uid-s0", 0, "plan", "target-plan")
	sib1 := newRungCandidateFixture("tide-genfilter-plan-target-plan-uid-s1", 1, "plan", "target-plan")

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPlan, reduce, sib0, sib1).
		WithStatusSubresource(targetPlan, reduce, sib0, sib1, project).
		Build()

	envReader := newMapEnvReader()
	envReader.SetOut(string(sib0.UID), pkgdispatch.EnvelopeOut{
		Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictBlocked, Summary: "missing tests"},
	})
	envReader.SetOut(string(sib1.UID), pkgdispatch.EnvelopeOut{
		Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictBlocked, Summary: "wrong scope"},
	})

	r := &TaskReconciler{
		Client: c,
		Scheme: s,
		Deps: TaskReconcilerDeps{
			EnvReader:    envReader,
			Reservations: budget.NewReservationStore(),
		},
	}
	siblings := []tideprojectv1alpha3.Task{*sib0, *sib1}

	// IN-02 (Phase 59 code review): a zero-clear that fires a regeneration
	// lap parks the reduce — it does NOT complete — so no completion/failure
	// counter may be emitted for the abandoned lap (spend/duration metrics
	// still record). The reduce has no PlanRef -> phase/plan label "unknown";
	// the zero-clear emit uses metricReasonInternal.
	failedBefore := testutil.ToFloat64(tidemetrics.TasksFailedTotal.WithLabelValues(project.Name, "unknown", "unknown", metricReasonInternal))

	gate, err := r.handleTidepoolFilterCompletion(context.Background(), reduce, project, siblings)
	if err != nil {
		t.Fatalf("handleTidepoolFilterCompletion: %v", err)
	}
	if !gate.shouldHalt {
		t.Error("handleTidepoolFilterCompletion: shouldHalt = false, want true")
	}

	failedAfter := testutil.ToFloat64(tidemetrics.TasksFailedTotal.WithLabelValues(project.Name, "unknown", "unknown", metricReasonInternal))
	if delta := failedAfter - failedBefore; delta != 0 {
		t.Errorf("TasksFailedTotal delta = %v, want 0 — a regenerated (parked, non-terminal) lap must not count a completion (IN-02)", delta)
	}

	// The exhausted reduce CR must park — NEVER Failed (would raise a
	// conservative-profile FailureHalt blocking the fresh round it just
	// triggered) and NEVER Succeeded (a false success).
	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	if gotReduce.Status.Phase == tideprojectv1alpha3.LevelPhaseFailed || gotReduce.Status.Phase == tideprojectv1alpha3.LevelPhaseSucceeded {
		t.Errorf("reduce phase = %q, want neither Failed nor Succeeded (a fresh round was triggered)", gotReduce.Status.Phase)
	}

	// A FRESH seed Task exists under a NEW name (never colliding with the
	// exhausted round's own name), targeting the SAME real Plan, carrying
	// the losing candidates' findings as SharedContext feedback.
	wantRoundName := "tide-genfilter-plan-target-plan-uid-regen1"
	var gotSeed tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: wantRoundName, Namespace: "default"}, &gotSeed); err != nil {
		t.Fatalf("get regenerated seed task %q: %v", wantRoundName, err)
	}
	if gotSeed.Spec.PlanRef != "target-plan" {
		t.Errorf("regenerated seed PlanRef = %q, want %q (the plan seam IS the target, no hosting-chain synthesis needed)", gotSeed.Spec.PlanRef, "target-plan")
	}
	if gotSeed.Spec.Tidepool == nil || gotSeed.Spec.Tidepool.Rung != "plan" {
		t.Fatalf("regenerated seed task Tidepool = %+v, want Rung=plan", gotSeed.Spec.Tidepool)
	}
	if gotSeed.Spec.Tidepool.Reduce == nil || gotSeed.Spec.Tidepool.Reduce.Strategy != reduceStrategyFilter {
		t.Fatalf("regenerated seed task Reduce = %+v, want Strategy=filter", gotSeed.Spec.Tidepool.Reduce)
	}
	if !strings.Contains(gotSeed.Spec.SharedContext, "missing tests") || !strings.Contains(gotSeed.Spec.SharedContext, "wrong scope") {
		t.Errorf("regenerated seed SharedContext = %q, want it to carry both losing candidates' findings", gotSeed.Spec.SharedContext)
	}

	// The seam's (target Plan) own LoopStatus records ONE consumed
	// iteration, loop still open (ExitReason empty — never converged or
	// escalated yet, never APPROVED).
	var gotPlan tideprojectv1alpha3.Plan
	if err := c.Get(context.Background(), types.NamespacedName{Name: "target-plan", Namespace: "default"}, &gotPlan); err != nil {
		t.Fatalf("get target plan: %v", err)
	}
	if gotPlan.Status.LoopStatus.Iteration != 1 {
		t.Errorf("target plan LoopStatus.Iteration = %d, want 1", gotPlan.Status.LoopStatus.Iteration)
	}
	if gotPlan.Status.LoopStatus.ExitReason != "" {
		t.Errorf("target plan LoopStatus.ExitReason = %q, want empty (loop still open, never a false success)", gotPlan.Status.LoopStatus.ExitReason)
	}
}

// TestGenerateFilterZeroClear_PlanSeam_Exhausted_RoutesToOnExhaustion proves
// a SECOND plan-seam zero-clear (iteration already at policy.MaxIterations)
// routes to the existing onExhaustion terminal — never a third lap, never a
// false success. "plan" has no authored onExhaustion, so ResolveLoopPolicy's
// own default (EscalationEscalate) applies: VerifyHalted + project-wide
// ConditionVerifyHalt.
func TestGenerateFilterZeroClear_PlanSeam_Exhausted_RoutesToOnExhaustion(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newFilterTestProject("genfilter-plan-exhaust-proj")
	targetPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "target-plan-2", Namespace: "default", UID: types.UID("target-plan-2-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "some-phase"},
		Status: tideprojectv1alpha3.PlanStatus{
			LoopStatus: tideprojectv1alpha3.LoopStatus{Iteration: 1}, // the ONE bounded lap already spent
		},
	}
	reduce := newFilterReduceFixture("tide-genfilter-plan-target-plan-2-uid-regen1", 1)
	sib0 := newRungCandidateFixture("tide-genfilter-plan-target-plan-2-uid-regen1-s0", 0, "plan", "target-plan-2")

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPlan, reduce, sib0).
		WithStatusSubresource(targetPlan, reduce, sib0, project).
		Build()

	envReader := newMapEnvReader()
	envReader.SetOut(string(sib0.UID), pkgdispatch.EnvelopeOut{
		Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictBlocked, Summary: "still wrong"},
	})

	r := &TaskReconciler{
		Client: c,
		Scheme: s,
		Deps: TaskReconcilerDeps{
			EnvReader:    envReader,
			Reservations: budget.NewReservationStore(),
		},
	}
	siblings := []tideprojectv1alpha3.Task{*sib0}

	// IN-02 counterpart: an EXHAUSTED zero-clear (no regeneration possible)
	// IS this round's genuine terminal — exactly one failure counter fires.
	failedBefore := testutil.ToFloat64(tidemetrics.TasksFailedTotal.WithLabelValues(project.Name, "unknown", "unknown", metricReasonInternal))

	if _, err := r.handleTidepoolFilterCompletion(context.Background(), reduce, project, siblings); err != nil {
		t.Fatalf("handleTidepoolFilterCompletion: %v", err)
	}

	failedAfter := testutil.ToFloat64(tidemetrics.TasksFailedTotal.WithLabelValues(project.Name, "unknown", "unknown", metricReasonInternal))
	if delta := failedAfter - failedBefore; delta != 1 {
		t.Errorf("TasksFailedTotal delta = %v, want exactly 1 at the genuine exhaustion terminal (IN-02)", delta)
	}

	var gotPlan tideprojectv1alpha3.Plan
	if err := c.Get(context.Background(), types.NamespacedName{Name: "target-plan-2", Namespace: "default"}, &gotPlan); err != nil {
		t.Fatalf("get target plan: %v", err)
	}
	if gotPlan.Status.Phase != tideprojectv1alpha3.LevelPhaseVerifyHalted {
		t.Errorf("target plan Phase = %q, want %q (plan-level default onExhaustion=escalate)", gotPlan.Status.Phase, tideprojectv1alpha3.LevelPhaseVerifyHalted)
	}
	if gotPlan.Status.LoopStatus.ExitReason != tideprojectv1alpha3.ExitEscalated {
		t.Errorf("target plan LoopStatus.ExitReason = %q, want %q", gotPlan.Status.LoopStatus.ExitReason, tideprojectv1alpha3.ExitEscalated)
	}
	if gotPlan.Status.LoopStatus.LastEvaluation != nil && gotPlan.Status.LoopStatus.LastEvaluation.Decision == string(pkgdispatch.VerdictApproved) {
		t.Error("target plan LastEvaluation.Decision = APPROVED, want never on a zero-clear exhaustion")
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
		t.Errorf("reduce phase = %q, want Failed (final exhaustion terminal, no further lap possible)", gotReduce.Status.Phase)
	}

	// No fresh regeneration round was created past the bounded lap.
	var seedList tideprojectv1alpha3.TaskList
	if err := c.List(context.Background(), &seedList, client.InNamespace("default")); err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	for i := range seedList.Items {
		if strings.Contains(seedList.Items[i].Name, "regen2") {
			t.Errorf("unexpected second regeneration round task %q — the plan seam's ONE bounded lap is already spent", seedList.Items[i].Name)
		}
	}
}

// TestGenerateFilterZeroClear_PhaseSeam_Exhausted_OnIteration1 proves the
// accepted D-07 clamp (RESEARCH Pitfall 2 / Open Question 1): a
// phase-seam zero-clear ALWAYS routes to onExhaustion on iteration 1 —
// ResolveLoopPolicy hardcodes MaxIterations=0 for phase/milestone/project,
// so NO re-generation lap is ever possible there, regardless of CONTEXT.md's
// literal "if iterations remain" wording. Phase defaults to
// onExhaustion=requireApproval (AwaitingApproval park, not VerifyHalted).
func TestGenerateFilterZeroClear_PhaseSeam_Exhausted_OnIteration1(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newFilterTestProject("genfilter-phase-proj")
	targetPhase := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "target-phase", Namespace: "default", UID: types.UID("target-phase-uid")},
	}
	hostPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "host-plan", Namespace: "default", UID: types.UID("host-plan-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "target-phase"},
	}
	reduce := newFilterReduceFixture("tide-genfilter-phase-target-phase-uid", 1)
	sib0 := newRungCandidateFixture("tide-genfilter-phase-target-phase-uid-s0", 0, "phase", "host-plan")

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPhase, hostPlan, reduce, sib0).
		WithStatusSubresource(targetPhase, reduce, sib0, project).
		Build()

	envReader := newMapEnvReader()
	envReader.SetOut(string(sib0.UID), pkgdispatch.EnvelopeOut{
		Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictBlocked},
	})

	r := &TaskReconciler{
		Client: c,
		Scheme: s,
		Deps: TaskReconcilerDeps{
			EnvReader:    envReader,
			Reservations: budget.NewReservationStore(),
		},
	}
	siblings := []tideprojectv1alpha3.Task{*sib0}

	if _, err := r.handleTidepoolFilterCompletion(context.Background(), reduce, project, siblings); err != nil {
		t.Fatalf("handleTidepoolFilterCompletion: %v", err)
	}

	var gotPhase tideprojectv1alpha3.Phase
	if err := c.Get(context.Background(), types.NamespacedName{Name: "target-phase", Namespace: "default"}, &gotPhase); err != nil {
		t.Fatalf("get target phase: %v", err)
	}
	if gotPhase.Status.Phase != tideprojectv1alpha3.LevelPhaseAwaitingApproval {
		t.Errorf("target phase Phase = %q, want %q (phase-level default onExhaustion=requireApproval)", gotPhase.Status.Phase, tideprojectv1alpha3.LevelPhaseAwaitingApproval)
	}
	if gotPhase.Status.LoopStatus.ExitReason != tideprojectv1alpha3.ExitEscalated {
		t.Errorf("target phase LoopStatus.ExitReason = %q, want %q", gotPhase.Status.LoopStatus.ExitReason, tideprojectv1alpha3.ExitEscalated)
	}
	if gotPhase.Status.Phase == tideprojectv1alpha3.LevelPhaseSucceeded {
		t.Error("target phase Phase = Succeeded, want never on a zero-clear (no false success)")
	}

	// Phase 59 code review WR-05: on the requireApproval leg the reduce CR
	// must PARK, never stamp Failed — a Failed reduce (LabelTidepoolRole=
	// "reduce", exempt from failure_halt.go's sibling tolerance) raises a
	// project-wide FailureHalt under the conservative profile, freezing the
	// very approval-driven recovery the seam's AwaitingApproval park exists
	// to enable.
	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	if gotReduce.Status.Phase == tideprojectv1alpha3.LevelPhaseFailed {
		t.Errorf("reduce phase = Failed, want a park (requireApproval must not double-stamp a FailureHalt-raising terminal)")
	}
	pauseCond := meta.FindStatusCondition(gotReduce.Status.Conditions, tideprojectv1alpha3.ConditionWaveOrLevelPaused)
	if pauseCond == nil || pauseCond.Status != metav1.ConditionTrue || pauseCond.Reason != tideprojectv1alpha3.ReasonVerifyExhausted {
		t.Errorf("reduce WaveOrLevelPaused condition = %+v, want True/%s (the awaiting-seam-approval park marker)", pauseCond, tideprojectv1alpha3.ReasonVerifyExhausted)
	}

	// No regeneration round was ever created — the phase rung has no
	// structural re-generation lap (the accepted MaxIterations=0 clamp).
	var seedList tideprojectv1alpha3.TaskList
	if err := c.List(context.Background(), &seedList, client.InNamespace("default")); err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	for i := range seedList.Items {
		if strings.Contains(seedList.Items[i].Name, "-regen") {
			t.Errorf("unexpected re-generation round task %q created for a phase-rung zero-clear", seedList.Items[i].Name)
		}
	}
}

// ============================================================
// Phase 59 Plan 13 (FAN-04, RESULT.md "Root cause #2"): a HARD-FAILED
// generate-and-filter round (0/N succeeded — infra failure, missing prompt,
// or budget kill before ANY verdict lands) must escalate its seam through
// the SAME onExhaustion path a zero-clear exhaustion already uses, never
// leave it permanently parked. This is checkTidepoolReduceReadiness's
// groupFailed branch (the bare failTidepoolGroup call), not
// handleTidepoolFilterCompletion's zero-clear branch above — so these
// tests exercise checkTidepoolReduceReadiness directly (client-backed
// listTidepoolSiblings, unlike the zero-clear tests' direct-slice calls).
// ============================================================

// newRungFilterReduceFixture mirrors newFilterReduceFixture but additionally
// stamps Tidepool.Rung — the group-level discriminator
// checkTidepoolReduceReadiness's groupFailed branch reads to route a
// hard-failed round through exhaustFilterHardFail instead of the bare
// failTidepoolGroup terminal (mirrors triggerFilterRegeneration's own seed
// Task shape, tidepool.go:957-964, which stamps Tidepool.Rung on the reduce
// CR itself, not only on its siblings).
func newRungFilterReduceFixture(name, rung string, n int32) *tideprojectv1alpha3.Task {
	reduce := newFilterReduceFixture(name, n)
	reduce.Spec.Tidepool.Rung = rung
	return reduce
}

// newHardFailedRungSibling builds a TERMINAL Failed rung-carrying sibling
// (0/N succeeded, no verdict — a hard-fail, as opposed to a Succeeded
// candidate a filter-verifier then BLOCKs), carrying the
// LabelTidepoolGroup/LabelTidepoolRole labels checkTidepoolReduceReadiness's
// own listTidepoolSiblings client query needs to find it.
func newHardFailedRungSibling(name string, index int, rung, planRef, groupName string) *tideprojectv1alpha3.Task {
	s := newRungCandidateFixture(name, index, rung, planRef)
	s.Status.Phase = tideprojectv1alpha3.LevelPhaseFailed
	s.Labels[owner.LabelTidepoolGroup] = groupName
	s.Labels[owner.LabelTidepoolRole] = tidepoolRoleSibling
	return s
}

// TestGenerateFilterRegenHardFail_PlanSeam_EscalatesSeam reproduces
// RESULT.md's live incident (59-12 leg B lap 2+, "Root cause #2") RED-first:
// a bounded regen round (tide-genfilter-plan-<uid>-regen1) whose siblings
// are ALL hard-failed (0/N succeeded, no verdicts — the live shape: the
// regen round's own prompt path could never be pre-seeded by an external
// actor, so every candidate died before dispatch) used to leave the seam
// Plan parked FOREVER at Iteration=1/ExitReason="" —
// checkTidepoolReduceReadiness's groupFailed branch called the bare
// failTidepoolGroup, which patches ONLY the reduce CR, never the seam.
// Pre-fix this FAILS (the seam never reaches VerifyHalted, ExitReason stays
// empty). Post-fix the seam reaches the SAME onExhaustion terminal a
// zero-clear exhaustion already uses.
func TestGenerateFilterRegenHardFail_PlanSeam_EscalatesSeam(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newFilterTestProject("genfilter-hardfail-regen-proj")
	targetPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "target-plan-hf-regen", Namespace: "default", UID: types.UID("target-plan-hf-regen-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "some-phase"},
		Status: tideprojectv1alpha3.PlanStatus{
			// The live incident: the ORIGINAL round already consumed the plan
			// seam's one bounded lap (routeFilterZeroClear's own
			// triggerFilterRegeneration stamped Iteration=1 before this regen
			// round was even created) — no further lap is possible.
			LoopStatus: tideprojectv1alpha3.LoopStatus{Iteration: 1},
		},
	}
	reduceName := "tide-genfilter-plan-target-plan-hf-regen-uid-regen1"
	reduce := newRungFilterReduceFixture(reduceName, "plan", 1)
	sib0 := newHardFailedRungSibling(reduceName+"-s0", 0, "plan", "target-plan-hf-regen", reduceName)

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPlan, reduce, sib0).
		WithStatusSubresource(targetPlan, reduce, sib0, project).
		Build()

	reservations := budget.NewReservationStore()
	reservations.Reserve(string(reduce.UID), 300) // non-zero sentinel — proves Release runs
	// WR-06: the hard-failed round's filter-verifier slots (reserved at
	// admission, never dispatched — every candidate died first) must be
	// released at the group's Failed terminal, never leaked.
	reservations.Reserve(string(sib0.UID)+"-filter", 100)

	r := &TaskReconciler{
		Client: c,
		Scheme: s,
		Deps: TaskReconcilerDeps{
			EnvReader:    newMapEnvReader(),
			Reservations: reservations,
		},
	}

	gate, err := r.checkTidepoolReduceReadiness(context.Background(), reduce, project)
	if err != nil {
		t.Fatalf("checkTidepoolReduceReadiness: %v", err)
	}
	if !gate.shouldHalt {
		t.Error("checkTidepoolReduceReadiness: shouldHalt = false, want true")
	}

	var gotPlan tideprojectv1alpha3.Plan
	if err := c.Get(context.Background(), types.NamespacedName{Name: "target-plan-hf-regen", Namespace: "default"}, &gotPlan); err != nil {
		t.Fatalf("get target plan: %v", err)
	}
	if gotPlan.Status.Phase != tideprojectv1alpha3.LevelPhaseVerifyHalted {
		t.Errorf("target plan Phase = %q, want %q (plan-level default onExhaustion=escalate) — the live incident: this used to stay parked forever with no terminal state", gotPlan.Status.Phase, tideprojectv1alpha3.LevelPhaseVerifyHalted)
	}
	if gotPlan.Status.LoopStatus.ExitReason != tideprojectv1alpha3.ExitEscalated {
		t.Errorf("target plan LoopStatus.ExitReason = %q, want %q", gotPlan.Status.LoopStatus.ExitReason, tideprojectv1alpha3.ExitEscalated)
	}
	if gotPlan.Status.Phase == tideprojectv1alpha3.LevelPhaseSucceeded {
		t.Error("target plan Phase = Succeeded, want NEVER on a hard-fail escalation")
	}
	if gotPlan.Status.LoopStatus.ExitReason == tideprojectv1alpha3.ExitApproved {
		t.Error("target plan LoopStatus.ExitReason = approved, want NEVER on a hard-fail escalation")
	}

	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduceName, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	if gotReduce.Status.Phase != tideprojectv1alpha3.LevelPhaseFailed {
		t.Errorf("reduce phase = %q, want Failed", gotReduce.Status.Phase)
	}

	if got := reservations.ReservedFor(string(reduce.UID)); got != 0 {
		t.Errorf("expected the reduce's reservation released; ReservedFor = %d", got)
	}
	if got := reservations.ReservedFor(string(sib0.UID) + "-filter"); got != 0 {
		t.Errorf("expected the never-dispatched filter-verifier slot released at the group terminal; ReservedFor = %d (WR-06)", got)
	}
}

// TestGenerateFilterOriginalHardFail_PlanSeam_EscalatesSeam proves the SAME
// class applies to an ORIGINAL round's hard-fail (never a regen round at
// all) — a hard-failed round has nothing to regenerate from, so it routes
// straight to onExhaustion exactly like an already-exhausted round, never
// firing a regen lap of its own.
func TestGenerateFilterOriginalHardFail_PlanSeam_EscalatesSeam(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newFilterTestProject("genfilter-hardfail-orig-proj")
	targetPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "target-plan-hf-orig", Namespace: "default", UID: types.UID("target-plan-hf-orig-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "some-phase"},
		// Iteration=0 (zero value): the ORIGINAL round, no lap consumed yet.
	}
	reduceName := "tide-genfilter-plan-target-plan-hf-orig-uid"
	reduce := newRungFilterReduceFixture(reduceName, "plan", 1)
	sib0 := newHardFailedRungSibling(reduceName+"-s0", 0, "plan", "target-plan-hf-orig", reduceName)

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPlan, reduce, sib0).
		WithStatusSubresource(targetPlan, reduce, sib0, project).
		Build()

	r := &TaskReconciler{
		Client: c,
		Scheme: s,
		Deps: TaskReconcilerDeps{
			EnvReader:    newMapEnvReader(),
			Reservations: budget.NewReservationStore(),
		},
	}

	if _, err := r.checkTidepoolReduceReadiness(context.Background(), reduce, project); err != nil {
		t.Fatalf("checkTidepoolReduceReadiness: %v", err)
	}

	var gotPlan tideprojectv1alpha3.Plan
	if err := c.Get(context.Background(), types.NamespacedName{Name: "target-plan-hf-orig", Namespace: "default"}, &gotPlan); err != nil {
		t.Fatalf("get target plan: %v", err)
	}
	if gotPlan.Status.Phase != tideprojectv1alpha3.LevelPhaseVerifyHalted {
		t.Errorf("target plan Phase = %q, want %q — an original round hard-fail has nothing to regenerate from, so it escalates like an exhausted round, never fires a regen lap of its own", gotPlan.Status.Phase, tideprojectv1alpha3.LevelPhaseVerifyHalted)
	}
	if gotPlan.Status.LoopStatus.ExitReason != tideprojectv1alpha3.ExitEscalated {
		t.Errorf("target plan LoopStatus.ExitReason = %q, want %q", gotPlan.Status.LoopStatus.ExitReason, tideprojectv1alpha3.ExitEscalated)
	}

	// No regen lap fired — a hard-fail has zero findings to feed back.
	var seedList tideprojectv1alpha3.TaskList
	if err := c.List(context.Background(), &seedList, client.InNamespace("default")); err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	for i := range seedList.Items {
		if strings.Contains(seedList.Items[i].Name, "-regen") {
			t.Errorf("unexpected regeneration round task %q — a hard-failed ORIGINAL round has nothing to regenerate from and must route straight to onExhaustion", seedList.Items[i].Name)
		}
	}
}

// TestGenerateFilterHardFail_TournamentStrategy_EscalatesSeamAndReleasesSeats
// extends the hard-fail escalation table to the tournament strategy (Phase
// 61 61-12 CR-02): a hard-failed tournament round (0/N succeeded — every
// candidate died before any panel Job ever dispatched) must route through
// the SAME exhaustFilterHardFail seam escalation the filter strategy uses,
// never the bare failTidepoolGroup permanent park (the exact Phase-59 "Root
// cause #2" defect class). Compounds CR-01: the round's never-dispatched K
// seat reservation slots (and the reduce's own still-owed merge-stage slot)
// must release at the group terminal too.
func TestGenerateFilterHardFail_TournamentStrategy_EscalatesSeamAndReleasesSeats(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newTournamentTestProject("tourn-hardfail-proj")
	targetPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "target-plan-tourn-hf", Namespace: "default", UID: types.UID("target-plan-tourn-hf-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "some-phase"},
	}
	reduceName := "tide-tourn-plan-target-plan-tourn-hf-uid"
	reduce := newTournamentReduceFixture(reduceName, 1)
	reduce.Spec.Tidepool.Rung = "plan"
	sib0 := newHardFailedRungSibling(reduceName+"-s0", 0, "plan", "target-plan-tourn-hf", reduceName)

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPlan, reduce, sib0).
		WithStatusSubresource(targetPlan, reduce, sib0, project).
		Build()

	reservations := budget.NewReservationStore()
	reservations.Reserve(string(reduce.UID), 300) // the "+1" merge-stage slot — never dispatched, must release
	// The round's K seat slots (reserved at admission, never dispatched —
	// every candidate died before any panel Job) must release too — compounds
	// CR-01.
	reservations.Reserve(filterVerifierReservationKey(string(sib0.UID))+"-seat0", 100)
	reservations.Reserve(filterVerifierReservationKey(string(sib0.UID))+"-seat1", 100)

	r := &TaskReconciler{
		Client: c,
		Scheme: s,
		Deps: TaskReconcilerDeps{
			EnvReader:    newMapEnvReader(),
			Reservations: reservations,
			TournamentDefaults: map[string]pkgdispatch.TournamentLevelDefault{
				"plan": {Enabled: true, Panel: &pkgdispatch.VerifyPanel{K: 2}},
			},
		},
	}

	gate, err := r.checkTidepoolReduceReadiness(context.Background(), reduce, project)
	if err != nil {
		t.Fatalf("checkTidepoolReduceReadiness: %v", err)
	}
	if !gate.shouldHalt {
		t.Error("checkTidepoolReduceReadiness: shouldHalt = false, want true")
	}

	var gotPlan tideprojectv1alpha3.Plan
	if err := c.Get(context.Background(), types.NamespacedName{Name: "target-plan-tourn-hf", Namespace: "default"}, &gotPlan); err != nil {
		t.Fatalf("get target plan: %v", err)
	}
	if gotPlan.Status.Phase != tideprojectv1alpha3.LevelPhaseVerifyHalted {
		t.Errorf("target plan Phase = %q, want %q (plan-level default onExhaustion=escalate) — a hard-failed tournament round must escalate the seam, never park via the bare failTidepoolGroup terminal", gotPlan.Status.Phase, tideprojectv1alpha3.LevelPhaseVerifyHalted)
	}
	if gotPlan.Status.LoopStatus.ExitReason != tideprojectv1alpha3.ExitEscalated {
		t.Errorf("target plan LoopStatus.ExitReason = %q, want %q", gotPlan.Status.LoopStatus.ExitReason, tideprojectv1alpha3.ExitEscalated)
	}

	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduceName, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	if gotReduce.Status.Phase != tideprojectv1alpha3.LevelPhaseFailed {
		t.Errorf("reduce phase = %q, want Failed", gotReduce.Status.Phase)
	}

	if got := reservations.ReservedFor(string(reduce.UID)); got != 0 {
		t.Errorf("expected the reduce's merge-stage slot released; ReservedFor = %d", got)
	}
	if got := reservations.ReservedFor(filterVerifierReservationKey(string(sib0.UID)) + "-seat0"); got != 0 {
		t.Errorf("expected the never-dispatched seat0 slot released at the group terminal; ReservedFor = %d (CR-01/CR-02)", got)
	}
	if got := reservations.ReservedFor(filterVerifierReservationKey(string(sib0.UID)) + "-seat1"); got != 0 {
		t.Errorf("expected the never-dispatched seat1 slot released at the group terminal; ReservedFor = %d (CR-01/CR-02)", got)
	}
}

// TestGenerateFilterHardFail_TournamentStrategy_RequireApproval_ReleasesSeats
// extends the hard-fail escalation table to the OTHER exhaustion policy leg
// (Phase 61 61-18 WR-01): a hard-failed tournament round at a rung whose
// seam default is onExhaustion=requireApproval (the phase rung) routes
// escalateFilterSeamExhausted's requireApproval branch to
// parkTidepoolFilterAwaitingSeamApproval instead of failTidepoolGroup — the
// ONE call site failTidepoolGroup's own strategy-switched seat release never
// reaches. Pre-fix, the round's K seat reservations (and the reduce's own
// "+1" merge-stage slot) leak for the manager's lifetime; post-fix they
// release identically to the escalate leg above.
func TestGenerateFilterHardFail_TournamentStrategy_RequireApproval_ReleasesSeats(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newTournamentTestProject("tourn-hardfail-approval-proj")
	targetPhase := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "target-phase-tourn-hf-approval", Namespace: "default", UID: types.UID("target-phase-tourn-hf-approval-uid")},
	}
	hostPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "host-plan-tourn-hf-approval", Namespace: "default", UID: types.UID("host-plan-tourn-hf-approval-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "target-phase-tourn-hf-approval"},
	}
	reduceName := "tide-tourn-phase-host-plan-tourn-hf-approval-uid"
	reduce := newTournamentReduceFixture(reduceName, 1)
	reduce.Spec.Tidepool.Rung = "phase"
	sib0 := newHardFailedRungSibling(reduceName+"-s0", 0, "phase", "host-plan-tourn-hf-approval", reduceName)

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPhase, hostPlan, reduce, sib0).
		WithStatusSubresource(targetPhase, hostPlan, reduce, sib0, project).
		Build()

	reservations := budget.NewReservationStore()
	reservations.Reserve(string(reduce.UID), 300) // the "+1" merge-stage slot — never dispatched, must release
	reservations.Reserve(filterVerifierReservationKey(string(sib0.UID))+"-seat0", 100)
	reservations.Reserve(filterVerifierReservationKey(string(sib0.UID))+"-seat1", 100)

	r := &TaskReconciler{
		Client: c,
		Scheme: s,
		Deps: TaskReconcilerDeps{
			EnvReader:    newMapEnvReader(),
			Reservations: reservations,
			TournamentDefaults: map[string]pkgdispatch.TournamentLevelDefault{
				"phase": {Enabled: true, Panel: &pkgdispatch.VerifyPanel{K: 2}},
			},
		},
	}

	gate, err := r.checkTidepoolReduceReadiness(context.Background(), reduce, project)
	if err != nil {
		t.Fatalf("checkTidepoolReduceReadiness: %v", err)
	}
	if !gate.shouldHalt {
		t.Error("checkTidepoolReduceReadiness: shouldHalt = false, want true")
	}

	var gotPhase tideprojectv1alpha3.Phase
	if err := c.Get(context.Background(), types.NamespacedName{Name: "target-phase-tourn-hf-approval", Namespace: "default"}, &gotPhase); err != nil {
		t.Fatalf("get target phase: %v", err)
	}
	if gotPhase.Status.Phase != tideprojectv1alpha3.LevelPhaseAwaitingApproval {
		t.Errorf("target phase Phase = %q, want %q (phase-level default onExhaustion=requireApproval)", gotPhase.Status.Phase, tideprojectv1alpha3.LevelPhaseAwaitingApproval)
	}

	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduceName, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	if gotReduce.Status.Phase == tideprojectv1alpha3.LevelPhaseFailed {
		t.Error("reduce phase = Failed, want Pending — a Failed reduce would raise a project-wide conservative-profile FailureHalt that the requireApproval park exists to avoid")
	}
	if !meta.IsStatusConditionTrue(gotReduce.Status.Conditions, tideprojectv1alpha3.ConditionWaveOrLevelPaused) {
		t.Error("reduce ConditionWaveOrLevelPaused is not True — the requireApproval re-entry guard marker is missing")
	}

	if got := reservations.ReservedFor(string(reduce.UID)); got != 0 {
		t.Errorf("expected the reduce's merge-stage slot released; ReservedFor = %d", got)
	}
	if got := reservations.ReservedFor(filterVerifierReservationKey(string(sib0.UID)) + "-seat0"); got != 0 {
		t.Errorf("expected the never-dispatched seat0 slot released on the requireApproval leg; ReservedFor = %d (WR-01)", got)
	}
	if got := reservations.ReservedFor(filterVerifierReservationKey(string(sib0.UID)) + "-seat1"); got != 0 {
		t.Errorf("expected the never-dispatched seat1 slot released on the requireApproval leg; ReservedFor = %d (WR-01)", got)
	}
	if got := reservations.TotalReserved(); got != 0 {
		t.Errorf("reservations.TotalReserved() = %d, want 0 — the requireApproval leg must not leak any of the round's held headroom", got)
	}
}

// TestGenerateFilterHardFail_ScopeGuard_NonFilterOrRungEmpty_KeepsBareFailTidepoolGroup
// proves the escalation routing is scoped precisely: a NON-filter strategy
// group failure (even one that carries a Rung) and a Rung=="" filter group
// failure (the D-A4 ordinary executor path, which has no seam CRD to
// escalate) both keep the pre-existing bare failTidepoolGroup terminal —
// never over-escalate a group failure this fix was never meant to touch.
func TestGenerateFilterHardFail_ScopeGuard_NonFilterOrRungEmpty_KeepsBareFailTidepoolGroup(t *testing.T) {
	t.Run("non-filter strategy (quorum) group failure keeps bare terminal", func(t *testing.T) {
		s := fakeSchemeWithAll(t)
		project := newFilterTestProject("genfilter-scope-quorum-proj")
		reduceName := "reduce-quorum-hardfail"
		reduce := newTidepoolReduceFixture(reduceName, "quorum", 2)
		reduce.Spec.Tidepool.Rung = "plan" // carrying a rung must not matter for a non-filter strategy
		sib0 := newHardFailedRungSibling(reduceName+"-s0", 0, "plan", "some-plan", reduceName)
		sib1 := newHardFailedRungSibling(reduceName+"-s1", 1, "plan", "some-plan", reduceName)

		c := fake.NewClientBuilder().WithScheme(s).
			WithObjects(project, reduce, sib0, sib1).
			WithStatusSubresource(project, reduce, sib0, sib1).
			Build()

		r := &TaskReconciler{
			Client: c,
			Scheme: s,
			Deps: TaskReconcilerDeps{
				EnvReader:    newMapEnvReader(),
				Reservations: budget.NewReservationStore(),
			},
		}

		gate, err := r.checkTidepoolReduceReadiness(context.Background(), reduce, project)
		if err != nil {
			t.Fatalf("checkTidepoolReduceReadiness: %v", err)
		}
		if !gate.shouldHalt {
			t.Error("shouldHalt = false, want true")
		}

		var gotReduce tideprojectv1alpha3.Task
		if err := c.Get(context.Background(), types.NamespacedName{Name: reduceName, Namespace: "default"}, &gotReduce); err != nil {
			t.Fatalf("get reduce: %v", err)
		}
		if gotReduce.Status.Phase != tideprojectv1alpha3.LevelPhaseFailed {
			t.Errorf("reduce phase = %q, want Failed (bare failTidepoolGroup terminal, no seam escalation)", gotReduce.Status.Phase)
		}
		cond := meta.FindStatusCondition(gotReduce.Status.Conditions, tideprojectv1alpha3.ConditionFailed)
		if cond == nil || cond.Reason != tideprojectv1alpha3.ReasonTidepoolGroupFailed {
			t.Fatalf("expected the pre-existing ReasonTidepoolGroupFailed condition; got %+v", cond)
		}
	})

	t.Run("Rung-empty filter group failure keeps bare terminal", func(t *testing.T) {
		s := fakeSchemeWithAll(t)
		project := newFilterTestProject("genfilter-scope-rungempty-proj")
		reduceName := "reduce-filter-rungempty-hardfail"
		reduce := newFilterReduceFixture(reduceName, 1) // Reduce.Strategy=filter, Tidepool.Rung="" (D-A4 ordinary executor path)
		sib0 := newFilterCandidateFixture(reduceName+"-s0", 0)
		sib0.Status.Phase = tideprojectv1alpha3.LevelPhaseFailed
		sib0.Labels[owner.LabelTidepoolGroup] = reduceName
		sib0.Labels[owner.LabelTidepoolRole] = tidepoolRoleSibling

		c := fake.NewClientBuilder().WithScheme(s).
			WithObjects(project, reduce, sib0).
			WithStatusSubresource(project, reduce, sib0).
			Build()

		r := &TaskReconciler{
			Client: c,
			Scheme: s,
			Deps: TaskReconcilerDeps{
				EnvReader:    newMapEnvReader(),
				Reservations: budget.NewReservationStore(),
			},
		}

		if _, err := r.checkTidepoolReduceReadiness(context.Background(), reduce, project); err != nil {
			t.Fatalf("checkTidepoolReduceReadiness: %v", err)
		}

		var gotReduce tideprojectv1alpha3.Task
		if err := c.Get(context.Background(), types.NamespacedName{Name: reduceName, Namespace: "default"}, &gotReduce); err != nil {
			t.Fatalf("get reduce: %v", err)
		}
		if gotReduce.Status.Phase != tideprojectv1alpha3.LevelPhaseFailed {
			t.Errorf("reduce phase = %q, want Failed (bare failTidepoolGroup terminal — Rung==\"\" has no seam to escalate)", gotReduce.Status.Phase)
		}
	})
}

// TestGenerateFilterRegenHardFail_ReReconcile_Idempotent proves T-59-13-02:
// two racing reconciles that both observe the SAME pre-escalation
// groupFailed snapshot (the realistic race window before either's patch is
// locally observed by the other) never corrupt the seam or double-release
// the reservation — the resulting state after both calls is the SAME
// single escalation a lone call would have produced.
func TestGenerateFilterRegenHardFail_ReReconcile_Idempotent(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newFilterTestProject("genfilter-hardfail-idempotent-proj")
	targetPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "target-plan-hf-idem", Namespace: "default", UID: types.UID("target-plan-hf-idem-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "some-phase"},
		Status:     tideprojectv1alpha3.PlanStatus{LoopStatus: tideprojectv1alpha3.LoopStatus{Iteration: 1}},
	}
	reduceName := "tide-genfilter-plan-target-plan-hf-idem-uid-regen1"
	reduce := newRungFilterReduceFixture(reduceName, "plan", 1)
	sib0 := newHardFailedRungSibling(reduceName+"-s0", 0, "plan", "target-plan-hf-idem", reduceName)

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPlan, reduce, sib0).
		WithStatusSubresource(targetPlan, reduce, sib0, project).
		Build()

	reservations := budget.NewReservationStore()
	reservations.Reserve(string(reduce.UID), 300)

	r := &TaskReconciler{
		Client: c,
		Scheme: s,
		Deps: TaskReconcilerDeps{
			EnvReader:    newMapEnvReader(),
			Reservations: reservations,
		},
	}

	// Two racing reconciles observing the SAME pre-escalation task snapshot.
	first := reduce.DeepCopy()
	second := reduce.DeepCopy()

	if _, err := r.checkTidepoolReduceReadiness(context.Background(), first, project); err != nil {
		t.Fatalf("checkTidepoolReduceReadiness (1st): %v", err)
	}
	if _, err := r.checkTidepoolReduceReadiness(context.Background(), second, project); err != nil {
		t.Fatalf("checkTidepoolReduceReadiness (2nd): %v", err)
	}

	var gotPlan tideprojectv1alpha3.Plan
	if err := c.Get(context.Background(), types.NamespacedName{Name: "target-plan-hf-idem", Namespace: "default"}, &gotPlan); err != nil {
		t.Fatalf("get target plan: %v", err)
	}
	if gotPlan.Status.Phase != tideprojectv1alpha3.LevelPhaseVerifyHalted {
		t.Errorf("target plan Phase = %q, want %q after both racing reconciles", gotPlan.Status.Phase, tideprojectv1alpha3.LevelPhaseVerifyHalted)
	}
	if gotPlan.Status.LoopStatus.ExitReason != tideprojectv1alpha3.ExitEscalated {
		t.Errorf("target plan LoopStatus.ExitReason = %q, want %q", gotPlan.Status.LoopStatus.ExitReason, tideprojectv1alpha3.ExitEscalated)
	}

	// Exactly one ConditionFailed entry — a double-escalation would surface
	// as a duplicate/corrupted condition set rather than silently.
	failedConds := 0
	for i := range gotPlan.Status.Conditions {
		if gotPlan.Status.Conditions[i].Type == tideprojectv1alpha3.ConditionFailed {
			failedConds++
		}
	}
	if failedConds != 1 {
		t.Errorf("target plan has %d ConditionFailed entries, want exactly 1 (no double-escalation)", failedConds)
	}

	if got := reservations.ReservedFor(string(reduce.UID)); got != 0 {
		t.Errorf("expected the reservation released exactly once (idempotent); ReservedFor = %d", got)
	}
}

// TestGenerateFilterHardFail_PhaseSeam_RequireApproval_ParksReduceAndNeverReparksApprovedSeam
// pins the Phase 59 code review WR-05 fix on the hard-fail entry
// (checkTidepoolReduceReadiness's groupFailed branch): a phase-rung round
// (phase defaults to onExhaustion=requireApproval) whose siblings all
// hard-failed must (a) park the seam AwaitingApproval AND park the reduce —
// never stamp the reduce Failed, which raises a conservative-profile
// FailureHalt that freezes the approval-driven recovery — and (b) once the
// operator resumes the seam, a later reconcile of the still-parked reduce
// must NOT re-park the freshly-approved seam back to AwaitingApproval
// (the re-entry guard on the requireApproval leg).
func TestGenerateFilterHardFail_PhaseSeam_RequireApproval_ParksReduceAndNeverReparksApprovedSeam(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newFilterTestProject("genfilter-hardfail-reqappr-proj")
	targetPhase := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "target-phase-ra", Namespace: "default", UID: types.UID("target-phase-ra-uid")},
	}
	hostPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "host-plan-ra", Namespace: "default", UID: types.UID("host-plan-ra-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "target-phase-ra"},
	}
	reduceName := "tide-genfilter-phase-target-phase-ra-uid"
	reduce := newRungFilterReduceFixture(reduceName, "phase", 1)
	sib0 := newHardFailedRungSibling(reduceName+"-s0", 0, "phase", "host-plan-ra", reduceName)

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPhase, hostPlan, reduce, sib0).
		WithStatusSubresource(targetPhase, reduce, sib0, project).
		Build()

	reservations := budget.NewReservationStore()
	reservations.Reserve(string(reduce.UID), 300) // sentinel — the park must still release the round's slot

	r := &TaskReconciler{
		Client: c,
		Scheme: s,
		Deps: TaskReconcilerDeps{
			EnvReader:    newMapEnvReader(),
			Reservations: reservations,
		},
	}

	gate, err := r.checkTidepoolReduceReadiness(context.Background(), reduce, project)
	if err != nil {
		t.Fatalf("checkTidepoolReduceReadiness (1st): %v", err)
	}
	if !gate.shouldHalt {
		t.Error("checkTidepoolReduceReadiness (1st): shouldHalt = false, want true")
	}

	var gotPhase tideprojectv1alpha3.Phase
	if err := c.Get(context.Background(), types.NamespacedName{Name: "target-phase-ra", Namespace: "default"}, &gotPhase); err != nil {
		t.Fatalf("get target phase: %v", err)
	}
	if gotPhase.Status.Phase != tideprojectv1alpha3.LevelPhaseAwaitingApproval {
		t.Errorf("target phase Phase = %q, want %q (phase default onExhaustion=requireApproval)", gotPhase.Status.Phase, tideprojectv1alpha3.LevelPhaseAwaitingApproval)
	}

	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduceName, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	if gotReduce.Status.Phase == tideprojectv1alpha3.LevelPhaseFailed {
		t.Errorf("reduce phase = Failed, want a park — WR-05: a Failed reduce raises a conservative-profile FailureHalt that blocks the seam's approval-driven recovery")
	}
	pauseCond := meta.FindStatusCondition(gotReduce.Status.Conditions, tideprojectv1alpha3.ConditionWaveOrLevelPaused)
	if pauseCond == nil || pauseCond.Status != metav1.ConditionTrue || pauseCond.Reason != tideprojectv1alpha3.ReasonVerifyExhausted {
		t.Errorf("reduce WaveOrLevelPaused condition = %+v, want True/%s", pauseCond, tideprojectv1alpha3.ReasonVerifyExhausted)
	}
	if got := reservations.ReservedFor(string(reduce.UID)); got != 0 {
		t.Errorf("expected the round's reservation released on the park; ReservedFor = %d", got)
	}

	// Operator resumes the seam (`tide approve` -> consumeApproveAndResume
	// moves the phase off AwaitingApproval). A later reconcile of the parked
	// reduce must NOT undo that approval by re-escalating the seam.
	approvedBase := gotPhase.DeepCopy()
	gotPhase.Status.Phase = tideprojectv1alpha3.LevelPhasePending
	if err := c.Status().Patch(context.Background(), &gotPhase, client.MergeFrom(approvedBase)); err != nil {
		t.Fatalf("patch phase to simulate operator approval: %v", err)
	}

	if _, err := r.checkTidepoolReduceReadiness(context.Background(), &gotReduce, project); err != nil {
		t.Fatalf("checkTidepoolReduceReadiness (2nd, post-approval): %v", err)
	}

	var phaseAfter tideprojectv1alpha3.Phase
	if err := c.Get(context.Background(), types.NamespacedName{Name: "target-phase-ra", Namespace: "default"}, &phaseAfter); err != nil {
		t.Fatalf("get target phase after 2nd reconcile: %v", err)
	}
	if phaseAfter.Status.Phase == tideprojectv1alpha3.LevelPhaseAwaitingApproval {
		t.Errorf("target phase re-parked to AwaitingApproval by the dormant reduce's reconcile — the re-entry guard must hold after operator approval")
	}
}

// ============================================================
// Phase 59 Plan 14 (FAN-04, RESULT.md "Root cause #1"): a generate-and-filter
// round's candidate siblings must not be created until an in-namespace
// prompt-writer Job has staged its own generate-filter/<round>/prompt.md
// onto the project PVC — expandConfigDeclaredTidepool (task_controller.go)
// is the SINGLE funnel that materializes round siblings for ALL THREE
// trigger paths (seam-triggered, config-declared, regeneration), so these
// tests exercise it directly.
//
// roundPromptWriterJobName is a LITERAL mirror of RoundPromptWriterJobNameFor
// — not a call into that (this-plan-added) exported helper — so these tests
// compile against the pre-59-14 binary and can be run RED-first.
// ============================================================

func roundPromptWriterJobName(seedUID types.UID) string {
	return "tide-reporter-roundprompt-" + string(seedUID)
}

// newGenerateFilterRoundSeedFixture builds a config-declared generate-filter
// round's own seed Task — mirrors triggerGenerateFilterRound's/
// triggerFilterRegeneration's own seed shape (hosting_chain.go/tidepool.go):
// Spec.Tidepool{N, Rung, Reduce{Strategy:filter}}, a generate-filter/
// PromptPath, an inline SharedContext candidate prompt, and a real target
// PlanRef.
func newGenerateFilterRoundSeedFixture(name string, n int32, planRef, projectName string) *tideprojectv1alpha3.Task {
	return &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			UID:       types.UID(name + "-uid"),
			Labels:    map[string]string{owner.LabelProject: projectName},
		},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:       planRef,
			PromptPath:    fmt.Sprintf("generate-filter/%s/prompt.md", name),
			SharedContext: "decompose X",
			Tidepool: &tideprojectv1alpha3.TidepoolSpec{
				N:      n,
				Rung:   "plan",
				Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: reduceStrategyFilter, MinSuccess: 1},
			},
		},
	}
}

func newRoundGateTestReconciler(c client.Client, s *runtime.Scheme, reservations *budget.ReservationStore) *TaskReconciler {
	return &TaskReconciler{
		Client: c,
		Scheme: s,
		Deps: TaskReconcilerDeps{
			ReporterImage: "ghcr.io/example/tide-reporter:test",
			EnvReader:     newMapEnvReader(),
			Reservations:  reservations,
		},
	}
}

// TestRoundPromptWriterGate_SeedDoesNotExpandUntilWriterSucceeds reproduces
// the live incident (RESULT.md "Root cause #1", re-confirmed in 59-13's
// lap-3 re-verification): pre-fix, expandConfigDeclaredTidepool creates all
// N siblings immediately, with no writer Job ever dispatched, so a
// candidate's in-pod prompt read races (and loses against) an external actor
// that could never win. Post-fix, the FIRST call creates the writer Job
// carrying --write-round-prompt/--round-task-name and ZERO siblings; only
// after the writer Job Succeeds does a re-drive materialize the siblings.
func TestRoundPromptWriterGate_SeedDoesNotExpandUntilWriterSucceeds(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newFilterTestProject("roundgate-proj")
	targetPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "target-plan-rg", Namespace: "default", UID: types.UID("target-plan-rg-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "some-phase"},
	}
	seed := newGenerateFilterRoundSeedFixture("tide-genfilter-plan-target-plan-rg-uid", 3, "target-plan-rg", project.Name)

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPlan, seed).
		WithStatusSubresource(targetPlan, seed, project).
		Build()

	r := newRoundGateTestReconciler(c, s, budget.NewReservationStore())

	if _, err := r.expandConfigDeclaredTidepool(context.Background(), seed); err != nil {
		t.Fatalf("expandConfigDeclaredTidepool (1st pass): %v", err)
	}

	wantJobName := roundPromptWriterJobName(seed.UID)
	var job batchv1.Job
	if err := c.Get(context.Background(), types.NamespacedName{Name: wantJobName, Namespace: "default"}, &job); err != nil {
		t.Fatalf("get prompt-writer Job %q: %v (want a writer Job created BEFORE any sibling exists)", wantJobName, err)
	}
	args := job.Spec.Template.Spec.Containers[0].Args
	for _, want := range []string{"--write-round-prompt", "--round-task-name=" + seed.Name} {
		var found bool
		for _, a := range args {
			if a == want {
				found = true
			}
		}
		if !found {
			t.Errorf("prompt-writer Job args = %v, want to include %q", args, want)
		}
	}

	for i := range 3 {
		siblingName := fmt.Sprintf("%s-s%d", seed.Name, i)
		if err := c.Get(context.Background(), types.NamespacedName{Name: siblingName, Namespace: "default"}, &tideprojectv1alpha3.Task{}); err == nil {
			t.Errorf("sibling %q exists BEFORE the writer Job Succeeded — the gate is not structural", siblingName)
		}
	}
	var gotSeed tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: seed.Name, Namespace: "default"}, &gotSeed); err != nil {
		t.Fatalf("get seed: %v", err)
	}
	if _, hasGroup := gotSeed.Labels[owner.LabelTidepoolGroup]; hasGroup {
		t.Error("seed carries LabelTidepoolGroup before expansion — want un-expanded while the writer Job is pending")
	}

	// Clear the writer Job's own gate: mark it Succeeded, re-drive.
	markJobComplete(t, c, wantJobName)

	if _, err := r.expandConfigDeclaredTidepool(context.Background(), &gotSeed); err != nil {
		t.Fatalf("expandConfigDeclaredTidepool (2nd pass): %v", err)
	}
	for i := range 3 {
		siblingName := fmt.Sprintf("%s-s%d", seed.Name, i)
		var sib tideprojectv1alpha3.Task
		if err := c.Get(context.Background(), types.NamespacedName{Name: siblingName, Namespace: "default"}, &sib); err != nil {
			t.Errorf("get sibling %q after writer Succeeded: %v (want the gate cleared, siblings materialized)", siblingName, err)
		}
	}
}

// TestRoundPromptWriterGate_WriterFailureEscalatesSeam proves a FAILED
// prompt-writer Job routes the seam through 59-13's SAME onExhaustion path
// (fail-closed) — never a silent park, never APPROVED/Succeeded. The writer
// Job is pre-seeded terminal-Failed directly (isolating this test from the
// first-pass Create behavior TestRoundPromptWriterGate_
// SeedDoesNotExpandUntilWriterSucceeds already covers).
func TestRoundPromptWriterGate_WriterFailureEscalatesSeam(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newFilterTestProject("roundgate-fail-proj")
	targetPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "target-plan-rgf", Namespace: "default", UID: types.UID("target-plan-rgf-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "some-phase"},
	}
	seed := newGenerateFilterRoundSeedFixture("tide-genfilter-plan-target-plan-rgf-uid", 3, "target-plan-rgf", project.Name)
	failedJob := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: roundPromptWriterJobName(seed.UID), Namespace: "default"},
	}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPlan, seed, failedJob).
		WithStatusSubresource(targetPlan, seed, project).
		Build()
	markJobFailed(t, c, failedJob.Name)

	reservations := budget.NewReservationStore()
	reservations.Reserve(string(seed.UID), 300) // non-zero sentinel — proves Release runs

	r := newRoundGateTestReconciler(c, s, reservations)

	if _, err := r.expandConfigDeclaredTidepool(context.Background(), seed); err != nil {
		t.Fatalf("expandConfigDeclaredTidepool: %v", err)
	}

	var gotPlan tideprojectv1alpha3.Plan
	if err := c.Get(context.Background(), types.NamespacedName{Name: "target-plan-rgf", Namespace: "default"}, &gotPlan); err != nil {
		t.Fatalf("get target plan: %v", err)
	}
	if gotPlan.Status.Phase != tideprojectv1alpha3.LevelPhaseVerifyHalted {
		t.Errorf("target plan Phase = %q, want %q (plan-level default onExhaustion=escalate)", gotPlan.Status.Phase, tideprojectv1alpha3.LevelPhaseVerifyHalted)
	}
	if gotPlan.Status.LoopStatus.ExitReason != tideprojectv1alpha3.ExitEscalated {
		t.Errorf("target plan LoopStatus.ExitReason = %q, want %q", gotPlan.Status.LoopStatus.ExitReason, tideprojectv1alpha3.ExitEscalated)
	}
	if gotPlan.Status.Phase == tideprojectv1alpha3.LevelPhaseSucceeded {
		t.Error("target plan Phase = Succeeded, want NEVER on a prompt-write-failure escalation")
	}
	if gotPlan.Status.LoopStatus.ExitReason == tideprojectv1alpha3.ExitApproved {
		t.Error("target plan LoopStatus.ExitReason = approved, want NEVER on a prompt-write-failure escalation")
	}

	var gotSeed tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: seed.Name, Namespace: "default"}, &gotSeed); err != nil {
		t.Fatalf("get seed: %v", err)
	}
	if gotSeed.Status.Phase != tideprojectv1alpha3.LevelPhaseFailed {
		t.Errorf("seed phase = %q, want Failed", gotSeed.Status.Phase)
	}

	for i := range 3 {
		siblingName := fmt.Sprintf("%s-s%d", seed.Name, i)
		if err := c.Get(context.Background(), types.NamespacedName{Name: siblingName, Namespace: "default"}, &tideprojectv1alpha3.Task{}); err == nil {
			t.Errorf("sibling %q exists — want zero siblings on a writer-failure escalation", siblingName)
		}
	}

	if got := reservations.ReservedFor(string(seed.UID)); got != 0 {
		t.Errorf("expected the seed's reservation released; ReservedFor = %d", got)
	}
}

// TestRoundPromptWriterGate_MissingReporterImage_EmitsWarningEvent pins the
// Phase 59 code review WR-04 fix: enabling generate-filter in a deployment
// whose manager has NO reporter image configured parks the round forever
// (fail-safe: zero siblings, zero cost) — but that stall must be
// operationally VISIBLE, not silent. The pending park itself stays (the
// stub/test posture depends on it); what's asserted here is the Warning
// Event naming the missing image, so `kubectl describe`/dashboards surface
// why the seam never progresses.
func TestRoundPromptWriterGate_MissingReporterImage_EmitsWarningEvent(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newFilterTestProject("roundgate-noimg-proj")
	seed := newGenerateFilterRoundSeedFixture("tide-genfilter-plan-noimg-uid", 2, "target-plan-noimg", project.Name)

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, seed).
		WithStatusSubresource(seed, project).
		Build()

	recorder := record.NewFakeRecorder(10)
	r := &TaskReconciler{
		Client: c,
		Scheme: s,
		Deps: TaskReconcilerDeps{
			// ReporterImage deliberately empty — the WR-04 stall posture.
			EnvReader:    newMapEnvReader(),
			Reservations: budget.NewReservationStore(),
			Recorder:     recorder,
		},
	}

	res, outcome, err := r.ensureRoundPromptWritten(context.Background(), seed, project)
	if err != nil {
		t.Fatalf("ensureRoundPromptWritten: %v", err)
	}
	if outcome != promptWritePending {
		t.Errorf("outcome = %v, want promptWritePending (the fail-safe park itself is unchanged)", outcome)
	}
	if res.RequeueAfter <= 0 {
		t.Errorf("RequeueAfter = %v, want a bounded requeue", res.RequeueAfter)
	}

	select {
	case ev := <-recorder.Events:
		if !strings.Contains(ev, corev1.EventTypeWarning) || !strings.Contains(ev, "reporter image") {
			t.Errorf("event = %q, want a Warning naming the missing reporter image", ev)
		}
	default:
		t.Error("no Event emitted — a round stalled on a missing reporter image must be operationally visible, never a silent park (WR-04)")
	}
}

// TestRoundPromptWriterGate_ReReconcileIdempotent proves a re-drive against
// a STILL-PENDING writer Job creates no second Job and no siblings — a
// bounded park, never a guess.
func TestRoundPromptWriterGate_ReReconcileIdempotent(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newFilterTestProject("roundgate-idem-proj")
	targetPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "target-plan-rgi", Namespace: "default", UID: types.UID("target-plan-rgi-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "some-phase"},
	}
	seed := newGenerateFilterRoundSeedFixture("tide-genfilter-plan-target-plan-rgi-uid", 2, "target-plan-rgi", project.Name)

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPlan, seed).
		WithStatusSubresource(targetPlan, seed, project).
		Build()

	r := newRoundGateTestReconciler(c, s, budget.NewReservationStore())

	if _, err := r.expandConfigDeclaredTidepool(context.Background(), seed); err != nil {
		t.Fatalf("expandConfigDeclaredTidepool (1st pass): %v", err)
	}
	var gotSeed tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: seed.Name, Namespace: "default"}, &gotSeed); err != nil {
		t.Fatalf("get seed: %v", err)
	}
	if _, err := r.expandConfigDeclaredTidepool(context.Background(), &gotSeed); err != nil {
		t.Fatalf("expandConfigDeclaredTidepool (2nd pass): %v", err)
	}

	var jobs batchv1.JobList
	if err := c.List(context.Background(), &jobs, client.InNamespace("default")); err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	writerJobs := 0
	for i := range jobs.Items {
		if jobs.Items[i].Name == roundPromptWriterJobName(seed.UID) {
			writerJobs++
		}
	}
	if writerJobs != 1 {
		t.Errorf("got %d prompt-writer Job(s) after two pending reconciles, want exactly 1 (re-drive must not create a second Job)", writerJobs)
	}

	for i := range 2 {
		siblingName := fmt.Sprintf("%s-s%d", seed.Name, i)
		if err := c.Get(context.Background(), types.NamespacedName{Name: siblingName, Namespace: "default"}, &tideprojectv1alpha3.Task{}); err == nil {
			t.Errorf("sibling %q exists after two pending reconciles — want zero siblings until the writer Job Succeeds", siblingName)
		}
	}
}

// assertNonRoundExpandedImmediately asserts a config-declared tidepool
// expanded its N siblings on the FIRST call — no prompt-writer Job, no gate.
func assertNonRoundExpandedImmediately(t *testing.T, c client.Client, reduceName string, n int) {
	t.Helper()
	for i := range n {
		siblingName := fmt.Sprintf("%s-s%d", reduceName, i)
		var sib tideprojectv1alpha3.Task
		if err := c.Get(context.Background(), types.NamespacedName{Name: siblingName, Namespace: "default"}, &sib); err != nil {
			t.Errorf("get sibling %q: %v (want IMMEDIATE expansion, no writer-Job gate)", siblingName, err)
		}
	}
	var jobs batchv1.JobList
	if err := c.List(context.Background(), &jobs, client.InNamespace("default")); err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	for i := range jobs.Items {
		if strings.HasPrefix(jobs.Items[i].Name, "tide-reporter-roundprompt-") {
			t.Errorf("unexpected prompt-writer Job %q for a non-round tidepool", jobs.Items[i].Name)
		}
	}
}

// TestExpandConfigDeclared_NonRoundTidepool_NoWriterGate is the scope guard:
// a NON-round config-declared tidepool (Rung=="" — Phase 56 quorum/judge; OR
// Strategy != filter/tournament carrying a Rung — Phase 57 shadow-pair; OR a
// filter+Rung group whose PromptPath is outside the generate-filter/
// convention) expands its siblings IMMEDIATELY with NO prompt-writer Job and
// NO gate — byte-identical to pre-59-14. Must stay GREEN both before and
// after this plan's fix (expandConfigDeclaredTidepool had no gate of any
// kind pre-fix, and isRoundSeedTask — Phase 61 FAN-05's generalization of
// isGenerateFilterRoundTask — correctly evaluates false for all three
// scenarios post-fix).
func TestExpandConfigDeclared_NonRoundTidepool_NoWriterGate(t *testing.T) {
	newScopeSeed := func(name, planRef, projectName string, tp *tideprojectv1alpha3.TidepoolSpec) *tideprojectv1alpha3.Task {
		return &tideprojectv1alpha3.Task{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: "default",
				UID:       types.UID(name + "-uid"),
				Labels:    map[string]string{owner.LabelProject: projectName},
			},
			Spec: tideprojectv1alpha3.TaskSpec{
				PlanRef:    planRef,
				PromptPath: "envelopes/test/children/" + name + ".json",
				Tidepool:   tp,
			},
		}
	}

	t.Run("Rung empty (Phase 56 quorum/judge)", func(t *testing.T) {
		s := fakeSchemeWithAll(t)
		project := newFilterTestProject("scope-rungempty-proj")
		targetPlan := &tideprojectv1alpha3.Plan{
			ObjectMeta: metav1.ObjectMeta{Name: "scope-plan-1", Namespace: "default", UID: types.UID("scope-plan-1-uid")},
			Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "some-phase"},
		}
		seed := newScopeSeed("reduce-scope-1", "scope-plan-1", project.Name, &tideprojectv1alpha3.TidepoolSpec{
			N: 2, Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: reduceStrategyQuorum, MinSuccess: 1},
		})
		c := fake.NewClientBuilder().WithScheme(s).
			WithObjects(project, targetPlan, seed).
			WithStatusSubresource(targetPlan, seed, project).
			Build()
		r := newRoundGateTestReconciler(c, s, budget.NewReservationStore())
		if _, err := r.expandConfigDeclaredTidepool(context.Background(), seed); err != nil {
			t.Fatalf("expandConfigDeclaredTidepool: %v", err)
		}
		assertNonRoundExpandedImmediately(t, c, seed.Name, 2)
	})

	t.Run("non-filter strategy carrying a Rung (Phase 57 shadow-pair)", func(t *testing.T) {
		s := fakeSchemeWithAll(t)
		project := newFilterTestProject("scope-nonfilter-proj")
		targetPlan := &tideprojectv1alpha3.Plan{
			ObjectMeta: metav1.ObjectMeta{Name: "scope-plan-2", Namespace: "default", UID: types.UID("scope-plan-2-uid")},
			Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "some-phase"},
		}
		seed := newScopeSeed("reduce-scope-2", "scope-plan-2", project.Name, &tideprojectv1alpha3.TidepoolSpec{
			N: 2, Rung: "plan", Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: reduceStrategyQuorum, MinSuccess: 1},
		})
		c := fake.NewClientBuilder().WithScheme(s).
			WithObjects(project, targetPlan, seed).
			WithStatusSubresource(targetPlan, seed, project).
			Build()
		r := newRoundGateTestReconciler(c, s, budget.NewReservationStore())
		if _, err := r.expandConfigDeclaredTidepool(context.Background(), seed); err != nil {
			t.Fatalf("expandConfigDeclaredTidepool: %v", err)
		}
		assertNonRoundExpandedImmediately(t, c, seed.Name, 2)
	})

	t.Run("filter strategy + Rung but PromptPath outside generate-filter/ convention", func(t *testing.T) {
		s := fakeSchemeWithAll(t)
		project := newFilterTestProject("scope-wrongpath-proj")
		targetPlan := &tideprojectv1alpha3.Plan{
			ObjectMeta: metav1.ObjectMeta{Name: "scope-plan-3", Namespace: "default", UID: types.UID("scope-plan-3-uid")},
			Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "some-phase"},
		}
		seed := newScopeSeed("reduce-scope-3", "scope-plan-3", project.Name, &tideprojectv1alpha3.TidepoolSpec{
			N: 2, Rung: "plan", Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: reduceStrategyFilter, MinSuccess: 1},
		})
		c := fake.NewClientBuilder().WithScheme(s).
			WithObjects(project, targetPlan, seed).
			WithStatusSubresource(targetPlan, seed, project).
			Build()
		r := newRoundGateTestReconciler(c, s, budget.NewReservationStore())
		if _, err := r.expandConfigDeclaredTidepool(context.Background(), seed); err != nil {
			t.Fatalf("expandConfigDeclaredTidepool: %v", err)
		}
		assertNonRoundExpandedImmediately(t, c, seed.Name, 2)
	})
}

// ============================================================
// F-70: bounded regeneration decision checkpoint + interrupted-write recovery
// ============================================================

// newRegenRecoveryFixture builds the plan-seam zero-clear shape the D-07
// regeneration tests use: a real target Plan, its reduce CR and two BLOCKED
// rung candidates — the deterministic regen round name derives from the
// seam ("tide-genfilter-plan-<planUID>-regen<i>").
func newRegenRecoveryFixture(projName, planName string) (*tideprojectv1alpha3.Project, *tideprojectv1alpha3.Plan, *tideprojectv1alpha3.Task, *tideprojectv1alpha3.Task, *tideprojectv1alpha3.Task) {
	project := newFilterTestProject(projName)
	targetPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: planName, Namespace: "default", UID: types.UID(planName + "-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "some-phase"},
	}
	base := "tide-genfilter-plan-" + planName + "-uid"
	reduce := newFilterReduceFixture(base, 2)
	sib0 := newRungCandidateFixture(base+"-s0", 0, "plan", planName)
	sib1 := newRungCandidateFixture(base+"-s1", 1, "plan", planName)
	return project, targetPlan, reduce, sib0, sib1
}

func newRegenRecoveryReconciler(c client.Client, s *runtime.Scheme, sibs ...*tideprojectv1alpha3.Task) *TaskReconciler {
	envReader := newMapEnvReader()
	for _, sib := range sibs {
		envReader.SetOut(string(sib.UID), pkgdispatch.EnvelopeOut{
			Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictBlocked, Summary: "below floor"},
		})
	}
	return &TaskReconciler{
		Client: c,
		Scheme: s,
		Deps: TaskReconcilerDeps{
			EnvReader:    envReader,
			Reservations: budget.NewReservationStore(),
		},
	}
}

func reloadFilterRound(t *testing.T, c client.Client, reduce *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project, sibs ...*tideprojectv1alpha3.Task) (*tideprojectv1alpha3.Task, *tideprojectv1alpha3.Project, []tideprojectv1alpha3.Task) {
	t.Helper()
	var freshReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &freshReduce); err != nil {
		t.Fatalf("reload reduce: %v", err)
	}
	var freshProject tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Name: project.Name, Namespace: "default"}, &freshProject); err != nil {
		t.Fatalf("reload project: %v", err)
	}
	siblings := make([]tideprojectv1alpha3.Task, 0, len(sibs))
	for _, sib := range sibs {
		var fresh tideprojectv1alpha3.Task
		if err := c.Get(context.Background(), types.NamespacedName{Name: sib.Name, Namespace: "default"}, &fresh); err != nil {
			t.Fatalf("reload sibling %s: %v", sib.Name, err)
		}
		siblings = append(siblings, fresh)
	}
	return &freshReduce, &freshProject, siblings
}

func assertRegenRecovered(t *testing.T, c client.Client, planName, roundName string) {
	t.Helper()
	var gotSeed tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: roundName, Namespace: "default"}, &gotSeed); err != nil {
		t.Fatalf("recovered regen seed %q: %v", roundName, err)
	}
	var gotPlan tideprojectv1alpha3.Plan
	if err := c.Get(context.Background(), types.NamespacedName{Name: planName, Namespace: "default"}, &gotPlan); err != nil {
		t.Fatalf("get plan: %v", err)
	}
	if gotPlan.Status.LoopStatus.Iteration != 1 {
		t.Errorf("plan LoopStatus.Iteration = %d, want exactly 1 — recovery must never spend a second iteration", gotPlan.Status.LoopStatus.Iteration)
	}
	if gotPlan.Status.LoopStatus.ExitReason != "" {
		t.Errorf("plan LoopStatus.ExitReason = %q, want empty — an interrupted regeneration must recover, never exhaust", gotPlan.Status.LoopStatus.ExitReason)
	}
	var seedList tideprojectv1alpha3.TaskList
	if err := c.List(context.Background(), &seedList, client.InNamespace("default")); err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	for i := range seedList.Items {
		if strings.Contains(seedList.Items[i].Name, "regen2") {
			t.Errorf("unexpected second regeneration round %q — recovery replays the recorded round, never a fresh lap", seedList.Items[i].Name)
		}
	}
}

func assertReduceParkedRegenerating(t *testing.T, c client.Client, reduceName string) {
	t.Helper()
	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduceName, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	if gotReduce.Status.Phase != tideprojectv1alpha3.LevelPhasePending {
		t.Errorf("reduce phase = %q, want Pending (parked for the regeneration round)", gotReduce.Status.Phase)
	}
	cond := meta.FindStatusCondition(gotReduce.Status.Conditions, tideprojectv1alpha3.ConditionReconciling)
	if cond == nil || cond.Reason != tideprojectv1alpha3.ReasonAwaitingDispatch {
		t.Errorf("reduce park condition = %+v, want ConditionReconciling/ReasonAwaitingDispatch", cond)
	}
}

// TestGenerateFilterZeroClear_InterruptedSeedCreate_ReplaysRecordedRound is
// the core F-70 reproduction: the manager crashes after the seam iteration
// advanced but before the regen seed exists — the next reconcile must REPLAY
// the recorded regeneration decision (create the same round, park the
// reduce), never route the already-advanced iteration to exhaustion and never
// hold forever.
func TestGenerateFilterZeroClear_InterruptedSeedCreate_ReplaysRecordedRound(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project, targetPlan, reduce, sib0, sib1 := newRegenRecoveryFixture("genfilter-int-seed-proj", "int-seed-plan")
	failSeed := true
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPlan, reduce, sib0, sib1).
		WithStatusSubresource(targetPlan, reduce, sib0, sib1, project).
		WithInterceptorFuncs(interceptor.Funcs{
			Create: func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
				if task, ok := obj.(*tideprojectv1alpha3.Task); ok && strings.HasSuffix(task.Name, "-regen1") && failSeed {
					failSeed = false
					return apierrors.NewInternalError(errors.New("injected seed create failure"))
				}
				return cl.Create(ctx, obj, opts...)
			},
		}).Build()
	r := newRegenRecoveryReconciler(c, s, sib0, sib1)
	siblings := []tideprojectv1alpha3.Task{*sib0, *sib1}

	if _, err := r.handleTidepoolFilterCompletion(context.Background(), reduce, project, siblings); err == nil {
		t.Fatal("first call: want the injected seed-create failure to surface, got nil")
	}

	freshReduce, freshProject, freshSiblings := reloadFilterRound(t, c, reduce, project, sib0, sib1)
	gate, err := r.handleTidepoolFilterCompletion(context.Background(), freshReduce, freshProject, freshSiblings)
	if err != nil {
		t.Fatalf("second call (recovery): %v", err)
	}
	if !gate.shouldHalt {
		t.Error("recovery: shouldHalt = false, want true")
	}
	assertRegenRecovered(t, c, "int-seed-plan", "tide-genfilter-plan-int-seed-plan-uid-regen1")
	assertReduceParkedRegenerating(t, c, reduce.Name)
}

// TestGenerateFilterZeroClear_InterruptedSeamAdvance_DecisionPersistsFirst
// pins the checkpoint ordering: the regeneration decision must be durable on
// the reduce BEFORE the seam iteration advances, so an interruption between
// them replays the SAME round with exactly one iteration spent.
func TestGenerateFilterZeroClear_InterruptedSeamAdvance_DecisionPersistsFirst(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project, targetPlan, reduce, sib0, sib1 := newRegenRecoveryFixture("genfilter-int-seam-proj", "int-seam-plan")
	failSeam := true
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPlan, reduce, sib0, sib1).
		WithStatusSubresource(targetPlan, reduce, sib0, sib1, project).
		WithInterceptorFuncs(interceptor.Funcs{
			SubResourcePatch: func(ctx context.Context, cl client.Client, subResourceName string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
				if _, ok := obj.(*tideprojectv1alpha3.Plan); ok && failSeam {
					failSeam = false
					return apierrors.NewInternalError(errors.New("injected seam patch failure"))
				}
				return cl.SubResource(subResourceName).Patch(ctx, obj, patch, opts...)
			},
		}).Build()
	r := newRegenRecoveryReconciler(c, s, sib0, sib1)
	siblings := []tideprojectv1alpha3.Task{*sib0, *sib1}

	if _, err := r.handleTidepoolFilterCompletion(context.Background(), reduce, project, siblings); err == nil {
		t.Fatal("first call: want the injected seam-patch failure to surface, got nil")
	}

	var heldReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &heldReduce); err != nil {
		t.Fatalf("get reduce after interruption: %v", err)
	}
	if heldReduce.Annotations[filterRegenDecisionAnnotation] == "" {
		t.Error("regeneration decision was not durable before the seam iteration patch (F-70 checkpoint ordering)")
	}
	var heldPlan tideprojectv1alpha3.Plan
	if err := c.Get(context.Background(), types.NamespacedName{Name: "int-seam-plan", Namespace: "default"}, &heldPlan); err != nil {
		t.Fatalf("get plan after interruption: %v", err)
	}
	if heldPlan.Status.LoopStatus.Iteration != 0 {
		t.Fatalf("plan iteration advanced to %d despite the injected seam-patch failure", heldPlan.Status.LoopStatus.Iteration)
	}

	freshReduce, freshProject, freshSiblings := reloadFilterRound(t, c, reduce, project, sib0, sib1)
	if _, err := r.handleTidepoolFilterCompletion(context.Background(), freshReduce, freshProject, freshSiblings); err != nil {
		t.Fatalf("second call (recovery): %v", err)
	}
	assertRegenRecovered(t, c, "int-seam-plan", "tide-genfilter-plan-int-seam-plan-uid-regen1")
	assertReduceParkedRegenerating(t, c, reduce.Name)
}

// TestGenerateFilterZeroClear_InterruptedExhaustion_ReplaysExhaustDecision
// proves the checkpoint records the EXHAUST branch too: a crash between the
// settled marker and the seam escalation must replay the recorded exhaustion
// on the next reconcile — never a fresh regeneration lap, never a permanent
// hold.
func TestGenerateFilterZeroClear_InterruptedExhaustion_ReplaysExhaustDecision(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project, targetPlan, reduce, sib0, sib1 := newRegenRecoveryFixture("genfilter-int-exhaust-proj", "int-exhaust-plan")
	targetPlan.Status.LoopStatus.Iteration = 1 // the one bounded lap already spent
	failSeam := true
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPlan, reduce, sib0, sib1).
		WithStatusSubresource(targetPlan, reduce, sib0, sib1, project).
		WithInterceptorFuncs(interceptor.Funcs{
			SubResourcePatch: func(ctx context.Context, cl client.Client, subResourceName string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
				if _, ok := obj.(*tideprojectv1alpha3.Plan); ok && failSeam {
					failSeam = false
					return apierrors.NewInternalError(errors.New("injected escalation patch failure"))
				}
				return cl.SubResource(subResourceName).Patch(ctx, obj, patch, opts...)
			},
		}).Build()
	r := newRegenRecoveryReconciler(c, s, sib0, sib1)
	siblings := []tideprojectv1alpha3.Task{*sib0, *sib1}

	if _, err := r.handleTidepoolFilterCompletion(context.Background(), reduce, project, siblings); err == nil {
		t.Fatal("first call: want the injected escalation failure to surface, got nil")
	}

	freshReduce, freshProject, freshSiblings := reloadFilterRound(t, c, reduce, project, sib0, sib1)
	if _, err := r.handleTidepoolFilterCompletion(context.Background(), freshReduce, freshProject, freshSiblings); err != nil {
		t.Fatalf("second call (recovery): %v", err)
	}

	var gotPlan tideprojectv1alpha3.Plan
	if err := c.Get(context.Background(), types.NamespacedName{Name: "int-exhaust-plan", Namespace: "default"}, &gotPlan); err != nil {
		t.Fatalf("get plan: %v", err)
	}
	if gotPlan.Status.Phase != tideprojectv1alpha3.LevelPhaseVerifyHalted || gotPlan.Status.LoopStatus.ExitReason != tideprojectv1alpha3.ExitEscalated {
		t.Errorf("plan phase/exit = %q/%q, want VerifyHalted/Escalated (recovered exhaustion)", gotPlan.Status.Phase, gotPlan.Status.LoopStatus.ExitReason)
	}
	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	if gotReduce.Status.Phase != tideprojectv1alpha3.LevelPhaseFailed {
		t.Errorf("reduce phase = %q, want Failed (recovered exhaustion terminal)", gotReduce.Status.Phase)
	}
	var seedList tideprojectv1alpha3.TaskList
	if err := c.List(context.Background(), &seedList, client.InNamespace("default")); err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	for i := range seedList.Items {
		if strings.Contains(seedList.Items[i].Name, "-regen") {
			t.Errorf("unexpected regeneration round %q after a recorded exhaust decision", seedList.Items[i].Name)
		}
	}
}

// TestGenerateFilterZeroClear_LegacyAdvancedIteration_NoCheckpoint_StaysHeld
// pins the fail-closed posture for genuinely ambiguous legacy evidence: a
// settled reduce with an already-advanced seam iteration, no decision
// checkpoint and no regen seed cannot distinguish an interrupted legacy
// regeneration from an interrupted exhaustion — it must hold, never guess.
func TestGenerateFilterZeroClear_LegacyAdvancedIteration_NoCheckpoint_StaysHeld(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project, targetPlan, reduce, sib0, sib1 := newRegenRecoveryFixture("genfilter-legacy-hold-proj", "legacy-hold-plan")
	targetPlan.Status.LoopStatus.Iteration = 1
	reduce.Status.TidepoolWinnerSettledUID = string(reduce.UID) + "-0"
	reduce.Status.ReduceRolledUpUID = "tide-reduce-" + string(reduce.UID) + "-0"
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPlan, reduce, sib0, sib1).
		WithStatusSubresource(targetPlan, reduce, sib0, sib1, project).
		Build()
	r := newRegenRecoveryReconciler(c, s, sib0, sib1)
	siblings := []tideprojectv1alpha3.Task{*sib0, *sib1}

	gate, err := r.handleTidepoolFilterCompletion(context.Background(), reduce, project, siblings)
	if err != nil {
		t.Fatalf("handleTidepoolFilterCompletion: %v", err)
	}
	if !gate.shouldHalt {
		t.Error("ambiguous legacy state: shouldHalt = false, want true (fail-closed hold)")
	}
	var gotPlan tideprojectv1alpha3.Plan
	if err := c.Get(context.Background(), types.NamespacedName{Name: "legacy-hold-plan", Namespace: "default"}, &gotPlan); err != nil {
		t.Fatalf("get plan: %v", err)
	}
	if gotPlan.Status.LoopStatus.ExitReason != "" || gotPlan.Status.LoopStatus.Iteration != 1 {
		t.Errorf("plan exit/iteration = %q/%d, want \"\"/1 — the hold must not guess a branch", gotPlan.Status.LoopStatus.ExitReason, gotPlan.Status.LoopStatus.Iteration)
	}
	var seedList tideprojectv1alpha3.TaskList
	if err := c.List(context.Background(), &seedList, client.InNamespace("default")); err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	for i := range seedList.Items {
		if strings.Contains(seedList.Items[i].Name, "-regen") {
			t.Errorf("hold created regeneration round %q", seedList.Items[i].Name)
		}
	}
}

// TestGenerateFilterZeroClear_LegacySeedExists_AdoptsAndParks covers the
// legacy interruption whose regeneration round DEMONSTRABLY exists: the
// exact "-regen<iteration>" seed owned by the seam is unambiguous evidence
// of the taken branch, so recovery adopts it — reconstructing the decision
// checkpoint and parking the reduce — instead of holding forever.
func TestGenerateFilterZeroClear_LegacySeedExists_AdoptsAndParks(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project, targetPlan, reduce, sib0, sib1 := newRegenRecoveryFixture("genfilter-legacy-adopt-proj", "legacy-adopt-plan")
	targetPlan.Status.LoopStatus.Iteration = 1
	reduce.Status.TidepoolWinnerSettledUID = string(reduce.UID) + "-0"
	reduce.Status.ReduceRolledUpUID = "tide-reduce-" + string(reduce.UID) + "-0"
	seed := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "tide-genfilter-plan-legacy-adopt-plan-uid-regen1", Namespace: "default", UID: types.UID("legacy-seed-uid")},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef: "legacy-adopt-plan",
			Tidepool: &tideprojectv1alpha3.TidepoolSpec{
				N: 2, Rung: "plan",
				Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: reduceStrategyFilter, MinSuccess: 1},
			},
		},
	}
	if err := owner.EnsureOwnerRef(seed, targetPlan, s); err != nil {
		t.Fatalf("owner ref on legacy seed: %v", err)
	}
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPlan, reduce, sib0, sib1, seed).
		WithStatusSubresource(targetPlan, reduce, sib0, sib1, project).
		Build()
	r := newRegenRecoveryReconciler(c, s, sib0, sib1)
	siblings := []tideprojectv1alpha3.Task{*sib0, *sib1}

	gate, err := r.handleTidepoolFilterCompletion(context.Background(), reduce, project, siblings)
	if err != nil {
		t.Fatalf("handleTidepoolFilterCompletion: %v", err)
	}
	if !gate.shouldHalt {
		t.Error("adoption: shouldHalt = false, want true")
	}
	assertReduceParkedRegenerating(t, c, reduce.Name)
	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	if gotReduce.Annotations[filterRegenDecisionAnnotation] == "" {
		t.Error("adoption must reconstruct the decision checkpoint from the existing round")
	}
	var gotPlan tideprojectv1alpha3.Plan
	if err := c.Get(context.Background(), types.NamespacedName{Name: "legacy-adopt-plan", Namespace: "default"}, &gotPlan); err != nil {
		t.Fatalf("get plan: %v", err)
	}
	if gotPlan.Status.LoopStatus.Iteration != 1 {
		t.Errorf("plan iteration = %d, want 1 unchanged (adoption never spends another lap)", gotPlan.Status.LoopStatus.Iteration)
	}
}
