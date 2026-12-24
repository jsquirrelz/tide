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

// Plan 13-02 Task 1 — RED tests for BillingHalt condition vocabulary + shared helpers.
// Tests: checkBillingHalt and the Stage executor billing halt.
package controller

import (
	"context"
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

// ---------- isBillingFailureReason ----------

// ---------- checkBillingHalt ----------

func TestCheckBillingHalt_TrueWhenConditionPresent(t *testing.T) {
	project := &tideprojectv1alpha3.Project{}
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionBillingHalt,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonCreditBalanceTooLow,
		LastTransitionTime: metav1.Now(),
	})
	if !checkBillingHalt(project) {
		t.Error("expected checkBillingHalt=true when BillingHalt=True condition present")
	}
}

func TestCheckBillingHalt_FalseWhenConditionAbsent(t *testing.T) {
	project := &tideprojectv1alpha3.Project{}
	if checkBillingHalt(project) {
		t.Error("expected checkBillingHalt=false when no conditions")
	}
}

func TestCheckBillingHalt_FalseWhenConditionFalse(t *testing.T) {
	project := &tideprojectv1alpha3.Project{}
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionBillingHalt,
		Status:             metav1.ConditionFalse,
		Reason:             "cleared",
		LastTransitionTime: metav1.Now(),
	})
	if checkBillingHalt(project) {
		t.Error("expected checkBillingHalt=false when BillingHalt=False")
	}
}

func TestCheckBillingHalt_FalseForNilProject(t *testing.T) {
	if checkBillingHalt(nil) {
		t.Error("expected checkBillingHalt=false for nil project")
	}
}

// ---------- setBillingHaltIfNeeded ----------

// ---------------------------------------------------------------------------
// Plan 13-05 Task 2 — WR-03 time-fence: jobStart guard in setBillingHaltIfNeeded
// Tests for the new setBillingHaltIfNeeded(ctx, c, project, reason, jobStart) signature.
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Phase 63 D-11 — provider-neutral BillingHalt: any provider's billing
// exhaustion sets the SAME single project-wide condition, never a
// per-provider-scoped variant.
// ---------------------------------------------------------------------------

// An executor whose provider reported exhausted credit stops with an authentic
// failed result. Completion settles that attempt's own charge and holds all
// new Project dispatch until the operator resumes billing.
func TestStageTaskExecutorBillingExhaustionHaltsProject(t *testing.T) {
	t.Parallel()
	r, api, task, project, job, repo := stageTaskExpiryFixture(t)
	ctx := context.Background()
	e := task.Status.StageExecution
	job.Spec.Suspend = new(false)
	if err := api.Update(ctx, job); err != nil {
		t.Fatal(err)
	}
	finished := metav1.NewTime(e.DispatchStartedAt.Add(time.Minute))
	job.Status.Failed, job.Status.StartTime = 1, e.DispatchStartedAt.DeepCopy()
	job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobFailureTarget, Status: "True", LastTransitionTime: finished}, {Type: batchv1.JobFailed, Status: "True", LastTransitionTime: finished}}
	if err := api.Status().Update(ctx, job); err != nil {
		t.Fatal(err)
	}
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(task.UID), AttemptID: e.ID, ExitCode: 1,
		TerminalReason: dispatch.TerminalReasonToolFailure, Reason: dispatch.BillingHaltReasonPrefix + " agent-error: Error code: 400", CompletedAt: finished.Time, Usage: dispatch.Usage{EstimatedCostCents: 41, InputTokens: 100, OutputTokens: 20}}
	if _, err := (stageadmission.TaskOutputWriter{Repository: repo, Task: task, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(context.Context) error { return nil }}).Persist(ctx, out); err != nil {
		t.Fatal(err)
	}
	reconcileTaskExpiry(t, r, api, task, 3)
	if e := task.Status.StageExecution; e.State != stageExecutionFailed || !e.Settled || e.SettledCostCents == nil || *e.SettledCostCents != 41 {
		t.Fatalf("failed executor did not settle its exact own charge: %+v", e)
	}
	if err := api.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
		t.Fatal(err)
	}
	halt := meta.FindStatusCondition(project.Status.Conditions, tideprojectv1alpha3.ConditionBillingHalt)
	if halt == nil || halt.Status != metav1.ConditionTrue || halt.Reason != tideprojectv1alpha3.ReasonCreditBalanceTooLow || !strings.Contains(halt.Message, e.ID) {
		t.Fatalf("executor billing exhaustion did not halt the Project: %+v", halt)
	}
	if project.Status.Budget.CostSpentCents != 41 {
		t.Fatalf("Project charge = %d, want 41", project.Status.Budget.CostSpentCents)
	}
}
