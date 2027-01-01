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
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Real API/Lease/retention/settlement/acceptance compose here. Both verifier
// outputs and the sibling Git integration are synthetic; no worker runs.
func assertStageTaskIntegrationRecheckAPI(ctx context.Context, r *TaskReconciler, task *tidev1.Task, project *tidev1.Project) {
	repo, err := openStageRepository(r.StageWorkspaceRoot, string(project.UID))
	Expect(err).NotTo(HaveOccurred())
	original, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, task)
	Expect(err).NotTo(HaveOccurred())
	executor, first := task.Status.StageExecution.DeepCopy(), task.Status.StageCheckExecution.DeepCopy()
	owner := tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}
	firstRef, firstArchive, err := stageadmission.ReadTaskCheckSettlement(ctx, repo, task.Namespace, *task.Spec.ProjectRef, owner, first.ID)
	Expect(err).NotTo(HaveOccurred())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	spent := project.Status.Budget.CostSpentCents
	transport := project.Annotations["test.tideproject.k8s/transport"]
	iteration := task.Status.LoopStatus.Iteration
	charge := int64(13)
	if transport == "Task infrastructure exhaustion" {
		charge = 250
		Expect(project.Status.Budget.UnknownCostDispatches).To(Equal(int64(1)))
	}
	if transport != "" {
		Expect(first.State).To(Equal(stageExecutionFailed))
		Expect(first.Attempt).To(Equal(int32(1)))
		Expect(first.Settled).To(BeTrue())
		Expect(first.SettledCostCents).To(HaveValue(Equal(charge)))
	}
	meta.RemoveStatusCondition(&project.Status.Conditions, tidev1.ConditionBillingHalt)
	Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
	head := plumbing.NewHash(original.BaseCommit)
	if transport == "" {
		head = stageTaskCheckBranchFixture(repo, original.BaseCommit, true)
	}
	branch := plumbing.NewBranchReferenceName(project.Status.Git.BranchName)
	Expect(repo.Storer.SetReference(plumbing.NewHashReference(branch, head))).To(Succeed())
	r.StageTaskDispatchEnabled = true
	reconcile := func() error {
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)})
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
		return err
	}
	if transport != "" {
		name := plumbing.ReferenceName("refs/tide/task-checkpoints/" + first.ID)
		checkpoint, err := repo.Reference(name, false)
		Expect(err).NotTo(HaveOccurred())
		Expect(repo.Storer.SetReference(plumbing.NewHashReference(name, head))).To(Succeed())
		Expect(reconcile()).To(MatchError(ContainSubstring("checkpoint changed")))
		Expect(task.Status.StageCheckExecution).To(Equal(first))
		Expect(repo.Storer.SetReference(checkpoint)).To(Succeed())
	}
	// The predecessor's paid amount is part of new-check coverage. Equality
	// is allowed by the Stage verification envelope; exceeding it is held.
	// The original window is durably exhausted: parked, named, never retried as a failure.
	expectRecheckParked := func() {
		Expect(reconcile()).To(Succeed())
		Expect(meta.FindStatusCondition(task.Status.Conditions, stageWaitingCondition).Reason).To(Equal("TaskIntegrationRecheckExhausted"))
		Expect(meta.FindStatusCondition(task.Status.Conditions, "StageCheckReady").Reason).To(Equal("TaskIntegrationRecheckExhausted"))
	}
	estimate := r.Deps.ReserveEstimateCents
	r.Deps.ReserveEstimateCents = 1000
	expectRecheckParked()
	Expect(task.Status.StageCheckExecution).To(Equal(first))
	r.Deps.ReserveEstimateCents = estimate
	window, err := readStageTaskCheckWindow(ctx, repo, task)
	Expect(err).NotTo(HaveOccurred())
	Expect(window.started).To(Equal(first.RequestedAt.Time))
	Expect(window.settled).To(Equal(charge))
	Expect(window.checkAdmission(time.Now(), original.Caps, 1000-charge, true)).To(Succeed())
	Expect(errors.Is(window.checkAdmission(time.Now(), original.Caps, 1001-charge, true), errStageTaskCheckWindowExhausted)).To(BeTrue())
	r.StageTaskCheckNow = func() time.Time { return window.deadline }
	expectRecheckParked()
	Expect(task.Status.StageCheckExecution).To(Equal(first))
	r.StageTaskCheckNow = nil
	if transport != "" {
		fault := &stageTaskDispatchFault{Client: k8sClient, lane: "verifier", boundary: "intent", failure: errors.New("lost retry intent response")}
		r.Client = fault
		// Retry preparation holds the Project Lease while it repeats its guard
		// before every write. Each guard pass is one fenced native observation,
		// however many retained artifacts it reads; one observation per read
		// multiplied the session's Git catalog walks by the artifacts read.
		var mu sync.Mutex
		observations := 0
		measured := stageadmission.WithAdmissionTiming(ctx, func(e stageadmission.AdmissionTiming) {
			if e.Operation == "native-revalidation" {
				mu.Lock()
				defer mu.Unlock()
				observations++
			}
		})
		_, err := r.Reconcile(measured, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)})
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
		Expect(errors.Is(err, fault.failure)).To(BeTrue())
		Expect(observations).To(BeNumerically("<=", 24), "native observations in one retry preparation")
		Expect(fault.boundary).To(BeEmpty())
		r.Client = k8sClient
		r.Deps.Reservations = budget.NewReservationStore()
		Expect(task.Status.StageCheckExecution.ID).NotTo(Equal(first.ID))
	} else {
		Expect(reconcile()).To(Succeed(), "sibling integration requires a bounded fresh check intent")
	}
	Expect(task.Status.StageCheckExecution.Attempt).To(Equal(int32(2)))
	Expect(task.Status.StageCheckExecution.Reservation).To(BeNil())
	Expect(task.Status.StageCheckExecution.JobUID).To(BeEmpty())
	Expect(reflect.DeepEqual(task.Status.StageExecution, executor)).To(BeTrue())
	_, _, err = stageadmission.ReadTaskAcceptance(ctx, repo, task.Namespace, *task.Spec.ProjectRef, owner, executor.ID)
	Expect(errors.Is(err, stageadmission.ErrTaskAcceptanceMissing)).To(BeTrue())
	check, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, task)
	Expect(err).NotTo(HaveOccurred())
	Expect(check.BaseCommit).To(Equal(head.String()))
	Expect(check.CandidateCommit).To(Equal(original.CandidateCommit))
	Expect(check.Executor).To(Equal(original.Executor))
	Expect(check.Subject).To(Equal(original.Subject))
	replacementWindow, err := readStageTaskCheckWindow(ctx, repo, task)
	Expect(err).NotTo(HaveOccurred())
	Expect(replacementWindow.started).To(Equal(window.started))
	Expect(replacementWindow.deadline).To(Equal(window.deadline))
	Expect(replacementWindow.settled).To(Equal(window.settled))
	Expect(replacementWindow.attempts).To(Equal(int32(2)))
	Expect(check.Caps.WallClockSeconds).To(BeNumerically("<", original.Caps.WallClockSeconds))
	// Missing historical coverage holds the new attempt before reservation.
	var retained *plumbing.Reference
	refs, err := repo.References()
	Expect(err).NotTo(HaveOccurred())
	Expect(refs.ForEach(func(ref *plumbing.Reference) error {
		if strings.HasPrefix(ref.Name().String(), "refs/tide/task-check-settlements/") && ref.Hash().String() == firstRef.Commit {
			retained = ref
		}
		return nil
	})).To(Succeed())
	Expect(retained).NotTo(BeNil())
	DeferCleanup(func() { Expect(repo.Storer.SetReference(retained)).To(Succeed()) })
	Expect(repo.Storer.RemoveReference(retained.Name())).To(Succeed())
	Expect(reconcile()).NotTo(Succeed())
	Expect(task.Status.StageCheckExecution.Reservation).To(BeNil())
	Expect(repo.Storer.SetReference(retained)).To(Succeed())
	// Rewinding the Project branch cannot authorize checks on unrelated work.
	rewritten := plumbing.NewHash(original.BaseCommit)
	if transport != "" {
		rewritten = stageTaskCheckBranchFixture(repo, original.BaseCommit, false)
	}
	Expect(repo.Storer.SetReference(plumbing.NewHashReference(branch, rewritten))).To(Succeed())
	Expect(reconcile()).NotTo(Succeed())
	Expect(task.Status.StageCheckExecution.Reservation).To(BeNil())
	Expect(repo.Storer.SetReference(plumbing.NewHashReference(branch, head))).To(Succeed())
	if project.Annotations["test.tideproject.k8s/recheck-expiry"] == "true" {
		assertStageTaskUnstartedRecheckExpiryAPI(ctx, r, task, project, window.deadline, spent, reconcile)
		retainStageTaskRecheckAPIEvidence("unstarted-expiry", task, project, executor, first, firstRef, window)
		return
	}
	if project.Annotations["test.tideproject.k8s/recheck-expiry"] == "suspended" {
		assertStageTaskSuspendedRecheckExpiryAPI(ctx, r, task, project, window.deadline, spent, reconcile)
		retainStageTaskRecheckAPIEvidence("suspended-expiry", task, project, executor, first, firstRef, window)
		return
	}
	Expect(reconcile()).To(Succeed())
	job := &batchv1.Job{}
	Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: task.Status.StageCheckExecution.JobName}, job)).To(Succeed())
	Expect(*job.Spec.Suspend).To(BeFalse())
	Expect(*job.Spec.ActiveDeadlineSeconds).To(Equal(int64(check.Caps.WallClockSeconds + 60)))
	Expect(string(job.UID)).NotTo(Equal(first.JobUID))
	DeferCleanup(func() { Expect(client.IgnoreNotFound(k8sClient.Delete(context.Background(), job))).To(Succeed()) })
	in, err := check.Envelope(task.Status.StageCheckExecution)
	Expect(err).NotTo(HaveOccurred())
	if transport == "Task infrastructure exhaustion" {
		fixtureStageTaskCheckTransportFailure(r.StageWorkspaceRoot, task, job, *in.StageTaskCheck, true)
		for range 2 {
			Expect(reconcile()).To(Succeed())
		}
		last := task.Status.StageCheckExecution.DeepCopy()
		Expect(last.Settled).To(BeTrue())
		Expect(last.State).To(Equal(stageExecutionFailed))
		for range 2 {
			Expect(reconcile()).To(Succeed())
			Expect(task.Status.StageCheckExecution).To(Equal(last))
			Expect(meta.FindStatusCondition(task.Status.Conditions, "StageReady").Reason).To(Equal("TaskInfrastructureExhausted"))
		}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		Expect(project.Status.Budget.CostSpentCents).To(Equal(spent + 250))
		Expect(last.SettledCostCents).To(HaveValue(Equal(int64(250))))
		Expect(project.Status.Budget.UnknownCostDispatches).To(Equal(int64(2)))
		Expect(task.Status.LoopStatus.Iteration).To(Equal(iteration))
		Expect(project.Status.Budget.PendingUsage).To(BeNil())
		Expect(r.Deps.Reservations.TotalReservedForProject(project)).To(BeZero())
		Expect(task.Status.StageExecution).To(Equal(executor))
		Expect(readStageTaskCheckSettlement(ctx, repo, task)).To(Succeed())
		_, _, err = stageadmission.ReadTaskAcceptance(ctx, repo, task.Namespace, *task.Spec.ProjectRef, owner, executor.ID)
		Expect(errors.Is(err, stageadmission.ErrTaskAcceptanceMissing)).To(BeTrue())
		assertStageTaskRetryHolds(ctx, task, project, reconcile)
		retainStageTaskRecheckAPIEvidence("infrastructure-exhausted", task, project, executor, first, firstRef, window)
		return
	}
	mergedHash := fixtureStageTaskCheckMerge(r.StageWorkspaceRoot, task, *in.StageTaskCheck)
	fixtureStageTaskCheckTerminalOutput(r.StageWorkspaceRoot, task, job, *in.StageTaskCheck, mergedHash.String(), dispatch.VerdictApproved)
	for range 4 {
		Expect(reconcile()).To(Succeed())
	}
	_, accepted, err := stageadmission.VerifyAcceptedTask(ctx, k8sClient, repo, task)
	Expect(err).NotTo(HaveOccurred())
	Expect(accepted.Integration.IntegratedCommit).To(Equal(mergedHash.String()))
	Expect(accepted.Verification.ID).To(Equal(task.Status.StageCheckExecution.ID))
	Expect(meta.IsStatusConditionTrue(task.Status.Conditions, "StageReady")).To(BeTrue())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(project.Status.Budget.CostSpentCents).To(Equal(spent + 13))
	Expect(project.Status.Budget.PendingUsage).To(BeNil())
	Expect(r.Deps.Reservations.TotalReservedForProject(project)).To(BeZero())
	againRef, againArchive, err := stageadmission.ReadTaskCheckSettlement(ctx, repo, task.Namespace, *task.Spec.ProjectRef, owner, first.ID)
	Expect(err).NotTo(HaveOccurred())
	Expect(againRef).To(Equal(firstRef))
	Expect(againArchive).To(Equal(firstArchive))
	Expect(reflect.DeepEqual(task.Status.StageExecution, executor)).To(BeTrue())
	Expect(task.Status.StageCheckExecution.RequestedAt.After(first.RequestedAt.Time)).To(BeTrue())
	Expect(task.Status.StageCheckExecution.FinishedAt.Time.After(window.deadline)).To(BeFalse())
	// Acceptance observation does not require another paid recheck when its
	// valid completed evidence is recovered after the shared window expires.
	r.StageTaskCheckNow = func() time.Time { return window.deadline.Add(time.Minute) }
	Expect(reconcile()).To(Succeed())
	Expect(task.Status.StageCheckExecution.Attempt).To(Equal(int32(2)))
	Expect(meta.IsStatusConditionTrue(task.Status.Conditions, "StageReady")).To(BeTrue())
	scenario := "accepted-recheck"
	if transport != "" {
		Expect(task.Status.LoopStatus.Iteration).To(Equal(iteration))
		assertStageTaskRetryHolds(ctx, task, project, reconcile)
		scenario = "infrastructure-recovered"
	}
	retainStageTaskRecheckAPIEvidence(scenario, task, project, executor, first, firstRef, window)
}

