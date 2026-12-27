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
	"errors"
	"fmt"
	"slices"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// PlanningBase selects the commit a Stage's planner reads: the accepted work
// that the Stage waited for, on top of what the Stages containing it build on.
// Without either it is the Project base. A prerequisite that is not accepted is
// an error, never a reason to plan from less.
func PlanningBase(ctx context.Context, reader client.Reader, repo *gogit.Repository, ancestry *Ancestry) (string, error) {
	if ancestry == nil || len(ancestry.Stages) == 0 {
		return "", fmt.Errorf("planning base requires a Stage and its ancestry")
	}
	last := len(ancestry.Stages) - 1
	base, err := containingWorkBase(ctx, reader, repo, ancestry.Project, ancestry.Stages[:last])
	if err != nil {
		return "", err
	}
	for _, p := range ancestry.Stages[last].Spec.PlanningPrerequisites {
		if p.Evidence != evidenceAccepted {
			continue
		}
		_, integrated, err := ReadAcceptedPrerequisite(ctx, reader, repo, ancestry.Project.Namespace, projectScope(ancestry.Project), p)
		if err != nil {
			return "", prerequisiteError(p, err)
		}
		if base, err = laterBase(ctx, repo, base, integrated); err != nil {
			return "", err
		}
	}
	return base, nil
}

// CheckPlannedFrom reports whether a finished plan read a commit that the
// current planning base still contains. An earlier manager planned every Stage
// from the Project base, and such a plan stays publishable.
func CheckPlannedFrom(ctx context.Context, repo *gogit.Repository, planning, read string) (bool, error) {
	return commitContains(ctx, repo, planning, read)
}

// CheckProjectEvidenceCommit accepts a commit that evidence of the Project may
// name: its initialized base, or accepted work on the run branch. A planner reads
// either one, and cites files at the commit it read.
func CheckProjectEvidenceCommit(ctx context.Context, repo *gogit.Repository, project *tidev1.Project, commit string) error {
	base := project.Status.Git.BaseSHA
	if commit == base {
		return nil
	}
	branch, err := projectIntegrationBranch(ctx, repo, project)
	if err != nil {
		return err
	}
	if err := requireCommitContains(ctx, repo, commit, base); err != nil {
		return err
	}
	return requireCommitContains(ctx, repo, branch.Hash().String(), commit)
}

// containingWorkBase is the newest accepted commit that the plans of the given
// Stages build on, or the Project base.
func containingWorkBase(ctx context.Context, reader client.Reader, repo *gogit.Repository, project *tidev1.Project, scopes []*tidev1.Stage) (string, error) {
	base := project.Status.Git.BaseSHA
	if !validRootCommit(base) {
		return "", fmt.Errorf("work requires an initialized Project Git base")
	}
	if _, err := repo.CommitObject(plumbing.NewHash(base)); err != nil {
		return "", fmt.Errorf("the Project Git base is unavailable: %w", err)
	}
	for _, scope := range scopes {
		own, err := stageWorkBase(ctx, reader, repo, project, scope)
		if err == nil && own != "" {
			base, err = laterBase(ctx, repo, base, own)
		}
		if err != nil {
			return "", fmt.Errorf("stage %s: the work its plan builds on: %w", scope.Name, err)
		}
	}
	return base, nil
}

// stageWorkBase is the accepted commit that a Stage's current plan builds on, or
// empty for the Project base. A planner's plan edits what its planner read. A
// rescope supplies a plan for work that its predecessors already integrated.
func stageWorkBase(ctx context.Context, reader client.Reader, repo *gogit.Repository, project *tidev1.Project, scope *tidev1.Stage) (string, error) {
	plan := scope.Spec.Plan
	if plan == nil {
		return "", nil
	}
	if plan.Artifact.ExecutionID == "" {
		if len(scope.Status.Superseded) == 0 {
			return "", nil
		}
		return replacedWorkBase(ctx, reader, repo, project, scope)
	}
	// A first plan that waited for nothing read what its containing Stages read.
	if plan.Revision < 2 && !slices.ContainsFunc(scope.Spec.PlanningPrerequisites, func(p tidev1.StagePrerequisite) bool { return p.Evidence == evidenceAccepted }) {
		return "", nil
	}
	input, err := planInput(ctx, repo, scope)
	if err != nil {
		return "", err
	}
	return input.BaseCommit, nil
}

