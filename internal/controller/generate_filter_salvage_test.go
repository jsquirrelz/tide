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

// generate_filter_salvage_test.go — Phase 59 Plan 10 (FAN-04 D-09..D-11)
// coverage, plus Phase 61 Plan 06 (FAN-05 D-07/D-08) tournament coverage:
//
//	Task 1: buildSalvageRecord — pure, deterministic, size-bounded record
//	assembly (no client, no I/O).
//	Task 2: stageAndPruneGenerateFilterRound — the stage-then-prune
//	round-close state machine (fake client + mapEnvReader).
//	Phase 61 Task 1: buildSalvageRecord's tournament branch (BlockerCount +
//	MergeProvenance) + buildTournamentMergeProvenance (pure).
//	Phase 61 Task 2: stageAndPruneTournamentRound — the tournament shape's
//	OWN stage-then-prune state machine (prune ALL bracket branches).
package controller

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

// ============================================================
// Task 1: buildSalvageRecord (pure function, no client)
// ============================================================

// salvageSibling builds a Succeeded generate-and-filter candidate carrying
// owner.LabelTidepoolIndex, mirroring tidepool_filter_test.go's filterSibling
// but with a UID (buildSalvageRecord derives the branch ref from it).
func salvageSibling(name, uid string, index int) tideprojectv1alpha3.Task {
	return tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:   name,
			UID:    types.UID(uid),
			Labels: map[string]string{owner.LabelTidepoolIndex: strconv.Itoa(index)},
		},
		Status: tideprojectv1alpha3.TaskStatus{Phase: tideprojectv1alpha3.LevelPhaseSucceeded},
	}
}

