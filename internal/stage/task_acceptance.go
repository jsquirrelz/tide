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
	"slices"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// TaskCommandCheck is a process exit observed by an independent check worker.
// Executor claims and a verifier's verdict alone cannot supply these results.
type TaskCommandCheck struct {
	Command  string `json:"command"`
	ExitCode int    `json:"exitCode"`
}

// TaskIntegrationEvidence binds the exact merge/checkpoint and its custom gate.
// The writer's authority callback must observe the original integration action.
type TaskIntegrationEvidence struct {
	BaseCommit       string            `json:"baseCommit"`
	CandidateCommit  string            `json:"candidateCommit"`
	IntegratedCommit string            `json:"integratedCommit"`
	Gate             *TaskCommandCheck `json:"gate,omitempty"`
}

// TaskVerificationEvidence is controller-retained independent check evidence.
// ID/JobUID identify a separate stopped check Job; InputDigest binds its exact
// executor snapshot. Check must authenticate the Job/input/results before write.
// This data type neither runs checks nor authorizes a controller to skip them.
type TaskVerificationEvidence struct {
	ID            string                    `json:"id"`
	JobUID        string                    `json:"jobUID"`
	InputDigest   string                    `json:"inputDigest"`
	CheckedCommit string                    `json:"checkedCommit"`
	Verdict       dispatch.Verdict          `json:"verdict"`
	Commands      []TaskCommandCheck        `json:"commands"`
	Artifacts     []tidev1.StageArtifactRef `json:"artifacts"`
}

// TaskAcceptance is a bounded immutable receipt, separate from executor output,
// usage settlement and Stage outcome acceptance. The exact input carries parent
// revision, admission seal, policies, approvals' binding and original ancestry.
type TaskAcceptance struct {
	Tidepool     *TidepoolDecision         `json:"tidepool,omitempty"`
	Version      int                       `json:"version"`
	Namespace    string                    `json:"namespace"`
	Project      tidev1.ScopeRef           `json:"project"`
	Task         tidev1.ScopeRef           `json:"task"`
	Execution    tidev1.StageTaskExecution `json:"execution"`
	Integration  TaskIntegrationEvidence   `json:"integration"`
	Verification TaskVerificationEvidence  `json:"verification"`
}

// EffectiveChecks lists the commands that decide about a Task, and whether they
// are inherited. A Task that names a command of its own replaces them all.
func EffectiveChecks(policy *tidev1.StageVerificationPolicy, own tidev1.VerificationSpec) (commands []string, inherited bool) {
	commands = []string{}
	if own.GateCommand != "" || len(own.Commands) != 0 {
		if own.GateCommand != "" {
			commands = append(commands, own.GateCommand)
		}
		return append(commands, own.Commands...), false
	}
	if policy != nil && policy.GateCommand != nil {
		commands = append(commands, *policy.GateCommand)
	}
	if policy != nil && policy.Commands != nil {
		commands = append(commands, *policy.Commands...)
	}
	return commands, true
}

// TaskAcceptanceContract resolves Task checks over the containing Stage policy.
// Legacy Task omitted lists inherit; Stage explicit empty lists remain explicit.
// Disabling verification never removes authored acceptance checks or artifacts.
func TaskAcceptanceContract(input *TaskInput) ([]string, []string, error) {
	if input == nil || input.Policy.Policy == nil || input.Policy.Policy.Verification == nil {
		return nil, nil, fmt.Errorf("task acceptance requires a resolved verification contract")
	}
	v := input.Spec.Verification
	if v.Phase == "Superseded" {
		return nil, nil, fmt.Errorf("task verification contract is superseded")
	}
	policy := input.Policy.Policy.Verification
	commands, _ := EffectiveChecks(policy, v)
	paths := []string{}
	if policy.RequiredArtifacts != nil {
		paths = append(paths, *policy.RequiredArtifacts...)
	}
	if len(v.RequiredArtifacts) != 0 {
		paths = slices.Clone(v.RequiredArtifacts)
	}
	// Declared outputs need committed provenance even when not repeated in the
	// verification contract. Preserve order while removing identical paths.
	for _, path := range input.Spec.DeclaredOutputPaths {
		if !slices.Contains(paths, path) {
			paths = append(paths, path)
		}
	}
	if len(commands) == 0 || len(commands) > 17 || len(paths) > 64 {
		return nil, nil, fmt.Errorf("task acceptance requires one to seventeen independent commands and at most 64 artifacts")
	}
	for _, command := range commands {
		if !boundedText(command, 4096) {
			return nil, nil, fmt.Errorf("invalid Task acceptance command")
		}
	}
	for n, path := range paths {
		if !validProposalPath(path) || slices.Contains(paths[:n], path) {
			return nil, nil, fmt.Errorf("invalid or duplicate Task acceptance artifact path")
		}
	}
	return commands, paths, nil
}

// ValidateTaskAcceptanceContract rejects authored Tasks without a supported
// acceptance path before a complete batch can publish or materialize children.
// It validates obligations, not passing evidence or execution authority.
func ValidateTaskAcceptanceContract(spec tidev1.TaskSpec, policy ResolvedPolicy) error {
	if _, _, err := TaskAcceptanceContract(&TaskInput{Spec: spec, Policy: policy}); err != nil {
		return err
	}
	integration := policy.Policy.Integration
	if integration == nil || integration.Enabled == nil {
		return fmt.Errorf("task acceptance requires a resolved integration contract")
	}
	if !*integration.Enabled && len(spec.DeclaredOutputPaths) != 0 {
		return fmt.Errorf("disabled integration has no supported evidence path for declared Task outputs")
	}
	return nil
}

