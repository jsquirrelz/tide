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

// cull_cascade.go — the cull cascade (Phase 62 OVR-01): given any node
// carrying spec.culled, marks that node and every transitively dependent
// Milestone/Phase/Plan/Task Culled, kills their in-flight dispatch Jobs, and
// does both exactly once.
//
// runCullCascade is called from CullReconciler.Reconcile (cull_controller.go)
// and is the seam 62-07 (refund arithmetic) and 62-08/62-15 (rescope-supersede)
// fill via cullCascadeOpts.RefundFn and cullCascadeOpts.SupersedeSeeds
// respectively — declare the exported-shape types exactly as this file does;
// downstream plans consume them without redefinition.
package controller

import (
	"context"
	"fmt"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	"github.com/jsquirrelz/tide/pkg/dag"
)

// cullSeed identifies one node the cascade walks outward from — either a
// node directly carrying spec.culled, or (62-08/62-15) a rescope-superseded
// old child passed via cullCascadeOpts.SupersedeSeeds.
type cullSeed struct {
	Kind string
	Name string
	UID  types.UID
}

// cullRefundFunc computes and applies the allocated-minus-spent refund for
// the seeds runCullCascade just marked, once marking and killing are
// complete. Supplied by 62-07 (cullRefund, cull_refund.go); res carries
// Seeds (the direct cull targets to iterate — only these can own their own
// Spec.Budget envelope) and CulledTaskUIDs (every reservation to release,
// D-62-07d). A nil RefundFn leaves RefundedCents at 0 and fires no refund.
type cullRefundFunc func(ctx context.Context, c client.Client, project *tideprojectv1alpha3.Project, res *cullCascadeResult) (refundedCents int64, err error)

// cullCascadeOpts parameterizes one runCullCascade pass.
type cullCascadeOpts struct {
	// ExtraSeeds are additional seeds beyond any node directly carrying
	// spec.culled — 62-08 passes the rescope-superseded old children here.
	ExtraSeeds []cullSeed
	// SupersedeSeeds are rescope-superseded old children — seeds that mark a
	// subtree dead because a rescope replaced it, not because it genuinely
	// failed or was operator-culled. They seed the cascade exactly like
	// ExtraSeeds (own member Tasks are culled, dependents cascade), but
	// their own member Tasks are ALSO excluded from pass 4's roll-up
	// evidence: a node whose only dead members are superseded ones is being
	// re-planned, not dying, so it must never roll up to Culled alongside
	// the subtree it superseded (the 62-14 RESULT.md §2c defect — the
	// approve-triggered supersede cascade culled the anchor Phase itself
	// because, at that instant, its only visible member was its old,
	// now-culled Task; the fresh re-plan's Task had not materialized yet).
	// The exclusion is deliberately NOT applied to the forward-reachable
	// closure — a Task elsewhere that genuinely depends on a superseded
	// Task is still real evidence its own ancestors are dead.
	SupersedeSeeds []cullSeed
	// Reason is the condition Reason stamped on SUPERSEDE seeds (WR-04).
	// Defaults to ReasonSupersededByRescope when SupersedeSeeds is non-empty
	// and this is left blank. Marker seeds (nodes carrying spec.culled) are
	// always ReasonCulledByOperator regardless — the operator genuinely
	// culled those.
	Reason string
	// RefundFn computes the allocated-minus-spent refund once marking and
	// killing are complete. Nil leaves RefundedCents at 0 — CullReconciler
	// wires cullRefund(store) in production (62-07).
	RefundFn cullRefundFunc
}

// cullCascadeResult reports what one runCullCascade pass did.
type cullCascadeResult struct {
	Seeds          []cullSeed
	MarkedNodes    []cullSeed
	CulledTaskUIDs []string
	KilledJobs     []string
	RefundedCents  int64
	// SupersedeSeedKeys is the "<Kind>\x00<Name>" set of seeds that entered
	// the cascade as rescope-supersede seeds rather than operator markers
	// (WR-04). A single pass can carry BOTH — collectCullSeeds picks up every
	// node in the namespace carrying spec.culled, whatever triggered the run
	// — so origin is tracked per seed, never inferred from the pass.
	SupersedeSeedKeys map[string]struct{}
	// SupersedeReason is the condition Reason to stamp on those seeds.
	SupersedeReason string
}