// TestGenerateFilterSalvage_BuildRecord_AllNCandidates_WinnerFlagged pins
// the plan's own literal acceptance criterion: an N=3 round's record has 3
// candidate entries, exactly one flagged winner, each carrying branch +
// verdict + children + score.
func TestGenerateFilterSalvage_BuildRecord_AllNCandidates_WinnerFlagged(t *testing.T) {
	s0 := salvageSibling("s0", "uid-s0", 0)
	s1 := salvageSibling("s1", "uid-s1", 1)
	s2 := salvageSibling("s2", "uid-s2", 2)
	siblings := []tideprojectv1alpha3.Task{s0, s1, s2}

	decisions := map[string]pkgdispatch.GateDecision{
		"s0": {Verdict: pkgdispatch.VerdictRepairable, Summary: "close but no cigar", Findings: otherFindings(2)},
		"s1": {Verdict: pkgdispatch.VerdictApproved, Summary: "clean"},
		"s2": {Verdict: pkgdispatch.VerdictBlocked, Summary: "broken"},
	}
	childCRDs := map[string][]pkgdispatch.ChildCRDSpec{
		"s0": {{Kind: "Task", Name: "t1"}},
		"s1": {{Kind: "Task", Name: "t1"}, {Kind: "Task", Name: "t2"}},
	}
	recoverable := map[string]bool{"s0": true, "s1": true, "s2": true}

	rec := buildSalvageRecord("my-round", "plan", siblings, decisions, childCRDs, recoverable, &s1, nil)

	if rec.APIVersion == "" || rec.Kind == "" {
		t.Fatalf("record missing apiVersion/kind: %+v", rec)
	}
	if len(rec.Candidates) != 3 {
		t.Fatalf("candidate count = %d, want 3", len(rec.Candidates))
	}

	winners := 0
	bySibling := make(map[string]SalvageCandidate, 3)
	for _, c := range rec.Candidates {
		bySibling[c.Sibling] = c
		if c.Winner {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("winner-flagged candidates = %d, want exactly 1 (got=%+v)", winners, rec.Candidates)
	}
	if !bySibling["s1"].Winner {
		t.Errorf("s1 (the winner) not flagged: %+v", bySibling["s1"])
	}

	for _, name := range []string{"s0", "s1", "s2"} {
		c, ok := bySibling[name]
		if !ok {
			t.Fatalf("candidate %q missing from record", name)
		}
		wantBranch := pkggit.TaskBranchName("uid-" + name)
		if c.Branch != wantBranch {
			t.Errorf("candidate %q branch = %q, want %q", name, c.Branch, wantBranch)
		}
		if c.Verdict == "" {
			t.Errorf("candidate %q verdict is empty", name)
		}
	}
	if len(bySibling["s1"].ChildCRDs) != 2 {
		t.Errorf("s1 childCRDs = %d, want 2", len(bySibling["s1"].ChildCRDs))
	}
	if bySibling["s0"].Score <= bySibling["s1"].Score {
		t.Errorf("s0 (2 findings) score=%d should exceed s1 (clean) score=%d", bySibling["s0"].Score, bySibling["s1"].Score)
	}

	// Deterministic ordering: sorted by index.
	for i, c := range rec.Candidates {
		if c.Index != i {
			t.Errorf("Candidates[%d].Index = %d, want %d (must sort by index)", i, c.Index, i)
		}
	}
}

// TestGenerateFilterSalvage_BuildRecord_MissingDecision_FailClosedBlocked
// proves a sibling that never landed a filter-verifier decision (e.g. it
// Failed before verification) is still recorded (D-10: ALL N, never a
// winner-only summary) with the fail-closed VerdictBlocked default.
func TestGenerateFilterSalvage_BuildRecord_MissingDecision_FailClosedBlocked(t *testing.T) {
	s0 := salvageSibling("s0", "uid-s0", 0)
	siblings := []tideprojectv1alpha3.Task{s0}

	rec := buildSalvageRecord("my-round", "plan", siblings, map[string]pkgdispatch.GateDecision{},
		map[string][]pkgdispatch.ChildCRDSpec{}, map[string]bool{"s0": true}, nil, nil)

	if len(rec.Candidates) != 1 {
		t.Fatalf("candidate count = %d, want 1", len(rec.Candidates))
	}
	if rec.Candidates[0].Verdict != pkgdispatch.VerdictBlocked {
		t.Errorf("Verdict = %q, want %q (fail-closed default for a never-landed decision)", rec.Candidates[0].Verdict, pkgdispatch.VerdictBlocked)
	}
}

// TestGenerateFilterSalvage_BuildRecord_SizeBounded proves per-candidate
// content is size-bounded: an oversized Findings slice is capped, and an
// oversized Summary string is truncated.
func TestGenerateFilterSalvage_BuildRecord_SizeBounded(t *testing.T) {
	s0 := salvageSibling("s0", "uid-s0", 0)
	siblings := []tideprojectv1alpha3.Task{s0}

	longSummary := strings.Repeat("x", salvageMaxTextLen*2)
	manyFindings := otherFindings(salvageMaxFindingsPerCandidate * 2)
	manyChildren := make([]pkgdispatch.ChildCRDSpec, salvageMaxChildCRDsPerCandidate*2)
	for i := range manyChildren {
		manyChildren[i] = pkgdispatch.ChildCRDSpec{Kind: "Task", Name: "t"}
	}

	decisions := map[string]pkgdispatch.GateDecision{
		"s0": {Verdict: pkgdispatch.VerdictApproved, Summary: longSummary, Findings: manyFindings},
	}
	childCRDs := map[string][]pkgdispatch.ChildCRDSpec{"s0": manyChildren}

	rec := buildSalvageRecord("my-round", "plan", siblings, decisions, childCRDs, map[string]bool{"s0": true}, nil, nil)

	c := rec.Candidates[0]
	if len(c.Summary) > salvageMaxTextLen+len("...[truncated]") {
		t.Errorf("Summary length = %d, want bounded near %d", len(c.Summary), salvageMaxTextLen)
	}
	if len(c.Findings) != salvageMaxFindingsPerCandidate {
		t.Errorf("Findings count = %d, want capped at %d", len(c.Findings), salvageMaxFindingsPerCandidate)
	}
	if len(c.ChildCRDs) != salvageMaxChildCRDsPerCandidate {
		t.Errorf("ChildCRDs count = %d, want capped at %d", len(c.ChildCRDs), salvageMaxChildCRDsPerCandidate)
	}
}

// ============================================================
// Task 2: stageAndPruneGenerateFilterRound (fake client + mapEnvReader)
// ============================================================

// TestSalvageStageThenPrune_NonWinnerBranches_ExcludesWinner proves the D-11
// deletion set is exactly siblings-minus-winner: the winner's own branch is
// NEVER in the set, and every other sibling's branch IS.
func TestSalvageStageThenPrune_NonWinnerBranches_ExcludesWinner(t *testing.T) {
	s0 := salvageSibling("s0", "uid-s0", 0)
	s1 := salvageSibling("s1", "uid-s1", 1)
	s2 := salvageSibling("s2", "uid-s2", 2)
	siblings := []tideprojectv1alpha3.Task{s0, s1, s2}

	got := nonWinnerBranches(siblings, &s1)

	if len(got) != 2 {
		t.Fatalf("deletion set = %v, want exactly 2 branches (siblings minus winner)", got)
	}
	winnerBranch := pkggit.TaskBranchName("uid-s1")
	for _, b := range got {
		if b == winnerBranch {
			t.Fatalf("deletion set %v must NEVER include the winner's own branch %q", got, winnerBranch)
		}
	}
	for _, name := range []string{"s0", "s2"} {
		want := pkggit.TaskBranchName("uid-" + name)
		found := false
		for _, b := range got {
			if b == want {
				found = true
			}
		}
		if !found {
			t.Errorf("deletion set %v missing loser branch %q", got, want)
		}
	}
}

// TestSalvageStageThenPrune_NonWinnerBranches_ScopedToInputSiblingsOnly
// proves the deletion set is derived ONLY from the siblings slice the
// caller passes (already scoped to this round's own LabelTidepoolGroup by
// listTidepoolSiblings upstream) — never a broader scan. A sibling from a
// different round is simply never in the input, so it can never appear in
// the output.
func TestSalvageStageThenPrune_NonWinnerBranches_ScopedToInputSiblingsOnly(t *testing.T) {
	roundSiblings := []tideprojectv1alpha3.Task{salvageSibling("s0", "uid-s0", 0)}
	foreignBranch := pkggit.TaskBranchName("uid-foreign")

	got := nonWinnerBranches(roundSiblings, nil)

	for _, b := range got {
		if b == foreignBranch {
			t.Fatalf("deletion set %v must never contain a branch outside the round's own sibling set", got)
		}
	}
	if len(got) != 1 || got[0] != pkggit.TaskBranchName("uid-s0") {
		t.Errorf("deletion set = %v, want exactly [%s]", got, pkggit.TaskBranchName("uid-s0"))
	}
}

// salvageTestProject returns a git-configured, run-branch-provisioned
// Project — mirrors artifactTestProject but with its own identity so
// Plan 10's tests don't collide with Plan 06's fixtures in shared test runs.
func salvageTestProject(name string) *tideprojectv1alpha3.Project {
	p := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", UID: types.UID(name + "-uid")},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
			Git:            &tideprojectv1alpha3.GitConfig{RepoURL: "https://example.com/repo.git"},
		},
	}
	p.Status.Phase = tideprojectv1alpha3.PhaseRunning
	p.Status.Git.BranchName = "tide/run-" + name
	return p
}

func newSalvageTestReconciler(c client.Client, s *runtime.Scheme, envReader *mapEnvReader) *TaskReconciler {
	return &TaskReconciler{
		Client: c,
		Scheme: s,
		Deps: TaskReconcilerDeps{
			EnvReader:     envReader,
			TidePushImage: "tide-push:test",
			Recorder:      record.NewFakeRecorder(50),
		},
	}
}

