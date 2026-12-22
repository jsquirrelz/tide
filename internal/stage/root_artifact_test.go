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
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/storage"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func rootArtifactProject(base string) *tidev1.Project {
	project := rootProposalProject()
	project.Status.Git.CloneComplete = true
	project.Status.Git.BranchName = "tide/run-existing"
	project.Status.Git.BaseSHA = base
	return project
}

func TestRootArtifactSurvivesReopenWithoutChangingWorkspace(t *testing.T) {
	t.Parallel()
	repo, dir, base, _ := gitManifestFixture(t)
	project := rootArtifactProject(base.Commit)
	head, err := repo.Head()
	if err != nil {
		t.Fatal(err)
	}
	dirty := []byte("uncommitted operator content")
	if err := os.WriteFile(filepath.Join(dir, "children.json"), dirty, 0600); err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	status, err := wt.Status()
	if err != nil {
		t.Fatal(err)
	}
	ref, err := PersistDefaultRootManifest(context.Background(), repo, project, "Fixture", "fixture@example.invalid")
	if err != nil {
		t.Fatal(err)
	}
	repo, err = gogit.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := PersistDefaultRootManifest(context.Background(), repo, project, "Fixture", "fixture@example.invalid")
	if err != nil || retry != ref {
		t.Fatalf("root artifact retry changed: %+v %v", retry, err)
	}
	raw, err := ReadGitManifest(context.Background(), repo, ref, nil)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := DefaultRootManifest(project)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != string(expected) || ref.SourceUID != string(project.UID) || ref.ExecutionID != "" {
		t.Fatal("artifact identity or content changed")
	}
	currentHead, err := repo.Head()
	if err != nil || currentHead.Hash() != head.Hash() {
		t.Fatal("artifact changed HEAD", err)
	}
	currentBytes, err := os.ReadFile(filepath.Join(dir, "children.json"))
	if err != nil || string(currentBytes) != string(dirty) {
		t.Fatal("artifact changed worktree", err)
	}
	wt, err = repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	after, err := wt.Status()
	if err != nil || !reflect.DeepEqual(status, after) {
		t.Fatal("artifact changed index/status", err)
	}
	commit, err := repo.CommitObject(plumbing.NewHash(ref.Commit))
	if err != nil {
		t.Fatal(err)
	}
	if len(commit.ParentHashes) != 1 || commit.ParentHashes[0].String() != base.Commit {
		t.Fatal("base lineage missing")
	}
	retained, err := repo.Storer.Reference(rootArtifactReference(project, commit.Hash))
	if err != nil || retained.Hash() != commit.Hash {
		t.Fatal("artifact commit not retained", err)
	}
}

type rootReferenceFailure struct {
	storage.Storer
	after, failed bool
}

func (s *rootReferenceFailure) SetReference(ref *plumbing.Reference) error {
	if !s.failed {
		s.failed = true
		if s.after {
			if err := s.Storer.SetReference(ref); err != nil {
				return err
			}
		}
		return errors.New("injected reference write failure")
	}
	return s.Storer.SetReference(ref)
}

func TestRootArtifactRecoversInterruptedRetention(t *testing.T) {
	t.Parallel()
	for _, after := range []bool{false, true} {
		name := "before write"
		if after {
			name = "lost response"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo, dir, base, _ := gitManifestFixture(t)
			project := rootArtifactProject(base.Commit)
			faulty := &gogit.Repository{Storer: &rootReferenceFailure{Storer: repo.Storer, after: after}}
			failed, err := PersistDefaultRootManifest(context.Background(), faulty, project, "Fixture", "fixture@example.invalid")
			if err == nil || failed != (tidev1.StageArtifactRef{}) {
				t.Fatal("interrupted retention returned usable artifact")
			}
			reopened, err := gogit.PlainOpen(dir)
			if err != nil {
				t.Fatal(err)
			}
			first, err := PersistDefaultRootManifest(context.Background(), reopened, project, "Fixture", "fixture@example.invalid")
			if err != nil {
				t.Fatal(err)
			}
			second, err := PersistDefaultRootManifest(context.Background(), reopened, project, "Fixture", "fixture@example.invalid")
			if err != nil || first != second {
				t.Fatal("retry did not converge", err)
			}
			wrong := plumbing.NewHashReference(rootArtifactReference(project, plumbing.NewHash(first.Commit)), plumbing.NewHash(base.Commit))
			if err := reopened.Storer.SetReference(wrong); err != nil {
				t.Fatal(err)
			}
			if _, err := PersistDefaultRootManifest(context.Background(), reopened, project, "Fixture", "fixture@example.invalid"); err == nil {
				t.Fatal("conflicting retention reference overwritten")
			}
		})
	}
}

