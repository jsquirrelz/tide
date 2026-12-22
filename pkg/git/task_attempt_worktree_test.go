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
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTaskAttemptWorktree(t *testing.T) {
	t.Parallel()
	repo, base := seedBareRepo(t, t.TempDir())
	id := "tide-stage-task-" + strings.Repeat("a", 40)
	dir, err := AddTaskAttemptWorktree(repo, id, base.String())
	if err != nil {
		t.Fatal(err)
	}
	if got := gitOut(t, dir, "rev-parse", "HEAD"); got != base.String() {
		t.Fatal("wrong base", got)
	}
	if got := gitOut(t, dir, "symbolic-ref", "--short", "HEAD"); got != TaskBranchName(id) {
		t.Fatal("wrong attempt branch", got)
	}
	if again, err := AddTaskAttemptWorktree(repo, id, base.String()); err != nil || again != dir {
		t.Fatal("retry failed", err)
	}
	other, err := AddTaskAttemptWorktree(repo, "tide-stage-task-"+strings.Repeat("b", 40), base.String())
	if err != nil || other == dir {
		t.Fatal("attempts share checkout", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "uncommitted.txt"), []byte("keep me"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := AddTaskAttemptWorktree(repo, id, base.String()); err == nil {
		t.Fatal("dirty checkout reused")
	}
	if _, err := os.Stat(filepath.Join(dir, "uncommitted.txt")); err != nil {
		t.Fatal("retry destroyed changes", err)
	}
	gitRun(t, dir, "add", "uncommitted.txt")
	gitRun(t, dir, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-m", "preserve executed work")
	advanced := gitOut(t, dir, "rev-parse", "HEAD")
	if _, err := AddTaskAttemptWorktree(repo, id, base.String()); err == nil {
		t.Fatal("advanced checkout reused")
	}
	if got := gitOut(t, dir, "rev-parse", "HEAD"); got != advanced {
		t.Fatal("retry repointed completed work")
	}
	gitRun(t, other, "checkout", "--detach", base.String())
	if _, err := AddTaskAttemptWorktree(repo, "tide-stage-task-"+strings.Repeat("b", 40), base.String()); err == nil {
		t.Fatal("detached checkout adopted")
	}
	for _, pair := range [][2]string{{"../escape", base.String()}, {id, "main"}, {id, "--help"}, {id, strings.Repeat("f", 40)}} {
		if _, err := AddTaskAttemptWorktree(repo, pair[0], pair[1]); err == nil {
			t.Fatal("invalid attempt or commit accepted", pair)
		}
	}
}
