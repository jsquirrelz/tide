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
	"errors"
	"fmt"
	"sort"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// CurrentProjectGraph contains current-revision observed members and read fences.
// It does not prove that all authored manifest children exist. Before sealing,
// compare every manifest member using the complete materialization protocol.
type CurrentProjectGraph struct {
	Scopes           []ProjectGraphScope
	ResourceVersions map[string]string
}

type currentGraphMember struct {
	object     client.Object
	graph      ProjectGraphScope
	membership tidev1alpha3.StageRevisionKey
	childKey   string
	plan       *tidev1alpha3.StagePlanBinding
}

type currentGraphParent struct {
	scope tidev1alpha3.ScopeRef
	key   tidev1alpha3.StageRevisionKey
	mode  string
}

// CurrentGraph projects observed children from current root/Stage revision
// bindings. Older revision branches remain in Inventory but are omitted here.
// Same-revision digest collisions, future children, mixed child modes, duplicate
// keys and current ownership changes fail closed. The result is validated with
// Project-wide dependency/completion barriers, not just each direct-child DAG.
// This never infers a seal, acceptance, active-work count or missing manifest
// members from whichever objects survived. Callers retain those obligations.
func (i *ProjectInventory) CurrentGraph() (*CurrentProjectGraph, error) {
	if i == nil || i.Project == nil || i.Project.UID == "" {
		return nil, fmt.Errorf("project inventory is required")
	}
	root, err := currentRootParent(i.Project)
	if err != nil {
		return nil, err
	}
	children, err := i.indexGraphMembers()
	if err != nil {
		return nil, err
	}
	out := &CurrentProjectGraph{ResourceVersions: make(map[string]string)}
	queue := []currentGraphParent{root}
	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]
		next, readErr := out.appendCurrentChildren(parent, children[parent.scope.UID])
		if readErr != nil {
			return nil, readErr
		}
		queue = append(queue, next...)
	}
	if err := ValidateProjectDependenciesWithLimits(projectScope(i.Project), out.Scopes, i.Project.Spec.StageLimits); err != nil {
		return nil, err
	}
	sort.Slice(out.Scopes, func(a, b int) bool { return out.Scopes[a].Scope.UID < out.Scopes[b].Scope.UID })
	return out, nil
}

// currentMember checks an earlier read of one object against the graph's
// listed member. A member listed at another resourceVersion moved between the
// read and the list: a race a fresh read resolves. An object the current graph
// does not hold, or a read without identity or version, fails under text.
func (g *CurrentProjectGraph) currentMember(uid, resourceVersion, text string) error {
	listed, ok := g.ResourceVersions[uid]
	switch {
	case uid == "" || resourceVersion == "" || !ok:
		return errors.New(text)
	case listed != resourceVersion:
		return ObservationChanged(text)
	}
	return nil
}

func currentRootParent(project *tidev1alpha3.Project) (currentGraphParent, error) {
	record := project.Status.StageRootPending
	if project.Status.StageRootAdmission != nil {
		admitted := project.Status.StageRootAdmission
		if record != nil && record.Key != admitted.Key {
			return currentGraphParent{}, fmt.Errorf("root pending and admitted revisions conflict")
		}
		record = admitted
	}
	if record == nil || record.ChildMode != childModeStages || record.Key.Revision < 1 || !validDigest(record.Key.PlanDigest) {
		return currentGraphParent{}, fmt.Errorf("current root Stage revision binding is required")
	}
	return currentGraphParent{scope: projectScope(project), key: record.Key, mode: childModeStages}, nil
}

