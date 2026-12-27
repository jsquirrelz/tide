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

package stage

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// revisedPlan retains two planner revisions of one Stage the way the controller
// does: the second answers a request to change the first. The Stage carries the
// second.
func revisedPlan(t *testing.T) (PlannerIntentWriter, *tidev1.Stage) {
	t.Helper()
	ctx := t.Context()
	w, status, scope, input, _ := plannerInputFixture(t)
	config, err := w.Repository.Config()
	if err != nil {
		t.Fatal(err)
	}
	config.Core.IsBare = true
	if err := w.Repository.SetConfig(config); err != nil {
		t.Fatal(err)
	}
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: scope.Spec.ProjectRef.Name, Namespace: scope.Namespace, UID: types.UID(scope.Spec.ProjectRef.UID), ResourceVersion: "1"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	scope.Finalizers = []string{"tideproject.k8s/stage-accounting"}
	if err := status.client.Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	for revision, document := range []string{"# Plan\n\nFirst.", "# Plan (revision 1)\n\nSecond."} {
		revision := int64(revision + 1)
		if revision == 2 {
			request := &tidev1.StagePlanChanges{Target: tidev1.StageRevisionKey{Revision: 1, PlanDigest: scope.Spec.Plan.Digest}, Feedback: "say it twice", Actor: "reviewer", RequestedAt: metav1.NewTime(time.Unix(1500, 0).UTC())}
			scope.Spec.PlanChanges = request
			changes, err := NewPlannerChanges(ctx, w.Repository, scope)
			if err != nil {
				t.Fatal(err)
			}
			input.Version, input.TargetRevision, input.Changes, input.Scope.PriorPlan = 2, 2, changes, scope.Spec.Plan.DeepCopy()
		}
		scope, err = w.Ensure(ctx, scope, input, int32(revision), metav1.NewTime(time.Unix(1000*revision, 0)))
		if err != nil {
			t.Fatal(err)
		}
		e := scope.Status.PlannerExecution
		e.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: e.RequestedAt}
		e.DispatchStartedAt, e.JobUID = &e.RequestedAt, "synthetic-planner-job"
		out := plannerEnvelopeFixture(t)
		var proposal map[string]any
		if err := json.Unmarshal(out.StageProposal, &proposal); err != nil {
			t.Fatal(err)
		}
		proposal["planningMarkdown"] = document
		if out.StageProposal, err = json.Marshal(proposal); err != nil {
			t.Fatal(err)
		}
		out.TaskUID, out.LoopRunID, out.AttemptID, out.CompletedAt = string(scope.UID), string(scope.UID), e.ID, time.Unix(1000*revision+2, 0)
		ref, err := (PlannerOutputWriter{Repository: w.Repository, Stage: scope, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail, CheckCurrent: func(context.Context) error { return nil }}).Persist(ctx, out)
		if err != nil {
			t.Fatal(err)
		}
		e.State, e.Output, e.FinishedAt, e.Settled, e.SettledCostCents = plannerCompleted, ref, &metav1.Time{Time: out.CompletedAt}, true, new(out.Usage.EstimatedCostCents)
		if err := status.client.Status().Update(ctx, scope); err != nil {
			t.Fatal(err)
		}
		if _, err := (PlannerSettlementWriter{Reader: status.client, Repository: w.Repository, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail, Check: func(context.Context, *tidev1.Stage) error { return nil }}).Persist(ctx, scope); err != nil {
			t.Fatal(err)
		}
		plan, err := PlannerArtifactWriter{Repository: w.Repository, Project: project, Stage: scope, Revision: revision, ExecutionID: e.ID, BaseCommit: input.BaseCommit, Policy: input.Policy, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail,
			CheckCurrent: func(context.Context) error { return nil }, Validate: func(*PlannerProposal) error { return nil }}.Persist(ctx, out)
		if err != nil {
			t.Fatal(err)
		}
		scope.Spec.Plan = plan
		if err := status.client.Update(ctx, scope); err != nil {
			t.Fatal(err)
		}
		if err := status.client.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
			t.Fatal(err)
		}
	}
	return w, scope
}

