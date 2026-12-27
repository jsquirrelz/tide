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

package taskattempts

import (
	"strings"
	"testing"
	"time"

	"github.com/jsquirrelz/tide/pkg/dispatch"
)

func TestTextSaysWhatHappenedAndWhatFollows(t *testing.T) {
	t.Parallel()
	start, saved := strings.Repeat("a", 40), strings.Repeat("b", 40)
	cents := int64(37)
	history := &History{Project: "queue", Namespace: "team", Tasks: []Task{{Name: "task-1", Key: "write-docs", Stage: "stage-1", Revision: 2, Attempts: []Attempt{
		{Number: 1, State: "Failed", RequestedAt: time.Unix(1000, 0), StartCommit: start, WallClockSeconds: 1200, RoundLimit: 100, Reason: "wall-clock-exhausted:\nused 1140 of its 1200 seconds", SettledCents: &cents,
			Usage:      &dispatch.Usage{InputTokens: 3000, CacheReadTokens: 1000, OutputTokens: 200, CostUnknown: true},
			Checkpoint: &Checkpoint{Commit: saved, Files: 2}, Next: "attempt 2 followed",
			Execution: &dispatch.ExecutionReport{EndedBy: dispatch.RunWallClock, WallClockSeconds: 1200, FinishSeconds: 60, ElapsedSeconds: 1140, ModelSeconds: 921.4, ToolSeconds: 213, WaitedSeconds: 5, Rounds: 78, RoundLimit: 100, CostLimitCents: 900,
				LastRequest: &dispatch.RequestReport{RemainingSeconds: 80.2, LimitSeconds: 600, TimeoutSeconds: 20.2, Seconds: 18.6}, CheckpointProblem: "'a' is not a regular file"}},
		{Number: 2, State: "Completed", RequestedAt: time.Unix(3000, 0), StartCommit: saved, StartUnchecked: true, Candidate: start, Next: "its independent check decides",
			Execution: &dispatch.ExecutionReport{EndedBy: dispatch.RunFinished, ElapsedSeconds: 60, Rounds: 3, RoundLimit: 100}},
	}}, {Name: "task-2", Stage: "stage-1", Revision: 1, Attempts: []Attempt{
		// Written by a worker that reported no details.
		{Number: 1, State: "Failed", WallClockSeconds: 1200, RoundLimit: 100, Reason: "provider-failure: agent-error: Request timed out.", Next: "nothing, because a provider's failure is not retried by itself"},
		{Number: 2, State: "Running", WallClockSeconds: 7200, RoundLimit: 300},
	}}}}
	want := `Task write-docs (task-1), Stage stage-1 revision 2
  Attempt 1: Failed, ended by wall-clock
    reason       wall-clock-exhausted: used 1140 of its 1200 seconds
    time         used 19m0s of 20m0s, the last 1m0s kept to finish; model 15m21s, tools 3m33s, waiting for the provider 5s
    replies      78 of 100
    last request took 19s; allowed 20s, normally 10m0s; 1m20s were left
    tokens       3000 in (1000 cached), 200 out
    cost         37 cents reserved, the real cost is unknown, of at most 900
    started from ` + start + `
    kept         ` + saved + `, 2 changed files that nothing has checked
    not kept     the newest work: 'a' is not a regular file
    next         attempt 2 followed
  Attempt 2: Completed
    time         used 1m0s; model 0s, tools 0s
    replies      3 of 100
    started from ` + saved + `, an earlier attempt's unchecked work
    handed in    ` + start + `
    next         its independent check decides

Task task-2, Stage stage-1 revision 1
  Attempt 1: Failed
    reason       provider-failure: agent-error: Request timed out.
    limits       20m0s and 100 replies
    kept         nothing
    next         nothing, because a provider's failure is not retried by itself
  Attempt 2: Running
    limits       2h0m0s and 300 replies
`
	if got := history.Text(); got != want {
		t.Fatalf("text:\n%s\nwant:\n%s", got, want)
	}
	if got := (&History{Project: "queue"}).Text(); got != "Project queue has no executor attempts yet.\n" {
		t.Fatal(got)
	}
}
