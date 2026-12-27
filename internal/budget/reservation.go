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
	"fmt"
	"maps"
	"math"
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
// ("stage"/"task" for production dispatches, "system" for System-loop
// evaluator Jobs, Phase 55). RederiveReservations reads it to
// keep the production and eval-budget reservation pools apart on restart.
const levelLabel = "tideproject.k8s/level"

// systemLevel is the levelLabel value stamped on System-loop evaluator Jobs.
// Their spend belongs to the SEPARATE eval-budget pool (T-55-21 — the two
// pools must never commingle), which deliberately restarts at zero rather
// than rederiving; see cmd/manager/main.go's evalReservations wiring.
const systemLevel = "system"

// ReservedCostJobSelector is the legacy estimate-label selector. Financial
// projections must list all production dispatch Jobs so missing estimates fail
// closed; this selector alone is insufficient for recovery or admission.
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
// <taskUID> + "-" + <suffix>, using FilterReservationKey and TournamentReservationKey in this package. A K8s
// UUID is never a prefix of another UUID, so "keys beginning with
// <taskUID>-" is EXACTLY that task's own derived reservations — no other
// task's keys can match. ReleaseDerived and TotalReservedForIncludingDerived
// below are prefix SWEEPS over a task's own key namespace, not a second copy
// of the key-derivation formula.
type ReservationStore struct {
	// Defaults are the chart-tier budget caps that bind a Project which left
	// its own cap at 0. Set once at Manager wiring time alongside the store
	// itself and never mutated thereafter; the zero value preserves the
	// per-Project-only behavior.
	Defaults Defaults

	mu              sync.RWMutex
	m               map[string]int64
	projects        map[string]string
	nonExecutor     map[string]bool
	version         uint64
	recoveryPending atomic.Bool
}

// CapDefaults is the nil-safe accessor for the chart-tier caps, so callers
// without a configured store (fixtures, pre-Phase-14 paths) resolve to
// "no chart default" rather than panicking.
func (s *ReservationStore) CapDefaults() Defaults {
	if s == nil {
		return Defaults{}
	}
	return s.Defaults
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
	s.reserveScoped("", taskUID, estimatedCents)
}

// ReserveForProject retains the dispatch's original Project scope in memory.
func (s *ReservationStore) ReserveForProject(project *tidev1alpha3.Project, key string, cents int64) {
	s.reserveScoped(reservationProjectScope(project), key, cents)
}

func reservationProjectScope(project *tidev1alpha3.Project) string {
	if project == nil || project.UID == "" {
		return ""
	}
	return project.Namespace + "/" + string(project.UID)
}

func (s *ReservationStore) reserveScoped(scope, taskUID string, estimatedCents int64) {
	s.reserveScopedLane(scope, taskUID, estimatedCents, false)
}

func (s *ReservationStore) reserveScopedLane(scope, taskUID string, estimatedCents int64, nonExecutor bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setScopedLaneLocked(scope, taskUID, estimatedCents, nonExecutor)
}

// setScopedLaneLocked requires the store write lock.
func (s *ReservationStore) setScopedLaneLocked(scope, taskUID string, estimatedCents int64, nonExecutor bool) {
	s.version++
	if s.m == nil {
		s.m = make(map[string]int64)
	}
	s.m[taskUID] = estimatedCents
	if s.nonExecutor == nil {
		s.nonExecutor = make(map[string]bool)
	}
	s.nonExecutor[taskUID] = nonExecutor
	if s.projects == nil {
		s.projects = make(map[string]string)
	}
	s.projects[taskUID] = scope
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
	s.version++
	delete(s.m, taskUID)
	delete(s.projects, taskUID)
	delete(s.nonExecutor, taskUID)
}

// Version changes whenever any reservation changes, so a caller can tell that
// a headroom answer it derived from the store is still current.
func (s *ReservationStore) Version() uint64 {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.version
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
	s.reserveGroupScoped("", estimates)
}

// ReserveGroupForProject publishes scope and all group members atomically.
func (s *ReservationStore) ReserveGroupForProject(project *tidev1alpha3.Project, estimates map[string]int64) {
	s.reserveGroupScoped(reservationProjectScope(project), estimates)
}

func (s *ReservationStore) reserveGroupScoped(scope string, estimates map[string]int64) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.version++
	if s.m == nil {
		s.m = make(map[string]int64)
	}
	maps.Copy(s.m, estimates)
	if s.projects == nil {
		s.projects = make(map[string]string)
	}
	for key := range estimates {
		s.projects[key] = scope
		// Group re-reservation must not erase a known verifier lane.
	}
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
		total = addReservationCents(total, cents)
	}
	return total
}

