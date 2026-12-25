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
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/operator"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestStageImportReviewAndCreate(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	repo, err := gogit.PlainInit(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	source := makeProject("legacy")
	source.UID = "legacy-uid"
	source.Status.Budget.CostSpentCents = 307
	source.Status.Git.CloneComplete = true
	commit := func(path string, data []byte) tidev1.StageArtifactRef {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, path), data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := wt.Add(path); err != nil {
			t.Fatal(err)
		}
		hash, err := wt.Commit(path, &gogit.CommitOptions{Author: &object.Signature{Name: "Fixture", Email: "test@example.invalid", When: time.Unix(1, 0)}})
		if err != nil {
			t.Fatal(err)
		}
		return tidev1.StageArtifactRef{Path: path, Commit: hash.String(), SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), SourceUID: string(source.UID)}
	}
	artifact := commit("result.txt", []byte("legacy candidate"))
	artifact.ExecutionID = "legacy-execution"
	source.Status.Git.LastPushedSHA = artifact.Commit
	root := commit("roots.json", []byte(`{"manifestVersion":1,"childMode":"stages","children":[{"childKey":"review","spec":{"title":"Review","goal":"Verify the candidate"}}]}`))
	target := makeProject("fresh")
	target.Kind = "Project"
	target.APIVersion = tidev1.GroupVersion.String()
	target.Status = tidev1.ProjectStatus{}
	target.Spec.OutcomePrompt = "Check the retained work"
	target.Spec.Git = &tidev1.GitConfig{RepoURL: target.Spec.TargetRepo, CredsSecretRef: "destination"}
	review, err := json.Marshal(map[string]any{
		"apiVersion":    "tide.stage-import/v1",
		"sourceProject": map[string]string{"namespace": source.Namespace, "name": source.Name, "uid": string(source.UID)},
		"sourceCommit":  artifact.Commit,
		"artifacts":     []tidev1.StageArtifactRef{artifact},
		"rootProposals": []tidev1.StageArtifactRef{root},
		"target":        map[string]string{"namespace": target.Namespace, "name": target.Name, "goal": target.Spec.OutcomePrompt},
		"mapping":       []any{map[string]any{"source": artifact, "targetChildKey": "review", "use": "candidateOutput"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ref := commit("review.json", review)
	target.Spec.StageRootManifest = &ref
	scheme := testScheme(t)
	newClient := func(src *tidev1.Project) client.Client {
		return fake.NewClientBuilder().WithScheme(scheme).WithObjects(src).Build()
	}
	c := newClient(source)
	key := client.ObjectKeyFromObject(target)
	assertAbsent := func(t *testing.T, cl client.Client) {
		t.Helper()
		if err := cl.Get(ctx, key, &tidev1.Project{}); !apierrors.IsNotFound(err) {
			t.Fatalf("expected untouched destination, got %v", err)
		}
	}
	var out bytes.Buffer
	if err := runStageImport(ctx, c, repo, target, "", &out); err != nil {
		t.Fatal(err)
	}
	assertAbsent(t, c)
	var proposal stageImportProposal
	if err := json.Unmarshal(out.Bytes(), &proposal); err != nil {
		t.Fatal(err)
	}
	if !operator.ApprovalDigest(proposal.ReviewSHA256) || proposal.Project == nil || proposal.Provenance == nil ||
		proposal.Provenance.SourceCommit != artifact.Commit || proposal.Provenance.SourceProject.UID != string(source.UID) {
		t.Fatal("review lost its binding to the source Project or retained commit")
	}
	if proposal.Roots == nil || len(proposal.Roots.Children) != 1 ||
		!reflect.DeepEqual(proposal.Roots.Children[0].Spec.ContextRefs, []tidev1.StageArtifactRef{artifact}) {
		t.Fatal("review lost the candidate's original execution identity")
	}
	for _, scenario := range []string{"new UID", "moved commit", "changed credentials", "copied status", "existing UID", "legacy target", "wrong digest"} {
		t.Run(scenario, func(t *testing.T) {
			src, dst, digest := source.DeepCopy(), target.DeepCopy(), proposal.ReviewSHA256
			switch scenario {
			case "new UID":
				src.UID = "replacement"
			case "moved commit":
				src.Status.Git.LastPushedSHA = root.Commit
			case "changed credentials":
				dst.Spec.Git.CredsSecretRef = "other"
			case "copied status":
				dst.Status = src.Status
			case "existing UID":
				dst.UID = src.UID
			case "legacy target":
				dst.Spec.TopologyMode = tidev1.TopologyModeLegacy
			case "wrong digest":
				digest = strings.Repeat("0", 64)
			}
			cl := newClient(src)
			if err := runStageImport(ctx, cl, repo, dst, digest, io.Discard); err == nil {
				t.Fatal("unsafe creation succeeded")
			}
			assertAbsent(t, cl)
		})
	}
	if err := runStageImport(ctx, c, repo, target, proposal.ReviewSHA256, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := runStageImport(ctx, c, repo, target, proposal.ReviewSHA256, io.Discard); err == nil {
		t.Fatal("created destination twice")
	}
	var created, retained tidev1.Project
	if err := c.Get(ctx, key, &created); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(source), &retained); err != nil {
		t.Fatal(err)
	}
	if created.Spec.TopologyMode != tidev1.TopologyModeStages || created.Spec.Git == nil ||
		created.Spec.Git.BaseRef != ref.Commit || !reflect.DeepEqual(created.Spec, proposal.Project.Spec) {
		t.Fatal("created Project differs from reviewed destination")
	}
	if !reflect.DeepEqual(created.Status, tidev1.ProjectStatus{}) {
		t.Fatal("destination inherited legacy status")
	}
	if !reflect.DeepEqual(retained.Status, source.Status) || retained.UID != source.UID {
		t.Fatal("import modified the legacy Project")
	}
}