// Project billing holds govern new work independently of an already terminal
// check. Re-observation must neither retain a released hold nor rerun the check.
func assertStageTaskRetryHolds(ctx context.Context, task *tidev1.Task, project *tidev1.Project, reconcile func() error) {
	Expect(meta.IsStatusConditionTrue(task.Status.Conditions, "ExecutionHoldsClear")).To(BeTrue())
	check := task.Status.StageCheckExecution.DeepCopy()
	ready := *meta.FindStatusCondition(task.Status.Conditions, "StageReady")
	spent := project.Status.Budget.CostSpentCents
	for _, held := range []bool{true, false} {
		if held {
			meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{Type: tidev1.ConditionBillingHalt, Status: metav1.ConditionTrue, Reason: "Fixture", Message: "hold new work"})
		} else {
			meta.RemoveStatusCondition(&project.Status.Conditions, tidev1.ConditionBillingHalt)
		}
		Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
		Expect(reconcile()).To(Succeed())
		Expect(meta.IsStatusConditionTrue(task.Status.Conditions, "ExecutionHoldsClear")).To(Equal(!held))
		Expect(*meta.FindStatusCondition(task.Status.Conditions, "StageReady")).To(Equal(ready))
		Expect(task.Status.StageCheckExecution).To(Equal(check))
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		Expect(project.Status.Budget.CostSpentCents).To(Equal(spent))
	}
	version := task.ResourceVersion
	Expect(reconcile()).To(Succeed())
	Expect(task.ResourceVersion).To(Equal(version))
}

