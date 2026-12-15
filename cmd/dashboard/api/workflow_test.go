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

package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	stageadmission "github.com/jsquirrelz/tide/internal/stage"

	"github.com/go-chi/chi/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestWorkflowExpandedEdgesCarryImmutableTaskIdentity(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = tidev1.AddToScheme(scheme)
	p := newProject("root", "ns", "Running")
	p.UID = "root-uid"
	ms := newMilestone("m", "ns", "root", "Running")
	ms.UID = "m-uid"
	ph := &tidev1.Phase{ObjectMeta: metav1.ObjectMeta{Name: "ph", Namespace: "ns", UID: "ph-uid"}, Spec: tidev1.PhaseSpec{MilestoneRef: "m"}}
	plan := newPlan("plan", "ns", "ph", "Running")
	plan.UID = "plan-uid"
	a := newTaskCRD("a", "ns", "plan", "Succeeded", nil, 1)
	a.UID = "a-uid"
	b := newTaskCRD("b", "ns", "plan", "Pending", []string{"a"}, 1)
	b.UID = "b-uid"
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(p, ms, ph, plan, a, b).Build()
	h := DispatchesHandler{Client: c, JobsReader: c}
	router := chi.NewRouter()
	router.Get("/projects/{name}/workflow", h.GetWorkflow)
	for _, uid := range []string{"root-uid", "old-project"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/projects/root/workflow?namespace=ns&projectUid="+uid, nil))
		if uid == "old-project" {
			if w.Code != 409 {
				t.Fatalf("replacement status=%d", w.Code)
			}
			continue
		}
		if w.Code != 200 {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
		var graph workflowSnapshot
		if err := json.Unmarshal(w.Body.Bytes(), &graph); err != nil {
			t.Fatal(err)
		}
		if graph.ProjectUID != uid || len(graph.Edges) != 1 || graph.Edges[0].FromUID != "a-uid" || graph.Edges[0].ToUID != "b-uid" || len(graph.Waves) != 2 || graph.Waves[1][0] != "b-uid" {
			t.Fatalf("invalid UID topology: %+v", graph)
		}
	}
}

func nativeWorkflowFixture(t *testing.T) (*tidev1.Project, *tidev1.Stage, *tidev1.Task, *tidev1.Task) {
	t.Helper()
	p := newProject("root", "ns", "")
	p.UID, p.Generation = "root-uid", 1
	p.Spec.TopologyMode = tidev1.TopologyModeStages
	rootKey := tidev1.StageRevisionKey{Revision: 1, PlanDigest: strings.Repeat("a", 64)}
	taskKey := tidev1.StageRevisionKey{Revision: 7, PlanDigest: strings.Repeat("b", 64)}
	p.Status.StageRootPending = &tidev1.StageAdmissionRecord{Key: rootKey, ChildMode: "stages"}
	root, err := stageadmission.BuildPendingStage(p, p, rootKey, stageadmission.ManifestChild[stageadmission.StageProposal]{ChildKey: "root", Spec: &stageadmission.StageProposal{Title: "Root", Goal: "Deliver", Plan: &tidev1.StagePlanBinding{Revision: taskKey.Revision, Digest: taskKey.PlanDigest, ChildMode: "tasks"}}})
	if err != nil {
		t.Fatal(err)
	}
	root.UID, root.Generation = "stage-uid", 1
	root.Status.PendingRevision = &tidev1.StageAdmissionRecord{Key: taskKey, ChildMode: "tasks"}
	build := func(key, uid string) *tidev1.Task {
		child, buildErr := stageadmission.BuildPendingTask(p, root, taskKey, stageadmission.ManifestChild[stageadmission.TaskProposal]{ChildKey: key, Spec: &stageadmission.TaskProposal{PromptPath: "tasks/" + key + ".md"}})
		if buildErr != nil {
			t.Fatal(buildErr)
		}
		child.UID, child.Generation = types.UID(uid), 1
		return child
	}
	first, second := build("first", "first-uid"), build("second", "second-uid")
	first.Status.StageExecution = &tidev1.StageTaskExecution{Attempt: 2, State: "Completed"}
	first.Status.Conditions = []metav1.Condition{{Type: "StageReady", Status: metav1.ConditionTrue, Reason: "TaskAccepted", ObservedGeneration: 1}}
	second.Status.StageExecution = &tidev1.StageTaskExecution{Attempt: 1, State: "Running"}
	second.Spec.ExecutionDependencies = []tidev1.StagePrerequisite{{Target: tidev1.ScopeRef{Kind: "Task", Name: first.Name, UID: string(first.UID)}, Revision: taskKey.Revision, Evidence: "accepted"}}
	return p, root, first, second
}

