/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

package controller

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// ---------- ResolveProvider tests (pure function — no envtest) ----------

// Test 1: per-level model override wins over Project default + Helm default.
// D-02: dispatch level "milestone" (authors phase briefs) maps via
// levelOverrideKey to the Levels.Phase override slot — NOT Levels.Milestone
// (that slot now belongs to dispatch level "project", which authors
// MILESTONE.md). See levelOverrideKey's doc comment for the full table.
func TestResolveProviderPerLevelWins(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Model: "claude-sonnet-4-6",
				Levels: tideprojectv1alpha3.LevelOverrides{
					Phase: &tideprojectv1alpha3.LevelConfig{
						Model: "claude-opus-4-7",
					},
				},
			},
		},
	}
	defaults := ProviderDefaults{Models: map[string]string{"phase": "claude-haiku-4-5"}}
	spec := ResolveProvider(project, "milestone", defaults)
	if spec.Vendor != "anthropic" {
		t.Errorf("Vendor = %q, want %q (v1.0 always anthropic)", spec.Vendor, "anthropic")
	}
	if spec.Model != "claude-opus-4-7" {
		t.Errorf("Model = %q, want %q (per-level override wins)", spec.Model, "claude-opus-4-7")
	}
}

// Test 2: Project default wins over Helm default when no per-level override.
func TestResolveProviderProjectDefaultWinsOverHelm(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Model: "claude-sonnet-4-6",
			},
		},
	}
	defaults := ProviderDefaults{Models: map[string]string{"task": "claude-haiku-4-5"}}
	spec := ResolveProvider(project, "task", defaults)
	if spec.Model != "claude-sonnet-4-6" {
		t.Errorf("Model = %q, want %q (Project default wins over Helm)", spec.Model, "claude-sonnet-4-6")
	}
}

// Test 3: Helm default applies when Project has nothing set.
// D-02: dispatch level "milestone" maps to the Levels.Phase / helm "phase" slot.
func TestResolveProviderHelmDefaultFallback(t *testing.T) {
	project := &tideprojectv1alpha3.Project{}
	defaults := ProviderDefaults{Models: map[string]string{"phase": "claude-opus-4-7"}}
	spec := ResolveProvider(project, "milestone", defaults)
	if spec.Model != "claude-opus-4-7" {
		t.Errorf("Model = %q, want %q (Helm default fallback)", spec.Model, "claude-opus-4-7")
	}
}

// Test 3.1: dispatch level "system" (Phase 55 System-loop evaluator) maps to
// the Levels.Task / helm "task" slot — the other verifier tier. A
// per-level-model install (no project-wide Subagent.Model) must still
// resolve a real model for the system evaluator.
func TestResolveProviderSystemMapsToTaskTier(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Levels: tideprojectv1alpha3.LevelOverrides{
					Task: &tideprojectv1alpha3.LevelConfig{Model: "claude-sonnet-4-6"},
				},
			},
		},
	}
	spec := ResolveProvider(project, "system", ProviderDefaults{})
	if spec.Model != "claude-sonnet-4-6" {
		t.Errorf("Model = %q, want %q (system maps to the task tier)", spec.Model, "claude-sonnet-4-6")
	}

	// Helm task-tier default fallback with an empty Project.
	spec = ResolveProvider(&tideprojectv1alpha3.Project{}, "system",
		ProviderDefaults{Models: map[string]string{"task": "claude-haiku-4-5"}})
	if spec.Model != "claude-haiku-4-5" {
		t.Errorf("Model = %q, want %q (system falls back to the helm task default)", spec.Model, "claude-haiku-4-5")
	}
}

// Test 3b: Params merge — level Params override Project-level Params on key conflict.
// D-02: dispatch level "phase" (authors PLAN.md) maps to the Levels.Plan
// override slot (D-11 collapse — shared with dispatch level "plan").
func TestResolveProviderParamsMerge(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Levels: tideprojectv1alpha3.LevelOverrides{
					Plan: &tideprojectv1alpha3.LevelConfig{
						Params: map[string]string{"thinking-budget": "high", "level-only": "yes"},
					},
				},
			},
		},
	}
	defaults := ProviderDefaults{Models: map[string]string{"plan": "claude-sonnet-4-6"}}
	spec := ResolveProvider(project, "phase", defaults)
	if got := spec.Params["thinking-budget"]; got != "high" {
		t.Errorf("Params[thinking-budget] = %q, want %q (level Params)", got, "high")
	}
	if got := spec.Params["level-only"]; got != "yes" {
		t.Errorf("Params[level-only] = %q, want %q (level Params)", got, "yes")
	}
}

// ---------- BuildPlannerEnvelope tests ----------

// Test 4: BuildPlannerEnvelope structure for a Milestone parent + Project.
func TestBuildPlannerEnvelopeStructure(t *testing.T) {
	milestone := &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{
			UID:       types.UID("milestone-uid-001"),
			Name:      "test-milestone",
			Namespace: "default",
		},
	}
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-project",
			Namespace: "default",
		},
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Model: "claude-opus-4-7",
			},
		},
	}
	caps := pkgdispatch.Caps{WallClockSeconds: 600, Iterations: 10}
	defaults := ProviderDefaults{Models: map[string]string{"milestone": "claude-opus-4-7"}}

	envIn, envBytes, err := BuildPlannerEnvelope("milestone", milestone, project, 1, "signed-token-abc", "author the first milestone", caps, "https://127.0.0.1:8443", defaults, "")
	if err != nil {
		t.Fatalf("BuildPlannerEnvelope: %v", err)
	}
	if envIn.APIVersion != pkgdispatch.APIVersionV1Alpha1 {
		t.Errorf("APIVersion = %q, want %q", envIn.APIVersion, pkgdispatch.APIVersionV1Alpha1)
	}
	if envIn.Kind != pkgdispatch.KindTaskEnvelopeIn {
		t.Errorf("Kind = %q, want %q", envIn.Kind, pkgdispatch.KindTaskEnvelopeIn)
	}
	if envIn.Role != "planner" {
		t.Errorf("Role = %q, want %q", envIn.Role, "planner")
	}
	if envIn.Level != "milestone" {
		t.Errorf("Level = %q, want %q", envIn.Level, "milestone")
	}
	if envIn.TaskUID != "milestone-uid-001" {
		t.Errorf("TaskUID = %q, want %q", envIn.TaskUID, "milestone-uid-001")
	}
	if envIn.SignedToken != "signed-token-abc" {
		t.Errorf("SignedToken = %q, want %q", envIn.SignedToken, "signed-token-abc")
	}
	if envIn.ProxyEndpoint != "https://127.0.0.1:8443" {
		t.Errorf("ProxyEndpoint = %q, want %q", envIn.ProxyEndpoint, "https://127.0.0.1:8443")
	}
	if envIn.Provider.Vendor != "anthropic" {
		t.Errorf("Provider.Vendor = %q, want %q", envIn.Provider.Vendor, "anthropic")
	}
	if envIn.Provider.Model != "claude-opus-4-7" {
		t.Errorf("Provider.Model = %q, want %q", envIn.Provider.Model, "claude-opus-4-7")
	}

	if envIn.Prompt != "author the first milestone" {
		t.Errorf("Prompt = %q, want %q", envIn.Prompt, "author the first milestone")
	}

	// JSON round-trip.
	var roundTrip pkgdispatch.EnvelopeIn
	if err := json.Unmarshal(envBytes, &roundTrip); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if roundTrip.TaskUID != envIn.TaskUID || roundTrip.Role != envIn.Role || roundTrip.Level != envIn.Level {
		t.Errorf("round-trip mismatch: got %+v, want %+v", roundTrip, envIn)
	}
}

