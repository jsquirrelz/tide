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

// subtree.go — per-node subtree spend derivation (Phase 62 OVR-01/OVR-03,
// D-62-07a/c/e). MilestoneStatus/PhaseStatus/PlanStatus's own doc comments
// say "PERSIST-02 enforced: NO aggregate fields" and make verify-no-aggregates
// is a CI gate — a running per-node tally would be exactly the forbidden
// aggregate. So every function here is DERIVED at read time from Task leaf
// actuals (LoopStatus.CostCents, wired at Task 1's once-only terminal commit
// point) and the live ReservationStore, never cached — the same doctrine as
// wave re-derivation: cheap, correct after any restart, impossible to stale.
package budget

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	batchv1 "k8s.io/api/batch/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// DescendantTaskUIDs performs the OWNERSHIP walk (D-62-07c) — Task.Spec.PlanRef
// -> Plan.Spec.PhaseRef -> Phase.Spec.MilestoneRef, expanded DOWN from the
// named kind/name to every descendant Task UID, deduplicated. kind is one of
// "Milestone" | "Phase" | "Plan" | "Task", matching the capitalized Kind
// strings the cull cascade's cullSeed already uses.
//
// This is the OPPOSITE direction from the cull cascade's forward-reachable
// dependency walk (who depends on this) — the two must never be conflated
// (D-62-07c): refunding or capping against the dependency closure would
// attribute money the node never held.
//
// An orphan Plan whose Spec.PhaseRef names no existing Phase is excluded
// from every Phase's and Milestone's subtree (it belongs to nothing) rather
// than silently attributed to all of them — querying that orphan Plan
// directly (kind="Plan", name=<the orphan>) still returns its own Tasks.
//
// Returns an empty (non-nil) slice and no error when name matches no
// members (e.g. a Milestone with no Phases) or no such kind/name pair
// exists. A List failure is returned, never swallowed into a partial
// result — a caller comparing spend against a cap must never authorize
// against an undercount.
func DescendantTaskUIDs(ctx context.Context, c client.Client, ns, kind, name string) ([]string, error) {
	var phases tidev1alpha3.PhaseList
	if err := c.List(ctx, &phases, client.InNamespace(ns)); err != nil {
		return nil, fmt.Errorf("budget: DescendantTaskUIDs: list phases: %w", err)
	}
	var plans tidev1alpha3.PlanList
	if err := c.List(ctx, &plans, client.InNamespace(ns)); err != nil {
		return nil, fmt.Errorf("budget: DescendantTaskUIDs: list plans: %w", err)
	}
	var tasks tidev1alpha3.TaskList
	if err := c.List(ctx, &tasks, client.InNamespace(ns)); err != nil {
		return nil, fmt.Errorf("budget: DescendantTaskUIDs: list tasks: %w", err)
	}

	phaseExists := make(map[string]struct{}, len(phases.Items))
	for i := range phases.Items {
		phaseExists[phases.Items[i].Name] = struct{}{}
	}

	planExists := make(map[string]struct{}, len(plans.Items))
	// plansByPhase only includes a Plan whose PhaseRef names an EXISTING
	// Phase — an orphan Plan is excluded from every ancestor's subtree.
	plansByPhase := make(map[string][]string, len(plans.Items))
	for i := range plans.Items {
		p := &plans.Items[i]
		planExists[p.Name] = struct{}{}
		if _, ok := phaseExists[p.Spec.PhaseRef]; ok {
			plansByPhase[p.Spec.PhaseRef] = append(plansByPhase[p.Spec.PhaseRef], p.Name)
		}
	}

	phasesByMilestone := make(map[string][]string, len(phases.Items))
	for i := range phases.Items {
		ph := &phases.Items[i]
		phasesByMilestone[ph.Spec.MilestoneRef] = append(phasesByMilestone[ph.Spec.MilestoneRef], ph.Name)
	}

	tasksByPlan := make(map[string][]string, len(tasks.Items))
	for i := range tasks.Items {
		t := &tasks.Items[i]
		tasksByPlan[t.Spec.PlanRef] = append(tasksByPlan[t.Spec.PlanRef], string(t.UID))
	}

	seen := make(map[string]struct{})
	out := make([]string, 0, len(tasks.Items))
	addTask := func(uid string) {
		if _, dup := seen[uid]; dup {
			return
		}
		seen[uid] = struct{}{}
		out = append(out, uid)
	}
	addPlan := func(planName string) {
		for _, uid := range tasksByPlan[planName] {
			addTask(uid)
		}
	}
	addPhase := func(phaseName string) {
		for _, planName := range plansByPhase[phaseName] {
			addPlan(planName)
		}
	}

	// Kind matching is case-insensitive: controller callers pass the cull
	// cascade's capitalized cullSeed.Kind ("Milestone"), CLI callers pass
	// the D-09 grammar's lowercase kind ("milestone") straight from
	// ParseKindName. One tolerant seam beats normalizing at every caller.
	switch strings.ToLower(kind) {
	case "task":
		for i := range tasks.Items {
			if tasks.Items[i].Name == name {
				addTask(string(tasks.Items[i].UID))
				break
			}
		}
	case "plan":
		if _, ok := planExists[name]; ok {
			addPlan(name)
		}
	case "phase":
		if _, ok := phaseExists[name]; ok {
			addPhase(name)
		}
	case "milestone":
		for _, phaseName := range phasesByMilestone[name] {
			addPhase(phaseName)
		}
	}

	return out, nil
}