// runCullCascade computes and applies one cull pass for a Project:
//
//  1. collect — list every Milestone/Phase/Plan/Task in the Project's
//     namespace and gather the set of seeds (any node carrying
//     spec.culled, plus opts.ExtraSeeds).
//  2. task-level closure — expand each seed to its member Task names via
//     the shared scopeResolver, build the full task-level edge set via
//     buildGlobalEdges, and walk the transitive-reachability primitive to
//     find every transitively dependent Task.
//  3. CR-level closure (D-62-04b) — build a SEPARATE edge set from the
//     declared spec.dependsOn of every Milestone/Phase/Plan and walk it too,
//     so a dependent CR that has not yet materialized any Task is still
//     found (the task-level closure alone is invisible to it).
//  4. roll-up (D-62-04c) — a Plan/Phase/Milestone not already found by pass
//     3 is marked culled only when it has at least one member Task and
//     EVERY member Task is in the culled task set.
//  5. apply — patch every node found by passes 2-4 to Status.Phase=Culled
//     with a ConditionCulled, skipping any node already Culled or Failed
//     (D-62-04d), then kill in-flight Jobs owned by the culled subtree and
//     (when opts.RefundFn is non-nil) refund allocated-minus-spent.
//
// Every status write uses client.MergeFromWithOptimisticLock — a concurrent
// tide approve/resume write returns a Conflict error this function
// propagates unchanged; the caller (CullReconciler) requeues on it rather
// than logging-and-dropping (T-62-04-02).
func runCullCascade(ctx context.Context, c client.Client, project *tideprojectv1alpha3.Project, opts cullCascadeOpts) (cullCascadeResult, error) {
	var result cullCascadeResult
	if project == nil {
		return result, nil
	}

	// Pass 1 — collect.
	lists, err := listCullInventory(ctx, c, project)
	if err != nil {
		return result, err
	}

	// Union ExtraSeeds and SupersedeSeeds into a fresh slice — both feed
	// collectCullSeeds identically, but neither caller-supplied slice's
	// backing array is mutated (SupersedeSeeds needs its own, unmodified
	// copy again below to compute supersededTaskNames).
	allExtraSeeds := make([]cullSeed, 0, len(opts.ExtraSeeds)+len(opts.SupersedeSeeds))
	allExtraSeeds = append(allExtraSeeds, opts.ExtraSeeds...)
	allExtraSeeds = append(allExtraSeeds, opts.SupersedeSeeds...)

	seeds, seedRequestedAt := collectCullSeeds(lists, allExtraSeeds)
	result.Seeds = seeds
	if len(seeds) == 0 {
		return result, nil
	}

	seedKeySet := make(map[string]struct{}, len(seeds))
	for _, s := range seeds {
		seedKeySet[s.Kind+"\x00"+s.Name] = struct{}{}
	}

	// Per-seed origin (WR-04): a supersede seed died because a rescope
	// replaced it, not because the operator culled it directly. Spans and
	// conditions are the ONLY permanent record of an oversight decision
	// (D-16), so misattributing one to "culled directly by operator" falsifies
	// that record forever.
	result.SupersedeReason = opts.Reason
	if len(opts.SupersedeSeeds) > 0 {
		if result.SupersedeReason == "" {
			result.SupersedeReason = tideprojectv1alpha3.ReasonSupersededByRescope
		}
		result.SupersedeSeedKeys = make(map[string]struct{}, len(opts.SupersedeSeeds))
		for _, s := range opts.SupersedeSeeds {
			result.SupersedeSeedKeys[s.Kind+"\x00"+s.Name] = struct{}{}
		}
	}

	// Pass 2 — task-level closure.
	resolver := buildScopeResolver(lists.tasks.Items, lists.plans.Items, lists.phases.Items, lists.milestones.Items)
	culledTaskNames := cullTaskClosure(resolver, lists, seeds)

	// supersededTaskNames is the union of resolver.resolveScope(s.Name) over
	// opts.SupersedeSeeds ONLY — no dag.ForwardReachable walk. This is
	// deliberately narrower than culledTaskNames: a Task that is merely a
	// transitive dependent of a supersede seed is real evidence its own
	// ancestors are dead and must stay eligible for roll-up (pinned by
	// TestCullCascade_SupersedeSeedsStillCullDependentsAndRollUpElsewhere).
	var supersededTaskNames map[string]struct{}
	if len(opts.SupersedeSeeds) > 0 {
		supersededTaskNames = make(map[string]struct{})
		for _, s := range opts.SupersedeSeeds {
			for _, tn := range resolver.resolveScope(s.Name) {
				supersededTaskNames[tn] = struct{}{}
			}
		}
	}

	// Pass 3 — CR-level closure (D-62-04b).
	culledCRNames := cullCRClosure(lists, seeds)

	// Pass 4 — roll-up (D-62-04c).
	applyCullRollUp(resolver, lists, culledTaskNames, culledCRNames, supersededTaskNames)

	// Pass 5 — apply: mark every node found above, then kill in-flight Jobs
	// owned by the culled subtree.
	culledNodeUIDs, err := markCulledNodes(ctx, c, lists, culledTaskNames, culledCRNames, seeds, seedKeySet, seedRequestedAt, &result)
	if err != nil {
		return result, err
	}

	killed, err := killSubtreeJobs(ctx, c, project, culledNodeUIDs)
	if err != nil {
		return result, err
	}
	result.KilledJobs = killed

	// 62-07's cullRefund reads res.Seeds (the direct cull targets — only
	// they can own a Spec.Budget envelope to retire) and
	// res.CulledTaskUIDs (every reservation to release), so the full result
	// is passed, not just MarkedNodes. A nil RefundFn (no caller sets one
	// outside CullReconciler's production wiring) leaves RefundedCents at 0.
	if opts.RefundFn != nil {
		refunded, err := opts.RefundFn(ctx, c, project, &result)
		if err != nil {
			return result, fmt.Errorf("cull refund: %w", err)
		}
		result.RefundedCents = refunded
	}

	return result, nil
}

