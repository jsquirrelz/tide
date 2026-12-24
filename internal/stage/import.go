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
	"fmt"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"k8s.io/apimachinery/pkg/util/validation"
)

// ImportReview is an immutable Git document. It carries no admission,
// verification or billing authority from the earlier Project.
type ImportReview struct {
	APIVersion    string `json:"apiVersion"`
	SourceProject struct {
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
		UID       string `json:"uid"`
	} `json:"sourceProject"`
	SourceCommit string                    `json:"sourceCommit"`
	Artifacts    []tidev1.StageArtifactRef `json:"artifacts"`
	Target       struct {
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
		Goal      string `json:"goal"`
	} `json:"target"`
	RootProposals []tidev1.StageArtifactRef `json:"rootProposals"`
	Mapping       []struct {
		Source         tidev1.StageArtifactRef `json:"source"`
		TargetChildKey string                  `json:"targetChildKey"`
		Use            string                  `json:"use"`
	} `json:"mapping"`
}

const importContext = "context"
const importVersion = "tide.stage-import/v1"

// ReadImportReview is shared by operator review and admission. The operator
// additionally checks the live source UID and commit before creating a run.
func ReadImportReview(ctx context.Context, repo *gogit.Repository, project *tidev1.Project) (*ImportReview, *ChildManifest[StageProposal], error) {
	ref := project.Spec.StageRootManifest
	if ref == nil {
		return nil, nil, fmt.Errorf("a committed import review is required")
	}
	raw, err := ReadGitManifest(ctx, repo, *ref, project.Spec.StageLimits)
	if err != nil {
		return nil, nil, err
	}
	return decodeImportReview(ctx, repo, project, raw)
}

func decodeImportReview(ctx context.Context, repo *gogit.Repository, project *tidev1.Project, raw []byte) (*ImportReview, *ChildManifest[StageProposal], error) {
	var doc ImportReview
	fields, syntax := inspectManifestJSON(raw, reflect.TypeFor[ImportReview]())
	if fields != nil || syntax != nil || !utf8.Valid(raw) || json.Unmarshal(raw, &doc) != nil || doc.APIVersion != importVersion {
		return nil, nil, fmt.Errorf("invalid %s review document", importVersion)
	}
	source, target, ref := doc.SourceProject, doc.Target, project.Spec.StageRootManifest
	if len(validation.IsDNS1123Label(source.Namespace)) > 0 || len(validation.IsDNS1123Subdomain(source.Name)) > 0 || source.UID != ref.SourceUID || ref.ExecutionID != "" || string(project.UID) == source.UID || source.Namespace == target.Namespace && source.Name == target.Name {
		return nil, nil, fmt.Errorf("import requires distinct, exact Project identities")
	}
	if target.Name != project.Name || target.Namespace != project.Namespace || target.Goal != project.Spec.OutcomePrompt || !boundedText(target.Goal, 16384) || strings.TrimSpace(target.Goal) == "" {
		return nil, nil, fmt.Errorf("import target differs from reviewed Project")
	}
	if len(doc.Artifacts) < 1 || len(doc.Artifacts) > 256 || len(doc.Mapping) < 1 || len(doc.Mapping) > 256 || len(doc.RootProposals) < 1 || len(doc.RootProposals) > 16 {
		return nil, nil, fmt.Errorf("invalid import batch size")
	}
	if err := requireCommitContains(ctx, repo, ref.Commit, doc.SourceCommit); err != nil {
		return nil, nil, err
	}
	if err := doc.verifyArtifacts(ctx, repo); err != nil {
		return nil, nil, err
	}
	roots, err := doc.roots(ctx, repo, project)
	if err != nil {
		return nil, nil, err
	}
	return &doc, roots, nil
}

func (d *ImportReview) verifyArtifacts(ctx context.Context, repo *gogit.Repository) error {
	available := make(map[tidev1.StageArtifactRef]bool)
	locations := make(map[[2]string]bool)
	for _, artifact := range d.Artifacts {
		key := [2]string{artifact.Commit, artifact.Path}
		if locations[key] || artifact.SourceUID != d.SourceProject.UID {
			return fmt.Errorf("ambiguous or foreign import artifact")
		}
		locations[key] = true
		if err := requireCommitContains(ctx, repo, d.SourceCommit, artifact.Commit); err != nil {
			return err
		}
		if _, err := ReadRetainedArtifact(ctx, repo, artifact); err != nil {
			return err
		}
		available[artifact] = false
	}
	for _, mapping := range d.Mapping {
		if _, ok := available[mapping.Source]; !ok || mapping.Use != importContext && mapping.Use != "candidateOutput" {
			return fmt.Errorf("invalid import mapping or undeclared artifact")
		}
		available[mapping.Source] = true
	}
	for _, used := range available {
		if !used {
			return fmt.Errorf("unmapped import artifact")
		}
	}
	return nil
}

func (d *ImportReview) roots(ctx context.Context, repo *gogit.Repository, p *tidev1.Project) (*ChildManifest[StageProposal], error) {
	batch := ChildManifest[StageProposal]{ManifestVersion: 1, ChildMode: childModeStages}
	byKey := make(map[string]*StageProposal)
	for _, ref := range d.RootProposals {
		if ref.SourceUID != d.SourceProject.UID || ref.ExecutionID != "" {
			return nil, fmt.Errorf("invalid import root provenance")
		}
		if err := requireCommitContains(ctx, repo, p.Spec.StageRootManifest.Commit, ref.Commit); err != nil {
			return nil, err
		}
		raw, err := ReadGitManifest(ctx, repo, ref, p.Spec.StageLimits)
		if err != nil {
			return nil, err
		}
		manifest, err := DecodeStageProposalsWithLimits(raw, p.Spec.StageLimits, func(s *StageProposal) error {
			if s.Plan != nil || len(s.ContextRefs) != 0 {
				return fmt.Errorf("import roots require fresh planning and explicitly mapped context")
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		if len(manifest.Children) == 0 {
			return nil, fmt.Errorf("empty import root proposal")
		}
		for _, child := range manifest.Children {
			if byKey[child.ChildKey] != nil {
				return nil, fmt.Errorf("duplicate import root key")
			}
			byKey[child.ChildKey] = child.Spec
			batch.Children = append(batch.Children, child)
		}
	}
	for _, m := range d.Mapping {
		root := byKey[m.TargetChildKey]
		if root == nil {
			return nil, fmt.Errorf("unknown import target child")
		}
		if slices.Contains(root.ContextRefs, m.Source) {
			return nil, fmt.Errorf("ambiguous duplicate import mapping")
		}
		// A candidate is input to fresh work. Only the new execution can produce
		// outputs, pay for verification and establish acceptance.
		root.ContextRefs = append(root.ContextRefs, m.Source)
	}
	raw, err := json.Marshal(batch)
	if err != nil {
		return nil, err
	}
	return DecodeStageProposalsWithLimits(raw, p.Spec.StageLimits, func(s *StageProposal) error {
		for _, deps := range [][]ProposalPrerequisite{s.PlanningPrerequisites, s.ExecutionDependencies} {
			for _, dep := range deps {
				if dep.Target != nil || byKey[dep.ChildKey] == nil {
					return fmt.Errorf("import dependencies must name new roots")
				}
			}
		}
		return nil
	})
}
