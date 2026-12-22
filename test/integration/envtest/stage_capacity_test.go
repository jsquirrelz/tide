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
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/controller"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func capacityGrandchildren(name string, slots int32, envelope, capCents int64) (*tidev1.Project, []tidev1.Task) {
	GinkgoHelper()
	p := topologyProject(name, nil)
	Eventually(func() error {
		if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
			return err
		}
		p.Spec.ProviderSecretRef = "capacity-provider"
		p.Spec.Subagent.Vendor = "anthropic"
		p.Spec.Budget.AbsoluteCapCents = capCents
		return k8sClient.Update(ctx, p)
	}, "10s", "100ms").Should(Succeed())
	repo, save := stageHistory(stageRepositoryPath(p), p)
	branches := &stage.ChildManifest[stage.StageProposal]{ManifestVersion: 1, ChildMode: "stages"}
	for _, key := range []string{"left", "right"} {
		goal := "Deliver " + key
		prompt := save(key+".json", goal)
		path := key + ".txt"
		task := &stage.TaskProposal{
			PromptPath: prompt.Path, FilesTouched: []string{path}, DeclaredOutputPaths: []string{path},
			Verification: tidev1.VerificationSpec{Commands: []string{"test -s " + path}},
		}
		plan := suppliedPlan(save, goal, &stage.ChildManifest[stage.TaskProposal]{
			ManifestVersion: 1, ChildMode: "tasks",
			Children: []stage.ManifestChild[stage.TaskProposal]{{ChildKey: "write", Spec: task}},
		})
		branch := &stage.StageProposal{
			Title: key, Goal: goal, Plan: plan,
			Budget:      &tidev1.BudgetEnvelope{AllocatedCents: 250},
			Concurrency: &tidev1.StageConcurrency{Executor: new(int32(2))},
		}
		branches.Children = append(branches.Children, stage.ManifestChild[stage.StageProposal]{ChildKey: key, Spec: branch})
	}
	const goal = "Deliver both"
	outer := &stage.StageProposal{
		Title: "Combined", Goal: goal, Plan: suppliedPlan(save, goal, branches),
		Budget:      &tidev1.BudgetEnvelope{AllocatedCents: envelope},
		Concurrency: &tidev1.StageConcurrency{Executor: &slots},
	}
	roots := save("roots.json", stage.ChildManifest[stage.StageProposal]{
		ManifestVersion: 1, ChildMode: "stages",
		Children: []stage.ManifestChild[stage.StageProposal]{{ChildKey: "combined", Spec: outer}},
	})
	bindTopologyRoots(p, roots)
	Expect(repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(p.Status.Git.BranchName), plumbing.NewHash(p.Status.Git.BaseSHA)))).To(Succeed())
	Expect(admitTopologyRoots(repo, p, "roots", nil)).To(Succeed())
	awaitRootObservation(p)
	parents := projectRoots(p)
	Expect(parents).To(HaveLen(1))
	admit := func(scope *tidev1.Stage) {
		Expect(reconcileSuppliedAfterContention(ctx, k8sClient, scope)).To(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), scope)).To(Succeed())
		Expect(scope.Status.AdmittedRevision).NotTo(BeNil(), "%s: %v", scope.Name, scope.Status.Conditions)
	}
	admit(&parents[0])
	var stages tidev1.StageList
	Expect(k8sClient.List(ctx, &stages, client.InNamespace(p.Namespace))).To(Succeed())
	for i := range stages.Items {
		child := &stages.Items[i]
		if child.Spec.ParentRef.UID == string(parents[0].UID) {
			admit(child)
		}
	}
	tasks := projectTasks(&parents[0])
	Expect(tasks).To(HaveLen(2))
	Expect(tasks[0].Spec.StageRef.UID).NotTo(Equal(tasks[1].Spec.StageRef.UID))
	return p, tasks
}

