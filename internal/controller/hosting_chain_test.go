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

// hosting_chain_test.go — Phase 59 Plan 07 (FAN-04 D-01/D-02/D-03/D-17)
// coverage:
//
//	Task 1: ensureRungHostingChain — per-rung scratch chain synthesis
//	(plain Go tests, fake client, mirrors tidepool_rails_test.go's Part A
//	Set/Idempotent/NilSafe shape).
//	Task 2: triggerGenerateFilterRound — the shared round-trigger check, and
//	the two seam reconcilers' (Plan/Phase) scratch-host self-guard.
package controller

import (
	"context"
	"strings"
	"testing"

	batchv1 "k8s.io/api/batch/v1"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// ============================================================
// Task 1: ensureRungHostingChain
// ============================================================

func hostingChainTestProject(name string) *tideprojectv1alpha3.Project {
	return &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "ns-a", UID: types.UID(name + "-uid")},
	}
}

func hostingChainTestMilestone(name, projectRef string) *tideprojectv1alpha3.Milestone {
	return &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "ns-a", UID: types.UID(name + "-uid")},
		Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: projectRef},
	}
}

func hostingChainTestPhase(name, milestoneRef string) *tideprojectv1alpha3.Phase {
	return &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "ns-a", UID: types.UID(name + "-uid")},
		Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: milestoneRef},
	}
}

func hostingChainTestPlan(name, phaseRef string) *tideprojectv1alpha3.Plan {
	return &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "ns-a", UID: types.UID(name + "-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: phaseRef},
	}
}

func TestEnsureRungHostingChain_Plan_NoSynthesis(t *testing.T) {
	s := fakeSchemeWithAll(t)
	plan := hostingChainTestPlan("target-plan", "some-phase")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(plan).Build()

	planRef, err := ensureRungHostingChain(context.Background(), c, s, "plan", plan, "proj", "proj-uid", "round-1")
	if err != nil {
		t.Fatalf("ensureRungHostingChain: %v", err)
	}
	if planRef != "target-plan" {
		t.Errorf("planRef = %q, want %q", planRef, "target-plan")
	}

	var plans tideprojectv1alpha3.PlanList
	if lErr := c.List(context.Background(), &plans); lErr != nil {
		t.Fatalf("list plans: %v", lErr)
	}
	if len(plans.Items) != 1 {
		t.Errorf("plan rung created scratch CRs: got %d Plans, want 1 (the target itself, zero synthesized)", len(plans.Items))
	}
}

func TestEnsureRungHostingChain_Phase_OneScratchPlan(t *testing.T) {
	s := fakeSchemeWithAll(t)
	phase := hostingChainTestPhase("target-phase", "some-milestone")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(phase).Build()

	planRef, err := ensureRungHostingChain(context.Background(), c, s, "phase", phase, "proj", "proj-uid", "round-2")
	if err != nil {
		t.Fatalf("ensureRungHostingChain: %v", err)
	}
	wantName := "round-2-host-plan"
	if planRef != wantName {
		t.Errorf("planRef = %q, want %q", planRef, wantName)
	}

	var scratch tideprojectv1alpha3.Plan
	if gErr := c.Get(context.Background(), client.ObjectKey{Namespace: "ns-a", Name: wantName}, &scratch); gErr != nil {
		t.Fatalf("get scratch plan: %v", gErr)
	}
	if scratch.Spec.PhaseRef != "target-phase" {
		t.Errorf("scratch plan PhaseRef = %q, want %q", scratch.Spec.PhaseRef, "target-phase")
	}
	if scratch.Labels[owner.LabelGenerateFilterHost] != "true" {
		t.Errorf("scratch plan missing host-marker label: %v", scratch.Labels)
	}
	assertOwnedBy(t, scratch.OwnerReferences, "Phase", "target-phase", phase.UID)

	var plans tideprojectv1alpha3.PlanList
	if lErr := c.List(context.Background(), &plans); lErr != nil {
		t.Fatalf("list plans: %v", lErr)
	}
	if len(plans.Items) != 1 {
		t.Errorf("phase rung scratch CR count: got %d Plans, want 1", len(plans.Items))
	}
}

