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

package anthropic

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// TestRun_WorktreeChildLift covers the 260729-lge winner-carrier defect: a
// write-capable rung planner sibling (Role=="planner", Rung!="") commits its
// child-CRD decomposition to its own worktree (worktrees/<uid>/children/*.json)
// instead of the envelopes-dir channel (envelopes/<uid>/children/*.json) that
// readChildCRDs originally only ever scanned. Without the lift, out.ChildCRDs
// stays empty for that sibling even though it produced real, valid children —
// exactly the lap-4 runtime evidence (lap4-DEFECT.md).
func TestRun_WorktreeChildLift(t *testing.T) {
	t.Run("lift fires for a git-emitting rung planner", func(t *testing.T) {
		tmp := t.TempDir()
		a := newFakeExecAnthropic(t, tmp, fixtureStreamJSON)
		in := envelopeFixture("uid-worktree-lift")
		in.Role = "planner"
		in.Level = "plan"
		in.Rung = "plan"

		worktreeDir := filepath.Join(tmp, "worktrees", in.TaskUID)
		if err := os.MkdirAll(worktreeDir, 0o755); err != nil {
			t.Fatalf("mkdir worktree dir: %v", err)
		}
		childrenDir := filepath.Join(worktreeDir, "children")
		writeChild(t, childrenDir, "task-01.json", `{"kind":"Task","name":"task-01-add-farewell","spec":{"prompt":"add farewell"}}`)
		writeChild(t, childrenDir, "task-02.json", `{"kind":"Task","name":"task-02-update-main","spec":{"prompt":"update main"}}`)
		// No envelopes/<uid>/children dir at all — the envelope channel came up empty.

		out, err := a.Run(context.Background(), in)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if out.ExitCode != 0 {
			t.Fatalf("ExitCode: got %d, want 0 (reason=%q)", out.ExitCode, out.Reason)
		}
		if len(out.ChildCRDs) != 2 {
			t.Fatalf("ChildCRDs: got %d, want 2 (lifted from the worktree children dir)", len(out.ChildCRDs))
		}
		if out.ChildCRDs[0].Name != "task-01-add-farewell" || out.ChildCRDs[1].Name != "task-02-update-main" {
			t.Errorf("ChildCRDs names = [%q, %q], want [task-01-add-farewell, task-02-update-main]",
				out.ChildCRDs[0].Name, out.ChildCRDs[1].Name)
		}
		for _, c := range out.ChildCRDs {
			if c.Kind != "Task" {
				t.Errorf("Kind = %q, want Task", c.Kind)
			}
			wantPrefix := filepath.Join("worktrees", in.TaskUID, "children")
			if filepath.Dir(c.SourcePath) != wantPrefix {
				t.Errorf("SourcePath = %q, want dir prefix %q", c.SourcePath, wantPrefix)
			}
		}
		if out.ChildCount != len(out.ChildCRDs) {
			t.Errorf("ChildCount = %d, want %d (== len(ChildCRDs))", out.ChildCount, len(out.ChildCRDs))
		}
		if !pkgdispatch.IsEnvelopeComplete(out) {
			t.Errorf("IsEnvelopeComplete(out) = false, want true (ExitCode==0 && len(ChildCRDs)==ChildCount)")
		}
	})

	t.Run("no double-lift when the envelope channel is already populated", func(t *testing.T) {
		tmp := t.TempDir()
		a := newFakeExecAnthropic(t, tmp, fixtureStreamJSON)
		in := envelopeFixture("uid-no-double-lift")
		in.Role = "planner"
		in.Level = "plan"
		in.Rung = "plan"

		worktreeDir := filepath.Join(tmp, "worktrees", in.TaskUID)
		if err := os.MkdirAll(worktreeDir, 0o755); err != nil {
			t.Fatalf("mkdir worktree dir: %v", err)
		}
		// Distinct child present ONLY on the worktree channel — must NOT surface.
		writeChild(t, filepath.Join(worktreeDir, "children"), "task-worktree-only.json",
			`{"kind":"Task","name":"task-worktree-only","spec":{"prompt":"should not appear"}}`)

		// The envelope channel IS populated — this is authoritative.
		envelopesChildrenDir := filepath.Join(tmp, "envelopes", in.TaskUID, "children")
		writeChild(t, envelopesChildrenDir, "task-envelope.json",
			`{"kind":"Task","name":"task-envelope-child","spec":{"prompt":"from envelope channel"}}`)

		out, err := a.Run(context.Background(), in)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if out.ExitCode != 0 {
			t.Fatalf("ExitCode: got %d, want 0 (reason=%q)", out.ExitCode, out.Reason)
		}
		if len(out.ChildCRDs) != 1 {
			t.Fatalf("ChildCRDs: got %d, want 1 (envelopes-dir channel only, no worktree append)", len(out.ChildCRDs))
		}
		if out.ChildCRDs[0].Name != "task-envelope-child" {
			t.Errorf("ChildCRDs[0].Name = %q, want task-envelope-child", out.ChildCRDs[0].Name)
		}
		for _, c := range out.ChildCRDs {
			if c.Name == "task-worktree-only" {
				t.Errorf("worktree-only child leaked into ChildCRDs despite a populated envelope channel: %v", out.ChildCRDs)
			}
		}
	})

	t.Run("ordinary planner never lifts from the worktree", func(t *testing.T) {
		tmp := t.TempDir()
		a := newFakeExecAnthropic(t, tmp, fixtureStreamJSON)
		in := envelopeFixture("uid-ordinary-planner-no-lift")
		in.Role = "planner"
		in.Level = "plan"
		in.Rung = "" // ordinary hierarchy planner — IsRepoWriteCapable() is false

		worktreeDir := filepath.Join(tmp, "worktrees", in.TaskUID)
		if err := os.MkdirAll(worktreeDir, 0o755); err != nil {
			t.Fatalf("mkdir worktree dir: %v", err)
		}
		writeChild(t, filepath.Join(worktreeDir, "children"), "task-worktree-only.json",
			`{"kind":"Task","name":"task-worktree-only","spec":{"prompt":"should not appear"}}`)
		// No envelopes/<uid>/children dir — the envelope channel is empty too.

		out, err := a.Run(context.Background(), in)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if out.ExitCode != 0 {
			t.Fatalf("ExitCode: got %d, want 0 (reason=%q)", out.ExitCode, out.Reason)
		}
		if len(out.ChildCRDs) != 0 {
			t.Errorf("ChildCRDs: got %d, want 0 (D-A4: ordinary planner never lifts from a worktree)", len(out.ChildCRDs))
		}
	})
}
