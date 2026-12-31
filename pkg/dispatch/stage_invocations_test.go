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
