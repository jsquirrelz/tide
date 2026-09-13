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

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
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
	if err := batchv1.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	return s
}

// reporterJob builds a reporter Job for parentUID at the given attempt, in one
// of the three states the succession arm has to tell apart.
func reporterJob(parentUID types.UID, attempt int, state string) *batchv1.Job {
	job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{
		Name: ReporterJobNameFor(parentUID, attempt), Namespace: "fixture"}}
	switch state {
	case "failed":
		job.Status.Conditions = []batchv1.JobCondition{
			{Type: batchv1.JobFailed, Status: corev1.ConditionTrue}}
	case "succeeded":
		job.Status.Conditions = []batchv1.JobCondition{
			{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
	}
	return job
}

// A reporter Job that Failed means the children it was materializing will never
// appear, so the parent sits on `observed < expected` forever. Unlike a Failed
// child — which at least shows up in a `kubectl get` — this left NOTHING to see
// at the level: no condition, no terminal, a V(1) log. The tidepool path already
// treats a failed materializing reporter as a first-class outcome
// (carryFailedEmpty); the four ordinary succession arms did not.
func TestSuccessionBlockedSurfacesFailedReporterJob(t *testing.T) {
	ctx := context.Background()
	scheme := successionScheme(t)
	ms := &tideprojectv1alpha3.Milestone{ObjectMeta: metav1.ObjectMeta{
		Name: "ms", Namespace: "fixture", UID: "ms-uid"}}

	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(
		ms,
		reporterJob(ms.UID, 1, "failed"),
		// Another parent's failed reporter must never be attributed here.
		reporterJob("other-uid", 1, "failed"),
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
	if cond == nil || cond.Status != metav1.ConditionTrue ||
		cond.Reason != tideprojectv1alpha3.ReasonReporterFailed {
		t.Fatalf("want SuccessionBlocked=True/ReporterFailed, got %+v", cond)
	}
	if !strings.Contains(cond.Message, ReporterJobNameFor(ms.UID, 1)) {
		t.Errorf("message must name the failed reporter Job: %q", cond.Message)
	}
	if strings.Contains(cond.Message, ReporterJobNameFor("other-uid", 1)) {
		t.Errorf("another parent's failed reporter was attributed here: %q", cond.Message)
	}
	if got.Status.Phase != "" {
		t.Errorf("succession signal must not change the phase; got %q", got.Status.Phase)
	}
}

// A failed attempt followed by a live retry is progress, not a block — the
// re-planned reporter is still materializing. Reporting blocked here would cry
// wolf on every ordinary re-plan.
func TestSuccessionBlockedIgnoresFailedReporterWithLiveRetry(t *testing.T) {
	ctx := context.Background()
	scheme := successionScheme(t)
	ms := &tideprojectv1alpha3.Milestone{ObjectMeta: metav1.ObjectMeta{
		Name: "ms", Namespace: "fixture", UID: "ms-uid"}}

	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(
		ms,
		reporterJob(ms.UID, 1, "failed"),
		reporterJob(ms.UID, 2, "active"),
	).WithStatusSubresource(ms).Build()

	if err := setSuccessionBlockedIfNeeded(ctx, c, ms, &ms.Status.Conditions,
		"Phase", &tideprojectv1alpha3.PhaseList{}); err != nil {
		t.Fatalf("stamp: %v", err)
	}

	var got tideprojectv1alpha3.Milestone
	if err := c.Get(ctx, client.ObjectKeyFromObject(ms), &got); err != nil {
		t.Fatal(err)
	}
	if cond := meta.FindStatusCondition(got.Status.Conditions,
		tideprojectv1alpha3.ConditionSuccessionBlocked); cond != nil &&
		cond.Status == metav1.ConditionTrue {
		t.Fatalf("a live reporter retry must not read as blocked: %+v", cond)
	}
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

// F-85 wired this signal at Milestone, Phase and Project but not Plan, so the
// one level whose children are the billable Tasks was the only level that could
// stall on `observed < expected` with nothing to see. Drives the real arm rather
// than the helper, so it fails if the call site is dropped.
func TestPlanSuccessionBlockedSurfacesDeadReporter(t *testing.T) {
	ctx := context.Background()
	scheme := successionScheme(t)
	plan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "plan", Namespace: "fixture", UID: "plan-uid"},
		Status:     tideprojectv1alpha3.PlanStatus{Phase: tideprojectv1alpha3.LevelPhaseRunning}}

	c := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(plan, reporterJob(plan.UID, 1, "failed")).
		WithStatusSubresource(plan).
		WithIndex(&tideprojectv1alpha3.Task{}, taskPlanRefIndexKey, func(obj client.Object) []string {
			return []string{obj.(*tideprojectv1alpha3.Task).Spec.PlanRef}
		}).Build()

	reader := newMapEnvReader()
	// The envelope promised two Tasks; the reporter that would have created
	// them is dead, so observed stays 0 forever.
	reader.SetOut(string(plan.UID), pkgdispatch.EnvelopeOut{
		TaskUID: string(plan.UID), ChildCount: 2})

	r := &PlanReconciler{Client: c, Scheme: scheme,
		Deps: PlannerReconcilerDeps{EnvReader: reader}}
	if err := c.Get(ctx, client.ObjectKeyFromObject(plan), plan); err != nil {
		t.Fatal(err)
	}
	res, err := r.handlePlannerJobCompletion(ctx, plan, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.RequeueAfter == 0 {
		t.Fatalf("the shortfall arm must still park the Plan, got %+v", res)
	}

	var got tideprojectv1alpha3.Plan
	if err := c.Get(ctx, client.ObjectKeyFromObject(plan), &got); err != nil {
		t.Fatal(err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionSuccessionBlocked)
	if cond == nil || cond.Status != metav1.ConditionTrue ||
		cond.Reason != tideprojectv1alpha3.ReasonReporterFailed {
		t.Fatalf("Plan must surface a dead reporter like the other three levels, got %+v", cond)
	}
	if got.Status.Phase != tideprojectv1alpha3.LevelPhaseRunning {
		t.Errorf("the signal must not change the phase; got %q", got.Status.Phase)
	}
}

// A wide fan-out must not push the parent's status toward etcd's ceiling.
func TestSuccessionBlockedMessageIsBounded(t *testing.T) {
	many := make([]string, 0, 40)
	for i := range 40 {
		many = append(many, fmt.Sprintf("child-%02d", i))
	}
	cond := successionBlockedCondition("Task", many, nil)
	if !strings.Contains(cond.Message, "+35 more") {
		t.Errorf("message must truncate a wide fan-out: %q", cond.Message)
	}
	if strings.Contains(cond.Message, "child-39") {
		t.Errorf("message named a truncated child: %q", cond.Message)
	}
	if !strings.Contains(cond.Message, "40 Task child(ren)") {
		t.Errorf("message must report the true total: %q", cond.Message)
	}

	// The reporter arm shares the same bound.
	reporters := successionBlockedCondition("Task", nil, many)
	if !strings.Contains(reporters.Message, "+35 more") {
		t.Errorf("reporter message must truncate too: %q", reporters.Message)
	}

	// A failed child outranks a dead reporter: it is the more specific finding
	// and carries the verb that resets Failed levels.
	both := successionBlockedCondition("Task", []string{"child-0"}, []string{"tide-reporter-x"})
	if both.Reason != tideprojectv1alpha3.ReasonChildFailed {
		t.Errorf("a failed child must outrank a dead reporter, got %q", both.Reason)
	}
}