func TestEnsureRungHostingChain_Milestone_ScratchPhaseAndPlan(t *testing.T) {
	s := fakeSchemeWithAll(t)
	ms := hostingChainTestMilestone("target-ms", "some-project")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ms).Build()

	planRef, err := ensureRungHostingChain(context.Background(), c, s, "milestone", ms, "proj", "proj-uid", "round-3")
	if err != nil {
		t.Fatalf("ensureRungHostingChain: %v", err)
	}
	wantPlanName := "round-3-host-plan"
	wantPhaseName := "round-3-host-phase"
	if planRef != wantPlanName {
		t.Errorf("planRef = %q, want %q", planRef, wantPlanName)
	}

	var scratchPhase tideprojectv1alpha3.Phase
	if gErr := c.Get(context.Background(), client.ObjectKey{Namespace: "ns-a", Name: wantPhaseName}, &scratchPhase); gErr != nil {
		t.Fatalf("get scratch phase: %v", gErr)
	}
	if scratchPhase.Spec.MilestoneRef != "target-ms" {
		t.Errorf("scratch phase MilestoneRef = %q, want %q", scratchPhase.Spec.MilestoneRef, "target-ms")
	}
	if scratchPhase.Labels[owner.LabelGenerateFilterHost] != "true" {
		t.Errorf("scratch phase missing host-marker label: %v", scratchPhase.Labels)
	}
	assertOwnedBy(t, scratchPhase.OwnerReferences, "Milestone", "target-ms", ms.UID)

	var scratchPlan tideprojectv1alpha3.Plan
	if gErr := c.Get(context.Background(), client.ObjectKey{Namespace: "ns-a", Name: wantPlanName}, &scratchPlan); gErr != nil {
		t.Fatalf("get scratch plan: %v", gErr)
	}
	if scratchPlan.Spec.PhaseRef != wantPhaseName {
		t.Errorf("scratch plan PhaseRef = %q, want %q (the scratch Phase, not the target Milestone)", scratchPlan.Spec.PhaseRef, wantPhaseName)
	}
	if scratchPlan.Labels[owner.LabelGenerateFilterHost] != "true" {
		t.Errorf("scratch plan missing host-marker label: %v", scratchPlan.Labels)
	}
	// D-17: cascaded under the round's REAL target (the Milestone), never
	// under the scratch Phase.
	assertOwnedBy(t, scratchPlan.OwnerReferences, "Milestone", "target-ms", ms.UID)

	var plans tideprojectv1alpha3.PlanList
	if lErr := c.List(context.Background(), &plans); lErr != nil {
		t.Fatalf("list plans: %v", lErr)
	}
	var phases tideprojectv1alpha3.PhaseList
	if lErr := c.List(context.Background(), &phases); lErr != nil {
		t.Fatalf("list phases: %v", lErr)
	}
	if len(plans.Items) != 1 || len(phases.Items) != 1 {
		t.Errorf("milestone rung scratch CR count: got %d Plans + %d Phases, want 1 + 1 (=2 total)", len(plans.Items), len(phases.Items))
	}
}

func TestEnsureRungHostingChain_Project_OneScratchPlan(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := hostingChainTestProject("target-proj")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(project).Build()

	planRef, err := ensureRungHostingChain(context.Background(), c, s, "project", project, "proj", "proj-uid", "round-4")
	if err != nil {
		t.Fatalf("ensureRungHostingChain: %v", err)
	}
	wantName := "round-4-host-plan"
	if planRef != wantName {
		t.Errorf("planRef = %q, want %q", planRef, wantName)
	}

	var scratch tideprojectv1alpha3.Plan
	if gErr := c.Get(context.Background(), client.ObjectKey{Namespace: "ns-a", Name: wantName}, &scratch); gErr != nil {
		t.Fatalf("get scratch plan: %v", gErr)
	}
	if scratch.Spec.PhaseRef == "" {
		t.Error("scratch plan PhaseRef is empty; schema requires MinLength=1 even though resolveRungWinnerParent's \"project\" case never reads it")
	}
	if scratch.Labels[owner.LabelGenerateFilterHost] != "true" {
		t.Errorf("scratch plan missing host-marker label: %v", scratch.Labels)
	}
	assertOwnedBy(t, scratch.OwnerReferences, "Project", "target-proj", project.UID)

	var plans tideprojectv1alpha3.PlanList
	if lErr := c.List(context.Background(), &plans); lErr != nil {
		t.Fatalf("list plans: %v", lErr)
	}
	if len(plans.Items) != 1 {
		t.Errorf("project rung scratch CR count: got %d Plans, want 1", len(plans.Items))
	}
}

func TestEnsureRungHostingChain_Idempotent_ReRunCreatesNothingNew(t *testing.T) {
	s := fakeSchemeWithAll(t)
	ms := hostingChainTestMilestone("target-ms-2", "some-project")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ms).Build()

	if _, err := ensureRungHostingChain(context.Background(), c, s, "milestone", ms, "proj", "proj-uid", "round-5"); err != nil {
		t.Fatalf("first ensureRungHostingChain: %v", err)
	}
	// Re-run: AlreadyExists must be treated as success, and must create no
	// additional CRs.
	planRef, err := ensureRungHostingChain(context.Background(), c, s, "milestone", ms, "proj", "proj-uid", "round-5")
	if err != nil {
		t.Fatalf("second ensureRungHostingChain: %v", err)
	}
	if planRef != "round-5-host-plan" {
		t.Errorf("planRef = %q, want %q", planRef, "round-5-host-plan")
	}

	var plans tideprojectv1alpha3.PlanList
	if lErr := c.List(context.Background(), &plans); lErr != nil {
		t.Fatalf("list plans: %v", lErr)
	}
	var phases tideprojectv1alpha3.PhaseList
	if lErr := c.List(context.Background(), &phases); lErr != nil {
		t.Fatalf("list phases: %v", lErr)
	}
	if len(plans.Items) != 1 || len(phases.Items) != 1 {
		t.Errorf("re-run created additional CRs: got %d Plans + %d Phases, want 1 + 1", len(plans.Items), len(phases.Items))
	}
}