// settledCentsForUIDs sums Status.LoopStatus.CostCents across exactly the
// supplied Task UIDs. Shared by SubtreeSettledCents and SubtreeCommittedCents
// so a single caller-supplied DescendantTaskUIDs result is priced with only
// one extra Task List, not two independent subtree walks.
func settledCentsForUIDs(ctx context.Context, c client.Client, ns string, uids []string) (int64, error) {
	if len(uids) == 0 {
		return 0, nil
	}
	want := make(map[string]struct{}, len(uids))
	for _, u := range uids {
		want[u] = struct{}{}
	}
	var tasks tidev1alpha3.TaskList
	if err := c.List(ctx, &tasks, client.InNamespace(ns)); err != nil {
		return 0, fmt.Errorf("budget: settledCentsForUIDs: list tasks: %w", err)
	}
	var settled int64
	for i := range tasks.Items {
		t := &tasks.Items[i]
		if _, ok := want[string(t.UID)]; ok {
			settled += t.Status.LoopStatus.CostCents
		}
	}
	return settled, nil
}

// SubtreeSettledCents sums Status.LoopStatus.CostCents across the named
// node's descendant Tasks (D-62-07a) — derived at read time from Task leaf
// actuals and DELIBERATELY NEVER CACHED (PERSIST-02 forbids a new aggregate
// field on Milestone/Phase/Plan status; the cost is one extra List per call,
// the same order the wave re-derivation already pays every reconcile). A
// Task with a zero LoopStatus.CostCents (never dispatched, or terminated
// before any envelope settled) contributes zero, never an error.
//
// SCOPE (WR-03): this is LEAF EXECUTOR spend, not total subtree spend.
// LoopStatus.CostCents is committed only on the three executor terminal
// branches (task_controller.go); verifier Jobs, verify panels, tournament
// panels, and judge-reduce roll their usage straight into
// Project.Status.Budget.CostSpentCents and never touch a Task leaf, and a
// level planner Job has no leaf to attribute to at all. Every consumer —
// the budget-envelope headroom check, `tide describe-budget`, the dashboard
// gauge — therefore reports a SUBSET of what the project-wide cap sees. See
// v1alpha3.BudgetEnvelope's SCOPE note for why that is recorded rather than
// closed.
func SubtreeSettledCents(ctx context.Context, c client.Client, ns, kind, name string) (int64, error) {
	uids, err := DescendantTaskUIDs(ctx, c, ns, kind, name)
	if err != nil {
		return 0, err
	}
	return settledCentsForUIDs(ctx, c, ns, uids)
}

// subtreeSettledAndUIDs resolves the named node's descendant Task UIDs and
// their settled spend in one call — the shared traversal both
// SubtreeCommittedCents and SubtreeCommittedCentsIncludingDerived reuse so
// the two committed-measurement variants can never drift in how they
// resolve descendants or settled spend; they differ ONLY in how they read
// reserved.
func subtreeSettledAndUIDs(ctx context.Context, c client.Client, ns, kind, name string) (settled int64, uids []string, err error) {
	uids, err = DescendantTaskUIDs(ctx, c, ns, kind, name)
	if err != nil {
		return 0, nil, err
	}
	settled, err = settledCentsForUIDs(ctx, c, ns, uids)
	if err != nil {
		return 0, nil, err
	}
	return settled, uids, nil
}

