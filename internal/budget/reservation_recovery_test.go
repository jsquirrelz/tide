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

package budget

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

// Exercise the public recovery and subtree paths against the same durable
// objects. Job activity is scheduling state, not proof of financial settlement.
func TestOutstandingObligationViews(t *testing.T) {
	for _, state := range []string{"queued", "running", "completed", "failed", "acknowledged", "missing_estimate", "invalid_estimate", "missing_source", "replaced_source", "wrong_attempt", "known_zero", "negative_estimate", "missing_role_and_estimate"} {
		t.Run(state, func(t *testing.T) {
			project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "default", UID: "project-uid"}}
			task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: "default", UID: "task-uid"}, Status: tidev1.TaskStatus{Attempt: 1}}
			job := makeJobWithCostLabel("tide-task-task-uid-1", string(task.UID), 250, 0)
			job.UID = "job-uid"
			job.Labels["tideproject.k8s/project-uid"] = string(project.UID)
			job.Labels["tideproject.k8s/role"] = "executor"
			job.Labels["tideproject.k8s/attempt"] = "1"
			job.Labels["tideproject.k8s/attempt"] = "1"
			controller := true
			job.OwnerReferences = []metav1.OwnerReference{{APIVersion: tidev1.GroupVersion.String(), Kind: "Task", Name: task.Name, UID: task.UID, Controller: &controller}}
			want, wantError := int64(250), false
			switch state {
			case "wrong_attempt":
				job.Labels["tideproject.k8s/attempt"] = "2"
				wantError = true
			case "known_zero":
				job.Labels[reservedCostLabel] = "0"
				want = 0
			case "negative_estimate":
				job.Labels[reservedCostLabel] = "-1"
				wantError = true
			case "missing_role_and_estimate":
				delete(job.Labels, "tideproject.k8s/role")
				delete(job.Labels, reservedCostLabel)
				wantError = true
			case "running":
				job.Status.Active = 1
			case "completed", "acknowledged":
				job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: "True"}}
				if state == "acknowledged" {
					task.Status.ExecutorRolledUpUID = job.Name
					want = 0
				}
			case "failed":
				job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: "True"}}
			case "missing_estimate":
				delete(job.Labels, reservedCostLabel)
				wantError = true
			case "invalid_estimate":
				job.Labels[reservedCostLabel] = "not-cents"
				wantError = true
			case "missing_source", "replaced_source":
				task.UID = types.UID("replacement")
				wantError = true
			}
			scheme := runtime.NewScheme()
			if err := tidev1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			if err := batchv1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			objects := []client.Object{project, job}
			if state != "missing_source" {
				objects = append(objects, task)
			}
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()
			store := NewRecoveringReservationStore()
			err := RederiveReservations(context.Background(), c, store)
			if (err != nil) != wantError || (!wantError && store.ReservedFor("task-uid") != want) || (wantError && store.RecoveryReady()) {
				t.Errorf("recovery: reserved=%d ready=%v err=%v; want amount=%d error=%v", store.ReservedFor("task-uid"), store.RecoveryReady(), err, want, wantError)
			}
			got, err := SubtreeReservedFromJobs(context.Background(), c, "default", []string{"task-uid"})
			if (err != nil) != wantError || (!wantError && got != want) {
				t.Errorf("subtree: reserved=%d err=%v; want amount=%d error=%v", got, err, want, wantError)
			}
		})
	}
}

