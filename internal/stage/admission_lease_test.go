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

package stage

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-logr/logr/funcr"
	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/prometheus/client_golang/prometheus/testutil"
	coordinationv1 "k8s.io/api/coordination/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
)

func admissionLeaseFixture(t *testing.T) (AdmissionLeaseStore, *pendingTestWriter, *tidev1alpha3.Project, *time.Time) {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := tidev1alpha3.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := coordinationv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	project := &tidev1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "default", UID: "project-uid"}, Spec: tidev1alpha3.ProjectSpec{TopologyMode: tidev1alpha3.TopologyModeStages}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project).Build()
	writer := &pendingTestWriter{Client: c}
	now := time.Date(2026, 9, 14, 12, 0, 0, 0, time.UTC)
	store := AdmissionLeaseStore{Reader: c, Writer: writer, Duration: 10 * time.Second, Now: func() time.Time { return now }}
	return store, writer, project, &now
}

func TestAdmissionLeaseExcludesOtherWorkersAndRecoversSameClaim(t *testing.T) {
	t.Parallel()
	store, writer, project, _ := admissionLeaseFixture(t)
	first, err := store.Acquire(context.Background(), project, "worker-a")
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Acquire(context.Background(), project, "worker-b"); got != nil || !errors.Is(err, ErrAdmissionLeaseBusy) {
		t.Fatalf("concurrent holder admitted: %+v %v", got, err)
	}
	recovered, err := store.Acquire(context.Background(), project, "worker-a")
	if err != nil || recovered.uid != first.uid || recovered.generation != first.generation || writer.creates != 1 {
		t.Fatalf("claim recovery duplicated acquisition: %+v %v", recovered, err)
	}
}

func TestAdmissionLeaseRequiresOriginalProject(t *testing.T) {
	t.Parallel()
	store, _, project, now := admissionLeaseFixture(t)
	ctx := context.Background()
	lease, err := store.Acquire(ctx, project, "worker")
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"valid", "version", "name", "namespace", "uid", "nil"} {
		t.Run(field, func(t *testing.T) {
			candidate := project.DeepCopy()
			switch field {
			case "version":
				candidate.ResourceVersion = "newer"
			case "name":
				candidate.Name = "other"
			case "namespace":
				candidate.Namespace = "other"
			case "uid":
				candidate.UID = "replacement"
			case "nil":
				candidate = nil
			}
			err := lease.CheckProject(ctx, candidate)
			if (err == nil) != (field == "valid" || field == "version") {
				t.Fatalf("Project identity check %s: %v", field, err)
			}
		})
	}
	*now = now.Add(10 * time.Second)
	if err := lease.CheckProject(ctx, project); !errors.Is(err, ErrAdmissionLeaseLost) {
		t.Fatalf("expired Project acquisition remained valid: %v", err)
	}
	var absent *AdmissionLease
	if err := absent.CheckProject(ctx, project); !errors.Is(err, ErrAdmissionLeaseLost) {
		t.Fatalf("missing Project acquisition remained valid: %v", err)
	}
}

