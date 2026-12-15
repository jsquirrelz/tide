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
	"crypto/sha256"
	"fmt"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// ReadPlannerInputArtifact authenticates the exact retained snapshot and base
// lineage without requiring live ancestors. Missing historical ancestry never
// authorizes cost attribution, although version 1 inputs remain readable.
func ReadPlannerInputArtifact(ctx context.Context, repo *gogit.Repository, owner tidev1.ScopeRef, ref tidev1.StageArtifactRef) (*PlannerInput, error) {
	if repo == nil || owner.Kind != kindStage || !validBoundScope(owner) || ref.SourceUID != owner.UID || ref.Path != plannerInputPath || ref.ExecutionID != "" {
		return nil, fmt.Errorf("invalid Stage planner input artifact binding")
	}
	raw, err := readGitArtifact(ctx, repo, ref, plannerInputMaxBytes)
	if err != nil {
		return nil, err
	}
	input, err := DecodePlannerInput(raw)
	if err != nil {
		return nil, err
	}
	if input.Stage != owner {
		return nil, fmt.Errorf("stored Stage planner input owner changed")
	}
	commit, err := repo.CommitObject(plumbing.NewHash(ref.Commit))
	if err != nil {
		return nil, err
	}
	tree, err := commit.Tree()
	if err != nil {
		return nil, err
	}
	if len(commit.ParentHashes) != 1 || commit.ParentHashes[0].String() != input.BaseCommit || len(tree.Entries) != 1 || tree.Entries[0].Name != plannerInputPath || tree.Entries[0].Mode != filemode.Regular {
		return nil, fmt.Errorf("stage planner input tree or base lineage changed")
	}
	name := plumbing.ReferenceName(fmt.Sprintf("refs/tide/stage-inputs/%x/%s", sha256.Sum256([]byte(owner.UID)), ref.Commit))
	retained, err := repo.Reference(name, false)
	if err != nil {
		return nil, err
	}
	if retained.Type() != plumbing.HashReference || retained.Hash() != commit.Hash {
		return nil, fmt.Errorf("stage planner input retention is indirect or changed")
	}
	return input, ctx.Err()
}

func plannerInputStage(input *PlannerInput) *tidev1.Stage {
	return &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Namespace: input.Namespace, Name: input.Stage.Name, UID: types.UID(input.Stage.UID)}, Spec: tidev1.StageSpec{ProjectRef: input.Scope.ProjectRef, ParentRef: input.Scope.ParentRef, ParentAdmission: input.Scope.ParentAdmission}}
}

// ReadPlannerExecutionInput checks original immutable ownership and the
// deterministic attempt identity. Mutable desired plan/goal changes do not
// erase an original financial obligation or its retained evidence.
func ReadPlannerExecutionInput(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage) (*PlannerInput, error) {
	if scope == nil || scope.Status.PlannerExecution == nil {
		return nil, fmt.Errorf("stage planner input requires its original receipt")
	}
	e := scope.Status.PlannerExecution
	input, err := ReadPlannerInputArtifact(ctx, repo, tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}, e.Input)
	if err != nil {
		return nil, err
	}
	if scope.Namespace != input.Namespace || scope.Spec.ProjectRef != input.Scope.ProjectRef || scope.Spec.ParentRef != input.Scope.ParentRef || scope.Spec.ParentAdmission != input.Scope.ParentAdmission {
		return nil, fmt.Errorf("stage planner original ownership changed")
	}
	if _, err := input.Envelope(e); err != nil {
		return nil, err
	}
	return input, nil
}
