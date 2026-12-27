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

// Package budget unit tests for reservation.go.
// Pure-Go unit tests follow cap_test.go table-driven style.
// Rederivation tests use the fake client helper from precharge_test.go.
package budget

import (
	"context"
	"strconv"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// ---------- ReservationStore pure-Go unit tests ----------

func TestReservationStore_ReserveAndTotal(t *testing.T) {
	s := NewReservationStore()
	s.Reserve("task-a", 100)
	s.Reserve("task-b", 200)
	s.Reserve("task-c", 300)

	got := s.TotalReserved()
	if got != 600 {
		t.Errorf("TotalReserved: want 600, got %d", got)
	}
}

// Every reservation change moves Version; reads do not.
func TestReservationStore_VersionMovesOnEveryChange(t *testing.T) {
	s := NewReservationStore()
	project := &tidev1alpha3.Project{ObjectMeta: metav1.ObjectMeta{UID: "project-uid"}}
	if (*ReservationStore)(nil).Version() != 0 {
		t.Fatal("nil store has a version")
	}
	seen := map[uint64]bool{s.Version(): true}
	for _, change := range []struct {
		name string
		do   func()
	}{
		{"reserve", func() { s.Reserve("a", 1) }},
		{"reserve for project", func() { s.ReserveForProject(project, "b", 2) }},
		{"non-executor", func() { s.ReserveNonExecutorForProject(project, "c", 3) }},
		{"group", func() { s.ReserveGroupForProject(project, map[string]int64{"d": 4}) }},
		{"retain", func() {
			if err := s.retainScopedLane(reservationProjectScope(project), "e", 5, false); err != nil {
				t.Fatal(err)
			}
		}},
		{"settle", func() { s.Settle("a") }},
		{"release", func() { s.Release("b") }},
		{"release derived", func() { s.ReleaseDerived("d") }},
	} {
		change.do()
		version := s.Version()
		if seen[version] {
			t.Fatalf("%s left Version at %d", change.name, version)
		}
		seen[version] = true
		_ = s.TotalReservedForProject(project)
		if s.Version() != version {
			t.Fatalf("a read after %s moved Version", change.name)
		}
	}
}

func TestReservationStore_Settle(t *testing.T) {
	s := NewReservationStore()
	s.Reserve("task-x", 500)
	s.Settle("task-x")

	got := s.TotalReserved()
	if got != 0 {
		t.Errorf("after Settle: want 0, got %d", got)
	}
}

func TestReservationStore_Release(t *testing.T) {
	s := NewReservationStore()
	s.Reserve("task-y", 750)
	s.Release("task-y")

	got := s.TotalReserved()
	if got != 0 {
		t.Errorf("after Release: want 0, got %d", got)
	}
}

// ---------- HasHeadroom table tests ----------

func makeProjectWithBudget(cap, spent int64) *tidev1alpha3.Project {
	return &tidev1alpha3.Project{
		Spec: tidev1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Budget: tidev1alpha3.BudgetConfig{AbsoluteCapCents: cap},
		},
		Status: tidev1alpha3.ProjectStatus{
			Budget: tidev1alpha3.BudgetStatus{CostSpentCents: spent},
		},
	}
}

