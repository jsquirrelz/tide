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

package harness

import (
	"fmt"
	"os"
	"path/filepath"

	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

// addWorktreeFunc is the package-level test seam — production code resolves
// it to pkggit.AddWorktree (D-B4 worktrees-per-Task). Tests override the var
// to record invocation counts without spinning up a real bare repo.
var addWorktreeFunc = pkggit.AddWorktree

// EnsureWorktree prepares the per-Task working tree on the shared per-Project
// PVC before the subagent's Run() executes its prompt (which assumes a
// `cd /workspace/worktrees/<task-uid>/` step succeeds).
//
// Write-capability-based dispatch (D-A4 / D-B4 / Phase 57 D-G1):
//
//   - A REPO-WRITE-CAPABLE dispatch — an executor Task (Role=="executor",
//     D-B4) or a Phase 57 rung-marked shadow-pair sibling
//     (EnvelopeIn.Rung != "", D-G1) — gets an isolated working tree at
//     <workspaceRoot>/worktrees/<TaskUID>/ via pkggit.AddWorktree, so two
//     write-capable dispatches in the same wave can commit concurrently
//     without racing on a shared .git/index. [pkgdispatch.EnvelopeIn]'s own
//     write-capability predicate is the single gate this decision reads —
//     see its doc comment before adding a new write-capable dispatch class.
//   - An ordinary hierarchy planner (Role=="planner", Rung=="") emits
//     artifacts to /workspace/artifacts/... only; it never touches the
//     working repo, so it does NOT need a worktree. EnsureWorktree
//     short-circuits returning nil for this case — preserving the Phase 2
//     D-A4 invariant that an ordinary planner has zero K8s verbs and zero
//     repo-write surface. This is the UNCHANGED D-A4 invariant from plan
//     03-07, not a relaxation of it: DEFECTS.md #2 (Phase 57) was that the
//     rung-sibling case above was wrongly routed through this same
//     short-circuit before the write-capability predicate existed —
//     widening the gate closes that defect without touching the
//     ordinary-planner case.
//
// EnsureWorktree is idempotent: a re-call for a TaskUID that already has a
// valid .git in its worktree directory returns nil without re-cloning. This
// keeps the shim's pre-Run hook safe to invoke from a re-spawned subagent
// Pod after a chaos-resume restart.
//
// On the write-capable path, EnsureWorktree fails fast if
// <workspaceRoot>/repo.git is missing — the shared bare clone is a
// precondition that the Project reconciler establishes before any Task Job
// dispatches; its absence is a surface-able error (D-B6 first-push or
// initial-clone failure).
func EnsureWorktree(in pkgdispatch.EnvelopeIn, workspaceRoot, branch string) error {
	// D-A4 non-write-capable short-circuit. An ordinary hierarchy planner
	// (Role=="planner", Rung=="") or a verifier returns immediately.
	if !in.IsRepoWriteCapable() {
		return nil
	}

	bareRepoPath := filepath.Join(workspaceRoot, "repo.git")
	if _, err := os.Stat(bareRepoPath); err != nil {
		return fmt.Errorf("EnsureWorktree: bare repo at %s missing — Project clone must complete first: %w", bareRepoPath, err)
	}

	worktreeDir := filepath.Join(workspaceRoot, "worktrees", in.TaskUID)
	// Idempotent re-call: if the worktree dir already carries a valid
	// .git (file for go-git PlainClone non-bare, or dir for git-CLI), do
	// nothing. The .git path exists for both go-git PlainClone (writes a
	// .git directory in a non-bare clone) and CLI git worktree (writes a
	// .git file pointing at the bare repo's worktrees/ subdir).
	if _, err := os.Stat(filepath.Join(worktreeDir, ".git")); err == nil {
		return nil
	}

	if _, err := addWorktreeFunc(bareRepoPath, in.TaskUID, branch); err != nil {
		return fmt.Errorf("EnsureWorktree: add worktree taskUID=%s branch=%s: %w", in.TaskUID, branch, err)
	}
	return nil
}
