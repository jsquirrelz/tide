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
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	goruntime "runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

// apiBudget counts the API requests one reconciler makes: reads by verb and
// kind, and Project admission Lease writes by the site named in the holder
// identity. Rates follow from these counts times the reconcile rate. Set
// TIDE_BUDGET_TRACE=1 to print the call site of every request.
type apiBudget struct {
	client.Client
	*tally
	// cached marks reads the manager serves from its informer cache.
	cached bool
}

type tally struct {
	mu     sync.Mutex
	counts map[string]int
}

func newAPIBudget(c client.Client) *apiBudget {
	return &apiBudget{Client: c, tally: &tally{counts: map[string]int{}}}
}

// cache returns a client over the same tally whose reads are cache reads,
// as the manager's client is; its writes still reach the API.
func (b *apiBudget) cache() *apiBudget {
	return &apiBudget{Client: b.Client, tally: b.tally, cached: true}
}

func (b *apiBudget) add(verb string, obj runtime.Object) {
	kind := "unknown"
	if gvk, err := apiutil.GVKForObject(obj, b.Scheme()); err == nil {
		kind = strings.TrimSuffix(gvk.Kind, "List")
	}
	if lease, ok := obj.(*coordinationv1.Lease); ok && verb != "GET" && lease.Spec.HolderIdentity != nil {
		site, _, _ := strings.Cut(*lease.Spec.HolderIdentity, "/")
		kind += "(" + site + ")"
	}
	b.mu.Lock()
	b.counts[verb+" "+kind]++
	if os.Getenv("TIDE_BUDGET_TRACE") != "" {
		pcs := make([]uintptr, 12)
		n := goruntime.Callers(3, pcs)
		frames := goruntime.CallersFrames(pcs[:n])
		var path []string
		for {
			f, more := frames.Next()
			if strings.Contains(f.File, "/tide/") && !strings.HasSuffix(f.File, "_test.go") {
				path = append(path, filepath.Base(f.File)+":"+fmt.Sprint(f.Line))
			}
			if !more || len(path) >= 4 {
				break
			}
		}
		fmt.Fprintf(os.Stderr, "TRACE %s %s %s\n", verb, kind, strings.Join(path, " < "))
	}
	b.mu.Unlock()
}

func (b *apiBudget) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	b.add(b.read("GET"), obj)
	return b.Client.Get(ctx, key, obj, opts...)
}

func (b *apiBudget) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	b.add(b.read("LIST"), list)
	return b.Client.List(ctx, list, opts...)
}

func (b *apiBudget) read(verb string) string {
	if b.cached {
		return "cached " + verb
	}
	return verb
}

func (b *apiBudget) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	b.add("CREATE", obj)
	return b.Client.Create(ctx, obj, opts...)
}

func (b *apiBudget) Update(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
	b.add("PUT", obj)
	return b.Client.Update(ctx, obj, opts...)
}

func (b *apiBudget) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
	b.add("PATCH", obj)
	return b.Client.Patch(ctx, obj, patch, opts...)
}

// Status writes wake the object's own watch, so they are counted apart.
func (b *apiBudget) Status() client.SubResourceWriter {
	return budgetStatus{SubResourceWriter: b.Client.Status(), budget: b}
}

type budgetStatus struct {
	client.SubResourceWriter
	budget *apiBudget
}

func (s budgetStatus) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	s.budget.add("PUT status", obj)
	return s.SubResourceWriter.Update(ctx, obj, opts...)
}

func (s budgetStatus) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
	s.budget.add("PATCH status", obj)
	return s.SubResourceWriter.Patch(ctx, obj, patch, opts...)
}

// take returns and resets the counts.
func (b *apiBudget) take() map[string]int {
	b.mu.Lock()
	defer b.mu.Unlock()
	counts := b.counts
	b.counts = map[string]int{}
	return counts
}

// leaseWrites counts claim writes outside the tolerated site. A release
// clears the holder, so it names no site and follows its own claim.
func (b *apiBudget) leaseWrites(counts map[string]int, tolerated string) int {
	writes := 0
	for key, n := range counts {
		claim := strings.HasPrefix(key, "PUT Lease(") || strings.HasPrefix(key, "CREATE Lease(")
		if claim && (tolerated == "" || !strings.HasSuffix(key, "("+tolerated+")")) {
			writes += n
		}
	}
	return writes
}

func formatBudget(counts map[string]int, reconciles int) string {
	keys := make([]string, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s=%.1f", key, float64(counts[key])/float64(reconciles)))
	}
	return strings.Join(parts, " ")
}

// A Stage that can only wait is reconciled on every wake: its own status
// writes, any Project update, a parent or child change, every Task update in
// it and a dependent's evidence. Each such reconcile must take no Project
// admission Lease, and its reads multiply by the wake rate. The log line per
// state is the per-reconcile request budget; run with -v to read it.
func TestStageWaitingReconcileRequestBudget(t *testing.T) {
	t.Parallel()
	const wakes = 5
	for _, state := range []struct {
		name    string
		prepare func(t *testing.T) (*StageReconciler, *tidev1.Stage)
		// tolerated names a Lease site this state still takes on every wake.
		tolerated string
		// poll is the revalidation interval this state must return; zero
		// leaves it unchecked.
		poll time.Duration
		// budget bounds the API requests of any one wake; a kind it omits is
		// zero. Cache reads are free.
		budget map[string]int
	}{
		// The fixture parent's planner settled before cost receipts existed.
		// Such a historical producer has no archive to compare, so every wake
		// repeats its settlement under the Project Lease and patches Project and
		// Stage status. Planners settled by this manager carry a receipt and
		// take the Lease-free path.
		{name: "outcome waits on a running child", tolerated: "planner-output-recovery", budget: map[string]int{
			"GET Project": 9, "GET Stage": 11, "GET Task": 4, "GET Job": 2, "LIST Pod": 2, "LIST Stage": 3, "LIST Task": 3,
			"GET Lease": 8, "CREATE Lease(planner-output-recovery)": 1, "PUT Lease(planner-output-recovery)": 2, "PUT Lease": 1,
			"PATCH status Project": 1, "PATCH status Stage": 2, "PUT status Stage": 1,
		}, prepare: func(t *testing.T) (*StageReconciler, *tidev1.Stage) {
			r, _, parent, api := configuredSyntheticOutcomeDispatch(t)
			var tasks tidev1.TaskList
			if err := api.List(context.Background(), &tasks, client.InNamespace(parent.Namespace)); err != nil || len(tasks.Items) == 0 {
				t.Fatal("missing fixture Tasks", err)
			}
			child := &tasks.Items[0]
			child.Status.StageCheckExecution = nil
			if err := api.Status().Update(context.Background(), child); err != nil {
				t.Fatal(err)
			}
			return r, parent
		}},
		// A child's check settled but its acceptance receipt is not yet
		// published, which takes the Project Lease the outcome must not hold.
		{name: "outcome intent waits on a child acceptance receipt", tolerated: "planner-output-recovery", budget: map[string]int{
			"GET Project": 9, "GET Stage": 11, "GET Task": 5, "GET Job": 2, "LIST Pod": 2, "LIST Stage": 3, "LIST Task": 3,
			"GET Lease": 8, "CREATE Lease(planner-output-recovery)": 1, "PUT Lease(planner-output-recovery)": 2, "PUT Lease": 1,
			"PATCH status Project": 1, "PATCH status Stage": 2, "PUT status Stage": 1,
		}, prepare: func(t *testing.T) (*StageReconciler, *tidev1.Stage) {
			r, _, parent, api := configuredSyntheticOutcomeDispatch(t)
			withholdTaskAcceptance(t, r, parent, fixtureTask(t, api, parent))
			return r, parent
		}},
		{name: "outcome Job running", budget: map[string]int{"GET Project": 1, "GET Stage": 1, "GET Job": 2}, prepare: func(t *testing.T) (*StageReconciler, *tidev1.Stage) {
			r, p, s, job := terminalSyntheticOutcome(t)
			if err := os.Remove(filepath.Join(r.WorkspaceRoot, string(p.UID), "workspace", "envelopes", s.Status.VerificationExecution.ID, "out.json")); err != nil {
				t.Fatal(err)
			}
			started := metav1.Now()
			job.Status = batchv1.JobStatus{Active: 1, StartTime: &started}
			if err := r.Status().Update(context.Background(), job); err != nil {
				t.Fatal(err)
			}
			return r, s
		}},
		{name: "accepted", poll: acceptedRevalidationBackstop, budget: map[string]int{
			"GET Project": 8, "GET Stage": 8, "GET Task": 4, "GET Job": 2, "LIST Pod": 2, "LIST Project": 1, "LIST Stage": 2, "LIST Task": 2,
		}, prepare: func(t *testing.T) (*StageReconciler, *tidev1.Stage) {
			r, _, s, _ := syntheticStageVerdict(t, dispatch.VerdictApproved)
			for range 3 {
				if _, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}); err != nil {
					t.Fatal(err)
				}
			}
			return r, s
		}},
	} {
		t.Run(state.name, func(t *testing.T) {
			t.Parallel()
			r, scope := state.prepare(t)
			budget := newAPIBudget(r.Client)
			r.Client, r.APIReader = budget.cache(), budget
			request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)}
			total := map[string]int{}
			for range wakes {
				result, err := r.Reconcile(context.Background(), request)
				counts := budget.take()
				if budget.leaseWrites(counts, state.tolerated) != 0 {
					t.Errorf("a waiting reconcile wrote the Project Lease: %s (result=%+v err=%v)", formatBudget(counts, 1), result, err)
				}
				checkRequestBudget(t, counts, state.budget)
				if state.poll != 0 && (err != nil || result.RequeueAfter != state.poll) {
					t.Fatalf("revalidation left its %s poll: result=%+v err=%v", state.poll, result, err)
				}
				for key, n := range counts {
					total[key] += n
				}
			}
			t.Logf("per reconcile: %s", formatBudget(total, wakes))
			if state.poll != 0 {
				checkAcceptedPollBudget(t, total, wakes, state.poll)
			}
		})
	}
}

