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

package controller

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestStagePlanningRequiresContainingApproval(t *testing.T) {
	t.Parallel()
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", UID: "project-uid"}}
	project.Spec.StageDefaults = &tidev1.StagePolicy{Approval: &tidev1.StageApprovalPolicy{Mode: new("required")}}
	outer := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "outer"}}
	local := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "inner"}}
	local.Spec.Policy = &tidev1.StagePolicy{Approval: &tidev1.StageApprovalPolicy{Mode: new("automatic")}}
	r := &StageReconciler{Deps: PlannerReconcilerDeps{Reservations: budget.NewReservationStore(), ReserveEstimateCents: 10}}
	ancestry := &stageadmission.Ancestry{Project: project, Stages: []*tidev1.Stage{outer}}
	if err := r.stagePlanningHolds(context.Background(), ancestry); err != nil {
		t.Fatal("local proposal approval must not block its own planning", err)
	}
	ancestry.Stages = append(ancestry.Stages, local)
	err := r.stagePlanningHolds(context.Background(), ancestry)
	if !errors.Is(err, errStagePlanningHeld) || !errors.Is(err, stageadmission.ErrApprovalRequired) {
		t.Fatal("descendant planning ignored containing approval", err)
	}
}

func TestStagePlanningAncestorHoldsAndBudgetHeadroom(t *testing.T) {
	t.Parallel()
	for _, hold := range []string{tidev1.ConditionBillingHalt, tidev1.ConditionVerifyHalt, tidev1.ConditionBudgetBlocked, tidev1.ConditionRescopeHold, tidev1.ConditionCulled, "budget headroom"} {
		t.Run(hold, func(t *testing.T) {
			project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "ns", UID: "project-uid"}}
			outer := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "outer"}}
			local := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "inner"}}
			ancestry := &stageadmission.Ancestry{Project: project, Stages: []*tidev1.Stage{outer, local}}
			r := &StageReconciler{Deps: PlannerReconcilerDeps{Reservations: budget.NewReservationStore(), ReserveEstimateCents: 10}}
			if err := r.stagePlanningHolds(context.Background(), ancestry); err != nil {
				t.Fatal("unheld ancestry rejected", err)
			}
			if hold == "budget headroom" {
				project.Spec.Budget.AbsoluteCapCents = 100
				project.Status.Budget.CostSpentCents = 90
			} else {
				meta.SetStatusCondition(&outer.Status.Conditions, metav1.Condition{Type: hold, Status: metav1.ConditionTrue, Reason: "Fixture", Message: "held"})
			}
			if err := r.stagePlanningHolds(context.Background(), ancestry); !errors.Is(err, errStagePlanningHeld) {
				t.Fatal("ancestor hold ignored", err)
			}
		})
	}
}

func TestStagePlanningUnknownHolds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, hold := range []string{tidev1.ConditionBillingHalt, tidev1.ConditionVerifyHalt,
		tidev1.ConditionRescopeHold, tidev1.ConditionCulled, tidev1.ConditionBudgetBlocked} {
		t.Run(hold, func(t *testing.T) {
			project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", UID: "p", Generation: 2}}
			parent := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "parent", UID: "a", Generation: 2}}
			local := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "local", UID: "b"}}
			chain := &stageadmission.Ancestry{Project: project, Stages: []*tidev1.Stage{parent, local}}
			planner := &StageReconciler{Deps: PlannerReconcilerDeps{Reservations: budget.NewReservationStore()}}
			root := &ProjectReconciler{}
			root.Deps.Reservations = planner.Deps.Reservations
			unknown := metav1.Condition{Type: hold, Status: metav1.ConditionUnknown, Reason: "Unconfirmed", ObservedGeneration: 1}
			meta.SetStatusCondition(&project.Status.Conditions, unknown)
			if _, err := root.stageRootPolicy(ctx, project); !errors.Is(err, errStageRootHeld) {
				t.Errorf("root admission ignored uncertain Project %s: %v", hold, err)
			}
			if err := planner.stagePlanningHolds(ctx, chain); !errors.Is(err, errStagePlanningHeld) || !strings.Contains(err.Error(), hold) {
				t.Errorf("planner did not explain uncertain Project %s: %v", hold, err)
			}
			project.Status.Conditions[0].Status = metav1.ConditionFalse
			meta.SetStatusCondition(&parent.Status.Conditions, unknown)
			if err := planner.stagePlanningHolds(ctx, chain); !errors.Is(err, errStagePlanningHeld) || !strings.Contains(err.Error(), "parent") {
				t.Errorf("planner did not explain uncertain ancestor %s: %v", hold, err)
			}
			parent.Status.Conditions[0].Status = metav1.ConditionFalse
			if err := planner.stagePlanningHolds(ctx, chain); err != nil {
				t.Fatal("explicitly released holds still blocked planning", err)
			}
		})
	}
}