// cullLists bundles the four per-namespace inventory lists one cascade pass
// operates on (pass 1's output, consumed by every later pass).
type cullLists struct {
	milestones tideprojectv1alpha3.MilestoneList
	phases     tideprojectv1alpha3.PhaseList
	plans      tideprojectv1alpha3.PlanList
	tasks      tideprojectv1alpha3.TaskList
}

// listCullInventory is pass 1 — list every Milestone/Phase/Plan/Task in the
// Project's namespace (Tasks filtered to the Project's owner label).
func listCullInventory(ctx context.Context, c client.Client, project *tideprojectv1alpha3.Project) (*cullLists, error) {
	lists := &cullLists{}
	if err := c.List(ctx, &lists.milestones, client.InNamespace(project.Namespace)); err != nil {
		return nil, fmt.Errorf("list milestones: %w", err)
	}
	if err := c.List(ctx, &lists.phases, client.InNamespace(project.Namespace)); err != nil {
		return nil, fmt.Errorf("list phases: %w", err)
	}
	if err := c.List(ctx, &lists.plans, client.InNamespace(project.Namespace)); err != nil {
		return nil, fmt.Errorf("list plans: %w", err)
	}
	if err := c.List(ctx, &lists.tasks,
		client.InNamespace(project.Namespace),
		client.MatchingLabels{owner.LabelProject: project.Name},
	); err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	return lists, nil
}

// collectCullSeeds gathers every node carrying spec.culled plus the caller's
// ExtraSeeds, and the per-seed RequestedAt map keyed "<kind>\x00<name>".
func collectCullSeeds(lists *cullLists, extra []cullSeed) ([]cullSeed, map[string]metav1.Time) {
	var seeds []cullSeed
	seedRequestedAt := make(map[string]metav1.Time)
	addSeed := func(kind, name string, uid types.UID, requestedAt metav1.Time) {
		seeds = append(seeds, cullSeed{Kind: kind, Name: name, UID: uid})
		seedRequestedAt[kind+"\x00"+name] = requestedAt
	}
	for i := range lists.milestones.Items {
		m := &lists.milestones.Items[i]
		if m.Spec.Culled != nil {
			addSeed("Milestone", m.Name, m.UID, m.Spec.Culled.RequestedAt)
		}
	}
	for i := range lists.phases.Items {
		p := &lists.phases.Items[i]
		if p.Spec.Culled != nil {
			addSeed("Phase", p.Name, p.UID, p.Spec.Culled.RequestedAt)
		}
	}
	for i := range lists.plans.Items {
		pl := &lists.plans.Items[i]
		if pl.Spec.Culled != nil {
			addSeed("Plan", pl.Name, pl.UID, pl.Spec.Culled.RequestedAt)
		}
	}
	for i := range lists.tasks.Items {
		t := &lists.tasks.Items[i]
		if t.Spec.Culled != nil {
			addSeed("Task", t.Name, t.UID, t.Spec.Culled.RequestedAt)
		}
	}
	return append(seeds, extra...), seedRequestedAt
}

