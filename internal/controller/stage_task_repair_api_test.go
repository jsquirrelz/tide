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
	"github.com/jsquirrelz/tide/internal/taskattempts"
	"github.com/jsquirrelz/tide/pkg/dispatch"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	taskChallengeScenario   = "Task repair challenge"
	taskChallengeStop       = "Task repair challenge stopped"
	taskChallengeRepairable = "Task repair challenge repairable"
	taskChallengeFailed     = "Task repair challenge failed"
	taskDisputeScenario     = "Task repair after dispute"
	taskCheckpointScenario  = "Task repair from a checkpoint"
	taskExhaustedScenario   = "Task repair exhausted"
)

// taskAttempts drives the executor attempts of one Task and their checks.
type taskAttempts struct {
	parent    *StageReconciler
	tr        *TaskReconciler
	project   *tidev1.Project
	work      *tidev1.Task
	repo      *gogit.Repository
	reconcile func(*tidev1.Task) error
}

func (a *taskAttempts) until(what string, done func() bool) {
	GinkgoHelper()
	for range 12 {
		if done() {
			return
		}
		Expect(a.reconcile(a.work)).To(Succeed(), what)
	}
	Fail(fmt.Sprintf("%s did not happen: %+v", what, a.work.Status))
}

func (a *taskAttempts) job(ctx context.Context, name string) *batchv1.Job {
	GinkgoHelper()
	var job batchv1.Job
	Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: a.work.Namespace, Name: name}, &job)).To(Succeed())
	return &job
}

func (a *taskAttempts) started(ctx context.Context, attempt int32) *batchv1.Job {
	GinkgoHelper()
	a.until("executor attempt", func() bool {
		e := a.work.Status.StageExecution
		return e != nil && e.Attempt == attempt && e.JobUID != "" && e.State == stageExecutionRunning
	})
	return a.job(ctx, a.work.Status.StageExecution.JobName)
}

// check gives the current attempt's independent check a verdict.
func (a *taskAttempts) check(ctx context.Context, attempt int32, base string, verdict dispatch.Verdict) (candidate string) {
	GinkgoHelper()
	a.until("independent check", func() bool {
		e := stageadmission.CurrentTaskCheck(a.work)
		return e != nil && e.State == stageExecutionRunning
	})
	check := a.work.Status.StageCheckExecution
	Expect(check.Attempt).To(Equal(attempt))
	input, err := stageadmission.ReadTaskCheckExecutionInput(ctx, a.repo, a.work)
	Expect(err).NotTo(HaveOccurred())
	Expect(input.BaseCommit).To(Equal(base), "work that is not accepted must not move the run branch")
	in, err := input.Envelope(check)
	Expect(err).NotTo(HaveOccurred())
	fixtureStageTaskCheckTerminalOutput(a.parent.WorkspaceRoot, a.work, a.job(ctx, check.JobName), *in.StageTaskCheck, input.CandidateCommit, verdict)
	return input.CandidateCommit
}

// save writes what the current attempt's worker keeps while it runs.
func (a *taskAttempts) save(ctx context.Context, path, content string) string {
	GinkgoHelper()
	input, err := stageadmission.ReadTaskExecutionInput(ctx, a.repo, a.work)
	Expect(err).NotTo(HaveOccurred())
	start, err := a.repo.CommitObject(plumbing.NewHash(input.StartCommit()))
	Expect(err).NotTo(HaveOccurred())
	tree, err := start.Tree()
	Expect(err).NotTo(HaveOccurred())
	files := map[string][]byte{}
	Expect(tree.Files().ForEach(func(file *object.File) error {
		text, err := file.Contents()
		files[file.Name] = []byte(text)
		return err
	})).To(Succeed())
	files[path] = []byte(content)
	saved := commitFilesFixture(a.repo, start.Hash, files)
	name := plumbing.ReferenceName(dispatch.TaskProgressReference(string(a.work.UID), a.work.Status.StageExecution.ID))
	Expect(a.repo.Storer.SetReference(plumbing.NewHashReference(name, saved))).To(Succeed())
	return saved.String()
}