func TestRecoveredReservationsProjectIsolation(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = tidev1.AddToScheme(scheme)
	_ = batchv1.AddToScheme(scheme)
	objects := make([]client.Object, 0, 6)
	projects := make([]*tidev1.Project, 0, 2)
	for _, name := range []string{"one", "two"} {
		p := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", UID: types.UID(name)}}
		p.Spec.Budget.AbsoluteCapCents = 400
		task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", UID: types.UID(name + "-task")}, Status: tidev1.TaskStatus{Attempt: 1}}
		job := makeJobWithCostLabel("tide-task-"+string(task.UID)+"-1", string(task.UID), 250, 1)
		job.UID = types.UID(name + "-job")
		job.Labels["tideproject.k8s/project-uid"] = string(p.UID)
		job.Labels["tideproject.k8s/role"] = "executor"
		job.Labels["tideproject.k8s/attempt"] = "1"
		job.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(task, tidev1.GroupVersion.WithKind("Task"))}
		objects = append(objects, p, task, job)
		projects = append(projects, p)
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()
	store := NewRecoveringReservationStore()
	if err := RederiveReservations(context.Background(), c, store); err != nil {
		t.Fatal(err)
	}
	for _, p := range projects {
		if !store.HasHeadroom(p, 100) {
			t.Errorf("Project %s lost headroom to another Project's reservation", p.Name)
		}
	}
}

func TestReservationRecoveryPublication(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprintf("read_failure=%v", fail), func(t *testing.T) {
			store := NewRecoveringReservationStore()
			store.Reserve("old", 7)
			base := newReservationFakeClient(t, makeJobWithCostLabel("running", "current", 250, 1))
			watch, ok := base.(client.WithWatch)
			if !ok {
				t.Fatal("fixture requires fake client watch support")
			}
			entered, release := make(chan struct{}), make(chan struct{})
			c := interceptor.NewClient(watch, interceptor.Funcs{List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				if _, isJobs := list.(*batchv1.JobList); !isJobs {
					return c.List(ctx, list, opts...)
				}
				close(entered)
				<-release
				if fail {
					return errors.New("fixture API unavailable")
				}
				return c.List(ctx, list, opts...)
			}})
			done := make(chan error, 1)
			go func() { done <- RederiveReservations(context.Background(), c, store) }()
			<-entered
			if store.RecoveryReady() || store.HasHeadroom(nil, 1) || store.TotalReserved() != 7 {
				t.Error("recovery admitted work or published partial state during its read")
			}
			close(release)
			err := <-done
			if fail {
				if err == nil || store.RecoveryReady() || store.TotalReserved() != 7 {
					t.Errorf("failed read opened admission or changed reservations: ready=%v total=%d err=%v", store.RecoveryReady(), store.TotalReserved(), err)
				}
				if err := RederiveReservations(context.Background(), base, store); err != nil {
					t.Fatal(err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if !store.RecoveryReady() || store.ReservedFor("old") != 0 || store.ReservedFor("current") != 250 || store.TotalReserved() != 250 {
				t.Errorf("recovery did not atomically replace the snapshot: ready=%v total=%d", store.RecoveryReady(), store.TotalReserved())
			}
		})
	}
}

func TestReserveGroupSnapshotAtomic(t *testing.T) {
	store := NewReservationStore()
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "default", UID: "group"}}
	other := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "default", UID: "other"}}
	store.ReserveForProject(other, "other-task", 11)
	one, two := map[string]int64{}, map[string]int64{}
	const members = 4096
	for i := range members {
		key := fmt.Sprintf("task-%d", i)
		one[key], two[key] = 1, 2
	}
	store.ReserveGroupForProject(project, one)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 128 {
			store.ReserveGroupForProject(project, two)
			store.ReserveGroupForProject(project, one)
		}
	}()
	defer func() { <-done }()
	for range 512 {
		if store.TotalReservedForProject(other) != 11 {
			t.Fatal("group mutation changed another Project")
		}
		total := store.TotalReservedForProject(project)
		if total != members && total != 2*members {
			t.Fatalf("group reservation became partially visible: %d", total)
		}
	}
}

