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
	"fmt"
	"regexp"
)

// TaskProgressReferencePrefix is the namespace of the references that running
// workers move. No other reference changes while its owner runs.
const TaskProgressReferencePrefix = "refs/tide/task-progress/"

// TaskProgressReference names the one checkpoint of an executor attempt. The
// worker writes it (verifier/checkpoint.py); execution_report_golden.json pins
// both sides. Hashes make it a valid, fixed-width name for any identity.
func TaskProgressReference(taskUID, attemptID string) string {
	owner, attempt := sha256.Sum256([]byte(taskUID)), sha256.Sum256([]byte(attemptID))
	return fmt.Sprintf("%s%x/%x", TaskProgressReferencePrefix, owner, attempt)
}

// RunEnd says why a worker's model loop ended. The worker decides it from the
// error itself, so a limit of the worker is never taken for a provider's failure.
type RunEnd string

const (
	// RunFinished: the model ended the loop itself.
	RunFinished RunEnd = "finished"
	// RunWallClock: the worker stopped because Caps.WallClockSeconds was nearly
	// used up. The provider did nothing wrong.
	RunWallClock RunEnd = "wall-clock"
	// RunModelRounds: Caps.Iterations was used up.
	RunModelRounds RunEnd = "model-rounds"
	// RunRepeatedCalls: the model made the same calls, or the same error, again and again.
	RunRepeatedCalls RunEnd = "repeated-calls"
	// RunNoProgress: the model kept busy without changing a file it may change.
	RunNoProgress RunEnd = "no-progress"
	// RunProviderTimeout: the provider did not answer within the time a request is normally allowed.
	RunProviderTimeout RunEnd = "provider-timeout"
	// RunProviderUnavailable: a lost connection, a rate limit or a server error.
	RunProviderUnavailable RunEnd = "provider-unavailable"
	// RunBilling: the provider's credit or quota is exhausted.
	RunBilling RunEnd = "billing"
	// RunTerminated: the worker was asked to stop from outside.
	RunTerminated RunEnd = "terminated"
	// RunBudget: another reply would have cost more than the Project's budget had left.
	RunBudget RunEnd = "budget"
	// RunTokenLimit: Caps.InputTokens or Caps.OutputTokens was used up.
	RunTokenLimit RunEnd = "token-limit"
	// RunError: anything else.
	RunError RunEnd = "error"
)

// Valid reports whether e is one of the values above.
func (e RunEnd) Valid() bool {
	switch e {
	case RunFinished, RunWallClock, RunModelRounds, RunRepeatedCalls, RunNoProgress,
		RunProviderTimeout, RunProviderUnavailable, RunBilling, RunTerminated, RunBudget, RunTokenLimit, RunError:
		return true
	}
	return false
}

// ExecutionReport says what a Stage dispatch's model loop did with its limits.
// It is diagnostic: no field accepts work, and the controller verifies a
// checkpoint from its reference, never from this report.
type ExecutionReport struct {
	EndedBy RunEnd `json:"endedBy"`

	// WallClockSeconds is the limit, and FinishSeconds the part of it that was
	// kept back to save and report the work. Both are absent without a limit.
	WallClockSeconds int     `json:"wallClockSeconds,omitempty"`
	FinishSeconds    int     `json:"finishSeconds,omitempty"`
	ElapsedSeconds   float64 `json:"elapsedSeconds"`

	// CostLimitCents is what the attempt was allowed to spend, or absent.
	CostLimitCents int64 `json:"costLimitCents,omitempty"`

	// ModelSeconds went into requests, ToolSeconds into everything between them,
	// and WaitedSeconds into waiting for a provider that was busy.
	ModelSeconds  float64 `json:"modelSeconds"`
	ToolSeconds   float64 `json:"toolSeconds"`
	WaitedSeconds float64 `json:"waitedSeconds,omitempty"`

	// Rounds is the number of replies received.
	Rounds     int `json:"rounds"`
	RoundLimit int `json:"roundLimit"`

	LastRequest *RequestReport `json:"lastRequest,omitempty"`

	// StartCommit is what the attempt's worktree was checked out at.
	StartCommit string            `json:"startCommit,omitempty"`
	Checkpoint  *CheckpointReport `json:"checkpoint,omitempty"`
	// CheckpointProblem says why the newest work is in no checkpoint.
	CheckpointProblem string `json:"checkpointProblem,omitempty"`
}

// RequestReport is the last request that a loop sent.
type RequestReport struct {
	// RemainingSeconds of the wall clock when it was sent.
	RemainingSeconds float64 `json:"remainingSeconds,omitempty"`
	// LimitSeconds is what a request is normally allowed, TimeoutSeconds what
	// this one got. A smaller timeout is the worker's own limit.
	LimitSeconds   float64 `json:"limitSeconds"`
	TimeoutSeconds float64 `json:"timeoutSeconds"`
	Seconds        float64 `json:"seconds"`
}

// CheckpointReport is the last checkpoint of an executor's unfinished work.
type CheckpointReport struct {
	Commit         string  `json:"commit"`
	SavedAtSeconds float64 `json:"savedAtSeconds"`
	Files          int     `json:"files"`
	Bytes          int64   `json:"bytes"`
	Saves          int     `json:"saves"`
}

// MaxCheckpointProblemBytes bounds ExecutionReport.CheckpointProblem.
const MaxCheckpointProblemBytes = 512

var reportCommit = regexp.MustCompile("^[0-9a-f]{40}$")

// Validate refuses a report that no worker writes.
func (r *ExecutionReport) Validate() error {
	if r == nil {
		return nil
	}
	if !r.EndedBy.Valid() {
		return fmt.Errorf("execution report has unknown end %q", r.EndedBy)
	}
	seconds := []float64{r.ElapsedSeconds, r.ModelSeconds, r.ToolSeconds, r.WaitedSeconds}
	if last := r.LastRequest; last != nil {
		seconds = append(seconds, last.LimitSeconds, last.TimeoutSeconds, last.Seconds)
	}
	for _, value := range seconds {
		if value < 0 {
			return fmt.Errorf("execution report has a negative duration")
		}
	}
	if min(r.WallClockSeconds, r.FinishSeconds, r.Rounds, r.RoundLimit) < 0 || r.CostLimitCents < 0 ||
		len(r.CheckpointProblem) > MaxCheckpointProblemBytes ||
		r.StartCommit != "" && !reportCommit.MatchString(r.StartCommit) {
		return fmt.Errorf("execution report is out of bounds")
	}
	if c := r.Checkpoint; c != nil && (!reportCommit.MatchString(c.Commit) ||
		c.SavedAtSeconds < 0 || c.Files < 1 || c.Bytes < 0 || c.Saves < 1) {
		return fmt.Errorf("execution report names no usable checkpoint")
	}
	return nil
}
