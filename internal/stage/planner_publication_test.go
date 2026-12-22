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
	"errors"
	"reflect"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type lostPlannerPlanClient struct {
	client.Client
	patches int
	lose    bool
}

func (c *lostPlannerPlanClient) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
	c.patches++
	if err := c.Client.Patch(ctx, obj, patch, opts...); err != nil {
		return err
	}
	if c.lose && c.patches == 1 {
		return errors.New("lost publication response")
	}
	return nil
}

func TestPlannerPublicationFromRetainedExecution(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"publish", "lost response", "changed goal", "missing output", "rejected proposal", "lost authority", "unselected candidate", "mixed verdict"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			intent, status, scope, input, _ := plannerInputFixture(t)
			project := rootArtifactProject(input.BaseCommit)
			if err := status.client.Create(ctx, project); err != nil {
				t.Fatal(err)
			}
			var err error
			if scenario == "unselected candidate" {
				config := dispatch.StagePlanningRound{Strategy: "generateAndFilter", Candidates: 2}
				input.Policy.Policy.Planning.Strategy = new(config.Strategy)
				input.Round, err = NewPlannerRoundStep(input, config, nil)
				if err != nil {
					t.Fatal(err)
				}
			}
			scope, err = intent.Ensure(ctx, scope, input, 1, metav1.NewTime(time.Unix(1000, 0)))
			if err != nil {
				t.Fatal(err)
			}
			e := scope.Status.PlannerExecution
			started := metav1.NewTime(time.Unix(1001, 0))
			e.JobUID = "original-job"
			e.State = plannerRunning
			e.DispatchStartedAt = &started
			e.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: e.RequestedAt}
			if err := status.client.Status().Update(ctx, scope); err != nil {
				t.Fatal(err)
			}
			out := plannerEnvelopeFixture(t)
			out.TaskUID, out.AttemptID, out.CompletedAt = string(scope.UID), e.ID, time.Unix(1002, 0)
			out.LoopRunID = string(scope.UID)
			if scenario == "mixed verdict" {
				out.Verdict = &dispatch.GateDecision{Verdict: dispatch.VerdictApproved}
			}
			outputWriter := PlannerOutputWriter{Repository: intent.Repository, Stage: scope, AuthorName: intent.AuthorName, AuthorEmail: intent.AuthorEmail, CheckCurrent: func(context.Context) error { return nil }}
			ref, err := outputWriter.Persist(ctx, out)
			if err != nil {
				t.Fatal(err)
			}
			e = scope.Status.PlannerExecution
			e.Output, e.State, e.Settled = ref, plannerCompleted, true
			ended := metav1.NewTime(out.CompletedAt)
			e.FinishedAt = &ended
			if err := status.client.Status().Update(ctx, scope); err != nil {
				t.Fatal(err)
			}
			if scenario == "changed goal" {
				scope.Spec.Goal = "different outcome"
				if err := status.client.Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "missing output" {
				scope.Status.PlannerExecution.Output.SHA256 = input.Scope.ParentAdmission.PlanDigest
				if err := status.client.Status().Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
			}
			c := &lostPlannerPlanClient{Client: status.client, lose: scenario == "lost response"}
			publication := PlannerPlanPublication{Reader: c, Writer: c, Repository: intent.Repository, AuthorName: intent.AuthorName, AuthorEmail: intent.AuthorEmail,
				Check: func(context.Context, *tidev1.Stage, *tidev1.Project, *PlannerInput) error {
					if scenario == "lost authority" {
						return errors.New("lease lost")
					}
					return nil
				},
				Validate: func(_ context.Context, _ *tidev1.Stage, _ *tidev1.Project, proposal *PlannerProposal) error {
					if scenario == "rejected proposal" {
						return errors.New("graph rejected")
					}
					if proposal.Tasks == nil {
						return errors.New("fixture requires Tasks")
					}
					return nil
				},
			}
			before := scope.DeepCopy()
			got, err := publication.Publish(ctx, scope)
			if scenario == "lost response" {
				if err == nil {
					t.Fatal("lost response hidden")
				}
				got, err = publication.Publish(ctx, scope)
			}
			success := scenario == "publish" || scenario == "lost response"
			if success != (err == nil) {
				t.Fatalf("publication: %v", err)
			}
			if !success {
				if c.patches != 0 {
					t.Fatal("invalid proposal published")
				}
				return
			}
			if got.Spec.Plan == nil || got.Spec.Plan.Artifact.ExecutionID != e.ID || !reflect.DeepEqual(got.Status, before.Status) {
				t.Fatal("plan or status mismatch")
			}
			again, err := publication.Publish(ctx, scope)
			if err != nil || again.ResourceVersion != got.ResourceVersion || c.patches != 1 {
				t.Fatalf("publication retry: %v patches=%d", err, c.patches)
			}
		})
	}
}
