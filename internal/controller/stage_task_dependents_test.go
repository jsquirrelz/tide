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
	"encoding/hex"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

func TestNativeTaskAcceptanceWakesDependents(t *testing.T) {
	t.Parallel()
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "test", UID: "project-uid"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	projectRef := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	root := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "root", Namespace: "test", UID: "root-uid"}, Spec: tidev1.StageSpec{ProjectRef: projectRef, ParentRef: projectRef}}
	task := func(name string) *tidev1.Task {
		return &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "test", UID: types.UID(name + "-uid")}, Spec: tidev1.TaskSpec{ProjectRef: &projectRef, StageRef: &tidev1.TaskStageRef{Name: root.Name, UID: string(root.UID), Revision: 1}}}
	}
	first, second, unrelated := task("first"), task("second"), task("unrelated")
	dep := tidev1.StagePrerequisite{Target: tidev1.ScopeRef{Kind: "Task", Name: first.Name, UID: string(first.UID)}, Revision: 1, Evidence: "accepted"}
	second.Spec.ExecutionDependencies = []tidev1.StagePrerequisite{dep}
	inner := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "inner", Namespace: "test", UID: "inner-uid"}, Spec: tidev1.StageSpec{ProjectRef: projectRef, ParentRef: tidev1.ScopeRef{Kind: "Stage", Name: root.Name, UID: string(root.UID)}, ExecutionDependencies: []tidev1.StagePrerequisite{dep}}}
	inherited := task("inherited")
	inherited.Spec.StageRef.Name, inherited.Spec.StageRef.UID = inner.Name, string(inner.UID)
	foreign := task("foreign")
	foreignProject := projectRef
	foreignProject.UID = "other-project-uid"
	foreign.Spec.ProjectRef, foreign.Spec.ExecutionDependencies = &foreignProject, []tidev1.StagePrerequisite{dep}
	wrongUID := task("wrong-uid")
	wrongUID.Spec.ExecutionDependencies = []tidev1.StagePrerequisite{dep}
	wrongUID.Spec.ExecutionDependencies[0].Target.UID = "recreated-first-uid"
	wrongNamespace := task("foreign-namespace")
	wrongNamespace.Namespace, wrongNamespace.Spec.ExecutionDependencies = "other", []tidev1.StagePrerequisite{dep}
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	c := withTaskIndexes(fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, root, inner, first, second, unrelated, inherited, foreign, wrongUID, wrongNamespace)).Build()
	r := &TaskReconciler{Client: c, Deps: TaskReconcilerDeps{CompletionReader: nativeDependentListReader{Reader: c}}}
	got := r.globalDependentsMapper(context.Background(), first)
	want := map[client.ObjectKey]bool{{Namespace: "test", Name: second.Name}: true, {Namespace: "test", Name: inherited.Name}: true}
	actual := map[client.ObjectKey]bool{}
	for _, request := range got {
		actual[request.NamespacedName] = true
	}
	if !reflect.DeepEqual(actual, want) || len(got) != len(want) {
		t.Fatalf("native prerequisite update mapped %v, want exact UID-bound direct and inherited dependents %v", got, want)
	}
}