func stageTaskRecheckScenario(scenario string) bool {
	return scenario == "Task infrastructure recovery" || scenario == "Task infrastructure exhaustion" || scenario == "Task integration recheck" || scenario == "Task recheck expiry" || scenario == "Task suspended recheck expiry"
}

func retainStageTaskRecheckAPIEvidence(scenario string, task *tidev1.Task, project *tidev1.Project, executor *tidev1.StageTaskExecution, first *tidev1.StageTaskCheckExecution, originalRef *tidev1.StageArtifactRef, window *stageTaskCheckWindow) {
	directory := os.Getenv("TIDE_STAGE_TASK_RECHECK_EVIDENCE")
	if directory == "" {
		return
	}
	raw, err := json.MarshalIndent(map[string]any{
		"qualification": "real envtest API, Project Lease, native Git receipts and controller composition; synthetic worker outputs, Git fixtures and terminal Job statuses; no running Pod or inference",
		"scenario":      scenario, "projectUID": project.UID, "taskUID": task.UID, "parent": task.Spec.StageRef,
		"qualityIteration": task.Status.LoopStatus.Iteration, "originalExecutor": executor, "originalCheck": first, "originalPaidArchive": originalRef,
		"originalStartedAt": window.started, "originalDeadline": window.deadline, "budgetCents": window.budget, "maximumTotalChecks": window.maximum,
		"currentCheck": task.Status.StageCheckExecution, "currentConditions": task.Status.Conditions, "projectBudget": project.Status.Budget,
	}, "", "  ")
	Expect(err).NotTo(HaveOccurred())
	Expect(os.WriteFile(filepath.Join(directory, scenario+".json"), append(raw, '\n'), 0600)).To(Succeed())
}

