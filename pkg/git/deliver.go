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

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
)

// ErrDeliveryLeaseRejected means origin's run branch is not where the last
// delivery left it: someone else moved, created or deleted it.
var ErrDeliveryLeaseRejected = errors.New("delivery lease rejected")

// ErrDeliveryCommitNotOnBranch means the commit to deliver is not contained in
// the local run branch, so it is not integrated work.
var ErrDeliveryCommitNotOnBranch = errors.New("delivery commit is not on the local run branch")

// DeliverCommit makes origin's refs/heads/<branch> name exactly commit, which
// must be contained in the local run branch. lease is the commit the previous
// delivery left on origin, empty before the first one. origin must name the
// lease (or lack the branch when lease is empty); anything else fails closed
// with ErrDeliveryLeaseRejected and moves nothing. The update is a
// fast-forward of the exact commit, never a force push, and the receiving
// server applies it only if the branch still names the advertised tip. It
// reports true when origin already named the commit.
func DeliverCommit(ctx context.Context, repo *gogit.Repository, branch, commit, lease, pat string) (bool, error) {
	ref := plumbing.NewBranchReferenceName(branch)
	switch {
	case repo == nil:
		return false, fmt.Errorf("git deliver: nil repo")
	case branch == "" || ref.Validate() != nil:
		return false, fmt.Errorf("git deliver: invalid branch %q", branch)
	case !plumbing.IsHash(commit):
		return false, fmt.Errorf("git deliver: invalid commit %q", commit)
	case lease != "" && !plumbing.IsHash(lease):
		return false, fmt.Errorf("git deliver: invalid lease %q", lease)
	}
	if err := requireOnLocalBranch(repo, ref, plumbing.NewHash(commit)); err != nil {
		return false, err
	}
	tip, found, err := RemoteBranchTip(ctx, repo, branch, pat)
	if err != nil {
		return false, err
	}
	if found && tip.String() == commit {
		return true, nil
	}
	if found != (lease != "") || found && tip.String() != lease {
		return false, fmt.Errorf("%w: origin %s is %s, lease %q",
			ErrDeliveryLeaseRejected, branch, tipName(tip, found), lease)
	}
	opts := &gogit.PushOptions{
		RemoteName: "origin",
		RefSpecs:   []config.RefSpec{config.RefSpec(commit + ":" + ref.String())},
		Auth:       basicAuth(pat),
	}
	if lease != "" {
		opts.RequireRemoteRefs = []config.RefSpec{config.RefSpec(lease + ":" + ref.String())}
	}
	if err := repo.PushContext(ctx, opts); err != nil {
		if errors.Is(err, gogit.NoErrAlreadyUpToDate) {
			return true, nil
		}
		return false, fmt.Errorf("git deliver %s to %s (lease=%q): %w", commit, branch, lease, err)
	}
	return false, nil
}

func requireOnLocalBranch(repo *gogit.Repository, ref plumbing.ReferenceName, commit plumbing.Hash) error {
	local, err := repo.Reference(ref, true)
	if err != nil {
		return fmt.Errorf("git deliver: local %s: %w", ref, err)
	}
	if local.Hash() == commit {
		return nil
	}
	target, err := repo.CommitObject(commit)
	if err != nil {
		return fmt.Errorf("%w: %s: %v", ErrDeliveryCommitNotOnBranch, commit, err)
	}
	head, err := repo.CommitObject(local.Hash())
	if err != nil {
		return fmt.Errorf("git deliver: local %s tip: %w", ref, err)
	}
	contained, err := target.IsAncestor(head)
	if err != nil {
		return fmt.Errorf("git deliver: ancestry of %s: %w", commit, err)
	}
	if !contained {
		return fmt.Errorf("%w: %s is not contained in %s", ErrDeliveryCommitNotOnBranch, commit, ref)
	}
	return nil
}

func tipName(tip plumbing.Hash, found bool) string {
	if !found {
		return "absent"
	}
	return tip.String()
}