// cullTaskClosure is pass 2 — expand each seed to its member Task names via
// the shared scopeResolver, then walk the full task-level edge set
// (buildGlobalEdges) to find every transitively dependent Task.
func cullTaskClosure(resolver *scopeResolver, lists *cullLists, seeds []cullSeed) map[string]struct{} {
	seedTaskSet := make(map[string]struct{})
	var seedTaskNames []string
	for _, s := range seeds {
		for _, tn := range resolver.resolveScope(s.Name) {
			if _, dup := seedTaskSet[tn]; dup {
				continue
			}
			seedTaskSet[tn] = struct{}{}
			seedTaskNames = append(seedTaskNames, tn)
		}
	}
	edges := buildGlobalEdges(resolver, lists.tasks.Items, lists.plans.Items, lists.phases.Items)
	reachableTasks := dag.ForwardReachable(edges, seedTaskNames)

	culledTaskNames := make(map[string]struct{}, len(seedTaskNames)+len(reachableTasks))
	for _, tn := range seedTaskNames {
		culledTaskNames[tn] = struct{}{}
	}
	for _, tn := range reachableTasks {
		culledTaskNames[tn] = struct{}{}
	}
	return culledTaskNames
}

// cullCRClosure is pass 3 (D-62-04b) — a SEPARATE edge set built from the
// declared spec.dependsOn of Milestone/Phase/Plan — distinct from
// buildGlobalEdges's task-level fan-out — so an unmaterialized dependent
// (zero Plans/Tasks) is still found.
func cullCRClosure(lists *cullLists, seeds []cullSeed) map[string]struct{} {
	var crEdges []dag.Edge
	for i := range lists.milestones.Items {
		m := &lists.milestones.Items[i]
		for _, dep := range m.Spec.DependsOn {
			crEdges = append(crEdges, dag.Edge{From: dep, To: m.Name})
		}
	}
	for i := range lists.phases.Items {
		p := &lists.phases.Items[i]
		for _, dep := range p.Spec.DependsOn {
			crEdges = append(crEdges, dag.Edge{From: dep, To: p.Name})
		}
	}
	for i := range lists.plans.Items {
		pl := &lists.plans.Items[i]
		for _, dep := range pl.Spec.DependsOn {
			crEdges = append(crEdges, dag.Edge{From: dep, To: pl.Name})
		}
	}

	var seedCRNames []string
	for _, s := range seeds {
		if s.Kind == "Task" {
			continue // Task never appears as a Milestone/Phase/Plan dependsOn target
		}
		seedCRNames = append(seedCRNames, s.Name)
	}
	reachableCRs := dag.ForwardReachable(crEdges, seedCRNames)

	culledCRNames := make(map[string]struct{}, len(seedCRNames)+len(reachableCRs))
	for _, n := range seedCRNames {
		culledCRNames[n] = struct{}{}
	}
	for _, n := range reachableCRs {
		culledCRNames[n] = struct{}{}
	}
	return culledCRNames
}

// applyCullRollUp is pass 4 (D-62-04c) — a Plan/Phase/Milestone not already
// found by passes 2-3 is culled only when it has at least one member Task and
// every member Task is in the culled task set. A node with a surviving member
// keeps flowing — this IS the "siblings and non-dependents keep flowing"
// contract; marking it anyway would amend the wave-boundary contract.
//
// supersededTaskNames (62-15, the 62-14 RESULT.md §2c defect) carries an
// additional exclusion: a node is NOT rolled up if any of its members is in
// supersededTaskNames, even when every other member is genuinely culled.
// Tasks culled solely because they were superseded by a rescope are not
// evidence their ancestors are dead — they are evidence those ancestors are
// being re-planned, and the fresh re-plan's own Task may not have
// materialized yet. May be nil (ordinary cull passes never set it).
func applyCullRollUp(resolver *scopeResolver, lists *cullLists, culledTaskNames, culledCRNames, supersededTaskNames map[string]struct{}) {
	rollsUp := func(name string) bool {
		if _, already := culledCRNames[name]; already {
			return false
		}
		members := resolver.resolveScope(name)
		if len(members) == 0 {
			return false
		}
		for _, m := range members {
			if _, superseded := supersededTaskNames[m]; superseded {
				return false
			}
			if _, ok := culledTaskNames[m]; !ok {
				return false
			}
		}
		return true
	}
	for i := range lists.plans.Items {
		if rollsUp(lists.plans.Items[i].Name) {
			culledCRNames[lists.plans.Items[i].Name] = struct{}{}
		}
	}
	for i := range lists.phases.Items {
		if rollsUp(lists.phases.Items[i].Name) {
			culledCRNames[lists.phases.Items[i].Name] = struct{}{}
		}
	}
	for i := range lists.milestones.Items {
		if rollsUp(lists.milestones.Items[i].Name) {
			culledCRNames[lists.milestones.Items[i].Name] = struct{}{}
		}
	}
}

