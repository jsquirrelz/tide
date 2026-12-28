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

package podjob

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

type groupFixture struct {
	client.Client
	profiles map[string]dispatch.InferenceEndpoint
}

func newGroupFixture(t *testing.T) *groupFixture {
	t.Helper()
	raw, err := os.ReadFile("../../../examples/inference/shared-server-endpoints.json")
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := dispatch.ParseInferenceEndpoints(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{corev1.AddToScheme, batchv1.AddToScheme, tidev1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	// Allow two namespaces and make the alias caps looser than the group.
	for name, p := range profiles {
		p.Namespaces = []string{"agents", "other"}
		p.MaxConcurrent = 2
		profiles[name] = p.WithDigest()
	}
	separate := profiles["planning-model"]
	separate.Name, separate.CapacityGroup = "separate", "independent"
	profiles[separate.Name] = separate.WithDigest()
	builder := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&batchv1.Job{}, &corev1.Pod{})
	for _, ns := range separate.Namespaces {
		for _, name := range []string{"planning-model-key", "coding-model-key", "model-server-ca"} {
			builder.WithObjects(&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name},
				Data: map[string][]byte{"api-key": []byte("fixture"), "ca.crt": []byte("fixture")}})
		}
	}
	return &groupFixture{Client: builder.Build(), profiles: profiles}
}

// withObjects copies the fixture's objects into a client that also holds these.
// Create cannot store a deletion or a Job status.
func (f *groupFixture) withObjects(t *testing.T, objects ...client.Object) client.Client {
	t.Helper()
	builder := fake.NewClientBuilder().WithScheme(f.Scheme()).WithStatusSubresource(&batchv1.Job{}, &corev1.Pod{})
	for _, list := range []client.ObjectList{&corev1.SecretList{}, &tidev1.ProjectList{}, &tidev1.TaskList{}} {
		if err := f.List(t.Context(), list); err != nil {
			t.Fatal(err)
		}
		builder.WithLists(list)
	}
	return builder.WithObjects(objects...).Build()
}

func (f *groupFixture) admission() *EndpointAdmission {
	return &EndpointAdmission{Reader: endpointPreflightReader{Reader: f.Client}, Profiles: f.profiles, ReadyForDispatch: func() bool { return true }}
}

func (f *groupFixture) job(t *testing.T, ns, id, alias string, role JobKind) (*batchv1.Job, dispatch.ProviderSpec) {
	t.Helper()
	o := namedOptions(t, role)
	o.ProjectUID = "project-" + id
	o.Project.Namespace, o.Project.Name, o.Project.UID = ns, o.ProjectUID, types.UID(o.ProjectUID)
	o.Task.Namespace, o.Task.Name, o.Task.UID = ns, "task-"+id, types.UID("task-"+id)
	o.Task.Status.Attempt = 1
	for _, obj := range []client.Object{o.Project, o.Task} {
		if err := f.Create(t.Context(), obj); err != nil {
			t.Fatal(err)
		}
	}
	e := f.profiles[alias]
	p := dispatch.ProviderSpec{Endpoint: &e, EndpointRef: alias, Vendor: e.Vendor(), Model: e.Model}
	o.EnvelopeInJSON, _ = json.Marshal(dispatch.EnvelopeIn{Provider: p, SignedToken: o.SignedToken, TaskUID: string(o.Task.UID)})
	job, err := BuildJobSpecChecked(o)
	if err != nil {
		t.Fatal(err)
	}
	job.UID = types.UID("job-" + id)
	job.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(o.Task, tidev1.GroupVersion.WithKind("Task"))}
	job.Spec.Suspend = new(true)
	return job, p
}

