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
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Job identity and output are explicitly synthetic; the retained child Git
// evidence is original. This proves controller composition, not live execution.
func terminalSyntheticOutcome(t *testing.T) (*StageReconciler, *tidev1.Project, *tidev1.Stage, *batchv1.Job) {
	t.Helper()
	r, p, s, api := configuredSyntheticOutcomeDispatch(t)
	ctx := context.Background()
	s, job, err := r.dispatchStageOutcome(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	finished := time.Now().UTC().Truncate(time.Second)
	job.Status.Succeeded = 1
	job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: "True", LastTransitionTime: metav1.NewTime(finished)}}
	if err := api.Status().Update(ctx, job); err != nil {
		t.Fatal(err)
	}
	repo, err := r.stageRepository(s)
	if err != nil {
		t.Fatal(err)
	}
	input, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, s)
	if err != nil {
		t.Fatal(err)
	}
	endpoint := input.Provider.Endpoint
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(s.UID), LoopRunID: string(s.UID), AttemptID: s.Status.VerificationExecution.ID, ExitCode: 1, TerminalReason: dispatch.TerminalReasonInvalidOutput, CompletedAt: finished, Reason: "synthetic verifier failure", Usage: dispatch.Usage{InputTokens: 16, OutputTokens: 4, EstimatedCostCents: 13, EndpointName: endpoint.Name, EndpointDigest: endpoint.Digest, CostSource: "fixed-endpoint"}}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(r.WorkspaceRoot, string(p.UID), "workspace", "envelopes", out.AttemptID, "out.json")
	if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return r, p, s, job
}

func TestStageOutcomeCompletionWhileDispatchDisabled(t *testing.T) {
	r, p, s, _ := terminalSyntheticOutcome(t)
	ctx := context.Background()
	planner := s.Status.PlannerExecution.DeepCopy()
	spent := p.Status.Budget.CostSpentCents
	r.OutcomeDispatchEnabled = false
	r.Deps.EndpointAdmission.ReadyForDispatch = func() bool { return false }
	meta.SetStatusCondition(&p.Status.Conditions, metav1.Condition{Type: tidev1.ConditionBillingHalt, Status: metav1.ConditionTrue, Reason: "Fixture", Message: "hold new work"})
	if err := r.Status().Update(ctx, p); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}); err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
			t.Fatal(err)
		}
		e := s.Status.VerificationExecution
		if !e.Settled || e.SettledCostCents == nil || *e.SettledCostCents != 13 || e.State != stageExecutionFailed || e.Output == nil || p.Status.Budget.CostSpentCents != spent+13 || p.Status.Budget.PendingUsage != nil {
			t.Fatal("terminal outcome did not settle its exact own charge while new dispatch was held")
		}
		if !reflect.DeepEqual(s.Status.PlannerExecution, planner) || meta.IsStatusConditionTrue(s.Status.Conditions, "Ready") {
			t.Fatal("completion changed planner status or accepted Stage")
		}
	}
	repo, err := r.stageRepository(s)
	if err != nil {
		t.Fatal(err)
	}
	_, archive, err := stageadmission.ReadOutcomeExecutionSettlement(ctx, repo, s)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(&archive.Execution, s.Status.VerificationExecution) || r.Deps.Reservations.TotalReservedForProject(p) != 0 {
		t.Fatal("completion lacked exact archive or retained reservation")
	}
}

func TestStageOutcomeCompletionAfterOriginalLoopExpiry(t *testing.T) {
	r, p, s, _ := terminalSyntheticOutcome(t)
	ctx := context.Background()
	expired := s.Status.VerificationExecution.RequestedAt.Add(24 * time.Hour)
	r.OutcomeNow = func() time.Time { return expired }
	spent := p.Status.Budget.CostSpentCents
	for range 2 {
		if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}); err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
			t.Fatal(err)
		}
		e := s.Status.VerificationExecution
		if !e.Settled || e.SettledCostCents == nil || *e.SettledCostCents != 13 || p.Status.Budget.CostSpentCents != spent+13 || p.Status.Budget.PendingUsage != nil {
			t.Fatal("original loop expiry blocked or duplicated completion charge")
		}
	}
}
