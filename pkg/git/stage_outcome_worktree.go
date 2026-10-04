package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var stageOutcomeName = regexp.MustCompile(`^tide-stage-outcome-[a-f0-9]{40}$`)

// AddStageOutcomeWorktree checks out the exact already-integrated Stage subject
// without advancing any branch. The private direct checkpoint survives init
// retries. The independent verifier mounts this clean detached checkout read-only.
func AddStageOutcomeWorktree(ctx context.Context, repoPath, id, integratedCommit string) (string, error) {
	if repoPath == "" || !stageOutcomeName.MatchString(id) || !taskAttemptCommit.MatchString(integratedCommit) {
		return "", fmt.Errorf("stage outcome checkout requires repository, independent identity and exact integration commit")
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	repo, err := filepath.EvalSymlinks(repoPath)
	if err != nil {
		return "", err
	}
	repo, err = filepath.Abs(repo)
	if err != nil {
		return "", err
	}
	if err := validateTaskCheckCommits(ctx, repo, integratedCommit, integratedCommit); err != nil {
		return "", err
	}
	if err := retainStageOutcomeCheckpoint(ctx, repo, id, integratedCommit); err != nil {
		return "", err
	}
	parent := filepath.Join(filepath.Dir(repo), "worktrees")
	if err := os.Mkdir(parent, 0o750); err != nil && !os.IsExist(err) {
		return "", err
	}
	info, err := os.Lstat(parent)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("stage outcome worktree parent must be a directory: %v", err)
	}
	dir := filepath.Join(parent, id)
	if info, err := os.Lstat(dir); err == nil {
		if !info.IsDir() {
			return "", fmt.Errorf("stage outcome checkout must be a directory")
		}
	} else if os.IsNotExist(err) {
		if _, err := taskCheckGit(ctx, repo, nil, "worktree", "add", "--detach", dir, integratedCommit); err != nil {
			return "", err
		}
	} else {
		return "", err
	}
	if err := validateTaskCheckWorktree(ctx, repo, dir, integratedCommit); err != nil {
		return "", err
	}
	exists, err := readStageOutcomeCheckpoint(ctx, repo, id, integratedCommit)
	if err != nil {
		return "", err
	}
	if !exists {
		return "", fmt.Errorf("stage outcome checkpoint disappeared during checkout")
	}
	return dir, nil
}

func readStageOutcomeCheckpoint(ctx context.Context, repo, id, commit string) (bool, error) {
	ref := "refs/tide/stage-outcome-checkpoints/" + id
	actual, err := taskCheckGit(ctx, repo, nil, "for-each-ref", "--format=%(refname) %(objectname) %(symref)", ref)
	if err != nil {
		return false, err
	}
	if actual == "" {
		return false, nil
	}
	if actual != ref+" "+commit {
		return false, fmt.Errorf("stage outcome checkpoint changed or became indirect")
	}
	return true, nil
}

func retainStageOutcomeCheckpoint(ctx context.Context, repo, id, commit string) error {
	exists, err := readStageOutcomeCheckpoint(ctx, repo, id, commit)
	if err != nil || exists {
		return err
	}
	ref := "refs/tide/stage-outcome-checkpoints/" + id
	_, writeErr := taskCheckGit(ctx, repo, nil, "update-ref", "--no-deref", ref, commit, strings.Repeat("0", 40))
	// An identical concurrent initializer may have won the compare-and-swap.
	exists, err = readStageOutcomeCheckpoint(ctx, repo, id, commit)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("stage outcome checkpoint was not retained: %w", writeErr)
	}
	return nil
}