func (i *ProjectInventory) indexGraphMembers() (map[string][]currentGraphMember, error) {
	if len(i.Stages)+len(i.Tasks) > inventoryReadLimit {
		return nil, fmt.Errorf("project graph inventory exceeds read bound")
	}
	children := make(map[string][]currentGraphMember)
	seen := make(map[string]bool)
	for n := range i.Stages {
		stage := &i.Stages[n]
		if err := i.validateMember(stage, stage.Spec.ProjectRef, seen); err != nil {
			return nil, err
		}
		revision := int64(1)
		if stage.Spec.Plan != nil {
			revision = stage.Spec.Plan.Revision
		}
		member := currentGraphMember{object: stage, graph: ProjectGraphScope{Scope: tidev1alpha3.ScopeRef{Kind: kindStage, Name: stage.Name, UID: string(stage.UID)}, Parent: stage.Spec.ParentRef, Revision: revision, Planning: stage.Spec.PlanningPrerequisites, Execution: stage.Spec.ExecutionDependencies}, membership: tidev1alpha3.StageRevisionKey{Revision: stage.Spec.ParentAdmission.Revision, PlanDigest: stage.Spec.ParentAdmission.PlanDigest}, childKey: stage.Spec.ParentAdmission.ChildKey, plan: stage.Spec.Plan}
		for _, prior := range stage.Status.Superseded {
			if prior.Admission.Key != prior.Request.From || prior.Admission.Seal == "" || prior.Admission.AdmittedAt == nil || prior.Request.ToRevision <= prior.Request.From.Revision {
				return nil, fmt.Errorf("invalid superseded Stage admission")
			}
			if prior.Request.ToRevision <= revision {
				if member.graph.superseded == nil {
					member.graph.superseded = map[int64]bool{}
				}
				member.graph.superseded[prior.Request.From.Revision] = true
			}
		}
		children[member.graph.Parent.UID] = append(children[member.graph.Parent.UID], member)
	}
	for n := range i.Tasks {
		task := &i.Tasks[n]
		ref := task.Spec.StageRef
		if ref == nil || task.Spec.ProjectRef == nil || task.Spec.PlanRef != "" {
			return nil, fmt.Errorf("inventory Task requires exclusive Stage ownership")
		}
		if err := i.validateMember(task, *task.Spec.ProjectRef, seen); err != nil {
			return nil, err
		}
		member := currentGraphMember{object: task, graph: ProjectGraphScope{Scope: tidev1alpha3.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, Parent: tidev1alpha3.ScopeRef{Kind: kindStage, Name: ref.Name, UID: ref.UID}, Revision: ref.Revision, Execution: task.Spec.ExecutionDependencies}, membership: tidev1alpha3.StageRevisionKey{Revision: ref.Revision, PlanDigest: ref.PlanDigest}, childKey: ref.ChildKey}
		children[member.graph.Parent.UID] = append(children[member.graph.Parent.UID], member)
	}
	return children, nil
}

func (g *CurrentProjectGraph) appendCurrentChildren(parent currentGraphParent, members []currentGraphMember) ([]currentGraphParent, error) {
	next := make([]currentGraphParent, 0, len(members))
	keys := make(map[string]bool)
	for _, member := range members {
		if member.membership.Revision < parent.key.Revision {
			continue
		}
		if member.graph.Parent != parent.scope || member.membership != parent.key {
			return nil, fmt.Errorf("current child parent revision or digest mismatched")
		}
		expectedKind := kindStage
		if parent.mode == childModeTasks {
			expectedKind = kindTask
		}
		if member.graph.Scope.Kind != expectedKind || !boundedText(member.childKey, 64) || keys[member.childKey] {
			return nil, fmt.Errorf("current child mode or manifest key is invalid or duplicated")
		}
		keys[member.childKey] = true
		if len(keys) > 16 {
			return nil, fmt.Errorf("current parent exceeds 16 children")
		}
		if _, exists := g.ResourceVersions[member.graph.Scope.UID]; exists {
			return nil, fmt.Errorf("current containment repeated a child UID")
		}
		if !member.object.GetDeletionTimestamp().IsZero() {
			return nil, fmt.Errorf("current graph member is deleting")
		}
		if matchPendingOwner(member.object, parent.scope) != nil {
			return nil, pendingChildCollision(member.object, parent.scope)
		}
		g.ResourceVersions[member.graph.Scope.UID] = member.object.GetResourceVersion()
		graph := member.graph
		graph.Planning = append([]tidev1alpha3.StagePrerequisite(nil), graph.Planning...)
		graph.Execution = append([]tidev1alpha3.StagePrerequisite(nil), graph.Execution...)
		g.Scopes = append(g.Scopes, graph)
		if member.plan != nil {
			plan := member.plan
			if plan.Revision < 1 || !validDigest(plan.Digest) || (plan.ChildMode != childModeStages && plan.ChildMode != childModeTasks) {
				return nil, fmt.Errorf("current Stage plan binding is invalid")
			}
			next = append(next, currentGraphParent{scope: member.graph.Scope, key: tidev1alpha3.StageRevisionKey{Revision: plan.Revision, PlanDigest: plan.Digest}, mode: plan.ChildMode})
		}
	}
	return next, nil
}
