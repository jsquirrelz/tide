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
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-logr/logr/testr"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

type runStateRow struct {
	UID, Name, Title, RunState string
	Cause                      *runCause
}

func runStateClient(t *testing.T, objects ...client.Object) client.WithWatch {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	return fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()
}

func scopeRunStates(t *testing.T, objects ...client.Object) map[string]runStateRow {
	t.Helper()
	h := DispatchesHandler{Client: runStateClient(t, objects...)}
	router := chi.NewRouter()
	router.Get("/projects/{name}/scopes", h.GetScopes)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/projects/root/scopes?namespace=ns&projectUid=root-uid", nil))
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var snapshot struct{ Scopes []runStateRow }
	if err := json.Unmarshal(w.Body.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	rows := make(map[string]runStateRow, len(snapshot.Scopes))
	for _, row := range snapshot.Scopes {
		rows[row.UID] = row
	}
	return rows
}

func listProjects(t *testing.T, c client.Client) []projectSummary {
	t.Helper()
	w := httptest.NewRecorder()
	newRouterFor(&ProjectsHandler{Client: c, Log: testr.New(t)}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil))
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var list []projectSummary
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	return list
}

func setCondition(conditions *[]metav1.Condition, kind string, status metav1.ConditionStatus, reason, message string) {
	kept := make([]metav1.Condition, 0, len(*conditions)+1)
	for _, c := range *conditions {
		if c.Type != kind {
			kept = append(kept, c)
		}
	}
	*conditions = append(kept, metav1.Condition{Type: kind, Status: status, Reason: reason, Message: message, ObservedGeneration: 1})
}