func TestSharedCapacityRaceAndRestart(t *testing.T) {
	ctx := t.Context()
	f := newGroupFixture(t)
	a := f.admission()
	first, p1 := f.job(t, "agents", "first", "planning-model", JobKindExecutor)
	second, p2 := f.job(t, "other", "second", "coding-model", JobKindExecutor)
	jobs := []*batchv1.Job{first, second}
	providers := []dispatch.ProviderSpec{p1, p2}
	var intents atomic.Int32
	start := make(chan struct{})
	results := make(chan error, 2)
	for i, j := range jobs {
		go func() {
			<-start
			results <- a.CreateWithIntent(ctx, f, j, func(held context.Context) error {
				intents.Add(1)
				return a.CheckProviderCapacity(held, j.Namespace, providers[i], nil)
			})
		}()
	}
	close(start)
	left, right := <-results, <-results
	if left != nil {
		left, right = right, left
	}
	if left != nil || !errors.Is(right, ErrEndpointCapacityExhausted) || intents.Load() != 1 {
		t.Fatalf("expected one commit and one retryable hold, got %v / %v, intents=%d", left, right, intents.Load())
	}
	if hold, ok := stageadmission.OutcomeOf(right); !ok || hold.Reason != "EndpointCapacityExhausted" || hold.After <= 0 {
		t.Fatal("shared capacity must report a retryable endpoint hold")
	}
	if first.ResourceVersion == "" {
		first, second, p1, p2 = second, first, p2, p1
	}
	a = f.admission()
	if err := a.CheckExisting(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := a.CheckProviderCapacity(ctx, first.Namespace, p1, first); err != nil {
		t.Fatal(err)
	}
	if err := a.CheckProviderCapacity(ctx, second.Namespace, p2, nil); !errors.Is(err, ErrEndpointCapacityExhausted) {
		t.Fatalf("preflight lost shared slot: %v", err)
	}
	for _, kind := range []JobKind{JobKindPlanner, JobKindVerifier, JobKindExecutor} {
		j, _ := f.job(t, "agents", string(kind), p2.EndpointRef, kind)
		if err := a.Create(ctx, f, j); !errors.Is(err, ErrEndpointCapacityExhausted) {
			t.Fatalf("%s bypassed busy group: %v", kind, err)
		}
	}
	other, _ := f.job(t, "agents", "independent", "separate", JobKindExecutor)
	if err := a.Create(ctx, f, other); err != nil {
		t.Fatalf("unrelated capacity blocked: %v", err)
	}
	first.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue}}
	if err := f.Status().Update(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := a.Create(ctx, f, second); err != nil {
		t.Fatalf("held Job failed to resume after failure: %v", err)
	}
}

type groupCreateFailure struct {
	client.Client
	persist bool
}

var errLostResponse = errors.New("lost create response")

func (c groupCreateFailure) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	if c.persist {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := c.Client.Create(ctx, obj, opts...); err != nil {
			return err
		}
	}
	return errLostResponse
}

func TestCapacityGroupCreationFailures(t *testing.T) {
	for _, scenario := range []string{"cancel before intent", "failed intent", "failed create", "lost response after commit", "incomplete pods", "missing label", "template mismatch", "changed revision"} {
		t.Run(scenario, func(t *testing.T) {
			f := newGroupFixture(t)
			first, p := f.job(t, "agents", "first", "planning-model", JobKindExecutor)
			next, _ := f.job(t, "agents", "next", "coding-model", JobKindExecutor)
			a := f.admission()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var writer client.Client = f
			committed := scenario == "lost response after commit"
			wantIntent := false
			switch scenario {
			case "cancel before intent":
				cancel()
			case "failed intent":
				wantIntent = true
			case "failed create", "lost response after commit":
				wantIntent = true
				writer = groupCreateFailure{Client: f, persist: committed}
			case "incomplete pods":
				a.Reader = endpointPreflightReader{Reader: f, afterList: func(list client.ObjectList) error {
					if _, ok := list.(*corev1.PodList); ok {
						list.SetContinue("more")
					}
					return nil
				}}
			case "missing label":
				delete(first.Labels, EndpointLabel)
			case "template mismatch":
				first.Spec.Template.Annotations[EndpointAnnotation] = next.Annotations[EndpointAnnotation]
			case "changed revision":
				current := *p.Endpoint
				current.Revision = "replacement"
				f.profiles[current.Name] = current.WithDigest()
			}
			called := false
			err := a.CreateWithIntent(ctx, writer, first, func(context.Context) error {
				called = true
				if scenario == "failed intent" {
					return errors.New("intent failed")
				}
				cancel() // A successful commit must finish despite caller shutdown.
				return nil
			})
			if err == nil || called != wantIntent || committed && !errors.Is(err, errLostResponse) {
				t.Fatalf("intent=%v err=%v", called, err)
			}
			err = f.admission().Create(t.Context(), f, next)
			if committed && !errors.Is(err, ErrEndpointCapacityExhausted) || !committed && err != nil {
				t.Fatalf("incorrect capacity after restart: %v", err)
			}
		})
	}
}

