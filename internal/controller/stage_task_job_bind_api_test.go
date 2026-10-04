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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// This qualifies API receipt and suspended Job recovery. Admission/transport
// callbacks are fixture-only; it does not qualify a running Task executor.
var _ = Describe("Stage Task Job binding through the API", Label("envtest", "stage-task-job-bind"), func() {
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
