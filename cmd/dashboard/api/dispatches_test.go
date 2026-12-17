/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/go-chi/chi/v5"
	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	stagearchive "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestStageProjectScopeStateUsesCurrentExplicitAcceptance(t *testing.T) {
	for _, test := range []struct {
		name      string
		condition *metav1.Condition
		want      string
	}{
		{"missing", nil, "Pending"},
		{"stale", &metav1.Condition{Type: "StageReady", Status: metav1.ConditionTrue, Reason: "StageProjectAccepted", ObservedGeneration: 1}, "Pending"},
		{"other success", &metav1.Condition{Type: "StageReady", Status: metav1.ConditionTrue, Reason: "WorkspaceInitialized", ObservedGeneration: 2}, "Pending"},
		{"accepted", &metav1.Condition{Type: "StageReady", Status: metav1.ConditionTrue, Reason: "StageProjectAccepted", ObservedGeneration: 2}, "Accepted"},
		{"held", &metav1.Condition{Type: "StageReady", Status: metav1.ConditionFalse, Reason: "StageProjectAcceptanceUnverified", ObservedGeneration: 2}, "StageProjectAcceptanceUnverified"},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := &tidev1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Generation: 2}}
			if test.condition != nil {
				p.Status.Conditions = []metav1.Condition{*test.condition}
			}
			if got := stageProjectScopeState(p); got != test.want {
				t.Fatal("incorrect current Project display state", got, test.want)
			}
		})
	}
}

