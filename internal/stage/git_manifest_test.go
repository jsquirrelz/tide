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
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func gitManifestFixture(t *testing.T, authoredAt ...time.Time) (*gogit.Repository, string, tidev1alpha3.StageArtifactRef, []byte) {
	t.Helper()
	dir := t.TempDir()
	repo, err := gogit.PlainInit(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"manifestVersion":1,"childMode":"tasks","children":[]}`)
	ref := commitManifestFixture(t, repo, dir, raw, authoredAt...)
	return repo, dir, ref, raw
}

func commitManifestFixture(t *testing.T, repo *gogit.Repository, dir string, raw []byte, authoredAt ...time.Time) tidev1alpha3.StageArtifactRef {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "children.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = wt.Add("children.json"); err != nil {
		t.Fatal(err)
	}
	when := time.Unix(1, 0)
	if len(authoredAt) > 0 {
		when = authoredAt[0]
	}
	hash, err := wt.Commit("manifest", &gogit.CommitOptions{Author: &object.Signature{Name: "Test", Email: "test@example.invalid", When: when}})
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	return tidev1alpha3.StageArtifactRef{Path: "children.json", Commit: hash.String(), SHA256: hex.EncodeToString(sum[:]), SourceUID: "source-uid"}
}

func TestReadGitManifestPinsCommitAcrossBranchAndWorktreeChanges(t *testing.T) {
	t.Parallel()
	repo, dir, ref, raw := gitManifestFixture(t)
	commitManifestFixture(t, repo, dir, []byte("new committed content"))
	if err := os.WriteFile(filepath.Join(dir, ref.Path), []byte("uncommitted content"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadGitManifest(context.Background(), repo, ref, nil)
	if err != nil || string(got) != string(raw) {
		t.Fatalf("pinned read: %q %v", got, err)
	}
}

func TestReadGitManifestRejectsInvalidReferencesAndBytes(t *testing.T) {
	t.Parallel()
	repo, _, ref, raw := gitManifestFixture(t)
	for _, failure := range []string{"hash", "path", "commit", "short commit", "wrong format", "missing file", "source", "limit"} {
		t.Run(failure, func(t *testing.T) {
			changed := ref
			var limits *tidev1alpha3.StageLimits
			switch failure {
			case "hash":
				changed.SHA256 = strings.Repeat("a", 64)
			case "path":
				changed.Path = "../children.json"
			case "commit":
				changed.Commit = strings.Repeat("g", 40)
			case "short commit":
				changed.Commit = changed.Commit[:8]
			case "wrong format":
				changed.Commit = strings.Repeat("a", 64)
			case "missing file":
				changed.Path = "missing.json"
			case "source":
				changed.SourceUID = ""
			case "limit":
				limits = &tidev1alpha3.StageLimits{MaxManifestBytes: new(int32(len(raw) - 1))}
			}
			if got, err := ReadGitManifest(context.Background(), repo, changed, limits); got != nil || err == nil {
				t.Fatalf("invalid read succeeded: %q %v", got, err)
			}
		})
	}
	got, err := ReadGitManifest(context.Background(), repo, ref, &tidev1alpha3.StageLimits{MaxManifestBytes: new(int32(len(raw)))})
	if err != nil || string(got) != string(raw) {
		t.Fatalf("exact size rejected: %q %v", got, err)
	}
}

func TestReadGitManifestRejectsSymlinkAndCancellation(t *testing.T) {
	t.Parallel()
	repo, dir, ref, _ := gitManifestFixture(t)
	if err := os.Symlink("children.json", filepath.Join(dir, "link.json")); err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = wt.Add("link.json"); err != nil {
		t.Fatal(err)
	}
	hash, err := wt.Commit("link", &gogit.CommitOptions{Author: &object.Signature{Name: "Test", Email: "test@example.invalid", When: time.Unix(2, 0)}})
	if err != nil {
		t.Fatal(err)
	}
	ref.Commit, ref.Path = hash.String(), "link.json"
	sum := sha256.Sum256([]byte("children.json"))
	ref.SHA256 = hex.EncodeToString(sum[:])
	if got, err := ReadGitManifest(context.Background(), repo, ref, nil); got != nil || err == nil {
		t.Fatalf("symlink accepted: %q %v", got, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got, err := ReadGitManifest(ctx, repo, ref, nil); got != nil || err != context.Canceled {
		t.Fatalf("cancelled read: %q %v", got, err)
	}
}