// replacedWorkBase is the newest commit that earlier revisions of a rescoped
// Stage left on the run branch. Their work was accepted Task by Task and stays
// there, so the replacement edits it. An evaluation judged a commit that holds
// everything before it; Tasks accepted later are read one by one.
func replacedWorkBase(ctx context.Context, reader client.Reader, repo *gogit.Repository, project *tidev1.Project, scope *tidev1.Stage) (string, error) {
	inventory, err := ReadProjectInventory(ctx, reader, project)
	if err != nil {
		return "", err
	}
	return inventory.integratedWork(ctx, repo, scope, scope.Spec.Plan.Revision, make(map[string]bool))
}

// integratedWork reads the work of a Stage's revisions below the given one, and
// of every Stage those revisions contained.
func (i *ProjectInventory) integratedWork(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, below int64, seen map[string]bool) (string, error) {
	if seen[string(scope.UID)] {
		return "", fmt.Errorf("repeated containment in replaced work")
	}
	seen[string(scope.UID)] = true
	evaluated, base, err := lastEvaluation(ctx, repo, scope, below)
	if err != nil {
		return "", err
	}
	add := func(commit string) error {
		switch {
		case commit == "":
		case base == "":
			base = commit
		default:
			base, err = laterBase(ctx, repo, base, commit)
			return err
		}
		return nil
	}
	for n := range i.Tasks {
		task := &i.Tasks[n]
		ref := task.Spec.StageRef
		if ref == nil || ref.UID != string(scope.UID) || ref.Revision <= evaluated || ref.Revision >= below || task.Status.StageExecution == nil {
			continue
		}
		_, accepted, err := ReadTaskAcceptance(ctx, repo, task.Namespace, scope.Spec.ProjectRef, tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, task.Status.StageExecution.ID)
		if errors.Is(err, ErrTaskAcceptanceMissing) {
			continue
		}
		if err != nil {
			return "", err
		}
		if err := add(accepted.Integration.IntegratedCommit); err != nil {
			return "", err
		}
	}
	for n := range i.Stages {
		child := &i.Stages[n]
		membership := child.Spec.ParentAdmission.Revision
		if child.Spec.ParentRef.UID != string(scope.UID) || membership <= evaluated || membership >= below {
			continue
		}
		commit, err := i.integratedWork(ctx, repo, child, maxStageRevision, seen)
		if err != nil {
			return "", err
		}
		if err := add(commit); err != nil {
			return "", err
		}
	}
	return base, nil
}

const maxStageRevision = int64(1) << 62

// lastEvaluation returns the newest revision below the given one that an
// independent check evaluated, and the commit it judged.
func lastEvaluation(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, below int64) (int64, string, error) {
	owner := fmt.Sprintf("%x", sha256.Sum256([]byte(scope.UID)))
	refs, err := scanSettlementOwnerReferences(ctx, repo, taskSettlementInventoryMax, outcomeSettlementReferencePrefix, owner)
	if err != nil {
		return 0, "", err
	}
	stage := tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}
	var latest *tidev1.StageOutcomeExecution
	for name, hash := range refs {
		_, record, err := readOutcomeSettlementReference(ctx, repo, plumbing.NewHashReference(name, hash))
		if err != nil {
			return 0, "", err
		}
		if record.Namespace != scope.Namespace || record.Project != scope.Spec.ProjectRef || record.Stage != stage {
			return 0, "", fmt.Errorf("stage evaluation belongs to another Stage")
		}
		e := &record.Execution
		if e.Revision.Revision < below && (latest == nil || e.Revision.Revision > latest.Revision.Revision || e.Revision.Revision == latest.Revision.Revision && e.Attempt > latest.Attempt) {
			latest = e
		}
	}
	if latest == nil {
		return 0, "", nil
	}
	input, err := ReadOutcomeCheckInputArtifact(ctx, repo, stage, latest.Input)
	if err != nil {
		return 0, "", err
	}
	return latest.Revision.Revision, input.Subject.BaseCommit, nil
}