func capacityRuntime(p *tidev1.Project) func() *controller.TaskReconciler {
	GinkgoHelper()
	signing := []byte(strings.Repeat("k", 32))
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: p.Name, Namespace: p.Namespace},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			Resources:   corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("1Gi")}},
		},
	}
	for _, obj := range []client.Object{
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "tide-signing-key", Namespace: p.Namespace}, Data: map[string][]byte{"TIDE_SIGNING_KEY": signing}},
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: p.Spec.ProviderSecretRef, Namespace: p.Namespace}, Data: map[string][]byte{"ANTHROPIC_API_KEY": []byte("fixture")}},
		pvc,
	} {
		Expect(k8sClient.Create(ctx, obj)).To(Succeed())
		DeferCleanup(func() {
			Expect(k8sClient.Delete(context.Background(), obj, client.Preconditions{UID: new(obj.GetUID())})).To(Succeed())
		})
	}
	pvc.Status.Phase = corev1.ClaimBound
	Expect(k8sClient.Status().Update(ctx, pvc)).To(Succeed())
	return func() *controller.TaskReconciler {
		return &controller.TaskReconciler{
			Client: k8sClient, Scheme: k8sClient.Scheme(), StageTaskDispatchEnabled: true,
			StageWorkspaceRoot: stageWorkspaceRoot, SharedPVCName: pvc.Name,
			Deps: controller.TaskReconcilerDeps{
				CompletionReader: k8sClient, Reservations: budget.NewReservationStore(), ReserveEstimateCents: 250,
				SigningKey: signing, CredproxyImage: "proxy:fixture", TidePushImage: "push:fixture",
				HelmProviderDefaults: controller.ProviderDefaults{Image: "example.invalid/executor@sha256:" + strings.Repeat("a", 64)},
				EndpointAdmission: &podjob.EndpointAdmission{
					Reader: k8sClient, WatchNamespace: p.Namespace, ExecutorCapacity: 8, ReadyForDispatch: func() bool { return true },
				},
			},
		}
	}
}