// outOfTime ends the current attempt as a worker does at its deadline.
func (a *taskAttempts) outOfTime(job *batchv1.Job) {
	GinkgoHelper()
	e, finished := a.work.Status.StageExecution, metav1.NewTime(time.Now().UTC().Truncate(time.Second))
	writeStageTaskCheckFixture(a.parent.WorkspaceRoot, a.work, dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(a.work.UID), AttemptID: e.ID, ExitCode: 1,
		TerminalReason: dispatch.TerminalReasonCapExceeded, Reason: "wall-clock-exhausted: used 7140 of its 7200 seconds", CompletedAt: finished.Time, Usage: dispatch.Usage{EstimatedCostCents: 41, InputTokens: 100, OutputTokens: 20},
		Execution: &dispatch.ExecutionReport{EndedBy: dispatch.RunWallClock, WallClockSeconds: 7200, FinishSeconds: 60, ElapsedSeconds: 7140, Rounds: 220, RoundLimit: 300}})
	failStageTaskJobFixture(job, e.DispatchStartedAt, finished)
}

// restart forgets everything that the manager holds in memory.
func (a *taskAttempts) restart() { a.tr.Deps.Reservations = budget.NewReservationStore() }

func (a *taskAttempts) expectContinues(job *batchv1.Job, start string, findings int) {
	GinkgoHelper()
	envelope := taskJobEnvelope(job)
	Expect(taskJobCheckout(job)).To(ContainElement("--branch="+start), "the next attempt starts from the unfinished work")
	Expect(envelope.StartUnchecked).To(BeTrue(), "nothing has checked that work")
	Expect(envelope.RepairFindings).To(HaveLen(findings))
	Expect(envelope.RepairFindings[0].Summary).To(ContainSubstring("cut off and left unchecked changes to 1 declared files"))
	Expect(meta.FindStatusCondition(a.work.Status.Conditions, "TaskRepair").Message).To(ContainSubstring("starts from commit " + start))
}

