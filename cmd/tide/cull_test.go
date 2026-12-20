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
	"time"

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

	err := cullRun(context.Background(), c, "default", "phase/ph-a", false, false, "", 0, io.Discard, io.Discard)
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
	err := cullRun(context.Background(), c, "default", "phase/ph-a", true /* force */, true /* dryRun */, "", 0, out, io.Discard)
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
	err := cullRun(context.Background(), c, "default", "phase/ph-a", false, true /* dryRun */, "", 0, out, io.Discard)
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

	err := cullRun(context.Background(), c, "default", "phase/ph-a", false, true, "", 0, io.Discard, io.Discard)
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
	err := cullRun(context.Background(), c, "default", "phase/ph-a", false, false, "", 0, out, io.Discard)
	if err != nil {
		t.Fatalf("cullRun on already-culled target should exit zero; got %v", err)
	}
	if !strings.Contains(strings.ToLower(out.String()), "already culled") {
		t.Errorf("expected an 'already culled' notice; got:\n%s", out.String())
	}
}

// --- Plan 62-06 Task 3 — RED tests for the marker patch, admission-error
// pass-through, and the bounded post-patch echo. ---

func TestCullForceAppliesCullMarkerViaMergeFrom(t *testing.T) {
	phA := cullFixturePhase("ph-a", "ms-alpha")
	phA.Spec.SharedContext = "existing-context" // unrelated field MergeFrom must preserve
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(phA).Build()

	out := &bytes.Buffer{}
	err := cullRun(context.Background(), c, "default", "phase/ph-a", true, false, "bad output already consumed", 0, out, io.Discard)
	if err != nil {
		t.Fatalf("cullRun --force: %v", err)
	}

	var got tidev1alpha3.Phase
	if gerr := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ph-a"}, &got); gerr != nil {
		t.Fatalf("get phase: %v", gerr)
	}
	if got.Spec.Culled == nil {
		t.Fatal("expected Spec.Culled to be set after --force")
	}
	if got.Spec.Culled.Reason != "bad output already consumed" {
		t.Errorf("Spec.Culled.Reason = %q, want the --reason value", got.Spec.Culled.Reason)
	}
	if got.Spec.Culled.RequestedAt.IsZero() {
		t.Error("Spec.Culled.RequestedAt should be set to now")
	}
	if got.Spec.SharedContext != "existing-context" {
		t.Errorf("MergeFrom must preserve unrelated fields; SharedContext = %q", got.Spec.SharedContext)
	}
}

func TestCullForceSurfacesAdmissionMessageVerbatim(t *testing.T) {
	phA := cullFixturePhase("ph-a", "ms-alpha")
	base := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(phA).Build()
	const admissionMsg = "admission webhook \"vphase.kb.io\" denied the request: cull marker is immutable once set"
	c := interceptor.NewClient(base, interceptor.Funcs{
		Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
			return errors.New(admissionMsg)
		},
	})

	err := cullRun(context.Background(), c, "default", "phase/ph-a", true, false, "", 0, io.Discard, io.Discard)
	if err == nil {
		t.Fatal("expected the injected admission error to surface")
	}
	if !strings.Contains(err.Error(), admissionMsg) {
		t.Errorf("expected the admission message verbatim, not paraphrased; got %q", err.Error())
	}
}

func TestCullWaitZeroSkipsPollAndExitsZero(t *testing.T) {
	phA := cullFixturePhase("ph-a", "ms-alpha")
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(phA).Build()

	var out, errOut bytes.Buffer
	err := cullRun(context.Background(), c, "default", "phase/ph-a", true, false, "", 0, &out, &errOut)
	if err != nil {
		t.Fatalf("--wait=0 should still exit zero; got %v", err)
	}
	combined := strings.ToLower(out.String() + errOut.String())
	if !strings.Contains(combined, "--wait=0") && !strings.Contains(combined, "skip") {
		t.Errorf("expected an explicit note that the post-patch echo was skipped; got out:\n%s\nerrOut:\n%s", out.String(), errOut.String())
	}
}

func TestCullForceEchoesAuthoritativeCulledSetOnceConverged(t *testing.T) {
	orig := cullPollInterval
	cullPollInterval = 5 * time.Millisecond
	t.Cleanup(func() { cullPollInterval = orig })

	phA := cullFixturePhase("ph-a", "ms-alpha")
	phA.Status.Phase = tidev1alpha3.LevelPhaseCulled // simulate the controller having already converged
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(phA).Build()

	out := &bytes.Buffer{}
	err := cullRun(context.Background(), c, "default", "phase/ph-a", true, false, "", 2*time.Second, out, io.Discard)
	if err != nil {
		t.Fatalf("cullRun --force with wait: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "ph-a") {
		t.Errorf("authoritative echo should mention ph-a; got:\n%s", got)
	}
	if strings.Contains(strings.ToLower(got), "still running") {
		t.Errorf("a converged echo should not claim the cascade is still running; got:\n%s", got)
	}
}

func TestStageCullFencesInspectionNotResourceVersion(t *testing.T) {
	for _, c := range []struct {
		name, during, want string
		times              int
		stale              func(*stageRevisionOptions)
	}{
		{name: "status moved after inspection and during the patch", during: "patch", times: 2},
		{name: "status write races the target reads", during: "get", times: 2},
		{name: "Project status write races the inventory read", during: "project", times: 3},
		{name: "Project replaced during the inventory read", during: "project-replaced", times: 2, want: "project changed during inventory read"},
		{name: "spec write races the spec patch", during: "spec", times: 2, want: "spec changed since inspection"},
		{name: "spec generation moved", want: "spec changed since inspection", stale: func(o *stageRevisionOptions) { o.Generation-- }},
	} {
		t.Run(c.name, func(t *testing.T) {
			api := newAdmittedStageAPI(t, stageChurnFuncs(c.during, c.times))
			inspected := api.inspection()
			if c.stale != nil {
				c.stale(&inspected)
			}
			if err := api.churn(t.Context(), api.Client); err != nil {
				t.Fatal(err)
			}
			api.armed = true
			err := cullStage(t.Context(), api, "fixture", "stage/left", inspected, true, false, "scope withdrawn", io.Discard)
			cull := api.current(t).Spec.Cull
			switch {
			case c.want == "" && (err != nil || cull == nil || cull.Target.PlanDigest != inspected.Digest):
				t.Fatalf("cull after status-only churn = %v, spec.cull %+v", err, cull)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want) || cull != nil):
				t.Fatalf("cull = %v, spec.cull %+v; want refusal naming %q", err, cull, c.want)
			}
		})
	}
}
