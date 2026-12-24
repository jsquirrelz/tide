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