var _ = DescribeTable("Stage ancestor executor contention", Label("envtest", "stage-capacity"),
	func(name string, slots int32, envelope, capCents int64, hold error) {
		p, tasks := capacityGrandchildren(name, slots, envelope, capCents)
		start := capacityRuntime(p)
		r := start()
		jobs := func() []batchv1.Job {
			var list batchv1.JobList
			Expect(k8sClient.List(ctx, &list, client.InNamespace(p.Namespace), client.MatchingLabels{"tideproject.k8s/project-uid": string(p.UID)})).To(Succeed())
			return list.Items
		}
		DeferCleanup(func() {
			for _, job := range jobs() {
				Expect(k8sClient.Delete(ctx, &job, client.Preconditions{UID: &job.UID}, client.PropagationPolicy(metav1.DeletePropagationBackground))).To(Succeed())
			}
		})
		reconcileUntil := func(task *tidev1.Task) (ctrl.Result, error) {
			key := client.ObjectKeyFromObject(task)
			uid, generation := task.UID, task.Generation
			for range 10 {
				result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key})
				Expect(k8sClient.Get(ctx, key, task)).To(Succeed())
				Expect(task.UID).To(Equal(uid))
				Expect(task.Generation).To(Equal(generation))
				// Admission and completion both requeue when Project
				// acceptance holds the Lease. Follow only that short poll
				// until a Job or a settlement is observable.
				if err != nil || result.RequeueAfter != time.Second {
					return result, err
				}
				if e := task.Status.StageExecution; e != nil {
					if e.Settled {
						return result, nil
					}
					for _, job := range jobs() {
						if string(job.UID) == e.JobUID {
							return result, nil
						}
					}
				}
				time.Sleep(100 * time.Millisecond)
			}
			return ctrl.Result{}, fmt.Errorf("Task %s did not progress after ten requeues", task.Name)
		}
		drive := func(task *tidev1.Task) error {
			_, err := reconcileUntil(task)
			return err
		}
		// A typed hold requeues after its declared delay with no error; any
		// other refusal stays an error. Either way the Task reserves and
		// dispatches nothing and records the hold as its dispatch condition.
		expectHeld := func(task *tidev1.Task) {
			GinkgoHelper()
			result, err := reconcileUntil(task)
			if o, ok := stage.OutcomeOf(hold); ok {
				Expect(err).NotTo(HaveOccurred())
				Expect(result.RequeueAfter).To(Equal(o.After))
			} else {
				Expect(err).To(MatchError(ContainSubstring(hold.Error())))
			}
			if e := task.Status.StageExecution; e != nil {
				Expect(e.Reservation).To(BeNil())
				Expect(e.DispatchStartedAt).To(BeNil())
				Expect(e.JobUID).To(BeEmpty())
			}
			ready := meta.FindStatusCondition(task.Status.Conditions, "StageDispatchReady")
			Expect(ready).NotTo(BeNil())
			Expect(ready.Status).To(Equal(metav1.ConditionFalse))
			Expect(ready.Message).To(ContainSubstring(hold.Error()))
		}
		// Interleave another controller while the first holds the Project
		// Lease after reservation and before its Job reaches the API.
		competing := start()
		intercept := &competeAtJobCreate{Client: k8sClient, compete: func(work context.Context) error {
			key := client.ObjectKeyFromObject(&tasks[1])
			result, err := competing.Reconcile(work, ctrl.Request{NamespacedName: key})
			if err != nil {
				return err
			}
			var observed tidev1.Task
			if err := k8sClient.Get(work, key, &observed); err != nil {
				return err
			}
			ready := meta.FindStatusCondition(observed.Status.Conditions, "StageDispatchReady")
			if result.RequeueAfter != time.Second || observed.Status.StageExecution != nil || ready == nil || ready.Message != stage.ErrAdmissionLeaseBusy.Error() {
				return fmt.Errorf("second controller failed to yield before Job creation: %v", ready)
			}
			return nil
		}}
		r.Client = intercept
		Expect(drive(&tasks[0])).To(Succeed())
		Expect(intercept.attempts).To(Equal(1))
		r.Client = k8sClient
		active := jobs()
		Expect(active).To(HaveLen(1))
		first := tasks[0].Status.StageExecution
		Expect(first).NotTo(BeNil())
		Expect(first.JobUID).To(Equal(string(active[0].UID)))
		Expect(metav1.IsControlledBy(&active[0], &tasks[0])).To(BeTrue())
		Expect(active[0].Spec.Suspend).To(HaveValue(BeFalse()))
		Expect(r.Deps.Reservations.TotalReservedForProject(p)).To(Equal(int64(250)))
		GinkgoWriter.Printf("capacity %s project=%s tasks=%s,%s first=%s job=%s reserved=%d\n",
			name, p.UID, tasks[0].UID, tasks[1].UID, first.ID, first.JobUID, r.Deps.Reservations.TotalReservedForProject(p))

		if hold == nil {
			Expect(drive(&tasks[1])).To(Succeed())
			both := jobs()
			Expect(both).To(HaveLen(2))
			second := tasks[1].Status.StageExecution
			Expect(second).NotTo(BeNil())
			Expect(second.ID).NotTo(Equal(first.ID))
			Expect(second.JobUID).NotTo(Equal(first.JobUID))
			Expect([]string{string(both[0].UID), string(both[1].UID)}).To(ConsistOf(first.JobUID, second.JobUID))
			for i := range both {
				Expect(both[i].Spec.Suspend).To(HaveValue(BeFalse()))
			}
			Expect(r.Deps.Reservations.TotalReservedForProject(p)).To(Equal(int64(500)))
			GinkgoWriter.Printf("capacity %s second=%s job=%s reserved=%d\n", name, second.ID, second.JobUID, r.Deps.Reservations.TotalReservedForProject(p))
			return
		}
		expectHeld(&tasks[1])
		Expect(jobs()).To(HaveLen(1))
		Expect(r.Deps.Reservations.TotalReservedForProject(p)).To(Equal(int64(250)))
		// Lose the Job and the API response that committed Unknown, before
		// charging the Project. Restore a new manager's store solely from the API.
		Expect(k8sClient.Delete(ctx, &active[0], client.Preconditions{UID: &active[0].UID}, client.PropagationPolicy(metav1.DeletePropagationBackground))).To(Succeed())
		Expect(jobs()).To(BeEmpty())
		fault := errors.New("lost Unknown write response")
		r.Client = &loseTaskUpdate{Client: k8sClient, fault: fault, after: func(e *tidev1.StageTaskExecution) bool { return e.State == "Unknown" && !e.Settled }}
		Expect(drive(&tasks[0])).To(MatchError(fault))
		unknown := tasks[0].Status.StageExecution
		Expect(unknown.ID).To(Equal(first.ID))
		Expect(unknown.State).To(Equal("Unknown"))
		Expect(unknown.Settled).To(BeFalse())
		restart := func(want int64) {
			r = start()
			store := budget.NewRecoveringReservationStore()
			r.Deps.Reservations = store
			Expect(store.RecoveryReady()).To(BeFalse())
			scoped := client.NewNamespacedClient(k8sClient, p.Namespace)
			Expect(budget.RecoverRetainedReservations(ctx, scoped, scoped, store)).To(Succeed())
			Expect(store.RecoveryReady()).To(BeTrue())
			Expect(store.ReservedFor(first.ID)).To(Equal(want))
			Expect(store.TotalReservedForProject(p)).To(Equal(want))
		}
		restart(250)
		expectHeld(&tasks[1])
		Expect(jobs()).To(BeEmpty())
		Expect(drive(&tasks[0])).To(Succeed())
		Expect(tasks[0].Status.StageExecution.Settled).To(BeTrue())
		Expect(tasks[0].Status.StageExecution.SettledCostCents).To(HaveValue(Equal(int64(250))))
		restart(0)
		Expect(drive(&tasks[0])).To(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(p), p)).To(Succeed())
		Expect(p.Status.Budget.CostSpentCents).To(Equal(int64(250)))
		Expect(p.Status.Budget.UnknownCostDispatches).To(Equal(int64(1)))
		Expect(p.Status.Budget.PendingUsage).To(BeNil())
		Expect(jobs()).To(BeEmpty())
		repo, err := gogit.PlainOpen(stageRepositoryPath(p))
		Expect(err).NotTo(HaveOccurred())
		taskRef := tidev1.ScopeRef{Kind: "Task", Name: tasks[0].Name, UID: string(tasks[0].UID)}
		ref, receipt, err := stage.ReadTaskSettlement(ctx, repo, p.Namespace, *tasks[0].Spec.ProjectRef, taskRef, first.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(receipt.Execution).To(Equal(*tasks[0].Status.StageExecution))
		Expect(receipt.Ancestry).To(HaveLen(2))
		Expect(receipt.Ancestry[1].Stage.UID).To(Equal(tasks[0].Spec.StageRef.UID))
		Expect(receipt.Ancestry[0].Parent.UID).To(Equal(string(p.UID)))
		GinkgoWriter.Printf("capacity %s ancestors=%s,%s settled=%s sha256=%s charged=%d unknown=%d reserved=%d\n",
			name, receipt.Ancestry[0].Stage.UID, receipt.Ancestry[1].Stage.UID, ref.Commit, ref.SHA256,
			p.Status.Budget.CostSpentCents, p.Status.Budget.UnknownCostDispatches, r.Deps.Reservations.TotalReservedForProject(p))
		// Settlement frees an executor slot, but the acknowledged cost
		// must still bind both the Stage envelope and the Project cap.
		if slots == 1 {
			Expect(drive(&tasks[1])).To(Succeed())
			replacement := jobs()
			Expect(replacement).To(HaveLen(1))
			Expect(metav1.IsControlledBy(&replacement[0], &tasks[1])).To(BeTrue())
			Expect(replacement[0].Spec.Suspend).To(HaveValue(BeFalse()))
			Expect(r.Deps.Reservations.TotalReservedForProject(p)).To(Equal(int64(250)))
		} else {
			expectHeld(&tasks[1])
			Expect(jobs()).To(BeEmpty())
			Expect(r.Deps.Reservations.TotalReservedForProject(p)).To(BeZero())
		}
	},
	Entry("limits concurrent executors across branches", "capacity-slot", int32(1), int64(500), int64(501), stage.ErrStageExecutorCapacityFull),
	Entry("charges both branches to the ancestor", Label("heavy"), "capacity-stage", int32(2), int64(499), int64(501), errors.New("executor budget has insufficient headroom")),
	Entry("enforces Project headroom independently", Label("heavy"), "capacity-project", int32(2), int64(500), int64(500), errors.New("insufficient Project headroom")),
	Entry("admits both at the exact Stage envelope with Project headroom", "capacity-allow", int32(2), int64(500), int64(501), nil),
)

type competeAtJobCreate struct {
	client.Client
	compete  func(context.Context) error
	attempts int
}

func (w *competeAtJobCreate) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	if _, job := obj.(*batchv1.Job); job {
		w.attempts++
		if err := w.compete(ctx); err != nil {
			return err
		}
	}
	return w.Client.Create(ctx, obj, opts...)
}

type loseTaskUpdate struct {
	client.Client
	fault error
	after func(*tidev1.StageTaskExecution) bool
}

func (w *loseTaskUpdate) Status() client.SubResourceWriter {
	return &loseTaskUpdateStatus{w.Client.Status(), w.fault, w.after}
}

type loseTaskUpdateStatus struct {
	client.SubResourceWriter
	fault error
	after func(*tidev1.StageTaskExecution) bool
}

func (w *loseTaskUpdateStatus) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	if err := w.SubResourceWriter.Update(ctx, obj, opts...); err != nil {
		return err
	}
	if task, ok := obj.(*tidev1.Task); ok && task.Status.StageExecution != nil && w.after(task.Status.StageExecution) {
		return w.fault
	}
	return nil
}
