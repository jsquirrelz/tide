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
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var taskAttemptName = regexp.MustCompile(`^tide-stage-task-[a-f0-9]{40}$`)
var taskAttemptCommit = regexp.MustCompile(`^[a-f0-9]{40}$`)

// AddTaskAttemptWorktree creates a writable attempt branch at an exact commit.
// Retry accepts only the same clean initial checkout in the original repository.
// It never resets, cleans, repoints or adopts an existing unrelated checkout.
func AddTaskAttemptWorktree(repoPath, executionID, baseCommit string) (string, error) {
	if repoPath == "" || !taskAttemptName.MatchString(executionID) || !taskAttemptCommit.MatchString(baseCommit) {
		return "", fmt.Errorf("task checkout requires repository, execution identity and exact commit")
	}
	repo, err := filepath.EvalSymlinks(repoPath)
	if err != nil {
		return "", err
	}
	repo, err = filepath.Abs(repo)
	if err != nil {
		return "", err
	}
	bare, err := taskCheckoutGit(repo, "rev-parse", "--is-bare-repository")
	if err != nil {
		return "", err
	}
	if bare != "true" {
		return "", fmt.Errorf("task checkout requires a bare repository")
	}
	commit, err := taskCheckoutGit(repo, "rev-parse", "--verify", baseCommit+"^{commit}")
	if err != nil {
		return "", err
	}
	if commit != baseCommit {
		return "", fmt.Errorf("task checkout base must identify a commit object")
	}
	parent := filepath.Join(filepath.Dir(repo), "worktrees")
	if err := os.Mkdir(parent, 0750); err != nil && !os.IsExist(err) {
		return "", err
	}
	info, err := os.Lstat(parent)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("task worktree parent is not a directory")
	}
	dir := filepath.Join(parent, executionID)
	if info, err := os.Lstat(dir); err == nil {
		if !info.IsDir() {
			return "", fmt.Errorf("task checkout path is not a directory")
		}
	} else if os.IsNotExist(err) {
		if _, err := taskCheckoutGit(repo, "worktree", "add", "-b",
			TaskBranchName(executionID), dir, baseCommit); err != nil {
			return "", err
		}
	} else {
		return "", err
	}
	if err := validateTaskAttemptWorktree(repo, dir, executionID, baseCommit); err != nil {
		return "", err
	}
	return dir, nil
}

func validateTaskAttemptWorktree(repo, dir, executionID, baseCommit string) error {
	common, err := taskCheckoutGit(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err
	}
	common, err = filepath.EvalSymlinks(common)
	if err != nil {
		return err
	}
	if common != repo {
		return fmt.Errorf("task checkout belongs to another repository")
	}
	for _, check := range []struct {
		args []string
		want string
	}{
		{[]string{"rev-parse", "HEAD"}, baseCommit},
		{[]string{"symbolic-ref", "HEAD"}, "refs/heads/" + TaskBranchName(executionID)},
		{[]string{"status", "--porcelain=v1", "--untracked-files=all", "--ignored=matching"}, ""},
	} {
		got, err := taskCheckoutGit(dir, check.args...)
		if err != nil {
			return err
		}
		if got != check.want {
			return fmt.Errorf("task checkout identity, base or contents changed")
		}
	}
	return nil
}

func taskCheckoutGit(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("task checkout Git command failed: %w: %s", err, out)
	}
	return strings.TrimSpace(string(out)), nil
}
