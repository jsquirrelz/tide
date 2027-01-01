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
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

const taskCheckOutputNamespace = "task-check-outputs"

// ErrTaskCheckOutputMissing denotes absence of the direct retained reference.
var ErrTaskCheckOutputMissing = errors.New("task check output receipt absent")

// TaskCheckOutputWriter retains independent terminal transport before status and
// settlement. CheckCurrent must fence the original stopped Job/Pods and Lease.
// A retained verdict, including APPROVED, never establishes accepted work.
type TaskCheckOutputWriter struct {
	Repository              *gogit.Repository
	Task                    *tidev1.Task
	AuthorName, AuthorEmail string
	CheckCurrent            func(context.Context) error
	// AllowDeleting is only for protected accounting cleanup. CheckCurrent must
	// authenticate the deleting owner, stopped work and original Project Lease.
	AllowDeleting bool
}

func taskCheckOutputScope(task *tidev1.Task) (*retainedOutputScope, error) {
	if task == nil || task.Status.StageCheckExecution == nil {
		return nil, fmt.Errorf("task check output requires independent execution identity")
	}
	if err := validateTaskCheckExecution(task, task.Status.StageCheckExecution); err != nil {
		return nil, err
	}
	return &retainedOutputScope{ObjectMeta: task.ObjectMeta, Execution: taskCheckExecutionReceipt(task.Status.StageCheckExecution), Kind: kindTask, ReferenceNamespace: taskCheckOutputNamespace}, nil
}

func (w TaskCheckOutputWriter) Persist(ctx context.Context, out dispatch.EnvelopeOut) (*tidev1.StageArtifactRef, error) {
	scope, err := taskCheckOutputScope(w.Task)
	if err != nil {
		return nil, err
	}
	if err := validateRetainedTaskCheckOutput(ctx, w.Repository, w.Task, out); err != nil {
		return nil, err
	}
	return (retainedOutputWriter{Repository: w.Repository, Scope: scope, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail, CheckCurrent: w.CheckCurrent, AllowDeleting: w.AllowDeleting}).Persist(ctx, out)
}

// ReadTaskCheckOutput authenticates original independent input and transport.
func ReadTaskCheckOutput(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, ref tidev1.StageArtifactRef) (dispatch.EnvelopeOut, error) {
	scope, err := taskCheckOutputScope(task)
	if err != nil {
		return dispatch.EnvelopeOut{}, err
	}
	out, err := readRetainedOutput(ctx, repo, scope, ref)
	if err == nil {
		err = validateRetainedTaskCheckOutput(ctx, repo, task, out)
	}
	return out, err
}

// RecoverTaskCheckOutput survives lost publication responses and Job/Pod TTL.
func RecoverTaskCheckOutput(ctx context.Context, repo *gogit.Repository, task *tidev1.Task) (*tidev1.StageArtifactRef, dispatch.EnvelopeOut, error) {
	scope, err := taskCheckOutputScope(task)
	if err != nil {
		return nil, dispatch.EnvelopeOut{}, err
	}
	ref, out, err := recoverRetainedOutput(ctx, repo, scope)
	if errors.Is(err, errRetainedOutputMissing) {
		err = ErrTaskCheckOutputMissing
	}
	if err == nil {
		err = validateRetainedTaskCheckOutput(ctx, repo, task, out)
	}
	return ref, out, err
}

func validateRetainedTaskCheckOutput(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, out dispatch.EnvelopeOut) error {
	input, err := ReadTaskCheckExecutionInput(ctx, repo, task)
	if err != nil {
		return err
	}
	if err := validateTaskOutputOutcome(out); err != nil {
		return err
	}
	e := task.Status.StageCheckExecution
	if out.LoopRunID != string(task.UID) || out.CompletedAt.Before(e.RequestedAt.Time) || e.FinishedAt != nil && !out.CompletedAt.UTC().Truncate(time.Second).Equal(e.FinishedAt.Time.UTC().Truncate(time.Second)) || len(out.ChildCRDs) != 0 || out.ChildCount != 0 || len(out.StageProposal) != 0 || out.Reduce != nil {
		return fmt.Errorf("task check output has inconsistent independent terminal identity or children")
	}
	endpoint := input.Provider.Endpoint
	if endpoint == nil && (out.Usage.EndpointName != "" || out.Usage.EndpointDigest != "") || endpoint != nil && (out.Usage.EndpointName != endpoint.Name || out.Usage.EndpointDigest != endpoint.Digest || out.Usage.CostSource == "") {
		return ErrTaskOutputUsageMismatch
	}
	return validateTaskCheckResult(input, e, out)
}

func validateTaskCheckResult(input *TaskCheckInput, e *tidev1.StageTaskCheckExecution, out dispatch.EnvelopeOut) error {
	// Tool/cap failures can lack mechanical results; they still retain usage.
	if out.StageTaskCheck == nil {
		if out.ExitCode == 0 {
			return fmt.Errorf("completed Task check lacks native results")
		}
		return nil
	}
	envelope, err := input.Envelope(e)
	if err != nil {
		return err
	}
	result := out.StageTaskCheck
	if input.Review != nil && result.CheckedCommit != input.Review.Checkpoint && out.ExitCode == 0 {
		return fmt.Errorf("review checked a different checkpoint")
	}
	if !reflect.DeepEqual(result.StageTaskCheckContext, *envelope.StageTaskCheck) || result.JobUID != e.JobUID || len(result.Commands) > 17 || len(result.Artifacts) > 64 {
		return fmt.Errorf("task check output differs from retained independent input or Job")
	}
	if result.InfrastructureFailure != "" && !taskCheckJudgedNothing(out) {
		return fmt.Errorf("task check infrastructure failure conflicts with terminal evidence")
	}
	if out.ExitCode == 0 && (out.Verdict == nil || out.Verdict.Verdict != dispatch.VerdictApproved && out.Verdict.Verdict != dispatch.VerdictRepairable && out.Verdict.Verdict != dispatch.VerdictBlocked || !validRootCommit(result.CheckedCommit) || out.Git == nil || out.Git.HeadSHA != result.CheckedCommit) {
		return fmt.Errorf("completed Task check lacks bounded verdict and checked Git identity")
	}
	if out.Verdict != nil {
		if err := result.ValidateInvocations(out.Verdict.Verdict); err != nil {
			return err
		}
		return dispatch.ValidateStageCheckEvidence(result.Requirements, out.Verdict.Verdict)
	}
	return nil
}