func TestAdmissionLeaseRejectsStaleGenerationAfterExpiry(t *testing.T) {
	t.Parallel()
	store, _, project, now := admissionLeaseFixture(t)
	old, err := store.Acquire(context.Background(), project, "worker")
	if err != nil {
		t.Fatal(err)
	}
	*now = now.Add(10 * time.Second)
	if err := old.Renew(context.Background()); !errors.Is(err, ErrAdmissionLeaseLost) {
		t.Fatalf("expired holder renewed: %v", err)
	}
	replacement, err := store.Acquire(context.Background(), project, "worker")
	if err != nil {
		t.Fatal(err)
	}
	if replacement.generation != old.generation+1 {
		t.Fatal("takeover did not advance generation")
	}
	if err := old.Check(context.Background()); !errors.Is(err, ErrAdmissionLeaseLost) {
		t.Fatalf("stale generation recovered authority: %v", err)
	}
	if err := old.Release(context.Background()); !errors.Is(err, ErrAdmissionLeaseLost) {
		t.Fatalf("stale holder released successor: %v", err)
	}
	if err := replacement.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestAdmissionLeaseRenewalAndRelease(t *testing.T) {
	t.Parallel()
	store, _, project, now := admissionLeaseFixture(t)
	lease, err := store.Acquire(context.Background(), project, "worker-a")
	if err != nil {
		t.Fatal(err)
	}
	*now = now.Add(8 * time.Second)
	if err := lease.Renew(context.Background()); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(3 * time.Second)
	if err := lease.Check(context.Background()); err != nil {
		t.Fatalf("renewal did not extend claim: %v", err)
	}
	if err := lease.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := lease.Check(context.Background()); !errors.Is(err, ErrAdmissionLeaseLost) {
		t.Fatal("released claim remained usable")
	}
	next, err := store.Acquire(context.Background(), project, "worker-b")
	if err != nil || next.generation != lease.generation+1 {
		t.Fatalf("released lease could not be acquired: %+v %v", next, err)
	}
}

func TestAdmissionLeaseRecoversLostCreateResponse(t *testing.T) {
	t.Parallel()
	store, writer, project, _ := admissionLeaseFixture(t)
	lost := errors.New("lease create response lost")
	writer.lostResponse = lost
	if got, err := store.Acquire(context.Background(), project, "worker-a"); got != nil || !errors.Is(err, lost) {
		t.Fatalf("lost lease response: %+v %v", got, err)
	}
	got, err := store.Acquire(context.Background(), project, "worker-a")
	if err != nil || got == nil || writer.creates != 1 {
		t.Fatalf("lost response duplicated lease: %+v %v", got, err)
	}
}

func TestAdmissionLeaseRejectsOwnerAndIncarnationChanges(t *testing.T) {
	t.Parallel()
	for _, change := range []string{"owner", "incarnation", "expiry"} {
		t.Run(change, func(t *testing.T) {
			t.Parallel()
			store, writer, project, _ := admissionLeaseFixture(t)
			lease, err := store.Acquire(context.Background(), project, "worker")
			if err != nil {
				t.Fatal(err)
			}
			var current coordinationv1.Lease
			if err := writer.Get(context.Background(), client.ObjectKey{Namespace: project.Namespace, Name: lease.name}, &current); err != nil {
				t.Fatal(err)
			}
			switch change {
			case "owner":
				current.OwnerReferences[0].UID = "other-project"
			case "incarnation":
				current.UID = "replacement"
			case "expiry":
				current.Spec.RenewTime = nil
			}
			if err := writer.Update(context.Background(), &current); err != nil {
				t.Fatal(err)
			}
			if err := lease.Check(context.Background()); err == nil {
				t.Fatal("changed lease retained authority")
			}
		})
	}
}

func TestAdmissionLeaseRejectsInvalidConfiguration(t *testing.T) {
	t.Parallel()
	for _, duration := range []time.Duration{time.Second, 301 * time.Second, 5500 * time.Millisecond} {
		store, _, project, _ := admissionLeaseFixture(t)
		store.Duration = duration
		if got, err := store.Acquire(context.Background(), project, "worker"); got != nil || err == nil {
			t.Fatalf("invalid duration %s accepted: %+v %v", duration, got, err)
		}
	}
}

func TestAdmissionLeaseCheckHonorsCancellation(t *testing.T) {
	t.Parallel()
	store, _, project, _ := admissionLeaseFixture(t)
	lease, err := store.Acquire(context.Background(), project, "worker")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := lease.Check(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled work retained authority: %v", err)
	}
}

func TestAdmissionLeaseRecoversLostTakeoverResponse(t *testing.T) {
	t.Parallel()
	store, creator, project, now := admissionLeaseFixture(t)
	if _, err := store.Acquire(context.Background(), project, "worker-a"); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(10 * time.Second)
	lost := errors.New("takeover response lost")
	writer := &dependencyTestWriter{Client: creator.Client, lostResponse: lost}
	store.Writer = writer
	if got, err := store.Acquire(context.Background(), project, "worker-b"); got != nil || !errors.Is(err, lost) {
		t.Fatalf("lost takeover: %+v %v", got, err)
	}
	got, err := store.Acquire(context.Background(), project, "worker-b")
	if err != nil || got == nil || got.generation != 1 || writer.updates != 1 {
		t.Fatalf("takeover recovery repeated update: %+v %v updates=%d", got, err, writer.updates)
	}
}

// A lost write race on the Lease means another writer holds it. It is
// contention, never a reconcile error, and it is never retried in place.
func TestAdmissionLeaseTakeoverConflictIsContentionWithoutRetry(t *testing.T) {
	t.Parallel()
	store, creator, project, now := admissionLeaseFixture(t)
	old, err := store.Acquire(context.Background(), project, "worker-a")
	if err != nil {
		t.Fatal(err)
	}
	*now = now.Add(10 * time.Second)
	writer := &dependencyTestWriter{Client: creator.Client, raceMetadata: true}
	store.Writer = writer
	if got, err := store.Acquire(context.Background(), project, "worker-b"); got != nil || err != ErrAdmissionLeaseBusy || writer.updates != 1 { //nolint:errorlint // callers compare identity
		t.Fatalf("takeover conflict retried or not contention: %+v %v", got, err)
	}
	var current coordinationv1.Lease
	if err := creator.Get(context.Background(), client.ObjectKey{Namespace: project.Namespace, Name: old.name}, &current); err != nil {
		t.Fatal(err)
	}
	if *current.Spec.HolderIdentity != "worker-a" || current.Annotations["concurrent"] != "preserved" {
		t.Fatal("conflicting takeover overwrote live record")
	}
}

type leaseCreateRaceWriter struct {
	client.Client
	creates int
}

func (w *leaseCreateRaceWriter) Create(context.Context, client.Object, ...client.CreateOption) error {
	w.creates++
	return apierrors.NewAlreadyExists(coordinationv1.Resource("leases"), "raced")
}

func TestAdmissionLeaseCreateRaceIsContentionWithoutRetry(t *testing.T) {
	t.Parallel()
	store, creator, project, _ := admissionLeaseFixture(t)
	writer := &leaseCreateRaceWriter{Client: creator.Client}
	store.Writer = writer
	for _, acquire := range []func(context.Context, *tidev1alpha3.Project, string) (*AdmissionLease, error){store.Acquire, store.AcquireForCleanup} {
		writer.creates = 0
		if got, err := acquire(context.Background(), project, "worker-b"); got != nil || err != ErrAdmissionLeaseBusy || writer.creates != 1 { //nolint:errorlint // callers compare identity
			t.Fatalf("create race retried or not contention: %+v %v creates=%d", got, err, writer.creates)
		}
	}
}

func TestAdmissionLeaseRejectsUninitializedAndCancelledAcquisition(t *testing.T) {
	t.Parallel()
	var lease AdmissionLease
	if err := lease.Check(context.Background()); !errors.Is(err, ErrAdmissionLeaseLost) {
		t.Fatalf("uninitialized claim accepted: %v", err)
	}
	store, writer, project, _ := admissionLeaseFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got, err := store.Acquire(ctx, project, "cancelled"); got != nil || !errors.Is(err, context.Canceled) || writer.creates != 0 {
		t.Fatalf("cancelled acquisition wrote lease: %+v %v", got, err)
	}
}

func TestCleanupLeaseSharesAdmissionExclusionDuringDeletion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store, writer, project, _ := admissionLeaseFixture(t)
	project.Finalizers = []string{"fixture-protection"}
	if err := writer.Update(ctx, project); err != nil {
		t.Fatal(err)
	}
	active, err := store.Acquire(ctx, project, "admission")
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Delete(ctx, project); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Acquire(ctx, project, "new-admission"); err == nil {
		t.Fatal("admitted deleting Project")
	}
	if _, err := store.AcquireForCleanup(ctx, project, "cleanup"); !errors.Is(err, ErrAdmissionLeaseBusy) {
		t.Fatal("cleanup bypassed active admission", err)
	}
	if err := active.Release(ctx); err != nil {
		t.Fatal(err)
	}
	cleanup, err := store.AcquireForCleanup(ctx, project, "cleanup")
	if err != nil {
		t.Fatal(err)
	}
	if err := cleanup.Run(ctx, func(ctx context.Context) error { return cleanup.Check(ctx) }); err != nil {
		t.Fatal(err)
	}
	wrong := project.DeepCopy()
	wrong.UID = "replacement"
	if _, err := store.AcquireForCleanup(ctx, wrong, "wrong-project"); err == nil {
		t.Fatal("cleanup accepted different Project UID")
	}
}

