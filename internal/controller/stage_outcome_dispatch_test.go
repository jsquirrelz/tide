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
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// This adapter supplies synthetic UID/defaults only; production must use the
// real API. Retained child Git evidence remains original and unmodified.
type outcomeDispatchAPI struct {
	client.Client
	creates           int
	beforeReservation func(context.Context, *tidev1.Stage) error
	afterGet          func(context.Context, client.Object) error
}

func (a *outcomeDispatchAPI) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if err := a.Client.Get(ctx, key, obj, opts...); err != nil {
		return err
	}
	if a.afterGet != nil {
		return a.afterGet(ctx, obj)
	}
	return nil
}

func (a *outcomeDispatchAPI) Status() client.SubResourceWriter {
	return outcomeDispatchObservedStatus{SubResourceWriter: a.Client.Status(), owner: a}
}

type outcomeDispatchObservedStatus struct {
	client.SubResourceWriter
	owner *outcomeDispatchAPI
}

func (w outcomeDispatchObservedStatus) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	if scope, ok := obj.(*tidev1.Stage); ok && scope.Status.VerificationExecution != nil && scope.Status.VerificationExecution.Reservation != nil && w.owner.beforeReservation != nil {
		if err := w.owner.beforeReservation(ctx, scope); err != nil {
			return err
		}
	}
	return w.SubResourceWriter.Update(ctx, obj, opts...)
}

func (a *outcomeDispatchAPI) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	if j, ok := obj.(*batchv1.Job); ok {
		a.creates++
		return createSyntheticOutcomeJob(ctx, a.Client, j)
	}
	return a.Client.Create(ctx, obj, opts...)
}
func configuredSyntheticOutcomeDispatch(t *testing.T) (*StageReconciler, *tidev1.Project, *tidev1.Stage, *outcomeDispatchAPI) {
	t.Helper()
	r, _, p, s, _ := configuredOutcomePreparation(t)
	configureSyntheticOutcomeTransport(t, r, p)
	api := &outcomeDispatchAPI{Client: r.Client}
	r.Client = api
	r.APIReader = api
	r.Deps.EndpointAdmission = &podjob.EndpointAdmission{Reader: api, WatchNamespace: p.Namespace, ReadyForDispatch: func() bool { return r.Deps.Reservations.RecoveryReady() }}
	return r, p, s, api
}

func TestStageOutcomePendingChildAvoidsLease(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, project, parent, api := configuredSyntheticOutcomeDispatch(t)
	lease, err := testAdmissionLeaseStore(api, api).Acquire(ctx, project, "other-eligible-worker")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lease.Release(ctx) }()
	var tasks tidev1.TaskList
	if err := api.List(ctx, &tasks, client.InNamespace(parent.Namespace)); err != nil || len(tasks.Items) == 0 {
		t.Fatal("missing fixture Tasks", err)
	}
	child := &tasks.Items[0]
	check := child.Status.StageCheckExecution
	child.Status.StageCheckExecution = nil
	if err := api.Status().Update(ctx, child); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.dispatchStageOutcome(ctx, parent); !errors.Is(err, stageadmission.ErrTaskAcceptancePending) {
		t.Fatal("a parent lacking independent child evidence competed for the Project Lease", err)
	}
	child.Status.StageCheckExecution = check
	if err := api.Status().Update(ctx, child); err != nil {
		t.Fatal(err)
	}
	restore := withholdTaskAcceptance(t, r, parent, child)
	if _, _, err := r.dispatchStageOutcome(ctx, parent); !errors.Is(err, stageadmission.ErrTaskAcceptanceMissing) {
		t.Fatal("a parent lacking a child acceptance receipt competed for the Project Lease", err)
	}
	restore()
	if _, _, err := r.dispatchStageOutcome(ctx, parent); !errors.Is(err, stageadmission.ErrAdmissionLeaseBusy) {
		t.Fatal("presence of child evidence must still require original admission authority", err)
	}
	if api.creates != 0 {
		t.Fatal("preflight dispatched a Job")
	}
}