func TestEnsureRungHostingChain_UnknownRung_FailsClosed(t *testing.T) {
	s := fakeSchemeWithAll(t)
	plan := hostingChainTestPlan("target-plan-2", "some-phase")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(plan).Build()

	if _, err := ensureRungHostingChain(context.Background(), c, s, "bogus-rung", plan, "proj", "proj-uid", "round-6"); err == nil {
		t.Error("ensureRungHostingChain with an unknown rung: got nil error, want a fail-closed error")
	}
}

// assertOwnedBy fails t unless ownerRefs contains an entry with the given
// kind/name/uid and Controller=true.
func assertOwnedBy(t *testing.T, ownerRefs []metav1.OwnerReference, wantKind, wantName string, wantUID types.UID) {
	t.Helper()
	for _, ref := range ownerRefs {
		if ref.Kind == wantKind && ref.Name == wantName && ref.UID == wantUID {
			if ref.Controller == nil || !*ref.Controller {
				t.Errorf("ownerRef %s/%s is not a controller ref", wantKind, wantName)
			}
			return
		}
	}
	t.Errorf("no ownerRef matching kind=%s name=%s uid=%s found in %+v", wantKind, wantName, wantUID, ownerRefs)
}

// ============================================================
// Task 2: triggerGenerateFilterRound
// ============================================================

func TestGenerateFilterTrigger_GateClosed_NoOp(t *testing.T) {
	s := fakeSchemeWithAll(t)
	plan := hostingChainTestPlan("plan-a", "phase-a")
	project := hostingChainTestProject("proj-a")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(plan, project).WithStatusSubresource(plan).Build()

	deps := PlannerReconcilerDeps{
		GenerateFilterDefaults: map[string]pkgdispatch.GenerateFilterLevelDefault{
			"plan": {Enabled: false, N: 3},
		},
	}

	triggered, _, err := triggerGenerateFilterRound(context.Background(), c, s, nil, deps, plan, &plan.Status.Conditions, project, "plan", plan.Spec.GenerateFilter)
	if err != nil {
		t.Fatalf("triggerGenerateFilterRound: %v", err)
	}
	if triggered {
		t.Error("triggered = true with the config gate CLOSED, want false (D-15 dark = unchanged)")
	}

	var tasks tideprojectv1alpha3.TaskList
	if lErr := c.List(context.Background(), &tasks); lErr != nil {
		t.Fatalf("list tasks: %v", lErr)
	}
	if len(tasks.Items) != 0 {
		t.Errorf("gate-closed trigger created %d Tasks, want 0", len(tasks.Items))
	}
}

func TestGenerateFilterTrigger_GateOpen_PhaseSeam_MaterializesRungPhase(t *testing.T) {
	s := fakeSchemeWithAll(t)
	phase := hostingChainTestPhase("phase-b", "ms-b")
	project := hostingChainTestProject("proj-b")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(phase, project).WithStatusSubresource(phase).Build()

	deps := PlannerReconcilerDeps{
		GenerateFilterDefaults: map[string]pkgdispatch.GenerateFilterLevelDefault{
			"phase": {Enabled: true, N: 3},
		},
	}

	triggered, _, err := triggerGenerateFilterRound(context.Background(), c, s, nil, deps, phase, &phase.Status.Conditions, project, "phase", phase.Spec.GenerateFilter)
	if err != nil {
		t.Fatalf("triggerGenerateFilterRound: %v", err)
	}
	if !triggered {
		t.Fatal("triggered = false with the config gate OPEN and n within ceiling, want true")
	}

	roundName := generateFilterRoundName("phase", phase)
	var seed tideprojectv1alpha3.Task
	if gErr := c.Get(context.Background(), client.ObjectKey{Namespace: "ns-a", Name: roundName}, &seed); gErr != nil {
		t.Fatalf("get seed task %q: %v", roundName, gErr)
	}
	if seed.Spec.Tidepool == nil {
		t.Fatal("seed task carries no Tidepool block")
	}
	if seed.Spec.Tidepool.Rung != "phase" {
		t.Errorf("seed task Rung = %q, want %q", seed.Spec.Tidepool.Rung, "phase")
	}
	if seed.Spec.Tidepool.N != 3 {
		t.Errorf("seed task N = %d, want 3", seed.Spec.Tidepool.N)
	}
	if seed.Spec.Tidepool.Reduce == nil || seed.Spec.Tidepool.Reduce.Strategy != reduceStrategyFilter {
		t.Errorf("seed task Reduce = %+v, want Strategy=%q", seed.Spec.Tidepool.Reduce, reduceStrategyFilter)
	}
	wantPlanRef := "tide-genfilter-phase-" + string(phase.UID) + "-host-plan"
	if seed.Spec.PlanRef != wantPlanRef {
		t.Errorf("seed task PlanRef = %q, want %q (the synthesized scratch Plan)", seed.Spec.PlanRef, wantPlanRef)
	}
}

