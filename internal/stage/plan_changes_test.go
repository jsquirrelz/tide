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
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// waitingPlan is a planner-authored first plan that waits for approval, and a
// request to change it.
func waitingPlan(t *testing.T) (*tidev1.Project, *tidev1.Stage, *tidev1.StagePlanChanges) {
	t.Helper()
	stage, _ := boundStage()
	now := metav1.Now()
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "ns", UID: "project-uid"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	stage.Spec.ParentRef = stage.Spec.ProjectRef
	stage.Spec.Policy = &tidev1.StagePolicy{Approval: &tidev1.StageApprovalPolicy{Mode: new(approvalModeRequired)}}
	plan := stage.Spec.Plan
	plan.Artifact.ExecutionID, plan.ChildrenManifest.ExecutionID = "planner", "planner"
	digest, err := PolicyDigest(ResolvePolicy((&Ancestry{Project: project, Stages: []*tidev1.Stage{stage}}).PolicyLayers()...))
	if err != nil {
		t.Fatal(err)
	}
	key := tidev1.StageRevisionKey{Revision: plan.Revision, PlanDigest: plan.Digest}
	stage.Status = tidev1.StageStatus{
		PendingRevision:  &tidev1.StageAdmissionRecord{Key: key, Artifact: plan.Artifact, Manifest: plan.ChildrenManifest, ManifestDigest: plan.ChildrenManifest.SHA256, EffectivePolicyDigest: digest, ChildMode: plan.ChildMode},
		PlannerExecution: &tidev1.StagePlannerExecution{ID: "planner", TargetRevision: 1, State: plannerCompleted, Settled: true},
	}
	return project, stage, &tidev1.StagePlanChanges{Target: key, Feedback: "the importer uses the schema types, so it depends on schema", Actor: "reviewer", RequestedAt: now}
}

func validateChanges(t *testing.T, project *tidev1.Project, stage *tidev1.Stage, request *tidev1.StagePlanChanges, others ...client.Object) error {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(append(others, project, stage)...).Build()
	var stored tidev1.Stage
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(stage), &stored); err != nil {
		t.Fatal(err)
	}
	return ValidatePlanChangesRequest(t.Context(), c, &stored, request)
}

func TestPlanChangesRequireAnUnapprovedPlannerPlan(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, want string
		change     func(*tidev1.Project, *tidev1.Stage, *tidev1.StagePlanChanges)
	}{
		{name: "waiting plan", change: func(*tidev1.Project, *tidev1.Stage, *tidev1.StagePlanChanges) {}},
		{name: "blank feedback", want: "feedback", change: func(_ *tidev1.Project, _ *tidev1.Stage, r *tidev1.StagePlanChanges) { r.Feedback = " \n" }},
		{name: "blank actor", want: "actor", change: func(_ *tidev1.Project, _ *tidev1.Stage, r *tidev1.StagePlanChanges) { r.Actor = "" }},
		{name: "another digest", want: "waits for approval", change: func(_ *tidev1.Project, _ *tidev1.Stage, r *tidev1.StagePlanChanges) {
			r.Target.PlanDigest = strings.Repeat("f", 64)
		}},
		{name: "another revision", want: "waits for approval", change: func(_ *tidev1.Project, _ *tidev1.Stage, r *tidev1.StagePlanChanges) { r.Target.Revision++ }},
		{name: "no pending revision", want: "waits for approval", change: func(_ *tidev1.Project, s *tidev1.Stage, _ *tidev1.StagePlanChanges) { s.Status.PendingRevision = nil }},
		{name: "admitted plan", want: "tide rescope", change: func(_ *tidev1.Project, s *tidev1.Stage, _ *tidev1.StagePlanChanges) {
			s.Status.AdmittedRevision = s.Status.PendingRevision.DeepCopy()
			s.Status.AdmittedRevision.Seal = strings.Repeat("f", 64)
		}},
		{name: "plan that repairs checked work", want: "tide rescope", change: func(_ *tidev1.Project, s *tidev1.Stage, _ *tidev1.StagePlanChanges) {
			s.Status.VerificationExecution = &tidev1.StageOutcomeExecution{}
		}},
		{name: "supplied plan", want: "supplied", change: func(_ *tidev1.Project, s *tidev1.Stage, _ *tidev1.StagePlanChanges) {
			s.Spec.Plan.Artifact.ExecutionID, s.Spec.Plan.ChildrenManifest.ExecutionID = "", ""
			s.Status.PendingRevision.Artifact, s.Status.PendingRevision.Manifest = s.Spec.Plan.Artifact, s.Spec.Plan.ChildrenManifest
		}},
		{name: "approved plan", want: "already approved", change: func(_ *tidev1.Project, s *tidev1.Stage, _ *tidev1.StagePlanChanges) {
			p := s.Status.PendingRevision
			s.Status.Approval = &tidev1.StageApprovalRecord{ProjectUID: s.Spec.ProjectRef.UID, StageUID: string(s.UID), Key: p.Key, ArtifactHash: p.Artifact.SHA256, EffectivePolicyDigest: p.EffectivePolicyDigest, ApprovedAt: metav1.Now(), Actor: "other"}
		}},
		{name: "automatic approval", want: "approval policy", change: func(_ *tidev1.Project, s *tidev1.Stage, _ *tidev1.StagePlanChanges) {
			s.Spec.Policy.Approval.Mode = new("automatic")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			project, stage, request := waitingPlan(t)
			test.change(project, stage, request)
			err := validateChanges(t, project, stage, request)
			if test.want == "" && err != nil || test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
				t.Fatalf("got %v, want %q", err, test.want)
			}
		})
	}
}

