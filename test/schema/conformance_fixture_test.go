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

package schema

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	sigsyaml "sigs.k8s.io/yaml"
)

// TestConformanceFixture_StrictDecode decodes the provider conformance Project
// the way hack/scripts/conformance_provider.py renders it: a Stage Project whose
// every field is known to the v1alpha3 schema and whose Stage defaults pass
// policy validation. The live run is the only other reader of this file.
func TestConformanceFixture_StrictDecode(t *testing.T) {
	path := filepath.Join(findRepoRoot(t), "test", "integration", "kind", "testdata", "conformance-fixture", "project.yaml")
	raw, err := os.ReadFile(path) //nolint:gosec // fixed repository path
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	rendered := strings.NewReplacer("__VENDOR__", "anthropic", "__MODEL__", "claude-haiku-4-5",
		"__SECRET_NAME__", "tide-secrets-anthropic", "__IMAGE__", "ghcr.io/jsquirrelz/tide-langgraph-verifier:test").Replace(string(raw))
	docs := splitYAMLDocs([]byte(rendered))
	if len(docs) != 1 || !isProjectDoc(docs[0]) {
		t.Fatalf("%s must hold exactly one Project document, got %d documents", path, len(docs))
	}
	var project tideprojectv1alpha3.Project
	if err := sigsyaml.UnmarshalStrict(docs[0], &project); err != nil {
		t.Fatalf("UnmarshalStrict: %v", err)
	}
	if project.Spec.TopologyMode != tideprojectv1alpha3.TopologyModeStages {
		t.Errorf("topologyMode = %q, want stages", project.Spec.TopologyMode)
	}
	if project.Spec.Budget.AbsoluteCapCents <= 0 {
		t.Error("budget.absoluteCapCents must cap the live run")
	}
	if s := project.Spec.Subagent; s.Vendor != "anthropic" || s.Model != "claude-haiku-4-5" || s.Image == "" {
		t.Errorf("subagent = %+v, want the substituted vendor, model and image", s)
	}
	if project.Spec.ProviderSecretRef != "tide-secrets-anthropic" || project.Spec.Git == nil || project.Spec.Git.CredsSecretRef != "tide-secrets-anthropic" {
		t.Error("provider and git credentials must both name the substituted Secret")
	}
	if project.Spec.StageDefaults == nil || project.Spec.StageDefaults.Verification == nil ||
		project.Spec.StageDefaults.Verification.Commands == nil || len(*project.Spec.StageDefaults.Verification.Commands) == 0 {
		t.Fatal("stageDefaults.verification.commands must give every Task a check")
	}
	if err := stageadmission.ValidatePolicy(project.Spec.StageDefaults); err != nil {
		t.Errorf("stageDefaults: %v", err)
	}
}