func TestNativeStageAcceptanceWakesTaskDependents(t *testing.T) {
	t.Parallel()
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "test", UID: "project-uid"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	projectRef := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	root := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "root", Namespace: "test", UID: "root-uid"}, Spec: tidev1.StageSpec{ProjectRef: projectRef, ParentRef: projectRef}}
	first := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "first", Namespace: "test", UID: "first-uid"}, Spec: tidev1.StageSpec{ProjectRef: projectRef, ParentRef: tidev1.ScopeRef{Kind: "Stage", Name: root.Name, UID: string(root.UID)}}}
	dep := tidev1.StagePrerequisite{Target: tidev1.ScopeRef{Kind: "Stage", Name: first.Name, UID: string(first.UID)}, Revision: 1, Evidence: "accepted"}
	inner := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "inner", Namespace: "test", UID: "inner-uid"}, Spec: tidev1.StageSpec{ProjectRef: projectRef, ParentRef: tidev1.ScopeRef{Kind: "Stage", Name: root.Name, UID: string(root.UID)}, ExecutionDependencies: []tidev1.StagePrerequisite{dep}}}
	task := func(name string, parent *tidev1.Stage) *tidev1.Task {
		return &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "test", UID: types.UID(name + "-uid")}, Spec: tidev1.TaskSpec{ProjectRef: &projectRef, StageRef: &tidev1.TaskStageRef{Name: parent.Name, UID: string(parent.UID), Revision: 1}}}
	}
	direct, inherited, contained, unrelated := task("direct", root), task("inherited", inner), task("contained", first), task("unrelated", root)
	direct.Spec.ExecutionDependencies = []tidev1.StagePrerequisite{dep}
	wrongUID := task("wrong-uid", root)
	wrongUID.Spec.ExecutionDependencies = []tidev1.StagePrerequisite{dep}
	wrongUID.Spec.ExecutionDependencies[0].Target.UID = "recreated-first"
	foreign := task("foreign", root)
	foreignProject := projectRef
	foreignProject.UID = "foreign-project"
	foreign.Spec.ProjectRef, foreign.Spec.ExecutionDependencies = &foreignProject, []tidev1.StagePrerequisite{dep}
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	c := withTaskIndexes(fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, root, first, inner, direct, inherited, contained, unrelated, wrongUID, foreign)).Build()
	r := &TaskReconciler{Client: c, Deps: TaskReconcilerDeps{CompletionReader: nativeDependentListReader{Reader: c}}}
	for _, mapping := range []struct {
		name   string
		mapper func(context.Context, client.Object) []reconcile.Request
		want   []string
	}{
		{name: "evidence", mapper: r.stageDependentTasks, want: []string{direct.Name, inherited.Name}},
		{name: "membership", mapper: r.stageContainedTasks, want: []string{contained.Name}},
	} {
		got := mapping.mapper(context.Background(), first)
		want, actual := map[client.ObjectKey]bool{}, map[client.ObjectKey]bool{}
		for _, name := range mapping.want {
			want[client.ObjectKey{Namespace: "test", Name: name}] = true
		}
		for _, request := range got {
			actual[request.NamespacedName] = true
		}
		if !reflect.DeepEqual(actual, want) || len(got) != len(want) {
			t.Fatalf("Stage %s update mapped %v; want exact UID-bound Task scopes %v", mapping.name, got, want)
		}
	}
}

// A Stage waits on other scopes in two ways: a parent's outcome waits for its
// child Stages, and planning or execution prerequisites wait for a target's
// acceptance or plan. A change to the awaited scope wakes exactly those Stages,
// so a waiting Stage never sits out its polling interval.
func TestNativeScopeEvidenceWakesStageDependents(t *testing.T) {
	t.Parallel()
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "test", UID: "project-uid"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	projectRef := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	stage := func(name string, parent tidev1.ScopeRef) *tidev1.Stage {
		return &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "test", UID: types.UID(name + "-uid")}, Spec: tidev1.StageSpec{ProjectRef: projectRef, ParentRef: parent}}
	}
	ref := func(scope *tidev1.Stage) tidev1.ScopeRef {
		return tidev1.ScopeRef{Kind: "Stage", Name: scope.Name, UID: string(scope.UID)}
	}
	root := stage("root", projectRef)
	first := stage("first", ref(root))
	nested := stage("nested", ref(first))
	onFirst := tidev1.StagePrerequisite{Target: ref(first), Revision: 1, Evidence: "accepted"}
	planner, executor, unrelated := stage("planner", ref(root)), stage("executor", ref(root)), stage("unrelated", ref(root))
	planner.Spec.PlanningPrerequisites = []tidev1.StagePrerequisite{onFirst}
	executor.Spec.ExecutionDependencies = []tidev1.StagePrerequisite{onFirst}
	planned := stage("planned", ref(root))
	planned.Spec.PlanningPrerequisites = []tidev1.StagePrerequisite{{Target: ref(first), Revision: 1, Evidence: "plan"}}
	wrongUID := stage("wrong-uid", ref(root))
	wrongUID.Spec.PlanningPrerequisites = []tidev1.StagePrerequisite{onFirst}
	wrongUID.Spec.PlanningPrerequisites[0].Target.UID = "recreated-first-uid"
	foreign := stage("foreign", ref(root))
	foreign.Spec.ProjectRef.UID = "other-project-uid"
	foreign.Spec.PlanningPrerequisites = []tidev1.StagePrerequisite{onFirst}
	work := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "work", Namespace: "test", UID: "work-uid"}, Spec: tidev1.TaskSpec{ProjectRef: &projectRef, StageRef: &tidev1.TaskStageRef{Name: root.Name, UID: string(root.UID), Revision: 1}}}
	afterWork := stage("after-work", ref(root))
	afterWork.Spec.PlanningPrerequisites = []tidev1.StagePrerequisite{{Target: tidev1.ScopeRef{Kind: "Task", Name: work.Name, UID: string(work.UID)}, Revision: 1, Evidence: "accepted"}}
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	c := withStageIndexes(fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, root, first, nested, planner, executor, unrelated, planned, wrongUID, foreign, work, afterWork)).Build()
	// Notifications map from the informer cache: a read past it per event
	// multiplies with every status write in the Project.
	reads := &apiReads{Reader: nativeDependentListReader{Reader: c}, scheme: scheme, counts: map[string]int{}}
	r := &StageReconciler{Client: c, APIReader: reads}
	defer func() {
		if len(reads.counts) != 0 {
			t.Errorf("evidence mapping read past the informer cache: %s", formatBudget(reads.counts, 1))
		}
	}()
	names := func(requests []reconcile.Request) map[string]bool {
		got := map[string]bool{}
		for _, request := range requests {
			if request.Namespace != "test" || got[request.Name] {
				t.Fatalf("unexpected or repeated request %v", request)
			}
			got[request.Name] = true
		}
		return got
	}
	if got, want := names(r.stageEvidenceDependents(context.Background(), first)), map[string]bool{root.Name: true, planner.Name: true, executor.Name: true, planned.Name: true}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Stage evidence update woke %v, want its parent and exact UID-bound dependents %v", got, want)
	}
	if got, want := names(r.stageEvidenceDependents(context.Background(), work)), map[string]bool{afterWork.Name: true}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Task evidence update woke %v, want its exact Stage dependents %v", got, want)
	}
	if got := r.stageEvidenceDependents(context.Background(), root); len(got) != 0 {
		t.Fatalf("a root Stage with no dependents woke %v", got)
	}
}