func TestReservationRecoverySharedKeyUsesMaximum(t *testing.T) {
	// Panel Jobs repeat one shared reservation key. Listing order must not
	// replace its larger estimate with a smaller one.
	reader := newReservationFakeClient(t,
		makeJobWithCostLabel("a-larger", "shared", 500, 1),
		makeJobWithCostLabel("z-smaller", "shared", 250, 1),
	)
	store := NewRecoveringReservationStore()
	if err := RederiveReservations(context.Background(), reader, store); err != nil {
		t.Fatal(err)
	}
	if !store.RecoveryReady() || store.TotalReserved() != 500 {
		t.Fatalf("shared reservation depended on Job order: total=%d", store.TotalReserved())
	}
}

func TestOutstandingObligationFamilies(t *testing.T) {
	for _, family := range []string{"project-planner", "project-verifier", "milestone-planner", "milestone-verifier", "phase-planner", "phase-verifier", "plan-planner", "plan-verifier", "task-executor", "task-verifier", "task-panel", "filter", "tournament"} {
		for _, acknowledged := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/ack=%v", family, acknowledged), func(t *testing.T) {
				p := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "default", UID: "project-uid"}}
				meta := metav1.ObjectMeta{Name: "source", Namespace: "default", UID: "source-uid"}
				var source client.Object
				var marker *string
				kind, level, role := "", "", ""
				switch family {
				case "project-planner", "project-verifier":
					source, kind, level = p, "Project", "project"
					marker = &p.Status.Budget.PlannerRolledUpUID
					if family == "project-verifier" {
						marker = &p.Status.VerifierRolledUpUID
					}
				case "milestone-planner", "milestone-verifier":
					s := &tidev1.Milestone{ObjectMeta: meta}
					source, kind, level = s, "Milestone", "milestone"
					marker = &s.Status.MilestoneRolledUpUID
					if family == "milestone-verifier" {
						marker = &s.Status.VerifierRolledUpUID
					}
				case "phase-planner", "phase-verifier":
					s := &tidev1.Phase{ObjectMeta: meta}
					source, kind, level = s, "Phase", "phase"
					marker = &s.Status.PhaseRolledUpUID
					if family == "phase-verifier" {
						marker = &s.Status.VerifierRolledUpUID
					}
				case "plan-planner", "plan-verifier":
					s := &tidev1.Plan{ObjectMeta: meta}
					source, kind, level = s, "Plan", "plan"
					marker = &s.Status.PlanRolledUpUID
					if family == "plan-verifier" {
						marker = &s.Status.VerifierRolledUpUID
					}
				default:
					s := &tidev1.Task{ObjectMeta: meta, Status: tidev1.TaskStatus{Attempt: 1}}
					source, kind, level = s, "Task", "task"
					marker = &s.Status.VerifierRolledUpUID
					if family == "task-executor" {
						marker = &s.Status.ExecutorRolledUpUID
					}
					if family == "filter" || family == "tournament" {
						s.Status.Attempt = 0
						marker = &s.Status.ReduceRolledUpUID
					}
				}
				role = "verifier"
				if strings.HasSuffix(family, "planner") {
					role = "planner"
				}
				if family == "task-executor" {
					role = "executor"
				}
				uid := string(source.GetUID())
				id := fmt.Sprintf("tide-%s-%s-1", level, uid)
				if role == "verifier" {
					id = fmt.Sprintf("tide-verifier-%s-%s-1", level, uid)
				}
				count := 1
				if family == "task-panel" || family == "tournament" {
					count = 3
				}
				var objects []client.Object
				if source != p {
					objects = append(objects, source)
				}
				objects = append(objects, p)
				if family == "filter" || family == "tournament" {
					id = ReduceDispatchID(source.(*tidev1.Task))
					uid = "candidate-uid"
				}
				if acknowledged {
					*marker = id
				}
				for seat := 0; seat < count; seat++ {
					name := id
					if family == "task-panel" {
						name += fmt.Sprintf("-seat%d", seat)
					}
					if family == "filter" {
						name = "tide-verifier-filter-candidate-uid-1"
					}
					if family == "tournament" {
						name = fmt.Sprintf("tide-tourn-panel-candidate-uid-s%d", seat)
					}
					j := makeJobWithCostLabel(name, uid, 250, 1)
					j.UID = types.UID(fmt.Sprintf("job-%d", seat))
					j.Labels["tideproject.k8s/project-uid"] = string(p.UID)
					j.Labels["tideproject.k8s/role"] = role
					j.Labels["tideproject.k8s/level"] = level
					j.Labels["tideproject.k8s/attempt"] = "1"
					if family == "filter" || family == "tournament" {
						j.Labels["tideproject.k8s/filter-verifier"] = "true"
						j.Annotations = map[string]string{ReduceDispatchAnnotation: id}
					}
					if count > 1 {
						j.Labels["tideproject.k8s/verify-seat"] = fmt.Sprint(seat)
					}
					if acknowledged {
						j.Status.Active = 0
						j.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: "True"}}
					}
					j.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(source, tidev1.GroupVersion.WithKind(kind))}
					objects = append(objects, j)
				}
				scheme := runtime.NewScheme()
				_ = tidev1.AddToScheme(scheme)
				_ = batchv1.AddToScheme(scheme)
				c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()
				if acknowledged && source != p {
					lane := role
					if role == "planner" {
						lane = ""
					}
					if family == "filter" || family == "tournament" {
						lane = "reduce"
					}
					if err := retainJobAcknowledgements(context.Background(), c, c, p, source, lane, id); err != nil {
						t.Fatal(err)
					}
					if err := c.Delete(context.Background(), source); err != nil {
						t.Fatal(err)
					}
				}
				store := NewRecoveringReservationStore()
				if err := RederiveReservations(context.Background(), c, store); err != nil {
					t.Fatal(err)
				}
				want := int64(250)
				if family == "tournament" {
					want *= 3
				}
				if acknowledged {
					want = 0
				}
				if got := store.TotalReservedForProject(p); got != want {
					t.Fatalf("recovered=%d want=%d", got, want)
				}
				got, err := SubtreeReservedFromJobs(context.Background(), c, "default", []string{uid})
				if err != nil || got != want {
					t.Fatalf("subtree=%d err=%v want=%d", got, err, want)
				}
				if !acknowledged && (family == "filter" || family == "tournament") {
					key := uid + "-filter"
					if family == "tournament" {
						key += "-seat0"
					}
					if store.ReservedFor(key) != 250 || store.ReservedFor(uid) != 0 {
						t.Fatal("derived reservation collapsed into candidate executor key")
					}
				}
			})
		}
	}
}