func TestAdmissionContentionRequiresOriginalLease(t *testing.T) {
	t.Parallel()
	_, _, p, _ := admissionLeaseFixture(t)
	name := admissionLeaseName(string(p.UID))
	leases := coordinationv1.SchemeGroupVersion.WithResource("leases").GroupResource()
	collision := apierrors.NewConflict(leases, name, errors.New("changed"))
	for _, err := range []error{ErrAdmissionLeaseBusy, collision, apierrors.NewAlreadyExists(leases, name)} {
		if !AdmissionContended(p, err) {
			t.Fatal("missed acquisition contention", err)
		}
	}
	for _, err := range []error{nil, ErrAdmissionLeaseLost, errors.Join(collision, context.Canceled), errors.Join(ErrAdmissionLeaseBusy, ErrAdmissionLeaseLost), apierrors.NewConflict(leases, "foreign", errors.New("changed")), apierrors.NewConflict(tidev1alpha3.GroupVersion.WithResource("tasks").GroupResource(), name, errors.New("changed")), apierrors.NewTimeoutError("uncertain response", 1)} {
		if AdmissionContended(p, err) {
			t.Fatal("suppressed unrelated or combined failure", err)
		}
	}
}

func TestOperatorLeaseWaitHonorsCancellation(t *testing.T) {
	t.Parallel()
	store, _, p, _ := admissionLeaseFixture(t)
	current, err := store.Acquire(context.Background(), p, "worker")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if got, err := store.AcquireForOperator(ctx, p, "operator"); got != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("operator bypassed current holder", err)
	}
	if err := current.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := current.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AcquireForOperator(context.Background(), p, "operator"); err != nil {
		t.Fatal(err)
	}
}