func TestStagePlannerCapacityUsesCurrentSubtreeAndDurableAttempts(t *testing.T) {
	t.Parallel()
	outer := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "outer", UID: "outer"}, Spec: tidev1.StageSpec{Concurrency: &tidev1.StageConcurrency{Planner: new(int32(1))}}}
	local := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "local", UID: "local"}}
	sibling := tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "sibling", UID: "sibling"}, Status: tidev1.StageStatus{PlannerExecution: &tidev1.StagePlannerExecution{State: "Requested"}}}
	stale := sibling
	stale.UID = "old-sibling"
	unrelated := sibling
	unrelated.UID = "other-root"
	inventory := &stageadmission.ProjectInventory{Stages: []tidev1.Stage{*outer, *local, sibling, stale, unrelated}}
	graph := &stageadmission.CurrentProjectGraph{Scopes: []stageadmission.ProjectGraphScope{
		{Scope: tidev1.ScopeRef{UID: "outer"}, Parent: tidev1.ScopeRef{UID: "project"}},
		{Scope: tidev1.ScopeRef{UID: "local"}, Parent: tidev1.ScopeRef{UID: "outer"}},
		{Scope: tidev1.ScopeRef{UID: "sibling"}, Parent: tidev1.ScopeRef{UID: "outer"}},
		{Scope: tidev1.ScopeRef{UID: "other-root"}, Parent: tidev1.ScopeRef{UID: "project"}},
	}}
	ancestry := &stageadmission.Ancestry{Stages: []*tidev1.Stage{outer, local}}
	if err := checkStagePlannerCapacity(ancestry, inventory, graph); !errors.Is(err, errStagePlanningHeld) {
		t.Fatal("ancestor ceiling ignored", err)
	}
	outer.Spec.Concurrency.Planner = new(int32(2))
	if err := checkStagePlannerCapacity(ancestry, inventory, graph); err != nil {
		t.Fatal("stale or unrelated attempt counted", err)
	}
	inventory.Stages[1].Status.PlannerExecution = &tidev1.StagePlannerExecution{State: "Running"}
	local.Status.PlannerExecution = inventory.Stages[1].Status.PlannerExecution
	if err := checkStagePlannerCapacity(ancestry, inventory, graph); err != nil {
		t.Fatal("current attempt counted twice", err)
	}
	inventory.Stages[2].Status.PlannerExecution = &tidev1.StagePlannerExecution{State: "Completed"}
	outer.Spec.Concurrency.Planner = new(int32(1))
	if err := checkStagePlannerCapacity(ancestry, inventory, graph); err != nil {
		t.Fatal("terminal sibling counted as active", err)
	}
}

func TestStagePlanningCapabilityRequestsDoNotDisappear(t *testing.T) {
	t.Parallel()
	for _, capability := range []string{"MCP", "memory"} {
		t.Run(capability, func(t *testing.T) {
			p := &tidev1.Project{}
			if capability == "MCP" {
				p.Spec.MCP = &tidev1.MCPRequest{Servers: []tidev1.MCPServerRequest{{Roles: []string{rolePlanner}}}}
			} else {
				p.Spec.Memory = &tidev1.MemoryRequest{Mode: "project", Recall: "required"}
			}
			a := &stageadmission.Ancestry{Project: p, Stages: []*tidev1.Stage{{ObjectMeta: metav1.ObjectMeta{Name: "stage"}}}}
			if err := (&StageReconciler{}).stagePlanningHolds(context.Background(), a); !errors.Is(err, errStagePlanningHeld) {
				t.Fatal("unqualified requested capability silently omitted", err)
			}
		})
	}
}

// Project the requesting Stage into the actual prerequisite inventory. This
// tests the graph's current membership gate as well as the evidence reader.
func planningEvidenceConsumer(inventory *stageadmission.ProjectInventory, deps ...tidev1.StagePrerequisite) (*tidev1.Stage, *stageadmission.CurrentProjectGraph, error) {
	project := inventory.Project.DeepCopy()
	if record := project.Status.StageRootAdmission; record != nil {
		project.Status.StageRootPending = &tidev1.StageAdmissionRecord{Key: record.Key, ChildMode: record.ChildMode}
		project.Status.StageRootAdmission = nil
	}
	scope, err := stageadmission.BuildPendingStage(project, project, project.Status.StageRootPending.Key, stageadmission.ManifestChild[stageadmission.StageProposal]{ChildKey: "consumer", Spec: &stageadmission.StageProposal{Title: "Consumer", Goal: "Use the published evidence"}})
	if err != nil {
		return nil, nil, err
	}
	scope.UID = "consumer-uid"
	scope.ResourceVersion = "1"
	scope.Spec.PlanningPrerequisites = deps
	view := *inventory
	view.Stages = append(slices.Clone(inventory.Stages), *scope)
	graph, err := view.CurrentGraph()
	return scope, graph, err
}

