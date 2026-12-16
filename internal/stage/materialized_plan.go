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
	"fmt"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// VerifyStageMaterialization reads the complete pinned batch and recomputes its
// seal, before or after admission. It never writes or reopens a revision. The
// caller still owns capability checks, holds and exclusive admission ownership.
func VerifyStageMaterialization(ctx context.Context, reader client.Reader, repo *gogit.Repository, parent *tidev1.Stage) (string, []VerifiedPendingChild, error) {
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
		if graph.ResourceVersions[string(scope.UID)] != scope.ResourceVersion {
			return "", nil, fmt.Errorf("materialization ancestor changed")
		}
	}
	if err := inventory.checkPlannerGraphBatch(parent, proposals); err != nil {
		return "", nil, err
	}
	children, tasks, err := verifyMaterializedMembers(inventory, parent, proposals)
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

func verifyMaterializedMembers(inventory *ProjectInventory, parent *tidev1.Stage, proposals []PendingChildProposal) ([]VerifiedPendingChild, map[string]*tidev1.Task, error) {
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
		comparable := current.DeepCopyObject().(client.Object)
		if desired, ok := proposal.Pending.(*tidev1.Stage); ok && desired.Spec.Plan == nil && parent.Status.AdmittedRevision != nil {
			comparable.(*tidev1.Stage).Spec.Plan = nil // Its own plan is not parent-authored material.
		}
		if err := matchPendingChild(proposal.Pending, comparable); err != nil {
			return nil, nil, err
		}
		binding.Scope.UID = string(current.GetUID())
		bindings[n] = binding
		children[n] = VerifiedPendingChild{Binding: binding, ResourceVersion: current.GetResourceVersion()}
		if task, ok := current.(*tidev1.Task); ok {
			tasks[task.Name] = task
		}
	}
	for n, proposal := range proposals {
		planning, err := ResolvePrerequisites(bindings[n].Scope, proposal.Planning, bindings, false)
		if err != nil {
			return nil, nil, err
		}
		execution, err := ResolvePrerequisites(bindings[n].Scope, proposal.Execution, bindings, true)
		if err != nil {
			return nil, nil, err
		}
		current := observed[bindings[n].Scope.Kind+"/"+bindings[n].Scope.Name]
		if !pendingDependenciesEqual(current, planning, execution) {
			return nil, nil, fmt.Errorf("materialized dependencies changed")
		}
	}
	return children, tasks, nil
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
		if current.ResourceVersion != parent.ResourceVersion || !bytes.Equal(expected, actual) {
			return fmt.Errorf("materialized parent differs from current observation")
		}
		return nil
	}
	return fmt.Errorf("materialized parent is missing")
}