// acceptedReadsPerHour bounds the uncached reads one accepted Stage or Task
// makes per hour from its poll alone. Watches carry its invalidating inputs,
// so the poll is only a backstop; at 30 s it cost 2,280 (Task) and 3,480
// (Stage) reads an hour for each accepted object.
const acceptedReadsPerHour = 400

// checkAcceptedPollBudget fails a poll whose uncached reads per hour exceed
// acceptedReadsPerHour.
func checkAcceptedPollBudget(t *testing.T, total map[string]int, reconciles int, poll time.Duration) {
	t.Helper()
	reads := 0
	for key, n := range total {
		if strings.HasPrefix(key, "GET ") || strings.HasPrefix(key, "LIST ") {
			reads += n
		}
	}
	perHour := float64(reads) / float64(reconciles) * float64(time.Hour/poll)
	t.Logf("accepted poll every %s: %.0f uncached reads per hour", poll, perHour)
	if perHour > acceptedReadsPerHour {
		t.Errorf("accepted revalidation polls make %.0f uncached reads per hour, budget %d", perHour, acceptedReadsPerHour)
	}
}

// checkRequestBudget fails each API request kind one reconcile exceeds.
func checkRequestBudget(t *testing.T, counts, budget map[string]int) {
	t.Helper()
	for key, n := range counts {
		if !strings.HasPrefix(key, "cached ") && n > budget[key] {
			t.Errorf("one waiting reconcile made %d %s requests, budget %d: %s", n, key, budget[key], formatBudget(counts, 1))
		}
	}
}

// apiReads counts reads that bypass the informer cache.
type apiReads struct {
	client.Reader
	scheme *runtime.Scheme
	mu     sync.Mutex
	counts map[string]int
}

func (a *apiReads) add(verb string, obj runtime.Object) {
	kind := "unknown"
	if gvk, err := apiutil.GVKForObject(obj, a.scheme); err == nil {
		kind = strings.TrimSuffix(gvk.Kind, "List")
	}
	a.mu.Lock()
	a.counts[verb+" "+kind]++
	a.mu.Unlock()
}

func (a *apiReads) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	a.add("GET", obj)
	return a.Reader.Get(ctx, key, obj, opts...)
}

func (a *apiReads) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	a.add("LIST", list)
	return a.Reader.List(ctx, list, opts...)
}

// withTaskIndexes registers the Task controller's cached field indexes.
func withTaskIndexes(b *fake.ClientBuilder) *fake.ClientBuilder {
	for index, extract := range taskIndexes {
		b = b.WithIndex(&tidev1.Task{}, index, extract)
	}
	return b
}

// withStageIndexes registers the Stage controller's cached field indexes.
func withStageIndexes(b *fake.ClientBuilder) *fake.ClientBuilder {
	for index, extract := range stageIndexes {
		b = b.WithIndex(&tidev1.Stage{}, index, extract)
	}
	return b
}

// stageWakes returns the Stages one notification enqueues through the
// production watch table: an update of old to next, or a creation when old is
// nil.
func (r *StageReconciler) stageWakes(ctx context.Context, old, next client.Object) map[string]bool {
	self := stageWatch{object: &tidev1.Stage{}, mapper: selfRequest, predicate: stageSelfWakePredicate()}
	return watchWakes(ctx, append([]stageWatch{self}, r.stageWatches()...), old, next)
}

// taskWakes is stageWakes for the Task controller, whose own objects wake it
// on every change.
func (r *TaskReconciler) taskWakes(ctx context.Context, old, next client.Object) map[string]bool {
	self := stageWatch{object: &tidev1.Task{}, mapper: selfRequest, predicate: predicate.Funcs{}}
	return watchWakes(ctx, append([]stageWatch{self}, r.taskWatches()...), old, next)
}

func selfRequest(_ context.Context, object client.Object) []reconcile.Request {
	return []reconcile.Request{{NamespacedName: client.ObjectKeyFromObject(object)}}
}

// watchWakes maps one notification through a watch table. An update maps both
// of its objects.
func watchWakes(ctx context.Context, watches []stageWatch, old, next client.Object) map[string]bool {
	wakes := map[string]bool{}
	for _, watch := range watches {
		if reflect.TypeOf(watch.object) != reflect.TypeOf(next) {
			continue
		}
		if old == nil && !watch.predicate.Create(event.CreateEvent{Object: next}) || old != nil && !watch.predicate.Update(event.UpdateEvent{ObjectOld: old, ObjectNew: next}) {
			continue
		}
		for _, object := range []client.Object{old, next} {
			if object == nil {
				continue
			}
			for _, request := range watch.mapper(ctx, object) {
				wakes[request.Name] = true
			}
		}
	}
	return wakes
}

