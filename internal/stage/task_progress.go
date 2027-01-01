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

package stage

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// The bounds of verifier/checkpoint.py.
const (
	taskProgressMaxFiles = 1000
	taskProgressMaxBytes = 32 << 20
)

// errTaskProgressUnusable marks a checkpoint that is not what a worker saves.
// The next attempt then starts as if there were none.
var errTaskProgressUnusable = errors.New("task checkpoint is unusable")

// TaskProgress is the verified checkpoint of an attempt that was cut off: one
// commit on the attempt's start commit, with changes to declared files only.
// It is a place to start from and never evidence of finished work.
type TaskProgress struct {
	Commit string
	Files  int
}

// ReadTaskProgress reads the checkpoint of a settled attempt, or nil. It trusts
// nothing that the worker reported. While the attempt runs its worker still
// moves the reference, so callers ask only once the attempt is settled.
func ReadTaskProgress(ctx context.Context, repo *gogit.Repository, input *TaskInput, e *tidev1.StageTaskExecution) (*TaskProgress, error) {
	if repo == nil || input == nil || e == nil || !e.Settled {
		return nil, fmt.Errorf("task checkpoint requires a settled attempt and its input")
	}
	ref, err := repo.Storer.Reference(plumbing.ReferenceName(dispatch.TaskProgressReference(input.Task.UID, e.ID)))
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if ref.Type() != plumbing.HashReference {
		return nil, fmt.Errorf("%w: its reference is symbolic", errTaskProgressUnusable)
	}
	commit, err := repo.CommitObject(ref.Hash())
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return nil, fmt.Errorf("%w: commit %s is missing", errTaskProgressUnusable, ref.Hash())
	}
	if err != nil {
		return nil, err
	}
	if len(commit.ParentHashes) != 1 || commit.ParentHashes[0].String() != input.StartCommit() {
		return nil, fmt.Errorf("%w: commit %s does not follow the attempt's start commit", errTaskProgressUnusable, commit.Hash)
	}
	files, err := taskProgressFiles(ctx, repo, commit, input.Spec.DeclaredOutputPaths)
	if err != nil {
		return nil, err
	}
	return &TaskProgress{Commit: commit.Hash.String(), Files: files}, nil
}

func taskProgressFiles(ctx context.Context, repo *gogit.Repository, commit *object.Commit, declared []string) (int, error) {
	return taskDeltaFiles(ctx, repo, commit, commit.ParentHashes[0], declared)
}

func taskDeltaFiles(ctx context.Context, repo *gogit.Repository, commit *object.Commit, base plumbing.Hash, declared []string) (int, error) {
	start, err := repo.CommitObject(base)
	if err != nil {
		return 0, err
	}
	before, err := start.Tree()
	if err != nil {
		return 0, err
	}
	after, err := commit.Tree()
	if err != nil {
		return 0, err
	}
	changes, err := object.DiffTreeContext(ctx, before, after)
	if err != nil {
		return 0, err
	}
	if len(changes) == 0 || len(changes) > taskProgressMaxFiles {
		return 0, fmt.Errorf("%w: it changes %d files", errTaskProgressUnusable, len(changes))
	}
	size := int64(0)
	for _, change := range changes {
		for _, name := range []string{change.From.Name, change.To.Name} {
			if name != "" && !declaredPath(name, declared) {
				return 0, fmt.Errorf("%w: it changes %q, which the Task does not declare", errTaskProgressUnusable, name)
			}
		}
		if change.To.Name == "" {
			continue // deleted
		}
		if mode := change.To.TreeEntry.Mode; mode != filemode.Regular && mode != filemode.Executable {
			return 0, fmt.Errorf("%w: %q is not a regular file", errTaskProgressUnusable, change.To.Name)
		}
		bytes, err := repo.Storer.EncodedObjectSize(change.To.TreeEntry.Hash)
		if err != nil {
			return 0, err
		}
		if size += bytes; size > taskProgressMaxBytes {
			return 0, fmt.Errorf("%w: its files are larger than %d bytes", errTaskProgressUnusable, taskProgressMaxBytes)
		}
	}
	return len(changes), nil
}

// declaredPath is the worker's rule: a declared path covers itself and what is below it.
func declaredPath(name string, declared []string) bool {
	name = path.Clean(name)
	for _, entry := range declared {
		if entry = path.Clean(entry); name == entry || strings.HasPrefix(name, entry+"/") {
			return true
		}
	}
	return false
}
