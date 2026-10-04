package main

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunStageOutcomeCheckoutMode(t *testing.T) {
	var stderr bytes.Buffer
	code := run(context.Background(), pushConfig{Mode: "stage-outcome-checkout", Repo: t.TempDir(), UID: "tide-stage-outcome-" + strings.Repeat("a", 40), Branch: strings.Repeat("b", 40)}, &bytes.Buffer{}, &stderr)
	// A missing commit must hold through the native mode, not an unknown-mode path.
	if code != exitGenericFail || strings.Contains(stderr.String(), "unknown mode") || !strings.Contains(stderr.String(), "stage-outcome-checkout") {
		t.Fatal("native Stage outcome checkout mode unavailable", code, stderr.String())
	}
}

func TestRunStageOutcomeCheckoutPinsExactCommit(t *testing.T) {
	repo, head := seedBareRepo(t, t.TempDir())
	cfg := pushConfig{Mode: "stage-outcome-checkout", Repo: repo, UID: "tide-stage-outcome-" + strings.Repeat("a", 40), Branch: head.String()}
	code, stderr := stderrAndRun(t, context.Background(), cfg, "")
	if code != exitSuccess {
		t.Fatal("native outcome initializer failed", code, stderr)
	}
	dir := filepath.Join(filepath.Dir(repo), "worktrees", cfg.UID)
	got, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil || strings.TrimSpace(string(got)) != head.String() {
		t.Fatal("wrong outcome checkpoint", err)
	}
	if err := exec.Command("git", "-C", dir, "symbolic-ref", "-q", "HEAD").Run(); err == nil {
		t.Fatal("outcome checkout acquired mutable branch")
	}
}