// A running sibling must not hide the child that can never be accepted, whether
// its executor stopped or its check asked for changes. Incident 2026-12-25: a
// Stage waited on a dependent Task and never named the rejected one before it.
func TestStageOutcomeNamesStoppedChild(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, state := range []string{stageExecutionFailed, stageExecutionUnknown, "TaskCheckRepairable", "TaskCheckUnknown"} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			r, project, parent, api := configuredSyntheticOutcomeDispatch(t)
			var tasks tidev1.TaskList
			if err := api.List(ctx, &tasks, client.InNamespace(parent.Namespace)); err != nil || len(tasks.Items) < 2 {
				t.Fatal("fixture requires sibling Tasks", err)
			}
			stopped := &tasks.Items[len(tasks.Items)-1]
			check := stopped.Status.StageCheckExecution
			for i := range tasks.Items {
				tasks.Items[i].Status.StageCheckExecution = nil
				if err := api.Status().Update(ctx, &tasks.Items[i]); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.checkPendingOutcomeChildren(ctx, project, parent); !errors.Is(err, stageadmission.ErrTaskAcceptancePending) || strings.Contains(err.Error(), "tide rescope") {
				t.Fatal("unfinished children were reported as stopped", err)
			}
			hold, wants := stageadmission.ErrTaskAcceptancePending, []string{stopped.Name, "tide rescope stage/" + parent.Name}
			if strings.HasPrefix(state, "TaskCheck") {
				hold = stageadmission.ErrTaskAcceptanceMissing
				stopped.Status.StageCheckExecution = check
				meta.SetStatusCondition(&stopped.Status.Conditions, metav1.Condition{Type: "StageReady", Status: metav1.ConditionFalse, Reason: state,
					Message: "Check fixture stopped. " + stageTaskReplacement(*stopped.Spec.StageRef), ObservedGeneration: stopped.Generation})
				withholdTaskAcceptance(t, r, parent, stopped)
			} else {
				stopped.Status.StageExecution.State, stopped.Status.StageExecution.Settled = state, true
				wants = append(wants, stopped.Status.StageExecution.ID, state)
			}
			if err := api.Status().Update(ctx, stopped); err != nil {
				t.Fatal(err)
			}
			err := r.checkPendingOutcomeChildren(ctx, project, parent)
			if !errors.Is(err, hold) {
				t.Fatal("stopped child no longer holds its parent", err)
			}
			for _, want := range wants {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("parent hold %q omits %q", err, want)
				}
			}
		})
	}
}

