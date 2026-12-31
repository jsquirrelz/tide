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
	"slices"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var _ = Describe("Stage Task independent check deletion through the API", Label("envtest", "stage-task-check-cleanup"), func() {
	It("recovers exact output and interrupted accounting before releasing a deleting Task", func() {
		ctx := context.Background()
		captured := make([]map[string]any, 0, 3)
		for _, mode := range []string{"bound output", "unbound output", "started missing output"} {
			root, repo, project, task, checkInput := newStageTaskCheckCleanupAPIFixture()
			check := task.Status.StageCheckExecution
			var out dispatch.EnvelopeOut
			var err error
			var job *batchv1.Job
			if mode != "started missing output" {
				job = suspendedStageTaskCheckTestJob(task)
				job.Labels["tideproject.k8s/estimated-cost"] = "100"
				job.Spec.Suspend = new(false)
				Expect(k8sClient.Create(ctx, job)).To(Succeed())
				DeferCleanup(func() { Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, job))).To(Succeed()) })
				job.Status.Succeeded = 1
				job.Status.StartTime = task.Status.StageCheckExecution.DispatchStartedAt.DeepCopy()
				job.Status.CompletionTime = new(metav1.NewTime(time.Unix(1007, 0).UTC()))
				job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobSuccessCriteriaMet, Status: corev1.ConditionTrue}, {Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
				Expect(k8sClient.Status().Update(ctx, job)).To(Succeed())
				if mode == "bound output" {
					check.JobUID, check.State = string(job.UID), stageExecutionRunning
					Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
				}
				in, err := checkInput.Envelope(task.Status.StageCheckExecution)
				Expect(err).NotTo(HaveOccurred())
				out = dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(task.UID), LoopRunID: string(task.UID), AttemptID: check.ID, TerminalReason: dispatch.TerminalReasonCompleted, CompletedAt: time.Unix(1007, 0).UTC(), Usage: dispatch.Usage{InputTokens: 3, OutputTokens: 2, EstimatedCostCents: 13}, Git: &dispatch.GitOutput{HeadSHA: checkInput.BaseCommit}, Verdict: &dispatch.GateDecision{Verdict: dispatch.VerdictApproved}, StageTaskCheck: &dispatch.StageTaskCheckResult{StageTaskCheckContext: *in.StageTaskCheck, JobUID: string(job.UID), CheckedCommit: checkInput.BaseCommit, Commands: []dispatch.StageTaskCommandResult{{Command: "test -f fixture.txt"}}, Artifacts: []dispatch.StageTaskArtifactCheck{{Path: "fixture.txt", SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("cleanup input fixture")))}}}}
				bindFixtureInvocations(out.StageTaskCheck)
				raw, err := json.Marshal(out)
				Expect(err).NotTo(HaveOccurred())
				path := filepath.Join(root, task.Spec.ProjectRef.UID, "workspace", "envelopes", check.ID, "out.json")
				Expect(os.MkdirAll(filepath.Dir(path), 0750)).To(Succeed())
				Expect(os.WriteFile(path, raw, 0600)).To(Succeed())
			}
			lost := errors.New("lost committed independent deletion charge")
			fault := &stageTaskCleanupFaultClient{Client: k8sClient, lost: lost}
			store := budget.NewReservationStore()
			store.ReserveNonExecutorForProject(project, check.ID, 100)
			r := &TaskReconciler{Client: fault, StageWorkspaceRoot: root, Deps: TaskReconcilerDeps{CompletionReader: k8sClient, Reservations: store}}
			request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)}
			Expect(k8sClient.Delete(ctx, task)).To(Succeed())
			_, err = r.Reconcile(ctx, request)
			Expect(errors.Is(err, lost)).To(BeTrue(), "%s did not reach its write interruption: %v", mode, err)
			Expect(k8sClient.Get(ctx, request.NamespacedName, task)).To(Succeed())
			Expect(task.Finalizers).To(ContainElement(budget.StageTaskAccountingFinalizer))
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
			Expect(project.Status.Budget.PendingUsage).NotTo(BeNil())
			Expect(store.ReservedFor(check.ID)).To(Equal(int64(100)))
			var leases coordinationv1.LeaseList
			Expect(k8sClient.List(ctx, &leases, client.InNamespace(task.Namespace))).To(Succeed())
			var originalLease *coordinationv1.Lease
			for _, lease := range leases.Items {
				if owner := metav1.GetControllerOf(&lease); owner != nil && owner.UID == project.UID {
					Expect(originalLease).To(BeNil(), "one admission Lease per original Project")
					originalLease = lease.DeepCopy()
				}
			}
			Expect(originalLease).NotTo(BeNil())
			interrupted := map[string]any{"task": task.DeepCopy(), "project": project.DeepCopy(), "lease": originalLease}
			want := int64(13)
			if mode == "started missing output" {
				want = 100
			}
			r.StageWorkspaceRoot = root + "-unavailable"
			_, err = r.Reconcile(ctx, request)
			Expect(err).To(HaveOccurred(), "unavailable retained archive must hold deletion")
			Expect(k8sClient.Get(ctx, request.NamespacedName, task)).To(Succeed())
			Expect(task.Finalizers).To(ContainElement(budget.StageTaskAccountingFinalizer))
			Expect(store.ReservedFor(check.ID)).To(Equal(int64(100)))
			storageHeldTask := task.DeepCopy()
			removalLost := errors.New("interrupted accounting finalizer removal")
			removalFault := &stageTaskCheckDeletionFinalizerFault{Client: k8sClient, taskUID: string(task.UID), cause: removalLost}
			r.StageWorkspaceRoot, r.Client = root, removalFault
			_, err = r.Reconcile(ctx, request)
			Expect(errors.Is(err, removalLost)).To(BeTrue(), "%s did not reach finalizer interruption: %v", mode, err)
			Expect(removalFault.injected).To(BeTrue())
			Expect(k8sClient.Get(ctx, request.NamespacedName, task)).To(Succeed())
			Expect(task.Finalizers).To(ContainElement(budget.StageTaskAccountingFinalizer))
			Expect(task.Status.LoopStatus.CostCents).To(Equal(37 + want))
			Expect(task.Status.StageCheckExecution.SettledCostCents).To(Equal(new(want)))
			beforeFinalizerRemoval := task.DeepCopy()
			r.Client = k8sClient
			_, err = r.Reconcile(ctx, request)
			Expect(err).NotTo(HaveOccurred(), mode)
			Expect(apierrors.IsNotFound(k8sClient.Get(ctx, request.NamespacedName, &tidev1.Task{}))).To(BeTrue())
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
			Expect(project.Status.Budget.CostSpentCents).To(Equal(37 + want))
			Expect(project.Status.Budget.PendingUsage).To(BeNil())
			Expect(store.ReservedFor(check.ID)).To(BeZero())
			Expect(fault.charges).To(Equal(1))
			archiveRef, archive, err := stageadmission.ReadTaskCheckSettlement(ctx, repo, task.Namespace, *task.Spec.ProjectRef, tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}, check.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(archive.Execution.SettledCostCents).To(Equal(new(want)))
			if job != nil {
				Expect(archive.Execution.JobUID).To(Equal(string(job.UID)))
			}
			if path := os.Getenv("TIDE_CHECK_DELETION_CAPTURE"); path != "" {
				// This repository was created solely by the credential-free fixture.
				// Retain its actual objects before TempDir cleanup removes them.
				destination := filepath.Join(filepath.Dir(path), "repositories", string(project.UID))
				Expect(os.CopyFS(destination, os.DirFS(filepath.Join(root, task.Spec.ProjectRef.UID, "workspace", "repo.git")))).To(Succeed())
			}
			captured = append(captured, map[string]any{"mode": mode, "interrupted": interrupted, "storageHeldTask": storageHeldTask, "beforeFinalizerRemoval": beforeFinalizerRemoval, "project": project.DeepCopy(), "job": job, "settlementRef": archiveRef, "settlement": archive})
		}
		if path := os.Getenv("TIDE_CHECK_DELETION_CAPTURE"); path != "" {
			file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			Expect(err).NotTo(HaveOccurred())
			defer func() { Expect(file.Close()).To(Succeed()) }()
			Expect(json.NewEncoder(file).Encode(map[string]any{"qualification": "real Kubernetes API, Project Lease and deletion; native Git and runtime-file fixtures with synthetic executor charge and terminal check Jobs; no Pods, inference or Task acceptance", "cases": captured})).To(Succeed())
		}
	})

	It("recovers a lost late-Job deletion after replacing an archived Unknown check", func() {
		ctx := context.Background()
		root, repo, project, task, input := newStageTaskCheckCleanupAPIFixture()
		store := budget.NewReservationStore()
		r := &TaskReconciler{Client: k8sClient, StageWorkspaceRoot: root, Deps: TaskReconcilerDeps{CompletionReader: k8sClient, Reservations: store}}
		request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)}
		// Missing started work settles conservatively through normal reconciliation.
		// No inference worker runs and the synthetic executor remains charged 37c.
		_, err := r.Reconcile(ctx, request)
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, request.NamespacedName, task)).To(Succeed())
		Expect(task.Status.StageCheckExecution.State).To(Equal(stageExecutionUnknown))
		Expect(task.Status.StageCheckExecution.SettledCostCents).To(Equal(new(int64(100))))
		Expect(task.Status.LoopStatus.CostCents).To(Equal(int64(137)))
		original := task.DeepCopy()
		owner := tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}
		archiveRef, archive, err := stageadmission.ReadTaskCheckSettlement(ctx, repo, task.Namespace, *task.Spec.ProjectRef, owner, task.Status.StageCheckExecution.ID)
		Expect(err).NotTo(HaveOccurred())
		requested := metav1.NewTime(task.Status.StageCheckExecution.FinishedAt.Add(time.Second))
		task, err = (stageadmission.TaskCheckIntentWriter{Reader: k8sClient, Status: k8sClient.Status(), Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task, *stageadmission.TaskCheckInput) error { return nil }}).Ensure(ctx, task, input, 2, requested)
		Expect(err).NotTo(HaveOccurred())
		replacement := task.Status.StageCheckExecution.DeepCopy()
		job := suspendedStageTaskCheckTestJob(original)
		job.Labels["tideproject.k8s/estimated-cost"], job.Spec.Suspend = "100", new(false)
		Expect(k8sClient.Create(ctx, job)).To(Succeed())
		DeferCleanup(func() { Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, job))).To(Succeed()) })
		lost := errors.New("lost committed archived check deletion response")
		fault := &stageTaskArchivedCheckDeleteFault{Client: k8sClient, jobUID: string(job.UID), cause: lost}
		r.Client = fault
		_, err = r.Reconcile(ctx, request)
		Expect(errors.Is(err, lost)).To(BeTrue())
		Expect(fault.injected).To(BeTrue())
		Expect(apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKeyFromObject(job), &batchv1.Job{}))).To(BeTrue())
		r.Client = k8sClient
		_, err = r.Reconcile(ctx, request)
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, request.NamespacedName, task)).To(Succeed())
		Expect(task.Status.StageCheckExecution).To(Equal(replacement))
		Expect(task.Status.StageExecution).To(Equal(original.Status.StageExecution))
		Expect(task.Status.LoopStatus.CostCents).To(Equal(int64(137)))
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		Expect(project.Status.Budget.CostSpentCents).To(Equal(int64(137)))
		Expect(project.Status.Budget.PendingUsage).To(BeNil())
		Expect(k8sClient.Delete(ctx, task)).To(Succeed())
		_, err = r.Reconcile(ctx, request)
		Expect(err).NotTo(HaveOccurred())
		Expect(apierrors.IsNotFound(k8sClient.Get(ctx, request.NamespacedName, &tidev1.Task{}))).To(BeTrue())
		afterRef, after, err := stageadmission.ReadTaskCheckSettlement(ctx, repo, original.Namespace, *original.Spec.ProjectRef, owner, original.Status.StageCheckExecution.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(afterRef).To(Equal(archiveRef))
		Expect(after).To(Equal(archive))
		if path := os.Getenv("TIDE_CHECK_HISTORY_CAPTURE"); path != "" {
			file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			Expect(err).NotTo(HaveOccurred())
			defer func() { Expect(file.Close()).To(Succeed()) }()
			Expect(json.NewEncoder(file).Encode(map[string]any{"qualification": "real API, Project Lease, Unknown check accounting and interrupted late Job deletion; synthetic executor output/37c; no Pods, inference or Task acceptance", "original": original, "replacement": replacement, "lateJob": job, "project": project, "archiveRef": archiveRef, "archive": archive})).To(Succeed())
		}
	})
})

