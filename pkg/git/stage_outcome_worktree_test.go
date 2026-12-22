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
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStageOutcomeWorktreePinsAcceptedIntegration(t *testing.T) {
	t.Parallel()
	repo, base, _ := taskCheckFixture(t)
	id := "tide-stage-outcome-" + strings.Repeat("a", 40)
	dir, err := AddStageOutcomeWorktree(context.Background(), repo, id, base)
	if err != nil {
		t.Fatal(err)
	}
	ref := "refs/tide/stage-outcome-checkpoints/" + id
	if gitOut(t, dir, "rev-parse", "HEAD") != base || gitOut(t, dir, "rev-parse", "--symbolic-full-name", "HEAD") != "HEAD" || gitOut(t, repo, "rev-parse", ref) != base || gitOut(t, repo, "rev-parse", "refs/heads/project") != base {
		t.Fatal("outcome checkout lost exact detached integration or changed Project branch")
	}
	again, err := AddStageOutcomeWorktree(context.Background(), repo, id, base)
	if err != nil || again != dir {
		t.Fatal("init retry changed checkout", err)
	}
	gitRun(t, repo, "worktree", "remove", dir)
	again, err = AddStageOutcomeWorktree(context.Background(), repo, id, base)
	if err != nil || again != dir {
		t.Fatal("private-checkpoint-only recovery changed checkout", err)
	}
}

func TestStageOutcomeWorktreePreservesConflictingEvidence(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"dirty", "ignored", "attached", "repointed", "foreign", "path symlink", "parent symlink", "changed checkpoint", "indirect checkpoint", "foreign attempt", "moving commit", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			repo, base, other := taskCheckFixture(t)
			id := "tide-stage-outcome-" + strings.Repeat("a", 40)
			dir, err := AddStageOutcomeWorktree(context.Background(), repo, id, base)
			if err != nil {
				t.Fatal(err)
			}
			ref := "refs/tide/stage-outcome-checkpoints/" + id
			ctx := context.Background()
			switch mode {
			case "dirty":
				if err := os.WriteFile(filepath.Join(dir, "other.txt"), []byte("preserve dirty edits"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "ignored":
				if err := os.MkdirAll(filepath.Join(repo, "info"), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "ignored.txt"), []byte("preserve ignored edits"), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(repo, "info", "exclude"), []byte("ignored.txt\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "attached":
				gitRun(t, dir, "checkout", "-b", "attached-outcome")
			case "repointed":
				gitRun(t, dir, "checkout", "--detach", other)
			case "foreign":
				gitRun(t, repo, "worktree", "remove", dir)
				foreign, _ := seedBareRepo(t, t.TempDir())
				gitRun(t, foreign, "worktree", "add", "--detach", dir, "HEAD")
			case "path symlink":
				gitRun(t, repo, "worktree", "remove", dir)
				if err := os.Symlink(t.TempDir(), dir); err != nil {
					t.Fatal(err)
				}
			case "parent symlink":
				gitRun(t, repo, "worktree", "remove", dir)
				parent := filepath.Dir(dir)
				if err := os.Rename(parent, parent+"-preserved"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(t.TempDir(), parent); err != nil {
					t.Fatal(err)
				}
			case "changed checkpoint":
				gitRun(t, repo, "update-ref", ref, other)
			case "indirect checkpoint":
				gitRun(t, repo, "symbolic-ref", ref, "refs/heads/project")
			case "foreign attempt":
				id = "tide-stage-check-" + strings.Repeat("a", 40)
			case "moving commit":
				base = "refs/heads/project"
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			if _, err := AddStageOutcomeWorktree(ctx, repo, id, base); err == nil {
				t.Fatal("conflicting outcome checkout supplied verifier evidence")
			}
			if mode == "dirty" {
				body, err := os.ReadFile(filepath.Join(dir, "other.txt"))
				if err != nil || string(body) != "preserve dirty edits" {
					t.Fatal("rejected checkout overwrote existing edits", err)
				}
			}
		})
	}
}