func TestReservationStore_HasHeadroom(t *testing.T) {
	cases := []struct {
		name         string
		cap          int64
		rollingCap   int64
		spent        int64
		reserved     int64
		estimate     int64
		wantHeadroom bool
		wantLimit    int64 // 0: none
		nilProject   bool
		nilStore     bool
	}{
		{
			name: "under cap",
			cap:  1000, spent: 400, reserved: 100, estimate: 200,
			wantHeadroom: true, wantLimit: 500, // 400+100+200=700 < 1000
		},
		{
			name: "at cap (== not allowed by D-05 strict less-than)",
			cap:  1000, spent: 400, reserved: 300, estimate: 300,
			wantHeadroom: false, wantLimit: 300, // 400+300+300=1000 == 1000, not < 1000
		},
		{
			name: "over cap",
			cap:  1000, spent: 900, reserved: 50, estimate: 100,
			wantHeadroom: false, wantLimit: 50, // 900+50+100=1050 > 1000
		},
		{
			name: "zero cap = unlimited",
			cap:  0, spent: 999999, reserved: 0, estimate: 1,
			wantHeadroom: true,
		},
		{
			name: "negative cap = unlimited",
			cap:  -1, spent: 999999, reserved: 0, estimate: 1,
			wantHeadroom: true,
		},
		{
			name: "rolling cap tighter than absolute cap blocks",
			cap:  100000, rollingCap: 1000, spent: 400, reserved: 300, estimate: 300,
			wantHeadroom: false, wantLimit: 300, // 400+300+300=1000 >= rolling 1000, despite huge absolute headroom
		},
		{
			name: "rolling cap only (no absolute cap) blocks",
			cap:  0, rollingCap: 1000, spent: 900, reserved: 50, estimate: 100,
			wantHeadroom: false, wantLimit: 50, // 900+50+100=1050 > rolling 1000
		},
		{
			name: "rolling cap looser than absolute cap — absolute still binds",
			cap:  1000, rollingCap: 100000, spent: 900, reserved: 50, estimate: 100,
			wantHeadroom: false, wantLimit: 50, // 900+50+100=1050 > absolute 1000
		},
		{
			name: "under both caps",
			cap:  1000, rollingCap: 900, spent: 400, reserved: 100, estimate: 200,
			wantHeadroom: true, wantLimit: 400, // 400+100+200=700 < min(1000, 900)
		},
		{
			name:         "nil project",
			nilProject:   true,
			wantHeadroom: true,
		},
		{
			name:     "nil store",
			nilStore: true,
			cap:      100, spent: 200, // would be over cap if store were active
			wantHeadroom: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var store *ReservationStore
			if !tc.nilStore {
				store = NewReservationStore()
				if tc.reserved > 0 {
					store.Reserve("some-task", tc.reserved)
				}
			}

			var project *tidev1alpha3.Project
			if !tc.nilProject {
				project = makeProjectWithBudget(tc.cap, tc.spent)
				project.Spec.Budget.RollingWindowCapCents = tc.rollingCap
			}

			got := store.HasHeadroom(project, tc.estimate)
			if got != tc.wantHeadroom {
				t.Errorf("HasHeadroom(cap=%d, rollingCap=%d, spent=%d, reserved=%d, estimate=%d) = %v; want %v",
					tc.cap, tc.rollingCap, tc.spent, tc.reserved, tc.estimate, got, tc.wantHeadroom)
			}
			limit := store.SpendLimit(project)
			if (limit == nil) != (tc.wantLimit == 0) || limit != nil && *limit != tc.wantLimit {
				t.Errorf("SpendLimit = %v; want %d", limit, tc.wantLimit)
			}
		})
	}
}

// ---------- ReservedFor ----------

func TestReservationStore_ReservedFor(t *testing.T) {
	s := NewReservationStore()
	s.Reserve("uid-a", 100)
	s.Reserve("uid-b", 250)

	if got := s.ReservedFor("uid-a"); got != 100 {
		t.Errorf("ReservedFor(uid-a) = %d, want 100", got)
	}
	if got := s.ReservedFor("uid-missing"); got != 0 {
		t.Errorf("ReservedFor(uid-missing) = %d, want 0", got)
	}
	// Self-exclusion arithmetic: TotalReserved minus the caller's own entry.
	if got := s.TotalReserved() - s.ReservedFor("uid-a"); got != 250 {
		t.Errorf("TotalReserved - ReservedFor(uid-a) = %d, want 250", got)
	}
}

// ---------- ReserveGroup (Phase 56 D-13 whole-shape reservation) ----------

func TestReservationStore_ReserveGroup(t *testing.T) {
	s := NewReservationStore()
	s.ReserveGroup(map[string]int64{
		"uid-sibling-0": 100,
		"uid-sibling-1": 100,
		"uid-reduce":    0,
	})

	if got := s.TotalReserved(); got != 200 {
		t.Errorf("TotalReserved after ReserveGroup: want 200, got %d", got)
	}
	if got := s.ReservedFor("uid-sibling-0"); got != 100 {
		t.Errorf("ReservedFor(uid-sibling-0): want 100, got %d", got)
	}
	if got := s.ReservedFor("uid-reduce"); got != 0 {
		t.Errorf("ReservedFor(uid-reduce): want 0, got %d", got)
	}
}