// Acquisitions are counted by site, so their rate attributes Lease writes. A
// contended acquisition names both sides: the contending site in the metric
// and log, and the holding site read from the Lease's holder identity.
// Serial: it reads process-wide Lease acquisition and contention counters.
func TestAdmissionLeaseContentionNamesHolderSite(t *testing.T) {
	store, _, p, _ := admissionLeaseFixture(t)
	holding := store
	holding.Site = "task-completion"
	acquired := AdmissionLeaseAcquisitionsTotal.WithLabelValues("task-completion")
	acquisitions := testutil.ToFloat64(acquired)
	if _, err := holding.Acquire(context.Background(), p, "worker-a"); err != nil {
		t.Fatal(err)
	}
	if testutil.ToFloat64(acquired)-acquisitions != 1 {
		t.Fatal("acquisition was not counted by site")
	}
	var current coordinationv1.Lease
	if err := store.Reader.Get(context.Background(), client.ObjectKey{Namespace: p.Namespace, Name: admissionLeaseName(string(p.UID))}, &current); err != nil {
		t.Fatal(err)
	}
	if *current.Spec.HolderIdentity != "task-completion/worker-a" {
		t.Fatalf("holder identity %q does not name its site", *current.Spec.HolderIdentity)
	}
	contending := store
	contending.Site = "stage-acceptance"
	counter := AdmissionLeaseContentionTotal.WithLabelValues("stage-acceptance", "task-completion", "requeued")
	before := testutil.ToFloat64(counter)
	var logged []string
	ctx := logf.IntoContext(context.Background(), funcr.New(func(_, args string) { logged = append(logged, args) }, funcr.Options{Verbosity: 1}))
	for _, acquire := range []func(context.Context, *tidev1alpha3.Project, string) (*AdmissionLease, error){contending.Acquire, contending.AcquireForCleanup} {
		if got, err := acquire(ctx, p, "worker-b"); got != nil || err != ErrAdmissionLeaseBusy { //nolint:errorlint // callers compare identity
			t.Fatalf("contended acquisition: %+v %v", got, err)
		}
	}
	if got := testutil.ToFloat64(counter) - before; got != 2 {
		t.Fatalf("contention counted %v times, want 2", got)
	}
	if len(logged) != 2 || !strings.Contains(logged[0], "stage-acceptance") || !strings.Contains(logged[0], "task-completion/worker-a") {
		t.Fatalf("contention log does not name both sites: %q", logged)
	}
}