// TestBuildPlannerEnvelope_NeverEmitsRung is the D-A4 non-regression on the
// wire (Phase 57 gap-closure plan 57-16, D-G1): an ordinary hierarchy
// planner's envelope — built by BuildPlannerEnvelope, never by the
// Task-parented rung-sibling path in task_controller.go's buildEnvelopeIn —
// must never carry the "rung" key. BuildPlannerEnvelope does not set
// EnvelopeIn.Rung anywhere in its body; this test pins that absence on the
// actual marshalled wire output, not just by code inspection.
func TestBuildPlannerEnvelope_NeverEmitsRung(t *testing.T) {
	milestone := &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{
			UID:       types.UID("milestone-uid-rung-guard"),
			Name:      "test-milestone-rung-guard",
			Namespace: "default",
		},
	}
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "test-project-rung-guard", Namespace: "default"},
		Spec:       tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3"},
	}
	caps := pkgdispatch.Caps{WallClockSeconds: 600, Iterations: 10}

	_, envBytes, err := BuildPlannerEnvelope("milestone", milestone, project, 1, "signed-token-abc", "author the first milestone", caps, "https://127.0.0.1:8443", ProviderDefaults{}, "")
	if err != nil {
		t.Fatalf("BuildPlannerEnvelope: %v", err)
	}
	if strings.Contains(string(envBytes), `"rung"`) {
		t.Errorf(`ordinary hierarchy planner envelope JSON contains "rung" key; got: %s`, string(envBytes))
	}
}

// ---------- resolveImage tests (pure function — no envtest) ----------

// TestResolveImage_LevelWins: level Image override beats project default and Helm default.
func TestResolveImage_LevelWins(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Image: "ghcr.io/project-default",
				Levels: tideprojectv1alpha3.LevelOverrides{
					Plan: &tideprojectv1alpha3.LevelConfig{Image: "ghcr.io/level-override"},
				},
			},
		},
	}
	defaults := ProviderDefaults{Image: "ghcr.io/helm-default"}
	if got := resolveImage(project, "plan", defaults); got != "ghcr.io/level-override" {
		t.Errorf("resolveImage = %q, want %q (level override wins)", got, "ghcr.io/level-override")
	}
}

// TestResolveImage_ProjectDefaultWinsOverHelm: project Image wins when no level override.
func TestResolveImage_ProjectDefaultWinsOverHelm(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Image: "ghcr.io/project-image",
			},
		},
	}
	defaults := ProviderDefaults{Image: "ghcr.io/helm-default"}
	if got := resolveImage(project, "task", defaults); got != "ghcr.io/project-image" {
		t.Errorf("resolveImage = %q, want %q (project default wins over helm)", got, "ghcr.io/project-image")
	}
}

// TestResolveImage_HelmDefaultFallback: Helm default applies when project has no image set.
func TestResolveImage_HelmDefaultFallback(t *testing.T) {
	project := &tideprojectv1alpha3.Project{}
	defaults := ProviderDefaults{Image: "ghcr.io/helm-default"}
	if got := resolveImage(project, "milestone", defaults); got != "ghcr.io/helm-default" {
		t.Errorf("resolveImage = %q, want %q (helm default fallback)", got, "ghcr.io/helm-default")
	}
}

// TestResolveImage_NilProject_ReturnsHelmDefault: nil project returns helm default, no panic.
func TestResolveImage_NilProject_ReturnsHelmDefault(t *testing.T) {
	defaults := ProviderDefaults{Image: "ghcr.io/helm-default"}
	if got := resolveImage(nil, "plan", defaults); got != "ghcr.io/helm-default" {
		t.Errorf("resolveImage(nil) = %q, want %q", got, "ghcr.io/helm-default")
	}
}

// TestResolveImage_LevelConfigPresentImageEmpty_FallsThrough: level config set with Model only
// (Image "") falls through to project Spec.Subagent.Image.
func TestResolveImage_LevelConfigPresentImageEmpty_FallsThrough(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Image: "ghcr.io/project-image",
				Levels: tideprojectv1alpha3.LevelOverrides{
					Plan: &tideprojectv1alpha3.LevelConfig{Model: "claude-sonnet-4-6"}, // Image is ""
				},
			},
		},
	}
	defaults := ProviderDefaults{Image: "ghcr.io/helm-default"}
	if got := resolveImage(project, "plan", defaults); got != "ghcr.io/project-image" {
		t.Errorf("resolveImage = %q, want %q (empty level Image falls through)", got, "ghcr.io/project-image")
	}
}

// TestResolveImage_ProjectLevel_NoLevelTier: dispatch level "project" maps
// (D-02) to the Levels.Milestone override slot; with that slot unset here,
// resolution falls through to Spec.Subagent.Image directly.
func TestResolveImage_ProjectLevel_NoLevelTier(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Image: "ghcr.io/project-image",
			},
		},
	}
	defaults := ProviderDefaults{Image: "ghcr.io/helm-default"}
	if got := resolveImage(project, "project", defaults); got != "ghcr.io/project-image" {
		t.Errorf("resolveImage(project level) = %q, want %q", got, "ghcr.io/project-image")
	}
}

// ---------- resolveVendor tests (pure function — no envtest; Phase 54 MIG-03 Task 2) ----------

// TestResolveVendor_LevelWins: level Vendor override beats project default and Helm default.
func TestResolveVendor_LevelWins(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Vendor: "anthropic",
				Levels: tideprojectv1alpha3.LevelOverrides{
					Plan: &tideprojectv1alpha3.LevelConfig{Vendor: "openai"},
				},
			},
		},
	}
	defaults := ProviderDefaults{PerLevelVendors: map[string]string{"plan": "anthropic"}}
	if got := resolveVendor(project, "plan", defaults); got != "openai" {
		t.Errorf("resolveVendor = %q, want %q (level override wins)", got, "openai")
	}
}

// TestResolveVendor_ProjectDefaultWinsOverHelm: project Vendor wins when no level override.
func TestResolveVendor_ProjectDefaultWinsOverHelm(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Vendor: "openai",
			},
		},
	}
	defaults := ProviderDefaults{PerLevelVendors: map[string]string{"task": "anthropic"}}
	if got := resolveVendor(project, "task", defaults); got != "openai" {
		t.Errorf("resolveVendor = %q, want %q (project default wins over helm)", got, "openai")
	}
}

// TestResolveVendor_HelmPerLevelFallback: Helm per-level default applies when project has nothing set.
func TestResolveVendor_HelmPerLevelFallback(t *testing.T) {
	project := &tideprojectv1alpha3.Project{}
	defaults := ProviderDefaults{PerLevelVendors: map[string]string{"phase": "openai"}}
	if got := resolveVendor(project, "milestone", defaults); got != "openai" {
		t.Errorf("resolveVendor = %q, want %q (helm per-level fallback)", got, "openai")
	}
}