func TestReservationStore_ReserveGroup_Idempotent(t *testing.T) {
	s := NewReservationStore()
	estimates := map[string]int64{"uid-a": 50, "uid-b": 75}

	s.ReserveGroup(estimates)
	s.ReserveGroup(estimates) // second call must not double-count (Reserve overwrites)

	if got := s.TotalReserved(); got != 125 {
		t.Errorf("TotalReserved after repeated ReserveGroup: want 125 (idempotent), got %d", got)
	}
}

func TestReservationStore_ReserveGroup_NilReceiver(t *testing.T) {
	var s *ReservationStore
	s.ReserveGroup(map[string]int64{"uid": 100}) // must not panic
}

// ---------- RederiveReservations: tidepool sibling Jobs (T-56-03-03) ----------

// TestRederiveReservations_TidepoolSiblingJobs proves the crash-mid-batch
// mitigation path needs no new rederivation logic: a dispatched tidepool
// sibling or reduce is an ORDINARY task Job carrying its own task-uid label,
// so RederiveReservations' existing per-Job scan already restores every
// already-dispatched group member's reservation after a manager restart.
func TestRederiveReservations_TidepoolSiblingJobs(t *testing.T) {
	siblingA := makeJobWithCostLabel("job-gen-s0", "task-uid-gen-s0", 100, 1)
	siblingB := makeJobWithCostLabel("job-gen-s1", "task-uid-gen-s1", 100, 1)
	reduceJob := makeJobWithCostLabel("job-gen-reduce", "task-uid-gen-reduce", 0, 1)
	c := newReservationFakeClient(t, siblingA, siblingB, reduceJob)

	store := NewReservationStore()
	if err := RederiveReservations(context.Background(), c, store); err != nil {
		t.Fatalf("RederiveReservations: %v", err)
	}

	// A known-zero reservation adds no cost; the two siblings retain 200 cents.
	if got := store.TotalReserved(); got != 200 {
		t.Errorf("TotalReserved after tidepool-group rederive: want 200, got %d", got)
	}
	if got := store.ReservedFor("task-uid-gen-s0"); got != 100 {
		t.Errorf("ReservedFor(sibling-0): want 100, got %d", got)
	}
	if got := store.ReservedFor("task-uid-gen-s1"); got != 100 {
		t.Errorf("ReservedFor(sibling-1): want 100, got %d", got)
	}
}

// ---------- TotalReservedFor (subtree-scoped read, D-10/D-62-02c) ----------

func TestReservationStore_TotalReservedFor_NilStore(t *testing.T) {
	var s *ReservationStore
	if got := s.TotalReservedFor([]string{"uid-a", "uid-b"}); got != 0 {
		t.Errorf("nil store TotalReservedFor: want 0, got %d", got)
	}
}

func TestReservationStore_TotalReservedFor_EmptyAndNilUIDs(t *testing.T) {
	s := NewReservationStore()
	s.Reserve("uid-a", 100)

	if got := s.TotalReservedFor(nil); got != 0 {
		t.Errorf("TotalReservedFor(nil): want 0, got %d", got)
	}
	if got := s.TotalReservedFor([]string{}); got != 0 {
		t.Errorf("TotalReservedFor(empty): want 0, got %d", got)
	}
}

func TestReservationStore_TotalReservedFor_DeduplicatesUIDs(t *testing.T) {
	s := NewReservationStore()
	s.Reserve("uid-a", 100)
	s.Reserve("uid-b", 200)

	// uid-a appears three times across two overlapping walks — must be
	// counted exactly once (the D-13 double-count regression class).
	got := s.TotalReservedFor([]string{"uid-a", "uid-b", "uid-a", "uid-a"})
	want := int64(300)
	if got != want {
		t.Errorf("TotalReservedFor(duplicated uid-a): want %d, got %d", want, got)
	}
}

