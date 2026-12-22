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
	"fmt"
	"strings"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

var _ = Describe("Stage durable planner execution schema", Label("envtest", "stage-execution"), func() {
	It("retains authoring identity before a plan digest exists", func() {
		ctx := context.Background()
		scope := newStageSchemaFixture()
		Expect(k8sClient.Create(ctx, scope)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, scope)).To(Succeed()) })
		raw := &unstructured.Unstructured{}
		raw.SetAPIVersion("tideproject.k8s/v1alpha3")
		raw.SetKind("Stage")
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), raw)).To(Succeed())
		execution := map[string]any{
			"id": "planner-attempt-1", "ownerUID": string(scope.UID), "targetRevision": int64(1), "attempt": int64(1),
			"state": "Requested", "requestedAt": "2026-09-14T12:00:00Z", "jobName": "planner-attempt-1",
			"reservation": map[string]any{"cents": int64(250), "reservedAt": "2026-09-14T12:00:01Z"},
			"input":       map[string]any{"path": "input.json", "commit": strings.Repeat("a", 40), "sha256": strings.Repeat("b", 64), "sourceUID": string(scope.UID)},
		}
		Expect(unstructured.SetNestedMap(raw.Object, execution, "status", "plannerExecution")).To(Succeed())
		Expect(k8sClient.Status().Update(ctx, raw)).To(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), raw)).To(Succeed())
		got, found, err := unstructured.NestedMap(raw.Object, "status", "plannerExecution")
		Expect(err).NotTo(HaveOccurred())
		Expect(found).To(BeTrue(), "API discarded durable planner identity")
		Expect(got).To(Equal(execution))
		for _, mutation := range []string{"erase", "amount", "time", "early dispatch", "zero"} {
			invalid := raw.DeepCopy()
			var candidate map[string]any
			// NestedMap returns an owned map; re-read for each adversarial write.
			candidate, _, err = unstructured.NestedMap(raw.Object, "status", "plannerExecution")
			Expect(err).NotTo(HaveOccurred())
			switch mutation {
			case "erase":
				delete(candidate, "reservation")
			case "amount":
				candidate["reservation"].(map[string]any)["cents"] = int64(300)
			case "time":
				candidate["reservation"].(map[string]any)["reservedAt"] = "2026-09-14T12:00:02Z"
			case "early dispatch":
				candidate["dispatchStartedAt"] = "2026-09-14T12:00:00Z"
			case "zero":
				candidate["reservation"].(map[string]any)["cents"] = int64(0)
			}
			Expect(unstructured.SetNestedMap(invalid.Object, candidate, "status", "plannerExecution")).To(Succeed())
			Expect(apierrors.IsInvalid(k8sClient.Status().Update(ctx, invalid))).To(BeTrue(), mutation)
		}
		execution["dispatchStartedAt"] = "2026-09-14T12:00:02Z"
		Expect(unstructured.SetNestedMap(raw.Object, execution, "status", "plannerExecution")).To(Succeed())
		Expect(k8sClient.Status().Update(ctx, raw)).To(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), raw)).To(Succeed())
		invalid := raw.DeepCopy()
		unstructured.RemoveNestedField(invalid.Object, "status", "plannerExecution", "dispatchStartedAt")
		Expect(apierrors.IsInvalid(k8sClient.Status().Update(ctx, invalid))).To(BeTrue())

	})
	It("enforces attempt transitions and recovery identity through the API", func() {
		ctx := context.Background()
		scope := newStageSchemaFixture()
		Expect(k8sClient.Create(ctx, scope)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, scope)).To(Succeed()) })
		input := tidev1.StageArtifactRef{Path: "input.json", Commit: strings.Repeat("a", 40), SHA256: strings.Repeat("b", 64), SourceUID: string(scope.UID)}
		requested, err := stageadmission.NewPlannerExecution(scope, input, 1, 1, metav1.NewTime(time.Unix(1000, 0).UTC()))
		Expect(err).NotTo(HaveOccurred())
		store := stageadmission.PlannerExecutionStore{Reader: k8sClient, Status: k8sClient.Status(), Check: func(context.Context, *tidev1.Stage, *tidev1.StagePlannerExecution) error { return nil }}
		current, err := store.Write(ctx, scope, requested)
		Expect(err).NotTo(HaveOccurred())
		retry, err := store.Write(ctx, scope, requested)
		Expect(err).NotTo(HaveOccurred())
		Expect(retry.ResourceVersion).To(Equal(current.ResourceVersion))
		for _, change := range []func(*tidev1.Stage){
			func(s *tidev1.Stage) { s.Status.PlannerExecution = nil },
			func(s *tidev1.Stage) { s.Status = tidev1.StageStatus{} },
			func(s *tidev1.Stage) { s.Status.PlannerExecution.Input.SHA256 = strings.Repeat("c", 64) },
			func(s *tidev1.Stage) { s.Status.PlannerExecution.Attempt++ },
			func(s *tidev1.Stage) { s.Status.PlannerExecution.State = "Running" },
			func(s *tidev1.Stage) { s.Status.PlannerExecution.Settled = true },
			func(s *tidev1.Stage) {
				s.Status.PlannerExecution.ID = "replacement"
				s.Status.PlannerExecution.Attempt++
			},
		} {
			invalid := current.DeepCopy()
			change(invalid)
			Expect(apierrors.IsInvalid(k8sClient.Status().Update(ctx, invalid))).To(BeTrue())
		}
		reserved := requested.DeepCopy()
		reserved.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: requested.RequestedAt}
		current, err = store.Write(ctx, current, reserved)
		Expect(err).NotTo(HaveOccurred())
		started := reserved.DeepCopy()
		started.DispatchStartedAt = &metav1.Time{Time: requested.RequestedAt.Time}
		current, err = store.Write(ctx, current, started)
		Expect(err).NotTo(HaveOccurred())
		running := started.DeepCopy()
		running.State = "Running"
		running.JobUID = "observed-job-uid"
		current, err = store.Write(ctx, current, running)
		Expect(err).NotTo(HaveOccurred())
		invalid := current.DeepCopy()
		invalid.Status.PlannerExecution.JobUID = "replacement-job"
		Expect(apierrors.IsInvalid(k8sClient.Status().Update(ctx, invalid))).To(BeTrue())
		terminal := running.DeepCopy()
		terminal.State = "Completed"
		terminal.FinishedAt = &metav1.Time{Time: time.Unix(1001, 0).UTC()}
		invalid = current.DeepCopy()
		invalid.Status.PlannerExecution = terminal.DeepCopy()
		Expect(apierrors.IsInvalid(k8sClient.Status().Update(ctx, invalid))).To(BeTrue())
		output := input
		output.Path = "output.json"
		output.ExecutionID = terminal.ID
		terminal.Output = &output
		current, err = store.Write(ctx, current, terminal)
		Expect(err).NotTo(HaveOccurred())
		invalid = current.DeepCopy()
		invalid.Status.PlannerExecution.State = "Failed"
		Expect(apierrors.IsInvalid(k8sClient.Status().Update(ctx, invalid))).To(BeTrue())
		next, err := stageadmission.NewPlannerExecution(scope, input, 1, 2, metav1.NewTime(time.Unix(1002, 0).UTC()))
		Expect(err).NotTo(HaveOccurred())
		invalid = current.DeepCopy()
		invalid.Status.PlannerExecution = next.DeepCopy()
		Expect(apierrors.IsInvalid(k8sClient.Status().Update(ctx, invalid))).To(BeTrue())
		settled := terminal.DeepCopy()
		settled.Settled = true
		current, err = store.Write(ctx, current, settled)
		Expect(err).NotTo(HaveOccurred())
		invalid = current.DeepCopy()
		invalid.Status.PlannerExecution.Settled = false
		Expect(apierrors.IsInvalid(k8sClient.Status().Update(ctx, invalid))).To(BeTrue())
		current, err = store.Write(ctx, current, next)
		Expect(err).NotTo(HaveOccurred())
		Expect(current.Status.PlannerExecution.ID).NotTo(Equal(requested.ID))
	})

	It("settles a protected terminal planner through Project recovery", func() {
		ctx := context.Background()
		project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{GenerateName: "stage-settlement-", Namespace: "default", Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}}, Spec: tidev1.ProjectSpec{SchemaRevision: "v1alpha3", TopologyMode: tidev1.TopologyModeStages, TargetRepo: "https://example.invalid/repo.git", OutcomePrompt: "Deliver an outcome"}}
		Expect(k8sClient.Create(ctx, project)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, project)).To(Succeed()) })
		scope := newStageSchemaFixture()
		scope.Spec.ProjectRef = tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
		scope.Spec.ParentRef = scope.Spec.ProjectRef
		scope.Finalizers = []string{budget.StageAccountingFinalizer}
		Expect(k8sClient.Create(ctx, scope)).To(Succeed())
		DeferCleanup(func() {
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), scope)).To(Succeed())
			scope.Finalizers = nil
			Expect(k8sClient.Update(ctx, scope)).To(Succeed())
			Expect(k8sClient.Delete(ctx, scope)).To(Succeed())
		})
		input := tidev1.StageArtifactRef{Path: "input.json", Commit: strings.Repeat("a", 40), SHA256: strings.Repeat("b", 64), SourceUID: string(scope.UID)}
		record, err := stageadmission.NewPlannerExecution(scope, input, 1, 1, metav1.NewTime(time.Unix(1000, 0)))
		Expect(err).NotTo(HaveOccurred())
		record.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: record.RequestedAt}
		scope.Status.PlannerExecution = record
		Expect(k8sClient.Status().Update(ctx, scope)).To(Succeed())
		scope.Status.PlannerExecution.State = "Unknown"
		scope.Status.PlannerExecution.FinishedAt = &metav1.Time{Time: time.Unix(1001, 0)}
		Expect(k8sClient.Status().Update(ctx, scope)).To(Succeed())
		// Emulate the atomic Project charge surviving a manager interruption.
		project.Status.Budget.CostSpentCents = 250
		project.Status.Budget.UnknownCostDispatches = 1
		project.Status.Budget.PendingUsage = &tidev1.PendingUsageSettlement{SourceKind: "Stage", SourceName: scope.Name, SourceUID: string(scope.UID), DispatchID: record.ID, SourceCostCents: 250, SourceCostRecorded: true}
		Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
		Expect(budget.FinishPendingUsage(ctx, k8sClient, k8sClient, project)).To(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), scope)).To(Succeed())
		Expect(scope.Status.PlannerExecution.Settled).To(BeTrue())
		Expect(scope.Status.PlannerExecution.SettledCostCents).To(Equal(new(int64(250))))
		Expect(budget.RollUpPlannerUsage(ctx, k8sClient, project, scope, pkgdispatch.Usage{CostUnknown: true}, record.ID)).To(Succeed())
		Expect(project.Status.Budget.CostSpentCents).To(Equal(int64(250)))
		Expect(project.Status.Budget.PendingUsage).To(BeNil())
	})

	It("retains the Project until a deleting Stage settles through the API", func() {
		ctx := context.Background()
		project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{GenerateName: "stage-delete-", Namespace: "default", Finalizers: []string{projectFinalizer}, Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}}, Spec: tidev1.ProjectSpec{SchemaRevision: "v1alpha3", TopologyMode: tidev1.TopologyModeStages, TargetRepo: "https://example.invalid/repo.git", OutcomePrompt: "Deliver an outcome"}}
		Expect(k8sClient.Create(ctx, project)).To(Succeed())
		scope := newStageSchemaFixture()
		scope.Spec.ProjectRef = tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
		scope.Spec.ParentRef = scope.Spec.ProjectRef
		scope.Finalizers = []string{budget.StageAccountingFinalizer}
		Expect(k8sClient.Create(ctx, scope)).To(Succeed())
		DeferCleanup(func() {
			var remaining tidev1.Stage
			if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), &remaining); err == nil {
				remaining.Finalizers = nil
				Expect(k8sClient.Update(ctx, &remaining)).To(Succeed())
				Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, &remaining))).To(Succeed())
			}
			var remainingProject tidev1.Project
			if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(project), &remainingProject); err == nil {
				remainingProject.Finalizers = nil
				Expect(k8sClient.Update(ctx, &remainingProject)).To(Succeed())
				Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, &remainingProject))).To(Succeed())
			}
		})
		input := tidev1.StageArtifactRef{Path: "input.json", Commit: strings.Repeat("a", 40), SHA256: strings.Repeat("b", 64), SourceUID: string(scope.UID)}
		record, err := stageadmission.NewPlannerExecution(scope, input, 1, 1, metav1.NewTime(time.Unix(1000, 0)))
		Expect(err).NotTo(HaveOccurred())
		record.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: record.RequestedAt}
		scope.Status.PlannerExecution = record
		Expect(k8sClient.Status().Update(ctx, scope)).To(Succeed())
		project.Annotations = map[string]string{budget.StageBypassClaimAnnotation: string(project.UID) + "/" + string(scope.UID) + "/" + record.ID, "tideproject.k8s/bypass-budget": "true"}
		Expect(k8sClient.Update(ctx, project)).To(Succeed())
		assertStageJobStartAPI(ctx, scope, project)
		scope.Status.PlannerExecution.State = "Unknown"
		scope.Status.PlannerExecution.FinishedAt = &metav1.Time{Time: scope.Status.PlannerExecution.DispatchStartedAt.Add(time.Second)}
		Expect(k8sClient.Status().Update(ctx, scope)).To(Succeed())
		held, leaseErr := (stageadmission.AdmissionLeaseStore{Reader: k8sClient, Writer: k8sClient}).Acquire(ctx, project, "in-flight-fixture")
		Expect(leaseErr).NotTo(HaveOccurred())
		Expect(k8sClient.Delete(ctx, project)).To(Succeed())
		pr := &ProjectReconciler{Client: k8sClient, SettlementReader: k8sClient}
		sr := &StageReconciler{Client: k8sClient, APIReader: k8sClient}
		preq := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(project)}
		sreq := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)}
		result, err := pr.Reconcile(ctx, preq)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.RequeueAfter).To(BeNumerically(">", 0))
		// Contention is a prompt retry, not an error backoff.
		result, err = sr.Reconcile(ctx, sreq)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.RequeueAfter).To(Equal(time.Second))
		Expect(k8sClient.Get(ctx, sreq.NamespacedName, scope)).To(Succeed())
		Expect(scope.Status.PlannerExecution.Settled).To(BeFalse())
		Expect(k8sClient.Get(ctx, preq.NamespacedName, project)).To(Succeed())
		Expect(project.Status.Budget.CostSpentCents).To(BeZero())
		Expect(held.Release(ctx)).To(Succeed())
		jobs, listErr := sr.stageOwnedJobs(ctx, scope)
		Expect(listErr).NotTo(HaveOccurred())
		for _, job := range jobs {
			Expect(job.ResourceVersion).NotTo(BeEmpty(), "listed Job version is missing")
		}

		_, err = sr.Reconcile(ctx, sreq)
		Expect(err).NotTo(HaveOccurred())
		Expect(apierrors.IsNotFound(k8sClient.Get(ctx, sreq.NamespacedName, scope))).To(BeTrue())
		Expect(k8sClient.Get(ctx, preq.NamespacedName, project)).To(Succeed())
		Expect(project.Status.Budget.CostSpentCents).To(Equal(int64(250)))
		Expect(project.Annotations[budget.StageBypassClaimAnnotation]).To(BeEmpty())
		Expect(project.Annotations["tideproject.k8s/bypass-budget"]).To(Equal("true"))
		Expect(project.Status.Budget.PendingUsage).To(BeNil())
		_, err = pr.Reconcile(ctx, preq)
		Expect(err).NotTo(HaveOccurred())
		Expect(apierrors.IsNotFound(k8sClient.Get(ctx, preq.NamespacedName, project))).To(BeTrue())
	})

	It("rejects a cached pre-acknowledgement Stage read after the Project pending record was cleared", func() {
		ctx := context.Background()
		project, scope, record := settledStagePlannerFixture(ctx, "stage-settlement-fence-")
		stale := scope.DeepCopy()
		usage := pkgdispatch.Usage{CostUnknown: true}
		Expect(budget.RollUpPlannerUsage(ctx, k8sClient, project, scope, usage, record.ID)).To(Succeed())
		Expect(scope.Status.PlannerExecution.Settled).To(BeTrue())
		apiClient, err := client.NewWithWatch(cfg, client.Options{Scheme: k8sClient.Scheme()})
		Expect(err).NotTo(HaveOccurred())
		cached := interceptor.NewClient(apiClient, interceptor.Funcs{
			Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if s, ok := obj.(*tidev1.Stage); ok {
					stale.DeepCopyInto(s)
					return nil
				}
				return cl.Get(ctx, key, obj, opts...)
			},
		})
		err = budget.RollUpPlannerUsage(ctx, cached, project, stale, usage, record.ID)
		Expect(apierrors.IsConflict(err)).To(BeTrue(), "the real API server must reject the stale conditional source write: %v", err)
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		Expect(project.Status.Budget.CostSpentCents).To(Equal(int64(250)))
		Expect(project.Status.Budget.UnknownCostDispatches).To(Equal(int64(1)))
		Expect(project.Status.Budget.PendingUsage).To(BeNil())
	})

	It("recovers an interrupted charge after its Stage source is removed through Project reconciliation", func() {
		ctx := context.Background()
		project, scope, record := settledStagePlannerFixture(ctx, "stage-settlement-recovery-")
		apiClient, err := client.NewWithWatch(cfg, client.Options{Scheme: k8sClient.Scheme()})
		Expect(err).NotTo(HaveOccurred())
		interrupted := interceptor.NewClient(apiClient, interceptor.Funcs{
			SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
				if s, ok := obj.(*tidev1.Stage); ok && s.Status.PlannerExecution != nil && s.Status.PlannerExecution.Settled {
					return fmt.Errorf("fixture interrupted source acknowledgement")
				}
				return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
			},
		})
		Expect(budget.RollUpPlannerUsage(ctx, interrupted, project, scope, pkgdispatch.Usage{CostUnknown: true}, record.ID)).NotTo(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		Expect(project.Status.Budget.PendingUsage).NotTo(BeNil())
		Expect(project.Status.Budget.CostSpentCents).To(Equal(int64(250)))
		// An operator strips the accounting finalizer; the charged source is gone.
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), scope)).To(Succeed())
		scope.Finalizers = nil
		Expect(k8sClient.Update(ctx, scope)).To(Succeed())
		Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, scope))).To(Succeed())
		Eventually(func() bool {
			return apierrors.IsNotFound(apiClient.Get(ctx, client.ObjectKeyFromObject(scope), &tidev1.Stage{}))
		}).Should(BeTrue())
		r := &ProjectReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), SettlementReader: apiClient}
		_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(project)})
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		Expect(project.Status.Budget.CostSpentCents).To(Equal(int64(250)), "recovery must retain the committed charge, never refund or repeat it")
		Expect(project.Status.Budget.PendingUsage).To(BeNil())
	})
})

