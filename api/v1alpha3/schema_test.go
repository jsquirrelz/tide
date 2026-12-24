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
//   - TestTidepoolSpecRoundTrip — Phase 56 FAN-01: TaskSpec.Tidepool
//     marshal/unmarshal round-trips byte-for-byte
//   - TestTaskSpecTidepoolOmitted — Phase 56 FAN-01: an absent Tidepool
//     elides the "tidepool" key entirely (omitempty, no regression for
//     existing Tasks)
//   - TestFanoutConfigAllNilValid — Phase 56 FAN-02: FanoutConfig with every
//     pointer nil marshals to {} — chain falls through to chart defaults
//   - TestFanoutConfigJSONTags — Phase 56 FAN-02: FanoutConfig/
//     FanoutLevelOverrides/FanoutLevelConfig field/json-tag shape
//   - TestGeneratedCRDValidationRulesUnique — every generated CRD keeps each
//     CEL rule once per x-kubernetes-validations list (server-side apply)
//
// CEL XValidation (minSuccess<=n, tidepool immutability) and OpenAPI-schema
// Minimum/Enum admission rejection do NOT run under this package's plain Go
// struct marshal/unmarshal — those require the real apiserver envtest spins
// up, and per the house split (mirroring verification_immutability_test.go /
// project_vendor_cel_test.go) live in
// internal/controller/tidepool_schema_test.go. This file carries ONLY the
// struct-shape/round-trip cases.
package v1alpha3_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/yaml"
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

// TestLevelOverridesShape pins LevelOverrides to the Stage and Task slots
// with their JSON tags; no slot for a removed hierarchy level survives.
func TestLevelOverridesShape(t *testing.T) {
	overrides := tidev1alpha3.LevelOverrides{
		Stage: &tidev1alpha3.LevelConfig{Model: "claude-opus-4-8"},
		Task:  &tidev1alpha3.LevelConfig{Model: "claude-haiku-4-5"},
	}

	if overrides.Stage.Model != "claude-opus-4-8" {
		t.Errorf("Stage.Model = %q, want %q", overrides.Stage.Model, "claude-opus-4-8")
	}

	levelOverridesType := reflect.TypeFor[tidev1alpha3.LevelOverrides]()
	if got := levelOverridesType.NumField(); got != 2 {
		t.Errorf("LevelOverrides has %d fields, want 2 (Stage, Task)", got)
	}

	wantTags := map[string]string{
		"Stage": "stage,omitempty",
		"Task":  "task,omitempty",
	}
	for field, wantTag := range wantTags {
		f, ok := levelOverridesType.FieldByName(field)
		if !ok {
			t.Errorf("LevelOverrides missing field %s", field)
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

// TestTidepoolSpecRoundTrip asserts a TaskSpec.Tidepool{N:3, Reduce:{quorum,
// 2}} shape marshals to JSON and unmarshals back to an identical struct
// (Phase 56 FAN-01). CEL admission for the same shape is covered at the
// envtest layer (internal/controller/tidepool_schema_test.go); this test
// proves only the Go struct/JSON shape survives a round trip.
func TestTidepoolSpecRoundTrip(t *testing.T) {
	want := tidev1alpha3.TaskSpec{
		PlanRef:             "plan-a",
		FilesTouched:        []string{"src/main.go"},
		DeclaredOutputPaths: []string{"artifacts/out.txt"},
		PromptPath:          "envelopes/test/children/task-01.json",
		Tidepool: &tidev1alpha3.TidepoolSpec{
			N: 3,
			Reduce: &tidev1alpha3.ReduceSpec{
				Strategy:   "quorum",
				MinSuccess: 2,
			},
		},
	}

	data, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("json.Marshal(TaskSpec with Tidepool): %v", err)
	}

	var got tidev1alpha3.TaskSpec
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}

	if got.Tidepool == nil {
		t.Fatalf("round-tripped TaskSpec.Tidepool is nil, want non-nil")
	}
	if got.Tidepool.N != want.Tidepool.N {
		t.Errorf("Tidepool.N = %d, want %d", got.Tidepool.N, want.Tidepool.N)
	}
	if got.Tidepool.Reduce == nil {
		t.Fatalf("round-tripped TaskSpec.Tidepool.Reduce is nil, want non-nil")
	}
	if got.Tidepool.Reduce.Strategy != want.Tidepool.Reduce.Strategy {
		t.Errorf("Tidepool.Reduce.Strategy = %q, want %q", got.Tidepool.Reduce.Strategy, want.Tidepool.Reduce.Strategy)
	}
	if got.Tidepool.Reduce.MinSuccess != want.Tidepool.Reduce.MinSuccess {
		t.Errorf("Tidepool.Reduce.MinSuccess = %d, want %d", got.Tidepool.Reduce.MinSuccess, want.Tidepool.Reduce.MinSuccess)
	}
}

// TestTaskSpecTidepoolOmitted asserts a TaskSpec with no Tidepool block
// elides the "tidepool" JSON key entirely (Phase 56 FAN-01 — omitempty, no
// regression for the vast majority of ordinary Tasks that never fan out).
func TestTaskSpecTidepoolOmitted(t *testing.T) {
	spec := tidev1alpha3.TaskSpec{
		PlanRef:             "plan-a",
		FilesTouched:        []string{"src/main.go"},
		DeclaredOutputPaths: []string{"artifacts/out.txt"},
		PromptPath:          "envelopes/test/children/task-01.json",
	}

	data, err := json.Marshal(spec)
	if err != nil {
		t.Fatalf("json.Marshal(TaskSpec without Tidepool): %v", err)
	}

	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("json.Unmarshal into map: %v", err)
	}
	if _, ok := raw["tidepool"]; ok {
		t.Errorf("marshaled TaskSpec carries a %q key with Tidepool unset — omitempty regression", "tidepool")
	}
}