func TestGenerateFilterTrigger_OverMaxShape_Parks(t *testing.T) {
	s := fakeSchemeWithAll(t)
	plan := hostingChainTestPlan("plan-c", "phase-c")
	project := hostingChainTestProject("proj-c")
	// A tight per-project Fanout ceiling below the requested N.
	maxShape := int32(2)
	project.Spec.Fanout = &tideprojectv1alpha3.FanoutConfig{MaxShape: &maxShape}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(plan, project).WithStatusSubresource(plan).Build()

	deps := PlannerReconcilerDeps{
		GenerateFilterDefaults: map[string]pkgdispatch.GenerateFilterLevelDefault{
			"plan": {Enabled: true, N: 5}, // 5 > maxShape(2)
		},
	}

	triggered, res, err := triggerGenerateFilterRound(context.Background(), c, s, nil, deps, plan, &plan.Status.Conditions, project, "plan", plan.Spec.GenerateFilter)
	if err != nil {
		t.Fatalf("triggerGenerateFilterRound: %v", err)
	}
	if !triggered {
		t.Fatal("triggered = false for an over-maxShape N, want true (park suppresses the single-planner path too)")
	}
	if res.RequeueAfter == 0 {
		t.Error("over-maxShape park did not set a RequeueAfter")
	}

	var tasks tideprojectv1alpha3.TaskList
	if lErr := c.List(context.Background(), &tasks); lErr != nil {
		t.Fatalf("list tasks: %v", lErr)
	}
	if len(tasks.Items) != 0 {
		t.Errorf("over-maxShape park created %d Tasks, want 0 (never clamp, never silently fall back to single-planner)", len(tasks.Items))
	}

	cond := meta.FindStatusCondition(plan.Status.Conditions, conditionGenerateFilterRoundParked)
	if cond == nil || cond.Status != metav1.ConditionTrue {
		t.Error("expected GenerateFilterRoundParked=True condition on the seam CR")
	}
}

func TestGenerateFilterTrigger_ReReconcile_DoesNotDoubleRound(t *testing.T) {
	s := fakeSchemeWithAll(t)
	ms := hostingChainTestMilestone("ms-d", "proj-d")
	project := hostingChainTestProject("proj-d")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ms, project).WithStatusSubresource(ms).Build()

	deps := PlannerReconcilerDeps{
		GenerateFilterDefaults: map[string]pkgdispatch.GenerateFilterLevelDefault{
			"milestone": {Enabled: true, N: 3},
		},
	}

	triggered1, _, err := triggerGenerateFilterRound(context.Background(), c, s, nil, deps, ms, &ms.Status.Conditions, project, "milestone", ms.Spec.GenerateFilter)
	if err != nil || !triggered1 {
		t.Fatalf("first trigger: triggered=%v err=%v", triggered1, err)
	}

	triggered2, _, err := triggerGenerateFilterRound(context.Background(), c, s, nil, deps, ms, &ms.Status.Conditions, project, "milestone", ms.Spec.GenerateFilter)
	if err != nil || !triggered2 {
		t.Fatalf("second trigger: triggered=%v err=%v", triggered2, err)
	}

	var tasks tideprojectv1alpha3.TaskList
	if lErr := c.List(context.Background(), &tasks); lErr != nil {
		t.Fatalf("list tasks: %v", lErr)
	}
	if len(tasks.Items) != 1 {
		t.Errorf("re-reconcile created %d seed Tasks, want exactly 1 (idempotent marker)", len(tasks.Items))
	}
}

// ============================================================
// Phase 61 Plan 05 Task 3: triggerTournamentRound + D-12 mutual exclusion
// ============================================================

func TestTriggerTournamentRound_GateClosed_NoOp(t *testing.T) {
	s := fakeSchemeWithAll(t)
	plan := hostingChainTestPlan("plan-t-a", "phase-t-a")
	project := hostingChainTestProject("proj-t-a")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(plan, project).WithStatusSubresource(plan).Build()

	deps := PlannerReconcilerDeps{
		TournamentDefaults: map[string]pkgdispatch.TournamentLevelDefault{
			"plan": {Enabled: false, N: 3},
		},
	}

	triggered, _, err := triggerTournamentRound(context.Background(), c, s, nil, deps, plan, &plan.Status.Conditions, project, "plan", plan.Spec.Tournament)
	if err != nil {
		t.Fatalf("triggerTournamentRound: %v", err)
	}
	if triggered {
		t.Error("triggered = true with the config gate CLOSED, want false (dark = unchanged)")
	}

	var tasks tideprojectv1alpha3.TaskList
	if lErr := c.List(context.Background(), &tasks); lErr != nil {
		t.Fatalf("list tasks: %v", lErr)
	}
	if len(tasks.Items) != 0 {
		t.Errorf("gate-closed trigger created %d Tasks, want 0", len(tasks.Items))
	}
}

