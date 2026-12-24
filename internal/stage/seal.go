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
	"fmt"
	"sort"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

type sealChildBinding struct {
	ChildKey string                `json:"childKey"`
	Scope    tidev1alpha3.ScopeRef `json:"scope"`
}

// MaterializationSeal hashes a validated manifest and its complete observed
// child UID mapping, domain-separated by Project/parent identity and revision.
// It does not publish admission or prove read freshness, semantic validity,
// approval or acceptance. Empty manifests still require no-work validation.
// ResourceVersions are transient read fences, not durable content identity.
// Child own-plan revisions are not included in the UID mapping: a nested Stage
// can revise its own plan without rewriting its containing manifest membership.
// Authored initial plan bindings and pinned dependencies remain in the manifest.
func MaterializationSeal[T any](project, parent tidev1alpha3.ScopeRef, key tidev1alpha3.StageRevisionKey, manifest *ChildManifest[T], bindings []ChildBinding) (string, error) {
	if err := validateSealParent(project, parent, key); err != nil {
		return "", err
	}
	if manifest == nil || manifest.ManifestVersion != 1 || (manifest.ChildMode != childModeStages && manifest.ChildMode != childModeTasks) || manifest.Children == nil {
		return "", fmt.Errorf("validated child manifest is required for seal")
	}
	if parent == project && manifest.ChildMode != childModeStages {
		return "", fmt.Errorf("project root seal requires Stage children")
	}
	byKey, _, err := indexChildBindings(bindings)
	if err != nil {
		return "", err
	}
	normalized := *manifest
	normalized.Children = append([]ManifestChild[T]{}, manifest.Children...)
	sort.Slice(normalized.Children, func(a, b int) bool { return normalized.Children[a].ChildKey < normalized.Children[b].ChildKey })
	keys, err := sealMemberKeys(&normalized)
	if err != nil {
		return "", err
	}
	if len(keys) != len(bindings) {
		return "", fmt.Errorf("seal requires exactly every manifest child binding")
	}
	sealed := make([]sealChildBinding, 0, len(bindings))
	kind := kindStage
	if manifest.ChildMode == childModeTasks {
		kind = kindTask
	}
	for i, childKey := range keys {
		binding, exists := byKey[childKey]
		if !exists || binding.Scope.Kind != kind || binding.Scope.UID == parent.UID || binding.Scope.UID == project.UID || (i > 0 && keys[i-1] == childKey) {
			return "", fmt.Errorf("manifest child has missing, duplicate or mismatched seal binding")
		}
		sealed = append(sealed, sealChildBinding{ChildKey: childKey, Scope: binding.Scope})
	}
	raw, err := canonicalJSON(normalized)
	if err != nil {
		return "", err
	}
	if len(raw) > 262144 {
		return "", fmt.Errorf("canonical seal manifest exceeds product byte ceiling")
	}
	return contentDigest(struct {
		Version  int                           `json:"sealVersion"`
		Project  tidev1alpha3.ScopeRef         `json:"project"`
		Parent   tidev1alpha3.ScopeRef         `json:"parent"`
		Key      tidev1alpha3.StageRevisionKey `json:"key"`
		Manifest ChildManifest[T]              `json:"manifest"`
		Bindings []sealChildBinding            `json:"bindings"`
	}{Version: 1, Project: project, Parent: parent, Key: key, Manifest: normalized, Bindings: sealed})
}

// Keep the original manifest bytes in the digest. Include every physical
// Task UID, even when several candidates share one authored proposal.
func sealMemberKeys[T any](manifest *ChildManifest[T]) ([]string, error) {
	if tasks, ok := any(manifest).(*ChildManifest[TaskProposal]); ok {
		keys, err := taskMemberKeys(tasks, nil)
		sort.Strings(keys)
		return keys, err
	}
	keys := make([]string, len(manifest.Children))
	for i, child := range manifest.Children {
		if child.Spec == nil {
			return nil, fmt.Errorf("missing child proposal for seal")
		}
		keys[i] = child.ChildKey
	}
	return keys, nil
}

func validateSealParent(project, parent tidev1alpha3.ScopeRef, key tidev1alpha3.StageRevisionKey) error {
	if project.Kind != kindProject || project.Name == "" || !boundedText(project.UID, 128) || key.Revision < 1 || !validDigest(key.PlanDigest) {
		return fmt.Errorf("valid Project and revision seal binding is required")
	}
	if parent != project && (!validBoundScope(parent) || parent.Kind != kindStage || parent.UID == project.UID) {
		return fmt.Errorf("seal parent must be the Project or one of its Stages")
	}
	return nil
}