// Full admissions exercise the real worker and Job deadlines.
func TestStageOutcomeDispatchComposesOriginalAuthority(t *testing.T) {
	t.Parallel()
	r, p, s, api := configuredSyntheticOutcomeDispatch(t)
	ctx := context.Background()
	planner := s.Status.PlannerExecution.DeepCopy()
	reservationObserved := false
	repo, err := r.stageRepository(s)
	if err != nil {
		t.Fatal(err)
	}
	api.beforeReservation = func(ctx context.Context, next *tidev1.Stage) error {
		owner := tidev1.ScopeRef{Kind: "Stage", Name: next.Name, UID: string(next.UID)}
		loop, err := stageadmission.ReadVerificationLoop(ctx, repo, next.Namespace, next.Spec.ProjectRef, owner, next.Status.VerificationExecution.ID)
		if err != nil {
			return fmt.Errorf("reservation preceded immutable loop membership: %w", err)
		}
		reservationObserved = true
		return loop.CheckInitialOutcome(next)
	}
	bound, job, err := r.dispatchStageOutcome(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	if !reservationObserved {
		t.Fatal("reservation write boundary was not observed")
	}
	e := bound.Status.VerificationExecution
	if e == nil || e.Reservation == nil || e.Reservation.Cents != 10 || e.JobUID != string(job.UID) || e.DispatchStartedAt == nil || e.State != stageExecutionRunning || e.Settled || api.creates != 1 {
		t.Fatal("outcome dispatcher did not protect and start its own attempt")
	}
	if job.Spec.Suspend == nil || *job.Spec.Suspend || job.Annotations[stageJobActivatedAnnotation] != string(job.UID) || !reflect.DeepEqual(bound.Status.PlannerExecution, planner) || meta.IsStatusConditionTrue(bound.Status.Conditions, "Ready") {
		t.Fatal("outcome dispatch borrowed planner status or conferred Stage acceptance")
	}
	// A retry preserves every receipt, token and consumed activation.
	again, retained, err := r.dispatchStageOutcome(ctx, bound)
	if err != nil {
		t.Fatal(err)
	}
	if api.creates != 1 || again.ResourceVersion != bound.ResourceVersion || retained.ResourceVersion != job.ResourceVersion || !reflect.DeepEqual(again.Status.VerificationExecution, e) || !reflect.DeepEqual(retained.Spec, job.Spec) {
		t.Fatal("outcome retry recreated or rewrote started work")
	}
	var observed tidev1.Project
	if err := api.Get(ctx, client.ObjectKeyFromObject(p), &observed); err != nil {
		t.Fatal(err)
	}
	if observed.Status.Budget.PendingUsage != nil {
		t.Fatal("dispatch created a completion charge")
	}
}

func TestStageOutcomeDispatchRecoversRetainedLoopBeforeReservation(t *testing.T) {
	t.Parallel()
	r, p, s, api := configuredSyntheticOutcomeDispatch(t)
	ctx := context.Background()
	repo, err := r.stageRepository(s)
	if err != nil {
		t.Fatal(err)
	}
	lost := errors.New("lost authority observation after loop retention")
	var retained *stageadmission.VerificationLoop
	api.afterGet = func(ctx context.Context, obj client.Object) error {
		current, ok := obj.(*tidev1.Stage)
		if !ok || current.Status.VerificationExecution == nil || retained != nil {
			return nil
		}
		e := current.Status.VerificationExecution
		owner := tidev1.ScopeRef{Kind: "Stage", Name: current.Name, UID: string(current.UID)}
		loop, err := stageadmission.ReadVerificationLoop(ctx, repo, current.Namespace, current.Spec.ProjectRef, owner, e.ID)
		if errors.Is(err, stageadmission.ErrVerificationLoopMissing) {
			return nil
		}
		if err != nil {
			return err
		}
		retained = loop
		return lost
	}
	if _, _, err := r.dispatchStageOutcome(ctx, s); !errors.Is(err, lost) || retained == nil {
		t.Fatal("post-retention authority interruption not exercised", err)
	}
	api.afterGet = nil
	if err := api.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
		t.Fatal(err)
	}
	e := s.Status.VerificationExecution.DeepCopy()
	if e.Reservation != nil || e.JobUID != "" || e.DispatchStartedAt != nil || api.creates != 0 || r.Deps.Reservations.TotalReservedForProject(p) != 0 {
		t.Fatal("lost loop acknowledgement reserved money or created work")
	}
	bound, job, err := r.dispatchStageOutcome(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	if err := retained.Check(ctx, repo); err != nil {
		t.Fatal("retry rewrote retained membership", err)
	}
	after := bound.Status.VerificationExecution
	if after.ID != e.ID || after.Input != e.Input || !after.RequestedAt.Equal(&e.RequestedAt) || api.creates != 1 || after.JobUID != string(job.UID) || r.Deps.Reservations.TotalReservedForProject(p) != 10 {
		t.Fatal("retry lost original loop identity or duplicated admission")
	}
}

type outcomeDispatchFaultAPI struct {
	client.Client
	step         string
	after, fired bool
	failure      error
}

func (a *outcomeDispatchFaultAPI) Status() client.SubResourceWriter {
	return outcomeDispatchFaultStatus{SubResourceWriter: a.Client.Status(), owner: a}
}

type outcomeDispatchFaultStatus struct {
	client.SubResourceWriter
	owner *outcomeDispatchFaultAPI
}

func (w outcomeDispatchFaultStatus) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	a := w.owner
	s, ok := obj.(*tidev1.Stage)
	if !ok || a.fired || s.Status.VerificationExecution == nil {
		return w.SubResourceWriter.Update(ctx, obj, opts...)
	}
	e := s.Status.VerificationExecution
	step := "requested"
	if e.Reservation != nil {
		step = "reservation"
	}
	if e.DispatchStartedAt != nil {
		step = "creation intent"
	}
	if e.JobUID != "" {
		step = "binding"
	}
	if step != a.step {
		return w.SubResourceWriter.Update(ctx, obj, opts...)
	}
	a.fired = true
	if a.after {
		if err := w.SubResourceWriter.Update(ctx, obj, opts...); err != nil {
			return err
		}
	}
	return a.failure
}
func (a *outcomeDispatchFaultAPI) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	if _, ok := obj.(*batchv1.Job); !ok || a.step != "create" || a.fired {
		return a.Client.Create(ctx, obj, opts...)
	}
	a.fired = true
	if a.after {
		if err := a.Client.Create(ctx, obj, opts...); err != nil {
			return err
		}
	}
	return a.failure
}
func (a *outcomeDispatchFaultAPI) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
	_, isJob := obj.(*batchv1.Job)
	_, isProject := obj.(*tidev1.Project)
	selected := isJob && a.step == "activation" || isProject && a.step == "bypass claim"
	if !selected || a.fired {
		return a.Client.Patch(ctx, obj, patch, opts...)
	}
	a.fired = true
	if a.after {
		if err := a.Client.Patch(ctx, obj, patch, opts...); err != nil {
			return err
		}
	}
	return a.failure
}

