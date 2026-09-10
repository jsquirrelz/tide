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

// Package budget — see doc.go for package overview.
package budget

import (
	"context"
	"errors"
	"maps"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/selection"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// reservedCostLabel is the K8s label key stamped on every dispatch Job at
// Job-create time (Phase 14). RederiveReservations uses this label to restore
// the in-process store after a manager restart.
const reservedCostLabel = "tideproject.k8s/estimated-cost"

// taskUIDLabel is the K8s label key identifying the Task whose cost is reserved.
// Stamped alongside reservedCostLabel at Job-create time.
const taskUIDLabel = "tideproject.k8s/task-uid"

// levelLabel is the K8s label key naming a dispatch Job's level
// ("milestone"/"phase"/"plan"/"task" for production dispatches, "system" for
// System-loop evaluator Jobs, Phase 55). RederiveReservations reads it to
// keep the production and eval-budget reservation pools apart on restart.
const levelLabel = "tideproject.k8s/level"

// systemLevel is the levelLabel value stamped on System-loop evaluator Jobs.
// Their spend belongs to the SEPARATE eval-budget pool (T-55-21 — the two
// pools must never commingle), which deliberately restarts at zero rather
// than rederiving; see cmd/manager/main.go's evalReservations wiring.
const systemLevel = "system"

// ReservedCostJobSelector returns a labels.Selector matching any Job
// carrying reservedCostLabel, regardless of value — the out-of-process
// reader's equivalent of the client.HasLabels{reservedCostLabel} filter
// SubtreeSpendIndex/SubtreeReservedFromJobs use at read time. Exported so a
// consumer can scope a watch or List to the same Job set those read-time
// filters already select, without the reservedCostLabel constant itself
// leaking outside this package. (The dashboard's Phase 62-17 informer
// ByObject scope was the original consumer; 62 WR-01 replaced that informer
// with a direct APIReader List, so today the seam is pinned by
// TestReservedCostJobSelectorMatchesLabelFilter and stays available for the
// next out-of-process reader.) Uses Exists rather than a value match:
// eligibleReservedJob still validates the label's value at read time, so a
// selector any looser than "the label is present" would just mean caching a
// Job this package's own read path is going to reject anyway.
func ReservedCostJobSelector() labels.Selector {
	req, err := labels.NewRequirement(reservedCostLabel, selection.Exists, nil)
	if err != nil {
		// reservedCostLabel is a compile-time constant using a valid K8s
		// label-key format; selection.Exists takes no values. This branch
		// is unreachable in practice — panicking here would fail fast at
		// manager startup rather than silently caching every Job in the
		// cluster if it ever were.
		panic("budget: ReservedCostJobSelector: invalid requirement: " + err.Error())
	}
	return labels.NewSelector().Add(*req)
}

// ReservationStore is a locked in-process pre-charge store.
// Keys are task UIDs (string); values are estimated cost in cents (int64).
//
// PERSIST-02 contract: reservations are NEVER persisted in CRD status. They
// exist only in the manager process memory and are rederivable from in-flight
// Job labels (tideproject.k8s/estimated-cost + tideproject.k8s/task-uid) on
// manager restart — the same doctrine as the indegree map and the rate-limiter
// bucket Store.
//
// Race-check note (T-14-06): there is an accepted bounded overshoot between a
// TotalReserved read and a subsequent Reserve call in concurrent reconcile
// loops. This is by design — the overshoot is bounded to one session's estimate
// per concurrent reconcile and is considered acceptable for v1 (RESEARCH §Security
// Domain). Individual mutations, group reservations and read snapshots are goroutine-safe.
//
// Derived-key contract (F2): a task's tidepool filter/tournament dispatches
// hold DERIVED reservation keys alongside its bare task-UID key — always
// <taskUID> + "-" + <suffix>, where the suffix is owned by
// internal/controller (filterVerifierReservationKey and its "-seat<i>"
// extension in tidepool_rails.go; this package never re-derives it). A K8s
// UUID is never a prefix of another UUID, so "keys beginning with
// <taskUID>-" is EXACTLY that task's own derived reservations — no other
// task's keys can match. ReleaseDerived and TotalReservedForIncludingDerived
// below are prefix SWEEPS over a task's own key namespace, not a second copy
// of the key-derivation formula.
type ReservationStore struct {
	mu              sync.RWMutex
	m               map[string]int64
	recoveryPending atomic.Bool
}

// NewReservationStore constructs an empty ReservationStore.
func NewReservationStore() *ReservationStore {
	return &ReservationStore{m: make(map[string]int64)}
}

// NewRecoveringReservationStore closes production admission until startup
// reconstruction succeeds. Standalone/evaluation stores remain ready by default.
func NewRecoveringReservationStore() *ReservationStore {
	s := NewReservationStore()
	s.recoveryPending.Store(true)
	return s
}

// RecoveryReady is nil-safe for callers without a configured reservation store.
func (s *ReservationStore) RecoveryReady() bool {
	return s == nil || !s.recoveryPending.Load()
}

// Reserve records an estimated cost reservation for taskUID. Overwrites any
// existing reservation for the same UID. Nil-receiver safe (no-op).
func (s *ReservationStore) Reserve(taskUID string, estimatedCents int64) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = make(map[string]int64)
	}
	s.m[taskUID] = estimatedCents
}

