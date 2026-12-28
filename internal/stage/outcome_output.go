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
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

// ErrOutcomeOutputMissing means no direct independent output receipt exists.
var ErrOutcomeOutputMissing = errors.New("stage outcome output receipt absent")

const outcomeOutputNamespace = "stage-outcome-outputs"

// OutcomeOutputWriter retains terminal transport before status and settlement.
// CheckCurrent must authenticate the stopped independent Job/Pods and original
// Project Lease. Retaining an APPROVED verdict never accepts a Stage.
type OutcomeOutputWriter struct {
	Repository              *gogit.Repository
	Stage                   *tidev1.Stage
	AuthorName, AuthorEmail string
	CheckCurrent            func(context.Context) error
	// AllowDeleting is restricted to protected accounting cleanup.
	AllowDeleting bool
}

func outcomeOutputScope(scope *tidev1.Stage) (*retainedOutputScope, error) {
	if scope == nil || scope.Status.VerificationExecution == nil {
		return nil, fmt.Errorf("stage outcome output requires independent execution identity")
	}
	e := scope.Status.VerificationExecution
	if err := validateOutcomeExecution(scope, e); err != nil {
		return nil, err
	}
	return &retainedOutputScope{ObjectMeta: scope.ObjectMeta, Execution: e.StagePlannerExecution.DeepCopy(), Kind: kindStage, ReferenceNamespace: outcomeOutputNamespace}, nil
}

func (w OutcomeOutputWriter) Persist(ctx context.Context, out dispatch.EnvelopeOut) (*tidev1.StageArtifactRef, error) {
	scope, err := outcomeOutputScope(w.Stage)
	if err != nil {
		return nil, err
	}
	if err := validateRetainedOutcomeOutput(ctx, w.Repository, w.Stage, out); err != nil {
		return nil, err
	}
	return (retainedOutputWriter{Repository: w.Repository, Scope: scope, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail, CheckCurrent: w.CheckCurrent, AllowDeleting: w.AllowDeleting}).Persist(ctx, out)
}

// ReadOutcomeOutput authenticates historical independent input and transport.
func ReadOutcomeOutput(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, ref tidev1.StageArtifactRef) (dispatch.EnvelopeOut, error) {
	identity, err := outcomeOutputScope(scope)
	if err != nil {
		return dispatch.EnvelopeOut{}, err
	}
	out, err := readRetainedOutput(ctx, repo, identity, ref)
	if err == nil {
		err = validateRetainedOutcomeOutput(ctx, repo, scope, out)
	}
	return out, err
}

// RecoverOutcomeOutput survives a lost publication response and Job/Pod TTL.
func RecoverOutcomeOutput(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage) (*tidev1.StageArtifactRef, dispatch.EnvelopeOut, error) {
	identity, err := outcomeOutputScope(scope)
	if err != nil {
		return nil, dispatch.EnvelopeOut{}, err
	}
	ref, out, err := recoverRetainedOutput(ctx, repo, identity)
	if errors.Is(err, errRetainedOutputMissing) {
		err = ErrOutcomeOutputMissing
	}
	if err == nil {
		err = validateRetainedOutcomeOutput(ctx, repo, scope, out)
	}
	return ref, out, err
}

// ErrRuntimeOutcomeOutputInvalid distinguishes readable invalid transport.
var ErrRuntimeOutcomeOutputInvalid = errors.New("invalid runtime Stage outcome output")

// ReadRuntimeOutcomeOutput reads only this attempt's bounded transport. Caller
// must first authenticate the original stopped Job/Pods and Project repository.
func ReadRuntimeOutcomeOutput(ctx context.Context, workspace string, repo *gogit.Repository, scope *tidev1.Stage) (dispatch.EnvelopeOut, error) {
	identity, err := outcomeOutputScope(scope)
	if err != nil {
		return dispatch.EnvelopeOut{}, err
	}
	parts := []string{scope.Spec.ProjectRef.UID, "workspace", "envelopes", identity.Execution.ID, retainedOutputPath}
	return readRuntimeExecutionOutput(ctx, workspace, parts, ErrRuntimeOutcomeOutputInvalid, func(raw []byte) (dispatch.EnvelopeOut, error) {
		out, err := decodeRetainedOutput(raw, identity)
		if err == nil {
			err = validateRetainedOutcomeOutput(ctx, repo, scope, out)
		}
		return out, err
	})
}