type nativeDependentListReader struct{ client.Reader }

func (r nativeDependentListReader) List(ctx context.Context, list client.ObjectList, options ...client.ListOption) error {
	if err := r.Reader.List(ctx, list, options...); err != nil {
		return err
	}
	// The fake client omits API list snapshot identity; production uses the
	// authoritative reader and bounded, version-checked inventory pagination.
	if value, ok := list.(metav1.ListInterface); ok {
		value.SetResourceVersion("fixture-snapshot")
	}
	return nil
}

func TestNativeTaskEvidenceWatchPredicate(t *testing.T) {
	t.Parallel()
	old := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "first", Namespace: "test", UID: "first-uid"}, Spec: tidev1.TaskSpec{StageRef: &tidev1.TaskStageRef{UID: "parent-uid", Revision: 1}}, Status: tidev1.TaskStatus{Conditions: []metav1.Condition{{Type: "StageReady", Status: metav1.ConditionFalse, Reason: "TaskAcceptancePending"}}}}
	predicate := newStatusPhaseOrDepsChangedPredicate()
	for _, test := range []struct {
		name string
		edit func(*tidev1.Task)
		want bool
	}{
		{"accepted current native Task", func(x *tidev1.Task) {
			x.Status.Conditions[0].Status, x.Status.Conditions[0].Reason = metav1.ConditionTrue, "TaskAccepted"
		}, true},
		{"native acceptance withdrawn", func(x *tidev1.Task) { x.Status.Conditions[0].Reason = "AcceptanceInvalidated" }, true},
		{"native dependency revision changes", func(x *tidev1.Task) { x.Spec.ExecutionDependencies = []tidev1.StagePrerequisite{{Revision: 2}} }, true},
		{"native executor receipt changes", func(x *tidev1.Task) { x.Status.StageExecution = &tidev1.StageTaskExecution{State: "Completed"} }, true},
		{"native checker receipt changes", func(x *tidev1.Task) {
			x.Status.StageCheckExecution = &tidev1.StageTaskCheckExecution{State: "Completed"}
		}, true},
		{"resourceVersion only", func(x *tidev1.Task) { x.ResourceVersion = "new" }, false},
		{"unrelated observation condition", func(x *tidev1.Task) {
			x.Status.Conditions = append(x.Status.Conditions, metav1.Condition{Type: "Diagnostic", Status: metav1.ConditionTrue})
		}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			next := old.DeepCopy()
			test.edit(next)
			if got := predicate.Update(event.UpdateEvent{ObjectOld: old, ObjectNew: next}); got != test.want {
				t.Fatalf("predicate=%v want %v; native acceptance must wake dependents without a legacy phase change", got, test.want)
			}
		})
	}
}