// SubtreeCommittedCents returns (settled, reserved) for the named node's
// subtree — settled from the same derivation as SubtreeSettledCents,
// reserved from the live in-process ReservationStore (D-10, the manager's
// own ledger; store.TotalReservedFor already collapses duplicate UIDs). This
// is the MANAGER-path derivation, the authoritative source while the
// process is up; SubtreeReservedFromJobs is the out-of-process (dashboard)
// equivalent reading the SAME source RederiveReservations itself rebuilds
// the store from on restart (D-62-07e) — never a second ledger.
//
// EXACT-MATCH BY DESIGN (F2): reserved is computed via TotalReservedFor,
// which does exact-match lookups against bare Task UIDs and does not see a
// tidepool sibling's derived filter/tournament-seat reservation keys. This
// is deliberate — every OVR-03 per-node budget envelope and `tide
// describe-budget` keep their current headroom behavior; generalizing
// derived-key awareness to all subtree accounting is a separate decision
// (RESEARCH Open Question 2, deferred). ONLY the cull refund — which must
// measure exactly what it is about to release — uses
// SubtreeCommittedCentsIncludingDerived below.
func SubtreeCommittedCents(ctx context.Context, c client.Client, store *ReservationStore, ns, kind, name string) (settled, reserved int64, err error) {
	settled, uids, err := subtreeSettledAndUIDs(ctx, c, ns, kind, name)
	if err != nil {
		return 0, 0, err
	}
	reserved = store.TotalReservedFor(uids)
	return settled, reserved, nil
}

// SubtreeCommittedCentsIncludingDerived is the CULL-PATH variant (F2) of
// SubtreeCommittedCents: identical settled derivation (shared via
// subtreeSettledAndUIDs, so the two can never drift on descendant
// resolution or settled spend), but reserved additionally includes the
// subtree's derived verifier-slot reservation keys via
// store.TotalReservedForIncludingDerived.
//
// Only the cull refund calls this — cullRefund's buildCullRefundPlan must
// measure committed spend against exactly what refundSeed is about to
// release with ReleaseDerived, or the refund arithmetic under-counts
// committed spend and over-refunds the ancestor envelope. Every other
// consumer of subtree accounting (OVR-03 envelopes, `tide describe-budget`,
// the dashboard) keeps using the exact-match SubtreeCommittedCents on
// purpose — see that function's own doc comment for why generalizing this
// is deferred (RESEARCH Open Question 2).
func SubtreeCommittedCentsIncludingDerived(ctx context.Context, c client.Client, store *ReservationStore, ns, kind, name string) (settled, reserved int64, err error) {
	settled, uids, err := subtreeSettledAndUIDs(ctx, c, ns, kind, name)
	if err != nil {
		return 0, 0, err
	}
	reserved = store.TotalReservedForIncludingDerived(uids)
	return settled, reserved, nil
}

// eligibleReservedJob is the SOLE Job-filter predicate for reserved-headroom
// accounting — factored out of SubtreeReservedFromJobs so SubtreeSpendIndex
// (Task 1, Phase 62-11) shares it verbatim instead of re-deriving the same
// rules a second time (the two paths must never drift). Mirrors
// RederiveReservations' scan EXACTLY: same Status.Active>0 in-flight filter,
// same system-level evaluator Job skip, same malformed/zero-label skip.
// Returns ok=false when the Job should not count toward any node's reserved
// total; callers apply their own taskUID-membership filter on top, since
// that varies per node/subtree while eligibility does not.
func eligibleReservedJob(job *batchv1.Job) (taskUID string, cents int64, ok bool) {
	if job.Status.Active <= 0 {
		return "", 0, false // completed — no longer holds reserved headroom
	}
	if job.Labels[levelLabel] == systemLevel {
		return "", 0, false // eval-budget pool spend, never production (T-55-21)
	}
	rawCents := job.Labels[reservedCostLabel]
	cents, err := strconv.ParseInt(rawCents, 10, 64)
	if err != nil || cents <= 0 {
		return "", 0, false // malformed or zero — conservative: no headroom assumed
	}
	return job.Labels[taskUIDLabel], cents, true
}