// The first attempt runs out of time and the second is killed without a word.
// Each leaves a checkpoint, and the third finishes from the last one. Nothing on
// the way counts as accepted, and only the check of the finished work does.
func (a *taskAttempts) recoverFromCheckpoints(ctx context.Context, dependent *tidev1.Task, fault *stageTaskDispatchFault) {
	GinkgoHelper()
	base := a.project.Status.Git.BaseSHA
	first := a.started(ctx, 1)
	original := taskJobEnvelope(first)
	Expect(original.StartUnchecked).To(BeFalse())
	half := a.save(ctx, "out.txt", "first half\n")
	a.outOfTime(first)
	// The manager stops right after it recorded the next attempt.
	fault.boundary = "intent"
	var lost error
	for n := 0; n < 12 && lost == nil; n++ {
		lost = a.reconcile(a.work)
	}
	Expect(errors.Is(lost, fault.failure)).To(BeTrue(), "%v", lost)
	Expect(a.work.Status.StageExecution.Attempt).To(Equal(int32(2)))
	a.restart()

	second := a.started(ctx, 2)
	a.expectContinues(second, half, 1)
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(a.project), a.project)).To(Succeed())
	left := a.project.Spec.Budget.AbsoluteCapCents - a.project.Status.Budget.CostSpentCents
	Expect(taskJobEnvelope(second).Caps.CostCents).To(Equal(left), "an attempt may spend what the budget has left")
	Expect(a.work.Status.StageExecution.Reservation.LimitCents).To(HaveValue(Equal(left)))
	Expect(taskJobEnvelope(second).Prompt).To(Equal(original.Prompt), "a repair keeps the approved instructions")
	Expect(taskJobEnvelope(second).DeclaredOutputPaths).To(Equal(original.DeclaredOutputPaths))
	Expect(stageadmission.CurrentTaskCheck(a.work)).To(BeNil(), "unfinished work must not reach a check")
	more := a.save(ctx, "out.txt", "first half\nsecond half\n")
	reserved := a.work.Status.StageExecution.Reservation.Cents
	failStageTaskJobFixture(second, a.work.Status.StageExecution.DispatchStartedAt, metav1.NewTime(time.Now().UTC().Truncate(time.Second)))
	a.restart()

	third := a.started(ctx, 3)
	a.expectContinues(third, more, 2)
	Expect(a.reconcile(dependent)).To(Succeed())
	Expect(dependent.Status.StageExecution).To(BeNil(), "unfinished work must hold its dependent")
	Expect(currentTaskAcceptedCondition(a.work)).To(BeNil())
	finishStageExecutorFixture(ctx, a.parent, a.project, a.work, third)
	accepted := a.check(ctx, 1, base, dispatch.VerdictApproved)
	Expect(accepted).NotTo(BeElementOf(half, more))
	a.until("acceptance", func() bool { return meta.IsStatusConditionTrue(a.work.Status.Conditions, "StageReady") })
	_, record, err := stageadmission.VerifyAcceptedTask(ctx, k8sClient, a.repo, a.work)
	Expect(err).NotTo(HaveOccurred())
	Expect(record.Integration.CandidateCommit).To(Equal(accepted))
	Expect(record.Execution.Attempt).To(Equal(int32(3)))
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(a.project), a.project)).To(Succeed())
	Expect(a.work.Status.LoopStatus.CostCents).To(Equal(2*41+reserved+13), "every attempt is charged once, the killed one as it was reserved")
	Expect(fault.creates).To(Equal(4), "three executors and one check")
	attempts := a.attempts(ctx, a.work.Name)
	Expect(attempts).To(HaveLen(3))
	Expect([]string{attempts[0].StartCommit, attempts[1].StartCommit, attempts[2].StartCommit}).To(Equal([]string{base, half, more}))
	Expect([]bool{attempts[0].StartUnchecked, attempts[1].StartUnchecked, attempts[2].StartUnchecked}).To(Equal([]bool{false, true, true}))
	Expect(attempts[1].Execution).To(BeNil(), "the killed worker reported nothing")
	Expect(attempts[1].Checkpoint.Commit).To(Equal(more))
	Expect(attempts[2].Candidate).To(Equal(accepted))
	Expect(attempts[2].Next).To(Equal("its independent check decides"))
	Expect(a.attempts(ctx, "no such Task")).To(BeEmpty())
	Expect(a.reconcile(dependent)).To(Succeed())
	Expect(dependent.Status.StageExecution).NotTo(BeNil(), "accepted work must release its dependent: %+v", dependent.Status.Conditions)
	a.release(ctx, dependent)
}

// Every attempt runs out of time. Nothing starts a fourth, and the Task says
// where the unfinished work is.
func (a *taskAttempts) exhaust(ctx context.Context, dependent *tidev1.Task, fault *stageTaskDispatchFault) {
	GinkgoHelper()
	saved := ""
	for attempt := range int32(3) {
		job := a.started(ctx, attempt+1)
		if attempt > 0 {
			a.expectContinues(job, saved, int(attempt))
		}
		saved = a.save(ctx, "out.txt", fmt.Sprintf("part %d\n", attempt))
		a.outOfTime(job)
	}
	stopped := func() *metav1.Condition { return meta.FindStatusCondition(a.work.Status.Conditions, "StageReady") }
	a.until("stop", func() bool { return stopped() != nil && stopped().Reason == stageadmission.TaskExecutorFailedReason })
	Expect(stopped().Message).To(And(ContainSubstring("wall-clock-exhausted: used 7140 of its 7200 seconds, and no further attempt started, because it was the last of 3. "),
		ContainSubstring("Its unfinished work is kept as commit "+saved+", which changes 1 files and which no check has seen. "), ContainSubstring("tide rescope stage/")))
	for range 3 {
		Expect(a.reconcile(a.work)).To(Succeed())
	}
	Expect(fault.creates).To(Equal(3), "a fourth attempt started")
	Expect(stageadmission.CurrentTaskCheck(a.work)).To(BeNil())
	Expect(a.reconcile(dependent)).To(Succeed())
	Expect(dependent.Status.StageExecution).To(BeNil())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(a.project), a.project)).To(Succeed())
	Expect(a.work.Status.LoopStatus.CostCents).To(Equal(int64(3*41)), "every attempt is charged once")
	attempts := a.attempts(ctx, a.work.Spec.StageRef.ChildKey)
	Expect(attempts).To(HaveLen(3))
	Expect(attempts[0].Next).To(Equal("attempt 2 followed"))
	Expect(attempts[2].Next).To(Equal("nothing, because it was the last of 3"))
	Expect(attempts[2].StartCommit).To(Equal(attempts[1].Checkpoint.Commit))
	Expect(attempts[2].Checkpoint).To(HaveValue(Equal(taskattempts.Checkpoint{Commit: saved, Files: 1})))
	Expect(attempts[2].Execution.EndedBy).To(Equal(dispatch.RunWallClock))
	a.release(ctx, dependent)
}