// jobArgs joins a Job's subagent container args for substring assertions.
func jobArgs(t *testing.T, job *batchv1.Job) string {
	t.Helper()
	if len(job.Spec.Template.Spec.Containers) == 0 {
		t.Fatalf("job %s has no containers", job.Name)
	}
	return strings.Join(job.Spec.Template.Spec.Containers[0].Args, " ")
}

// TestSalvageStageThenPrune_DispatchesStageJobFirst proves round close
// dispatches the salvage-record stage Job BEFORE any prune Job exists, and
// that the stage Job carries the round summary entry plus every candidate's
// own round/<name>/candidate-<i> entry.
func TestSalvageStageThenPrune_DispatchesStageJobFirst(t *testing.T) {
	withWorkspacesRoot(t) // writable temp PVC root so stageSalvageRecordMarkdown's write succeeds deterministically
	s := fakeSchemeWithAll(t)
	project := salvageTestProject("stage-first-proj")
	reduce := newFilterReduceFixture("reduce-stage-first", 2)
	sib0 := newFilterCandidateFixture("reduce-stage-first-s0", 0)
	sib1 := newFilterCandidateFixture("reduce-stage-first-s1", 1)

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, reduce, sib0, sib1).
		WithStatusSubresource(reduce).
		Build()

	envReader := newMapEnvReader()
	r := newSalvageTestReconciler(c, s, envReader)
	siblings := []tideprojectv1alpha3.Task{*sib0, *sib1}
	decisions := map[string]pkgdispatch.GateDecision{
		"reduce-stage-first-s0": {Verdict: pkgdispatch.VerdictApproved},
		"reduce-stage-first-s1": {Verdict: pkgdispatch.VerdictRepairable, Findings: otherFindings(1)},
	}

	proceed, gate, err := r.stageAndPruneGenerateFilterRound(context.Background(), reduce, sib0, siblings, decisions, project)
	if err != nil {
		t.Fatalf("stageAndPruneGenerateFilterRound: %v", err)
	}
	if proceed {
		t.Fatal("proceed = true, want false (must park while the stage Job dispatches)")
	}
	if !gate.shouldHalt || gate.result.RequeueAfter == 0 {
		t.Errorf("gate result = %+v, want a bounded requeue park", gate)
	}

	var stageJob batchv1.Job
	if err := c.Get(context.Background(), types.NamespacedName{Name: generateFilterStageJobName(string(reduce.UID)), Namespace: "default"}, &stageJob); err != nil {
		t.Fatalf("expected stage job created: %v", err)
	}
	args := jobArgs(t, &stageJob)
	if !strings.Contains(args, "--stage-envelopes=") {
		t.Fatalf("stage job args missing --stage-envelopes: %s", args)
	}
	if !strings.Contains(args, "reduce-stage-first-uid:round/reduce-stage-first") {
		t.Errorf("stage job args missing the round summary entry; got: %s", args)
	}
	if !strings.Contains(args, "round/reduce-stage-first/candidate-0") || !strings.Contains(args, "round/reduce-stage-first/candidate-1") {
		t.Errorf("stage job args missing per-candidate entries; got: %s", args)
	}
	if strings.Contains(args, "--delete-branches=") {
		t.Errorf("stage job must never carry --delete-branches (T-59-10-01); got: %s", args)
	}

	var pruneJob batchv1.Job
	if err := c.Get(context.Background(), types.NamespacedName{Name: generateFilterPruneJobName(string(reduce.UID)), Namespace: "default"}, &pruneJob); err == nil {
		t.Fatal("prune job must NOT exist before the stage job has landed")
	}
}

// TestBuildGenerateFilterPushJob_OwnerRefErrorPropagates pins the Phase 59
// code review WR-07 fix: the reduce-owner re-stamp's error must be
// RETURNED, never discarded — a push Job created with no controller owner
// would silently escape garbage collection on reduce deletion. A
// cross-namespace reduce triggers owner.EnsureOwnerRef's forbidden-ref
// error deterministically; the happy path additionally asserts the
// returned Job really is controller-owned by the reduce.
func TestBuildGenerateFilterPushJob_OwnerRefErrorPropagates(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := salvageTestProject("ownerref-proj")
	r := newSalvageTestReconciler(fake.NewClientBuilder().WithScheme(s).Build(), s, newMapEnvReader())

	t.Run("cross-namespace re-stamp error is returned", func(t *testing.T) {
		reduce := newFilterReduceFixture("reduce-ownerref-x", 1)
		reduce.Namespace = "other-namespace" // job lands in the project's namespace — forbidden owner ref
		job, err := r.buildGenerateFilterPushJob(project, reduce, "job-x", "msg", nil, nil)
		if err == nil {
			t.Fatalf("buildGenerateFilterPushJob = nil error, want the EnsureOwnerRef failure propagated (WR-07); job=%v", job)
		}
	})

	t.Run("happy path stamps the reduce as controller owner", func(t *testing.T) {
		reduce := newFilterReduceFixture("reduce-ownerref-ok", 1)
		job, err := r.buildGenerateFilterPushJob(project, reduce, "job-ok", "msg", nil, nil)
		if err != nil {
			t.Fatalf("buildGenerateFilterPushJob: %v", err)
		}
		owned := false
		for _, ref := range job.OwnerReferences {
			if ref.UID == reduce.UID && ref.Controller != nil && *ref.Controller {
				owned = true
			}
		}
		if !owned {
			t.Errorf("job owner refs = %+v, want a controller ref to the reduce (cascade GC contract)", job.OwnerReferences)
		}
	})
}

