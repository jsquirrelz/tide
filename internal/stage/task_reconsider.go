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
	"reflect"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

// CheckReview binds a single independent reconsideration to the original paid
// check. Only normalized machine facts from protected receipts reach the prompt.
type CheckReview struct {
	CheckID      string   `json:"checkID"`
	OutputSHA256 string   `json:"outputSHA256"`
	Checkpoint   string   `json:"checkpoint"`
	Proof        []string `json:"proof"`
}

// ReviewRequested only selects a path. RebuildReview authenticates the complete
// request on each leased preparation and immutable input read.
func ReviewRequested(repo *gogit.Repository, check *tidev1.StageTaskCheckExecution) (bool, error) {
	if check == nil || check.Attempt != 1 || check.Output == nil || !validDigest(check.Output.SHA256) {
		return false, nil
	}
	_, err := repo.Reference(reviewRef(check.Output.SHA256), false)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return false, nil
	}
	return err == nil, err
}

func reviewRef(output string) plumbing.ReferenceName {
	return plumbing.ReferenceName("refs/tide/reconsider/" + output)
}

type rebuildingReview struct{}

// RebuildReview authenticates a first, settled BLOCKED verdict, the reviewer's
// request and fresh Task-owned passes on exactly the same checkpoint.
func (in *TaskCheckInput) RebuildReview(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, id string) error {
	if ctx.Value(rebuildingReview{}) != nil {
		return fmt.Errorf("recursive check review")
	}
	ctx = context.WithValue(ctx, rebuildingReview{}, true)
	sub := in.Subject
	_, record, err := ReadTaskCheckSettlement(ctx, repo, sub.Namespace, *sub.Spec.ProjectRef, sub.Task, id)
	if err != nil {
		return err
	}
	old := record.Execution
	if old.ID != id || old.Attempt != 1 || old.ExecutorID != in.Executor.ID || old.State != plannerCompleted ||
		!old.Settled || old.Output == nil || old.SettledCostCents == nil || old.FinishedAt == nil {
		return fmt.Errorf("review requires a paid first check on this executor")
	}
	original := task.DeepCopy()
	original.Status.StageCheckExecution = &old
	prior, err := ReadTaskCheckExecutionInput(ctx, repo, original)
	if err != nil {
		return err
	}
	if prior.Review != nil || prior.BaseCommit != in.BaseCommit || prior.CandidateCommit != in.CandidateCommit ||
		prior.Image != in.Image || !reflect.DeepEqual(prior.Provider, in.Provider) ||
		!reflect.DeepEqual(prior.Subject, sub) || !reflect.DeepEqual(prior.Executor, in.Executor) {
		return fmt.Errorf("review subject or authority changed")
	}
	out, err := ReadTaskCheckOutput(ctx, repo, original, *old.Output)
	if err != nil {
		return err
	}
	if out.Verdict == nil || out.Verdict.Verdict != dispatch.VerdictBlocked || out.StageTaskCheck == nil ||
		out.StageTaskCheck.InfrastructureFailure != "" || out.StageTaskCheck.BaseCommit != in.BaseCommit ||
		out.StageTaskCheck.CandidateCommit != in.CandidateCommit || out.ExitCode != 0 ||
		out.TerminalReason != dispatch.TerminalReasonCompleted {
		return fmt.Errorf("review requires a completed BLOCKED verdict")
	}
	review := &CheckReview{CheckID: id, OutputSHA256: old.Output.SHA256, Checkpoint: out.StageTaskCheck.CheckedCommit}
	if err := review.collect(ctx, repo, sub.ParentPlan, "task/"+sub.Spec.StageRef.ChildKey); err != nil {
		return err
	}
	in.Review = review
	return nil
}

func (r *CheckReview) collect(ctx context.Context, repo *gogit.Repository, plan *tidev1.StagePlanBinding, owner string) error {
	if !validRootCommit(r.Checkpoint) || !validDigest(r.OutputSHA256) {
		return fmt.Errorf("invalid review identity")
	}
	for _, name := range []plumbing.ReferenceName{reviewRef(r.OutputSHA256), taskCheckpointRef(r.CheckID)} {
		ref, err := repo.Reference(name, false)
		if err != nil {
			return err
		}
		if ref.Type() != plumbing.HashReference || ref.Hash().String() != r.Checkpoint {
			return fmt.Errorf("review checkpoint changed")
		}
	}
	err := visitChecks(ctx, repo, plan, func(c requiredCheck, digest string) error {
		if c.Owner != owner {
			return nil
		}
		receipt, err := readCheckReceipt(repo, digest, r.Checkpoint)
		if err != nil {
			return err
		}
		if err = c.verify(receipt, digest, r.Checkpoint); err != nil {
			return err
		}
		r.Proof = append(r.Proof, fmt.Sprintf("%s (%d cases, contract %s, output %s)", c.ID, len(c.Cases), digest, receipt.OutputSHA256))
		return nil
	})
	if err != nil {
		return err
	}
	if len(r.Proof) == 0 || len(r.Proof) > 16 {
		return fmt.Errorf("review requires 1 to 16 Task-owned protected checks")
	}
	return nil
}

func (r *CheckReview) prompt() string {
	return "\nReconsider independently on the identical checkpoint " + r.Checkpoint +
		". Additional reviewer-owned checks passed: " + strings.Join(r.Proof, ", ") +
		". Re-run all original checks and assess every criterion. These passes alone never establish acceptance.\n"
}

// ReviewSource selects only the original deterministic merge identity.
func (in *TaskCheckInput) ReviewSource() string {
	if in.Review != nil {
		return in.Review.CheckID
	}
	return ""
}

// BindCheckReview retains proof across retries of the same intent. A second
// verdict or infrastructure failure cannot start another reconsideration.
func (in *TaskCheckInput) BindCheckReview(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, replacement bool) error {
	check := CurrentTaskCheck(task)
	if !replacement {
		if check == nil || check.Attempt == 1 {
			return nil
		}
		prior, err := ReadTaskCheckExecutionInput(ctx, repo, task)
		if err != nil {
			return err
		}
		in.Review = prior.Review
		return nil
	}
	if check == nil || check.State != plannerCompleted || check.Output == nil {
		return nil
	}
	out, err := ReadTaskCheckOutput(ctx, repo, task, *check.Output)
	if err != nil {
		return err
	}
	if out.Verdict != nil && out.Verdict.Verdict == dispatch.VerdictBlocked {
		return in.RebuildReview(ctx, repo, task, check.ID)
	}
	return nil
}