// TestResolveVendor_NilProject_ReturnsHelmDefault: nil project returns helm default, no panic.
func TestResolveVendor_NilProject_ReturnsHelmDefault(t *testing.T) {
	defaults := ProviderDefaults{PerLevelVendors: map[string]string{"plan": "openai"}}
	if got := resolveVendor(nil, "plan", defaults); got != "openai" {
		t.Errorf("resolveVendor(nil) = %q, want %q", got, "openai")
	}
}

// TestResolveVendor_EmptyEverywhere_ReturnsCompiledAnthropicFallback: nil map + no
// CRD values → the compiled "anthropic" fallback (D-02) — the one shape with no
// resolveImage analog: Vendor has a compiled fallback, Image does not.
func TestResolveVendor_EmptyEverywhere_ReturnsCompiledAnthropicFallback(t *testing.T) {
	project := &tideprojectv1alpha3.Project{}
	defaults := ProviderDefaults{}
	if got := resolveVendor(project, "task", defaults); got != "anthropic" {
		t.Errorf("resolveVendor = %q, want %q (compiled fallback, nil PerLevelVendors map)", got, "anthropic")
	}
	if got := resolveVendor(nil, "task", defaults); got != "anthropic" {
		t.Errorf("resolveVendor(nil, empty defaults) = %q, want %q", got, "anthropic")
	}
}

// TestResolveVendor_LevelConfigPresentVendorEmpty_FallsThrough: level config set
// with Model only (Vendor "") falls through to project Spec.Subagent.Vendor.
func TestResolveVendor_LevelConfigPresentVendorEmpty_FallsThrough(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Vendor: "openai",
				Levels: tideprojectv1alpha3.LevelOverrides{
					Plan: &tideprojectv1alpha3.LevelConfig{Model: "claude-sonnet-4-6"}, // Vendor is ""
				},
			},
		},
	}
	defaults := ProviderDefaults{PerLevelVendors: map[string]string{"plan": "anthropic"}}
	if got := resolveVendor(project, "plan", defaults); got != "openai" {
		t.Errorf("resolveVendor = %q, want %q (empty level Vendor falls through)", got, "openai")
	}
}

// TestResolveProvider_VendorResolvesThroughChain: ResolveProvider's Vendor field
// resolves through the full chain, not the old hardcoded "anthropic" literal.
func TestResolveProvider_VendorResolvesThroughChain(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Levels: tideprojectv1alpha3.LevelOverrides{
					Plan: &tideprojectv1alpha3.LevelConfig{Vendor: "openai", Model: "o1-mini"},
				},
			},
		},
	}
	defaults := ProviderDefaults{}
	spec := ResolveProvider(project, "plan", defaults)
	if spec.Vendor != "openai" {
		t.Errorf("ResolveProvider(...).Vendor = %q, want %q (level Vendor resolves through chain)", spec.Vendor, "openai")
	}
}

// ---------- checkVendorOverrideRequiresModel tests (Phase 63 D-06) ----------

// TestCheckVendorOverrideRequiresModel_DefaultVendor_NoViolation: the
// compiled default vendor ("anthropic") never violates D-06, regardless of
// whether a model is set anywhere — the chart's own per-level model
// defaults cover it.
func TestCheckVendorOverrideRequiresModel_DefaultVendor_NoViolation(t *testing.T) {
	project := &tideprojectv1alpha3.Project{}
	ok, msg := checkVendorOverrideRequiresModel(project, "task", ProviderDefaults{})
	if !ok {
		t.Errorf("expected ok=true for the compiled default vendor with no model set anywhere; got ok=false, msg=%q", msg)
	}
}

// TestCheckVendorOverrideRequiresModel_NonDefaultVendor_ExplicitLevelModel_NoViolation:
// a non-default vendor with an explicit LEVEL model reports no violation.
// Exercised at level "plan" (rather than "task", varied deliberately across
// this table so the level parameter is not a golangci-lint unparam
// always-same-value false positive — this checker is a genuinely
// level-generic resolution-time gate).
func TestCheckVendorOverrideRequiresModel_NonDefaultVendor_ExplicitLevelModel_NoViolation(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Levels: tideprojectv1alpha3.LevelOverrides{
					Plan: &tideprojectv1alpha3.LevelConfig{Vendor: "openai", Model: "o1-mini"},
				},
			},
		},
	}
	ok, msg := checkVendorOverrideRequiresModel(project, "plan", ProviderDefaults{})
	if !ok {
		t.Errorf("expected ok=true when the level carries both a non-default vendor and an explicit model; got ok=false, msg=%q", msg)
	}
}

// TestCheckVendorOverrideRequiresModel_NonDefaultVendor_ExplicitProjectModel_NoViolation:
// a non-default vendor with an explicit PROJECT-tier model (no level
// override) reports no violation. Exercised at level "milestone".
func TestCheckVendorOverrideRequiresModel_NonDefaultVendor_ExplicitProjectModel_NoViolation(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Vendor: "openai",
				Model:  "o1-mini",
			},
		},
	}
	ok, msg := checkVendorOverrideRequiresModel(project, "milestone", ProviderDefaults{})
	if !ok {
		t.Errorf("expected ok=true when the project-tier model is explicit; got ok=false, msg=%q", msg)
	}
}

// TestCheckVendorOverrideRequiresModel_NonDefaultVendor_NoModelAnywhere_Violates:
// a non-default vendor with an EMPTY resolved model reports a violation
// naming the level and vendor. Exercised at level "phase".
func TestCheckVendorOverrideRequiresModel_NonDefaultVendor_NoModelAnywhere_Violates(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Vendor: "openai",
			},
		},
	}
	ok, msg := checkVendorOverrideRequiresModel(project, "phase", ProviderDefaults{})
	if ok {
		t.Fatal("expected ok=false (violation) for a non-default vendor with no explicit model anywhere")
	}
	if !strings.Contains(msg, "phase") || !strings.Contains(msg, "openai") {
		t.Errorf("violation message %q must name the level and vendor", msg)
	}
}

// TestCheckVendorOverrideRequiresModel_NonDefaultVendor_OnlyChartDefaultModel_Violates
// is the subtle case: the vendor is non-default, and the ONLY model that
// would resolve for this level comes from the chart's baked Anthropic
// per-level default — an Anthropic model id silently reaching an OpenAI
// dispatch is exactly the misconfiguration D-06 exists to reject, even
// though ResolveProvider itself happily returns that chart model.
func TestCheckVendorOverrideRequiresModel_NonDefaultVendor_OnlyChartDefaultModel_Violates(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Vendor: "openai",
			},
		},
	}
	defaults := ProviderDefaults{Models: map[string]string{"task": "claude-haiku-4-5"}}
	// Sanity: ResolveProvider itself DOES resolve a (wrong-vendor) model from
	// the chart tier — proving the violation is about TIER, not emptiness.
	if spec := ResolveProvider(project, "task", defaults); spec.Model == "" {
		t.Fatal("test fixture invariant broken: expected ResolveProvider to resolve the chart-tier model")
	}
	ok, msg := checkVendorOverrideRequiresModel(project, "task", defaults)
	if ok {
		t.Fatal("expected ok=false (violation): the only model in the chain is the chart's Anthropic per-level default")
	}
	if !strings.Contains(msg, "task") || !strings.Contains(msg, "openai") {
		t.Errorf("violation message %q must name the level and vendor", msg)
	}
}