// TestSalvageStageThenPrune_SummaryWriteFailure_OmitsSummaryEntry_KeepsCandidates
// proves the round-summary entry is fail-closed exactly like an unrecoverable
// candidate (mirrors ensureRoundEntries' own doctrine): when
// stageSalvageRecordMarkdown's write fails (workspacesRoot left at its
// unwritable production default in this test), the stage Job is STILL
// dispatched with the per-candidate entries, but WITHOUT a round-summary
// entry that would otherwise reference an existing-but-empty envelope dir —
// which would hard-fail tide-push's stageEnvelopeArtifacts glob for the
// WHOLE cumulative push.
func TestSalvageStageThenPrune_SummaryWriteFailure_OmitsSummaryEntry_KeepsCandidates(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := salvageTestProject("stage-write-fail-proj")
	reduce := newFilterReduceFixture("reduce-stage-write-fail", 1)
	sib0 := newFilterCandidateFixture("reduce-stage-write-fail-s0", 0)

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, reduce, sib0).
		WithStatusSubresource(reduce).
		Build()

	r := newSalvageTestReconciler(c, s, newMapEnvReader())
	siblings := []tideprojectv1alpha3.Task{*sib0}

	// workspacesRoot deliberately left at its package-level default
	// ("/workspaces", unwritable in this sandbox/CI environment) so
	// stageSalvageRecordMarkdown's write genuinely fails.
	proceed, _, err := r.stageAndPruneGenerateFilterRound(context.Background(), reduce, sib0, siblings, map[string]pkgdispatch.GateDecision{}, project)
	if err != nil {
		t.Fatalf("stageAndPruneGenerateFilterRound: %v", err)
	}
	if proceed {
		t.Fatal("proceed = true, want false (still parks to dispatch the stage job)")
	}

	var stageJob batchv1.Job
	if err := c.Get(context.Background(), types.NamespacedName{Name: generateFilterStageJobName(string(reduce.UID)), Namespace: "default"}, &stageJob); err != nil {
		t.Fatalf("expected stage job created: %v", err)
	}
	args := jobArgs(t, &stageJob)
	if strings.Contains(args, "reduce-stage-write-fail-uid:round/reduce-stage-write-fail,") ||
		strings.HasSuffix(args, "round/reduce-stage-write-fail") {
		t.Errorf("stage job args must NOT reference the round-summary entry when its write failed; got: %s", args)
	}
	if !strings.Contains(args, "round/reduce-stage-write-fail/candidate-0") {
		t.Errorf("stage job args missing the per-candidate entry (must proceed independently of the summary write); got: %s", args)
	}
}

// TestSalvageStageThenPrune_StageFailure_AbortsBeforePrune proves T-59-10-01:
// a Failed stage Job aborts the orchestration before any --delete-branches
// invocation — no prune Job is ever created — and marks the once-only
// marker so the reduce CR can still finalize (the winner's own carry
// already succeeded; only salvage/prune is degraded, no data loss since
// branches remain).
func TestSalvageStageThenPrune_StageFailure_AbortsBeforePrune(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := salvageTestProject("stage-fail-proj")
	reduce := newFilterReduceFixture("reduce-stage-fail", 2)
	sib0 := newFilterCandidateFixture("reduce-stage-fail-s0", 0)
	sib1 := newFilterCandidateFixture("reduce-stage-fail-s1", 1)

	failedStageJob := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: generateFilterStageJobName(string(reduce.UID)), Namespace: "default"},
		Status: batchv1.JobStatus{
			Conditions: []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue}},
		},
	}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, reduce, sib0, sib1, failedStageJob).
		WithStatusSubresource(reduce).
		Build()

	r := newSalvageTestReconciler(c, s, newMapEnvReader())
	siblings := []tideprojectv1alpha3.Task{*sib0, *sib1}
	decisions := map[string]pkgdispatch.GateDecision{}

	proceed, _, err := r.stageAndPruneGenerateFilterRound(context.Background(), reduce, sib0, siblings, decisions, project)
	if err != nil {
		t.Fatalf("stageAndPruneGenerateFilterRound: %v", err)
	}
	if !proceed {
		t.Fatal("proceed = false, want true (a stage failure is terminal for this orchestration — the winner's own carry already succeeded)")
	}

	var pruneJob batchv1.Job
	if err := c.Get(context.Background(), types.NamespacedName{Name: generateFilterPruneJobName(string(reduce.UID)), Namespace: "default"}, &pruneJob); err == nil {
		t.Fatal("a stage failure must NEVER dispatch the prune job (T-59-10-01 — no data loss)")
	}

	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	found := false
	for _, cond := range gotReduce.Status.Conditions {
		if cond.Type == conditionGenerateFilterSalvagePruned && cond.Status == metav1.ConditionTrue {
			found = true
		}
	}
	if !found {
		t.Errorf("reduce conditions = %+v, want %s=True (once-only marker set even on stage failure)", gotReduce.Status.Conditions, conditionGenerateFilterSalvagePruned)
	}
}

// TestSalvageStageThenPrune_StageSucceeded_DispatchesPruneJob proves that
// once the stage Job is independently observed Succeeded, the orchestration
// computes the non-winner deletion set and dispatches the prune Job
// carrying exactly that set via --delete-branches.
func TestSalvageStageThenPrune_StageSucceeded_DispatchesPruneJob(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := salvageTestProject("stage-ok-proj")
	reduce := newFilterReduceFixture("reduce-stage-ok", 2)
	sib0 := newFilterCandidateFixture("reduce-stage-ok-s0", 0) // winner
	sib1 := newFilterCandidateFixture("reduce-stage-ok-s1", 1) // loser

	succeededStageJob := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: generateFilterStageJobName(string(reduce.UID)), Namespace: "default"},
		Status: batchv1.JobStatus{
			Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}},
		},
	}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, reduce, sib0, sib1, succeededStageJob).
		WithStatusSubresource(reduce).
		Build()

	r := newSalvageTestReconciler(c, s, newMapEnvReader())
	siblings := []tideprojectv1alpha3.Task{*sib0, *sib1}

	proceed, gate, err := r.stageAndPruneGenerateFilterRound(context.Background(), reduce, sib0, siblings, map[string]pkgdispatch.GateDecision{}, project)
	if err != nil {
		t.Fatalf("stageAndPruneGenerateFilterRound: %v", err)
	}
	if proceed {
		t.Fatal("proceed = true, want false (must park while the prune Job dispatches)")
	}
	if !gate.shouldHalt {
		t.Errorf("gate result = %+v, want shouldHalt (park)", gate)
	}

	var pruneJob batchv1.Job
	if err := c.Get(context.Background(), types.NamespacedName{Name: generateFilterPruneJobName(string(reduce.UID)), Namespace: "default"}, &pruneJob); err != nil {
		t.Fatalf("expected prune job created: %v", err)
	}
	args := jobArgs(t, &pruneJob)
	winnerBranch := pkggit.TaskBranchName(string(sib0.UID))
	loserBranch := pkggit.TaskBranchName(string(sib1.UID))
	if !strings.Contains(args, "--delete-branches="+loserBranch) {
		t.Errorf("prune job args missing the loser's branch; got: %s", args)
	}
	if strings.Contains(args, winnerBranch) {
		t.Fatalf("prune job args must NEVER contain the winner's own branch %q; got: %s", winnerBranch, args)
	}
	if strings.Contains(args, "--stage-envelopes=") {
		t.Errorf("prune job should not re-carry --stage-envelopes; got: %s", args)
	}
}

