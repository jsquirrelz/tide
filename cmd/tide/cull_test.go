/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
*/

// Plan 62-06 Task 2 — RED tests for `tide cull`'s force gate and dry-run
// blast-radius preview. Task 3 extends this file with the marker-patch and
// authoritative post-patch echo behaviors.
package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

const cullTestProject = "cull-proj"

func cullFixturePhase(name, milestoneRef string) *tidev1alpha3.Phase {
	return &tidev1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			Labels:    map[string]string{"tideproject.k8s/project": cullTestProject},
		},
		Spec: tidev1alpha3.PhaseSpec{MilestoneRef: milestoneRef},
	}
}

func cullFixturePlan(name, phaseRef string, dependsOn ...string) *tidev1alpha3.Plan {
	return &tidev1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			Labels:    map[string]string{"tideproject.k8s/project": cullTestProject},
		},
		Spec: tidev1alpha3.PlanSpec{PhaseRef: phaseRef, DependsOn: dependsOn},
	}
}

func cullFixtureTask(name, planRef string) *tidev1alpha3.Task {
	return &tidev1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			Labels:    map[string]string{"tideproject.k8s/project": cullTestProject},
		},
		Spec: tidev1alpha3.TaskSpec{
			PlanRef: planRef, FilesTouched: []string{"a"}, PromptPath: "p",
			DeclaredOutputPaths: []string{"a"},
		},
	}
}

func TestCullRefusesWithoutForce(t *testing.T) {
	phA := cullFixturePhase("ph-a", "ms-alpha")
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(phA).Build()

	err := cullRun(context.Background(), c, "default", "phase/ph-a", false, false, "", io.Discard, io.Discard)
	if err == nil {
		t.Fatal("expected refusal error without --force")
	}
	for _, want := range []string{"--force", "terminal", "kill", "refund"} {
		if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(want)) {
			t.Errorf("refusal message should mention %q; got %q", want, err.Error())
		}
	}

	var got tidev1alpha3.Phase
	if gerr := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ph-a"}, &got); gerr != nil {
		t.Fatalf("get phase: %v", gerr)
	}
	if got.Spec.Culled != nil {
		t.Error("phase must not be mutated when --force is absent")
	}
}

func TestCullDryRunMutatesNothingEvenWithForce(t *testing.T) {
	phA := cullFixturePhase("ph-a", "ms-alpha")
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(phA).Build()

	out := io.Discard
	err := cullRun(context.Background(), c, "default", "phase/ph-a", true /* force */, true /* dryRun */, "", out, io.Discard)
	if err != nil {
		t.Fatalf("cullRun dry-run: %v", err)
	}

	var got tidev1alpha3.Phase
	if gerr := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ph-a"}, &got); gerr != nil {
		t.Fatalf("get phase: %v", gerr)
	}
	if got.Spec.Culled != nil {
		t.Error("--dry-run must never mutate, even with --force")
	}
}

func TestCullDryRunListsOwnershipAndDependentsExcludesSibling(t *testing.T) {
	phA := cullFixturePhase("ph-a", "ms-alpha")
	phB := cullFixturePhase("ph-b", "ms-alpha") // sibling, no relation to ph-a
	plA1 := cullFixturePlan("pl-a1", "ph-a")
	tkA1 := cullFixtureTask("tk-a1", "pl-a1")
	// pl-c is not owned by ph-a but declares a dependency on it — must appear
	// in the forward-reachable dependents set.
	plC := cullFixturePlan("pl-c", "ph-b", "ph-a")

	c := fake.NewClientBuilder().WithScheme(testScheme(t)).
		WithObjects(phA, phB, plA1, tkA1, plC).Build()

	out := &bytes.Buffer{}
	err := cullRun(context.Background(), c, "default", "phase/ph-a", false, true /* dryRun */, "", out, io.Discard)
	if err != nil {
		t.Fatalf("cullRun dry-run: %v", err)
	}

	got := out.String()
	for _, want := range []string{"ph-a", "pl-a1", "tk-a1", "pl-c"} {
		if !strings.Contains(got, want) {
			t.Errorf("preview should mention %q; got:\n%s", want, got)
		}
	}
	if strings.Contains(got, "ph-b") {
		t.Errorf("preview should NOT mention unrelated sibling ph-b; got:\n%s", got)
	}
	if !strings.Contains(strings.ToLower(got), "may be wider") {
		t.Errorf("preview should end with the conservative-preview caveat; got:\n%s", got)
	}
}

func TestCullPreviewSurfacesListError(t *testing.T) {
	phA := cullFixturePhase("ph-a", "ms-alpha")
	base := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(phA).Build()
	c := interceptor.NewClient(base, interceptor.Funcs{
		List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			if _, ok := list.(*tidev1alpha3.TaskList); ok {
				return errors.New("injected list failure")
			}
			return cl.List(ctx, list, opts...)
		},
	})

	err := cullRun(context.Background(), c, "default", "phase/ph-a", false, true, "", io.Discard, io.Discard)
	if err == nil {
		t.Fatal("expected the injected List error to surface, not be silently swallowed")
	}
	if !strings.Contains(err.Error(), "injected list failure") {
		t.Errorf("expected the underlying List error to propagate; got %q", err.Error())
	}
}

func TestCullAlreadyCulledIsNoOp(t *testing.T) {
	phA := cullFixturePhase("ph-a", "ms-alpha")
	phA.Spec.Culled = &tidev1alpha3.CullMarker{RequestedAt: metav1.Now()}
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(phA).Build()

	out := &bytes.Buffer{}
	err := cullRun(context.Background(), c, "default", "phase/ph-a", false, false, "", out, io.Discard)
	if err != nil {
		t.Fatalf("cullRun on already-culled target should exit zero; got %v", err)
	}
	if !strings.Contains(strings.ToLower(out.String()), "already culled") {
		t.Errorf("expected an 'already culled' notice; got:\n%s", out.String())
	}
}
