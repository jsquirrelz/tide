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

package operator_test

import (
	"context"
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/operator"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

// waitingStage is the approval fixture as a planner's plan under required approval.
func waitingStage(t *testing.T) (client.Client, *tidev1.Stage, operator.StagePlanChangesOptions) {
	t.Helper()
	project, stage, reviewed := stageApprovalFixture()
	stage.Spec.Policy = &tidev1.StagePolicy{Approval: &tidev1.StageApprovalPolicy{Mode: new("required")}}
	plan, pending := stage.Spec.Plan, stage.Status.PendingRevision
	plan.Artifact.ExecutionID, plan.ChildrenManifest.ExecutionID = "planner", "planner"
	pending.Artifact, pending.Manifest = plan.Artifact, plan.ChildrenManifest
	digest, err := stageadmission.PolicyDigest(stageadmission.ResolvePolicy((&stageadmission.Ancestry{Project: project, Stages: []*tidev1.Stage{stage}}).PolicyLayers()...))
	if err != nil {
		t.Fatal(err)
	}
	pending.EffectivePolicyDigest = digest
	stage.Status.PlannerExecution = &tidev1.StagePlannerExecution{ID: "planner", TargetRevision: plan.Revision, State: "Completed", Settled: true}
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithStatusSubresource(&tidev1.Stage{}).WithObjects(project, stage).Build()
	return c, stage, operator.StagePlanChangesOptions{StageApprovalOptions: reviewed, Feedback: "the importer uses the schema types, so it depends on schema"}
}

// An approval that lands between the request's read and its write wins.
func TestRequestStagePlanChangesLosesToAConcurrentApproval(t *testing.T) {
	c, stage, options := waitingStage(t)
	raced := false
	racing := interceptor.NewClient(c.(client.WithWatch), interceptor.Funcs{Patch: func(ctx context.Context, inner client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
		if !raced {
			raced = true
			if err := operator.ApproveStage(ctx, inner, "default", "stage/selected", options.StageApprovalOptions); err != nil {
				return err
			}
		}
		return inner.Patch(ctx, obj, patch, opts...)
	}})
	err := operator.RequestStagePlanChanges(t.Context(), racing, "default", "stage/selected", options)
	if err == nil || !strings.Contains(err.Error(), "already approved") {
		t.Fatalf("got %v, want the approval to win", err)
	}
	var current tidev1.Stage
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(stage), &current); err != nil {
		t.Fatal(err)
	}
	if current.Spec.PlanChanges != nil || current.Status.Approval == nil {
		t.Fatalf("changes %+v, approval %+v", current.Spec.PlanChanges, current.Status.Approval)
	}
}