func TestWorkflowNativeTaskStateAndExecutionWaves(t *testing.T) {
	p, root, first, second := nativeWorkflowFixture(t)
	scheme := runtime.NewScheme()
	_ = tidev1.AddToScheme(scheme)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(p, root, first, second).Build()
	h := DispatchesHandler{Client: c, JobsReader: stageArtifactFixtureClient{c}}
	router := chi.NewRouter()
	router.Get("/projects/{name}/workflow", h.GetWorkflow)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/projects/root/workflow?namespace=ns&projectUid=root-uid", nil))
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var graph workflowSnapshot
	if err := json.Unmarshal(w.Body.Bytes(), &graph); err != nil {
		t.Fatal(err)
	}
	for _, task := range graph.Tasks {
		if task.UID == string(first.UID) && (task.State != "Accepted" || task.Attempt != 2) {
			t.Fatalf("accepted native Task projected as %+v", task)
		}
		if task.UID == string(second.UID) && (task.State != "ExecutionRunning" || task.Attempt != 1) {
			t.Fatalf("running native Task projected as %+v", task)
		}
	}
	if len(graph.Tasks) != 2 || len(graph.Edges) != 1 || graph.Edges[0].FromUID != string(first.UID) || graph.Edges[0].ToUID != string(second.UID) || len(graph.Waves) != 2 || graph.Waves[1][0] != string(second.UID) {
		t.Fatalf("native execution dependency lost: %+v", graph)
	}
}

func TestWorkflowNativeHistoryAndReadFences(t *testing.T) {
	for _, scenario := range []string{"history", "future revision", "replaced target", "final Task changed", "one status change", "replacement during read", "stale accepted condition", "empty Project"} {
		t.Run(scenario, func(t *testing.T) {
			p, root, first, second := nativeWorkflowFixture(t)
			objects := []client.Object{p, root, first, second}
			want := 200
			switch scenario {
			case "history":
				old := first.DeepCopy()
				old.Name, old.UID = "old-task", "old-task-uid"
				old.Spec.StageRef.Revision--
				objects = append(objects, old)
			case "future revision":
				second.Spec.StageRef.Revision++
				want = 422
			case "replaced target":
				second.Spec.ExecutionDependencies[0].Target.UID = "replaced"
				want = 422
			case "final Task changed", "replacement during read":
				want = 409
			case "stale accepted condition":
				first.Generation++
				first.Status.Phase = "Succeeded"
			case "empty Project":
				p.Status.StageRootPending = nil
				objects = []client.Object{p}
			}
			scheme := runtime.NewScheme()
			_ = tidev1.AddToScheme(scheme)
			base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()
			reads := 0
			c := interceptor.NewClient(base, interceptor.Funcs{Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if err := c.Get(ctx, key, obj, opts...); err != nil {
					return err
				}
				if scenario == "final Task changed" && obj.GetUID() == first.UID {
					obj.SetResourceVersion("changed")
				}
				if obj.GetUID() == first.UID {
					reads++
					if reads == 1 && scenario == "replacement during read" {
						obj.SetUID("replacement")
					}
					if reads == 1 && scenario == "one status change" {
						obj.SetLabels(map[string]string{"updated": "true"})
						return c.Update(ctx, obj)
					}
				}
				return nil
			}})
			h := DispatchesHandler{Client: c, JobsReader: stageArtifactFixtureClient{c}}
			router := chi.NewRouter()
			router.Get("/projects/{name}/workflow", h.GetWorkflow)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest("GET", "/projects/root/workflow?namespace=ns&projectUid=root-uid", nil))
			if scenario == "one status change" && reads != 2 || scenario == "replacement during read" && reads != 1 || reads > 3 {
				t.Fatalf("unexpected Task fence count %d", reads)
			}
			if w.Code != want {
				t.Fatalf("status=%d want=%d body=%s", w.Code, want, w.Body.String())
			}
			if want != 200 {
				if strings.Contains(w.Body.String(), "\"tasks\"") {
					t.Fatal("invalid current graph released partial Tasks")
				}
				return
			}
			var graph workflowSnapshot
			if err := json.Unmarshal(w.Body.Bytes(), &graph); err != nil {
				t.Fatal(err)
			}
			if graph.TopologyMode != "stages" {
				t.Fatalf("lost native source: %+v", graph)
			}
			if scenario == "empty Project" {
				if len(graph.Tasks)+len(graph.Waves)+len(graph.Edges) != 0 {
					t.Fatalf("invented work: %+v", graph)
				}
				return
			}
			if len(graph.Tasks) != 2 {
				t.Fatalf("retained history became current: %+v", graph)
			}
			if scenario == "stale accepted condition" {
				for _, task := range graph.Tasks {
					if task.UID == string(first.UID) && task.State != "AwaitingAcceptance" {
						t.Fatalf("stale condition accepted: %+v", task)
					}
				}
			}
		})
	}
}