// Each scenario starts from an accepted first Task and a running second Task.
func TestRunStatesCarryStopsUpToTheProject(t *testing.T) {
	const failure = "Executor e attempt 2 failed with blocked, and no further attempt started. Review the retained evidence, then replace revision 7 with tide rescope stage/root"
	failTask := func(task *tidev1.Task) {
		task.Status.StageExecution = &tidev1.StageTaskExecution{Attempt: 2, State: "Failed", Settled: true}
		setCondition(&task.Status.Conditions, "StageReady", metav1.ConditionFalse, "TaskExecutorFailed", failure)
	}
	for _, test := range []struct {
		name                         string
		change                       func(p *tidev1.Project, s *tidev1.Stage, first, second *tidev1.Task)
		project, stage, second       string
		causeKind, causeReason, text string
	}{
		{name: "running work", change: func(*tidev1.Project, *tidev1.Stage, *tidev1.Task, *tidev1.Task) {},
			project: "Running", stage: "Running", second: "Running"},
		{name: "prepared work waits for a slot", change: func(_ *tidev1.Project, _ *tidev1.Stage, _, second *tidev1.Task) {
			second.Status.StageExecution.State = "Requested"
		}, project: "Waiting", stage: "Waiting", second: "Waiting"},
		{name: "dispatched work runs before its Job is observed", change: func(_ *tidev1.Project, _ *tidev1.Stage, _, second *tidev1.Task) {
			now := metav1.Now()
			second.Status.StageExecution.State, second.Status.StageExecution.DispatchStartedAt = "Requested", &now
		}, project: "Running", stage: "Running", second: "Running"},
		{name: "running check", change: func(_ *tidev1.Project, _ *tidev1.Stage, _, second *tidev1.Task) {
			second.Status.StageExecution.State = "Completed"
			second.Status.StageCheckExecution = &tidev1.StageTaskCheckExecution{State: "Running"}
		}, project: "Running", stage: "Running", second: "Running"},
		{name: "failed Task", change: func(_ *tidev1.Project, _ *tidev1.Stage, _, second *tidev1.Task) { failTask(second) },
			project: "Failed", stage: "Failed", second: "Failed", causeKind: "Task", causeReason: "TaskExecutorFailed", text: failure},
		{name: "failure from an older generation", change: func(_ *tidev1.Project, _ *tidev1.Stage, _, second *tidev1.Task) {
			failTask(second)
			second.Generation = 2
		}, project: "Waiting", stage: "Waiting", second: "Waiting"},
		{name: "repair planner after a failed Task", change: func(_ *tidev1.Project, s *tidev1.Stage, _, second *tidev1.Task) {
			failTask(second)
			s.Status.PlannerExecution = &tidev1.StagePlannerExecution{State: "Running"}
		}, project: "Running", stage: "Running", second: "Failed", causeKind: ""},
		{name: "requested replacement of a failed revision", change: func(_ *tidev1.Project, s *tidev1.Stage, _, second *tidev1.Task) {
			failTask(second)
			s.Spec.Rescope = &tidev1.StageRescope{RequestID: "replace"}
		}, project: "Waiting", stage: "Waiting", second: "Failed"},
		{name: "failed planner", change: func(_ *tidev1.Project, s *tidev1.Stage, _, second *tidev1.Task) {
			second.Status.StageExecution = nil
			setCondition(&s.Status.Conditions, "Ready", metav1.ConditionFalse, "StagePlannerFailed", "Connection error")
		}, project: "Failed", stage: "Failed", second: "Waiting", causeKind: "Stage", causeReason: "StagePlannerFailed", text: "Connection error"},
		{name: "plan needs approval", change: func(_ *tidev1.Project, s *tidev1.Stage, _, second *tidev1.Task) {
			second.Status.StageExecution = nil
			setCondition(&s.Status.Conditions, "Ready", metav1.ConditionFalse, "ApprovalRequired", "review the plan")
		}, project: "NeedsYou", stage: "NeedsYou", second: "Waiting", causeKind: "Stage", causeReason: "ApprovalRequired", text: "review the plan"},
		{name: "plan exceeds the Task limit", change: func(_ *tidev1.Project, s *tidev1.Stage, _, second *tidev1.Task) {
			second.Status.StageExecution = nil
			setCondition(&s.Status.Conditions, "Ready", metav1.ConditionFalse, "StagePlanPending", "planning is pending")
			setCondition(&s.Status.Conditions, "Waiting", metav1.ConditionTrue, "ProjectCapacityExceeded", "Tasks 3/1")
		}, project: "NeedsYou", stage: "NeedsYou", second: "Waiting", causeKind: "Stage", causeReason: "ProjectCapacityExceeded", text: "Tasks 3/1"},
		{name: "ordinary prerequisite wait", change: func(_ *tidev1.Project, _ *tidev1.Stage, _, second *tidev1.Task) {
			second.Status.StageExecution = nil
			setCondition(&second.Status.Conditions, "Waiting", metav1.ConditionTrue, "TaskAcceptancePending", "prerequisite")
		}, project: "Waiting", stage: "Waiting", second: "Waiting"},
		{name: "budget hold", change: func(p *tidev1.Project, _ *tidev1.Stage, _, second *tidev1.Task) {
			second.Status.StageExecution = nil
			setCondition(&p.Status.Conditions, tidev1.ConditionBudgetBlocked, metav1.ConditionTrue, "CapReached", "cap reached")
		}, project: "NeedsYou", stage: "Waiting", second: "Waiting", causeKind: "Project", causeReason: "CapReached", text: "cap reached"},
		{name: "failed Task under a budget hold", change: func(p *tidev1.Project, _ *tidev1.Stage, _, second *tidev1.Task) {
			failTask(second)
			setCondition(&p.Status.Conditions, tidev1.ConditionBudgetBlocked, metav1.ConditionTrue, "CapReached", "cap reached")
		}, project: "Failed", stage: "Failed", second: "Failed", causeKind: "Task", causeReason: "TaskExecutorFailed", text: failure},
		{name: "failed Task under a held Stage", change: func(_ *tidev1.Project, s *tidev1.Stage, _, second *tidev1.Task) {
			failTask(second)
			setCondition(&s.Status.Conditions, "Ready", metav1.ConditionFalse, "StageVerificationBlocked", "resume to continue")
		}, project: "Failed", stage: "Failed", second: "Failed", causeKind: "Task", causeReason: "TaskExecutorFailed", text: failure},
		{name: "failed clone", change: func(p *tidev1.Project, _ *tidev1.Stage, _, second *tidev1.Task) {
			second.Status.StageExecution = nil
			setCondition(&p.Status.Conditions, tidev1.ConditionCloneFailed, metav1.ConditionTrue, "CloneJobFailed", "no such ref")
		}, project: "Failed", stage: "Waiting", second: "Waiting", causeKind: "Project", causeReason: "CloneJobFailed", text: "no such ref"},
		{name: "accepted and delivering", change: func(p *tidev1.Project, _ *tidev1.Stage, _, _ *tidev1.Task) {
			setCondition(&p.Status.Conditions, "StageReady", metav1.ConditionTrue, "StageProjectAccepted", "")
			setCondition(&p.Status.Conditions, tidev1.ConditionDelivered, metav1.ConditionFalse, tidev1.ReasonDeliveryPending, "delivering")
		}, project: "Accepted", stage: "Running", second: "Running"},
		{name: "accepted but not delivered", change: func(p *tidev1.Project, _ *tidev1.Stage, _, _ *tidev1.Task) {
			setCondition(&p.Status.Conditions, "StageReady", metav1.ConditionTrue, "StageProjectAccepted", "")
			setCondition(&p.Status.Conditions, tidev1.ConditionDelivered, metav1.ConditionFalse, tidev1.ReasonDeliveryAuthFailed, "bad credential")
		}, project: "NeedsYou", stage: "Running", second: "Running", causeKind: "Project", causeReason: tidev1.ReasonDeliveryAuthFailed, text: "bad credential"},
	} {
		t.Run(test.name, func(t *testing.T) {
			p, s, first, second := nativeWorkflowFixture(t)
			test.change(p, s, first, second)
			rows := scopeRunStates(t, p, s, first, second)
			project := rows["root-uid"]
			got := []string{project.RunState, rows["stage-uid"].RunState, rows["first-uid"].RunState, rows["second-uid"].RunState}
			want := []string{test.project, test.stage, "Accepted", test.second}
			for i := range want {
				if got[i] != want[i] {
					t.Fatalf("Project, Stage, first and second Task read %v, want %v", got, want)
				}
			}
			if test.causeKind == "" {
				if project.Cause != nil {
					t.Fatalf("unexpected cause %+v", project.Cause)
				}
				return
			}
			if c := project.Cause; c == nil || c.Kind != test.causeKind || c.Reason != test.causeReason || c.Message != test.text {
				t.Fatalf("cause %+v, want %s %s: %s", c, test.causeKind, test.causeReason, test.text)
			}
		})
	}
}

