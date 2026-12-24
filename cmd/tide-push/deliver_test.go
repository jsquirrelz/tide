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
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// deliverFixture clones origin into a workspace and advances the local run
// branch by one commit per file, as Task acceptance does in the manager.
func deliverFixture(t *testing.T, files map[string]string) (origin, workspace string, base plumbing.Hash, commits []plumbing.Hash) {
	t.Helper()
	origin, base = seedBareRepo(t, t.TempDir())
	workspace = t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if exit, stderr := stderrAndRun(t, ctx, pushConfig{Mode: "clone", RepoURL: "file://" + origin, Workspace: workspace, RunBranch: deliverBranch}, ""); exit != exitSuccess {
		t.Fatalf("clone exit=%d stderr=%s", exit, stderr)
	}
	repo, err := gogit.PlainOpen(filepath.Join(workspace, "repo.git"))
	if err != nil {
		t.Fatal(err)
	}
	parent := base
	for _, name := range []string{"one.txt", "two.txt"} {
		content, ok := files[name]
		if !ok {
			continue
		}
		if removed, ok := strings.CutPrefix(content, "rm:"); ok {
			parent = commitTree(t, repo, parent, removed, "", nil)
		} else {
			parent = commitFile(t, repo, parent, name, content)
		}
		commits = append(commits, parent)
	}
	if err := repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(deliverBranch), parent)); err != nil {
		t.Fatal(err)
	}
	return origin, workspace, base, commits
}

const deliverBranch = "tide/run-deliver-1"

// leakFixture matches the gitleaks anthropic-api-key rule (the same fixture as
// TestRunPushModeGitleaksBlocksAnthropicKey).
const leakFixture = "sk-ant-api03-odJFCrnl2edlBDdz1C5Jau2RJtBRnlWmTSHf6pWkLUyifDLkDmWJ6UuVTAIjvFu7WICPhDeOZIiBOB-Y6sHrFH2ZUCr-lAA"

// commitFile writes a commit adding name on top of parent's tree directly to
// the object store, without a worktree.
func commitFile(t *testing.T, repo *gogit.Repository, parent plumbing.Hash, name, content string) plumbing.Hash {
	t.Helper()
	blob := repo.Storer.NewEncodedObject()
	blob.SetType(plumbing.BlobObject)
	w, err := blob.Writer()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	blobHash, err := repo.Storer.SetEncodedObject(blob)
	if err != nil {
		t.Fatal(err)
	}
	return commitTree(t, repo, parent, "", name, &object.TreeEntry{Name: name, Mode: 0o100644, Hash: blobHash})
}