// Settle removes the reservation for taskUID on task completion. The actual
// cost has already been rolled up by RollUpUsage — the reservation is no
// longer needed. Nil-receiver safe (no-op).
func (s *ReservationStore) Settle(taskUID string) {
	s.Release(taskUID)
}

// Release removes a reservation after cancellation or explicit release of
// unused headroom. A failed Job does not itself prove zero cost; completion
// handlers must settle known or unknown usage first. Nil-receiver safe.

func (s *ReservationStore) Release(taskUID string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, taskUID)
}

// ReserveGroup atomically reserves every member of a tidepool group. Readers
// see the snapshot before or after the group update, never a per-entry prefix.
// Nil-receiver safe.
//
// Settle/refund contract: group members settle INDIVIDUALLY via the existing
// Settle as each completes — there is no new ledger. A deterministic reduce
// with a zero-cost estimate (e.g. quorum) still gets a Reserve(uid, 0) entry
// so the group's rederivation shape stays uniform across every member;
// residual headroom (an overestimated reservation, or the reduce's unspent
// slot) releases at group close via the existing Release. Calling
// ReserveGroup twice with the same estimates map is idempotent — Reserve is
// a Store overwrite, not an accumulate.
func (s *ReservationStore) ReserveGroup(estimates map[string]int64) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = make(map[string]int64)
	}
	maps.Copy(s.m, estimates)
}

// ReservedFor returns the reservation currently recorded for taskUID, or 0
// when none exists. Nil-receiver safe (returns 0). Lets a re-entrant
// dispatch pipeline self-exclude its own still-held reservation from a
// TotalReserved headroom check (Phase 55: the Pending pipeline re-running
// after a crash between Job create and the Running status patch must not
// double-count itself into a sticky halt).
func (s *ReservationStore) ReservedFor(taskUID string) int64 {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.m[taskUID]
}

// TotalReserved sums all in-flight estimated costs across the store.
// Returns 0 for a nil receiver.
func (s *ReservationStore) TotalReserved() int64 {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var total int64
	for _, cents := range s.m {
		total += cents
	}
	return total
}

// TotalReservedFor sums the reservations held for taskUIDs — the
// subtree-scoped variant of TotalReserved (D-62-02c). It is a READ against
// the SAME locked store every dispatch path already uses (D-10, one
// ledger, no second accounting mechanism); it is the subtree-scoped input to
// the budget-envelope headroom comparison in 62-10.
//
// Duplicate UIDs in taskUIDs are collapsed before summing — a caller
// assembling a subtree set from two overlapping walks must not double-charge
// a UID it saw twice. This is the exact class of the live Phase-56 D-13
// group-reservation double-count (tidepool_rails.go's incremental-charge
// fix). Returns 0 for a nil receiver, a nil/empty taskUIDs, or any UID with
// no reservation.
func (s *ReservationStore) TotalReservedFor(taskUIDs []string) int64 {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	seen := make(map[string]struct{}, len(taskUIDs))
	var total int64
	for _, uid := range taskUIDs {
		if _, dup := seen[uid]; dup {
			continue
		}
		seen[uid] = struct{}{}
		total += s.m[uid]
	}
	return total
}

// ReleaseDerived deletes every DERIVED reservation key held under taskUID's
// own key namespace (<taskUID>-<suffix> — see the ReservationStore type
// comment for the exact-prefix contract) without touching the bare taskUID
// key itself: the caller's existing Release(taskUID) owns that, and keeping
// the two separate preserves the existing call site's readability. This is
// the cull-path counterpart (F2) to the general Release/Settle pair — a
// culled tidepool sibling's filter/tournament-seat reservations would
// otherwise strand in the store until manager restart, permanently
// shrinking headroom.
//
// A no-op (returns 0) when taskUID holds no derived keys — safe to repeat on
// a resumed cull pass. Returns the count of keys released so a caller can
// log or assert. Nil-receiver safe (returns 0), matching every other
// method.
func (s *ReservationStore) ReleaseDerived(taskUID string) int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	prefix := taskUID + "-"
	count := 0
	for key := range s.m {
		if strings.HasPrefix(key, prefix) {
			delete(s.m, key)
			count++
		}
	}
	return count
}

