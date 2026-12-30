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
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var _ = Describe("Stage Task executor activation expiry", Label("envtest", "stage-task-expiry"), func() {
	for _, unbound := range []bool{false, true} {
		It(map[bool]string{false: "settles a bound expired original through interrupted cleanup", true: "recovers lost creation identity before expired cleanup"}[unbound], func() {
			ctx := context.Background()
			ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: "executor-expiry-"}}
			Expect(k8sClient.Create(ctx, ns)).To(Succeed())
			DeferCleanup(func() { Expect(client.IgnoreNotFound(k8sClient.Delete(context.Background(), ns))).To(Succeed()) })
			project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: ns.Name, Finalizers: []string{budget.ProjectAccountingFinalizer}, Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}}, Spec: tidev1.ProjectSpec{SchemaRevision: "v1alpha3", TopologyMode: tidev1.TopologyModeStages, TargetRepo: "https://example.invalid/repo.git", OutcomePrompt: "fixture"}}
			Expect(k8sClient.Create(ctx, project)).To(Succeed())
			task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: ns.Name, Finalizers: []string{budget.StageTaskAccountingFinalizer}, Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}}, Spec: tidev1.TaskSpec{ProjectRef: &tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}, StageRef: &tidev1.TaskStageRef{Name: "removed-parent", UID: "fixture-parent", Revision: 1, PlanDigest: strings.Repeat("a", 64), ChildKey: "work"}, PromptPath: "prompts/work.json", FilesTouched: []string{"fixture.txt"}, DeclaredOutputPaths: []string{"artifacts/result.txt"}}}
			Expect(k8sClient.Create(ctx, task)).To(Succeed())
			DeferCleanup(func() {
				for _, obj := range []client.Object{task, project} {
					fresh := obj.DeepCopyObject().(client.Object)
					if err := k8sClient.Get(context.Background(), client.ObjectKeyFromObject(obj), fresh); err == nil {
						fresh.SetFinalizers(nil)
						Expect(k8sClient.Update(context.Background(), fresh)).To(Succeed())
						Expect(client.IgnoreNotFound(k8sClient.Delete(context.Background(), fresh))).To(Succeed())
					}
				}
			})
			root, repo, ref := stageTaskCleanupInput(GinkgoT(), task)
			now := time.Now().UTC().Truncate(time.Second).Add(-10 * time.Minute)
			e, err := stageadmission.NewTaskExecution(task, ref, 1, metav1.NewTime(now))
			Expect(err).NotTo(HaveOccurred())
			task.Status.StageExecution = e
			Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
			e.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: e.RequestedAt}
			task.Status.StageExecution = e
			Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
			e.DispatchStartedAt = new(metav1.NewTime(now.Add(time.Second)))
			task.Status.StageExecution = e
			Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
			job := suspendedStageTaskTestJob(task)
			Expect(k8sClient.Create(ctx, job)).To(Succeed())
			DeferCleanup(func() {
				Expect(client.IgnoreNotFound(k8sClient.Delete(context.Background(), job, client.PropagationPolicy(metav1.DeletePropagationBackground)))).To(Succeed())
			})
			if !unbound {
				e.JobUID, e.State = string(job.UID), stageExecutionRunning
				task.Status.StageExecution = e
				Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
			}
			original := e.DeepCopy()
			store := budget.NewReservationStore()
			store.ReserveForProject(project, e.ID, 250)
			r := &TaskReconciler{Client: k8sClient, StageWorkspaceRoot: root, StageTaskDispatchEnabled: true, Deps: TaskReconcilerDeps{CompletionReader: k8sClient, Reservations: store}}
			req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)}
			if unbound {
				_, err := r.Reconcile(ctx, req)
				Expect(err).NotTo(HaveOccurred())
				Expect(k8sClient.Get(ctx, req.NamespacedName, task)).To(Succeed())
				Expect(task.Status.StageExecution.JobUID).To(Equal(string(job.UID)), "cleanup must bind original response-lost Job before any new-admission failure")
			}
			lost := errors.New("lost committed expiry decision")
			r.Client = &stageBindFaultClient{Client: k8sClient, target: 1, after: true, failure: lost}
			_, err = r.Reconcile(ctx, req)
			Expect(errors.Is(err, lost)).To(BeTrue(), "expiry must persist Unknown before stopping: %v", err)
			Expect(k8sClient.Get(ctx, req.NamespacedName, task)).To(Succeed())
			Expect(task.Status.StageExecution.State).To(Equal(stageExecutionUnknown))
			Expect(task.Status.StageExecution.Settled).To(BeFalse())
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(job), job)).To(Succeed())
			Expect(job.DeletionTimestamp.IsZero()).To(BeTrue())
			r.Client = k8sClient
			r.StageTaskDispatchEnabled = false
			r.Deps.Reservations = budget.NewReservationStore()
			for range 5 {
				_, err := r.Reconcile(ctx, req)
				Expect(err).NotTo(HaveOccurred())
				Expect(k8sClient.Get(ctx, req.NamespacedName, task)).To(Succeed())
			}
			final := task.Status.StageExecution
			Expect(final.State).To(Equal(stageExecutionUnknown))
			Expect(final.Settled).To(BeTrue())
			Expect(final.SettledCostCents).To(Equal(new(int64(250))))
			Expect(final.Output).To(BeNil())
			Expect(task.Status.Phase).To(BeEmpty())
			Expect(final.ID).To(Equal(original.ID))
			Expect(final.Input).To(Equal(original.Input))
			Expect(final.Parent).To(Equal(original.Parent))
			Expect(final.JobUID).To(Equal(string(job.UID)))
			Expect(final.DispatchStartedAt.Equal(original.DispatchStartedAt)).To(BeTrue())
			Expect(final.Reservation.Cents).To(Equal(original.Reservation.Cents))
			Expect(final.Reservation.ReservedAt.Equal(&original.Reservation.ReservedAt)).To(BeTrue())
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
			Expect(project.Status.Budget.CostSpentCents).To(Equal(int64(250)))
			Expect(project.Status.Budget.UnknownCostDispatches).To(Equal(int64(1)))
			Expect(project.Status.Budget.PendingUsage).To(BeNil())
			_, record, err := stageadmission.ReadTaskSettlement(ctx, repo, task.Namespace, *task.Spec.ProjectRef, tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}, final.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(record.Execution).To(Equal(*final))
			Expect(final.ActivationExpired).To(BeTrue())
			source := stageTaskRepairSource(task)
			Expect(source).NotTo(BeNil())
			Expect(r.checkExpiredTaskRetry(ctx, repo, task)).To(Succeed())
			retry, err := stageadmission.ReadTaskRepair(ctx, repo, task, *source)
			Expect(err).NotTo(HaveOccurred())
			Expect(retry.ExecutorID).To(Equal(original.ID))
			Expect(retry.StartCommit).NotTo(BeEmpty())
		})
	}
})