func TestCapacityGroupSurvivesProfileChangesAndOrphanPods(t *testing.T) {
	ctx := t.Context()
	f := newGroupFixture(t)
	first, p := f.job(t, "agents", "original", "planning-model", JobKindExecutor)
	next, _ := f.job(t, "agents", "next", "coding-model", JobKindExecutor)
	if err := f.admission().Create(ctx, f, first); err != nil {
		t.Fatal(err)
	}
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "worker", Namespace: first.Namespace, UID: "pod",
		Annotations: first.Spec.Template.Annotations, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(first, batchv1.SchemeGroupVersion.WithKind("Job"))}},
		Status: corev1.PodStatus{Phase: corev1.PodRunning}}
	if err := f.Create(ctx, pod); err != nil {
		t.Fatal(err)
	}
	moved := *p.Endpoint
	moved.Revision, moved.CapacityGroup = "new-revision", "independent"
	f.profiles[moved.Name] = moved.WithDigest()
	a := f.admission()
	if a.CheckExisting(ctx, first) == nil || a.CheckProviderCapacity(ctx, first.Namespace, p, first) == nil {
		t.Fatal("stale retained profile authorized after restart")
	}
	other, _ := f.job(t, "other", "other", "separate", JobKindExecutor)
	for _, j := range []*batchv1.Job{next, other} {
		if err := a.Create(ctx, f, j); !errors.Is(err, ErrEndpointCapacityExhausted) {
			t.Fatalf("lost historical or current membership: %v", err)
		}
	}
	delete(f.profiles, moved.Name)
	a = f.admission()
	first.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
	if err := f.Status().Update(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := a.Create(ctx, f, next); !errors.Is(err, ErrEndpointCapacityExhausted) {
		t.Fatalf("terminal Job released a live Pod: %v", err)
	}
	if err := f.Delete(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := a.Create(ctx, f, next); !errors.Is(err, ErrEndpointCapacityExhausted) {
		t.Fatalf("orphaned Pod lost its original reservation: %v", err)
	}
	pod.Status.Phase = corev1.PodSucceeded
	if err := f.Status().Update(ctx, pod); err != nil {
		t.Fatal(err)
	}
	if err := a.Create(ctx, f, next); err != nil {
		t.Fatalf("stopped Pod leaked a reservation: %v", err)
	}
}

// Incident (local install, 2026-12-26): one slot served a whole Project. A new
// executor, and once a newer check, took it while a finished Task waited for its
// check. The run branch moved meanwhile, so the waiting Task was checked twice.
func TestNewWorkYieldsToFinishedWork(t *testing.T) {
	const own, apart = "coding-model", "separate"
	early, late := metav1.Unix(1000, 0), metav1.Unix(2000, 0)
	for _, test := range []struct {
		name string
		role JobKind
		// finished shapes the other Task, which completed early and awaits its check.
		finished func(task *tidev1.Task, project *tidev1.Project)
		stage    bool
		held     bool
	}{
		{name: "executor", role: JobKindExecutor, held: true},
		{name: "planner", role: JobKindPlanner, stage: true, held: true},
		{name: "check of a Task that finished later", role: JobKindVerifier, held: true},
		{name: "check of the Task that finished first", role: JobKindVerifier, finished: func(task *tidev1.Task, _ *tidev1.Project) {
			task.Status.StageExecution.FinishedAt = new(metav1.Unix(3000, 0))
		}},
		{name: "Stage check", role: JobKindVerifier, stage: true},
		{name: "check already requested", role: JobKindExecutor, held: true, finished: func(task *tidev1.Task, _ *tidev1.Project) {
			task.Status.StageCheckExecution = &tidev1.StageTaskCheckExecution{ExecutorID: "executor-1", State: "Requested"}
		}},
		{name: "check of an earlier attempt", role: JobKindExecutor, held: true, finished: func(task *tidev1.Task, _ *tidev1.Project) {
			task.Status.StageCheckExecution = &tidev1.StageTaskCheckExecution{ExecutorID: "executor-0", State: "Completed", JobUID: "old"}
		}},
		{name: "check settled", role: JobKindExecutor, finished: func(task *tidev1.Task, _ *tidev1.Project) {
			task.Status.StageCheckExecution = &tidev1.StageTaskCheckExecution{ExecutorID: "executor-1", State: "Completed", JobUID: "job"}
		}},
		{name: "executor failed", role: JobKindExecutor, finished: func(task *tidev1.Task, _ *tidev1.Project) {
			task.Status.StageExecution.State = "Failed"
		}},
		{name: "completion not recorded yet", role: JobKindExecutor, held: true, finished: func(task *tidev1.Task, _ *tidev1.Project) {
			task.Status.StageExecution.State, task.Status.StageExecution.FinishedAt = "Running", nil
		}},
		{name: "checks run on another endpoint", role: JobKindExecutor, finished: func(_ *tidev1.Task, project *tidev1.Project) {
			project.Spec.Subagent.VerifierEndpoint = apart
		}},
		{name: "Tasks have an endpoint of their own", role: JobKindExecutor, finished: func(_ *tidev1.Task, project *tidev1.Project) {
			project.Spec.Subagent.Levels.Task = &tidev1.LevelConfig{Endpoint: apart}
		}},
		{name: "deleted Task", role: JobKindExecutor, finished: func(task *tidev1.Task, _ *tidev1.Project) {
			task.Finalizers, task.DeletionTimestamp = []string{"test/keep"}, &late
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newGroupFixture(t)
			job, provider := f.job(t, "agents", "new", own, JobKindExecutor)
			job.Labels["tideproject.k8s/role"], job.Labels["tideproject.k8s/level"] = string(test.role), "task"
			if test.stage {
				job.Labels["tideproject.k8s/level"] = "stage"
			}
			var asking tidev1.Task
			if err := f.Get(t.Context(), client.ObjectKey{Namespace: "agents", Name: "task-new"}, &asking); err != nil {
				t.Fatal(err)
			}
			if test.role == JobKindVerifier {
				asking.Status.StageExecution = &tidev1.StageTaskExecution{ID: "asking", State: "Completed", FinishedAt: &late}
				if err := f.Update(t.Context(), &asking); err != nil {
					t.Fatal(err)
				}
			}
			project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "agents", Name: "busy", UID: "busy"}, Spec: tidev1.ProjectSpec{Subagent: tidev1.SubagentConfig{Endpoint: "planning-model"}}}
			task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Namespace: "agents", Name: "finished", UID: "finished"},
				Spec:   tidev1.TaskSpec{ProjectRef: &tidev1.ScopeRef{Kind: "Project", Name: "busy", UID: "busy"}},
				Status: tidev1.TaskStatus{StageExecution: &tidev1.StageTaskExecution{ID: "executor-1", JobName: "executor-1", JobUID: "executor-1", State: "Completed", FinishedAt: &early}}}
			if test.finished != nil {
				test.finished(task, project)
			}
			done := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Namespace: "agents", Name: "executor-1", UID: "executor-1"}, Status: batchv1.JobStatus{CompletionTime: &early, Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}}}
			fakeClient := f.withObjects(t, project, task, done)
			now := time.Unix(5000, 0)
			a := f.admission()
			a.Reader, a.now = endpointPreflightReader{Reader: fakeClient}, func() time.Time { return now }

			err := a.checkFinishedFirst(t.Context(), job, *provider.Endpoint, 1)
			if !test.held {
				if err != nil {
					t.Fatalf("nothing finished waits for this endpoint, got %v", err)
				}
				return
			}
			hold, ok := stageadmission.OutcomeOf(err)
			if !errors.Is(err, ErrEndpointCapacityExhausted) || !ok || hold.After <= 0 || !strings.Contains(err.Error(), "finished") {
				t.Fatalf("new work took the slot of finished work: %v", err)
			}
			// A check that never comes, such as one an operator holds, must not
			// keep the endpoint idle, and costs that wait once.
			now = now.Add(finishedWorkGrace)
			for _, step := range []string{"blocked the endpoint", "held new work twice"} {
				if err := a.checkFinishedFirst(t.Context(), job, *provider.Endpoint, 1); err != nil {
					t.Fatalf("a finished Task without a check %s: %v", step, err)
				}
			}
		})
	}
}