func TestNativeStageEvidenceWatchPredicate(t *testing.T) {
	t.Parallel()
	old := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "first", Namespace: "test", UID: "first-uid"}, Status: tidev1.StageStatus{Conditions: []metav1.Condition{{Type: "Ready", Status: metav1.ConditionFalse, Reason: "StageAcceptancePending"}}}}
	predicate := newNativeStageEvidenceChangedPredicate()
	for _, test := range []struct {
		name string
		edit func(*tidev1.Stage)
		want bool
	}{
		{"accepted", func(x *tidev1.Stage) {
			x.Status.Conditions[0].Status, x.Status.Conditions[0].Reason = metav1.ConditionTrue, "StageAccepted"
		}, true},
		{"withdrawn", func(x *tidev1.Stage) { x.Status.Conditions[0].Reason = "StageAcceptanceUnverified" }, true},
		{"rescope", func(x *tidev1.Stage) { x.Spec.Plan = &tidev1.StagePlanBinding{Revision: 2} }, true},
		{"receipt", func(x *tidev1.Stage) {
			x.Status.VerificationExecution = &tidev1.StageOutcomeExecution{StagePlannerExecution: tidev1.StagePlannerExecution{State: "Completed"}}
		}, true},
		{"accounting protection", func(x *tidev1.Stage) { x.Finalizers = []string{"tideproject.k8s/stage-accounting"} }, true},
		{"hold annotation", func(x *tidev1.Stage) { x.Annotations = map[string]string{"hold": "true"} }, true},
		{"replacement", func(x *tidev1.Stage) { x.UID = "replacement-uid" }, true},
		{"deleting", func(x *tidev1.Stage) { x.DeletionTimestamp = &metav1.Time{Time: time.Unix(100, 0)} }, true},
		{"resourceVersion only", func(x *tidev1.Stage) { x.ResourceVersion = "new" }, false},
		{"hold published", func(x *tidev1.Stage) {
			x.Status.Conditions = append(x.Status.Conditions, metav1.Condition{Type: stageWaitingCondition, Status: metav1.ConditionTrue, Reason: "LeaseContended"})
		}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			next := old.DeepCopy()
			test.edit(next)
			if got := predicate.Update(event.UpdateEvent{ObjectOld: old, ObjectNew: next}); got != test.want {
				t.Fatalf("Stage watch predicate=%v want %v", got, test.want)
			}
		})
	}
	if !predicate.Create(event.CreateEvent{Object: old}) || !predicate.Delete(event.DeleteEvent{Object: old}) || predicate.Generic(event.GenericEvent{Object: old}) {
		t.Fatal("Stage lifecycle notification semantics changed")
	}
}

func contendedNativeTask(t *testing.T) (*TaskReconciler, client.Client, *tidev1.Stage, *tidev1.Task) {
	t.Helper()
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "test", UID: "project-uid"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	projectRef := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	digest := strings.Repeat("a", 64)
	// The parent has sealed revision 1, so admission proceeds past the
	// unsealed-parent hold to the prerequisite and Lease checks.
	sealed := &tidev1.StageAdmissionRecord{Key: tidev1.StageRevisionKey{Revision: 1, PlanDigest: digest}, ChildMode: "tasks", Seal: strings.Repeat("c", 64), AdmittedAt: new(metav1.Now())}
	parent := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "root", Namespace: "test", UID: "root-uid"}, Spec: tidev1.StageSpec{ProjectRef: projectRef, ParentRef: projectRef, Plan: &tidev1.StagePlanBinding{Revision: 1, Digest: digest, ChildMode: "tasks"}}, Status: tidev1.StageStatus{AdmittedRevision: sealed}}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "second", Namespace: "test", UID: "second-uid"}, Spec: tidev1.TaskSpec{ProjectRef: &projectRef, StageRef: &tidev1.TaskStageRef{Name: parent.Name, UID: string(parent.UID), Revision: 1, PlanDigest: digest, ChildKey: "second"}}}
	hash := sha256.Sum256([]byte(project.UID))
	stamp := metav1.NewMicroTime(time.Now())
	lease := &coordinationv1.Lease{ObjectMeta: metav1.ObjectMeta{Name: "stage-admission-" + hex.EncodeToString(hash[:])[:40], Namespace: "test", UID: "lease-uid", OwnerReferences: []metav1.OwnerReference{{APIVersion: tidev1.GroupVersion.String(), Kind: "Project", Name: project.Name, UID: project.UID, Controller: new(true), BlockOwnerDeletion: new(true)}}}, Spec: coordinationv1.LeaseSpec{HolderIdentity: new("other-worker"), LeaseDurationSeconds: new(int32(300)), RenewTime: &stamp, AcquireTime: &stamp, LeaseTransitions: new(int32(1))}}
	scheme := runtime.NewScheme()
	for _, register := range []func(*runtime.Scheme) error{tidev1.AddToScheme, coordinationv1.AddToScheme, batchv1.AddToScheme} {
		if err := register(scheme); err != nil {
			t.Fatal(err)
		}
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1.Task{}, &tidev1.Project{}).WithObjects(project, parent, task, lease).Build()
	r := &TaskReconciler{Client: c, StageTaskDispatchEnabled: true, Deps: TaskReconcilerDeps{CompletionReader: c, Reservations: budget.NewReservationStore(), ReserveEstimateCents: 10, EndpointAdmission: &podjob.EndpointAdmission{ExecutorCapacity: 1, ReadyForDispatch: func() bool { return true }}}}
	return r, c, parent, task
}

