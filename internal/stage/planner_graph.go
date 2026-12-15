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
	"fmt"
	"reflect"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// ValidatePlannerProposalGraph previews a complete decoded proposal against an
// authoritative inventory without changing it. It checks Project-wide barriers,
// dependencies and structural limits before artifact or child publication.
// Policy/capability validity, evidence, approval and Lease
// ownership remain caller responsibilities. This does not authorize rescope.
func (i *ProjectInventory) ValidatePlannerProposalGraph(expected *tidev1.Stage, revision int64, policy ResolvedPolicy, proposal *PlannerProposal) error {
	if i == nil || i.Project == nil || expected == nil || proposal == nil || revision < 1 || policy.Policy == nil {
		return fmt.Errorf("planner graph requires complete inputs")
	}
	if (proposal.Stages == nil) == (proposal.Tasks == nil) {
		return fmt.Errorf("planner graph requires exactly one child mode")
	}
	graph, err := i.CurrentGraph()
	if err != nil {
		return err
	}
	if expected.UID == "" || expected.ResourceVersion == "" || graph.ResourceVersions[string(expected.UID)] != expected.ResourceVersion {
		return fmt.Errorf("planner graph Stage is not current")
	}
	raw, _, mode, err := plannerArtifactManifest(proposal)
	if err != nil {
		return err
	}
	parent, err := plannerArtifactPlan(expected, revision, policy, proposal, raw, mode)
	if err != nil {
		return err
	}
	key := tidev1.StageRevisionKey{Revision: revision, PlanDigest: parent.Spec.Plan.Digest}
	parent.Status.PendingRevision = &tidev1.StageAdmissionRecord{Key: key, ChildMode: mode}
	// Only this private preview uses a hypothetical pending record. Neither it
	// nor hypothetical child UIDs leave the graph validator.
	parent.Status.AdmittedRevision = nil
	overlay := &ProjectInventory{Project: i.Project.DeepCopy()}
	found := false
	for n := range i.Stages {
		current := i.Stages[n].DeepCopy()
		if current.UID == expected.UID {
			if current.ResourceVersion != expected.ResourceVersion || !reflect.DeepEqual(current.Spec, expected.Spec) {
				return fmt.Errorf("planner graph parent changed")
			}
			if current.Spec.Plan != nil && (current.Spec.Plan.Revision > revision || current.Spec.Plan.Revision == revision && current.Spec.Plan.Digest != parent.Spec.Plan.Digest) {
				return fmt.Errorf("planner graph revision cannot be rewritten")
			}
			current = parent
			found = true
		}
		overlay.Stages = append(overlay.Stages, *current)
	}
	if !found {
		return fmt.Errorf("planner graph parent missing")
	}
	for n := range i.Tasks {
		overlay.Tasks = append(overlay.Tasks, *i.Tasks[n].DeepCopy())
	}
	children, err := plannerGraphChildren(overlay.Project, parent, proposal, raw)
	if err != nil {
		return err
	}
	if err := overlay.checkPlannerGraphBatch(parent, children); err != nil {
		return err
	}
	if len(children) == 0 {
		if proposal.NoWork == nil {
			return fmt.Errorf("empty planner graph requires explicit no-work outcome")
		}
		graph, err := overlay.CurrentGraph()
		if err != nil {
			return err
		}
		return overlay.validateActiveCapacity(graph)
	}
	return overlay.ValidateProposedGraph(children)
}

func plannerGraphChildren(project *tidev1.Project, parent *tidev1.Stage, proposal *PlannerProposal, raw []byte) ([]PendingChildProposal, error) {
	key := parent.Status.PendingRevision.Key
	children := make([]PendingChildProposal, 0)
	if proposal.Stages != nil {
		for _, child := range proposal.Stages.Children {
			obj, err := BuildPendingStage(project, parent, key, child)
			if err != nil {
				return nil, err
			}
			children = append(children, PendingChildProposal{Pending: obj, Planning: child.Spec.PlanningPrerequisites, Execution: child.Spec.ExecutionDependencies})
		}
	} else {
		manifest, err := DecodeTaskProposalsWithLimits(raw, project.Spec.StageLimits, func(*TaskProposal) error { return nil })
		if err != nil {
			return nil, err
		}
		for _, child := range manifest.Children {
			obj, err := BuildPendingTask(project, parent, key, child)
			if err != nil {
				return nil, err
			}
			children = append(children, PendingChildProposal{Pending: obj, Execution: child.Spec.ExecutionDependencies})
		}
	}
	return children, nil
}

func (i *ProjectInventory) checkPlannerGraphBatch(parent *tidev1.Stage, children []PendingChildProposal) error {
	names := make(map[string]bool, len(children))
	for _, child := range children {
		identity, binding := pendingIntentIdentity(PendingChildIntent{Pending: child.Pending})
		names[identity.Kind+"/"+binding.Scope.Name] = true
	}
	for _, child := range i.Stages {
		if child.Spec.ParentRef.UID == string(parent.UID) && child.Spec.ParentAdmission.Revision == parent.Spec.Plan.Revision && !names[kindStage+"/"+child.Name] {
			return fmt.Errorf("unexpected Stage exists in proposed revision")
		}
	}
	for _, child := range i.Tasks {
		ref := child.Spec.StageRef
		if ref != nil && ref.UID == string(parent.UID) && ref.Revision == parent.Spec.Plan.Revision && !names[kindTask+"/"+child.Name] {
			return fmt.Errorf("unexpected Task exists in proposed revision")
		}
	}
	return nil
}