// Only idle time counts against the wait: while the slot is taken, nobody idles.
func TestYieldingRestartsAfterABusyEndpoint(t *testing.T) {
	f := newGroupFixture(t)
	job, _ := f.job(t, "agents", "new", "coding-model", JobKindExecutor)
	busy, _ := f.job(t, "agents", "busy", "coding-model", JobKindExecutor)
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "agents", Name: "other", UID: "other"}, Spec: tidev1.ProjectSpec{Subagent: tidev1.SubagentConfig{Endpoint: "coding-model"}}}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Namespace: "agents", Name: "finished", UID: "finished"},
		Spec:   tidev1.TaskSpec{ProjectRef: &tidev1.ScopeRef{Kind: "Project", Name: "other", UID: "other"}},
		Status: tidev1.TaskStatus{StageExecution: &tidev1.StageTaskExecution{ID: "executor-1", State: "Completed", FinishedAt: new(metav1.Unix(1000, 0))}}}
	c := f.withObjects(t, project, task)
	now := time.Unix(5000, 0)
	a := f.admission()
	a.Reader, a.now = endpointPreflightReader{Reader: c}, func() time.Time { return now }
	held := func(step string) {
		t.Helper()
		if err := a.CreateWithIntent(t.Context(), c, job, nil); !errors.Is(err, ErrEndpointCapacityExhausted) {
			t.Fatalf("%s: new work took the slot: %v", step, err)
		}
	}
	held("a finished Task waits")
	if err := c.Create(t.Context(), busy); err != nil {
		t.Fatal(err)
	}
	now = now.Add(10 * finishedWorkGrace)
	held("the slot is taken")
	if err := c.Delete(t.Context(), busy); err != nil {
		t.Fatal(err)
	}
	held("the slot is free again, and the Task still waits")
}

