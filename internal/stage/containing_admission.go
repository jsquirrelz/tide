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
	"context"
	"fmt"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// VerifyContainingAdmission verifies the sealed UID mapping at every containing level.
func VerifyContainingAdmission(ctx context.Context, reader client.Reader, repo *gogit.Repository, expected *tidev1.Stage) error {
	_, err := ReadContainingAdmission(ctx, reader, repo, expected)
	return err
}

// ContainingAdmission keeps the exact API observations used for the seal
// check together. A caller can use them for the rest of one read-only check.
// Never reuse them across a write, dispatch, or another validation callback.
type ContainingAdmission struct {
	Ancestry  *Ancestry
	Inventory *ProjectInventory
	Graph     *CurrentProjectGraph
}

// ReadContainingAdmission verifies immutable Git content and fences current
// Stage and Project versions. Holds, budget and dispatch checks remain separate.
func ReadContainingAdmission(ctx context.Context, reader client.Reader, repo *gogit.Repository, expected *tidev1.Stage) (*ContainingAdmission, error) {
	if repo == nil {
		return nil, fmt.Errorf("containing admission requires a Git repository")
	}
	ancestry, err := ReadAncestry(ctx, reader, expected)
	if err != nil {
		return nil, err
	}
	inventory, err := ReadProjectInventory(ctx, reader, ancestry.Project)
	if err != nil {
		return nil, err
	}
	graph, err := inventory.CurrentGraph()
	if err != nil {
		return nil, err
	}
	if err := verifyContainingAdmissionSnapshot(ctx, repo, ancestry, inventory, graph); err != nil {
		return nil, err
	}
	// A multi-object read is not atomic. Fence every current Stage used to
	// establish membership, and then the Project, before publishing observation.
	for n := range inventory.Stages {
		observed := &inventory.Stages[n]
		if _, used := graph.ResourceVersions[string(observed.UID)]; !used {
			continue
		}
		var fresh tidev1.Stage
		if err := reader.Get(ctx, client.ObjectKeyFromObject(observed), &fresh); err != nil {
			return nil, err
		}
		if err := FenceVersion("stage changed during containing admission verification", observed, &fresh, fresh.DeletionTimestamp.IsZero()); err != nil {
			return nil, err
		}
		if fresh.ResourceVersion != observed.ResourceVersion {
			return nil, fmt.Errorf("%w: Stage %s moved during containing admission verification", ErrInventoryVersionChanged, observed.Name)
		}
	}
	project := ancestry.Project
	var fresh tidev1.Project
	if err := reader.Get(ctx, client.ObjectKeyFromObject(project), &fresh); err != nil {
		return nil, err
	}
	if err := FenceVersion("project changed during containing admission verification", project, &fresh, fresh.DeletionTimestamp.IsZero()); err != nil {
		return nil, err
	}
	if fresh.ResourceVersion != project.ResourceVersion {
		return nil, fmt.Errorf("%w: Project moved during containing admission verification", ErrInventoryVersionChanged)
	}
	return &ContainingAdmission{Ancestry: ancestry, Inventory: inventory, Graph: graph}, nil
}