// Work from a replaced revision keeps its evidence but is no longer part of the run.
func TestRunStatesSetReplacedWorkAside(t *testing.T) {
	p, s, first, second := nativeWorkflowFixture(t)
	old := second.DeepCopy()
	old.Name, old.UID = "old-task", "old-uid"
	old.Spec.StageRef.Revision--
	old.Spec.ExecutionDependencies = nil
	setCondition(&old.Status.Conditions, "StageReady", metav1.ConditionFalse, "TaskExecutorFailed", "old failure")
	rows := scopeRunStates(t, p, s, first, second, old)
	if rows["old-uid"].RunState != "Superseded" || rows["old-uid"].Cause != nil {
		t.Fatalf("replaced Task reads %+v", rows["old-uid"])
	}
	if rows["stage-uid"].RunState != "Running" || rows["root-uid"].RunState != "Running" {
		t.Fatalf("a replaced failure reached the current run: %+v", rows)
	}
	inventory := stageadmission.ProjectInventory{Project: p, Stages: []tidev1.Stage{*s}, Tasks: []tidev1.Task{*first, *second, *old}}
	graph, err := inventory.CurrentGraph()
	if err != nil {
		t.Fatal(err)
	}
	for uid, row := range rows {
		_, current := graph.ResourceVersions[uid]
		if uid != "root-uid" && current == (row.RunState == "Superseded") {
			t.Errorf("%s reads %s but current-graph membership is %v", uid, row.RunState, current)
		}
	}
}

func TestTaskTitlesAreTheirPlanKeys(t *testing.T) {
	p, s, first, second := nativeWorkflowFixture(t)
	rows := scopeRunStates(t, p, s, first, second)
	if rows["first-uid"].Title != "first" || rows["second-uid"].Title != "second" || rows["stage-uid"].Title != "Root" {
		t.Fatalf("titles lost: %+v", rows)
	}
	failed := metav1.Condition{Type: "StageReady", Status: metav1.ConditionFalse, Reason: "TaskCheckUnknown", ObservedGeneration: 1}
	second.Status.Conditions, second.Status.StageExecution = []metav1.Condition{failed}, nil
	if cause := scopeRunStates(t, p, s, first, second)["root-uid"].Cause; cause == nil || cause.Title != "second" || cause.UID != "second-uid" || cause.Name != second.Name {
		t.Fatalf("cause does not identify the Task: %+v", cause)
	}
}

