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
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Only a check that asks for changes leads to another attempt. That attempt
// starts at the rejected commit, keeps the Task's base and must rebuild to the
// same bytes from archived receipts at every later admission.
func assertCheckedTaskRepair(t *testing.T, source client.Client, original *gogit.Repository, settled *tidev1.Task, input *TaskInput, scenario string) {
	t.Helper()
	ctx := context.Background()
	api, repo := isolateTaskAcceptanceFixture(t, source, original, input)
	task := settled.DeepCopy()
	if err := api.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
		t.Fatal(err)
	}
	rejected := TaskRepairSource{ExecutorID: task.Status.StageExecution.ID, CheckID: task.Status.StageCheckExecution.ID, Attempt: 1}
	repair, err := ReadTaskRepair(ctx, repo, task, rejected)
	if scenario != "repairable" {
		if !errors.Is(err, ErrTaskNotRepairable) || repair != nil {
			t.Fatal("a check that asks for no changes led to a repair", err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	out, err := ReadTaskOutput(ctx, repo, task, *task.Status.StageExecution.Output)
	if err != nil {
		t.Fatal(err)
	}
	if repair.StartCommit != out.Git.HeadSHA || len(repair.Findings) != 1 || !strings.HasPrefix(repair.Findings[0].Summary, "Failed check (exit 7). Its output ends with:\nresult.txt: extra empty lines at EOF\n") {
		t.Fatalf("repair lost the rejected commit or the failed command: %+v", repair)
	}
	for name, changed := range map[string]TaskRepairSource{
		"attempt":       {ExecutorID: rejected.ExecutorID, CheckID: rejected.CheckID, Attempt: 2},
		"missing check": {ExecutorID: rejected.ExecutorID, Attempt: 1},
		"unknown check": {ExecutorID: rejected.ExecutorID, CheckID: "other", Attempt: 1},
		"executor":      {ExecutorID: "other", CheckID: rejected.CheckID, Attempt: 1},
	} {
		if _, err := ReadTaskRepair(ctx, repo, task, changed); err == nil || errors.Is(err, ErrTaskNotRepairable) {
			t.Fatal("repair accepted an unproven source", name, err)
		}
	}
	revised := task.DeepCopy()
	revised.Spec.StageRef.Revision++
	if _, err := ReadTaskRepair(ctx, repo, revised, rejected); err == nil || errors.Is(err, ErrTaskNotRepairable) {
		t.Fatal("repair crossed a Stage revision", err)
	}

	assertRetainedTaskRepair(t, source, original, settled, input, rejected)
	next, err := newTaskInput(ctx, api, repo, task, input.Provider, input.Image, input.Caps, false, &rejected, taskInputVersion)
	if err != nil {
		t.Fatal(err)
	}
	if next.Version != taskInputVersion || next.BaseCommit != input.BaseCommit || next.StartCommit() != out.Git.HeadSHA || input.StartCommit() != input.BaseCommit || next.Prompt != input.Prompt || !reflect.DeepEqual(next.Spec, input.Spec) {
		t.Fatal("repair input changed the approved Task or its base")
	}
	assertTaskRepairDecoding(t, next)
	writer := TaskIntentWriter{Reader: api, Status: api.Status(), Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task, *TaskInput) error { return nil }}
	current, err := writer.Ensure(ctx, task, next, 2, metav1.NewTime(time.Unix(2900, 0)))
	if err != nil {
		t.Fatal(err)
	}
	if CurrentTaskCheck(current) != nil || current.Status.StageCheckExecution == nil || CurrentTaskCheck(task) == nil {
		t.Fatal("the rejected attempt's check speaks for the repair")
	}
	if occupied, err := taskCheckOccupied(current); occupied || err != nil {
		t.Fatal("the rejected attempt's settled check holds verifier capacity", err)
	}
	stored, err := VerifyCurrentTaskInput(ctx, api, repo, current, input.Provider, input.Image, input.Caps)
	if err != nil {
		t.Fatal("retained repair input did not rebuild from its receipts", err)
	}
	envelope, err := stored.Envelope(current.Status.StageExecution)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(envelope.RepairFindings, repair.Findings) || envelope.Prompt != input.Prompt || envelope.Branch != input.Branch {
		t.Fatal("repair findings did not reach the executor beside its approved prompt")
	}
	commands, _, err := TaskAcceptanceContract(stored)
	if err != nil {
		t.Fatal(err)
	}
	if envelope.Verify == nil || envelope.Verify.GateCommand != commands[0] || !reflect.DeepEqual(envelope.Verify.Commands, commands) || len(envelope.PlanCriteria) != len(input.ParentPlan.Acceptance) {
		t.Fatal("the executor does not know the checks and the requirements that decide about its work")
	}
	if err := repo.Storer.RemoveReference(taskCheckSettlementReference(string(task.UID), rejected.CheckID)); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyCurrentTaskInput(ctx, api, repo, current, input.Provider, input.Image, input.Caps); err == nil {
		t.Fatal("repair input verified without the check that asked for it")
	}
}

// An upgrade must not strand a repair that began before it. Its retained input still
// rebuilds to the same bytes, and its Job still gets the same envelope.
func assertRetainedTaskRepair(t *testing.T, source client.Client, original *gogit.Repository, settled *tidev1.Task, input *TaskInput, rejected TaskRepairSource) {
	t.Helper()
	ctx := context.Background()
	api, repo := isolateTaskAcceptanceFixture(t, source, original, input)
	task := settled.DeepCopy()
	if err := api.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
		t.Fatal(err)
	}
	rejected.version = taskRepairInputVersion
	earlier, err := newTaskInput(ctx, api, repo, task, input.Provider, input.Image, input.Caps, false, &rejected, taskRepairInputVersion)
	if err != nil {
		t.Fatal(err)
	}
	writer := TaskIntentWriter{Reader: api, Status: api.Status(), Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task, *TaskInput) error { return nil }}
	current, err := writer.Ensure(ctx, task, earlier, 2, metav1.NewTime(time.Unix(2900, 0)))
	if err != nil {
		t.Fatal(err)
	}
	stored, err := VerifyCurrentTaskInput(ctx, api, repo, current, input.Provider, input.Image, input.Caps)
	if err != nil || stored.Version != taskRepairInputVersion || len(stored.Repair.Findings) != 2 || !strings.HasPrefix(stored.Repair.Findings[0].Summary, "Failed check (exit 7): ") {
		t.Fatal("a repair from before the upgrade no longer rebuilds", err)
	}
	envelope, err := stored.Envelope(current.Status.StageExecution)
	if err != nil {
		t.Fatal(err)
	}
	if envelope.Verify != nil || envelope.PlanCriteria != nil {
		t.Fatal("the envelope of a Job from before the upgrade changed")
	}
}

