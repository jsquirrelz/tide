/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

// Plan 04-07 Task 2 — RED tests for `tide describe-budget` and
// `tide artifact-get`. Asserts the human/json render shapes against an
// in-memory Project fixture, and asserts artifact-get's <ns>/<project>/<path>
// parser surfaces useful errors.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func projectFixture(name string, capCents, spendCents int64, tokens int64) *tidev1alpha3.Project {
	return &tidev1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: tidev1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			TargetRepo: "https://example.com/repo.git",
			Budget:     tidev1alpha3.BudgetConfig{AbsoluteCapCents: capCents},
		},
		Status: tidev1alpha3.ProjectStatus{
			Phase: "Running",
			Budget: tidev1alpha3.BudgetStatus{
				CostSpentCents: spendCents,
				TokensSpent:    tokens,
			},
		},
	}
}

func newBudgetContext(t *testing.T, p *tidev1alpha3.Project) client.Client {
	t.Helper()
	return fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(p).Build()
}

func TestDescribeBudgetHumanOutput(t *testing.T) {
	c := newBudgetContext(t, projectFixture("my-project", 5000, 1234, 1_500_000))
	var buf bytes.Buffer
	if err := describeBudgetRun(context.Background(), c, "default", "my-project", "human", &buf); err != nil {
		t.Fatalf("describeBudgetRun: %v", err)
	}
	got := buf.String()
	for _, want := range []string{
		"Project: my-project",
		"Absolute cap",
		"Current spend",
		"Tokens spent",
		"within budget",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q in output:\n%s", want, got)
		}
	}
}

func TestDescribeBudgetOverCap(t *testing.T) {
	c := newBudgetContext(t, projectFixture("my-project", 1000, 1500, 0))
	var buf bytes.Buffer
	if err := describeBudgetRun(context.Background(), c, "default", "my-project", "human", &buf); err != nil {
		t.Fatalf("describeBudgetRun: %v", err)
	}
	got := buf.String()
	if !strings.Contains(got, "OVER BUDGET") {
		t.Errorf("expected 'OVER BUDGET' marker when spend > cap; got:\n%s", got)
	}
}

func TestDescribeBudgetJSONOutput(t *testing.T) {
	c := newBudgetContext(t, projectFixture("my-project", 5000, 1234, 2000))
	var buf bytes.Buffer
	if err := describeBudgetRun(context.Background(), c, "default", "my-project", "json", &buf); err != nil {
		t.Fatalf("describeBudgetRun: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(buf.Bytes(), &payload); err != nil {
		t.Fatalf("expected JSON object; got %q (err: %v)", buf.String(), err)
	}
	for _, key := range []string{"capCents", "currentSpendCents", "tokensSpent", "withinBudget"} {
		if _, ok := payload[key]; !ok {
			t.Errorf("missing JSON key %q in payload: %v", key, payload)
		}
	}
}

func TestArtifactGetRefParsingMalformed(t *testing.T) {
	for _, bad := range []string{
		"missing-slashes",
		"only/two-parts",
		"/leading-slash/bad/ref",
		"",
	} {
		ns, proj, path, err := parseArtifactRef(bad)
		if err == nil {
			t.Errorf("expected error for ref %q; got ns=%q proj=%q path=%q", bad, ns, proj, path)
		}
	}
}

func TestArtifactGetRefParsingValid(t *testing.T) {
	ns, proj, path, err := parseArtifactRef("default/my-project/envelopes/abc/out.json")
	if err != nil {
		t.Fatalf("parseArtifactRef: %v", err)
	}
	if ns != "default" || proj != "my-project" || path != "envelopes/abc/out.json" {
		t.Errorf("unexpected parse: ns=%q proj=%q path=%q", ns, proj, path)
	}
}

// TestArtifactGetDryRunPrintsPodSpec was removed in plan 15-03: the dry-run
// stub (artifactGetDryRun) is gone; the real inspector-pod path replaces it.
// Finding-3 regression coverage lives in artifact_get_run_test.go.

// ---------- Plan 62-09 Task 3 — per-node envelope section (additions only) ----------

func envelopeFixtureMilestone(name, projectName string, allocatedCents int64, budgetExhausted bool) *tidev1alpha3.Milestone {
	m := &tidev1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			Labels:    map[string]string{"tideproject.k8s/project": projectName},
		},
		Spec: tidev1alpha3.MilestoneSpec{
			ProjectRef: projectName,
			Budget:     &tidev1alpha3.BudgetEnvelope{AllocatedCents: allocatedCents},
		},
	}
	if budgetExhausted {
		m.Status.Conditions = []metav1.Condition{{
			Type:               tidev1alpha3.ConditionBudgetExhausted,
			Status:             metav1.ConditionTrue,
			Reason:             tidev1alpha3.ReasonSubtreeBudgetExhausted,
			LastTransitionTime: metav1.Now(),
		}}
	}
	return m
}

func envelopeFixturePhase(name, milestoneRef, projectName string, env *tidev1alpha3.BudgetEnvelope) *tidev1alpha3.Phase {
	return &tidev1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			Labels:    map[string]string{"tideproject.k8s/project": projectName},
		},
		Spec: tidev1alpha3.PhaseSpec{
			MilestoneRef: milestoneRef,
			Budget:       env,
		},
	}
}

