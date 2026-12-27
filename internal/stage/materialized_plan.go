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
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// VerifyStageMaterialization reads the complete pinned batch and recomputes its
// seal, before or after admission. It never writes or reopens a revision. The
// caller still owns capability checks, holds and exclusive admission ownership.
func VerifyStageMaterialization(ctx context.Context, reader client.Reader, repo *gogit.Repository, parent *tidev1.Stage) (string, []VerifiedPendingChild, error) {
	// Ancestry, containing admission and member checks read the same objects.
	var seal string
	children, err := observeCurrentObjects(ctx, reader, func(current client.Reader) ([]VerifiedPendingChild, error) {
		var children []VerifiedPendingChild
		var err error
		seal, children, err = verifyStageMaterialization(ctx, current, repo, parent)
		return children, err
	})
	if err != nil {
		return "", nil, err
	}
	return seal, children, nil
}

func verifyStageMaterialization(ctx context.Context, reader client.Reader, repo *gogit.Repository, parent *tidev1.Stage) (string, []VerifiedPendingChild, error) {
	ancestry, err := ReadAncestry(ctx, reader, parent)
	if err != nil {
		return "", nil, err
	}
	if err := VerifyContainingAdmission(ctx, reader, repo, parent); err != nil {
		return "", nil, err
	}
	if err := checkCulledScopes(ancestry.Stages); err != nil {
		return "", nil, err
	}
	if err := CheckRequiredApprovals(ancestry); err != nil {
		return "", nil, err
	}
	policy := ResolvePolicy(ancestry.PolicyLayers()...)
	digest, err := PolicyDigest(policy)
	if err != nil {
		return "", nil, err
	}
	if parent.Status.AdmittedRevision != nil && !AdmissionMatches(parent, digest) {
		return "", nil, fmt.Errorf("materialized parent admission binding changed")
	}
	// Only this private reconstruction treats the source as a pending proposal.
	source := parent.DeepCopy()
	source.Status.AdmittedRevision = nil
	proposals, err := ReadPendingPlanChildren(ctx, repo, ancestry.Project, source, policy)
	if err != nil {
		return "", nil, err
	}

	inventory, err := ReadProjectInventory(ctx, reader, ancestry.Project)
	if err != nil {
		return "", nil, err
	}
	if err := verifyMaterializedParent(inventory, parent); err != nil {
		return "", nil, err
	}
	graph, err := inventory.CurrentGraph()
	if err != nil {
		return "", nil, err
	}
	for _, scope := range ancestry.Stages {
		if err := graph.currentMember(string(scope.UID), scope.ResourceVersion, "materialization ancestor changed"); err != nil {
			return "", nil, err
		}
	}
	if err := inventory.checkPlannerGraphBatch(parent, proposals); err != nil {
		return "", nil, err
	}
	children, tasks, err := verifyMaterializedMembers(ctx, repo, ancestry, inventory, proposals)
	if err != nil {
		return "", nil, err
	}
	seal, err := materializedPlanSeal(ctx, repo, ancestry.Project, parent, children)
	if err != nil {
		return "", nil, err
	}
	if parent.Status.AdmittedRevision != nil && parent.Status.AdmittedRevision.Seal != seal {
		return "", nil, fmt.Errorf("materialization seal changed")
	}
	if err := fenceTaskAdmission(ctx, reader, inventory, graph, tasks); err != nil {
		return "", nil, err
	}
	return seal, children, nil
}

