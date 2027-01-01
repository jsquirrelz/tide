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
	proposal, raw, err := readPlanContent(ctx, repo, project, scope, policy)
	if err != nil {
		return nil, err
	}
	children, err := plannerGraphChildren(project, scope, proposal, raw)
	if err != nil {
		return nil, err
	}
	return children, nil
}

func readPlanContent(ctx context.Context, repo *gogit.Repository, project *tidev1.Project, scope *tidev1.Stage, policy ResolvedPolicy) (*PlannerProposal, []byte, error) {
	plan := scope.Spec.Plan
	if err := validatePlannerAcceptance(plan.Acceptance, plan.NoWork); err != nil {
		return nil, nil, err
	}
	if plan.Artifact.Commit != plan.ChildrenManifest.Commit {
		return nil, nil, fmt.Errorf("pending plan artifacts have different commits")
	}
	if _, err := ReadGitManifest(ctx, repo, plan.Artifact, nil); err != nil {
		return nil, nil, err
	}
	raw, err := ReadGitManifest(ctx, repo, plan.ChildrenManifest, project.Spec.StageLimits)
	if err != nil {
		return nil, nil, err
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
		return nil, nil, fmt.Errorf("invalid pending child mode")
	}
	if err != nil {
		return nil, nil, err
	}
	empty := proposal.Tasks != nil && len(proposal.Tasks.Children) == 0 || proposal.Stages != nil && len(proposal.Stages.Children) == 0
	if empty != (plan.NoWork != nil) {
		return nil, nil, fmt.Errorf("pending empty outcome does not match no-work proposal")
	}
	if actual != plan.Digest {
		return nil, nil, fmt.Errorf("pending plan content digest changed")
	}
	if err := validateCheckOwners(ctx, repo, plan, proposal.Tasks); err != nil {
		return nil, nil, err
	}
	if proposal.Tasks != nil {
		if err := checkDraftSelections(ctx, repo, scope, proposal.Tasks); err != nil {
			return nil, nil, err
		}
		if err := checkPendingTaskPrompts(ctx, repo, plan.ChildrenManifest.Commit, proposal.Tasks); err != nil {
			return nil, nil, err
		}
	}

	return proposal, raw, nil
}

// VerifySuppliedPlanLineage binds Project-authored plan files to the history
// of the manifest naming them. A Git commit cannot embed its own hash.
// Content, policy and parent admission are checked separately.
func VerifySuppliedPlanLineage(ctx context.Context, repo *gogit.Repository, project *tidev1.Project, manifest string, plan *tidev1.StagePlanBinding) error {
	if project == nil {
		return fmt.Errorf("supplied plan requires a Project")
	}
	return verifySuppliedLineage(ctx, repo, string(project.UID), project.Status.Git.BaseSHA, manifest, plan)
}

func verifySuppliedLineage(ctx context.Context, repo *gogit.Repository, projectUID, base, manifest string, plan *tidev1.StagePlanBinding) error {
	if err := checkSuppliedFiles(projectUID, plan); err != nil {
		return err
	}
	if manifest != base {
		if err := requireCommitContains(ctx, repo, base, manifest); err != nil {
			return err
		}
	}
	return requireCommitContains(ctx, repo, manifest, plan.Artifact.Commit)
}

func checkSuppliedFiles(projectUID string, plan *tidev1.StagePlanBinding) error {
	if projectUID == "" || plan == nil || plan.Artifact.Commit != plan.ChildrenManifest.Commit {
		return fmt.Errorf("supplied plan requires a Project and a single plan commit")
	}
	for _, ref := range []tidev1.StageArtifactRef{plan.Artifact, plan.ChildrenManifest} {
		if ref.SourceUID != projectUID || ref.ExecutionID != "" {
			return fmt.Errorf("supplied plan requires Project-authored files")
		}
	}
	return nil
}

// VerifyPlanOwner authenticates who wrote a plan of the chain's last Stage. A
// planner's files belong to that Stage and name one run. A supplied plan's files
// belong to the Project and name no run, and the reviewed proposal or manifest
// that supplied them has to carry this exact plan. The caller checks content and
// policy separately. This grants no approval or admission.
func VerifyPlanOwner(ctx context.Context, repo *gogit.Repository, chain *Ancestry, plan *tidev1.StagePlanBinding) error {
	if repo == nil || chain == nil || chain.Project == nil || len(chain.Stages) == 0 || plan == nil {
		return fmt.Errorf("plan ownership requires a Stage, its Project and a plan")
	}
	if plan.Artifact.ExecutionID == "" {
		return verifySuppliedPlan(ctx, repo, chain, plan)
	}
	owner := string(chain.Stages[len(chain.Stages)-1].UID)
	for _, ref := range []tidev1.StageArtifactRef{plan.Artifact, plan.ChildrenManifest} {
		if owner == "" || ref.SourceUID != owner || ref.ExecutionID != plan.Artifact.ExecutionID || ref.Commit != plan.Artifact.Commit {
			return fmt.Errorf("planner's plan requires files of its own Stage from one planner run")
		}
	}
	return nil
}

