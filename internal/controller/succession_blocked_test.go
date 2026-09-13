/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// controllerTrue backs the Controller-true ownerRef predicate the helper
// matches on; a bare new(bool) would be false and silently disown the child.
var controllerTrue = true

func successionScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	return s
}

// A terminally Failed child parks its parent forever: succession only accepts
// Succeeded or Culled, and planner-level failures raise no FailureHalt
// (setFailureHaltIfNeeded is Task-scoped). The stall itself is intended —
// `tide resume --retry-failed` is the recovery — but before this condition the
// only trace was a V(1) log line, so a run that could never progress looked
// exactly like one that was still working.
func TestSuccessionBlockedSurfacesFailedChildren(t *testing.T) {
	ctx := context.Background()
	scheme := successionScheme(t)
	ms := &tideprojectv1alpha3.Milestone{ObjectMeta: metav1.ObjectMeta{
		Name: "ms", Namespace: "fixture", UID: "ms-uid"}}
	child := func(name, phase string, owned bool) *tideprojectv1alpha3.Phase {
		ph := &tideprojectv1alpha3.Phase{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "fixture"}}
		ph.Status.Phase = phase
		if owned {
			ph.OwnerReferences = []metav1.OwnerReference{{
				APIVersion: tideprojectv1alpha3.GroupVersion.String(), Kind: "Milestone",
				Name: ms.Name, UID: ms.UID, Controller: &controllerTrue}}
		}
		return ph
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(
		ms,
		child("ph-failed", tideprojectv1alpha3.LevelPhaseFailed, true),
		child("ph-running", tideprojectv1alpha3.LevelPhaseRunning, true),
		// Another Milestone's Failed Phase must never be attributed here.
		child("ph-other-owner", tideprojectv1alpha3.LevelPhaseFailed, false),
	).WithStatusSubresource(ms).Build()

	if err := setSuccessionBlockedIfNeeded(ctx, c, ms, &ms.Status.Conditions,
		"Phase", &tideprojectv1alpha3.PhaseList{}); err != nil {
		t.Fatalf("stamp: %v", err)
	}

	var got tideprojectv1alpha3.Milestone
	if err := c.Get(ctx, client.ObjectKeyFromObject(ms), &got); err != nil {
		t.Fatal(err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionSuccessionBlocked)
	if cond == nil || cond.Status != metav1.ConditionTrue || cond.Reason != tideprojectv1alpha3.ReasonChildFailed {
		t.Fatalf("want SuccessionBlocked=True/ChildFailed, got %+v", cond)
	}
	if !strings.Contains(cond.Message, "ph-failed") {
		t.Errorf("message must name the failed child: %q", cond.Message)
	}
	if strings.Contains(cond.Message, "ph-other-owner") {
		t.Errorf("another parent's failed child was attributed here: %q", cond.Message)
	}
	if !strings.Contains(cond.Message, "tide resume --retry-failed") {
		t.Errorf("message must name the recovery verb: %q", cond.Message)
	}

	// The level's own phase is untouched — this is a diagnostic, never a terminal.
	if got.Status.Phase != "" {
		t.Errorf("succession signal must not change the phase; got %q", got.Status.Phase)
	}
}

// The deferral arm requeues every 5 seconds, so an unconditional write would
// be a status-churn generator. Writes must happen only on an actual change,
// and a level that was never blocked and still is not must produce no write.
func TestSuccessionBlockedDoesNotChurn(t *testing.T) {
	ctx := context.Background()
	scheme := successionScheme(t)
	ms := &tideprojectv1alpha3.Milestone{ObjectMeta: metav1.ObjectMeta{
		Name: "ms", Namespace: "fixture", UID: "ms-uid"}}
	failed := &tideprojectv1alpha3.Phase{ObjectMeta: metav1.ObjectMeta{
		Name: "ph-failed", Namespace: "fixture",
		OwnerReferences: []metav1.OwnerReference{{
			APIVersion: tideprojectv1alpha3.GroupVersion.String(), Kind: "Milestone",
			Name: ms.Name, UID: ms.UID, Controller: &controllerTrue}}}}
	failed.Status.Phase = tideprojectv1alpha3.LevelPhaseFailed

	base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(ms, failed).
		WithStatusSubresource(ms).Build()
	writes := 0
	c := interceptor.NewClient(base, interceptor.Funcs{
		SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
			writes++
			return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
		},
	})

	stamp := func() {
		if err := setSuccessionBlockedIfNeeded(ctx, c, ms, &ms.Status.Conditions,
			"Phase", &tideprojectv1alpha3.PhaseList{}); err != nil {
			t.Fatalf("stamp: %v", err)
		}
	}
	stamp()
	if writes != 1 {
		t.Fatalf("first stamp writes = %d, want 1", writes)
	}
	for range 4 {
		stamp()
	}
	if writes != 1 {
		t.Errorf("unchanged condition re-written %d times — the 5s deferral arm would churn status forever", writes)
	}

	// A never-blocked level produces no write at all.
	clean := &tideprojectv1alpha3.Milestone{ObjectMeta: metav1.ObjectMeta{
		Name: "clean", Namespace: "fixture", UID: "clean-uid"}}
	cleanBase := fake.NewClientBuilder().WithScheme(scheme).WithObjects(clean).
		WithStatusSubresource(clean).Build()
	cleanWrites := 0
	cc := interceptor.NewClient(cleanBase, interceptor.Funcs{
		SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
			cleanWrites++
			return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
		},
	})
	if err := setSuccessionBlockedIfNeeded(ctx, cc, clean, &clean.Status.Conditions,
		"Phase", &tideprojectv1alpha3.PhaseList{}); err != nil {
		t.Fatalf("clean stamp: %v", err)
	}
	if cleanWrites != 0 {
		t.Errorf("a never-blocked level wrote %d times; want 0", cleanWrites)
	}
}