// steppedOutcomeClock starts at the current time and advances one millisecond
// per read, so host load cannot spend a fixture's two-minute original loop.
func steppedOutcomeClock() func() time.Time {
	start := time.Now()
	var reads atomic.Int64
	return func() time.Time { return start.Add(time.Duration(reads.Add(1)) * time.Millisecond) }
}

func TestStageOutcomeDispatchLostResponses(t *testing.T) {
	t.Parallel()
	for _, step := range []string{"requested", "reservation", "creation intent", "create", "binding", "activation", "bypass claim"} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			for _, after := range []bool{false, true} {
				t.Run(fmt.Sprintf("after=%v", after), func(t *testing.T) {
					t.Parallel()
					r, p, s, api := configuredSyntheticOutcomeDispatch(t)
					ctx := context.Background()
					planner := s.Status.PlannerExecution.DeepCopy()
					if step == "bypass claim" {
						p.Spec.Budget.AbsoluteCapCents = 1
						p.Annotations = map[string]string{"tideproject.k8s/bypass-budget": "true"}
						if err := api.Update(ctx, p); err != nil {
							t.Fatal(err)
						}
					}
					lost := errors.New("lost outcome dispatch response")
					fault := &outcomeDispatchFaultAPI{Client: api, step: step, after: after, failure: lost}
					r.Client = fault
					if _, _, err := r.dispatchStageOutcome(ctx, s); !errors.Is(err, lost) || !fault.fired {
						t.Fatal("expected write-boundary interruption", err)
					}
					var current tidev1.Stage
					if err := api.Get(ctx, client.ObjectKeyFromObject(s), &current); err != nil {
						t.Fatal(err)
					}
					recorded := current.Status.VerificationExecution.DeepCopy()
					r.Client = api
					bound, job, err := r.dispatchStageOutcome(ctx, &current)
					unrecoverable := step == "creation intent" && after || step == "create" && !after
					if unrecoverable {
						if err == nil || api.creates != 0 {
							t.Fatal("durable creation intent recreated missing unbound Job", err)
						}
					} else {
						if err != nil {
							t.Fatal(err)
						}
						e := bound.Status.VerificationExecution
						if api.creates != 1 || e.Reservation == nil || e.Reservation.Cents != 10 || e.JobUID != string(job.UID) || *job.Spec.Suspend || r.Deps.Reservations.TotalReservedForProject(p) != 10 {
							t.Fatal("retry lost own receipt or doubled money/Job")
						}
						if recorded != nil && (e.ID != recorded.ID || e.Input != recorded.Input || !e.RequestedAt.Equal(&recorded.RequestedAt)) {
							t.Fatal("retry changed retained outcome identity")
						}
					}
					if err := api.Get(ctx, client.ObjectKeyFromObject(s), &current); err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(current.Status.PlannerExecution, planner) {
						t.Fatal("outcome recovery modified planner receipt")
					}
				})
			}
		})
	}
}

func TestStageOutcomeReconcileStartsOwnJob(t *testing.T) {
	t.Parallel()
	r, _, s, api := configuredSyntheticOutcomeDispatch(t)
	ctx := context.Background()
	if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}); err != nil {
		t.Fatal(err)
	}
	if err := api.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
		t.Fatal(err)
	}
	if s.Status.VerificationExecution == nil || s.Status.VerificationExecution.State != stageExecutionRunning || api.creates != 1 || meta.IsStatusConditionTrue(s.Status.Conditions, "Ready") || !meta.IsStatusConditionTrue(s.Status.Conditions, "OutcomeDispatchReady") {
		t.Fatal("normal outcome reconciliation did not start independent work while remaining unaccepted")
	}
	if ready := meta.FindStatusCondition(s.Status.Conditions, "Ready"); ready == nil || ready.Reason != "StageAcceptancePending" {
		t.Fatalf("running independent verifier reported unavailable runtime: %+v", ready)
	}
}

type outcomeReconcileLeaseAPI struct {
	client.Client
	mu      sync.Mutex
	holders map[string]struct{}
}

func (a *outcomeReconcileLeaseAPI) observe(obj client.Object) {
	lease, ok := obj.(*coordinationv1.Lease)
	if !ok || lease.Spec.HolderIdentity == nil || *lease.Spec.HolderIdentity == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.holders[*lease.Spec.HolderIdentity] = struct{}{}
}

func (a *outcomeReconcileLeaseAPI) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	if err := a.Client.Create(ctx, obj, opts...); err != nil {
		return err
	}
	a.observe(obj)
	return nil
}

