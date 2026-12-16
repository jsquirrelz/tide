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
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/go-chi/chi/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestBudgetStageAttribution(t *testing.T) {
	fixture, project, scope, task := stageArtifactFixture(t)
	if err := batchv1.AddToScheme(fixture.Client.Scheme()); err != nil {
		t.Fatal(err)
	}
	scope.Spec.Budget = &tidev1.BudgetEnvelope{AllocatedCents: 20}
	if err := fixture.Client.Update(context.Background(), scope); err != nil {
		t.Fatal(err)
	}
	h := DispatchesHandler{Client: fixture.Client, JobsReader: fixture.JobsReader, StageWorkspaceRoot: fixture.StageWorkspaceRoot}
	router := chi.NewRouter()
	router.Get("/projects/{name}/budget", h.GetBudget)
	response := httptest.NewRecorder()
	path := "/projects/" + project.Name + "/budget?namespace=" + project.Namespace + "&projectUid=" + string(project.UID) + "&scopeUid=" + string(task.UID)
	router.ServeHTTP(response, httptest.NewRequest("GET", path, nil))
	var result projectBudgetSnapshot
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &result) != nil {
		t.Fatalf("budget status %d: %s", response.Code, response.Body.String())
	}
	if len(result.Envelopes) != 1 || result.Envelopes[0].SettledCents != 1 || result.Envelopes[0].HeadroomCents != 19 || result.RecordedCents != 3 {
		t.Fatalf("executor and independent check must be counted separately: %+v", result)
	}
	if result.Attribution == nil || result.Attribution.Roles["executor"] != 1 || result.Attribution.Roles["taskCheck"] != 1 || result.Attribution.Unattributed != 1 {
		t.Fatalf("planner without a retained amount must remain unattributed: %+v", result.Attribution)
	}
	h.StageWorkspaceRoot = t.TempDir()
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest("GET", path, nil))
	result = projectBudgetSnapshot{}
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &result) != nil ||
		len(result.Envelopes) != 0 || result.AncestorCoverage == "" || result.RecordedCents != 3 {
		t.Fatalf("missing archive must hide envelope headroom and preserve Project accounting: %+v", result)
	}
}

func TestStageChargeAttributionRejectsAmbiguity(t *testing.T) {
	_, _, _, task := stageArtifactFixture(t)
	uid := string(task.UID)
	members := map[string]dispatchOwner{uid: {Name: task.Name, Kind: "Task", UID: uid}}
	entries := []dispatchMemberObject{{kind: "Task", object: task}}
	if currentStageCharges(1, members, entries) != nil ||
		currentStageCharges(100, members, append(entries, entries...)) != nil {
		t.Fatal("published charges in excess of the ledger or repeated an execution")
	}
	task.Status.StageExecution.OwnerUID = "foreign"
	if currentStageCharges(100, members, entries) != nil {
		t.Fatal("published a foreign charge")
	}
}

