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
	"errors"
	"strings"
	"testing"

	"github.com/jsquirrelz/tide/pkg/dispatch"
)

func disputeFixture() (TaskDispute, dispatch.EnvelopeOut) {
	const file = "src/main.txt"
	d := TaskDispute{Target: VerificationTarget{UID: "task", ProjectUID: "project", StageUID: "stage", Revision: 2, Digest: strings.Repeat("a", 64), ExecutionID: "check"}, OutputSHA256: strings.Repeat("b", 64), Paths: []string{file}, Reason: "Missing boundary case"}
	command := "check"
	r := &dispatch.StageTaskCheckResult{StageTaskCheckContext: dispatch.StageTaskCheckContext{ID: "check", CommandDigests: []string{dispatch.CommandDigest(command)}, IntegrationGate: &command}, CheckedCommit: strings.Repeat("c", 40),
		Commands: []dispatch.StageTaskCommandResult{{Command: command}}, IntegrationGateResult: &dispatch.StageTaskCommandResult{Command: command},
		Requirements: []dispatch.StageCheckRequirement{{ID: "instructions", Sentences: []string{"Check every boundary."}, Observations: []dispatch.StageCheckObservation{
			{Outcome: dispatch.StageCheckDisputed, Sentence: 1, Sentences: []int{1}, Kind: "content", Path: file, Quote: "case", Result: "partial", Situation: "boundary"},
			{Outcome: dispatch.StageCheckDisputed, Sentence: 1, Sentences: []int{1}, Kind: "content", Path: "docs.md", Quote: "case", Result: "partial", Situation: "boundary"},
		}}},
	}
	r.Commands[0].BindInvocation(r.ID, r.CheckedCommit, 1, dispatch.CommandDigest("ok"))
	r.IntegrationGateResult.BindInvocation(r.ID, r.CheckedCommit, 2, dispatch.CommandDigest("ok"))
	out := dispatch.EnvelopeOut{StageTaskCheck: r, TerminalReason: dispatch.TerminalReasonCompleted, Verdict: &dispatch.GateDecision{Verdict: dispatch.VerdictBlocked, Findings: []dispatch.Finding{{Dimension: "disputed-requirement", Severity: "blocker"}, {Dimension: "other", Severity: "advisory"}}}}
	return d, out
}

func TestTaskDisputeEvidence(t *testing.T) {
	d, out := disputeFixture()
	declared := []string{"src/main.txt", "docs.md", "other.txt"}
	findings, err := d.findings(out, declared)
	if err != nil || len(findings) != 1 {
		t.Fatal("unexpected selection", err)
	}
	c := findings[0].Cause
	if c.Expected != "Check every boundary." || c.Observed != d.Reason || c.CheckedCommit != out.StageTaskCheck.CheckedCommit || len(c.Preserve) != 2 || c.Paths[0] != d.Paths[0] || !strings.HasSuffix(c.Evidence, d.OutputSHA256) {
		t.Fatal("lost dispute provenance")
	}
	d.Paths = append(d.Paths, "docs.md")
	if f, err := d.findings(out, declared); err != nil || len(f) != 2 {
		t.Fatal("multi-file repair", err)
	}
	if _, err := d.findings(out, declared[:1]); !errors.Is(err, ErrRepairEvidence) {
		t.Fatal("widened declared scope")
	}
	for name, mutate := range map[string]func(*TaskDispute, *dispatch.EnvelopeOut){
		"wrong check": func(d *TaskDispute, _ *dispatch.EnvelopeOut) { d.Target.ExecutionID = "other" },
		"no dispute":  func(_ *TaskDispute, o *dispatch.EnvelopeOut) { o.StageTaskCheck.Requirements = nil },
		"unmatched":   func(d *TaskDispute, _ *dispatch.EnvelopeOut) { d.Paths = append(d.Paths, "other.txt") },
		"unstated": func(_ *TaskDispute, o *dispatch.EnvelopeOut) {
			o.StageTaskCheck.Requirements[0].Observations[0].Guessed = "outside value"
		},
		"wrong sentence": func(_ *TaskDispute, o *dispatch.EnvelopeOut) {
			o.StageTaskCheck.Requirements[0].Observations[0].Sentence = 2
		},
		"different blocker": func(_ *TaskDispute, o *dispatch.EnvelopeOut) { o.Verdict.Findings[1].Severity = "blocker" },
		"unverified":        func(_ *TaskDispute, o *dispatch.EnvelopeOut) { o.StageTaskCheck.CommandDigests = nil },
		"tamper":            func(_ *TaskDispute, o *dispatch.EnvelopeOut) { o.StageTaskCheck.Commands[0].Command = "changed" },
		"failed gate": func(_ *TaskDispute, o *dispatch.EnvelopeOut) {
			r := o.StageTaskCheck
			r.IntegrationGateResult.ExitCode = 1
			r.IntegrationGateResult.BindInvocation(r.ID, r.CheckedCommit, 2, dispatch.CommandDigest("failed"))
		},
		"infrastructure": func(_ *TaskDispute, o *dispatch.EnvelopeOut) {
			o.StageTaskCheck.InfrastructureFailure = dispatch.TaskCheckStopped
		},
		"approved": func(_ *TaskDispute, o *dispatch.EnvelopeOut) { o.Verdict.Verdict = dispatch.VerdictApproved },
	} {
		request, receipt := disputeFixture()
		mutate(&request, &receipt)
		if _, err := request.findings(receipt, declared); !errors.Is(err, ErrRepairEvidence) {
			t.Error(name, err)
		}
	}
}
