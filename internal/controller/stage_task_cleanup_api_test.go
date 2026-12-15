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
	"errors"
	"strings"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type stageTaskCleanupFaultClient struct {
	client.Client
	lost          error
	charges       int
	releaseLost   error
	releases      int
	releaseBefore bool
}

func (c *stageTaskCleanupFaultClient) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
	if _, ok := obj.(*tidev1.Project); ok && c.releaseBefore && c.releaseLost != nil {
		return c.releaseLost
	}
	if err := c.Client.Patch(ctx, obj, patch, opts...); err != nil {
		return err
	}
	if _, ok := obj.(*tidev1.Project); ok {
		c.releases++
		if c.releaseLost != nil {
			err := c.releaseLost
			c.releaseLost = nil
			return err
		}
	}
	return nil
}

func (c *stageTaskCleanupFaultClient) Status() client.SubResourceWriter {
	return stageTaskCleanupFaultStatus{SubResourceWriter: c.Client.Status(), owner: c}
}

type stageTaskCleanupFaultStatus struct {
	client.SubResourceWriter
	owner *stageTaskCleanupFaultClient
}

func (w stageTaskCleanupFaultStatus) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
	if err := w.SubResourceWriter.Patch(ctx, obj, patch, opts...); err != nil {
		return err
	}
	if project, ok := obj.(*tidev1.Project); ok && project.Status.Budget.PendingUsage != nil {
		w.owner.charges++
		if w.owner.lost != nil {
			err := w.owner.lost
			w.owner.lost = nil
			return err
		}
	}
	return nil
}