func TestNativeTaskWaitsForStagePrerequisiteBeforeLease(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"inherited", "direct", "replaced", "revised", "missing", "outcome started"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			r, c, parent, task := contendedNativeTask(t)
			for _, obj := range []client.Object{parent, task} {
				if err := c.Get(ctx, client.ObjectKeyFromObject(obj), obj); err != nil {
					t.Fatal(err)
				}
			}
			target := parent.DeepCopy()
			target.ResourceVersion = ""
			target.Name, target.UID = "branch", "branch-uid"
			target.Status.AdmittedRevision = nil
			deps := []tidev1.StagePrerequisite{{Target: tidev1.ScopeRef{Kind: "Stage", Name: target.Name, UID: string(target.UID)}, Revision: 1, Evidence: "accepted"}}
			switch scenario {
			case "replaced":
				target.UID = "new-uid"
			case "revised":
				target.Spec.Plan.Revision++
			case "outcome started":
				target.Status.VerificationExecution = &tidev1.StageOutcomeExecution{}
			}
			if scenario != "missing" {
				if err := c.Create(ctx, target); err != nil {
					t.Fatal(err)
				}
			}
			var declaring client.Object = parent
			if scenario == "direct" {
				declaring, task.Spec.ExecutionDependencies = task, deps
			} else {
				parent.Spec.ExecutionDependencies = deps
			}
			if err := c.Update(ctx, declaring); err != nil {
				t.Fatal(err)
			}
			_, job, err := r.dispatchStageTask(ctx, task)
			if job != nil || err == nil {
				t.Fatal("unverified dependency authorized a dispatch")
			}
			switch scenario {
			case "inherited", "direct":
				if !stageTaskPrerequisitePending(err) || !errors.Is(err, stageadmission.ErrStageAcceptancePending) {
					t.Fatalf("waited for lease with pending Stage: %v", err)
				}
			case "outcome started":
				if !errors.Is(err, stageadmission.ErrAdmissionLeaseBusy) {
					t.Fatalf("outcome requires ordinary admission under lease: %v", err)
				}
			default:
				if stageTaskPrerequisitePending(err) || errors.Is(err, stageadmission.ErrAdmissionLeaseBusy) {
					t.Fatalf("hidden identity or read failure: %v", err)
				}
			}
		})
	}
}