func TestReservationStore_TotalReservedFor_UnreservedUIDsContributeZero(t *testing.T) {
	s := NewReservationStore()
	s.Reserve("uid-a", 100)

	got := s.TotalReservedFor([]string{"uid-a", "uid-never-reserved"})
	want := int64(100)
	if got != want {
		t.Errorf("TotalReservedFor(with unreserved uid): want %d, got %d", want, got)
	}
}

func TestReservationStore_TotalReservedFor_MatchesArithmeticSum(t *testing.T) {
	s := NewReservationStore()
	s.Reserve("uid-a", 100)
	s.Reserve("uid-b", 250)
	s.Reserve("uid-c", 75)

	uids := []string{"uid-a", "uid-b", "uid-c"}
	got := s.TotalReservedFor(uids)

	var want int64
	for _, u := range uids {
		want += s.ReservedFor(u)
	}
	if got != want {
		t.Errorf("TotalReservedFor: want arithmetic sum %d, got %d", want, got)
	}
}

func TestReservationStore_TotalReservedFor_OverEveryUIDEqualsTotalReserved(t *testing.T) {
	s := NewReservationStore()
	s.Reserve("uid-a", 100)
	s.Reserve("uid-b", 250)
	s.Reserve("uid-c", 75)

	got := s.TotalReservedFor([]string{"uid-a", "uid-b", "uid-c"})
	want := s.TotalReserved()
	if got != want {
		t.Errorf("TotalReservedFor(all UIDs) = %d, want TotalReserved() = %d", got, want)
	}
}

// ---------- ReleaseDerived (F2: cull path derived-key sweep) ----------

// TestReservationStore_ReleaseDerived proves the sweep deletes every derived
// key in uid-a's own namespace, leaves the bare uid-a key untouched (the
// caller's existing Release owns that), leaves an unrelated sibling's bare
// and derived keys untouched, and reports the count released.
func TestReservationStore_ReleaseDerived(t *testing.T) {
	s := NewReservationStore()
	s.Reserve("uid-a", 500)
	s.Reserve("uid-a-filter", 100)
	s.Reserve("uid-a-filter-seat0", 50)
	s.Reserve("uid-a-filter-seat1", 50)
	s.Reserve("uid-b", 200)
	s.Reserve("uid-b-filter", 75)

	got := s.ReleaseDerived("uid-a")
	if got != 3 {
		t.Errorf("ReleaseDerived(uid-a) returned %d; want 3 (filter + 2 seats)", got)
	}

	if got := s.ReservedFor("uid-a"); got != 500 {
		t.Errorf("uid-a bare key = %d after ReleaseDerived; want 500 (untouched — Release owns the bare key)", got)
	}
	for _, key := range []string{"uid-a-filter", "uid-a-filter-seat0", "uid-a-filter-seat1"} {
		if got := s.ReservedFor(key); got != 0 {
			t.Errorf("%s = %d after ReleaseDerived(uid-a); want 0 (released)", key, got)
		}
	}
	// Non-target sibling untouched.
	if got := s.ReservedFor("uid-b"); got != 200 {
		t.Errorf("uid-b = %d after ReleaseDerived(uid-a); want 200 (untouched — different UID's own namespace)", got)
	}
	if got := s.ReservedFor("uid-b-filter"); got != 75 {
		t.Errorf("uid-b-filter = %d after ReleaseDerived(uid-a); want 75 (untouched — different UID's own namespace)", got)
	}
}

// TestReservationStore_ReleaseDerived_NoDerivedKeysIsNoOp proves the sweep is
// idempotent — safe to repeat on a resumed cull pass that already swept.
func TestReservationStore_ReleaseDerived_NoDerivedKeysIsNoOp(t *testing.T) {
	s := NewReservationStore()
	s.Reserve("uid-a", 500)

	got := s.ReleaseDerived("uid-a")
	if got != 0 {
		t.Errorf("ReleaseDerived(uid-a) with no derived keys returned %d; want 0", got)
	}
	if got := s.ReservedFor("uid-a"); got != 500 {
		t.Errorf("uid-a = %d after no-op ReleaseDerived; want 500 (untouched)", got)
	}

	// Repeating the sweep must still be a no-op.
	got = s.ReleaseDerived("uid-a")
	if got != 0 {
		t.Errorf("second ReleaseDerived(uid-a) returned %d; want 0 (idempotent)", got)
	}
}

