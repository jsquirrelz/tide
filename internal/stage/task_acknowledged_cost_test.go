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

package stage

import (
	"context"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// Fake lists omit resourceVersion; supply a stable list snapshot for this
// fixture. Production uses direct API lists and their real pagination tokens.
type acknowledgedCostReader struct{ client.Client }

func (r acknowledgedCostReader) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	if err := r.Client.List(ctx, list, opts...); err != nil {
		return err
	}
	list.SetResourceVersion("fixture-list")
	return nil
}

func assertTaskAcknowledgedCosts(t *testing.T, repo *gogit.Repository, original, latest *tidev1.Task, input *TaskInput, lastRef plumbing.ReferenceName) {
	t.Helper()
	ctx := context.Background()
	saved, err := repo.Reference(lastRef, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"overlap", "unarchived", "deleted", "conflict", "missing cost", "pending", "Task changed", "Task added", "archive changed", "union bound", "unacknowledged archive", "deleting", "Task deleted", "Project changed"} {
		t.Run("acknowledged costs/"+scenario, func(t *testing.T) {
			t.Cleanup(func() {
				if err := repo.Storer.SetReference(saved); err != nil {
					t.Fatal(err)
				}
			})
			project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: original.Spec.ProjectRef.Name, Namespace: original.Namespace, UID: types.UID(original.Spec.ProjectRef.UID), ResourceVersion: "1"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
			task := latest.DeepCopy()
			if scenario == "conflict" {
				*task.Status.StageExecution.SettledCostCents++
			}
			if scenario == "unacknowledged archive" {
				task.Status.StageExecution.Settled = false
			}
			if scenario == "deleting" {
				task.DeletionTimestamp = new(metav1.Now())
				task.Finalizers = []string{"fixture-protection"}
			}
			if scenario == "missing cost" {
				task.Status.StageExecution.SettledCostCents = nil
			}
			if scenario == "pending" {
				project.Status.Budget.PendingUsage = &tidev1.PendingUsageSettlement{}
			}
			if scenario == "unarchived" || scenario == "union bound" {
				if err := repo.Storer.RemoveReference(lastRef); err != nil {
					t.Fatal(err)
				}
			}
			scheme := runtime.NewScheme()
			if err := tidev1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			objects := []client.Object{project}
			if scenario != "deleted" {
				objects = append(objects, task)
			}
			reader := acknowledgedCostReader{fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()}
			limit := 4
			if scenario == "union bound" {
				limit = 1
			}
			view, err := ReadTaskAcknowledgedCosts(ctx, reader, repo, project, limit)
			if scenario == "conflict" || scenario == "missing cost" || scenario == "pending" || scenario == "union bound" || scenario == "unacknowledged archive" {
				if err == nil || view != nil {
					t.Fatal("unsafe charge view accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, ancestor := range input.Ancestry {
				if cost, err := view.ExecutorCost(ancestor.Stage); err != nil || cost != 287 {
					t.Fatal("charge lost or counted twice", cost, err)
				}
			}
			switch scenario {
			case "Task deleted":
				if err := reader.Delete(ctx, task); err != nil {
					t.Fatal(err)
				}
			case "Project changed":
				project.Annotations = map[string]string{"changed": "yes"}
				if err := reader.Update(ctx, project); err != nil {
					t.Fatal(err)
				}
			case "Task changed":
				task.Annotations = map[string]string{"changed": "yes"}
				if err := reader.Update(ctx, task); err != nil {
					t.Fatal(err)
				}
			case "Task added":
				added := original.DeepCopy()
				added.Name = "additional"
				added.UID = "additional"
				added.ResourceVersion = ""
				added.Status.StageExecution = nil
				if err := reader.Create(ctx, added); err != nil {
					t.Fatal(err)
				}
			case "archive changed":
				if err := repo.Storer.RemoveReference(lastRef); err != nil {
					t.Fatal(err)
				}
			default:
				if err := view.Check(ctx, reader, repo); err != nil {
					t.Fatal(err)
				}
				return
			}
			if err := view.Check(ctx, reader, repo); err == nil {
				t.Fatal("changed charge sources accepted")
			}
		})
	}
}
