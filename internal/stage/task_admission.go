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

// VerifyTaskContainingAdmission checks the complete sealed Task batch and all
// containing Stage seals. It grants no dispatch authority: current approval,
// holds, prerequisite evidence, capabilities and reservations are separate gates.
func VerifyTaskContainingAdmission(ctx context.Context, reader client.Reader, repo *gogit.Repository, expected *tidev1.Task) error {
	_, _, err := readTaskAdmission(ctx, reader, repo, expected)
	return err
}

// The inventory and ancestry belong to one read-only validation. Both
// membership and capacity must use the same Task and ancestor versions.
func readTaskAdmission(ctx context.Context, reader client.Reader, repo *gogit.Repository, expected *tidev1.Task) (*Ancestry, *ProjectInventory, error) {
	if expected == nil || expected.UID == "" || expected.ResourceVersion == "" || repo == nil {
		return nil, nil, fmt.Errorf("task admission requires observed identity and repository")
	}
	ancestry, err := ReadTaskAncestry(ctx, reader, expected)
	if err != nil {
		return nil, nil, err
	}
	inventory, err := ReadProjectInventory(ctx, reader, ancestry.Project)
	if err != nil {
		return nil, nil, err
	}
	if err := verifyTaskAdmissionWithAncestry(ctx, reader, repo, expected, ancestry, inventory); err != nil {
		return nil, nil, err
	}
	return ancestry, inventory, nil
}

func verifyTaskAdmissionWithAncestry(ctx context.Context, reader client.Reader, repo *gogit.Repository, expected *tidev1.Task, ancestry *Ancestry, inventory *ProjectInventory) error {
	graph, err := inventory.CurrentGraph()
	if err != nil {
		return err
	}
	parent := ancestry.Stages[len(ancestry.Stages)-1]
	if err := verifyContainingAdmissionSnapshot(ctx, repo, ancestry, inventory, graph); err != nil {
		return err
	}
	policy := ResolvePolicy(ancestry.PolicyLayers()...)
	digest, err := PolicyDigest(policy)
	if err != nil {
		return err
	}
	if !AdmissionMatches(parent, digest) {
		return fmt.Errorf("task parent revision is not currently sealed")
	}
	plan := parent.Spec.Plan
	if _, err := ReadGitManifest(ctx, repo, plan.Artifact, nil); err != nil {
		return err
	}
	raw, err := ReadGitManifest(ctx, repo, plan.ChildrenManifest, ancestry.Project.Spec.StageLimits)
	if err != nil {
		return err
	}
	manifest, err := DecodeTaskProposalsWithLimits(raw, ancestry.Project.Spec.StageLimits, func(*TaskProposal) error { return nil })
	if err != nil {
		return err
	}
	actual, err := ManifestPlanDigest(parent, manifest, policy)
	if err != nil {
		return err
	}
	if actual != plan.Digest {
		return fmt.Errorf("task parent plan content changed")
	}
	if err := checkPendingTaskPrompts(ctx, repo, plan.ChildrenManifest.Commit, manifest); err != nil {
		return err
	}
	for _, scope := range ancestry.Stages {
		if graph.ResourceVersions[string(scope.UID)] != scope.ResourceVersion {
			return fmt.Errorf("task ancestor changed during verification")
		}
	}
	if graph.ResourceVersions[string(expected.UID)] != expected.ResourceVersion {
		return fmt.Errorf("task is not in the current admitted revision")
	}
	members, err := verifyTaskManifestMembers(inventory, parent, manifest, expected)
	if err != nil {
		return err
	}
	return fenceTaskAdmission(ctx, reader, inventory, graph, members)
}

func verifyTaskManifestMembers(inventory *ProjectInventory, parent *tidev1.Stage, manifest *ChildManifest[TaskProposal], expected *tidev1.Task) (map[string]*tidev1.Task, error) {
	parentRef := tidev1.ScopeRef{Kind: kindStage, Name: parent.Name, UID: string(parent.UID)}
	record := parent.Status.AdmittedRevision
	members := make(map[string]*tidev1.Task)
	bindings := make([]ChildBinding, 0)
	for n := range inventory.Tasks {
		task := &inventory.Tasks[n]
		ref := task.Spec.StageRef
		if ref.UID != string(parent.UID) || ref.Revision != record.Key.Revision || ref.PlanDigest != record.Key.PlanDigest {
			continue
		}
		if members[ref.ChildKey] != nil {
			return nil, fmt.Errorf("duplicate admitted Task child key")
		}
		members[ref.ChildKey] = task
		bindings = append(bindings, ChildBinding{ChildKey: ref.ChildKey, Scope: tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, Revision: ref.Revision})
		if task.UID == expected.UID {
			currentSpec, err := canonicalJSON(task.Spec)
			if err != nil {
				return nil, err
			}
			expectedSpec, err := canonicalJSON(expected.Spec)
			if err != nil {
				return nil, err
			}
			if !bytes.Equal(currentSpec, expectedSpec) || !sameTidepoolLabels(task, expected) {
				return nil, fmt.Errorf("task content differs from current observation")
			}
		}
	}
	seal, err := MaterializationSeal(projectScope(inventory.Project), parentRef, record.Key, manifest, bindings)
	if err != nil {
		return nil, err
	}
	if seal != record.Seal {
		return nil, fmt.Errorf("task manifest child UID seal does not match")
	}
	// Reconstruct authored material without reopening the real admission.
	proposalParent := parent.DeepCopy()
	proposalParent.Status.AdmittedRevision = nil
	batch, err := pendingTaskBatch(inventory.Project, proposalParent, record.Key, manifest)
	if err != nil {
		return nil, err
	}
	for _, child := range batch {
		desired := child.Pending.(*tidev1.Task)
		observed := members[desired.Spec.StageRef.ChildKey]
		if err := matchPendingChild(desired, observed); err != nil {
			return nil, err
		}
		owner := tidev1.ScopeRef{Kind: kindTask, Name: observed.Name, UID: string(observed.UID)}
		dependencies, err := ResolvePrerequisites(owner, child.Execution, bindings, true)
		if err != nil {
			return nil, err
		}
		planning, err := ResolvePrerequisites(owner, nil, bindings, false)
		if err != nil {
			return nil, err
		}
		if !pendingDependenciesEqual(observed, planning, dependencies) {
			return nil, fmt.Errorf("admitted Task dependencies differ from manifest")
		}
	}
	return members, nil
}

func fenceTaskAdmission(ctx context.Context, reader client.Reader, inventory *ProjectInventory, graph *CurrentProjectGraph, members map[string]*tidev1.Task) error {
	// Fence all current ancestors and siblings after content reads. These are
	// observations, not a cross-object transaction or a durable authorization.
	objects := []client.Object{inventory.Project}
	for n := range inventory.Stages {
		if graph.ResourceVersions[string(inventory.Stages[n].UID)] != "" {
			objects = append(objects, &inventory.Stages[n])
		}
	}
	for _, task := range members {
		objects = append(objects, task)
	}
	for _, observed := range objects {
		fresh := observed.DeepCopyObject().(client.Object)
		if err := reader.Get(ctx, client.ObjectKeyFromObject(observed), fresh); err != nil {
			return err
		}
		if fresh.GetUID() != observed.GetUID() || fresh.GetResourceVersion() != observed.GetResourceVersion() || !fresh.GetDeletionTimestamp().IsZero() {
			return fmt.Errorf("task containing admission changed during verification")
		}
	}
	return nil
}
