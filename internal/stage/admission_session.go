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

package stage

import (
	"context"
	"errors"
	"fmt"
	"time"

	coordinationv1 "k8s.io/api/coordination/v1"
)

var errAdmissionWorkFinished = errors.New("admission work finished")

// Run refreshes this acquisition before work and renews it while work executes.
// Work runs in one read session (WithReadSession). Work must use the supplied
// context for every guard and API request and must return when it is cancelled.
// Any renewal failure cancels work immediately; it is not silently retried.
// Renewal requests have a deadline of one third of the observed lease duration.
// Cleanup waits for work and renewal to stop before releasing this acquisition,
// using a separately bounded context even if the caller was cancelled. Initial
// read/refresh failures leave the claim to the caller or expiry; no work starts.
// Cooperative cancellation cannot revoke requests already accepted by the API.
func (l *AdmissionLease) Run(ctx context.Context, work func(context.Context) error) (result error) {
	defer BeginAdmission(ctx, "lease-session")(&result)
	start := time.Now()
	defer func() {
		AdmissionLeaseSessionSeconds.WithLabelValues(siteLabel(l.store.Site)).Observe(time.Since(start).Seconds())
	}()
	if work == nil {
		return fmt.Errorf("admission work callback is required")
	}
	current, err := MeasureAdmission(ctx, "lease-initial-read", func() (*coordinationv1.Lease, error) { return l.read(ctx) })
	if err != nil {
		return err
	}
	interval := time.Duration(*current.Spec.LeaseDurationSeconds) * time.Second / 3
	refreshCtx, stop := context.WithTimeout(ctx, interval)
	err = MeasureAdmissionError(refreshCtx, "lease-initial-refresh", func() error { return l.Renew(refreshCtx) })
	stop()
	if err != nil {
		return fmt.Errorf("refresh admission lease before work: %w", err)
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	return l.runWithRenewals(ctx, interval, ticker.C, work)
}

func (l *AdmissionLease) runWithRenewals(ctx context.Context, interval time.Duration, ticks <-chan time.Time, work func(context.Context) error) (result error) {
	workCtx, cancel := context.WithCancelCause(ctx)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-workCtx.Done():
				return
			case <-ticks:
				renewalCtx, stop := context.WithTimeout(workCtx, interval)
				err := MeasureAdmissionError(renewalCtx, "lease-renew", func() error { return l.Renew(renewalCtx) })
				stop()
				if err != nil {
					if workCtx.Err() == nil {
						cancel(fmt.Errorf("renew Project admission lease: %w", err))
					}
					return
				}
			}
		}
	}()
	defer func() {
		cancel(errAdmissionWorkFinished)
		<-stopped
		cause := context.Cause(workCtx)
		if errors.Is(cause, errAdmissionWorkFinished) {
			cause = nil
		}
		cleanupCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), interval)
		defer stop()
		result = errors.Join(result, cause, MeasureAdmissionError(cleanupCtx, "lease-release", func() error { return l.Release(cleanupCtx) }))
	}()
	return MeasureAdmissionError(workCtx, "lease-work", func() error {
		passCtx, finish := withNativePass(WithReadSession(workCtx))
		if err := work(passCtx); err != nil {
			return err
		}
		return finish(passCtx)
	})
}