// verifySuppliedPlan reads the reviewed source of a supplied plan: the rescope
// that introduced its revision, or else the containing manifest.
func verifySuppliedPlan(ctx context.Context, repo *gogit.Repository, chain *Ancestry, plan *tidev1.StagePlanBinding) error {
	if err := checkSuppliedFiles(string(chain.Project.UID), plan); err != nil {
		return err
	}
	history := chain.Stages[len(chain.Stages)-1].Status.Superseded
	for n := range history {
		request := &history[n].Request
		if request.ToRevision != plan.Revision {
			continue
		}
		reviewed, err := readReviewedReplacement(ctx, repo, chain.Project, request)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(reviewed.Plan, plan) {
			return fmt.Errorf("supplied plan differs from the reviewed replacement")
		}
		return nil
	}
	return verifyInitialPlan(ctx, repo, chain, plan)
}

// VerifySuppliedEvidence checks the immutable file at both ends. A supplied
// plan cannot name its own future Project base commit. Its earlier evidence
// must precede the plan and still have the same path and bytes at that base.
func VerifySuppliedEvidence(ctx context.Context, repo *gogit.Repository, project *tidev1.Project, manifest string, ref tidev1.StageArtifactRef) error {
	if project == nil || project.UID == "" || ref.SourceUID != string(project.UID) || ref.ExecutionID != "" {
		return fmt.Errorf("supplied evidence requires a Project-authored file")
	}
	if err := requireCommitContains(ctx, repo, project.Status.Git.BaseSHA, manifest); err != nil {
		return err
	}
	if err := requireCommitContains(ctx, repo, manifest, ref.Commit); err != nil {
		return err
	}
	if _, err := ReadGitManifest(ctx, repo, ref, project.Spec.StageLimits); err != nil {
		return err
	}
	ref.Commit = project.Status.Git.BaseSHA
	_, err := ReadGitManifest(ctx, repo, ref, project.Spec.StageLimits)
	return err
}

// ReadSuppliedPlan authenticates a plan authored in the sealed parent
// manifest. The caller separately checks the containing seal and current
// policy under the Project Lease. No planner identity is synthesized.
func ReadSuppliedPlan(ctx context.Context, repo *gogit.Repository, chain *Ancestry) (*PlannerProposal, error) {
	if chain == nil || chain.Project == nil || len(chain.Stages) == 0 {
		return nil, fmt.Errorf("supplied plan requires a current Stage")
	}
	scope := chain.Stages[len(chain.Stages)-1]
	if req := scope.Spec.Rescope; req != nil && RescopeMatches(scope.Status.Rescope, req) && RetainedRescope(scope) && !RescopeInProgress(scope) {
		review, err := readReplacement(ctx, repo, chain, req)
		if err != nil {
			return nil, err
		}
		expected := review.spec
		expected.Title = scope.Spec.Title
		expected.Cull = scope.Spec.Cull
		if !reflect.DeepEqual(expected, &scope.Spec) {
			return nil, fmt.Errorf("current Stage differs from the authorized replacement")
		}
		return review.proposal, nil
	}
	if scope.Spec.Plan == nil || scope.Spec.Plan.Revision != 1 || scope.Status.PlannerExecution != nil {
		return nil, fmt.Errorf("supplied plan requires an initial authored revision")
	}
	if err := verifyInitialPlan(ctx, repo, chain, scope.Spec.Plan); err != nil {
		return nil, err
	}
	proposal, _, err := readPlanContent(ctx, repo, chain.Project, scope, ResolvePolicy(chain.PolicyLayers()...))
	return proposal, err
}

// verifyInitialPlan matches a plan to the one that the sealed containing manifest
// supplied with the Stage.
func verifyInitialPlan(ctx context.Context, repo *gogit.Repository, chain *Ancestry, plan *tidev1.StagePlanBinding) error {
	scope := chain.Stages[len(chain.Stages)-1]
	containing := chain.Project.Status.StageRootAdmission
	if len(chain.Stages) > 1 {
		containing = chain.Stages[len(chain.Stages)-2].Status.AdmittedRevision
	}
	if containing == nil || containing.Seal == "" || containing.Key.Revision != scope.Spec.ParentAdmission.Revision || containing.Key.PlanDigest != scope.Spec.ParentAdmission.PlanDigest {
		return fmt.Errorf("supplied plan lacks its containing revision")
	}
	raw, err := ReadGitManifest(ctx, repo, containing.Manifest, chain.Project.Spec.StageLimits)
	if err != nil {
		return err
	}
	manifest, err := DecodeStageProposalsWithLimits(raw, chain.Project.Spec.StageLimits, func(*StageProposal) error { return nil })
	if err != nil {
		return err
	}
	for _, child := range manifest.Children {
		if child.ChildKey != scope.Spec.ParentAdmission.ChildKey {
			continue
		}
		if !reflect.DeepEqual(child.Spec.Plan, plan) {
			break
		}
		if containing.Manifest.SourceUID != string(chain.Project.UID) {
			return nil
		}
		commit := containing.Manifest.Commit
		if len(chain.Stages) == 1 {
			// Root admission seals a normalized copy one commit above
			// the initialized base. Only the base was authored.
			commit = chain.Project.Status.Git.BaseSHA
		}
		return VerifySuppliedPlanLineage(ctx, repo, chain.Project, commit, plan)
	}
	return fmt.Errorf("supplied plan differs from the sealed parent manifest")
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