func TestPlanHistoryReadsEveryRetainedRevision(t *testing.T) {
	t.Parallel()
	w, scope := revisedPlan(t)
	plans, err := PlanBindings(t.Context(), w.Repository, scope)
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 2 || plans[0].Revision != 1 || plans[1].Digest != scope.Spec.Plan.Digest {
		t.Fatalf("history is not both revisions, oldest first: %+v", plans)
	}
	for n, want := range []string{"First.", "Second."} {
		got, err := ReadPlanRevision(t.Context(), w.Repository, scope, plans[n])
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(got.Document, want) || got.Tasks == nil || got.Stages != nil || got.Prompts["work"] != "Produce out.txt and verify its contents" {
			t.Fatalf("revision %d lost its document, Task or prompt: %+v", n+1, got)
		}
		if got.Planner == nil || got.Planner.Input.TargetRevision != int64(n+1) || len(got.Planner.Output.PlanQuestions) != 1 || (got.Planner.Input.Changes != nil) != (n == 1) {
			t.Fatalf("revision %d lost the planner run that wrote it", n+1)
		}
	}
}

func TestPlanHistoryIsBounded(t *testing.T) {
	t.Parallel()
	w, scope := revisedPlan(t)
	plans, err := planBindings(t.Context(), w.Repository, scope, 1)
	if err != nil || len(plans) != 1 || plans[0].Revision != 2 {
		t.Fatalf("a long history must end at its newest revisions: %+v %v", plans, err)
	}
}

func TestPlanRevisionReadsFailClosed(t *testing.T) {
	t.Parallel()
	w, scope := revisedPlan(t)
	for name, change := range map[string]func(*tidev1.StagePlanBinding){
		"another scope":     func(p *tidev1.StagePlanBinding) { p.Artifact.SourceUID = "other" },
		"changed document":  func(p *tidev1.StagePlanBinding) { p.Artifact.SHA256 = strings.Repeat("0", 64) },
		"changed manifest":  func(p *tidev1.StagePlanBinding) { p.ChildrenManifest.SHA256 = strings.Repeat("0", 64) },
		"mode of the other": func(p *tidev1.StagePlanBinding) { p.ChildMode = childModeStages },
	} {
		plan := *scope.Spec.Plan.DeepCopy()
		change(&plan)
		if got, err := ReadPlanRevision(t.Context(), w.Repository, scope, plan); err == nil || got != nil {
			t.Errorf("%s: read %+v", name, got)
		}
	}
	// A plan stays readable without the run that wrote it, and says so.
	lost := scope.DeepCopy()
	lost.Spec.Plan.Artifact.ExecutionID = "tide-stage-plan-unknown"
	if plans, err := PlanBindings(t.Context(), w.Repository, lost); err != nil || len(plans) != 1 {
		t.Fatalf("plan without its run: %+v %v", plans, err)
	}
	if got, err := ReadPlanRevision(t.Context(), w.Repository, lost, *lost.Spec.Plan); err != nil || got.Planner != nil || !got.PlannerLost {
		t.Fatalf("plan without its run: %+v %v", got, err)
	}
	// A supplied plan has no planner run and no revisions before it.
	supplied := scope.DeepCopy()
	supplied.Spec.Plan.Artifact.ExecutionID, supplied.Spec.Plan.ChildrenManifest.ExecutionID = "", ""
	plans, err := PlanBindings(t.Context(), w.Repository, supplied)
	if err != nil || len(plans) != 1 {
		t.Fatalf("supplied plan: %+v %v", plans, err)
	}
	if got, err := ReadPlanRevision(t.Context(), w.Repository, supplied, plans[0]); err != nil || got.Planner != nil || got.PlannerLost {
		t.Fatalf("supplied plan: %+v %v", got, err)
	}
}

func TestEffectiveChecksReplaceOrInherit(t *testing.T) {
	t.Parallel()
	policy := &tidev1.StageVerificationPolicy{GateCommand: new("make gate"), Commands: &[]string{"make lint"}}
	for _, test := range []struct {
		own       tidev1.VerificationSpec
		want      string
		inherited bool
	}{
		{want: "make gate|make lint", inherited: true},
		{own: tidev1.VerificationSpec{RequiredArtifacts: []string{"a"}}, want: "make gate|make lint", inherited: true},
		{own: tidev1.VerificationSpec{Commands: []string{"go test"}}, want: "go test"},
		{own: tidev1.VerificationSpec{GateCommand: "go vet", Commands: []string{"go test"}}, want: "go vet|go test"},
	} {
		got, inherited := EffectiveChecks(policy, test.own)
		if strings.Join(got, "|") != test.want || inherited != test.inherited {
			t.Errorf("%+v: got %q, inherited %v", test.own, got, inherited)
		}
	}
}