func assertStageTaskSuspendedRecheckExpiryAPI(ctx context.Context, r *TaskReconciler, task *tidev1.Task, project *tidev1.Project, deadline time.Time, spent int64, reconcile func() error) {
	fault := &stageTaskDispatchFault{Client: k8sClient, lane: "verifier", boundary: "create", failure: errors.New("lost suspended recheck Job create response")}
	r.Client = fault
	Expect(errors.Is(reconcile(), fault.failure)).To(BeTrue())
	Expect(task.Status.StageCheckExecution.DispatchStartedAt).NotTo(BeNil())
	Expect(task.Status.StageCheckExecution.JobUID).To(BeEmpty())
	job := &batchv1.Job{}
	key := client.ObjectKey{Namespace: task.Namespace, Name: task.Status.StageCheckExecution.JobName}
	Expect(k8sClient.Get(ctx, key, job)).To(Succeed())
	Expect(*job.Spec.Suspend).To(BeTrue())
	DeferCleanup(func() { Expect(client.IgnoreNotFound(k8sClient.Delete(context.Background(), job))).To(Succeed()) })
	r.StageTaskDispatchEnabled = false
	r.StageTaskCheckNow = func() time.Time { return deadline.Add(time.Second) }
	// The original deadline shortens suspended cleanup even though the
	// per-attempt activation clock has not expired in real elapsed time.
	Expect(stageTaskCheckActivationExpired(task.Status.StageCheckExecution, time.Now())).To(BeFalse())
	for range 4 {
		Expect(reconcile()).To(Succeed())
	}
	Expect(task.Status.StageCheckExecution.State).To(Equal(stageExecutionUnknown))
	Expect(task.Status.StageCheckExecution.Settled).To(BeTrue())
	charge := *task.Status.StageCheckExecution.SettledCostCents
	Expect(charge).To(Equal(task.Status.StageCheckExecution.Reservation.Cents))
	Expect(charge).To(BeNumerically(">", 0))
	Expect(task.Status.StageCheckExecution.Output).To(BeNil())
	Expect(apierrors.IsNotFound(k8sClient.Get(ctx, key, &batchv1.Job{}))).To(BeTrue())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(project.Status.Budget.CostSpentCents).To(Equal(spent + charge))
	Expect(project.Status.Budget.PendingUsage).To(BeNil())
	Expect(r.Deps.Reservations.TotalReservedForProject(project)).To(BeZero())
	Expect(meta.IsStatusConditionTrue(task.Status.Conditions, "StageReady")).To(BeFalse())
}

