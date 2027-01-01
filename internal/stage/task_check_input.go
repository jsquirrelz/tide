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
	"encoding/json"
	"fmt"
	"reflect"
	"unicode/utf8"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

const (
	// taskCheckInputVersion 2 gives the checker the Task's own instructions. A
	// version 1 input renders the lead alone, so a check that was dispatched
	// before an upgrade still equals its retained Job. Version 3 names the plan's
	// criteria and leaves the way of checking to the worker, which now records
	// what it observes instead of judging the work in one go.
	// Version 4 binds the ordered invocation inventory and names the owning scope.
	// Version 5 added protected review. Version 6 permits a bound evidence challenge.
	taskCheckInputVersion = 6

	taskCheckLead = "Verify the exact integrated Task output using every retained acceptance check"

	taskCheckScope = `.

This Task is one part of a larger plan. Judge only what its instructions below
ask for. Other Tasks deliver the rest, before or after this one, so work that
is absent but not asked for below is not a defect, even when the repository's
own documents describe it. Another check judges the whole outcome later.

The instructions were written for the Task's executor. Use them as the
statement of what was asked. Do not carry them out.

Task instructions:
`

	taskCheckScopeV2 = `.

This Task is one part of a larger plan. Judge only what its instructions below
ask for. Other Tasks deliver the rest, before or after this one, so work that
is absent but not asked for below is not a defect, even when the repository's
own documents describe it. Another check judges the whole outcome later.

Read the change with git_read and the recorded result with run_gate_command.
Compare every requirement in the instructions with the code itself: a passing
check proves nothing about a requirement that no test covers. Report each
deviation as a finding, however small, with your confidence and its severity:
- blocker: a required behavior, limit or file is missing or wrong.
- advisory: anything else.
Then choose:
- APPROVED: the checks passed and there is no blocker.
- REPAIRABLE: there is one, and a new attempt could put it right.
- BLOCKED: no new attempt could, or the change is unsafe to accept.

The instructions were written for the Task's executor. Use them as the
statement of what was asked. Do not carry them out.

Task instructions:
`
)

// TaskCheckInput pins the acknowledged executor and its complete historical
// input before independent check admission. It contains no credentials, check
// Job identity, reservation or acceptance claim. Current gates and selection of
// an authorized integration base remain the controller's obligations.
type TaskCheckInput struct {
	Review          *CheckReview              `json:"review,omitempty"`
	Version         int                       `json:"version"`
	Subject         *TaskInput                `json:"subject"`
	Executor        tidev1.StageTaskExecution `json:"executor"`
	BaseCommit      string                    `json:"baseCommit"`
	CandidateCommit string                    `json:"candidateCommit"`
	Provider        dispatch.ProviderSpec     `json:"provider"`
	Image           string                    `json:"image"`
	Caps            dispatch.Caps             `json:"caps"`
}

// NewTaskCheckInput verifies original immutable output and settlement. The
// caller must select the base and runtime from current authorized configuration
// and fence all new-work gates before retaining an intent or reservation.
func NewTaskCheckInput(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, base string, provider dispatch.ProviderSpec, image string, caps dispatch.Caps) (*TaskCheckInput, error) {
	if repo == nil || task == nil || task.Status.StageExecution == nil || task.Spec.ProjectRef == nil {
		return nil, fmt.Errorf("task check requires original execution and Git history")
	}
	subject, err := ReadTaskExecutionInput(ctx, repo, task)
	if err != nil {
		return nil, err
	}
	e := task.Status.StageExecution
	if err := validateTaskCheckSubject(subject, e); err != nil {
		return nil, err
	}
	_, settlement, err := ReadTaskSettlement(ctx, repo, task.Namespace, *task.Spec.ProjectRef, subject.Task, e.ID)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(settlement.Execution, *e) {
		return nil, fmt.Errorf("task check executor differs from retained settlement")
	}
	out, err := ReadTaskOutput(ctx, repo, task, *e.Output)
	if err != nil {
		return nil, err
	}
	if err := ValidateTaskOutputInput(subject, task, out); err != nil {
		return nil, err
	}
	if out.ExitCode != 0 || out.TerminalReason != dispatch.TerminalReasonCompleted || out.Git == nil {
		return nil, fmt.Errorf("task check requires successful executor output with a Git candidate")
	}
	input := &TaskCheckInput{Version: taskCheckInputVersion, Subject: subject, Executor: *e.DeepCopy(), BaseCommit: base,
		CandidateCommit: out.Git.HeadSHA, Provider: provider, Image: image, Caps: caps}
	raw, err := encodeTaskCheckInput(input)
	if err != nil {
		return nil, err
	}
	for _, commit := range []string{base, input.CandidateCommit} {
		if err := requireCommitContains(ctx, repo, commit, subject.BaseCommit); err != nil {
			return nil, err
		}
	}
	return DecodeTaskCheckInput(raw)
}