var _ = Describe("Stage planning context provenance", Label("stage-planning"), func() {
	It("reads pinned Project context and rejects unproven sources or prerequisites", func() {
		ctx := context.Background()
		project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "context-project", Namespace: "default", UID: "context-project-uid"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
		project.Status.StageRootPending = &tidev1.StageAdmissionRecord{Key: tidev1.StageRevisionKey{Revision: 1, PlanDigest: strings.Repeat("a", 64)}, ChildMode: "stages"}
		repo, ref := admissionManifestRepository(project, []byte("immutable Project context"))
		project.Status.Git.BaseSHA = ref.Commit
		inventory := &stageadmission.ProjectInventory{Project: project}
		scope, graph, err := planningEvidenceConsumer(inventory)
		Expect(err).NotTo(HaveOccurred())
		scope.Spec.ContextRefs = []tidev1.StageArtifactRef{ref}
		ancestry := &stageadmission.Ancestry{Project: project, Stages: []*tidev1.Stage{scope}}
		r := &StageReconciler{}
		Expect(r.checkStagePlannerEvidence(ctx, repo, ancestry, inventory, graph)).To(Succeed())
		for _, fault := range []string{"hash", "base", "producer", "accepted prerequisite", "missing plan"} {
			scope.Spec.ContextRefs = []tidev1.StageArtifactRef{ref}
			scope.Spec.PlanningPrerequisites = nil
			switch fault {
			case "hash":
				scope.Spec.ContextRefs[0].SHA256 = strings.Repeat("a", 64)
			case "base":
				scope.Spec.ContextRefs[0].Commit = strings.Repeat("b", 40)
			case "producer":
				scope.Spec.ContextRefs[0].SourceUID = "foreign-project"
			case "accepted prerequisite":
				scope.Spec.PlanningPrerequisites = []tidev1.StagePrerequisite{{Target: tidev1.ScopeRef{Kind: "Stage", Name: "other", UID: "other"}, Revision: 1, Evidence: "accepted"}}
			case "missing plan":
				scope.Spec.PlanningPrerequisites = []tidev1.StagePrerequisite{{Target: tidev1.ScopeRef{Kind: "Stage", Name: "other", UID: "other"}, Revision: 1, Evidence: "plan"}}
			}
			Expect(r.checkStagePlannerEvidence(ctx, repo, ancestry, inventory, graph)).NotTo(Succeed(), fault)
		}
	})
})

func TestStagePlanningBudgetBypass(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"one-shot", "timed", "expired", "recovery", "billing", "stage hold"} {
		t.Run(scenario, func(t *testing.T) {
			project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", UID: "project-uid", Annotations: map[string]string{"tideproject.k8s/bypass-budget": "true"}}}
			project.Spec.Budget.AbsoluteCapCents = 100
			project.Status.Budget.CostSpentCents = 100
			project.Status.Phase = tidev1.PhaseBudgetExceeded
			meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{Type: tidev1.ConditionBudgetBlocked, Status: metav1.ConditionTrue, Reason: "Fixture", Message: "cap reached"})
			scope := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "stage"}}
			store := budget.NewReservationStore()
			wantHeld := false
			switch scenario {
			case "timed", "expired":
				delete(project.Annotations, "tideproject.k8s/bypass-budget")
				duration := time.Hour
				if scenario == "expired" {
					duration = -time.Hour
					wantHeld = true
				}
				project.Annotations["tideproject.k8s/bypass-budget-until"] = time.Now().Add(duration).UTC().Format(time.RFC3339)
			case "recovery":
				store = budget.NewRecoveringReservationStore()
				wantHeld = true
			case "billing":
				meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{Type: tidev1.ConditionBillingHalt, Status: metav1.ConditionTrue, Reason: "Fixture", Message: "billing hold"})
				wantHeld = true
			case "stage hold":
				meta.SetStatusCondition(&scope.Status.Conditions, metav1.Condition{Type: tidev1.ConditionBudgetBlocked, Status: metav1.ConditionTrue, Reason: "Fixture", Message: "Stage hold"})
				wantHeld = true
			}
			deps := PlannerReconcilerDeps{Reservations: store, ReserveEstimateCents: 10}
			r := &StageReconciler{Deps: deps}
			err := r.stagePlanningHolds(context.Background(), &stageadmission.Ancestry{Project: project, Stages: []*tidev1.Stage{scope}})
			if errors.Is(err, errStagePlanningHeld) != wantHeld {
				t.Fatalf("Stage planning held=%v, want %v: %v", err != nil, wantHeld, err)
			}
			// Root preparation performs no reservation, and has no Stage ancestor yet.
			rootHeld := scenario == "expired" || scenario == "billing"
			_, err = (&ProjectReconciler{Deps: deps}).stageRootPolicy(context.Background(), project)
			if errors.Is(err, errStageRootHeld) != rootHeld {
				t.Fatalf("root preparation held=%v, want %v: %v", err != nil, rootHeld, err)
			}
			if scenario == "one-shot" && project.Annotations["tideproject.k8s/bypass-budget"] != "true" {
				t.Fatal("preparation consumed bypass without dispatch")
			}
		})
	}
}

