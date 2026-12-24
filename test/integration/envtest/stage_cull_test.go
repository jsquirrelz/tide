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

package envtest_integration

import (
	"errors"
	"fmt"
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/controller"
	"github.com/jsquirrelz/tide/internal/stage"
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

func requestStageCull(p *tidev1.Project, target *tidev1.Stage, digest string, flags ...string) (string, error) {
	args := []string{"cull", "stage/" + target.Name, "--expected-uid", string(target.UID), "--project-uid", string(p.UID), "--generation", fmt.Sprint(target.Generation), "--reason", "scope withdrawn", "--revision", fmt.Sprint(target.Spec.Plan.Revision), "--digest", digest}
	raw, err := runStageCLI(append(args, flags...)...)
	return string(raw), err
}

var _ = Describe("Stage cull", Label("envtest", "stage-cull"), func() {
	It("stops only the selected revision and retains its charge and sibling", Label("heavy"), func() {
		p, tasks := capacityGrandchildren("branch-cull", 2, 500, 501)
		start := capacityRuntime(p)
		r := start()
		DeferCleanup(func() {
			var jobs batchv1.JobList
			Expect(k8sClient.List(ctx, &jobs, client.InNamespace(p.Namespace), client.MatchingLabels{"tideproject.k8s/project-uid": string(p.UID)})).To(Succeed())
			for _, job := range jobs.Items {
				Expect(k8sClient.Delete(ctx, &job, client.Preconditions{UID: &job.UID}, client.PropagationPolicy(metav1.DeletePropagationBackground))).To(Succeed())
			}
		})
		for i := range tasks {
			task := &tasks[i]
			key := client.ObjectKeyFromObject(task)
			Eventually(func() (bool, error) {
				_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key})
				if err != nil {
					return false, StopTrying("dispatch failed").Wrap(err)
				}
				if err := k8sClient.Get(ctx, key, task); err != nil {
					return false, err
				}
				return task.Status.StageExecution != nil && task.Status.StageExecution.JobUID != "", nil
			}, "60s", "100ms").Should(BeTrue())
		}
		target := &tidev1.Stage{}
		key := client.ObjectKey{Namespace: p.Namespace, Name: tasks[0].Spec.StageRef.Name}
		refresh := func() { Expect(k8sClient.Get(ctx, key, target)).To(Succeed()) }
		refresh()
		request := func(digest string, flags ...string) (string, error) {
			return requestStageCull(p, target, digest, flags...)
		}
		digest := target.Spec.Plan.Digest
		_, err := request(strings.Repeat("b", 64), "--force")
		Expect(err).To(HaveOccurred())
		_, err = request(digest)
		Expect(err).To(HaveOccurred())
		output, err := request(digest, "--dry-run")
		Expect(err).NotTo(HaveOccurred(), output)
		Expect(output).To(ContainSubstring("1 Stage(s) and 1 Task(s)"))
		refresh()
		Expect(target.Spec.Cull).To(BeNil())
		invalid := target.DeepCopy()
		invalid.Spec.Cull = &tidev1.StageCull{Target: target.Status.AdmittedRevision.Key, Reason: "stale", RequestedAt: metav1.Now()}
		invalid.Spec.Cull.Target.Revision++
		Expect(k8sClient.Update(ctx, invalid, client.DryRunAll)).To(MatchError(ContainSubstring("current admitted revision")))
		output, err = request(digest, "--force")
		Expect(err).NotTo(HaveOccurred(), output)
		refresh()
		Expect(target.Spec.Cull).NotTo(BeNil())
		Expect(target.Spec.Cull.Target).To(Equal(target.Status.AdmittedRevision.Key))
		replay, err := request(digest, "--force")
		Expect(err).NotTo(HaveOccurred(), replay)
		Expect(replay).To(ContainSubstring("already requested"))
		invalid = target.DeepCopy()
		invalid.Spec.Cull = nil
		Expect(k8sClient.Update(ctx, invalid, client.DryRunAll)).To(MatchError(ContainSubstring("immutable")))
		Expect(stage.VerifyTaskExecutionHolds(ctx, k8sClient, &tasks[0])).To(MatchError(ContainSubstring("BlockedByCulledScope")))
		Expect(stage.VerifyTaskExecutionHolds(ctx, k8sClient, &tasks[1])).To(Succeed())
		sr := controller.StageReconciler{Client: k8sClient, APIReader: k8sClient, WorkspaceRoot: stageWorkspaceRoot, StageAdmissionEnabled: true, Deps: controller.PlannerReconcilerDeps{Reservations: r.Deps.Reservations}}
		reconcile := func() error { _, err := sr.Reconcile(ctx, ctrl.Request{NamespacedName: key}); return err }
		jobKey := func(i int) client.ObjectKey {
			return client.ObjectKey{Namespace: p.Namespace, Name: tasks[i].Status.StageExecution.JobName}
		}
		Eventually(func() (bool, error) {
			if err := reconcile(); err != nil {
				return false, StopTrying("cull failed").Wrap(err)
			}
			return apierrors.IsNotFound(k8sClient.Get(ctx, jobKey(0), &batchv1.Job{})), nil
		}, "15s", "200ms").Should(BeTrue())
		refresh()
		Expect(meta.IsStatusConditionTrue(target.Status.Conditions, tidev1.ConditionCulled)).To(BeFalse(), "cancellation alone cannot acknowledge the charge")
		Eventually(func() (bool, error) {
			taskKey := client.ObjectKeyFromObject(&tasks[0])
			if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: taskKey}); err != nil {
				return false, StopTrying("settlement failed").Wrap(err)
			}
			if err := k8sClient.Get(ctx, taskKey, &tasks[0]); err != nil {
				return false, err
			}
			if err := reconcile(); err != nil {
				return false, err
			}
			refresh()
			return tasks[0].Status.StageExecution.Settled && meta.IsStatusConditionTrue(target.Status.Conditions, tidev1.ConditionCulled), nil
		}, "15s", "200ms").Should(BeTrue())
		var sibling batchv1.Job
		Expect(k8sClient.Get(ctx, jobKey(1), &sibling)).To(Succeed())
		Expect(string(sibling.UID)).To(Equal(tasks[1].Status.StageExecution.JobUID))
		Expect(sibling.DeletionTimestamp).To(BeNil())
		Expect(sibling.Spec.Suspend).To(HaveValue(BeFalse()))
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(p), p)).To(Succeed())
		Expect(p.Status.Budget.CostSpentCents).To(Equal(int64(250)))
		Expect(p.Status.Budget.UnknownCostDispatches).To(Equal(int64(1)))
		Expect(p.Status.Budget.PendingUsage).To(BeNil())
		Expect(r.Deps.Reservations.TotalReservedForProject(p)).To(Equal(int64(250)))
	})

	It("releases a descendant reservation interrupted before creation intent", func() {
		p, tasks := capacityGrandchildren("cull-reservation", 2, 500, 501)
		start := capacityRuntime(p)
		r := start()
		task := &tasks[0]
		key := client.ObjectKeyFromObject(task)
		fault := errors.New("lost reservation write response")
		r.Client = &loseTaskUpdate{Client: k8sClient, fault: fault, after: func(e *tidev1.StageTaskExecution) bool { return e.Reservation != nil && e.DispatchStartedAt == nil }}
		Eventually(func() error {
			_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key})
			return err
		}, "30s", "200ms").Should(MatchError(fault))
		refresh := func() { Expect(k8sClient.Get(ctx, key, task)).To(Succeed()) }
		refresh()
		e := task.Status.StageExecution
		Expect(e.Reservation.Cents).To(Equal(int64(250)))
		Expect(e.DispatchStartedAt).To(BeNil())
		Expect(e.JobUID).To(BeEmpty())
		noJob := func() {
			Expect(apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKey{Namespace: p.Namespace, Name: e.JobName}, &batchv1.Job{}))).To(BeTrue())
		}
		noJob()
		// Lose the other response one write earlier. A prepared intent without
		// a financial obligation must also stop occupying its ancestor slot.
		prepared := &tasks[1]
		secondKey := client.ObjectKeyFromObject(prepared)
		preparationFault := errors.New("lost preparation write response")
		r.Client = &loseTaskUpdate{Client: k8sClient, fault: preparationFault, after: func(e *tidev1.StageTaskExecution) bool { return e.Reservation == nil }}
		Eventually(func() error { _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: secondKey}); return err }, "30s", "200ms").Should(MatchError(preparationFault))
		Expect(k8sClient.Get(ctx, secondKey, prepared)).To(Succeed())
		Expect(prepared.Status.StageExecution.Reservation).To(BeNil())
		target := &projectRoots(p)[0]
		output, err := requestStageCull(p, target, target.Spec.Plan.Digest, "--dry-run")
		Expect(err).NotTo(HaveOccurred(), output)
		Expect(output).To(ContainSubstring("3 Stage(s) and 2 Task(s)"))
		output, err = requestStageCull(p, target, target.Spec.Plan.Digest, "--force")
		Expect(err).NotTo(HaveOccurred(), output)
		for i := range tasks {
			Expect(stage.VerifyTaskExecutionHolds(ctx, k8sClient, &tasks[i])).To(MatchError(ContainSubstring("BlockedByCulledScope")))
		}
		scoped := client.NewNamespacedClient(k8sClient, p.Namespace)
		store := budget.NewRecoveringReservationStore()
		Expect(budget.RecoverRetainedReservations(ctx, scoped, scoped, store)).To(Succeed())
		Expect(store.ReservedFor(e.ID)).To(Equal(int64(250)))
		sr := controller.StageReconciler{Client: k8sClient, APIReader: k8sClient, WorkspaceRoot: stageWorkspaceRoot, StageAdmissionEnabled: true, Deps: controller.PlannerReconcilerDeps{Reservations: store}}
		root := client.ObjectKeyFromObject(target)
		// Even an orphan with only a matching Job label prevents a zero charge.
		pod := &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Namespace: p.Namespace, GenerateName: "orphan-", Labels: map[string]string{"batch.kubernetes.io/job-name": e.JobName}},
			Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "worker", Image: "example.invalid/orphan:fixture"}}},
		}
		Expect(k8sClient.Create(ctx, pod)).To(Succeed())
		DeferCleanup(func() {
			Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, pod, client.Preconditions{UID: &pod.UID}, client.GracePeriodSeconds(0)))).To(Succeed())
		})
		// The orphan holds the cull as a polled wait, published on the root, not as a failure.
		Eventually(func(g Gomega) {
			result, err := sr.Reconcile(ctx, ctrl.Request{NamespacedName: root})
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(result.RequeueAfter).To(BeNumerically(">", 0))
			g.Expect(k8sClient.Get(ctx, root, target)).To(Succeed())
			g.Expect(meta.FindStatusCondition(target.Status.Conditions, "Waiting")).To(HaveField("Reason", "ExecutionActive"))
		}, "10s", "200ms").Should(Succeed())
		refresh()
		Expect(task.Status.StageExecution.Settled).To(BeFalse())
		Expect(store.ReservedFor(e.ID)).To(Equal(int64(250)))
		Expect(k8sClient.Delete(ctx, pod, client.Preconditions{UID: &pod.UID}, client.GracePeriodSeconds(0))).To(Succeed())
		Eventually(func() (bool, error) {
			if _, err := sr.Reconcile(ctx, ctrl.Request{NamespacedName: root}); err != nil {
				return false, StopTrying("cull failed").Wrap(err)
			}
			refresh()
			Expect(k8sClient.Get(ctx, root, target)).To(Succeed())
			return task.Status.StageExecution.Settled && meta.IsStatusConditionTrue(target.Status.Conditions, tidev1.ConditionCulled), nil
		}, "10s", "200ms").Should(BeTrue())
		Expect(k8sClient.Get(ctx, secondKey, prepared)).To(Succeed())
		Expect(prepared.Status.StageExecution.Settled).To(BeTrue())
		Expect(prepared.Status.StageExecution.Reservation).To(BeNil())
		Expect(prepared.Status.StageExecution.State).To(Equal("Failed"))
		Expect(task.Status.StageExecution.ID).To(Equal(e.ID))
		Expect(task.Status.StageExecution.SettledCostCents).To(HaveValue(BeZero()))
		Expect(task.Status.StageExecution.State).To(Equal("Failed"))
		Expect(task.Status.StageExecution.DispatchStartedAt).To(BeNil())
		Expect(store.TotalReservedForProject(p)).To(BeZero())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(p), p)).To(Succeed())
		Expect(p.Status.Budget.CostSpentCents).To(BeZero())
		Expect(p.Status.Budget.UnknownCostDispatches).To(BeZero())
		Expect(p.Status.Budget.PendingUsage).To(BeNil())
		noJob()
	})
})
