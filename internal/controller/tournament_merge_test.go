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

// tournament_merge_test.go — Phase 61 FAN-05 D-05/D-06 merge-stage coverage,
// mirroring tournament_test.go's fixture shape (extend the sibling
// precedent, don't fork a new style) plus tidepool_winner_carry_rung_test.go's
// direct-call fake-client harness for ensureRungWinnerCarried reuse
// assertions:
//
//	(1) merge-member synthesis idempotency
//	(2) prompt-staging gate — zero dispatch while the prompt-writer Job is
//	    pending (T-61-11)
//	(3) winner re-stamp + ensureRungWinnerCarried keyed on the merge
//	    member's OWN UID (Pitfall 5)
//	(4) D-06 re-entry — stampFilterWinnerLoopStatus is NEVER invoked for a
//	    tournament reduce (the seam's own verify loop re-validates)
//	(5) bounded merge retry — a Failed merge Job retries ONLY the merge
//	    member (never a fresh N-candidate round), bounded by the seam's
//	    LoopPolicy, and parks requireApproval on exhaustion
package controller

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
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
	"github.com/jsquirrelz/tide/internal/owner"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// newTournamentMergeTestReconciler mirrors newTournamentTestReconciler, plus
// a non-empty ReporterImage — ensureRoundPromptWritten/ensureRungWinnerCarried
// both no-op (park forever) without one, which would make every merge-stage
// test below unable to observe a real Job spawn.
func newTournamentMergeTestReconciler(c client.Client, s *runtime.Scheme) *TaskReconciler {
	return &TaskReconciler{
		Client: c,
		Scheme: s,
		Deps: TaskReconcilerDeps{
			ReporterImage: "ghcr.io/example/tide-reporter:test",
			EnvReader:     newMapEnvReader(),
			Reservations:  budget.NewReservationStore(),
		},
	}
}

// newMergeTestPlanRungFixtures builds a "plan" rung fixture set — the target
// IS PlanRef's Plan directly (resolveRungWinnerParent's simplest case, no
// scratch hosting chain): project, hostPlan (also the winner-carry target),
// reduce, winner (Succeeded), and one graft-material candidate (Succeeded).
func newMergeTestPlanRungFixtures(suffix string) (project *tideprojectv1alpha3.Project, hostPlan *tideprojectv1alpha3.Plan, reduce, winner, runnerUp *tideprojectv1alpha3.Task, decisions map[string]pkgdispatch.GateDecision) {
	project = newTournamentTestProject("tourn-merge-proj-" + suffix)
	hostPlan = &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "host-plan-merge-" + suffix, Namespace: "default", UID: types.UID("host-plan-merge-" + suffix + "-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "some-phase-" + suffix},
	}
	reduce = newTournamentReduceFixture("reduce-merge-"+suffix, 2)
	reduce.Spec.Tidepool.Rung = "plan"

	winner = newTournamentCandidateFixture("reduce-merge-"+suffix+"-s0", 0)
	winner.Spec.Rung = "plan"
	winner.Spec.PlanRef = hostPlan.Name

	runnerUp = newTournamentCandidateFixture("reduce-merge-"+suffix+"-s1", 1)
	runnerUp.Spec.Rung = "plan"
	runnerUp.Spec.PlanRef = hostPlan.Name

	decisions = map[string]pkgdispatch.GateDecision{
		winner.Name:   {Verdict: pkgdispatch.VerdictApproved, Summary: "clean decomposition"},
		runnerUp.Name: {Verdict: pkgdispatch.VerdictApproved, Summary: "covers an edge case the winner missed", Findings: []pkgdispatch.Finding{{Severity: "advisory"}}},
	}
	return
}

// ============================================================
// (0) isTournamentMergeMemberTask discriminator — Plan 61-14 CR-04: must
// match ONLY the merge member's own /merge/prompt.md PromptPath, never a
// candidate sibling. Post-61-11 both the merge member and every real
// candidate carry LabelTidepoolRole=sibling (Defect A/WR-03), so the role
// label can no longer discriminate — the PromptPath suffix is the only
// correct signal.
// ============================================================

func TestIsTournamentMergeMemberTask_ExcludesCandidateSiblings(t *testing.T) {
	sibling := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:   "reduce-disc-s0",
			Labels: map[string]string{owner.LabelTidepoolRole: tidepoolRoleSibling},
		},
		Spec: tideprojectv1alpha3.TaskSpec{
			Rung:       "plan",
			PromptPath: tournamentPromptPathPrefix + "round-1/prompt.md",
		},
	}
	if isTournamentMergeMemberTask(sibling) {
		t.Error("isTournamentMergeMemberTask(candidate sibling) = true, want false — a candidate's PromptPath carries no /merge/ segment (CR-04)")
	}

	mergeMember := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:   "reduce-disc-merge",
			Labels: map[string]string{owner.LabelTidepoolRole: tidepoolRoleSibling},
		},
		Spec: tideprojectv1alpha3.TaskSpec{
			Rung:       "plan",
			PromptPath: tournamentPromptPathPrefix + "reduce-disc/merge/prompt.md",
		},
	}
	if !isTournamentMergeMemberTask(mergeMember) {
		t.Error("isTournamentMergeMemberTask(merge member) = false, want true")
	}
}

// ============================================================
// (0b) tournamentMergePromptGate's promptWriteFailed branch — Plan 61-14
// CR-04's silent-wedge half: a Failed prompt-writer Job must surface a
// bounded RequeueAfter + a visible condition/Event on the merge member
// itself, never an empty-result silent halt.
// ============================================================

func TestTournamentMergePromptGate_PromptWriteFailed_SurfacesAndRequeues(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newTournamentTestProject("tourn-merge-wedge-proj")

	mergeUID := types.UID("reduce-wedge-merge-uid")
	mergeMember := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "reduce-wedge-merge", Namespace: "default", UID: mergeUID},
		Spec: tideprojectv1alpha3.TaskSpec{
			Rung:       "plan",
			PromptPath: tournamentPromptPathPrefix + "reduce-wedge/merge/prompt.md",
		},
	}
	writerJob := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: RoundPromptWriterJobNameFor(mergeUID), Namespace: "default"}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, mergeMember, writerJob).
		WithStatusSubresource(mergeMember, project, writerJob).
		Build()
	markJobFailed(t, c, writerJob.Name)

	recorder := record.NewFakeRecorder(10)
	r := newTournamentMergeTestReconciler(c, s)
	r.Deps.Recorder = recorder

	gr, gated, err := r.tournamentMergePromptGate(context.Background(), mergeMember, project)
	if err != nil {
		t.Fatalf("tournamentMergePromptGate: %v", err)
	}
	if !gated {
		t.Fatal("tournamentMergePromptGate: gated = false, want true (merge member)")
	}
	if !gr.shouldHalt {
		t.Error("tournamentMergePromptGate: shouldHalt = false, want true")
	}
	if gr.result.RequeueAfter <= 0 {
		t.Errorf("tournamentMergePromptGate: RequeueAfter = %v, want > 0 — CR-04: a Failed prompt-writer Job must never return an empty-result silent halt", gr.result.RequeueAfter)
	}

	var got tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: mergeMember.Name, Namespace: "default"}, &got); err != nil {
		t.Fatalf("get merge member: %v", err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionReconciling)
	if cond == nil || cond.Status != metav1.ConditionTrue {
		t.Fatalf("expected a Reconciling condition stamped on the merge member; got %+v", got.Status.Conditions)
	}

	select {
	case ev := <-recorder.Events:
		if !containsStr(ev, "Warning") {
			t.Errorf("expected a Warning event; got %q", ev)
		}
	default:
		t.Error("expected a recorded Warning Event — CR-04: a transient prompt-writer failure must never go dark")
	}
}

// ============================================================
// (1) merge-member synthesis idempotency
// ============================================================