// markCulledNodes is pass 5's marking half — patch every node found by
// passes 2-4 to Status.Phase=Culled with a ConditionCulled (skipping
// already-terminal nodes inside markCulled), recording marks and culled Task
// UIDs on result. Returns the UID set of every culled node for the
// subsequent Job kill.
func markCulledNodes(
	ctx context.Context,
	c client.Client,
	lists *cullLists,
	culledTaskNames, culledCRNames map[string]struct{},
	seeds []cullSeed,
	seedKeySet map[string]struct{},
	seedRequestedAt map[string]metav1.Time,
	result *cullCascadeResult,
) (map[types.UID]struct{}, error) {
	culledNodeUIDs := make(map[types.UID]struct{})

	for i := range lists.tasks.Items {
		t := &lists.tasks.Items[i]
		if _, want := culledTaskNames[t.Name]; !want {
			continue
		}
		culledNodeUIDs[t.UID] = struct{}{}
		result.CulledTaskUIDs = append(result.CulledTaskUIDs, string(t.UID))

		reason, message, key := describeCull("Task", t.Name, t.UID, seeds, seedKeySet, seedRequestedAt, result)
		marked, err := markCulled(ctx, c, t, &t.Status.Phase, &t.Status.Conditions, &t.Status.CullCascadeKey, key, reason, message)
		if err != nil {
			return nil, fmt.Errorf("mark task %s culled: %w", t.Name, err)
		}
		if marked {
			result.MarkedNodes = append(result.MarkedNodes, cullSeed{Kind: "Task", Name: t.Name, UID: t.UID})
		}
	}
	for i := range lists.plans.Items {
		pl := &lists.plans.Items[i]
		if _, want := culledCRNames[pl.Name]; !want {
			continue
		}
		culledNodeUIDs[pl.UID] = struct{}{}
		reason, message, key := describeCull("Plan", pl.Name, pl.UID, seeds, seedKeySet, seedRequestedAt, result)
		marked, err := markCulled(ctx, c, pl, &pl.Status.Phase, &pl.Status.Conditions, &pl.Status.CullCascadeKey, key, reason, message)
		if err != nil {
			return nil, fmt.Errorf("mark plan %s culled: %w", pl.Name, err)
		}
		if marked {
			result.MarkedNodes = append(result.MarkedNodes, cullSeed{Kind: "Plan", Name: pl.Name, UID: pl.UID})
		}
	}
	for i := range lists.phases.Items {
		ph := &lists.phases.Items[i]
		if _, want := culledCRNames[ph.Name]; !want {
			continue
		}
		culledNodeUIDs[ph.UID] = struct{}{}
		reason, message, key := describeCull("Phase", ph.Name, ph.UID, seeds, seedKeySet, seedRequestedAt, result)
		marked, err := markCulled(ctx, c, ph, &ph.Status.Phase, &ph.Status.Conditions, &ph.Status.CullCascadeKey, key, reason, message)
		if err != nil {
			return nil, fmt.Errorf("mark phase %s culled: %w", ph.Name, err)
		}
		if marked {
			result.MarkedNodes = append(result.MarkedNodes, cullSeed{Kind: "Phase", Name: ph.Name, UID: ph.UID})
		}
	}
	for i := range lists.milestones.Items {
		m := &lists.milestones.Items[i]
		if _, want := culledCRNames[m.Name]; !want {
			continue
		}
		culledNodeUIDs[m.UID] = struct{}{}
		reason, message, key := describeCull("Milestone", m.Name, m.UID, seeds, seedKeySet, seedRequestedAt, result)
		marked, err := markCulled(ctx, c, m, &m.Status.Phase, &m.Status.Conditions, &m.Status.CullCascadeKey, key, reason, message)
		if err != nil {
			return nil, fmt.Errorf("mark milestone %s culled: %w", m.Name, err)
		}
		if marked {
			result.MarkedNodes = append(result.MarkedNodes, cullSeed{Kind: "Milestone", Name: m.Name, UID: m.UID})
		}
	}
	return culledNodeUIDs, nil
}

