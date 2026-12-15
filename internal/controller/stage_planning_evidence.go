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
	"slices"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
)

// Occupancy is derived from current membership, never a persisted schedule.
// Requested intents count conservatively until their attempt becomes terminal.
// This check does not reserve a global worker slot or monetary obligation.
func checkStagePlannerCapacity(ancestry *stageadmission.Ancestry, inventory *stageadmission.ProjectInventory, graph *stageadmission.CurrentProjectGraph) error {
	parents := make(map[string]string, len(graph.Scopes))
	for _, member := range graph.Scopes {
		parents[member.Scope.UID] = member.Parent.UID
	}
	local := ancestry.Stages[len(ancestry.Stages)-1]
	active := make([]string, 0, len(inventory.Stages))
	localActive := false
	for n := range inventory.Stages {
		scope := &inventory.Stages[n]
		execution := scope.Status.PlannerExecution
		if parents[string(scope.UID)] == "" || execution == nil || execution.State != "Requested" && execution.State != "Running" {
			continue
		}
		active = append(active, string(scope.UID))
		if scope.UID == local.UID {
			localActive = true
		}
	}
	if !localActive && local.Status.PlannerExecution == nil {
		active = append(active, string(local.UID))
	}
	for _, ancestor := range ancestry.Stages {
		if ancestor.Spec.Concurrency == nil || ancestor.Spec.Concurrency.Planner == nil {
			continue
		}
		count := 0
		for _, uid := range active {
			if stagePlannerDescendant(uid, string(ancestor.UID), parents) {
				count++
			}
		}
		if count > int(*ancestor.Spec.Concurrency.Planner) {
			return fmt.Errorf("%w: ancestor Stage planner concurrency is full", errStagePlanningHeld)
		}
	}
	return nil
}

func stagePlannerDescendant(uid, ancestor string, parents map[string]string) bool {
	for steps := 0; uid != "" && steps < 5; steps++ {
		if uid == ancestor {
			return true
		}
		uid = parents[uid]
	}
	return false
}

func (r *StageReconciler) checkStagePlannerEvidence(ctx context.Context, repo *gogit.Repository, ancestry *stageadmission.Ancestry, inventory *stageadmission.ProjectInventory, graph *stageadmission.CurrentProjectGraph) error {
	members := make(map[string]*tidev1.Stage, len(inventory.Stages))
	for n := range inventory.Stages {
		scope := &inventory.Stages[n]
		if graph.ResourceVersions[string(scope.UID)] == scope.ResourceVersion {
			members[string(scope.UID)] = scope
		}
	}
	scope := ancestry.Stages[len(ancestry.Stages)-1]
	for _, dependency := range scope.Spec.PlanningPrerequisites {
		if dependency.Evidence == "accepted" {
			project := ancestry.Project
			ref := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
			if graph.ResourceVersions[dependency.Target.UID] == "" {
				return fmt.Errorf("%w: planning prerequisite is outside the current graph", errStagePlanningHeld)
			}
			if _, _, err := stageadmission.ReadAcceptedPrerequisite(ctx, r.APIReader, repo, project.Namespace, ref, dependency); err != nil {
				return fmt.Errorf("%w: planning prerequisite %s %s revision %d: %w", errStagePlanningHeld, dependency.Target.Kind, dependency.Target.Name, dependency.Revision, err)
			}
			continue
		}
		target := members[dependency.Target.UID]
		if dependency.Evidence != "plan" || dependency.Target.Kind != "Stage" {
			return fmt.Errorf("%w: planning requires accepted work or an admitted Stage plan", errStagePlanningHeld)
		}
		if target == nil || target.Name != dependency.Target.Name || target.Spec.Plan == nil || target.Spec.Plan.Revision != dependency.Revision {
			return fmt.Errorf("%w: required Stage plan revision is unavailable", errStagePlanningHeld)
		}
		if err := r.verifyStagePlanningPlan(ctx, repo, target); err != nil {
			return err
		}
	}
	// Cross-run references can only enter through a sealed root. Reopen the
	// immutable review and compare the entire mapped list for that exact key.
	project := ancestry.Project
	if scope.Spec.ParentRef.Kind == "Project" && project.Spec.StageRootManifest != nil && len(scope.Spec.ContextRefs) > 0 {
		if doc, roots, err := stageadmission.ReadImportReview(ctx, repo, project); err == nil && doc != nil {
			if err := stageadmission.VerifyContainingAdmission(ctx, r.APIReader, repo, scope); err != nil {
				return err
			}
			for _, root := range roots.Children {
				if root.ChildKey == scope.Spec.ParentAdmission.ChildKey && slices.Equal(root.Spec.ContextRefs, scope.Spec.ContextRefs) {
					return nil
				}
			}
			return fmt.Errorf("%w: imported root context changed", errStagePlanningHeld)
		}
	}
	return r.checkStageContextEvidence(ctx, repo, project, members, scope.Spec.ContextRefs)
}