func TestEnsureTournamentMerge_SynthesizesMergeMemberIdempotently(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project, hostPlan, reduce, winner, runnerUp, decisions := newMergeTestPlanRungFixtures("synth")

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, hostPlan, reduce, winner, runnerUp).
		WithStatusSubresource(reduce, winner, runnerUp, project).
		Build()
	r := newTournamentMergeTestReconciler(c, s)

	graftMaterial := []*tideprojectv1alpha3.Task{runnerUp}

	if _, err := r.ensureTournamentMerge(context.Background(), reduce, project, winner, graftMaterial, []tideprojectv1alpha3.Task{*winner, *runnerUp}, decisions); err != nil {
		t.Fatalf("ensureTournamentMerge (1st): %v", err)
	}

	mergeName := tournamentMergeMemberName(reduce)
	var mergeMember tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: mergeName, Namespace: "default"}, &mergeMember); err != nil {
		t.Fatalf("get merge member %q: %v", mergeName, err)
	}
	if mergeMember.Spec.Rung != "plan" {
		t.Errorf("merge member Spec.Rung = %q, want %q", mergeMember.Spec.Rung, "plan")
	}
	if mergeMember.Spec.Tidepool != nil {
		t.Errorf("merge member Spec.Tidepool = %+v, want nil — a lone Rung-carrying Task outside the tidepool group labels", mergeMember.Spec.Tidepool)
	}
	if mergeMember.Spec.PlanRef != hostPlan.Name {
		t.Errorf("merge member Spec.PlanRef = %q, want %q (copied from the winner)", mergeMember.Spec.PlanRef, hostPlan.Name)
	}
	// Plan 61-11 Defect A / WR-03: the merge member is stamped a
	// sibling-role tidepool member AT CREATION (before the winner stamp) —
	// git_writer.go's succeededTaskBranches winner/rung exclusion and
	// failure_halt.go's sibling tolerance guard both key on this label.
	if got := mergeMember.Labels[owner.LabelTidepoolRole]; got != tidepoolRoleSibling {
		t.Errorf("merge member Labels[%s] = %q, want %q (Defect A / WR-03)", owner.LabelTidepoolRole, got, tidepoolRoleSibling)
	}
	var foundOwner bool
	for _, ref := range mergeMember.OwnerReferences {
		if ref.Name == hostPlan.Name && ref.Kind == "Plan" {
			foundOwner = true
		}
	}
	if !foundOwner {
		t.Errorf("merge member owner refs = %+v, want an owner ref to Plan %q", mergeMember.OwnerReferences, hostPlan.Name)
	}

	// Re-reconcile: idempotent-via-name, no duplicate Task created.
	if _, err := r.ensureTournamentMerge(context.Background(), reduce, project, winner, graftMaterial, []tideprojectv1alpha3.Task{*winner, *runnerUp}, decisions); err != nil {
		t.Fatalf("ensureTournamentMerge (2nd): %v", err)
	}
	var tasks tideprojectv1alpha3.TaskList
	if err := c.List(context.Background(), &tasks, client.InNamespace("default")); err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	mergeCount := 0
	for i := range tasks.Items {
		if tasks.Items[i].Name == mergeName {
			mergeCount++
		}
	}
	if mergeCount != 1 {
		t.Errorf("found %d Task(s) named %q after 2 reconciles, want exactly 1 (idempotent)", mergeCount, mergeName)
	}
}

// ============================================================
// (2) prompt-staging gate — zero dispatch while the prompt-writer Job is
// pending (T-61-11)
// ============================================================

func TestEnsureTournamentMerge_PromptStagingGate_ZeroDispatchWhilePending(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project, hostPlan, reduce, winner, runnerUp, decisions := newMergeTestPlanRungFixtures("staging")

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, hostPlan, reduce, winner, runnerUp).
		WithStatusSubresource(reduce, winner, runnerUp, project).
		Build()
	r := newTournamentMergeTestReconciler(c, s)

	gate, err := r.ensureTournamentMerge(context.Background(), reduce, project, winner, []*tideprojectv1alpha3.Task{runnerUp}, []tideprojectv1alpha3.Task{*winner, *runnerUp}, decisions)
	if err != nil {
		t.Fatalf("ensureTournamentMerge: %v", err)
	}
	if !gate.shouldHalt {
		t.Error("ensureTournamentMerge: shouldHalt = false, want true (prompt not yet staged)")
	}

	mergeName := tournamentMergeMemberName(reduce)
	var mergeMember tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: mergeName, Namespace: "default"}, &mergeMember); err != nil {
		t.Fatalf("get merge member: %v", err)
	}

	// The merge member's OWN gateChecks pass — via isTournamentMergeMemberTask
	// — must ALSO park (never dispatch its planner Job) while the SAME
	// prompt-writer Job is pending.
	if !isTournamentMergeMemberTask(&mergeMember) {
		t.Fatalf("isTournamentMergeMemberTask(mergeMember) = false, want true")
	}
	var jobsBefore batchv1.JobList
	if err := c.List(context.Background(), &jobsBefore, client.InNamespace("default")); err != nil {
		t.Fatalf("list jobs (before): %v", err)
	}

	gateResult, err := r.gateChecks(context.Background(), &mergeMember)
	if err != nil {
		t.Fatalf("gateChecks(mergeMember): %v", err)
	}
	if !gateResult.shouldHalt {
		t.Error("gateChecks(mergeMember): shouldHalt = false, want true — must not dispatch while the prompt is unstaged")
	}

	var jobsAfter batchv1.JobList
	if err := c.List(context.Background(), &jobsAfter, client.InNamespace("default")); err != nil {
		t.Fatalf("list jobs (after): %v", err)
	}
	if len(jobsAfter.Items) != len(jobsBefore.Items) {
		t.Errorf("job count changed from %d to %d across gateChecks(mergeMember) — no NEW dispatch/prompt-writer Job should be created (the reconciled prompt-writer Job already exists, idempotent Get)", len(jobsBefore.Items), len(jobsAfter.Items))
	}
	// Confirm zero merge-member EXECUTOR/PLANNER dispatch Job exists —
	// only the prompt-writer reporter Job (RoundPromptWriterJobNameFor) may
	// exist at this point.
	writerJobName := RoundPromptWriterJobNameFor(mergeMember.UID)
	for i := range jobsAfter.Items {
		if jobsAfter.Items[i].Name != writerJobName {
			t.Errorf("unexpected Job %q present while the merge prompt is unstaged (only %q should exist)", jobsAfter.Items[i].Name, writerJobName)
		}
	}
}

// ============================================================
// (2b) renderTournamentMergePrompt — Plan 61-14 WR-04: the merge prompt
// must name each candidate's REAL product channel (workspace-relative
// envelopes/<uid>/children/), not only its empty planner-rung branch —
// tournament rounds run at a planner rung where the worktree branch carries
// no commits (system_merge.tmpl:15-22 previously named the branch alone).
// ============================================================

func TestRenderTournamentMergePrompt_NamesRealChildrenProductChannel(t *testing.T) {
	winner := newTournamentCandidateFixture("reduce-graft-s0", 0)
	winner.Spec.Rung = "plan"
	runnerUp := newTournamentCandidateFixture("reduce-graft-s1", 1)
	decisions := map[string]pkgdispatch.GateDecision{
		winner.Name:   {Verdict: pkgdispatch.VerdictApproved, Summary: "clean decomposition"},
		runnerUp.Name: {Verdict: pkgdispatch.VerdictApproved, Summary: "covers an edge case the winner missed"},
	}

	rendered, err := renderTournamentMergePrompt(winner, []*tideprojectv1alpha3.Task{runnerUp}, decisions)
	if err != nil {
		t.Fatalf("renderTournamentMergePrompt: %v", err)
	}

	wantWinnerPath := fmt.Sprintf("envelopes/%s/children/", winner.UID)
	if !strings.Contains(rendered, wantWinnerPath) {
		t.Errorf("rendered merge prompt missing the winner's real children/ product path %q; rendered:\n%s", wantWinnerPath, rendered)
	}
	wantRunnerUpPath := fmt.Sprintf("envelopes/%s/children/", runnerUp.UID)
	if !strings.Contains(rendered, wantRunnerUpPath) {
		t.Errorf("rendered merge prompt missing runner-up %q's real children/ product path %q — every runner-up's own product channel must be named; rendered:\n%s", runnerUp.Name, wantRunnerUpPath, rendered)
	}
}

// ============================================================
// (3) winner re-stamp + ensureRungWinnerCarried keyed on the merge member's
// OWN UID (Pitfall 5) — and (4) D-06: stampFilterWinnerLoopStatus is NEVER
// invoked (the reduce's own LoopStatus stays untouched).
// ============================================================

