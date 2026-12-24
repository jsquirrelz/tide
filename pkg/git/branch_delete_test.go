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
	"path/filepath"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	gitclient "github.com/go-git/go-git/v5/plumbing/transport/http"
)

// TestDeleteBranchSpikeConfirmsEmptySourceRefspec resolves RESEARCH Open
// Question 2 / Assumption A1 BEFORE DeleteBranch's shape is committed:
// does go-git v5.19.0's wire protocol actually delete a remote ref when
// pushed an empty-source refspec (":refs/heads/<branch>")? Pushes a new
// branch to a scratch bare origin (reusing push_test.go's cloneWithOrigin/
// addCommit harness), then issues a raw PushContext — the same
// BasicAuth/RefSpecs shape Push uses — with an empty-source refspec, and
// asserts the branch reference is gone from the bare remote while an
// untouched sibling branch survives.
func TestDeleteBranchSpikeConfirmsEmptySourceRefspec(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	bareSrc, _ := seedBareRepo(t, base)

	cloneDir := filepath.Join(t.TempDir(), "clone-spike")
	repo, wt := cloneWithOrigin(t, bareSrc, cloneDir)

	bareRepo, err := gogit.PlainOpen(bareSrc)
	if err != nil {
		t.Fatalf("PlainOpen bareSrc: %v", err)
	}
	defaultBranch := defaultBranchOf(t, bareRepo)

	branch := "spike-delete-me"
	if err := wt.Checkout(&gogit.CheckoutOptions{
		Branch: plumbing.NewBranchReferenceName(branch),
		Create: true,
	}); err != nil {
		t.Fatalf("checkout -b %s: %v", branch, err)
	}
	_ = addCommit(t, repo, wt, cloneDir, "spike.md", "spike\n", "spike commit", "Spike")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := Push(ctx, repo, branch, "", "ignored-pat-for-file"); err != nil {
		t.Fatalf("Push (seed the branch to delete): %v", err)
	}

	// Sanity: branch exists on the bare remote before the spike delete.
	if _, err := bareRepo.Reference(plumbing.NewBranchReferenceName(branch), false); err != nil {
		t.Fatalf("branch %s missing on bare remote before delete: %v", branch, err)
	}

	// The spike: empty-source refspec through PushContext, same BasicAuth
	// shape as Push.
	refSpec := config.RefSpec(":refs/heads/" + branch)
	opts := &gogit.PushOptions{
		RemoteName: "origin",
		RefSpecs:   []config.RefSpec{refSpec},
		Auth: &gitclient.BasicAuth{
			Username: "x-access-token",
			Password: "ignored-pat-for-file",
		},
	}
	if err := repo.PushContext(ctx, opts); err != nil {
		t.Fatalf("spike delete push: %v", err)
	}

	if _, err := bareRepo.Reference(plumbing.NewBranchReferenceName(branch), false); err == nil {
		t.Fatalf("branch %s still present on bare remote after empty-source-refspec push", branch)
	}

	// Confirm the default branch (untouched) is still there — the spike
	// didn't nuke the whole remote.
	if _, err := bareRepo.Reference(plumbing.NewBranchReferenceName(defaultBranch), false); err != nil {
		t.Fatalf("default branch %s missing after spike delete of %s: %v", defaultBranch, branch, err)
	}
}

// TestDeleteBranch pushes a branch then deletes it through the DeleteBranch
// primitive itself (the spike-confirmed refspec, wired behind Push's own
// auth/error-wrap shape), asserting it is gone from the remote.
func TestDeleteBranch(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	bareSrc, _ := seedBareRepo(t, base)

	cloneDir := filepath.Join(t.TempDir(), "clone-delete")
	repo, wt := cloneWithOrigin(t, bareSrc, cloneDir)

	bareRepo, err := gogit.PlainOpen(bareSrc)
	if err != nil {
		t.Fatalf("PlainOpen bareSrc: %v", err)
	}

	branch := "tide/wt-delete-me"
	if err := wt.Checkout(&gogit.CheckoutOptions{
		Branch: plumbing.NewBranchReferenceName(branch),
		Create: true,
	}); err != nil {
		t.Fatalf("checkout -b %s: %v", branch, err)
	}
	_ = addCommit(t, repo, wt, cloneDir, "delete.md", "delete\n", "delete-me commit", "Deleter")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := Push(ctx, repo, branch, "", "pat"); err != nil {
		t.Fatalf("Push (seed): %v", err)
	}
	if _, err := bareRepo.Reference(plumbing.NewBranchReferenceName(branch), false); err != nil {
		t.Fatalf("branch %s missing before DeleteBranch: %v", branch, err)
	}

	if err := DeleteBranch(ctx, repo, branch, "pat"); err != nil {
		t.Fatalf("DeleteBranch: %v", err)
	}

	if _, err := bareRepo.Reference(plumbing.NewBranchReferenceName(branch), false); err == nil {
		t.Fatalf("branch %s still present after DeleteBranch", branch)
	}
}