func validateRetainedOutcomeOutput(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, out dispatch.EnvelopeOut) error {
	// The input, accepted descendants and output belong to one historical read.
	// Keep its bounded receipt inventory through every recursive validator.
	ctx, _ = withAcceptanceReads(ctx)
	input, err := ReadOutcomeExecutionInput(ctx, repo, scope)
	if err != nil {
		return err
	}
	if err := validateTaskOutputOutcome(out); err != nil {
		return err
	}
	e := scope.Status.VerificationExecution
	if out.LoopRunID != string(scope.UID) || out.CompletedAt.Before(e.RequestedAt.Time) || e.FinishedAt != nil && !out.CompletedAt.UTC().Truncate(time.Second).Equal(e.FinishedAt.Time.UTC().Truncate(time.Second)) || len(out.ChildCRDs) != 0 || out.ChildCount != 0 || len(out.StageProposal) != 0 || out.Reduce != nil || out.StageTaskCheck != nil {
		return fmt.Errorf("stage outcome output has inconsistent terminal identity or child claims")
	}
	endpoint := input.Provider.Endpoint
	if endpoint == nil && (out.Usage.EndpointName != "" || out.Usage.EndpointDigest != "") || endpoint != nil && (out.Usage.EndpointName != endpoint.Name || out.Usage.EndpointDigest != endpoint.Digest || out.Usage.CostSource == "") {
		return ErrTaskOutputUsageMismatch
	}
	if scope.Status.PlannerExecution != nil && e.JobUID == scope.Status.PlannerExecution.JobUID {
		return fmt.Errorf("stage outcome reused planner Job")
	}
	for _, child := range input.Subject.Children {
		reused, err := outcomeChildReusesJob(ctx, repo, input.Subject, child, e.JobUID)
		if err != nil {
			return err
		}
		if reused {
			return fmt.Errorf("stage outcome reused child Job")
		}
	}
	return validateOutcomeResult(ctx, repo, input, e, out)
}

func validateOutcomeResult(ctx context.Context, repo *gogit.Repository, input *OutcomeCheckInput, e *tidev1.StageOutcomeExecution, out dispatch.EnvelopeOut) error {
	result := out.StageOutcomeCheck
	// Tool/cap failures can lack native results but still retain consumed usage.
	if result == nil {
		if out.ExitCode == 0 {
			return fmt.Errorf("completed Stage outcome lacks native results")
		}
		return nil
	}
	envelope, err := input.Envelope(e)
	if err != nil {
		return err
	}
	expected := envelope.StageOutcomeCheck
	actualSubject, err := canonicalJSON(result.Subject)
	if err != nil {
		return err
	}
	if result.Version != expected.Version || result.ID != expected.ID || result.InputDigest != expected.InputDigest || !bytes.Equal(actualSubject, expected.Subject) || result.JobUID != e.JobUID || result.CheckedCommit != input.Subject.BaseCommit || out.Git == nil || out.Git.HeadSHA != result.CheckedCommit {
		return fmt.Errorf("stage outcome output differs from retained subject, Job or checkpoint")
	}
	if (result.IntegrationGate == nil) != (expected.IntegrationGate == nil) || expected.IntegrationGate != nil && *result.IntegrationGate != *expected.IntegrationGate {
		return fmt.Errorf("stage outcome integration gate context changed")
	}
	failed, err := validateOutcomeProcess(ctx, repo, input.Subject, result)
	if err != nil {
		return err
	}
	return validateOutcomeJudgments(input.Subject, result, out.Verdict, failed)
}