func TestEnsureTournamentMerge_WinnerCarry_KeyedOnMergeMemberUID_AndD06NoVerdictSubstitution(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project, hostPlan, reduce, winner, runnerUp, decisions := newMergeTestPlanRungFixtures("carry")

	mergeName := tournamentMergeMemberName(reduce)
	mergeUID := types.UID(mergeName + "-uid")
	mergeMember := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: mergeName, Namespace: "default", UID: mergeUID},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             hostPlan.Name,
			Rung:                "plan",
			FilesTouched:        []string{mergeName},
			DeclaredOutputPaths: []string{mergeName},
			PromptPath:          tournamentPromptPathPrefix + reduce.Name + "/merge/prompt.md",
			SharedContext:       "graft prompt",
		},
		Status: tideprojectv1alpha3.TaskStatus{Phase: tideprojectv1alpha3.LevelPhaseSucceeded},
	}
	// The merge member's own prompt-writer Job already Succeeded — staging
	// is confirmed, ensureTournamentMerge proceeds straight to the
	// terminal-phase branch below.
	writerJob := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: RoundPromptWriterJobNameFor(mergeUID), Namespace: "default"},
	}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, hostPlan, reduce, winner, runnerUp, mergeMember, writerJob).
		WithStatusSubresource(reduce, winner, runnerUp, mergeMember, project, writerJob).
		Build()
	markJobComplete(t, c, writerJob.Name)

	r := newTournamentMergeTestReconciler(c, s)

	gate, err := r.ensureTournamentMerge(context.Background(), reduce, project, winner, []*tideprojectv1alpha3.Task{runnerUp}, []tideprojectv1alpha3.Task{*winner, *runnerUp}, decisions)
	if err != nil {
		t.Fatalf("ensureTournamentMerge: %v", err)
	}
	if !gate.shouldHalt {
		t.Error("ensureTournamentMerge: shouldHalt = false, want true (winner-carry reporter Job just spawned, carryPending)")
	}

	var gotMerge tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: mergeName, Namespace: "default"}, &gotMerge); err != nil {
		t.Fatalf("get merge member: %v", err)
	}
	if gotMerge.Labels[owner.LabelTidepoolWinner] != "true" {
		t.Errorf("merge member LabelTidepoolWinner = %q, want %q — re-stamp must supersede the bracket winner's own stamp", gotMerge.Labels[owner.LabelTidepoolWinner], "true")
	}

	// Pitfall 5: the winner-carry reporter Job name keys on the MERGE
	// MEMBER's own UID, never reduce.UID or a parent-Plan-derived name.
	carryJobName := WinnerCarryReporterJobNameFor(mergeUID)
	var carryJob batchv1.Job
	if err := c.Get(context.Background(), types.NamespacedName{Name: carryJobName, Namespace: "default"}, &carryJob); err != nil {
		t.Fatalf("get winner-carry reporter Job %q: %v (want it keyed on the merge member's own UID)", carryJobName, err)
	}
	// Collision guard: must NOT be keyed on the ORIGINAL bracket winner's UID
	// or the reduce's UID.
	collisionName := WinnerCarryReporterJobNameFor(winner.UID)
	if collisionName == carryJobName {
		t.Fatalf("test fixture invalid: winner UID and merge member UID produced the same reporter Job name")
	}
	var stray batchv1.Job
	if getErr := c.Get(context.Background(), types.NamespacedName{Name: collisionName, Namespace: "default"}, &stray); getErr == nil {
		t.Errorf("a winner-carry reporter Job %q keyed on the ORIGINAL bracket winner's UID exists — must be keyed on the merge member's own UID only", collisionName)
	}

	// D-06: stampFilterWinnerLoopStatus (the D-08 verdict-substitution write)
	// must NEVER be invoked for a tournament reduce — the reduce's own
	// LoopStatus stays untouched, so the seam's ordinary verify loop
	// re-validates the merged artifact on its own next reconcile.
	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	if gotReduce.Status.LoopStatus.Iteration != 0 || gotReduce.Status.LoopStatus.ExitReason != "" {
		t.Errorf("reduce Status.LoopStatus = %+v, want the zero value — stampFilterWinnerLoopStatus must never fire for a tournament reduce", gotReduce.Status.LoopStatus)
	}
}

// ============================================================
// (3a) WR-05 (61-20): driveTournamentPlanSeamVerifyReachable — a re-entrant,
// bounded, operator-visible drive gates the reduce's finalize. Regression
// for 61-VERIFICATION.md gap 5 / the 61-16 live miss: the pre-fix one-shot
// drive silently lost the plan-check tier forever whenever the host Plan's
// validation landed even one reconcile after carryDone.
// ============================================================

// newMergeTestPlanSeamVerifyFixtures builds the plan-rung merge-member
// fixtures needed to reach ensureTournamentMerge's carryDone branch
// DIRECTLY (a completed prompt-writer Job AND a completed winner-carry
// reporter Job, both keyed on the merge member's own UID) — the SAME
// construction TestEnsureTournamentMerge_WinnerCarry_KeyedOnMergeMemberUID_AndD06NoVerdictSubstitution
// uses, plus the winner-carry Job so ensureRungWinnerCarried resolves
// carryDone on the FIRST call instead of parking on carryPending.
func newMergeTestPlanSeamVerifyFixtures(suffix string) (project *tideprojectv1alpha3.Project, hostPlan *tideprojectv1alpha3.Plan, reduce, winner, runnerUp, mergeMember *tideprojectv1alpha3.Task, decisions map[string]pkgdispatch.GateDecision, writerJob, carryJob *batchv1.Job) {
	project, hostPlan, reduce, winner, runnerUp, decisions = newMergeTestPlanRungFixtures(suffix)

	mergeName := tournamentMergeMemberName(reduce)
	mergeUID := types.UID(mergeName + "-uid")
	mergeMember = &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: mergeName, Namespace: "default", UID: mergeUID},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             hostPlan.Name,
			Rung:                "plan",
			FilesTouched:        []string{mergeName},
			DeclaredOutputPaths: []string{mergeName},
			PromptPath:          tournamentPromptPathPrefix + reduce.Name + "/merge/prompt.md",
			SharedContext:       "graft prompt",
		},
		Status: tideprojectv1alpha3.TaskStatus{Phase: tideprojectv1alpha3.LevelPhaseSucceeded},
	}
	writerJob = &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: RoundPromptWriterJobNameFor(mergeUID), Namespace: "default"}}
	carryJob = &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: WinnerCarryReporterJobNameFor(mergeUID), Namespace: "default"}}
	return
}

