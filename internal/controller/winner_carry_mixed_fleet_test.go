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

// winner_carry_mixed_fleet_test.go — Plan 57.1-01 Task 3 (SC3, RESEARCH
// Open Question 4): the generalized ensureRungWinnerCarried resolver must
// not branch on which runtime produced the winning envelope. Combines
// materialize_test.go's TestMaterializeChildCRDsMixedFleetParity assertion
// shape (semantically-identical CLI vs LangGraph shapes run through the
// SAME code path, asserted byte-identical on the fields the shared path
// controls) with winner_carry_collision_test.go's fake-client harness,
// targeted at ensureRungWinnerCarried's call site — not MaterializeChildCRDs,
// which the existing test already covers.
//
// Two winner-sibling scenarios per rung differ ONLY in
// Spec.DispatchOverride.Image: one resolves to the CLI (anthropic)
// subagent image (SelfInstruments=false), one to the LangGraph image
// (SelfInstruments=true, "tide-langgraph-verifier" basename). The resolved
// parentKind/parentName and the spawned winner-carry reporter Job's
// --parent-kind/--parent-name args must be identical across the two —
// SkipMessageSpans (and therefore --skip-message-spans) is the ONE
// legitimate divergence, since that flag exists specifically to encode
// which runtime self-instruments; it is deliberately NOT asserted here.
package controller

import (
	"context"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

const (
	mixedFleetCLIImage = "ghcr.io/jsquirrelz/tide-claude-subagent:test"
	mixedFleetLGImage  = "ghcr.io/jsquirrelz/tide-langgraph-verifier:test"
)

// rungHierarchyFixture seeds the objects a given rung's
// resolveRungWinnerParent walk needs and reports the expected resolved
// parent Kind/name, so the test body can assert both source-runtime
// dispatches landed on the SAME target.
type rungHierarchyFixture struct {
	rung               string
	wantParentKind     string
	wantParentNameFrom func(project *tideprojectv1alpha3.Project, seeded map[string]string) string
	// planRefFrom returns the winner sibling's Spec.PlanRef for this rung
	// (empty for "project", which never consults it).
	planRefFrom func(seeded map[string]string) string
	// seed creates every hierarchy object this rung's walk traverses (Plan/
	// Phase/Milestone as applicable) and returns their names keyed for
	// planRefFrom/wantParentNameFrom to consume.
	seed func(t *testing.T, c client.Client, project *tideprojectv1alpha3.Project) map[string]string
}

func mixedFleetFixtures() []rungHierarchyFixture {
	return []rungHierarchyFixture{
		{
			rung:           "plan",
			wantParentKind: "Plan",
			wantParentNameFrom: func(_ *tideprojectv1alpha3.Project, seeded map[string]string) string {
				return seeded["plan"]
			},
			planRefFrom: func(seeded map[string]string) string { return seeded["plan"] },
			seed: func(t *testing.T, c client.Client, _ *tideprojectv1alpha3.Project) map[string]string {
				t.Helper()
				plan := &tideprojectv1alpha3.Plan{
					ObjectMeta: metav1.ObjectMeta{Name: "plan-mf-plan", Namespace: "default"},
				}
				if err := c.Create(context.Background(), plan); err != nil {
					t.Fatalf("create Plan: %v", err)
				}
				return map[string]string{"plan": plan.Name}
			},
		},
		{
			rung:           "phase",
			wantParentKind: "Phase",
			wantParentNameFrom: func(_ *tideprojectv1alpha3.Project, seeded map[string]string) string {
				return seeded["phase"]
			},
			planRefFrom: func(seeded map[string]string) string { return seeded["plan"] },
			seed: func(t *testing.T, c client.Client, _ *tideprojectv1alpha3.Project) map[string]string {
				t.Helper()
				ctx := context.Background()
				phase := &tideprojectv1alpha3.Phase{
					ObjectMeta: metav1.ObjectMeta{Name: "phase-mf-target", Namespace: "default"},
					Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: "milestone-mf-unused"},
				}
				if err := c.Create(ctx, phase); err != nil {
					t.Fatalf("create Phase: %v", err)
				}
				plan := &tideprojectv1alpha3.Plan{
					ObjectMeta: metav1.ObjectMeta{Name: "plan-mf-phase-host", Namespace: "default"},
					Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: phase.Name},
				}
				if err := c.Create(ctx, plan); err != nil {
					t.Fatalf("create Plan: %v", err)
				}
				return map[string]string{"plan": plan.Name, "phase": phase.Name}
			},
		},
		{
			rung:           "milestone",
			wantParentKind: "Milestone",
			wantParentNameFrom: func(_ *tideprojectv1alpha3.Project, seeded map[string]string) string {
				return seeded["milestone"]
			},
			planRefFrom: func(seeded map[string]string) string { return seeded["plan"] },
			seed: func(t *testing.T, c client.Client, project *tideprojectv1alpha3.Project) map[string]string {
				t.Helper()
				ctx := context.Background()
				milestone := &tideprojectv1alpha3.Milestone{
					ObjectMeta: metav1.ObjectMeta{Name: "milestone-mf-target", Namespace: "default"},
					Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: project.Name},
				}
				if err := c.Create(ctx, milestone); err != nil {
					t.Fatalf("create Milestone: %v", err)
				}
				phase := &tideprojectv1alpha3.Phase{
					ObjectMeta: metav1.ObjectMeta{Name: "phase-mf-milestone-host", Namespace: "default"},
					Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: milestone.Name},
				}
				if err := c.Create(ctx, phase); err != nil {
					t.Fatalf("create Phase: %v", err)
				}
				plan := &tideprojectv1alpha3.Plan{
					ObjectMeta: metav1.ObjectMeta{Name: "plan-mf-milestone-host", Namespace: "default"},
					Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: phase.Name},
				}
				if err := c.Create(ctx, plan); err != nil {
					t.Fatalf("create Plan: %v", err)
				}
				return map[string]string{"plan": plan.Name, "phase": phase.Name, "milestone": milestone.Name}
			},
		},
		{
			rung:           "project",
			wantParentKind: "Project",
			wantParentNameFrom: func(project *tideprojectv1alpha3.Project, _ map[string]string) string {
				return project.Name
			},
			planRefFrom: func(_ map[string]string) string { return "" },
			seed: func(t *testing.T, _ client.Client, _ *tideprojectv1alpha3.Project) map[string]string {
				t.Helper()
				// The project rung's walk resolves straight to the Project
				// parameter — zero Plan/Phase/Milestone objects needed.
				return map[string]string{}
			},
		},
	}
}

