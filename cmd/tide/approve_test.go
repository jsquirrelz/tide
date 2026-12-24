/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
*/

// Tests for `tide approve`'s project-addressed forms: --system writes the
// canonical approve-system annotation on the named SystemExperiment, and a
// bare project name never approves anything by discovery.
package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// makeProject is a Project fixture with optional AwaitingApproval condition.
func makeProject(name string) *tidev1alpha3.Project {
	return &tidev1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: tidev1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			TargetRepo: "https://example.com/repo.git",
		},
		Status: tidev1alpha3.ProjectStatus{Phase: "Running"},
	}
}

// makeStageProject is makeProject with Stage topology.
func makeStageProject(name string) *tidev1alpha3.Project {
	p := makeProject(name)
	p.Spec.TopologyMode = tidev1alpha3.TopologyModeStages
	return p
}

func TestApproveProjectNotFound(t *testing.T) {
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).Build()
	err := approveRun(context.Background(), c, "default", "missing", "", nil)
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not-found error; got %v", err)
	}
}

// TestApproveRefusesLegacyProject asserts a Project of the removed fixed
// hierarchy is refused by name and receives no annotation.
func TestApproveRefusesLegacyProject(t *testing.T) {
	p := makeProject("legacy")
	p.Status.Phase = tidev1alpha3.LevelPhaseAwaitingApproval
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(p).Build()

	err := approveRun(context.Background(), c, "default", "legacy", "", nil)
	if err == nil || !strings.Contains(err.Error(), tidev1alpha3.ReasonLegacyTopologyUnsupported) {
		t.Fatalf("expected legacy-topology refusal; got %v", err)
	}
	var got tidev1alpha3.Project
	if err := c.Get(context.Background(), client.ObjectKeyFromObject(p), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Annotations) != 0 {
		t.Errorf("legacy Project must not be annotated; annotations=%v", got.Annotations)
	}
}

// ---------------------------------------------------------------------------
// Plan 55-03 additions: --system explicit-target approval for SystemExperiment
// ---------------------------------------------------------------------------

// makeSystemExperimentAwaiting builds a SystemExperiment fixture parked at
// Status.Phase="AwaitingApproval" for the given project.
func makeSystemExperimentAwaiting(name, projectName string) *tidev1alpha3.SystemExperiment {
	return &tidev1alpha3.SystemExperiment{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: tidev1alpha3.SystemExperimentSpec{
			ProjectRef:   projectName,
			CandidateRef: "cand-1",
			Baseline:     tidev1alpha3.BaselineSnapshot{Ref: "v1.0.9"},
		},
		Status: tidev1alpha3.SystemExperimentStatus{Phase: "AwaitingApproval"},
	}
}

// TestApproveSystemWritesAnnotation asserts the success path: --system
// against an AwaitingApproval experiment matching the project writes
// approve-system=true and prints a confirmation line naming the experiment.
func TestApproveSystemWritesAnnotation(t *testing.T) {
	p := makeProject("my-project")
	exp := makeSystemExperimentAwaiting("exp-1", "my-project")
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(p, exp).Build()

	var out bytes.Buffer
	if err := approveRun(context.Background(), c, "default", "my-project", "exp-1", &out); err != nil {
		t.Fatalf("approveRun --system: %v", err)
	}

	var got tidev1alpha3.SystemExperiment
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "exp-1"}, &got); err != nil {
		t.Fatalf("get system experiment: %v", err)
	}
	if v := got.Annotations["tideproject.k8s/approve-system"]; v != "true" {
		t.Errorf("expected approve-system=true on SystemExperiment; got %q (annotations=%v)", v, got.Annotations)
	}
	if !strings.Contains(out.String(), "exp-1") {
		t.Errorf("expected success message naming the experiment; got %q", out.String())
	}
}