func TestTriggerTournamentRound_GateOpen_ConfigDeclared_MaterializesSeedWithStagedPrompt(t *testing.T) {
	s := fakeSchemeWithAll(t)
	phase := hostingChainTestPhase("phase-t-b", "ms-t-b")
	phase.Spec.SharedContext = "phase-t-b candidate decomposition context"
	project := hostingChainTestProject("proj-t-b")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(phase, project).WithStatusSubresource(phase).Build()

	deps := PlannerReconcilerDeps{
		TournamentDefaults: map[string]pkgdispatch.TournamentLevelDefault{
			"phase": {Enabled: true, N: 3},
		},
	}

	triggered, _, err := triggerTournamentRound(context.Background(), c, s, nil, deps, phase, &phase.Status.Conditions, project, "phase", phase.Spec.Tournament)
	if err != nil {
		t.Fatalf("triggerTournamentRound: %v", err)
	}
	if !triggered {
		t.Fatal("triggered = false with the config gate OPEN and n within ceiling, want true")
	}

	roundName := tournamentRoundName("phase", phase)
	var seed tideprojectv1alpha3.Task
	if gErr := c.Get(context.Background(), client.ObjectKey{Namespace: "ns-a", Name: roundName}, &seed); gErr != nil {
		t.Fatalf("get seed task %q: %v", roundName, gErr)
	}
	if seed.Spec.Tidepool == nil {
		t.Fatal("seed task carries no Tidepool block")
	}
	if seed.Spec.Tidepool.Rung != "phase" {
		t.Errorf("seed task Rung = %q, want %q", seed.Spec.Tidepool.Rung, "phase")
	}
	if seed.Spec.Tidepool.N != 3 {
		t.Errorf("seed task N = %d, want 3", seed.Spec.Tidepool.N)
	}
	if seed.Spec.Tidepool.Reduce == nil || seed.Spec.Tidepool.Reduce.Strategy != reduceStrategyTournament {
		t.Errorf("seed task Reduce = %+v, want Strategy=%q", seed.Spec.Tidepool.Reduce, reduceStrategyTournament)
	}
	if !strings.HasPrefix(seed.Spec.PromptPath, tournamentPromptPathPrefix) {
		t.Errorf("seed task PromptPath = %q, want the %q prefix (the round-staging precondition 61-03's gate keys on)", seed.Spec.PromptPath, tournamentPromptPathPrefix)
	}
	if seed.Spec.SharedContext == "" {
		t.Error("seed task SharedContext is empty, want the seam's inline decomposition prompt (staging precondition)")
	}
	wantPlanRef := roundName + "-host-plan"
	if seed.Spec.PlanRef != wantPlanRef {
		t.Errorf("seed task PlanRef = %q, want %q (the synthesized scratch Plan)", seed.Spec.PlanRef, wantPlanRef)
	}

	// D-15/must_have "the trigger is idempotent": a re-reconcile must not
	// double the round's seed Task.
	triggered2, _, err := triggerTournamentRound(context.Background(), c, s, nil, deps, phase, &phase.Status.Conditions, project, "phase", phase.Spec.Tournament)
	if err != nil || !triggered2 {
		t.Fatalf("re-reconcile: triggered=%v err=%v", triggered2, err)
	}
	var tasks tideprojectv1alpha3.TaskList
	if lErr := c.List(context.Background(), &tasks); lErr != nil {
		t.Fatalf("list tasks: %v", lErr)
	}
	if len(tasks.Items) != 1 {
		t.Errorf("re-reconcile created %d seed Tasks, want exactly 1 (idempotent marker)", len(tasks.Items))
	}
}

func TestTriggerTournamentRound_GateOpen_PlannerEmittedRequest_BoundedByRails(t *testing.T) {
	s := fakeSchemeWithAll(t)
	plan := hostingChainTestPlan("plan-t-c", "phase-t-c")
	plan.Spec.Tournament = &tideprojectv1alpha3.TournamentRequest{N: 4, Prompt: "request-leg decomposition prompt"}
	project := hostingChainTestProject("proj-t-c")
	// A per-project Fanout ceiling wide enough for the request's N=4.
	maxShape := int32(6)
	project.Spec.Fanout = &tideprojectv1alpha3.FanoutConfig{MaxShape: &maxShape}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(plan, project).WithStatusSubresource(plan).Build()

	deps := PlannerReconcilerDeps{
		TournamentDefaults: map[string]pkgdispatch.TournamentLevelDefault{
			// The config default N=2 is deliberately DIFFERENT from the
			// request's own N=4 — proves the request leg's N wins once the
			// gate is open (D-02), not just that the gate-open path works.
			"plan": {Enabled: true, N: 2},
		},
	}

	triggered, res, err := triggerTournamentRound(context.Background(), c, s, nil, deps, plan, &plan.Status.Conditions, project, "plan", plan.Spec.Tournament)
	if err != nil {
		t.Fatalf("triggerTournamentRound: %v", err)
	}
	if !triggered {
		t.Fatal("triggered = false for a within-rails planner-emitted request, want true")
	}
	if res.RequeueAfter != 0 {
		t.Error("a within-rails request should not park (no RequeueAfter)")
	}

	roundName := tournamentRoundName("plan", plan)
	var seed tideprojectv1alpha3.Task
	if gErr := c.Get(context.Background(), client.ObjectKey{Namespace: "ns-a", Name: roundName}, &seed); gErr != nil {
		t.Fatalf("get seed task %q: %v", roundName, gErr)
	}
	if seed.Spec.Tidepool == nil || seed.Spec.Tidepool.N != 4 {
		t.Errorf("seed task N = %v, want 4 (the request's own N wins over the config default once the gate is open)", seed.Spec.Tidepool)
	}
	if seed.Spec.SharedContext != "request-leg decomposition prompt" {
		t.Errorf("seed task SharedContext = %q, want the request's own inline Prompt", seed.Spec.SharedContext)
	}
}