func TestDescribeBudgetZeroEnvelopesPrintsExplanatoryLine(t *testing.T) {
	proj := projectFixture("my-project", 5000, 0, 0)
	c := newBudgetContext(t, proj)

	var buf bytes.Buffer
	if err := describeBudgetRun(context.Background(), c, "default", "my-project", "human", &buf); err != nil {
		t.Fatalf("describeBudgetRun: %v", err)
	}
	got := buf.String()

	// Existing project-block assertions still hold (no regression).
	for _, want := range []string{"Project: my-project", "Absolute cap", "Current spend", "Tokens spent", "within budget"} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q in output:\n%s", want, got)
		}
	}
	// Plus the one explanatory line for the zero-envelope case.
	if !strings.Contains(got, "No per-node") {
		t.Errorf("expected a 'no per-node envelopes' explanatory line; got:\n%s", got)
	}
}

func TestDescribeBudgetPerNodeEnvelopeSection(t *testing.T) {
	proj := projectFixture("my-project", 5000, 0, 0)
	ms := envelopeFixtureMilestone("ms-a", "my-project", 3000, false)
	phWithEnv := envelopeFixturePhase("ph-with-env", "ms-a", "my-project", &tidev1alpha3.BudgetEnvelope{AllocatedCents: 1000})
	phNoEnv := envelopeFixturePhase("ph-no-env", "ms-a", "my-project", nil)
	c := newBudgetContext(t, proj)
	if err := c.Create(context.Background(), ms); err != nil {
		t.Fatalf("create milestone: %v", err)
	}
	if err := c.Create(context.Background(), phWithEnv); err != nil {
		t.Fatalf("create phase: %v", err)
	}
	if err := c.Create(context.Background(), phNoEnv); err != nil {
		t.Fatalf("create phase: %v", err)
	}

	var buf bytes.Buffer
	if err := describeBudgetRun(context.Background(), c, "default", "my-project", "human", &buf); err != nil {
		t.Fatalf("describeBudgetRun: %v", err)
	}
	got := buf.String()

	for _, want := range []string{
		"milestone/ms-a", "allocated $30.00",
		"phase/ph-with-env", "allocated $10.00",
		"phase/ph-no-env", "no envelope",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q in output:\n%s", want, got)
		}
	}
}

func TestDescribeBudgetAncestorResidualView(t *testing.T) {
	proj := projectFixture("my-project", 5000, 0, 0)
	ms := envelopeFixtureMilestone("ms-a", "my-project", 3000, false)
	phNoEnv := envelopeFixturePhase("ph-no-env", "ms-a", "my-project", nil)
	c := newBudgetContext(t, proj)
	if err := c.Create(context.Background(), ms); err != nil {
		t.Fatalf("create milestone: %v", err)
	}
	if err := c.Create(context.Background(), phNoEnv); err != nil {
		t.Fatalf("create phase: %v", err)
	}

	var buf bytes.Buffer
	if err := describeBudgetRun(context.Background(), c, "default", "my-project", "human", &buf); err != nil {
		t.Fatalf("describeBudgetRun: %v", err)
	}
	got := buf.String()

	// The Phase draws from its Milestone's envelope (nearest ancestor that has one).
	if !strings.Contains(got, "drawing from milestone/ms-a") {
		t.Errorf("expected the ancestor-residual view to name milestone/ms-a; got:\n%s", got)
	}
}

func TestDescribeBudgetAncestorResidualFallsBackToProjectCap(t *testing.T) {
	proj := projectFixture("my-project", 5000, 0, 0)
	// msWithEnv keeps the project's per-node section non-empty (anyEnvelope
	// true) so this test exercises the ancestor-residual row, not the
	// separate zero-envelope explanatory-line case.
	msWithEnv := envelopeFixtureMilestone("ms-with-env", "my-project", 3000, false)
	msNoEnv := envelopeFixtureMilestone("ms-no-env", "my-project", -1, false)
	msNoEnv.Spec.Budget = nil
	c := newBudgetContext(t, proj)
	if err := c.Create(context.Background(), msWithEnv); err != nil {
		t.Fatalf("create milestone: %v", err)
	}
	if err := c.Create(context.Background(), msNoEnv); err != nil {
		t.Fatalf("create milestone: %v", err)
	}

	var buf bytes.Buffer
	if err := describeBudgetRun(context.Background(), c, "default", "my-project", "human", &buf); err != nil {
		t.Fatalf("describeBudgetRun: %v", err)
	}
	got := buf.String()

	if !strings.Contains(got, "milestone/ms-no-env: no envelope — drawing from the project cap") {
		t.Errorf("expected the Milestone with no envelope to draw from the project cap; got:\n%s", got)
	}
}

func TestDescribeBudgetFlagsBudgetExhaustedWithResumeCommand(t *testing.T) {
	proj := projectFixture("my-project", 5000, 0, 0)
	ms := envelopeFixtureMilestone("ms-exhausted", "my-project", 100, true)
	c := newBudgetContext(t, proj)
	if err := c.Create(context.Background(), ms); err != nil {
		t.Fatalf("create milestone: %v", err)
	}

	var buf bytes.Buffer
	if err := describeBudgetRun(context.Background(), c, "default", "my-project", "human", &buf); err != nil {
		t.Fatalf("describeBudgetRun: %v", err)
	}
	got := buf.String()

	if !strings.Contains(got, "BUDGET EXHAUSTED") {
		t.Errorf("expected a BUDGET EXHAUSTED flag; got:\n%s", got)
	}
	if !strings.Contains(got, "tide resume milestone/ms-exhausted") {
		t.Errorf("expected the exact resume command; got:\n%s", got)
	}
}

func TestDescribeBudgetHelpListsAllThreeOversightVerbs(t *testing.T) {
	root := buildRootForTest()
	var buf bytes.Buffer
	root.SetOut(&buf)
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatalf("root --help: %v", err)
	}
	got := buf.String()
	for _, verb := range []string{"cull", "rescope", "budget"} {
		if !strings.Contains(got, verb) {
			t.Errorf("expected %q to appear in `tide --help`; got:\n%s", verb, got)
		}
	}
}
