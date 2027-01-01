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
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func assertStageTaskCheckCompletionAPI(ctx context.Context, r *TaskReconciler, task *tidev1.Task, project *tidev1.Project, job *batchv1.Job, ready *bool, accept bool) {
	repo, err := openStageRepository(r.StageWorkspaceRoot, string(project.UID))
	Expect(err).NotTo(HaveOccurred())
	input, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, task)
	Expect(err).NotTo(HaveOccurred())
	in, err := input.Envelope(task.Status.StageCheckExecution)
	Expect(err).NotTo(HaveOccurred())
	executor := task.Status.StageExecution.DeepCopy()
	checkID := task.Status.StageCheckExecution.ID
	verdict := dispatch.VerdictRepairable
	if accept {
		verdict = dispatch.VerdictApproved
	} else if project.Annotations["test.tideproject.k8s/blocked"] == "true" {
		verdict = dispatch.VerdictBlocked
	}
	transport := project.Annotations["test.tideproject.k8s/transport"]
	charge := int64(13)
	if transport == "Task integration failure" {
		// The initializer stopped at its merge: no checkpoint and no output.
		charge = task.Status.StageCheckExecution.Reservation.Cents
		failStageTaskJobFixture(job, task.Status.StageCheckExecution.DispatchStartedAt, metav1.NewTime(time.Now().UTC().Truncate(time.Second)))
	} else if transport != "" {
		unknown := transport == "Task infrastructure exhaustion"
		if unknown {
			charge = task.Status.StageCheckExecution.Reservation.Cents
			Expect(charge).To(Equal(int64(250)))
		}
		fixtureStageTaskCheckTransportFailure(r.StageWorkspaceRoot, task, job, *in.StageTaskCheck, unknown)
	} else {
		fixtureStageTaskCheckTerminalOutput(r.StageWorkspaceRoot, task, job, *in.StageTaskCheck, input.CandidateCommit, verdict)
	}
	r.StageTaskDispatchEnabled = false
	*ready = false
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	spent := project.Status.Budget.CostSpentCents
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{Type: tidev1.ConditionBillingHalt, Status: metav1.ConditionTrue, Reason: "Fixture", Message: "hold new work"})
	Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
	fault := &stageTaskDispatchFault{Client: k8sClient, lane: "verifier", failure: errors.New("lost independent completion response")}
	r.Client = fault
	interruptions := make([]map[string]any, 0, 4)
	for _, boundary := range []string{"check-output", "project-pending", "check-settlement", "project-clear"} {
		fault.boundary = boundary
		_, _, err := r.reconcileStageTaskCheckCompletion(ctx, task)
		Expect(errors.Is(err, fault.failure)).To(BeTrue(), "%s: %v", boundary, err)
		Expect(fault.boundary).To(BeEmpty(), boundary)
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		Expect(reflect.DeepEqual(task.Status.StageExecution, executor)).To(BeTrue())
		interruptions = append(interruptions, map[string]any{"boundary": boundary, "taskResourceVersion": task.ResourceVersion, "checkExecution": task.Status.StageCheckExecution.DeepCopy(), "projectResourceVersion": project.ResourceVersion, "budget": project.Status.Budget})
	}
	// Reconciliation itself finishes the retained archive while all new dispatch
	// remains disabled. Repetition cannot charge this exact check a second time.
	for range 2 {
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)})
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		Expect(project.Status.Budget.CostSpentCents).To(Equal(spent + charge))
		Expect(project.Status.Budget.PendingUsage).To(BeNil())
		Expect(task.Status.StageCheckExecution.Settled).To(BeTrue())
		Expect(*task.Status.StageCheckExecution.SettledCostCents).To(Equal(charge))
		Expect(task.Status.LoopStatus.CostCents).To(Equal(*executor.SettledCostCents + charge))
		Expect(task.Status.StageCheckExecution.ID).To(Equal(checkID))
		Expect(reflect.DeepEqual(task.Status.StageExecution, executor)).To(BeTrue())
		Expect(meta.IsStatusConditionTrue(task.Status.Conditions, "StageReady")).To(BeFalse())
	}
	if transport != "" && transport != "Task integration failure" {
		Expect(meta.FindStatusCondition(task.Status.Conditions, "StageReady").Reason).To(Equal("StageDispatchDisabled"))
	}
	Expect(readStageTaskCheckSettlement(ctx, repo, task)).To(Succeed())
	Expect(r.Deps.Reservations.TotalReservedForProject(project)).To(BeZero())
	ref, _, err := stageadmission.ReadTaskCheckSettlement(ctx, repo, task.Namespace, *task.Spec.ProjectRef, tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}, checkID)
	Expect(err).NotTo(HaveOccurred())
	if transport == "Task integration failure" {
		assertStageTaskIntegrationIncompleteAPI(ctx, r, task, project, *in.StageTaskCheck)
		return
	}
	if verdict == dispatch.VerdictBlocked {
		Expect(verificationBlocked(task.Status.Conditions)).To(BeTrue())
		Expect(verificationBlocked(project.Status.Conditions)).To(BeTrue())
		hold := meta.FindStatusCondition(project.Status.Conditions, tidev1.ConditionVerifyHalt)
		Expect(hold.Message).To(ContainSubstring("tide resume task/" + task.Name))
		Expect(hold.Message).To(ContainSubstring(string(task.UID)))
		Expect(hold.Message).To(ContainSubstring(checkID))
		check := task.Status.StageCheckExecution.DeepCopy()
		parent := task.Spec.StageRef
		target := stageadmission.VerificationTarget{ProjectUID: string(project.UID), UID: string(task.UID), StageUID: parent.UID, Revision: parent.Revision, Digest: parent.PlanDigest, ExecutionID: checkID}
		Expect(r.recordStageTaskCheckCondition(ctx, task, errors.New("interrupted Project status write"))).To(Succeed())
		Expect(stageadmission.ResumeVerification(ctx, k8sClient, task, target)).To(Succeed())
		_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)})
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
		Expect(meta.IsStatusConditionFalse(task.Status.Conditions, tidev1.ConditionVerifyHalt)).To(BeTrue())
		Expect(meta.IsStatusConditionFalse(project.Status.Conditions, tidev1.ConditionVerifyHalt)).To(BeTrue())
		Expect(meta.IsStatusConditionTrue(project.Status.Conditions, tidev1.ConditionBillingHalt)).To(BeTrue())
		Expect(meta.IsStatusConditionTrue(task.Status.Conditions, "StageReady")).To(BeFalse())
		Expect(task.Status.StageCheckExecution).To(Equal(check))
		Expect(meta.FindStatusCondition(task.Status.Conditions, "StageCheckReady").Reason).To(Equal("StageCheckObserved"))
		Expect(meta.FindStatusCondition(task.Status.Conditions, "StageReady").Reason).To(Equal(stageadmission.VerificationResolved))
		Expect(project.Status.Budget.CostSpentCents).To(Equal(spent + 13))
		return
	}
	if verdict == dispatch.VerdictRepairable {
		Expect(meta.FindStatusCondition(task.Status.Conditions, "StageReady").Reason).To(Equal("TaskCheckRepairable"))
	}
	if path := os.Getenv("TIDE_STAGE_TASK_CHECK_COMPLETION_EVIDENCE"); path != "" {
		raw, err := json.MarshalIndent(map[string]any{"qualification": "envtest check completion and exact 13-cent debit; fixture native REPAIRABLE transport and terminal Job; no Pod, inference or Task acceptance", "task": task, "project": project, "settlement": ref, "interruptions": interruptions}, "", "  ")
		Expect(err).NotTo(HaveOccurred())
		Expect(os.WriteFile(path, append(raw, '\n'), 0600)).To(Succeed())
	}
	if accept {
		if project.Annotations["test.tideproject.k8s/integration-recheck"] == "true" {
			*ready = true
			assertStageTaskIntegrationRecheckAPI(ctx, r, task, project)
		} else {
			assertStageTaskAcceptedAPI(ctx, r, task, project)
		}
	}
}

