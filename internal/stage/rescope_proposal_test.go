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
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const proposalBranch = "tide/run-proposal"

// proposalLineageFixture keeps the Project integration branch at its base
// while a reviewed replacement commit exists only in the object store.
func proposalLineageFixture(t *testing.T) (*gogit.Repository, *tidev1.Project, tidev1.StageArtifactRef, func(*tidev1.StageArtifactRef) *tidev1.StagePlanBinding) {
	t.Helper()
	repo, dir, base, _ := gitManifestFixture(t)
	proposal := commitManifestFixture(t, repo, dir, []byte(`{"manifestVersion":1,"childMode":"tasks","children":[{"childKey":"write"}]}`))
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "delivery", UID: "project-uid"}}
	project.Status.Git = tidev1.GitStatus{CloneComplete: true, BranchName: proposalBranch, BaseSHA: base.Commit}
	setReference(t, repo, plumbing.NewHashReference(plumbing.NewBranchReferenceName(proposalBranch), plumbing.NewHash(base.Commit)))
	plan := func(ref *tidev1.StageArtifactRef) *tidev1.StagePlanBinding {
		ref.SourceUID = string(project.UID)
		return &tidev1.StagePlanBinding{Revision: 2, Artifact: *ref, ChildrenManifest: *ref, ChildMode: childModeTasks}
	}
	return repo, project, proposal, plan
}

func setReference(t *testing.T, repo *gogit.Repository, ref *plumbing.Reference) {
	t.Helper()
	if err := repo.Storer.SetReference(ref); err != nil {
		t.Fatal(err)
	}
}

func TestReadReplacementAcceptsRetainedProposalOffBranch(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	repo, project, proposal, plan := proposalLineageFixture(t)
	if err := verifyReplacementLineage(ctx, repo, project, proposal.Commit, plan(&proposal)); err == nil || !strings.Contains(err.Error(), "does not contain") {
		t.Fatalf("unretained off-branch replacement: %v", err)
	}
	setReference(t, repo, plumbing.NewHashReference(pkggit.RescopeProposalReference(string(project.UID), proposal.Commit), plumbing.NewHash(proposal.Commit)))
	if err := verifyReplacementLineage(ctx, repo, project, proposal.Commit, plan(&proposal)); err != nil {
		t.Fatalf("retained replacement rejected: %v", err)
	}
	branch, err := repo.Reference(plumbing.NewBranchReferenceName(proposalBranch), false)
	if err != nil || branch.Hash().String() != project.Status.Git.BaseSHA {
		t.Fatalf("integration branch moved: %v %v", branch, err)
	}
}

func TestReadReplacementRejectsUnauthenticatedRetainedProposal(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	for _, fault := range []string{"different hash", "symbolic", "other Project", "not descended from base", "plan outside commit", "integration tip"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			repo, project, proposal, plan := proposalLineageFixture(t)
			commit, binding := proposal.Commit, plan(&proposal)
			name := pkggit.RescopeProposalReference(string(project.UID), commit)
			retained := plumbing.NewHashReference(name, plumbing.NewHash(commit))
			switch fault {
			case "different hash":
				retained = plumbing.NewHashReference(name, plumbing.NewHash(project.Status.Git.BaseSHA))
			case "symbolic":
				retained = plumbing.NewSymbolicReference(name, plumbing.NewBranchReferenceName(proposalBranch))
			case "other Project":
				retained = plumbing.NewHashReference(pkggit.RescopeProposalReference("other-project", commit), plumbing.NewHash(commit))
			case "not descended from base":
				orphan := copyCommit(t, repo, commit)
				commit = orphan.String()
				binding.Artifact.Commit, binding.ChildrenManifest.Commit = commit, commit
				retained = plumbing.NewHashReference(pkggit.RescopeProposalReference(string(project.UID), commit), orphan)
			case "plan outside commit":
				later := copyCommit(t, repo, commit, plumbing.NewHash(commit)).String()
				binding.Artifact.Commit, binding.ChildrenManifest.Commit = later, later
			case "integration tip":
				// The established path stays available without retention.
				setReference(t, repo, plumbing.NewHashReference(plumbing.NewBranchReferenceName(proposalBranch), plumbing.NewHash(commit)))
				if err := verifyReplacementLineage(ctx, repo, project, commit, binding); err != nil {
					t.Fatalf("integration tip replacement rejected: %v", err)
				}
				return
			}
			setReference(t, repo, retained)
			if err := verifyReplacementLineage(ctx, repo, project, commit, binding); err == nil {
				t.Fatalf("%s authenticated a replacement", fault)
			}
		})
	}
}