// TestSalvageStageThenPrune_PruneSucceeded_MarksComplete proves that once
// BOTH the stage and prune Jobs are observed terminal, the orchestration
// marks the once-only condition True and lets the caller proceed to
// finalize the reduce CR.
func TestSalvageStageThenPrune_PruneSucceeded_MarksComplete(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := salvageTestProject("prune-ok-proj")
	reduce := newFilterReduceFixture("reduce-prune-ok", 2)
	sib0 := newFilterCandidateFixture("reduce-prune-ok-s0", 0)
	sib1 := newFilterCandidateFixture("reduce-prune-ok-s1", 1)

	terminal := func(name string) *batchv1.Job {
		return &batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
			Status:     batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}},
		}
	}
	stageJob := terminal(generateFilterStageJobName(string(reduce.UID)))
	pruneJob := terminal(generateFilterPruneJobName(string(reduce.UID)))

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, reduce, sib0, sib1, stageJob, pruneJob).
		WithStatusSubresource(reduce).
		Build()

	r := newSalvageTestReconciler(c, s, newMapEnvReader())
	siblings := []tideprojectv1alpha3.Task{*sib0, *sib1}

	proceed, _, err := r.stageAndPruneGenerateFilterRound(context.Background(), reduce, sib0, siblings, map[string]pkgdispatch.GateDecision{}, project)
	if err != nil {
		t.Fatalf("stageAndPruneGenerateFilterRound: %v", err)
	}
	if !proceed {
		t.Fatal("proceed = false, want true (both jobs terminal — round close complete)")
	}

	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	found := false
	for _, cond := range gotReduce.Status.Conditions {
		if cond.Type == conditionGenerateFilterSalvagePruned && cond.Status == metav1.ConditionTrue {
			found = true
		}
	}
	if !found {
		t.Errorf("reduce conditions = %+v, want %s=True", gotReduce.Status.Conditions, conditionGenerateFilterSalvagePruned)
	}
}

// TestSalvageStageThenPrune_OnceOnlyMarker_NoReStageNoRePrune proves
// T-59-10-04: a re-reconcile after the once-only marker is already set
// never re-stages or re-prunes — no Jobs are created at all.
func TestSalvageStageThenPrune_OnceOnlyMarker_NoReStageNoRePrune(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := salvageTestProject("once-only-proj")
	reduce := newFilterReduceFixture("reduce-once-only", 1)
	sib0 := newFilterCandidateFixture("reduce-once-only-s0", 0)

	reduce.Status.Conditions = []metav1.Condition{{
		Type:               conditionGenerateFilterSalvagePruned,
		Status:             metav1.ConditionTrue,
		Reason:             reasonGenerateFilterSalvageComplete,
		Message:            "already done",
		LastTransitionTime: metav1.Now(),
	}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, reduce, sib0).
		WithStatusSubresource(reduce).
		Build()

	r := newSalvageTestReconciler(c, s, newMapEnvReader())
	siblings := []tideprojectv1alpha3.Task{*sib0}

	proceed, gate, err := r.stageAndPruneGenerateFilterRound(context.Background(), reduce, sib0, siblings, map[string]pkgdispatch.GateDecision{}, project)
	if err != nil {
		t.Fatalf("stageAndPruneGenerateFilterRound: %v", err)
	}
	if !proceed {
		t.Fatalf("proceed = false, want true (once-only marker already set); gate=%+v", gate)
	}

	var jobs batchv1.JobList
	if err := c.List(context.Background(), &jobs, client.InNamespace("default")); err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	if len(jobs.Items) != 0 {
		t.Fatalf("jobs created = %d, want 0 (once-only marker must prevent ANY dispatch): %+v", len(jobs.Items), jobs.Items)
	}
}

// ============================================================
// Phase 61 FAN-05 Task 1: buildTournamentMergeProvenance +
// buildSalvageRecord's tournament branch (pure functions, no client)
// ============================================================

