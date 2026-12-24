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
	"encoding/json"
	"fmt"
	"reflect"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

const plannerProposalReferencePrefix = "refs/tide/stage-proposals/"

// A producer label alone cannot associate repair work with its charged planner.
// Reconstruct the binding from that planner's native input and terminal output,
// then authenticate the retained proposal's complete tree and base lineage.
func verifyVerificationLoopPlannerPlan(ctx context.Context, repo *gogit.Repository, planned *PlannerSettlement, plan *tidev1.StagePlanBinding) error {
	if planned == nil || plan == nil {
		return fmt.Errorf("repair member requires its retained planner and plan")
	}
	_, original, err := ReadPlannerSettlement(ctx, repo, planned.Namespace, planned.Project, planned.Stage, planned.Execution.ID)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(original, planned) || planned.Execution.State != plannerCompleted || planned.Execution.Output == nil {
		return fmt.Errorf("repair plan lacks its exact acknowledged successful planner")
	}
	input, err := ReadPlannerInputArtifact(ctx, repo, planned.Stage, planned.Execution.Input)
	if err != nil {
		return err
	}
	scope := outcomeSubjectStage(&OutcomeSubject{Namespace: input.Namespace, Stage: input.Stage, Scope: input.Scope})
	scope.Status.PlannerExecution = planned.Execution.DeepCopy()
	if input.Round != nil {
		return ValidatePlanningRoundPlan(ctx, repo, scope, plan, input.Policy)
	}
	out, err := ReadPlannerOutput(ctx, repo, scope, *planned.Execution.Output)
	if err != nil {
		return err
	}
	return verifyRetainedPlan(ctx, repo, scope, plan, input, out, nil)
}

// ValidatePlanningRoundPlan independently reconstructs the selected author and the
// exact committed file tree before allowing a first plan on a sealed child.
func ValidatePlanningRoundPlan(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, plan *tidev1.StagePlanBinding, policy ResolvedPolicy) error {
	input, err := ReadPlannerExecutionInput(ctx, repo, scope)
	if err != nil {
		return err
	}
	if plan == nil || input.Round == nil || !reflect.DeepEqual(input.Policy, policy) {
		return fmt.Errorf("round publication requires matching planning policy and round")
	}
	p := PlannerPlanPublication{Repository: repo, Rank: dispatch.RankStageProposals}
	winner, record, err := p.selectProducer(ctx, scope, input)
	if err != nil {
		return err
	}
	if err := checkPublicationInput(scope, winner.Input, &winner.Execution); err != nil {
		return err
	}
	if err := validatePlannerProducer(scope, plan, &winner.Execution); err != nil {
		return err
	}
	return verifyRetainedPlan(ctx, repo, scope, plan, winner.Input, *winner.Output, record)
}

func verifyRetainedPlan(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, plan *tidev1.StagePlanBinding, input *PlannerInput, out dispatch.EnvelopeOut, selection *plannerSelection) error {
	proposal, err := DecodePlannerEnvelope(out, input.Limits, func(*PlannerProposal) error { return nil })
	if err != nil {
		return err
	}
	manifest, prompts, mode, err := plannerArtifactManifest(proposal)
	if err != nil {
		return err
	}
	expected, err := plannerArtifactPlan(scope, input.TargetRevision, input.Policy, proposal, manifest, mode)
	if err != nil {
		return err
	}
	refs, err := scanSettlementReferences(ctx, repo, 4096, plannerProposalReferencePrefix)
	if err != nil {
		return err
	}
	name := plumbing.ReferenceName(fmt.Sprintf("%s%x/%x", plannerProposalReferencePrefix, sha256.Sum256([]byte(input.Stage.UID)), sha256.Sum256([]byte(out.AttemptID))))
	hash, exists := refs[name]
	if !exists {
		return fmt.Errorf("repair planner proposal retention is absent")
	}
	commit, err := repo.CommitObject(hash)
	if err != nil {
		return err
	}
	if len(commit.ParentHashes) != 1 || commit.ParentHashes[0].String() != input.BaseCommit {
		return fmt.Errorf("repair planner proposal base lineage changed")
	}
	artifact := func(path string, raw []byte) tidev1.StageArtifactRef {
		return tidev1.StageArtifactRef{Path: path, Commit: hash.String(), SHA256: plannerInputDigest(raw), SourceUID: input.Stage.UID, ExecutionID: out.AttemptID}
	}
	expected.Spec.Plan.Artifact = artifact("plan.md", []byte(proposal.PlanningMarkdown))
	expected.Spec.Plan.ChildrenManifest = artifact("manifest.json", manifest)
	if !reflect.DeepEqual(plan, expected.Spec.Plan) {
		return fmt.Errorf("repair plan differs from its exact retained planner output")
	}
	files := map[string][]byte{"plan.md": []byte(proposal.PlanningMarkdown), "manifest.json": manifest}
	if selection != nil {
		files["planning-round.json"], err = json.Marshal(selection)
		if err != nil {
			return err
		}
	}
	for name, raw := range prompts {
		files["task-prompts/"+name] = raw
	}
	if err := verifyVerificationLoopProposalTree(ctx, repo, commit, files, len(prompts)); err != nil {
		return err
	}
	for path, raw := range files {
		if _, err := readGitArtifact(ctx, repo, artifact(path, raw), plannerProposalMaxBytes); err != nil {
			return err
		}
	}
	fresh, err := scanSettlementReferences(ctx, repo, 4096, plannerProposalReferencePrefix)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(refs, fresh) {
		return fmt.Errorf("repair planner proposal inventory changed")
	}
	return nil
}

func verifyVerificationLoopProposalTree(ctx context.Context, repo *gogit.Repository, commit *object.Commit, files map[string][]byte, promptCount int) error {
	tree, err := commit.Tree()
	if err != nil {
		return err
	}
	expectedCount := len(files) - promptCount
	if promptCount > 0 {
		expectedCount++
	}
	if len(tree.Entries) != expectedCount {
		return fmt.Errorf("repair proposal has unexpected files")
	}
	for _, entry := range tree.Entries {
		if entry.Name == "task-prompts" && promptCount > 0 && entry.Mode == filemode.Dir {
			prompts, err := repo.TreeObject(entry.Hash)
			if err != nil {
				return err
			}
			if len(prompts.Entries) != promptCount {
				return fmt.Errorf("repair proposal prompt inventory changed")
			}
			for _, prompt := range prompts.Entries {
				raw, ok := files["task-prompts/"+prompt.Name]
				if !ok || prompt.Mode != filemode.Regular || prompt.Hash != plumbing.ComputeHash(plumbing.BlobObject, raw) {
					return fmt.Errorf("repair proposal prompt differs from its retained output")
				}
			}
			continue
		}
		raw, ok := files[entry.Name]
		if !ok || entry.Mode != filemode.Regular || entry.Hash != plumbing.ComputeHash(plumbing.BlobObject, raw) {
			return fmt.Errorf("repair proposal file differs from its retained output")
		}
	}
	return ctx.Err()
}
