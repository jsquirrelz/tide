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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/event"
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
	const wakes = 5
	for _, state := range []struct {
		name    string
		prepare func(t *testing.T) (*StageReconciler, *tidev1.Stage)
		// tolerated names a Lease site this state still takes on every wake.
		tolerated string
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
		{name: "accepted", budget: map[string]int{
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
				for key, n := range counts {
					total[key] += n
				}
			}
			t.Logf("per reconcile: %s", formatBudget(total, wakes))
		})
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

// withStageIndexes registers the Stage controller's cached field indexes.
func withStageIndexes(b *fake.ClientBuilder) *fake.ClientBuilder {
	for index, extract := range stageIndexes {
		b = b.WithIndex(&tidev1.Stage{}, index, extract)
	}
	return b
}

// stageWakes returns the Stages one update notification enqueues through the
// production watch table. An update maps both of its objects.
func (r *StageReconciler) stageWakes(ctx context.Context, old, next client.Object) map[string]bool {
	update := event.UpdateEvent{ObjectOld: old, ObjectNew: next}
	wakes := map[string]bool{}
	if _, ok := next.(*tidev1.Stage); ok && stageSelfWakePredicate().Update(update) {
		wakes[next.GetName()] = true
	}
	for _, watch := range r.stageWatches() {
		if reflect.TypeOf(watch.object) != reflect.TypeOf(next) || !watch.predicate.Update(update) {
			continue
		}
		for _, object := range []client.Object{old, next} {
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
// still covered by the woken Stage's poll or declared hold.
func TestStageWakeBudget(t *testing.T) {
	const wakeBudget = 17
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
		return tidev1.ScopeRef{Kind: stageAccountingKind, Name: scope.Name, UID: string(scope.UID)}
	}
	accepted := metav1.Condition{Type: "Ready", Status: metav1.ConditionTrue, Reason: stageAcceptedReason, ObservedGeneration: 1}
	root := stage("root", projectRef)
	done, running, dependent := stage("done", ref(root)), stage("running", ref(root)), stage("dependent", ref(root))
	done.Status.Conditions = []metav1.Condition{accepted}
	dependent.Spec.PlanningPrerequisites = []tidev1.StagePrerequisite{{Target: ref(done), Revision: 1, Evidence: "accepted"}}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "work", Namespace: "test", UID: "work-uid"}, Spec: tidev1.TaskSpec{ProjectRef: &projectRef, StageRef: &tidev1.TaskStageRef{Name: running.Name, UID: string(running.UID), Revision: 1}}}
	c := withStageIndexes(fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, root, done, running, dependent, task)).Build()
	reads := &apiReads{Reader: nativeDependentListReader{Reader: c}, scheme: scheme, counts: map[string]int{}}
	r := &StageReconciler{Client: c, APIReader: reads}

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
		// Accepted Stages revalidate on their poll; accounting progress cannot
		// change their decision, while unaccepted work may be waiting on it.
		{name: "Project charge pending", old: project, next: charged, want: []string{root.Name, running.Name, dependent.Name}},
		{name: "Project charge settled", old: charged, next: settled, want: []string{root.Name, running.Name, dependent.Name}},
		{name: "Project trace recorded", want: nil, old: project, next: func() client.Object {
			_, next := onProject(func(p *tidev1.Project) { p.Status.ProjectTraceSpanID = "span" })
			return next
		}()},
		{name: "Project spec changes", want: []string{root.Name, done.Name, running.Name, dependent.Name}, old: project, next: func() client.Object {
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
		{name: "child planner advances", want: []string{running.Name, root.Name}, old: running, next: func() client.Object {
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

// An accepted Stage Task revalidates its retained acceptance on every poll and
// wake, so its reads multiply by the Tasks of the Project. Membership,
// admission, approval and hold checks share one fenced observation of the
// same objects, and the pre-Lease steps identify the Project once.
func TestStageTaskWaitingReconcileRequestBudget(t *testing.T) {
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
		if err != nil || result.RequeueAfter != 30*time.Second {
			t.Fatalf("accepted Task left its poll: result=%+v err=%v", result, err)
		}
		checkRequestBudget(t, counts, budgetPerWake)
		for key, n := range counts {
			total[key] += n
		}
	}
	t.Logf("per reconcile: %s", formatBudget(total, wakes))
}