// reservationFixtureObjects upgrades the old label-only fixtures to real
// verifier dispatch cohorts. In these fixtures inactive means explicitly paid;
// TestOutstandingObligationViews separately covers inactive-but-unsettled Jobs.
func reservationFixtureObjects(objects ...client.Object) []client.Object {
	objects = append([]client.Object(nil), objects...)
	tasks := map[string]*tidev1.Task{}
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "reservation-project", Namespace: "default", UID: "reservation-project-uid"}}
	projectPresent := false
	for _, obj := range objects {
		if task, ok := obj.(*tidev1.Task); ok {
			tasks[string(task.UID)] = task
		}
		if p, ok := obj.(*tidev1.Project); ok {
			project, projectPresent = p, true
		}
	}
	if !projectPresent {
		objects = append(objects, project)
	}
	for i, obj := range objects {
		job, ok := obj.(*batchv1.Job)
		if !ok || job.Labels[reservedCostLabel] == "" || job.Labels[levelLabel] == systemLevel || job.Labels["tideproject.k8s/role"] != "" {
			continue
		}
		uid := job.Labels[taskUIDLabel]
		task := tasks[uid]
		if task == nil {
			task = &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: uid, Namespace: job.Namespace, UID: types.UID(uid)}}
			tasks[uid] = task
			objects = append(objects, task)
		}
		task.Status.Attempt = 1
		id := "tide-verifier-task-" + uid + "-1"
		job.Name = fmt.Sprintf("%s-seat%d", id, i)
		job.UID = types.UID(fmt.Sprintf("fixture-job-%d", i))
		job.Labels["tideproject.k8s/role"] = "verifier"
		job.Labels["tideproject.k8s/verify-seat"] = fmt.Sprint(i)
		job.Labels["tideproject.k8s/attempt"] = "1"
		job.Labels[projectUIDLabel] = string(project.UID)
		job.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(task, tidev1.GroupVersion.WithKind("Task"))}
		if job.Status.Active == 0 {
			job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: "True"}}
			task.Status.VerifierRolledUpUID = id
		}
	}
	return objects
}