// TestDeleteBranchAlreadyAbsent probes DeleteBranch's behavior against a
// branch name the remote never had. The plan does not assume the outcome
// (error vs idempotent no-op) — this test records and asserts whichever
// shape go-git v5.19.0 actually returns, so 59-10's caller can rely on the
// asserted contract rather than a guess.
func TestDeleteBranchAlreadyAbsent(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	bareSrc, _ := seedBareRepo(t, base)

	cloneDir := filepath.Join(t.TempDir(), "clone-absent")
	repo, _ := cloneWithOrigin(t, bareSrc, cloneDir)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// go-git's empty-source-refspec delete against a ref the remote never
	// had surfaces NoErrAlreadyUpToDate (the same sentinel Push's own
	// idempotent-restage callers check for) — asserted here so 59-10 can
	// treat a double-delete as a safe no-op rather than a hard failure.
	err := DeleteBranch(ctx, repo, "tide/wt-never-existed-on-remote", "pat")
	if err != nil {
		t.Fatalf("DeleteBranch(already-absent branch) = %v, want nil (idempotent no-op, NoErrAlreadyUpToDate)", err)
	}
}

// TestDeleteBranchRefusesNonTaskBranches pins the Phase 59 code review
// WR-03 belt-and-braces: the destructive primitive itself enforces the
// tide/wt-* allowlist — a mis-computed winner UID, a stale branch list, or
// a future second caller must never be able to delete the default branch,
// a run branch, or any other ref with production credentials. Every refusal
// happens BEFORE any git operation; the live-remote case additionally
// proves the protected ref survives.
func TestDeleteBranchRefusesNonTaskBranches(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	bareSrc, _ := seedBareRepo(t, base)
	cloneDir := filepath.Join(t.TempDir(), "clone-refuse")
	repo, _ := cloneWithOrigin(t, bareSrc, cloneDir)

	bareRepo, err := gogit.PlainOpen(bareSrc)
	if err != nil {
		t.Fatalf("PlainOpen bareSrc: %v", err)
	}
	defaultBranch := defaultBranchOf(t, bareRepo)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	refusals := []struct {
		name   string
		branch string
	}{
		{"the default branch", defaultBranch},
		{"main explicitly", "main"},
		{"a run-branch-shaped ref", "tide/run-20260801"},
		{"the bare prefix with no UID", "tide/wt-"},
		{"a near-miss prefix", "wt-some-uid"},
		{"a fully-qualified ref that embeds the prefix", "refs/heads/tide/wt-some-uid"},
	}
	for _, tc := range refusals {
		t.Run("refuses "+tc.name, func(t *testing.T) {
			if err := DeleteBranch(ctx, repo, tc.branch, "pat"); err == nil {
				t.Errorf("DeleteBranch(%q) = nil error, want a refusal (only tide/wt-<uid> refs may be pruned, WR-03)", tc.branch)
			}
		})
	}

	// The load-bearing survival proof: the default branch is still on the
	// remote after the refused delete attempts above.
	if _, err := bareRepo.Reference(plumbing.NewBranchReferenceName(defaultBranch), false); err != nil {
		t.Fatalf("default branch %s missing after refused DeleteBranch calls — the guard must fire BEFORE any git op: %v", defaultBranch, err)
	}
}

// TestDeleteBranchValidatesArgs mirrors TestPushValidatesArgs: a nil repo
// or an empty branch name is rejected by DeleteBranch's defensive guard
// before any git operation.
func TestDeleteBranchValidatesArgs(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := DeleteBranch(ctx, nil, "main", "pat"); err == nil {
		t.Error("DeleteBranch(nil repo) returned nil error")
	}

	base := t.TempDir()
	bareSrc, _ := seedBareRepo(t, base)
	cloneDir := filepath.Join(t.TempDir(), "clone-validate")
	repo, _ := cloneWithOrigin(t, bareSrc, cloneDir)
	if err := DeleteBranch(ctx, repo, "", "pat"); err == nil {
		t.Error("DeleteBranch(empty branch) returned nil error")
	}
}