// Manager sessions hold the Lease briefly and often, and a holder that stops
// renewing keeps it for one full duration. An operator outwaits a holder
// longer than the former five-second budget, and a timeout names the holder.
func TestOperatorLeaseOutwaitsHolderAndNamesItOnTimeout(t *testing.T) {
	t.Parallel()
	store, _, p, _ := admissionLeaseFixture(t)
	worker := store
	worker.Site = "task-completion"
	held, err := worker.Acquire(context.Background(), p, "worker")
	if err != nil {
		t.Fatal(err)
	}
	released := make(chan error, 1)
	go func() {
		time.Sleep(6 * time.Second)
		released <- held.Release(context.Background())
	}()
	operator := store
	operator.Site = "operator-resume"
	if got, err := operator.AcquireForOperator(context.Background(), p, "operator"); got == nil || err != nil {
		t.Fatal("operator gave up on a held Lease before it was released", err)
	}
	if err := <-released; err != nil {
		t.Fatal(err)
	}
	other := store
	other.Site = "operator-cull"
	counter := AdmissionLeaseContentionTotal.WithLabelValues("operator-cull", "operator-resume", "operator_timeout")
	before := testutil.ToFloat64(counter)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	got, err := other.AcquireForOperator(ctx, p, "operator")
	if got != nil || !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), `"operator-resume/operator"`) {
		t.Fatal("operator timeout does not name the holder", err)
	}
	if testutil.ToFloat64(counter)-before != 1 {
		t.Fatal("operator timeout was not counted")
	}
}

// resetAdmissionLeaseWakes drops the waiters earlier tests left on the shared
// fixture Project.
func resetAdmissionLeaseWakes(t *testing.T, uid types.UID) {
	t.Helper()
	admissionLeaseWakes.mu.Lock()
	delete(admissionLeaseWakes.queues, uid)
	admissionLeaseWakes.mu.Unlock()
}

// leaseWakeRecorder counts wakes by key; a turn passes on a timer goroutine.
type leaseWakeRecorder struct {
	mu    sync.Mutex
	woken map[string]int
}

func (r *leaseWakeRecorder) ctx(key string) context.Context {
	return WithAdmissionLeaseWake(context.Background(), key, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.woken[key]++
	})
}

func (r *leaseWakeRecorder) take() map[string]int {
	r.mu.Lock()
	defer r.mu.Unlock()
	woken := r.woken
	r.woken = map[string]int{}
	return woken
}