// TestDriveTournamentPlanSeamVerifyReachable_UnvalidatedPlan_ParksThenDrivesOnRetry
// proves the RE-ENTRANT half: the first reconcile finds the host Plan's
// ValidationState still empty and must NOT finalize the reduce — it parks on
// a bounded requeue with a visible condition. Once validation lands, the
// NEXT reconcile drives the host Plan ""->Running and THEN finalizes.
func TestDriveTournamentPlanSeamVerifyReachable_UnvalidatedPlan_ParksThenDrivesOnRetry(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project, hostPlan, reduce, winner, runnerUp, mergeMember, decisions, writerJob, carryJob := newMergeTestPlanSeamVerifyFixtures("unvalidated")
	// hostPlan.Status.ValidationState starts empty — validation has not
	// landed yet.

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, hostPlan, reduce, winner, runnerUp, mergeMember, writerJob, carryJob).
		WithStatusSubresource(reduce, winner, runnerUp, mergeMember, project, writerJob, carryJob, hostPlan).
		Build()
	markJobComplete(t, c, writerJob.Name)
	markJobComplete(t, c, carryJob.Name)

	recorder := record.NewFakeRecorder(10)
	r := newTournamentMergeTestReconciler(c, s)
	r.Deps.Recorder = recorder

	gate, err := r.ensureTournamentMerge(context.Background(), reduce, project, winner, []*tideprojectv1alpha3.Task{runnerUp}, []tideprojectv1alpha3.Task{*winner, *runnerUp}, decisions)
	if err != nil {
		t.Fatalf("ensureTournamentMerge (1st): %v", err)
	}
	if !gate.shouldHalt {
		t.Error("ensureTournamentMerge (1st): shouldHalt = false, want true (parked on the plan-verify drive)")
	}
	if gate.result.RequeueAfter <= 0 {
		t.Errorf("ensureTournamentMerge (1st): RequeueAfter = %v, want > 0 — the drive must park with a bounded requeue, not finalize", gate.result.RequeueAfter)
	}

	var gotReduce1 tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce1); err != nil {
		t.Fatalf("get reduce (after 1st): %v", err)
	}
	if gotReduce1.Status.Phase == tideprojectv1alpha3.LevelPhaseSucceeded {
		t.Fatal("reduce Status.Phase = Succeeded after the 1st reconcile, want NOT finalized — the host Plan has not validated yet")
	}
	cond := meta.FindStatusCondition(gotReduce1.Status.Conditions, tideprojectv1alpha3.ConditionTournamentPlanVerifyDrivePending)
	if cond == nil || cond.Status != metav1.ConditionTrue {
		t.Fatalf("expected ConditionTournamentPlanVerifyDrivePending=True on the reduce after the 1st reconcile; got %+v", gotReduce1.Status.Conditions)
	}

	var gotHostPlan1 tideprojectv1alpha3.Plan
	if err := c.Get(context.Background(), types.NamespacedName{Name: hostPlan.Name, Namespace: "default"}, &gotHostPlan1); err != nil {
		t.Fatalf("get host Plan (after 1st): %v", err)
	}
	if gotHostPlan1.Status.Phase != "" {
		t.Errorf("host Plan Status.Phase after 1st reconcile = %q, want empty (validation has not landed yet)", gotHostPlan1.Status.Phase)
	}

	// Validation lands — patch directly (mirrors the real ValidationState
	// mechanism this drive gates on) and reconcile again.
	planPatch := client.MergeFrom(gotHostPlan1.DeepCopy())
	gotHostPlan1.Status.ValidationState = "Validated"
	if err := c.Status().Patch(context.Background(), &gotHostPlan1, planPatch); err != nil {
		t.Fatalf("patch host Plan ValidationState=Validated: %v", err)
	}

	gate2, err := r.ensureTournamentMerge(context.Background(), &gotReduce1, project, winner, []*tideprojectv1alpha3.Task{runnerUp}, []tideprojectv1alpha3.Task{*winner, *runnerUp}, decisions)
	if err != nil {
		t.Fatalf("ensureTournamentMerge (2nd): %v", err)
	}
	if !gate2.shouldHalt {
		t.Error("ensureTournamentMerge (2nd): shouldHalt = false, want true (terminal Succeeded return)")
	}

	var gotHostPlan2 tideprojectv1alpha3.Plan
	if err := c.Get(context.Background(), types.NamespacedName{Name: hostPlan.Name, Namespace: "default"}, &gotHostPlan2); err != nil {
		t.Fatalf("get host Plan (after 2nd): %v", err)
	}
	if gotHostPlan2.Status.Phase != tideprojectv1alpha3.LevelPhaseRunning {
		t.Errorf("host Plan Status.Phase after 2nd reconcile = %q, want %q (the drive must reach the standing plan-check trigger)", gotHostPlan2.Status.Phase, tideprojectv1alpha3.LevelPhaseRunning)
	}

	var gotReduce2 tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce2); err != nil {
		t.Fatalf("get reduce (after 2nd): %v", err)
	}
	if gotReduce2.Status.Phase != tideprojectv1alpha3.LevelPhaseSucceeded {
		t.Errorf("reduce Status.Phase after 2nd reconcile = %q, want %q (now finalized)", gotReduce2.Status.Phase, tideprojectv1alpha3.LevelPhaseSucceeded)
	}
}

// TestDriveTournamentPlanSeamVerifyReachable_BudgetElapsed_FinalizesWithWarning
// proves the BOUNDED half: once the drive's own budget has elapsed with the
// host Plan still unvalidated, the round still finalizes (never wedged), but
// flips the condition to False with the missed reason and records a Warning
// Event — a genuine miss must be loud, never a silent V(0) log.
func TestDriveTournamentPlanSeamVerifyReachable_BudgetElapsed_FinalizesWithWarning(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project, hostPlan, reduce, winner, runnerUp, mergeMember, decisions, writerJob, carryJob := newMergeTestPlanSeamVerifyFixtures("budget")
	// hostPlan.Status.ValidationState stays empty for the whole test — the
	// drive must give up on its own bounded budget, never on validation
	// landing.

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, hostPlan, reduce, winner, runnerUp, mergeMember, writerJob, carryJob).
		WithStatusSubresource(reduce, winner, runnerUp, mergeMember, project, writerJob, carryJob, hostPlan).
		Build()
	markJobComplete(t, c, writerJob.Name)
	markJobComplete(t, c, carryJob.Name)

	recorder := record.NewFakeRecorder(10)
	r := newTournamentMergeTestReconciler(c, s)
	r.Deps.Recorder = recorder

	if _, err := r.ensureTournamentMerge(context.Background(), reduce, project, winner, []*tideprojectv1alpha3.Task{runnerUp}, []tideprojectv1alpha3.Task{*winner, *runnerUp}, decisions); err != nil {
		t.Fatalf("ensureTournamentMerge (1st): %v", err)
	}

	var gotReduce1 tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce1); err != nil {
		t.Fatalf("get reduce (after 1st): %v", err)
	}
	condIdx := -1
	for i := range gotReduce1.Status.Conditions {
		if gotReduce1.Status.Conditions[i].Type == tideprojectv1alpha3.ConditionTournamentPlanVerifyDrivePending {
			condIdx = i
		}
	}
	if condIdx == -1 {
		t.Fatalf("expected ConditionTournamentPlanVerifyDrivePending after the 1st reconcile; got %+v", gotReduce1.Status.Conditions)
	}

	// Back-date the drive's own clock past its bounded budget — simulates
	// "the host Plan never validated within the window" without a real
	// sleep (LastTransitionTime is the durable "first parked at" instant).
	backdated := gotReduce1.DeepCopy()
	backdated.Status.Conditions[condIdx].LastTransitionTime = metav1.NewTime(time.Now().Add(-(tournamentPlanSeamVerifyDriveBudget + time.Minute)))
	if err := c.Status().Update(context.Background(), backdated); err != nil {
		t.Fatalf("back-date drive condition: %v", err)
	}

	gate2, err := r.ensureTournamentMerge(context.Background(), backdated, project, winner, []*tideprojectv1alpha3.Task{runnerUp}, []tideprojectv1alpha3.Task{*winner, *runnerUp}, decisions)
	if err != nil {
		t.Fatalf("ensureTournamentMerge (2nd): %v", err)
	}
	if !gate2.shouldHalt {
		t.Error("ensureTournamentMerge (2nd): shouldHalt = false, want true (terminal Succeeded return, never wedged)")
	}

	var gotReduce2 tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce2); err != nil {
		t.Fatalf("get reduce (after 2nd): %v", err)
	}
	if gotReduce2.Status.Phase != tideprojectv1alpha3.LevelPhaseSucceeded {
		t.Errorf("reduce Status.Phase after 2nd reconcile = %q, want %q — a budget-elapsed miss must still finalize, never wedge the round", gotReduce2.Status.Phase, tideprojectv1alpha3.LevelPhaseSucceeded)
	}
	missedCond := meta.FindStatusCondition(gotReduce2.Status.Conditions, tideprojectv1alpha3.ConditionTournamentPlanVerifyDrivePending)
	if missedCond == nil || missedCond.Status != metav1.ConditionFalse || missedCond.Reason != tideprojectv1alpha3.ReasonTournamentPlanVerifyDriveMissed {
		t.Errorf("expected ConditionTournamentPlanVerifyDrivePending=False/%s after budget elapsed; got %+v", tideprojectv1alpha3.ReasonTournamentPlanVerifyDriveMissed, missedCond)
	}

	var gotHostPlan tideprojectv1alpha3.Plan
	if err := c.Get(context.Background(), types.NamespacedName{Name: hostPlan.Name, Namespace: "default"}, &gotHostPlan); err != nil {
		t.Fatalf("get host Plan: %v", err)
	}
	if gotHostPlan.Status.Phase != "" {
		t.Errorf("host Plan Status.Phase = %q, want empty — a budget-elapsed miss never drives the Plan, it only stops blocking the reduce's own finalize", gotHostPlan.Status.Phase)
	}

	select {
	case ev := <-recorder.Events:
		if !containsStr(ev, "Warning") {
			t.Errorf("expected a Warning event; got %q", ev)
		}
	default:
		t.Error("expected a recorded Warning Event on the reduce — a genuine miss must be loud, never a silent V(0) log")
	}
}

