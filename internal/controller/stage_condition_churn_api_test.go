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
	"os"
	"path/filepath"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// The actual API supplies UIDs, generations and resourceVersions. Schema-only
// labels isolate fixtures from background legacy controllers and admission;
// all reconciler authority reads, Lease operations and status CEL remain real.
var _ = Describe("Stage and Task held condition stability", Label("envtest", "stage-condition-churn"), func() {
	It("keeps the public Stage admission/outcome observation stable after publication", func() {
		ctx := context.Background()
		project := heldAPIProject(ctx)
		root := GinkgoT().TempDir()
		path := filepath.Join(root, string(project.UID), "workspace", "repo.git")
		Expect(os.MkdirAll(filepath.Dir(path), 0700)).To(Succeed())
		repo, err := gogit.PlainInit(path, true)
		Expect(err).NotTo(HaveOccurred())
		source, base := admissionManifestRepository(project, []byte("held condition native base fixture"))
		objects, err := source.Storer.IterEncodedObjects(plumbing.AnyObject)
		Expect(err).NotTo(HaveOccurred())
		Expect(objects.ForEach(func(obj plumbing.EncodedObject) error { _, err := repo.Storer.SetEncodedObject(obj); return err })).To(Succeed())
		project.Status.Git.CloneComplete, project.Status.Git.BaseSHA, project.Status.Git.BranchName = true, base.Commit, "tide/held-fixture"
		Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
		lease, err := (stageadmission.AdmissionLeaseStore{Reader: k8sClient, Writer: k8sClient}).Acquire(ctx, project, "held-root-fixture")
		Expect(err).NotTo(HaveOccurred())
		Expect(lease.Run(ctx, func(ctx context.Context) error {
			writer := stageadmission.RootIntentWriter{Reader: k8sClient, Status: k8sClient.Status(), Repository: repo, Author: func(*tidev1.Project) (string, string) { return "Fixture", "fixture@example.invalid" }, CheckExclusive: lease.Check,
				Policy: func(context.Context, *tidev1.Project) (stageadmission.ResolvedPolicy, error) {
					return stageadmission.ResolvePolicy(), nil
				}}
			var err error
			project, err = (stageadmission.DefaultRootAdmission{Intent: writer, Children: heldSchemaOnlyClient{Client: k8sClient}}).Admit(ctx, project)
			return err
		})).To(Succeed())
		var stages tidev1.StageList
		Expect(k8sClient.List(ctx, &stages, client.InNamespace(project.Namespace))).To(Succeed())
		var scope *tidev1.Stage
		for i := range stages.Items {
			if stages.Items[i].Spec.ProjectRef.UID == string(project.UID) {
				scope = stages.Items[i].DeepCopy()
			}
		}
		Expect(scope).NotTo(BeNil())
		DeferCleanup(func() { heldAPIDelete(ctx, scope) })
		scope.Spec.Plan = stagePlanSchemaFixture()
		Expect(k8sClient.Update(ctx, scope)).To(Succeed())
		observed := &heldConditionClient{Client: k8sClient}
		r := &StageReconciler{Client: observed, APIReader: k8sClient, WorkspaceRoot: root, Deps: PlannerReconcilerDeps{Reservations: budget.NewReservationStore()}}
		req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)}
		_, err = r.Reconcile(ctx, req)
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, req.NamespacedName, scope)).To(Succeed())
		Expect(meta.IsStatusConditionTrue(scope.Status.Conditions, "ContainingAdmissionReady")).To(BeTrue())
		Expect(meta.FindStatusCondition(scope.Status.Conditions, "OutcomeIntentReady")).NotTo(BeNil())
		before := scope.DeepCopy()
		GinkgoWriter.Printf("Stage held publication UID=%s generation=%d RV=%s conditions=%+v\n", scope.UID, scope.Generation, scope.ResourceVersion, scope.Status.Conditions)
		observed.writes = nil
		for range 3 {
			_, err = r.Reconcile(ctx, req)
			Expect(err).NotTo(HaveOccurred())
			Expect(k8sClient.Get(ctx, req.NamespacedName, scope)).To(Succeed())
			GinkgoWriter.Printf("Stage unchanged held UID=%s generation=%d RV=%s statusCalls=%d\n", scope.UID, scope.Generation, scope.ResourceVersion, len(observed.writes))
			Expect(scope.ResourceVersion).To(Equal(before.ResourceVersion), "unchanged held Stage API resourceVersion churned")
			Expect(scope.Status).To(Equal(before.Status))
		}
		Expect(observed.writes).To(BeEmpty(), "competing Ready writers must not cancel only at the endpoint")
		// Enabling outcome preparation exposes a genuine configuration hold.
		// Its plain-Busy sequence must preserve the same observation as well.
		r.OutcomeDispatchEnabled = true
		_, err = r.Reconcile(ctx, req)
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, req.NamespacedName, scope)).To(Succeed())
		outcome := meta.FindStatusCondition(scope.Status.Conditions, "OutcomeIntentReady")
		Expect(outcome.Reason).To(Equal("OutcomeIntentHeld"))
		Expect(outcome.Message).NotTo(Equal(stageadmission.ErrAdmissionLeaseBusy.Error()))
		before = scope.DeepCopy()
		observed.writes = nil
		competitor, err := (stageadmission.AdmissionLeaseStore{Reader: k8sClient, Writer: k8sClient}).Acquire(ctx, project, "held-outcome-competitor")
		Expect(err).NotTo(HaveOccurred())
		released := false
		DeferCleanup(func() {
			if !released {
				Expect(competitor.Release(ctx)).To(Succeed())
			}
		})
		for range 3 {
			_, err = r.Reconcile(ctx, req)
			Expect(err).NotTo(HaveOccurred())
			Expect(k8sClient.Get(ctx, req.NamespacedName, scope)).To(Succeed())
			GinkgoWriter.Printf("Stage outcome held through Busy UID=%s generation=%d RV=%s statusCalls=%d\n", scope.UID, scope.Generation, scope.ResourceVersion, len(observed.writes))
			Expect(scope.ResourceVersion).To(Equal(before.ResourceVersion))
			Expect(scope.Status).To(Equal(before.Status))
		}
		Expect(competitor.Release(ctx)).To(Succeed())
		released = true
		_, err = r.Reconcile(ctx, req)
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, req.NamespacedName, scope)).To(Succeed())
		Expect(scope.ResourceVersion).To(Equal(before.ResourceVersion))
		Expect(scope.Status).To(Equal(before.Status))
		Expect(observed.writes).To(BeEmpty())
		Expect(scope.Status.PlannerExecution).To(BeNil())
		Expect(scope.Status.VerificationExecution).To(BeNil())
		Expect(r.Deps.Reservations.TotalReserved()).To(BeZero())
	})
	for _, lane := range []string{"executor", "independent check"} {
		It("retains the substantive "+lane+" hold through a real competing Lease", func() {
			ctx := context.Background()
			project := heldAPIProject(ctx)
			ref := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
			parent := newStageSchemaFixture()
			parent.Namespace, parent.Spec.ProjectRef, parent.Spec.ParentRef, parent.Spec.Plan = project.Namespace, ref, ref, stagePlanSchemaFixture()
			Expect(k8sClient.Create(ctx, parent)).To(Succeed())
			DeferCleanup(func() { heldAPIDelete(ctx, parent) })
			task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{GenerateName: "held-task-", Namespace: project.Namespace, Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}, Finalizers: []string{budget.StageTaskAccountingFinalizer}}, Spec: tidev1.TaskSpec{ProjectRef: &ref, StageRef: &tidev1.TaskStageRef{Name: parent.Name, UID: string(parent.UID), Revision: 1, PlanDigest: parent.Spec.Plan.Digest, ChildKey: "work"}, PromptPath: "prompts/work.json", FilesTouched: []string{"fixture.txt"}, DeclaredOutputPaths: []string{"fixture.txt"}, Verification: tidev1.VerificationSpec{GateCommand: "test -f fixture.txt"}}}
			Expect(k8sClient.Create(ctx, task)).To(Succeed())
			DeferCleanup(func() { heldAPIDelete(ctx, task) })
			root, repo, inputRef := stageTaskCleanupInput(GinkgoT(), task, 3)
			if lane == "independent check" {
				// Immutable native executor output/settlement are retained fixture
				// evidence; the 37-cent charge is synthetic, never acceptance.
				now := time.Now().UTC().Truncate(time.Second).Add(-10 * time.Second)
				executor, err := stageadmission.NewTaskExecution(task, inputRef, 1, metav1.NewTime(now))
				Expect(err).NotTo(HaveOccurred())
				task.Status.StageExecution = executor
				Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
				executor = task.Status.StageExecution
				executor.Reservation = &tidev1.StagePlannerReservation{Cents: 100, ReservedAt: executor.RequestedAt}
				Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
				executor = task.Status.StageExecution
				executor.DispatchStartedAt = new(metav1.NewTime(now.Add(time.Second)))
				Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
				executor = task.Status.StageExecution
				executor.State, executor.JobUID = stageExecutionRunning, "fixture-executor-job"
				Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
				executor = task.Status.StageExecution
				input, err := stageadmission.ReadTaskExecutionInput(ctx, repo, task)
				Expect(err).NotTo(HaveOccurred())
				out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(task.UID), AttemptID: executor.ID, TerminalReason: dispatch.TerminalReasonCompleted, CompletedAt: now.Add(2 * time.Second), Git: &dispatch.GitOutput{HeadSHA: input.BaseCommit}, Usage: dispatch.Usage{EstimatedCostCents: 37}}
				output, err := (stageadmission.TaskOutputWriter{Repository: repo, Task: task, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(context.Context) error { return nil }}).Persist(ctx, out)
				Expect(err).NotTo(HaveOccurred())
				executor.Output, executor.State, executor.FinishedAt = output, stageExecutionCompleted, new(metav1.NewTime(out.CompletedAt))
				Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
				executor = task.Status.StageExecution
				executor.Settled, executor.SettledCostCents, task.Status.LoopStatus.CostCents = true, new(int64(37)), 37
				Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
				_, err = (stageadmission.TaskSettlementWriter{Reader: k8sClient, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task) error { return nil }}).Persist(ctx, task)
				Expect(err).NotTo(HaveOccurred())
				project.Status.Budget.CostSpentCents = 37
				Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
			}
			observed := &heldConditionClient{Client: k8sClient}
			r := &TaskReconciler{Client: observed, StageWorkspaceRoot: root, StageTaskDispatchEnabled: true, Deps: TaskReconcilerDeps{CompletionReader: k8sClient, Reservations: budget.NewReservationStore(), ReserveEstimateCents: 10, EndpointAdmission: &podjob.EndpointAdmission{ExecutorCapacity: 2, ReadyForDispatch: func() bool { return true }}}}
			req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)}
			// A new executor of an unsealed parent revision holds before the
			// Lease; the check lane learns its substantive hold under it.
			preLease := lane == "executor"
			wantRequeue := time.Second
			result, err := r.Reconcile(ctx, req)
			if preLease {
				wantRequeue = 30 * time.Second
				Expect(err).NotTo(HaveOccurred(), "an unsealed parent must hold without an error retry")
				Expect(result.RequeueAfter).To(Equal(wantRequeue))
				Expect(k8sClient.Get(ctx, req.NamespacedName, task)).To(Succeed())
				Expect(meta.FindStatusCondition(task.Status.Conditions, stageWaitingCondition)).To(HaveField("Reason", "ParentRevisionUnsealed"))
			} else {
				Expect(err).To(HaveOccurred(), "unsealed native admission must hold")
			}
			Expect(k8sClient.Get(ctx, req.NamespacedName, task)).To(Succeed())
			condition := "StageDispatchReady"
			if lane != "executor" {
				condition = "StageCheckReady"
			}
			hold := meta.FindStatusCondition(task.Status.Conditions, condition)
			Expect(hold).NotTo(BeNil(), "full public owner must execute")
			Expect(hold.Message).NotTo(Equal(stageadmission.ErrAdmissionLeaseBusy.Error()))
			before := task.DeepCopy()
			GinkgoWriter.Printf("Task %s held publication UID=%s generation=%d RV=%s conditions=%+v\n", lane, task.UID, task.Generation, task.ResourceVersion, task.Status.Conditions)
			budgetBefore := project.Status.Budget.DeepCopy()
			observed.writes = nil
			lease, err := (stageadmission.AdmissionLeaseStore{Reader: k8sClient, Writer: k8sClient}).Acquire(ctx, project, "held-competitor")
			Expect(err).NotTo(HaveOccurred())
			released := false
			DeferCleanup(func() {
				if !released {
					Expect(lease.Release(ctx)).To(Succeed())
				}
			})
			for range 3 {
				result, err := r.Reconcile(ctx, req)
				Expect(err).NotTo(HaveOccurred())
				Expect(result.RequeueAfter).To(Equal(wantRequeue))
				Expect(k8sClient.Get(ctx, req.NamespacedName, task)).To(Succeed())
				GinkgoWriter.Printf("Task %s held through Busy UID=%s generation=%d RV=%s statusCalls=%d\n", lane, task.UID, task.Generation, task.ResourceVersion, len(observed.writes))
				Expect(task.ResourceVersion).To(Equal(before.ResourceVersion), "unchanged held Task API resourceVersion churned during LeaseBusy")
				Expect(task.Status).To(Equal(before.Status))
			}
			Expect(lease.Release(ctx)).To(Succeed())
			released = true
			_, err = r.Reconcile(ctx, req)
			if preLease {
				Expect(err).NotTo(HaveOccurred())
			} else {
				Expect(err).To(HaveOccurred())
			}
			Expect(k8sClient.Get(ctx, req.NamespacedName, task)).To(Succeed())
			GinkgoWriter.Printf("Task %s substantive hold after release UID=%s generation=%d RV=%s statusCalls=%d\n", lane, task.UID, task.Generation, task.ResourceVersion, len(observed.writes))
			Expect(task.ResourceVersion).To(Equal(before.ResourceVersion))
			Expect(task.Status).To(Equal(before.Status))
			Expect(observed.writes).To(BeEmpty())
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
			Expect(&project.Status.Budget).To(Equal(budgetBefore))
			Expect(r.Deps.Reservations.TotalReserved()).To(BeZero())
			var jobs batchv1.JobList
			Expect(k8sClient.List(ctx, &jobs, client.InNamespace(project.Namespace))).To(Succeed())
			Expect(jobs.Items).To(BeEmpty())
		})
	}
})