func TestReservationStore_ReleaseDerived_NilReceiver(t *testing.T) {
	var s *ReservationStore
	got := s.ReleaseDerived("uid-a") // must not panic
	if got != 0 {
		t.Errorf("nil receiver ReleaseDerived: want 0, got %d", got)
	}
}

// ---------- TotalReservedForIncludingDerived (F2: cull-path committed measurement) ----------

// TestReservationStore_TotalReservedForIncludingDerived proves the
// derived-inclusive sum adds uid-a's bare key plus every "uid-a-" prefixed
// key exactly once, and does not pull in an unrelated sibling's keys.
func TestReservationStore_TotalReservedForIncludingDerived(t *testing.T) {
	s := NewReservationStore()
	s.Reserve("uid-a", 300)
	s.Reserve("uid-a-filter", 100)
	s.Reserve("uid-b", 200)
	s.Reserve("uid-b-filter", 50)

	got := s.TotalReservedForIncludingDerived([]string{"uid-a"})
	want := int64(400) // 300 (bare) + 100 (derived) — uid-b's keys excluded
	if got != want {
		t.Errorf("TotalReservedForIncludingDerived([uid-a]) = %d, want %d", got, want)
	}
}

func TestReservationStore_TotalReservedForIncludingDerived_DeduplicatesUIDs(t *testing.T) {
	s := NewReservationStore()
	s.Reserve("uid-a", 300)
	s.Reserve("uid-a-filter", 100)

	got := s.TotalReservedForIncludingDerived([]string{"uid-a", "uid-a", "uid-a"})
	want := int64(400)
	if got != want {
		t.Errorf("TotalReservedForIncludingDerived(duplicated uid-a) = %d, want %d (never double-count)", got, want)
	}
}

func TestReservationStore_TotalReservedForIncludingDerived_NilReceiverAndEmpty(t *testing.T) {
	var s *ReservationStore
	if got := s.TotalReservedForIncludingDerived([]string{"uid-a"}); got != 0 {
		t.Errorf("nil receiver TotalReservedForIncludingDerived: want 0, got %d", got)
	}

	active := NewReservationStore()
	active.Reserve("uid-a", 100)
	if got := active.TotalReservedForIncludingDerived(nil); got != 0 {
		t.Errorf("TotalReservedForIncludingDerived(nil): want 0, got %d", got)
	}
	if got := active.TotalReservedForIncludingDerived([]string{}); got != 0 {
		t.Errorf("TotalReservedForIncludingDerived(empty): want 0, got %d", got)
	}
}

// ---------- TotalReserved: no-cap-bypass property (T-64-12) ----------

// TestReservationStore_TotalReserved_IncludesDerivedKeys locks in the
// property that keeps a stranded derived reservation counting against the
// project-wide cap even before ReleaseDerived sweeps it: TotalReserved sums
// the WHOLE map, derived keys included, so the pre-fix bug (which never
// released a derived key) erred conservative — it shrank headroom, it never
// created a cap bypass. A future refactor must not silently narrow
// TotalReserved to bare keys only, which would reopen a cap bypass.
func TestReservationStore_TotalReserved_IncludesDerivedKeys(t *testing.T) {
	s := NewReservationStore()
	s.Reserve("uid-a", 300)
	s.Reserve("uid-a-filter", 100)
	s.Reserve("uid-a-filter-seat0", 50)

	got := s.TotalReserved()
	want := int64(450)
	if got != want {
		t.Errorf("TotalReserved() = %d, want %d (no-cap-bypass property: derived keys must count against the project-wide cap, T-64-12)", got, want)
	}
}

// ---------- Nil-receiver safety ----------

func TestReservationStore_NilReceiver(t *testing.T) {
	var s *ReservationStore

	// None of these should panic.
	s.Reserve("uid", 100)
	s.Settle("uid")
	s.Release("uid")

	if got := s.ReservedFor("uid"); got != 0 {
		t.Errorf("nil ReservedFor: want 0, got %d", got)
	}

	got := s.TotalReserved()
	if got != 0 {
		t.Errorf("nil TotalReserved: want 0, got %d", got)
	}

	// HasHeadroom on nil store must return true (permissive).
	p := makeProjectWithBudget(1, 999)
	if !s.HasHeadroom(p, 100) {
		t.Error("nil store HasHeadroom: want true (permissive)")
	}
}

