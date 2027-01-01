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

func taskCheckFixture(t *testing.T) (repo, base, candidate string) {
	t.Helper()
	repo, head := seedBareRepo(t, t.TempDir())
	makeCommit := func(id, file, body string) string {
		t.Helper()
		dir, err := AddTaskAttemptWorktree(repo, "tide-stage-task-"+strings.Repeat(id, 40), head.String())
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		gitRun(t, dir, "add", file)
		gitRun(t, dir, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-m", "fixture")
		return gitOut(t, dir, "rev-parse", "HEAD")
	}
	base = makeCommit("b", "other.txt", "previously accepted\n")
	candidate = makeCommit("c", "out.txt", "candidate\n")
	gitRun(t, repo, "update-ref", "refs/heads/project", base)
	return repo, base, candidate
}

func TestTaskCheckWorktree(t *testing.T) {
	t.Parallel()
	repo, base, candidate := taskCheckFixture(t)
	id := "tide-stage-check-" + strings.Repeat("a", 40)
	dir, checkpoint, err := AddTaskCheckWorktree(context.Background(), repo, id, base, candidate)
	if err != nil {
		t.Fatal(err)
	}
	if checkpoint == base || checkpoint == candidate ||
		gitOut(t, repo, "show", "-s", "--format=%P", checkpoint) != base+" "+candidate {
		t.Fatal("checkpoint does not retain exact integration parents", checkpoint)
	}
	for _, file := range []string{"other.txt", "out.txt"} {
		if _, err := os.Stat(filepath.Join(dir, file)); err != nil {
			t.Fatal("merged output missing", file, err)
		}
	}
	if got := gitOut(t, repo, "rev-parse", "refs/heads/project"); got != base {
		t.Fatal("integration published the Project branch", got)
	}
	again, recovered, err := AddTaskCheckWorktree(context.Background(), repo, id, base, candidate)
	if err != nil || again != dir || recovered != checkpoint {
		t.Fatal("init retry changed checkpoint", again, recovered, err)
	}
	if _, _, err := AddTaskCheckWorktree(context.Background(), repo, id, candidate, base); err == nil {
		t.Fatal("check identity reused for different integration parents")
	}
	// Lose the checkout after retaining the checkpoint. A new init can restore
	// the same checkout without minting a different checkpoint or moving refs.
	gitRun(t, repo, "worktree", "remove", dir)
	again, recovered, err = AddTaskCheckWorktree(context.Background(), repo, id, base, candidate)
	if err != nil || again != dir || recovered != checkpoint {
		t.Fatal("checkpoint-only recovery failed", err)
	}
	t.Logf("base=%s candidate=%s checkpoint=%s check=%s", base, candidate, checkpoint, id)
}

func TestTaskCheckWorktreePreservesRejectedCheckout(t *testing.T) {
	for _, mutation := range []string{"dirty", "ignored", "repointed", "attached", "foreign", "symlink", "parent symlink", "changed ref", "changed author"} {
		t.Run(mutation, func(t *testing.T) {
			repo, base, candidate := taskCheckFixture(t)
			id := "tide-stage-check-" + strings.Repeat("a", 40)
			dir, checkpoint, err := AddTaskCheckWorktree(context.Background(), repo, id, base, candidate)
			if err != nil {
				t.Fatal(err)
			}
			write := func(path, body string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			switch mutation {
			case "dirty":
				write(filepath.Join(dir, "out.txt"), "preserve rejected edits")
			case "ignored":
				write(filepath.Join(dir, "ignored.txt"), "preserve ignored edits")
				if err := os.MkdirAll(filepath.Join(repo, "info"), 0750); err != nil {
					t.Fatal(err)
				}
				write(filepath.Join(repo, "info", "exclude"), "ignored.txt\n")
			case "repointed":
				gitRun(t, dir, "checkout", "--detach", candidate)
			case "attached":
				gitRun(t, dir, "checkout", "-b", "foreign-check-branch", checkpoint)
			case "foreign":
				gitRun(t, repo, "worktree", "remove", dir)
				other, _ := seedBareRepo(t, t.TempDir())
				gitRun(t, other, "worktree", "add", "--detach", dir, "HEAD")
			case "symlink":
				gitRun(t, repo, "worktree", "remove", dir)
				if err := os.Symlink(t.TempDir(), dir); err != nil {
					t.Fatal(err)
				}
			case "parent symlink":
				parent := filepath.Dir(dir)
				if err := os.Rename(parent, parent+"-keep"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(parent+"-keep", parent); err != nil {
					t.Fatal(err)
				}
			case "changed ref":
				gitRun(t, repo, "update-ref", "refs/tide/task-checkpoints/"+id, candidate)
			case "changed author":
				t.Setenv(EnvAgentName, "Changed author")
			}
			if _, _, err := AddTaskCheckWorktree(context.Background(), repo, id, base, candidate); err == nil {
				t.Fatal("changed checkout accepted")
			}
			if got := gitOut(t, repo, "rev-parse", "refs/heads/project"); got != base {
				t.Fatal("rejected retry published Project branch", got)
			}
			if mutation == "dirty" {
				body, err := os.ReadFile(filepath.Join(dir, "out.txt"))
				if err != nil || string(body) != "preserve rejected edits" {
					t.Fatal("retry destroyed edits", err)
				}
			}
		})
	}
}

func TestTaskCheckWorktreeConflictAndInvalidInputs(t *testing.T) {
	t.Parallel()
	repo, base, candidate := taskCheckFixture(t)
	id := "tide-stage-check-" + strings.Repeat("a", 40)
	for _, pair := range [][3]string{
		{"../escape", base, candidate}, {id, "project", candidate}, {id, base, "--help"}, {id, base, strings.Repeat("f", 40)},
	} {
		if _, _, err := AddTaskCheckWorktree(context.Background(), repo, pair[0], pair[1], pair[2]); err == nil {
			t.Fatal("invalid check input accepted", pair)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := AddTaskCheckWorktree(ctx, repo, id, base, candidate); err == nil {
		t.Fatal("canceled check created work")
	}
	// Both parents change the same line, so merge-tree must reject the merge
	// before creating a checkout or a retained success checkpoint.
	makeConflict := func(commit, branch, body string) string {
		t.Helper()
		dir := filepath.Join(t.TempDir(), branch)
		gitRun(t, repo, "worktree", "add", "--detach", dir, commit)
		if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		gitRun(t, dir, "add", "README.md")
		gitRun(t, dir, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-m", branch)
		return gitOut(t, dir, "rev-parse", "HEAD")
	}
	left, right := makeConflict(base, "left", "left\n"), makeConflict(candidate, "right", "right\n")
	if _, _, err := AddTaskCheckWorktree(context.Background(), repo, id, left, right); err == nil {
		t.Fatal("conflicting merge accepted")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(repo), "worktrees", id)); !os.IsNotExist(err) {
		t.Fatal("conflicting merge created a checkout", err)
	}
	if _, err := taskCheckGit(context.Background(), repo, nil, "show-ref", "--exists", "refs/tide/task-checkpoints/"+id); err == nil {
		t.Fatal("conflicting merge retained a checkpoint")
	}
}

func TestReconsiderExactCheckpoint(t *testing.T) {
	repo, base, candidate := taskCheckFixture(t)
	a, b := "tide-stage-check-"+strings.Repeat("a", 40), "tide-stage-check-"+strings.Repeat("b", 40)
	if _, _, err := AddReviewedTaskCheckWorktree(t.Context(), repo, b, base, candidate, a); err == nil {
		t.Fatal("accepted missing source")
	}
	first, subject, err := AddTaskCheckWorktree(t.Context(), repo, a, base, candidate)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		dir, again, err := AddReviewedTaskCheckWorktree(t.Context(), repo, b, base, candidate, a)
		if err != nil || again != subject || dir == first {
			t.Fatal("lost exact checkpoint or reused checkout", err)
		}
	}
	if _, _, err := AddReviewedTaskCheckWorktree(t.Context(), repo, b, base, base, a); err == nil {
		t.Fatal("substituted candidate")
	}
}