func (r *StageReconciler) checkStageContextEvidence(ctx context.Context, repo *gogit.Repository, project *tidev1.Project, members map[string]*tidev1.Stage, refs []tidev1.StageArtifactRef) error {
	for _, ref := range refs {
		if ref.SourceUID == string(project.UID) {
			if ref.Commit != project.Status.Git.BaseSHA || ref.ExecutionID != "" {
				return fmt.Errorf("%w: Project context must bind its initialized base", errStagePlanningHeld)
			}
		} else {
			source := members[ref.SourceUID]
			if source == nil || source.Spec.Plan == nil || (source.Spec.Plan.Artifact != ref && source.Spec.Plan.ChildrenManifest != ref) {
				return fmt.Errorf("%w: context has no current published source binding", errStagePlanningHeld)
			}
			if err := r.verifyStagePlanningPlan(ctx, repo, source); err != nil {
				return err
			}
		}
		if _, err := stageadmission.ReadGitManifest(ctx, repo, ref, nil); err != nil {
			return fmt.Errorf("%w: context artifact verification failed: %v", errStagePlanningHeld, err)
		}
	}
	return nil
}

func (r *StageReconciler) verifyStagePlanningPlan(ctx context.Context, repo *gogit.Repository, source *tidev1.Stage) error {
	ancestry, err := stageadmission.ReadAncestry(ctx, r.APIReader, source)
	if err != nil {
		return err
	}
	if err := stageadmission.VerifyContainingAdmission(ctx, r.APIReader, repo, source); err != nil {
		return err
	}
	policy := stageadmission.ResolvePolicy(ancestry.PolicyLayers()...)
	policyDigest, err := stageadmission.PolicyDigest(policy)
	if err != nil {
		return err
	}
	if !stageadmission.AdmissionMatches(source, policyDigest) {
		return fmt.Errorf("%w: required plan lacks matching admission", errStagePlanningHeld)
	}
	raw, err := stageadmission.ReadGitManifest(ctx, repo, source.Spec.Plan.ChildrenManifest, ancestry.Project.Spec.StageLimits)
	if err != nil {
		return err
	}
	var digest string
	switch source.Spec.Plan.ChildMode {
	case "stages":
		manifest, decodeErr := stageadmission.DecodeStageProposalsWithLimits(raw, ancestry.Project.Spec.StageLimits, func(*stageadmission.StageProposal) error { return nil })
		if decodeErr != nil {
			return decodeErr
		}
		digest, err = stageadmission.ManifestPlanDigest(source, manifest, policy)
	case "tasks":
		manifest, decodeErr := stageadmission.DecodeTaskProposalsWithLimits(raw, ancestry.Project.Spec.StageLimits, func(*stageadmission.TaskProposal) error { return nil })
		if decodeErr != nil {
			return decodeErr
		}
		digest, err = stageadmission.ManifestPlanDigest(source, manifest, policy)
	default:
		return fmt.Errorf("required Stage plan has invalid child mode")
	}
	if err != nil {
		return err
	}
	if digest != source.Spec.Plan.Digest {
		return fmt.Errorf("%w: required plan content changed", errStagePlanningHeld)
	}
	if _, err := stageadmission.ReadGitManifest(ctx, repo, source.Spec.Plan.Artifact, nil); err != nil {
		return err
	}
	return fenceStagePlannerAncestry(ctx, r.APIReader, ancestry)
}