// TestCheckVendorOverrideRequiresModel_ChartCoherentVendorModelPair_NoViolation
// is the WR-03 (Phase 63 code review) RED-first regression: an operator who
// configures a non-default vendor ENTIRELY at the chart tier, with a chart
// model that genuinely belongs to that vendor (subagent.levels.task:
// {vendor: openai, model: gpt-5.4-mini} → TIDE_DEFAULT_VENDOR_TASK +
// TIDE_DEFAULT_MODEL_TASK), has a self-consistent configuration that must
// dispatch — it used to park EVERY dispatch permanently because the chart
// model tier never counted, making OpenAI unusable as a pure chart default.
func TestCheckVendorOverrideRequiresModel_ChartCoherentVendorModelPair_NoViolation(t *testing.T) {
	defaults := ProviderDefaults{
		PerLevelVendors: map[string]string{"task": "openai"},
		Models:          map[string]string{"task": "gpt-5.4-mini"},
	}
	ok, msg := checkVendorOverrideRequiresModel(nil, "task", defaults)
	if !ok {
		t.Errorf("expected ok=true for a coherent chart-tier vendor+model pair (the model is a known openai model); got ok=false, msg=%q", msg)
	}
}

// TestCheckVendorOverrideRequiresModel_ChartCoherentPair_DatedAlias_NoViolation
// proves the coherence check resolves dated model aliases the same way the
// pricing table does (exact hit, then one -YYYYMMDD strip) — never prefix or
// family guessing.
func TestCheckVendorOverrideRequiresModel_ChartCoherentPair_DatedAlias_NoViolation(t *testing.T) {
	defaults := ProviderDefaults{
		PerLevelVendors: map[string]string{"task": "openai"},
		Models:          map[string]string{"task": "gpt-5.4-mini-20260801"},
	}
	ok, msg := checkVendorOverrideRequiresModel(nil, "task", defaults)
	if !ok {
		t.Errorf("expected ok=true for a dated alias of a known openai model; got ok=false, msg=%q", msg)
	}
}

// TestCheckVendorOverrideRequiresModel_ChartVendorUnknownChartModel_Violates
// pins WR-03's fail-closed edge: a chart model the resolved vendor's
// compiled price table does not know is NOT a provable pair — it still
// parks, and the operator's remediation is an explicit CR-tier model (which
// always satisfies D-06 regardless of table membership).
func TestCheckVendorOverrideRequiresModel_ChartVendorUnknownChartModel_Violates(t *testing.T) {
	defaults := ProviderDefaults{
		PerLevelVendors: map[string]string{"task": "openai"},
		Models:          map[string]string{"task": "gpt-nonexistent-99"},
	}
	ok, msg := checkVendorOverrideRequiresModel(nil, "task", defaults)
	if ok {
		t.Fatal("expected ok=false (violation): an unknown chart model cannot prove a coherent vendor pair (fail-closed)")
	}
	if !strings.Contains(msg, "task") || !strings.Contains(msg, "openai") {
		t.Errorf("violation message %q must name the level and vendor", msg)
	}
}

// ---------- BuildPlannerEnvelope tests ----------

// Test 4b: BuildPlannerEnvelope threads the supplied prompt into
// EnvelopeIn.Prompt and keeps it distinct from the signed token (defect #4 —
// the field was previously never assigned and the real Claude planner saw an
// empty prompt). Covers JSON round-trip so the on-PVC envelope carries it.
func TestBuildPlannerEnvelopePromptThreading(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "p", Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			OutcomePrompt: "Add a /healthz endpoint returning 200 OK.",
		},
	}
	caps := pkgdispatch.Caps{WallClockSeconds: 600, Iterations: 10}

	envIn, envBytes, err := BuildPlannerEnvelope("project", project, project, 1, "tok-xyz", project.Spec.OutcomePrompt, caps, "https://127.0.0.1:8443", ProviderDefaults{}, "")
	if err != nil {
		t.Fatalf("BuildPlannerEnvelope: %v", err)
	}
	if envIn.Prompt != "Add a /healthz endpoint returning 200 OK." {
		t.Errorf("Prompt = %q, want outcome prompt", envIn.Prompt)
	}
	// token and prompt must not be conflated.
	if envIn.SignedToken != "tok-xyz" {
		t.Errorf("SignedToken = %q, want %q", envIn.SignedToken, "tok-xyz")
	}
	if envIn.Prompt == envIn.SignedToken {
		t.Error("Prompt and SignedToken must be distinct fields")
	}

	var rt pkgdispatch.EnvelopeIn
	if err := json.Unmarshal(envBytes, &rt); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if rt.Prompt != envIn.Prompt {
		t.Errorf("round-trip Prompt = %q, want %q", rt.Prompt, envIn.Prompt)
	}

	// outcomePromptOf is nil-safe — a not-yet-resolved Project yields "".
	if got := outcomePromptOf(nil); got != "" {
		t.Errorf("outcomePromptOf(nil) = %q, want empty", got)
	}
	if got := outcomePromptOf(project); got != project.Spec.OutcomePrompt {
		t.Errorf("outcomePromptOf(project) = %q, want %q", got, project.Spec.OutcomePrompt)
	}
}

// ---------- SharedContext param tests (Phase 20 CACHE-02/D-07) ----------

// TestBuildPlannerEnvelopeSharedContext: BuildPlannerEnvelope stamps the
// supplied sharedContext into EnvelopeIn.SharedContext; two calls with the
// same blob produce byte-identical SharedContext (sibling identity — D-03/D-04).
func TestBuildPlannerEnvelopeSharedContext(t *testing.T) {
	proj := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "p", Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			OutcomePrompt: "Build the auth service.",
		},
	}
	milestone := &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{
			UID:  types.UID("ms-uid-sc-001"),
			Name: "ms-sc-test",
		},
	}
	caps := pkgdispatch.Caps{WallClockSeconds: 600, Iterations: 10}
	blob := "Parent goal: build auth service.\nLoad-bearing constraints: use JWT.\nSiblings: [01 api, 02 db, 03 auth]"

	// Call #1 — sibling A.
	envA, bytesA, err := BuildPlannerEnvelope("milestone", milestone, proj, 1, "tok-a", "prompt", caps, "https://127.0.0.1:8443", ProviderDefaults{}, blob)
	if err != nil {
		t.Fatalf("BuildPlannerEnvelope (A): %v", err)
	}
	if envA.SharedContext != blob {
		t.Errorf("sibling A SharedContext = %q, want %q", envA.SharedContext, blob)
	}

	// Call #2 with same blob — sibling B. SharedContext must be byte-identical (D-03).
	envB, bytesB, err := BuildPlannerEnvelope("milestone", milestone, proj, 1, "tok-b", "prompt", caps, "https://127.0.0.1:8443", ProviderDefaults{}, blob)
	if err != nil {
		t.Fatalf("BuildPlannerEnvelope (B): %v", err)
	}
	if envB.SharedContext != envA.SharedContext {
		t.Errorf("sibling B SharedContext = %q, want byte-identical to A %q", envB.SharedContext, envA.SharedContext)
	}

	// Both blobs in the serialized bytes must be byte-identical.
	var rtA, rtB pkgdispatch.EnvelopeIn
	if err := json.Unmarshal(bytesA, &rtA); err != nil {
		t.Fatalf("unmarshal A: %v", err)
	}
	if err := json.Unmarshal(bytesB, &rtB); err != nil {
		t.Fatalf("unmarshal B: %v", err)
	}
	if rtA.SharedContext != rtB.SharedContext {
		t.Errorf("round-trip SharedContext mismatch: A=%q B=%q", rtA.SharedContext, rtB.SharedContext)
	}
}