// An unintegrated candidate was never judged. It is neither an inference
// transport failure nor a verifier result, and it must not retry by itself.
func assertStageTaskIntegrationIncompleteAPI(ctx context.Context, r *TaskReconciler, task *tidev1.Task, project *tidev1.Project, check dispatch.StageTaskCheckContext) {
	meta.RemoveStatusCondition(&project.Status.Conditions, tidev1.ConditionBillingHalt)
	Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
	r.StageTaskDispatchEnabled = true
	failed, iteration := task.Status.StageCheckExecution.DeepCopy(), task.Status.LoopStatus.Iteration
	observe := func(reason string, want ...string) {
		for range 2 {
			_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)})
			Expect(err).NotTo(HaveOccurred())
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
			ready := meta.FindStatusCondition(task.Status.Conditions, "StageReady")
			Expect(ready.Reason).To(Equal(reason), ready.Message)
			for _, value := range append(want, "tide rescope stage/"+task.Spec.StageRef.Name) {
				Expect(ready.Message).To(ContainSubstring(value))
			}
			Expect(task.Status.StageCheckExecution).To(Equal(failed))
			Expect(task.Status.LoopStatus.Iteration).To(Equal(iteration))
		}
	}
	observe("TaskIntegrationIncomplete", failed.ID, check.BaseCommit, check.CandidateCommit)
	// The same missing output after a retained checkpoint is a failed check.
	fixtureStageTaskCheckMerge(r.StageWorkspaceRoot, task, check)
	observe("TaskCheckFailed")
}