func (a *outcomeReconcileLeaseAPI) Update(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
	if err := a.Client.Update(ctx, obj, opts...); err != nil {
		return err
	}
	a.observe(obj)
	return nil
}

func TestStageOutcomeReconcileUsesOneProjectLease(t *testing.T) {
	t.Parallel()
	r, p, s, original := configuredSyntheticOutcomeDispatch(t)
	ctx := context.Background()
	api := &outcomeReconcileLeaseAPI{Client: original, holders: make(map[string]struct{})}
	r.Client, r.APIReader = api, api
	r.Deps.EndpointAdmission.Reader = api
	if _, err := r.reconcileStageOutcomeIntent(ctx, s); err != nil {
		t.Fatal(err)
	}
	if err := api.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
		t.Fatal(err)
	}
	e := s.Status.VerificationExecution
	if e == nil || e.State != stageExecutionRunning || e.Reservation == nil || e.Reservation.Cents != 10 || e.JobUID == "" || e.DispatchStartedAt == nil || original.creates != 1 || r.Deps.Reservations.TotalReservedForProject(p) != 10 {
		t.Fatal("normal outcome reconciliation lost protected original work")
	}
	if !meta.IsStatusConditionTrue(s.Status.Conditions, "OutcomeIntentReady") || !meta.IsStatusConditionTrue(s.Status.Conditions, "OutcomeDispatchReady") || meta.IsStatusConditionTrue(s.Status.Conditions, "Ready") {
		t.Fatal("normal dispatch lost its conditions or conferred acceptance")
	}
	api.mu.Lock()
	acquisitions := len(api.holders)
	api.mu.Unlock()
	if acquisitions != 1 {
		t.Fatalf("normal outcome preparation and dispatch acquired %d separate Project Leases; require one original acquisition", acquisitions)
	}
}

// Run independent fault cases in pairs. Wait for a slot before starting
// either original clock or acquiring the Project Lease. The enclosing test
// stays sequential so other admission groups cannot consume the same grace.
func runTimedOutcomeCases(t *testing.T, names []string, run func(*testing.T, string)) {
	t.Helper()
	slots := make(chan struct{}, 2)
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			slots <- struct{}{}
			defer func() { <-slots }()
			run(t, name)
		})
	}
}

func TestStageOutcomeReconcileSingleLease(t *testing.T) {
	t.Parallel()
	runTimedOutcomeCases(t, []string{"preparation only", "requested", "reservation", "creation intent", "create", "activation"}, func(t *testing.T, step string) {
		r, p, s, original := configuredSyntheticOutcomeDispatch(t)
		ctx := context.Background()
		api := &outcomeReconcileLeaseAPI{Client: original, holders: make(map[string]struct{})}
		r.Client, r.APIReader = api, api
		r.Deps.EndpointAdmission.Reader = api
		planner := s.Status.PlannerExecution.DeepCopy()
		var fault *outcomeDispatchFaultAPI
		if step == "preparation only" {
			r.Deps.TidePushImage = ""
		} else {
			fault = &outcomeDispatchFaultAPI{Client: api, step: step, after: true, failure: errors.New("lost normal outcome admission acknowledgement")}
			r.Client = fault
		}
		if _, err := r.reconcileStageOutcomeIntent(ctx, s); err != nil {
			t.Fatal(err)
		}
		if err := api.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
			t.Fatal(err)
		}
		api.mu.Lock()
		acquisitions := len(api.holders)
		api.mu.Unlock()
		if acquisitions != 1 || s.Status.VerificationExecution == nil || !reflect.DeepEqual(s.Status.PlannerExecution, planner) || meta.IsStatusConditionTrue(s.Status.Conditions, "Ready") {
			t.Fatal("normal admission lost original protection or used multiple Leases", acquisitions)
		}
		if step == "preparation only" {
			if !meta.IsStatusConditionTrue(s.Status.Conditions, "OutcomeIntentReady") || meta.IsStatusConditionTrue(s.Status.Conditions, "OutcomeDispatchReady") || s.Status.VerificationExecution.Reservation != nil || original.creates != 0 || r.Deps.Reservations.TotalReservedForProject(p) != 0 {
				t.Fatal("preparation-only configuration created worker or financial authority")
			}
			return
		}
		if !fault.fired {
			t.Fatal("normal reconciliation missed the interruption boundary")
		}
		if step == "requested" {
			if meta.IsStatusConditionTrue(s.Status.Conditions, "OutcomeIntentReady") {
				t.Fatal("lost preparation acknowledgement advertised a complete intent")
			}
		} else if !meta.IsStatusConditionTrue(s.Status.Conditions, "OutcomeIntentReady") || meta.IsStatusConditionTrue(s.Status.Conditions, "OutcomeDispatchReady") {
			t.Fatal("held dispatch lost its recorded intent or advertised activation")
		}
		recorded := s.Status.VerificationExecution.DeepCopy()
		r.Client = api
		api.mu.Lock()
		api.holders = make(map[string]struct{})
		api.mu.Unlock()
		if _, err := r.reconcileStageOutcomeIntent(ctx, s); err != nil {
			t.Fatal(err)
		}
		if err := api.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
			t.Fatal(err)
		}
		e := s.Status.VerificationExecution
		if e.ID != recorded.ID || e.Input != recorded.Input || !e.RequestedAt.Equal(&recorded.RequestedAt) || !reflect.DeepEqual(s.Status.PlannerExecution, planner) || r.Deps.Reservations.TotalReservedForProject(p) != 10 || meta.IsStatusConditionTrue(s.Status.Conditions, "Ready") {
			t.Fatal("normal recovery changed original authority or coverage")
		}
		if step == "creation intent" {
			if original.creates != 0 || e.JobUID != "" || meta.IsStatusConditionTrue(s.Status.Conditions, "OutcomeDispatchReady") {
				t.Fatal("durable creation intent recreated an absent unbound Job")
			}
		} else if original.creates != 1 || e.State != stageExecutionRunning || e.JobUID == "" || !meta.IsStatusConditionTrue(s.Status.Conditions, "OutcomeDispatchReady") {
			t.Fatal("normal recovery duplicated or failed to activate original work")
		}
		api.mu.Lock()
		acquisitions = len(api.holders)
		api.mu.Unlock()
		if acquisitions != 1 {
			t.Fatal("normal recovery reacquired Lease during its own preparation", acquisitions)
		}
	})
}

