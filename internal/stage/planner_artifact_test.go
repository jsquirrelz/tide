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
	"reflect"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func plannerArtifactFixture(t *testing.T) (PlannerArtifactWriter, string) {
	t.Helper()
	repo, dir, base, _ := gitManifestFixture(t)
	project := rootArtifactProject(base.Commit)
	project.ResourceVersion = "1"
	scope := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "root", Namespace: project.Namespace, UID: "root-uid", ResourceVersion: "2"}, Spec: tidev1.StageSpec{ProjectRef: projectScope(project), Goal: "Deliver the outcome"}}
	return PlannerArtifactWriter{Repository: repo, Project: project, Stage: scope, Revision: 1, ExecutionID: "planner-execution-1", BaseCommit: base.Commit, Policy: ResolvePolicy(), AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(context.Context) error { return nil }, Validate: func(*PlannerProposal) error { return nil }}, dir
}

func TestPlannerArtifactsPersistCompleteProposalWithoutMovingBranch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	writer, dir := plannerArtifactFixture(t)
	out := plannerEnvelopeFixture(t)
	before := writer.Stage.DeepCopy()
	head, err := writer.Repository.Head()
	if err != nil {
		t.Fatal(err)
	}
	first, err := writer.Persist(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	if first.Artifact.SourceUID != string(writer.Stage.UID) || first.Artifact.ExecutionID != writer.ExecutionID || first.Artifact.Commit != first.ChildrenManifest.Commit {
		t.Fatal("artifact producer identity missing")
	}
	raw, err := ReadGitManifest(ctx, writer.Repository, first.ChildrenManifest, nil)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := DecodeTaskProposals(raw, func(*TaskProposal) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	promptPath := manifest.Children[0].Spec.PromptPath
	if !strings.HasPrefix(promptPath, "task-prompts/") || promptPath == "prompts/work.md" {
		t.Fatal("prompt not bound to content")
	}
	commit, err := writer.Repository.CommitObject(plumbing.NewHash(first.Artifact.Commit))
	if err != nil {
		t.Fatal(err)
	}
	prompt, err := commit.File(promptPath)
	if err != nil {
		t.Fatal(err)
	}
	text, err := prompt.Contents()
	if err != nil || text != "Produce out.txt and verify its contents" {
		t.Fatal("prompt content changed", err)
	}
	currentHead, err := writer.Repository.Head()
	if err != nil || head.Hash() != currentHead.Hash() {
		t.Fatal("planner artifact moved HEAD", err)
	}
	if len(commit.ParentHashes) != 1 || commit.ParentHashes[0].String() != writer.BaseCommit || !reflect.DeepEqual(before, writer.Stage) {
		t.Fatal("base lineage or caller changed")
	}
	writer.Repository, err = gogit.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	second, err := writer.Persist(ctx, out)
	if err != nil || !reflect.DeepEqual(first, second) {
		t.Fatal("reopened retry changed artifacts", err)
	}
}

func TestPlannerPromptChangeChangesDigestAndCannotRewriteExecution(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	writer, _ := plannerArtifactFixture(t)
	out := plannerEnvelopeFixture(t)
	first, err := writer.Persist(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	var wire plannerProposalWire
	if err := json.Unmarshal(out.StageProposal, &wire); err != nil {
		t.Fatal(err)
	}
	wire.TaskPrompts["prompts/work.md"] = "Produce a different result and run a different check"
	out.StageProposal, err = json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := writer.Persist(ctx, out); got != nil || err == nil {
		t.Fatal("same execution was rewritten")
	}
	writer.ExecutionID = "planner-execution-2"
	writer.Revision = 2
	second, err := writer.Persist(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	if first.Digest == second.Digest || first.ChildrenManifest.SHA256 == second.ChildrenManifest.SHA256 {
		t.Fatal("prompt-only change did not affect plan binding")
	}
}

func TestPlannerArtifactsRecoverLostRetentionResponse(t *testing.T) {
	t.Parallel()
	for _, after := range []bool{false, true} {
		t.Run(map[bool]string{false: "before write", true: "lost response"}[after], func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			writer, dir := plannerArtifactFixture(t)
			out := plannerEnvelopeFixture(t)
			writer.Repository = &gogit.Repository{Storer: &rootReferenceFailure{Storer: writer.Repository.Storer, after: after}}
			if got, err := writer.Persist(ctx, out); got != nil || err == nil {
				t.Fatal("failed retention returned usable binding")
			}
			repo, err := gogit.PlainOpen(dir)
			if err != nil {
				t.Fatal(err)
			}
			writer.Repository = repo
			first, err := writer.Persist(ctx, out)
			if err != nil {
				t.Fatal(err)
			}
			second, err := writer.Persist(ctx, out)
			if err != nil || !reflect.DeepEqual(first, second) {
				t.Fatal("retention recovery did not converge", err)
			}
		})
	}
}

func TestPlannerArtifactsStopWhenCurrentInputFenceFails(t *testing.T) {
	t.Parallel()
	writer, _ := plannerArtifactFixture(t)
	out := plannerEnvelopeFixture(t)
	calls := 0
	lost := errors.New("authoring inputs changed")
	writer.CheckCurrent = func(context.Context) error {
		calls++
		if calls == 3 {
			return lost
		}
		return nil
	}
	if got, err := writer.Persist(context.Background(), out); got != nil || !errors.Is(err, lost) {
		t.Fatal("changed input returned usable binding", err)
	}
	refs, err := writer.Repository.Storer.IterReferences()
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	if err := refs.ForEach(func(ref *plumbing.Reference) error {
		if strings.HasPrefix(ref.Name().String(), "refs/tide/stage-proposals/") {
			count++
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("retention published after fence failure")
	}
}