func taskFromAcceptance(record *TaskAcceptance) *tidev1.Task {
	return &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: record.Task.Name, Namespace: record.Namespace, UID: types.UID(record.Task.UID)}, Spec: tidev1.TaskSpec{ProjectRef: &record.Project, StageRef: &record.Execution.Parent}, Status: tidev1.TaskStatus{StageExecution: record.Execution.DeepCopy()}}
}

func validateTaskAcceptance(ctx context.Context, repo *gogit.Repository, record *TaskAcceptance) (*TaskInput, error) {
	ctx = nativeAcceptanceContext(ctx, repo)
	return observeTaskAcceptanceProof(ctx, repo, record, func() (*TaskInput, error) { return validateObservedTaskAcceptance(ctx, repo, record) })
}

func validateObservedTaskAcceptance(ctx context.Context, repo *gogit.Repository, record *TaskAcceptance) (*TaskInput, error) {
	if record == nil || record.Version != 1 || record.Task.Kind != kindTask || record.Project.Kind != kindProject {
		return nil, fmt.Errorf("invalid Task acceptance identity")
	}
	task := taskFromAcceptance(record)
	e := task.Status.StageExecution
	if e.State != plannerCompleted || !e.Settled || e.SettledCostCents == nil || e.Output == nil || e.JobUID == "" || e.DispatchStartedAt == nil {
		return nil, fmt.Errorf("task acceptance requires completed output and acknowledged usage")
	}
	input, err := ReadTaskExecutionInput(ctx, repo, task)
	if err != nil {
		return nil, err
	}
	_, settlement, err := ReadTaskSettlement(ctx, repo, record.Namespace, record.Project, record.Task, e.ID)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(settlement.Execution, record.Execution) {
		return nil, fmt.Errorf("task acceptance execution differs from immutable settlement")
	}
	out, err := ReadTaskOutput(ctx, repo, task, *e.Output)
	if err != nil {
		return nil, err
	}
	if err := ValidateTaskOutputInput(input, task, out); err != nil {
		return nil, err
	}
	if out.ExitCode != 0 || out.TerminalReason != dispatch.TerminalReasonCompleted || out.Git == nil || out.Git.HeadSHA != record.Integration.CandidateCommit {
		return nil, fmt.Errorf("task acceptance candidate differs from successful executor output")
	}
	if err := validateTaskIntegration(ctx, repo, input, record.Integration); err != nil {
		return nil, err
	}
	if err := verifyRequiredChecks(ctx, repo, input.ParentPlan, "task/"+input.Spec.StageRef.ChildKey, record.Integration.IntegratedCommit); err != nil {
		return nil, err
	}
	if err := validateTaskVerification(ctx, repo, input, e, record.Integration.IntegratedCommit, record.Verification); err != nil {
		return nil, err
	}
	return input, nil
}

func validateTaskIntegration(ctx context.Context, repo *gogit.Repository, input *TaskInput, evidence TaskIntegrationEvidence) error {
	for _, edge := range [][2]string{{evidence.CandidateCommit, input.BaseCommit}, {evidence.BaseCommit, input.BaseCommit}, {evidence.IntegratedCommit, evidence.CandidateCommit}, {evidence.IntegratedCommit, evidence.BaseCommit}} {
		if err := requireCommitContains(ctx, repo, edge[0], edge[1]); err != nil {
			return err
		}
	}
	policy := input.Policy.Policy.Integration
	if policy == nil || policy.Enabled == nil || !*policy.Enabled && (evidence.CandidateCommit != input.BaseCommit || len(input.Spec.DeclaredOutputPaths) != 0) {
		return fmt.Errorf("disabled integration cannot accept produced Task outputs")
	}
	if policy.GateCommand == nil {
		if evidence.Gate != nil {
			return fmt.Errorf("task integration evidence contains an undeclared gate")
		}
	} else if evidence.Gate == nil || evidence.Gate.Command != *policy.GateCommand || evidence.Gate.ExitCode != 0 {
		return fmt.Errorf("task integration gate lacks independent passing evidence")
	}
	return nil
}

func validateTaskVerification(ctx context.Context, repo *gogit.Repository, input *TaskInput, execution *tidev1.StageTaskExecution, commit string, evidence TaskVerificationEvidence) error {
	if !boundedText(evidence.ID, 253) || !boundedText(evidence.JobUID, 128) || evidence.ID == execution.ID || evidence.JobUID == execution.JobUID || evidence.InputDigest != execution.Input.SHA256 || evidence.CheckedCommit != commit || evidence.Verdict != dispatch.VerdictApproved {
		return fmt.Errorf("task acceptance lacks independent passing verification for its exact input and integrated commit")
	}
	commands, paths, err := TaskAcceptanceContract(input)
	if err != nil {
		return err
	}
	if len(evidence.Commands) != len(commands) || len(evidence.Artifacts) != len(paths) {
		return fmt.Errorf("task acceptance checks do not cover the complete contract")
	}
	for n, command := range commands {
		if evidence.Commands[n].Command != command || evidence.Commands[n].ExitCode != 0 {
			return fmt.Errorf("task acceptance command %d lacks independent passing evidence", n+1)
		}
	}
	for n, path := range paths {
		ref := evidence.Artifacts[n]
		if ref.Path != path || ref.Commit != commit || ref.SourceUID != input.Task.UID || ref.ExecutionID != evidence.ID {
			return fmt.Errorf("task acceptance artifact %s has different check provenance", path)
		}
		if _, err := readGitArtifact(ctx, repo, ref, plannerOutputMaxBytes); err != nil {
			return err
		}
	}
	return nil
}