func newReservationFakeClient(t *testing.T, objects ...client.Object) client.Client {
	t.Helper()
	scheme := runtime.NewScheme()
	_ = tidev1.AddToScheme(scheme)
	_ = batchv1.AddToScheme(scheme)
	return fake.NewClientBuilder().WithScheme(scheme).WithObjects(reservationFixtureObjects(objects...)...).Build()
}

func TestObligationReadFailuresPreserveRecoveryBarrier(t *testing.T) {
	for _, failure := range []string{"projects", "source"} {
		t.Run(failure, func(t *testing.T) {
			base := newReservationFakeClient(t, makeJobWithCostLabel("job", "source", 250, 1)).(client.WithWatch)
			unavailable := fmt.Errorf("fixture %s API unavailable", failure)
			c := interceptor.NewClient(base, interceptor.Funcs{
				List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
					if _, ok := list.(*tidev1.ProjectList); ok && failure == "projects" {
						return unavailable
					}
					return c.List(ctx, list, opts...)
				},
				Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
					if _, ok := obj.(*tidev1.Task); ok && failure == "source" {
						return unavailable
					}
					return c.Get(ctx, key, obj, opts...)
				},
			})
			store := NewRecoveringReservationStore()
			store.Reserve("previous", 7)
			if err := RederiveReservations(context.Background(), c, store); !errors.Is(err, unavailable) || store.RecoveryReady() || store.TotalReserved() != 7 {
				t.Fatalf("failed read published partial snapshot: err=%v ready=%v total=%d", err, store.RecoveryReady(), store.TotalReserved())
			}
			if amount, err := SubtreeReservedFromJobs(context.Background(), c, "default", []string{"source"}); !errors.Is(err, unavailable) || amount != 0 {
				t.Fatalf("subtree consumed partial results: amount=%d err=%v", amount, err)
			}
		})
	}
}

func TestProjectHeadroomCannotOverflow(t *testing.T) {
	p := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "default", UID: "project"}}
	p.Spec.Budget.AbsoluteCapCents = math.MaxInt64
	p.Status.Budget.CostSpentCents = 1
	store := NewReservationStore()
	store.ReserveForProject(p, "task", math.MaxInt64)
	if store.HasHeadroom(p, 1) {
		t.Fatal("overflow turned exhausted budget into headroom")
	}
}

func TestObligationProjectReadsStayInJobNamespace(t *testing.T) {
	base := newReservationFakeClient(t, makeJobWithCostLabel("job", "source", 250, 1)).(client.WithWatch)
	c := interceptor.NewClient(base, interceptor.Funcs{List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
		if _, ok := list.(*tidev1.ProjectList); ok {
			options := &client.ListOptions{}
			for _, o := range opts {
				o.ApplyToList(options)
			}
			if options.Namespace != "default" {
				return fmt.Errorf("fixture forbids cluster-wide Project access")
			}
		}
		return c.List(ctx, list, opts...)
	}})
	amount, err := SubtreeReservedFromJobs(context.Background(), c, "default", []string{"source"})
	if err != nil || amount != 250 {
		t.Fatalf("namespaced reader could not project its own Jobs: amount=%d err=%v", amount, err)
	}
}