func TestTriggerTournamentRound_OverMaxShape_Parks(t *testing.T) {
	s := fakeSchemeWithAll(t)
	plan := hostingChainTestPlan("plan-t-d", "phase-t-d")
	project := hostingChainTestProject("proj-t-d")
	// A tight per-project Fanout ceiling below the requested N.
	maxShape := int32(2)
	project.Spec.Fanout = &tideprojectv1alpha3.FanoutConfig{MaxShape: &maxShape}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(plan, project).WithStatusSubresource(plan).Build()

	deps := PlannerReconcilerDeps{
		TournamentDefaults: map[string]pkgdispatch.TournamentLevelDefault{
			"plan": {Enabled: true, N: 5}, // 5 > maxShape(2)
		},
	}

	triggered, res, err := triggerTournamentRound(context.Background(), c, s, nil, deps, plan, &plan.Status.Conditions, project, "plan", plan.Spec.Tournament)
	if err != nil {
		t.Fatalf("triggerTournamentRound: %v", err)
	}
	if !triggered {
		t.Fatal("triggered = false for an over-maxShape N, want true (park suppresses the single-planner path too)")
	}
	if res.RequeueAfter == 0 {
		t.Error("over-maxShape park did not set a RequeueAfter")
	}

	var tasks tideprojectv1alpha3.TaskList
	if lErr := c.List(context.Background(), &tasks); lErr != nil {
		t.Fatalf("list tasks: %v", lErr)
	}
	if len(tasks.Items) != 0 {
		t.Errorf("over-maxShape park created %d Tasks, want 0 (never clamp, never silently fall back to single-planner, and no sibling ever dispatched)", len(tasks.Items))
	}

	cond := meta.FindStatusCondition(plan.Status.Conditions, conditionTournamentRoundParked)
	if cond == nil || cond.Status != metav1.ConditionTrue {
		t.Error("expected TournamentRoundParked=True condition on the seam CR")
	}
}

func TestTournamentGenerateFilterMutualExclusion_BothGatesOpen_ParksNeitherFires(t *testing.T) {
	s := fakeSchemeWithAll(t)
	plan := hostingChainTestPlan("plan-conflict-a", "phase-conflict-a")
	project := hostingChainTestProject("proj-conflict-a")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(plan, project).WithStatusSubresource(plan).Build()

	deps := PlannerReconcilerDeps{
		GenerateFilterDefaults: map[string]pkgdispatch.GenerateFilterLevelDefault{
			"plan": {Enabled: true, N: 3},
		},
		TournamentDefaults: map[string]pkgdispatch.TournamentLevelDefault{
			"plan": {Enabled: true, N: 3},
		},
	}

	conflicted, res, err := checkTournamentGenerateFilterConflict(context.Background(), c, nil, deps, plan, &plan.Status.Conditions, "plan", plan.Spec.GenerateFilter != nil, plan.Spec.Tournament != nil)
	if err != nil {
		t.Fatalf("checkTournamentGenerateFilterConflict: %v", err)
	}
	if !conflicted {
		t.Fatal("conflicted = false with BOTH level config gates open, want true")
	}
	if res.RequeueAfter == 0 {
		t.Error("conflict park did not set a RequeueAfter")
	}

	cond := meta.FindStatusCondition(plan.Status.Conditions, tideprojectv1alpha3.ConditionDynamicWorkflowConflict)
	if cond == nil || cond.Status != metav1.ConditionTrue || cond.Reason != tideprojectv1alpha3.ReasonTournamentGenerateFilterBothEnabled {
		t.Errorf("expected ConditionDynamicWorkflowConflict=True/%s, got %+v", tideprojectv1alpha3.ReasonTournamentGenerateFilterBothEnabled, cond)
	}

	// mirrors the real call-site contract (every seam reconciler returns
	// immediately on conflicted=true, BEFORE calling either trigger) — so
	// zero Tasks exist.
	var tasks tideprojectv1alpha3.TaskList
	if lErr := c.List(context.Background(), &tasks); lErr != nil {
		t.Fatalf("list tasks: %v", lErr)
	}
	if len(tasks.Items) != 0 {
		t.Errorf("conflict park created %d Tasks, want 0 (neither round fires)", len(tasks.Items))
	}
}