// ---------- RederiveReservations fake-client tests ----------

// makeJobWithCostLabel creates a batchv1.Job with the reservedCostLabel and
// taskUIDLabel labels.
func makeJobWithCostLabel(name, taskUID string, estimatedCents int64, active int32) *batchv1.Job {
	j := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			Labels: map[string]string{
				reservedCostLabel: strconv.FormatInt(estimatedCents, 10),
				taskUIDLabel:      taskUID,
			},
		},
		Status: batchv1.JobStatus{Active: active},
	}
	return j
}

func TestRederiveReservations_PopulatesFromLabel(t *testing.T) {
	job := makeJobWithCostLabel("job-a", "task-uid-1", 250, 1)
	c := newReservationFakeClient(t, job)

	store := NewReservationStore()
	if err := RederiveReservations(context.Background(), c, store); err != nil {
		t.Fatalf("RederiveReservations: %v", err)
	}

	got := store.TotalReserved()
	if got != 250 {
		t.Errorf("TotalReserved after rederive: want 250, got %d", got)
	}
}

func TestRederiveReservations_SkipsAcknowledged(t *testing.T) {
	job := makeJobWithCostLabel("job-done", "task-uid-2", 500, 0) // Active=0
	c := newReservationFakeClient(t, job)

	store := NewReservationStore()
	if err := RederiveReservations(context.Background(), c, store); err != nil {
		t.Fatalf("RederiveReservations: %v", err)
	}

	got := store.TotalReserved()
	if got != 0 {
		t.Errorf("acknowledged Job must not be rederived; TotalReserved: want 0, got %d", got)
	}
}

func TestRederiveReservations_SkipsMissingLabel(t *testing.T) {
	// Pre-Phase-14 Job: no estimated-cost label (Pitfall 5).
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "legacy-job",
			Namespace: "default",
			Labels: map[string]string{
				// Only the provider-secret-uid label — no estimated-cost label.
				"tideproject.k8s/provider-secret-uid": "some-uid",
			},
		},
		Status: batchv1.JobStatus{Active: 1},
	}
	c := newReservationFakeClient(t, job)

	store := NewReservationStore()
	// RederiveReservations uses client.HasLabels{reservedCostLabel} filter,
	// so the legacy job should not appear in the list at all.
	if err := RederiveReservations(context.Background(), c, store); err != nil {
		t.Fatalf("RederiveReservations: %v", err)
	}

	got := store.TotalReserved()
	if got != 0 {
		t.Errorf("Job missing estimated-cost label must not be rederived; TotalReserved: want 0, got %d", got)
	}
}

func TestRederiveReservations_SkipsSystemEvaluatorJobs(t *testing.T) {
	// T-55-21 pool isolation: a System-loop evaluator Job must NEVER be
	// absorbed into the PRODUCTION store on restart — no production settle
	// path ever fires for an experiment UID, so the entry would permanently
	// shrink production headroom by eval-pool spend (pool commingle). The
	// skip must hold even when the Job carries a well-formed estimated-cost
	// label; a production verifier Job in the same list must still absorb.
	evalJob := makeJobWithCostLabel("job-system-eval", "exp-uid-1", 100, 1)
	evalJob.Labels[levelLabel] = systemLevel
	prodJob := makeJobWithCostLabel("job-prod-verifier", "task-uid-3", 250, 1)
	prodJob.Labels[levelLabel] = "task"
	c := newReservationFakeClient(t, evalJob, prodJob)

	store := NewReservationStore()
	if err := RederiveReservations(context.Background(), c, store); err != nil {
		t.Fatalf("RederiveReservations: %v", err)
	}

	if got := store.TotalReserved(); got != 250 {
		t.Errorf("system-evaluator Job absorbed into the production store (want only the production Job's 250); TotalReserved = %d", got)
	}
}