// TestTournamentSalvage_BuildMergeProvenance_WinnerAndGraftedFrom proves the
// D-07 record shape: the bracket winner + merge member are named, and every
// runner-up's own offered graft material (branch/score/findings/summary) is
// recorded — the SAME reference data the merge prompt itself was built from.
func TestTournamentSalvage_BuildMergeProvenance_WinnerAndGraftedFrom(t *testing.T) {
	winner := salvageSibling("s1", "uid-s1", 1)
	mergeMember := salvageSibling("reduce-merge", "uid-merge", 0)
	runnerUp0 := salvageSibling("s0", "uid-s0", 0)
	runnerUp2 := salvageSibling("s2", "uid-s2", 2)
	decisions := map[string]pkgdispatch.GateDecision{
		"s0": {Verdict: pkgdispatch.VerdictApproved, Summary: "covers an edge case", Findings: otherFindings(2)},
		"s2": {Verdict: pkgdispatch.VerdictApproved, Summary: "clean but sparse"},
	}

	prov := buildTournamentMergeProvenance(&winner, &mergeMember, []*tideprojectv1alpha3.Task{&runnerUp0, &runnerUp2}, decisions)

	if prov == nil {
		t.Fatal("buildTournamentMergeProvenance = nil, want a populated record")
	}
	if prov.WinnerSibling != "s1" {
		t.Errorf("WinnerSibling = %q, want %q", prov.WinnerSibling, "s1")
	}
	if prov.MergeMember != "reduce-merge" {
		t.Errorf("MergeMember = %q, want %q", prov.MergeMember, "reduce-merge")
	}
	if len(prov.GraftedFrom) != 2 {
		t.Fatalf("GraftedFrom count = %d, want 2 (every runner-up)", len(prov.GraftedFrom))
	}
	bySibling := make(map[string]MergeGraftSource, 2)
	for _, g := range prov.GraftedFrom {
		bySibling[g.Sibling] = g
	}
	g0, ok := bySibling["s0"]
	if !ok {
		t.Fatalf("GraftedFrom missing runner-up s0: %+v", prov.GraftedFrom)
	}
	if g0.Branch != pkggit.TaskBranchName("uid-s0") {
		t.Errorf("s0 branch = %q, want %q", g0.Branch, pkggit.TaskBranchName("uid-s0"))
	}
	if g0.Findings != 2 {
		t.Errorf("s0 findings = %d, want 2", g0.Findings)
	}
	if g0.Summary != "covers an edge case" {
		t.Errorf("s0 summary = %q, want %q", g0.Summary, "covers an edge case")
	}
}

// TestTournamentSalvage_BuildMergeProvenance_NilWinner_NilRecord proves the
// defensive nil-bracketWinner branch — buildSalvageRecord's own
// mergeProvenance==nil "not a tournament round" convention must not be
// accidentally satisfied by a populated-but-empty struct.
func TestTournamentSalvage_BuildMergeProvenance_NilWinner_NilRecord(t *testing.T) {
	if got := buildTournamentMergeProvenance(nil, nil, nil, nil); got != nil {
		t.Errorf("buildTournamentMergeProvenance(nil, ...) = %+v, want nil", got)
	}
}

// TestTournamentSalvage_BuildMergeProvenance_RedactsSummary proves T-61-03:
// a runner-up's free-text Summary is redacted (via salvageBoundText) before
// it ever enters the record — a chokepoint separate from the merge prompt's
// own redact.String call.
func TestTournamentSalvage_BuildMergeProvenance_RedactsSummary(t *testing.T) {
	winner := salvageSibling("s1", "uid-s1", 1)
	runnerUp := salvageSibling("s0", "uid-s0", 0)
	secret := "sk-ant-api03-" + strings.Repeat("a", 30)
	decisions := map[string]pkgdispatch.GateDecision{
		"s0": {Verdict: pkgdispatch.VerdictApproved, Summary: "leaked key: " + secret},
	}

	prov := buildTournamentMergeProvenance(&winner, nil, []*tideprojectv1alpha3.Task{&runnerUp}, decisions)

	if len(prov.GraftedFrom) != 1 {
		t.Fatalf("GraftedFrom count = %d, want 1", len(prov.GraftedFrom))
	}
	if strings.Contains(prov.GraftedFrom[0].Summary, secret) {
		t.Fatalf("GraftedFrom[0].Summary = %q, must NOT contain the raw secret", prov.GraftedFrom[0].Summary)
	}
	if !strings.Contains(prov.GraftedFrom[0].Summary, "[REDACTED]") {
		t.Errorf("GraftedFrom[0].Summary = %q, want a [REDACTED] marker in place of the secret", prov.GraftedFrom[0].Summary)
	}
}

// TestTournamentSalvage_BuildRecord_TournamentBranch proves buildSalvageRecord's
// tournament branch: a non-nil mergeProvenance (1) copies onto the record's
// own MergeProvenance field, and (2) populates every candidate's BlockerCount
// (D-03 tie-break key 2) — while a nil mergeProvenance (the generate-and-filter
// case) leaves both untouched, proving D-08 is purely additive.
func TestTournamentSalvage_BuildRecord_TournamentBranch(t *testing.T) {
	s0 := salvageSibling("s0", "uid-s0", 0)
	s1 := salvageSibling("s1", "uid-s1", 1)
	siblings := []tideprojectv1alpha3.Task{s0, s1}
	decisions := map[string]pkgdispatch.GateDecision{
		"s0": {Verdict: pkgdispatch.VerdictApproved, Findings: []pkgdispatch.Finding{{Severity: gateCommandFindingSeverity}, {Severity: gateCommandFindingSeverity}, {Severity: "advisory"}}},
		"s1": {Verdict: pkgdispatch.VerdictApproved},
	}
	mergeProvenance := &MergeProvenance{WinnerSibling: "s1", MergeMember: "reduce-merge"}

	t.Run("tournament round populates MergeProvenance and BlockerCount", func(t *testing.T) {
		rec := buildSalvageRecord("bracket-round", "plan", siblings, decisions, nil, map[string]bool{"s0": true, "s1": true}, &s1, mergeProvenance)

		if rec.MergeProvenance == nil || rec.MergeProvenance.WinnerSibling != "s1" {
			t.Fatalf("rec.MergeProvenance = %+v, want a copy of the passed mergeProvenance", rec.MergeProvenance)
		}
		var s0Candidate SalvageCandidate
		for _, c := range rec.Candidates {
			if c.Sibling == "s0" {
				s0Candidate = c
			}
		}
		if s0Candidate.BlockerCount != 2 {
			t.Errorf("s0 BlockerCount = %d, want 2 (two blocker-severity findings)", s0Candidate.BlockerCount)
		}
	})

	t.Run("generate-and-filter round (nil mergeProvenance) leaves both zero/nil", func(t *testing.T) {
		rec := buildSalvageRecord("filter-round", "plan", siblings, decisions, nil, map[string]bool{"s0": true, "s1": true}, &s1, nil)

		if rec.MergeProvenance != nil {
			t.Errorf("rec.MergeProvenance = %+v, want nil for a generate-and-filter round", rec.MergeProvenance)
		}
		for _, c := range rec.Candidates {
			if c.BlockerCount != 0 {
				t.Errorf("candidate %q BlockerCount = %d, want 0 (no bracket ranking for a generate-and-filter round)", c.Sibling, c.BlockerCount)
			}
		}
	})
}