func TestRootArtifactRejectsMissingWorkspaceAndCancellation(t *testing.T) {
	t.Parallel()
	repo, _, base, _ := gitManifestFixture(t)
	for _, failure := range []string{"clone", "branch", "base", "short base", "author", "cancel", "explicit"} {
		t.Run(failure, func(t *testing.T) {
			project := rootArtifactProject(base.Commit)
			ctx := context.Background()
			name := "Fixture"
			switch failure {
			case "clone":
				project.Status.Git.CloneComplete = false
			case "branch":
				project.Status.Git.BranchName = ""
			case "base":
				project.Status.Git.BaseSHA = "0000000000000000000000000000000000000000"
			case "short base":
				project.Status.Git.BaseSHA = "abcd"
			case "author":
				name = "Bad\nIdentity"
			case "cancel":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			case "explicit":
				project.Spec.StageRootManifest = &base
			}
			ref, err := PersistDefaultRootManifest(ctx, repo, project, name, "fixture@example.invalid")
			if err == nil || ref != (tidev1.StageArtifactRef{}) {
				t.Fatal("invalid artifact persistence succeeded")
			}
		})
	}
}

func TestRootArtifactUsesBareRepositoryAndBindsProjectIdentity(t *testing.T) {
	t.Parallel()
	source, _, base, _ := gitManifestFixture(t)
	dir := t.TempDir()
	bare, err := gogit.PlainInit(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	objects, err := source.Storer.IterEncodedObjects(plumbing.AnyObject)
	if err != nil {
		t.Fatal(err)
	}
	if err := objects.ForEach(func(obj plumbing.EncodedObject) error {
		_, err := bare.Storer.SetEncodedObject(obj)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	project := rootArtifactProject(base.Commit)
	first, err := PersistDefaultRootManifest(context.Background(), bare, project, "Fixture", "fixture@example.invalid")
	if err != nil {
		t.Fatal(err)
	}
	bare, err = gogit.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReadGitManifest(context.Background(), bare, first, nil); err != nil {
		t.Fatal(err)
	}
	project.UID = "recreated-project"
	replaced, err := PersistDefaultRootManifest(context.Background(), bare, project, "Fixture", "fixture@example.invalid")
	if err != nil || replaced.Commit == first.Commit || replaced.SourceUID == first.SourceUID {
		t.Fatal("recreated Project inherited artifact identity", err)
	}
	project.Spec.OutcomePrompt += " Material addition"
	changed, err := PersistDefaultRootManifest(context.Background(), bare, project, "Fixture", "fixture@example.invalid")
	if err != nil || changed.Commit == replaced.Commit || changed.SHA256 == replaced.SHA256 {
		t.Fatal("changed outcome reused artifact content", err)
	}
}

func TestRootArtifactPreservesSharedObjectDirectories(t *testing.T) {
	t.Parallel()
	repo, dir, base, _ := gitManifestFixture(t)
	project := rootArtifactProject(base.Commit)
	ref, err := PersistDefaultRootManifest(context.Background(), repo, project, "Fixture", "fixture@example.invalid")
	if err != nil {
		t.Fatal(err)
	}
	commit, err := repo.CommitObject(plumbing.NewHash(ref.Commit))
	if err != nil {
		t.Fatal(err)
	}
	tree, err := commit.Tree()
	if err != nil {
		t.Fatal(err)
	}
	file, err := commit.File(ref.Path)
	if err != nil {
		t.Fatal(err)
	}
	for _, hash := range []plumbing.Hash{commit.Hash, tree.Hash, file.Hash} {
		info, err := os.Stat(filepath.Join(dir, ".git", "objects", hash.String()[:2]))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0070 != 0070 || info.Mode()&os.ModeSetgid == 0 {
			t.Fatalf("root artifact left shared object directory inaccessible to another writer: %s mode=%s", hash.String()[:2], info.Mode())
		}
	}
}