// describeCull returns the Reason, condition Message, and (for a direct
// seed only) the CullCascadeKey to stamp for the named node.
//
// Three provenances (WR-04):
//   - a MARKER seed (spec.culled set by the operator) gets
//     ReasonCulledByOperator plus its own idempotency key
//     "<uid>-<requestedAt RFC3339>";
//   - a SUPERSEDE seed (a rescope-superseded old child, res.SupersedeSeedKeys)
//     gets res.SupersedeReason — ReasonSupersededByRescope — and no key: it
//     carries no spec.culled, so it has no RequestedAt to key on, and its
//     Status.Phase==Culled is the idempotency signal;
//   - a derived dependent gets ReasonCulledUpstream naming every seed that
//     triggered the cascade, and no key.
//
// Before WR-04 the supersede seeds landed in seedKeySet and were therefore
// described as "culled directly by operator", which — since conditions and
// spans are the ONLY record of an oversight decision (D-16) — permanently
// misstated what ended every superseded node.
func describeCull(kind, name string, uid types.UID, seeds []cullSeed, seedKeySet map[string]struct{}, seedRequestedAt map[string]metav1.Time, res *cullCascadeResult) (reason, message, cascadeKey string) {
	key := kind + "\x00" + name
	if _, superseded := res.SupersedeSeedKeys[key]; superseded {
		message = fmt.Sprintf("superseded by an approved rescope (%s/%s)", strings.ToLower(kind), name)
		return res.SupersedeReason, message, ""
	}
	if _, isSeed := seedKeySet[key]; isSeed {
		if requestedAt, ok := seedRequestedAt[key]; ok {
			cascadeKey = fmt.Sprintf("%s-%s", uid, requestedAt.Format(time.RFC3339))
		}
		message = fmt.Sprintf("culled directly by operator (%s/%s)", strings.ToLower(kind), name)
		return tideprojectv1alpha3.ReasonCulledByOperator, message, cascadeKey
	}
	message = fmt.Sprintf("culled upstream: transitively dependent on %s", joinSeedNames(seeds))
	return tideprojectv1alpha3.ReasonCulledUpstream, message, ""
}

// joinSeedNames formats every seed as "kind/name" for a derived node's
// condition Message.
func joinSeedNames(seeds []cullSeed) string {
	names := make([]string, 0, len(seeds))
	for _, s := range seeds {
		names = append(names, strings.ToLower(s.Kind)+"/"+s.Name)
	}
	return strings.Join(names, ", ")
}

// markCulled patches obj to Status.Phase=Culled with a ConditionCulled,
// skipping (returning marked=false, err=nil) when obj is already terminal
// (Culled or Failed — D-62-04d). cascadeKey is stamped into *cascadeKeyPtr
// only when non-empty (derived nodes pass "" and leave their key untouched).
// Uses MergeFromWithOptimisticLock so a concurrent tide approve/resume write
// surfaces as a Conflict error rather than being silently discarded
// (T-62-04-02).
func markCulled(
	ctx context.Context,
	c client.Client,
	obj client.Object,
	phase *string,
	conditions *[]metav1.Condition,
	cascadeKeyPtr *string,
	cascadeKey string,
	reason string,
	message string,
) (bool, error) {
	if *phase == tideprojectv1alpha3.LevelPhaseCulled || *phase == tideprojectv1alpha3.LevelPhaseFailed {
		return false, nil
	}
	base, ok := obj.DeepCopyObject().(client.Object)
	if !ok {
		return false, fmt.Errorf("markCulled: unexpected DeepCopyObject type %T", obj)
	}
	patch := client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})

	*phase = tideprojectv1alpha3.LevelPhaseCulled
	meta.SetStatusCondition(conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionCulled,
		Status:             metav1.ConditionTrue,
		Reason:             reason,
		Message:            message,
		LastTransitionTime: metav1.Now(),
	})
	if cascadeKey != "" {
		*cascadeKeyPtr = cascadeKey
	}

	if err := c.Status().Patch(ctx, obj, patch); err != nil {
		return false, err
	}
	return true, nil
}

