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
	"encoding/json"
	"fmt"
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// DefaultRootManifest derives the single initial Stage from the Project outcome.
// It creates no API objects or artifacts and never substitutes for an explicit
// root manifest. The coordinator must persist the artifact and validate/seal the
// entire root batch before Stage planning may start.
func DefaultRootManifest(project *tidev1.Project) (*ChildManifest[StageProposal], error) {
	if err := validateRootProject(project); err != nil {
		return nil, err
	}
	if project.Spec.StageRootManifest != nil {
		return nil, fmt.Errorf("explicit root manifest must be read and validated")
	}
	if !boundedText(project.Spec.OutcomePrompt, 16384) || strings.TrimSpace(project.Spec.OutcomePrompt) == "" {
		return nil, fmt.Errorf("stage bootstrap requires a nonempty outcome of at most 16384 characters")
	}
	manifest := &ChildManifest[StageProposal]{ManifestVersion: 1, ChildMode: childModeStages,
		Children: []ManifestChild[StageProposal]{{ChildKey: "root", Spec: &StageProposal{Title: "Project outcome", Goal: project.Spec.OutcomePrompt}}}}
	limits, err := ResolveLimits(project.Spec.StageLimits)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		return nil, err
	}
	if len(raw) > limits.MaxManifestBytes {
		return nil, fmt.Errorf("root manifest exceeds Project byte limit")
	}
	return manifest, nil
}

// RootManifestDigest binds a validated initial Stage manifest to Project outcome
// and effective root policy. Display titles are excluded just as for Stage plans.
// Project UID, artifact provenance, limits, capabilities and admission ownership
// require independent validation; this digest alone never authorizes child writes.
func RootManifestDigest(project *tidev1.Project, manifest *ChildManifest[StageProposal], resolved ResolvedPolicy) (string, error) {
	if err := validateRootProject(project); err != nil {
		return "", err
	}
	if manifest == nil || manifest.ManifestVersion != 1 || manifest.ChildMode != childModeStages || len(manifest.Children) == 0 {
		return "", manifestInvalid(fmt.Errorf("root admission requires a nonempty Stage manifest"))
	}
	limits, err := ResolveLimits(project.Spec.StageLimits)
	if err != nil {
		return "", err
	}
	if len(manifest.Children) > limits.MaxChildren {
		return "", manifestInvalid(fmt.Errorf("root manifest exceeds Project child limit"))
	}
	content := PlanContent{Goal: project.Spec.OutcomePrompt, ChildMode: childModeStages, Policy: resolved.Policy}
	for _, child := range manifest.Children {
		if child.Spec == nil {
			return "", manifestInvalid(fmt.Errorf("root child spec is required"))
		}
		normalized, err := normalizedChildContent(child.Spec)
		if err != nil {
			return "", err
		}
		content.Children = append(content.Children, ChildContent{ChildKey: child.ChildKey, Spec: normalized})
	}
	return PlanDigest(content)
}

func validateRootProject(project *tidev1.Project) error {
	if project == nil || project.Spec.TopologyMode != tidev1.TopologyModeStages || project.Name == "" || project.Namespace == "" || project.UID == "" || !project.DeletionTimestamp.IsZero() {
		return fmt.Errorf("root proposal requires an active observed Stage Project")
	}
	_, err := ResolveLimits(project.Spec.StageLimits)
	return err
}