// Every wake costs a full reconcile of the woken Stage. A representative flow
// pass publishes holds, moves Project accounting and advances children; only
// changes that can alter a woken Stage's decision may wake it, and mapping a
// notification must not read past the informer cache. Each dropped wake is
// still covered by the woken Stage's poll or declared hold. An accepted Stage
// polls only as a backstop, so every input its retained proof reads must wake
// it: its ancestors' policy, approval, admission and holds, and the Project's
// membership anywhere, which every containing seal and the current graph read.
func TestStageWakeBudget(t *testing.T) {
	t.Parallel()
	const wakeBudget = 30
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "test", UID: "project-uid", Generation: 1}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	projectRef := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	stage := func(name string, parent tidev1.ScopeRef) *tidev1.Stage {
		return &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "test", UID: types.UID(name + "-uid"), Generation: 1}, Spec: tidev1.StageSpec{ProjectRef: projectRef, ParentRef: parent}}
	}
	ref := func(scope *tidev1.Stage) tidev1.ScopeRef {
		return tidev1.ScopeRef{Kind: stageKind, Name: scope.Name, UID: string(scope.UID)}
	}
	accepted := metav1.Condition{Type: "Ready", Status: metav1.ConditionTrue, Reason: stageAcceptedReason, ObservedGeneration: 1}
	root := stage("root", projectRef)
	done, running, dependent := stage("done", ref(root)), stage("running", ref(root)), stage("dependent", ref(root))
	done.Status.Conditions = []metav1.Condition{accepted}
	nested := stage("nested", ref(running))
	nested.Status.Conditions = []metav1.Condition{accepted}
	dependent.Spec.PlanningPrerequisites = []tidev1.StagePrerequisite{{Target: ref(done), Revision: 1, Evidence: "accepted"}}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "work", Namespace: "test", UID: "work-uid"}, Spec: tidev1.TaskSpec{ProjectRef: &projectRef, StageRef: &tidev1.TaskStageRef{Name: running.Name, UID: string(running.UID), Revision: 1}}}
	c := withStageIndexes(fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, root, done, running, dependent, nested, task)).Build()
	reads := &apiReads{Reader: nativeDependentListReader{Reader: c}, scheme: scheme, counts: map[string]int{}}
	r := &StageReconciler{Client: c, APIReader: reads}
	held := metav1.Condition{Type: tidev1.ConditionVerifyHalt, Status: metav1.ConditionTrue, Reason: "Halted"}

	waiting := metav1.Condition{Type: stageWaitingCondition, Status: metav1.ConditionTrue, Reason: "LeaseContended", Message: "Project admission Lease is held"}
	onProject := func(edit func(*tidev1.Project)) (client.Object, client.Object) {
		next := project.DeepCopy()
		edit(next)
		return project, next
	}
	onStage := func(scope *tidev1.Stage, edit func(*tidev1.Stage)) (client.Object, client.Object) {
		next := scope.DeepCopy()
		next.ResourceVersion = "next"
		edit(next)
		return scope, next
	}
	onTask := func(edit func(*tidev1.Task)) (client.Object, client.Object) {
		next := task.DeepCopy()
		edit(next)
		return task, next
	}
	pending := func(p *tidev1.Project) { p.Status.Budget.PendingUsage = &tidev1.PendingUsageSettlement{} }
	charged := project.DeepCopy()
	pending(charged)
	settled := charged.DeepCopy()
	settled.Status.Budget.PendingUsage, settled.Status.Budget.CostSpentCents = nil, 40
	total := 0
	for _, step := range []struct {
		name      string
		old, next client.Object
		want      []string
	}{
		{name: "Project hold published", want: nil, old: project, next: func() client.Object {
			_, next := onProject(func(p *tidev1.Project) { p.Status.Conditions = []metav1.Condition{waiting} })
			return next
		}()},
		// Accounting progress cannot withdraw an accepted Stage's retained proof,
		// while unaccepted work may be waiting on it.
		{name: "Project charge pending", old: project, next: charged, want: []string{root.Name, running.Name, dependent.Name}},
		{name: "Project charge settled", old: charged, next: settled, want: []string{root.Name, running.Name, dependent.Name}},
		{name: "Project trace recorded", want: nil, old: project, next: func() client.Object {
			_, next := onProject(func(p *tidev1.Project) { p.Status.ProjectTraceSpanID = "span" })
			return next
		}()},
		{name: "Project spec changes", want: []string{root.Name, done.Name, running.Name, dependent.Name, nested.Name}, old: project, next: func() client.Object {
			_, next := onProject(func(p *tidev1.Project) { p.Generation, p.Spec.OutcomePrompt = 2, "changed" })
			return next
		}()},
		{name: "root hold published", want: nil, old: root, next: func() client.Object {
			_, next := onStage(root, func(s *tidev1.Stage) { s.Status.Conditions = []metav1.Condition{waiting} })
			return next
		}()},
		// Children never read their parent's outcome attempt; it starts only
		// after every child has its own.
		{name: "root outcome requested", want: []string{root.Name}, old: root, next: func() client.Object {
			_, next := onStage(root, func(s *tidev1.Stage) {
				s.Status.VerificationExecution = &tidev1.StageOutcomeExecution{StagePlannerExecution: tidev1.StagePlannerExecution{ID: "outcome-1", State: stageExecutionRequested}}
			})
			return next
		}()},
		{name: "child hold published", want: nil, old: running, next: func() client.Object {
			_, next := onStage(running, func(s *tidev1.Stage) { s.Status.Conditions = []metav1.Condition{waiting} })
			return next
		}()},
		{name: "child planner advances", want: []string{running.Name, root.Name, nested.Name}, old: running, next: func() client.Object {
			_, next := onStage(running, func(s *tidev1.Stage) {
				s.Status.PlannerExecution = &tidev1.StagePlannerExecution{ID: "planner-1", State: "Running"}
			})
			return next
		}()},
		{name: "accepted child withdrawn", want: []string{done.Name, root.Name, dependent.Name}, old: done, next: func() client.Object {
			_, next := onStage(done, func(s *tidev1.Stage) {
				s.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: metav1.ConditionFalse, Reason: "StageAcceptanceUnverified", ObservedGeneration: 1}}
			})
			return next
		}()},
		// An ancestor's hold withdraws every accepted descendant.
		{name: "root execution hold published", want: []string{root.Name, done.Name, running.Name, dependent.Name, nested.Name}, old: root, next: func() client.Object {
			_, next := onStage(root, func(s *tidev1.Stage) { s.Status.Conditions = []metav1.Condition{held} })
			return next
		}()},
		// The root seal and the current graph read every member of the Project.
		{name: "Stage created in the root revision", want: []string{"foreign", done.Name, nested.Name}, next: stage("foreign", projectRef)},
		{name: "Task culled", want: []string{running.Name, done.Name, nested.Name}, old: task, next: func() client.Object {
			_, next := onTask(func(x *tidev1.Task) { x.Spec.Culled = &tidev1.CullMarker{} })
			return next
		}()},
		{name: "Task hold published", want: nil, old: task, next: func() client.Object {
			_, next := onTask(func(x *tidev1.Task) { x.Status.Conditions = []metav1.Condition{waiting} })
			return next
		}()},
		{name: "Task trace recorded", want: nil, old: task, next: func() client.Object {
			_, next := onTask(func(x *tidev1.Task) { x.Status.TaskTraceSpanID = "span" })
			return next
		}()},
		{name: "Task executor settles", want: []string{running.Name}, old: task, next: func() client.Object {
			_, next := onTask(func(x *tidev1.Task) {
				x.Status.StageExecution = &tidev1.StageTaskExecution{State: stageExecutionCompleted, Settled: true}
			})
			return next
		}()},
	} {
		got := r.stageWakes(context.Background(), step.old, step.next)
		want := map[string]bool{}
		for _, name := range step.want {
			want[name] = true
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s woke %v, want %v", step.name, got, want)
		}
		total += len(got)
	}
	t.Logf("wakes=%d mapper API reads: %s", total, formatBudget(reads.counts, 1))
	if total > wakeBudget {
		t.Errorf("representative flow woke %d Stage reconciles, budget %d", total, wakeBudget)
	}
	if len(reads.counts) != 0 {
		t.Errorf("wake mapping read past the informer cache: %s", formatBudget(reads.counts, 1))
	}
}