// commitTree commits parent's tree without the removed entry and with added.
func commitTree(t *testing.T, repo *gogit.Repository, parent plumbing.Hash, removed, message string, added *object.TreeEntry) plumbing.Hash {
	t.Helper()
	parentCommit, err := repo.CommitObject(parent)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := parentCommit.Tree()
	if err != nil {
		t.Fatal(err)
	}
	var entries []object.TreeEntry
	for _, entry := range tree.Entries {
		if entry.Name != removed {
			entries = append(entries, entry)
		}
	}
	if added != nil {
		entries = append(entries, *added)
	}
	next := &object.Tree{Entries: entries}
	treeObj := repo.Storer.NewEncodedObject()
	if err := next.Encode(treeObj); err != nil {
		t.Fatal(err)
	}
	treeHash, err := repo.Storer.SetEncodedObject(treeObj)
	if err != nil {
		t.Fatal(err)
	}
	sig := object.Signature{Name: "TIDE Agent", Email: "tide-agent@tideproject.k8s", When: time.Unix(1700000000, 0)}
	c := &object.Commit{Author: sig, Committer: sig, Message: "change " + removed + message, TreeHash: treeHash, ParentHashes: []plumbing.Hash{parent}}
	commitObj := repo.Storer.NewEncodedObject()
	if err := c.Encode(commitObj); err != nil {
		t.Fatal(err)
	}
	hash, err := repo.Storer.SetEncodedObject(commitObj)
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

func readDeliveryEnvelope(t *testing.T, workspace, projectUID, commit string) pushResult {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(workspace, "envelopes", "delivery", projectUID+"-"+commit+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var result pushResult
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func originBranch(t *testing.T, origin string) plumbing.Hash {
	t.Helper()
	repo, err := gogit.PlainOpen(origin)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := repo.Reference(plumbing.NewBranchReferenceName(deliverBranch), false)
	if err != nil {
		return plumbing.ZeroHash
	}
	return ref.Hash()
}

func TestRunDeliverPushesExactAcceptedCommitOnce(t *testing.T) {
	origin, ws, base, commits := deliverFixture(t, map[string]string{"one.txt": "one\n", "two.txt": "two\n"})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	const projectUID = "deliver-uid"
	const secret = "pat-secret-value"
	// Deliver the first accepted commit even though the run branch moved on.
	cfg := pushConfig{Mode: "deliver", Workspace: ws, ProjectUID: projectUID, Branch: deliverBranch, DeliverCommit: commits[0].String(), BaseSHA: base.String()}
	for attempt, want := range []string{"", deliveryReasonAlready} {
		exit, stderr := stderrAndRun(t, ctx, cfg, secret)
		if exit != exitSuccess || bytes.Contains(stderr, []byte(secret)) {
			t.Fatalf("attempt %d exit=%d stderr=%s", attempt, exit, stderr)
		}
		envelope := readDeliveryEnvelope(t, ws, projectUID, cfg.DeliverCommit)
		if envelope.Kind != envelopeKindDelivery || envelope.Reason != want || envelope.HeadSHA != cfg.DeliverCommit || envelope.Branch != deliverBranch || envelope.ProjectUID != projectUID || envelope.ExitCode != exitSuccess {
			t.Fatalf("attempt %d envelope = %+v", attempt, envelope)
		}
		if got := originBranch(t, origin); got != commits[0] {
			t.Fatalf("attempt %d origin %s = %s, want %s", attempt, deliverBranch, got, commits[0])
		}
	}
	// A later accepted commit advances only from the leased delivery.
	next := cfg
	next.DeliverCommit, next.LastPushedSHA = commits[1].String(), commits[0].String()
	if exit, stderr := stderrAndRun(t, ctx, next, ""); exit != exitSuccess {
		t.Fatalf("advance exit=%d stderr=%s", exit, stderr)
	}
	if got := originBranch(t, origin); got != commits[1] {
		t.Fatalf("origin %s = %s, want %s", deliverBranch, got, commits[1])
	}
	stale := next
	stale.DeliverCommit, stale.LastPushedSHA = commits[1].String(), base.String()
	stale.ProjectUID = "deliver-stale"
	if exit, _ := stderrAndRun(t, ctx, stale, ""); exit != exitSuccess {
		t.Fatalf("a commit origin already names must report delivered, exit=%d", exit)
	}
	if envelope := readDeliveryEnvelope(t, ws, stale.ProjectUID, stale.DeliverCommit); envelope.Reason != deliveryReasonAlready {
		t.Fatalf("stale lease on delivered commit envelope = %+v", envelope)
	}
}

func TestRunDeliverFailsClosed(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, c := range []struct {
		name   string
		files  map[string]string
		mutate func(*pushConfig, plumbing.Hash, []plumbing.Hash)
		exit   int
		reason string
	}{
		{name: "secret in intermediate history", files: map[string]string{"one.txt": "ANTHROPIC_API_KEY=" + leakFixture + " \n", "two.txt": "rm:one.txt"},
			exit: exitLeakBlocked, reason: "leak-detected"},
		{name: "external remote change", files: map[string]string{"one.txt": "one\n", "two.txt": "two\n"},
			mutate: func(cfg *pushConfig, _ plumbing.Hash, commits []plumbing.Hash) {
				cfg.LastPushedSHA = commits[0].String()
			},
			exit: exitLeaseFailed, reason: "lease-rejected"},
		{name: "commit not on the run branch", files: map[string]string{"one.txt": "one\n"},
			mutate: func(cfg *pushConfig, base plumbing.Hash, _ []plumbing.Hash) {
				cfg.DeliverCommit, cfg.BaseSHA = cfg.BaseSHA, base.String()
			},
			exit: exitInvariant, reason: deliveryReasonNotOnBranch},
		{name: "main branch", files: map[string]string{"one.txt": "one\n"},
			mutate: func(cfg *pushConfig, _ plumbing.Hash, _ []plumbing.Hash) { cfg.Branch = "main" },
			exit:   exitInvariant, reason: "invalid-branch"},
		{name: "history above an unrelated base", files: map[string]string{"one.txt": "one\n", "two.txt": "two\n"},
			mutate: func(cfg *pushConfig, _ plumbing.Hash, commits []plumbing.Hash) {
				cfg.BaseSHA = commits[1].String()
				cfg.DeliverCommit = commits[0].String()
			},
			exit: exitInvariant, reason: deliveryReasonUnverifiable},
	} {
		t.Run(c.name, func(t *testing.T) {
			origin, ws, base, commits := deliverFixture(t, c.files)
			cfg := pushConfig{Mode: "deliver", Workspace: ws, ProjectUID: "deliver-fail", Branch: deliverBranch, DeliverCommit: commits[len(commits)-1].String(), BaseSHA: base.String()}
			if c.mutate != nil {
				c.mutate(&cfg, base, commits)
			}
			if c.name == "commit not on the run branch" {
				// A commit the manager holds that the run branch does not contain.
				repo, err := gogit.PlainOpen(filepath.Join(ws, "repo.git"))
				if err != nil {
					t.Fatal(err)
				}
				cfg.DeliverCommit = commitFile(t, repo, base, "side.txt", "side\n").String()
			}
			if c.name == "external remote change" {
				repo, err := gogit.PlainOpen(origin)
				if err != nil {
					t.Fatal(err)
				}
				if err := repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(deliverBranch), base)); err != nil {
					t.Fatal(err)
				}
			}
			before := originBranch(t, origin)
			exit, stderr := stderrAndRun(t, ctx, cfg, "")
			if exit != c.exit {
				t.Fatalf("exit=%d want %d stderr=%s", exit, c.exit, stderr)
			}
			if c.reason != "invalid-branch" {
				if envelope := readDeliveryEnvelope(t, ws, cfg.ProjectUID, cfg.DeliverCommit); envelope.Reason != c.reason || envelope.Kind != envelopeKindDelivery {
					t.Fatalf("envelope = %+v, want reason %q", envelope, c.reason)
				}
			}
			if got := originBranch(t, origin); got != before {
				t.Fatalf("a refused delivery moved origin from %s to %s", before, got)
			}
		})
	}
}