// SubtreeReservedFromJobs is the SAME source of truth the in-process
// ReservationStore is rebuilt from on manager restart, never a second ledger
// (D-62-07e). The manager path keeps using the live store via
// SubtreeCommittedCents; this is for OUT-OF-PROCESS readers (the dashboard)
// with no access to that store. Sums only Jobs whose taskUIDLabel is in the
// supplied set. A List failure is returned, never swallowed into a low
// number that would silently authorize more spend.
func SubtreeReservedFromJobs(ctx context.Context, c client.Client, ns string, taskUIDs []string) (int64, error) {
	if len(taskUIDs) == 0 {
		return 0, nil
	}
	want := make(map[string]struct{}, len(taskUIDs))
	for _, u := range taskUIDs {
		want[u] = struct{}{}
	}
	var jobs batchv1.JobList
	if err := c.List(ctx, &jobs, client.InNamespace(ns), client.HasLabels{reservedCostLabel}); err != nil {
		return 0, fmt.Errorf("budget: SubtreeReservedFromJobs: list jobs: %w", err)
	}
	var total int64
	for i := range jobs.Items {
		taskUID, cents, ok := eligibleReservedJob(&jobs.Items[i])
		if !ok {
			continue
		}
		if _, wanted := want[taskUID]; !wanted {
			continue
		}
		total += cents
	}
	return total, nil
}

// SpendIndex answers per-node settled+reserved spend in O(1) after a single
// batch build (D-62-11a). For on an unknown kind or name returns (0, 0)
// rather than an error — a display path must not fail on a stale name.
type SpendIndex interface {
	For(kind, name string) (settled, reserved int64)
}

// nodeTotals is the settled/reserved pair SpendIndex answers per node.
type nodeTotals struct {
	settled  int64
	reserved int64
}

// spendIndex is the SpendIndex implementation SubtreeSpendIndex builds.
// Keys are "<lowercased kind>\x00<name>" so distinct kinds sharing a name
// (unlikely but not CEL-forbidden) never collide.
type spendIndex struct {
	totals map[string]nodeTotals
}

func spendIndexKey(kind, name string) string {
	return strings.ToLower(kind) + "\x00" + name
}

func (idx *spendIndex) For(kind, name string) (settled, reserved int64) {
	t, ok := idx.totals[spendIndexKey(kind, name)]
	if !ok {
		return 0, 0
	}
	return t.settled, t.reserved
}