// An approval binds a plan that names its prerequisites. Once an operator
// replaced one of those, nothing can admit the plan, so it may go back.
func TestApprovedPlanGoesBackOnceItsPrerequisiteWasReplaced(t *testing.T) {
	t.Parallel()
	for revision, want := range map[int64]string{1: "", 2: "already approved"} {
		project, stage, request := waitingPlan(t)
		p := stage.Status.PendingRevision
		stage.Status.Approval = &tidev1.StageApprovalRecord{ProjectUID: stage.Spec.ProjectRef.UID, StageUID: string(stage.UID), Key: p.Key, ArtifactHash: p.Artifact.SHA256, EffectivePolicyDigest: p.EffectivePolicyDigest, ApprovedAt: metav1.Now(), Actor: "other"}
		producer := stage.DeepCopy()
		producer.Name, producer.UID, producer.Spec.Plan.Revision = "producer", "producer-uid", 2
		producer.Status = tidev1.StageStatus{Superseded: []tidev1.SupersededStageRevision{{Request: tidev1.StageRescope{From: p.Key, ToRevision: 2}, Admission: tidev1.StageAdmissionRecord{Key: p.Key, Seal: strings.Repeat("f", 64)}}}}
		stage.Spec.ExecutionDependencies = []tidev1.StagePrerequisite{{Target: tidev1.ScopeRef{Kind: kindStage, Name: "producer", UID: "producer-uid"}, Revision: revision, Evidence: evidenceAccepted}}
		if err := validateChanges(t, project, stage, request, producer); want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("prerequisite revision %d: got %v, want %q", revision, err, want)
		}
		if err := validateChanges(t, project, stage, request); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Errorf("prerequisite revision %d without its Stage: %v", revision, err)
		}
	}
}

// One request runs at a time. A second is for a replanning attempt that ended
// without a plan to approve.
func TestPlanChangesCanBeRepeatedOnlyAfterReplanningStops(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, state, reason string
		settled, allowed    bool
		target              int64
	}{
		{name: "not started", state: plannerCompleted, settled: true, target: 1},
		{name: "running", state: "Running", target: 2},
		{name: "finished and publishing", state: plannerCompleted, settled: true, target: 2, reason: "PlanChangesRequested"},
		{name: "failed", state: plannerFailed, settled: true, target: 2, reason: "StagePlannerFailed", allowed: true},
		{name: "stopped without a result", state: plannerUnknown, settled: true, target: 2, reason: "StagePlannerUnknown", allowed: true},
		{name: "refused proposal", state: plannerCompleted, settled: true, target: 2, reason: "PlanRefused", allowed: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			project, stage, request := waitingPlan(t)
			stage.Spec.PlanChanges = request.DeepCopy()
			stage.Status.PlannerExecution = &tidev1.StagePlannerExecution{ID: "again", TargetRevision: test.target, State: test.state, Settled: test.settled}
			stage.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: metav1.ConditionFalse, Reason: test.reason}}
			request.Feedback = "try again"
			err := validateChanges(t, project, stage, request)
			if test.allowed != (err == nil) || err != nil && !strings.Contains(err.Error(), "already requested") {
				t.Fatalf("got %v, allowed %v", err, test.allowed)
			}
		})
	}
}

