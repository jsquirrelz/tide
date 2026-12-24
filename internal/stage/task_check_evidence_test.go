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
	"reflect"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

func assertNativeTaskCheckEvidence(t *testing.T, repo *gogit.Repository, task *tidev1.Task, integration TaskIntegrationEvidence, original TaskVerificationEvidence) {
	t.Helper()
	t.Run("native independent check evidence", func(t *testing.T) {
		assertDurableTaskCheckIntent(t, repo, task, integration.BaseCommit)
		expected := dispatch.StageTaskCheckContext{Version: 1, ID: "tide-stage-check-" + strings.Repeat("a", 40),
			ExecutorID: task.Status.StageExecution.ID, ExecutorJobUID: task.Status.StageExecution.JobUID,
			InputDigest: task.Status.StageExecution.Input.SHA256, BaseCommit: integration.BaseCommit, CandidateCommit: integration.CandidateCommit}
		jobUID := "native-checker-job"
		result := &dispatch.StageTaskCheckResult{StageTaskCheckContext: expected, JobUID: jobUID,
			CheckedCommit: integration.IntegratedCommit, Commands: []dispatch.StageTaskCommandResult{{Command: original.Commands[0].Command, ExitCode: 0}},
			Artifacts: []dispatch.StageTaskArtifactCheck{{Path: original.Artifacts[0].Path, SHA256: original.Artifacts[0].SHA256}}}
		out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut,
			TaskUID: string(task.UID), LoopRunID: string(task.UID), AttemptID: expected.ID, CompletedAt: time.Unix(2000, 0),
			TerminalReason: dispatch.TerminalReasonCompleted, Git: &dispatch.GitOutput{HeadSHA: integration.IntegratedCommit},
			Verdict: &dispatch.GateDecision{Verdict: dispatch.VerdictApproved}, StageTaskCheck: result}
		merge, checks, err := TaskCheckEvidence(context.Background(), repo, task, expected, jobUID, out)
		if err != nil || !reflect.DeepEqual(merge, integration) || checks.ID != expected.ID || checks.JobUID != jobUID || checks.Artifacts[0].ExecutionID != expected.ID {
			t.Fatal("native check output did not bind retained acceptance evidence", err)
		}
		for _, mutation := range []string{"context", "Job", "subject", "run", "attempt", "timestamp", "terminal", "transport marker", "Git", "failed command", "missing command", "artifact", "blocked", "gate", "children"} {
			t.Run(mutation, func(t *testing.T) {
				raw, err := json.Marshal(out)
				if err != nil {
					t.Fatal(err)
				}
				var changed dispatch.EnvelopeOut
				if err := json.Unmarshal(raw, &changed); err != nil {
					t.Fatal(err)
				}
				switch mutation {
				case "context":
					changed.StageTaskCheck.InputDigest = strings.Repeat("f", 64)
				case "Job":
					changed.StageTaskCheck.JobUID = task.Status.StageExecution.JobUID
				case "subject":
					changed.TaskUID = "other"
				case "run":
					changed.LoopRunID = "other"
				case "attempt":
					changed.AttemptID = "other"
				case "timestamp":
					changed.CompletedAt = time.Unix(1, 0)
				case "terminal":
					changed.TerminalReason = dispatch.TerminalReasonToolFailure
				case "transport marker":
					changed.StageTaskCheck.InfrastructureFailure = dispatch.TaskCheckInferenceTransport
				case "Git":
					changed.Git.HeadSHA = expected.BaseCommit
				case "failed command":
					changed.StageTaskCheck.Commands[0].ExitCode = 9
				case "missing command":
					changed.StageTaskCheck.Commands = nil
				case "artifact":
					changed.StageTaskCheck.Artifacts[0].SHA256 = strings.Repeat("f", 64)
				case "blocked":
					changed.Verdict.Verdict = dispatch.VerdictBlocked
				case "gate":
					changed.StageTaskCheck.IntegrationGateResult = &dispatch.StageTaskCommandResult{Command: "undeclared", ExitCode: 0}
				case "children":
					changed.ChildCount = 1
				}
				if _, _, err := TaskCheckEvidence(context.Background(), repo, task, expected, jobUID, changed); err == nil {
					t.Fatal("changed native check evidence accepted")
				}
			})
		}
	})
}