func TestNativeTaskLeaseContentionIsARecordedHold(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, c, _, task := contendedNativeTask(t)
	result, err := reconcileExit(r.reconcileStageTaskAdmission(ctx, task))
	if err != nil || result.RequeueAfter <= 0 || result.RequeueAfter > 5*time.Second {
		t.Fatalf("ordinary Lease contention should retain bounded polling without error backoff: result=%v err=%v", result, err)
	}
	var current tidev1.Task
	if err := c.Get(ctx, client.ObjectKeyFromObject(task), &current); err != nil {
		t.Fatal(err)
	}
	condition := meta.FindStatusCondition(current.Status.Conditions, "StageDispatchReady")
	if condition == nil || condition.Status != metav1.ConditionFalse || condition.Reason != "StageDispatchHeld" || condition.Message != stageadmission.ErrAdmissionLeaseBusy.Error() || current.Status.StageExecution != nil {
		t.Fatalf("hold must remain explicit without execution intent or reservation: %+v", current.Status)
	}
	var jobs batchv1.JobList
	if err := c.List(ctx, &jobs); err != nil || len(jobs.Items) != 0 {
		t.Fatalf("Lease holder must exclude Job creation: jobs=%v err=%v", jobs.Items, err)
	}
	cleanupFailure := errors.New("cleanup failed during contention")
	r.Deps.CompletionReader = nativeDependentLeaseReadFailure{Reader: c, cause: errors.Join(stageadmission.ErrAdmissionLeaseBusy, cleanupFailure)}
	_, err = r.reconcileStageTaskAdmission(ctx, &current)
	if !errors.Is(err, cleanupFailure) {
		t.Fatalf("joined cleanup failure must not be hidden by contention: %v", err)
	}
	r.Deps.CompletionReader = c
	patchFailure := errors.New("condition publication failed")
	if err := c.Get(ctx, client.ObjectKeyFromObject(task), &current); err != nil {
		t.Fatal(err)
	}
	condition = meta.FindStatusCondition(current.Status.Conditions, "StageDispatchReady")
	condition.Message = "previous hold observation"
	condition.ObservedGeneration-- // A new-generation publication is required even when plain Busy preserves a safe current hold.
	if err := c.Status().Update(ctx, &current); err != nil {
		t.Fatal(err)
	}
	r.Client = nativeDependentPatchFailure{Client: c, cause: patchFailure}
	_, err = r.reconcileStageTaskAdmission(ctx, &current)
	if !errors.Is(err, patchFailure) {
		t.Fatalf("hold scheduling must preserve condition write failure: %v", err)
	}
}

type nativeDependentPatchFailure struct {
	client.Client
	cause error
}

func (c nativeDependentPatchFailure) Status() client.SubResourceWriter {
	return nativeDependentStatusFailure{SubResourceWriter: c.Client.Status(), cause: c.cause}
}

type nativeDependentStatusFailure struct {
	client.SubResourceWriter
	cause error
}

func (w nativeDependentStatusFailure) Patch(context.Context, client.Object, client.Patch, ...client.SubResourcePatchOption) error {
	return w.cause
}

// A joined admission/cleanup error exercises the same propagation boundary as
// suspended-Job cleanup after a lost dispatch response.
type nativeDependentLeaseReadFailure struct {
	client.Reader
	cause error
}

func (r nativeDependentLeaseReadFailure) Get(ctx context.Context, key client.ObjectKey, obj client.Object, options ...client.GetOption) error {
	if _, ok := obj.(*coordinationv1.Lease); ok {
		return r.cause
	}
	return r.Reader.Get(ctx, key, obj, options...)
}

