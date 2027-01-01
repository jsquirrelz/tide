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
	"slices"
	"strings"
	"testing"
)

func TestStageCheckInvocationBinding(t *testing.T) {
	r := StageTaskCheckResult{StageTaskCheckContext: StageTaskCheckContext{ID: "check", CommandDigests: []string{CommandDigest("first"), CommandDigest("second")}}, CheckedCommit: "tree", Commands: []StageTaskCommandResult{{Command: "first"}, {Command: "second"}}}
	for i := range r.Commands {
		r.Commands[i].BindInvocation(r.ID, r.CheckedCommit, i+1, CommandDigest("stdout"))
	}
	// Python bound_result(("first", 0, "stdout"), "check", "tree", 1).
	if r.Commands[0].ReceiptSHA256 != "1b02025e4039305d1d59d04ea5e32f233464fd6e09bd2ba2c9d283e34b1355c0" {
		t.Fatal("worker and controller disagree")
	}
	if err := r.ValidateInvocations(VerdictApproved); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*StageTaskCheckResult){
		"missing":      func(c *StageTaskCheckResult) { c.Commands = c.Commands[:1] },
		"duplicated":   func(c *StageTaskCheckResult) { c.Commands[1] = c.Commands[0] },
		"reordered":    func(c *StageTaskCheckResult) { slices.Reverse(c.Commands) },
		"substituted":  func(c *StageTaskCheckResult) { c.Commands[1].Command = "changed" },
		"other commit": func(c *StageTaskCheckResult) { c.CheckedCommit = "changed" },
		"other job":    func(c *StageTaskCheckResult) { c.ID = "changed" },
		"forged exit":  func(c *StageTaskCheckResult) { c.Commands[1].ExitCode = 7 },
		"output":       func(c *StageTaskCheckResult) { c.Commands[1].OutputSHA256 = CommandDigest("other") },
	} {
		t.Run(name, func(t *testing.T) {
			c := r
			c.Commands = slices.Clone(r.Commands)
			change(&c)
			if c.ValidateInvocations(VerdictRepairable) == nil {
				t.Fatal("accepted invalid evidence")
			}
		})
	}
	r.Commands[1].ExitCode = 9
	r.Commands[1].BindInvocation(r.ID, r.CheckedCommit, 2, CommandDigest("failure"))
	if err := r.ValidateInvocations(VerdictApproved); err == nil || !strings.Contains(err.Error(), "command 2 exited 9") {
		t.Fatal(err)
	}
	if err := r.ValidateInvocations(VerdictRepairable); err != nil {
		t.Fatal(err)
	}
}

func TestIntegrationInvocationEvidence(t *testing.T) {
	cmd := "isolate -- run checks"
	r := StageTaskCheckResult{
		StageTaskCheckContext: StageTaskCheckContext{ID: "check", CommandDigests: []string{CommandDigest(cmd)}, IntegrationGate: &cmd},
		CheckedCommit:         "tree", Commands: []StageTaskCommandResult{{Command: cmd}}, IntegrationGateResult: &StageTaskCommandResult{Command: cmd}}
	r.Commands[0].BindInvocation(r.ID, r.CheckedCommit, 1, CommandDigest(""))
	r.IntegrationGateResult.BindInvocation(r.ID, r.CheckedCommit, 2, CommandDigest(""))
	observation := StageCheckObservation{Kind: "invocation", Ordinal: 2, Quote: "receipt=" + r.IntegrationGateResult.ReceiptSHA256,
		Result: "gate 2 command_sha256=" + CommandDigest(cmd) + " exit=0", Sentences: []int{1}, Situation: "integration", Outcome: StageCheckAgrees}
	r.Requirements = []StageCheckRequirement{{ID: "run", Sentences: []string{"Run the check"}, Observations: []StageCheckObservation{observation}}}
	if err := r.ValidateEvidence(VerdictApproved); err != nil {
		t.Fatal(err)
	}
	if ValidateStageCheckEvidence(r.Requirements, VerdictApproved) == nil {
		t.Fatal("accepted unbound invocation")
	}
	legacy := r
	legacy.CommandDigests = nil
	if legacy.ValidateEvidence(VerdictApproved) == nil {
		t.Fatal("accepted invocation on legacy input")
	}
	r.Requirements[0].Observations[0].Outcome = ""
	if r.ValidateEvidence(VerdictApproved) == nil {
		t.Fatal("accepted invocation with no independent comparison")
	}
	output := observation
	output.Kind, output.Quote = "command", "printed evidence"
	r.Requirements[0].Observations[0] = output
	if err := r.ValidateEvidence(VerdictApproved); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*StageCheckObservation){
		func(o *StageCheckObservation) { o.Ordinal = 1 }, func(o *StageCheckObservation) { o.Ordinal = 0 }, func(o *StageCheckObservation) { o.Ordinal = 3 },
		func(o *StageCheckObservation) { o.Quote = "receipt=" + r.Commands[0].ReceiptSHA256 }, func(o *StageCheckObservation) { o.Result = "printed success" },
	} {
		bad := observation
		change(&bad)
		r.Requirements[0].Observations[0] = bad
		if r.ValidateInvocations(VerdictApproved) == nil {
			t.Fatalf("accepted changed invocation %+v", bad)
		}
	}
}