// Serial: any parallel release of the shared fixture Project UID would wake its waiters.
func TestAdmissionLeaseReleaseWakesContendedWaitersInTurn(t *testing.T) {
	store, _, project, _ := admissionLeaseFixture(t)
	resetAdmissionLeaseWakes(t, project.UID)
	recorder := &leaseWakeRecorder{woken: map[string]int{}}
	holder, err := store.Acquire(context.Background(), project, "worker-a")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"task", "task", "stage"} {
		if _, err := store.Acquire(recorder.ctx(key), project, "worker-b"); err != ErrAdmissionLeaseBusy { //nolint:errorlint // callers compare identity
			t.Fatal(err)
		}
	}
	if woken := recorder.take(); len(woken) != 0 {
		t.Fatalf("a waiter woke while the Lease was held: %v", woken)
	}
	if err := holder.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	if woken := recorder.take(); len(woken) != 1 || woken["task"] != 1 {
		t.Fatalf("release woke %v, want only the first contended waiter once", woken)
	}
	again, err := store.Acquire(context.Background(), project, "worker-a")
	if err != nil {
		t.Fatal(err)
	}
	if err := again.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	if woken := recorder.take(); len(woken) != 1 || woken["stage"] != 1 {
		t.Fatalf("the next release woke %v, want the next waiter once", woken)
	}
	third, err := store.Acquire(context.Background(), project, "worker-a")
	if err != nil {
		t.Fatal(err)
	}
	if err := third.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	if woken := recorder.take(); len(woken) != 0 {
		t.Fatalf("a woken waiter woke again without contending: %v", woken)
	}
}

// Siblings with a short path to the Lease contend as soon as a release wakes
// them; a Stage whose seal reads more before acquiring arrives later, and
// each sibling that held the Lease contends again on its next retry. Woken
// together, the siblings always won and the Stage never sealed. Its turn must
// come while the siblings keep contending.
// Serial: resets the fixture Project UID's wake queue.
func TestAdmissionLeaseWaiterIsNotStarvedByRepeatedWaiters(t *testing.T) {
	store, _, project, _ := admissionLeaseFixture(t)
	resetAdmissionLeaseWakes(t, project.UID)
	recorder := &leaseWakeRecorder{woken: map[string]int{}}
	holder, err := store.Acquire(context.Background(), project, "holder")
	if err != nil {
		t.Fatal(err)
	}
	siblings := []string{"task-0", "task-1", "task-2", "task-3", "task-4"}
	contend := func(key string) *AdmissionLease {
		t.Helper()
		lease, err := store.Acquire(recorder.ctx(key), project, key)
		if err != nil && err != ErrAdmissionLeaseBusy { //nolint:errorlint // callers compare identity
			t.Fatal(err)
		}
		return lease
	}
	for _, key := range append([]string{"stage"}, siblings...) {
		if contend(key) != nil {
			t.Fatalf("%s acquired a held Lease", key)
		}
	}
	previous := ""
	for round := range 2 * len(siblings) {
		if err := holder.Release(context.Background()); err != nil {
			t.Fatal(err)
		}
		woken := recorder.take()
		holder = nil
		// Woken siblings reach the Lease first, then a woken Stage, then the
		// sibling that released it.
		for _, key := range append(slices.Clone(siblings), "stage", previous) {
			if woken[key] == 0 && (key != previous || key == "") {
				continue
			}
			lease := contend(key)
			if lease != nil && key == "stage" {
				return
			}
			if lease != nil {
				holder, previous = lease, key
			}
		}
		if holder == nil {
			t.Fatalf("round %d: release woke %v and nobody acquired", round, woken)
		}
	}
	t.Fatal("the Stage waiter never acquired while its siblings re-contended after every release")
}