func TestBudgetIncludesPreJobNativeReservations(t *testing.T) {
	for _, state := range []string{"requested", "unknown", "settled", "missing-protection", "foreign-project", "executor", "check"} {
		t.Run(state, func(t *testing.T) {
			scheme := runtime.NewScheme()
			_ = tidev1.AddToScheme(scheme)
			_ = batchv1.AddToScheme(scheme)
			project := newProject("root", "ns", "")
			project.UID = "root-uid"
			project.Spec.TopologyMode = tidev1.TopologyModeStages
			project.Spec.Budget.AbsoluteCapCents = 100
			project.Status.Budget.CostSpentCents = 0
			stamp := metav1.NewTime(time.Unix(1000, 0))
			scope := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "retained-stage", Namespace: "ns", UID: "retained-stage-uid", Finalizers: []string{budget.StageAccountingFinalizer}}, Spec: tidev1.StageSpec{ProjectRef: tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}}, Status: tidev1.StageStatus{PlannerExecution: &tidev1.StagePlannerExecution{ID: "planning-attempt", OwnerUID: "retained-stage-uid", State: "Requested", RequestedAt: stamp, Reservation: &tidev1.StagePlannerReservation{Cents: 10, ReservedAt: stamp}}}}
			status, reserved := 200, int64(10)
			objects := make([]client.Object, 0, 3)
			objects = append(objects, project, scope)
			switch state {
			case "unknown", "settled":
				scope.Status.PlannerExecution.State = "Unknown"
				scope.Status.PlannerExecution.FinishedAt = &stamp
				if state == "settled" {
					scope.Status.PlannerExecution.Settled = true
					reserved = 0
				}
			case "missing-protection":
				scope.Finalizers = nil
				status = 503
			case "foreign-project":
				scope.Spec.ProjectRef.UID = "other-project"
				reserved = 0
			case "executor", "check":
				parent := tidev1.TaskStageRef{Name: "retained-parent", UID: "retained-parent-uid", Revision: 1}
				execution := &tidev1.StageTaskExecution{ID: "executor-attempt", OwnerUID: "retained-task-uid", Parent: parent, State: "Requested", RequestedAt: stamp, Reservation: &tidev1.StagePlannerReservation{Cents: 25, ReservedAt: stamp}}
				task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "retained-task", Namespace: "ns", UID: "retained-task-uid", Finalizers: []string{budget.StageTaskAccountingFinalizer}}, Spec: tidev1.TaskSpec{ProjectRef: &scope.Spec.ProjectRef, StageRef: &parent}, Status: tidev1.TaskStatus{StageExecution: execution}}
				reserved = 35
				if state == "check" {
					cost := int64(37)
					execution.State, execution.Settled, execution.SettledCostCents, execution.JobUID, execution.FinishedAt = "Completed", true, &cost, "original-executor-job", &stamp
					task.Status.StageCheckExecution = &tidev1.StageTaskCheckExecution{ID: "check-attempt", OwnerUID: string(task.UID), Parent: parent, ExecutorID: execution.ID, ExecutorJobUID: execution.JobUID, ExecutorInput: execution.Input, State: "Requested", RequestedAt: stamp, Reservation: &tidev1.StagePlannerReservation{Cents: 7, ReservedAt: stamp}}
					project.Status.Budget.CostSpentCents = cost
					reserved = 17
				}
				objects = append(objects, task)
			}
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()
			h := DispatchesHandler{Client: c, JobsReader: c}
			router := chi.NewRouter()
			router.Get("/projects/{name}/budget", h.GetBudget)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest("GET", "/projects/root/budget?namespace=ns&projectUid=root-uid", nil))
			if response.Code != status {
				t.Fatalf("status=%d want=%d: %s", response.Code, status, response.Body.String())
			}
			if status != 200 {
				return
			}
			var result projectBudgetSnapshot
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			count := 0
			if reserved > 0 {
				count = 1
				if state == "executor" || state == "check" {
					count = 2
				}
			}
			if result.ReservationCount != count || result.ReservedCents != reserved || result.ExplicitCapHeadroomCents == nil || *result.ExplicitCapHeadroomCents != 100-project.Status.Budget.CostSpentCents-reserved {
				t.Fatalf("native reservation/headroom lost: %+v", result)
			}
		})
	}
}

func TestBudgetRetainedReservationsAndSettlement(t *testing.T) {
	for _, state := range []string{"running", "complete", "acknowledged", "pending", "invalid-estimate", "replaced-project"} {
		t.Run(state, func(t *testing.T) {
			scheme := runtime.NewScheme()
			_ = tidev1.AddToScheme(scheme)
			_ = batchv1.AddToScheme(scheme)
			p := newProject("root", "ns", "Running")
			p.UID = "root-uid"
			p.Spec.Budget.AbsoluteCapCents = 1000
			p.Status.Budget.CostSpentCents = 300
			p.Status.Budget.UnknownCostDispatches = 1
			controller := true
			job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "tide-project-root-uid-1", Namespace: "ns", UID: "job-uid", Labels: map[string]string{"tideproject.k8s/project-uid": "root-uid", "tideproject.k8s/task-uid": "root-uid", "tideproject.k8s/role": "planner", "tideproject.k8s/attempt": "1", "tideproject.k8s/estimated-cost": "200"}, OwnerReferences: []metav1.OwnerReference{{APIVersion: tidev1.GroupVersion.String(), Kind: "Project", Name: p.Name, UID: p.UID, Controller: &controller}}}}
			status, reserved := 200, int64(200)
			uid := "root-uid"
			switch state {
			case "complete", "acknowledged":
				job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: "True"}}
				if state == "acknowledged" {
					p.Status.Budget.PlannerRolledUpUID = job.Name
					reserved = 0
				}
			case "pending":
				p.Status.Budget.PendingUsage = &tidev1.PendingUsageSettlement{}
				status = 503
			case "invalid-estimate":
				delete(job.Labels, "tideproject.k8s/estimated-cost")
				status = 503
			case "replaced-project":
				uid = "old-root"
				status = 409
			}
			foreign := job.DeepCopy()
			foreign.Name = "foreign-job"
			foreign.UID = "foreign-job-uid"
			foreign.Labels["tideproject.k8s/project-uid"] = "another-project"
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(p, job, foreign).Build()
			h := DispatchesHandler{Client: c}
			router := chi.NewRouter()
			router.Get("/projects/{name}/budget", h.GetBudget)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest("GET", "/projects/root/budget?namespace=ns&projectUid="+uid, nil))
			if response.Code != status {
				t.Fatalf("status=%d want=%d: %s", response.Code, status, response.Body.String())
			}
			if status != 200 {
				return
			}
			var result projectBudgetSnapshot
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.ProjectUID != "root-uid" || result.ReservedCents != reserved || result.RecordedCents != 300 || result.UnknownCostDispatches != 1 || result.ExplicitCapHeadroomCents == nil || *result.ExplicitCapHeadroomCents != 700-reserved {
				t.Fatalf("incorrect accounting: %+v", result)
			}
		})
	}
}