// A batch parked on an exhausted Project capacity or edge bound is not polled.
// A member leaving or a raised Project limit can free the bound, so each wakes
// it, as does an ancestor whose policy a finished plan was written for. A Stage
// parked for another reason and a hold published elsewhere do not.
func TestStageProjectBoundParkWakes(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "test", UID: "project-uid", Generation: 1}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	projectRef := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	stage := func(name, reason string) *tidev1.Stage {
		scope := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "test", UID: types.UID(name + "-uid"), Generation: 1}, Spec: tidev1.StageSpec{ProjectRef: projectRef, ParentRef: projectRef}}
		if reason != "" {
			scope.Status.Conditions = []metav1.Condition{{Type: stageWaitingCondition, Status: metav1.ConditionTrue, Reason: reason}}
		}
		return scope
	}
	winner := stage("winner", "")
	capacity, edges := stage("capacity", stageadmission.ProjectCapacityExceeded), stage("edges", stageadmission.ProjectGraphEdgeLimitExceeded)
	planned := stage("planned", stageadmission.PlanInputsChangedReason)
	other := stage("other", "VerificationLoopExhausted")
	c := withStageIndexes(fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, winner, capacity, edges, planned, other)).Build()
	r := &StageReconciler{Client: c, APIReader: c}
	parked := map[string]bool{capacity.Name: true, edges.Name: true, planned.Name: true}
	culled := winner.DeepCopy()
	culled.Spec.Cull = &tidev1.StageCull{}
	deleting := winner.DeepCopy()
	deleting.DeletionTimestamp = &metav1.Time{}
	restored := winner.DeepCopy()
	restored.Spec.Policy = &tidev1.StagePolicy{Verification: &tidev1.StageVerificationPolicy{MaxRepairAttempts: new(int32(2))}}
	raised := project.DeepCopy()
	raised.Generation, raised.Spec.StageLimits = 2, &tidev1.StageLimits{MaxActiveStages: new(int32(8))}
	hold := winner.DeepCopy()
	hold.Status.Conditions = []metav1.Condition{{Type: stageWaitingCondition, Status: metav1.ConditionTrue, Reason: "LeaseContended"}}
	for _, step := range []struct {
		name      string
		old, next client.Object
		woken     bool
	}{
		{"sibling culled", winner, culled, true},
		{"sibling deleting", winner, deleting, true},
		{"ancestor policy restored", winner, restored, true},
		{"Project limit raised", project, raised, true},
		{"sibling hold published", winner, hold, false},
	} {
		got := r.stageWakes(context.Background(), step.old, step.next)
		for name := range parked {
			if got[name] != step.woken {
				t.Errorf("%s: %s woken %v, want %v", step.name, name, got[name], step.woken)
			}
		}
		if got[other.Name] && step.name != "Project limit raised" {
			t.Errorf("%s woke a Stage parked on another bound", step.name)
		}
	}
}

// Every wake costs a full Task reconcile. Mapping a notification must not read
// past the informer cache, and an accepted Task, which polls only as a
// backstop, must wake on every input its retained proof reads: the Project's
// structure and holds, each ancestor, the Project's membership anywhere and
// its Tidepool siblings. A Stage's outcome progress, accounting and published
// holds wake no Task: its contained Tasks read only its membership view, and
// its dependents read only its accepted evidence.
func TestStageTaskWakeBudget(t *testing.T) {
	t.Parallel()
	const wakeBudget = 39
	f := newStageTaskWakeFixture(t)
	project, root, inner, upstream := f.project, f.root, f.inner, f.upstream
	done, running, dependent, awaiting, poolA, poolB, downstream := f.tasks["done"], f.tasks["running"], f.tasks["dependent"], f.tasks["awaiting"], f.tasks["pool-a"], f.tasks["pool-b"], f.tasks["downstream"]
	settled := &tidev1.StageTaskExecution{State: stageExecutionCompleted, Settled: true, Output: &tidev1.StageArtifactRef{Path: "out.json"}}
	waiting := metav1.Condition{Type: stageWaitingCondition, Status: metav1.ConditionTrue, Reason: "LeaseContended", Message: "Project admission Lease is held"}
	onProject := func(edit func(*tidev1.Project)) client.Object {
		next := project.DeepCopy()
		edit(next)
		return next
	}
	onTask := func(x *tidev1.Task, edit func(*tidev1.Task)) client.Object {
		next := x.DeepCopy()
		edit(next)
		return next
	}
	inherited := f.tasks["inherited"]
	contained := []string{done.Name, running.Name, dependent.Name, awaiting.Name, poolA.Name, poolB.Name, downstream.Name}
	all := append([]string{inherited.Name}, contained...)
	total := 0
	for _, step := range []struct {
		name      string
		old, next client.Object
		want      []string
	}{
		{name: "Project hold published", old: project, next: onProject(func(p *tidev1.Project) { p.Status.Conditions = []metav1.Condition{waiting} })},
		// A billing hold leaves acceptance observable but refreshes its holds.
		{name: "Project billing hold", want: []string{done.Name, poolA.Name}, old: project, next: onProject(func(p *tidev1.Project) {
			p.Status.Conditions = []metav1.Condition{{Type: tidev1.ConditionBillingHalt, Status: metav1.ConditionTrue, Reason: "Halted"}}
		})},
		{name: "Project charge pending", old: project, next: onProject(func(p *tidev1.Project) { p.Status.Budget.PendingUsage = &tidev1.PendingUsageSettlement{} })},
		{name: "Project trace recorded", old: project, next: onProject(func(p *tidev1.Project) { p.Status.ProjectTraceSpanID = "span" })},
		{name: "root hold published", old: root, next: onStage(root, func(s *tidev1.Stage) { s.Status.Conditions = []metav1.Condition{waiting} })},
		{name: "root execution hold", want: all, old: root, next: onStage(root, func(s *tidev1.Stage) {
			s.Status.Conditions = []metav1.Condition{{Type: tidev1.ConditionVerifyHalt, Status: metav1.ConditionTrue, Reason: "Halted"}}
		})},
		// The containing Stage's outcome and accounting progress: its outcome
		// starts only after every contained Task is accepted, and no Task
		// decision reads it. Settlement only releases verifier capacity to the
		// Tasks awaiting a check.
		{name: "inner outcome requested", old: inner, next: onStage(inner, func(s *tidev1.Stage) { s.Status.VerificationExecution = outcomeExecution(stageExecutionRequested) })},
		{name: "inner outcome running", old: onStage(inner, func(s *tidev1.Stage) { s.Status.VerificationExecution = outcomeExecution(stageExecutionRequested) }),
			next: onStage(inner, func(s *tidev1.Stage) { s.Status.VerificationExecution = outcomeExecution(stageExecutionRunning) })},
		{name: "inner outcome completed", old: onStage(inner, func(s *tidev1.Stage) { s.Status.VerificationExecution = outcomeExecution(stageExecutionRunning) }),
			next: onStage(inner, func(s *tidev1.Stage) {
				s.Status.VerificationExecution = settledOutcome(outcomeExecution(stageExecutionCompleted), false)
			})},
		{name: "inner outcome settled", want: []string{awaiting.Name, poolB.Name}, old: onStage(inner, func(s *tidev1.Stage) {
			s.Status.VerificationExecution = settledOutcome(outcomeExecution(stageExecutionCompleted), false)
		}),
			next: onStage(inner, func(s *tidev1.Stage) {
				s.Status.VerificationExecution = settledOutcome(outcomeExecution(stageExecutionCompleted), true)
			})},
		{name: "inner loop progress", old: inner, next: onStage(inner, func(s *tidev1.Stage) {
			s.Status.LoopStatus = &tidev1.LoopStatus{Iteration: 1}
			s.Status.LoopStartedAt = &metav1.Time{Time: time.Unix(100, 0)}
		})},
		{name: "inner readiness progress", old: inner, next: onStage(inner, func(s *tidev1.Stage) {
			s.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: metav1.ConditionFalse, Reason: "StageOutcomePending", Message: "children accepted"}}
			s.Status.ObservedGeneration = 1
		})},
		// A containing approval is read by every contained Task.
		{name: "inner approval recorded", want: contained, old: inner, next: onStage(inner, func(s *tidev1.Stage) {
			s.Status.Approval = &tidev1.StageApprovalRecord{Actor: "reviewer", StageUID: string(s.UID)}
		})},
		// An awaited Stage's outcome progresses, settles and is accepted. Only
		// its settled receipt and acceptance wake its dependents, direct and
		// inherited. Settlement also releases verifier capacity to the Tasks
		// awaiting a check.
		{name: "upstream outcome running", old: upstream, next: onStage(upstream, func(s *tidev1.Stage) { s.Status.VerificationExecution = outcomeExecution(stageExecutionRunning) })},
		{name: "upstream outcome settled", want: []string{downstream.Name, inherited.Name, awaiting.Name, poolB.Name}, old: onStage(upstream, func(s *tidev1.Stage) { s.Status.VerificationExecution = outcomeExecution(stageExecutionRunning) }),
			next: onStage(upstream, func(s *tidev1.Stage) {
				s.Status.VerificationExecution = settledOutcome(outcomeExecution(stageExecutionCompleted), true)
			})},
		{name: "upstream accepted", want: []string{downstream.Name, inherited.Name}, old: upstream, next: onStage(upstream, func(s *tidev1.Stage) {
			s.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: metav1.ConditionTrue, Reason: stageAcceptedReason, ObservedGeneration: 1}}
		})},
		{name: "upstream hold published", old: upstream, next: onStage(upstream, func(s *tidev1.Stage) { s.Status.Conditions = []metav1.Condition{waiting} })},
		{name: "Task executor settles", want: []string{running.Name}, old: running, next: onTask(running, func(x *tidev1.Task) { x.Status.StageExecution = settled })},
		{name: "accepted Task withdrawn", want: []string{done.Name, dependent.Name}, old: done, next: onTask(done, func(x *tidev1.Task) {
			x.Status.Conditions = []metav1.Condition{{Type: "StageReady", Status: metav1.ConditionFalse, Reason: "TaskAcceptancePending", ObservedGeneration: 1}}
		})},
		// Sealed membership and the current graph read every member.
		{name: "Task culled", want: []string{running.Name, done.Name, poolA.Name}, old: running, next: onTask(running, func(x *tidev1.Task) { x.Spec.Culled = &tidev1.CullMarker{} })},
		{name: "Task created in the revision", want: []string{"foreign", done.Name, poolA.Name}, next: f.task("foreign", inner)},
		// The accepted winner's quorum reads every sibling's settled check.
		{name: "Tidepool sibling check settles", want: []string{poolB.Name, awaiting.Name, poolA.Name}, old: poolB, next: onTask(poolB, func(x *tidev1.Task) {
			x.Status.StageCheckExecution = &tidev1.StageTaskCheckExecution{ID: "check-b", State: stageExecutionCompleted, Settled: true}
		})},
		{name: "Task trace recorded", want: []string{running.Name}, old: running, next: onTask(running, func(x *tidev1.Task) { x.Status.TaskTraceSpanID = "span" })},
		{name: "Task hold published", want: []string{running.Name}, old: running, next: onTask(running, func(x *tidev1.Task) { x.Status.Conditions = []metav1.Condition{waiting} })},
	} {
		got := f.r.taskWakes(context.Background(), step.old, step.next)
		want := map[string]bool{}
		for _, name := range step.want {
			want[name] = true
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s woke %v, want %v", step.name, got, want)
		}
		total += len(got)
	}
	t.Logf("wakes=%d mapper API reads: %s", total, formatBudget(f.reads.counts, 1))
	if total > wakeBudget {
		t.Errorf("representative flow woke %d Task reconciles, budget %d", total, wakeBudget)
	}
	if len(f.reads.counts) != 0 {
		t.Errorf("wake mapping read past the informer cache: %s", formatBudget(f.reads.counts, 1))
	}
}