// TestFanoutConfigAllNilValid asserts a FanoutConfig with every pointer nil
// marshals to the empty object (Phase 56 FAN-02) — nil means unset, falling
// through the precedence chain to chart/compiled defaults, never a zero
// value that would clamp anything.
func TestFanoutConfigAllNilValid(t *testing.T) {
	data, err := json.Marshal(tidev1alpha3.FanoutConfig{})
	if err != nil {
		t.Fatalf("json.Marshal(FanoutConfig{}): %v", err)
	}
	if got := string(data); got != "{}" {
		t.Errorf("FanoutConfig{} marshaled = %s, want {} (every field must be an omitempty pointer)", got)
	}
}

// TestFanoutConfigJSONTags asserts FanoutConfig/FanoutLevelOverrides/
// FanoutLevelConfig carry the D-15-locked field names and json tags
// (Phase 56 FAN-02).
func TestFanoutConfigJSONTags(t *testing.T) {
	fanoutType := reflect.TypeFor[tidev1alpha3.FanoutConfig]()
	wantFanoutTags := map[string]string{
		"MaxShape":     "maxShape,omitempty",
		"AggregateCap": "aggregateCap,omitempty",
		"Levels":       "levels,omitempty",
	}
	for field, wantTag := range wantFanoutTags {
		f, ok := fanoutType.FieldByName(field)
		if !ok {
			t.Errorf("FanoutConfig missing field %s", field)
			continue
		}
		if got := f.Tag.Get("json"); got != wantTag {
			t.Errorf("FanoutConfig.%s json tag = %q, want %q", field, got, wantTag)
		}
	}

	levelOverridesType := reflect.TypeFor[tidev1alpha3.FanoutLevelOverrides]()
	f, ok := levelOverridesType.FieldByName("Task")
	if !ok {
		t.Fatalf("FanoutLevelOverrides missing field Task")
	}
	if got := f.Tag.Get("json"); got != "task,omitempty" {
		t.Errorf("FanoutLevelOverrides.Task json tag = %q, want %q", got, "task,omitempty")
	}

	levelConfigType := reflect.TypeFor[tidev1alpha3.FanoutLevelConfig]()
	f, ok = levelConfigType.FieldByName("MaxShape")
	if !ok {
		t.Fatalf("FanoutLevelConfig missing field MaxShape")
	}
	if got := f.Tag.Get("json"); got != "maxShape,omitempty" {
		t.Errorf("FanoutLevelConfig.MaxShape json tag = %q, want %q", got, "maxShape,omitempty")
	}
}

// TestGeneratedCRDValidationRulesUnique asserts every generated CRD keeps each
// CEL rule once per x-kubernetes-validations list. The apiserver treats the list
// as a map keyed by rule, so server-side apply rejects a CRD that repeats one;
// an inline embed that inherits a rule its parent type also declares does that.
func TestGeneratedCRDValidationRulesUnique(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "config", "crd", "bases", "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no generated CRDs found under config/crd/bases")
	}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var crd map[string]any
		if err := yaml.Unmarshal(raw, &crd); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		walkValidationLists(crd, "", func(at string, rules []any) {
			seen := map[string]bool{}
			for _, entry := range rules {
				rule, _ := entry.(map[string]any)["rule"].(string)
				if seen[rule] {
					t.Errorf("%s: %s repeats rule %q", filepath.Base(path), at, rule)
				}
				seen[rule] = true
			}
		})
	}
}

func walkValidationLists(node any, at string, visit func(string, []any)) {
	switch n := node.(type) {
	case map[string]any:
		for key, child := range n {
			if rules, ok := child.([]any); ok && key == "x-kubernetes-validations" {
				visit(at+"."+key, rules)
				continue
			}
			walkValidationLists(child, at+"."+key, visit)
		}
	case []any:
		for i, child := range n {
			walkValidationLists(child, fmt.Sprintf("%s[%d]", at, i), visit)
		}
	}
}