// ============================================================
// Phase 61 FAN-05 Task 2: stageAndPruneTournamentRound (fake client)
// ============================================================

// newTournamentSalvageMergeMember returns a lone Rung-carrying merge-member
// Task fixture — mirrors tournament_merge.go's own synthesized member shape
// closely enough for buildTournamentMergeProvenance/record-assembly tests
// (no dispatch fields needed here).
func newTournamentSalvageMergeMember(reduceName string) *tideprojectv1alpha3.Task {
	return &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: reduceName + "-merge", Namespace: "default", UID: types.UID(reduceName + "-merge-uid")},
	}
}

// TestStageAndPruneTournamentRound_RecordIncludesAllNCandidatesAndProvenance
// proves the D-07/D-08 staged record: all N bracket candidates (winner
// included, D-10 precedent), each candidate's bracket score, and the
// MergeProvenance block (winner/merge-member/graftedFrom) all land in the
// staged SALVAGE.md's fenced JSON block.
func TestStageAndPruneTournamentRound_RecordIncludesAllNCandidatesAndProvenance(t *testing.T) {
	t.Parallel()
	root := withWorkspacesRoot(t)
	s := fakeSchemeWithAll(t)
	project := salvageTestProject("tourn-record-proj")
	reduce := newFilterReduceFixture("tourn-record-reduce", 2)
	sib0 := newFilterCandidateFixture("tourn-record-reduce-s0", 0) // bracket winner
	sib1 := newFilterCandidateFixture("tourn-record-reduce-s1", 1) // graft material

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, reduce, sib0, sib1).
		WithStatusSubresource(reduce).
		Build()

	r := newSalvageTestReconciler(c, s, newMapEnvReader())
	siblings := []tideprojectv1alpha3.Task{*sib0, *sib1}
	decisions := map[string]pkgdispatch.GateDecision{
		"tourn-record-reduce-s0": {Verdict: pkgdispatch.VerdictApproved, Summary: "winner"},
		"tourn-record-reduce-s1": {Verdict: pkgdispatch.VerdictApproved, Summary: "runner-up", Findings: otherFindings(1)},
	}
	mergeMember := newTournamentSalvageMergeMember(reduce.Name)

	proceed, _, err := r.stageAndPruneTournamentRound(context.Background(), reduce, sib0, mergeMember, []*tideprojectv1alpha3.Task{sib1}, siblings, decisions, project)
	if err != nil {
		t.Fatalf("stageAndPruneTournamentRound: %v", err)
	}
	if proceed {
		t.Fatal("proceed = true, want false (must park while the stage Job dispatches)")
	}

	var stageJob batchv1.Job
	if err := c.Get(context.Background(), types.NamespacedName{Name: tournamentStageJobName(string(reduce.UID)), Namespace: "default"}, &stageJob); err != nil {
		t.Fatalf("expected tournament stage job created: %v", err)
	}

	recPath := filepath.Join(root, string(project.UID), "workspace", "envelopes", string(reduce.UID), "SALVAGE.md")
	data, rErr := os.ReadFile(recPath)
	if rErr != nil {
		t.Fatalf("read staged salvage record: %v", rErr)
	}
	body := string(data)
	for _, want := range []string{
		`"sibling": "tourn-record-reduce-s0"`,
		`"sibling": "tourn-record-reduce-s1"`,
		`"mergeProvenance"`,
		`"winnerSibling": "tourn-record-reduce-s0"`,
		`"mergeMember": "` + mergeMember.Name + `"`,
		`"graftedFrom"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("staged salvage record missing %q; record:\n%s", want, body)
		}
	}
}

// TestStageAndPruneTournamentRound_PruneIncludesAllBracketBranches_IncludingWinner
// proves the tournament shape's own D-11: once the stage Job is observed
// Succeeded, the prune deletion set is EVERY bracket candidate's branch —
// including the bracket winner's — never siblings-minus-one. The surviving
// artifact lives on the SEPARATE merge member's own branch, outside
// siblings entirely.
func TestStageAndPruneTournamentRound_PruneIncludesAllBracketBranches_IncludingWinner(t *testing.T) {
	t.Parallel()
	s := fakeSchemeWithAll(t)
	project := salvageTestProject("tourn-prune-proj")
	reduce := newFilterReduceFixture("tourn-prune-reduce", 2)
	sib0 := newFilterCandidateFixture("tourn-prune-reduce-s0", 0) // bracket winner
	sib1 := newFilterCandidateFixture("tourn-prune-reduce-s1", 1) // loser

	succeededStageJob := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: tournamentStageJobName(string(reduce.UID)), Namespace: "default"},
		Status: batchv1.JobStatus{
			Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}},
		},
	}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, reduce, sib0, sib1, succeededStageJob).
		WithStatusSubresource(reduce).
		Build()

	r := newSalvageTestReconciler(c, s, newMapEnvReader())
	siblings := []tideprojectv1alpha3.Task{*sib0, *sib1}
	mergeMember := newTournamentSalvageMergeMember(reduce.Name)

	proceed, gate, err := r.stageAndPruneTournamentRound(context.Background(), reduce, sib0, mergeMember, []*tideprojectv1alpha3.Task{sib1}, siblings, map[string]pkgdispatch.GateDecision{}, project)
	if err != nil {
		t.Fatalf("stageAndPruneTournamentRound: %v", err)
	}
	if proceed {
		t.Fatal("proceed = true, want false (must park while the prune Job dispatches)")
	}
	if !gate.shouldHalt {
		t.Errorf("gate result = %+v, want shouldHalt (park)", gate)
	}

	var pruneJob batchv1.Job
	if err := c.Get(context.Background(), types.NamespacedName{Name: tournamentPruneJobName(string(reduce.UID)), Namespace: "default"}, &pruneJob); err != nil {
		t.Fatalf("expected tournament prune job created: %v", err)
	}
	args := jobArgs(t, &pruneJob)
	winnerBranch := pkggit.TaskBranchName(string(sib0.UID))
	loserBranch := pkggit.TaskBranchName(string(sib1.UID))
	if !strings.Contains(args, winnerBranch) {
		t.Errorf("prune job args missing the BRACKET WINNER's own branch %q (tournament shape prunes ALL bracket branches); got: %s", winnerBranch, args)
	}
	if !strings.Contains(args, loserBranch) {
		t.Errorf("prune job args missing the loser's branch; got: %s", args)
	}
}

// TestStageAndPruneTournamentRound_StageFailure_AbortsBeforePrune proves
// T-59-10-01 for the tournament shape: a Failed stage Job aborts the
// orchestration before any --delete-branches invocation — no prune Job is
// ever created — mirroring the generate-and-filter precedent
// (TestSalvageStageThenPrune_StageFailure_AbortsBeforePrune).
func TestStageAndPruneTournamentRound_StageFailure_AbortsBeforePrune(t *testing.T) {
	t.Parallel()
	s := fakeSchemeWithAll(t)
	project := salvageTestProject("tourn-stagefail-proj")
	reduce := newFilterReduceFixture("tourn-stagefail-reduce", 2)
	sib0 := newFilterCandidateFixture("tourn-stagefail-reduce-s0", 0)
	sib1 := newFilterCandidateFixture("tourn-stagefail-reduce-s1", 1)

	failedStageJob := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: tournamentStageJobName(string(reduce.UID)), Namespace: "default"},
		Status: batchv1.JobStatus{
			Conditions: []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue}},
		},
	}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, reduce, sib0, sib1, failedStageJob).
		WithStatusSubresource(reduce).
		Build()

	r := newSalvageTestReconciler(c, s, newMapEnvReader())
	siblings := []tideprojectv1alpha3.Task{*sib0, *sib1}
	mergeMember := newTournamentSalvageMergeMember(reduce.Name)

	proceed, _, err := r.stageAndPruneTournamentRound(context.Background(), reduce, sib0, mergeMember, []*tideprojectv1alpha3.Task{sib1}, siblings, map[string]pkgdispatch.GateDecision{}, project)
	if err != nil {
		t.Fatalf("stageAndPruneTournamentRound: %v", err)
	}
	if !proceed {
		t.Fatal("proceed = false, want true (a stage failure is terminal for this orchestration)")
	}

	var pruneJob batchv1.Job
	if err := c.Get(context.Background(), types.NamespacedName{Name: tournamentPruneJobName(string(reduce.UID)), Namespace: "default"}, &pruneJob); err == nil {
		t.Fatal("a stage failure must NEVER dispatch the tournament prune job (T-59-10-01 — no data loss)")
	}

	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	found := false
	for _, cond := range gotReduce.Status.Conditions {
		if cond.Type == conditionTournamentSalvagePruned && cond.Status == metav1.ConditionTrue {
			found = true
		}
	}
	if !found {
		t.Errorf("reduce conditions = %+v, want %s=True (once-only marker set even on stage failure)", gotReduce.Status.Conditions, conditionTournamentSalvagePruned)
	}
}

// TestStageAndPruneTournamentRound_OnceOnlyMarker_NoReStageNoRePrune proves
// T-59-10-04 for the tournament shape: a re-reconcile after the once-only
// marker is already set never re-stages or re-prunes.
func TestStageAndPruneTournamentRound_OnceOnlyMarker_NoReStageNoRePrune(t *testing.T) {
	t.Parallel()
	s := fakeSchemeWithAll(t)
	project := salvageTestProject("tourn-once-proj")
	reduce := newFilterReduceFixture("tourn-once-reduce", 1)
	sib0 := newFilterCandidateFixture("tourn-once-reduce-s0", 0)

	reduce.Status.Conditions = []metav1.Condition{{
		Type:               conditionTournamentSalvagePruned,
		Status:             metav1.ConditionTrue,
		Reason:             reasonTournamentSalvageComplete,
		Message:            "already done",
		LastTransitionTime: metav1.Now(),
	}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, reduce, sib0).
		WithStatusSubresource(reduce).
		Build()

	r := newSalvageTestReconciler(c, s, newMapEnvReader())
	siblings := []tideprojectv1alpha3.Task{*sib0}
	mergeMember := newTournamentSalvageMergeMember(reduce.Name)

	proceed, gate, err := r.stageAndPruneTournamentRound(context.Background(), reduce, sib0, mergeMember, nil, siblings, map[string]pkgdispatch.GateDecision{}, project)
	if err != nil {
		t.Fatalf("stageAndPruneTournamentRound: %v", err)
	}
	if !proceed {
		t.Fatalf("proceed = false, want true (once-only marker already set); gate=%+v", gate)
	}

	var jobs batchv1.JobList
	if err := c.List(context.Background(), &jobs, client.InNamespace("default")); err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	if len(jobs.Items) != 0 {
		t.Fatalf("jobs created = %d, want 0 (once-only marker must prevent ANY dispatch): %+v", len(jobs.Items), jobs.Items)
	}
}
