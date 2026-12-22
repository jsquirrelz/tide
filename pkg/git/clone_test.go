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
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// seedBareRepo creates a bare repository at <baseDir>/origin.git with two
// commits on the default "master" branch and returns the bare repo's
// filesystem path and the SHA of the second (HEAD) commit. Test helper
// only — the bare repo is reachable via "file://<path>" by go-git.
//
// The package uses go-git's default initial-branch name ("master") rather
// than overriding to "main" to keep the helper free of init-time options
// that vary across go-git versions. Tests that need a specific branch
// name use the returned default.
func seedBareRepo(t *testing.T, baseDir string) (string, plumbing.Hash) {
	t.Helper()

	bareDir := filepath.Join(baseDir, "origin.git")
	workDir := filepath.Join(baseDir, "origin-work")

	// 1. Create a non-bare repo with two commits in workDir.
	repo, err := gogit.PlainInit(workDir, false)
	if err != nil {
		t.Fatalf("PlainInit non-bare: %v", err)
	}

	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Worktree: %v", err)
	}

	mkCommit := func(filename, content, msg string) plumbing.Hash {
		t.Helper()
		path := filepath.Join(workDir, filename)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", filename, err)
		}
		if _, err := wt.Add(filename); err != nil {
			t.Fatalf("Add %s: %v", filename, err)
		}
		h, err := wt.Commit(msg, &gogit.CommitOptions{
			Author: &object.Signature{
				Name:  "Test Author",
				Email: "test@example.com",
				When:  time.Now(),
			},
		})
		if err != nil {
			t.Fatalf("Commit %s: %v", msg, err)
		}
		return h
	}

	_ = mkCommit("README.md", "first\n", "first commit")
	head := mkCommit("README.md", "first\nsecond\n", "second commit")

	// 2. Bare-clone workDir into bareDir via PlainClone with file:// URL —
	//    no auth, no network, just a local filesystem clone.
	if _, err := gogit.PlainClone(bareDir, true /* bare */, &gogit.CloneOptions{
		URL: "file://" + workDir,
	}); err != nil {
		t.Fatalf("PlainClone bare: %v", err)
	}

	return bareDir, head
}

// defaultBranchOf returns the short branch name that the bare repo's HEAD
// symbolic ref points at. Used by tests to avoid hardcoding "master" vs
// "main" across go-git versions or future init-defaults changes.
func defaultBranchOf(t *testing.T, repo *gogit.Repository) string {
	t.Helper()
	ref, err := repo.Reference(plumbing.HEAD, false)
	if err != nil {
		t.Fatalf("Reference HEAD: %v", err)
	}
	// HEAD is a symbolic ref to refs/heads/<branch>.
	target := ref.Target()
	return target.Short()
}

// TestCloneSucceeds covers the happy path: clone a file://-backed bare
// repo and verify HEAD matches the source's second commit.
func TestCloneSucceeds(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	bareSrc, srcHead := seedBareRepo(t, base)

	destDir := filepath.Join(t.TempDir(), "dest.git")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	repo, err := Clone(ctx, "file://"+bareSrc, destDir, "any-pat-ignored-for-file-url")
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	if repo == nil {
		t.Fatal("Clone returned nil repo without error")
	}

	// Verify destDir contains a bare-repo layout (HEAD file at root, no
	// .git subdir).
	if _, err := os.Stat(filepath.Join(destDir, "HEAD")); err != nil {
		t.Errorf("expected HEAD file in bare dest %q: %v", destDir, err)
	}
	if _, err := os.Stat(filepath.Join(destDir, ".git")); err == nil {
		t.Errorf("bare clone should not have a .git subdir at %q", destDir)
	}

	// Verify HEAD points at srcHead (the second commit).
	branch := defaultBranchOf(t, repo)
	headRef, err := repo.Reference(plumbing.NewBranchReferenceName(branch), false)
	if err != nil {
		t.Fatalf("Reference %s: %v", branch, err)
	}
	if headRef.Hash() != srcHead {
		t.Errorf("clone HEAD = %s, want %s", headRef.Hash(), srcHead)
	}
}

// TestCloneIdempotent verifies that Clone called twice on the same destDir
// returns nil error on the second call and a non-nil repository. This is the
// critical property for clone Job retries (backoffLimit=2): attempt-1 writes
// repo.git, attempt-2 must succeed rather than returning ErrRepositoryAlreadyExists.
func TestCloneIdempotent(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	bareSrc, _ := seedBareRepo(t, base)

	destDir := filepath.Join(t.TempDir(), "dest.git")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	url := "file://" + bareSrc
	pat := "any-pat-ignored-for-file-url"

	// First clone — must succeed.
	repo1, err := Clone(ctx, url, destDir, pat)
	if err != nil {
		t.Fatalf("Clone (first): %v", err)
	}
	if repo1 == nil {
		t.Fatal("Clone (first) returned nil repo without error")
	}

	// Second clone on the same destDir — must also succeed.
	repo2, err := Clone(ctx, url, destDir, pat)
	if err != nil {
		t.Fatalf("Clone (second, idempotent): %v", err)
	}
	if repo2 == nil {
		t.Fatal("Clone (second) returned nil repo without error")
	}

	// Storer must be accessible — basic sanity that the repo is usable.
	if repo2.Storer == nil {
		t.Error("Clone (second) returned repo with nil Storer")
	}
}