func TestStagePlanningDoesNotReserveCurrentAttemptTwice(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, c, scope := stageBindFixture(t)
	project := &tidev1.Project{}
	if err := c.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: scope.Spec.ProjectRef.Name}, project); err != nil {
		t.Fatal(err)
	}
	project.Spec.Budget.AbsoluteCapCents = 400
	if err := c.Update(ctx, project); err != nil {
		t.Fatal(err)
	}
	store := budget.NewReservationStore()
	store.ReserveForProject(project, scope.Status.PlannerExecution.ID, 250)
	r := &StageReconciler{Client: c, APIReader: c, Deps: PlannerReconcilerDeps{Reservations: store, ReserveEstimateCents: 250}}
	ancestry := &stageadmission.Ancestry{Project: project, Stages: []*tidev1.Stage{scope}}
	if err := r.stagePlanningHolds(ctx, ancestry); err != nil {
		t.Fatal("current 250-cent reservation counted twice against 400-cent cap", err)
	}
	store.ReserveForProject(project, "sibling", 150)
	if err := r.stagePlanningHolds(ctx, ancestry); !errors.Is(err, errStagePlanningHeld) {
		t.Fatal("additional obligation failed to block dispatch", err)
	}
}

func TestStagePlanningRetainsClaimedAttemptBypass(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, c, scope := stageBindFixture(t)
	var project tidev1.Project
	if err := c.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: scope.Spec.ProjectRef.Name}, &project); err != nil {
		t.Fatal(err)
	}
	project.Spec.Budget.AbsoluteCapCents = 200
	project.Annotations = map[string]string{"tideproject.k8s/stage-budget-bypass": string(project.UID) + "/" + string(scope.UID) + "/" + scope.Status.PlannerExecution.ID}
	if err := c.Update(ctx, &project); err != nil {
		t.Fatal(err)
	}
	r := &StageReconciler{Client: c, APIReader: c, Deps: PlannerReconcilerDeps{Reservations: budget.NewReservationStore(), ReserveEstimateCents: 250}}
	if err := r.stagePlanningHolds(ctx, &stageadmission.Ancestry{Project: &project, Stages: []*tidev1.Stage{scope}}); err != nil {
		t.Fatal("claimed attempt lost one-shot budget authority", err)
	}
}