// attempts is what tide attempts shows of the Task that name selects.
func (a *taskAttempts) attempts(ctx context.Context, name string) []taskattempts.Attempt {
	GinkgoHelper()
	var tasks tidev1.TaskList
	Expect(k8sClient.List(ctx, &tasks, client.InNamespace(a.work.Namespace))).To(Succeed())
	history, err := taskattempts.Read(ctx, a.repo, a.project, tasks.Items, name)
	Expect(err).NotTo(HaveOccurred())
	if len(history.Tasks) == 0 {
		return nil
	}
	Expect(history.Tasks).To(HaveLen(1))
	Expect(history.Tasks[0].Name).To(Equal(a.work.Name))
	return history.Tasks[0].Attempts
}

func (a *taskAttempts) release(ctx context.Context, tasks ...*tidev1.Task) {
	GinkgoHelper()
	for _, task := range append(tasks, a.work) {
		task.Finalizers = slices.DeleteFunc(task.Finalizers, func(value string) bool { return value == budget.StageTaskAccountingFinalizer })
		Expect(k8sClient.Update(ctx, task)).To(Succeed())
	}
}

func taskJobEnvelope(job *batchv1.Job) dispatch.EnvelopeIn {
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

func taskJobCheckout(job *batchv1.Job) []string {
	for _, c := range job.Spec.Template.Spec.InitContainers {
		if c.Name == "worktree-checkout" {
			return c.Args
		}
	}
	return nil
}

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
	repo, err := openStageRepository(parent.WorkspaceRoot, string(project.UID))
	Expect(err).NotTo(HaveOccurred())
	run := &taskAttempts{parent: parent, tr: tr, project: project, work: work, repo: repo, reconcile: reconcile}
	until, started := run.until, func(attempt int32) *batchv1.Job { GinkgoHelper(); return run.started(ctx, attempt) }
	switch project.Annotations["test.tideproject.k8s/task-repair"] {
	case taskDisputeScenario, taskChallengeScenario, taskChallengeStop, taskChallengeRepairable, taskChallengeFailed:
		run.repairDispute(ctx, dependent, fault)
		return
	case taskCheckpointScenario:
		run.recoverFromCheckpoints(ctx, dependent, fault)
		return
	case taskExhaustedScenario:
		run.exhaust(ctx, dependent, fault)
		return
	}

	// Attempt 1 leaves a file outside its declared paths.
	first := started(1)
	base := taskJobEnvelope(first)
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(project.Annotations["tideproject.k8s/bypass-budget"]).To(BeEmpty())
	Expect(base.Caps.CostCents).To(BeZero(), "the first attempt used the budget bypass")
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
	repaired := taskJobEnvelope(second)
	Expect(repaired.RepairFindings).To(HaveLen(1))
	Expect(repaired.RepairFindings[0].Summary).To(ContainSubstring("stray.txt"))
	Expect(repaired.Prompt).To(Equal(base.Prompt), "a repair keeps the approved instructions")
	Expect(repaired.DeclaredOutputPaths).To(Equal(base.DeclaredOutputPaths))
	Expect(taskJobCheckout(second)).To(ContainElement("--branch="+project.Status.Git.BaseSHA), "failed work leaves nothing to start from")
	finishStageExecutorFixture(ctx, parent, project, work, second)

	// Its check sends attempt 2 back, so attempt 3 starts from that commit.
	runCheck := func(attempt int32, verdict dispatch.Verdict) string {
		GinkgoHelper()
		return run.check(ctx, attempt, project.Status.Git.BaseSHA, verdict)
	}
	rejected := runCheck(1, dispatch.VerdictRepairable)
	third := started(3)
	Expect(meta.FindStatusCondition(work.Status.Conditions, "TaskRepair")).To(And(HaveField("Reason", "CheckAskedForChanges"), HaveField("Message", ContainSubstring("Attempt 3 of 3"))))
	Expect(taskJobCheckout(third)).To(ContainElement("--branch=" + rejected))
	Expect(taskJobEnvelope(third).RepairFindings).To(ConsistOf(HaveField("Summary", "Failed check (exit 1): test -f out.txt")))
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

	run.release(ctx, dependent)
}

