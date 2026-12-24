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
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

type reservationCostReader struct{ client.Client }

func (r reservationCostReader) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	if err := r.Client.List(ctx, list, opts...); err != nil {
		return err
	}
	list.SetResourceVersion("fixture-list")
	return nil
}

func TestStageTaskReservationAncestorCosts(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"durable", "duplicate", "larger memory", "deleting", "terminal", "unknown local", "other Project", "changed memory", "changed Task", "pending", "recovering", "missing input", "unprotected", "settled local", "nonexecutor local", "durable lane", "Job duplicate", "nested", "legacy ancestry"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "default", UID: "project-uid", ResourceVersion: "1", Finalizers: []string{budget.ProjectAccountingFinalizer}}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
			task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: "default", UID: "task-uid", ResourceVersion: "1", Finalizers: []string{budget.StageTaskAccountingFinalizer}}, Spec: tidev1.TaskSpec{StageRef: &tidev1.TaskStageRef{Name: "parent", UID: "parent-uid", Revision: 1, PlanDigest: strings.Repeat("b", 64), ChildKey: "work"}, ProjectRef: &tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}}}
			_, repo, input := stageTaskCleanupInput(t, task)
			if scenario == "nested" || scenario == "legacy ancestry" {
				input = reservationCostInputVariant(t, repo, task, input, scenario == "nested")
			}
			execution, err := stageadmission.NewTaskExecution(task, input, 1, metav1.NewTime(time.Unix(1000, 0)))
			if err != nil {
				t.Fatal(err)
			}
			execution.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: metav1.NewTime(time.Unix(1001, 0))}
			task.Status.StageExecution = execution
			store := budget.NewReservationStore()
			want := int64(250)
			switch scenario {
			case "duplicate", "changed memory":
				store.ReserveForProject(project, execution.ID, 250)
			case "nonexecutor local":
				store.ReserveNonExecutorForProject(project, "planner", 500)
			case "durable lane":
				store.ReserveNonExecutorForProject(project, execution.ID, 500)
				want = 500
			case "Job duplicate":
				execution.State = "Running"
				execution.DispatchStartedAt = new(metav1.NewTime(time.Unix(1001, 0)))
				execution.JobUID = "job-uid"
			case "larger memory":
				store.ReserveForProject(project, execution.ID, 500)
				want = 500
			case "unknown local":
				store.ReserveForProject(project, "unattributed", 50)
			case "other Project":
				other := project.DeepCopy()
				other.UID = "other"
				store.ReserveForProject(other, "unattributed", 50)
			case "deleting":
				task.DeletionTimestamp = new(metav1.Now())
			case "terminal", "settled local":
				execution.State = "Unknown"
				execution.FinishedAt = new(metav1.NewTime(time.Unix(1002, 0)))
				if scenario == "settled local" {
					execution.Settled = true
					execution.SettledCostCents = new(int64(250))
					store.ReserveForProject(project, execution.ID, 250)
					want = 0
				}
			case "pending":
				project.Status.Budget.PendingUsage = &tidev1.PendingUsageSettlement{}
			case "recovering":
				store = budget.NewRecoveringReservationStore()
			case "missing input":
				execution.Input.Commit = strings.Repeat("0", 40)
			case "unprotected":
				task.Finalizers = nil
			}
			scheme := runtime.NewScheme()
			for _, add := range []func(*runtime.Scheme) error{tidev1.AddToScheme, batchv1.AddToScheme} {
				if err := add(scheme); err != nil {
					t.Fatal(err)
				}
			}
			objects := []client.Object{project, task}
			if scenario == "Job duplicate" {
				objects = append(objects, &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: execution.JobName, Namespace: task.Namespace, UID: "job-uid", Labels: map[string]string{"tideproject.k8s/project-uid": string(project.UID), "tideproject.k8s/task-uid": string(task.UID), "tideproject.k8s/role": "executor", "tideproject.k8s/attempt": "1", "tideproject.k8s/estimated-cost": "250"}, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(task, tidev1.GroupVersion.WithKind("Task"))}}})
			}
			reader := reservationCostReader{fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()}
			view, err := budget.ReadStageTaskExecutorReservations(ctx, reader, repo, store, project)
			if scenario == "unknown local" || scenario == "pending" || scenario == "recovering" || scenario == "missing input" || scenario == "unprotected" || scenario == "legacy ancestry" {
				if err == nil || view != nil {
					t.Fatal("unsafe reservation view accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			parent := tidev1.ScopeRef{Kind: "Stage", Name: "parent", UID: "parent-uid"}
			if got, err := view.ReservedCents(parent); err != nil || got != want {
				t.Fatal("wrong original-ancestor reservation", got, err)
			}
			if got, err := view.ReservedCents(tidev1.ScopeRef{Kind: "Stage", Name: "other", UID: "other"}); err != nil || got != 0 {
				t.Fatal("unrelated Stage charged", got, err)
			}
			if scenario == "nested" {
				if got, err := view.ReservedCents(tidev1.ScopeRef{Kind: "Stage", Name: "root", UID: "root-uid"}); err != nil || got != want {
					t.Fatal("root ancestor lost reservation", got, err)
				}
			}
			parent.Name = "reused-name"
			if scenario != "settled local" {
				if _, err := view.ReservedCents(parent); err == nil {
					t.Fatal("ancestor identity mismatch accepted")
				}
			}
			if err := view.Check(ctx, reader, repo, store); err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "changed memory":
				store.ReserveForProject(project, execution.ID, 251)
			case "changed Task":
				task.Annotations = map[string]string{"changed": "true"}
				if err := reader.Update(ctx, task); err != nil {
					t.Fatal(err)
				}
			default:
				if scenario == "durable" || scenario == "nested" {
					assertStageTaskExecutorHeadroom(t, reader, repo, store, project, task)
				}
				return
			}
			if err := view.Check(ctx, reader, repo, store); err == nil {
				t.Fatal("changed reservation source accepted")
			}
		})
	}
}

func reservationCostInputVariant(t *testing.T, repo *gogit.Repository, task *tidev1.Task, ref tidev1.StageArtifactRef, nested bool) tidev1.StageArtifactRef {
	t.Helper()
	ctx := context.Background()
	input, err := stageadmission.ReadTaskInputArtifact(ctx, repo, tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}, ref)
	if err != nil {
		t.Fatal(err)
	}
	if nested {
		root := tidev1.ScopeRef{Kind: "Stage", Name: "root", UID: "root-uid"}
		leaf := input.Ancestry[0]
		leaf.Parent = root
		input.Ancestry = []stageadmission.TaskInputAncestor{{Stage: root, Parent: *task.Spec.ProjectRef}, leaf}
	} else {
		input.Version = 1
		input.Ancestry = nil
	}
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	api := fake.NewClientBuilder().WithScheme(scheme).WithObjects(task).Build()
	ref, err = (stageadmission.TaskInputWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task, *stageadmission.TaskInput) error { return nil }}).Persist(ctx, task, input)
	if err != nil {
		t.Fatal(err)
	}
	return ref
}
