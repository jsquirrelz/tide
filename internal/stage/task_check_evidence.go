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
	"fmt"
	"reflect"
	"regexp"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

var nativeTaskCheckID = regexp.MustCompile(`^tide-stage-check-[a-f0-9]{40}$`)

// TaskCheckEvidence converts native output into provisional acceptance evidence.
// expected and jobUID MUST come from the caller's retained check input and exact
// stopped Job. This performs no writes and supplies no dispatch/Lease authority
// or verifier settlement acknowledgement. TaskAcceptanceWriter's mandatory
// callback must independently authenticate those before publishing acceptance.
func TaskCheckEvidence(
	ctx context.Context, repo *gogit.Repository, task *tidev1.Task,
	expected dispatch.StageTaskCheckContext, jobUID string, out dispatch.EnvelopeOut,
) (TaskIntegrationEvidence, TaskVerificationEvidence, error) {
	if err := validateTaskCheckOutput(task, expected, jobUID, out); err != nil {
		return TaskIntegrationEvidence{}, TaskVerificationEvidence{}, err
	}
	check := out.StageTaskCheck
	integration := TaskIntegrationEvidence{BaseCommit: check.BaseCommit, CandidateCommit: check.CandidateCommit, IntegratedCommit: check.CheckedCommit}
	if check.IntegrationGateResult != nil {
		integration.Gate = &TaskCommandCheck{Command: check.IntegrationGateResult.Command, ExitCode: check.IntegrationGateResult.ExitCode}
	}
	verification := TaskVerificationEvidence{ID: check.ID, JobUID: jobUID, InputDigest: check.InputDigest,
		CheckedCommit: check.CheckedCommit, Verdict: out.Verdict.Verdict,
		Commands: make([]TaskCommandCheck, len(check.Commands)), Artifacts: make([]tidev1.StageArtifactRef, len(check.Artifacts))}
	for n, result := range check.Commands {
		verification.Commands[n] = TaskCommandCheck{Command: result.Command, ExitCode: result.ExitCode}
	}
	for n, artifact := range check.Artifacts {
		verification.Artifacts[n] = tidev1.StageArtifactRef{Path: artifact.Path, SHA256: artifact.SHA256,
			Commit: check.CheckedCommit, SourceUID: string(task.UID), ExecutionID: check.ID}
	}
	if repo == nil {
		return TaskIntegrationEvidence{}, TaskVerificationEvidence{}, fmt.Errorf("task check evidence requires original Git history")
	}
	record := &TaskAcceptance{Version: 1, Namespace: task.Namespace, Project: *task.Spec.ProjectRef,
		Task: tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, Execution: *task.Status.StageExecution.DeepCopy(),
		Integration: integration, Verification: verification}
	if _, err := validateTaskAcceptance(ctx, repo, record); err != nil {
		return TaskIntegrationEvidence{}, TaskVerificationEvidence{}, err
	}
	return integration, verification, nil
}

func validateTaskCheckOutput(task *tidev1.Task, expected dispatch.StageTaskCheckContext, jobUID string, out dispatch.EnvelopeOut) error {
	if task == nil || task.Spec.ProjectRef == nil || task.Status.StageExecution == nil || task.UID == "" || out.StageTaskCheck == nil {
		return fmt.Errorf("task check evidence requires original Task and native output")
	}
	e := task.Status.StageExecution
	check := out.StageTaskCheck
	if expected.Version != 1 || !nativeTaskCheckID.MatchString(expected.ID) || expected.ExecutorID != e.ID || expected.ExecutorJobUID != e.JobUID || expected.InputDigest != e.Input.SHA256 || !reflect.DeepEqual(expected, check.StageTaskCheckContext) || !boundedText(jobUID, 128) || check.JobUID != jobUID || jobUID == e.JobUID {
		return fmt.Errorf("task check output differs from retained independent Job/input")
	}
	if err := dispatch.ValidateAPIVersionKind(out.APIVersion, out.Kind, dispatch.KindTaskEnvelopeOut); err != nil {
		return err
	}
	if err := validateTaskCheckTerminal(task, check, out); err != nil {
		return err
	}
	if err := check.ValidateInvocations(out.Verdict.Verdict); err != nil {
		return err
	}
	if err := dispatch.ValidateStageCheckEvidence(check.Requirements, out.Verdict.Verdict); err != nil {
		return err
	}
	if len(check.Commands) > 17 || len(check.Artifacts) > 64 || len(out.ChildCRDs) != 0 || out.ChildCount != 0 || len(out.StageProposal) != 0 || out.Reduce != nil {
		return fmt.Errorf("task check output contains unsupported or oversized evidence")
	}
	if expected.IntegrationGate == nil && check.IntegrationGateResult != nil || expected.IntegrationGate != nil && (check.IntegrationGateResult == nil || check.IntegrationGateResult.Command != *expected.IntegrationGate) {
		return fmt.Errorf("task check output integration gate differs from retained input")
	}
	return nil
}

func validateTaskCheckTerminal(task *tidev1.Task, check *dispatch.StageTaskCheckResult, out dispatch.EnvelopeOut) error {
	e := task.Status.StageExecution
	if check.InfrastructureFailure != "" || out.TaskUID != string(task.UID) || out.LoopRunID != string(task.UID) || out.AttemptID != check.ID || out.CompletedAt.IsZero() || e.FinishedAt == nil || out.CompletedAt.Before(e.FinishedAt.Time) || out.ExitCode != 0 || out.TerminalReason != dispatch.TerminalReasonCompleted || out.Git == nil || out.Git.HeadSHA != check.CheckedCommit || out.Verdict == nil || out.Verdict.Verdict != dispatch.VerdictApproved {
		return fmt.Errorf("task check output lacks exact successful terminal verification")
	}
	return nil
}
