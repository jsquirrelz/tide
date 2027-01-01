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
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// DraftSource is a selection in the reviewed child manifest. It only supplies
// initial file contents. It cannot satisfy any prerequisite or authorize work.
type DraftSource struct {
	Task             tidev1.ScopeRef     `json:"task"`
	Stage            tidev1.TaskStageRef `json:"stage"`
	ExecutorID       string              `json:"executorID"`
	SettlementSHA256 string              `json:"settlementSHA256"`
	BaseCommit       string              `json:"baseCommit"`
	Commit           string              `json:"commit"`
	Checkpoint       bool                `json:"checkpoint,omitempty"`
}

func (d DraftSource) validate() error {
	if d.Task.Kind != kindTask || !boundedText(d.Task.Name, 253) || !boundedText(d.Task.UID, 128) ||
		!boundedText(d.Stage.UID, 128) || !boundedText(d.Stage.Name, 253) || !boundedText(d.Stage.ChildKey, 64) ||
		d.Stage.Revision < 1 || !validDigest(d.Stage.PlanDigest) || !boundedText(d.ExecutorID, 253) ||
		!validDigest(d.SettlementSHA256) || !validRootCommit(d.BaseCommit) || !validRootCommit(d.Commit) || d.Commit == d.BaseCommit {
		return fmt.Errorf("incomplete or invalid draft source")
	}
	return nil
}

func (d DraftSource) matches(dest *TaskInput) error {
	if err := d.validate(); err != nil {
		return err
	}
	parent := dest.Spec.StageRef
	if parent == nil || dest.Spec.ProjectRef == nil || parent.UID != d.Stage.UID || parent.Name != d.Stage.Name ||
		parent.Revision <= d.Stage.Revision || dest.Task.UID == d.Task.UID || dest.BaseCommit != d.BaseCommit {
		return fmt.Errorf("draft requires a later revision of the same Stage and unchanged accepted base")
	}
	return nil
}

// VerifyDraft authenticates the author, paid execution and exact Git result.
// Rebuild from the immutable source even when the old Task no longer exists.
func VerifyDraft(ctx context.Context, repo *gogit.Repository, d DraftSource, dest *TaskInput) error {
	if err := d.matches(dest); err != nil {
		return err
	}
	project := *dest.Spec.ProjectRef
	receipt, record, err := ReadTaskSettlement(ctx, repo, dest.Namespace, project, d.Task, d.ExecutorID)
	if err != nil {
		return err
	}
	e := &record.Execution
	if receipt.SHA256 != d.SettlementSHA256 || e.Parent != d.Stage || e.FinishedAt == nil || e.Output == nil {
		return fmt.Errorf("draft differs from settled executor")
	}
	if _, _, err = ReadTaskAcceptance(ctx, repo, dest.Namespace, project, d.Task, e.ID); !errors.Is(err, ErrTaskAcceptanceMissing) {
		if err != nil {
			return err
		}
		return fmt.Errorf("accepted work belongs in the execution base")
	}
	src := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: d.Task.Name, Namespace: dest.Namespace, UID: types.UID(d.Task.UID)}, Spec: tidev1.TaskSpec{ProjectRef: &project, StageRef: &e.Parent}, Status: tidev1.TaskStatus{StageExecution: e}}
	input, err := ReadTaskExecutionInput(ctx, repo, src)
	if err != nil {
		return err
	}
	if input.BaseCommit != d.BaseCommit {
		return fmt.Errorf("draft source base changed")
	}
	if err = d.verifyResult(ctx, repo, src, input); err != nil {
		return err
	}
	return d.verifyDelta(ctx, repo, input.Spec.DeclaredOutputPaths, dest.Spec.DeclaredOutputPaths)
}