func fixtureStageTaskCheckTerminalOutput(root string, task *tidev1.Task, job *batchv1.Job, check dispatch.StageTaskCheckContext, candidate string, verdict dispatch.Verdict) {
	finished := time.Now().UTC().Truncate(time.Second)
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(task.UID), LoopRunID: string(task.UID), AttemptID: check.ID,
		ExitCode: 0, TerminalReason: dispatch.TerminalReasonCompleted, CompletedAt: finished, Usage: dispatch.Usage{InputTokens: 16, OutputTokens: 4, EstimatedCostCents: 13},
		Verdict: &dispatch.GateDecision{Verdict: verdict}, Git: &dispatch.GitOutput{HeadSHA: candidate},
		StageTaskCheck: &dispatch.StageTaskCheckResult{StageTaskCheckContext: check, JobUID: string(job.UID), CheckedCommit: candidate, Commands: []dispatch.StageTaskCommandResult{{Command: "test -f out.txt", ExitCode: 1}}}}
	if verdict == dispatch.VerdictBlocked {
		out.StageTaskCheck.Commands[0].ExitCode = 0
		out.Verdict.Findings = []dispatch.Finding{{Dimension: "disputed-requirement", Severity: "blocker", SuggestedFix: "untrusted suggestion"}}
		out.StageTaskCheck.Requirements = []dispatch.StageCheckRequirement{{ID: "instructions-1", Sentences: []string{"Deliver the required output."}, Observations: []dispatch.StageCheckObservation{{Outcome: dispatch.StageCheckDisputed, Sentence: 1, Sentences: []int{1}, Situation: "check", Result: "partial", Kind: "content", Path: "out.txt", Quote: "fixture"}}}}
	}
	if verdict == dispatch.VerdictApproved {
		out.StageTaskCheck.Commands[0].ExitCode = 0
		out.StageTaskCheck.Artifacts = []dispatch.StageTaskArtifactCheck{{Path: "out.txt", SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("fixture produced Task output\n")))}}
	}
	bindFixtureInvocations(out.StageTaskCheck)
	writeStageTaskCheckFixture(root, task, out)
	job.Status.Succeeded = 1
	job.Status.StartTime = task.Status.StageCheckExecution.DispatchStartedAt.DeepCopy()
	job.Status.CompletionTime = new(metav1.NewTime(finished))
	job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobSuccessCriteriaMet, Status: "True", LastTransitionTime: *job.Status.CompletionTime}, {Type: batchv1.JobComplete, Status: "True", LastTransitionTime: *job.Status.CompletionTime}}
	Expect(k8sClient.Status().Update(context.Background(), job)).To(Succeed())
}

func writeStageTaskCheckFixture(root string, task *tidev1.Task, out dispatch.EnvelopeOut) {
	raw, err := json.Marshal(out)
	Expect(err).NotTo(HaveOccurred())
	path := filepath.Join(root, task.Spec.ProjectRef.UID, "workspace", "envelopes", out.AttemptID, "out.json")
	Expect(os.MkdirAll(filepath.Dir(path), 0750)).To(Succeed())
	Expect(os.WriteFile(path, raw, 0600)).To(Succeed())
}

func bindFixtureInvocations(r *dispatch.StageTaskCheckResult) {
	if r == nil || r.CommandDigests == nil {
		return
	}
	for i := range r.Commands {
		r.Commands[i].BindInvocation(r.ID, r.CheckedCommit, i+1, dispatch.CommandDigest("fixture output"))
	}
	if r.IntegrationGateResult != nil {
		r.IntegrationGateResult.BindInvocation(r.ID, r.CheckedCommit, len(r.Commands)+1, dispatch.CommandDigest("fixture gate"))
	}
}