// TestBuildPlannerEnvelopeSharedContextEmpty: sharedContext="" yields
// EnvelopeIn.SharedContext=="" and the marshaled bytes contain no
// "sharedContext" key (omitempty).
func TestBuildPlannerEnvelopeSharedContextEmpty(t *testing.T) {
	proj := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "p", Namespace: "default"},
	}
	ms := &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{UID: types.UID("ms-uid-sc-empty"), Name: "ms-sc-empty"},
	}
	caps := pkgdispatch.Caps{WallClockSeconds: 300, Iterations: 5}

	envIn, envBytes, err := BuildPlannerEnvelope("milestone", ms, proj, 1, "tok", "prompt", caps, "https://127.0.0.1:8443", ProviderDefaults{}, "")
	if err != nil {
		t.Fatalf("BuildPlannerEnvelope: %v", err)
	}
	if envIn.SharedContext != "" {
		t.Errorf("SharedContext = %q, want empty string", envIn.SharedContext)
	}
	// omitempty: the key must be absent from the serialized JSON.
	if json.Valid(envBytes) && contains(string(envBytes), `"sharedContext"`) {
		t.Errorf("marshaled JSON contains \"sharedContext\" key when value is empty (omitempty expected to suppress it): %s", envBytes)
	}
}

// contains is a small helper used in SharedContext tests to avoid importing strings.
func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(s) > 0 && containsHelper(s, sub))
}

func containsHelper(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// ---------- plannerInFlightCount tests (D3 concurrency cap — CONCUR-01) ----------

// newFakeClientForController builds a fake client with batchv1 + TIDE types registered.
func newFakeClientForController(t *testing.T, objs ...client.Object) client.Client {
	t.Helper()
	s := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme tide: %v", err)
	}
	if err := batchv1.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme batchv1: %v", err)
	}
	if err := corev1.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme corev1: %v", err)
	}
	return fake.NewClientBuilder().WithScheme(s).WithObjects(objs...).Build()
}

// makePlannerJob creates a batchv1.Job with the tideproject.k8s/role=planner label.
// terminal=true sets a Complete condition so isJobTerminal returns true.
func makePlannerJob(name, ns string, terminal bool) *batchv1.Job {
	j := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: ns,
			Labels:    map[string]string{"tideproject.k8s/role": "planner"},
		},
	}
	if terminal {
		j.Status.Conditions = []batchv1.JobCondition{
			{Type: batchv1.JobComplete, Status: corev1.ConditionTrue},
		}
	}
	return j
}

// makeDeletingPlannerJob creates a non-terminal planner Job that is mid-deletion
// (DeletionTimestamp set). A finalizer is required so the fake client persists an
// object carrying a deletion timestamp. plannerInFlightCount must NOT count it.
func makeDeletingPlannerJob(name, ns string) *batchv1.Job {
	j := makePlannerJob(name, ns, false)
	ts := metav1.NewTime(time.Unix(1_700_000_000, 0))
	j.DeletionTimestamp = &ts
	j.Finalizers = []string{"tideproject.k8s/test-hold"}
	return j
}

// TestPlannerInFlightCount exercises the four key behaviors of plannerInFlightCount.
func TestPlannerInFlightCount(t *testing.T) {
	cases := []struct {
		name           string
		jobs           []*batchv1.Job
		watchNamespace string
		wantCount      int
	}{
		{
			name: "three non-terminal jobs returns 3",
			jobs: []*batchv1.Job{
				makePlannerJob("j1", "default", false),
				makePlannerJob("j2", "default", false),
				makePlannerJob("j3", "default", false),
			},
			watchNamespace: "",
			wantCount:      3,
		},
		{
			name: "two non-terminal and one terminal returns 2",
			jobs: []*batchv1.Job{
				makePlannerJob("j1", "default", false),
				makePlannerJob("j2", "default", false),
				makePlannerJob("j3", "default", true), // terminal
			},
			watchNamespace: "",
			wantCount:      2,
		},
		{
			name:           "zero jobs returns 0",
			jobs:           nil,
			watchNamespace: "",
			wantCount:      0,
		},
		{
			name: "deleting (DeletionTimestamp set) non-terminal job is not counted",
			jobs: []*batchv1.Job{
				makePlannerJob("j1", "default", false),
				makeDeletingPlannerJob("j2-deleting", "default"),
			},
			watchNamespace: "",
			wantCount:      1,
		},
		{
			name: "namespace-scoped: only counts jobs in watched namespace",
			jobs: []*batchv1.Job{
				makePlannerJob("j-a1", "ns-a", false),
				makePlannerJob("j-a2", "ns-a", false),
				makePlannerJob("j-b1", "ns-b", false),
			},
			watchNamespace: "ns-a",
			wantCount:      2,
		},
		{
			name: "watchNamespace empty: counts all namespaces",
			jobs: []*batchv1.Job{
				makePlannerJob("j-a1", "ns-a", false),
				makePlannerJob("j-b1", "ns-b", false),
			},
			watchNamespace: "",
			wantCount:      2,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var objs []client.Object
			for _, j := range tc.jobs {
				objs = append(objs, j)
			}
			c := newFakeClientForController(t, objs...)
			count, err := plannerInFlightCount(context.Background(), c, tc.watchNamespace)
			if err != nil {
				t.Fatalf("plannerInFlightCount: %v", err)
			}
			if count != tc.wantCount {
				t.Errorf("plannerInFlightCount = %d, want %d", count, tc.wantCount)
			}
		})
	}
}

// ---------- resolveAgentIdentity tests (pure function — no envtest) ----------
//
// Precedence (D-03): project.Spec.Git.Agent* → helmDefaults.Agent* →
// pkggit compiled default. Tests use NON-DEFAULT strings at every tier so the
// compiled fallback cannot silently mask a missed wiring surface (Pitfall 3).

// Test 1 (compiled tier): nil project + zero-value ProviderDefaults falls all
// the way through to the pkg/git compiled default.
func TestResolveAgentIdentity_CompiledDefault(t *testing.T) {
	name, email := resolveAgentIdentity(nil, ProviderDefaults{})
	if name != "TIDE Agent" {
		t.Errorf("name = %q, want %q (compiled default)", name, "TIDE Agent")
	}
	if email != "tide-agent@tideproject.k8s" {
		t.Errorf("email = %q, want %q (compiled default)", email, "tide-agent@tideproject.k8s")
	}
}

// Test 2 (chart tier): chart-supplied identity wins over the compiled default
// when the Project sets nothing (Spec.Git nil).
func TestResolveAgentIdentity_ChartTier(t *testing.T) {
	project := &tideprojectv1alpha3.Project{}
	helm := ProviderDefaults{AgentName: "Chart Agent", AgentEmail: "chart@example.com"}
	name, email := resolveAgentIdentity(project, helm)
	if name != "Chart Agent" {
		t.Errorf("name = %q, want %q (chart tier)", name, "Chart Agent")
	}
	if email != "chart@example.com" {
		t.Errorf("email = %q, want %q (chart tier)", email, "chart@example.com")
	}
}