func TestStagePlanningCapabilityInheritance(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"default", "generateAndFilter", "tournament", "disabled", "explicit single"} {
		t.Run(scenario, func(t *testing.T) {
			strategy := "tournament"
			if scenario == "generateAndFilter" {
				strategy = scenario
			}
			layers := []stageadmission.PolicyLayer{}
			if scenario != "default" {
				layers = append(layers, stageadmission.PolicyLayer{Source: stageadmission.PolicySource{Kind: "Project", UID: "project"}, Policy: &tidev1.StagePolicy{Planning: &tidev1.StagePlanningPolicy{Strategy: &strategy, Candidates: new(int32(2))}}})
			}
			if scenario == "disabled" || scenario == "explicit single" {
				local := &tidev1.StagePlanningPolicy{Enabled: new(false)}
				if scenario == "explicit single" {
					local = &tidev1.StagePlanningPolicy{Strategy: new("single")}
				}
				layers = append(layers, stageadmission.PolicyLayer{Source: stageadmission.PolicySource{Kind: "Stage", UID: "child"}, Policy: &tidev1.StagePolicy{Planning: local}})
			}
			policy := stageadmission.ResolvePolicy(layers...)
			_, err := (&StageReconciler{}).resolveStagePlanningRound(&tidev1.Project{}, policy)
			unavailable := scenario == "generateAndFilter" || scenario == "tournament"
			if errors.Is(err, errStageCapabilityUnavailable) != unavailable {
				t.Fatalf("capability classification: %v", err)
			}
			if (unavailable || scenario == "disabled") != errors.Is(err, errStagePlanningHeld) {
				t.Fatalf("hold classification: %v", err)
			}
			if scenario == "default" || scenario == "explicit single" {
				if err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestStagePlanningRoundAdmission(t *testing.T) {
	t.Parallel()
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{UID: "stage-round"}}
	project.Spec.Budget.AbsoluteCapCents = 1501
	policy := stageadmission.ResolvePolicy(stageadmission.PolicyLayer{
		Source: stageadmission.PolicySource{Kind: "Project", UID: string(project.UID)},
		Policy: &tidev1.StagePolicy{Planning: &tidev1.StagePlanningPolicy{Strategy: new("generateAndFilter")}},
	})
	r := &StageReconciler{Deps: PlannerReconcilerDeps{
		Reservations: budget.NewReservationStore(), ReserveEstimateCents: 250,
		GenerateFilterDefaults: map[string]pkgdispatch.GenerateFilterLevelDefault{"phase": {Enabled: true, N: 3}},
	}}
	if _, err := r.resolveStagePlanningRound(project, policy); !errors.Is(err, errStageCapabilityUnavailable) {
		t.Fatal("legacy Phase settings enabled Stage planning", err)
	}
	r.Deps.GenerateFilterDefaults[stagePlannerLevel] = pkgdispatch.GenerateFilterLevelDefault{Enabled: true, N: 3}
	round, err := r.resolveStagePlanningRound(project, policy)
	if err != nil || round == nil || round.Candidates != 3 {
		t.Fatal("configured Stage round unavailable", err)
	}
	r.Deps.Reservations.ReserveNonExecutorForProject(project, "other", 1)
	if _, err := r.resolveStagePlanningRound(project, policy); !errors.Is(err, errStagePlanningHeld) || errors.Is(err, errStageCapabilityUnavailable) {
		t.Fatal("round must fit every planner and verifier within Project headroom", err)
	}
	r.Deps.Reservations.Release("other")
	project.Spec.Fanout = &tidev1.FanoutConfig{MaxShape: new(int32(2))}
	if _, err := r.resolveStagePlanningRound(project, policy); !errors.Is(err, errStageCapabilityUnavailable) {
		t.Fatal("candidate count bypassed maxShape", err)
	}
	project.Spec.Fanout = &tidev1.FanoutConfig{AggregateCap: new(int32(2))}
	if _, err := r.resolveStagePlanningRound(project, policy); !errors.Is(err, errStagePlanningHeld) || errors.Is(err, errStageCapabilityUnavailable) {
		t.Fatal("aggregate cap must hold the full round", err)
	}
}

func TestStagePlanningRequiresExactAcceptedTask(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api, repo, project, _, tasks, _ := stageOutcomePreparationFixture(t)
	inventory, err := stageadmission.ReadProjectInventory(ctx, api, project)
	if err != nil {
		t.Fatal(err)
	}
	task := tasks[0]
	dependency := tidev1.StagePrerequisite{Target: tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}, Revision: task.Spec.StageRef.Revision, Evidence: "accepted"}
	scope, graph, err := planningEvidenceConsumer(inventory, dependency)
	if err != nil {
		t.Fatal(err)
	}
	ancestry := &stageadmission.Ancestry{Project: project, Stages: []*tidev1.Stage{scope}}
	check := func() error {
		return (&StageReconciler{APIReader: api}).checkStagePlannerEvidence(ctx, repo, ancestry, inventory, graph)
	}
	if err := check(); err != nil {
		t.Fatal(err)
	}
	scope.UID = "outside-the-graph"
	if err := check(); !errors.Is(err, errStagePlanningHeld) || !strings.Contains(err.Error(), "outside current topology") {
		t.Fatalf("unobserved consumer: %v", err)
	}
	scope.UID = "consumer-uid"
	for _, fault := range []string{"revision", "identity", "plan", "receipt"} {
		d := dependency
		switch fault {
		case "revision":
			d.Revision++
		case "identity":
			d.Target.Name += "x"
		case "plan":
			d.Evidence = "plan"
		case "receipt":
			if err := api.Delete(ctx, task); err != nil {
				t.Fatal(err)
			}
		}
		scope.Spec.PlanningPrerequisites[0] = d
		if err := check(); !errors.Is(err, errStagePlanningHeld) {
			t.Fatal("planning accepted invalid prerequisite", fault, err)
		}
	}
}

func TestStagePlanningPublishedRevisionWaitsForApproval(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, repo, project, scope, _ := configuredOutcomePreparation(t)
	scope.Spec.Policy = &tidev1.StagePolicy{Approval: &tidev1.StageApprovalPolicy{Mode: new("required")}}
	scope.Generation++
	if err := r.Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	chain := stageadmission.Ancestry{Project: project, Stages: []*tidev1.Stage{scope}}
	policy := stageadmission.ResolvePolicy(chain.PolicyLayers()...)
	digest, err := stageadmission.PolicyDigest(policy)
	if err != nil {
		t.Fatal(err)
	}
	scope.Status.PendingRevision.EffectivePolicyDigest = digest
	scope.Status.AdmittedRevision = nil
	scope.Status.Approval = nil
	meta.SetStatusCondition(&scope.Status.Conditions, metav1.Condition{
		Type: "Ready", Status: metav1.ConditionFalse, Reason: "StagePlanPending", ObservedGeneration: scope.Generation - 1,
	})
	if err := r.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	start := scope.DeepCopy()
	for attempt := range 2 {
		version := scope.ResourceVersion
		err := r.materializeStageChildren(ctx, repo, project, scope, policy, func(context.Context, *tidev1.Stage) error {
			t.Fatal("unapproved plan reached child admission")
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
			t.Fatal(err)
		}
		ready := meta.FindStatusCondition(scope.Status.Conditions, "Ready")
		if ready == nil || ready.Reason != "ApprovalRequired" || ready.ObservedGeneration != scope.Generation || ready.Status != metav1.ConditionFalse {
			t.Fatal("operator cannot distinguish pending approval from planning", ready)
		}
		if scope.Status.AdmittedRevision != nil || scope.Status.Approval != nil || !reflect.DeepEqual(scope.Status.PendingRevision, start.Status.PendingRevision) {
			t.Fatal("approval hold changed revision authority")
		}
		if attempt != 0 && scope.ResourceVersion != version {
			t.Fatal("unchanged hold caused a repeated status write")
		}
	}
}

func TestStagePlanningReportsProjectHaltAfterApproval(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r, _, project, scope, _ := configuredOutcomePreparation(t)
	r.StageAdmissionEnabled = true
	scope.Status.AdmittedRevision = nil
	pending := scope.Status.PendingRevision
	scope.Status.Approval = &tidev1.StageApprovalRecord{ProjectUID: string(project.UID), StageUID: string(scope.UID), Key: pending.Key, ArtifactHash: scope.Spec.Plan.Artifact.SHA256, EffectivePolicyDigest: pending.EffectivePolicyDigest, Actor: "reviewer", ApprovedAt: metav1.Now()}
	meta.SetStatusCondition(&scope.Status.Conditions, metav1.Condition{Type: "Ready", Status: metav1.ConditionFalse, Reason: "ApprovalRequired", ObservedGeneration: scope.Generation})
	if err := r.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{Type: tidev1.ConditionVerifyHalt, Status: metav1.ConditionTrue, Reason: stageadmission.VerificationBlocked, Message: "unresolved independent check"})
	if err := r.Status().Update(ctx, project); err != nil {
		t.Fatal(err)
	}
	approved := scope.DeepCopy()
	for attempt := range 2 {
		version := scope.ResourceVersion
		err := r.publishRecoveredStagePlan(ctx, scope)
		if !errors.Is(err, errStagePlanningHeld) {
			t.Fatalf("expected held publication, got %v", err)
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
			t.Fatal(err)
		}
		ready := meta.FindStatusCondition(scope.Status.Conditions, "Ready")
		if ready == nil || ready.Status != metav1.ConditionFalse || ready.Reason != "ProjectVerificationHeld" || ready.ObservedGeneration != scope.Generation || !strings.Contains(ready.Message, project.Name) {
			t.Fatal("approved sibling points to the wrong recovery action", ready)
		}
		if !reflect.DeepEqual(approved.Status.Approval, scope.Status.Approval) || !reflect.DeepEqual(approved.Status.PlannerExecution, scope.Status.PlannerExecution) || scope.Status.AdmittedRevision != nil || (attempt > 0 && scope.ResourceVersion != version) {
			t.Fatal("hold changed authority or rewrote an unchanged observation")
		}
	}
}

func TestStagePlanningParksPendingChildCollisionAfterApproval(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r, _, project, scope, tasks := configuredOutcomePreparation(t)
	r.StageAdmissionEnabled = true
	scope.Status.AdmittedRevision = nil
	pending := scope.Status.PendingRevision
	scope.Status.Approval = &tidev1.StageApprovalRecord{ProjectUID: string(project.UID), StageUID: string(scope.UID), Key: pending.Key, ArtifactHash: scope.Spec.Plan.Artifact.SHA256, EffectivePolicyDigest: pending.EffectivePolicyDigest, Actor: "reviewer", ApprovedAt: metav1.Now()}
	meta.SetStatusCondition(&scope.Status.Conditions, metav1.Condition{Type: "Ready", Status: metav1.ConditionFalse, Reason: "ApprovalRequired", ObservedGeneration: scope.Generation})
	if err := r.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	// A04's squatter: Stage-shaped, naming the pending revision and child key
	// at the derived name, but controller-owned by nothing.
	foreign := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Namespace: tasks[0].Namespace, Name: tasks[0].Name, UID: "foreign-task-uid"}, Spec: *tasks[0].Spec.DeepCopy()}
	if err := r.Delete(ctx, tasks[0]); err != nil {
		t.Fatal(err)
	}
	if err := r.Create(ctx, foreign); err != nil {
		t.Fatal(err)
	}
	squatted := foreign.DeepCopy()
	for attempt := range 2 {
		version := scope.ResourceVersion
		err := r.publishRecoveredStagePlan(ctx, scope)
		o, ok := stageadmission.OutcomeOf(err)
		if !ok || o.Reason != stageadmission.PendingChildCollisionReason || o.After != 0 || !strings.Contains(err.Error(), "Task "+foreign.Name+" UID foreign-task-uid") {
			t.Fatalf("squatted child is not a parked collision naming it: %v", err)
		}
		if result, exitErr := reconcileExit(ctrl.Result{}, err); exitErr != nil || result.RequeueAfter != parkedBackstop {
			t.Fatalf("parked collision loops as an error: %+v %v", result, exitErr)
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
			t.Fatal(err)
		}
		ready := meta.FindStatusCondition(scope.Status.Conditions, "Ready")
		if ready == nil || ready.Status != metav1.ConditionFalse || ready.Reason != stageadmission.PendingChildCollisionReason || !strings.Contains(ready.Message, "foreign-task-uid") {
			t.Fatal("approved Stage still reports a stale hold", ready)
		}
		if scope.Status.AdmittedRevision != nil || (attempt > 0 && scope.ResourceVersion != version) {
			t.Fatal("collision sealed or rewrote an unchanged observation")
		}
		var current tidev1.Task
		if err := r.Get(ctx, client.ObjectKeyFromObject(foreign), &current); err != nil {
			t.Fatal(err)
		}
		if current.UID != squatted.UID || current.ResourceVersion != squatted.ResourceVersion || len(current.OwnerReferences) != 0 {
			t.Fatal("squatted child was adopted or changed", current.ObjectMeta)
		}
	}
}