type heldSchemaOnlyClient struct{ client.Client }

func (c heldSchemaOnlyClient) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	if _, ok := obj.(*tidev1.Stage); ok {
		labels := obj.GetLabels()
		if labels == nil {
			labels = map[string]string{}
		}
		labels["test.tideproject.k8s/schema-only"] = "true"
		obj.SetLabels(labels)
	}
	return c.Client.Create(ctx, obj, opts...)
}

func heldAPIProject(ctx context.Context) *tidev1.Project {
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: "held-observation-"}}
	Expect(k8sClient.Create(ctx, ns)).To(Succeed())
	DeferCleanup(func() { Expect(k8sClient.Delete(ctx, ns)).To(Succeed()) })
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: ns.Name, Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}, Finalizers: []string{budget.ProjectAccountingFinalizer}}, Spec: tidev1.ProjectSpec{SchemaRevision: "v1alpha3", TopologyMode: tidev1.TopologyModeStages, TargetRepo: "https://example.invalid/repo.git", OutcomePrompt: "Held fixture outcome", Git: &tidev1.GitConfig{RepoURL: "https://example.invalid/repo.git"}}}
	Expect(k8sClient.Create(ctx, project)).To(Succeed())
	DeferCleanup(func() { heldAPIDelete(ctx, project) })
	return project
}

func heldAPIDelete(ctx context.Context, obj client.Object) {
	fresh := obj.DeepCopyObject().(client.Object)
	if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(obj), fresh); err == nil {
		fresh.SetFinalizers(nil)
		Expect(k8sClient.Update(ctx, fresh)).To(Succeed())
		Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, fresh))).To(Succeed())
	}
}
