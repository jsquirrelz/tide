/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

package controller

import (
	"testing"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// ---------- ResolveProvider tests (pure function — no envtest) ----------

// Test 1: per-level model override wins over Project default + Helm default.
func TestResolveProviderPerLevelWins(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Model: "claude-sonnet-4-6",
				Levels: tideprojectv1alpha3.LevelOverrides{
					Task: &tideprojectv1alpha3.LevelConfig{
						Model: "claude-opus-4-7",
					},
				},
			},
		},
	}
	defaults := ProviderDefaults{Models: map[string]string{"task": "claude-haiku-4-5"}}
	spec := ResolveProvider(project, "task", defaults)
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
func TestResolveProviderHelmDefaultFallback(t *testing.T) {
	project := &tideprojectv1alpha3.Project{}
	defaults := ProviderDefaults{Models: map[string]string{"task": "claude-opus-4-7"}}
	spec := ResolveProvider(project, "task", defaults)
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
func TestResolveProviderParamsMerge(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Levels: tideprojectv1alpha3.LevelOverrides{
					Task: &tideprojectv1alpha3.LevelConfig{
						Params: map[string]string{"thinking-budget": "high", "level-only": "yes"},
					},
				},
			},
		},
	}
	defaults := ProviderDefaults{Models: map[string]string{"task": "claude-sonnet-4-6"}}
	spec := ResolveProvider(project, "task", defaults)
	if got := spec.Params["thinking-budget"]; got != "high" {
		t.Errorf("Params[thinking-budget] = %q, want %q (level Params)", got, "high")
	}
	if got := spec.Params["level-only"]; got != "yes" {
		t.Errorf("Params[level-only] = %q, want %q (level Params)", got, "yes")
	}
}

// ---------- BuildPlannerEnvelope tests ----------

// ---------- resolveImage tests (pure function — no envtest) ----------

// TestResolveImage_LevelWins: level Image override beats project default and Helm default.
func TestResolveImage_LevelWins(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{
				Image: "ghcr.io/project-default",
				Levels: tideprojectv1alpha3.LevelOverrides{
					Task: &tideprojectv1alpha3.LevelConfig{Image: "ghcr.io/level-override"},
				},
			},
		},
	}
	defaults := ProviderDefaults{Image: "ghcr.io/helm-default"}
	if got := resolveImage(project, "task", defaults); got != "ghcr.io/level-override" {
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
	if got := resolveImage(project, "task", defaults); got != "ghcr.io/helm-default" {
		t.Errorf("resolveImage = %q, want %q (helm default fallback)", got, "ghcr.io/helm-default")
	}
}

// TestResolveImage_NilProject_ReturnsHelmDefault: nil project returns helm default, no panic.
func TestResolveImage_NilProject_ReturnsHelmDefault(t *testing.T) {
	defaults := ProviderDefaults{Image: "ghcr.io/helm-default"}
	if got := resolveImage(nil, "task", defaults); got != "ghcr.io/helm-default" {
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
					Task: &tideprojectv1alpha3.LevelConfig{Model: "claude-sonnet-4-6"}, // Image is ""
				},
			},
		},
	}
	defaults := ProviderDefaults{Image: "ghcr.io/helm-default"}
	if got := resolveImage(project, "task", defaults); got != "ghcr.io/project-image" {
		t.Errorf("resolveImage = %q, want %q (empty level Image falls through)", got, "ghcr.io/project-image")
	}
}

// TestResolveImage_ProjectLevel_NoLevelTier: dispatch level "project" has no
// Levels slot, so resolution falls through to Spec.Subagent.Image directly.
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
					Task: &tideprojectv1alpha3.LevelConfig{Vendor: "openai"},
				},
			},
		},
	}
	defaults := ProviderDefaults{PerLevelVendors: map[string]string{"task": "anthropic"}}
	if got := resolveVendor(project, "task", defaults); got != "openai" {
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
	defaults := ProviderDefaults{PerLevelVendors: map[string]string{"task": "openai"}}
	if got := resolveVendor(project, "task", defaults); got != "openai" {
		t.Errorf("resolveVendor = %q, want %q (helm per-level fallback)", got, "openai")
	}
}

// TestResolveVendor_NilProject_ReturnsHelmDefault: nil project returns helm default, no panic.
func TestResolveVendor_NilProject_ReturnsHelmDefault(t *testing.T) {
	defaults := ProviderDefaults{PerLevelVendors: map[string]string{"task": "openai"}}
	if got := resolveVendor(nil, "task", defaults); got != "openai" {
		t.Errorf("resolveVendor(nil) = %q, want %q", got, "openai")
	}
}

// TestResolveVendor_EmptyEverywhere_ReturnsCompiledAnthropicFallback: nil map + no
// CRD values → the compiled "anthropic" fallback — the one shape with no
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
					Task: &tideprojectv1alpha3.LevelConfig{Model: "claude-sonnet-4-6"}, // Vendor is ""
				},
			},
		},
	}
	defaults := ProviderDefaults{PerLevelVendors: map[string]string{"task": "anthropic"}}
	if got := resolveVendor(project, "task", defaults); got != "openai" {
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
					Task: &tideprojectv1alpha3.LevelConfig{Vendor: "openai", Model: "o1-mini"},
				},
			},
		},
	}
	defaults := ProviderDefaults{}
	spec := ResolveProvider(project, "task", defaults)
	if spec.Vendor != "openai" {
		t.Errorf("ResolveProvider(...).Vendor = %q, want %q (level Vendor resolves through chain)", spec.Vendor, "openai")
	}
}

// ---------- checkVendorOverrideRequiresModel tests (Phase 63 D-06) ----------

// ---------- BuildPlannerEnvelope tests ----------

// ---------- SharedContext param tests (Phase 20 CACHE-02/D-07) ----------

// ---------- plannerInFlightCount tests (D3 concurrency cap — CONCUR-01) ----------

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

// TestDispatchLevelForTask pins that an unmarked Task dispatches at "task".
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

// TestLevelOverrideKey pins the dispatch-level to Levels-slot mapping: Stage
// and Task resolve through their own slots; the System-loop evaluator borrows
// Levels.Task.
func TestLevelOverrideKey(t *testing.T) {
	for level, want := range map[string]string{"stage": "stage", "task": "task", "system": "task", "project": "project"} {
		if got := levelOverrideKey(level); got != want {
			t.Errorf("levelOverrideKey(%q) = %q, want %q", level, got, want)
		}
	}
}
