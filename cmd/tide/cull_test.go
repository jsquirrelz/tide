/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
*/

// Tests for `tide cull task/<name>`: the force gate, the dry-run preview,
// the marker patch, and the refusal of a Task of the removed fixed hierarchy.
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

func cullFixtureTask(name string) *tidev1alpha3.Task {
	return &tidev1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: tidev1alpha3.TaskSpec{
			StageRef:     &tidev1alpha3.TaskStageRef{Name: "st-a", UID: "stage-uid", Revision: 2},
			ProjectRef:   &tidev1alpha3.ScopeRef{Kind: "Project", Name: "cull-proj", UID: "project-uid"},
			FilesTouched: []string{"a"}, PromptPath: "p", DeclaredOutputPaths: []string{"a"},
		},
	}
}

func getCullTask(t *testing.T, c client.Client, name string) *tidev1alpha3.Task {
	t.Helper()
	var got tidev1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: name}, &got); err != nil {
		t.Fatalf("get task: %v", err)
	}
	return &got
}

func TestCullRefusesWithoutForce(t *testing.T) {
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(cullFixtureTask("tk-a")).Build()

	err := cullRun(context.Background(), c, "default", "task/tk-a", false, false, "", io.Discard, io.Discard)
	if err == nil {
		t.Fatal("expected refusal error without --force")
	}
	if !strings.Contains(err.Error(), "--force") {
		t.Errorf("refusal message should mention --force; got %q", err.Error())
	}
	if getCullTask(t, c, "tk-a").Spec.Culled != nil {
		t.Error("task must not be mutated when --force is absent")
	}
}

func TestCullDryRunMutatesNothingEvenWithForce(t *testing.T) {
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(cullFixtureTask("tk-a")).Build()

	out := &bytes.Buffer{}
	err := cullRun(context.Background(), c, "default", "task/tk-a", true /* force */, true /* dryRun */, "", out, io.Discard)
	if err != nil {
		t.Fatalf("cullRun dry-run: %v", err)
	}
	if !strings.Contains(out.String(), "Stage st-a revision 2") {
		t.Errorf("preview should name the owning Stage revision; got:\n%s", out.String())
	}
	if getCullTask(t, c, "tk-a").Spec.Culled != nil {
		t.Error("--dry-run must never mutate, even with --force")
	}
}

func TestCullRefusesLegacyTask(t *testing.T) {
	tk := cullFixtureTask("tk-legacy")
	tk.Spec.StageRef = nil
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(tk).Build()

	err := cullRun(context.Background(), c, "default", "task/tk-legacy", true, false, "", io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), tidev1alpha3.ReasonLegacyTopologyUnsupported) {
		t.Fatalf("expected legacy-topology refusal; got %v", err)
	}
	if getCullTask(t, c, "tk-legacy").Spec.Culled != nil {
		t.Error("legacy task must not be mutated")
	}
}

func TestCullRefusesRemovedKinds(t *testing.T) {
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).Build()
	for _, target := range []string{"phase/ph-a", "milestone/ms-a", "plan/pl-a", "project/p"} {
		if err := cullRun(context.Background(), c, "default", target, true, false, "", io.Discard, io.Discard); err == nil {
			t.Errorf("cull %s: expected refusal", target)
		}
	}
}

func TestCullAlreadyCulledIsNoOp(t *testing.T) {
	tk := cullFixtureTask("tk-a")
	tk.Spec.Culled = &tidev1alpha3.CullMarker{RequestedAt: metav1.Now()}
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(tk).Build()

	out := &bytes.Buffer{}
	err := cullRun(context.Background(), c, "default", "task/tk-a", false, false, "", out, io.Discard)
	if err != nil {
		t.Fatalf("cullRun on already-culled target should exit zero; got %v", err)
	}
	if !strings.Contains(strings.ToLower(out.String()), "already culled") {
		t.Errorf("expected an 'already culled' notice; got:\n%s", out.String())
	}
}

func TestCullForceAppliesCullMarkerViaMergeFrom(t *testing.T) {
	tk := cullFixtureTask("tk-a")
	tk.Spec.SharedContext = "existing-context" // unrelated field MergeFrom must preserve
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(tk).Build()

	var errOut bytes.Buffer
	err := cullRun(context.Background(), c, "default", "task/tk-a", true, false, "bad output already consumed", io.Discard, &errOut)
	if err != nil {
		t.Fatalf("cullRun --force: %v", err)
	}

	got := getCullTask(t, c, "tk-a")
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
	if !strings.Contains(errOut.String(), "cull marker set on task/tk-a") {
		t.Errorf("expected the confirmation banner on errOut; got %q", errOut.String())
	}
}

func TestCullForceSurfacesAdmissionMessageVerbatim(t *testing.T) {
	base := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(cullFixtureTask("tk-a")).Build()
	const admissionMsg = "admission webhook \"vtask.kb.io\" denied the request: cull marker is immutable once set"
	c := interceptor.NewClient(base, interceptor.Funcs{
		Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
			return errors.New(admissionMsg)
		},
	})

	err := cullRun(context.Background(), c, "default", "task/tk-a", true, false, "", io.Discard, io.Discard)
	if err == nil {
		t.Fatal("expected the injected admission error to surface")
	}
	if !strings.Contains(err.Error(), admissionMsg) {
		t.Errorf("expected the admission message verbatim, not paraphrased; got %q", err.Error())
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
		{name: "status write races every target read", during: "get", times: 100, want: "selected Stage changed while its branch was read; retry"},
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
