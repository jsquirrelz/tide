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
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var taskCheckName = regexp.MustCompile(`^tide-stage-check-[a-f0-9]{40}$`)

// AddTaskCheckWorktree integrates exact commits without advancing any branch.
// A private immutable ref retains the deterministic checkpoint across init
// container retries. The resulting checkout is detached; the verifier mounts
// it read-only. Dirty, repointed and foreign existing checkouts fail closed.
// This prepares evidence only: the controller still owns acceptance and
// publication under the original Project Lease.
func AddTaskCheckWorktree(
	ctx context.Context, repoPath, checkID, baseCommit, candidateCommit string,
) (string, string, error) {
	return AddReviewedTaskCheckWorktree(ctx, repoPath, checkID, baseCommit, candidateCommit, "")
}

// AddReviewedTaskCheckWorktree recomputes the original deterministic merge and
// verifies its retained identity before creating a separate verifier checkout.
func AddReviewedTaskCheckWorktree(
	ctx context.Context, repoPath, checkID, baseCommit, candidateCommit, original string,
) (string, string, error) {
	if original != "" && (!taskCheckName.MatchString(original) || original == checkID) {
		return "", "", fmt.Errorf("invalid original check")
	}
	if repoPath == "" || !taskCheckName.MatchString(checkID) ||
		!taskAttemptCommit.MatchString(baseCommit) || !taskAttemptCommit.MatchString(candidateCommit) {
		return "", "", fmt.Errorf("task check requires repository, check identity and exact commits")
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	repo, err := filepath.EvalSymlinks(repoPath)
	if err != nil {
		return "", "", err
	}
	repo, err = filepath.Abs(repo)
	if err != nil {
		return "", "", err
	}
	if err := validateTaskCheckCommits(ctx, repo, baseCommit, candidateCommit); err != nil {
		return "", "", err
	}
	checkpoint, err := taskCheckCheckpoint(ctx, repo, checkID, baseCommit, candidateCommit, original)
	if err != nil {
		return "", "", err
	}
	parent := filepath.Join(filepath.Dir(repo), "worktrees")
	if err := os.Mkdir(parent, 0750); err != nil && !os.IsExist(err) {
		return "", "", err
	}
	info, err := os.Lstat(parent)
	if err != nil || !info.IsDir() {
		return "", "", fmt.Errorf("task check worktree parent must be a directory: %v", err)
	}
	dir := filepath.Join(parent, checkID)
	if info, err := os.Lstat(dir); err == nil {
		if !info.IsDir() {
			return "", "", fmt.Errorf("task check checkout path must be a directory")
		}
	} else if os.IsNotExist(err) {
		if _, err := taskCheckGit(ctx, repo, nil, "worktree", "add", "--detach", dir, checkpoint); err != nil {
			return "", "", err
		}
	} else {
		return "", "", err
	}
	if err := validateTaskCheckWorktree(ctx, repo, dir, checkpoint); err != nil {
		return "", "", err
	}
	return dir, checkpoint, nil
}

func validateTaskCheckCommits(ctx context.Context, repo, base, candidate string) error {
	bare, err := taskCheckGit(ctx, repo, nil, "rev-parse", "--is-bare-repository")
	if err != nil {
		return err
	}
	if bare != "true" {
		return fmt.Errorf("task check requires a bare repository")
	}
	for _, sha := range []string{base, candidate} {
		kind, err := taskCheckGit(ctx, repo, nil, "cat-file", "-t", sha)
		if err != nil {
			return err
		}
		if kind != "commit" {
			return fmt.Errorf("task check input must identify a commit object")
		}
	}
	return nil
}

func taskCheckCheckpoint(ctx context.Context, repo, id, base, candidate, original string) (string, error) {
	mergeID := id
	if original != "" {
		mergeID = original
	}
	checkpoint := base
	if base != candidate {
		// merge-tree performs a three-way merge without a working directory or
		// index. Conflicts leave no half-merged checkout for another Job to adopt.
		tree, err := taskCheckGit(ctx, repo, nil, "merge-tree", "--write-tree", "--no-messages", base, candidate)
		if err != nil {
			return "", fmt.Errorf("task checkpoint merge failed: %w", err)
		}
		if !taskAttemptCommit.MatchString(tree) {
			return "", fmt.Errorf("task checkpoint merge returned invalid tree")
		}
		// Fixed dates make response-loss retries independent of wall-clock time.
		checkpoint, err = taskCheckGit(ctx, repo, []byte("tide: check "+mergeID+"\n"),
			"commit-tree", tree, "-p", base, "-p", candidate)
		if err != nil {
			return "", err
		}
	}
	if original != "" {
		got, err := taskCheckGit(ctx, repo, nil, "show-ref", "--verify", "--hash", "refs/tide/task-checkpoints/"+original)
		if err != nil || got != checkpoint {
			return "", fmt.Errorf("retained review checkpoint missing or changed")
		}
	}
	ref := "refs/tide/task-checkpoints/" + id
	_, err := taskCheckGit(ctx, repo, nil, "show-ref", "--exists", ref)
	if err == nil {
		got, err := taskCheckGit(ctx, repo, nil, "show-ref", "--verify", "--hash", ref)
		if err != nil {
			return "", err
		}
		if got != checkpoint {
			return "", fmt.Errorf("task check identity already retains another checkpoint")
		}
		return checkpoint, nil
	}
	// Only an actually absent ref permits creation. Other read failures hold.
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 2 {
		return "", err
	}
	if _, err := taskCheckGit(ctx, repo, nil, "update-ref", ref, checkpoint, strings.Repeat("0", 40)); err != nil {
		// Another identical initializer may have won the compare-and-swap.
		got, readErr := taskCheckGit(ctx, repo, nil, "show-ref", "--verify", "--hash", ref)
		if readErr != nil || got != checkpoint {
			return "", err
		}
	}
	return checkpoint, nil
}

func validateTaskCheckWorktree(ctx context.Context, repo, dir, checkpoint string) error {
	common, err := taskCheckGit(ctx, dir, nil, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err
	}
	common, err = filepath.EvalSymlinks(common)
	if err != nil || common != repo {
		return fmt.Errorf("task check checkout belongs to another repository")
	}
	for _, check := range []struct {
		args []string
		want string
	}{
		{[]string{"rev-parse", "HEAD"}, checkpoint},
		{[]string{"rev-parse", "--symbolic-full-name", "HEAD"}, "HEAD"},
		{[]string{"status", "--porcelain=v1", "--untracked-files=all", "--ignored=matching"}, ""},
	} {
		got, err := taskCheckGit(ctx, dir, nil, check.args...)
		if err != nil {
			return err
		}
		if got != check.want {
			return fmt.Errorf("task check checkout identity, checkpoint or contents changed")
		}
	}
	return nil
}

// taskCheckGit deliberately ignores ambient Git configuration/replace objects.
// Arguments are vectors; bounded output and a context limit merge/read work.
func taskCheckGit(ctx context.Context, dir string, input []byte, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir,
		"-c", "safe.directory=" + dir, "-c", "core.hooksPath=/dev/null", "-c", "commit.gpgSign=false"}, args...)...)
	for _, env := range os.Environ() {
		if !strings.HasPrefix(env, "GIT_") {
			cmd.Env = append(cmd.Env, env)
		}
	}
	name, email := AgentIdentity()
	cmd.Env = append(cmd.Env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_NO_REPLACE_OBJECTS=1",
		"GIT_AUTHOR_NAME="+name, "GIT_AUTHOR_EMAIL="+email,
		"GIT_COMMITTER_NAME="+name, "GIT_COMMITTER_EMAIL="+email,
		"GIT_AUTHOR_DATE=2000-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2000-01-01T00:00:00Z")
	cmd.Stdin = bytes.NewReader(input)
	var out taskCheckOutput
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("task check Git command failed: %w: %s", err, out.String())
	}
	if out.truncated {
		return "", fmt.Errorf("task check Git output exceeded limit")
	}
	return strings.TrimSpace(out.String()), nil
}

type taskCheckOutput struct {
	bytes.Buffer
	truncated bool
}

func (b *taskCheckOutput) Write(p []byte) (int, error) {
	const limit = 128 * 1024
	n := len(p)
	if n > limit-b.Len() {
		p = p[:limit-b.Len()]
		b.truncated = true
	}
	_, _ = b.Buffer.Write(p)
	return n, nil
}