func assertStageTaskUnstartedRecheckExpiryAPI(ctx context.Context, r *TaskReconciler, task *tidev1.Task, project *tidev1.Project, deadline time.Time, spent int64, reconcile func() error) {
	fault := &stageTaskDispatchFault{Client: k8sClient, lane: "verifier", boundary: "reservation", failure: errors.New("lost unstarted recheck reservation response")}
	r.Client = fault
	Expect(errors.Is(reconcile(), fault.failure)).To(BeTrue())
	Expect(task.Status.StageCheckExecution.Reservation).NotTo(BeNil())
	Expect(task.Status.StageCheckExecution.DispatchStartedAt).To(BeNil())
	r.StageTaskDispatchEnabled = false
	r.StageTaskCheckNow = func() time.Time { return deadline.Add(time.Second) }
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{Type: tidev1.ConditionBillingHalt, Status: metav1.ConditionTrue, Reason: "Fixture", Message: "hold all new work"})
	Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
	// A conflicting Pod cannot be translated into free, never-started work.
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{GenerateName: "recheck-conflict-", Namespace: task.Namespace, Labels: map[string]string{"job-name": task.Status.StageCheckExecution.JobName}}, Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "fixture", Image: "example.invalid/fixture"}}, RestartPolicy: corev1.RestartPolicyNever}}
	Expect(k8sClient.Create(ctx, pod)).To(Succeed())
	Expect(reconcile()).NotTo(Succeed())
	Expect(task.Status.StageCheckExecution.Settled).To(BeFalse())
	Expect(task.Status.StageCheckExecution.FinishedAt).To(BeNil())
	Expect(k8sClient.Delete(ctx, pod)).To(Succeed())
	// Each real API accounting boundary loses its response after the write.
	for _, boundary := range []string{"project-pending", "check-settlement", "project-clear"} {
		fault.boundary = boundary
		Expect(errors.Is(reconcile(), fault.failure)).To(BeTrue(), boundary)
		Expect(fault.boundary).To(BeEmpty())
	}
	Expect(reconcile()).To(Succeed())
	Expect(task.Status.StageCheckExecution.State).To(Equal(stageExecutionFailed))
	Expect(task.Status.StageCheckExecution.Settled).To(BeTrue())
	Expect(*task.Status.StageCheckExecution.SettledCostCents).To(BeZero())
	Expect(task.Status.StageCheckExecution.Output).To(BeNil())
	Expect(task.Status.StageCheckExecution.JobUID).To(BeEmpty())
	Expect(meta.IsStatusConditionTrue(task.Status.Conditions, "StageReady")).To(BeFalse())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(project.Status.Budget.CostSpentCents).To(Equal(spent))
	Expect(project.Status.Budget.PendingUsage).To(BeNil())
	Expect(r.Deps.Reservations.TotalReservedForProject(project)).To(BeZero())
	repo, err := openStageRepository(r.StageWorkspaceRoot, string(project.UID))
	Expect(err).NotTo(HaveOccurred())
	Expect(readStageTaskCheckSettlement(ctx, repo, task)).To(Succeed())
	var jobs batchv1.JobList
	Expect(k8sClient.List(ctx, &jobs, client.InNamespace(task.Namespace), client.MatchingLabels{"tideproject.k8s/task-uid": string(task.UID)})).To(Succeed())
	for _, job := range jobs.Items {
		Expect(job.Name).NotTo(Equal(task.Status.StageCheckExecution.JobName))
	}
}