func TestProjectBudgetLimitProvenance(t *testing.T) {
	p := newProject("root", "ns", "Running")
	p.Spec.Budget = tidev1.BudgetConfig{}
	p.Status.Budget.CostSpentCents = 300
	rows := projectBudgetLimits(p, nil, 200)
	if rows[0].CapCents != nil || rows[1].CapCents != nil {
		t.Fatal("unknown defaults presented as unlimited")
	}
	p.Spec.Budget.AbsoluteCapCents = 2000
	defaults := budget.Defaults{AbsoluteCapCents: 1000, RollingWindowCapCents: 400}
	rows = projectBudgetLimits(p, &defaults, 200)
	if *rows[0].CapCents != 2000 || rows[0].Source != "Project" || *rows[0].HeadroomCents != 1500 {
		t.Fatalf("Project override lost: %+v", rows[0])
	}
	if *rows[1].CapCents != 400 || rows[1].Source != "installation configuration" || *rows[1].HeadroomCents != 0 {
		t.Fatalf("rolling default lost: %+v", rows[1])
	}
	rows = projectBudgetLimits(p, &budget.Defaults{}, 200)
	if rows[1].CapCents == nil || *rows[1].CapCents != 0 || rows[1].HeadroomCents != nil {
		t.Fatalf("configured unlimited misrepresented: %+v", rows[1])
	}
}

func TestBudgetSnapshotRejectsTruncationAndConcurrentSettlement(t *testing.T) {
	for _, state := range []string{"current", "truncated", "read-failed", "changed", "stale-scope"} {
		t.Run(state, func(t *testing.T) {
			scheme := runtime.NewScheme()
			_ = tidev1.AddToScheme(scheme)
			_ = batchv1.AddToScheme(scheme)
			p := newProject("root", "ns", "Running")
			p.UID = "root-uid"
			base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(p).Build()
			gets := 0
			c := interceptor.NewClient(base, interceptor.Funcs{
				Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
					if err := c.Get(ctx, key, obj, opts...); err != nil {
						return err
					}
					if _, ok := obj.(*tidev1.Project); ok {
						gets++
						if gets == 2 && state == "changed" {
							obj.SetResourceVersion("concurrent-settlement")
						}
					}
					return nil
				},
				List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
					if _, ok := list.(*batchv1.JobList); ok {
						options := &client.ListOptions{}
						options.ApplyOptions(opts)
						if options.Namespace != "ns" || options.Limit != dispatchInventoryLimit+1 || options.LabelSelector.String() != "tideproject.k8s/project-uid=root-uid" {
							t.Fatalf("unbounded or unscoped reservation read: %+v", options)
						}
						if state == "read-failed" {
							return errors.New("injected reservation read failure")
						}
						if state == "truncated" {
							list.SetContinue("more-jobs")
							return nil
						}
					}
					return c.List(ctx, list, opts...)
				},
			})
			h := DispatchesHandler{Client: c, JobsReader: c}
			router := chi.NewRouter()
			router.Get("/projects/{name}/budget", h.GetBudget)
			scopeUID := "root-uid"
			want := 200
			switch state {
			case "truncated":
				want = 422
			case "read-failed":
				want = 503
			case "changed":
				want = 409
			case "stale-scope":
				scopeUID = "deleted-uid"
				want = 409
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest("GET", "/projects/root/budget?namespace=ns&projectUid=root-uid&scopeUid="+scopeUID, nil))
			if response.Code != want {
				t.Fatalf("status=%d want=%d body=%s", response.Code, want, response.Body.String())
			}
			if want == 200 {
				var data projectBudgetSnapshot
				if err := json.Unmarshal(response.Body.Bytes(), &data); err != nil {
					t.Fatal(err)
				}
				if data.ScopeUID != scopeUID {
					t.Fatalf("scope identity lost: %+v", data)
				}
			}
		})
	}
}