func TestStageOutcomeDispatchFinancialAndWorkerGates(t *testing.T) {
	t.Parallel()
	runTimedOutcomeCases(t, []string{"one cent below Project cap", "strict Project boundary", "own Project bypass", "bypass with Stage halt", "global endpoint full"}, func(t *testing.T, scenario string) {
		r, p, s, api := configuredSyntheticOutcomeDispatch(t)
		ctx := context.Background()
		wantErr := scenario != "one cent below Project cap" && scenario != "own Project bypass"
		switch scenario {
		case "one cent below Project cap":
			p.Spec.Budget.AbsoluteCapCents = p.Status.Budget.CostSpentCents + 11
		case "strict Project boundary":
			p.Spec.Budget.AbsoluteCapCents = p.Status.Budget.CostSpentCents + 10
		case "own Project bypass", "bypass with Stage halt":
			p.Spec.Budget.AbsoluteCapCents = 1
			p.Annotations = map[string]string{"tideproject.k8s/bypass-budget": "true"}
			if scenario == "bypass with Stage halt" {
				meta.SetStatusCondition(&s.Status.Conditions, metav1.Condition{Type: tidev1.ConditionBillingHalt, Status: metav1.ConditionTrue, Reason: "FixtureHold", Message: "synthetic held authority", ObservedGeneration: s.Generation})
				if err := api.Status().Update(ctx, s); err != nil {
					t.Fatal(err)
				}
			}
		case "global endpoint full":
			for i := range 2 {
				job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("other-endpoint-worker-%d", i), Namespace: p.Namespace, UID: types.UID(fmt.Sprintf("other-endpoint-worker-%d", i)), Labels: map[string]string{podjob.EndpointLabel: "fixture-two", "tideproject.k8s/project-uid": "foreign-project", "tideproject.k8s/role": "planner"}}, Spec: batchv1.JobSpec{Suspend: new(true)}}
				if err := api.Client.Create(ctx, job); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := api.Update(ctx, p); err != nil {
			t.Fatal(err)
		}
		_, _, err := r.dispatchStageOutcome(ctx, s)
		if (err != nil) != wantErr {
			t.Fatal("financial or worker gate result differs", err)
		}
		if err := api.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
			t.Fatal(err)
		}
		if wantErr {
			if api.creates != 0 || s.Status.VerificationExecution != nil && s.Status.VerificationExecution.Reservation != nil {
				t.Fatal("held financial or worker gate acquired money or a Job")
			}
		} else if api.creates != 1 {
			t.Fatal("admitted outcome did not create own Job")
		}
	})
}

