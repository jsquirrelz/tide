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
	dir, checkpoint, err := pkggit.AddReviewedTaskCheckWorktree(
		ctx, cfg.Repo, cfg.UID, cfg.Branch, cfg.CandidateCommit, cfg.ReviewSource)
	if err != nil {
		fmt.Fprintf(stderr, "tide-push: task-check-checkout: %v\n", err)
		return exitGenericFail
	}
	fmt.Fprintf(stderr, "tide-push: task-check-checkout: provisioned %s @ %s -> %s\n", cfg.UID, checkpoint, dir)
	return exitSuccess
}
