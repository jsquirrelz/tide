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
	"errors"
	"fmt"
	"testing"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

type inventoryTestReader struct {
	client.Reader
	stages                      []tidev1alpha3.StageList
	tasks                       []tidev1alpha3.TaskList
	stageCalls, taskCalls, gets int
	finalChange                 bool
	listError                   error
}

func (r *inventoryTestReader) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	r.gets++
	if err := r.Reader.Get(ctx, key, obj, opts...); err != nil {
		return err
	}
	if r.finalChange && r.gets == 2 {
		obj.SetResourceVersion("changed")
	}
	return nil
}

func (r *inventoryTestReader) List(_ context.Context, list client.ObjectList, opts ...client.ListOption) error {
	if r.listError != nil {
		return r.listError
	}
	options := &client.ListOptions{}
	for _, option := range opts {
		option.ApplyToList(options)
	}
	if options.Namespace != "default" || options.Limit != 128 {
		return fmt.Errorf("missing bounded namespaced list options")
	}
	switch out := list.(type) {
	case *tidev1alpha3.StageList:
		if r.stageCalls >= len(r.stages) {
			return errors.New("unexpected Stage page")
		}
		if r.stageCalls > 0 && options.Continue != r.stages[r.stageCalls-1].Continue {
			return errors.New("Stage continuation not forwarded")
		}
		*out = *r.stages[r.stageCalls].DeepCopy()
		r.stageCalls++
	case *tidev1alpha3.TaskList:
		if r.taskCalls >= len(r.tasks) {
			return errors.New("unexpected Task page")
		}
		*out = *r.tasks[r.taskCalls].DeepCopy()
		r.taskCalls++
	default:
		return errors.New("unexpected inventory list kind")
	}
	return nil
}

func inventoryFixture(t *testing.T) (*inventoryTestReader, *tidev1alpha3.Project) {
	t.Helper()
	project := &tidev1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "default", UID: "project-uid", ResourceVersion: "1"}, Spec: tidev1alpha3.ProjectSpec{TopologyMode: tidev1alpha3.TopologyModeStages}}
	stage := tidev1alpha3.Stage{ObjectMeta: metav1.ObjectMeta{Name: "stage", Namespace: "default", UID: "stage-uid", ResourceVersion: "2"}, Spec: tidev1alpha3.StageSpec{ProjectRef: projectScope(project)}}
	task := tidev1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: "default", UID: "task-uid", ResourceVersion: "3"}, Spec: tidev1alpha3.TaskSpec{ProjectRef: new(projectScope(project)), StageRef: &tidev1alpha3.TaskStageRef{Name: "stage", UID: "stage-uid", Revision: 1}}}
	scheme := runtime.NewScheme()
	if err := tidev1alpha3.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	reader := &inventoryTestReader{Reader: fake.NewClientBuilder().WithScheme(scheme).WithObjects(project).Build(), stages: []tidev1alpha3.StageList{{ListMeta: metav1.ListMeta{ResourceVersion: "10"}, Items: []tidev1alpha3.Stage{stage}}}, tasks: []tidev1alpha3.TaskList{{ListMeta: metav1.ListMeta{ResourceVersion: "20"}, Items: []tidev1alpha3.Task{task}}}}
	return reader, project
}

func TestReadProjectInventoryPaginatesAndRetainsHistory(t *testing.T) {
	t.Parallel()
	reader, project := inventoryFixture(t)
	retained := *reader.stages[0].Items[0].DeepCopy()
	retained.Name, retained.UID = "retained", "retained-uid"
	retained.Spec.ParentAdmission.Revision = 1
	reader.stages[0].Items[0].Spec.ParentAdmission.Revision = 2
	reader.stages[0].Continue = "page-2"
	reader.stages = append(reader.stages, tidev1alpha3.StageList{ListMeta: metav1.ListMeta{ResourceVersion: "10"}, Items: []tidev1alpha3.Stage{retained}})
	unrelated := retained.DeepCopy()
	unrelated.Spec.ProjectRef.UID = "other-project"
	reader.stages[1].Items = append(reader.stages[1].Items, *unrelated)
	got, err := ReadProjectInventory(context.Background(), reader, project)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Stages) != 2 || len(got.Tasks) != 1 || reader.stageCalls != 2 || reader.gets != 2 || got.Stages[1].Spec.ParentAdmission.Revision != 1 {
		t.Fatalf("incomplete inventory: %+v", got)
	}
}

func TestReadProjectInventoryRejectsInconsistentReads(t *testing.T) {
	t.Parallel()
	for _, failure := range []string{"list error", "Project changed", "stale Project", "missing list version", "changed page version", "repeated token", "duplicate member", "foreign namespace", "Project binding", "missing member UID", "record limit", "cross-kind duplicate UID"} {
		t.Run(failure, func(t *testing.T) {
			t.Parallel()
			reader, project := inventoryFixture(t)
			switch failure {
			case "list error":
				reader.listError = errors.New("API unavailable")
			case "Project changed":
				reader.finalChange = true
			case "stale Project":
				project.ResourceVersion = "stale"
			case "missing list version":
				reader.stages[0].ResourceVersion = ""
			case "changed page version":
				reader.stages[0].Continue = "next"
				reader.stages = append(reader.stages, tidev1alpha3.StageList{ListMeta: metav1.ListMeta{ResourceVersion: "different"}})
			case "repeated token":
				reader.stages[0].Continue = "next"
				reader.stages = append(reader.stages, tidev1alpha3.StageList{ListMeta: metav1.ListMeta{ResourceVersion: "10", Continue: "next"}})
			case "duplicate member":
				reader.stages[0].Items = append(reader.stages[0].Items, reader.stages[0].Items[0])
			case "foreign namespace":
				reader.stages[0].Items[0].Namespace = "foreign"
			case "Project binding":
				reader.stages[0].Items[0].Spec.ProjectRef.Name = "foreign"
			case "missing member UID":
				reader.stages[0].Items[0].UID = ""
			case "cross-kind duplicate UID":
				reader.tasks[0].Items[0].UID = reader.stages[0].Items[0].UID
			case "record limit":
				reader.stages[0].Items = make([]tidev1alpha3.Stage, 4097)
			}
			got, err := ReadProjectInventory(context.Background(), reader, project)
			if got != nil || err == nil {
				t.Fatalf("inconsistent read returned partial inventory: %+v %v", got, err)
			}
			requireObservationRace(t, err, failure == "Project changed" || failure == "stale Project")
		})
	}
}

func TestInventoryPaginationBoundsEmptyPages(t *testing.T) {
	t.Parallel()
	var pagination inventoryPagination
	for i := range 4096 {
		if err := pagination.next("1", fmt.Sprintf("next-%d", i), 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := pagination.next("1", "", 0); err == nil {
		t.Fatal("unbounded empty pagination accepted")
	}
}