func validateOutcomeProcess(ctx context.Context, repo *gogit.Repository, subject *OutcomeSubject, result *dispatch.StageOutcomeCheckResult) (bool, error) {
	commands, paths, err := OutcomeCheckContract(subject)
	if err != nil {
		return false, err
	}
	if len(result.Commands) != len(commands) || len(result.Artifacts) != len(paths) {
		return false, fmt.Errorf("stage outcome process evidence omitted exact contract")
	}
	failed := false
	for i, command := range commands {
		if result.Commands[i].Command != command {
			return false, fmt.Errorf("stage outcome command changed")
		}
		failed = failed || result.Commands[i].ExitCode != 0
	}
	gate := subject.Policy.Policy.Integration.GateCommand
	if gate == nil && result.IntegrationGateResult != nil || gate != nil && (result.IntegrationGateResult == nil || result.IntegrationGateResult.Command != *gate) {
		return false, fmt.Errorf("stage outcome integration process evidence changed")
	}
	if result.IntegrationGateResult != nil {
		failed = failed || result.IntegrationGateResult.ExitCode != 0
	}
	for i, path := range paths {
		artifact := result.Artifacts[i]
		if artifact.Path != path {
			return false, fmt.Errorf("stage outcome artifact inventory changed")
		}
		ref := tidev1.StageArtifactRef{Path: path, Commit: result.CheckedCommit, SHA256: artifact.SHA256, SourceUID: subject.Stage.UID, ExecutionID: result.ID}
		if _, err := ReadRetainedArtifact(ctx, repo, ref); err != nil {
			return false, err
		}
	}
	return failed, nil
}

func outcomeVerdictValid(v dispatch.Verdict) bool {
	return v == dispatch.VerdictApproved || v == dispatch.VerdictRepairable || v == dispatch.VerdictBlocked
}

func validateOutcomeJudgments(subject *OutcomeSubject, result *dispatch.StageOutcomeCheckResult, verdict *dispatch.GateDecision, failed bool) error {
	if verdict == nil || !outcomeVerdictValid(verdict.Verdict) || len(result.Criteria) != len(subject.Scope.PriorPlan.Acceptance) {
		return fmt.Errorf("stage outcome lacks bounded complete verdict")
	}
	remaining := make(map[string]bool)
	for _, criterion := range subject.Scope.PriorPlan.Acceptance {
		remaining[criterion.ID] = true
	}
	blocked := false
	for _, criterion := range result.Criteria {
		if !remaining[criterion.ID] || !outcomeVerdictValid(criterion.Verdict) || !boundedText(criterion.Reason, 4096) || strings.TrimSpace(criterion.Reason) == "" {
			return fmt.Errorf("stage outcome criterion identity or judgment changed")
		}
		delete(remaining, criterion.ID)
		blocked = blocked || criterion.Verdict == dispatch.VerdictBlocked
		failed = failed || criterion.Verdict == dispatch.VerdictRepairable
	}
	if (subject.Scope.PriorPlan.NoWork == nil) != (result.NoWork == nil) {
		return fmt.Errorf("stage outcome lacks its exact no-work judgment")
	}
	if result.NoWork != nil {
		if !outcomeVerdictValid(result.NoWork.Verdict) || !boundedText(result.NoWork.Reason, 4096) || strings.TrimSpace(result.NoWork.Reason) == "" {
			return fmt.Errorf("stage outcome no-work judgment is invalid")
		}
		blocked = blocked || result.NoWork.Verdict == dispatch.VerdictBlocked
		failed = failed || result.NoWork.Verdict == dispatch.VerdictRepairable
	}
	if blocked && verdict.Verdict != dispatch.VerdictBlocked || failed && verdict.Verdict == dispatch.VerdictApproved {
		return fmt.Errorf("stage outcome overall verdict waived failed obligations")
	}
	return dispatch.ValidateStageCheckEvidence(result.Requirements, verdict.Verdict)
}
