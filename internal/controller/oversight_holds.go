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

// oversight_holds.go — checkOversightHolds (Phase 62 Plan 10, D-62-10c): the
// node-scoped sibling of checkDispatchHolds (dispatch_helpers.go). Where
// checkDispatchHolds gates on PROJECT-wide conditions (Billing/Failure/
// Verify/Budget/Import), checkOversightHolds gates on the three NODE-scoped
// Oversight conditions — culled (OVR-01), rescope-held (OVR-02), and
// budget-exhausted (OVR-03) — checked across the node itself and every
// OWNERSHIP ancestor that can carry them.
//
// D-62-10c: this is a PARALLEL function, not a widened checkDispatchHolds.
// checkDispatchHolds's signature, order, and requeue literals are documented
// as load-bearing spend-gate semantics with four existing call sites; adding
// a node parameter to it would touch every caller for no gain. Instead,
// checkOversightHolds is called immediately AFTER checkDispatchHolds at the
// same four sites, keeping "project-wide holds" and "node-scoped holds" as
// two readable concepts.
package controller

import (
	"context"
	"fmt"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

// checkCulled reports whether node itself carries a cull marker (spec.culled
// set, about to be or already processed by the cull cascade) or has already
// been marked Status.Phase=Culled by it. Nil-safe: a nil node, or a kind
// cull does not apply to (Project has no Spec.Culled field at all), returns
// false — mirrors checkRescopeHold's nil-safe reader shape
// (rescope_hold.go). Checking BOTH the spec marker and the status phase
// covers the async window between an operator setting spec.culled and the
// CullReconciler's cascade actually stamping Status.Phase (cull_cascade.go).
func checkCulled(node client.Object) bool {
	switch v := node.(type) {
	case *tideprojectv1alpha3.Milestone:
		return v.Spec.Culled != nil || v.Status.Phase == tideprojectv1alpha3.LevelPhaseCulled
	case *tideprojectv1alpha3.Phase:
		return v.Spec.Culled != nil || v.Status.Phase == tideprojectv1alpha3.LevelPhaseCulled
	case *tideprojectv1alpha3.Plan:
		return v.Spec.Culled != nil || v.Status.Phase == tideprojectv1alpha3.LevelPhaseCulled
	case *tideprojectv1alpha3.Task:
		return v.Spec.Culled != nil || v.Status.Phase == tideprojectv1alpha3.LevelPhaseCulled
	default:
		return false
	}
}

// resolveOversightAncestorChain returns node plus every OWNERSHIP ancestor
// checkOversightHolds must also evaluate, stopping at node's own level (D-05:
// Task -> Plan -> Phase -> Milestone -> Project; Plan -> Phase -> Milestone ->
// Project; Phase -> Milestone -> Project; Milestone -> Project). level names
// node's own kind ("task" | "plan" | "phase" | "milestone" | "project") — the
// same lowercase vocabulary checkDispatchHolds's callers already pass.
//
// CR-01: the Project IS an ancestor for the rescope leg. D-62-10e ("Milestone
// has no ancestor above it in this chain") is an ENVELOPE-placement decision
// — envelopes exist only at Milestone/Phase — and generalizing it to the
// rescope leg voided the OVR-02 hold contract at the widest blast radius:
// `tide rescope project/<name>` held nothing, so killed executors were
// re-dispatched on the next reconcile, old Milestones' descendants kept
// planning, and the fresh re-plan's Milestones dispatched before the operator
// approved the replacement. checkCulled and checkBudgetExhausted both return
// false for a *Project (no Spec.Culled field, no BudgetEnvelope), so the new
// hop is a no-op for those two legs and adds only the rescope hold.
//
// A missing ancestor (NotFound, or an empty ref) simply stops the walk —
// an orphan chain is not itself a hold. A Get error OTHER than NotFound is
// returned so the caller can fail closed (T-62-10-01): an unreadable
// ancestor must never collapse to "no hold", because the ancestor that
// failed to read could be exactly the one that is breached.
func resolveOversightAncestorChain(ctx context.Context, c client.Client, level string, node client.Object) ([]client.Object, error) {
	chain, err := resolveOversightOwnershipChain(ctx, c, level, node)
	if err != nil {
		return nil, err
	}

	// Project — the outermost ancestor on every chain except the Project's
	// own (ancestors-only semantics keep a rescoped Project's own planner
	// re-dispatch unblocked, exactly like the 62-14 self-hold fix does one
	// level down). Deliberately appended OUTSIDE the ownership walk so a
	// dangling mid-chain ref (which short-circuits that walk) can never drop
	// the widest hold.
	if level != "project" {
		proj, found, pErr := resolveOversightProject(ctx, c, chain)
		if pErr != nil {
			return nil, pErr
		}
		if found {
			chain = append(chain, proj)
		}
	}
	return chain, nil
}

// resolveOversightOwnershipChain is resolveOversightAncestorChain's
// Milestone-and-below half: node plus each intermediate ownership ancestor
// reachable by spec ref. A missing or dangling ref stops the walk here; the
// Project hop is appended by the caller regardless.
func resolveOversightOwnershipChain(ctx context.Context, c client.Client, level string, node client.Object) ([]client.Object, error) {
	ns := node.GetNamespace()
	chain := []client.Object{node}

	getPlan := func(name string) (*tideprojectv1alpha3.Plan, bool, error) {
		if name == "" {
			return nil, false, nil
		}
		var p tideprojectv1alpha3.Plan
		if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: name}, &p); err != nil {
			if apierrors.IsNotFound(err) {
				return nil, false, nil
			}
			return nil, false, err
		}
		return &p, true, nil
	}
	getPhase := func(name string) (*tideprojectv1alpha3.Phase, bool, error) {
		if name == "" {
			return nil, false, nil
		}
		var p tideprojectv1alpha3.Phase
		if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: name}, &p); err != nil {
			if apierrors.IsNotFound(err) {
				return nil, false, nil
			}
			return nil, false, err
		}
		return &p, true, nil
	}
	getMilestone := func(name string) (*tideprojectv1alpha3.Milestone, bool, error) {
		if name == "" {
			return nil, false, nil
		}
		var m tideprojectv1alpha3.Milestone
		if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: name}, &m); err != nil {
			if apierrors.IsNotFound(err) {
				return nil, false, nil
			}
			return nil, false, err
		}
		return &m, true, nil
	}

	switch level {
	case "task":
		task, ok := node.(*tideprojectv1alpha3.Task)
		if !ok {
			return chain, nil
		}
		plan, found, err := getPlan(task.Spec.PlanRef)
		if err != nil {
			return nil, err
		}
		if !found {
			return chain, nil
		}
		chain = append(chain, plan)
		phase, found, err := getPhase(plan.Spec.PhaseRef)
		if err != nil {
			return nil, err
		}
		if !found {
			return chain, nil
		}
		chain = append(chain, phase)
		ms, found, err := getMilestone(phase.Spec.MilestoneRef)
		if err != nil {
			return nil, err
		}
		if found {
			chain = append(chain, ms)
		}
	case "plan":
		plan, ok := node.(*tideprojectv1alpha3.Plan)
		if !ok {
			return chain, nil
		}
		phase, found, err := getPhase(plan.Spec.PhaseRef)
		if err != nil {
			return nil, err
		}
		if !found {
			return chain, nil
		}
		chain = append(chain, phase)
		ms, found, err := getMilestone(phase.Spec.MilestoneRef)
		if err != nil {
			return nil, err
		}
		if found {
			chain = append(chain, ms)
		}
	case "phase":
		phase, ok := node.(*tideprojectv1alpha3.Phase)
		if !ok {
			return chain, nil
		}
		ms, found, err := getMilestone(phase.Spec.MilestoneRef)
		if err != nil {
			return nil, err
		}
		if found {
			chain = append(chain, ms)
		}
	case "milestone":
		// No intermediate hop — the caller's Project append is the
		// Milestone's only ancestor (CR-01).
	}
	return chain, nil
}