func TestDispatchMembershipIncludesAuxiliaryOwnerChains(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = tidev1alpha3.AddToScheme(scheme)
	project := newProject("root", "ns", "Running")
	project.UID = "root-uid"
	controller := true
	host := newPlan("root-host", "ns", "", "Running")
	host.UID = "host-uid"
	host.OwnerReferences = []metav1.OwnerReference{{Kind: "Project", Name: project.Name, UID: project.UID, Controller: &controller}}
	seed := newTaskCRD("seed", "ns", host.Name, "Running", nil, 1)
	seed.UID = "seed-uid"
	seed.OwnerReferences = []metav1.OwnerReference{{Kind: "Project", Name: project.Name, UID: project.UID, Controller: &controller}}
	candidate := newTaskCRD("candidate", "ns", host.Name, "Running", nil, 1)
	candidate.UID = "candidate-uid"
	candidate.Spec.Rung = "project"
	candidate.OwnerReferences = []metav1.OwnerReference{{Kind: "Task", Name: seed.Name, UID: seed.UID, Controller: &controller}}
	foreign := candidate.DeepCopy()
	foreign.Name = "foreign"
	foreign.UID = "foreign-uid"
	foreign.Labels = map[string]string{owner.LabelProjectUID: "deleted-project"}
	orphan := candidate.DeepCopy()
	orphan.Name = "orphan"
	orphan.UID = "orphan-uid"
	orphan.OwnerReferences[0].UID = "missing-seed"
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, host, seed, candidate, foreign, orphan).Build()
	h := DispatchesHandler{Client: c}
	members, err := h.members(context.Background(), project)
	if err != nil {
		t.Fatal(err)
	}
	for _, uid := range []string{"root-uid", "host-uid", "seed-uid", "candidate-uid"} {
		if _, ok := members[uid]; !ok {
			t.Errorf("missing auxiliary member %s", uid)
		}
	}
	if len(members) != 4 {
		t.Errorf("foreign/orphan membership leaked: %+v", members)
	}

	router := chi.NewRouter()
	router.Get("/projects/{name}/scopes", h.GetScopes)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest("GET", "/projects/root/scopes?namespace=ns&projectUid=root-uid", nil))
	if response.Code != 200 {
		t.Fatalf("scope status=%d: %s", response.Code, response.Body.String())
	}
	var snapshot struct {
		Scopes []scopeRow `json:"scopes"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Scopes) != 4 {
		t.Fatalf("scope inventory differs from dispatch membership: %+v", snapshot)
	}
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest("GET", "/projects/root/scopes?namespace=ns&projectUid=old-root", nil))
	if response.Code != 409 {
		t.Fatalf("replacement returned %d", response.Code)
	}

	job := batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "candidate-job", UID: "job-id", Labels: map[string]string{"tideproject.k8s/role": "executor"}, OwnerReferences: []metav1.OwnerReference{{Kind: "Task", Name: candidate.Name, UID: candidate.UID, Controller: &controller}}}}
	inventory := projectDispatches("ns", string(project.UID), members, []batchv1.Job{job}, nil)
	if len(inventory.Dispatches) != 1 || inventory.Dispatches[0].Role != "planner" || inventory.Dispatches[0].JobRole != "executor" {
		t.Fatalf("lost rung-typed planner role: %+v", inventory)
	}
	if members["candidate-uid"].ParentUID != "seed-uid" {
		t.Errorf("lost actual owner lineage: %+v", members["candidate-uid"])
	}
}

func TestDispatchMembershipIncludesNativeStageAncestry(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = tidev1alpha3.AddToScheme(scheme)
	project := newProject("root", "ns", "")
	project.UID = "root-uid"
	project.Spec.TopologyMode = tidev1alpha3.TopologyModeStages
	controller := true
	rootRef := tidev1alpha3.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	stage := &tidev1alpha3.Stage{ObjectMeta: metav1.ObjectMeta{Name: "stage", Namespace: "ns", UID: "stage-uid", OwnerReferences: []metav1.OwnerReference{{Kind: "Project", Name: project.Name, UID: project.UID, Controller: &controller}}}, Spec: tidev1alpha3.StageSpec{ProjectRef: rootRef, ParentRef: rootRef, Title: "Actual Stage title"}}
	nested := stage.DeepCopy()
	nested.Name, nested.UID = "nested", "nested-uid"
	nested.Spec.ParentRef = tidev1alpha3.ScopeRef{Kind: "Stage", Name: stage.Name, UID: string(stage.UID)}
	nested.OwnerReferences = []metav1.OwnerReference{{Kind: "Stage", Name: stage.Name, UID: stage.UID, Controller: &controller}}
	task := newTaskCRD("task", "ns", "", "Succeeded", nil, 1)
	task.UID = "task-uid"
	task.Spec.ProjectRef = &rootRef
	task.Spec.StageRef = &tidev1alpha3.TaskStageRef{Name: nested.Name, UID: string(nested.UID), Revision: 1}
	task.OwnerReferences = []metav1.OwnerReference{{Kind: "Stage", Name: nested.Name, UID: nested.UID, Controller: &controller}}
	objects := make([]client.Object, 0, 11)
	objects = append(objects, project, stage, nested, task)
	for _, mutation := range []struct {
		name   string
		mutate func(*tidev1alpha3.Task)
	}{
		{"old-parent", func(v *tidev1alpha3.Task) { v.Spec.StageRef.UID = "deleted-stage" }},
		{"old-project", func(v *tidev1alpha3.Task) { v.Spec.ProjectRef.UID = "deleted-project" }},
		{"wrong-parent-name", func(v *tidev1alpha3.Task) { v.Spec.StageRef.Name = "other-stage" }},
		{"conflicting-label", func(v *tidev1alpha3.Task) { v.Labels = map[string]string{owner.LabelProjectUID: "other-project"} }},
		{"missing-owner", func(v *tidev1alpha3.Task) { v.OwnerReferences = nil }},
		{"wrong-owner", func(v *tidev1alpha3.Task) { v.OwnerReferences[0].UID = "other-stage" }},
	} {
		bad := task.DeepCopy()
		bad.Name, bad.UID = mutation.name, types.UID(mutation.name)
		mutation.mutate(bad)
		objects = append(objects, bad)
	}
	orphan := nested.DeepCopy()
	orphan.Name, orphan.UID = "cycle", "cycle-uid"
	orphan.Spec.ParentRef.Name, orphan.Spec.ParentRef.UID = orphan.Name, string(orphan.UID)
	orphan.OwnerReferences[0].Name, orphan.OwnerReferences[0].UID = orphan.Name, orphan.UID
	objects = append(objects, orphan)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()
	h := DispatchesHandler{Client: c}
	members, err := h.members(context.Background(), project)
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != 4 || members["nested-uid"].ParentUID != "stage-uid" || members["task-uid"].ParentUID != "nested-uid" {
		t.Fatalf("native ancestry or identity fence failed: %+v", members)
	}
	jobs := make([]batchv1.Job, 0, 3)
	for _, entry := range []struct {
		object     client.Object
		kind, role string
	}{{stage, "Stage", "planner"}, {task, "Task", "executor"}, {task, "Task", "verifier"}} {
		jobs = append(jobs, batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: entry.role, UID: types.UID(entry.role), Labels: map[string]string{"tideproject.k8s/role": entry.role}, OwnerReferences: []metav1.OwnerReference{{Kind: entry.kind, Name: entry.object.GetName(), UID: entry.object.GetUID(), Controller: &controller}}}})
	}
	inventory := projectDispatches("ns", string(project.UID), members, jobs, nil)
	if len(inventory.Dispatches) != 3 {
		t.Fatalf("lost native planner/executor/verifier: %+v", inventory)
	}
	router := chi.NewRouter()
	router.Get("/projects/{name}/scopes", h.GetScopes)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest("GET", "/projects/root/scopes?namespace=ns&projectUid=root-uid", nil))
	if response.Code != 200 {
		t.Fatalf("scope status %d: %s", response.Code, response.Body.String())
	}
	var snapshot struct {
		Scopes []struct{ UID, State, Title string }
	}
	if err := json.Unmarshal(response.Body.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	for _, row := range snapshot.Scopes {
		if row.UID == "task-uid" && row.State != "AwaitingAcceptance" {
			t.Fatalf("executor success became acceptance: %+v", row)
		}
		if row.UID == "stage-uid" && row.Title != stage.Spec.Title {
			t.Fatalf("lost native Stage title: %+v", row)
		}
	}
}

func TestNativeScopeStatesDoNotPromoteStandaloneCompletion(t *testing.T) {
	for _, state := range []string{"Requested", "Running", "Completed", "Failed", "Unknown"} {
		t.Run("planner-"+state, func(t *testing.T) {
			scope := &tidev1alpha3.Stage{Status: tidev1alpha3.StageStatus{PlannerExecution: &tidev1alpha3.StagePlannerExecution{State: state}}}
			if got := stageScopeState(scope); got != "Planning"+state {
				t.Fatalf("standalone planner became %q", got)
			}
		})
	}
	for _, test := range []struct {
		name      string
		condition *metav1.Condition
		want      string
	}{
		{"executor-only", nil, "AwaitingAcceptance"},
		{"stale-acceptance", &metav1.Condition{Type: "StageReady", Status: metav1.ConditionTrue, Reason: "TaskAccepted", ObservedGeneration: 1}, "AwaitingAcceptance"},
		{"different-success", &metav1.Condition{Type: "StageReady", Status: metav1.ConditionTrue, Reason: "ExecutionCompleted", ObservedGeneration: 2}, "AwaitingAcceptance"},
		{"current-accepted", &metav1.Condition{Type: "StageReady", Status: metav1.ConditionTrue, Reason: "TaskAccepted", ObservedGeneration: 2}, "Accepted"},
		{"current-hold", &metav1.Condition{Type: "StageReady", Status: metav1.ConditionFalse, Reason: "IntegrationRequired", ObservedGeneration: 2}, "IntegrationRequired"},
	} {
		t.Run(test.name, func(t *testing.T) {
			task := &tidev1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Generation: 2}, Status: tidev1alpha3.TaskStatus{StageExecution: &tidev1alpha3.StageTaskExecution{State: "Completed"}}}
			if test.condition != nil {
				task.Status.Conditions = []metav1.Condition{*test.condition}
			}
			if got := stageTaskScopeState(task); got != test.want {
				t.Fatalf("got %q, want %q", got, test.want)
			}
		})
	}
	project := newProject("native", "ns", "")
	project.Spec.TopologyMode = tidev1alpha3.TopologyModeStages
	if got := summarize(project, 0).TopologyMode; got != tidev1alpha3.TopologyModeStages {
		t.Fatalf("lost native mode: %q", got)
	}
}

func TestDispatchInventoryImmutableMembershipAndRoles(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = tidev1alpha3.AddToScheme(scheme)
	_ = batchv1.AddToScheme(scheme)
	_ = corev1.AddToScheme(scheme)
	p := newProject("p", "ns", "Running")
	p.UID = "p-current"
	m := newMilestone("m", "ns", "p", "Running")
	m.UID = "m-current"
	ph := newPhase("ph", "ns", "m", "Running")
	ph.UID = "ph-current"
	pl := newPlan("pl", "ns", "ph", "Running")
	pl.UID = "pl-current"
	task := newTaskCRD("t", "ns", "pl", "Running", nil, 1)
	task.UID = "t-current"
	task.Labels = map[string]string{owner.LabelTidepoolRole: "reduce"}
	objects := make([]runtime.Object, 0, 17)
	objects = append(objects, p, m, ph, pl, task)
	for i, role := range []string{"planner", "executor", "verifier", "reporter"} {
		controller := true
		job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: role, Namespace: "ns", UID: types.UID(role + "-job"), Labels: map[string]string{"tideproject.k8s/role": role, owner.LabelAttempt: "2"}, OwnerReferences: []metav1.OwnerReference{{Kind: "Task", Name: task.Name, UID: task.UID, Controller: &controller}}}}
		if i == 0 {
			job.OwnerReferences[0] = metav1.OwnerReference{Kind: "Project", Name: p.Name, UID: p.UID, Controller: &controller}
		}
		objects = append(objects, job)
		pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: role + "-pod", Namespace: "ns", UID: types.UID(role + "-pod-id"), OwnerReferences: []metav1.OwnerReference{{Kind: "Job", Name: job.Name, UID: job.UID, Controller: &controller}}}, Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "subagent", Env: []corev1.EnvVar{{Name: "TOKEN", Value: "never-return-me"}}}}}}
		objects = append(objects, pod)
		stale := job.DeepCopy()
		stale.Name = role + "-stale"
		stale.UID = types.UID(stale.Name)
		stale.OwnerReferences[0].UID = "deleted-owner"
		objects = append(objects, stale)
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithRuntimeObjects(objects...).Build()
	h := &DispatchesHandler{Client: c}
	r := chi.NewRouter()
	r.Get("/projects/{name}/dispatches", h.Get)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/projects/p/dispatches?namespace=ns&projectUid=p-current", nil))
	if w.Code != 200 {
		t.Fatalf("GET: %d %s", w.Code, w.Body.String())
	}
	var got dispatchInventory
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Dispatches) != 4 {
		t.Fatalf("wanted four unique Jobs, got %+v", got)
	}
	for _, d := range got.Dispatches {
		if len(d.Pods) != 1 || d.Pods[0].UID == "" || len(d.Pods[0].Containers) != 1 || d.Attempt == nil || *d.Attempt != 2 {
			t.Errorf("lost identity/source: %+v", d)
		}
		if d.Name == "executor" && (d.Role != dispatchReducerRole || d.Activity != dispatchReducerRole || d.JobRole != "executor") {
			t.Errorf("lost reducer activity: %+v", d)
		}
	}
	for _, query := range []struct {
		query  string
		status int
	}{{"?namespace=ns", 400}, {"?namespace=ns&projectUid=deleted-project", 409}} {
		w = httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/projects/p/dispatches"+query.query, nil))
		if w.Code != query.status {
			t.Errorf("query %s: %d", query.query, w.Code)
		}
	}
}

// A cache-backed client cannot promise API pagination semantics.
type rejectingScopeCache struct{ client.Client }

func (c rejectingScopeCache) List(context.Context, client.ObjectList, ...client.ListOption) error {
	return errors.New("scope lists must use the authoritative API reader")
}
func TestScopeInventoryUsesDirectReader(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = tidev1alpha3.AddToScheme(scheme)
	p := newProject("root", "ns", "Running")
	p.UID = "root-uid"
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(p).Build()
	h := DispatchesHandler{Client: rejectingScopeCache{c}, JobsReader: c}
	members, err := h.members(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != 1 {
		t.Fatalf("unexpected members: %+v", members)
	}
}

func TestDispatchInventoryFinalReadFailures(t *testing.T) {
	for _, tc := range []struct {
		name string
		want int
	}{
		{"Project timeout", 503}, {"Stage list failed", 503}, {"Task timeout", 503},
		{"replaced", 409}, {"namespace changed", 409}, {"deleting", 409}, {"mode changed", 409},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scheme := runtime.NewScheme()
			_ = tidev1alpha3.AddToScheme(scheme)
			_ = batchv1.AddToScheme(scheme)
			_ = corev1.AddToScheme(scheme)
			p := newProject("p", "ns", "Running")
			p.UID, p.Spec.TopologyMode = "p-current", tidev1alpha3.TopologyModeStages
			base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(p).Build()
			inventories := 0
			reader := interceptor.NewClient(base, interceptor.Funcs{
				Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
					if err := c.Get(ctx, key, obj, opts...); err != nil || inventories == 0 {
						return err
					}
					project := obj.(*tidev1alpha3.Project)
					switch tc.name {
					case "Project timeout":
						return context.DeadlineExceeded
					case "replaced":
						project.UID = "new-uid"
					case "namespace changed":
						project.Namespace = "other"
					case "deleting":
						project.DeletionTimestamp = new(metav1.Now())
					case "mode changed":
						project.Spec.TopologyMode = ""
					}
					return nil
				},
				List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
					switch list.(type) {
					case *batchv1.JobList:
						inventories++
					case *tidev1alpha3.StageList:
						if inventories > 0 && tc.name == "Stage list failed" {
							return errors.New("unavailable")
						}
					case *tidev1alpha3.TaskList:
						if inventories > 0 && tc.name == "Task timeout" {
							return context.DeadlineExceeded
						}
					}
					return c.List(ctx, list, opts...)
				},
			})
			h := DispatchesHandler{Client: reader, JobsReader: reader}
			router := chi.NewRouter()
			router.Get("/projects/{name}/dispatches", h.Get)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest("GET", "/projects/p/dispatches?namespace=ns&projectUid=p-current", nil))
			var response map[string]any
			if w.Code != tc.want || inventories != 1 || json.Unmarshal(w.Body.Bytes(), &response) != nil || response["dispatches"] != nil {
				t.Fatalf("status %d, inventories %d: %s", w.Code, inventories, w.Body.String())
			}
		})
	}
}

func TestDispatchInventoryRetainsAuthenticatedExpiredJobs(t *testing.T) {
	fixture, project, _, task := stageArtifactFixture(t)
	if err := corev1.AddToScheme(fixture.Client.Scheme()); err != nil {
		t.Fatal(err)
	}
	if err := batchv1.AddToScheme(fixture.Client.Scheme()); err != nil {
		t.Fatal(err)
	}
	h := DispatchesHandler{Client: fixture.Client, JobsReader: fixture.JobsReader, StageWorkspaceRoot: fixture.StageWorkspaceRoot}
	router := chi.NewRouter()
	router.Get("/projects/{name}/dispatches", h.Get)
	path := "/projects/" + project.Name + "/dispatches?namespace=" + project.Namespace + "&projectUid=" + string(project.UID)
	read := func() dispatchInventory {
		t.Helper()
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		var result dispatchInventory
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &result) != nil {
			t.Fatal("roster unavailable", rec.Code, rec.Body.String())
		}
		return result
	}
	want := map[string]string{task.Status.StageExecution.JobUID: "executor", task.Status.StageCheckExecution.JobUID: "verifier"}
	result := read()
	for _, row := range result.Dispatches {
		if want[row.UID] != row.Role || row.Owner.UID != string(task.UID) || len(row.Pods) != 0 || row.CompletedAt == nil || row.Attempt == nil {
			t.Fatal("unbound history row", row)
		}
		delete(want, row.UID)
	}
	if len(want) != 0 {
		t.Fatal("missing archived Task Jobs", len(want))
	}
	h.StageWorkspaceRoot = t.TempDir()
	if unavailable := read(); len(unavailable.Dispatches) != 0 || unavailable.Coverage == result.Coverage {
		t.Fatal("missing archive must be reported without attributing unverified Jobs")
	}
}

func TestDispatchInventoryMergesOnlyTheOriginalJob(t *testing.T) {
	member := dispatchOwner{Kind: "Stage", Name: "root", UID: "root-1"}
	members := map[string]dispatchOwner{member.UID: member}
	row := dispatchRow{UID: "live", Name: "review", Owner: member, JobRole: "planner", Role: "planner", Attempt: new(3), Pods: []dispatchPod{{UID: "live-pod"}}}
	receipt := stagearchive.SettledDispatch{Owner: tidev1alpha3.ScopeRef{Kind: member.Kind, Name: member.Name, UID: member.UID}, JobName: row.Name, JobUID: row.UID, Attempt: 3, Role: "verifier", Candidate: 1, Seat: 1, CostCents: 37}
	makeInventory := func() dispatchInventory { return dispatchInventory{Dispatches: []dispatchRow{row}} }
	for _, change := range []func(*stagearchive.SettledDispatch){
		func(d *stagearchive.SettledDispatch) { d.Attempt++ },
		func(d *stagearchive.SettledDispatch) { d.JobName = "another" },
		func(d *stagearchive.SettledDispatch) { d.Candidate = 0 },
	} {
		bad := receipt
		change(&bad)
		test := makeInventory()
		if err := addSettledDispatches(&test, members, nil, []stagearchive.SettledDispatch{bad}); err == nil || test.Dispatches[0].SettledCents != nil {
			t.Fatal("attributed settlement to the wrong live Job")
		}
	}
	inventory := makeInventory()
	expired := receipt
	expired.JobUID = "expired"
	if err := addSettledDispatches(&inventory, members, nil, []stagearchive.SettledDispatch{receipt, expired}); err != nil {
		t.Fatal(err)
	}
	if len(inventory.Dispatches) != 2 {
		t.Fatal("duplicate or missing Job")
	}
	for _, d := range inventory.Dispatches {
		if d.Role != "verifier" || d.JobRole != "planner" || d.SettledCents == nil || *d.SettledCents != 37 || d.Archived != (d.UID == "expired") || (len(d.Pods) > 0) != (d.UID == "live") {
			t.Fatal("lost lane identity or reassigned a Pod", d)
		}
	}
	receipt.Role, receipt.Candidate, receipt.Seat = dispatchReducerRole, 0, 0
	expired = receipt
	expired.JobUID = "expired"
	inventory = makeInventory()
	if err := addSettledDispatches(&inventory, members, nil, []stagearchive.SettledDispatch{receipt, expired}); err != nil {
		t.Fatal(err)
	}
	for _, d := range inventory.Dispatches {
		if d.Role != dispatchReducerRole || d.JobRole != "planner" || d.Activity != "Merge approved proposals" {
			t.Fatal("lost merge activity", d)
		}
	}
}