func TestTournamentGenerateFilterMutualExclusion_BothRequestFields_ParksNeitherFires(t *testing.T) {
	s := fakeSchemeWithAll(t)
	plan := hostingChainTestPlan("plan-conflict-b", "phase-conflict-b")
	plan.Spec.GenerateFilter = &tideprojectv1alpha3.GenerateFilterRequest{N: 2}
	plan.Spec.Tournament = &tideprojectv1alpha3.TournamentRequest{N: 2}
	project := hostingChainTestProject("proj-conflict-b")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(plan, project).WithStatusSubresource(plan).Build()

	// BOTH config gates CLOSED (deps is the zero value) — the conflict must
	// still be caught from the request-field leg alone (D-12's "OR the same
	// child authors both request fields").
	deps := PlannerReconcilerDeps{}

	conflicted, _, err := checkTournamentGenerateFilterConflict(context.Background(), c, nil, deps, plan, &plan.Status.Conditions, "plan", plan.Spec.GenerateFilter != nil, plan.Spec.Tournament != nil)
	if err != nil {
		t.Fatalf("checkTournamentGenerateFilterConflict: %v", err)
	}
	if !conflicted {
		t.Fatal("conflicted = false with a single child authoring BOTH request fields, want true")
	}

	cond := meta.FindStatusCondition(plan.Status.Conditions, tideprojectv1alpha3.ConditionDynamicWorkflowConflict)
	if cond == nil || cond.Status != metav1.ConditionTrue || cond.Reason != tideprojectv1alpha3.ReasonTournamentGenerateFilterBothEnabled {
		t.Errorf("expected ConditionDynamicWorkflowConflict=True/%s, got %+v", tideprojectv1alpha3.ReasonTournamentGenerateFilterBothEnabled, cond)
	}

	var tasks tideprojectv1alpha3.TaskList
	if lErr := c.List(context.Background(), &tasks); lErr != nil {
		t.Fatalf("list tasks: %v", lErr)
	}
	if len(tasks.Items) != 0 {
		t.Errorf("conflict park created %d Tasks, want 0 (neither round fires)", len(tasks.Items))
	}
}

// ---------- scratch-host self-guard (Plan/Phase reconcilePlannerDispatch) ----------

func TestReconcilePlannerDispatch_PlanScratchHost_NeverDispatched(t *testing.T) {
	s := fakeSchemeWithAll(t)
	plan := hostingChainTestPlan("host-plan", "phase-e")
	plan.Labels = map[string]string{owner.LabelGenerateFilterHost: "true"}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(plan).WithStatusSubresource(plan).Build()

	r := &PlanReconciler{Client: c, Scheme: s}
	res, dispatched, err := r.reconcilePlannerDispatch(context.Background(), plan)
	if err != nil {
		t.Fatalf("reconcilePlannerDispatch: %v", err)
	}
	if !dispatched {
		t.Error("dispatched = false for a scratch host Plan, want true (short-circuit, never re-entered)")
	}
	if res.RequeueAfter != 0 {
		t.Errorf("scratch host guard set RequeueAfter=%v, want 0 (immediate short-circuit, not a park/retry)", res.RequeueAfter)
	}
}

func TestReconcilePlannerDispatch_PhaseScratchHost_NeverDispatched(t *testing.T) {
	s := fakeSchemeWithAll(t)
	phase := hostingChainTestPhase("host-phase", "ms-e")
	phase.Labels = map[string]string{owner.LabelGenerateFilterHost: "true"}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(phase).WithStatusSubresource(phase).Build()

	r := &PhaseReconciler{Client: c, Scheme: s}
	res, err := r.reconcilePlannerDispatch(context.Background(), phase)
	if err != nil {
		t.Fatalf("reconcilePlannerDispatch: %v", err)
	}
	if res.RequeueAfter != 0 {
		t.Errorf("scratch host guard set RequeueAfter=%v, want 0 (immediate short-circuit, not a park/retry)", res.RequeueAfter)
	}
}

