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
	"os"
	"path/filepath"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

type stageTaskCheckDeletionFixture struct {
	api     client.WithWatch
	repo    *gogit.Repository
	task    *tidev1.Task
	project *tidev1.Project
	r       *TaskReconciler
}

// The fixture retains actual immutable Git receipts but supplies its executor
// output and charges synthetically. Cleanup has no parent, worker or inference.
func newStageTaskCheckDeletionFixture(t taskCleanupFixtureTB, modes ...string) *stageTaskCheckDeletionFixture {
	return newStageTaskCheckCompletionFixture(t, true, modes...)
}

func newStageTaskCheckCompletionFixture(t taskCleanupFixtureTB, deleting bool, modes ...string) *stageTaskCheckDeletionFixture {
	t.Helper()
	ctx := context.Background()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{tidev1.AddToScheme, batchv1.AddToScheme, corev1.AddToScheme, coordinationv1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "work", Namespace: "default", UID: "task-fixture", Finalizers: []string{budget.StageTaskAccountingFinalizer}},
		Spec: tidev1.TaskSpec{ProjectRef: &tidev1.ScopeRef{Kind: "Project", Name: "project", UID: "project-fixture"}, StageRef: &tidev1.TaskStageRef{Name: "removed-parent", UID: "stage-fixture", Revision: 1, PlanDigest: strings.Repeat("a", 64), ChildKey: "work"}, FilesTouched: []string{"fixture.txt"}, Verification: tidev1.VerificationSpec{GateCommand: "test -f fixture.txt"}}}
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: task.Namespace, UID: "project-fixture", Finalizers: []string{budget.ProjectAccountingFinalizer}}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}, Status: tidev1.ProjectStatus{Budget: tidev1.BudgetStatus{CostSpentCents: 37}}}
	root, repo, ref := stageTaskCleanupInput(t, task, 3)
	api := fake.NewClientBuilder().WithScheme(scheme).WithInterceptorFuncs(stageDeletionTestInterceptors()).WithStatusSubresource(task, project, &batchv1.Job{}).WithObjects(task, project).Build()
	if err := api.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
		t.Fatal(err)
	}
	e, err := stageadmission.NewTaskExecution(task, ref, 1, metav1.NewTime(time.Unix(1000, 0).UTC()))
	if err != nil {
		t.Fatal(err)
	}
	e.Reservation = &tidev1.StagePlannerReservation{Cents: 100, ReservedAt: metav1.NewTime(time.Unix(1001, 0).UTC())}
	e.DispatchStartedAt = new(metav1.NewTime(time.Unix(1002, 0).UTC()))
	e.JobUID, e.State = "original-executor-fixture", stageExecutionRunning
	task.Status.StageExecution = e
	if err := api.Status().Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	input, err := stageadmission.ReadTaskExecutionInput(ctx, repo, task)
	if err != nil {
		t.Fatal(err)
	}
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(task.UID), AttemptID: e.ID, TerminalReason: dispatch.TerminalReasonCompleted, CompletedAt: time.Unix(1003, 0).UTC(), Git: &dispatch.GitOutput{HeadSHA: input.BaseCommit}, Usage: dispatch.Usage{EstimatedCostCents: 37}}
	output, err := (stageadmission.TaskOutputWriter{Repository: repo, Task: task, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(context.Context) error { return nil }}).Persist(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	e.Output, e.State, e.FinishedAt = output, stageExecutionCompleted, new(metav1.NewTime(out.CompletedAt))
	e.Settled, e.SettledCostCents = true, new(int64(37))
	task.Status.StageExecution = e
	task.Status.LoopStatus.CostCents = 37
	if err := api.Status().Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	if _, err := (stageadmission.TaskSettlementWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task) error { return nil }}).Persist(ctx, task); err != nil {
		t.Fatal(err)
	}
	checkInput, err := stageadmission.NewTaskCheckInput(ctx, repo, task, input.BaseCommit, input.Provider, input.Image, input.Caps)
	if err != nil {
		t.Fatal(err)
	}
	task, err = (stageadmission.TaskCheckIntentWriter{Reader: api, Status: api.Status(), Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task, *stageadmission.TaskCheckInput) error { return nil }}).Ensure(ctx, task, checkInput, 1, metav1.NewTime(time.Unix(1004, 0).UTC()))
	if err != nil {
		t.Fatal(err)
	}
	check := task.Status.StageCheckExecution
	check.Reservation = &tidev1.StagePlannerReservation{Cents: 100, ReservedAt: metav1.NewTime(time.Unix(1005, 0).UTC())}
	check.DispatchStartedAt = new(metav1.NewTime(time.Unix(1006, 0).UTC()))
	check.State, check.FinishedAt = stageExecutionUnknown, new(metav1.NewTime(time.Unix(1007, 0).UTC()))
	check.Settled, check.SettledCostCents = true, new(int64(100))
	task.Status.LoopStatus.CostCents = 137
	mode := "archived"
	if len(modes) == 1 {
		mode = modes[0]
	}
	if mode != "archived" {
		check.State, check.FinishedAt = stageExecutionRequested, nil
		check.Settled, check.SettledCostCents = false, nil
		task.Status.LoopStatus.CostCents = 37
		if mode == "unreserved" || mode == "unstarted" {
			check.DispatchStartedAt = nil
		}
		if mode == "unreserved" {
			check.Reservation = nil
		}
		if mode == "retained output" || mode == "published output" || mode == "runtime output" {
			check.State, check.JobUID = stageExecutionRunning, "independent-check-fixture"
		}
	}
	if err := api.Status().Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	if mode == "retained output" || mode == "published output" || mode == "runtime output" || mode == "unbound runtime output" {
		retainStageTaskDeletionCheckOutput(t, api, repo, task, checkInput, root, mode)
	}
	if mode == "unbound runtime output" {
		job := suspendedStageTaskCheckTestJob(task)
		job.UID = "independent-check-fixture"
		job.Labels["tideproject.k8s/estimated-cost"] = "100"
		job.Spec.Suspend = new(false)
		job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobSuccessCriteriaMet, Status: corev1.ConditionTrue}, {Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
		if err := api.Create(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	if mode == "archived" {
		if _, err := (stageadmission.TaskCheckSettlementWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task) error { return nil }}).Persist(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	if err := api.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
		t.Fatal(err)
	}
	project.Status.Budget.CostSpentCents = task.Status.LoopStatus.CostCents
	if err := api.Status().Update(ctx, project); err != nil {
		t.Fatal(err)
	}
	if deleting {
		if err := api.Delete(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	if err := api.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
		t.Fatal(err)
	}
	r := &TaskReconciler{Client: api, StageWorkspaceRoot: root, Deps: TaskReconcilerDeps{CompletionReader: api, Reservations: budget.NewReservationStore()}}
	return &stageTaskCheckDeletionFixture{api: api, repo: repo, task: task, project: project, r: r}
}

func retainStageTaskDeletionCheckOutput(t taskCleanupFixtureTB, api client.Client, repo *gogit.Repository, task *tidev1.Task, input *stageadmission.TaskCheckInput, root, mode string) {
	t.Helper()
	ctx := context.Background()
	e := task.Status.StageCheckExecution
	in, err := input.Envelope(e)
	if err != nil {
		t.Fatal(err)
	}
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(task.UID), LoopRunID: string(task.UID), AttemptID: e.ID, TerminalReason: dispatch.TerminalReasonCompleted, CompletedAt: time.Unix(1007, 0).UTC(), Usage: dispatch.Usage{EstimatedCostCents: 13}, Git: &dispatch.GitOutput{HeadSHA: input.BaseCommit}, Verdict: &dispatch.GateDecision{Verdict: dispatch.VerdictApproved}, StageTaskCheck: &dispatch.StageTaskCheckResult{StageTaskCheckContext: *in.StageTaskCheck, JobUID: "independent-check-fixture", CheckedCommit: input.BaseCommit, Commands: []dispatch.StageTaskCommandResult{{Command: "test -f fixture.txt"}}}}
	bindFixtureInvocations(out.StageTaskCheck)
	if mode == "runtime output" || mode == "unbound runtime output" {
		raw, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, task.Spec.ProjectRef.UID, "workspace", "envelopes", e.ID, "out.json")
		if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return
	}
	ref, err := (stageadmission.TaskCheckOutputWriter{Repository: repo, Task: task, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(context.Context) error { return nil }}).Persist(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	if mode == "published output" {
		e.Output, e.State, e.FinishedAt = ref, stageExecutionCompleted, new(metav1.NewTime(out.CompletedAt))
		if err := api.Status().Update(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
}