func fixtureStageTaskCheckMerge(root string, task *tidev1.Task, check dispatch.StageTaskCheckContext) plumbing.Hash {
	repo, err := openStageRepository(root, task.Spec.ProjectRef.UID)
	Expect(err).NotTo(HaveOccurred())
	head := plumbing.NewHash(check.BaseCommit)
	candidate, err := repo.CommitObject(plumbing.NewHash(check.CandidateCommit))
	Expect(err).NotTo(HaveOccurred())
	signature := object.Signature{Name: "Fixture", Email: "fixture@example.invalid", When: time.Now().UTC()}
	merged := &object.Commit{Author: signature, Committer: signature, TreeHash: candidate.TreeHash, ParentHashes: []plumbing.Hash{head, candidate.Hash}, Message: "fixture independently checked integration"}
	encoded := &plumbing.MemoryObject{}
	Expect(merged.Encode(encoded)).To(Succeed())
	mergedHash, err := repo.Storer.SetEncodedObject(encoded)
	Expect(err).NotTo(HaveOccurred())

	Expect(repo.Storer.SetReference(plumbing.NewHashReference(plumbing.ReferenceName("refs/tide/task-checkpoints/"+check.ID), mergedHash))).To(Succeed())
	return mergedHash
}

func fixtureStageTaskCheckTransportFailure(root string, task *tidev1.Task, job *batchv1.Job, check dispatch.StageTaskCheckContext, unknown bool) {
	checkpoint := fixtureStageTaskCheckMerge(root, task, check)
	fixtureTaskCheckFailureAt(task, job, check, checkpoint, root, unknown)
}

