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
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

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
