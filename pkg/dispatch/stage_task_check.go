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

// StageTaskCheckContext binds an independent native check to the retained
// executor input and exact integration parents. The Job caller still owns
// current admission, reservations, credentials and suspended activation.
type StageTaskCheckContext struct {
	Version         int     `json:"version"`
	ID              string  `json:"id"`
	ExecutorID      string  `json:"executorID"`
	ExecutorJobUID  string  `json:"executorJobUID"`
	InputDigest     string  `json:"inputDigest"`
	BaseCommit      string  `json:"baseCommit"`
	CandidateCommit string  `json:"candidateCommit"`
	IntegrationGate *string `json:"integrationGate,omitempty"`
	// Criteria are those of the plan that this Task belongs to.
	Criteria []StageCheckCriterion `json:"criteria,omitempty"`
}

// StageTaskCommandResult records a process exit captured outside model tools.
type StageTaskCommandResult struct {
	Command  string `json:"command"`
	ExitCode int    `json:"exitCode"`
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