func assertTaskRepairDecoding(t *testing.T, input *TaskInput) {
	t.Helper()
	raw, err := encodeTaskInput(input)
	if err != nil {
		t.Fatal(err)
	}
	for scenario, change := range map[string]func(*TaskInput){
		"valid":           func(*TaskInput) {},
		"unversioned":     func(in *TaskInput) { in.Version = 3 },
		"missing":         func(in *TaskInput) { in.Version, in.Repair = taskRepairInputVersion, nil },
		"no findings":     func(in *TaskInput) { in.Repair.Findings = nil },
		"blank finding":   func(in *TaskInput) { in.Repair.Findings[0].Summary = " " },
		"unbound finding": func(in *TaskInput) { in.Repair.Findings[0].Summary = strings.Repeat("a", failedCommandMaxBytes+1) },
		"earlier bound": func(in *TaskInput) {
			in.Version, in.Repair.Findings[0].Summary = taskRepairInputVersion, strings.Repeat("a", taskRepairFindingMaxBytes+1)
		},
		"missing executor": func(in *TaskInput) { in.Repair.ExecutorID = "" },
		"start commit":     func(in *TaskInput) { in.Repair.StartCommit = "main" },
	} {
		copied, err := DecodeTaskInput(raw)
		if err != nil {
			t.Fatal(err)
		}
		change(copied)
		encoded, err := canonicalJSON(copied)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := DecodeTaskInput(encoded); (scenario == "valid") != (err == nil) {
			t.Fatal("repair input", scenario, err)
		}
	}
}

