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
	"crypto/sha256"
	"errors"
	"fmt"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	gitclient "github.com/go-git/go-git/v5/plumbing/transport/http"
)

// RescopeProposalHistoryBound caps the commits a retained proposal may add
// above the Project base. Manager ancestry reads stop at 8192 objects; a
// narrow proposal keeps every later lineage check far inside that bound.
const RescopeProposalHistoryBound = 256

// proposalReachabilityBound caps the walk from the fetched branch tip back to
// the named commit, matching the manager's ancestry observation bound.
const proposalReachabilityBound = 8192

const (
	rescopeProposalPrefix      = "refs/tide/rescope-proposals/"
	rescopeProposalFetchPrefix = "refs/tide/rescope-fetch/"
)

var (
	ErrRemoteRefNotFound         = errors.New("remote reference not found")
	ErrInvalidRescopeProposal    = errors.New("invalid rescope proposal request")
	ErrProposalNotOnRef          = errors.New("rescope proposal commit is not on the named reference")
	ErrProposalNotDescended      = errors.New("rescope proposal does not descend from the Project base")
	ErrProposalHistoryTooWide    = errors.New("rescope proposal history is too wide")
	ErrProposalRetentionConflict = errors.New("rescope proposal retention reference conflicts")
	ErrProposalNotRetained       = errors.New("rescope proposal is not retained")
)

// FetchRef copies exactly one remote reference from origin into localRef,
// forcing the local reference to the remote value. No tags and no other
// references are fetched. NoErrAlreadyUpToDate is success. An empty PAT
// sends no credentials, as anonymous remotes may reject an empty password.
func FetchRef(ctx context.Context, repo *gogit.Repository, pat, remoteRef, localRef string) (plumbing.Hash, error) {
	spec := config.RefSpec("+" + remoteRef + ":" + localRef)
	if err := spec.Validate(); err != nil || spec.IsWildcard() {
		return plumbing.ZeroHash, fmt.Errorf("git fetch refspec %q is not one exact reference", spec)
	}
	opts := &gogit.FetchOptions{RemoteName: gogit.DefaultRemoteName, RefSpecs: []config.RefSpec{spec}, Tags: gogit.NoTags}
	if pat != "" {
		opts.Auth = &gitclient.BasicAuth{Username: "x-access-token", Password: pat}
	}
	err := repo.FetchContext(ctx, opts)
	if errors.Is(err, gogit.NoMatchingRefSpecError{}) {
		return plumbing.ZeroHash, fmt.Errorf("%w: %s", ErrRemoteRefNotFound, remoteRef)
	}
	if err != nil && !errors.Is(err, gogit.NoErrAlreadyUpToDate) {
		return plumbing.ZeroHash, fmt.Errorf("git fetch %s: %w", remoteRef, err)
	}
	ref, err := repo.Storer.Reference(plumbing.ReferenceName(localRef))
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("read fetched %s: %w", localRef, err)
	}
	if ref.Type() != plumbing.HashReference {
		return plumbing.ZeroHash, fmt.Errorf("fetched %s is not a direct reference", localRef)
	}
	return ref.Hash(), nil
}

// RescopeProposalReference names the create-only reference retaining one
// Project-authored replacement commit. The Project UID is hashed so the
// name is a fixed-width, valid reference for any UID.
func RescopeProposalReference(projectUID, commit string) plumbing.ReferenceName {
	uid := sha256.Sum256([]byte(projectUID))
	return plumbing.ReferenceName(fmt.Sprintf("%s%x/%s", rescopeProposalPrefix, uid, commit))
}

func rescopeProposalFetchReference(projectUID, commit string) plumbing.ReferenceName {
	uid := sha256.Sum256([]byte(projectUID))
	return plumbing.ReferenceName(fmt.Sprintf("%s%x/%s", rescopeProposalFetchPrefix, uid, commit))
}

// RetainRescopeProposal fetches one named branch from origin and retains the
// named commit for this Project when the branch contains it, it descends
// from base, and its history above base is narrow. Neither the integration
// branch nor any other existing reference moves. Replay is idempotent.
func RetainRescopeProposal(ctx context.Context, repo *gogit.Repository,
	pat, projectUID, remoteRef, commit, base string) error {
	name := plumbing.ReferenceName(remoteRef)
	if repo == nil || projectUID == "" || len(projectUID) > 128 || !name.IsBranch() || name.Validate() != nil ||
		!taskAttemptCommit.MatchString(commit) || !taskAttemptCommit.MatchString(base) {
		return fmt.Errorf("%w: requires a Project, a refs/heads/ reference and exact commits", ErrInvalidRescopeProposal)
	}
	retained := RescopeProposalReference(projectUID, commit)
	present, err := readRetainedProposal(repo, retained, commit)
	if err != nil {
		return err
	}
	if present {
		return proposalHistory(ctx, repo, commit, base)
	}
	temporary := rescopeProposalFetchReference(projectUID, commit)
	tip, err := FetchRef(ctx, repo, pat, remoteRef, temporary.String())
	defer func() { _ = repo.Storer.RemoveReference(temporary) }()
	if err != nil {
		return err
	}
	if err := proposalOnRef(ctx, repo, tip, plumbing.NewHash(commit), plumbing.NewHash(base)); err != nil {
		return err
	}
	if err := proposalHistory(ctx, repo, commit, base); err != nil {
		return err
	}
	if err := repo.Storer.SetReference(plumbing.NewHashReference(retained, plumbing.NewHash(commit))); err != nil {
		return err
	}
	if present, err := readRetainedProposal(repo, retained, commit); err != nil {
		return err
	} else if !present {
		return fmt.Errorf("%w: readback missing", ErrProposalRetentionConflict)
	}
	return ctx.Err()
}