// TestDriveTournamentPlanSeamVerifyReachable_PriorMissedRecord_IsTerminal is
// the round-3 WR-01 regression: after the drive gives up
// (ConditionTournamentPlanVerifyDrivePending=False/Missed), a re-entry — the
// concrete path: planSeamVerifyDriveGaveUp -> finalizeTidepoolQuorumSucceeded
// fails transiently -> the retry re-runs the whole Succeeded branch -> drive,
// host Plan still unvalidated — must treat the prior Missed record as
// TERMINAL: return gaveUp immediately, never fall through to the stamp-True
// branch (which resets LastTransitionTime, re-parks another full budget,
// clobbers the durable Missed record with Waiting, and re-emits both Warning
// Events every cycle — an indefinite 2-min oscillation against a
// persistently failing finalize).
func TestDriveTournamentPlanSeamVerifyReachable_PriorMissedRecord_IsTerminal(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project, hostPlan, reduce, winner, _, _ := newMergeTestPlanRungFixtures("missedterm")
	// hostPlan.Status.ValidationState stays empty — validation never lands.

	// The prior give-up's durable record, already stamped by an earlier
	// reconcile's budget-elapsed branch.
	missedAt := metav1.NewTime(time.Now().Add(-30 * time.Second).Truncate(time.Second))
	reduce.Status.Conditions = []metav1.Condition{{
		Type:               tideprojectv1alpha3.ConditionTournamentPlanVerifyDrivePending,
		Status:             metav1.ConditionFalse,
		Reason:             tideprojectv1alpha3.ReasonTournamentPlanVerifyDriveMissed,
		Message:            "host Plan never validated within the drive budget",
		LastTransitionTime: missedAt,
	}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, hostPlan, reduce, winner).
		WithStatusSubresource(reduce, winner, project, hostPlan).
		Build()

	recorder := record.NewFakeRecorder(10)
	r := newTournamentMergeTestReconciler(c, s)
	r.Deps.Recorder = recorder

	got, err := r.driveTournamentPlanSeamVerifyReachable(context.Background(), winner, reduce)
	if err != nil {
		t.Fatalf("driveTournamentPlanSeamVerifyReachable: %v", err)
	}
	if got != planSeamVerifyDriveGaveUp {
		t.Errorf("driveTournamentPlanSeamVerifyReachable = %v, want planSeamVerifyDriveGaveUp — a prior Missed record is terminal, the clock must never restart", got)
	}

	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	cond := meta.FindStatusCondition(gotReduce.Status.Conditions, tideprojectv1alpha3.ConditionTournamentPlanVerifyDrivePending)
	if cond == nil || cond.Status != metav1.ConditionFalse || cond.Reason != tideprojectv1alpha3.ReasonTournamentPlanVerifyDriveMissed {
		t.Errorf("drive condition after re-entry = %+v, want the durable False/%s record preserved (never clobbered back to Waiting)", cond, tideprojectv1alpha3.ReasonTournamentPlanVerifyDriveMissed)
	}
	if cond != nil && !cond.LastTransitionTime.Equal(&missedAt) {
		t.Errorf("drive condition LastTransitionTime = %v, want the original miss instant %v (the clock must never reset)", cond.LastTransitionTime, missedAt)
	}

	select {
	case ev := <-recorder.Events:
		t.Errorf("unexpected Event %q on the terminal-Missed re-entry — the loud give-up already fired once; re-entries must not duplicate the Warning noise", ev)
	default:
	}
}

// ============================================================
// (3b) Plan 61-19 gap 3 leg 1: a terminal merge member skips the prompt
// gate entirely — reporter Jobs carry TTLSecondsAfterFinished: 300 and the
// merge/salvage stage routinely outlives that window; re-staging an
// already-consumed prompt is pure hazard (61-VERIFICATION.md gap 3 missing
// bullet 1).
// ============================================================

// TestEnsureTournamentMerge_TerminalMember_SkipsPromptGate proves a
// Succeeded merge member with NO prompt-writer Job present (the TTL-GC'd
// state) never re-Creates the writer Job — it proceeds straight down the
// Succeeded branch (winner stamp + carry attempt) instead of re-parking on
// promptWritePending.
func TestEnsureTournamentMerge_TerminalMember_SkipsPromptGate(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project, hostPlan, reduce, winner, runnerUp, decisions := newMergeTestPlanRungFixtures("terminal")

	mergeName := tournamentMergeMemberName(reduce)
	mergeUID := types.UID(mergeName + "-uid")
	mergeMember := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: mergeName, Namespace: "default", UID: mergeUID},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             hostPlan.Name,
			Rung:                "plan",
			FilesTouched:        []string{mergeName},
			DeclaredOutputPaths: []string{mergeName},
			PromptPath:          tournamentPromptPathPrefix + reduce.Name + "/merge/prompt.md",
			SharedContext:       "graft prompt",
		},
		Status: tideprojectv1alpha3.TaskStatus{Phase: tideprojectv1alpha3.LevelPhaseSucceeded},
	}
	// TTL-GC'd state: deliberately NO prompt-writer Job object in the fake
	// client — pre-fix, ensureRoundPromptWritten's NotFound branch would
	// re-Create one.

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, hostPlan, reduce, winner, runnerUp, mergeMember).
		WithStatusSubresource(reduce, winner, runnerUp, mergeMember, project).
		Build()
	r := newTournamentMergeTestReconciler(c, s)

	if _, err := r.ensureTournamentMerge(context.Background(), reduce, project, winner, []*tideprojectv1alpha3.Task{runnerUp}, []tideprojectv1alpha3.Task{*winner, *runnerUp}, decisions); err != nil {
		t.Fatalf("ensureTournamentMerge: %v", err)
	}

	writerJobName := RoundPromptWriterJobNameFor(mergeUID)
	var writerJob batchv1.Job
	if getErr := c.Get(context.Background(), types.NamespacedName{Name: writerJobName, Namespace: "default"}, &writerJob); getErr == nil {
		t.Errorf("a prompt-writer Job %q was re-Created for a terminal (Succeeded) merge member — want zero re-staging of an already-consumed prompt", writerJobName)
	}

	// The Succeeded branch must have been entered directly: winner re-stamp
	// + a winner-carry reporter Job spawned — reuses the same assertions
	// TestEnsureTournamentMerge_WinnerCarry_KeyedOnMergeMemberUID_AndD06NoVerdictSubstitution
	// makes for a terminal member reached via the ordinary (staged) path.
	var gotMerge tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: mergeName, Namespace: "default"}, &gotMerge); err != nil {
		t.Fatalf("get merge member: %v", err)
	}
	if gotMerge.Labels[owner.LabelTidepoolWinner] != "true" {
		t.Errorf("merge member LabelTidepoolWinner = %q, want %q — the Succeeded branch must be entered directly", gotMerge.Labels[owner.LabelTidepoolWinner], "true")
	}
	carryJobName := WinnerCarryReporterJobNameFor(mergeUID)
	var carryJob batchv1.Job
	if getErr := c.Get(context.Background(), types.NamespacedName{Name: carryJobName, Namespace: "default"}, &carryJob); getErr != nil {
		t.Errorf("expected a winner-carry reporter Job %q to be spawned (Succeeded branch reached): %v", carryJobName, getErr)
	}
}

