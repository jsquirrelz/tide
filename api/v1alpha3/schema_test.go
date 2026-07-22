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

// Package v1alpha3_test carries structural unit tests for the v1alpha3 API type
// package. These tests validate the type-level shape of the Phase 40 CRANK-01
// copy-and-reshape (D-10 ModelSelection removal, D-02 artifact-first LevelOverrides
// semantics, SchemaRevision discriminator) without spinning up an envtest harness.
//
// Test name map:
//   - TestProjectSpecV1alpha3  — D-10: ProjectSpec has NO field ModelSelection
//   - TestLevelOverridesShape  — D-02: LevelOverrides retains fields
//     Milestone/Phase/Plan/Task (semantic rename, not a struct rename)
//   - TestSchemaRevisionField  — D-09: ProjectSpec.SchemaRevision exists with
//     json tag "schemaRevision"
//   - TestSystemCandidateExperimentSchemeRegistration — Phase 55: both new
//     kinds resolve via scheme.ObjectKinds
//   - TestSystemExperimentStatus_ZeroValueNoAggregateFields — Phase 55:
//     PERSIST-02/verify-no-aggregates discipline on the zero value
//   - TestCandidateIdentityJSONTags — Phase 55: CandidateIdentity mirrors
//     RunEvidence's model/promptVersion/runtimeVersion tags exactly
package v1alpha3_test

import (
	"encoding/json"
	"reflect"
	"testing"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"k8s.io/apimachinery/pkg/runtime"
)

// TestProjectSpecV1alpha3 asserts D-10: ProjectSpec no longer carries a
// ModelSelection field. Negative assertion catching a regression that
// reintroduces the dead field (zero readers outside api/ per RESEARCH.md).
func TestProjectSpecV1alpha3(t *testing.T) {
	projectSpecType := reflect.TypeFor[tidev1alpha3.ProjectSpec]()
	if _, ok := projectSpecType.FieldByName("ModelSelection"); ok {
		t.Errorf("ProjectSpec has field ModelSelection — D-10 requires it removed (dead field, duplicates Subagent.Levels)")
	}
}

// TestLevelOverridesShape asserts D-02: LevelOverrides retains the Go field
// names Milestone/Phase/Plan/Task and their JSON tags. D-02 is a semantic
// rename of what each key MEANS, not a struct/field rename — this test proves
// the shape survived the reshape.
func TestLevelOverridesShape(t *testing.T) {
	overrides := tidev1alpha3.LevelOverrides{
		Milestone: &tidev1alpha3.LevelConfig{Model: "claude-fable-5"},
		Phase:     &tidev1alpha3.LevelConfig{Model: "claude-opus-4-8"},
		Plan:      &tidev1alpha3.LevelConfig{Model: "claude-sonnet-5"},
		Task:      &tidev1alpha3.LevelConfig{Model: "claude-haiku-4-5"},
	}

	if overrides.Milestone.Model != "claude-fable-5" {
		t.Errorf("Milestone.Model = %q, want %q", overrides.Milestone.Model, "claude-fable-5")
	}

	levelOverridesType := reflect.TypeFor[tidev1alpha3.LevelOverrides]()

	// Assert json tags are unchanged from the prior schema revision (lowercase, singular).
	wantTags := map[string]string{
		"Milestone": "milestone,omitempty",
		"Phase":     "phase,omitempty",
		"Plan":      "plan,omitempty",
		"Task":      "task,omitempty",
	}
	for field, wantTag := range wantTags {
		f, ok := levelOverridesType.FieldByName(field)
		if !ok {
			t.Errorf("LevelOverrides missing field %s — D-02 is a semantic rename, not a struct rename", field)
			continue
		}
		if got := f.Tag.Get("json"); got != wantTag {
			t.Errorf("LevelOverrides.%s json tag = %q, want %q", field, got, wantTag)
		}
	}
}

// TestSchemaRevisionField asserts D-09: ProjectSpec.SchemaRevision exists
// with json tag "schemaRevision" and round-trips the v1alpha3 discriminator
// value. This is the fail-closed guard's discriminator field.
func TestSchemaRevisionField(t *testing.T) {
	project := tidev1alpha3.Project{
		Spec: tidev1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://github.com/owner/repo.git",
		},
	}

	if project.Spec.SchemaRevision != "v1alpha3" {
		t.Errorf("Spec.SchemaRevision = %q, want %q", project.Spec.SchemaRevision, "v1alpha3")
	}

	projectSpecType := reflect.TypeFor[tidev1alpha3.ProjectSpec]()
	f, ok := projectSpecType.FieldByName("SchemaRevision")
	if !ok {
		t.Fatalf("ProjectSpec missing field SchemaRevision — D-09 requires the discriminator field")
	}
	if got := f.Tag.Get("json"); got != "schemaRevision" {
		t.Errorf("SchemaRevision json tag = %q, want %q", got, "schemaRevision")
	}
}

// TestSystemCandidateExperimentSchemeRegistration asserts Phase 55's two new
// kinds (SystemCandidate, SystemExperiment) are resolvable through the
// scheme after AddToScheme — the SchemeBuilder.Register call in each type
// file's init() actually registered them, not just compiled.
func TestSystemCandidateExperimentSchemeRegistration(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := tidev1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}

	for _, obj := range []runtime.Object{
		&tidev1alpha3.SystemCandidate{},
		&tidev1alpha3.SystemExperiment{},
	} {
		kinds, _, err := scheme.ObjectKinds(obj)
		if err != nil {
			t.Errorf("scheme.ObjectKinds(%T): %v", obj, err)
			continue
		}
		if len(kinds) == 0 {
			t.Errorf("scheme.ObjectKinds(%T) returned no kinds", obj)
		}
	}
}

// TestSystemExperimentStatus_ZeroValueNoAggregateFields asserts the zero
// value of SystemExperimentStatus marshals without any accumulating-history/
// aggregate field (PERSIST-02 / verify-no-aggregates) — every field is
// optional/omitempty, so the zero value must serialize to the empty object.
func TestSystemExperimentStatus_ZeroValueNoAggregateFields(t *testing.T) {
	data, err := json.Marshal(tidev1alpha3.SystemExperimentStatus{})
	if err != nil {
		t.Fatalf("json.Marshal(SystemExperimentStatus{}): %v", err)
	}
	if got := string(data); got != "{}" {
		t.Errorf("SystemExperimentStatus{} marshaled = %s, want {} (every field must be omitempty — an aggregate/history field would leak a key here)", got)
	}
}

// TestCandidateIdentityJSONTags asserts CandidateIdentity mirrors
// pkg/dispatch.RunEvidence's Model/PromptVersion/RuntimeVersion field names
// and json tags exactly — the identity substrate this type persists, not
// reinvents.
func TestCandidateIdentityJSONTags(t *testing.T) {
	candidateIdentityType := reflect.TypeFor[tidev1alpha3.CandidateIdentity]()

	wantTags := map[string]string{
		"Model":          "model,omitempty",
		"PromptVersion":  "promptVersion,omitempty",
		"RuntimeVersion": "runtimeVersion,omitempty",
	}
	for field, wantTag := range wantTags {
		f, ok := candidateIdentityType.FieldByName(field)
		if !ok {
			t.Errorf("CandidateIdentity missing field %s", field)
			continue
		}
		if got := f.Tag.Get("json"); got != wantTag {
			t.Errorf("CandidateIdentity.%s json tag = %q, want %q", field, got, wantTag)
		}
	}
}