func TestFailedTaskRepair(t *testing.T) {
	t.Parallel()
	first := &TaskInput{BaseCommit: "base"}
	earlier := make([]dispatch.RepairFinding, repairFindingsMaxCount)
	for n := range earlier {
		earlier[n].Summary = "earlier"
	}
	second := &TaskInput{BaseCommit: "base", Repair: &TaskRepair{StartCommit: "rejected", Findings: earlier}}
	third := &TaskInput{BaseCommit: "base", Repair: &TaskRepair{StartCommit: "saved", Unchecked: true, Findings: earlier[:1]}}
	saved := &TaskProgress{Commit: "saved", Files: 2}
	used := dispatch.Usage{Iterations: 1, InputTokens: 10}
	for name, tc := range map[string]struct {
		input    *TaskInput
		out      dispatch.EnvelopeOut
		progress *TaskProgress
		start    string
		findings int
		summary  string
	}{
		"reason":                {input: first, out: dispatch.EnvelopeOut{Reason: "declared-output-paths-violation: stray.txt", Usage: used}, start: "base", findings: 1, summary: "The previous attempt failed: declared-output-paths-violation: stray.txt"},
		"terminal reason only":  {input: first, out: dispatch.EnvelopeOut{TerminalReason: dispatch.TerminalReasonToolFailure, Usage: used}, start: "base", findings: 1, summary: "The previous attempt failed: " + string(dispatch.TerminalReasonToolFailure)},
		"after a rejected work": {input: second, out: dispatch.EnvelopeOut{Reason: "no changes", Usage: used}, start: "rejected", findings: repairFindingsMaxCount + 1, summary: "The previous attempt failed: no changes"},
		"provider failure":      {input: first, out: dispatch.EnvelopeOut{Reason: dispatch.ProviderFailureReasonPrefix + " agent-error", Usage: used}},
		"billing exhaustion":    {input: first, out: dispatch.EnvelopeOut{Reason: dispatch.BillingHaltReasonPrefix + " agent-error", Usage: used}},
		"model never ran":       {input: first, out: dispatch.EnvelopeOut{Reason: "invalid envelope"}},

		"out of time": {input: first, out: dispatch.EnvelopeOut{Reason: "wall-clock-exhausted: used 1140 of its 1200 seconds", Usage: used}, start: "base", findings: 1, summary: "The previous attempt failed: wall-clock-exhausted: used 1140 of its 1200 seconds"},
		"out of time with a checkpoint": {input: second, progress: saved, out: dispatch.EnvelopeOut{Reason: "wall-clock-exhausted: used 1140 of its 1200 seconds", Usage: used}, start: "saved", findings: repairFindingsMaxCount + 1,
			summary: "The previous attempt was cut off and left unchecked changes to 2 declared files, which this one starts from. It ended with: wall-clock-exhausted: used 1140 of its 1200 seconds"},
		"out of time again without new work": {input: third, out: dispatch.EnvelopeOut{Reason: "wall-clock-exhausted: x", Usage: used}, start: "saved", findings: 2, summary: "The previous attempt failed: wall-clock-exhausted: x"},
		"killed with a checkpoint": {input: first, progress: saved, out: dispatch.EnvelopeOut{Reason: "terminal Stage Task has no usable output"}, start: "saved", findings: 1,
			summary: "The previous attempt was cut off and left unchecked changes to 2 declared files, which this one starts from. It ended with: terminal Stage Task has no usable output"},
		"killed without one":              {input: first, out: dispatch.EnvelopeOut{Reason: "terminal Stage Task has no usable output"}},
		"stopped before its first reply":  {input: first, out: dispatch.EnvelopeOut{Reason: "terminated: x", Execution: &dispatch.ExecutionReport{EndedBy: dispatch.RunTerminated}}, start: "base", findings: 1, summary: "The previous attempt failed: terminated: x"},
		"provider failure after progress": {input: first, progress: saved, out: dispatch.EnvelopeOut{Reason: dispatch.ProviderFailureReasonPrefix + " agent-error", Usage: used}},
		"billing after progress":          {input: first, progress: saved, out: dispatch.EnvelopeOut{Reason: dispatch.BillingHaltReasonPrefix + " agent-error", Usage: used}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tc.out.ExitCode = 1
			repair, err := failedTaskRepair(tc.input, tidev1.StageTaskExecution{ID: "failed"}, tc.out, tc.progress, taskInputVersion)
			if tc.start == "" {
				if !errors.Is(err, ErrTaskNotRepairable) || repair != nil {
					t.Fatal("a failure outside the work spent a repair", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if repair.ExecutorID != "failed" || repair.CheckID != "" || repair.StartCommit != tc.start || len(repair.Findings) != tc.findings || repair.Findings[0].Summary != tc.summary {
				t.Fatalf("failed attempt's repair: %+v", repair)
			}
			if earlier, err := failedTaskRepair(tc.input, tidev1.StageTaskExecution{ID: "failed"}, tc.out, tc.progress, taskRepairInputVersion); err != nil || len(earlier.Findings) != min(tc.findings, repairFindingsMaxCount) {
				t.Fatal("a repair from before the upgrade no longer rebuilds", err)
			}
			// Work that a check rejected may not be handed in again as it is.
			if repair.Unchecked != (tc.start == "saved") {
				t.Fatal("repair is wrong about whether a check saw its start", repair.Unchecked)
			}
		})
	}
}

// Incident 2026-12-29: a format check failed on one empty line at the end of a file.
// The repair heard of the command and of nine remarks, not of the line, and failed on
// it again. Two of the remarks had not been confirmed and asked for wrong changes.
func TestTaskCheckCauses(t *testing.T) {
	t.Parallel()
	command := "run " + strings.Repeat("c", 3000)
	output := strings.Repeat("compiling\n", 300) + "items.txt: extra empty lines at EOF\nformat check failed"
	remark := dispatch.Finding{Severity: "advisory", Dimension: "requirement", Evidence: "Another look at the text did not confirm this."}
	out := dispatch.EnvelopeOut{
		Verdict: &dispatch.GateDecision{Verdict: dispatch.VerdictRepairable, Findings: []dispatch.Finding{
			remark, {Severity: "blocker", Dimension: "requirement", Evidence: "sub adds", SuggestedFix: "subtract"}, remark,
			{Severity: "blocker", Dimension: "gate-command", Evidence: "command 'run' exited with exit_code=1"}}},
		StageTaskCheck: &dispatch.StageTaskCheckResult{
			Commands:              []dispatch.StageTaskCommandResult{{Command: "passes"}, {Command: command, ExitCode: 1, OutputTail: output}},
			IntegrationGateResult: &dispatch.StageTaskCommandResult{Command: "gate", ExitCode: 3}},
	}
	got := taskCheckCauses(out)
	if len(got) != 3 {
		t.Fatalf("causes: %+v", got)
	}
	failed := got[0].Summary
	if !strings.HasPrefix(failed, "Failed check (exit 1). Its output ends with:\n") || !strings.Contains(failed, "items.txt: extra empty lines at EOF\nformat check failed\nThe command: run ccc") || len(failed) > failedCommandMaxBytes {
		t.Fatalf("the reason of the failure is not told: %d bytes, %q", len(failed), failed)
	}
	if got[1].Summary != "Failed integration gate (exit 3): gate" || got[2].Summary != "sub adds Suggested fix: subtract" {
		t.Fatalf("causes: %+v", got[1:])
	}
	// The Stage's own repair has less room: the reason goes before the command.
	if short := FailedCommandCause("Failed check", out.StageTaskCheck.Commands[1], 120); len(short) > 120 || !strings.HasSuffix(short, "format check failed") {
		t.Fatalf("short cause: %q", short)
	}

	many := out
	many.Verdict = &dispatch.GateDecision{Verdict: dispatch.VerdictRepairable}
	for range taskRepairFindingsMaxCount + 5 {
		many.Verdict.Findings = append(many.Verdict.Findings, dispatch.Finding{Severity: "blocker", Evidence: "wrong"})
	}
	if got := taskCheckCauses(many); len(got) != taskRepairFindingsMaxCount {
		t.Fatalf("%d causes", len(got))
	}
	// A check that asks for changes without a blocker still says what it saw.
	out.Verdict.Findings, out.StageTaskCheck = []dispatch.Finding{remark}, &dispatch.StageTaskCheckResult{}
	if got := taskCheckCauses(out); len(got) != 1 || got[0].Summary != remark.Evidence {
		t.Fatalf("remarks: %+v", got)
	}
}

func TestTaskCheckFindings(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("é", taskRepairFindingMaxBytes)
	out := dispatch.EnvelopeOut{
		Verdict: &dispatch.GateDecision{Verdict: dispatch.VerdictRepairable, Summary: "summary", Findings: []dispatch.Finding{
			{Severity: "BLOCKER", Evidence: "sub adds", SuggestedFix: "subtract"}, {SuggestedFix: "only a fix"}, {}, {Evidence: long}}},
		StageTaskCheck: &dispatch.StageTaskCheckResult{Commands: []dispatch.StageTaskCommandResult{{Command: "passes"}, {Command: "fails", ExitCode: 2}}, IntegrationGateResult: &dispatch.StageTaskCommandResult{Command: "gate", ExitCode: 3}},
	}
	got := taskCheckFindings(out)
	want := []string{"Failed check (exit 2): fails", "Failed integration gate (exit 3): gate", "sub adds Suggested fix: subtract", "only a fix", long[:taskRepairFindingMaxBytes]}
	if len(got) != len(want) {
		t.Fatalf("findings: %+v", got)
	}
	for n := range want {
		if got[n].Summary != want[n] {
			t.Fatalf("finding %d: %q", n, got[n].Summary)
		}
	}
	out.Verdict.Findings, out.StageTaskCheck = []dispatch.Finding{{}}, &dispatch.StageTaskCheckResult{}
	if got := taskCheckFindings(out); len(got) != 1 || !strings.HasSuffix(got[0].Summary, "summary") {
		t.Fatalf("a verdict without readable findings told the executor nothing: %+v", got)
	}
}
