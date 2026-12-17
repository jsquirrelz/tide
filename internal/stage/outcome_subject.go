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
	"reflect"
	"sort"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// OutcomeChild pins independently accepted direct-child work. A child condition,
// executor output or completed planner cannot substitute for this receipt.
type OutcomeChild struct {
	Tidepool         *TidepoolDecision       `json:"tidepool,omitempty"`
	Binding          ChildBinding            `json:"binding"`
	Acceptance       tidev1.StageArtifactRef `json:"acceptance"`
	IntegratedCommit string                  `json:"integratedCommit"`
}

// OutcomeEvidence retains exact authored check/context bytes with provenance.
// Reading these bytes does not prove that their asserted outcome is accepted.
type OutcomeEvidence struct {
	Artifact tidev1.StageArtifactRef `json:"artifact"`
	Bytes    []byte                  `json:"bytes"`
}

// OutcomeSubject is the credential-free subject of an independent Stage check.
// It grants no Stage acceptance, intent, reservation or Job authority. A caller
// preparing new work must hold the original Project Lease and repeat all gates.
// Scope excludes display title, as does the existing planner input contract.
type OutcomeSubject struct {
	Version     int                         `json:"version"`
	Namespace   string                      `json:"namespace"`
	Stage       tidev1.ScopeRef             `json:"stage"`
	Ancestry    []TaskInputAncestor         `json:"ancestry"`
	Scope       PlannerScopeInput           `json:"scope"`
	Replacement *tidev1.StageArtifactRef    `json:"replacement,omitempty"`
	Admission   tidev1.StageAdmissionRecord `json:"admission"`
	Policy      ResolvedPolicy              `json:"policy"`
	Branch      string                      `json:"branch"`
	BaseCommit  string                      `json:"baseCommit"`
	Children    []OutcomeChild              `json:"children"`
	Evidence    []OutcomeEvidence           `json:"evidence"`
}

// ReadOutcomeSubject verifies the complete current sealed batch and exact
// immutable child acceptance before selecting the Project integration tip for
// an independent outcome check. Empty work requires the authored no-work
// contract and readable pinned evidence, and still requires that later check.
func ReadOutcomeSubject(ctx context.Context, reader client.Reader, repo *gogit.Repository, scope *tidev1.Stage) (*OutcomeSubject, error) {
	return observeCurrentRead(ctx, reader, func(current client.Reader) (*OutcomeSubject, error) {
		return observeNativeRead(ctx, repo, func(observed *gogit.Repository) (*OutcomeSubject, error) {
			return readObservedOutcomeSubject(ctx, current, observed, scope)
		})
	})
}

// projectIntegrationBranch authenticates a direct integration tip descending
// from the initialized Project. A detached proposal alone cannot move the tip.
func projectIntegrationBranch(ctx context.Context, repo *gogit.Repository, project *tidev1.Project) (*plumbing.Reference, error) {
	branchName := plumbing.NewBranchReferenceName(project.Status.Git.BranchName)
	if project.Status.Git.BranchName == "" || branchName.Validate() != nil {
		return nil, fmt.Errorf("project integration branch is invalid")
	}
	branch, err := repo.Reference(branchName, false)
	if err != nil || branch.Type() != plumbing.HashReference {
		return nil, fmt.Errorf("project integration branch is unavailable or indirect")
	}
	base := branch.Hash().String()
	if err := requireCommitContains(ctx, repo, base, project.Status.Git.BaseSHA); err != nil {
		return nil, err
	}
	return branch, nil
}