func TestRequestStagePlanChangesFencesTheReviewedPlan(t *testing.T) {
	for _, test := range []struct {
		name, want string
		change     func(*operator.StagePlanChangesOptions)
	}{
		{name: "request", change: func(*operator.StagePlanChangesOptions) {}},
		{name: "no feedback", want: "--feedback", change: func(o *operator.StagePlanChangesOptions) { o.Feedback = "  " }},
		{name: "no actor", want: "--actor", change: func(o *operator.StagePlanChangesOptions) { o.Actor = "" }},
		{name: "generation", want: "inspect again", change: func(o *operator.StagePlanChangesOptions) { o.Generation-- }},
		{name: "Stage", want: "inspect again", change: func(o *operator.StagePlanChangesOptions) { o.UID = "old" }},
		{name: "Project", want: "inspect again", change: func(o *operator.StagePlanChangesOptions) { o.ProjectUID = "old" }},
		{name: "digest", want: "inspect again", change: func(o *operator.StagePlanChangesOptions) { o.Digest = strings.Repeat("f", 64) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, stage, options := waitingStage(t)
			test.change(&options)
			err := operator.RequestStagePlanChanges(t.Context(), c, "default", "stage/selected", options)
			var current tidev1.Stage
			if getErr := c.Get(t.Context(), client.ObjectKeyFromObject(stage), &current); getErr != nil {
				t.Fatal(getErr)
			}
			if test.want != "" {
				if err == nil || !strings.Contains(err.Error(), test.want) || current.Spec.PlanChanges != nil {
					t.Fatalf("got %v and %+v, want %q and no request", err, current.Spec.PlanChanges, test.want)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			request := current.Spec.PlanChanges
			if request == nil || request.Target != current.Status.PendingRevision.Key || request.Feedback != options.Feedback || request.Actor != options.Actor || request.RequestedAt.IsZero() {
				t.Fatalf("request not recorded as given: %+v", request)
			}
			// The API server moves the generation with the spec; the fake does not.
			current.Generation++
			if err := c.Update(t.Context(), &current); err != nil {
				t.Fatal(err)
			}
			// A replay after an uncertain write must not start a second planner.
			if err := operator.RequestStagePlanChanges(t.Context(), c, "default", "stage/selected", options); err != nil {
				t.Fatalf("replay: %v", err)
			}
			var replayed tidev1.Stage
			if err := c.Get(t.Context(), client.ObjectKeyFromObject(stage), &replayed); err != nil {
				t.Fatal(err)
			}
			if replayed.ResourceVersion != current.ResourceVersion {
				t.Fatal("replay rewrote the request")
			}
			options.Generation = current.Generation
			if err := operator.ApproveStage(t.Context(), c, "default", "stage/selected", options.StageApprovalOptions); err == nil || !strings.Contains(err.Error(), "sent back") {
				t.Fatalf("a plan sent back can still be approved: %v", err)
			}
		})
	}
}

func TestPlannerRetryFencesAndReplay(t *testing.T) {
	project, s, review := stageApprovalFixture()
	s.Spec.Plan = nil
	s.Status = tidev1.StageStatus{PlannerExecution: &tidev1.StagePlannerExecution{
		ID: "failed-id", OwnerUID: review.UID, Attempt: 1, TargetRevision: 1, Settled: true, State: "Failed", SettledCostCents: new(int64(37)),
		Output: &tidev1.StageArtifactRef{SourceUID: review.UID, ExecutionID: "failed-id"},
	}}
	options := operator.PlannerRetryOptions{UID: review.UID, ProjectUID: review.ProjectUID, ExecutionID: "failed-id"}
	for name, change := range map[string]func(*tidev1.Stage){
		"running":        func(s *tidev1.Stage) { s.Status.PlannerExecution.State = "Running" },
		"uncertain":      func(s *tidev1.Stage) { s.Status.PlannerExecution.State = "Unknown" },
		"unsettled":      func(s *tidev1.Stage) { s.Status.PlannerExecution.Settled = false },
		"charge":         func(s *tidev1.Stage) { s.Status.PlannerExecution.SettledCostCents = nil },
		"receipt":        func(s *tidev1.Stage) { s.Status.PlannerExecution.Output = nil },
		"foreign output": func(s *tidev1.Stage) { s.Status.PlannerExecution.Output.SourceUID = "other" },
		"exhausted":      func(s *tidev1.Stage) { s.Status.PlannerExecution.Attempt++ },
		"nested":         func(s *tidev1.Stage) { s.Spec.ParentRef.Kind = "Stage" },
		"admitted":       func(s *tidev1.Stage) { s.Status.AdmittedRevision = &tidev1.StageAdmissionRecord{} },
		"pending":        func(s *tidev1.Stage) { s.Status.PendingRevision = &tidev1.StageAdmissionRecord{} },
		"proposed":       func(s *tidev1.Stage) { s.Spec.Plan = &tidev1.StagePlanBinding{} },
	} {
		other := s.DeepCopy()
		change(other)
		if stageadmission.PlannerRetryEligible(other, options.ExecutionID) {
			t.Errorf("allowed %s", name)
		}
	}
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithStatusSubresource(&tidev1.Stage{}).WithObjects(project, s).Build()
	run := func(o operator.PlannerRetryOptions) error {
		return operator.RequestPlannerRetry(t.Context(), c, s.Namespace, "stage/"+s.Name, o)
	}
	for _, field := range []string{"UID", "Project", "execution"} {
		stale := options
		switch field {
		case "UID":
			stale.UID = "other"
		case "Project":
			stale.ProjectUID = "other"
		case "execution":
			stale.ExecutionID = "other"
		}
		if run(stale) == nil {
			t.Fatal("accepted stale", field)
		}
	}
	read := func() *tidev1.Stage {
		current := new(tidev1.Stage)
		if err := c.Get(t.Context(), client.ObjectKeyFromObject(s), current); err != nil {
			t.Fatal(err)
		}
		return current
	}
	options.DryRun = true
	if err := run(options); err != nil || read().ResourceVersion != s.ResourceVersion {
		t.Fatal("dry run changed Stage", err)
	}
	options.DryRun = false
	if err := run(options); err != nil {
		t.Fatal(err)
	}
	after := read()
	if after.Annotations[stageadmission.RetryPlannerAnnotation] != options.ExecutionID || after.Status.PlannerExecution.ID != options.ExecutionID {
		t.Fatal("wrong receipt")
	}
	if err := run(options); err != nil || read().ResourceVersion != after.ResourceVersion {
		t.Fatal("duplicate write", err)
	}
}
