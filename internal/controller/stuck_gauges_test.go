/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

package controller

import (
	"context"
	"fmt"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/metrics"
)

func gaugeValue(t *testing.T, reason string) float64 {
	t.Helper()
	return testutil.ToFloat64(metrics.ProjectsBlocked.WithLabelValues(reason))
}

func projectWithCondition(name, condition, reason string) *tideprojectv1alpha3.Project {
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "fixture"}}
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
		Type: condition, Status: metav1.ConditionTrue, Reason: reason,
		LastTransitionTime: metav1.Now()})
	return project
}

// A Project can sit on several holds at once — billing and budget co-occur
// routinely — and the operator has to clear every one of them. Reporting only
// the "first" reason would send someone to fix one hold and declare victory.
func TestStuckTallyCountsEveryHoldAProjectSitsOn(t *testing.T) {
	project := projectWithCondition("p", tideprojectv1alpha3.ConditionBillingHalt, "test")
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
		Type: tideprojectv1alpha3.ConditionBudgetBlocked, Status: metav1.ConditionTrue,
		Reason: "test", LastTransitionTime: metav1.Now()})

	tally := newStuckTally()
	tally.countProjectHolds([]tideprojectv1alpha3.Project{*project})

	if tally.projectsBlocked[reasonBillingHalt] != 1 || tally.projectsBlocked[reasonBudgetBlock] != 1 {
		t.Fatalf("both holds must be counted independently: %+v", tally.projectsBlocked)
	}
}

// A terminally failed import holds every child of the Project, but unlike the
// other holds it is not a True condition — it is the import phase. Checking
// only conditions would report the tree as healthy while nothing can dispatch.
func TestStuckTallyCountsATerminallyFailedImport(t *testing.T) {
	project := projectWithCondition("p", tideprojectv1alpha3.ConditionImportComplete,
		tideprojectv1alpha3.ReasonImportFailed)
	// The condition is False for a failure; SetStatusCondition above wrote True.
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
		Type: tideprojectv1alpha3.ConditionImportComplete, Status: metav1.ConditionFalse,
		Reason: tideprojectv1alpha3.ReasonImportFailed, Message: "seed parse error",
		LastTransitionTime: metav1.Now()})
	project.Spec.ImportSource = &tideprojectv1alpha3.ImportSourceRef{
		SeedManifestConfigMap: "seed", SalvagedPVCSubPath: "seed/workspace"}

	tally := newStuckTally()
	tally.countProjectHolds([]tideprojectv1alpha3.Project{*project})
	if tally.projectsBlocked[reasonImportFailed] != 1 {
		t.Fatalf("a terminally failed import must count as a hold: %+v", tally.projectsBlocked)
	}

	// An import still in flight is NOT stuck; counting it would page someone
	// for a healthy run.
	inflight := &tideprojectv1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Name: "q", Namespace: "fixture"}}
	inflight.Spec.ImportSource = project.Spec.ImportSource
	meta.SetStatusCondition(&inflight.Status.Conditions, metav1.Condition{
		Type: tideprojectv1alpha3.ConditionImportComplete, Status: metav1.ConditionFalse,
		Reason: string(importStateCopyingEnvelopes), LastTransitionTime: metav1.Now()})
	fresh := newStuckTally()
	fresh.countProjectHolds([]tideprojectv1alpha3.Project{*inflight})
	if fresh.projectsBlocked[reasonImportFailed] != 0 {
		t.Fatalf("an in-flight import must not read as stuck: %+v", fresh.projectsBlocked)
	}
}

// A cleared state must report 0, not disappear. A vanishing series leaves the
// last value on the alerting side, so a resolved block would keep firing.
func TestStuckTallySeedsEverySeriesToZero(t *testing.T) {
	tally := newStuckTally()
	for _, reason := range []string{reasonBillingHalt, reasonFailureHalt, reasonVerifyHalt,
		reasonBudgetBlock, reasonImportFailed} {
		if _, ok := tally.projectsBlocked[reason]; !ok {
			t.Errorf("reason %q must be pre-seeded so it can report zero", reason)
		}
	}
	for _, level := range []string{"Milestone", "Phase", "Plan", "Project"} {
		if _, ok := tally.successionBlocked[level]; !ok {
			t.Errorf("level %q must be pre-seeded so it can report zero", level)
		}
	}
}

func TestStuckTallyCountsSuccessionBlockedLevels(t *testing.T) {
	blocked := []metav1.Condition{{Type: tideprojectv1alpha3.ConditionSuccessionBlocked,
		Status: metav1.ConditionTrue, Reason: tideprojectv1alpha3.ReasonChildFailed}}
	cleared := []metav1.Condition{{Type: tideprojectv1alpha3.ConditionSuccessionBlocked,
		Status: metav1.ConditionFalse, Reason: tideprojectv1alpha3.ReasonChildrenProgressing}}

	tally := newStuckTally()
	tally.countSuccessionBlocked("Phase", [][]metav1.Condition{blocked, cleared, blocked})
	if tally.successionBlocked["Phase"] != 2 {
		t.Fatalf("only True conditions are stuck; got %d", tally.successionBlocked["Phase"])
	}
}

// Publishing a partial tally would under-report a blocked tree as "nothing is
// stuck" — the most dangerous wrong answer this gauge can give, because it is
// indistinguishable from health.
func TestStuckRefreshSkipsRatherThanPublishingAPartialTally(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	base := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(projectWithCondition("p", tideprojectv1alpha3.ConditionBillingHalt, "test")).Build()
	c := interceptor.NewClient(base, interceptor.Funcs{
		List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			if _, ok := list.(*tideprojectv1alpha3.PhaseList); ok {
				return fmt.Errorf("fixture lost the phase list")
			}
			return cl.List(ctx, list, opts...)
		},
	})

	metrics.ProjectsBlocked.Reset()
	(&StuckGaugeRefresher{Client: c}).refresh(context.Background())

	if got := gaugeValue(t, reasonBillingHalt); got != 0 {
		t.Fatalf("a failed List must skip the whole refresh, not publish what it managed to read; got %v", got)
	}
}

func TestStuckRefreshPublishesACompleteTally(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	c := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(projectWithCondition("p", tideprojectv1alpha3.ConditionBillingHalt, "test")).Build()

	metrics.ProjectsBlocked.Reset()
	(&StuckGaugeRefresher{Client: c}).refresh(context.Background())

	if got := gaugeValue(t, reasonBillingHalt); got != 1 {
		t.Fatalf("billing_halt gauge = %v, want 1", got)
	}
	// The cleared reasons must still be present as zero.
	if got := gaugeValue(t, reasonVerifyHalt); got != 0 {
		t.Fatalf("verify_halt gauge = %v, want an explicit 0", got)
	}
}
