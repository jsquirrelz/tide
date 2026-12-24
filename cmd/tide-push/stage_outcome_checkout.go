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
