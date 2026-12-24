/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
*/

// Tests for `tide resume`'s project-addressed forms: --system writes the
// one-shot resume-system annotation on the named SystemExperiment, and a bare
// project name resumes nothing.
package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func TestResumeProjectNotFound(t *testing.T) {
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).Build()
	err := resumeRun(context.Background(), c, "default", "missing", "", nil)
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not-found error; got %v", err)
	}
}

// TestResumeStageProjectRequiresExactTarget asserts a bare Stage Project name
// points at the exact verification target and mutates nothing.
func TestResumeStageProjectRequiresExactTarget(t *testing.T) {
	p := makeStageProject("my-project")
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(p).Build()

	err := resumeRun(context.Background(), c, "default", "my-project", "", nil)
	if err == nil || !strings.Contains(err.Error(), "tide watch my-project") {
		t.Fatalf("expected the exact-target error; got %v", err)
	}
	var got tidev1alpha3.Project
	if err := c.Get(context.Background(), client.ObjectKeyFromObject(p), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Annotations) != 0 {
		t.Errorf("Stage Project must not be annotated; annotations=%v", got.Annotations)
	}
}

// TestResumeRefusesLegacyProject asserts a Project of the removed fixed
// hierarchy is refused by name and keeps its annotations untouched.
func TestResumeRefusesLegacyProject(t *testing.T) {
	p := makeProject("legacy")
	p.Annotations = map[string]string{"tideproject.k8s/reject": "halted"}
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(p).Build()

	err := resumeRun(context.Background(), c, "default", "legacy", "", nil)
	if err == nil || !strings.Contains(err.Error(), tidev1alpha3.ReasonLegacyTopologyUnsupported) {
		t.Fatalf("expected legacy-topology refusal; got %v", err)
	}
	var got tidev1alpha3.Project
	if err := c.Get(context.Background(), client.ObjectKeyFromObject(p), &got); err != nil {
		t.Fatal(err)
	}
	if got.Annotations["tideproject.k8s/reject"] != "halted" {
		t.Errorf("legacy Project must not be mutated; annotations=%v", got.Annotations)
	}
}

// ---------------------------------------------------------------------------
// Plan 55-08 hazard-fix: --system explicit-target resume for a sticky
// ConditionEvalBudgetHalt on a SystemExperiment. Mirrors approve_test.go's
// --system suite shape (approveSystem's own tests).
// ---------------------------------------------------------------------------

// makeSystemExperimentHalted builds a SystemExperiment fixture carrying
// ConditionEvalBudgetHalt=True for the given project.
func makeSystemExperimentHalted(name, projectName string) *tidev1alpha3.SystemExperiment {
	exp := &tidev1alpha3.SystemExperiment{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: tidev1alpha3.SystemExperimentSpec{
			ProjectRef:   projectName,
			CandidateRef: "cand-1",
			Baseline:     tidev1alpha3.BaselineSnapshot{Ref: "v1.0.9"},
		},
	}
	meta.SetStatusCondition(&exp.Status.Conditions, metav1.Condition{
		Type:               tidev1alpha3.ConditionEvalBudgetHalt,
		Status:             metav1.ConditionTrue,
		Reason:             tidev1alpha3.ReasonEvalBudgetExceeded,
		LastTransitionTime: metav1.Now(),
	})
	return exp
}

// TestResumeSystemWritesAnnotation asserts the success path: --system
// against a halted experiment matching the project writes
// resume-system=true and prints a confirmation line naming the experiment.
func TestResumeSystemWritesAnnotation(t *testing.T) {
	p := makeProject("my-project")
	exp := makeSystemExperimentHalted("exp-1", "my-project")
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(p, exp).Build()

	var out bytes.Buffer
	if err := resumeRun(context.Background(), c, "default", "my-project", "exp-1", &out); err != nil {
		t.Fatalf("resumeRun --system: %v", err)
	}

	var got tidev1alpha3.SystemExperiment
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "exp-1"}, &got); err != nil {
		t.Fatalf("get system experiment: %v", err)
	}
	if v := got.Annotations["tideproject.k8s/resume-system"]; v != "true" {
		t.Errorf("expected resume-system=true on SystemExperiment; got %q (annotations=%v)", v, got.Annotations)
	}
	if !strings.Contains(out.String(), "exp-1") {
		t.Errorf("expected success message naming the experiment; got %q", out.String())
	}
}