// VerifyTaskCheckBase permits independent sibling integration to advance the
// Project branch while retaining this attempt's original verification base.
// Rewrites or missing ancestry hold dispatch; this supplies no other admission
// authority and never changes the saved input, candidate or attempt clocks.
func VerifyTaskCheckBase(ctx context.Context, repo *gogit.Repository, input *TaskCheckInput, currentBase string) error {
	if err := validateTaskCheckInput(input); err != nil {
		return err
	}
	return requireCommitContains(ctx, repo, currentBase, input.BaseCommit)
}

func encodeTaskCheckInput(input *TaskCheckInput) ([]byte, error) {
	if err := validateTaskCheckInput(input); err != nil {
		return nil, err
	}
	raw, err := canonicalJSON(input)
	if err != nil {
		return nil, err
	}
	if len(raw) > plannerInputMaxBytes {
		return nil, fmt.Errorf("task check input exceeds byte limit")
	}
	return raw, nil
}

// DecodeTaskCheckInput accepts only the bounded credential-free saved format.
// Decoding historical evidence supplies no current dispatch authority.
func DecodeTaskCheckInput(raw []byte) (*TaskCheckInput, error) {
	if len(raw) > plannerInputMaxBytes || !utf8.Valid(raw) {
		return nil, fmt.Errorf("invalid Task check input encoding or byte size")
	}
	manifestFieldsErr, manifestJSONErr := inspectManifestJSON(raw, reflect.TypeFor[TaskCheckInput]())
	if err := manifestJSONErr; err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var input TaskCheckInput
	if err := decoder.Decode(&input); err != nil {
		return nil, err
	}
	if err := manifestFieldsErr; err != nil {
		return nil, err
	}
	if err := validateTaskCheckInput(&input); err != nil {
		return nil, err
	}
	return &input, nil
}

// MatchesRetained reports whether this freshly built input is the retained one.
// The version only selects the wording, so an input that was retained before an
// upgrade still matches.
func (input *TaskCheckInput) MatchesRetained(retained *TaskCheckInput) bool {
	if input == nil || retained == nil {
		return input == retained
	}
	fresh := *input
	fresh.Version = retained.Version
	return reflect.DeepEqual(&fresh, retained)
}

func (input *TaskCheckInput) prompt() string {
	if input.Version < 2 {
		return taskCheckLead
	}
	if input.Version == 2 {
		return taskCheckLead + taskCheckScopeV2 + input.Subject.Prompt
	}
	lead := taskCheckLead
	if input.Version >= 4 {
		lead += fmt.Sprintf(". Task %s owns the instructions below. Stage %s owns the remaining parent criteria. Preserve them for Stage verification", input.Subject.Task.Name, input.Subject.Spec.StageRef.Name)
	}
	if input.Review != nil {
		lead += input.Review.prompt()
	}
	return lead + taskCheckScope + input.Subject.Prompt
}

func (input *TaskCheckInput) criteria() []dispatch.StageCheckCriterion {
	if input.Version < 3 {
		return nil
	}
	return planCriteria(input.Subject.ParentPlan)
}

// planCriteria are the approved requirements of the plan that a Task belongs to.
func planCriteria(plan *tidev1.StagePlanBinding) []dispatch.StageCheckCriterion {
	if len(plan.Acceptance) == 0 {
		return nil // An empty list differs from the absent one that a receipt decodes to.
	}
	criteria := make([]dispatch.StageCheckCriterion, 0, len(plan.Acceptance))
	for _, item := range plan.Acceptance {
		criteria = append(criteria, dispatch.StageCheckCriterion{ID: item.ID, Description: item.Description})
	}
	return criteria
}

