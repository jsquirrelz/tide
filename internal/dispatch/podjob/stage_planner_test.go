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

package podjob

import (
	"slices"
	"strings"
	"testing"
)

func TestStagePlannerSnapshotCheckout(t *testing.T) {
	opts := buildPlannerTestOptions()
	opts.Level = "stage"
	opts.ReadOnly = true
	opts.EnvelopeSeatSuffix = "-attempt-one"
	opts.WorktreeCheckoutImage = "checkout:test"
	opts.WorktreeBranch = strings.Repeat("a", 40)
	job := BuildJobSpec(opts)
	found := false
	for _, c := range job.Spec.Template.Spec.InitContainers {
		if c.Name == "worktree-checkout" {
			found = true
			if !containsArg(c.Args, "--uid="+string(opts.ParentObj.GetUID())+opts.EnvelopeSeatSuffix) || !containsArg(c.Args, "--branch="+opts.WorktreeBranch) {
				t.Fatal("checkout is not bound to attempt and commit")
			}
		}
	}
	if !found {
		t.Fatal("Stage planner has no immutable snapshot checkout")
	}
	for _, c := range job.Spec.Template.Spec.Containers {
		if c.Name == ContainerNameSubagent {
			found = false
			for _, e := range c.Env {
				if e.Name == "TIDE_WORKTREE_DIR" && e.Value == "/workspace/worktrees/"+string(opts.ParentObj.GetUID())+opts.EnvelopeSeatSuffix {
					found = true
				}
			}
			if !found {
				t.Fatal("runtime reads a different worktree")
			}
		}
	}
}

func containsArg(args []string, expected string) bool {
	return slices.Contains(args, expected)
}