// TotalReservedForProject excludes reservations owned by other Projects.
// Unscoped compatibility entries remain conservative until released.
func (s *ReservationStore) TotalReservedForProject(project *tidev1alpha3.Project) int64 {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	scope := reservationProjectScope(project)
	var total int64
	for key, cents := range s.m {
		if s.projects[key] == "" || s.projects[key] == scope {
			total = addReservationCents(total, cents)
		}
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
		total = addReservationCents(total, s.m[uid])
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
	s.version++
	prefix := taskUID + "-"
	count := 0
	for key := range s.m {
		if strings.HasPrefix(key, prefix) {
			delete(s.m, key)
			delete(s.projects, key)
			delete(s.nonExecutor, key)
			count++
		}
	}
	return count
}

// TotalReservedForIncludingDerived sums each source UID's bare and derived
// reservations. Subtree enforcement and cull refund measurements share this
// snapshot; FilterReservationKey and TournamentReservationKey define the keys.
// Duplicate UIDs are ignored. Nil receivers and empty sets return zero.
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
		total = addReservationCents(total, s.m[uid])
		for key, cents := range s.m {
			if strings.HasPrefix(key, uid+"-") {
				total = addReservationCents(total, cents)
			}
		}
	}
	return total
}

// tightestCap returns the smaller of the Project's configured caps. bounded is
// false when it has none.
func (s *ReservationStore) tightestCap(project *tidev1alpha3.Project) (cents int64, bounded bool) {
	absolute, rolling := EffectiveCaps(project, s.Defaults)
	switch {
	case absolute > 0 && rolling > 0:
		return min(absolute, rolling), true
	case absolute > 0:
		return absolute, true
	}
	return rolling, rolling > 0
}

// SpendLimit returns what one attempt may spend that was just found to fit: the
// whole headroom, so that a good estimate never ends a run early. Attempts that
// run at the same time each get the headroom that the estimates of the others
// leave. Nil means no limit.
func (s *ReservationStore) SpendLimit(project *tidev1alpha3.Project) *int64 {
	if s == nil || project == nil {
		return nil
	}
	capCents, bounded := s.tightestCap(project)
	if !bounded {
		return nil
	}
	left := capCents - project.Status.Budget.CostSpentCents - s.TotalReservedForProject(project)
	return new(max(left, 1))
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
	capCents, bounded := s.tightestCap(project)
	if !bounded {
		return true
	}
	spent := project.Status.Budget.CostSpentCents
	reserved := s.TotalReservedForProject(project)
	if spent < 0 || estimatedCents < 0 || spent >= capCents || reserved >= capCents-spent {
		return false
	}
	return estimatedCents < capCents-spent-reserved
}

// RederiveReservations stages and atomically replaces the startup reservation
// snapshot. The manager passes its uncached API reader and a recovering store;
// controllers/admission stay gated until publication. Read failures leave the
// old snapshot untouched and admission closed. Call only during startup.
//
// OutstandingObligations supplies the same identities, estimates and durable
// acknowledgements consumed by endpoint admission and Job-based subtree reads.
func RederiveReservations(ctx context.Context, c client.Reader, store *ReservationStore) error {
	if store == nil {
		return errors.New("reservation recovery requires a store")
	}
	store.recoveryPending.Store(true)
	if c == nil {
		return errors.New("reservation recovery requires a reader")
	}
	restored := make(map[string]int64)
	projects := make(map[string]string)
	var jobs batchv1.JobList
	// Do not prefilter on estimate presence: a missing estimate must block recovery.
	if err := c.List(ctx, &jobs); err != nil {
		return err
	}
	obligations, err := OutstandingObligations(ctx, c, jobs.Items)
	if err != nil {
		return err
	}
	stageObligations, err := stageReservations(ctx, c)
	if err != nil {
		return err
	}
	obligations = append(obligations, stageObligations...)
	taskObligations, err := stageTaskReservations(ctx, c, nil)
	if err != nil {
		return err
	}
	obligations = append(obligations, taskObligations...)
	nonExecutor := make(map[string]bool, len(obligations))
	identities := make(map[string]Obligation, len(obligations))
	for _, obligation := range obligations {
		if prior, exists := identities[obligation.Key]; exists {
			if prior != obligation {
				return fmt.Errorf("conflicting reservation recovery key %q", obligation.Key)
			}
			continue
		}
		identities[obligation.Key] = obligation
		nonExecutor[obligation.Key] = !obligation.LeafExecutor
		restored[obligation.Key] = obligation.Cents
		projects[obligation.Key] = obligation.Namespace + "/" + obligation.ProjectUID
	}
	store.mu.Lock()
	store.m = restored
	store.projects = projects
	store.nonExecutor = nonExecutor
	store.mu.Unlock()
	store.recoveryPending.Store(false)
	return nil
}

// Invalid or overflowing live estimates must never open budget headroom.
func addReservationCents(total, cents int64) int64 {
	if cents < 0 || cents > math.MaxInt64-total {
		return math.MaxInt64
	}
	return total + cents
}
