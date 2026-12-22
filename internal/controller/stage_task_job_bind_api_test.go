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

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// This qualifies API receipt and suspended Job recovery. Admission/transport
// callbacks are fixture-only; it does not qualify a running Task executor.
var _ = Describe("Stage Task Job binding through the API", Label("envtest", "stage-task-job-bind"), func() {
	It("leaves the attempt unstarted when native references churn inside the creation callback", func() {
		ctx := context.Background()
		for _, continuous := range []bool{false, true} {
			ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: "native-retry-"}}
			Expect(k8sClient.Create(ctx, ns)).To(Succeed())
			DeferCleanup(func() { Expect(client.IgnoreNotFound(k8sClient.Delete(context.Background(), ns))).To(Succeed()) })
			project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: ns.Name, Finalizers: []string{projectFinalizer}, Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}}, Spec: tidev1.ProjectSpec{SchemaRevision: "v1alpha3", TopologyMode: tidev1.TopologyModeStages, TargetRepo: "https://example.invalid/repo.git", OutcomePrompt: "Deliver an outcome"}}
			Expect(k8sClient.Create(ctx, project)).To(Succeed())
			task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: ns.Name, Finalizers: []string{budget.StageTaskAccountingFinalizer}, Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}}, Spec: tidev1.TaskSpec{ProjectRef: &tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}, StageRef: &tidev1.TaskStageRef{Name: "parent", UID: "parent-uid", Revision: 1, PlanDigest: strings.Repeat("a", 64), ChildKey: "work"}, PromptPath: "prompts/work.json", FilesTouched: []string{"src/main.go"}, DeclaredOutputPaths: []string{"artifacts/result.txt"}}}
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
			_, input := stageTaskPublicationRepository(task)
			record, err := stageadmission.NewTaskExecution(task, input, 1, metav1.NewTime(time.Unix(1000, 0)))
			Expect(err).NotTo(HaveOccurred())
			record.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: record.RequestedAt}
			task.Status.StageExecution = record
			Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
			original := task.Status.StageExecution.DeepCopy()
			repo, err := gogit.PlainInit(GinkgoT().TempDir(), true)
			Expect(err).NotTo(HaveOccurred())
			lease, err := (stageadmission.AdmissionLeaseStore{Reader: k8sClient, Writer: k8sClient}).Acquire(ctx, project, "native-reference-retry")
			Expect(err).NotTo(HaveOccurred())
			Expect(lease.Run(ctx, func(ctx context.Context) error {
				changes, callbacks, inside := 0, 0, false
				admission := &podjob.EndpointAdmission{Reader: k8sClient, ExecutorCapacity: 2, WatchNamespace: ns.Name}
				binder := stageTaskJobBinder{Reader: k8sClient, Client: k8sClient,
					Build: func(_ context.Context, task *tidev1.Task, _ *tidev1.Project) (*batchv1.Job, error) {
						return suspendedStageTaskTestJob(task), nil
					},
					CreateWithIntent: func(ctx context.Context, job *batchv1.Job, intent func(context.Context) error) error {
						return admission.CreateWithIntent(ctx, k8sClient, job, func(ctx context.Context) error {
							callbacks++
							inside = true
							defer func() { inside = false }()
							return intent(ctx)
						})
					},
					Check: func(ctx context.Context, task *tidev1.Task, p *tidev1.Project, _ *batchv1.Job) error {
						if err := lease.CheckProject(ctx, p); err != nil {
							return err
						}
						_, err := stageadmission.ObserveNativeRead(ctx, repo, func(*gogit.Repository) (bool, error) {
							if inside && task.Status.StageExecution.DispatchStartedAt == nil && (continuous || changes == 0) {
								changes++
								name := plumbing.ReferenceName("refs/tide/fixture/" + strings.Repeat("a", changes))
								if err := repo.Storer.SetReference(plumbing.NewHashReference(name, plumbing.NewHash(strings.Repeat("b", 40)))); err != nil {
									return false, err
								}
							}
							return true, nil
						})
						return err
					},
				}
				// Churn inside the creation callback holds creation before the
				// dispatch start is recorded, so the attempt stays unstarted. The
				// session's observations share one snapshot, so continuous churn
				// can repeat until the fence before the dispatch start's write.
				_, _, err := binder.Ensure(ctx, task)
				Expect(errors.Is(err, stageadmission.ErrNativeReferencesChanged)).To(BeTrue())
				if continuous {
					Expect(changes).To(BeNumerically(">=", 1))
				} else {
					Expect(changes).To(Equal(1))
				}
				churned := changes
				Expect(callbacks).To(Equal(1))
				Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
				Expect(task.Status.StageExecution.ID).To(Equal(original.ID))
				Expect(task.Status.StageExecution.Attempt).To(Equal(original.Attempt))
				Expect(task.Status.StageExecution.RequestedAt.Equal(&original.RequestedAt)).To(BeTrue())
				Expect(task.Status.StageExecution.Reservation.Cents).To(Equal(original.Reservation.Cents))
				Expect(task.Status.StageExecution.Reservation.ReservedAt.Equal(&original.Reservation.ReservedAt)).To(BeTrue())
				Expect(task.Status.StageExecution.DispatchStartedAt).To(BeNil())
				Expect(task.Status.StageExecution.JobUID).To(BeEmpty())
				var jobs batchv1.JobList
				Expect(k8sClient.List(ctx, &jobs, client.InNamespace(ns.Name))).To(Succeed())
				Expect(jobs.Items).To(BeEmpty())
				bound, job, err := binder.Ensure(ctx, task)
				Expect(callbacks).To(Equal(2))
				if continuous {
					Expect(errors.Is(err, stageadmission.ErrNativeReferencesChanged)).To(BeTrue())
					Expect(changes).To(BeNumerically(">", churned))
					Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
					Expect(task.Status.StageExecution.DispatchStartedAt).To(BeNil())
					Expect(k8sClient.List(ctx, &jobs, client.InNamespace(ns.Name))).To(Succeed())
					Expect(jobs.Items).To(BeEmpty())
					return nil
				}
				if err != nil {
					return err
				}
				Expect(changes).To(Equal(1))
				Expect(bound.Status.StageExecution.DispatchStartedAt).NotTo(BeNil())
				Expect(bound.Status.StageExecution.JobUID).To(Equal(string(job.UID)))
				Expect(*job.Spec.Suspend).To(BeTrue())
				Expect(k8sClient.Delete(ctx, job)).To(Succeed())
				return nil
			})).To(Succeed())
		}
	})
	It("recovers lost Job creation, UID binding and activation responses", func() {
		ctx := context.Background()
		project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{GenerateName: "task-binding-", Namespace: "default", Finalizers: []string{projectFinalizer}, Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}}, Spec: tidev1.ProjectSpec{SchemaRevision: "v1alpha3", TopologyMode: tidev1.TopologyModeStages, TargetRepo: "https://example.invalid/repo.git", OutcomePrompt: "Deliver an outcome"}}
		Expect(k8sClient.Create(ctx, project)).To(Succeed())
		task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{GenerateName: "task-binding-", Namespace: project.Namespace, Finalizers: []string{budget.StageTaskAccountingFinalizer}, Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}}, Spec: tidev1.TaskSpec{ProjectRef: &tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}, StageRef: &tidev1.TaskStageRef{Name: "removed-parent", UID: "parent-uid", Revision: 1, PlanDigest: strings.Repeat("a", 64), ChildKey: "work"}, PromptPath: "prompts/work.json", FilesTouched: []string{"src/main.go"}, DeclaredOutputPaths: []string{"artifacts/result.txt"}}}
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
		repo, input := stageTaskPublicationRepository(task)
		record, err := stageadmission.NewTaskExecution(task, input, 1, metav1.NewTime(time.Unix(1000, 0)))
		Expect(err).NotTo(HaveOccurred())
		task.Status.StageExecution = record
		Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())

		lease, err := (stageadmission.AdmissionLeaseStore{Reader: k8sClient, Writer: k8sClient}).Acquire(ctx, project, "task-binding-fixture")
		Expect(err).NotTo(HaveOccurred())
		Expect(lease.Run(ctx, func(ctx context.Context) error {
			admission := budget.StageTaskReservationAdmission{Reader: k8sClient, Client: k8sClient, Store: budget.NewReservationStore(), Check: func(ctx context.Context, p *tidev1.Project, _ *tidev1.Task) error { return lease.CheckProject(ctx, p) }}
			reserved, err := admission.Reserve(ctx, task, 250)
			if err != nil {
				return err
			}
			*task = *reserved
			DeferCleanup(func() {
				job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: task.Status.StageExecution.JobName, Namespace: task.Namespace}}
				Expect(client.IgnoreNotFound(k8sClient.Delete(context.Background(), job, client.PropagationPolicy(metav1.DeletePropagationBackground)))).To(Succeed())
			})
			lostCreate := errors.New("lost suspended Task Job create response")
			builds, creates := 0, 0
			binder := stageTaskJobBinder{Reader: k8sClient, Client: k8sClient,
				Build: func(_ context.Context, current *tidev1.Task, _ *tidev1.Project) (*batchv1.Job, error) {
					builds++
					return suspendedStageTaskTestJob(current), nil
				},
				Check: func(ctx context.Context, _ *tidev1.Task, p *tidev1.Project, _ *batchv1.Job) error {
					return lease.CheckProject(ctx, p)
				},
				Create: func(ctx context.Context, job *batchv1.Job) error {
					creates++
					if err := k8sClient.Create(ctx, job); err != nil {
						return err
					}
					return lostCreate
				},
			}
			_, _, err = binder.Ensure(ctx, task)
			Expect(errors.Is(err, lostCreate)).To(BeTrue())
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
			Expect(task.Status.StageExecution.DispatchStartedAt).NotTo(BeNil())
			Expect(task.Status.StageExecution.JobUID).To(BeEmpty())
			lostBinding := errors.New("lost Task Job UID binding response")
			binder.Client = &stageBindFaultClient{Client: k8sClient, target: 1, after: true, failure: lostBinding}
			_, _, err = binder.Ensure(ctx, task)
			Expect(errors.Is(err, lostBinding)).To(BeTrue())
			binder.Client = k8sClient
			bound, job, err := binder.Ensure(ctx, task)
			if err != nil {
				return err
			}
			Expect(bound.Status.StageExecution.State).To(Equal(stageExecutionRunning))
			Expect(bound.Status.StageExecution.JobUID).To(Equal(string(job.UID)))
			Expect(job.Spec.Suspend).NotTo(BeNil())
			Expect(*job.Spec.Suspend).To(BeTrue())
			again, _, err := binder.Ensure(ctx, bound)
			if err != nil {
				return err
			}
			Expect(again.ResourceVersion).To(Equal(bound.ResourceVersion))
			Expect(builds).To(Equal(1))
			Expect(creates).To(Equal(1))
			lostActivation := errors.New("lost Task Job activation response")
			writer := &stageStartFaultWriter{Client: k8sClient, after: true, failure: lostActivation}
			starter := stageTaskJobStarter{Reader: k8sClient, Writer: writer, Check: binder.Check}
			_, err = starter.Start(ctx, bound, job)
			Expect(errors.Is(err, lostActivation)).To(BeTrue())
			starter.Check = func(context.Context, *tidev1.Task, *tidev1.Project, *batchv1.Job) error {
				Fail("recovery requested new activation authority")
				return nil
			}
			started, err := starter.Start(ctx, bound, job)
			if err != nil {
				return err
			}
			Expect(*started.Spec.Suspend).To(BeFalse())
			Expect(started.Annotations[stageJobActivatedAnnotation]).To(Equal(string(job.UID)))
			Expect(writer.patches).To(Equal(1))
			binder.Check = starter.Check
			recovered, active, err := binder.Ensure(ctx, task)
			if err != nil {
				return err
			}
			Expect(recovered.ResourceVersion).To(Equal(bound.ResourceVersion))
			Expect(active.ResourceVersion).To(Equal(started.ResourceVersion))
			Expect(builds).To(Equal(1))
			Expect(creates).To(Equal(1))
			assertStageTaskOutputStoppedAPI(ctx, recovered, active)
			assertStageTaskOutputPublicationAPI(ctx, repo, recovered, project, lease)
			return nil
		})).To(Succeed())
	})
})