// ErrRuntimeTaskCheckOutputInvalid distinguishes readable invalid transport.
var ErrRuntimeTaskCheckOutputInvalid = errors.New("invalid runtime Task check output")

// ReadRuntimeTaskCheckOutput uses the bounded native reader for this check only.
// Caller must prove original stopped Job/Pods before reading mutable transport.
func ReadRuntimeTaskCheckOutput(ctx context.Context, workspace string, repo *gogit.Repository, task *tidev1.Task) (dispatch.EnvelopeOut, error) {
	scope, err := taskCheckOutputScope(task)
	if err != nil {
		return dispatch.EnvelopeOut{}, err
	}
	parts := []string{task.Spec.ProjectRef.UID, "workspace", "envelopes", scope.Execution.ID, retainedOutputPath}
	return readRuntimeExecutionOutput(ctx, workspace, parts, ErrRuntimeTaskCheckOutputInvalid, func(raw []byte) (dispatch.EnvelopeOut, error) {
		out, err := decodeRetainedOutput(raw, scope)
		if err == nil {
			err = validateRetainedTaskCheckOutput(ctx, repo, task, out)
		}
		return out, err
	})
}

// A generic tool failure also covers invalid input and damaged worktrees.
// Only the worker's bound receipt of a failure that says nothing about the work
// may authorize another check.
func taskCheckJudgedNothing(out dispatch.EnvelopeOut) bool {
	c := out.StageTaskCheck
	return c != nil && (c.InfrastructureFailure == dispatch.TaskCheckInferenceTransport || c.InfrastructureFailure == dispatch.TaskCheckStopped) &&
		out.ExitCode == 1 && out.TerminalReason == dispatch.TerminalReasonToolFailure &&
		out.Verdict == nil && out.Git == nil && c.IntegrationGateResult == nil &&
		len(c.Commands) == 0 && len(c.Artifacts) == 0 && validRootCommit(c.CheckedCommit)
}

func taskCheckpointRef(checkID string) plumbing.ReferenceName {
	return plumbing.ReferenceName("refs/tide/task-checkpoints/" + checkID)
}

// TaskCheckIntegrated reports whether the initializer retained its merge of the
// base and candidate. A conflicting or interrupted merge leaves no checkpoint.
// Presence explains a failed check; it never grants retry or acceptance.
func TaskCheckIntegrated(ctx context.Context, repo *gogit.Repository, checkID string) (bool, error) {
	return ObserveNativeRead(ctx, repo, func(observed *gogit.Repository) (bool, error) {
		_, err := observed.Reference(taskCheckpointRef(checkID), false)
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			return false, nil
		}
		return err == nil, err
	})
}

// VerifyTaskCheckRetry authenticates the failed receipt and the native checkpoint
// retained by the initializer. Accounting may settle a failure without granting
// retry authority. The caller still fences stopped work and current admission.
func VerifyTaskCheckRetry(ctx context.Context, repo *gogit.Repository, task *tidev1.Task) error {
	e := task.Status.StageCheckExecution
	if e == nil || e.State != plannerFailed || !e.Settled || e.Output == nil || e.SettledCostCents == nil || e.Reservation == nil || e.Reservation.Cents < 1 {
		return fmt.Errorf("task check retry requires a settled failure")
	}
	_, err := ObserveNativeRead(ctx, repo, func(observed *gogit.Repository) (bool, error) {
		out, err := ReadTaskCheckOutput(ctx, observed, task, *e.Output)
		if err != nil {
			return false, err
		}
		charge := out.Usage.EstimatedCostCents
		// A terminal failed Job can have incomplete usage. Its full reserve
		// must already have been charged under the Stage settlement floor.
		if out.Usage.CostUnknown {
			charge = max(charge, e.Reservation.Cents)
		}
		if !taskCheckJudgedNothing(out) || charge != *e.SettledCostCents {
			return false, fmt.Errorf("task check retry requires an exactly charged failure that judged nothing")
		}
		c := out.StageTaskCheck
		ref, err := observed.Reference(taskCheckpointRef(e.ID), false)
		if err != nil {
			return false, err
		}
		if ref.Type() != plumbing.HashReference || ref.Hash().String() != c.CheckedCommit {
			return false, fmt.Errorf("task check retry checkpoint changed")
		}
		commit, err := observed.CommitObject(ref.Hash())
		if err != nil {
			return false, err
		}
		if c.BaseCommit == c.CandidateCommit {
			if c.CheckedCommit != c.BaseCommit {
				return false, fmt.Errorf("task check retry no-change checkpoint changed")
			}
		} else if len(commit.ParentHashes) != 2 || commit.ParentHashes[0].String() != c.BaseCommit || commit.ParentHashes[1].String() != c.CandidateCommit {
			return false, fmt.Errorf("task check retry checkpoint parents changed")
		}
		return true, nil
	})
	return err
}