// Each Stage field a Task decision reads still wakes exactly the Tasks that
// read it: a containing Stage's membership view wakes the Tasks it contains,
// and an awaited Stage's accepted evidence wakes its dependents, both direct
// and through a containing Stage's declaration. Every other field wakes none.
func TestStageTaskWakeFields(t *testing.T) {
	t.Parallel()
	f := newStageTaskWakeFixture(t)
	contained := []string{"done", "running", "dependent", "awaiting", "pool-a", "pool-b", "downstream"}
	dependents := []string{"downstream", "inherited"}
	hold := func(condition string) func(*tidev1.Stage) {
		return func(s *tidev1.Stage) {
			s.Status.Conditions = []metav1.Condition{{Type: condition, Status: metav1.ConditionTrue, Reason: "Held"}}
		}
	}
	type field struct {
		name string
		edit func(*tidev1.Stage)
		// base, when set, prepares the Stage before and after the edit.
		base func(*tidev1.Stage)
	}
	holds := make([]field, 0, len(stageadmission.ExecutionHoldConditions))
	for _, condition := range stageadmission.ExecutionHoldConditions {
		holds = append(holds, field{name: condition + " hold", edit: hold(condition)})
	}
	// Admission, seals, approval, holds, policy and capacity ceilings.
	membership := append([]field{
		{name: "plan revision", edit: func(s *tidev1.Stage) { s.Spec.Plan = &tidev1.StagePlanBinding{Revision: 2} }},
		{name: "policy", edit: func(s *tidev1.Stage) { s.Spec.Policy = &tidev1.StagePolicy{} }},
		{name: "executor ceiling", edit: func(s *tidev1.Stage) { s.Spec.Concurrency = &tidev1.StageConcurrency{Executor: new(int32(1))} }},
		{name: "execution dependencies", edit: func(s *tidev1.Stage) { s.Spec.ExecutionDependencies = []tidev1.StagePrerequisite{{Revision: 1}} }},
		{name: "cull requested", edit: func(s *tidev1.Stage) { s.Spec.Cull = &tidev1.StageCull{Reason: "withdrawn"} }},
		{name: "rescope requested", edit: func(s *tidev1.Stage) { s.Spec.Rescope = &tidev1.StageRescope{RequestID: "r1"} }},
		{name: "rescope progress", edit: func(s *tidev1.Stage) { s.Status.Rescope = &tidev1.StageRescopeStatus{State: "Planning"} }},
		{name: "revision superseded", edit: func(s *tidev1.Stage) { s.Status.Superseded = []tidev1.SupersededStageRevision{{}} }},
		{name: "revision admitted", edit: func(s *tidev1.Stage) { s.Status.AdmittedRevision = &tidev1.StageAdmissionRecord{Seal: "seal"} }},
		{name: "approval", edit: func(s *tidev1.Stage) { s.Status.Approval = &tidev1.StageApprovalRecord{Actor: "reviewer"} }},
		{name: "replacement", edit: func(s *tidev1.Stage) { s.UID = "replacement-uid" }},
		{name: "deleting", edit: func(s *tidev1.Stage) { s.DeletionTimestamp = &metav1.Time{Time: time.Unix(100, 0)} }},
		{name: "ownership", edit: func(s *tidev1.Stage) { s.OwnerReferences = []metav1.OwnerReference{{Name: "owner"}} }},
	}, holds...)
	// What an accepted prerequisite's proof binds beyond membership.
	evidence := []field{
		{name: "pending revision", edit: func(s *tidev1.Stage) { s.Status.PendingRevision = &tidev1.StageAdmissionRecord{} }},
		{name: "settled outcome receipt", edit: func(s *tidev1.Stage) {
			s.Status.VerificationExecution = settledOutcome(outcomeExecution(stageExecutionCompleted), true)
		}},
		{name: "accepted", edit: func(s *tidev1.Stage) {
			s.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: metav1.ConditionTrue, Reason: stageAcceptedReason, ObservedGeneration: 1}}
		}},
	}
	noise := []field{
		{name: "outcome requested", edit: func(s *tidev1.Stage) { s.Status.VerificationExecution = outcomeExecution(stageExecutionRequested) }},
		{name: "outcome completed unsettled", edit: func(s *tidev1.Stage) {
			s.Status.VerificationExecution = settledOutcome(outcomeExecution(stageExecutionCompleted), false)
		}},
		{name: "planner running", edit: func(s *tidev1.Stage) {
			s.Status.PlannerExecution = &outcomeExecution(stageExecutionRunning).StagePlannerExecution
		}},
		{name: "loop progress", edit: func(s *tidev1.Stage) { s.Status.LoopStatus = &tidev1.LoopStatus{Iteration: 2} }},
		{name: "loop started", edit: func(s *tidev1.Stage) { s.Status.LoopStartedAt = &metav1.Time{Time: time.Unix(100, 0)} }},
		{name: "observed generation", edit: func(s *tidev1.Stage) { s.Status.ObservedGeneration = 3 }},
		{name: "readiness progress", edit: func(s *tidev1.Stage) {
			s.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: metav1.ConditionFalse, Reason: "StageOutcomePending"}}
		}},
		{name: "stale acceptance", edit: func(s *tidev1.Stage) {
			s.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: metav1.ConditionTrue, Reason: stageAcceptedReason, ObservedGeneration: 0}}
		}},
		{name: "hold published", edit: func(s *tidev1.Stage) {
			s.Status.Conditions = []metav1.Condition{{Type: stageWaitingCondition, Status: metav1.ConditionTrue, Reason: "LeaseContended"}}
		}},
		{name: "cleared hold reason", edit: func(s *tidev1.Stage) {
			s.Status.Conditions[0].Reason, s.Status.Conditions[0].Message = "Resumed", "operator"
		}, base: func(s *tidev1.Stage) {
			s.Status.Conditions = []metav1.Condition{{Type: tidev1.ConditionVerifyHalt, Status: metav1.ConditionFalse, Reason: "Halted"}}
		}},
		{name: "accounting protection", edit: func(s *tidev1.Stage) { s.Finalizers = []string{"tideproject.k8s/stage-accounting"} }},
		{name: "annotation", edit: func(s *tidev1.Stage) { s.Annotations = map[string]string{"note": "x"} }},
		{name: "label", edit: func(s *tidev1.Stage) { s.Labels = map[string]string{"note": "x"} }},
		{name: "resourceVersion", edit: func(s *tidev1.Stage) { s.ResourceVersion = "new" }},
	}
	check := func(scope *tidev1.Stage, fields []field, want []string) {
		t.Helper()
		for _, field := range fields {
			old := scope
			if field.base != nil {
				old = onStage(scope, field.base)
			}
			got := f.r.taskWakes(context.Background(), old, onStage(old, field.edit))
			wanted := map[string]bool{}
			for _, name := range want {
				wanted[name] = true
			}
			if !reflect.DeepEqual(got, wanted) {
				t.Errorf("%s %s woke %v, want %v", scope.Name, field.name, got, wanted)
			}
		}
	}
	// The Stage containing every fixture Task: membership wakes them all.
	// "done" and "pool-a" are accepted, so membership also wakes them through
	// the Project membership watch; no other Task depends on the inner Stage.
	check(f.inner, membership, contained)
	check(f.inner, evidence, nil)
	check(f.inner, noise, nil)
	// An awaited Stage containing no Task. Its membership also wakes the
	// accepted Tasks of the Project, whose current graph reads it.
	check(f.upstream, membership, append([]string{"done", "pool-a"}, dependents...))
	check(f.upstream, evidence, dependents)
	check(f.upstream, noise, nil)
}