var _ = Describe("Stage Task cleanup through the API", Label("envtest", "stage-task-cleanup"), func() {
	It("recovers an archived live Task's bypass release before another admission observation", func() {
		ctx := context.Background()
		project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{GenerateName: "task-bypass-", Namespace: "default", Finalizers: []string{budget.ProjectAccountingFinalizer}, Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}}, Spec: tidev1.ProjectSpec{SchemaRevision: "v1alpha3", TopologyMode: tidev1.TopologyModeStages, TargetRepo: "https://example.invalid/repo.git", OutcomePrompt: "Deliver an outcome"}}
		Expect(k8sClient.Create(ctx, project)).To(Succeed())
		task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{GenerateName: "task-bypass-", Namespace: project.Namespace, Finalizers: []string{budget.StageTaskAccountingFinalizer}, Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}}, Spec: tidev1.TaskSpec{ProjectRef: &tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}, StageRef: &tidev1.TaskStageRef{Name: "removed-parent", UID: "parent-uid", Revision: 1, PlanDigest: strings.Repeat("a", 64), ChildKey: "work"}, PromptPath: "prompts/work.json", FilesTouched: []string{"src/main.go"}, DeclaredOutputPaths: []string{"artifacts/result.txt"}}}
		Expect(k8sClient.Create(ctx, task)).To(Succeed())
		DeferCleanup(func() {
			for _, obj := range []client.Object{task, project} {
				fresh := obj.DeepCopyObject().(client.Object)
				Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(obj), fresh)).To(Succeed())
				fresh.SetFinalizers(nil)
				Expect(k8sClient.Update(ctx, fresh)).To(Succeed())
				Expect(k8sClient.Delete(ctx, fresh)).To(Succeed())
			}
		})
		root, repo, input := stageTaskCleanupInput(GinkgoT(), task)
		e, err := stageadmission.NewTaskExecution(task, input, 1, metav1.NewTime(time.Unix(1000, 0)))
		Expect(err).NotTo(HaveOccurred())
		task.Status.StageExecution = e
		Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
		e = task.Status.StageExecution
		e.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: metav1.NewTime(time.Unix(1001, 0))}
		Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
		e = task.Status.StageExecution
		e.DispatchStartedAt = &e.Reservation.ReservedAt
		Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
		e = task.Status.StageExecution
		finished := metav1.NewTime(time.Unix(1002, 0))
		e.State, e.FinishedAt = stageExecutionUnknown, &finished
		Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
		e = task.Status.StageExecution
		e.Settled, e.SettledCostCents = true, new(int64(250))
		task.Status.LoopStatus.CostCents = 250
		Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
		project.Status.Budget.CostSpentCents = 250
		Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
		claim := string(project.UID) + "/" + string(task.UID) + "/" + e.ID
		project.Annotations = map[string]string{budget.StageBypassClaimAnnotation: claim}
		Expect(k8sClient.Update(ctx, project)).To(Succeed())
		_, err = (stageadmission.TaskSettlementWriter{Reader: k8sClient, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task) error { return nil }}).Persist(ctx, task)
		Expect(err).NotTo(HaveOccurred())
		lost := errors.New("interrupted release before commit")
		fault := &stageTaskCleanupFaultClient{Client: k8sClient, releaseLost: lost, releaseBefore: true}
		store := budget.NewReservationStore()
		store.ReserveForProject(project, e.ID, 500)
		r := &TaskReconciler{Client: fault, StageWorkspaceRoot: root, Deps: TaskReconcilerDeps{CompletionReader: k8sClient, Reservations: store}}
		req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)}
		_, err = r.Reconcile(ctx, req)
		Expect(errors.Is(err, lost)).To(BeTrue(), "settled archived attempts must still recover their retained claim: %v", err)
		Expect(store.ReservedFor(e.ID)).To(Equal(int64(500)))
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		Expect(project.Annotations[budget.StageBypassClaimAnnotation]).To(Equal(claim))
		r.Client = k8sClient
		_, err = r.Reconcile(ctx, req)
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		Expect(project.Annotations[budget.StageBypassClaimAnnotation]).To(BeEmpty())
		Expect(project.Status.Budget.CostSpentCents).To(Equal(int64(250)))
		Expect(store.ReservedFor(e.ID)).To(BeZero())
	})

	DescribeTable("retains Project accounting through interrupted Task cleanup", func(mode string) {
		ctx := context.Background()
		project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{GenerateName: "task-cleanup-", Namespace: "default", Finalizers: []string{projectFinalizer}, Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}}, Spec: tidev1.ProjectSpec{SchemaRevision: "v1alpha3", TopologyMode: tidev1.TopologyModeStages, TargetRepo: "https://example.invalid/repo.git", OutcomePrompt: "Deliver an outcome"}}
		Expect(k8sClient.Create(ctx, project)).To(Succeed())
		task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{GenerateName: "task-cleanup-", Namespace: project.Namespace, Finalizers: []string{budget.StageTaskAccountingFinalizer}, Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}}, Spec: tidev1.TaskSpec{ProjectRef: &tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}, StageRef: &tidev1.TaskStageRef{Name: "removed-parent", UID: "parent-uid", Revision: 1, PlanDigest: strings.Repeat("a", 64), ChildKey: "work"}, PromptPath: "prompts/work.json", FilesTouched: []string{"src/main.go"}, DeclaredOutputPaths: []string{"artifacts/result.txt"}}}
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
		root, repo, input := stageTaskCleanupInput(GinkgoT(), task)
		record, err := stageadmission.NewTaskExecution(task, input, 1, metav1.NewTime(time.Unix(1000, 0)))
		Expect(err).NotTo(HaveOccurred())
		task.Status.StageExecution = record
		Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
		store := budget.NewReservationStore()
		lease, err := (stageadmission.AdmissionLeaseStore{Reader: k8sClient, Writer: k8sClient}).Acquire(ctx, project, "task-reservation-fixture")
		Expect(err).NotTo(HaveOccurred())
		Expect(lease.Run(ctx, func(ctx context.Context) error {
			admission := budget.StageTaskReservationAdmission{Reader: k8sClient, Client: k8sClient, Store: store, Check: func(ctx context.Context, _ *tidev1.Project, _ *tidev1.Task) error { return lease.Check(ctx) }}
			observed, err := admission.Reserve(ctx, task, 250)
			if err != nil {
				return err
			}
			*task = *observed

			originalVersion := task.ResourceVersion
			store.ReserveNonExecutorForProject(project, record.ID, 500)
			recovered, err := admission.Reserve(ctx, task, 250)
			if err != nil {
				return err
			}
			Expect(recovered.ResourceVersion).To(Equal(originalVersion))
			Expect(recovered.Status.StageExecution.Reservation.Cents).To(Equal(int64(250)))
			Expect(store.ReservedFor(record.ID)).To(Equal(int64(500)))
			Expect(store.TotalLeafExecutorReservedFor([]string{record.ID})).To(Equal(int64(500)))
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
			Expect(admission.CheckReservedHeadroom(ctx, task, project)).To(Succeed())
			originalCap := project.Spec.Budget.AbsoluteCapCents
			project.Spec.Budget.AbsoluteCapCents = 400
			Expect(k8sClient.Update(ctx, project)).To(Succeed())
			Expect(admission.CheckReservedHeadroom(ctx, task, project)).NotTo(Succeed())
			project.Spec.Budget.AbsoluteCapCents = originalCap
			Expect(k8sClient.Update(ctx, project)).To(Succeed())
			project.Annotations = map[string]string{"tideproject.k8s/bypass-budget": "true"}
			Expect(k8sClient.Update(ctx, project)).To(Succeed())
			_, err = admission.ClaimBypass(ctx, task)
			if err != nil {
				return err
			}
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
			return admission.CheckReservedHeadroom(ctx, task, project)
		})).To(Succeed())
		if mode != "unstarted" {
			stamp := task.Status.StageExecution.Reservation.ReservedAt
			task.Status.StageExecution.DispatchStartedAt = &stamp
			Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
		}
		var pod *corev1.Pod
		if mode == "active Pod" {
			job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: record.JobName, Namespace: task.Namespace, Labels: map[string]string{"tideproject.k8s/project-uid": string(project.UID), "tideproject.k8s/task-uid": string(task.UID), "tideproject.k8s/role": roleExecutor, "tideproject.k8s/attempt": "1", "tideproject.k8s/estimated-cost": "250"}, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(task, tidev1.GroupVersion.WithKind("Task"))}}, Spec: batchv1.JobSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{RestartPolicy: corev1.RestartPolicyNever, Containers: []corev1.Container{{Name: "executor", Image: "example.invalid/fixture"}}}}}}
			Expect(k8sClient.Create(ctx, job)).To(Succeed())
			DeferCleanup(func() { Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, job))).To(Succeed()) })
			task.Status.StageExecution.JobUID = string(job.UID)
			task.Status.StageExecution.State = stageExecutionRunning
			Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
			pod = &corev1.Pod{ObjectMeta: metav1.ObjectMeta{GenerateName: "task-cleanup-pod-", Namespace: task.Namespace, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(job, batchv1.SchemeGroupVersion.WithKind(stageAccountingJobKind))}}, Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "executor", Image: "example.invalid/fixture"}}, RestartPolicy: corev1.RestartPolicyNever}}
			Expect(k8sClient.Create(ctx, pod)).To(Succeed())
			DeferCleanup(func() {
				Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, pod, client.GracePeriodSeconds(0)))).To(Succeed())
			})
		}
		lost := errors.New("lost cleanup Project charge response")
		releaseLost := errors.New("lost committed Task bypass release response")
		writer := &stageTaskCleanupFaultClient{Client: k8sClient, lost: lost, releaseLost: releaseLost}
		tr := &TaskReconciler{Client: writer, StageWorkspaceRoot: root, Deps: TaskReconcilerDeps{CompletionReader: k8sClient, Reservations: store}}
		pr := &ProjectReconciler{Client: k8sClient, SettlementReader: k8sClient}
		preq := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(project)}
		treq := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)}
		Expect(k8sClient.Delete(ctx, project)).To(Succeed())
		result, err := pr.Reconcile(ctx, preq)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.RequeueAfter).To(BeNumerically(">", 0))
		if pod != nil {
			for range 2 {
				result, err = tr.Reconcile(ctx, treq)
				Expect(err).NotTo(HaveOccurred())
				Expect(result.RequeueAfter).To(BeNumerically(">", 0))
			}
			Expect(writer.charges).To(BeZero())
			Expect(k8sClient.Delete(ctx, pod, client.GracePeriodSeconds(0))).To(Succeed())
		}
		_, err = tr.Reconcile(ctx, treq)
		Expect(errors.Is(err, lost)).To(BeTrue(), "charge interruption must be exercised: %v", err)
		Expect(k8sClient.Get(ctx, preq.NamespacedName, project)).To(Succeed())
		Expect(project.Status.Budget.PendingUsage).NotTo(BeNil())
		Expect(project.Annotations[budget.StageBypassClaimAnnotation]).NotTo(BeEmpty())
		Expect(store.ReservedFor(record.ID)).To(Equal(int64(500)))
		tr.StageWorkspaceRoot = root + "-unavailable"
		_, err = tr.Reconcile(ctx, treq)
		Expect(err).To(HaveOccurred(), "unavailable archive storage must retain protection")
		Expect(k8sClient.Get(ctx, treq.NamespacedName, task)).To(Succeed())
		Expect(task.Finalizers).To(ContainElement(budget.StageTaskAccountingFinalizer))
		Expect(task.Status.StageExecution.Settled).To(BeTrue())
		Expect(task.Status.StageExecution.SettledCostCents).NotTo(BeNil())
		Expect(store.ReservedFor(record.ID)).To(Equal(int64(500)))
		Expect(k8sClient.Get(ctx, preq.NamespacedName, project)).To(Succeed())
		Expect(project.Annotations[budget.StageBypassClaimAnnotation]).NotTo(BeEmpty(), "archive failure retains the grant")
		result, err = pr.Reconcile(ctx, preq)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.RequeueAfter).To(BeNumerically(">", 0))
		tr.StageWorkspaceRoot = root
		_, err = tr.Reconcile(ctx, treq)
		Expect(errors.Is(err, releaseLost)).To(BeTrue(), "release interruption must be exercised: %v", err)
		Expect(k8sClient.Get(ctx, treq.NamespacedName, task)).To(Succeed())
		Expect(task.Finalizers).To(ContainElement(budget.StageTaskAccountingFinalizer))
		Expect(store.ReservedFor(record.ID)).To(Equal(int64(500)))
		Expect(k8sClient.Get(ctx, preq.NamespacedName, project)).To(Succeed())
		Expect(project.Annotations[budget.StageBypassClaimAnnotation]).To(BeEmpty())
		_, err = tr.Reconcile(ctx, treq)
		Expect(err).NotTo(HaveOccurred())
		Expect(apierrors.IsNotFound(k8sClient.Get(ctx, treq.NamespacedName, task))).To(BeTrue())
		Expect(k8sClient.Get(ctx, preq.NamespacedName, project)).To(Succeed())
		want := int64(250)
		if mode == "unstarted" {
			want = 0
		}
		Expect(project.Status.Budget.CostSpentCents).To(Equal(want))
		Expect(project.Status.Budget.PendingUsage).To(BeNil())
		Expect(store.ReservedFor(record.ID)).To(BeZero())
		Expect(writer.charges).To(Equal(1))
		Expect(writer.releases).To(Equal(1), "retry must not repeat committed release")
		_, archived, archiveErr := stageadmission.ReadTaskSettlement(ctx, repo, task.Namespace, *task.Spec.ProjectRef, tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}, record.ID)
		Expect(archiveErr).NotTo(HaveOccurred(), "deletion must retain the acknowledged charge")
		Expect(archived.Execution.SettledCostCents).To(Equal(new(want)))

		_, err = pr.Reconcile(ctx, preq)
		Expect(err).NotTo(HaveOccurred())
		Expect(apierrors.IsNotFound(k8sClient.Get(ctx, preq.NamespacedName, project))).To(BeTrue())
		inventory, inventoryErr := stageadmission.ReadTaskSettlementInventory(ctx, repo, task.Namespace, *task.Spec.ProjectRef, 8)
		Expect(inventoryErr).NotTo(HaveOccurred())
		Expect(inventory.Settlements()).To(HaveLen(1))
		cost, inventoryErr := inventory.ExecutorCost(tidev1.ScopeRef{Kind: "Stage", Name: task.Spec.StageRef.Name, UID: task.Spec.StageRef.UID})
		Expect(inventoryErr).NotTo(HaveOccurred())
		Expect(cost).To(Equal(want))
		Expect(inventory.Check(ctx, repo)).To(Succeed())
		Expect(repo.Storer.(interface{ PackRefs() error }).PackRefs()).To(Succeed())
		packedInventory, inventoryErr := stageadmission.ReadTaskSettlementInventory(ctx, repo, task.Namespace, *task.Spec.ProjectRef, 8)
		Expect(inventoryErr).NotTo(HaveOccurred())
		Expect(packedInventory.Settlements()).To(Equal(inventory.Settlements()))
		Expect(inventory.Check(ctx, repo)).To(Succeed(), "packing must preserve effective reference inventory")

	}, Entry("unstarted attempt", "unstarted"), Entry("started attempt without Job", "missing Job"), Entry("original active Pod", "active Pod"))
})