func copyCommit(t *testing.T, repo *gogit.Repository, commit string, parents ...plumbing.Hash) plumbing.Hash {
	t.Helper()
	source, err := repo.CommitObject(plumbing.NewHash(commit))
	if err != nil {
		t.Fatal(err)
	}
	copied := &object.Commit{Author: source.Author, Committer: source.Committer, TreeHash: source.TreeHash, ParentHashes: parents, Message: "copy\n"}
	hash, err := storeRootObject(t.Context(), repo, copied)
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

// replacementAnchorCase pins the replacement-anchor decision for the Python
// outcome worker: tip and ref targets name "base" or "replacement".
type replacementAnchorCase struct {
	Case     string                     `json:"case"`
	Tip      string                     `json:"tip"`
	Refs     []replacementAnchorCaseRef `json:"refs"`
	Accepted bool                       `json:"accepted"`
}

type replacementAnchorCaseRef struct {
	Project  string `json:"project"`
	Target   string `json:"target"`
	Symbolic bool   `json:"symbolic,omitempty"`
}

// TestReplacementAnchorWireCases emits the decisions of replacementAnchor over
// the retained outcome subject repository. The outcome worker reads the same
// golden and must decide each case alike.
func TestReplacementAnchorWireCases(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../pkg/dispatch/testdata/stage_outcome_check_wire.json")
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		StageOutcomeCheck struct {
			Subject struct {
				BaseCommit string `json:"baseCommit"`
				Scope      struct {
					ProjectRef struct {
						UID string `json:"uid"`
					} `json:"projectRef"`
				} `json:"scope"`
			} `json:"subject"`
		} `json:"stageOutcomeCheck"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	base := wire.StageOutcomeCheck.Subject.BaseCommit
	projectUID := wire.StageOutcomeCheck.Subject.Scope.ProjectRef.UID
	current := func(project string) string {
		if project == "other" {
			return "other-project"
		}
		return projectUID
	}
	cases := []replacementAnchorCase{
		{Case: "integrated", Tip: "replacement"},
		{Case: "retained", Tip: "base", Refs: []replacementAnchorCaseRef{{Project: "current", Target: "replacement"}}},
		{Case: "integrated and retained", Tip: "replacement", Refs: []replacementAnchorCaseRef{{Project: "current", Target: "replacement"}}},
		{Case: "unreviewed", Tip: "base"},
		{Case: "retained elsewhere", Tip: "base", Refs: []replacementAnchorCaseRef{{Project: "current", Target: "base"}}},
		{Case: "retained for another Project", Tip: "base", Refs: []replacementAnchorCaseRef{{Project: "other", Target: "replacement"}}},
		{Case: "indirect retained", Tip: "base", Refs: []replacementAnchorCaseRef{{Project: "current", Target: "replacement", Symbolic: true}}},
	}
	for i := range cases {
		c := &cases[i]
		if c.Refs == nil {
			c.Refs = []replacementAnchorCaseRef{}
		}
		_, repo, _, _, _ := outcomeSubjectFixture(t)
		parent, err := repo.CommitObject(plumbing.NewHash(base))
		if err != nil {
			t.Fatal(err)
		}
		signature := object.Signature{Name: "Fixture", Email: "fixture@example.invalid", When: time.Unix(1000, 0).UTC()}
		replacement := &object.Commit{Author: signature, Committer: signature, Message: "Reviewed replacement\n", TreeHash: parent.TreeHash, ParentHashes: []plumbing.Hash{parent.Hash}}
		encoded := repo.Storer.NewEncodedObject()
		if err := replacement.Encode(encoded); err != nil {
			t.Fatal(err)
		}
		hash, err := repo.Storer.SetEncodedObject(encoded)
		if err != nil {
			t.Fatal(err)
		}
		commit := map[string]string{"base": base, "replacement": hash.String()}
		for _, ref := range c.Refs {
			name := pkggit.RescopeProposalReference(current(ref.Project), commit["replacement"])
			target := plumbing.NewHashReference(name, plumbing.NewHash(commit[ref.Target]))
			if ref.Symbolic {
				indirect := plumbing.NewBranchReferenceName("indirect-proposal")
				if err := repo.Storer.SetReference(plumbing.NewHashReference(indirect, plumbing.NewHash(commit[ref.Target]))); err != nil {
					t.Fatal(err)
				}
				target = plumbing.NewSymbolicReference(name, indirect)
			}
			if err := repo.Storer.SetReference(target); err != nil {
				t.Fatal(err)
			}
		}
		_, err = replacementAnchor(context.Background(), repo, projectUID, commit[c.Tip], commit["replacement"])
		c.Accepted = err == nil
	}
	golden, err := json.MarshalIndent(cases, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	golden = append(golden, '\n')
	path := "../../pkg/dispatch/testdata/stage_replacement_anchor_cases.json"
	if os.Getenv("TIDE_UPDATE_REPLACEMENT_ANCHOR_GOLDEN") == "1" {
		if err := os.WriteFile(path, golden, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	actual, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(actual, golden) {
		t.Fatalf("Go-emitted replacement anchor golden differs (%v); regenerate with TIDE_UPDATE_REPLACEMENT_ANCHOR_GOLDEN=1", err)
	}
}