// stageTaskWakeFixture is one Project with a root Stage containing an inner
// Stage, which holds the Tasks, and an upstream Stage that "downstream" waits
// on directly and "inherited" waits on through its containing Stage.
type stageTaskWakeFixture struct {
	r                               *TaskReconciler
	reads                           *apiReads
	project                         *tidev1.Project
	root, inner, upstream, awaiting *tidev1.Stage
	tasks                           map[string]*tidev1.Task
}

func newStageTaskWakeFixture(t *testing.T) *stageTaskWakeFixture {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	f := &stageTaskWakeFixture{tasks: map[string]*tidev1.Task{}}
	f.project = &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "test", UID: "project-uid", Generation: 1}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	projectRef := tidev1.ScopeRef{Kind: "Project", Name: f.project.Name, UID: string(f.project.UID)}
	stage := func(name string, parent tidev1.ScopeRef) *tidev1.Stage {
		return &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "test", UID: types.UID(name + "-uid"), Generation: 1}, Spec: tidev1.StageSpec{ProjectRef: projectRef, ParentRef: parent}}
	}
	ref := func(scope *tidev1.Stage) tidev1.ScopeRef {
		return tidev1.ScopeRef{Kind: stageKind, Name: scope.Name, UID: string(scope.UID)}
	}
	f.root = stage("root", projectRef)
	f.inner, f.upstream, f.awaiting = stage("inner", ref(f.root)), stage("upstream", ref(f.root)), stage("awaiting-upstream", ref(f.root))
	onUpstream := tidev1.StagePrerequisite{Target: ref(f.upstream), Revision: 1, Evidence: "accepted"}
	f.awaiting.Spec.ExecutionDependencies = []tidev1.StagePrerequisite{onUpstream}
	accepted := metav1.Condition{Type: "StageReady", Status: metav1.ConditionTrue, Reason: stageTaskAcceptedReason, ObservedGeneration: 1}
	settled := &tidev1.StageTaskExecution{State: stageExecutionCompleted, Settled: true, Output: &tidev1.StageArtifactRef{Path: "out.json"}}
	for _, name := range []string{"done", "running", "dependent", "awaiting", "pool-a", "pool-b", "downstream"} {
		f.tasks[name] = f.task(name, f.inner)
	}
	f.tasks["inherited"] = f.task("inherited", f.awaiting)
	done := f.tasks["done"]
	done.Status.Conditions = []metav1.Condition{accepted}
	f.tasks["dependent"].Spec.ExecutionDependencies = []tidev1.StagePrerequisite{{Target: tidev1.ScopeRef{Kind: "Task", Name: done.Name, UID: string(done.UID)}, Revision: 1, Evidence: "accepted"}}
	f.tasks["downstream"].Spec.ExecutionDependencies = []tidev1.StagePrerequisite{onUpstream}
	f.tasks["awaiting"].Status.StageExecution = settled
	poolA, poolB := f.tasks["pool-a"], f.tasks["pool-b"]
	for _, sibling := range []*tidev1.Task{poolA, poolB} {
		sibling.Labels = map[string]string{owner.LabelTidepoolGroup: "pool", owner.LabelTidepoolRole: "sibling"}
	}
	poolA.Status.Conditions = []metav1.Condition{accepted}
	poolB.Status.StageExecution = settled
	poolB.Status.StageCheckExecution = &tidev1.StageTaskCheckExecution{ID: "check-b", State: stageExecutionRunning}
	objects := make([]client.Object, 0, 5+len(f.tasks))
	objects = append(objects, f.project, f.root, f.inner, f.upstream, f.awaiting)
	for _, task := range f.tasks {
		objects = append(objects, task)
	}
	c := withTaskIndexes(fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...)).Build()
	f.reads = &apiReads{Reader: nativeDependentListReader{Reader: c}, scheme: scheme, counts: map[string]int{}}
	f.r = &TaskReconciler{Client: c, Deps: TaskReconcilerDeps{CompletionReader: f.reads}}
	return f
}

func (f *stageTaskWakeFixture) task(name string, parent *tidev1.Stage) *tidev1.Task {
	projectRef := tidev1.ScopeRef{Kind: "Project", Name: f.project.Name, UID: string(f.project.UID)}
	return &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "test", UID: types.UID(name + "-uid"), Generation: 1}, Spec: tidev1.TaskSpec{ProjectRef: &projectRef, StageRef: &tidev1.TaskStageRef{Name: parent.Name, UID: string(parent.UID), Revision: 1}}}
}

func onStage(scope *tidev1.Stage, edit func(*tidev1.Stage)) *tidev1.Stage {
	next := scope.DeepCopy()
	edit(next)
	return next
}

func outcomeExecution(state string) *tidev1.StageOutcomeExecution {
	return &tidev1.StageOutcomeExecution{StagePlannerExecution: tidev1.StagePlannerExecution{ID: "outcome-1", TargetRevision: 1, Attempt: 1, JobName: "outcome-1", State: state}}
}

func settledOutcome(e *tidev1.StageOutcomeExecution, settled bool) *tidev1.StageOutcomeExecution {
	e.Output = &tidev1.StageArtifactRef{Path: "outcome.json"}
	e.FinishedAt = &metav1.Time{Time: time.Unix(200, 0)}
	e.Settled = settled
	if settled {
		e.SettledCostCents = new(int64(3))
	}
	return e
}