// Incident: an endpoint that serves several Jobs ran one, because a single
// finished Task held back all new work until its check began.
func TestFinishedWorkReservesOnlyTheSlotsItNeeds(t *testing.T) {
	f := newGroupFixture(t)
	roomy := f.profiles["coding-model"]
	roomy.Name, roomy.CapacityGroup, roomy.MaxConcurrent = "roomy", "", 3
	f.profiles[roomy.Name] = roomy.WithDigest()
	jobs := make([]*batchv1.Job, 3)
	for i := range jobs {
		jobs[i], _ = f.job(t, "agents", fmt.Sprint("new-", i), roomy.Name, JobKindExecutor)
	}
	check, _ := f.job(t, "agents", "check", roomy.Name, JobKindVerifier)
	check.Labels["tideproject.k8s/level"] = "task"
	var project tidev1.Project
	var finished tidev1.Task
	for name, object := range map[string]client.Object{"project-check": &project, "task-check": &finished} {
		if err := f.Get(t.Context(), client.ObjectKey{Namespace: "agents", Name: name}, object); err != nil {
			t.Fatal(err)
		}
	}
	project.Spec.Subagent.Endpoint = roomy.Name
	finished.Spec.ProjectRef = &tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	finished.Status.StageExecution = &tidev1.StageTaskExecution{ID: "executor-1", State: "Completed", FinishedAt: new(metav1.Unix(1000, 0))}
	for _, object := range []client.Object{&project, &finished} {
		if err := f.Update(t.Context(), object); err != nil {
			t.Fatal(err)
		}
	}
	c := f.withObjects(t)
	a := f.admission()
	a.Reader, a.now = endpointPreflightReader{Reader: c}, func() time.Time { return time.Unix(5000, 0) }
	for _, job := range jobs[:2] {
		if err := a.CreateWithIntent(t.Context(), c, job, nil); err != nil {
			t.Fatalf("a free slot idles although another one is left for the finished Task: %v", err)
		}
	}
	if err := a.CreateWithIntent(t.Context(), c, jobs[2], nil); !errors.Is(err, ErrEndpointCapacityExhausted) || !strings.Contains(err.Error(), "task-check is checked first") {
		t.Fatalf("new work took the last slot from a finished Task: %v", err)
	}
	if err := a.checkFinishedFirst(t.Context(), check, f.profiles[roomy.Name], 1); err != nil {
		t.Fatalf("the finished Task did not get the slot that was kept for it: %v", err)
	}
}