// settledStagePlannerFixture creates a Stage Project and a protected Stage
// whose reserved planner attempt ended in an unknown state, ready to settle.
func settledStagePlannerFixture(ctx context.Context, prefix string) (*tidev1.Project, *tidev1.Stage, *tidev1.StagePlannerExecution) {
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{GenerateName: prefix, Namespace: "default", Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}}, Spec: tidev1.ProjectSpec{SchemaRevision: "v1alpha3", TopologyMode: tidev1.TopologyModeStages, TargetRepo: "https://example.invalid/repo.git", OutcomePrompt: "Deliver an outcome"}}
	Expect(k8sClient.Create(ctx, project)).To(Succeed())
	DeferCleanup(func() {
		var remaining tidev1.Project
		if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(project), &remaining); err == nil {
			remaining.Finalizers = nil
			Expect(k8sClient.Update(ctx, &remaining)).To(Succeed())
			Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, &remaining))).To(Succeed())
		}
	})
	scope := newStageSchemaFixture()
	scope.Spec.ProjectRef = tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	scope.Spec.ParentRef = scope.Spec.ProjectRef
	scope.Finalizers = []string{budget.StageAccountingFinalizer}
	Expect(k8sClient.Create(ctx, scope)).To(Succeed())
	DeferCleanup(func() {
		var remaining tidev1.Stage
		if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), &remaining); err == nil {
			remaining.Finalizers = nil
			Expect(k8sClient.Update(ctx, &remaining)).To(Succeed())
			Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, &remaining))).To(Succeed())
		}
	})
	input := tidev1.StageArtifactRef{Path: "input.json", Commit: strings.Repeat("a", 40), SHA256: strings.Repeat("b", 64), SourceUID: string(scope.UID)}
	record, err := stageadmission.NewPlannerExecution(scope, input, 1, 1, metav1.NewTime(time.Unix(1000, 0)))
	Expect(err).NotTo(HaveOccurred())
	record.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: record.RequestedAt}
	scope.Status.PlannerExecution = record
	Expect(k8sClient.Status().Update(ctx, scope)).To(Succeed())
	scope.Status.PlannerExecution.State = "Unknown"
	scope.Status.PlannerExecution.FinishedAt = &metav1.Time{Time: time.Unix(1001, 0)}
	Expect(k8sClient.Status().Update(ctx, scope)).To(Succeed())
	return project, scope, record
}