func fixtureTaskCheckFailureAt(task *tidev1.Task, job *batchv1.Job, check dispatch.StageTaskCheckContext, checkpoint plumbing.Hash, root string, unknown bool) {
	// A checker that stopped by itself is repeated like one that lost its provider.
	cause := dispatch.TaskCheckInferenceTransport
	if unknown {
		cause = dispatch.TaskCheckStopped
	}
	finished := metav1.NewTime(time.Now().UTC().Truncate(time.Second))
	writeStageTaskCheckFixture(root, task, dispatch.EnvelopeOut{
		APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(task.UID), LoopRunID: string(task.UID), AttemptID: check.ID,
		ExitCode: 1, TerminalReason: dispatch.TerminalReasonToolFailure, CompletedAt: finished.Time, Usage: dispatch.Usage{InputTokens: 16, OutputTokens: 4, EstimatedCostCents: 13, CostUnknown: unknown},
		StageTaskCheck: &dispatch.StageTaskCheckResult{StageTaskCheckContext: check, JobUID: string(job.UID), CheckedCommit: checkpoint.String(), InfrastructureFailure: cause},
	})
	failStageTaskJobFixture(job, task.Status.StageCheckExecution.DispatchStartedAt, finished)
}

func failStageTaskJobFixture(job *batchv1.Job, started *metav1.Time, finished metav1.Time) {
	job.Status.Failed = 1
	job.Status.StartTime = started.DeepCopy()
	job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobFailureTarget, Status: "True", LastTransitionTime: finished}, {Type: batchv1.JobFailed, Status: "True", LastTransitionTime: finished}}
	Expect(k8sClient.Status().Update(context.Background(), job)).To(Succeed())
}