// Once the operator runs `tide resume --retry-failed` the children leave
// Failed, and the signal must clear itself rather than stick.
func TestSuccessionBlockedClearsAfterRecovery(t *testing.T) {
	ctx := context.Background()
	scheme := successionScheme(t)
	ms := &tideprojectv1alpha3.Milestone{ObjectMeta: metav1.ObjectMeta{
		Name: "ms", Namespace: "fixture", UID: "ms-uid"}}
	ph := &tideprojectv1alpha3.Phase{ObjectMeta: metav1.ObjectMeta{
		Name: "ph", Namespace: "fixture",
		OwnerReferences: []metav1.OwnerReference{{
			APIVersion: tideprojectv1alpha3.GroupVersion.String(), Kind: "Milestone",
			Name: ms.Name, UID: ms.UID, Controller: &controllerTrue}}}}
	ph.Status.Phase = tideprojectv1alpha3.LevelPhaseFailed
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(ms, ph).
		WithStatusSubresource(ms, ph).Build()

	mustStamp := func() {
		if err := setSuccessionBlockedIfNeeded(ctx, c, ms, &ms.Status.Conditions,
			"Phase", &tideprojectv1alpha3.PhaseList{}); err != nil {
			t.Fatalf("stamp: %v", err)
		}
	}
	mustStamp()

	// Simulate the retry-failed reset.
	ph.Status.Phase = ""
	if err := c.Status().Update(ctx, ph); err != nil {
		t.Fatal(err)
	}
	mustStamp()

	var got tideprojectv1alpha3.Milestone
	if err := c.Get(ctx, client.ObjectKeyFromObject(ms), &got); err != nil {
		t.Fatal(err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionSuccessionBlocked)
	if cond == nil || cond.Status != metav1.ConditionFalse {
		t.Fatalf("want SuccessionBlocked cleared to False after recovery, got %+v", cond)
	}
}

// A wide fan-out must not push the parent's status toward etcd's ceiling.
func TestSuccessionBlockedMessageIsBounded(t *testing.T) {
	many := make([]string, 0, 40)
	for i := range 40 {
		many = append(many, fmt.Sprintf("child-%02d", i))
	}
	cond := successionBlockedCondition("Task", many)
	if !strings.Contains(cond.Message, "+35 more") {
		t.Errorf("message must truncate a wide fan-out: %q", cond.Message)
	}
	if strings.Contains(cond.Message, "child-39") {
		t.Errorf("message named a truncated child: %q", cond.Message)
	}
	if !strings.Contains(cond.Message, "40 Task child(ren)") {
		t.Errorf("message must report the true total: %q", cond.Message)
	}
}
