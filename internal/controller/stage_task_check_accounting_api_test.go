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
	"strings"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var _ = Describe("Stage Task independent check accounting through the API", Label("envtest", "stage-task-check-accounting"), func() {
	It("recovers a lost committed check charge under the original Project Lease", func() {
		ctx := context.Background()
		captured := make([]map[string]any, 0, 2)
		for _, unknown := range []bool{false, true} {
			project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{GenerateName: "check-accounting-", Namespace: "default", Finalizers: []string{budget.ProjectAccountingFinalizer}, Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}}, Spec: tidev1.ProjectSpec{SchemaRevision: "v1alpha3", TopologyMode: tidev1.TopologyModeStages, TargetRepo: "https://example.invalid/repo.git", OutcomePrompt: "Deliver an outcome"}}
			Expect(k8sClient.Create(ctx, project)).To(Succeed())
			DeferCleanup(func() {
				Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
				project.Finalizers = nil
				Expect(k8sClient.Update(ctx, project)).To(Succeed())
				Expect(k8sClient.Delete(ctx, project)).To(Succeed())
			})
			task := stageTaskCheckSchemaFixture(ctx, &tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)})
			// The completed executor fixture supplies the prior 37-cent charge.
			// Only the independent check reservation/charge below is exercised.
			project.Status.Budget.CostSpentCents = 37
			Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
			task.Status.LoopStatus.CostCents = 37
			id := "tide-stage-check-" + strings.Repeat("f", 40)
			e := task.Status.StageExecution
			input := e.Input
			input.Path = "task-check-input.json"
			task.Status.StageCheckExecution = &tidev1.StageTaskCheckExecution{ID: id, JobName: id, OwnerUID: string(task.UID), Parent: *task.Spec.StageRef, ExecutorID: e.ID, ExecutorJobUID: e.JobUID, ExecutorInput: e.Input, Input: input, Attempt: 1, State: stageExecutionRequested, RequestedAt: metav1.NewTime(time.Now().UTC().Truncate(time.Second))}
			Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
			executor := task.Status.StageExecution.DeepCopy()
			lease, err := (stageadmission.AdmissionLeaseStore{Reader: k8sClient, Writer: k8sClient}).Acquire(ctx, project, "check-accounting-fixture")
			Expect(err).NotTo(HaveOccurred())
			Expect(lease.Run(ctx, func(ctx context.Context) error {
				admission := budget.StageTaskCheckReservationAdmission{Reader: k8sClient, Client: k8sClient, Store: budget.NewReservationStore(), Check: func(ctx context.Context, p *tidev1.Project, _ *tidev1.Task) error { return lease.CheckProject(ctx, p) }}
				reserved, err := admission.Reserve(ctx, task, 100)
				if err != nil {
					return err
				}
				task = reserved
				check := task.Status.StageCheckExecution
				check.DispatchStartedAt = &check.Reservation.ReservedAt
				Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
				check = task.Status.StageCheckExecution
				check.State, check.JobUID = stageExecutionRunning, "independent-fixture-job"
				Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
				check = task.Status.StageCheckExecution
				check.State, check.FinishedAt = stageExecutionCompleted, check.DispatchStartedAt.DeepCopy()
				output := check.Input
				output.Path, output.ExecutionID = "task-check-output.json", check.ID
				check.Output = &output
				if unknown {
					check.State, check.Output = stageExecutionUnknown, nil
				}
				Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
				lost := errors.New("lost committed independent check charge")
				fault := &stageTaskCleanupFaultClient{Client: k8sClient, lost: lost}
				usage := pkgdispatch.Usage{InputTokens: 3, OutputTokens: 2, EstimatedCostCents: 13}
				Expect(errors.Is(budget.RollUpTaskVerifierUsage(ctx, fault, project, task, usage, id), lost)).To(BeTrue())
				Expect(fault.charges).To(Equal(1))
				Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
				Expect(project.Status.Budget.PendingUsage).NotTo(BeNil())
				Expect(project.Status.Budget.PendingUsage.Lane).To(Equal("verifier"))
				Expect(lease.CheckProject(ctx, project)).To(Succeed())
				Expect(budget.FinishPendingUsage(ctx, k8sClient, k8sClient, project)).To(Succeed())
				Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
				for range 3 {
					Expect(budget.RollUpTaskVerifierUsage(ctx, k8sClient, project, task, usage, id)).To(Succeed())
				}
				return lease.Check(ctx)
			})).To(Succeed())
			charge, unknowns := int64(13), int64(0)
			if unknown {
				charge, unknowns = 100, 1
			}
			Expect(task.Status.StageExecution).To(Equal(executor))
			Expect(task.Status.StageCheckExecution.SettledCostCents).To(Equal(new(charge)))
			Expect(task.Status.LoopStatus.CostCents).To(Equal(37 + charge))
			Expect(project.Status.Budget.CostSpentCents).To(Equal(37 + charge))
			Expect(project.Status.Budget.TokensSpent).To(Equal(int64(5)))
			Expect(project.Status.Budget.UnknownCostDispatches).To(Equal(unknowns))
			Expect(project.Status.Budget.PendingUsage).To(BeNil())
			Expect(task.Status.Phase).To(BeEmpty())
			captured = append(captured, map[string]any{"project": project.DeepCopy(), "task": task.DeepCopy(), "unknownCost": unknown})
		}
		if path := os.Getenv("TIDE_CHECK_ACCOUNTING_CAPTURE"); path != "" {
			file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
			Expect(err).NotTo(HaveOccurred())
			defer func() { Expect(file.Close()).To(Succeed()) }()
			Expect(json.NewEncoder(file).Encode(map[string]any{"qualification": "real Kubernetes API and Project Lease; synthetic executor charge, Git refs and Job UIDs; no actual Job or acceptance", "cases": captured})).To(Succeed())
		}
	})
})
