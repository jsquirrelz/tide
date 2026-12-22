/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

// stuck_gauges.go — periodic refresh of the stuck-state gauges.
//
// Counters answer "how many times did X happen"; the states that actually page
// someone are levels — "how many objects are stuck RIGHT NOW". A run that
// blocked, was repaired, and blocked again is indistinguishable from one wedged
// since yesterday if all you have is a counter.
//
// Refreshed wholesale from a List rather than incremented at each condition
// site. Increment/decrement bookkeeping drifts the moment a reconcile is
// interrupted and resets to zero on every manager restart — it would lie in
// exactly the situations the gauge exists to report. A full re-count is O(objects)
// on a cached client and cannot drift, because it never carries state forward.
package controller

import (
	"context"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/metrics"
)

// stuckRefreshInterval is deliberately slower than a reconcile: these gauges
// drive alerting on states that persist for minutes or forever, and a tight
// loop would List the whole tree for no extra signal.
const stuckRefreshInterval = 30 * time.Second

// blockedReason labels, kept in one place so the gauge and its alerts agree.
const (
	reasonBillingHalt = "billing_halt"
	reasonFailureHalt = "failure_halt"
	reasonVerifyHalt  = "verify_halt"
	reasonBudgetBlock = "budget_blocked"
)

// stuckTally is one refresh's counts: reason → blocked Projects.
type stuckTally struct {
	projectsBlocked map[string]int
}

func newStuckTally() stuckTally {
	// Every series is pre-seeded to zero so a state that CLEARS reports 0
	// rather than vanishing. A disappearing series leaves the last value on
	// the alerting side, which would keep a resolved block firing forever.
	tally := stuckTally{projectsBlocked: map[string]int{}}
	for _, reason := range []string{reasonBillingHalt, reasonFailureHalt, reasonVerifyHalt, reasonBudgetBlock} {
		tally.projectsBlocked[reason] = 0
	}
	return tally
}

// countProjectHolds tallies the dispatch holds a Project can be sitting on.
// A Project can be blocked for SEVERAL reasons at once (billing and budget
// commonly co-occur), so this counts each reason independently rather than
// picking a winner — the operator needs to clear all of them.
func (t stuckTally) countProjectHolds(projects []tideprojectv1alpha3.Project) {
	for i := range projects {
		project := &projects[i]
		for condition, reason := range map[string]string{
			tideprojectv1alpha3.ConditionBillingHalt:   reasonBillingHalt,
			tideprojectv1alpha3.ConditionFailureHalt:   reasonFailureHalt,
			tideprojectv1alpha3.ConditionVerifyHalt:    reasonVerifyHalt,
			tideprojectv1alpha3.ConditionBudgetBlocked: reasonBudgetBlock,
		} {
			if meta.IsStatusConditionTrue(project.Status.Conditions, condition) {
				t.projectsBlocked[reason]++
			}
		}
	}
}

func (t stuckTally) publish() {
	for reason, count := range t.projectsBlocked {
		metrics.ProjectsBlocked.WithLabelValues(reason).Set(float64(count))
	}
}

// StuckGaugeRefresher is a manager Runnable that keeps the stuck-state gauges
// current.
type StuckGaugeRefresher struct {
	Client   client.Client
	Interval time.Duration
}

// NeedLeaderElection keeps one refresher running cluster-wide. Every replica
// publishing the same tally would be harmless but redundant; more importantly a
// non-leader's cache can lag, so its numbers would disagree with the leader's.
func (r *StuckGaugeRefresher) NeedLeaderElection() bool { return true }

func (r *StuckGaugeRefresher) Start(ctx context.Context) error {
	interval := r.Interval
	if interval <= 0 {
		interval = stuckRefreshInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	// Publish once up front so a freshly started manager does not report an
	// empty tree for a whole interval — a restart during an incident is when
	// these gauges matter most.
	r.refresh(ctx)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			r.refresh(ctx)
		}
	}
}

// refresh re-counts and publishes. A List error skips the refresh rather than
// publishing a partial tally: under-reporting a blocked tree would read as
// "nothing is stuck", the most dangerous wrong answer this gauge can give.
func (r *StuckGaugeRefresher) refresh(ctx context.Context) {
	tally := newStuckTally()

	var projects tideprojectv1alpha3.ProjectList
	if err := r.Client.List(ctx, &projects); err != nil {
		logf.FromContext(ctx).V(1).Info("stuck-gauge refresh skipped: list projects failed", "error", err.Error())
		return
	}
	tally.countProjectHolds(projects.Items)
	tally.publish()
}