// settledProposal retains a completed planner run with its proposal.
func settledProposal(t *testing.T) (*gogit.Repository, *tidev1.Stage, *PlannerInput) {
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
	scope.Finalizers = []string{"tideproject.k8s/stage-accounting"}
	if err := status.client.Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	scope, err = w.Ensure(ctx, scope, input, 1, metav1.NewTime(time.Unix(1000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	e := scope.Status.PlannerExecution
	e.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: e.RequestedAt}
	e.DispatchStartedAt, e.JobUID = &e.RequestedAt, "synthetic-planner-job"
	out := plannerEnvelopeFixture(t)
	out.TaskUID, out.LoopRunID, out.AttemptID, out.CompletedAt = string(scope.UID), string(scope.UID), e.ID, time.Unix(1002, 0)
	ref, err := (PlannerOutputWriter{Repository: w.Repository, Stage: scope, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail, CheckCurrent: func(context.Context) error { return nil }}).Persist(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	e.State, e.Output, e.FinishedAt, e.Settled, e.SettledCostCents = plannerCompleted, ref, &metav1.Time{Time: out.CompletedAt}, true, new(out.Usage.EstimatedCostCents)
	if err := status.client.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	writer := PlannerSettlementWriter{Reader: status.client, Repository: w.Repository, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail, Check: func(context.Context, *tidev1.Stage) error { return nil }}
	if _, err := writer.Persist(ctx, scope); err != nil {
		t.Fatal(err)
	}
	return w.Repository, scope, input
}

// The next planner reads the refused plan inside its input. A plan that cannot
// fit there is refused while it can still be approved.
func TestPlanChangesMustFitThePlannerInput(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name     string
		feedback int
		want     string
	}{
		{name: "fits", feedback: 100},
		{name: "too large", feedback: plannerInputMaxBytes, want: "too large to send back"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			repo, scope, input := settledProposal(t)
			author := scope.Status.PlannerExecution
			ref := func(path string) tidev1.StageArtifactRef {
				return tidev1.StageArtifactRef{Path: path, Commit: strings.Repeat("c", 40), SHA256: strings.Repeat("d", 64), SourceUID: string(scope.UID), ExecutionID: author.ID}
			}
			scope.Spec.Plan = &tidev1.StagePlanBinding{Revision: input.TargetRevision, Digest: strings.Repeat("a", 64), ChildMode: childModeTasks, Artifact: ref("plan.md"), ChildrenManifest: ref("manifest.json")}
			request := &tidev1.StagePlanChanges{Target: tidev1.StageRevisionKey{Revision: scope.Spec.Plan.Revision, PlanDigest: scope.Spec.Plan.Digest}, Feedback: "change it", Actor: "reviewer", RequestedAt: metav1.Now()}
			err := checkPlanChangesFit(t.Context(), repo, scope, request, plannerInputMaxBytes-test.feedback)
			if (err == nil) != (test.want == "") || err != nil && !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want %q", err, test.want)
			}
		})
	}
}

func TestPlanSentBackCannotBeApproved(t *testing.T) {
	t.Parallel()
	_, stage, request := waitingPlan(t)
	p := stage.Status.PendingRevision
	stage.Status.Approval = &tidev1.StageApprovalRecord{ProjectUID: stage.Spec.ProjectRef.UID, StageUID: string(stage.UID), Key: p.Key, ArtifactHash: p.Artifact.SHA256, EffectivePolicyDigest: p.EffectivePolicyDigest, ApprovedAt: metav1.Now(), Actor: "other"}
	if !ApprovalMatches(stage, p.EffectivePolicyDigest) {
		t.Fatal("fixture approval does not match")
	}
	stage.Spec.PlanChanges = request
	if !PlanChangesPending(stage) || ApprovalMatches(stage, p.EffectivePolicyDigest) {
		t.Fatal("a plan sent back for changes still counts as approved")
	}
	stage.Spec.Plan.Revision, stage.Spec.Plan.Digest = 2, strings.Repeat("9", 64)
	stage.Status.PendingRevision.Key = tidev1.StageRevisionKey{Revision: 2, PlanDigest: stage.Spec.Plan.Digest}
	stage.Status.Approval.Key = stage.Status.PendingRevision.Key
	if PlanChangesPending(stage) || !ApprovalMatches(stage, p.EffectivePolicyDigest) {
		t.Fatal("the answered request blocks approval of the next revision")
	}
}
