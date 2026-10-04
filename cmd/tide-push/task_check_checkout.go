package main

import (
	"context"
	"fmt"
	"io"

	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

// runTaskCheckCheckout prepares a private exact-commit integration checkpoint.
// It does not publish a Project branch, push, or imply Task acceptance.
func runTaskCheckCheckout(ctx context.Context, cfg pushConfig, stderr io.Writer) int {
	dir, checkpoint, err := pkggit.AddTaskCheckWorktree(ctx, cfg.Repo, cfg.UID, cfg.Branch, cfg.CandidateCommit)
	if err != nil {
		fmt.Fprintf(stderr, "tide-push: task-check-checkout: %v\n", err)
		return exitGenericFail
	}
	fmt.Fprintf(stderr, "tide-push: task-check-checkout: provisioned %s @ %s -> %s\n", cfg.UID, checkpoint, dir)
	return exitSuccess
}