// An accepted Stage Task revalidates its retained acceptance on every poll and
// wake, so its reads multiply by the Tasks of the Project. Membership,
// admission, approval and hold checks share one fenced observation of the
// same objects, and the pre-Lease steps identify the Project once.
func TestStageTaskWaitingReconcileRequestBudget(t *testing.T) {
	t.Parallel()
	const wakes = 5
	budgetPerWake := map[string]int{"GET Project": 5, "GET Stage": 4, "GET Task": 8, "LIST Stage": 1, "LIST Task": 1, "PATCH status Task": 1}
	r, _, parent, api := configuredSyntheticOutcomeDispatch(t)
	var tasks tidev1.TaskList
	if err := api.List(context.Background(), &tasks, client.InNamespace(parent.Namespace)); err != nil || len(tasks.Items) == 0 {
		t.Fatal("missing fixture Tasks", err)
	}
	budget := newAPIBudget(api)
	tr := &TaskReconciler{Client: budget.cache(), Scheme: r.Scheme, StageWorkspaceRoot: r.WorkspaceRoot, SharedPVCName: r.SharedPVCName, StageTaskDispatchEnabled: true,
		Deps: TaskReconcilerDeps{CompletionReader: budget, Reservations: r.Deps.Reservations, ReserveEstimateCents: r.Deps.ReserveEstimateCents, EndpointAdmission: r.Deps.EndpointAdmission}}
	request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(&tasks.Items[0])}
	total := map[string]int{}
	for range wakes {
		result, err := tr.Reconcile(context.Background(), request)
		counts := budget.take()
		if err != nil || result.RequeueAfter != acceptedRevalidationBackstop {
			t.Fatalf("accepted Task left its poll: result=%+v err=%v", result, err)
		}
		checkRequestBudget(t, counts, budgetPerWake)
		for key, n := range counts {
			total[key] += n
		}
	}
	t.Logf("per reconcile: %s", formatBudget(total, wakes))
	checkAcceptedPollBudget(t, total, wakes, acceptedRevalidationBackstop)
}

// After a Stage repair the old acceptance no longer verifies. An unrelated
// writer acquiring and releasing the Project Lease must not turn that parked
// Task into a one-second poll or cause another status write on every wake.
func TestSupersededTaskAcceptanceAvoidsLease(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, project, parent, api := configuredSyntheticOutcomeDispatch(t)
	task := fixtureTask(t, api, parent)
	budget := newAPIBudget(api)
	tr := &TaskReconciler{Client: budget.cache(), Scheme: r.Scheme, StageWorkspaceRoot: r.WorkspaceRoot, SharedPVCName: r.SharedPVCName, StageTaskDispatchEnabled: true,
		Deps: TaskReconcilerDeps{CompletionReader: budget, Reservations: r.Deps.Reservations, ReserveEstimateCents: r.Deps.ReserveEstimateCents, EndpointAdmission: r.Deps.EndpointAdmission}}
	request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)}
	parent.Spec.Plan.Revision++
	parent.Spec.Plan.Digest = strings.Repeat("b", 64)
	if err := api.Update(ctx, parent); err != nil {
		t.Fatal(err)
	}
	parent.Status.AdmittedRevision.Key = tidev1.StageRevisionKey{Revision: parent.Spec.Plan.Revision, PlanDigest: parent.Spec.Plan.Digest}
	parent.Status.AdmittedRevision.Seal = strings.Repeat("e", 64)
	if err := api.Status().Update(ctx, parent); err != nil {
		t.Fatal(err)
	}

	// First wake must still revalidate and withdraw the old accepted condition.
	if result, err := tr.Reconcile(ctx, request); err != nil || result.RequeueAfter != parkedBackstop {
		t.Fatalf("first wake: result=%+v err=%v", result, err)
	}
	var parked tidev1.Task
	if err := api.Get(ctx, request.NamespacedName, &parked); err != nil {
		t.Fatal(err)
	}
	waiting := meta.FindStatusCondition(parked.Status.Conditions, stageWaitingCondition)
	if currentTaskAcceptedCondition(&parked) != nil || waiting == nil || waiting.Status != metav1.ConditionTrue || waiting.Reason != "TaskRevisionSuperseded" {
		t.Fatalf("old acceptance did not park: %+v", parked.Status.Conditions)
	}
	budget.take()
	lease, err := testAdmissionLeaseStore(api, api).Acquire(ctx, project, "other-eligible-worker")
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"held", "free"} {
		if state == "free" {
			if err := lease.Release(ctx); err != nil {
				t.Fatal(err)
			}
		}
		result, err := tr.Reconcile(ctx, request)
		counts := budget.take()
		if err != nil || result.RequeueAfter != parkedBackstop || counts["GET Lease"] != 0 || budget.leaseWrites(counts, "") != 0 {
			t.Errorf("lease %s: result=%+v err=%v requests=%v", state, result, err, counts)
		}
		var current tidev1.Task
		if err := api.Get(ctx, request.NamespacedName, &current); err != nil {
			t.Fatal(err)
		}
		if current.ResourceVersion != parked.ResourceVersion || api.creates != 0 {
			t.Errorf("lease %s: parked Task was rewritten or dispatched: %v", state, counts)
		}
	}
}

// Each input an accepted Stage's retained proof reads reaches it through a
// watch, and the woken reconcile withdraws the acceptance at once instead of
// at its backstop poll.
func TestAcceptedStageRevalidatesThroughWake(t *testing.T) {
	ctx := context.Background()
	for _, input := range []struct {
		name   string
		change func(t *testing.T, c client.Client, scope *tidev1.Stage) (old, next client.Object)
	}{
		{name: "Project execution hold", change: func(t *testing.T, c client.Client, scope *tidev1.Stage) (client.Object, client.Object) {
			return holdProject(t, c, scope.Namespace, scope.Spec.ProjectRef.Name, tidev1.ConditionVerifyHalt)
		}},
		{name: "Stage created in its containing revision", change: func(t *testing.T, c client.Client, scope *tidev1.Stage) (client.Object, client.Object) {
			return nil, createForeignSibling(t, c, scope)
		}},
	} {
		t.Run(input.name, func(t *testing.T) {
			r, _, scope, _ := syntheticStageVerdict(t, dispatch.VerdictApproved)
			request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)}
			var result ctrl.Result
			var err error
			for range 3 {
				if result, err = r.Reconcile(ctx, request); err != nil {
					t.Fatal(err)
				}
			}
			current := &tidev1.Stage{}
			if err := r.APIReader.Get(ctx, request.NamespacedName, current); err != nil || !stageAcceptedCurrent(current) || result.RequeueAfter != acceptedRevalidationBackstop {
				t.Fatalf("fixture Stage is not accepted on its backstop: result=%+v err=%v", result, err)
			}
			old, next := input.change(t, r.Client, current)
			if !r.stageWakes(ctx, old, next)[scope.Name] {
				t.Fatalf("%s does not wake the accepted Stage", input.name)
			}
			_, _ = r.Reconcile(ctx, request)
			if err := r.APIReader.Get(ctx, request.NamespacedName, current); err != nil {
				t.Fatal(err)
			}
			if stageAcceptedCurrent(current) {
				t.Fatalf("%s left the woken Stage accepted", input.name)
			}
		})
	}
}