// Test 3 (spec tier beats chart): Project spec identity overrides a non-empty
// chart tier.
func TestResolveAgentIdentity_SpecBeatsChart(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{
			Git: &tideprojectv1alpha3.GitConfig{
				AgentName:  "Spec Agent",
				AgentEmail: "spec@example.com",
			},
		},
	}
	helm := ProviderDefaults{AgentName: "Chart Agent", AgentEmail: "chart@example.com"}
	name, email := resolveAgentIdentity(project, helm)
	if name != "Spec Agent" {
		t.Errorf("name = %q, want %q (spec beats chart)", name, "Spec Agent")
	}
	if email != "spec@example.com" {
		t.Errorf("email = %q, want %q (spec beats chart)", email, "spec@example.com")
	}
}

// Test 4 (per-field independence): the two fields resolve independently — a
// Project that sets only the name and a chart that sets only the email compose
// across tiers.
func TestResolveAgentIdentity_PerFieldIndependence(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{
			Git: &tideprojectv1alpha3.GitConfig{AgentName: "Spec Agent"},
		},
	}
	helm := ProviderDefaults{AgentEmail: "chart@example.com"}
	name, email := resolveAgentIdentity(project, helm)
	if name != "Spec Agent" {
		t.Errorf("name = %q, want %q (spec name)", name, "Spec Agent")
	}
	if email != "chart@example.com" {
		t.Errorf("email = %q, want %q (chart email)", email, "chart@example.com")
	}
}

// Test 5 (nil safety): a non-nil Project whose Spec.Git is nil must not panic —
// Spec.Git is a *GitConfig (Pitfall 7). Resolution falls to the chart tier.
func TestResolveAgentIdentity_NilGitConfig(t *testing.T) {
	project := &tideprojectv1alpha3.Project{}
	if project.Spec.Git != nil {
		t.Fatalf("test precondition: Spec.Git must be nil")
	}
	name, email := resolveAgentIdentity(project, ProviderDefaults{})
	if name != "TIDE Agent" || email != "tide-agent@tideproject.k8s" {
		t.Errorf("resolveAgentIdentity = (%q, %q), want compiled default", name, email)
	}
}

// ---------- ResolveTidepoolRails tests (Phase 56 FAN-02, pure function — no envtest) ----------