// TestRetryOrExhaustTournamentMerge_RefusesToDeleteNonFailedMember proves
// retryOrExhaustTournamentMerge never deletes a merge member whose phase is
// not Failed, and never burns a seam loop iteration when it refuses: a
// RUNNING merge member whose prompt-writer Job has Failed transiently must
// stay alive, park on a bounded requeue, and leave the seam's
// LoopStatus.Iteration untouched (61-VERIFICATION.md gap 3 missing bullet
// 3) — a TTL-GC'd re-created prompt-writer's transient failure must never
// kill a live Running (or Succeeded) merge member.
func TestRetryOrExhaustTournamentMerge_RefusesToDeleteNonFailedMember(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project, hostPlan, reduce, winner, runnerUp, decisions := newMergeTestPlanRungFixtures("live")

	mergeName := tournamentMergeMemberName(reduce)
	mergeUID := types.UID(mergeName + "-uid")
	mergeMember := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: mergeName, Namespace: "default", UID: mergeUID},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             hostPlan.Name,
			Rung:                "plan",
			FilesTouched:        []string{mergeName},
			DeclaredOutputPaths: []string{mergeName},
			PromptPath:          tournamentPromptPathPrefix + reduce.Name + "/merge/prompt.md",
			SharedContext:       "graft prompt",
		},
		Status: tideprojectv1alpha3.TaskStatus{Phase: tideprojectv1alpha3.LevelPhaseRunning},
	}
	writerJob := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: RoundPromptWriterJobNameFor(mergeUID), Namespace: "default"}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, hostPlan, reduce, winner, runnerUp, mergeMember, writerJob).
		WithStatusSubresource(reduce, winner, runnerUp, mergeMember, hostPlan, project, writerJob).
		Build()
	markJobFailed(t, c, writerJob.Name)

	recorder := record.NewFakeRecorder(10)
	r := newTournamentMergeTestReconciler(c, s)
	r.Deps.Recorder = recorder

	gate, err := r.ensureTournamentMerge(context.Background(), reduce, project, winner, []*tideprojectv1alpha3.Task{runnerUp}, []tideprojectv1alpha3.Task{*winner, *runnerUp}, decisions)
	if err != nil {
		t.Fatalf("ensureTournamentMerge: %v", err)
	}
	if !gate.shouldHalt {
		t.Error("ensureTournamentMerge: shouldHalt = false, want true (refusal parks)")
	}
	if gate.result.RequeueAfter <= 0 {
		t.Errorf("ensureTournamentMerge: RequeueAfter = %v, want > 0 — a refusal must never be a silent, unrequeued halt", gate.result.RequeueAfter)
	}

	var stillThere tideprojectv1alpha3.Task
	if getErr := c.Get(context.Background(), types.NamespacedName{Name: mergeName, Namespace: "default"}, &stillThere); getErr != nil {
		t.Fatalf("merge member %q was deleted; want it to still exist (phase=Running, not Failed): %v", mergeName, getErr)
	}

	var gotPlan tideprojectv1alpha3.Plan
	if err := c.Get(context.Background(), types.NamespacedName{Name: hostPlan.Name, Namespace: "default"}, &gotPlan); err != nil {
		t.Fatalf("get host plan: %v", err)
	}
	if gotPlan.Status.LoopStatus.Iteration != 0 {
		t.Errorf("host plan Status.LoopStatus.Iteration = %d, want 0 — the seam's loop budget must not be consumed on a refusal", gotPlan.Status.LoopStatus.Iteration)
	}

	select {
	case ev := <-recorder.Events:
		if !containsStr(ev, "Warning") {
			t.Errorf("expected a Warning event; got %q", ev)
		}
	default:
		t.Error("expected a recorded Warning Event on refusal — an operator must be able to see a live member was spared")
	}
}

// TestRetryOrExhaustTournamentMerge_NeverDispatchedMember_DeletesAndConsumesRetry
// is the round-3 CR-01 RED-first regression: on the promptWriteFailed route
// the merge member can NEVER be Failed — ensureTournamentMerge always
// creates-or-fetches it before the prompt gate runs, and a member whose
// prompt never staged cannot dispatch (its own reconcile parks via
// parkTournamentMergePromptWriteFailed, which stamps a condition but never a
// phase) — so a refusal guard keyed on "phase != Failed" ALONE turns the
// whole prompt-writer failure class into an infinite 10s park loop: no
// iteration bump, no delete, no exhaustion terminal, and
// escalateFilterSeamExhausted unreachable forever. A never-dispatched member
// (phase ""/Pending AND no RoundPromptStagedUID) carries no live billable
// Job and no materialized product, so it is always safe to delete — the
// pre-61-19 bounded-retry contract must hold for a genuinely failing
// prompt-writer (bad reporter image, unbound PVC, RBAC denial).
func TestRetryOrExhaustTournamentMerge_NeverDispatchedMember_DeletesAndConsumesRetry(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project, hostPlan, reduce, winner, runnerUp, decisions := newMergeTestPlanRungFixtures("neverdisp")

	mergeName := tournamentMergeMemberName(reduce)
	mergeUID := types.UID(mergeName + "-uid")
	// Phase deliberately EMPTY and RoundPromptStagedUID unset: the member was
	// created but its prompt never staged — the promptWriteFailed route's
	// common (and pre-fix, permanently wedging) case.
	mergeMember := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: mergeName, Namespace: "default", UID: mergeUID},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             hostPlan.Name,
			Rung:                "plan",
			FilesTouched:        []string{mergeName},
			DeclaredOutputPaths: []string{mergeName},
			PromptPath:          tournamentPromptPathPrefix + reduce.Name + "/merge/prompt.md",
			SharedContext:       "graft prompt",
		},
	}
	writerJob := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: RoundPromptWriterJobNameFor(mergeUID), Namespace: "default"}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, hostPlan, reduce, winner, runnerUp, mergeMember, writerJob).
		WithStatusSubresource(reduce, winner, runnerUp, mergeMember, hostPlan, project, writerJob).
		Build()
	markJobFailed(t, c, writerJob.Name)

	r := newTournamentMergeTestReconciler(c, s)

	gate, err := r.ensureTournamentMerge(context.Background(), reduce, project, winner, []*tideprojectv1alpha3.Task{runnerUp}, []tideprojectv1alpha3.Task{*winner, *runnerUp}, decisions)
	if err != nil {
		t.Fatalf("ensureTournamentMerge: %v", err)
	}
	if !gate.shouldHalt {
		t.Error("ensureTournamentMerge: shouldHalt = false, want true (bounded retry parks)")
	}
	if gate.result.RequeueAfter <= 0 {
		t.Errorf("ensureTournamentMerge: RequeueAfter = %v, want > 0 (bounded retry park)", gate.result.RequeueAfter)
	}

	var gotPlan tideprojectv1alpha3.Plan
	if err := c.Get(context.Background(), types.NamespacedName{Name: hostPlan.Name, Namespace: "default"}, &gotPlan); err != nil {
		t.Fatalf("get host plan: %v", err)
	}
	if gotPlan.Status.LoopStatus.Iteration != 1 {
		t.Errorf("host plan Status.LoopStatus.Iteration = %d, want 1 — a genuinely failing prompt-writer must consume the seam's bounded loop budget (CR-01: otherwise exhaustion is unreachable and the round wedges forever)", gotPlan.Status.LoopStatus.Iteration)
	}

	var stale tideprojectv1alpha3.Task
	if getErr := c.Get(context.Background(), types.NamespacedName{Name: mergeName, Namespace: "default"}, &stale); getErr == nil {
		t.Errorf("never-dispatched merge member %q still exists after the bounded retry — want it deleted so the SAME deterministic name can be re-Created fresh (phase=%q)", mergeName, stale.Status.Phase)
	}
}

// TestRetryOrExhaustTournamentMerge_StagedPromptPendingMember_StillRefused
// pins CR-01's load-bearing boundary: a Pending member whose prompt IS
// staged (RoundPromptStagedUID non-empty) may dispatch between this
// reconcile and the delete — the phase check alone is not sufficient — so
// the refusal guard must still spare it: no delete, no seam loop-budget
// burn, a bounded re-park only.
func TestRetryOrExhaustTournamentMerge_StagedPromptPendingMember_StillRefused(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project, hostPlan, reduce, winner, runnerUp, _ := newMergeTestPlanRungFixtures("stagedpend")

	mergeName := tournamentMergeMemberName(reduce)
	mergeUID := types.UID(mergeName + "-uid")
	mergeMember := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: mergeName, Namespace: "default", UID: mergeUID},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             hostPlan.Name,
			Rung:                "plan",
			FilesTouched:        []string{mergeName},
			DeclaredOutputPaths: []string{mergeName},
			PromptPath:          tournamentPromptPathPrefix + reduce.Name + "/merge/prompt.md",
			SharedContext:       "graft prompt",
		},
		Status: tideprojectv1alpha3.TaskStatus{
			Phase:                tideprojectv1alpha3.LevelPhasePending,
			RoundPromptStagedUID: "stagedpend-writer-job-uid",
		},
	}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, hostPlan, reduce, winner, runnerUp, mergeMember).
		WithStatusSubresource(reduce, winner, runnerUp, mergeMember, hostPlan, project).
		Build()

	recorder := record.NewFakeRecorder(10)
	r := newTournamentMergeTestReconciler(c, s)
	r.Deps.Recorder = recorder

	gate, err := r.retryOrExhaustTournamentMerge(context.Background(), reduce, project, winner, []*tideprojectv1alpha3.Task{runnerUp}, mergeName)
	if err != nil {
		t.Fatalf("retryOrExhaustTournamentMerge: %v", err)
	}
	if !gate.shouldHalt {
		t.Error("retryOrExhaustTournamentMerge: shouldHalt = false, want true (refusal parks)")
	}
	if gate.result.RequeueAfter <= 0 {
		t.Errorf("retryOrExhaustTournamentMerge: RequeueAfter = %v, want > 0 (refusal must re-park, never silently halt)", gate.result.RequeueAfter)
	}

	var stillThere tideprojectv1alpha3.Task
	if getErr := c.Get(context.Background(), types.NamespacedName{Name: mergeName, Namespace: "default"}, &stillThere); getErr != nil {
		t.Fatalf("staged-prompt Pending merge member %q was deleted; want it spared (it may dispatch between reconcile and delete): %v", mergeName, getErr)
	}

	var gotPlan tideprojectv1alpha3.Plan
	if err := c.Get(context.Background(), types.NamespacedName{Name: hostPlan.Name, Namespace: "default"}, &gotPlan); err != nil {
		t.Fatalf("get host plan: %v", err)
	}
	if gotPlan.Status.LoopStatus.Iteration != 0 {
		t.Errorf("host plan Status.LoopStatus.Iteration = %d, want 0 — the seam's loop budget must not be consumed on a refusal", gotPlan.Status.LoopStatus.Iteration)
	}
}