// Incident (2026-12-25): a repair plan with reworded acceptance criteria was
// refused every few seconds, and only the manager log said so.
func TestStagePlanningParksRefusedPlan(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r, _, _, scope, _ := configuredOutcomePreparation(t)
	meta.SetStatusCondition(&scope.Status.Conditions, metav1.Condition{Type: "Ready", Status: metav1.ConditionFalse, Reason: "StageRepairRequested", ObservedGeneration: scope.Generation})
	if err := r.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	refusal := stageadmission.RefuseProposal(errors.New("repair must preserve original acceptance criteria"))
	for attempt := range 2 {
		version := scope.ResourceVersion
		err := r.holdStagePublication(ctx, scope, refusal)
		if o, ok := stageadmission.OutcomeOf(err); !ok || o.Reason != planRefusedReason || o.After != 0 || !errors.Is(err, refusal) {
			t.Fatalf("refused plan is not parked: %v", err)
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
			t.Fatal(err)
		}
		ready := meta.FindStatusCondition(scope.Status.Conditions, "Ready")
		if ready == nil || ready.Status != metav1.ConditionFalse || ready.Reason != planRefusedReason || ready.Message != refusal.Error() {
			t.Fatal("Ready does not say why the plan was refused", ready)
		}
		if attempt > 0 && scope.ResourceVersion != version {
			t.Fatal("an unchanged refusal was written again")
		}
	}
	version, unread := scope.ResourceVersion, errors.New("list failed")
	if err := r.holdStagePublication(ctx, scope, unread); err != unread || scope.ResourceVersion != version { //nolint:errorlint // the same error, not one like it
		t.Fatalf("a failed read became a hold: %v", err)
	}
}