func TestStageOutcomeDispatchHoldsOriginalLoopDeadline(t *testing.T) {
	t.Parallel()
	runTimedOutcomeCases(t, []string{"before reservation", "after reservation", "after creation intent", "after binding"}, func(t *testing.T, boundary string) {
		r, p, s, api := configuredSyntheticOutcomeDispatch(t)
		ctx := context.Background()
		var observed bool
		// The fixture's stepped clock holds the original loop open until the
		// observed boundary jumps it a day past the deadline, however slowly a
		// loaded or racing host reaches that boundary.
		api.afterGet = func(_ context.Context, obj client.Object) error {
			current, ok := obj.(*tidev1.Stage)
			if !ok || current.Status.VerificationExecution == nil {
				return nil
			}
			e := current.Status.VerificationExecution
			ready := boundary == "before reservation" || boundary == "after reservation" && e.Reservation != nil || boundary == "after creation intent" && e.DispatchStartedAt != nil || boundary == "after binding" && e.JobUID != ""
			if ready {
				observed = true
				expired := e.RequestedAt.Add(24 * time.Hour)
				r.OutcomeNow = func() time.Time { return expired }
			}
			return nil
		}
		if _, _, err := r.dispatchStageOutcome(ctx, s); err == nil || !observed {
			t.Fatal("original loop deadline did not hold observed dispatch boundary", boundary, err)
		}
		api.afterGet = nil
		if err := api.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
			t.Fatal(err)
		}
		var jobs batchv1.JobList
		if err := api.List(ctx, &jobs, client.InNamespace(s.Namespace)); err != nil {
			t.Fatal(err)
		}
		wantJobs := 0
		wantReserved := int64(0)
		if boundary != "before reservation" {
			wantReserved = 10
		}
		// The creation receipt commits Create: a hold observed after it refuses
		// binding and activation and leaves the suspended Job to recovery.
		if boundary == "after creation intent" || boundary == "after binding" {
			wantJobs = 1
		}
		if len(jobs.Items) != wantJobs || api.creates != wantJobs || r.Deps.Reservations.TotalReservedForProject(p) != wantReserved {
			t.Fatal("deadline hold lost coverage or admitted work")
		}
		creationIntent := boundary == "after creation intent" || boundary == "after binding"
		if (s.Status.VerificationExecution.DispatchStartedAt != nil) != creationIntent {
			t.Fatal("deadline hold changed durable creation intent")
		}
		for _, job := range jobs.Items {
			if job.Spec.Suspend == nil || !*job.Spec.Suspend {
				t.Fatal("deadline hold activated retained Job")
			}
		}
	})
}

