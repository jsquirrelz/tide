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
	"io"
	"reflect"
	"unicode/utf8"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// ReadPendingPlanChildren reconstructs a complete batch from pinned Git content.
// The caller must hold the Project Lease and validate current ancestry, graph,
// capabilities and capacity before using the result with PendingBatchMaterializer.
// This function never creates children or grants admission.
func ReadPendingPlanChildren(ctx context.Context, repo *gogit.Repository, project *tidev1.Project, scope *tidev1.Stage, policy ResolvedPolicy) ([]PendingChildProposal, error) {
	if repo == nil || project == nil || scope == nil || scope.Spec.Plan == nil || policy.Policy == nil || policy.Policy.Approval == nil || policy.Policy.Approval.Mode == nil {
		return nil, fmt.Errorf("pending plan requires repository, parent and resolved policy")
	}
	digest, err := PolicyDigest(policy)
	if err != nil {
		return nil, err
	}
	plan := scope.Spec.Plan
	expected := &tidev1.StageAdmissionRecord{Key: tidev1.StageRevisionKey{Revision: plan.Revision, PlanDigest: plan.Digest}, Artifact: plan.Artifact, Manifest: plan.ChildrenManifest, ManifestDigest: plan.ChildrenManifest.SHA256, EffectivePolicyDigest: digest, ChildMode: plan.ChildMode}
	if !reflect.DeepEqual(expected, scope.Status.PendingRevision) {
		return nil, fmt.Errorf("pending plan binding changed")
	}
	if err := validatePublicationIntent(expected); err != nil {
		return nil, err
	}
	if _, err := pendingParent(project, scope, expected.Key, plan.ChildMode); err != nil {
		return nil, err
	}
	if err := ValidatePolicy(policy.Policy); err != nil {
		return nil, err
	}
	if *policy.Policy.Approval.Mode == approvalModeRequired && !ApprovalMatches(scope, digest) {
		return nil, ErrApprovalRequired
	}
	if err := validatePlannerAcceptance(plan.Acceptance, plan.NoWork); err != nil {
		return nil, err
	}
	if plan.Artifact.Commit != plan.ChildrenManifest.Commit {
		return nil, fmt.Errorf("pending plan artifacts have different commits")
	}
	if _, err := ReadGitManifest(ctx, repo, plan.Artifact, nil); err != nil {
		return nil, err
	}
	raw, err := ReadGitManifest(ctx, repo, plan.ChildrenManifest, project.Spec.StageLimits)
	if err != nil {
		return nil, err
	}
	proposal := &PlannerProposal{Acceptance: plan.Acceptance, NoWork: plan.NoWork}
	var actual string
	switch plan.ChildMode {
	case childModeStages:
		proposal.Stages, err = DecodeStageProposalsWithLimits(raw, project.Spec.StageLimits, func(*StageProposal) error { return nil })
		if err == nil {
			actual, err = ManifestPlanDigest(scope, proposal.Stages, policy)
		}
	case childModeTasks:
		proposal.Tasks, err = DecodeTaskProposalsWithLimits(raw, project.Spec.StageLimits, func(*TaskProposal) error { return nil })
		if err == nil {
			actual, err = ManifestPlanDigest(scope, proposal.Tasks, policy)
		}
	default:
		return nil, fmt.Errorf("invalid pending child mode")
	}
	if err != nil {
		return nil, err
	}
	if actual != plan.Digest {
		return nil, fmt.Errorf("pending plan content digest changed")
	}
	if proposal.Tasks != nil {
		if err := checkPendingTaskPrompts(ctx, repo, plan.ChildrenManifest.Commit, proposal.Tasks); err != nil {
			return nil, err
		}
	}
	children, err := plannerGraphChildren(project, scope, proposal, raw)
	if err != nil {
		return nil, err
	}
	if (len(children) == 0) != (plan.NoWork != nil) {
		return nil, fmt.Errorf("pending empty outcome does not match no-work proposal")
	}
	return children, nil
}

func checkPendingTaskPrompts(ctx context.Context, repo *gogit.Repository, commit string, manifest *ChildManifest[TaskProposal]) error {
	for _, child := range manifest.Children {
		if _, err := readPinnedTaskPrompt(ctx, repo, commit, child.Spec.PromptPath); err != nil {
			return err
		}
	}
	return nil
}

func readPinnedTaskPrompt(ctx context.Context, repo *gogit.Repository, commit, path string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	obj, err := repo.CommitObject(plumbing.NewHash(commit))
	if err != nil {
		return nil, err
	}
	file, err := obj.File(path)
	if err != nil {
		return nil, err
	}
	if file.Size < 1 || file.Size > plannerTextMaxBytes {
		return nil, fmt.Errorf("invalid pending Task prompt size")
	}
	if !file.Mode.IsRegular() && file.Mode != filemode.Executable {
		return nil, fmt.Errorf("pending Task prompt must be a regular file")
	}
	reader, err := file.Reader()
	if err != nil {
		return nil, err
	}
	raw, readErr := io.ReadAll(io.LimitReader(reader, plannerTextMaxBytes+1))
	if err := errors.Join(readErr, reader.Close(), ctx.Err()); err != nil {
		return nil, err
	}
	if len(raw) > plannerTextMaxBytes || int64(len(raw)) != file.Size || !utf8.Valid(raw) {
		return nil, fmt.Errorf("invalid pending Task prompt content")
	}
	return raw, nil
}
