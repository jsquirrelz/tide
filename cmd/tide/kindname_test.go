/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
*/

// Plan 62-06 Task 1 — RED tests for ParseKindName/GetNode, the shared
// WR-07-hardened <kind>/<name> CLI addressing parser D-09 mandates. The
// rejection table IS the security control: every malformed or out-of-scope
// target must be refused locally, before any apiserver call.
package main

import (
	"context"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func TestParseKindName(t *testing.T) {
	cases := []struct {
		name      string
		arg       string
		allowed   []string
		wantKind  string
		wantName  string
		wantErr   bool
		errSubstr string
	}{
		{
			name: "valid phase target", arg: "phase/23-foo",
			wantKind: "phase", wantName: "23-foo",
		},
		{
			name: "reject uppercase kind - no case folding", arg: "Phase/23-foo",
			wantErr: true, errSubstr: "<kind>/<name>",
		},
		{
			name: "reject missing slash", arg: "phase",
			wantErr: true, errSubstr: "<kind>/<name>",
		},
		{
			name: "reject trailing slash empty name", arg: "phase/",
			wantErr: true, errSubstr: "<kind>/<name>",
		},
		{
			name: "reject leading slash missing kind", arg: "/23-foo",
			wantErr: true, errSubstr: "<kind>/<name>",
		},
		{
			name: "reject double slash extra segment", arg: "phase/a/b",
			wantErr: true, errSubstr: "<kind>/<name>",
		},
		{
			name: "reject unknown kind names the allowed vocabulary", arg: "widget/x",
			wantErr: true, errSubstr: "allowed kinds",
		},
		{
			name: "reject uppercase name - DNS-1123", arg: "phase/UPPER",
			wantErr: true, errSubstr: "DNS-1123",
		},
		{
			name: "reject leading-hyphen name - DNS-1123", arg: "phase/-lead",
			wantErr: true, errSubstr: "DNS-1123",
		},
		{
			name: "reject trailing-hyphen name - DNS-1123", arg: "phase/trail-",
			wantErr: true, errSubstr: "DNS-1123",
		},
		{
			name: "reject 254-char name - DNS-1123 length", arg: "phase/" + strings.Repeat("a", 254),
			wantErr: true, errSubstr: "DNS-1123",
		},
		{
			// IN-07: K8s object names are DNS-1123 SUBDOMAINS, so a dotted CR
			// name the apiserver accepts must not be rejected client-side —
			// local validation must never be stricter than the server it is
			// anticipating, or the object becomes unaddressable by every verb
			// sharing this helper.
			name: "accept dotted name - DNS-1123 subdomain, not label", arg: "phase/v1.2-cleanup",
			wantKind: "phase", wantName: "v1.2-cleanup",
		},
		{
			name: "reject leading-dot name - still not a valid subdomain", arg: "phase/.leading",
			wantErr: true, errSubstr: "DNS-1123",
		},
		{
			name: "reject kind excluded from this verb's allow-list", arg: "task/t1",
			allowed: []string{"milestone", "phase", "plan"},
			wantErr: true, errSubstr: "allowed kinds",
		},
		{
			name: "kind allowed for this verb parses normally", arg: "plan/p1",
			allowed:  []string{"milestone", "phase", "plan"},
			wantKind: "plan", wantName: "p1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseKindName(tc.arg, tc.allowed...)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseKindName(%q): expected error, got nil", tc.arg)
				}
				if tc.errSubstr != "" && !strings.Contains(err.Error(), tc.errSubstr) {
					t.Errorf("ParseKindName(%q): error = %q, want substring %q", tc.arg, err.Error(), tc.errSubstr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseKindName(%q): unexpected error: %v", tc.arg, err)
			}
			if got.Kind != tc.wantKind || got.Name != tc.wantName {
				t.Errorf("ParseKindName(%q) = %+v, want Kind=%q Name=%q", tc.arg, got, tc.wantKind, tc.wantName)
			}
		})
	}
}

func TestGetNodeReturnsTypedObjectPerKind(t *testing.T) {
	ns := "default"
	ms := &tidev1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{Name: "ms-alpha", Namespace: ns},
		Spec:       tidev1alpha3.MilestoneSpec{ProjectRef: "proj-1"},
	}
	ph := &tidev1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "ph-1", Namespace: ns},
		Spec:       tidev1alpha3.PhaseSpec{MilestoneRef: "ms-alpha"},
	}
	pl := &tidev1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "pl-1", Namespace: ns},
		Spec:       tidev1alpha3.PlanSpec{PhaseRef: "ph-1"},
	}
	tk := &tidev1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "tk-1", Namespace: ns},
		Spec: tidev1alpha3.TaskSpec{
			PlanRef: "pl-1", FilesTouched: []string{"a"}, PromptPath: "p",
			DeclaredOutputPaths: []string{"a"},
		},
	}
	pj := makeProject("proj-1")

	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(ms, ph, pl, tk, pj).Build()

	cases := []struct{ kind, name string }{
		{"milestone", "ms-alpha"},
		{"phase", "ph-1"},
		{"plan", "pl-1"},
		{"task", "tk-1"},
		{"project", "proj-1"},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			obj, err := GetNode(context.Background(), c, ns, KindName{Kind: tc.kind, Name: tc.name})
			if err != nil {
				t.Fatalf("GetNode(%s/%s): %v", tc.kind, tc.name, err)
			}
			if obj.GetName() != tc.name {
				t.Errorf("GetNode(%s/%s): got name %q", tc.kind, tc.name, obj.GetName())
			}
		})
	}
}

func TestGetNodeNotFoundIsFriendly(t *testing.T) {
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).Build()
	_, err := GetNode(context.Background(), c, "default", KindName{Kind: "phase", Name: "missing"})
	if err == nil {
		t.Fatal("expected not-found error")
	}
	if !strings.Contains(err.Error(), "not found in namespace") {
		t.Errorf("error should read friendly not-found; got %q", err.Error())
	}
	if apierrors.IsNotFound(err) {
		t.Error("GetNode should wrap NotFound into a plain error, not leak the raw apierror")
	}
}