func TestStageOutcomeDispatchComposesOriginalLoopCoverage(t *testing.T) {
	t.Parallel()
	runTimedOutcomeCases(t, []string{"equality", "over loop budget", "bypass over loop budget", "insufficient remaining", "other member reserve"}, func(t *testing.T, scenario string) {
		r, p, s, api := configuredSyntheticOutcomeDispatch(t)
		ctx := context.Background()
		if scenario == "bypass over loop budget" {
			p.Spec.Budget.AbsoluteCapCents = 1
			p.Annotations = map[string]string{"tideproject.k8s/bypass-budget": "true"}
			if err := api.Update(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		observed := false
		api.afterGet = func(_ context.Context, obj client.Object) error {
			current, ok := obj.(*tidev1.Stage)
			if !ok || current.Status.VerificationExecution == nil || current.Status.VerificationExecution.DispatchStartedAt == nil {
				return nil
			}
			observed = true
			e := current.Status.VerificationExecution
			switch scenario {
			case "equality":
				r.Deps.Reservations.ReserveNonExecutorForProject(p, e.ID, 20)
			case "over loop budget", "bypass over loop budget":
				r.Deps.Reservations.ReserveNonExecutorForProject(p, e.ID, 21)
			case "insufficient remaining":
				now := e.RequestedAt.Add(100 * time.Second)
				r.OutcomeNow = func() time.Time { return now }
			case "other member reserve":
				r.Deps.Reservations.ReserveNonExecutorForProject(p, "nonmember", 21)
			}
			return nil
		}
		_, job, err := r.dispatchStageOutcome(ctx, s)
		wantError := scenario == "over loop budget" || scenario == "bypass over loop budget" || scenario == "insufficient remaining"
		if !observed || (err != nil) != wantError {
			t.Fatal("original loop coverage result", scenario, observed, err)
		}
		api.afterGet = nil
		if err := api.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
			t.Fatal(err)
		}
		if wantError {
			// The hold is first observed after the creation receipt, which commits
			// Create; it refuses binding and activation of that one suspended Job.
			var jobs batchv1.JobList
			if err := api.List(ctx, &jobs, client.InNamespace(s.Namespace)); err != nil {
				t.Fatal(err)
			}
			e := s.Status.VerificationExecution
			if api.creates != 1 || len(jobs.Items) != 1 || jobs.Items[0].Spec.Suspend == nil || !*jobs.Items[0].Spec.Suspend || e.Reservation == nil || e.DispatchStartedAt == nil || e.JobUID != "" {
				t.Fatal("held loop lost conservative creation coverage or bound or activated its Job")
			}
		} else if job == nil || api.creates != 1 || job.Spec.Suspend == nil || *job.Spec.Suspend {
			t.Fatal("loop equality or nonmember spend held admitted Job")
		}
	})
}

func TestStageOutcomeDispatchRechecksSuspensionStatus(t *testing.T) {
	t.Parallel()
	runTimedOutcomeCases(t, []string{"status", "held", "deadline"}, func(t *testing.T, scenario string) {
		r, p, s, api := configuredSyntheticOutcomeDispatch(t)
		ctx := context.Background()
		planner := s.Status.PlannerExecution.DeepCopy()
		injected := false
		var originalToken string
		api.afterGet = func(ctx context.Context, obj client.Object) error {
			job, ok := obj.(*batchv1.Job)
			if !ok || job.UID == "" || injected {
				return nil
			}
			injected = true
			envelope, err := stageJobEnvelope(job)
			if err != nil {
				return err
			}
			originalToken = envelope.SignedToken
			current := job.DeepCopy()
			current.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobSuspended, Status: corev1.ConditionTrue, Reason: "JobSuspended"}}
			if err := api.Client.Status().Update(ctx, current); err != nil {
				return err
			}
			var written batchv1.Job
			if err := api.Client.Get(ctx, client.ObjectKeyFromObject(job), &written); err != nil {
				return err
			}
			if len(written.Status.Conditions) != 1 || written.Status.Conditions[0].Type != batchv1.JobSuspended || written.ResourceVersion == job.ResourceVersion {
				t.Fatal("suspension status race not published")
			}
			switch scenario {
			case "held":
				var owner tidev1.Project
				if err := api.Client.Get(ctx, client.ObjectKeyFromObject(p), &owner); err != nil {
					return err
				}
				if owner.Annotations == nil {
					owner.Annotations = map[string]string{}
				}
				owner.Annotations["tideproject.k8s/reject"] = "hold during suspension observation"
				return api.Update(ctx, &owner)
			case "deadline":
				late := r.stageOutcomeNow().Add(24 * time.Hour)
				r.OutcomeNow = func() time.Time { return late }
			}
			return nil
		}
		bound, job, err := r.dispatchStageOutcome(ctx, s)
		if !injected || api.creates != 1 {
			t.Fatal("original Job status boundary not exercised exactly once")
		}
		if scenario == "status" {
			if err != nil {
				t.Fatalf("suspension status prevented composed outcome admission: %v", err)
			}
			e := bound.Status.VerificationExecution
			if e.JobUID != string(job.UID) || e.State != stageExecutionRunning || job.Spec.Suspend == nil || *job.Spec.Suspend || job.Annotations[stageJobActivatedAnnotation] != string(job.UID) {
				t.Fatal("original own outcome was not bound and activated")
			}
			envelope, err := stageJobEnvelope(job)
			if err != nil || envelope.SignedToken != originalToken {
				t.Fatal("status recheck renewed original credentials", err)
			}
			if !reflect.DeepEqual(planner, bound.Status.PlannerExecution) || meta.IsStatusConditionTrue(bound.Status.Conditions, "Ready") {
				t.Fatal("status recheck borrowed planner or acceptance authority")
			}
		} else {
			if err == nil {
				t.Fatal("changed admission authority activated original Job")
			}
			if err := api.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
				t.Fatal(err)
			}
			if s.Status.VerificationExecution.JobUID != "" || s.Status.VerificationExecution.State != stageExecutionRequested {
				t.Fatal("failed current authority acquired binding")
			}
			var jobs batchv1.JobList
			if err := api.List(ctx, &jobs); err != nil {
				t.Fatal(err)
			}
			if len(jobs.Items) != 1 || jobs.Items[0].Spec.Suspend == nil || !*jobs.Items[0].Spec.Suspend {
				t.Fatal("failed current authority started or duplicated work")
			}
		}
	})
}