func verifyMaterializedMembers(ctx context.Context, repo *gogit.Repository, ancestry *Ancestry, inventory *ProjectInventory, proposals []PendingChildProposal) ([]VerifiedPendingChild, map[string]*tidev1.Task, error) {
	parent := ancestry.Stages[len(ancestry.Stages)-1]
	observed := make(map[string]client.Object)
	tasks := make(map[string]*tidev1.Task)
	for n := range inventory.Stages {
		observed[kindStage+"/"+inventory.Stages[n].Name] = &inventory.Stages[n]
	}
	for n := range inventory.Tasks {
		observed[kindTask+"/"+inventory.Tasks[n].Name] = &inventory.Tasks[n]
	}
	children := make([]VerifiedPendingChild, len(proposals))
	bindings := make([]ChildBinding, len(proposals))
	for n, proposal := range proposals {
		identity, binding := pendingIntentIdentity(PendingChildIntent{Pending: proposal.Pending})
		current := observed[identity.Kind+"/"+binding.Scope.Name]
		if current == nil {
			return nil, nil, fmt.Errorf("materialized child is missing")
		}
		binding.Scope.UID = string(current.GetUID())
		// Sibling pins resolve against the original manifest even when a member
		// has a new plan since. Outcome checks need its current revision.
		bindings[n] = binding
		expected := proposal.Pending
		if desired, ok := expected.(*tidev1.Stage); ok && parent.Status.AdmittedRevision != nil {
			child := current.(*tidev1.Stage)
			if child.Spec.Rescope != nil {
				replacement, err := verifiedReplacementMember(ctx, repo, ancestry, desired, child)
				if err != nil {
					return nil, nil, err
				}
				expected = replacement
				binding.Revision = child.Spec.Plan.Revision
			} else if desired.Spec.Plan == nil {
				// Its own plan is not parent-authored material, nor is an
				// operator's request to revise that plan.
				copy := desired.DeepCopy()
				copy.Spec.Plan, copy.Spec.PlanChanges = child.Spec.Plan, child.Spec.PlanChanges
				expected = copy
				if child.Spec.Plan != nil {
					// Its planner may have replaced that plan since the parent sealed.
					binding.Revision = child.Spec.Plan.Revision
				}
			}
		}
		if err := matchPendingChild(expected, current); err != nil {
			return nil, nil, err
		}
		children[n] = VerifiedPendingChild{Binding: binding, ResourceVersion: current.GetResourceVersion()}
		if task, ok := current.(*tidev1.Task); ok {
			tasks[task.Name] = task
		}
	}
	for n, proposal := range proposals {
		current := observed[bindings[n].Scope.Kind+"/"+bindings[n].Scope.Name]
		if child, ok := current.(*tidev1.Stage); ok && child.Spec.Rescope != nil && parent.Status.AdmittedRevision != nil {
			// The reviewed replacement already authenticated its own exact dependencies.
			continue
		}
		planning, err := ResolvePrerequisites(bindings[n].Scope, proposal.Planning, bindings, false)
		if err != nil {
			return nil, nil, err
		}
		execution, err := ResolvePrerequisites(bindings[n].Scope, proposal.Execution, bindings, true)
		if err != nil {
			return nil, nil, err
		}
		if !pendingDependenciesEqual(current, planning, execution) && (parent.Status.AdmittedRevision == nil || !inventory.pinsMovedFrom(current, planning, execution)) {
			return nil, nil, fmt.Errorf("materialized dependencies changed")
		}
	}
	return children, tasks, nil
}

