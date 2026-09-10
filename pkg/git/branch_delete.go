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

package git

import (
	"context"
	"errors"
	"fmt"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	gitclient "github.com/go-git/go-git/v5/plumbing/transport/http"
)

// DeleteBranch deletes refs/heads/<branch> on the origin remote using the
// SAME x-access-token BasicAuth/PAT credential surface as Push (T-59-04-03
// — a destructive git op must never open a new credential path). The caller
// (59-10) restricts the set to this round's own tide/wt-<sibling-uid>
// branches minus the winner (T-59-04-01), and DeleteBranch enforces the
// same [TaskBranchPrefix] allowlist itself as belt-and-braces (Phase 59
// code review WR-03): any ref outside tide/wt-<uid> — main, the run branch
// this credential just pushed to, a fully-qualified refs/heads/... string —
// is refused BEFORE any git operation, so a mis-computed winner UID, a
// stale branch list, or a future second caller can never delete an
// arbitrary remote branch with production credentials.
//
// Assumption A1 (RESEARCH Open Question 2) resolved by
// branch_delete_test.go's spike (TestDeleteBranchSpikeConfirmsEmptySourceRefspec):
// an EMPTY-SOURCE refspec — config.RefSpec(":refs/heads/<branch>") — pushed
// through PushContext deletes the remote ref. go-git's
// packp.Command.Action() classifies a command whose local side resolves to
// the zero hash (nothing to push) as a Delete, so the wire protocol issues
// a delete for the remote ref.
//
// Deleting an already-absent branch is an idempotent no-op
// (TestDeleteBranchAlreadyAbsent spike-confirmed): go-git surfaces
// gogit.NoErrAlreadyUpToDate for an empty-source refspec against a ref the
// remote never had (the same sentinel Push's own callers already treat as
// success — see cmd/tide-push's NoErrAlreadyUpToDate handling), so
// DeleteBranch swallows it rather than returning a named error. 59-10's
// caller can therefore double-delete safely; any OTHER push error is
// wrapped and returned.
//
// Cancellation propagates through ctx.
func DeleteBranch(ctx context.Context, repo *gogit.Repository, branch, pat string) error {
	if repo == nil {
		return fmt.Errorf("git delete-branch: nil repo")
	}
	if branch == "" {
		return fmt.Errorf("git delete-branch: empty branch")
	}
	// WR-03 fail-closed allowlist: only a real tide/wt-<uid> task branch may
	// ever be deleted. The prefix match (with a non-empty UID suffix)
	// structurally excludes main/master, run branches, and fully-qualified
	// refs/heads/... spellings — no denylist to keep in sync.
	if !strings.HasPrefix(branch, TaskBranchPrefix) || len(branch) == len(TaskBranchPrefix) {
		return fmt.Errorf("git delete-branch: refusing %q — only %s<uid> task branches may be pruned",
			branch, TaskBranchPrefix)
	}

	refSpec := config.RefSpec(fmt.Sprintf(":refs/heads/%s", branch))
	opts := &gogit.PushOptions{
		RemoteName: "origin",
		RefSpecs:   []config.RefSpec{refSpec},
		Auth: &gitclient.BasicAuth{
			Username: "x-access-token",
			Password: pat,
		},
	}
	if err := repo.PushContext(ctx, opts); err != nil {
		if errors.Is(err, gogit.NoErrAlreadyUpToDate) {
			return nil
		}
		return fmt.Errorf("git delete-branch %s: %w", branch, err)
	}
	return nil
}