// Settling a verifier receipt releases Project verifier capacity. It wakes
// that Project's work held for capacity, never foreign or already-started work.
func TestVerifierReleaseWakesWaitingProjectWork(t *testing.T) {
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "test", UID: "project-uid"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	projectRef := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	foreignRef := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: "foreign-project-uid"}
	stage := func(name string, ref tidev1.ScopeRef, e *tidev1.StageOutcomeExecution) *tidev1.Stage {
		return &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "test", UID: types.UID(name + "-uid")}, Spec: tidev1.StageSpec{ProjectRef: ref, ParentRef: ref}, Status: tidev1.StageStatus{VerificationExecution: e}}
	}
	started := metav1.NewTime(time.Unix(1000, 0))
	released := stage("released", projectRef, &tidev1.StageOutcomeExecution{StagePlannerExecution: tidev1.StagePlannerExecution{ID: "outcome-1", State: stageExecutionCompleted, DispatchStartedAt: &started}})
	stages := []*tidev1.Stage{
		released,
		stage("unprepared", projectRef, nil),
		stage("requested", projectRef, &tidev1.StageOutcomeExecution{StagePlannerExecution: tidev1.StagePlannerExecution{ID: "outcome-2", State: stageExecutionRequested}}),
		stage("running", projectRef, &tidev1.StageOutcomeExecution{StagePlannerExecution: tidev1.StagePlannerExecution{ID: "outcome-3", State: stageExecutionRunning, DispatchStartedAt: &started}}),
		stage("settled", projectRef, &tidev1.StageOutcomeExecution{StagePlannerExecution: tidev1.StagePlannerExecution{ID: "outcome-4", State: stageExecutionCompleted, Settled: true}}),
		stage("foreign", foreignRef, nil),
	}
	subject := &tidev1.StageTaskExecution{State: stageExecutionCompleted, Settled: true, Output: &tidev1.StageArtifactRef{Path: "out.json"}}
	task := func(name string, executor *tidev1.StageTaskExecution, check *tidev1.StageTaskCheckExecution) *tidev1.Task {
		return &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "test", UID: types.UID(name + "-uid")}, Spec: tidev1.TaskSpec{ProjectRef: &projectRef, StageRef: &tidev1.TaskStageRef{Name: released.Name, UID: string(released.UID), Revision: 1}}, Status: tidev1.TaskStatus{StageExecution: executor, StageCheckExecution: check}}
	}
	settledCheck := task("checked", subject, &tidev1.StageTaskCheckExecution{ID: "check-1", State: stageExecutionCompleted, DispatchStartedAt: &started})
	tasks := []*tidev1.Task{
		settledCheck,
		task("awaiting", subject, nil),
		task("requested-check", subject, &tidev1.StageTaskCheckExecution{ID: "check-2", State: stageExecutionRequested}),
		task("running-check", subject, &tidev1.StageTaskCheckExecution{ID: "check-3", State: stageExecutionRunning, DispatchStartedAt: &started}),
		task("executing", &tidev1.StageTaskExecution{State: stageExecutionRunning}, nil),
		task("unsettled-executor", &tidev1.StageTaskExecution{State: stageExecutionCompleted, Output: subject.Output}, nil),
	}
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	objects := make([]client.Object, 0, 1+len(stages)+len(tasks))
	objects = append(objects, project)
	for _, s := range stages {
		objects = append(objects, s)
	}
	for _, x := range tasks {
		objects = append(objects, x)
	}
	c := withTaskIndexes(withStageIndexes(fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...))).Build()
	names := func(requests []reconcile.Request) map[string]bool {
		out := map[string]bool{}
		for _, request := range requests {
			out[request.Name] = true
		}
		if len(out) != len(requests) {
			t.Fatalf("duplicate wakeups %v", requests)
		}
		return out
	}
	taskReconciler := &TaskReconciler{Client: c, Deps: TaskReconcilerDeps{CompletionReader: nativeDependentListReader{Reader: c}}}
	stageReconciler := &StageReconciler{Client: c}
	wantTasks := map[string]bool{"awaiting": true, "requested-check": true}
	wantStages := map[string]bool{"unprepared": true, "requested": true}
	for _, releasedBy := range []client.Object{released, settledCheck} {
		if got := names(taskReconciler.verifierWaitingTasks(context.Background(), releasedBy)); !reflect.DeepEqual(got, wantTasks) {
			t.Fatalf("release by %s woke Tasks %v, want %v", releasedBy.GetName(), got, wantTasks)
		}
		if got := names(stageReconciler.verifierWaitingStages(context.Background(), releasedBy)); !reflect.DeepEqual(got, wantStages) {
			t.Fatalf("release by %s woke Stages %v, want %v", releasedBy.GetName(), got, wantStages)
		}
	}
}

func TestVerifierReleasedWatchPredicate(t *testing.T) {
	predicate := newVerifierReleasedPredicate()
	check := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", UID: "task-uid"}, Status: tidev1.TaskStatus{StageCheckExecution: &tidev1.StageTaskCheckExecution{ID: "check-1", State: stageExecutionRunning}}}
	outcome := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "stage", UID: "stage-uid"}, Status: tidev1.StageStatus{VerificationExecution: &tidev1.StageOutcomeExecution{StagePlannerExecution: tidev1.StagePlannerExecution{ID: "outcome-1", State: stageExecutionRunning}}}}
	for _, test := range []struct {
		name string
		old  client.Object
		edit func(client.Object)
		want bool
	}{
		{"check settles", check, func(x client.Object) { x.(*tidev1.Task).Status.StageCheckExecution.Settled = true }, true},
		{"check replaced", check, func(x client.Object) { x.(*tidev1.Task).Status.StageCheckExecution.ID = "check-2" }, true},
		{"check archived", check, func(x client.Object) { x.(*tidev1.Task).Status.StageCheckExecution = nil }, true},
		{"check progresses", check, func(x client.Object) { x.(*tidev1.Task).Status.StageCheckExecution.State = stageExecutionCompleted }, false},
		{"outcome settles", outcome, func(x client.Object) { x.(*tidev1.Stage).Status.VerificationExecution.Settled = true }, true},
		{"outcome progresses", outcome, func(x client.Object) { x.(*tidev1.Stage).Status.VerificationExecution.State = stageExecutionCompleted }, false},
		{"unrelated status", outcome, func(x client.Object) {
			x.(*tidev1.Stage).Status.Conditions = []metav1.Condition{{Type: "Ready"}}
		}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			next := test.old.DeepCopyObject().(client.Object)
			test.edit(next)
			if got := predicate.Update(event.UpdateEvent{ObjectOld: test.old, ObjectNew: next}); got != test.want {
				t.Fatalf("verifier release predicate=%v want %v", got, test.want)
			}
		})
	}
	settled := check.DeepCopy()
	settled.Status.StageCheckExecution.Settled = true
	if predicate.Update(event.UpdateEvent{ObjectOld: settled, ObjectNew: settled.DeepCopy()}) || predicate.Create(event.CreateEvent{Object: check}) ||
		!predicate.Delete(event.DeleteEvent{Object: check}) || predicate.Delete(event.DeleteEvent{Object: settled}) {
		t.Fatal("verifier release lifecycle semantics changed")
	}
}

