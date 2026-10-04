package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunTaskCheckCheckoutMode(t *testing.T) {
	repo, head := seedBareRepo(t, t.TempDir())
	cfg := pushConfig{
		Mode: "task-check-checkout", Repo: repo,
		UID:    "tide-stage-check-" + strings.Repeat("a", 40),
		Branch: head.String(), CandidateCommit: head.String(),
	}
	exit, stderr := stderrAndRun(t, context.Background(), cfg, "")
	if exit != exitSuccess {
		t.Fatalf("task-check-checkout exit=%d, stderr=%s", exit, stderr)
	}
	dir := filepath.Join(filepath.Dir(repo), "worktrees", cfg.UID)
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil || strings.TrimSpace(string(out)) != head.String() {
		t.Fatalf("wrong check checkpoint: %s: %v", out, err)
	}
	if err := exec.Command("git", "-C", dir, "symbolic-ref", "-q", "HEAD").Run(); err == nil {
		t.Fatal("check checkout acquired a mutable branch")
	}
}