// TestEnsureRungWinnerCarried_MixedFleetParity is the SC3 regression: the
// generalized winner-carry resolver treats a CLI-sourced and a
// LangGraph-sourced winning envelope identically at every rung.
func TestEnsureRungWinnerCarried_MixedFleetParity(t *testing.T) {
	for _, fx := range mixedFleetFixtures() {
		t.Run(fx.rung, func(t *testing.T) {
			s := fakeSchemeWithAll(t)

			project := &tideprojectv1alpha3.Project{
				ObjectMeta: metav1.ObjectMeta{Name: "proj-mf-" + fx.rung, Namespace: "default"},
				Spec: tideprojectv1alpha3.ProjectSpec{
					SchemaRevision: "v1alpha3",
					TargetRepo:     "https://example.com/repo.git",
				},
			}
			reduce := &tideprojectv1alpha3.Task{
				ObjectMeta: metav1.ObjectMeta{Name: "task-mf-" + fx.rung + "-reduce", Namespace: "default"},
			}

			c := fake.NewClientBuilder().WithScheme(s).WithObjects(project, reduce).Build()
			seeded := fx.seed(t, c, project)

			cliWinner := &tideprojectv1alpha3.Task{
				ObjectMeta: metav1.ObjectMeta{
					Name: "task-mf-" + fx.rung + "-cli-winner", Namespace: "default",
					UID: types.UID(fx.rung + "-cli-winner-uid"),
				},
				Spec: tideprojectv1alpha3.TaskSpec{
					PlanRef:          fx.planRefFrom(seeded),
					Rung:             fx.rung,
					DispatchOverride: &tideprojectv1alpha3.DispatchOverride{Image: mixedFleetCLIImage},
				},
			}
			lgWinner := &tideprojectv1alpha3.Task{
				ObjectMeta: metav1.ObjectMeta{
					Name: "task-mf-" + fx.rung + "-lg-winner", Namespace: "default",
					UID: types.UID(fx.rung + "-lg-winner-uid"),
				},
				Spec: tideprojectv1alpha3.TaskSpec{
					PlanRef:          fx.planRefFrom(seeded),
					Rung:             fx.rung,
					DispatchOverride: &tideprojectv1alpha3.DispatchOverride{Image: mixedFleetLGImage},
				},
			}
			if err := c.Create(context.Background(), cliWinner); err != nil {
				t.Fatalf("create CLI winner: %v", err)
			}
			if err := c.Create(context.Background(), lgWinner); err != nil {
				t.Fatalf("create LangGraph winner: %v", err)
			}

			r := &TaskReconciler{Client: c, Scheme: s, Deps: TaskReconcilerDeps{ReporterImage: "ghcr.io/example/tide-reporter:test"}}

			wantParentName := fx.wantParentNameFrom(project, seeded)

			cliCarry, cliErr := r.ensureRungWinnerCarried(context.Background(), cliWinner, reduce, project)
			if cliErr != nil {
				t.Fatalf("CLI-sourced ensureRungWinnerCarried: %v", cliErr)
			}
			if cliCarry != carryPending {
				t.Fatalf("CLI-sourced carry = %v, want carryPending", cliCarry)
			}

			lgCarry, lgErr := r.ensureRungWinnerCarried(context.Background(), lgWinner, reduce, project)
			if lgErr != nil {
				t.Fatalf("LangGraph-sourced ensureRungWinnerCarried: %v", lgErr)
			}
			if lgCarry != carryPending {
				t.Fatalf("LangGraph-sourced carry = %v, want carryPending", lgCarry)
			}

			var cliJob, lgJob batchv1.Job
			if err := c.Get(context.Background(), types.NamespacedName{Name: WinnerCarryReporterJobNameFor(cliWinner.UID), Namespace: "default"}, &cliJob); err != nil {
				t.Fatalf("get CLI-sourced winner-carry Job: %v", err)
			}
			if err := c.Get(context.Background(), types.NamespacedName{Name: WinnerCarryReporterJobNameFor(lgWinner.UID), Namespace: "default"}, &lgJob); err != nil {
				t.Fatalf("get LangGraph-sourced winner-carry Job: %v", err)
			}

			cliArgs := cliJob.Spec.Template.Spec.Containers[0].Args
			lgArgs := lgJob.Spec.Template.Spec.Containers[0].Args

			wantParentKindArg := "--parent-kind=" + fx.wantParentKind
			wantParentNameArg := "--parent-name=" + wantParentName

			assertContainsArg(t, cliArgs, wantParentKindArg)
			assertContainsArg(t, cliArgs, wantParentNameArg)
			assertContainsArg(t, lgArgs, wantParentKindArg)
			assertContainsArg(t, lgArgs, wantParentNameArg)
		})
	}
}