// TestRetryOrExhaustTournamentMerge_TransientMemberGetError_ReturnsError is
// the round-3 WR-02 regression: the member always exists at this call site
// (created/fetched by ensureTournamentMerge moments earlier), so a
// non-NotFound Get error is a transient API failure — it must propagate as
// an ordinary reconcile error (controller-runtime retries with the state
// actually observed), never bypass the refusal guard AND the delete while
// still burning a seam loop iteration on partial information. Repeated
// transient errors could otherwise exhaust the whole bounded budget without
// a single real retry lap ever happening — and, on the promptWriteFailed
// route, while the member is live.
func TestRetryOrExhaustTournamentMerge_TransientMemberGetError_ReturnsError(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project, hostPlan, reduce, winner, runnerUp, _ := newMergeTestPlanRungFixtures("transget")

	mergeName := tournamentMergeMemberName(reduce)
	mergeUID := types.UID(mergeName + "-uid")
	mergeMember := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: mergeName, Namespace: "default", UID: mergeUID},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             hostPlan.Name,
			Rung:                "plan",
			FilesTouched:        []string{mergeName},
			DeclaredOutputPaths: []string{mergeName},
			PromptPath:          tournamentPromptPathPrefix + reduce.Name + "/merge/prompt.md",
			SharedContext:       "graft prompt",
		},
		Status: tideprojectv1alpha3.TaskStatus{Phase: tideprojectv1alpha3.LevelPhaseRunning},
	}

	transientErr := fmt.Errorf("transient: connection refused")
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, hostPlan, reduce, winner, runnerUp, mergeMember).
		WithStatusSubresource(reduce, winner, runnerUp, mergeMember, hostPlan, project).
		WithInterceptorFuncs(interceptor.Funcs{
			Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if _, isTask := obj.(*tideprojectv1alpha3.Task); isTask && key.Name == mergeName {
					return transientErr
				}
				return cl.Get(ctx, key, obj, opts...)
			},
		}).
		Build()

	r := newTournamentMergeTestReconciler(c, s)

	_, err := r.retryOrExhaustTournamentMerge(context.Background(), reduce, project, winner, []*tideprojectv1alpha3.Task{runnerUp}, mergeName)
	if err == nil {
		t.Fatal("retryOrExhaustTournamentMerge error = nil, want the transient member-Get error propagated so controller-runtime retries")
	}
	if !strings.Contains(err.Error(), "connection refused") {
		t.Errorf("retryOrExhaustTournamentMerge error = %v, want it to wrap the transient Get error", err)
	}

	var gotPlan tideprojectv1alpha3.Plan
	if getErr := c.Get(context.Background(), types.NamespacedName{Name: hostPlan.Name, Namespace: "default"}, &gotPlan); getErr != nil {
		t.Fatalf("get host plan: %v", getErr)
	}
	if gotPlan.Status.LoopStatus.Iteration != 0 {
		t.Errorf("host plan Status.LoopStatus.Iteration = %d, want 0 — a transient Get error must never burn a seam loop iteration on partial information", gotPlan.Status.LoopStatus.Iteration)
	}
}

// ============================================================
// (3c) Plan 61-19 gap 3 leg 2: a durable RoundPromptStagedUID marker closes
// ensureRoundPromptWritten's name-only spawn gate for good — this is the
// SHARED chokepoint also used by the generate-and-filter round SEED path
// (tidepool_filter_test.go), so this fix covers both callers.
// ============================================================

// TestEnsureRoundPromptWritten_TTLGCdWriter_DoesNotReopenGate proves that
// once a Task's prompt-writer Job has been observed Succeeded, a subsequent
// TTL-GC of that Job (reporter_jobspec.go TTLSecondsAfterFinished: 300)
// never re-opens the staging gate: the durable marker short-circuits the
// name-only Get, so the second call returns promptWriteDone with ZERO
// re-Created Jobs — never a re-park to promptWritePending.
func TestEnsureRoundPromptWritten_TTLGCdWriter_DoesNotReopenGate(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newTournamentTestProject("roundprompt-ttlgc-proj")
	task := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "roundprompt-ttlgc-task", Namespace: "default", UID: types.UID("roundprompt-ttlgc-task-uid")},
		Spec: tideprojectv1alpha3.TaskSpec{
			PromptPath: "generate-filter/roundprompt-ttlgc-task/prompt.md",
		},
	}
	// UID set explicitly — the fake client (unlike a real apiserver) does
	// NOT auto-assign one on Create, and the marker's whole point is to
	// carry a real, distinguishing Job UID (never an empty string, which
	// would be indistinguishable from "never staged").
	writerJob := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: RoundPromptWriterJobNameFor(task.UID), Namespace: "default", UID: types.UID("roundprompt-ttlgc-writer-job-uid")}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, task, writerJob).
		WithStatusSubresource(task, project, writerJob).
		Build()
	markJobComplete(t, c, writerJob.Name)

	r := newTournamentMergeTestReconciler(c, s)

	if _, outcome, err := r.ensureRoundPromptWritten(context.Background(), task, project); err != nil {
		t.Fatalf("ensureRoundPromptWritten (1st): %v", err)
	} else if outcome != promptWriteDone {
		t.Fatalf("ensureRoundPromptWritten (1st) outcome = %v, want promptWriteDone", outcome)
	}

	// TTL-GC: the writer Job is deleted out from under the Task, mirroring
	// reporter_jobspec.go's TTLSecondsAfterFinished: 300 firing mid-salvage.
	if err := c.Delete(context.Background(), writerJob); err != nil {
		t.Fatalf("delete writer job (simulating TTL-GC): %v", err)
	}

	var gotTask tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: task.Name, Namespace: "default"}, &gotTask); err != nil {
		t.Fatalf("get task: %v", err)
	}

	_, outcome2, err := r.ensureRoundPromptWritten(context.Background(), &gotTask, project)
	if err != nil {
		t.Fatalf("ensureRoundPromptWritten (2nd, post-TTL-GC): %v", err)
	}
	if outcome2 != promptWriteDone {
		t.Errorf("ensureRoundPromptWritten (2nd, post-TTL-GC) outcome = %v, want promptWriteDone — the durable marker must close the gate for good", outcome2)
	}

	var reCreated batchv1.Job
	if getErr := c.Get(context.Background(), types.NamespacedName{Name: writerJob.Name, Namespace: "default"}, &reCreated); getErr == nil {
		t.Errorf("a prompt-writer Job %q was re-Created after TTL-GC — want zero re-staging once the marker is durable", writerJob.Name)
	}
}

// ============================================================
// (5) bounded merge retry — a Failed merge Job retries ONLY the merge
// member (never a fresh N-candidate round), bounded by the seam's
// LoopPolicy, and parks requireApproval on exhaustion.
// ============================================================

