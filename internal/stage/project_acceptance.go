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
	"errors"
	"fmt"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var ErrProjectAcceptancePending = errors.New("root Stage independent acceptance is pending")

// ProjectAcceptance is a current observation of the complete authored root set.
// It grants no admission authority and creates no receipt or accounting entry.
type ProjectAcceptance struct {
	Roots []tidev1.StageArtifactRef
	// Commit is the integration commit the root outcomes checked: the checked
	// commit that contains every other root's. It is what delivery pushes,
	// even if the integration branch has since moved.
	Commit string
}

// ObserveAcceptedProject authenticates the root manifest and its complete UID
// seal, then verifies every root's current independent acceptance. Ready
// conditions, surviving children and empty inventories cannot establish success.
func ObserveAcceptedProject(ctx context.Context, reader client.Reader, repo *gogit.Repository, expected *tidev1.Project) (*ProjectAcceptance, error) {
	return ObserveNativeRead(ctx, repo, func(observed *gogit.Repository) (*ProjectAcceptance, error) {
		ctx, reads := withAcceptanceReads(ctx)
		inventory, err := ReadProjectInventory(ctx, reader, expected)
		if err != nil {
			return nil, err
		}
		project := inventory.Project
		if project.Status.Budget.PendingUsage != nil {
			return nil, fmt.Errorf("project acceptance requires cleared original accounting")
		}
		manifest, err := verifyDefaultRootAdmission(ctx, observed, project)
		if err != nil {
			return nil, err
		}
		graph, err := inventory.CurrentGraph()
		if err != nil {
			return nil, err
		}
		if err := verifyContainingSeal(inventory, projectScope(project), project.Status.StageRootAdmission, manifest); err != nil {
			return nil, err
		}
		result := &ProjectAcceptance{Roots: make([]tidev1.StageArtifactRef, 0, len(manifest.Children))}
		for _, child := range manifest.Children {
			var root *tidev1.Stage
			for n := range inventory.Stages {
				scope := &inventory.Stages[n]
				if scope.Spec.ParentRef == projectScope(project) && scope.Spec.ParentAdmission.ChildKey == child.ChildKey && graph.ResourceVersions[string(scope.UID)] == scope.ResourceVersion {
					if root != nil {
						return nil, fmt.Errorf("project acceptance root identity is ambiguous")
					}
					root = scope
				}
			}
			if root == nil {
				return nil, fmt.Errorf("project acceptance requires every authored root")
			}
			if err := VerifyContainingAdmission(ctx, reader, observed, root); err != nil {
				return nil, err
			}
			e := root.Status.VerificationExecution
			if e == nil || e.State != plannerCompleted || !e.Settled || e.Output == nil {
				return nil, ErrProjectAcceptancePending
			}
			ref, record, err := VerifyAcceptedStage(ctx, reader, observed, root)
			// A settled outcome that did not accept (a repairable or blocked
			// verdict) retains no receipt; the root has not been accepted yet.
			if errors.Is(err, ErrStageAcceptanceMissing) {
				return nil, ErrProjectAcceptancePending
			}
			if err != nil {
				return nil, err
			}
			result.Roots = append(result.Roots, *ref)
			if result.Commit, err = latestCheckedCommit(ctx, observed, result.Commit, record.CheckedCommit); err != nil {
				return nil, err
			}
			if err := reads.observeCurrent(root); err != nil {
				return nil, err
			}
		}
		if err := reads.observeCurrent(project); err != nil {
			return nil, err
		}
		if err := fenceAcceptedObjects(ctx, reader); err != nil {
			return nil, err
		}
		return result, nil
	})
}

// latestCheckedCommit returns whichever of two root checked commits contains
// the other. Roots share one integration branch, so diverged checks are not
// one accepted result and fail closed.
func latestCheckedCommit(ctx context.Context, repo *gogit.Repository, current, next string) (string, error) {
	if current == "" || current == next {
		return next, nil
	}
	if contains, err := commitContains(ctx, repo, next, current); err != nil || contains {
		return next, err
	}
	if contains, err := commitContains(ctx, repo, current, next); err != nil || contains {
		return current, err
	}
	return "", fmt.Errorf("project acceptance root checks diverge: %s and %s", current, next)
}
