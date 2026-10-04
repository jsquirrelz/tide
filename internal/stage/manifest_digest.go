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
	"sort"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// ManifestPlanDigest constructs behavioral content from a typed, already
// validated manifest and a Stage's authored inputs. It excludes display titles
// and normalizes child dependency sets without changing the caller's data.
// Artifact bytes/provenance, capabilities, resolved policy validity, graph and
// admission checks remain separate. Calling this function does not approve work.
func ManifestPlanDigest[T StageProposal | TaskProposal](stage *tidev1alpha3.Stage, manifest *ChildManifest[T], resolved ResolvedPolicy) (string, error) {
	if stage == nil || stage.Spec.Plan == nil || manifest == nil || manifest.ManifestVersion != 1 || manifest.Children == nil || len(manifest.Children) > 16 || manifest.ChildMode != stage.Spec.Plan.ChildMode {
		return "", fmt.Errorf("matching Stage plan and complete typed manifest are required")
	}
	expectedMode := childModeTasks
	var shape T
	if _, ok := any(shape).(StageProposal); ok {
		expectedMode = childModeStages
	}
	if manifest.ChildMode != expectedMode {
		return "", fmt.Errorf("manifest mode does not match proposal type")
	}
	content := PlanContent{Goal: stage.Spec.Goal, ContextRefs: stage.Spec.ContextRefs, ChildMode: manifest.ChildMode, PlanningPrerequisites: stage.Spec.PlanningPrerequisites, ExecutionDependencies: stage.Spec.ExecutionDependencies, Acceptance: stage.Spec.Plan.Acceptance, NoWork: stage.Spec.Plan.NoWork, Policy: resolved.Policy}
	content.Children = make([]ChildContent, 0, len(manifest.Children))
	for _, child := range manifest.Children {
		if child.Spec == nil {
			return "", fmt.Errorf("manifest child spec is required")
		}
		normalized, err := normalizedChildContent(any(child.Spec))
		if err != nil {
			return "", err
		}
		content.Children = append(content.Children, ChildContent{ChildKey: child.ChildKey, Spec: normalized})
	}
	return PlanDigest(content)
}

func normalizedChildContent(spec any) (map[string]json.RawMessage, error) {
	raw, err := json.Marshal(spec)
	if err != nil {
		return nil, err
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	var planning, execution []ProposalPrerequisite
	switch proposal := spec.(type) {
	case *StageProposal:
		delete(out, "title")
		planning, execution = proposal.PlanningPrerequisites, proposal.ExecutionDependencies
	case *TaskProposal:
		execution = proposal.ExecutionDependencies
	default:
		return nil, fmt.Errorf("unsupported behavioral child proposal")
	}
	for _, set := range []struct {
		name      string
		refs      []ProposalPrerequisite
		execution bool
	}{{"planningPrerequisites", planning, false}, {"executionDependencies", execution, true}} {
		if err := validateProposalPrerequisites(set.refs, set.execution); err != nil {
			return nil, err
		}
		// Empty and omitted dependency sets have identical behavior.
		if len(set.refs) == 0 {
			delete(out, set.name)
			continue
		}
		entries := make([]json.RawMessage, 0, len(set.refs))
		for _, ref := range set.refs {
			encoded, err := canonicalJSON(ref)
			if err != nil {
				return nil, err
			}
			entries = append(entries, encoded)
		}
		sort.Slice(entries, func(a, b int) bool { return string(entries[a]) < string(entries[b]) })
		encoded, err := json.Marshal(entries)
		if err != nil {
			return nil, err
		}
		out[set.name] = encoded
	}
	return out, nil
}