// resolveOversightProject resolves the owning Project for an oversight
// ancestor chain. Prefers the explicit Milestone.Spec.ProjectRef when a
// Milestone made it onto the chain (the same spec-ref walk every other hop
// uses), falling back to chain[0]'s own owner.LabelProject label so a
// dangling mid-chain ref can never silently drop the widest hold. Returns
// (nil, false, nil) when neither names a resolvable Project; a non-NotFound
// Get error is returned so the caller fails closed (T-62-10-01).
func resolveOversightProject(ctx context.Context, c client.Client, chain []client.Object) (*tideprojectv1alpha3.Project, bool, error) {
	if len(chain) == 0 {
		return nil, false, nil
	}
	name := ""
	for _, n := range chain {
		if ms, ok := n.(*tideprojectv1alpha3.Milestone); ok && ms.Spec.ProjectRef != "" {
			name = ms.Spec.ProjectRef
			break
		}
	}
	if name == "" {
		name = chain[0].GetLabels()[owner.LabelProject]
	}
	if name == "" {
		return nil, false, nil
	}
	var proj tideprojectv1alpha3.Project
	if err := c.Get(ctx, client.ObjectKey{Namespace: chain[0].GetNamespace(), Name: name}, &proj); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return &proj, true, nil
}

// checkOversightHolds is the node-scoped sibling of checkDispatchHolds
// (dispatch_helpers.go). Called immediately AFTER it at all four dispatch
// chokepoints (milestone/phase/plan/task reconcilers), honoring the D-62-10d
// order — culled (terminal) -> rescope-held -> budget-exhausted — checked
// across node and every resolved ownership ancestor.
//
// A culled hold returns no requeue (ctrl.Result{}) — there is nothing to
// poll for on an irreversible terminal (T-62-10-04). A rescope-held or
// budget-exhausted hold returns a 30s requeue, the same cadence
// checkDispatchHolds's operator-recoverable holds use.
//
// Nil-safe: a nil node is not a hold. A non-NotFound ancestor Get error is
// returned (not swallowed) so the caller requeues on it — fail-closed
// (T-62-10-01).
func checkOversightHolds(
	ctx context.Context, c client.Client, project *tideprojectv1alpha3.Project, level, objName string, node client.Object,
) (held bool, result ctrl.Result, err error) {
	if node == nil {
		return false, ctrl.Result{}, nil
	}
	logger := logf.FromContext(ctx)
	// project is nil-safe (mirrors checkDispatchHolds's own callers, which
	// may pass a nil earlyProject when Spec.ProjectRef is unresolved) — only
	// used for log context here, never for hold evaluation itself (the three
	// Oversight conditions are read directly off node/its ancestors).
	projectName := ""
	if project != nil {
		projectName = project.GetName()
	}

	chain, err := resolveOversightAncestorChain(ctx, c, level, node)
	if err != nil {
		return false, ctrl.Result{}, fmt.Errorf("checkOversightHolds: resolve ancestor chain: %w", err)
	}

	for _, n := range chain {
		if checkCulled(n) {
			logger.V(1).Info("dispatch held: culled", "level", level, "name", objName, "heldBy", n.GetName(), "project", projectName)
			return true, ctrl.Result{}, nil
		}
	}
	// Rescope-hold walks ANCESTORS ONLY (chain[1:]), never the node itself
	// (chain[0]) — a 62-14 live-proof finding. reconcileRescope
	// (rescope_hold.go) clears Status.Phase="" specifically so this same
	// dispatch path can re-enter and author the rescoped node's OWN fresh
	// planner Job, but ConditionRescopeHold stays True on that same node
	// until operator approval (rescope_supersede.go) — which itself requires
	// this exact re-dispatch to reach AwaitingApproval first. Checking the
	// node against its own not-yet-cleared hold deadlocks it forever.
	// "Hold everything UNDER the node" (this file's own package doc) means
	// descendants, not the node's own re-authoring step — a DESCENDANT's own
	// checkOversightHolds call still walks its full chain (including the
	// held ancestor), so dispatch under the node stays correctly blocked.
	for _, n := range chain[1:] {
		if checkRescopeHold(n) {
			logger.V(1).Info("dispatch held: rescope hold", "level", level, "name", objName, "heldBy", n.GetName(), "project", projectName)
			return true, ctrl.Result{RequeueAfter: 30 * time.Second}, nil
		}
	}
	for _, n := range chain {
		if checkBudgetExhausted(n) {
			logger.V(1).Info("dispatch held: budget exhausted", "level", level, "name", objName, "heldBy", n.GetName(), "project", projectName)
			return true, ctrl.Result{RequeueAfter: 30 * time.Second}, nil
		}
	}
	return false, ctrl.Result{}, nil
}
