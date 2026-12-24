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
	"encoding/json"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

func assertTaskCheckOutputHolds(t *testing.T, repo *gogit.Repository, task *tidev1.Task, original dispatch.EnvelopeOut) {
	t.Helper()
	for _, scenario := range []string{"Task UID", "run UID", "attempt", "Job UID", "executor UID", "executor input", "base", "candidate", "missing result", "verdict", "transport marker", "Git", "completion time", "terminal reason", "children", "Stage proposal", "negative cost", "token overflow", "endpoint attribution", "missing authority", "held authority", "cancelled"} {
		t.Run("output holds/"+scenario, func(t *testing.T) {
			raw, err := json.Marshal(original)
			if err != nil {
				t.Fatal(err)
			}
			var out dispatch.EnvelopeOut
			if err := json.Unmarshal(raw, &out); err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			writer := TaskCheckOutputWriter{Repository: repo, Task: task, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(context.Context) error { return nil }}
			switch scenario {
			case "Task UID":
				out.TaskUID = "other"
			case "run UID":
				out.LoopRunID = "other"
			case "attempt":
				out.AttemptID = "other"
			case "Job UID":
				out.StageTaskCheck.JobUID = task.Status.StageExecution.JobUID
			case "executor UID":
				out.StageTaskCheck.ExecutorJobUID = "other"
			case "executor input":
				out.StageTaskCheck.InputDigest = "other"
			case "base":
				out.StageTaskCheck.BaseCommit = out.StageTaskCheck.CandidateCommit
			case "candidate":
				out.StageTaskCheck.CandidateCommit = out.StageTaskCheck.BaseCommit
			case "missing result":
				out.StageTaskCheck = nil
			case "verdict":
				out.Verdict.Verdict = "invented"
			case "transport marker":
				out.StageTaskCheck.InfrastructureFailure = dispatch.TaskCheckInferenceTransport
			case "Git":
				out.Git.HeadSHA = out.StageTaskCheck.BaseCommit
			case "completion time":
				out.CompletedAt = time.Unix(1, 0)
			case "terminal reason":
				out.TerminalReason = dispatch.TerminalReasonCapExceeded
			case "children":
				out.ChildCount = 1
			case "Stage proposal":
				out.StageProposal = json.RawMessage(`{"unexpected":true}`)
			case "negative cost":
				out.Usage.EstimatedCostCents = -1
			case "token overflow":
				out.Usage.InputTokens = 1<<63 - 1
				out.Usage.OutputTokens = 1
			case "endpoint attribution":
				out.Usage.EndpointDigest = "unattributed"
			case "missing authority":
				writer.CheckCurrent = nil
			case "held authority":
				writer.CheckCurrent = func(context.Context) error { return context.Canceled }
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			if ref, err := writer.Persist(ctx, out); err == nil || ref != nil {
				t.Fatal("invalid independent output published", scenario, err)
			}
			if _, _, err := RecoverTaskCheckOutput(context.Background(), repo, task); err != ErrTaskCheckOutputMissing {
				t.Fatal("rejected output retained a receipt", scenario, err)
			}
		})
	}
}