type stageTaskArchivedCheckDeleteFault struct {
	client.Client
	jobUID   string
	cause    error
	injected bool
}

func (c *stageTaskArchivedCheckDeleteFault) Delete(ctx context.Context, obj client.Object, opts ...client.DeleteOption) error {
	if err := c.Client.Delete(ctx, obj, opts...); err != nil {
		return err
	}
	if string(obj.GetUID()) == c.jobUID && !c.injected {
		c.injected = true
		return c.cause
	}
	return nil
}

type stageTaskCheckDeletionFinalizerFault struct {
	client.Client
	taskUID  string
	cause    error
	injected bool
}

func (c *stageTaskCheckDeletionFinalizerFault) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
	if task, ok := obj.(*tidev1.Task); ok && string(task.UID) == c.taskUID && !slices.Contains(task.Finalizers, budget.StageTaskAccountingFinalizer) && !c.injected {
		c.injected = true
		return c.cause
	}
	return c.Client.Patch(ctx, obj, patch, opts...)
}

// Real API identity and immutable input; executor output/37-cent charge are
// synthetic fixture evidence. The check starts Requested with an original clock.
func newStageTaskCheckCleanupAPIFixture() (string, *gogit.Repository, *tidev1.Project, *tidev1.Task, *stageadmission.TaskCheckInput) {
	ctx := context.Background()
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{GenerateName: "check-cleanup-", Namespace: "default", Finalizers: []string{budget.ProjectAccountingFinalizer}, Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}}, Spec: tidev1.ProjectSpec{SchemaRevision: "v1alpha3", TopologyMode: tidev1.TopologyModeStages, TargetRepo: "https://example.invalid/repo.git", OutcomePrompt: "Deliver an outcome"}}
	Expect(k8sClient.Create(ctx, project)).To(Succeed())
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{GenerateName: "check-cleanup-", Namespace: project.Namespace, Finalizers: []string{budget.StageTaskAccountingFinalizer}, Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}}, Spec: tidev1.TaskSpec{ProjectRef: &tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}, StageRef: &tidev1.TaskStageRef{Name: "removed-parent", UID: "parent-uid", Revision: 1, PlanDigest: strings.Repeat("a", 64), ChildKey: "work"}, PromptPath: "prompts/work.json", FilesTouched: []string{"fixture.txt"}, DeclaredOutputPaths: []string{"fixture.txt"}, Verification: tidev1.VerificationSpec{GateCommand: "test -f fixture.txt"}}}
	Expect(k8sClient.Create(ctx, task)).To(Succeed())
	DeferCleanup(func() {
		for _, obj := range []client.Object{task, project} {
			fresh := obj.DeepCopyObject().(client.Object)
			if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(obj), fresh); err == nil {
				fresh.SetFinalizers(nil)
				Expect(k8sClient.Update(ctx, fresh)).To(Succeed())
				Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, fresh))).To(Succeed())
			}
		}
	})
	root, repo, ref := stageTaskCleanupInput(GinkgoT(), task, 3)
	executor, err := stageadmission.NewTaskExecution(task, ref, 1, metav1.NewTime(time.Unix(1000, 0).UTC()))
	Expect(err).NotTo(HaveOccurred())
	task.Status.StageExecution = executor
	Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
	executor = task.Status.StageExecution
	executor.Reservation = &tidev1.StagePlannerReservation{Cents: 100, ReservedAt: metav1.NewTime(time.Unix(1001, 0).UTC())}
	Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
	executor = task.Status.StageExecution
	executor.DispatchStartedAt = new(metav1.NewTime(time.Unix(1002, 0).UTC()))
	Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
	executor = task.Status.StageExecution
	executor.JobUID, executor.State = "synthetic-executor-job", stageExecutionRunning
	Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
	input, err := stageadmission.ReadTaskExecutionInput(ctx, repo, task)
	Expect(err).NotTo(HaveOccurred())
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(task.UID), AttemptID: executor.ID, TerminalReason: dispatch.TerminalReasonCompleted, CompletedAt: time.Unix(1003, 0).UTC(), Git: &dispatch.GitOutput{HeadSHA: input.BaseCommit}, Usage: dispatch.Usage{EstimatedCostCents: 37}}
	output, err := (stageadmission.TaskOutputWriter{Repository: repo, Task: task, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(context.Context) error { return nil }}).Persist(ctx, out)
	Expect(err).NotTo(HaveOccurred())
	executor = task.Status.StageExecution
	executor.Output, executor.State, executor.FinishedAt = output, stageExecutionCompleted, new(metav1.NewTime(out.CompletedAt))
	Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
	executor = task.Status.StageExecution
	executor.Settled, executor.SettledCostCents = true, new(int64(37))
	task.Status.LoopStatus.CostCents = 37
	Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
	_, err = (stageadmission.TaskSettlementWriter{Reader: k8sClient, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task) error { return nil }}).Persist(ctx, task)
	Expect(err).NotTo(HaveOccurred())
	project.Status.Budget.CostSpentCents = 37
	Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
	checkInput, err := stageadmission.NewTaskCheckInput(ctx, repo, task, input.BaseCommit, input.Provider, input.Image, input.Caps)
	Expect(err).NotTo(HaveOccurred())
	task, err = (stageadmission.TaskCheckIntentWriter{Reader: k8sClient, Status: k8sClient.Status(), Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task, *stageadmission.TaskCheckInput) error { return nil }}).Ensure(ctx, task, checkInput, 1, metav1.NewTime(time.Unix(1004, 0).UTC()))
	Expect(err).NotTo(HaveOccurred())
	check := task.Status.StageCheckExecution
	check.Reservation = &tidev1.StagePlannerReservation{Cents: 100, ReservedAt: metav1.NewTime(time.Unix(1005, 0).UTC())}
	Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
	check = task.Status.StageCheckExecution
	check.DispatchStartedAt = new(metav1.NewTime(time.Unix(1006, 0).UTC()))
	Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
	return root, repo, project, task, checkInput
}
