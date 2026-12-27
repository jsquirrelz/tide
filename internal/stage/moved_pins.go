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
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/meta"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// A rescope withdraws the pins of every dependent. A dependent with an approved
// plan needs a rescope of its own, because that plan was reviewed against the
// old work. One without a plan that could still be approved has nothing to
// invalidate: its pins move to the new revision, and the plan it gets next is
// written from the corrected work and reviewed as usual.

// pinsMayMove reports a Stage that was never admitted and is about to plan: it
// has no plan and no planner yet, or its waiting plan was sent back.
func pinsMayMove(scope *tidev1.Stage) bool {
	if scope.Status.AdmittedRevision != nil || scope.Spec.Rescope != nil || scope.Spec.Cull != nil {
		return false
	}
	e := scope.Status.PlannerExecution
	if scope.Spec.Plan == nil {
		return e == nil
	}
	return PlanChangesPending(scope) && (e == nil || e.Settled)
}

// movedPins returns the Stage's prerequisites with every withdrawn pin at its
// target's current revision, and whether any moved.
func (g *CurrentProjectGraph) movedPins(scope *tidev1.Stage) (planning, execution []tidev1.StagePrerequisite, moved bool, err error) {
	members := make(map[string]*ProjectGraphScope, len(g.Scopes))
	for i := range g.Scopes {
		members[g.Scopes[i].Scope.UID] = &g.Scopes[i]
	}
	// The canonical order of prerequisites includes their revision.
	move := func(pins []tidev1.StagePrerequisite) ([]tidev1.StagePrerequisite, error) {
		pins = slices.Clone(pins)
		for i := range pins {
			if target := members[pins[i].Target.UID]; target != nil && target.Scope == pins[i].Target && pins[i].Revision <= target.withdrawn {
				pins[i].Revision, moved = target.Revision, true
			}
		}
		if len(pins) == 0 {
			return pins, nil
		}
		return sortedPrerequisites(pins)
	}
	if planning, err = move(scope.Spec.PlanningPrerequisites); err != nil {
		return nil, nil, false, err
	}
	if execution, err = move(scope.Spec.ExecutionDependencies); err != nil {
		return nil, nil, false, err
	}
	return planning, execution, moved, nil
}

// MovePins moves the withdrawn pins of a Stage that is about to plan, in the
// given copy. It reports false when there is nothing to move or the Stage has a
// plan that only its operator can replace.
func MovePins(ctx context.Context, reader client.Reader, project *tidev1.Project, scope *tidev1.Stage) (bool, error) {
	if !pinsMayMove(scope) {
		return false, nil
	}
	inventory, err := ReadProjectInventory(ctx, reader, project)
	if err != nil {
		return false, err
	}
	graph, err := inventory.CurrentGraph()
	if err != nil {
		return false, err
	}
	if err := graph.currentMember(string(scope.UID), scope.ResourceVersion, "stage is outside the current graph"); err != nil {
		return false, err
	}
	planning, execution, moved, err := graph.movedPins(scope)
	if err != nil {
		return false, err
	}
	if moved {
		scope.Spec.PlanningPrerequisites, scope.Spec.ExecutionDependencies = planning, execution
	}
	return moved, nil
}

// ValidateMovedPins admits exactly the write that MovePins makes and no other
// change of a sealed Stage's prerequisites.
func ValidateMovedPins(ctx context.Context, reader client.Reader, project *tidev1.Project, before, after *tidev1.Stage) error {
	expected := before.DeepCopy()
	moved, err := MovePins(ctx, reader, project, expected)
	if err != nil {
		return err
	}
	if !moved || !apiequality.Semantic.DeepEqual(expected.Spec.PlanningPrerequisites, after.Spec.PlanningPrerequisites) ||
		!apiequality.Semantic.DeepEqual(expected.Spec.ExecutionDependencies, after.Spec.ExecutionDependencies) {
		return fmt.Errorf("sealed Stage prerequisites move only from a replaced revision to the current one, and only before the Stage plans")
	}
	return nil
}

// pinsMovedFrom reports whether a child Stage declares its authored
// prerequisites, except that a pin may name a later revision of the same Stage
// that replaced the authored one.
func (i *ProjectInventory) pinsMovedFrom(child client.Object, planning, execution []tidev1.StagePrerequisite) bool {
	scope, ok := child.(*tidev1.Stage)
	if !ok {
		return false
	}
	replaced := func(p tidev1.StagePrerequisite, revision int64) bool {
		n := slices.IndexFunc(i.Stages, func(s tidev1.Stage) bool { return string(s.UID) == p.Target.UID })
		if n < 0 || i.Stages[n].Spec.Plan == nil {
			return false
		}
		_, withdrawn := planPins(&i.Stages[n])
		return p.Revision <= withdrawn && revision <= i.Stages[n].Spec.Plan.Revision
	}
	return pinsMoved(planning, scope.Spec.PlanningPrerequisites, replaced) && pinsMoved(execution, scope.Spec.ExecutionDependencies, replaced)
}