func TestReceiptRetentionBeforeRecovery(t *testing.T) {
	for _, state := range []string{"queued", "completed", "acknowledged", "write_failed", "response_lost", "read_failed", "identity_changed", "missing_estimate"} {
		t.Run(state, func(t *testing.T) {
			ctx := context.Background()
			project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "default", UID: "project-uid"}}
			task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: "default", UID: "task-uid"}, Status: tidev1.TaskStatus{Attempt: 1}}
			job := makeJobWithCostLabel("tide-task-task-uid-1", string(task.UID), 250, 0)
			job.UID = "job-uid"
			job.Labels[projectUIDLabel] = string(project.UID)
			job.Labels["tideproject.k8s/role"] = "executor"
			job.Labels["tideproject.k8s/attempt"] = "1"
			job.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(task, tidev1.GroupVersion.WithKind("Task"))}
			job.Spec.TTLSecondsAfterFinished = new(int32(600))
			if state != "queued" {
				job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: "True"}}
			}
			if state == "acknowledged" {
				task.Status.ExecutorRolledUpUID = job.Name
			}
			if state == "identity_changed" {
				job.OwnerReferences[0].UID = "other"
			}
			if state == "missing_estimate" {
				delete(job.Labels, reservedCostLabel)
			}
			scheme := runtime.NewScheme()
			_ = batchv1.AddToScheme(scheme)
			_ = tidev1.AddToScheme(scheme)
			unrelated := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "reporter", Namespace: "default"}, Spec: batchv1.JobSpec{TTLSecondsAfterFinished: new(int32(300))}}
			base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, task, job, unrelated).Build()
			injected := false
			c := interceptor.NewClient(base, interceptor.Funcs{
				List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
					if state == "read_failed" && !injected {
						injected = true
						return errors.New("fixture list unavailable")
					}
					return cl.List(ctx, list, opts...)
				},
				Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
					if !injected && (state == "write_failed" || state == "response_lost") {
						injected = true
						if state == "response_lost" {
							if err := cl.Patch(ctx, obj, patch, opts...); err != nil {
								return err
							}
						}
						return errors.New("fixture retention write interrupted")
					}
					return cl.Patch(ctx, obj, patch, opts...)
				},
			})
			store := NewReservationStore()
			store.Reserve("prior", 99)
			err := RecoverRetainedReservations(ctx, c, c, store)
			fault := state == "write_failed" || state == "response_lost" || state == "read_failed" || state == "identity_changed" || state == "missing_estimate"
			if fault {
				if err == nil || store.RecoveryReady() || store.TotalReserved() != 99 {
					t.Fatalf("failed retention opened admission: %v", err)
				}
				if state == "identity_changed" {
					return
				}
				if state == "missing_estimate" {
					if err := base.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil {
						t.Fatal(err)
					}
					if job.Spec.TTLSecondsAfterFinished != nil {
						t.Fatal("legacy estimate error left evidence expiring")
					}
					return
				}
				err = RecoverRetainedReservations(ctx, c, c, store)
			}
			if err != nil || !store.RecoveryReady() {
				t.Fatalf("retention recovery failed: %v", err)
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil {
				t.Fatal(err)
			}
			if job.Spec.TTLSecondsAfterFinished != nil {
				t.Fatal("receipt still expires")
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(unrelated), unrelated); err != nil {
				t.Fatal(err)
			}
			if unrelated.Spec.TTLSecondsAfterFinished == nil || *unrelated.Spec.TTLSecondsAfterFinished != 300 {
				t.Fatal("unrelated Job lifecycle changed")
			}
			want := int64(250)
			if state == "acknowledged" {
				want = 0
			}
			if store.TotalReserved() != want {
				t.Fatalf("reservation=%d want %d", store.TotalReserved(), want)
			}
		})
	}
}