// TotalReservedForIncludingDerived is the derived-key-aware sibling of
// TotalReservedFor: it sums each taskUID's bare key PLUS every derived key
// in that UID's own namespace (<uid>-<suffix> — see the ReservationStore
// type comment for the exact-prefix contract). This is a prefix SWEEP over
// each UID's own key namespace, not a second copy of the key-derivation
// formula; the derivation stays sole-sourced in
// internal/controller/tidepool_rails.go.
//
// Used ONLY by the cull-path committed measurement (F2,
// SubtreeCommittedCentsIncludingDerived) — the cull refund must measure
// exactly what ReleaseDerived is about to release, or the refund would be
// computed against an undercount and over-refund the ancestor envelope.
// General-purpose subtree accounting keeps using the exact-match
// TotalReservedFor on purpose (RESEARCH Open Question 2 — generalizing
// derived-key awareness to every OVR-03 budget envelope is a separate
// decision, deferred).
//
// Duplicate UIDs in taskUIDs are collapsed before summing, matching
// TotalReservedFor's own dedup discipline. Returns 0 for a nil receiver or a
// nil/empty taskUIDs.
func (s *ReservationStore) TotalReservedForIncludingDerived(taskUIDs []string) int64 {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	seen := make(map[string]struct{}, len(taskUIDs))
	var total int64
	for _, uid := range taskUIDs {
		if _, dup := seen[uid]; dup {
			continue
		}
		seen[uid] = struct{}{}
		total += s.m[uid]
		for key, cents := range s.m {
			if strings.HasPrefix(key, uid+"-") {
				total += cents
			}
		}
	}
	return total
}

// HasHeadroom returns true when dispatching a task with estimatedCents of cost
// would not push (spent + reserved + estimate) past the configured cap.
//
// Blocking condition (D-05): dispatch blocks when spent + reserved + estimate >= cap.
// Equivalently, headroom exists only when committed+estimatedCents < cap (strict less-than).
//
// The effective cap is the tightest configured cap: IsCapExceeded enforces
// BOTH AbsoluteCapCents and RollingWindowCapCents, so the reservation gate
// must bound in-flight estimates against both as well — otherwise a wide wave
// commits unbounded estimates against the rolling window and the rolling cap
// only trips after roll-up (run-1 wave-wide overshoot class). CostSpentCents
// is window-relative once a rolling cap is configured (MaybeResetWindow zeros
// it), the same value IsCapExceeded compares against both caps.
//
// Returns true (permissive) when:
//   - project is nil
//   - no cap is configured (both AbsoluteCapCents and RollingWindowCapCents <= 0;
//     zero or negative = unlimited)
//   - s is nil (store not configured — pre-Phase-14 code paths)
func (s *ReservationStore) HasHeadroom(project *tidev1alpha3.Project, estimatedCents int64) bool {
	if !s.RecoveryReady() {
		return false
	}
	if s == nil {
		return true
	}
	if project == nil {
		return true
	}
	absCap := project.Spec.Budget.AbsoluteCapCents
	rollCap := project.Spec.Budget.RollingWindowCapCents
	var capCents int64
	switch {
	case absCap > 0 && rollCap > 0:
		capCents = min(absCap, rollCap)
	case absCap > 0:
		capCents = absCap
	case rollCap > 0:
		capCents = rollCap
	default:
		return true
	}
	committed := project.Status.Budget.CostSpentCents + s.TotalReserved()
	return committed+estimatedCents < capCents
}

// RederiveReservations stages and atomically replaces the startup reservation
// snapshot. The manager passes its uncached API reader and a recovering store;
// controllers/admission stay gated until publication. Read failures leave the
// old snapshot untouched and admission closed. Call only during startup.
//
// The legacy active-Job eligibility and source-UID key rules remain under F-67:
// queued/completed-unsettled Jobs, derived keys and missing estimates still need
// a shared obligation classifier. System evaluator spend remains separate.
func RederiveReservations(ctx context.Context, c client.Reader, store *ReservationStore) error {
	if store == nil {
		return errors.New("reservation recovery requires a store")
	}
	store.recoveryPending.Store(true)
	if c == nil {
		return errors.New("reservation recovery requires a reader")
	}
	restored := make(map[string]int64)
	var jobs batchv1.JobList
	// client.HasLabels filters to Jobs that have the label key present (any value).
	if err := c.List(ctx, &jobs, client.HasLabels{reservedCostLabel}); err != nil {
		return err
	}
	for _, job := range jobs.Items {
		// Legacy eligibility only. F-67 must include queued and completed
		// but unsettled obligations without restoring acknowledged charges.
		if job.Status.Active <= 0 {
			continue
		}
		// Skip System-loop evaluator Jobs — eval-pool spend, never
		// production (T-55-21; see the doc comment above).
		if job.Labels[levelLabel] == systemLevel {
			continue
		}
		rawCents := job.Labels[reservedCostLabel]
		cents, err := strconv.ParseInt(rawCents, 10, 64)
		if err != nil || cents <= 0 {
			// Legacy behavior; absent/malformed estimates still need an
			// explicit unknown-obligation policy under F-67.
			continue
		}
		taskUID := job.Labels[taskUIDLabel]
		if taskUID == "" {
			continue
		}
		restored[taskUID] = max(restored[taskUID], cents)
	}
	store.mu.Lock()
	store.m = restored
	store.mu.Unlock()
	store.recoveryPending.Store(false)
	return nil
}