// TestTaskReconcile_RungSeedTask_OwnerRefStep4DoesNotConflictWithRealOwner
// is the RED-first regression for T-59-11-BUG1, discovered live by this
// plan's own zero-spend kind mechanics lap: a phase/milestone/project-rung
// seed Task's REAL controller owner (stamped by triggerGenerateFilterRound
// directly onto the rung's real target — here, the Phase) legitimately
// differs from its Spec.PlanRef object (the scratch hosting Plan
// ensureRungHostingChain synthesizes, a materialization anchor only).
// Reconcile's Step 4 ("ensure owner ref to parent Plan") used to run
// unconditionally for every Task carrying a non-empty PlanRef, including
// this one — calling EnsureOwnerRef(&task, scratchPlan, ...) tried to
// re-own an object ALREADY owned by a DIFFERENT controller (the Phase),
// which controllerutil.SetControllerReference refuses to do, erroring
// "already owned by another Phase controller" on EVERY reconcile — an
// unbounded retry loop that permanently blocked the seed Task from ever
// reaching Step 5's expandConfigDeclaredTidepool. Before the fix this test
// fails with exactly that error; after the fix Reconcile proceeds past
// Step 4 without error and the owner ref is left untouched (still the
// Phase, never the scratch Plan).
func TestTaskReconcile_RungSeedTask_OwnerRefStep4DoesNotConflictWithRealOwner(t *testing.T) {
	s := fakeSchemeWithAll(t)
	phase := hostingChainTestPhase("phase-owner-test", "ms-owner-test")
	project := hostingChainTestProject("proj-owner-test")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(phase, project).WithStatusSubresource(phase).Build()

	deps := PlannerReconcilerDeps{
		GenerateFilterDefaults: map[string]pkgdispatch.GenerateFilterLevelDefault{
			"phase": {Enabled: true, N: 2},
		},
	}
	ctx := context.Background()
	triggered, _, tErr := triggerGenerateFilterRound(ctx, c, s, nil, deps, phase, &phase.Status.Conditions, project, "phase", phase.Spec.GenerateFilter)
	if tErr != nil {
		t.Fatalf("triggerGenerateFilterRound: %v", tErr)
	}
	if !triggered {
		t.Fatal("triggerGenerateFilterRound: triggered = false, want true")
	}

	roundName := generateFilterRoundName("phase", phase)
	seedKey := client.ObjectKey{Namespace: "ns-a", Name: roundName}
	var seedBefore tideprojectv1alpha3.Task
	if gErr := c.Get(ctx, seedKey, &seedBefore); gErr != nil {
		t.Fatalf("get seed task: %v", gErr)
	}
	if seedBefore.Spec.PlanRef == "" {
		t.Fatal("seed task has no PlanRef — test precondition broken")
	}
	ownedByPhase := false
	for _, ref := range seedBefore.OwnerReferences {
		if ref.Kind == "Phase" && ref.Name == phase.Name && ref.Controller != nil && *ref.Controller {
			ownedByPhase = true
		}
	}
	if !ownedByPhase {
		t.Fatal("seed task is not owned by the target Phase — test precondition broken")
	}

	r := &TaskReconciler{Client: c, Scheme: s}
	// Reconcile's own Step 3 (ensure finalizer) short-circuits with an early
	// return on a freshly-created object (no finalizer yet) — Step 4 (the
	// owner-ref bootstrap under test) is only reached on a SECOND reconcile,
	// exactly like the live manager's own resync/watch-triggered re-reconcile.
	if _, rErr := r.Reconcile(ctx, ctrl.Request{NamespacedName: seedKey}); rErr != nil {
		t.Fatalf("Reconcile (1st pass, adds finalizer): %v", rErr)
	}
	if _, rErr := r.Reconcile(ctx, ctrl.Request{NamespacedName: seedKey}); rErr != nil {
		t.Fatalf("Reconcile (2nd pass, reaches Step 4) returned an error (T-59-11-BUG1 regression): %v", rErr)
	}

	var seedAfter tideprojectv1alpha3.Task
	if gErr := c.Get(ctx, seedKey, &seedAfter); gErr != nil {
		t.Fatalf("get seed task after reconcile: %v", gErr)
	}
	stillOwnedByPhase := false
	ownedByScratchPlan := false
	for _, ref := range seedAfter.OwnerReferences {
		if ref.Kind == "Phase" && ref.Name == phase.Name && ref.Controller != nil && *ref.Controller {
			stillOwnedByPhase = true
		}
		if ref.Kind == "Plan" && ref.Controller != nil && *ref.Controller {
			ownedByScratchPlan = true
		}
	}
	if !stillOwnedByPhase {
		t.Error("seed task's controller owner ref changed away from the target Phase — Step 4 must leave a Rung-tagged Task's owner ref untouched")
	}
	if ownedByScratchPlan {
		t.Error("seed task was re-owned by the scratch Plan — Step 4 must skip Rung-tagged Tasks entirely, never substitute a different owner")
	}
}

func TestProjectParkedPlannerPreservesGitInitialization(t *testing.T) {
	ctx := context.Background()
	s := fakeSchemeWithAll(t)
	project := hostingChainTestProject("parked-host")
	project.Status.Phase = tideprojectv1alpha3.PhaseInitialized
	project.Spec.Git = &tideprojectv1alpha3.GitConfig{RepoURL: "https://example.test/repo.git", CredsSecretRef: "git-creds"}
	maxShape := int32(2)
	project.Spec.Fanout = &tideprojectv1alpha3.FanoutConfig{MaxShape: &maxShape}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(project).WithStatusSubresource(project).Build()
	r := &ProjectReconciler{Client: c, Scheme: s, Deps: PlannerReconcilerDeps{
		SigningKey: []byte("test-signing-key"), TidePushImage: "tide-push:test",
		GenerateFilterDefaults: map[string]pkgdispatch.GenerateFilterLevelDefault{"project": {Enabled: true, N: 3}},
	}}
	for range 3 {
		if err := c.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
			t.Fatal(err)
		}
		if _, err := r.reconcilePhase3Lifecycle(ctx, project); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
		t.Fatal(err)
	}
	if project.Status.Git.BranchName == "" {
		t.Fatal("parked planner prevented run branch initialization")
	}
	var clone batchv1.Job
	if err := c.Get(ctx, client.ObjectKey{Namespace: project.Namespace, Name: "tide-clone-" + string(project.UID)}, &clone); err != nil {
		t.Fatalf("parked planner prevented clone dispatch: %v", err)
	}
	if !meta.IsStatusConditionTrue(project.Status.Conditions, conditionGenerateFilterRoundParked) {
		t.Fatal("Project round did not remain parked")
	}
	var tasks tideprojectv1alpha3.TaskList
	if err := c.List(ctx, &tasks); err != nil {
		t.Fatal(err)
	}
	if len(tasks.Items) != 0 {
		t.Fatalf("parked root created %d Tasks", len(tasks.Items))
	}
}