// Each input an accepted Task's retained proof or published holds read
// reaches it through a watch, and the woken reconcile acts on it at once
// instead of at its backstop poll.
func TestAcceptedStageTaskRevalidatesThroughWake(t *testing.T) {
	ctx := context.Background()
	for _, input := range []struct {
		name   string
		change func(t *testing.T, c client.Client, task *tidev1.Task) (old, next client.Object)
		// accepted is whether acceptance remains observable after the change.
		accepted bool
		check    func(*tidev1.Task) bool
	}{
		// Acceptance stays observable under a later billing hold; the hold
		// observation must still refresh.
		{name: "Project billing hold", accepted: true, change: func(t *testing.T, c client.Client, task *tidev1.Task) (client.Object, client.Object) {
			return holdProject(t, c, task.Namespace, task.Spec.ProjectRef.Name, tidev1.ConditionBillingHalt)
		}, check: func(task *tidev1.Task) bool {
			holds := meta.FindStatusCondition(task.Status.Conditions, "ExecutionHoldsClear")
			return holds != nil && holds.Status == metav1.ConditionFalse
		}},
		{name: "containing Stage execution hold", change: func(t *testing.T, c client.Client, task *tidev1.Task) (client.Object, client.Object) {
			var parent tidev1.Stage
			if err := c.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: task.Spec.StageRef.Name}, &parent); err != nil {
				t.Fatal(err)
			}
			next := parent.DeepCopy()
			meta.SetStatusCondition(&next.Status.Conditions, metav1.Condition{Type: tidev1.ConditionVerifyHalt, Status: metav1.ConditionTrue, Reason: "Halted"})
			if err := c.Status().Update(ctx, next); err != nil {
				t.Fatal(err)
			}
			return &parent, next
		}},
		{name: "Stage created in the containing revision", change: func(t *testing.T, c client.Client, task *tidev1.Task) (client.Object, client.Object) {
			var parent tidev1.Stage
			if err := c.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: task.Spec.StageRef.Name}, &parent); err != nil {
				t.Fatal(err)
			}
			return nil, createForeignSibling(t, c, &parent)
		}},
	} {
		t.Run(input.name, func(t *testing.T) {
			r, _, parent, api := configuredSyntheticOutcomeDispatch(t)
			var tasks tidev1.TaskList
			if err := api.List(ctx, &tasks, client.InNamespace(parent.Namespace)); err != nil || len(tasks.Items) == 0 {
				t.Fatal("missing fixture Tasks", err)
			}
			tr := &TaskReconciler{Client: api, Scheme: r.Scheme, StageWorkspaceRoot: r.WorkspaceRoot, SharedPVCName: r.SharedPVCName, StageTaskDispatchEnabled: true,
				Deps: TaskReconcilerDeps{CompletionReader: api, Reservations: r.Deps.Reservations, ReserveEstimateCents: r.Deps.ReserveEstimateCents, EndpointAdmission: r.Deps.EndpointAdmission}}
			request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(&tasks.Items[0])}
			if result, err := tr.Reconcile(ctx, request); err != nil || result.RequeueAfter != acceptedRevalidationBackstop {
				t.Fatalf("fixture Task is not accepted on its backstop: result=%+v err=%v", result, err)
			}
			current := &tidev1.Task{}
			if err := api.Get(ctx, request.NamespacedName, current); err != nil || currentTaskAcceptedCondition(current) == nil {
				t.Fatal("fixture Task is not accepted", err)
			}
			old, next := input.change(t, api, current)
			if !tr.taskWakes(ctx, old, next)[current.Name] {
				t.Fatalf("%s does not wake the accepted Task", input.name)
			}
			_, _ = tr.Reconcile(ctx, request)
			if err := api.Get(ctx, request.NamespacedName, current); err != nil {
				t.Fatal(err)
			}
			if (currentTaskAcceptedCondition(current) != nil) != input.accepted {
				t.Fatalf("%s left acceptance %v, want %v: %+v", input.name, currentTaskAcceptedCondition(current) != nil, input.accepted, current.Status.Conditions)
			}
			if input.check != nil && !input.check(current) {
				t.Fatalf("%s was not observed by the woken reconcile: %+v", input.name, current.Status.Conditions)
			}
		})
	}
}

// A Stage whose outcome intent waits on its last child's acceptance receipt
// is woken by the Task status write that records the acceptance, and that
// reconcile dispatches the outcome.
func TestHeldStageOutcomeDispatchesOnChildAcceptance(t *testing.T) {
	ctx := context.Background()
	r, _, parent, api := configuredSyntheticOutcomeDispatch(t)
	child := fixtureTask(t, api, parent)
	restore := withholdTaskAcceptance(t, r, parent, child)
	request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(parent)}
	if _, err := r.Reconcile(ctx, request); err != nil {
		t.Fatal(err)
	}
	var held tidev1.Stage
	if err := api.Get(ctx, request.NamespacedName, &held); err != nil {
		t.Fatal(err)
	}
	intent := meta.FindStatusCondition(held.Status.Conditions, "OutcomeIntentReady")
	if intent == nil || intent.Reason != "OutcomeIntentHeld" || held.Status.VerificationExecution != nil || api.creates != 0 {
		t.Fatalf("outcome did not hold on the absent receipt: %+v", held.Status.Conditions)
	}
	restore()
	unaccepted := child.DeepCopy()
	meta.RemoveStatusCondition(&unaccepted.Status.Conditions, "StageReady")
	if currentTaskAcceptedCondition(child) == nil || !r.stageWakes(ctx, unaccepted, child)[parent.Name] {
		t.Fatal("recording child acceptance does not wake the held Stage")
	}
	if _, err := r.Reconcile(ctx, request); err != nil {
		t.Fatal(err)
	}
	var dispatched tidev1.Stage
	if err := api.Get(ctx, request.NamespacedName, &dispatched); err != nil {
		t.Fatal(err)
	}
	if e := dispatched.Status.VerificationExecution; e == nil || e.State != stageExecutionRunning || api.creates != 1 {
		t.Fatalf("accepted children did not dispatch the outcome: %+v %+v", e, dispatched.Status.Conditions)
	}
}

// fixtureTask returns the first Task of the outcome fixture.
func fixtureTask(t *testing.T, c client.Reader, parent *tidev1.Stage) *tidev1.Task {
	t.Helper()
	var tasks tidev1.TaskList
	if err := c.List(context.Background(), &tasks, client.InNamespace(parent.Namespace)); err != nil || len(tasks.Items) == 0 {
		t.Fatal("missing fixture Tasks", err)
	}
	return &tasks.Items[0]
}

// withholdTaskAcceptance removes the acceptance receipt reference of the
// Task's current attempt, as before the Task publishes it, and returns what
// restores it.
func withholdTaskAcceptance(t *testing.T, r *StageReconciler, scope *tidev1.Stage, task *tidev1.Task) func() {
	t.Helper()
	repo, err := r.stageRepository(scope)
	if err != nil {
		t.Fatal(err)
	}
	name := plumbing.ReferenceName(fmt.Sprintf("refs/tide/task-acceptances/%x/%x", sha256.Sum256([]byte(task.UID)), sha256.Sum256([]byte(task.Status.StageExecution.ID))))
	ref, err := repo.Reference(name, false)
	if err != nil {
		t.Fatal("fixture Task has no acceptance receipt", err)
	}
	if err := repo.Storer.RemoveReference(name); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := repo.Storer.SetReference(ref); err != nil {
			t.Fatal(err)
		}
	}
}

// holdProject publishes an execution hold condition on the Project.
func holdProject(t *testing.T, c client.Client, namespace, name, hold string) (client.Object, client.Object) {
	t.Helper()
	var project tidev1.Project
	if err := c.Get(context.Background(), client.ObjectKey{Namespace: namespace, Name: name}, &project); err != nil {
		t.Fatal(err)
	}
	next := project.DeepCopy()
	meta.SetStatusCondition(&next.Status.Conditions, metav1.Condition{Type: hold, Status: metav1.ConditionTrue, Reason: "Halted"})
	if err := c.Status().Update(context.Background(), next); err != nil {
		t.Fatal(err)
	}
	return &project, next
}

// createForeignSibling creates a Stage bound to scope's containing revision
// under a key its sealed manifest does not name.
func createForeignSibling(t *testing.T, c client.Client, scope *tidev1.Stage) client.Object {
	t.Helper()
	foreign := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "foreign", Namespace: scope.Namespace, UID: "foreign-uid"}, Spec: tidev1.StageSpec{ProjectRef: scope.Spec.ProjectRef, ParentRef: scope.Spec.ParentRef, ParentAdmission: scope.Spec.ParentAdmission}}
	foreign.Spec.ParentAdmission.ChildKey = "foreign"
	if err := c.Create(context.Background(), foreign); err != nil {
		t.Fatal(err)
	}
	return foreign
}