// One validation may share its ancestry and complete inventory between Stage
// and Task content checks. This helper reads immutable Git content and the
// supplied observations only. The caller must freshly fence every current
// object it uses before returning; no snapshot survives a validation boundary.
func verifyContainingAdmissionSnapshot(ctx context.Context, repo *gogit.Repository, ancestry *Ancestry, inventory *ProjectInventory, graph *CurrentProjectGraph) error {
	project := ancestry.Project
	manifest, err := verifyDefaultRootAdmission(ctx, repo, project)
	if err != nil {
		return err
	}
	layers := ancestry.PolicyLayers()
	record := project.Status.StageRootAdmission
	expected := ancestry.Stages[len(ancestry.Stages)-1]
	if graph.ResourceVersions[string(expected.UID)] != expected.ResourceVersion || expected.UID == "" || expected.ResourceVersion == "" {
		return fmt.Errorf("stage is not in the current containing revision")
	}
	if err := verifyContainingSeal(inventory, projectScope(project), record, manifest); err != nil {
		return err
	}
	for n, parent := range ancestry.Stages[:len(ancestry.Stages)-1] {
		if graph.ResourceVersions[string(parent.UID)] != parent.ResourceVersion {
			return ObservationChanged("ancestor changed during containing admission read")
		}
		resolved := ResolvePolicy(layers[:n+2]...)
		policyDigest, err := PolicyDigest(resolved)
		if err != nil {
			return err
		}
		if !AdmissionMatches(parent, policyDigest) || parent.Spec.Plan.ChildMode != childModeStages {
			return fmt.Errorf("containing Stage revision is not currently sealed")
		}
		raw, err := ReadGitManifest(ctx, repo, parent.Spec.Plan.ChildrenManifest, project.Spec.StageLimits)
		if err != nil {
			return err
		}
		// Decode transport shape here. The recorded seal attests the previously
		// admitted content; this observer does not re-run semantic admission.
		children, err := DecodeChildManifestWithLimits[StageProposal](raw, childModeStages, project.Spec.StageLimits, func(*StageProposal) error { return nil })
		if err != nil {
			return err
		}
		digest, err := ManifestPlanDigest(parent, children, resolved)
		if err != nil {
			return err
		}
		if digest != parent.Spec.Plan.Digest {
			return fmt.Errorf("containing Stage plan content changed")
		}
		if err := verifyContainingSeal(inventory, tidev1.ScopeRef{Kind: kindStage, Name: parent.Name, UID: string(parent.UID)}, parent.Status.AdmittedRevision, children); err != nil {
			return err
		}
	}
	return nil
}

func verifyDefaultRootAdmission(ctx context.Context, repo *gogit.Repository, project *tidev1.Project) (*ChildManifest[StageProposal], error) {
	manifest, err := readRootManifest(ctx, repo, project)
	if err != nil {
		return nil, err
	}
	policy := ResolvePolicy(PolicyLayer{Policy: project.Spec.StageDefaults})
	digest, err := RootManifestDigest(project, manifest, policy)
	if err != nil {
		return nil, err
	}
	policyDigest, err := PolicyDigest(policy)
	if err != nil {
		return nil, err
	}
	record := project.Status.StageRootAdmission
	if record == nil || record.AdmittedAt == nil || record.AdmittedAt.IsZero() || !validDigest(record.Seal) {
		return nil, fmt.Errorf("containing root admission is not sealed")
	}
	// Reuse the writer's exact root content and base-lineage checks,
	// without invoking its mutation or Lease path.
	root := project.DeepCopy()
	root.Status.StageRootPending = record.DeepCopy()
	root.Status.StageRootPending.Seal = ""
	root.Status.StageRootPending.AdmittedAt = nil
	if err := (RootIntentWriter{Repository: repo}).verifyPending(ctx, root, manifest, digest, policyDigest); err != nil {
		return nil, err
	}
	return manifest, nil
}

func verifyContainingSeal(inventory *ProjectInventory, parent tidev1.ScopeRef, record *tidev1.StageAdmissionRecord, manifest *ChildManifest[StageProposal]) error {
	var bindings []ChildBinding
	for _, child := range inventory.Stages {
		membership := child.Spec.ParentAdmission
		if child.Spec.ParentRef != parent || membership.Revision != record.Key.Revision || membership.PlanDigest != record.Key.PlanDigest {
			continue
		}
		revision := int64(1)
		if child.Spec.Plan != nil {
			revision = child.Spec.Plan.Revision
		}
		bindings = append(bindings, ChildBinding{ChildKey: membership.ChildKey, Scope: tidev1.ScopeRef{Kind: kindStage, Name: child.Name, UID: string(child.UID)}, Revision: revision})
	}
	seal, err := MaterializationSeal(projectScope(inventory.Project), parent, record.Key, manifest, bindings)
	if err != nil {
		return err
	}
	if seal != record.Seal {
		return fmt.Errorf("containing manifest child UID seal does not match")
	}
	return nil
}
