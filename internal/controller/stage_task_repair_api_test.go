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
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Deleting a Task in the middle of a repair stops the running attempt, charges
// its reservation and keeps the charges of the attempts before it.
func assertRepairingTaskDeletion(ctx context.Context, tr *TaskReconciler, project *tidev1.Project, work *tidev1.Task) {
	GinkgoHelper()
	running := work.Status.StageExecution.DeepCopy()
	Expect(k8sClient.Delete(ctx, work)).To(Succeed())
	gone := false
	for n := 0; n < 12 && !gone; n++ {
		_, err := tr.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(work)})
		Expect(err).NotTo(HaveOccurred())
		gone = apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKeyFromObject(work), work))
	}
	Expect(gone).To(BeTrue(), "a repaired Task was stranded by its own history: %+v", work.Status)
	Expect(apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKey{Namespace: work.Namespace, Name: running.JobName}, &batchv1.Job{}))).To(BeTrue(), "the running attempt outlived its Task")
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(project.Status.Budget.CostSpentCents).To(Equal(37 + 2*41 + 13 + running.Reservation.Cents))
	Expect(project.Status.Budget.PendingUsage).To(BeNil())
	Expect(tr.Deps.Reservations.TotalReservedForProject(project)).To(BeZero())
}

// A Task's first attempt breaks its path contract, its second is sent back by
// its check, and its third is accepted. Every attempt is paid for once, and no
// repair starts under a hold or loses its place when the manager restarts.
func assertStageTaskRepairAPI(ctx context.Context, parent *StageReconciler, tr *TaskReconciler, project *tidev1.Project, work, dependent *tidev1.Task, fault *stageTaskDispatchFault, reconcile func(*tidev1.Task) error) {
	GinkgoHelper()
	tr.Deps.VerifierImage = "example.invalid/verifier@sha256:" + strings.Repeat("b", 64)
	tr.Deps.VerifyDefaults = VerifyDefaults{Vendor: "openai", Model: "fixture-check-model"}
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	project.Spec.Budget.AbsoluteCapCents = 10000
	Expect(k8sClient.Update(ctx, project)).To(Succeed())
	until := func(what string, done func() bool) {
		GinkgoHelper()
		for range 12 {
			if done() {
				return
			}
			Expect(reconcile(work)).To(Succeed(), what)
		}
		Fail(fmt.Sprintf("%s did not happen: %+v", what, work.Status))
	}
	activeJob := func(name string) *batchv1.Job {
		GinkgoHelper()
		var job batchv1.Job
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: work.Namespace, Name: name}, &job)).To(Succeed())
		return &job
	}
	started := func(attempt int32) *batchv1.Job {
		GinkgoHelper()
		until("executor attempt", func() bool {
			e := work.Status.StageExecution
			return e.Attempt == attempt && e.JobUID != "" && e.State == stageExecutionRunning
		})
		return activeJob(work.Status.StageExecution.JobName)
	}
	envelopeOf := func(job *batchv1.Job) dispatch.EnvelopeIn {
		GinkgoHelper()
		var envelope dispatch.EnvelopeIn
		for _, env := range job.Spec.Template.Spec.Containers[0].Env {
			if env.Name == "ENVELOPE_IN_B64" {
				raw, err := base64.StdEncoding.DecodeString(env.Value)
				Expect(err).NotTo(HaveOccurred())
				Expect(json.Unmarshal(raw, &envelope)).To(Succeed())
			}
		}
		return envelope
	}
	checkout := func(job *batchv1.Job) []string {
		for _, c := range job.Spec.Template.Spec.InitContainers {
			if c.Name == "worktree-checkout" {
				return c.Args
			}
		}
		return nil
	}
	repo, err := openStageRepository(parent.WorkspaceRoot, string(project.UID))
	Expect(err).NotTo(HaveOccurred())

	// Attempt 1 leaves a file outside its declared paths.
	first := started(1)
	base := envelopeOf(first)
	Expect(base.RepairFindings).To(BeEmpty())
	attempt := work.Status.StageExecution.DeepCopy()
	finished := metav1.NewTime(time.Now().UTC().Truncate(time.Second))
	writeStageTaskCheckFixture(tr.StageWorkspaceRoot, work, dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(work.UID), AttemptID: attempt.ID, ExitCode: 1, TerminalReason: dispatch.TerminalReasonBlocked, Reason: "declared-output-paths-violation: stray.txt", CompletedAt: finished.Time, Usage: dispatch.Usage{EstimatedCostCents: 41, InputTokens: 100, OutputTokens: 20}})
	failStageTaskJobFixture(first, attempt.DispatchStartedAt, finished)
	tr.StageTaskDispatchEnabled = false
	until("first settlement", func() bool { return work.Status.StageExecution.Settled })
	Expect(reconcile(work)).To(Succeed())
	Expect(work.Status.StageExecution.Attempt).To(Equal(int32(1)), "disabled dispatch must not request another attempt")
	tr.StageTaskDispatchEnabled = true
	assertStageTaskWorkHeld(ctx, project, func() {
		Expect(reconcile(work)).To(Succeed(), "a Project hold must stop a repair without an error retry")
		Expect(work.Status.StageExecution.ID).To(Equal(attempt.ID), "a held Project must not request another attempt")
		Expect(meta.FindStatusCondition(work.Status.Conditions, stageWaitingCondition)).To(HaveField("Status", metav1.ConditionTrue))
	})
	Expect(readStageTaskSettlement(ctx, repo, work)).To(Succeed())
	fault.boundary = "intent"
	err = reconcile(work)
	Expect(errors.Is(err, fault.failure)).To(BeTrue(), "repair intent: %v", err)
	Expect(work.Status.StageExecution.Attempt).To(Equal(int32(2)))
	Expect(work.Status.StageExecution.Reservation).To(BeNil(), "a repair is requested before it is paid for")
	condition := meta.FindStatusCondition(work.Status.Conditions, "TaskRepair")
	Expect(condition).To(HaveField("Reason", "ExecutorFailed"))
	Expect(condition.Message).To(And(ContainSubstring("Attempt 2 of 3"), ContainSubstring("stray.txt")))
	// A restarted manager continues the requested attempt from the API and Git.
	tr.Deps.Reservations = budget.NewReservationStore()

	second := started(2)
	repaired := envelopeOf(second)
	Expect(repaired.RepairFindings).To(HaveLen(1))
	Expect(repaired.RepairFindings[0].Summary).To(ContainSubstring("stray.txt"))
	Expect(repaired.Prompt).To(Equal(base.Prompt), "a repair keeps the approved instructions")
	Expect(repaired.DeclaredOutputPaths).To(Equal(base.DeclaredOutputPaths))
	Expect(checkout(second)).To(ContainElement("--branch="+project.Status.Git.BaseSHA), "failed work leaves nothing to start from")
	finishStageExecutorFixture(ctx, parent, project, work, second)

	// Its check sends attempt 2 back, so attempt 3 starts from that commit.
	runCheck := func(attempt int32, verdict dispatch.Verdict) (candidate string) {
		GinkgoHelper()
		until("independent check", func() bool {
			e := stageadmission.CurrentTaskCheck(work)
			return e != nil && e.State == stageExecutionRunning
		})
		check := work.Status.StageCheckExecution
		Expect(check.Attempt).To(Equal(attempt))
		input, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, work)
		Expect(err).NotTo(HaveOccurred())
		Expect(input.BaseCommit).To(Equal(project.Status.Git.BaseSHA), "a rejected attempt must not move the run branch")
		in, err := input.Envelope(check)
		Expect(err).NotTo(HaveOccurred())
		fixtureStageTaskCheckTerminalOutput(parent.WorkspaceRoot, work, activeJob(check.JobName), *in.StageTaskCheck, input.CandidateCommit, verdict)
		return input.CandidateCommit
	}
	rejected := runCheck(1, dispatch.VerdictRepairable)
	third := started(3)
	Expect(meta.FindStatusCondition(work.Status.Conditions, "TaskRepair")).To(And(HaveField("Reason", "CheckAskedForChanges"), HaveField("Message", ContainSubstring("Attempt 3 of 3"))))
	Expect(checkout(third)).To(ContainElement("--branch=" + rejected))
	Expect(envelopeOf(third).RepairFindings).To(ConsistOf(HaveField("Summary", "Failed check (exit 1): test -f out.txt")))
	Expect(stageadmission.CurrentTaskCheck(work)).To(BeNil(), "the rejected attempt's check speaks for the repair")
	Expect(reconcile(dependent)).To(Succeed())
	Expect(dependent.Status.StageExecution).To(BeNil(), "a rejected prerequisite must hold its dependent")
	if project.Annotations["test.tideproject.k8s/task-repair"] == "Task repair deletion" {
		assertRepairingTaskDeletion(ctx, tr, project, work)
		return
	}
	finishStageExecutorFixture(ctx, parent, project, work, third)

	accepted := runCheck(2, dispatch.VerdictApproved)
	Expect(accepted).NotTo(Equal(rejected))
	until("acceptance", func() bool { return meta.IsStatusConditionTrue(work.Status.Conditions, "StageReady") })
	_, record, err := stageadmission.VerifyAcceptedTask(ctx, k8sClient, repo, work)
	Expect(err).NotTo(HaveOccurred())
	Expect(record.Integration.CandidateCommit).To(Equal(accepted))
	Expect(record.Execution.Attempt).To(Equal(int32(3)))
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(work.Status.LoopStatus.CostCents).To(Equal(int64(3*41+2*13)), "every attempt and check is charged once")
	Expect(project.Status.Budget.CostSpentCents).To(Equal(int64(37 + 3*41 + 2*13)))
	Expect(tr.Deps.Reservations.TotalReservedForProject(project)).To(BeZero())
	Expect(fault.creates).To(Equal(5), "three executors and two checks")
	Expect(reconcile(dependent)).To(Succeed())
	Expect(dependent.Status.StageExecution).NotTo(BeNil(), "an accepted repair must release its dependent: %+v", dependent.Status.Conditions)

	for _, task := range []*tidev1.Task{work, dependent} {
		task.Finalizers = slices.DeleteFunc(task.Finalizers, func(value string) bool { return value == budget.StageTaskAccountingFinalizer })
		Expect(k8sClient.Update(ctx, task)).To(Succeed())
	}
}
