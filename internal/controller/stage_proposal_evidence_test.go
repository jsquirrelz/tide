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

package controller

import (
	"context"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var _ = Describe("Stage proposal evidence", Label("stage-execution"), func() {
	It("keeps reused child plan files subject to independent evidence checks", func() {
		ref := tidev1.StageArtifactRef{SourceUID: "project", Path: "plan.json"}
		manifest := tidev1.StageArtifactRef{SourceUID: "project", Path: "children.json"}
		plan := &tidev1.StagePlanBinding{Artifact: ref, ChildrenManifest: manifest}
		proposal := &stageadmission.PlannerProposal{Stages: &stageadmission.ChildManifest[stageadmission.StageProposal]{
			Children: []stageadmission.ManifestChild[stageadmission.StageProposal]{
				{ChildKey: "left", Spec: &stageadmission.StageProposal{Plan: plan}},
				{ChildKey: "right", Spec: &stageadmission.StageProposal{Plan: plan, ContextRefs: []tidev1.StageArtifactRef{ref}}},
			},
		}}
		refs, nested := stageProposalEvidenceRefs(proposal, "project")
		Expect(nested).To(ConsistOf(plan))
		Expect(refs).To(ConsistOf(ref))
		for _, author := range []string{"", "another-project"} {
			refs, nested = stageProposalEvidenceRefs(proposal, author)
			Expect(nested).To(BeEmpty())
			Expect(refs).To(ConsistOf(ref, manifest))
		}
	})

	It("verifies every reference location against its bound source and Git bytes", func() {
		project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "evidence", Namespace: "default", UID: "evidence-project", ResourceVersion: "1"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
		repo, ref := admissionManifestRepository(project, []byte("pinned evidence"))
		project.Status.Git.BaseSHA = ref.Commit
		project.Status.StageRootPending = &tidev1.StageAdmissionRecord{Key: tidev1.StageRevisionKey{Revision: 1, PlanDigest: strings.Repeat("a", 64)}, ChildMode: "stages"}
		inventory := &stageadmission.ProjectInventory{Project: project}
		r := &StageReconciler{}
		// A planner that reads accepted work cites files at that commit. Only
		// work on the run branch counts, not whatever else descends from the base.
		accepted := acceptedWorkFixture(repo, plumbing.NewHash(ref.Commit))
		branch := plumbing.NewBranchReferenceName("tide/run-evidence")
		project.Status.Git.BranchName = branch.Short()
		cite := func(commit string) error {
			evidence := ref
			evidence.Commit = commit
			return r.checkStageProposalEvidence(context.Background(), repo, project, inventory, &stageadmission.PlannerProposal{NoWork: &tidev1.StageNoWork{Reason: "Already delivered", EvidenceRefs: []tidev1.StageArtifactRef{evidence}}})
		}
		Expect(repo.Storer.SetReference(plumbing.NewHashReference(branch, plumbing.NewHash(ref.Commit)))).To(Succeed())
		Expect(cite(accepted.String())).NotTo(Succeed(), "a commit outside the run branch was accepted")
		Expect(repo.Storer.SetReference(plumbing.NewHashReference(branch, accepted))).To(Succeed())
		Expect(cite(accepted.String())).To(Succeed())
		for _, location := range []string{"acceptance", "no-work", "context", "child artifact", "child manifest", "child acceptance", "child no-work"} {
			for _, mutation := range []string{"valid", "hash", "commit", "source", "execution"} {
				evidence := ref
				switch mutation {
				case "hash":
					evidence.SHA256 = strings.Repeat("b", 64)
				case "commit":
					evidence.Commit = strings.Repeat("c", 40)
				case "source":
					evidence.SourceUID = "unbound-source"
				case "execution":
					evidence.ExecutionID = "unbound-attempt"
				}
				criterion := tidev1.StageAcceptanceCriterion{ID: "proof", Description: "Inspect evidence", CheckRefs: []tidev1.StageArtifactRef{evidence}}
				noWork := &tidev1.StageNoWork{Reason: "Already delivered", EvidenceRefs: []tidev1.StageArtifactRef{evidence}}
				proposal := &stageadmission.PlannerProposal{}
				child := &stageadmission.StageProposal{Plan: &tidev1.StagePlanBinding{Artifact: ref, ChildrenManifest: ref}}
				switch location {
				case "acceptance":
					proposal.Acceptance = []tidev1.StageAcceptanceCriterion{criterion}
				case "no-work":
					proposal.NoWork = noWork
				default:
					proposal.Stages = &stageadmission.ChildManifest[stageadmission.StageProposal]{Children: []stageadmission.ManifestChild[stageadmission.StageProposal]{{ChildKey: "child", Spec: child}}}
					switch location {
					case "context":
						child.ContextRefs = []tidev1.StageArtifactRef{evidence}
					case "child artifact":
						child.Plan.Artifact = evidence
					case "child manifest":
						child.Plan.ChildrenManifest = evidence
					case "child acceptance":
						child.Plan.Acceptance = []tidev1.StageAcceptanceCriterion{criterion}
					case "child no-work":
						child.Plan.NoWork = noWork
					}
				}
				err := r.checkStageProposalEvidence(context.Background(), repo, project, inventory, proposal)
				if mutation == "valid" {
					Expect(err).NotTo(HaveOccurred(), location)
				} else {
					Expect(err).To(HaveOccurred(), location+" "+mutation)
				}
			}
		}
	})
})