// VerifyRescopeProposal re-reads a retained proposal from Git alone: the
// Project's reference must name the commit directly, and the commit must
// keep a narrow history above base.
func VerifyRescopeProposal(ctx context.Context, repo *gogit.Repository, projectUID, commit, base string) error {
	if repo == nil || projectUID == "" || !taskAttemptCommit.MatchString(commit) || !taskAttemptCommit.MatchString(base) {
		return ErrInvalidRescopeProposal
	}
	present, err := readRetainedProposal(repo, RescopeProposalReference(projectUID, commit), commit)
	if err != nil {
		return err
	}
	if !present {
		return ErrProposalNotRetained
	}
	return proposalHistory(ctx, repo, commit, base)
}

func readRetainedProposal(repo *gogit.Repository, name plumbing.ReferenceName, commit string) (bool, error) {
	current, err := repo.Storer.Reference(name)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if current.Type() != plumbing.HashReference || current.Hash().String() != commit {
		return false, fmt.Errorf("%w: %s", ErrProposalRetentionConflict, name)
	}
	return true, nil
}

// proposalOnRef walks back from the fetched tip without expanding past base.
func proposalOnRef(ctx context.Context, repo *gogit.Repository, tip, commit, base plumbing.Hash) error {
	queue := []plumbing.Hash{tip}
	seen := map[plumbing.Hash]bool{}
	for len(queue) != 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		hash := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if hash == commit {
			return nil
		}
		if seen[hash] || hash == base {
			continue
		}
		if len(seen) >= proposalReachabilityBound {
			return fmt.Errorf("%w: reference tip history exceeds %d commits",
				ErrProposalHistoryTooWide, proposalReachabilityBound)
		}
		seen[hash] = true
		c, err := repo.CommitObject(hash)
		if err != nil {
			return err
		}
		queue = append(queue, c.ParentHashes...)
	}
	return fmt.Errorf("%w: %s", ErrProposalNotOnRef, commit)
}

// proposalHistory walks back from commit without expanding past base. Every
// path must reach base within the bound; a root commit means some history is
// unrelated to the Project.
func proposalHistory(ctx context.Context, repo *gogit.Repository, commit, base string) error {
	target := plumbing.NewHash(base)
	queue := []plumbing.Hash{plumbing.NewHash(commit)}
	seen := map[plumbing.Hash]bool{}
	found, root := false, false
	for len(queue) != 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		hash := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if hash == target {
			found = true
			continue
		}
		if seen[hash] {
			continue
		}
		if len(seen) >= RescopeProposalHistoryBound {
			return fmt.Errorf("%w: more than %d commits above the Project base",
				ErrProposalHistoryTooWide, RescopeProposalHistoryBound)
		}
		seen[hash] = true
		c, err := repo.CommitObject(hash)
		if err != nil {
			return err
		}
		if len(c.ParentHashes) == 0 {
			root = true
		}
		queue = append(queue, c.ParentHashes...)
	}
	switch {
	case !found:
		return fmt.Errorf("%w: %s does not contain %s", ErrProposalNotDescended, commit, base)
	case root:
		return fmt.Errorf("%w: history reaches a root outside the Project base", ErrProposalHistoryTooWide)
	}
	return nil
}

// Rescope proposal outcome reasons are the tide-push envelope contract read
// by the Project controller. Both binaries classify with this one function.
const (
	RescopeProposalRetained          = "retained"
	RescopeProposalInvalidRequest    = "invalid-request"
	RescopeProposalRefNotFound       = "ref-not-found"
	RescopeProposalNotOnRef          = "commit-not-on-ref"
	RescopeProposalNotDescended      = "not-descended-from-base"
	RescopeProposalHistoryTooWide    = "history-too-wide"
	RescopeProposalRetentionConflict = "retention-conflict"
	RescopeProposalFetchFailed       = "fetch-failed"
)

// RescopeProposalReason maps a RetainRescopeProposal result to its reason.
func RescopeProposalReason(err error) string {
	for _, c := range []struct {
		err    error
		reason string
	}{
		{nil, RescopeProposalRetained},
		{ErrInvalidRescopeProposal, RescopeProposalInvalidRequest},
		{ErrRemoteRefNotFound, RescopeProposalRefNotFound},
		{ErrProposalNotOnRef, RescopeProposalNotOnRef},
		{ErrProposalNotDescended, RescopeProposalNotDescended},
		{ErrProposalHistoryTooWide, RescopeProposalHistoryTooWide},
		{ErrProposalRetentionConflict, RescopeProposalRetentionConflict},
	} {
		if err == c.err || c.err != nil && errors.Is(err, c.err) {
			return c.reason
		}
	}
	return RescopeProposalFetchFailed
}
