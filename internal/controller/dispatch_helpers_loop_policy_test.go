/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

package controller

import (
	"os"
	"regexp"
	"strings"
	"testing"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// ---------- resolveVerifierModel tests (Phase 53 D-02, pure function — no envtest) ----------

// TestResolveVerifierModel pins D-02's two-real-tier precedence (chart
// default > borrow the level executor's model) at all three verifier
// dispatch levels this phase wires it into — the must_haves truth "When
// subagent.verify.model is set, all three verifier dispatch tiers use it
// instead of borrowing the level executor's model; when empty, behavior is
// byte-identical to today."
func TestResolveVerifierModel(t *testing.T) {
	t.Run("chart Model set -> chart value wins over the borrowed executor model", func(t *testing.T) {
		for _, level := range []string{"task", "plan", "phase"} {
			t.Run(level, func(t *testing.T) {
				project := &tideprojectv1alpha3.Project{Spec: tideprojectv1alpha3.ProjectSpec{
					Subagent: tideprojectv1alpha3.SubagentConfig{Model: "claude-sonnet-4-6"},
				}}
				chart := VerifyDefaults{Model: "claude-opus-4-7"}
				got := resolveVerifierModel(project, level, chart, ProviderDefaults{})
				if got != "claude-opus-4-7" {
					t.Errorf("resolveVerifierModel() = %q, want %q (chart tier wins)", got, "claude-opus-4-7")
				}
			})
		}
	})

	t.Run("chart Model empty -> byte-identical to the pre-Phase-53 ResolveProvider(...).Model borrow", func(t *testing.T) {
		project := &tideprojectv1alpha3.Project{Spec: tideprojectv1alpha3.ProjectSpec{
			Subagent: tideprojectv1alpha3.SubagentConfig{Model: "claude-sonnet-4-6"},
		}}
		want := ResolveProvider(project, "task", ProviderDefaults{}).Model
		got := resolveVerifierModel(project, "task", VerifyDefaults{}, ProviderDefaults{})
		if got != want {
			t.Errorf("resolveVerifierModel() = %q, want %q (byte-identical borrow when chart is unset)", got, want)
		}
		if got != "claude-sonnet-4-6" {
			t.Errorf("resolveVerifierModel() = %q, want %q", got, "claude-sonnet-4-6")
		}
	})

	t.Run("chart Model empty, no project model either -> falls through to the Helm default", func(t *testing.T) {
		helm := ProviderDefaults{Models: map[string]string{"task": "claude-haiku-4-5"}}
		got := resolveVerifierModel(nil, "task", VerifyDefaults{}, helm)
		if got != "claude-haiku-4-5" {
			t.Errorf("resolveVerifierModel() = %q, want %q (compiled/Helm fallback tier)", got, "claude-haiku-4-5")
		}
	})
}

// ---------- ResolveLoopPolicy / ResolveVerificationSpec tests (pure function — no envtest) ----------
//
// Phase 52 SC3: ResolveLoopPolicy is THE resolver — one function keyed on
// level, not CRD kind. Each subtest below covers one of the 8 behavior cases
// named in 52-04-PLAN.md Task 1.

// ---------- SC3 static guard ----------

// TestNoDirectVerificationPolicyReads is the SC3 static guard (T-52-11): no
// controller may read Spec.Verification.MaxIterations/.OnExhaustion directly
// — every read MUST route through ResolveLoopPolicy so gate policy resolves
// from ONE place, keyed on level.
//
// Walks every internal/controller/*.go source file (excluding _test.go files
// and dispatch_helpers.go itself, the resolver's own home), strips
// line-comment content (drop everything after "//" on each line) so doc
// prose referencing the forbidden field names cannot self-invalidate the
// guard, then asserts zero matches of the forbidden regex.
//
// Phase 52-06: task_controller.go's repairOrHalt now reads MaxIterations
// exclusively through ResolveLoopPolicy — the guard covers the whole
// package except dispatch_helpers.go (the resolver's own home).
func TestNoDirectVerificationPolicyReads(t *testing.T) {
	dir := "."
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read internal/controller dir: %v", err)
	}

	forbidden := regexp.MustCompile(`Spec\.Verification\.(MaxIterations|OnExhaustion)`)
	excluded := map[string]bool{
		"dispatch_helpers.go": true, // the resolver's own home
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if excluded[name] {
			continue
		}
		data, rErr := os.ReadFile(name)
		if rErr != nil {
			t.Fatalf("read %s: %v", name, rErr)
		}
		stripped := stripGoLineComments(string(data))
		if forbidden.MatchString(stripped) {
			t.Errorf("SC3 violation: %s reads Spec.Verification.MaxIterations/OnExhaustion directly — "+
				"route through ResolveLoopPolicy instead (dispatch_helpers.go)", name)
		}
	}
}

// stripGoLineComments drops everything after "//" on each line (best-effort
// hygiene strip, not a full Go parser — sufficient to keep doc-comment prose
// from tripping the SC3 static guard).
func stripGoLineComments(src string) string {
	lines := strings.Split(src, "\n")
	for i, line := range lines {
		if before, _, found := strings.Cut(line, "//"); found {
			lines[i] = before
		}
	}
	return strings.Join(lines, "\n")
}