// A woken waiter whose reconcile no longer contends passes its turn on; the
// waiters behind it never wait for LeaseContended's timer.
// Serial: resets the fixture Project UID's wake queue.
func TestAdmissionLeaseWakePassesAnUnusedTurn(t *testing.T) {
	grace := admissionLeaseWakeGrace
	admissionLeaseWakeGrace = 10 * time.Millisecond
	t.Cleanup(func() { admissionLeaseWakeGrace = grace })
	store, _, project, _ := admissionLeaseFixture(t)
	resetAdmissionLeaseWakes(t, project.UID)
	recorder := &leaseWakeRecorder{woken: map[string]int{}}
	holder, err := store.Acquire(context.Background(), project, "holder")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"idle", "next"} {
		if _, err := store.Acquire(recorder.ctx(key), project, key); err != ErrAdmissionLeaseBusy { //nolint:errorlint // callers compare identity
			t.Fatal(err)
		}
	}
	if err := holder.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	woken := map[string]int{}
	deadline := time.Now().Add(5 * time.Second)
	for woken["next"] == 0 && time.Now().Before(deadline) {
		for key, n := range recorder.take() {
			woken[key] += n
		}
		time.Sleep(time.Millisecond)
	}
	if woken["idle"] != 1 || woken["next"] != 1 {
		t.Fatalf("an unused turn did not pass to the next waiter: %v", woken)
	}
}

// Serial: shares the fixture Project UID's wake queue with the tests above.
func TestAdmissionLeaseWakesAWaiterThatMissedTheRelease(t *testing.T) {
	uid := types.UID(t.Name())
	woken := 0
	ctx := WithAdmissionLeaseWake(context.Background(), "task", func() { woken++ })
	seen := admissionLeaseWakes.releases(uid)
	admissionLeaseWakes.release(uid)
	admissionLeaseWakes.wait(ctx, uid, seen)
	if woken != 1 {
		t.Fatalf("a waiter that contended before a release and registered after it slept: woken %d", woken)
	}
	admissionLeaseWakes.wait(context.Background(), uid, admissionLeaseWakes.releases(uid))
	admissionLeaseWakes.release(uid)
	if woken != 1 {
		t.Fatalf("a context with no wake was woken: %d", woken)
	}
}

// A fast sibling polling just after release must not take the turn of a
// completed check that has been waiting for the same Project.
func TestAdmissionLeaseReleaseReservesCheckTurn(t *testing.T) {
	store, _, project, _ := admissionLeaseFixture(t)
	resetAdmissionLeaseWakes(t, project.UID)
	recorder := &leaseWakeRecorder{woken: map[string]int{}}
	holder, err := store.Acquire(context.Background(), project, "holder")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.AcquireForCleanup(recorder.ctx("check"), project, "completion"); !errors.Is(err, ErrAdmissionLeaseBusy) {
		t.Fatalf("check did not queue: %v", err)
	}
	if err = holder.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	if recorder.take()["check"] != 1 {
		t.Fatal("completion did not wake")
	}
	// Concurrent polls must rejoin behind the waiting completion, even
	// when multiple reconciles race for the released Lease.
	var polls sync.WaitGroup
	for _, key := range []string{"dispatch", "planner", "cleanup"} {
		polls.Go(func() {
			if _, err := store.Acquire(recorder.ctx(key), project, key); !errors.Is(err, ErrAdmissionLeaseBusy) {
				t.Errorf("%s jumped the queue: %v", key, err)
			}
		})
	}
	polls.Wait()
	lease, err := store.AcquireForCleanup(recorder.ctx("check"), project, "completion")
	if err != nil {
		t.Fatal(err)
	}
	for remaining := 3; remaining > 0; remaining-- {
		if err := lease.Release(context.Background()); err != nil {
			t.Fatal(err)
		}
		woken := recorder.take()
		if len(woken) != 1 {
			t.Fatalf("expected one waiting reconcile, got %v", woken)
		}
		for key := range woken {
			lease, err = store.Acquire(recorder.ctx(key), project, key)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := lease.Release(context.Background()); err != nil || len(recorder.take()) != 0 {
		t.Fatalf("queue did not drain: %v", err)
	}
}
