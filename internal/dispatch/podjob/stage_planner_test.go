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