// TestApproveSystemWrongPhaseErrors asserts a non-AwaitingApproval experiment
// errors naming the actual phase, with no annotation written.
func TestApproveSystemWrongPhaseErrors(t *testing.T) {
	p := makeProject("my-project")
	exp := makeSystemExperimentAwaiting("exp-1", "my-project")
	exp.Status.Phase = "Pending"
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(p, exp).Build()

	err := approveRun(context.Background(), c, "default", "my-project", "exp-1", nil)
	if err == nil {
		t.Fatal("expected error for non-AwaitingApproval experiment; got nil")
	}
	if !strings.Contains(err.Error(), "Pending") {
		t.Errorf("expected error naming the actual phase 'Pending'; got: %q", err.Error())
	}

	var got tidev1alpha3.SystemExperiment
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "exp-1"}, &got); err != nil {
		t.Fatalf("get system experiment: %v", err)
	}
	if _, has := got.Annotations["tideproject.k8s/approve-system"]; has {
		t.Errorf("no annotation should be written on rejection; annotations=%v", got.Annotations)
	}
}

// TestApproveSystemWrongProjectErrors asserts Spec.ProjectRef mismatch errors
// naming both projects, with no annotation written.
func TestApproveSystemWrongProjectErrors(t *testing.T) {
	p := makeProject("my-project")
	exp := makeSystemExperimentAwaiting("exp-1", "other-project")
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(p, exp).Build()

	err := approveRun(context.Background(), c, "default", "my-project", "exp-1", nil)
	if err == nil {
		t.Fatal("expected error for cross-project experiment; got nil")
	}
	if !strings.Contains(err.Error(), "other-project") || !strings.Contains(err.Error(), "my-project") {
		t.Errorf("expected error naming both projects; got: %q", err.Error())
	}

	var got tidev1alpha3.SystemExperiment
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "exp-1"}, &got); err != nil {
		t.Fatalf("get system experiment: %v", err)
	}
	if _, has := got.Annotations["tideproject.k8s/approve-system"]; has {
		t.Errorf("no annotation should be written on rejection; annotations=%v", got.Annotations)
	}
}

// TestApproveSystemNotFoundErrors asserts a missing experiment produces a
// not-found error naming the experiment.
func TestApproveSystemNotFoundErrors(t *testing.T) {
	p := makeProject("my-project")
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(p).Build()

	err := approveRun(context.Background(), c, "default", "my-project", "missing-exp", nil)
	if err == nil {
		t.Fatal("expected not-found error; got nil")
	}
	if !strings.Contains(err.Error(), "missing-exp") {
		t.Errorf("expected error naming the missing experiment; got: %q", err.Error())
	}
}

// TestApproveNoDiscoveryOfSystemExperiment pins the explicit-only design
// (T-55-07): a plain `tide approve myproj` with a parked SystemExperiment
// must NOT discover/approve the experiment — the Stage candidate listing
// fires instead and approves nothing.
func TestApproveNoDiscoveryOfSystemExperiment(t *testing.T) {
	p := makeStageProject("my-project")
	exp := makeSystemExperimentAwaiting("exp-1", "my-project")
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(p, exp).Build()

	err := approveRun(context.Background(), c, "default", "my-project", "", nil)
	if err == nil {
		t.Fatal("expected the explicit-Stage-target error; got nil (SystemExperiment must never be discovered)")
	}
	if !strings.Contains(err.Error(), "explicit stage/name") {
		t.Errorf("expected the Stage candidate error; got: %q", err.Error())
	}

	var got tidev1alpha3.SystemExperiment
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "exp-1"}, &got); err != nil {
		t.Fatalf("get system experiment: %v", err)
	}
	if _, has := got.Annotations["tideproject.k8s/approve-system"]; has {
		t.Errorf("SystemExperiment must never be auto-approved via discovery; annotations=%v", got.Annotations)
	}
}

// TestApproveCmdRegistersSystemFlag pins the cobra flag registration itself
// (acceptance criterion: --help output includes the --system flag).
func TestApproveCmdRegistersSystemFlag(t *testing.T) {
	cmd := newApproveCmd()
	f := cmd.Flags().Lookup("system")
	if f == nil {
		t.Fatal("expected --system flag to be registered on `tide approve`")
	}
	if !strings.Contains(f.Usage, "SystemExperiment") {
		t.Errorf("expected --system flag usage to mention SystemExperiment; got %q", f.Usage)
	}
}
