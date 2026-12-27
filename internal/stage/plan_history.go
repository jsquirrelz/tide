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
	"slices"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// maxPlanRevisions bounds one walk through a Stage's plan history.
const maxPlanRevisions = 64

// PlanRevision is one retained plan of a Stage as its author left it. It is
// evidence to review and carries no approval or admission authority.
type PlanRevision struct {
	Binding  tidev1.StagePlanBinding
	Document string
	// Tasks or Stages holds the children, by the plan's child mode.
	Tasks  *ChildManifest[TaskProposal]
	Stages *ChildManifest[StageProposal]
	// Prompts maps a Task's child key to its complete instructions.
	Prompts map[string]string
	// Planner is the run that wrote the plan, or nil for a supplied one.
	Planner *PlannerRoundReceipt
	// PlannerLost reports a planner's plan whose run is not retained.
	PlannerLost bool
}

// PlanBindings lists the Stage's plans, oldest first. Each planner input names
// the plan it replaced, so the walk needs no list of revisions. It ends at a
// supplied plan, at a plan whose planner run is not retained, and after the
// newest maxPlanRevisions.
func PlanBindings(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage) ([]tidev1.StagePlanBinding, error) {
	return planBindings(ctx, repo, scope, maxPlanRevisions)
}

func planBindings(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, limit int) ([]tidev1.StagePlanBinding, error) {
	if repo == nil || scope == nil {
		return nil, fmt.Errorf("plan history requires a Stage and its repository")
	}
	var plans []tidev1.StagePlanBinding
	for plan := scope.Spec.Plan; plan != nil && len(plans) < limit; {
		plans = append(plans, *plan.DeepCopy())
		author, err := readPlanAuthor(ctx, repo, scope, plan)
		if err != nil {
			return nil, err
		}
		if author == nil {
			break
		}
		prior := author.Input.Scope.PriorPlan
		if prior != nil && prior.Revision >= plan.Revision {
			return nil, fmt.Errorf("plan history does not descend from revision %d", plan.Revision)
		}
		plan = prior
	}
	slices.Reverse(plans)
	return plans, nil
}

// ReadPlanRevision reads one plan from its pinned artifacts. A caller takes the
// binding from the Stage or from [PlanBindings], never from a request.
func ReadPlanRevision(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, plan tidev1.StagePlanBinding) (*PlanRevision, error) {
	if repo == nil || scope == nil || scope.UID == "" || plan.Artifact.SourceUID != string(scope.UID) || plan.ChildrenManifest.SourceUID != string(scope.UID) {
		return nil, fmt.Errorf("plan revision requires artifacts of its own Stage")
	}
	author, err := readPlanAuthor(ctx, repo, scope, &plan)
	if err != nil {
		return nil, err
	}
	document, err := ReadGitManifest(ctx, repo, plan.Artifact, nil)
	if err != nil {
		return nil, fmt.Errorf("read plan document: %w", err)
	}
	raw, err := ReadGitManifest(ctx, repo, plan.ChildrenManifest, nil)
	if err != nil {
		return nil, fmt.Errorf("read plan children: %w", err)
	}
	revision := &PlanRevision{Binding: *plan.DeepCopy(), Document: string(document), Planner: author, PlannerLost: author == nil && plan.Artifact.ExecutionID != ""}
	if plan.ChildMode == childModeStages {
		revision.Stages, err = DecodeStageProposals(raw, func(*StageProposal) error { return nil })
		if err != nil {
			return nil, err
		}
		return revision, nil
	}
	if revision.Tasks, err = DecodeTaskProposals(raw, func(*TaskProposal) error { return nil }); err != nil {
		return nil, err
	}
	revision.Prompts = make(map[string]string, len(revision.Tasks.Children))
	for _, child := range revision.Tasks.Children {
		prompt, err := readPinnedTaskPrompt(ctx, repo, plan.ChildrenManifest.Commit, child.Spec.PromptPath)
		if err != nil {
			return nil, fmt.Errorf("read prompt of Task %q: %w", child.ChildKey, err)
		}
		revision.Prompts[child.ChildKey] = string(prompt)
	}
	return revision, nil
}

// readPlanAuthor reads the settled planner run a plan names, or nothing when the
// plan names none or the run is not retained. A damaged run is an error.
func readPlanAuthor(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, plan *tidev1.StagePlanBinding) (*PlannerRoundReceipt, error) {
	if plan.Artifact.ExecutionID == "" {
		return nil, nil
	}
	owner := tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}
	var author PlannerRoundReceipt
	settlement, _, err := readPlannerSettlement(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, owner, plan.Artifact.ExecutionID, &author)
	if errors.Is(err, ErrPlannerSettlementMissing) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the planner run of revision %d: %w", plan.Revision, err)
	}
	if author.Output == nil {
		return nil, fmt.Errorf("the planner run of revision %d retains no output", plan.Revision)
	}
	author.Settlement = *settlement
	return &author, nil
}