func readObservedOutcomeSubject(ctx context.Context, reader client.Reader, repo *gogit.Repository, scope *tidev1.Stage) (*OutcomeSubject, error) {
	ctx, _ = withAcceptanceReads(ctx)
	if reader == nil || repo == nil || scope == nil || scope.UID == "" || scope.ResourceVersion == "" || scope.Status.AdmittedRevision == nil || scope.Spec.Plan == nil {
		return nil, fmt.Errorf("stage outcome requires authoritative identity and a sealed plan revision")
	}
	ancestry, err := ReadAncestry(ctx, reader, scope)
	if err != nil {
		return nil, err
	}
	if err := CheckAncestryExecutionHolds(ancestry); err != nil {
		return nil, err
	}
	seal, children, err := VerifyStageMaterialization(ctx, reader, repo, scope)
	if err != nil {
		return nil, err
	}
	if seal != scope.Status.AdmittedRevision.Seal {
		return nil, fmt.Errorf("stage outcome materialization seal changed")
	}
	project := ancestry.Project
	branch, err := projectIntegrationBranch(ctx, repo, project)
	if err != nil {
		return nil, err
	}
	base := branch.Hash().String()
	subject := &OutcomeSubject{Version: 1, Namespace: scope.Namespace,
		Stage: tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}, Scope: plannerScopeInput(scope),
		Admission: *scope.Status.AdmittedRevision.DeepCopy(), Policy: ResolvePolicy(ancestry.PolicyLayers()...),
		Branch: project.Status.Git.BranchName, BaseCommit: base, Children: make([]OutcomeChild, 0, len(children))}
	// A Project-supplied plan has no planner receipt. Re-read its authorizing
	// manifest before creating fresh work and pin any reviewed replacement.
	if scope.Spec.Plan.Artifact.SourceUID == string(project.UID) {
		if _, err := ReadSuppliedPlan(ctx, repo, ancestry); err != nil {
			return nil, err
		}
		if req := scope.Spec.Rescope; req != nil {
			if !completedRescope(scope) {
				return nil, fmt.Errorf("stage outcome requires completed rescope evidence")
			}
			subject.Replacement = req.Replacement.DeepCopy()
		}
	}
	objects := []client.Object{project}
	for _, parent := range ancestry.Stages {
		objects = append(objects, parent)
		subject.Ancestry = append(subject.Ancestry, TaskInputAncestor{Stage: tidev1.ScopeRef{Kind: kindStage, Name: parent.Name, UID: string(parent.UID)}, Parent: parent.Spec.ParentRef})
	}
	var childObjects []client.Object
	subject.Children, childObjects, err = readOutcomeChildren(ctx, reader, repo, scope, base, children)
	if err != nil {
		return nil, err
	}
	objects = append(objects, childObjects...)
	subject.Evidence, err = readOutcomeEvidence(ctx, repo, subject, ancestry)
	if err != nil {
		return nil, err
	}
	sort.Slice(subject.Children, func(i, j int) bool {
		return subject.Children[i].Binding.ChildKey < subject.Children[j].Binding.ChildKey
	})
	if err := validateOutcomeSubject(subject); err != nil {
		return nil, err
	}
	raw, err := canonicalJSON(subject)
	if err != nil {
		return nil, err
	}
	if len(raw) > plannerInputMaxBytes {
		return nil, fmt.Errorf("stage outcome subject exceeds bounded input format")
	}
	if err := fenceOutcomeSubject(ctx, reader, repo, objects, branch); err != nil {
		return nil, err
	}
	return subject, nil
}

func fenceOutcomeSubject(ctx context.Context, reader client.Reader, repo *gogit.Repository, objects []client.Object, branch *plumbing.Reference) error {
	_, reads := withAcceptanceReads(ctx)
	for _, observed := range objects {
		if err := reads.observeCurrent(observed); err != nil {
			return err
		}
	}
	if err := fenceAcceptedObjects(ctx, reader); err != nil {
		return err
	}
	currentBranch, err := repo.Reference(branch.Name(), false)
	if err != nil || currentBranch.Type() != plumbing.HashReference || currentBranch.Hash() != branch.Hash() {
		return fmt.Errorf("stage outcome integration branch changed during observation")
	}
	return nil
}