// TestResumeSystemNotHaltedErrors asserts a non-halted experiment errors
// naming the actual phase, with no annotation written — resume has nothing
// to do on an experiment that never tripped the eval-budget gate.
func TestResumeSystemNotHaltedErrors(t *testing.T) {
	p := makeProject("my-project")
	exp := makeSystemExperimentHalted("exp-1", "my-project")
	exp.Status.Conditions = nil // never halted
	exp.Status.Phase = "Running"
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(p, exp).Build()

	err := resumeRun(context.Background(), c, "default", "my-project", "exp-1", nil)
	if err == nil {
		t.Fatal("expected error for a non-halted experiment; got nil")
	}
	if !strings.Contains(err.Error(), "not halted") {
		t.Errorf("expected error naming 'not halted'; got: %q", err.Error())
	}

	var got tidev1alpha3.SystemExperiment
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "exp-1"}, &got); err != nil {
		t.Fatalf("get system experiment: %v", err)
	}
	if _, has := got.Annotations["tideproject.k8s/resume-system"]; has {
		t.Errorf("no annotation should be written on rejection; annotations=%v", got.Annotations)
	}
}

// TestResumeSystemWrongProjectErrors asserts Spec.ProjectRef mismatch errors
// naming both projects, with no annotation written.
func TestResumeSystemWrongProjectErrors(t *testing.T) {
	p := makeProject("my-project")
	exp := makeSystemExperimentHalted("exp-1", "other-project")
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(p, exp).Build()

	err := resumeRun(context.Background(), c, "default", "my-project", "exp-1", nil)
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
	if _, has := got.Annotations["tideproject.k8s/resume-system"]; has {
		t.Errorf("no annotation should be written on rejection; annotations=%v", got.Annotations)
	}
}

// TestResumeSystemNotFoundErrors asserts a missing experiment produces a
// not-found error naming the experiment.
func TestResumeSystemNotFoundErrors(t *testing.T) {
	p := makeProject("my-project")
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(p).Build()

	err := resumeRun(context.Background(), c, "default", "my-project", "missing-exp", nil)
	if err == nil {
		t.Fatal("expected not-found error; got nil")
	}
	if !strings.Contains(err.Error(), "missing-exp") {
		t.Errorf("expected error naming the missing experiment; got: %q", err.Error())
	}
}

// TestResumeCmdRegistersSystemFlag pins the cobra flag registration itself
// (acceptance criterion: --help output includes the --system flag).
func TestResumeCmdRegistersSystemFlag(t *testing.T) {
	cmd := newResumeCmd()
	f := cmd.Flags().Lookup("system")
	if f == nil {
		t.Fatal("expected --system flag to be registered on `tide resume`")
	}
	if !strings.Contains(f.Usage, "SystemExperiment") {
		t.Errorf("expected --system flag usage to mention SystemExperiment; got %q", f.Usage)
	}
}

// A billing hold is released only for the exact Project incarnation named by
// the halt message, and only while it holds. Release stamps the resume time
// the controller fences older billing evidence with.
func TestResumeBillingReleasesExactProject(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name, uid string
		halted    bool
		wantErr   string
	}{
		{name: "released", uid: "project-uid", halted: true},
		{name: "replaced Project", uid: "other-uid", halted: true, wantErr: "is not incarnation other-uid"},
		{name: "not halted", uid: "project-uid", wantErr: "not halted on billing"},
		{name: "missing UID", halted: true, wantErr: "--project-uid"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := makeStageProject("my-project")
			p.UID = "project-uid"
			if c.halted {
				meta.SetStatusCondition(&p.Status.Conditions, metav1.Condition{Type: tidev1alpha3.ConditionBillingHalt, Status: metav1.ConditionTrue, Reason: tidev1alpha3.ReasonCreditBalanceTooLow, Message: "held"})
			}
			cl := fake.NewClientBuilder().WithScheme(testScheme(t)).WithStatusSubresource(p).WithObjects(p).Build()
			var out bytes.Buffer
			err := resumeBilling(context.Background(), cl, "default", "my-project", c.uid, now, &out)
			var got tidev1alpha3.Project
			if getErr := cl.Get(context.Background(), client.ObjectKeyFromObject(p), &got); getErr != nil {
				t.Fatal(getErr)
			}
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("expected error containing %q; got %v", c.wantErr, err)
				}
				if _, stamped := got.Annotations[tidev1alpha3.AnnotationBillingResumedAt]; stamped {
					t.Fatal("a refused resume stamped the Project")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.Annotations[tidev1alpha3.AnnotationBillingResumedAt] != now.Format(time.RFC3339) {
				t.Fatalf("resume time = %q", got.Annotations[tidev1alpha3.AnnotationBillingResumedAt])
			}
			halt := meta.FindStatusCondition(got.Status.Conditions, tidev1alpha3.ConditionBillingHalt)
			if halt == nil || halt.Status != metav1.ConditionFalse || halt.Reason != tidev1alpha3.ReasonBillingResumed {
				t.Fatalf("billing hold not released: %+v", halt)
			}
		})
	}
}
