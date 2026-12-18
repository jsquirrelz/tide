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
	"strings"
	"testing"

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
	ctx := t.Context()
	for _, fault := range []string{"different hash", "symbolic", "other Project", "not descended from base", "plan outside commit", "integration tip"} {
		t.Run(fault, func(t *testing.T) {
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
