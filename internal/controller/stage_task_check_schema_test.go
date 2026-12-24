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
	"strings"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var _ = Describe("Stage Task independent check receipt schema", Label("envtest", "stage-task-check-schema"), func() {
	It("retains independent identity and exact costs through ordered durable writes", func() {
		ctx := context.Background()
		task := stageTaskCheckSchemaFixture(ctx, &tidev1.ScopeRef{Kind: "Project", Name: "project", UID: "project-uid"})
		stamp, input, id := task.Status.StageExecution.RequestedAt, task.Status.StageExecution.Input, task.Status.StageExecution.ID
		executor := task.Status.StageExecution.DeepCopy()
		checkID := "tide-stage-check-" + strings.Repeat("e", 40)
		checkInput := input
		checkInput.Path = "task-check-input.json"
		check := &tidev1.StageTaskCheckExecution{ID: checkID, JobName: checkID, OwnerUID: string(task.UID), Parent: *task.Spec.StageRef, ExecutorID: id, ExecutorJobUID: executor.JobUID, ExecutorInput: input, Input: checkInput, Attempt: 1, State: stageExecutionRequested, RequestedAt: stamp}
		assertStageTaskCheckSchemaRejects(ctx, task, check, []string{"first attempt", "first terminal", "foreign executor", "foreign executor input", "unsettled executor"})
		task.Status.StageCheckExecution = check
		Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
		assertStageTaskCheckSchemaRejects(ctx, task, check, []string{"erase", "foreign executor", "foreign executor input", "foreign parent", "reused Job", "early cost"})
		check = task.Status.StageCheckExecution
		check.Reservation = &tidev1.StagePlannerReservation{Cents: 100, ReservedAt: stamp}
		Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
		check = task.Status.StageCheckExecution
		check.DispatchStartedAt = &stamp
		Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
		check = task.Status.StageCheckExecution
		check.State, check.JobUID = stageExecutionRunning, "independent-check-job"
		Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
		check = task.Status.StageCheckExecution
		check.State, check.FinishedAt = stageExecutionUnknown, &stamp
		Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
		assertStageTaskCheckSchemaRejects(ctx, task, check, []string{"ack without cost"})
		check = task.Status.StageCheckExecution
		check.Settled, check.SettledCostCents = true, new(int64(100))
		Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
		assertStageTaskCheckSchemaRejects(ctx, task, check, []string{"erase", "changed cost", "rewind", "foreign executor"})
		Expect(task.Status.StageExecution).To(Equal(executor))
		Expect(task.Status.Phase).To(BeEmpty())
	})
})

func assertStageTaskCheckSchemaRejects(ctx context.Context, task *tidev1.Task, check *tidev1.StageTaskCheckExecution, faults []string) {
	for _, fault := range faults {
		invalid := task.DeepCopy()
		invalid.Status.StageCheckExecution = check.DeepCopy()
		e := invalid.Status.StageCheckExecution
		switch fault {
		case "first attempt":
			e.Attempt++
		case "first terminal":
			e.State, e.FinishedAt = stageExecutionUnknown, &e.RequestedAt
		case "foreign executor":
			e.ExecutorID = "tide-stage-task-" + strings.Repeat("f", 40)
		case "foreign executor input":
			e.ExecutorInput.SHA256 = strings.Repeat("f", 64)
		case "unsettled executor":
			invalid.Status.StageExecution.Settled = false
			invalid.Status.StageExecution.SettledCostCents = nil
		case "foreign parent":
			e.Parent.Name = "other"
		case "reused Job":
			e.State, e.JobUID = stageExecutionRunning, e.ExecutorJobUID
			e.Reservation = &tidev1.StagePlannerReservation{Cents: 100, ReservedAt: e.RequestedAt}
			e.DispatchStartedAt = &e.RequestedAt
		case "erase":
			invalid.Status.StageCheckExecution = nil
		case "early cost", "changed cost":
			e.SettledCostCents = new(int64(101))
		case "ack without cost":
			e.Settled = true
		case "rewind":
			e.Settled, e.SettledCostCents = false, nil
		}
		Expect(k8sClient.Status().Update(ctx, invalid)).NotTo(Succeed(), fault)
	}
}

func stageTaskCheckSchemaFixture(ctx context.Context, project *tidev1.ScopeRef) *tidev1.Task {
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{GenerateName: "task-check-schema-", Namespace: "default", Finalizers: []string{budget.StageTaskAccountingFinalizer}, Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}}, Spec: tidev1.TaskSpec{ProjectRef: project, StageRef: &tidev1.TaskStageRef{Name: "parent", UID: "parent-uid", Revision: 1, PlanDigest: strings.Repeat("a", 64), ChildKey: "work"}, PromptPath: "prompts/work.json", FilesTouched: []string{"main.go"}, DeclaredOutputPaths: []string{"out.txt"}}}
	Expect(k8sClient.Create(ctx, task)).To(Succeed())
	DeferCleanup(func() {
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
		task.Finalizers = nil
		Expect(k8sClient.Update(ctx, task)).To(Succeed())
		Expect(k8sClient.Delete(ctx, task)).To(Succeed())
	})
	stamp := metav1.NewTime(time.Unix(1000, 0))
	input := tidev1.StageArtifactRef{Path: "task-input.json", Commit: strings.Repeat("b", 40), SHA256: strings.Repeat("c", 64), SourceUID: string(task.UID)}
	id := "tide-stage-task-" + strings.Repeat("d", 40)
	task.Status.StageExecution = &tidev1.StageTaskExecution{ID: id, JobName: id, OwnerUID: string(task.UID), Parent: *task.Spec.StageRef, Input: input, Attempt: 1, State: stageExecutionRequested, RequestedAt: stamp}
	Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
	task.Status.StageExecution.Reservation = &tidev1.StagePlannerReservation{Cents: 100, ReservedAt: stamp}
	Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
	task.Status.StageExecution.DispatchStartedAt = &stamp
	Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
	task.Status.StageExecution.State, task.Status.StageExecution.JobUID = stageExecutionRunning, "executor-job"
	Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
	task.Status.StageExecution.State, task.Status.StageExecution.FinishedAt = stageExecutionCompleted, &stamp
	output := input
	output.Path, output.ExecutionID = "task-output.json", id
	task.Status.StageExecution.Output = &output
	Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
	task.Status.StageExecution.Settled, task.Status.StageExecution.SettledCostCents = true, new(int64(37))
	Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
	return task
}