func (a *taskAttempts) repairDispute(ctx context.Context, dependent *tidev1.Task, fault *stageTaskDispatchFault) {
	GinkgoHelper()
	w := a.work
	first := a.started(ctx, 1)
	original := taskJobEnvelope(first)
	finishStageExecutorFixture(ctx, a.parent, a.project, w, first)
	base := a.project.Status.Git.BaseSHA
	candidate := a.check(ctx, 1, base, dispatch.VerdictBlocked)
	a.until("blocked", func() bool { return verificationBlocked(w.Status.Conditions) && w.Status.StageCheckExecution.Settled })
	old := w.Status.StageCheckExecution.DeepCopy()
	ref := w.Spec.StageRef
	target := stageadmission.VerificationTarget{ProjectUID: string(a.project.UID), UID: string(w.UID), StageUID: ref.UID, Revision: ref.Revision, Digest: ref.PlanDigest, ExecutionID: old.ID}
	req := stageadmission.TaskDispute{Target: target, OutputSHA256: old.Output.SHA256, Paths: []string{"out.txt"}, Reason: "Missing the required second line."}
	request := func(d stageadmission.TaskDispute, dry bool) error {
		return stageadmission.RequestTaskRepair(ctx, k8sClient, client.ObjectKeyFromObject(w), d, dry)
	}
	Expect(request(req, false)).To(HaveOccurred(), "a request cannot release the hold")
	Expect(stageadmission.ResumeVerification(ctx, k8sClient, w, target)).To(Succeed())
	Expect(a.reconcile(w)).To(Succeed())
	Expect(w.Status.StageExecution.Attempt).To(Equal(int32(1)))
	for _, mutate := range []func(*stageadmission.TaskDispute){
		func(d *stageadmission.TaskDispute) { d.Target.UID = "replaced" },
		func(d *stageadmission.TaskDispute) { d.Target.ProjectUID = "replaced" },
		func(d *stageadmission.TaskDispute) { d.Target.StageUID = "replaced" },
		func(d *stageadmission.TaskDispute) { d.Target.Revision++ },
		func(d *stageadmission.TaskDispute) { d.Target.Digest = strings.Repeat("1", 64) },
		func(d *stageadmission.TaskDispute) { d.Target.ExecutionID = "later" },
		func(d *stageadmission.TaskDispute) { d.OutputSHA256 = strings.Repeat("2", 64) },
		func(d *stageadmission.TaskDispute) { d.Paths = []string{"outside.txt"} },
	} {
		stale := req
		mutate(&stale)
		Expect(request(stale, false)).To(HaveOccurred())
	}
	before := w.ResourceVersion
	Expect(request(req, true)).To(Succeed())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(w), w)).To(Succeed())
	Expect(w.ResourceVersion).To(Equal(before), "dry run changed the Task")
	Expect(a.reconcile(w)).To(Succeed())
	Expect(w.Status.StageExecution.Attempt).To(Equal(int32(1)))
	Expect(request(req, false)).To(Succeed())
	conflict := req
	conflict.Reason = "different instructions"
	Expect(request(conflict, false)).To(HaveOccurred())
	Expect(request(req, false)).To(Succeed())
	assertStageTaskWorkHeld(ctx, a.project, func() {
		Expect(a.reconcile(w)).To(Succeed())
		Expect(w.Status.StageExecution.Attempt).To(Equal(int32(1)))
	})
	Expect(a.reconcile(w)).To(Succeed())
	Expect(w.Status.StageExecution.Attempt).To(Equal(int32(2)))
	Expect(meta.FindStatusCondition(w.Status.Conditions, "TaskRepair").Reason).To(Equal("OperatorRequestedRepair"))
	Expect(request(req, false)).To(Succeed(), "lost reply")
	a.restart()
	second := a.started(ctx, 2)
	in := taskJobEnvelope(second)
	Expect(taskJobCheckout(second)).To(ContainElement("--branch=" + candidate))
	Expect(in.Prompt).To(Equal(original.Prompt))
	Expect(in.DeclaredOutputPaths).To(Equal(original.DeclaredOutputPaths))
	Expect(in.Verify).To(Equal(original.Verify))
	Expect(in.RepairFindings).To(HaveLen(1))
	Expect(in.RepairFindings[0].Cause.Observed).To(Equal("Missing the required second line."))
	Expect(in.RepairFindings[0].Cause.Evidence).To(ContainSubstring(old.Output.SHA256))
	Expect(in.RepairFindings[0].Summary).NotTo(ContainSubstring("untrusted suggestion"))
	Expect(stageadmission.CurrentTaskCheck(w)).To(BeNil())
	Expect(w.Status.StageCheckExecution).To(Equal(old))
	Expect(a.reconcile(dependent)).To(Succeed())
	Expect(dependent.Status.StageExecution).To(BeNil())
	finishStageExecutorFixture(ctx, a.parent, a.project, w, second)
	if a.project.Annotations["test.tideproject.k8s/task-repair"] != taskDisputeScenario {
		a.challenge(ctx, dependent)
		return
	}
	a.check(ctx, 2, base, dispatch.VerdictApproved)
	Expect(w.Status.StageCheckExecution.ID).NotTo(Equal(old.ID))
	a.until("acceptance", func() bool { return stageadmission.TaskAcceptancePublished(w) })
	_, record, err := stageadmission.VerifyAcceptedTask(ctx, k8sClient, a.repo, w)
	Expect(err).NotTo(HaveOccurred())
	Expect(record.Execution.Attempt).To(Equal(int32(2)))
	Expect(w.Status.LoopStatus.CostCents).To(Equal(int64(2 * (41 + 13))))
	Expect(fault.creates).To(Equal(4))
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(a.project), a.project)).To(Succeed())
	Expect(a.project.Status.Budget.CostSpentCents).To(Equal(int64(37 + 2*(41+13))))
	Expect(a.tr.Deps.Reservations.TotalReservedForProject(a.project)).To(BeZero())
	Expect(request(req, false)).To(Succeed(), "replay must not schedule another attempt")
	Expect(a.reconcile(w)).To(Succeed())
	Expect(w.Status.StageExecution.Attempt).To(Equal(int32(2)))
	a.release(ctx, dependent)
}