func TestStageBudgetRetriesOnlyConfirmedAdvances(t *testing.T) {
	for _, tc := range []struct {
		name                string
		status, inventories int
	}{
		{"settlement", 200, 2},
		{"replaced", 409, 1},
		{"deleting", 409, 1},
		{"unstable", 409, 1},
		{"exhausted", 409, stageSnapshotAttempts},
		{"pending", 503, 1},
		{"read failure", 503, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scheme := runtime.NewScheme()
			_ = tidev1.AddToScheme(scheme)
			_ = batchv1.AddToScheme(scheme)
			project := newProject("root", "ns", "Running")
			project.UID = "root-uid"
			project.Spec.TopologyMode = tidev1.TopologyModeStages
			project.Spec.Budget.AbsoluteCapCents = 100
			base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project).Build()
			reads, inventories := 0, 0
			reader := interceptor.NewClient(base, interceptor.Funcs{
				Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
					if err := c.Get(ctx, key, obj, opts...); err != nil {
						return err
					}
					p, ok := obj.(*tidev1.Project)
					if !ok {
						return nil
					}
					reads++
					// The first Job inventory races a settlement. The newer
					// version must be confirmed before rebuilding the inventory.
					version := min(inventories, 1)
					if tc.name == "exhausted" {
						version = inventories
					}
					p.ResourceVersion = strconv.Itoa(10 + version)
					p.Status.Budget.CostSpentCents = int64(11 + version)
					if reads > 1 {
						switch tc.name {
						case "replaced":
							p.UID = "new-uid"
						case "deleting":
							now := metav1.Now()
							p.DeletionTimestamp = &now
						case "unstable":
							p.ResourceVersion = strconv.Itoa(10 + reads)
						case "pending":
							p.Status.Budget.PendingUsage = &tidev1.PendingUsageSettlement{}
						case "read failure":
							return errors.New("project recheck failed")
						}
					}
					return nil
				},
				List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
					if _, ok := list.(*batchv1.JobList); ok {
						inventories++
					}
					return c.List(ctx, list, opts...)
				},
			})
			h := DispatchesHandler{Client: reader, JobsReader: reader}
			router := chi.NewRouter()
			router.Get("/projects/{name}/budget", h.GetBudget)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest("GET", "/projects/root/budget?namespace=ns&projectUid=root-uid&scopeUid=root-uid", nil))
			if w.Code != tc.status || inventories != tc.inventories {
				t.Fatalf("status=%d inventories=%d: %s", w.Code, inventories, w.Body.String())
			}
			if tc.status == 200 {
				var got projectBudgetSnapshot
				if json.Unmarshal(w.Body.Bytes(), &got) != nil || got.RecordedCents != 12 || got.ExplicitCapHeadroomCents == nil || *got.ExplicitCapHeadroomCents != 88 || got.ScopeUID != "root-uid" {
					t.Fatalf("stale accounting after settlement: %s", w.Body.String())
				}
			}
		})
	}
}

func TestStageChargeAttributionIncludesRetainedRoundOnce(t *testing.T) {
	ref := tidev1.ScopeRef{Kind: "Stage", UID: "owner", Name: "root"}
	members := map[string]dispatchOwner{ref.UID: {Kind: ref.Kind, Name: ref.Name, UID: ref.UID}}
	scope := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: ref.Name, UID: "owner"}}
	objects := []dispatchMemberObject{{kind: ref.Kind, object: scope}}
	rows := make([]stage.SettledDispatch, 0, 7)
	for i, role := range []string{"planner", "planner", "verifier", "verifier", "verifier", "verifier", "reducer"} {
		id := string(rune('a' + i))
		rows = append(rows, stage.SettledDispatch{ID: id, JobUID: "job-" + id, Owner: ref, Role: role, CostCents: 37})
		if role == "verifier" {
			rows[i].Candidate = int32(i / 2)
		}
	}
	scope.Status.PlannerExecution = &tidev1.StagePlannerExecution{ID: "g", OwnerUID: ref.UID, JobUID: "job-g", Settled: true, SettledCostCents: new(int64(37))}
	got := currentStageCharges(260, members, objects, rows...)
	if got == nil || got.Unattributed != 1 || got.Roles["planner"] != 74 || got.Roles["planningReview"] != 148 || got.Roles["reducer"] != 37 {
		t.Fatal("incomplete round or double-counted merge", got)
	}
	for _, alter := range []func(*stage.SettledDispatch){
		func(row *stage.SettledDispatch) { row.CostCents++ },
		func(row *stage.SettledDispatch) { row.JobUID = "other" },
		func(row *stage.SettledDispatch) { row.Role = "executor" },
	} {
		current := rows[6]
		alter(&current)
		if currentStageCharges(260, members, objects, current) != nil {
			t.Fatal("attributed conflicting charge")
		}
	}
	if currentStageCharges(258, members, objects, rows...) != nil {
		t.Fatal("attributed charges beyond the Project total")
	}
}