// A rescope that completed while a Task's executor drained leaves that Task
// bound to the superseded revision. Neither its executor nor its independent
// check may enter error backoff: both lanes park through the one exit and
// publish why, so the Task never goes silent. The A08 drain-then-cull run
// failed a drained Task's check dispatch 58 times with an untyped error.
func TestSupersededNativeTaskParksWithoutBackoff(t *testing.T) {
	for _, lane := range []string{"executor", "independent check"} {
		t.Run(lane, func(t *testing.T) {
			ctx := context.Background()
			r, c, parent, task := contendedNativeTask(t)
			for _, obj := range []client.Object{parent, task} {
				if err := c.Get(ctx, client.ObjectKeyFromObject(obj), obj); err != nil {
					t.Fatal(err)
				}
			}
			from := tidev1.StageRevisionKey{Revision: task.Spec.StageRef.Revision, PlanDigest: task.Spec.StageRef.PlanDigest}
			parent.Status.AdmittedRevision = nil
			parent.Status.Superseded = []tidev1.SupersededStageRevision{{
				Request:   tidev1.StageRescope{RequestID: "drain", From: from, ToRevision: from.Revision + 1, Mode: "drain", Reason: "replace", RequestedAt: metav1.Now()},
				Admission: tidev1.StageAdmissionRecord{Key: from, ChildMode: "tasks", Seal: strings.Repeat("c", 64), AdmittedAt: new(metav1.Now())},
			}}
			parent.Spec.Plan.Revision, parent.Spec.Plan.Digest = from.Revision+1, strings.Repeat("b", 64)
			if err := c.Update(ctx, parent); err != nil {
				t.Fatal(err)
			}
			if lane != "executor" {
				finished := metav1.Now()
				task.Status.StageExecution = &tidev1.StageTaskExecution{ID: "drained-executor", JobName: "drained-executor", State: stageExecutionCompleted,
					Parent: *task.Spec.StageRef, DispatchStartedAt: &finished, FinishedAt: &finished, Settled: true, SettledCostCents: new(int64(1)),
					Output: &tidev1.StageArtifactRef{Path: "envelopes/drained-executor/out.json", Commit: strings.Repeat("e", 40), SHA256: strings.Repeat("f", 64)}}
				if err := c.Status().Update(ctx, task); err != nil {
					t.Fatal(err)
				}
			}
			req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)}
			for range 3 {
				result, err := r.Reconcile(ctx, req)
				if err != nil || result.RequeueAfter != parkedBackstop {
					t.Fatalf("superseded Task entered error backoff: result=%+v error=%v", result, err)
				}
			}
			if err := c.Get(ctx, req.NamespacedName, task); err != nil {
				t.Fatal(err)
			}
			waiting := meta.FindStatusCondition(task.Status.Conditions, stageWaitingCondition)
			if waiting == nil || waiting.Status != metav1.ConditionTrue || waiting.Reason != "TaskRevisionSuperseded" {
				t.Fatalf("parked Task did not publish its hold: %+v", task.Status.Conditions)
			}
			if r.Deps.Reservations.TotalReserved() != 0 || task.Status.StageCheckExecution != nil {
				t.Fatal("superseded Task reserved or recorded new work")
			}
		})
	}
}