func TestStagePlanProposalRefusesContentNotFailedReads(t *testing.T) {
	t.Parallel()
	r, _, project, scope, _ := configuredOutcomePreparation(t)
	proposal := &stageadmission.PlannerProposal{
		PlanningMarkdown: "a Task outside its repository",
		Acceptance:       []tidev1.StageAcceptanceCriterion{{ID: "a", Description: "d"}},
		Tasks: &stageadmission.ChildManifest[stageadmission.TaskProposal]{ChildMode: "tasks", Children: []stageadmission.ManifestChild[stageadmission.TaskProposal]{
			{ChildKey: "outside", Spec: &stageadmission.TaskProposal{PromptPath: "prompt.md", DeclaredOutputPaths: []string{"../outside"}}}}},
	}
	if err := r.validateStagePlanProposal(t.Context(), nil, scope, project, proposal); !stageadmission.ProposalRefused(err) || !strings.Contains(err.Error(), "task child outside") {
		t.Fatalf("content is not refused: %v", err)
	}
	r.APIReader = failingListReader{r.APIReader}
	if err := r.validateStagePlanProposal(t.Context(), nil, scope, project, proposal); err == nil || stageadmission.ProposalRefused(err) {
		t.Fatalf("a failed read is a refusal: %v", err)
	}
}