// pinsMoved compares two resolved prerequisite lists. A revision may differ only
// forward, and only where replaced allows it.
func pinsMoved(authored, observed []tidev1.StagePrerequisite, replaced func(p tidev1.StagePrerequisite, revision int64) bool) bool {
	inOrder := func(pins []tidev1.StagePrerequisite) []tidev1.StagePrerequisite {
		return slices.SortedFunc(slices.Values(pins), func(a, b tidev1.StagePrerequisite) int {
			return cmp.Or(cmp.Compare(a.Target.UID, b.Target.UID), cmp.Compare(a.Evidence, b.Evidence), cmp.Compare(a.Revision, b.Revision))
		})
	}
	return slices.EqualFunc(inOrder(authored), inOrder(observed), func(a, b tidev1.StagePrerequisite) bool {
		return a.Target == b.Target && a.Evidence == b.Evidence && (a.Revision == b.Revision || a.Revision < b.Revision && replaced(a, b.Revision))
	})
}

// followMovedTargets takes over the revision that a child observed for a target
// outside its parent's manifest. The parent's record holds no evidence about
// that target, and only ValidateMovedPins could move the pin.
func followMovedTargets(authored []ProposalPrerequisite, resolved, observed []tidev1.StagePrerequisite) ([]tidev1.StagePrerequisite, error) {
	resolved = slices.Clone(resolved)
	for i := range resolved {
		if !slices.ContainsFunc(authored, func(p ProposalPrerequisite) bool { return p.Target != nil && *p.Target == resolved[i].Target }) {
			continue
		}
		for _, seen := range observed {
			if seen.Target == resolved[i].Target && seen.Evidence == resolved[i].Evidence {
				resolved[i].Revision = max(resolved[i].Revision, seen.Revision)
			}
		}
	}
	return sortedPrerequisites(resolved)
}

// OutdatedPlanRemedy says how to replace a waiting plan that CheckPinsCurrent refuses.
func OutdatedPlanRemedy(scope *tidev1.Stage) string {
	if scope.Spec.Plan == nil || scope.Spec.Plan.Artifact.ExecutionID == "" {
		return "Its parent supplied it, so only a rescope of the parent replaces it"
	}
	return fmt.Sprintf("Send it back with tide request-changes stage/%s, and its planner starts from the new work", scope.Name)
}

// CheckPinsCurrent returns ErrPrerequisiteRevisionChanged when a Stage names a
// revision that a rescope replaced. A plan written before that was reviewed
// against work that no longer counts.
func CheckPinsCurrent(ctx context.Context, reader client.Reader, scope *tidev1.Stage) error {
	for _, p := range slices.Concat(scope.Spec.PlanningPrerequisites, scope.Spec.ExecutionDependencies) {
		if p.Target.Kind != kindStage {
			continue
		}
		var target tidev1.Stage
		if err := reader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: p.Target.Name}, &target); err != nil {
			return err
		}
		if string(target.UID) != p.Target.UID {
			return fmt.Errorf("prerequisite Stage %s was replaced by another object", p.Target.Name)
		}
		if _, withdrawn := planPins(&target); p.Revision <= withdrawn {
			return fmt.Errorf("%w: Stage %s revision %d was replaced by revision %d", ErrPrerequisiteRevisionChanged, target.Name, p.Revision, target.Spec.Plan.Revision)
		}
	}
	return nil
}

// planPending reports a planner that can still deliver the plan it was asked
// for. Its input names the pins of the moment it started.
func planPending(scope *tidev1.Stage) bool {
	e := scope.Status.PlannerExecution
	if e == nil || scope.Spec.Plan != nil && scope.Spec.Plan.Revision >= e.TargetRevision {
		return false
	}
	if !e.Settled {
		return true
	}
	ready := meta.FindStatusCondition(scope.Status.Conditions, "Ready")
	return e.State == plannerCompleted && (ready == nil || ready.ObservedGeneration != scope.Generation || StopOf(ready.Reason) == NotStopped)
}

var errConsumerPlanning = errors.New("a Stage that depends on this revision is planning")