// SubtreeSpendIndex builds a whole-namespace SpendIndex answering
// SubtreeSettledCents/SubtreeReservedFromJobs-equivalent totals for every
// Milestone, Phase, Plan, and Task in one batch: Phases, Plans, Tasks, and
// reserved-cost-labelled Jobs are each Listed exactly once, regardless of
// how many nodes the namespace holds (D-62-11a). This is the batch read for
// a whole-namespace display (the dashboard's project-detail payload); the
// manager's per-node SubtreeCommittedCents remains the enforcement path — a
// running per-node tally is never cached in CRD status (PERSIST-02).
//
// Ownership resolution mirrors DescendantTaskUIDs exactly, including its
// orphan-Plan handling: a Plan whose PhaseRef names no existing Phase is
// excluded from its would-be Phase's and Milestone's totals, but querying
// that orphan Plan directly by name still returns its own Tasks' totals.
//
// jobsReader carries the Jobs List when non-nil; nil falls back to c. The
// split exists for the dashboard (Phase 62 WR-01): its c is cache-backed,
// and a cache-backed Jobs List lazily starts a Jobs informer that can never
// sync under an RBAC regression — wedging the manager's cache-sync-gated
// liveness/readiness probes. Passing the manager's direct APIReader as
// jobsReader keeps the Jobs read off the informer path entirely; callers
// whose reads are all eagerly-synced (or non-cached) pass nil.
//
// A List error is returned from the constructor, never swallowed into a
// partial index.
func SubtreeSpendIndex(ctx context.Context, c client.Reader, jobsReader client.Reader, ns string) (SpendIndex, error) {
	if jobsReader == nil {
		jobsReader = c
	}
	var phases tidev1alpha3.PhaseList
	if err := c.List(ctx, &phases, client.InNamespace(ns)); err != nil {
		return nil, fmt.Errorf("budget: SubtreeSpendIndex: list phases: %w", err)
	}
	var plans tidev1alpha3.PlanList
	if err := c.List(ctx, &plans, client.InNamespace(ns)); err != nil {
		return nil, fmt.Errorf("budget: SubtreeSpendIndex: list plans: %w", err)
	}
	var tasks tidev1alpha3.TaskList
	if err := c.List(ctx, &tasks, client.InNamespace(ns)); err != nil {
		return nil, fmt.Errorf("budget: SubtreeSpendIndex: list tasks: %w", err)
	}
	var jobs batchv1.JobList
	if err := jobsReader.List(ctx, &jobs, client.InNamespace(ns), client.HasLabels{reservedCostLabel}); err != nil {
		return nil, fmt.Errorf("budget: SubtreeSpendIndex: list jobs: %w", err)
	}

	// Ownership maps — same shape as DescendantTaskUIDs: a Plan is only
	// attributed to a Phase that actually exists; an orphan Plan is excluded
	// from plansByPhase (and therefore from every ancestor's totals) while
	// remaining independently addressable by its own name below.
	phaseExists := make(map[string]struct{}, len(phases.Items))
	for i := range phases.Items {
		phaseExists[phases.Items[i].Name] = struct{}{}
	}
	plansByPhase := make(map[string][]string, len(plans.Items))
	for i := range plans.Items {
		p := &plans.Items[i]
		if _, ok := phaseExists[p.Spec.PhaseRef]; ok {
			plansByPhase[p.Spec.PhaseRef] = append(plansByPhase[p.Spec.PhaseRef], p.Name)
		}
	}
	phasesByMilestone := make(map[string][]string, len(phases.Items))
	for i := range phases.Items {
		ph := &phases.Items[i]
		phasesByMilestone[ph.Spec.MilestoneRef] = append(phasesByMilestone[ph.Spec.MilestoneRef], ph.Name)
	}
	tasksByPlan := make(map[string][]string, len(tasks.Items))
	for i := range tasks.Items {
		t := &tasks.Items[i]
		tasksByPlan[t.Spec.PlanRef] = append(tasksByPlan[t.Spec.PlanRef], string(t.UID))
	}

	// Per-Task leaf actuals — settled from LoopStatus.CostCents, reserved
	// from the IDENTICAL Job predicate SubtreeReservedFromJobs applies
	// (eligibleReservedJob), so the two paths cannot drift (D-62-11a).
	settledByUID := make(map[string]int64, len(tasks.Items))
	for i := range tasks.Items {
		t := &tasks.Items[i]
		settledByUID[string(t.UID)] = t.Status.LoopStatus.CostCents
	}
	reservedByUID := make(map[string]int64, len(jobs.Items))
	for i := range jobs.Items {
		taskUID, cents, ok := eligibleReservedJob(&jobs.Items[i])
		if !ok {
			continue
		}
		reservedByUID[taskUID] += cents
	}

	totals := make(map[string]nodeTotals, len(tasks.Items)+len(plans.Items)+len(phases.Items))

	// Task level — every Task, regardless of ownership.
	for i := range tasks.Items {
		t := &tasks.Items[i]
		uid := string(t.UID)
		totals[spendIndexKey("task", t.Name)] = nodeTotals{
			settled:  settledByUID[uid],
			reserved: reservedByUID[uid],
		}
	}

	// Plan level — every Plan (including an orphan, independently
	// addressable by its own name per DescendantTaskUIDs semantics).
	for i := range plans.Items {
		p := &plans.Items[i]
		var s, r int64
		for _, uid := range tasksByPlan[p.Name] {
			s += settledByUID[uid]
			r += reservedByUID[uid]
		}
		totals[spendIndexKey("plan", p.Name)] = nodeTotals{settled: s, reserved: r}
	}

	// Phase level — sum of member (non-orphan) Plans' totals.
	for i := range phases.Items {
		ph := &phases.Items[i]
		var s, r int64
		for _, planName := range plansByPhase[ph.Name] {
			pt := totals[spendIndexKey("plan", planName)]
			s += pt.settled
			r += pt.reserved
		}
		totals[spendIndexKey("phase", ph.Name)] = nodeTotals{settled: s, reserved: r}
	}

	// Milestone level — sum of member Phases' totals.
	milestoneNames := make(map[string]struct{}, len(phases.Items))
	for i := range phases.Items {
		milestoneNames[phases.Items[i].Spec.MilestoneRef] = struct{}{}
	}
	for msName := range milestoneNames {
		var s, r int64
		for _, phaseName := range phasesByMilestone[msName] {
			pt := totals[spendIndexKey("phase", phaseName)]
			s += pt.settled
			r += pt.reserved
		}
		totals[spendIndexKey("milestone", msName)] = nodeTotals{settled: s, reserved: r}
	}

	return &spendIndex{totals: totals}, nil
}
