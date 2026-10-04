package main

import (
	"context"
	"fmt"
	"io"

	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

// runStageOutcomeCheckout prepares the exact already-integrated Stage subject.
// It changes neither Project branches nor acceptance or accounting state.
func runStageOutcomeCheckout(ctx context.Context, cfg pushConfig, stderr io.Writer) int {
	dir, err := pkggit.AddStageOutcomeWorktree(ctx, cfg.Repo, cfg.UID, cfg.Branch)
	if err != nil {
		fmt.Fprintf(stderr, "tide-push: stage-outcome-checkout: %v\n", err)
		return exitGenericFail
	}
	fmt.Fprintf(stderr, "tide-push: stage-outcome-checkout: provisioned %s @ %s -> %s\n", cfg.UID, cfg.Branch, dir)
	return exitSuccess
}