// killSubtreeJobs deletes every non-TERMINAL dispatch Job owned by any node
// in culledUIDs — Tasks AND the culled Milestone/Phase/Plan CRs, since a
// planner Job is owned by the level CR, not a Task. Uses Background
// propagation (D-62-04e / RESEARCH A4) so the cascade returns promptly —
// `tide cancel`'s whole-project Foreground policy is deliberately NOT used
// here. A TERMINAL Job (a True JobComplete or JobFailed condition) is left
// alone so its evidence survives; a Job that vanishes between List and
// Delete (NotFound) does not fail the cascade; any other List/Delete error
// is surfaced, never silently swallowed (the WR-06 lesson).
//
// WR-01: the filter reads terminal CONDITIONS, not Status.Active. The
// original `Active > 0` test conflated "completed" with "not yet started":
// a dispatch Job created moments before the cascade (the Job controller has
// not created its Pod yet) or a suspended Job carries Active == 0 with no
// terminal condition, so it survived the cull and then ran to completion —
// a culled or rescoped subtree could still burn one full executor/planner
// session exactly when the operator had declared the work dead.
//
// Reservation release and refund arithmetic are one atomic accounting
// concern owned by 62-07's RefundFn — this step deliberately does NOT call
// ReservationStore.Release; read the omission as an explicit deferral, not a
// leak.
//
// Plan 62-13 gap-closure: the List is namespace-scoped ONLY, never filtered
// by owner.LabelProject — createDispatchJob (task_controller.go) and the
// main planner-dispatch Job-create sites (plan_controller.go and its
// milestone/phase/project siblings) never stamp that label on the Job they
// create (only the verifier/filter-verifier Job-create sites do, "at their
// own Job-create call site" per task_controller.go's comment, for an
// unrelated project-scoped List need). A label-filtered List here would
// silently find zero ordinary executor or planner Jobs — every real Pod-kill
// this cascade exists to perform — while looking like a legitimate scope
// narrowing. Namespace-per-project tenancy (PROJECT.md) already makes
// client.InNamespace(project.Namespace) a correct and sufficient pre-filter;
// the owner-ref-to-culledUIDs membership check below is the actual
// correctness authority, so no separate label match is needed. Caught live:
// a real kind proof (test/integration/kind/oversight_verbs_test.go,
// TestOversightCullKillsInFlightPod) found a culled Task's real dispatch Pod
// never died. Regression-pinned by
// TestCullCascade_KillsRealisticExecutorJob (cull_cascade_test.go), which
// builds the Job fixture the same way production does (podjob.BuildJobSpec +
// owner.EnsureOwnerRef, no project label).
func killSubtreeJobs(ctx context.Context, c client.Client, project *tideprojectv1alpha3.Project, culledUIDs map[types.UID]struct{}) ([]string, error) {
	if len(culledUIDs) == 0 {
		return nil, nil
	}
	var jobs batchv1.JobList
	if err := c.List(ctx, &jobs, client.InNamespace(project.Namespace)); err != nil {
		return nil, fmt.Errorf("list jobs: %w", err)
	}

	background := metav1.DeletePropagationBackground
	var killed []string
	for i := range jobs.Items {
		job := &jobs.Items[i]
		if jobIsTerminal(job) {
			continue // Complete or Failed — leave the evidence alone
		}
		ownerRef := metav1.GetControllerOf(job)
		if ownerRef == nil {
			continue
		}
		if _, ok := culledUIDs[ownerRef.UID]; !ok {
			continue
		}
		if err := c.Delete(ctx, job, &client.DeleteOptions{PropagationPolicy: &background}); err != nil && !apierrors.IsNotFound(err) {
			return killed, fmt.Errorf("delete job %s: %w", job.Name, err)
		}
		killed = append(killed, job.Name)
	}
	return killed, nil
}

// jobIsTerminal reports whether job has reached a terminal state — a True
// JobComplete or JobFailed condition. This is the only signal that a Job
// will never run another Pod; Status.Active == 0 is ambiguous (it also
// describes a Job created a moment ago, or a suspended one).
func jobIsTerminal(job *batchv1.Job) bool {
	for i := range job.Status.Conditions {
		cond := &job.Status.Conditions[i]
		if cond.Status != corev1.ConditionTrue {
			continue
		}
		if cond.Type == batchv1.JobComplete || cond.Type == batchv1.JobFailed {
			return true
		}
	}
	return false
}
