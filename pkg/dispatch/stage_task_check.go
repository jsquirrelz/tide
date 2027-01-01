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

package dispatch

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// StageTaskCheckContext binds an independent native check to the retained
// executor input and exact integration parents. The Job caller still owns
// current admission, reservations, credentials and suspended activation.
type StageTaskCheckContext struct {
	Version         int      `json:"version"`
	ID              string   `json:"id"`
	ExecutorID      string   `json:"executorID"`
	ExecutorJobUID  string   `json:"executorJobUID"`
	InputDigest     string   `json:"inputDigest"`
	BaseCommit      string   `json:"baseCommit"`
	CandidateCommit string   `json:"candidateCommit"`
	IntegrationGate *string  `json:"integrationGate,omitempty"`
	CommandDigests  []string `json:"commandDigests,omitempty"`
	// Criteria are those of the plan that this Task belongs to.
	Criteria []StageCheckCriterion `json:"criteria,omitempty"`
}

// StageTaskCommandResult records a process exit captured outside model tools.
type StageTaskCommandResult struct {
	Command       string `json:"command"`
	ExitCode      int    `json:"exitCode"`
	Ordinal       int    `json:"ordinal,omitempty"`
	OutputSHA256  string `json:"outputSHA256,omitempty"`
	ReceiptSHA256 string `json:"receiptSHA256,omitempty"`
	// OutputTail is the end of a failed command's redacted output, which holds the
	// reason. A command that passed carries none.
	OutputTail string `json:"outputTail,omitempty"`
}

// StageTaskArtifactCheck hashes regular committed bytes at CheckedCommit.
type StageTaskArtifactCheck struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// TaskCheckInferenceTransport marks an interrupted model call after the
// independent worker revalidated its checkpoint. It conveys no verdict.
const TaskCheckInferenceTransport = "inference_transport"

// TaskCheckStopped marks a check that ended itself without a verdict, for example
// because its model repeated a refused call. It judged nothing about the work.
const TaskCheckStopped = "checker_stopped"

// StageTaskCheckResult is evidence from the native check worker, never Task
// acceptance by itself. The controller must authenticate the stopped Job,
// immutable input, output and usage before retaining an acceptance receipt.
type StageTaskCheckResult struct {
	StageTaskCheckContext
	InfrastructureFailure string                   `json:"infrastructureFailure,omitempty"`
	JobUID                string                   `json:"jobUID"`
	CheckedCommit         string                   `json:"checkedCommit"`
	IntegrationGateResult *StageTaskCommandResult  `json:"integrationGateResult,omitempty"`
	Commands              []StageTaskCommandResult `json:"commands"`
	Artifacts             []StageTaskArtifactCheck `json:"artifacts"`
	Requirements          []StageCheckRequirement  `json:"requirements,omitempty"`
}

// CommandDigest identifies the exact authored command without normalization.
func CommandDigest(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }

// BindInvocation binds a process result to one position in the worker ledger.
// The stopped Job authenticates the ledger. A digest alone grants no authority.
func (c *StageTaskCommandResult) BindInvocation(id, commit string, ordinal int, outputDigest string) {
	c.Ordinal, c.OutputSHA256 = ordinal, outputDigest
	c.ReceiptSHA256 = CommandDigest(fmt.Sprintf("%s/%s/%d/%s/%d/%s/%s", id, commit, ordinal,
		CommandDigest(c.Command), c.ExitCode, outputDigest, CommandDigest(c.OutputTail)))
}

// ValidateEvidence checks the invocation inventory before allowing a
// requirement observation to cite a process receipt instead of output text.
func (r *StageTaskCheckResult) ValidateEvidence(verdict Verdict) error {
	if err := r.ValidateInvocations(verdict); err != nil {
		return err
	}
	return validateCheckEvidence(r.Requirements, verdict, r.CommandDigests != nil)
}

// ValidateInvocations checks the full inventory before any judgment can drive
// acceptance or repair. Earlier inputs have no ledger and retain their format.
func (r *StageTaskCheckResult) ValidateInvocations(verdict Verdict) error {
	if r.CommandDigests == nil {
		return nil
	}
	if len(r.Commands) == 0 || len(r.Commands) != len(r.CommandDigests) || len(r.Commands) > 17 ||
		(r.IntegrationGate == nil) != (r.IntegrationGateResult == nil) {
		return fmt.Errorf("independent command ledger differs from declared inventory")
	}
	for i, c := range r.Commands {
		if err := r.validateInvocation(c, i+1, r.CommandDigests[i], verdict); err != nil {
			return err
		}
	}
	if r.IntegrationGate != nil {
		if err := r.validateInvocation(*r.IntegrationGateResult, len(r.Commands)+1,
			CommandDigest(*r.IntegrationGate), verdict); err != nil {
			return err
		}
	}
	for _, req := range r.Requirements {
		for _, o := range req.Observations {
			if !r.validInvocationObservation(o) {
				return fmt.Errorf("invalid command observation in %s", req.ID)
			}
		}
	}
	return nil
}

func (r *StageTaskCheckResult) validInvocationObservation(o StageCheckObservation) bool {
	if o.Ordinal == 0 {
		return o.Kind != stageCheckInvocation
	}
	var c StageTaskCommandResult
	switch {
	case o.Ordinal >= 1 && o.Ordinal <= len(r.Commands):
		c = r.Commands[o.Ordinal-1]
	case o.Ordinal == len(r.Commands)+1 && r.IntegrationGateResult != nil:
		c = *r.IntegrationGateResult
	default:
		return false
	}
	if o.Kind == "command" {
		return true
	}
	if o.Kind != stageCheckInvocation || o.Path != "" || o.Quote != "receipt="+c.ReceiptSHA256 {
		return false
	}
	return o.Result == fmt.Sprintf("gate %d command_sha256=%s exit=%d", o.Ordinal, CommandDigest(c.Command), c.ExitCode)
}

func (r *StageTaskCheckResult) validateInvocation(c StageTaskCommandResult, n int, digest string,
	verdict Verdict) error {
	output, err := hex.DecodeString(c.OutputSHA256)
	bound := c
	bound.BindInvocation(r.ID, r.CheckedCommit, n, c.OutputSHA256)
	if err != nil || len(output) != sha256.Size || c != bound || CommandDigest(c.Command) != digest ||
		len(c.OutputTail) > 2048 || (c.ExitCode == 0 && c.OutputTail != "") {
		return fmt.Errorf("invalid independent receipt for command %d", n)
	}
	if c.ExitCode != 0 && verdict == VerdictApproved {
		return fmt.Errorf("command %d exited %d despite approval", n, c.ExitCode)
	}
	return nil
}