// TestResolveTidepoolRails covers every permutation of the two independent
// precedence chains (MaxShape, AggregateCap) plus nil-project safety, per
// 56-02-PLAN.md Task 2's acceptance criteria.
func TestResolveTidepoolRails(t *testing.T) {
	t.Run("MaxShape: level override wins over spec default and helm default", func(t *testing.T) {
		project := &tideprojectv1alpha3.Project{Spec: tideprojectv1alpha3.ProjectSpec{
			Fanout: &tideprojectv1alpha3.FanoutConfig{
				MaxShape: new(int32(4)),
				Levels: &tideprojectv1alpha3.FanoutLevelOverrides{
					Task: &tideprojectv1alpha3.FanoutLevelConfig{MaxShape: new(int32(3))},
				},
			},
		}}
		helm := FanoutDefaults{MaxShapes: map[string]int{"task": 2}}
		rails := ResolveTidepoolRails(project, "task", helm)
		if rails.MaxShape != 3 {
			t.Errorf("MaxShape = %d, want 3 (level override wins)", rails.MaxShape)
		}
	})

	t.Run("MaxShape: spec default wins when level unset", func(t *testing.T) {
		project := &tideprojectv1alpha3.Project{Spec: tideprojectv1alpha3.ProjectSpec{
			Fanout: &tideprojectv1alpha3.FanoutConfig{MaxShape: new(int32(4))},
		}}
		helm := FanoutDefaults{MaxShapes: map[string]int{"task": 2}}
		rails := ResolveTidepoolRails(project, "task", helm)
		if rails.MaxShape != 4 {
			t.Errorf("MaxShape = %d, want 4 (spec default wins over helm)", rails.MaxShape)
		}
	})

	t.Run("MaxShape: helm default wins when spec unset", func(t *testing.T) {
		project := &tideprojectv1alpha3.Project{}
		helm := FanoutDefaults{MaxShapes: map[string]int{"task": 2}}
		rails := ResolveTidepoolRails(project, "task", helm)
		if rails.MaxShape != 2 {
			t.Errorf("MaxShape = %d, want 2 (helm default fallback)", rails.MaxShape)
		}
	})

	t.Run("MaxShape: compiled default when all tiers unset", func(t *testing.T) {
		rails := ResolveTidepoolRails(&tideprojectv1alpha3.Project{}, "task", FanoutDefaults{})
		if rails.MaxShape != 5 {
			t.Errorf("MaxShape = %d, want 5 (compiled default)", rails.MaxShape)
		}
	})

	t.Run("MaxShape: a level with no Levels entry (plan) ignores the Levels.Task override and falls to spec/helm/compiled", func(t *testing.T) {
		project := &tideprojectv1alpha3.Project{Spec: tideprojectv1alpha3.ProjectSpec{
			Fanout: &tideprojectv1alpha3.FanoutConfig{
				Levels: &tideprojectv1alpha3.FanoutLevelOverrides{
					Task: &tideprojectv1alpha3.FanoutLevelConfig{MaxShape: new(int32(3))},
				},
			},
		}}
		rails := ResolveTidepoolRails(project, "plan", FanoutDefaults{})
		if rails.MaxShape != 5 {
			t.Errorf("MaxShape = %d, want 5 (FanoutLevelOverrides has no Plan entry — Levels.Task is not consulted for level \"plan\")", rails.MaxShape)
		}
	})

	t.Run("MaxShape: Levels.Phase override wins over spec default and helm default", func(t *testing.T) {
		project := &tideprojectv1alpha3.Project{Spec: tideprojectv1alpha3.ProjectSpec{
			Fanout: &tideprojectv1alpha3.FanoutConfig{
				MaxShape: new(int32(4)),
				Levels: &tideprojectv1alpha3.FanoutLevelOverrides{
					Phase: &tideprojectv1alpha3.FanoutLevelConfig{MaxShape: new(int32(7))},
				},
			},
		}}
		helm := FanoutDefaults{MaxShapes: map[string]int{"phase": 2}}
		rails := ResolveTidepoolRails(project, "phase", helm)
		if rails.MaxShape != 7 {
			t.Errorf("MaxShape = %d, want 7 (per-Project Levels.Phase override wins)", rails.MaxShape)
		}
	})

	t.Run("MaxShape: Levels.Milestone override wins over spec default and helm default", func(t *testing.T) {
		project := &tideprojectv1alpha3.Project{Spec: tideprojectv1alpha3.ProjectSpec{
			Fanout: &tideprojectv1alpha3.FanoutConfig{
				MaxShape: new(int32(4)),
				Levels: &tideprojectv1alpha3.FanoutLevelOverrides{
					Milestone: &tideprojectv1alpha3.FanoutLevelConfig{MaxShape: new(int32(6))},
				},
			},
		}}
		helm := FanoutDefaults{MaxShapes: map[string]int{"milestone": 2}}
		rails := ResolveTidepoolRails(project, "milestone", helm)
		if rails.MaxShape != 6 {
			t.Errorf("MaxShape = %d, want 6 (per-Project Levels.Milestone override wins)", rails.MaxShape)
		}
	})

	t.Run("MaxShape: Levels.Project override wins over spec default and helm default", func(t *testing.T) {
		project := &tideprojectv1alpha3.Project{Spec: tideprojectv1alpha3.ProjectSpec{
			Fanout: &tideprojectv1alpha3.FanoutConfig{
				MaxShape: new(int32(4)),
				Levels: &tideprojectv1alpha3.FanoutLevelOverrides{
					Project: &tideprojectv1alpha3.FanoutLevelConfig{MaxShape: new(int32(3))},
				},
			},
		}}
		helm := FanoutDefaults{MaxShapes: map[string]int{"project": 2}}
		rails := ResolveTidepoolRails(project, "project", helm)
		if rails.MaxShape != 3 {
			t.Errorf("MaxShape = %d, want 3 (per-Project Levels.Project override wins)", rails.MaxShape)
		}
	})

	t.Run("MaxShape: phase level with an unset Levels.Phase falls back to the helm default", func(t *testing.T) {
		project := &tideprojectv1alpha3.Project{Spec: tideprojectv1alpha3.ProjectSpec{
			Fanout: &tideprojectv1alpha3.FanoutConfig{
				Levels: &tideprojectv1alpha3.FanoutLevelOverrides{
					Milestone: &tideprojectv1alpha3.FanoutLevelConfig{MaxShape: new(int32(6))},
				},
			},
		}}
		helm := FanoutDefaults{MaxShapes: map[string]int{"phase": 4}}
		rails := ResolveTidepoolRails(project, "phase", helm)
		if rails.MaxShape != 4 {
			t.Errorf("MaxShape = %d, want 4 (no Levels.Phase override — helm default fallback)", rails.MaxShape)
		}
	})

	t.Run("MaxShape: milestone level resolves without error when Levels is entirely unset", func(t *testing.T) {
		project := &tideprojectv1alpha3.Project{Spec: tideprojectv1alpha3.ProjectSpec{
			Fanout: &tideprojectv1alpha3.FanoutConfig{MaxShape: new(int32(9))},
		}}
		rails := ResolveTidepoolRails(project, "milestone", FanoutDefaults{})
		if rails.MaxShape != 9 {
			t.Errorf("MaxShape = %d, want 9 (spec default fallback, no panic)", rails.MaxShape)
		}
	})

	t.Run("MaxShape: project level resolves without error and a nil Fanout falls to the compiled default", func(t *testing.T) {
		rails := ResolveTidepoolRails(&tideprojectv1alpha3.Project{}, "project", FanoutDefaults{})
		if rails.MaxShape != 5 {
			t.Errorf("MaxShape = %d, want 5 (nil Fanout -> compiled default, never zero/unbounded)", rails.MaxShape)
		}
	})

	t.Run("MaxShape: nil project at project level falls to the compiled default", func(t *testing.T) {
		rails := ResolveTidepoolRails(nil, "project", FanoutDefaults{})
		if rails.MaxShape != 5 {
			t.Errorf("MaxShape = %d, want 5 (nil project -> compiled default, never zero/unbounded)", rails.MaxShape)
		}
	})

	t.Run("AggregateCap: spec value wins over helm default", func(t *testing.T) {
		project := &tideprojectv1alpha3.Project{Spec: tideprojectv1alpha3.ProjectSpec{
			Fanout: &tideprojectv1alpha3.FanoutConfig{AggregateCap: new(int32(20))},
		}}
		helm := FanoutDefaults{AggregateCap: 8}
		rails := ResolveTidepoolRails(project, "task", helm)
		if rails.AggregateCap != 20 {
			t.Errorf("AggregateCap = %d, want 20 (spec wins)", rails.AggregateCap)
		}
	})

	t.Run("AggregateCap: helm default wins when spec unset", func(t *testing.T) {
		project := &tideprojectv1alpha3.Project{}
		helm := FanoutDefaults{AggregateCap: 8}
		rails := ResolveTidepoolRails(project, "task", helm)
		if rails.AggregateCap != 8 {
			t.Errorf("AggregateCap = %d, want 8 (helm default fallback)", rails.AggregateCap)
		}
	})

	t.Run("AggregateCap: compiled default when all tiers unset", func(t *testing.T) {
		rails := ResolveTidepoolRails(&tideprojectv1alpha3.Project{}, "task", FanoutDefaults{})
		if rails.AggregateCap != 10 {
			t.Errorf("AggregateCap = %d, want 10 (compiled default)", rails.AggregateCap)
		}
	})

	t.Run("nil project is safe and resolves to compiled defaults", func(t *testing.T) {
		rails := ResolveTidepoolRails(nil, "task", FanoutDefaults{})
		if rails.MaxShape != 5 || rails.AggregateCap != 10 {
			t.Errorf("ResolveTidepoolRails(nil, ...) = %+v, want {MaxShape:5 AggregateCap:10}", rails)
		}
	})

	t.Run("nil project with helm defaults set still resolves through the helm tier", func(t *testing.T) {
		helm := FanoutDefaults{MaxShapes: map[string]int{"task": 2}, AggregateCap: 8}
		rails := ResolveTidepoolRails(nil, "task", helm)
		if rails.MaxShape != 2 || rails.AggregateCap != 8 {
			t.Errorf("ResolveTidepoolRails(nil, ...) = %+v, want {MaxShape:2 AggregateCap:8} (helm tier still resolves with nil project)", rails)
		}
	})

	t.Run("non-nil project with nil Fanout is safe (no panic)", func(t *testing.T) {
		project := &tideprojectv1alpha3.Project{}
		if project.Spec.Fanout != nil {
			t.Fatalf("test precondition: Spec.Fanout must be nil")
		}
		rails := ResolveTidepoolRails(project, "task", FanoutDefaults{})
		if rails.MaxShape != 5 || rails.AggregateCap != 10 {
			t.Errorf("ResolveTidepoolRails(non-nil project, nil Fanout) = %+v, want compiled defaults", rails)
		}
	})
}

// ---------- dispatchLevelForTask / resolveTaskImage / resolveTaskProvider tests (Phase 57 D-01, pure functions — no envtest) ----------