// Incident (local install, 2026-12-25): a new default worker image stranded a
// finished plan at "planner publication inputs changed", which only the manager
// log said. What wrote the plan and what it was told to fit are its history.
func TestStagePlanningPublishesAFinishedPlanAfterRuntimeChanges(t *testing.T) {
	t.Parallel()
	other := "example.invalid/other@sha256:" + strings.Repeat("c", 64)
	for _, tc := range []struct {
		name   string
		change func(*StageReconciler, *tidev1.Project, *tidev1.Stage)
		held   string
	}{
		{name: "nothing", change: func(*StageReconciler, *tidev1.Project, *tidev1.Stage) {}},
		{name: "default worker image", change: func(r *StageReconciler, _ *tidev1.Project, _ *tidev1.Stage) {
			r.Deps.HelmProviderDefaults.Image = other
		}},
		{name: "Project worker image", change: func(_ *StageReconciler, p *tidev1.Project, _ *tidev1.Stage) { p.Spec.Subagent.Image = other }},
		{name: "planner model", change: func(_ *StageReconciler, p *tidev1.Project, _ *tidev1.Stage) {
			p.Spec.Subagent.Levels.Stage = &tidev1.LevelConfig{Model: "another-model"}
		}},
		{name: "raised limits", change: func(_ *StageReconciler, p *tidev1.Project, _ *tidev1.Stage) {
			p.Spec.StageLimits = &tidev1.StageLimits{MaxActiveTasks: new(int32(200))}
		}},
		{name: "policy", held: "policy", change: func(_ *StageReconciler, _ *tidev1.Project, s *tidev1.Stage) {
			s.Spec.Policy = &tidev1.StagePolicy{Verification: &tidev1.StageVerificationPolicy{MaxRepairAttempts: new(int32(2))}}
		}},
		{name: "budget", held: "scope.budget", change: func(_ *StageReconciler, _ *tidev1.Project, s *tidev1.Stage) {
			s.Spec.Budget = &tidev1.BudgetEnvelope{AllocatedCents: 5}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			r, _, project, scope, _ := configuredOutcomePreparation(t)
			r.StageAdmissionEnabled = true
			scope.Status.AdmittedRevision = nil
			if err := r.Status().Update(ctx, scope); err != nil {
				t.Fatal(err)
			}
			tc.change(r, project, scope)
			for _, changed := range []client.Object{project, scope} {
				if err := r.Update(ctx, changed); err != nil {
					t.Fatal(err)
				}
			}
			err := r.publishRecoveredStagePlan(ctx, scope)
			if err := r.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
				t.Fatal(err)
			}
			if tc.held == "" {
				if err != nil || scope.Status.AdmittedRevision == nil {
					t.Fatalf("a finished plan is stranded: %v", err)
				}
				return
			}
			o, ok := stageadmission.OutcomeOf(err)
			ready := meta.FindStatusCondition(scope.Status.Conditions, "Ready")
			if !ok || o.Reason != "PlanInputsChanged" || ready == nil || ready.Reason != o.Reason || !strings.Contains(ready.Message, tc.held) || scope.Status.AdmittedRevision != nil {
				t.Fatalf("a changed input is not reported on the Stage: %v %+v", err, ready)
			}
		})
	}
}

type failingListReader struct{ client.Reader }

func (failingListReader) List(context.Context, client.ObjectList, ...client.ListOption) error {
	return errors.New("list failed")
}

func TestStageAdmissionRollbackRetainsSettledPlanner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, c, scope := stageBindFixture(t)
	scope.Status.PlannerExecution.State = stageExecutionCompleted
	scope.Status.PlannerExecution.Settled = true
	if err := c.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	before := scope.Status.PlannerExecution.DeepCopy()
	r := &StageReconciler{Client: c, APIReader: c, PlannerDispatchEnabled: true}
	if err := r.publishRecoveredStagePlan(ctx, scope); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
		t.Fatal(err)
	}
	ready := meta.FindStatusCondition(scope.Status.Conditions, "Ready")
	if ready == nil || ready.Reason != "StageAdmissionDisabled" || !reflect.DeepEqual(scope.Status.PlannerExecution, before) || scope.Status.AdmittedRevision != nil || scope.Status.PendingRevision != nil || scope.Spec.Plan != nil {
		t.Fatal("disabled admission lost settlement or advanced revision")
	}
}

func TestStagePlanningBlocksCulledPrerequisites(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api, repo, project, parent, tasks, _ := stageOutcomePreparationFixture(t)
	task := tasks[0]
	r := StageReconciler{APIReader: api}
	check := func(culled bool) {
		t.Helper()
		inventory, err := stageadmission.ReadProjectInventory(ctx, api, project)
		if err != nil {
			t.Fatal(err)
		}
		for _, dep := range []tidev1.StagePrerequisite{
			{Target: tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}, Revision: task.Spec.StageRef.Revision, Evidence: "accepted"},
			{Target: tidev1.ScopeRef{Kind: "Stage", Name: parent.Name, UID: string(parent.UID)}, Revision: parent.Spec.Plan.Revision, Evidence: "plan"},
		} {
			scope, graph, err := planningEvidenceConsumer(inventory, dep)
			if err != nil {
				t.Fatal(err)
			}
			ancestry := &stageadmission.Ancestry{Project: project, Stages: []*tidev1.Stage{scope}}
			err = r.checkStagePlannerEvidence(ctx, repo, ancestry, inventory, graph)
			if !culled && err != nil {
				t.Fatal("valid prerequisite rejected", err)
			}
			if culled && (!errors.Is(err, errStagePlanningHeld) || !strings.Contains(err.Error(), "BlockedByCulledScope")) {
				t.Errorf("expected %s prerequisite to report cull, got %v", dep.Target.Kind, err)
			}
		}
	}
	check(false)
	if err := api.Get(ctx, client.ObjectKeyFromObject(parent), parent); err != nil {
		t.Fatal(err)
	}
	parent.Spec.Cull = &tidev1.StageCull{Target: parent.Status.AdmittedRevision.Key, Reason: "withdrawn", RequestedAt: metav1.Now()}
	if err := api.Update(ctx, parent); err != nil {
		t.Fatal(err)
	}
	check(true)
}