func (d DraftSource) verifyResult(ctx context.Context, repo *gogit.Repository, src *tidev1.Task, input *TaskInput) error {
	e := src.Status.StageExecution
	out, err := ReadTaskOutput(ctx, repo, src, *e.Output)
	if err != nil {
		return err
	}
	if err = ValidateTaskOutputInput(input, src, out); err != nil {
		return err
	}
	if d.Checkpoint {
		progress, err := ReadTaskProgress(ctx, repo, input, e)
		if err != nil {
			return err
		}
		if e.State != plannerFailed || progress == nil || progress.Commit != d.Commit {
			return fmt.Errorf("draft is not the verified checkpoint of a failed executor")
		}
		return nil
	}
	if e.State != plannerCompleted || out.ExitCode != 0 || out.TerminalReason != dispatch.TerminalReasonCompleted || out.Git == nil || out.Git.HeadSHA != d.Commit {
		return fmt.Errorf("draft is not the retained executor candidate")
	}
	return nil
}

func (d DraftSource) verifyDelta(ctx context.Context, repo *gogit.Repository, source, target []string) error {
	if err := requireCommitContains(ctx, repo, d.Commit, d.BaseCommit); err != nil {
		return err
	}
	commit, err := repo.CommitObject(plumbing.NewHash(d.Commit))
	if err != nil {
		return err
	}
	// Check the full delta, including edits inherited from older repairs.
	base := plumbing.NewHash(d.BaseCommit)
	for _, paths := range [][]string{source, target} {
		if _, err := taskDeltaFiles(ctx, repo, commit, base, paths); err != nil {
			return fmt.Errorf("draft outside approved scope: %w", err)
		}
	}
	return nil
}

// An operator chooses drafts as part of a Project-authored replacement.
// Reject invalid selections before a plan can become executable.
func checkDraftSelections(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, tasks *ChildManifest[TaskProposal]) error {
	used := map[string]bool{}
	for _, child := range tasks.Children {
		d := child.Spec.DraftSource
		if d == nil {
			continue
		}
		plan, req := scope.Spec.Plan, scope.Spec.Rescope
		if req == nil || req.ToRevision != plan.Revision || plan.Artifact.ExecutionID != "" || used[d.ExecutorID] {
			return fmt.Errorf("draft requires a unique selection in a reviewed rescope")
		}
		used[d.ExecutorID] = true
		ref := tidev1.TaskStageRef{Name: scope.Name, UID: string(scope.UID), Revision: plan.Revision, PlanDigest: plan.Digest, ChildKey: child.ChildKey}
		dest := &TaskInput{Namespace: scope.Namespace, BaseCommit: d.BaseCommit, Spec: tidev1.TaskSpec{ProjectRef: &scope.Spec.ProjectRef, StageRef: &ref, DeclaredOutputPaths: child.Spec.DeclaredOutputPaths}}
		if err := VerifyDraft(ctx, repo, *d, dest); err != nil {
			return fmt.Errorf("draft for %s: %w", child.ChildKey, err)
		}
	}
	return nil
}

// The manifest digest is part of the approved plan. Do not allow a Task
// annotation or a planner-generated prompt to supply a checkout instruction.
func bindDraft(ctx context.Context, repo *gogit.Repository, parent *tidev1.Stage, limits *tidev1.StageLimits, input *TaskInput) error {
	plan := parent.Spec.Plan
	if plan.Artifact.ExecutionID != "" || plan.Revision < 2 {
		return nil
	}
	raw, err := ReadGitManifest(ctx, repo, plan.ChildrenManifest, limits)
	if err != nil {
		return err
	}
	tasks, err := DecodeTaskProposalsWithLimits(raw, limits, func(*TaskProposal) error { return nil })
	if err != nil {
		return err
	}
	for _, child := range tasks.Children {
		if child.ChildKey != input.Spec.StageRef.ChildKey {
			continue
		}
		if d := child.Spec.DraftSource; d != nil {
			if parent.Spec.Rescope == nil || parent.Spec.Rescope.ToRevision != plan.Revision {
				return fmt.Errorf("draft requires current rescope")
			}
			if err = VerifyDraft(ctx, repo, *d, input); err != nil {
				return err
			}
			input.Draft = d
		}
		return nil
	}
	return fmt.Errorf("replacement Task is absent from its approved manifest")
}