func TestListProjectsPutsStoppedAndRecentRunsFirst(t *testing.T) {
	at := func(minute int) metav1.Time {
		return metav1.NewTime(time.Date(2026, 12, 26, 5, minute, 0, 0, time.UTC))
	}
	var objects []client.Object
	add := func(name string, minute int, change func(p *tidev1.Project, task *tidev1.Task)) {
		p, s, first, second := nativeWorkflowFixture(t)
		task := second
		if name != "" {
			change(p, task)
		}
		for _, obj := range []client.Object{p, s, first, second} {
			obj.SetUID(types.UID(name + "-" + string(obj.GetUID())))
		}
		projectRef := tidev1.ScopeRef{Kind: "Project", Name: name, UID: string(p.UID)}
		p.Name = name
		s.Name = name + "-stage"
		s.Spec.ProjectRef, s.Spec.ParentRef = projectRef, projectRef
		s.OwnerReferences[0].Name, s.OwnerReferences[0].UID = p.Name, p.UID
		s.Labels = nil
		for _, child := range []*tidev1.Task{first, second} {
			child.Name = name + "-" + child.Spec.StageRef.ChildKey
			child.Labels = nil
			child.Spec.ProjectRef = &projectRef
			child.Spec.StageRef.Name, child.Spec.StageRef.UID = s.Name, string(s.UID)
			child.OwnerReferences[0].Name, child.OwnerReferences[0].UID = s.Name, s.UID
		}
		task.Status.StageExecution.RequestedAt = at(minute)
		objects = append(objects, p, s, first, second)
	}
	fail := func(_ *tidev1.Project, task *tidev1.Task) {
		task.Status.StageExecution.State = "Failed"
		setCondition(&task.Status.Conditions, "StageReady", metav1.ConditionFalse, "TaskExecutorFailed", "stopped")
	}
	accept := func(p *tidev1.Project, task *tidev1.Task) {
		task.Status.StageExecution.State = "Completed"
		setCondition(&p.Status.Conditions, "StageReady", metav1.ConditionTrue, "StageProjectAccepted", "")
	}
	add("accepted-new", 50, accept)
	add("accepted-old", 10, accept)
	add("failed-old", 5, fail)
	add("failed-new", 30, fail)
	add("running", 40, func(*tidev1.Project, *tidev1.Task) {})
	add("held", 20, func(p *tidev1.Project, task *tidev1.Task) {
		task.Status.StageExecution.State = "Completed"
		setCondition(&p.Status.Conditions, tidev1.ConditionBudgetBlocked, metav1.ConditionTrue, "CapReached", "cap reached")
	})
	legacy := newProject("legacy", "ns", "Complete")
	legacy.Spec.TopologyMode = ""
	objects = append(objects, legacy)

	list := listProjects(t, runStateClient(t, objects...))
	names, states := make([]string, 0, len(list)), make([]string, 0, len(list))
	for _, p := range list {
		names, states = append(names, p.Name), append(states, string(p.RunState))
	}
	wantNames := []string{"failed-new", "failed-old", "held", "running", "accepted-new", "accepted-old", "legacy"}
	wantStates := []string{"Failed", "Failed", "NeedsYou", "Running", "Accepted", "Accepted", ""}
	for i := range wantNames {
		if len(names) != len(wantNames) || names[i] != wantNames[i] || states[i] != wantStates[i] {
			t.Fatalf("listed %v as %v, want %v as %v", names, states, wantNames, wantStates)
		}
	}
	for _, p := range list {
		if p.Name != "failed-new" {
			continue
		}
		if want := at(30); p.LastActivityAt == nil || !p.LastActivityAt.Equal(&want) {
			t.Fatalf("last activity %v, want %v", p.LastActivityAt, want)
		}
		if p.Cause == nil || p.Cause.Title != "second" || p.Cause.Message != "stopped" {
			t.Fatalf("list lost the cause: %+v", p.Cause)
		}
	}
}

// Without its Stages and Tasks, a run's state is unknown. It is never guessed.
func TestListProjectsOmitsStateWhenScopesAreUnreadable(t *testing.T) {
	p, s, first, second := nativeWorkflowFixture(t)
	c := interceptor.NewClient(runStateClient(t, p, s, first, second), interceptor.Funcs{List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
		if _, ok := list.(*tidev1.TaskList); ok {
			return errors.New("task inventory unavailable")
		}
		return c.List(ctx, list, opts...)
	}})
	list := listProjects(t, c)
	if len(list) != 1 || list[0].Name != "root" || list[0].RunState != "" || list[0].LastActivityAt != nil {
		t.Fatalf("listed %+v", list)
	}
}