// TestDispatchLevelForTask pins the four rung->levelOverrideKey mappings this
// plan's naming trap warns about (plan text, verbatim): a "plan" rung and a
// "phase" rung BOTH resolve through Levels.Plan (D-11 collapse — same slot);
// "milestone" resolves through Levels.Phase; "project" resolves through
// Levels.Milestone. This table is the executable record of that convention.
func TestDispatchLevelForTask(t *testing.T) {
	t.Run("no rung resolves to task (pre-Phase-57 default)", func(t *testing.T) {
		task := &tideprojectv1alpha3.Task{}
		if got := dispatchLevelForTask(task); got != "task" {
			t.Errorf("dispatchLevelForTask = %q, want %q", got, "task")
		}
	})

	t.Run("nil task resolves to task (no panic)", func(t *testing.T) {
		if got := dispatchLevelForTask(nil); got != "task" {
			t.Errorf("dispatchLevelForTask(nil) = %q, want %q", got, "task")
		}
	})

	for _, tc := range []struct {
		rung      string
		wantLevel string
	}{
		{rung: "plan", wantLevel: "plan"},
		{rung: "phase", wantLevel: "plan"},
		{rung: "milestone", wantLevel: "phase"},
		{rung: "project", wantLevel: "milestone"},
	} {
		t.Run("Rung="+tc.rung, func(t *testing.T) {
			task := &tideprojectv1alpha3.Task{Spec: tideprojectv1alpha3.TaskSpec{Rung: tc.rung}}
			gotLevel := dispatchLevelForTask(task)
			if gotLevel != tc.rung {
				t.Errorf("dispatchLevelForTask = %q, want %q (dispatch level is the rung itself)", gotLevel, tc.rung)
			}
			if levelOverrideKey(gotLevel) != tc.wantLevel {
				t.Errorf("levelOverrideKey(dispatchLevelForTask(...)) = %q, want %q", levelOverrideKey(gotLevel), tc.wantLevel)
			}
		})
	}

	t.Run("Rung=project resolves through Levels.Milestone (the naming trap this plan warns about)", func(t *testing.T) {
		task := &tideprojectv1alpha3.Task{Spec: tideprojectv1alpha3.TaskSpec{Rung: "project"}}
		if got := dispatchLevelForTask(task); got != "project" {
			t.Errorf("dispatchLevelForTask = %q, want %q", got, "project")
		}
		if got := levelOverrideKey(dispatchLevelForTask(task)); got != "milestone" {
			t.Errorf("levelOverrideKey(...) = %q, want %q (no Levels.Project key exists)", got, "milestone")
		}
	})

	t.Run("non-nil DispatchOverride with empty Spec.Rung still resolves at task", func(t *testing.T) {
		task := &tideprojectv1alpha3.Task{Spec: tideprojectv1alpha3.TaskSpec{
			DispatchOverride: &tideprojectv1alpha3.DispatchOverride{Image: "ghcr.io/override"},
		}}
		if got := dispatchLevelForTask(task); got != "task" {
			t.Errorf("dispatchLevelForTask = %q, want %q (rung is read from TaskSpec.Rung alone)", got, "task")
		}
	})
}

// TestResolveTaskImage pins the backward-compatibility byte-identity pin, the
// override-wins-over-every-tier precedence, and the empty-override fallthrough.
func TestResolveTaskImage(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Image: "ghcr.io/project-image",
				Levels: tideprojectv1alpha3.LevelOverrides{
					Task: &tideprojectv1alpha3.LevelConfig{Image: "ghcr.io/level-task-image"},
				},
			},
		},
	}
	defaults := ProviderDefaults{Image: "ghcr.io/helm-default"}

	t.Run("nil DispatchOverride resolves byte-identically to resolveImage(project, \"task\", ...)", func(t *testing.T) {
		task := &tideprojectv1alpha3.Task{}
		want := resolveImage(project, "task", defaults)
		if got := resolveTaskImage(project, task, defaults); got != want {
			t.Errorf("resolveTaskImage = %q, want %q (byte-identical to resolveImage)", got, want)
		}
	})

	t.Run("DispatchOverride.Image wins over Levels.Task.Image, Spec.Subagent.Image, and helm default", func(t *testing.T) {
		task := &tideprojectv1alpha3.Task{Spec: tideprojectv1alpha3.TaskSpec{
			DispatchOverride: &tideprojectv1alpha3.DispatchOverride{Image: "ghcr.io/sibling-override"},
		}}
		if got := resolveTaskImage(project, task, defaults); got != "ghcr.io/sibling-override" {
			t.Errorf("resolveTaskImage = %q, want %q (override wins)", got, "ghcr.io/sibling-override")
		}
	})

	t.Run("DispatchOverride with empty Image falls through to the normal chain", func(t *testing.T) {
		task := &tideprojectv1alpha3.Task{Spec: tideprojectv1alpha3.TaskSpec{
			DispatchOverride: &tideprojectv1alpha3.DispatchOverride{Model: "claude-opus-4-7"}, // Image is ""
		}}
		if got := resolveTaskImage(project, task, defaults); got != "ghcr.io/level-task-image" {
			t.Errorf("resolveTaskImage = %q, want %q (empty override Image falls through)", got, "ghcr.io/level-task-image")
		}
	})

	t.Run("Rung selects the rung's own Levels tier", func(t *testing.T) {
		rungProject := &tideprojectv1alpha3.Project{
			Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
				Subagent: tideprojectv1alpha3.SubagentConfig{
					Levels: tideprojectv1alpha3.LevelOverrides{
						Plan: &tideprojectv1alpha3.LevelConfig{Image: "ghcr.io/plan-image"},
					},
				},
			},
		}
		task := &tideprojectv1alpha3.Task{Spec: tideprojectv1alpha3.TaskSpec{Rung: "plan"}}
		if got := resolveTaskImage(rungProject, task, ProviderDefaults{}); got != "ghcr.io/plan-image" {
			t.Errorf("resolveTaskImage = %q, want %q (rung resolves through Levels.Plan)", got, "ghcr.io/plan-image")
		}
	})
}

// TestResolveTaskProvider pins the partial-override fallthrough on Vendor and
// Model independently, plus the byte-identity pin for a nil override.
func TestResolveTaskProvider(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Vendor: "anthropic",
				Model:  "claude-sonnet-4-6",
			},
		},
	}
	defaults := ProviderDefaults{}

	t.Run("nil DispatchOverride resolves byte-identically to ResolveProvider(project, \"task\", ...)", func(t *testing.T) {
		task := &tideprojectv1alpha3.Task{}
		want := ResolveProvider(project, "task", defaults)
		got := resolveTaskProvider(project, task, defaults)
		if got.Vendor != want.Vendor || got.Model != want.Model {
			t.Errorf("resolveTaskProvider = %+v, want %+v (byte-identical to ResolveProvider)", got, want)
		}
	})

	t.Run("DispatchOverride.Model overrides the model while leaving the resolved Vendor intact", func(t *testing.T) {
		task := &tideprojectv1alpha3.Task{Spec: tideprojectv1alpha3.TaskSpec{
			DispatchOverride: &tideprojectv1alpha3.DispatchOverride{Model: "claude-opus-4-7"},
		}}
		got := resolveTaskProvider(project, task, defaults)
		if got.Model != "claude-opus-4-7" {
			t.Errorf("Model = %q, want %q (override wins)", got.Model, "claude-opus-4-7")
		}
		if got.Vendor != "anthropic" {
			t.Errorf("Vendor = %q, want %q (untouched by a Model-only override)", got.Vendor, "anthropic")
		}
	})

	t.Run("DispatchOverride.Vendor overrides the vendor while leaving the resolved Model intact", func(t *testing.T) {
		task := &tideprojectv1alpha3.Task{Spec: tideprojectv1alpha3.TaskSpec{
			DispatchOverride: &tideprojectv1alpha3.DispatchOverride{Vendor: "openai"},
		}}
		got := resolveTaskProvider(project, task, defaults)
		if got.Vendor != "openai" {
			t.Errorf("Vendor = %q, want %q (override wins)", got.Vendor, "openai")
		}
		if got.Model != "claude-sonnet-4-6" {
			t.Errorf("Model = %q, want %q (untouched by a Vendor-only override)", got.Model, "claude-sonnet-4-6")
		}
	})
}