// TestFetchAnonymous verifies that Clone with an empty PAT succeeds against a
// local bare repo. This proxies the anonymous in-cluster http:// remote path:
// no BasicAuth header should be emitted when pat == "".
func TestFetchAnonymous(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	bareSrc, _ := seedBareRepo(t, base)

	destDir := filepath.Join(t.TempDir(), "dest.git")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Empty PAT — Clone must not fail with authentication errors.
	repo, err := Clone(ctx, "file://"+bareSrc, destDir, "" /* empty PAT */)
	if err != nil {
		t.Fatalf("Clone with empty PAT: %v", err)
	}
	if repo == nil {
		t.Fatal("Clone with empty PAT returned nil repo without error")
	}
}

// TestCloneFailsOnUnreachableURL exercises the error path: a context with
// a short deadline against an unused port should surface a non-nil error
// well within the test's outer timeout.
func TestCloneFailsOnUnreachableURL(t *testing.T) {
	t.Parallel()
	destDir := filepath.Join(t.TempDir(), "dest.git")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 127.0.0.1:1 is the canonical "nothing listening" port for tests.
	// The clone should fail with a transport / dial error or a context
	// timeout — either way, a non-nil error.
	_, err := Clone(ctx, "http://127.0.0.1:1/repo.git", destDir, "test-pat")
	if err == nil {
		t.Fatal("Clone against unreachable URL returned nil error")
	}
}

// publishBranch commits on a new branch of the seeded repository's working
// copy and fetches that branch into its bare origin, as an operator pushing a
// corrected base would. It returns the new commit.
func publishBranch(t *testing.T, baseDir, branch string) plumbing.Hash {
	t.Helper()
	work, err := gogit.PlainOpen(filepath.Join(baseDir, "origin-work"))
	if err != nil {
		t.Fatal(err)
	}
	wt, err := work.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if err := wt.Checkout(&gogit.CheckoutOptions{Branch: plumbing.NewBranchReferenceName(branch), Create: true}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(baseDir, "origin-work", "published.txt"), []byte(branch+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Add("published.txt"); err != nil {
		t.Fatal(err)
	}
	head, err := wt.Commit("published", &gogit.CommitOptions{Author: &object.Signature{Name: "Operator", Email: "operator@example.com", When: time.Now()}})
	if err != nil {
		t.Fatal(err)
	}
	origin, err := gogit.PlainOpen(filepath.Join(baseDir, "origin.git"))
	if err != nil {
		t.Fatal(err)
	}
	spec := config.RefSpec("refs/heads/" + branch + ":refs/heads/" + branch)
	if err := origin.Fetch(&gogit.FetchOptions{RemoteURL: "file://" + filepath.Join(baseDir, "origin-work"), RefSpecs: []config.RefSpec{spec}}); err != nil {
		t.Fatal(err)
	}
	return head
}

// A clone retried after its base was corrected must see commits published
// since the first attempt, from anonymous and authenticated remotes alike:
// the clone hold tells the operator to fix spec.git.baseRef and retry.
func TestCloneRetryFetchesCommitsPublishedAfterTheFirstAttempt(t *testing.T) {
	t.Parallel()
	for name, pat := range map[string]string{"anonymous": "", "authenticated": "any-pat-ignored-for-file-url"} {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			bareSrc, _ := seedBareRepo(t, base)
			destDir := filepath.Join(t.TempDir(), "dest.git")
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if _, err := Clone(ctx, "file://"+bareSrc, destDir, pat); err != nil {
				t.Fatalf("first clone: %v", err)
			}
			published := publishBranch(t, base, "qualification/pending")
			repo, err := Clone(ctx, "file://"+bareSrc, destDir, pat)
			if err != nil {
				t.Fatalf("retried clone: %v", err)
			}
			if _, err := repo.CommitObject(published); err != nil {
				t.Fatalf("retried clone lacks the published commit %s: %v", published, err)
			}
		})
	}
}

// An anonymous remote receives no Authorization header.
func TestCloneSendsNoCredentialsToAnonymousRemotes(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var headers []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		headers = append(headers, r.Header.Get("Authorization"))
		mu.Unlock()
		http.NotFound(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := Clone(ctx, server.URL+"/repo.git", filepath.Join(t.TempDir(), "dest.git"), ""); err == nil {
		t.Fatal("clone of a missing repository succeeded")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(headers) == 0 {
		t.Fatal("the remote saw no request")
	}
	for _, header := range headers {
		if header != "" {
			t.Fatalf("anonymous clone sent Authorization %q", header)
		}
	}
}