// TestEnsureTournamentMerge_FailedMerge_BoundedRetry_DeletesAndReparks proves
// a Failed merge member at the "plan" rung (LoopPolicy.MaxIterations>=1, the
// house default) retries ONLY the merge stage: the failed merge member is
// deleted (so its deterministic name can be re-Created fresh), the seam's
// OWN LoopStatus.Iteration increments, and the reduce parks Pending — never
// Failed, never a fresh N-candidate round (no new tidepool-group-labeled
// sibling Task is ever created by this call).
func TestEnsureTournamentMerge_FailedMerge_BoundedRetry_DeletesAndReparks(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project, hostPlan, reduce, winner, runnerUp, decisions := newMergeTestPlanRungFixtures("retry")

	mergeName := tournamentMergeMemberName(reduce)
	mergeUID := types.UID(mergeName + "-uid")
	mergeMember := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: mergeName, Namespace: "default", UID: mergeUID},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             hostPlan.Name,
			Rung:                "plan",
			FilesTouched:        []string{mergeName},
			DeclaredOutputPaths: []string{mergeName},
			PromptPath:          tournamentPromptPathPrefix + reduce.Name + "/merge/prompt.md",
			SharedContext:       "graft prompt",
		},
		Status: tideprojectv1alpha3.TaskStatus{Phase: tideprojectv1alpha3.LevelPhaseFailed},
	}
	writerJob := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: RoundPromptWriterJobNameFor(mergeUID), Namespace: "default"}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, hostPlan, reduce, winner, runnerUp, mergeMember, writerJob).
		WithStatusSubresource(reduce, winner, runnerUp, mergeMember, hostPlan, project, writerJob).
		Build()
	markJobComplete(t, c, writerJob.Name)

	r := newTournamentMergeTestReconciler(c, s)

	gate, err := r.ensureTournamentMerge(context.Background(), reduce, project, winner, []*tideprojectv1alpha3.Task{runnerUp}, []tideprojectv1alpha3.Task{*winner, *runnerUp}, decisions)
	if err != nil {
		t.Fatalf("ensureTournamentMerge: %v", err)
	}
	if !gate.shouldHalt {
		t.Error("ensureTournamentMerge: shouldHalt = false, want true (retry parks)")
	}

	var gotPlan tideprojectv1alpha3.Plan
	if err := c.Get(context.Background(), types.NamespacedName{Name: hostPlan.Name, Namespace: "default"}, &gotPlan); err != nil {
		t.Fatalf("get host plan: %v", err)
	}
	if gotPlan.Status.LoopStatus.Iteration != 1 {
		t.Errorf("host plan Status.LoopStatus.Iteration = %d, want 1 (one bounded merge-only retry consumed)", gotPlan.Status.LoopStatus.Iteration)
	}

	var stale tideprojectv1alpha3.Task
	if getErr := c.Get(context.Background(), types.NamespacedName{Name: mergeName, Namespace: "default"}, &stale); getErr == nil {
		t.Errorf("failed merge member %q still exists after retry — want it deleted so the SAME deterministic name can be re-Created fresh", mergeName)
	}

	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	if gotReduce.Status.Phase == tideprojectv1alpha3.LevelPhaseFailed {
		t.Error("reduce phase = Failed, want Pending (parked for the bounded merge-only retry)")
	}
	if gotReduce.Status.Phase == tideprojectv1alpha3.LevelPhaseSucceeded {
		t.Error("reduce phase = Succeeded, want never on a merge failure")
	}

	// Never a fresh N-candidate round: no NEW tidepool-group-labeled sibling
	// Task exists beyond the original winner/runnerUp fixtures.
	var tasks tideprojectv1alpha3.TaskList
	if err := c.List(context.Background(), &tasks, client.InNamespace("default")); err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	wantNames := map[string]bool{reduce.Name: true, winner.Name: true, runnerUp.Name: true}
	for i := range tasks.Items {
		if !wantNames[tasks.Items[i].Name] {
			t.Errorf("unexpected Task %q present after a bounded merge retry — no fresh N-candidate round may be created", tasks.Items[i].Name)
		}
	}
}

// TestEnsureTournamentMerge_FailedMerge_Exhausted_ParksSeamAwaitingApproval
// mirrors TestTournamentZeroClearRouting's own phase-seam exhaustion
// assertions: a "phase" rung has NO iterations remaining
// (ResolveLoopPolicy's hardcoded maxIterations:0 clamp), so a Failed merge
// member routes straight to the seam's onExhaustion=requireApproval park —
// never a retry, never a false Succeeded.
func TestEnsureTournamentMerge_FailedMerge_Exhausted_ParksSeamAwaitingApproval(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newTournamentTestProject("tourn-merge-exhaust-proj")
	targetPhase := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "target-phase-merge-exhaust", Namespace: "default", UID: types.UID("target-phase-merge-exhaust-uid")},
	}
	hostPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "host-plan-merge-exhaust", Namespace: "default", UID: types.UID("host-plan-merge-exhaust-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "target-phase-merge-exhaust"},
	}
	reduce := newTournamentReduceFixture("reduce-merge-exhaust", 2)
	reduce.Spec.Tidepool.Rung = "phase"

	winner := newTournamentCandidateFixture("reduce-merge-exhaust-s0", 0)
	winner.Spec.Rung = "phase"
	winner.Spec.PlanRef = "host-plan-merge-exhaust"

	runnerUp := newTournamentCandidateFixture("reduce-merge-exhaust-s1", 1)
	runnerUp.Spec.Rung = "phase"
	runnerUp.Spec.PlanRef = "host-plan-merge-exhaust"

	decisions := map[string]pkgdispatch.GateDecision{
		winner.Name:   {Verdict: pkgdispatch.VerdictApproved, Summary: "clean decomposition"},
		runnerUp.Name: {Verdict: pkgdispatch.VerdictApproved, Summary: "minor extra coverage"},
	}

	mergeName := tournamentMergeMemberName(reduce)
	mergeUID := types.UID(mergeName + "-uid")
	mergeMember := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: mergeName, Namespace: "default", UID: mergeUID},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             "host-plan-merge-exhaust",
			Rung:                "phase",
			FilesTouched:        []string{mergeName},
			DeclaredOutputPaths: []string{mergeName},
			PromptPath:          tournamentPromptPathPrefix + reduce.Name + "/merge/prompt.md",
			SharedContext:       "graft prompt",
		},
		Status: tideprojectv1alpha3.TaskStatus{Phase: tideprojectv1alpha3.LevelPhaseFailed},
	}
	writerJob := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: RoundPromptWriterJobNameFor(mergeUID), Namespace: "default"}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, targetPhase, hostPlan, reduce, winner, runnerUp, mergeMember, writerJob).
		WithStatusSubresource(targetPhase, reduce, winner, runnerUp, mergeMember, project, writerJob).
		Build()
	markJobComplete(t, c, writerJob.Name)

	r := newTournamentMergeTestReconciler(c, s)

	if _, err := r.ensureTournamentMerge(context.Background(), reduce, project, winner, []*tideprojectv1alpha3.Task{runnerUp}, []tideprojectv1alpha3.Task{*winner, *runnerUp}, decisions); err != nil {
		t.Fatalf("ensureTournamentMerge: %v", err)
	}

	var gotPhase tideprojectv1alpha3.Phase
	if err := c.Get(context.Background(), types.NamespacedName{Name: "target-phase-merge-exhaust", Namespace: "default"}, &gotPhase); err != nil {
		t.Fatalf("get target phase: %v", err)
	}
	if gotPhase.Status.Phase != tideprojectv1alpha3.LevelPhaseAwaitingApproval {
		t.Errorf("target phase Phase = %q, want %q (phase-level default onExhaustion=requireApproval)", gotPhase.Status.Phase, tideprojectv1alpha3.LevelPhaseAwaitingApproval)
	}

	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}
	if gotReduce.Status.Phase == tideprojectv1alpha3.LevelPhaseSucceeded {
		t.Error("reduce phase = Succeeded, want never on an exhausted merge failure")
	}

	// Never a fresh N-candidate round on exhaustion either.
	var tasks tideprojectv1alpha3.TaskList
	if err := c.List(context.Background(), &tasks, client.InNamespace("default")); err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	wantNames := map[string]bool{reduce.Name: true, winner.Name: true, runnerUp.Name: true, mergeName: true}
	for i := range tasks.Items {
		if !wantNames[tasks.Items[i].Name] {
			t.Errorf("unexpected Task %q present after exhaustion — no fresh N-candidate round may be created", tasks.Items[i].Name)
		}
	}
}