func (a *taskAttempts) challenge(ctx context.Context, dependent *tidev1.Task) {
	GinkgoHelper()
	w := a.work
	a.until("second candidate check", func() bool {
		e := stageadmission.CurrentTaskCheck(w)
		return e != nil && e.State == stageExecutionRunning
	})
	check := w.Status.StageCheckExecution
	Expect(check.Attempt).To(Equal(int32(2)))
	input, err := stageadmission.ReadTaskCheckExecutionInput(ctx, a.repo, w)
	Expect(err).NotTo(HaveOccurred())
	env, err := input.Envelope(check)
	Expect(err).NotTo(HaveOccurred())
	point := fixtureStageTaskCheckMerge(a.parent.WorkspaceRoot, w, *env.StageTaskCheck)
	fixtureStageTaskCheckTerminalOutput(a.parent.WorkspaceRoot, w, a.job(ctx, check.JobName), *env.StageTaskCheck, point.String(), dispatch.VerdictBlocked)
	a.until("second blocked verdict", func() bool { return verificationBlocked(w.Status.Conditions) && w.Status.StageCheckExecution.Settled })
	old := w.Status.StageCheckExecution.DeepCopy()
	ref := w.Spec.StageRef
	target := stageadmission.VerificationTarget{ProjectUID: string(a.project.UID), UID: string(w.UID), StageUID: ref.UID, Revision: ref.Revision, Digest: ref.PlanDigest, ExecutionID: old.ID}
	loc := stageadmission.SourceRange{Path: "out.txt", Start: 1, End: 1}
	req := stageadmission.TaskChallenge{Target: target, OutputSHA256: old.Output.SHA256, Checkpoint: point.String(), Commands: []int{1}, Locations: []stageadmission.SourceRange{loc}}
	q := stageadmission.TaskInspection{Namespace: w.Namespace, Task: w.Name, Target: target, OutputSHA256: old.Output.SHA256, Tree: "checked", Source: &loc}
	ev, err := stageadmission.InspectTask(ctx, k8sClient, a.repo, q)
	Expect(err).NotTo(HaveOccurred())
	Expect(ev.Source.Text).To(Equal("fixture produced Task output\n"))
	q.Source, q.Challenge = nil, &req
	ev, err = stageadmission.InspectTask(ctx, k8sClient, a.repo, q)
	Expect(err).NotTo(HaveOccurred())
	Expect(ev.Proof).To(HaveLen(2))
	for _, mutate := range []func(*stageadmission.TaskInspection){
		func(s *stageadmission.TaskInspection) { s.Target.ProjectUID = "other" },
		func(s *stageadmission.TaskInspection) { s.OutputSHA256 = strings.Repeat("1", 64) },
		func(s *stageadmission.TaskInspection) { s.Target.ExecutionID = "other" },
		func(s *stageadmission.TaskInspection) { s.Challenge.Checkpoint = input.CandidateCommit },
		func(s *stageadmission.TaskInspection) { s.Challenge.Commands = []int{18} },
	} {
		stale, copyRequest := q, req
		stale.Challenge = &copyRequest
		mutate(&stale)
		_, err := stageadmission.InspectTask(ctx, k8sClient, a.repo, stale)
		Expect(err).To(HaveOccurred())
	}

	request := func(d stageadmission.TaskChallenge, dry bool) error {
		return stageadmission.RequestTaskChallenge(ctx, k8sClient, client.ObjectKeyFromObject(w), d, dry)
	}
	before := w.ResourceVersion
	Expect(request(req, true)).To(Succeed())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(w), w)).To(Succeed())
	Expect(w.ResourceVersion).To(Equal(before))
	Expect(request(req, false)).To(Succeed())
	Expect(request(req, false)).To(Succeed())
	conflict := req
	conflict.Locations = nil
	Expect(request(conflict, false)).To(HaveOccurred())
	Expect(a.reconcile(w)).To(Succeed())
	Expect(w.Status.StageCheckExecution).To(Equal(old))
	Expect(verificationBlocked(w.Status.Conditions)).To(BeTrue())
	Expect(stageadmission.ResumeVerification(ctx, k8sClient, w, target)).To(Succeed())
	a.restart()
	a.until("same checkpoint independent review", func() bool {
		return w.Status.StageCheckExecution.Attempt == 3 && w.Status.StageCheckExecution.State == stageExecutionRunning
	})
	review := w.Status.StageCheckExecution
	job := a.job(ctx, review.JobName)
	next, err := stageadmission.ReadTaskCheckExecutionInput(ctx, a.repo, w)
	Expect(err).NotTo(HaveOccurred())
	Expect(next.Review.Challenge).To(Equal(&req))
	Expect(next.Review.Proof).To(Equal(ev.Proof))
	Expect(next.CandidateCommit).To(Equal(input.CandidateCommit))
	Expect(next.Image).To(Equal(input.Image))
	Expect(next.Provider).To(Equal(input.Provider))
	actual, err := next.Envelope(review)
	Expect(err).NotTo(HaveOccurred())
	Expect(actual.Verify).To(Equal(env.Verify))
	Expect(actual.Prompt).To(ContainSubstring("source \"out.txt\" lines 1-1"))
	Expect(actual.Prompt).NotTo(ContainSubstring("untrusted suggestion"))
	Expect(taskJobCheckout(job)).To(ContainElement("--review-source=" + old.ID))
	Expect(request(req, false)).To(HaveOccurred())
	Expect(a.reconcile(dependent)).To(Succeed())
	Expect(dependent.Status.StageExecution).To(BeNil())
	refName := plumbing.ReferenceName("refs/tide/task-checkpoints/" + old.ID)
	Expect(a.repo.Storer.SetReference(plumbing.NewHashReference(refName, plumbing.NewHash(input.CandidateCommit)))).To(Succeed())
	_, err = stageadmission.ReadTaskCheckExecutionInput(ctx, a.repo, w)
	Expect(err).To(HaveOccurred())
	Expect(a.repo.Storer.SetReference(plumbing.NewHashReference(refName, point))).To(Succeed())
	Expect(a.repo.Storer.SetReference(plumbing.NewHashReference(plumbing.ReferenceName("refs/tide/task-checkpoints/"+review.ID), point))).To(Succeed())
	verdict := dispatch.VerdictApproved
	scenario := a.project.Annotations["test.tideproject.k8s/task-repair"]
	switch scenario {
	case taskChallengeStop, taskChallengeFailed:
		verdict = dispatch.VerdictBlocked
	case taskChallengeRepairable:
		verdict = dispatch.VerdictRepairable
	}
	if scenario == taskChallengeFailed {
		fixtureTaskCheckFailureAt(w, job, *actual.StageTaskCheck, point, a.parent.WorkspaceRoot, false)
	} else {
		fixtureStageTaskCheckTerminalOutput(a.parent.WorkspaceRoot, w, job, *actual.StageTaskCheck, point.String(), verdict)
	}
	a.restart()
	if verdict == dispatch.VerdictApproved {
		a.until("independent approval", func() bool { return stageadmission.TaskAcceptancePublished(w) })
		_, record, err := stageadmission.VerifyAcceptedTask(ctx, k8sClient, a.repo, w)
		Expect(err).NotTo(HaveOccurred())
		Expect(record.Execution.Attempt).To(Equal(int32(2)))
		Expect(w.Status.LoopStatus.CostCents).To(Equal(int64(2*41 + 3*13)))
		a.release(ctx, dependent)
		return
	}
	a.until("second negative verdict", func() bool {
		if scenario == taskChallengeFailed {
			condition := meta.FindStatusCondition(w.Status.Conditions, "StageCheckReady")
			return condition != nil && condition.Reason == stageadmission.TaskCheckFailedReason && w.Status.StageCheckExecution.Settled
		}
		return (verdict == dispatch.VerdictRepairable || verificationBlocked(w.Status.Conditions)) && w.Status.StageCheckExecution.Settled
	})
	Expect(request(req, false)).To(HaveOccurred())
	for range 2 {
		Expect(a.reconcile(w)).To(Succeed())
	}
	Expect(w.Status.StageCheckExecution.ID).To(Equal(review.ID))
	Expect(stageadmission.TaskAcceptancePublished(w)).To(BeFalse())
	Expect(w.Status.StageExecution.Attempt).To(Equal(int32(2)))
	Expect(a.reconcile(dependent)).To(Succeed())
	Expect(dependent.Status.StageExecution).To(BeNil())
}
