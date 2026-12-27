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
	"maps"
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"
)

func progressCommit(t *testing.T, repo *gogit.Repository, files map[string]string, link string, parents ...plumbing.Hash) plumbing.Hash {
	t.Helper()
	ctx := context.Background()
	raw := make(map[string][]byte, len(files))
	for name, content := range files {
		raw[name] = []byte(content)
	}
	tree, _, err := storePlannerFiles(ctx, repo, raw)
	if err != nil {
		t.Fatal(err)
	}
	for n := range tree.Entries {
		if tree.Entries[n].Name == link {
			tree.Entries[n].Mode = filemode.Symlink
		}
	}
	hash, err := storeRootObject(ctx, repo, tree)
	if err != nil {
		t.Fatal(err)
	}
	signature := object.Signature{Name: "Fixture", Email: "fixture@example.invalid", When: time.Unix(1003, 0)}
	commit, err := storeRootObject(ctx, repo, &object.Commit{Author: signature, Committer: signature, ParentHashes: parents, TreeHash: hash, Message: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	return commit
}

// A checkpoint is written by a Pod that also ran model commands. The manager
// starts the next attempt from it only when it is exactly what a worker saves.
func TestReadTaskProgress(t *testing.T) {
	t.Parallel()
	start := map[string]string{"kept.txt": "same\n", "gone.txt": "old\n", "other.txt": "not declared\n"}
	with := func(change map[string]string, without ...string) map[string]string {
		files := maps.Clone(start)
		maps.Copy(files, change)
		for _, name := range without {
			delete(files, name)
		}
		return files
	}
	many := map[string]string{}
	for n := 0; n <= taskProgressMaxFiles; n++ {
		many[fmt.Sprintf("src/%d.txt", n)] = "x"
	}
	declared := []string{"src", "gone.txt", "link"}
	for name, tc := range map[string]struct {
		files   map[string]string
		link    string
		parents string
		commit  string
		files2  int
		problem string
	}{
		"declared work":     {files: with(map[string]string{"src/a.txt": "new\n"}, "gone.txt"), files2: 2},
		"none":              {commit: "none"},
		"undeclared file":   {files: with(map[string]string{"src/a.txt": "new\n", "other.txt": "changed\n"}), problem: "does not declare"},
		"undeclared delete": {files: with(map[string]string{"src/a.txt": "new\n"}, "other.txt"), problem: "does not declare"},
		"similar name":      {files: with(map[string]string{"src-other": "new\n"}), problem: "does not declare"},
		"symbolic link":     {files: with(map[string]string{"link": "/etc/passwd"}), link: "link", problem: "not a regular file"},
		"too large":         {files: with(map[string]string{"src/a.txt": strings.Repeat("x", taskProgressMaxBytes+1)}), problem: "larger than"},
		"too many":          {files: with(many), problem: "changes 1001 files"},
		"nothing changed":   {files: start, problem: "changes 0 files"},
		"another parent":    {files: with(map[string]string{"src/a.txt": "new\n"}), parents: "other", problem: "does not follow"},
		"no parent":         {files: with(map[string]string{"src/a.txt": "new\n"}), parents: "none", problem: "does not follow"},
		"a merge":           {files: with(map[string]string{"src/a.txt": "new\n"}), parents: "both", problem: "does not follow"},
		"missing commit":    {commit: "missing", problem: "is missing"},
		"symbolic name":     {commit: "symbolic", problem: "symbolic"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo, err := gogit.Init(memory.NewStorage(), nil)
			if err != nil {
				t.Fatal(err)
			}
			base := progressCommit(t, repo, start, "")
			other := progressCommit(t, repo, map[string]string{"x": "y"}, "")
			e := &tidev1.StageTaskExecution{ID: "attempt", Settled: true}
			input := &TaskInput{Task: tidev1.ScopeRef{UID: "task-uid"}, BaseCommit: "unused", Repair: &TaskRepair{StartCommit: base.String()}, Spec: tidev1.TaskSpec{DeclaredOutputPaths: declared}}
			reference := plumbing.ReferenceName(dispatch.TaskProgressReference("task-uid", "attempt"))
			saved := plumbing.NewHash(strings.Repeat("1", 40))
			if tc.commit == "" {
				parents := map[string][]plumbing.Hash{"": {base}, "other": {other}, "none": nil, "both": {base, other}}[tc.parents]
				saved = progressCommit(t, repo, tc.files, tc.link, parents...)
			}
			ref := plumbing.NewHashReference(reference, saved)
			if tc.commit == "symbolic" {
				ref = plumbing.NewSymbolicReference(reference, "refs/heads/main")
			}
			if tc.commit != "none" {
				if err := repo.Storer.SetReference(ref); err != nil {
					t.Fatal(err)
				}
			}
			progress, err := ReadTaskProgress(context.Background(), repo, input, e)
			if tc.problem != "" {
				if !errors.Is(err, errTaskProgressUnusable) || !strings.Contains(err.Error(), tc.problem) || progress != nil {
					t.Fatal("an unsafe checkpoint was accepted, or refused for another reason:", progress, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.commit == "none" {
				if progress != nil {
					t.Fatal("found a checkpoint that nobody saved")
				}
				return
			}
			if progress == nil || progress.Commit != saved.String() || progress.Files != tc.files2 {
				t.Fatalf("checkpoint: %+v", progress)
			}
			e.Settled = false
			if _, err := ReadTaskProgress(context.Background(), repo, input, e); err == nil {
				t.Fatal("read the checkpoint of an attempt whose worker may still move it")
			}
		})
	}
}
