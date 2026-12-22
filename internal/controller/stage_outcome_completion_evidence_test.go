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
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func approvedSyntheticStageOutcome(t *testing.T) (*StageReconciler, *tidev1.Project, *tidev1.Stage, *batchv1.Job) {
	t.Helper()
	return syntheticStageVerdict(t, dispatch.VerdictApproved)
}

func syntheticStageVerdict(t *testing.T, verdict dispatch.Verdict) (*StageReconciler, *tidev1.Project, *tidev1.Stage, *batchv1.Job) {
	t.Helper()
	r, p, s, job := terminalSyntheticOutcome(t)
	ctx := context.Background()
	repo, err := r.stageRepository(s)
	if err != nil {
		t.Fatal(err)
	}
	input, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, s)
	if err != nil {
		t.Fatal(err)
	}
	in, err := input.Envelope(s.Status.VerificationExecution)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(r.WorkspaceRoot, string(p.UID), "workspace", "envelopes", s.Status.VerificationExecution.ID, "out.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out dispatch.EnvelopeOut
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	out.ExitCode, out.TerminalReason = 0, dispatch.TerminalReasonCompleted
	out.Verdict = &dispatch.GateDecision{Verdict: verdict}
	out.Git = &dispatch.GitOutput{HeadSHA: input.Subject.BaseCommit}
	result := &dispatch.StageOutcomeCheckResult{StageOutcomeCheckContext: *in.StageOutcomeCheck, JobUID: s.Status.VerificationExecution.JobUID, CheckedCommit: input.Subject.BaseCommit, Commands: []dispatch.StageTaskCommandResult{}, Artifacts: []dispatch.StageTaskArtifactCheck{}, Criteria: []dispatch.StageOutcomeCriterionResult{}}
	for _, command := range in.Verify.Commands {
		result.Commands = append(result.Commands, dispatch.StageTaskCommandResult{Command: command})
	}
	if result.IntegrationGate != nil {
		result.IntegrationGateResult = &dispatch.StageTaskCommandResult{Command: *result.IntegrationGate}
	}
	commit, err := repo.CommitObject(plumbing.NewHash(result.CheckedCommit))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range in.Verify.RequiredArtifacts {
		file, err := commit.File(path)
		if err != nil {
			t.Fatal(err)
		}
		content, err := file.Contents()
		if err != nil {
			t.Fatal(err)
		}
		result.Artifacts = append(result.Artifacts, dispatch.StageTaskArtifactCheck{Path: path, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(content)))})
	}
	for _, criterion := range input.Subject.Scope.PriorPlan.Acceptance {
		result.Criteria = append(result.Criteria, dispatch.StageOutcomeCriterionResult{ID: criterion.ID, Verdict: verdict, Reason: "synthetic judgment over retained original evidence"})
	}
	if input.Subject.Scope.PriorPlan.NoWork != nil {
		result.NoWork = &dispatch.StageOutcomeNoWorkResult{Verdict: dispatch.VerdictApproved, Reason: "synthetic explicit no-work check"}
	}
	out.StageOutcomeCheck = result
	raw, err = json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return r, p, s, job
}

func TestStageBlockedOutcomeRetainsHaltAfterSettlement(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, project, scope, _ := syntheticStageVerdict(t, dispatch.VerdictBlocked)
	spent := project.Status.Budget.CostSpentCents
	for range 2 {
		if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)}); err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
			t.Fatal(err)
		}
		e := scope.Status.VerificationExecution
		if !e.Settled || e.Output == nil || e.State != stageExecutionCompleted || project.Status.Budget.CostSpentCents != spent+13 || project.Status.Budget.PendingUsage != nil {
			t.Fatal("blocked output lost its exact settlement")
		}
		if !meta.IsStatusConditionTrue(scope.Status.Conditions, tidev1.ConditionVerifyHalt) || meta.IsStatusConditionTrue(scope.Status.Conditions, "Ready") {
			t.Fatal("blocked verdict did not retain a local verification halt")
		}
		if !meta.IsStatusConditionTrue(project.Status.Conditions, tidev1.ConditionVerifyHalt) {
			t.Fatal("blocked verdict did not halt the Project")
		}
	}
}

func TestStageOutcomeCompletionRetainsApprovedEvidenceWithoutAcceptance(t *testing.T) {
	t.Parallel()
	r, _, s, _ := approvedSyntheticStageOutcome(t)
	ctx := context.Background()
	repo, err := r.stageRepository(s)
	if err != nil {
		t.Fatal(err)
	}
	input, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, s)
	if err != nil {
		t.Fatal(err)
	}
	r.OutcomeDispatchEnabled = false
	if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}); err != nil {
		t.Fatal(err)
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
		t.Fatal(err)
	}
	if s.Status.VerificationExecution.State != stageExecutionCompleted || !s.Status.VerificationExecution.Settled || meta.IsStatusConditionTrue(s.Status.Conditions, "Ready") || meta.IsStatusConditionTrue(s.Status.Conditions, "StageReady") {
		t.Fatal("approved transport was not settled independently of Stage acceptance")
	}
	_, retained, err := stageadmission.RecoverOutcomeOutput(ctx, repo, s)
	if err != nil {
		t.Fatal(err)
	}
	if retained.Verdict == nil || retained.Verdict.Verdict != dispatch.VerdictApproved || len(retained.StageOutcomeCheck.Criteria) != len(input.Subject.Scope.PriorPlan.Acceptance) {
		t.Fatal("completion lost native criterion evidence")
	}
	receipt := s.Status.VerificationExecution.DeepCopy()
	// Once settled, new admission stays unavailable without changing the
	// completed observation or borrowing approval as Stage acceptance.
	r.OutcomeDispatchEnabled = false
	r.Deps.EndpointAdmission.ReadyForDispatch = func() bool { t.Fatal("settled approved attempt re-entered endpoint admission"); return false }
	for range 2 {
		if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}); err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
			t.Fatal(err)
		}
		condition := meta.FindStatusCondition(s.Status.Conditions, "OutcomeDispatchReady")
		ready := meta.FindStatusCondition(s.Status.Conditions, "Ready")
		if condition == nil || condition.Reason != "OutcomeAttemptCompleted" || ready == nil || ready.Reason != "StageAcceptancePending" || meta.IsStatusConditionTrue(s.Status.Conditions, "Ready") || !reflect.DeepEqual(receipt, s.Status.VerificationExecution) {
			t.Fatal("settled approved outcome lost its terminal observation or accepted Stage")
		}
	}
}