func validateTaskCheckInput(input *TaskCheckInput) error {
	if input == nil || input.Version < 1 || input.Version > taskCheckInputVersion || !validRootCommit(input.BaseCommit) || !validRootCommit(input.CandidateCommit) {
		return fmt.Errorf("invalid Task check input identity")
	}
	if r := input.Review; r != nil && (input.Version < 5 || !boundedText(r.CheckID, 253) || !validDigest(r.OutputSHA256) || !validRootCommit(r.Checkpoint) || len(r.Proof) < 1 || len(r.Proof) > 16) {
		return fmt.Errorf("invalid review proof")
	}
	if r := input.Review; r != nil && r.Challenge != nil && (input.Version < 6 || r.Challenge.Validate() != nil || r.CheckID != r.Challenge.Target.ExecutionID || r.Checkpoint != r.Challenge.Checkpoint || r.OutputSHA256 != r.Challenge.OutputSHA256) {
		return fmt.Errorf("invalid challenge receipt")
	}
	if err := validateTaskCheckSubject(input.Subject, &input.Executor); err != nil {
		return err
	}
	if err := ValidateTaskAcceptanceContract(input.Subject.Spec, input.Subject.Policy); err != nil {
		return err
	}
	if !*input.Subject.Policy.Policy.Integration.Enabled && input.CandidateCommit != input.Subject.BaseCommit {
		return fmt.Errorf("disabled integration cannot check produced Task output")
	}
	return validateTaskInputRuntime(&TaskInput{Namespace: input.Subject.Namespace, Provider: input.Provider, Image: input.Image, Caps: input.Caps})
}

func validateTaskCheckSubject(subject *TaskInput, e *tidev1.StageTaskExecution) error {
	if subject == nil || subject.Version < 3 || e == nil {
		return fmt.Errorf("task check requires complete retained executor ancestry")
	}
	raw, err := encodeTaskInput(subject)
	if err != nil {
		return err
	}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: subject.Task.Name, Namespace: subject.Namespace, UID: types.UID(subject.Task.UID)}, Spec: *subject.Spec.DeepCopy()}
	if err := validateTaskExecution(task, e); err != nil {
		return err
	}
	if e.Input.SHA256 != plannerInputDigest(raw) || e.State != plannerCompleted || !e.Settled || e.SettledCostCents == nil || e.Output == nil || e.JobUID == "" || e.FinishedAt == nil || e.Reservation == nil || e.DispatchStartedAt == nil {
		return fmt.Errorf("task check requires exact completed and acknowledged executor input/output")
	}
	return nil
}

// Envelope renders the exact native verifier contract from the immutable input
// and its durable independent intent. Signing and Job binding happen later.
func (input *TaskCheckInput) Envelope(e *tidev1.StageTaskCheckExecution) (*dispatch.EnvelopeIn, error) {
	if err := validateTaskCheckInput(input); err != nil {
		return nil, err
	}
	if e == nil || e.ExecutorID != input.Executor.ID || e.ExecutorJobUID != input.Executor.JobUID || e.ExecutorInput != input.Executor.Input || e.Input.SHA256 == "" || e.Input.SourceUID != input.Subject.Task.UID || e.Parent != *input.Subject.Spec.StageRef {
		return nil, fmt.Errorf("task check intent differs from retained executor subject")
	}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: input.Subject.Task.Name, Namespace: input.Subject.Namespace, UID: types.UID(input.Subject.Task.UID)}, Spec: *input.Subject.Spec.DeepCopy(), Status: tidev1.TaskStatus{StageExecution: input.Executor.DeepCopy()}}
	if err := validateTaskCheckExecution(task, e); err != nil {
		return nil, err
	}
	raw, err := encodeTaskCheckInput(input)
	if err != nil || e.Input.SHA256 != plannerInputDigest(raw) {
		return nil, fmt.Errorf("task check intent input digest differs from saved bytes")
	}
	input, err = copyEncodedInput(raw, validateTaskCheckInput)
	if err != nil {
		return nil, err
	}
	commands, paths, err := TaskAcceptanceContract(input.Subject)
	if err != nil {
		return nil, err
	}
	check := &dispatch.StageTaskCheckContext{Version: 1, ID: e.ID, ExecutorID: e.ExecutorID, ExecutorJobUID: e.ExecutorJobUID,
		InputDigest: e.ExecutorInput.SHA256, BaseCommit: input.BaseCommit, CandidateCommit: input.CandidateCommit,
		IntegrationGate: input.Subject.Policy.Policy.Integration.GateCommand, Criteria: input.criteria()}
	if input.Version >= 4 {
		for _, command := range commands {
			check.CommandDigests = append(check.CommandDigests, dispatch.CommandDigest(command))
		}
	}
	return &dispatch.EnvelopeIn{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeIn,
		TaskUID: input.Subject.Task.UID, LoopRunID: input.Subject.Task.UID, AttemptID: e.ID, Role: "verifier", Level: "task",
		Prompt: input.prompt(), Provider: input.Provider, Caps: input.Caps,
		Verify: &dispatch.VerifyContext{GateCommand: commands[0], Commands: commands, RequiredArtifacts: paths}, StageTaskCheck: check}, nil
}
