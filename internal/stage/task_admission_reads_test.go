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
	"testing"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Counts actual API calls in the sealed, nested two-Task fixture. A fault is
// injected only after both namespace inventories have been read, so the cases
// discriminate the final fresh object fences from initial identity checks.
type taskAdmissionReadCounter struct {
	client.Reader
	gets, stageLists, taskLists int
	postInventoryTargetGets     int
	target                      client.Object
	fault                       string
	hits                        int
}

var errTaskAdmissionFenceRead = errors.New("interrupted final Task admission read")

func (r *taskAdmissionReadCounter) List(ctx context.Context, out client.ObjectList, opts ...client.ListOption) error {
	switch out.(type) {
	case *tidev1.StageList:
		r.stageLists++
	case *tidev1.TaskList:
		r.taskLists++
	}
	return r.Reader.List(ctx, out, opts...)
}

func (r *taskAdmissionReadCounter) Get(ctx context.Context, key client.ObjectKey, out client.Object, opts ...client.GetOption) error {
	r.gets++
	if err := r.Reader.Get(ctx, key, out, opts...); err != nil {
		return err
	}
	if r.target == nil || r.stageLists == 0 || r.taskLists == 0 || key != client.ObjectKeyFromObject(r.target) || out.GetUID() != r.target.GetUID() {
		return nil
	}
	r.postInventoryTargetGets++
	if _, project := out.(*tidev1.Project); project && r.postInventoryTargetGets == 1 {
		// Let ReadProjectInventory finish its own Project check. The next
		// read is the admission fence after Git content validation.
		return nil
	}
	if (r.fault == "late version" || r.fault == "late deletion") && r.postInventoryTargetGets == 1 {
		return nil
	}
	r.hits++
	switch r.fault {
	case "read error":
		return errTaskAdmissionFenceRead
	case "replacement":
		out.SetUID(types.UID("replacement"))
	case "version", "late version":
		out.SetResourceVersion("changed")
	case "deleting", "late deletion":
		now := metav1.Now()
		out.SetDeletionTimestamp(&now)
	}
	return nil
}

func assertTaskAdmissionReadBoundaries(t *testing.T, reader client.Reader, repo *gogit.Repository, task *tidev1.Task, stages []*tidev1.Stage, tasks []*tidev1.Task, provider dispatch.ProviderSpec, image string, caps dispatch.Caps) {
	t.Helper()
	checks := []struct {
		name    string
		maxGets int
		read    func(context.Context, client.Reader) error
	}{
		{"containing admission", 13, func(ctx context.Context, r client.Reader) error {
			return VerifyTaskContainingAdmission(ctx, r, repo, task)
		}},
		{"executor input", 24, func(ctx context.Context, r client.Reader) error {
			_, err := NewTaskExecutorInput(ctx, r, repo, task, provider, image, caps)
			return err
		}},
		{"execution input", 20, func(ctx context.Context, r client.Reader) error {
			_, err := NewTaskInput(ctx, r, repo, task, provider, image, caps)
			return err
		}},
	}
	t.Run("bounded admission reads", func(t *testing.T) {
		for _, check := range checks {
			t.Run(check.name, func(t *testing.T) {
				r := &taskAdmissionReadCounter{Reader: reader}
				if err := check.read(context.Background(), r); err != nil {
					t.Fatal(err)
				}
				t.Logf("admission reads: gets=%d StageLists=%d TaskLists=%d", r.gets, r.stageLists, r.taskLists)
				if r.stageLists != 1 || r.taskLists != 1 {
					t.Fatalf("one validation rescanned complete namespace inventories: Stage=%d Task=%d", r.stageLists, r.taskLists)
				}
				if r.gets > check.maxGets {
					t.Fatalf("nested admission exceeded its measured read budget: %d Gets > %d", r.gets, check.maxGets)
				}
				// Reusing a context must never reuse API observations from a
				// previous validation boundary, even for the identical Task.
				ctx := context.Background()
				r = &taskAdmissionReadCounter{Reader: reader}
				if err := check.read(ctx, r); err != nil {
					t.Fatal(err)
				}
				r.target, r.fault = task, "read error"
				if err := check.read(ctx, r); !errors.Is(err, errTaskAdmissionFenceRead) || r.hits == 0 {
					t.Fatal("prior validation survived a new authoritative read failure", err)
				}
			})
		}
	})
	t.Run("sibling changes after containing admission", func(t *testing.T) {
		for _, sibling := range tasks {
			if sibling.UID == task.UID {
				continue
			}
			for _, fault := range []string{"late version", "late deletion"} {
				r := &taskAdmissionReadCounter{Reader: reader, target: sibling, fault: fault}
				_, err := NewTaskExecutorInput(context.Background(), r, repo, task, provider, image, caps)
				if err == nil || r.hits == 0 {
					t.Fatal("executor missed a change at the final sibling fence", fault, err)
				}
			}
			return
		}
		t.Fatal("fixture lacks a sibling")
	})
	t.Run("fresh admission fences", func(t *testing.T) {
		objects := []client.Object{task}
		var project tidev1.Project
		if err := reader.Get(context.Background(), client.ObjectKey{Namespace: task.Namespace, Name: task.Spec.ProjectRef.Name}, &project); err != nil {
			t.Fatal(err)
		}
		objects = append(objects, &project)
		for _, stage := range stages {
			objects = append(objects, stage)
		}
		for _, sibling := range tasks {
			if sibling.UID != task.UID {
				objects = append(objects, sibling)
			}
		}
		for _, check := range checks {
			for _, object := range objects {
				for _, fault := range []string{"read error", "replacement", "version", "deleting"} {
					t.Run(check.name+"/"+object.GetName()+"/"+fault, func(t *testing.T) {
						r := &taskAdmissionReadCounter{Reader: reader, target: object, fault: fault}
						err := check.read(context.Background(), r)
						if err == nil || r.hits == 0 {
							t.Fatal("final authoritative read failed to reject changed membership", err, r.hits)
						}
						if fault == "read error" && !errors.Is(err, errTaskAdmissionFenceRead) {
							t.Fatal("final read error was lost", err)
						}
					})
				}
			}
		}
	})
}
