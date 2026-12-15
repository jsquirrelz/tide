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

package controller

import (
	"context"
	"fmt"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
)

// checkStageProposalEvidence verifies references from a complete decoded
// proposal using the same source/content rules as planner context. It does not
// establish acceptance, validate capabilities or authorize publication.
func (r *StageReconciler) checkStageProposalEvidence(ctx context.Context, repo *gogit.Repository, project *tidev1.Project, inventory *stageadmission.ProjectInventory, proposal *stageadmission.PlannerProposal) error {
	if project == nil || inventory == nil || inventory.Project == nil || proposal == nil || inventory.Project.UID != project.UID || inventory.Project.ResourceVersion != project.ResourceVersion {
		return fmt.Errorf("proposal evidence requires current Project inventory")
	}
	graph, err := inventory.CurrentGraph()
	if err != nil {
		return err
	}
	members := make(map[string]*tidev1.Stage, len(inventory.Stages))
	for n := range inventory.Stages {
		scope := &inventory.Stages[n]
		if graph.ResourceVersions[string(scope.UID)] == scope.ResourceVersion {
			members[string(scope.UID)] = scope
		}
	}
	refs := stageProposalEvidenceRefs(proposal)
	return r.checkStageContextEvidence(ctx, repo, project, members, refs)
}

func stageProposalEvidenceRefs(proposal *stageadmission.PlannerProposal) []tidev1.StageArtifactRef {
	refs := make([]tidev1.StageArtifactRef, 0)
	seen := make(map[tidev1.StageArtifactRef]bool)
	add := func(values ...tidev1.StageArtifactRef) {
		for _, value := range values {
			if !seen[value] {
				refs = append(refs, value)
				seen[value] = true
			}
		}
	}
	criteria := func(values []tidev1.StageAcceptanceCriterion, noWork *tidev1.StageNoWork) {
		for _, criterion := range values {
			add(criterion.CheckRefs...)
		}
		if noWork != nil {
			add(noWork.EvidenceRefs...)
		}
	}
	criteria(proposal.Acceptance, proposal.NoWork)
	if proposal.Stages != nil {
		for _, child := range proposal.Stages.Children {
			add(child.Spec.ContextRefs...)
			if plan := child.Spec.Plan; plan != nil {
				add(plan.Artifact, plan.ChildrenManifest)
				criteria(plan.Acceptance, plan.NoWork)
			}
		}
	}
	return refs
}