func readOutcomeChildren(ctx context.Context, reader client.Reader, repo *gogit.Repository, scope *tidev1.Stage, base string, children []VerifiedPendingChild) ([]OutcomeChild, []client.Object, error) {
	accepted := make([]OutcomeChild, 0, len(children))
	objects := make([]client.Object, 0, len(children))
	for _, child := range children {
		if child.Binding.Scope.Kind == kindStage {
			acceptedChild, object, err := readOutcomeStageChild(ctx, reader, repo, scope, base, child)
			if err != nil {
				return nil, nil, err
			}
			accepted = append(accepted, *acceptedChild)
			objects = append(objects, object)
			continue
		}
		var task tidev1.Task
		if err := reader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: child.Binding.Scope.Name}, &task); err != nil {
			return nil, nil, err
		}
		if string(task.UID) != child.Binding.Scope.UID || task.ResourceVersion != child.ResourceVersion {
			return nil, nil, fmt.Errorf("stage outcome child changed after materialization verification")
		}
		// Fence every physical Task. A complete election contributes one
		// independently accepted result to the Stage and preserves every vote.
		if task.Labels[owner.LabelTidepoolRole] == tidepoolSiblingRole {
			objects = append(objects, &task)
			continue
		}
		var decision *TidepoolDecision
		if task.Spec.Tidepool != nil {
			reducer := task.DeepCopy()
			objects = append(objects, reducer)
			var err error
			decision, err = ReadTidepoolQuorum(ctx, reader, repo, reducer)
			if err != nil {
				return nil, nil, err
			}
			task = tidev1.Task{}
			if err := reader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: decision.Winner.Name}, &task); err != nil {
				return nil, nil, err
			}
			if string(task.UID) != decision.Winner.UID || task.Spec.StageRef == nil {
				return nil, nil, fmt.Errorf("outcome Tidepool winner changed")
			}
			child.Binding.Scope = decision.Winner
			child.Binding.ChildKey = task.Spec.StageRef.ChildKey
		}
		ref, acceptance, err := ObserveAcceptedTask(ctx, reader, repo, &task)
		if err != nil {
			return nil, nil, fmt.Errorf("stage outcome child %s UID %s revision %d: %w", task.Name, task.UID, child.Binding.Revision, err)
		}
		if err := requireCommitContains(ctx, repo, base, acceptance.Integration.IntegratedCommit); err != nil {
			return nil, nil, err
		}
		if !reflect.DeepEqual(decision, acceptance.Tidepool) {
			return nil, nil, fmt.Errorf("outcome Tidepool decision changed")
		}
		accepted = append(accepted, OutcomeChild{Tidepool: decision, Binding: child.Binding, Acceptance: *ref, IntegratedCommit: acceptance.Integration.IntegratedCommit})
		objects = append(objects, &task)
	}
	return accepted, objects, nil
}

func readOutcomeStageChild(ctx context.Context, reader client.Reader, repo *gogit.Repository, scope *tidev1.Stage, base string, child VerifiedPendingChild) (*OutcomeChild, *tidev1.Stage, error) {
	var target tidev1.Stage
	if err := reader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: child.Binding.Scope.Name}, &target); err != nil {
		return nil, nil, err
	}
	if string(target.UID) != child.Binding.Scope.UID || target.ResourceVersion != child.ResourceVersion || target.Spec.Plan == nil || target.Spec.Plan.Revision != child.Binding.Revision {
		return nil, nil, fmt.Errorf("stage outcome nested child changed after materialization verification")
	}
	ref, acceptance, err := VerifyAcceptedStage(ctx, reader, repo, &target)
	if err != nil {
		return nil, nil, fmt.Errorf("stage outcome child %s UID %s revision %d: %w", target.Name, target.UID, child.Binding.Revision, err)
	}
	if err := requireCommitContains(ctx, repo, base, acceptance.CheckedCommit); err != nil {
		return nil, nil, err
	}
	return &OutcomeChild{Binding: child.Binding, Acceptance: *ref, IntegratedCommit: acceptance.CheckedCommit}, &target, nil
}

func readOutcomeEvidence(ctx context.Context, repo *gogit.Repository, subject *OutcomeSubject, ancestry *Ancestry) ([]OutcomeEvidence, error) {
	allowed := map[string]bool{string(ancestry.Project.UID): true}
	for _, scope := range ancestry.Stages {
		allowed[string(scope.UID)] = true
	}
	for _, child := range subject.Children {
		allowed[child.Binding.Scope.UID] = true
	}
	refs := append([]tidev1.StageArtifactRef{}, subject.Scope.ContextRefs...)
	for _, criterion := range subject.Scope.PriorPlan.Acceptance {
		refs = append(refs, criterion.CheckRefs...)
	}
	if noWork := subject.Scope.PriorPlan.NoWork; noWork != nil {
		refs = append(refs, noWork.EvidenceRefs...)
	}
	seen := make(map[tidev1.StageArtifactRef]bool)
	evidence := make([]OutcomeEvidence, 0, len(refs))
	total := 0
	for _, ref := range refs {
		if !allowed[ref.SourceUID] {
			return nil, fmt.Errorf("stage outcome evidence source UID %s is outside its verified subject", ref.SourceUID)
		}
		if seen[ref] {
			continue
		}
		seen[ref] = true
		data, err := ReadRetainedArtifact(ctx, repo, ref)
		if err != nil {
			return nil, fmt.Errorf("stage outcome pinned evidence: %w", err)
		}
		total += len(data)
		if total > plannerInputMaxBytes/2 {
			return nil, fmt.Errorf("stage outcome evidence exceeds aggregate byte bound")
		}
		evidence = append(evidence, OutcomeEvidence{Artifact: ref, Bytes: data})
	}
	return evidence, nil
}