// A completed rescope changes the child's work, never its sealed identity.
// Reconstruct the replacement from Git under the original parent and retain
// the manifest's owner references, membership and name for matchPendingChild.
func verifiedReplacementMember(ctx context.Context, repo *gogit.Repository, parent *Ancestry, desired, child *tidev1.Stage) (*tidev1.Stage, error) {
	req := child.Spec.Rescope
	if child.Spec.Cull == nil && (!RescopeMatches(child.Status.Rescope, req) || child.Status.Rescope.State != rescopeComplete) {
		// The child's own reconcile is still applying it; its status change wakes the parent.
		return nil, Wait("ChildRescopeInProgress", 10*time.Second, errors.New("materialized child lacks a completed rescope"))
	}
	if !completedRescope(child) || child.Spec.Cull != nil {
		return nil, fmt.Errorf("materialized child lacks a completed rescope")
	}
	if desired.Spec.Plan != nil {
		prior := child.Status.Superseded[0].Admission
		plan := desired.Spec.Plan
		if prior.Key.Revision != plan.Revision || prior.Key.PlanDigest != plan.Digest || prior.Artifact != plan.Artifact || prior.Manifest != plan.ChildrenManifest {
			return nil, fmt.Errorf("rescope predecessor differs from the original supplied plan")
		}
	}
	chain := &Ancestry{Project: parent.Project, Stages: append(slices.Clone(parent.Stages), child)}
	if err := CheckRequiredApprovals(chain); err != nil {
		return nil, err
	}
	digest, err := PolicyDigest(ResolvePolicy(chain.PolicyLayers()...))
	if err != nil {
		return nil, err
	}
	if !AdmissionMatches(child, digest) || child.Status.AdmittedRevision.Key.Revision != req.ToRevision {
		return nil, fmt.Errorf("replacement child lacks current admission")
	}
	spec, err := RescopeSpec(ctx, repo, chain, req)
	if err != nil {
		return nil, err
	}
	if !slices.Equal(child.Spec.PlanningPrerequisites, spec.PlanningPrerequisites) || !slices.Equal(child.Spec.ExecutionDependencies, spec.ExecutionDependencies) {
		return nil, fmt.Errorf("replacement dependencies changed")
	}
	spec.ProjectRef, spec.ParentRef, spec.ParentAdmission = desired.Spec.ProjectRef, desired.Spec.ParentRef, desired.Spec.ParentAdmission
	expected := desired.DeepCopy()
	expected.Spec = *spec
	return expected, nil
}

func materializedPlanSeal(ctx context.Context, repo *gogit.Repository, project *tidev1.Project, parent *tidev1.Stage, children []VerifiedPendingChild) (string, error) {
	raw, err := ReadGitManifest(ctx, repo, parent.Spec.Plan.ChildrenManifest, project.Spec.StageLimits)
	if err != nil {
		return "", err
	}
	bindings := make([]ChildBinding, len(children))
	for n, child := range children {
		bindings[n] = child.Binding
	}
	ref := tidev1.ScopeRef{Kind: kindStage, Name: parent.Name, UID: string(parent.UID)}
	if parent.Spec.Plan.ChildMode == childModeStages {
		manifest, err := DecodeStageProposalsWithLimits(raw, project.Spec.StageLimits, func(*StageProposal) error { return nil })
		if err != nil {
			return "", err
		}
		return MaterializationSeal(projectScope(project), ref, parent.Status.PendingRevision.Key, manifest, bindings)
	}
	manifest, err := DecodeTaskProposalsWithLimits(raw, project.Spec.StageLimits, func(*TaskProposal) error { return nil })
	if err != nil {
		return "", err
	}
	return MaterializationSeal(projectScope(project), ref, parent.Status.PendingRevision.Key, manifest, bindings)
}

func verifyMaterializedParent(inventory *ProjectInventory, parent *tidev1.Stage) error {
	expected, err := canonicalJSON([]any{parent.Spec, parent.Status.PendingRevision, parent.Status.AdmittedRevision})
	if err != nil {
		return err
	}
	for n := range inventory.Stages {
		current := &inventory.Stages[n]
		if current.UID != parent.UID {
			continue
		}
		actual, err := canonicalJSON([]any{current.Spec, current.Status.PendingRevision, current.Status.AdmittedRevision})
		if err != nil {
			return err
		}
		switch {
		case parent.ResourceVersion != "" && current.ResourceVersion != parent.ResourceVersion:
			return ObservationChanged("materialized parent differs from current observation")
		case current.ResourceVersion != parent.ResourceVersion || !bytes.Equal(expected, actual):
			return fmt.Errorf("materialized parent differs from current observation")
		}
		return nil
	}
	return fmt.Errorf("materialized parent is missing")
}
