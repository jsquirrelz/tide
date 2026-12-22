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
	"testing"
	"time"

	coordinationv1 "k8s.io/api/coordination/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/metrics"
)

type sessionTestWriter struct {
	client.Writer
	events       chan string
	renewalError error
	blockRenewal bool
}

func (w *sessionTestWriter) Update(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
	lease := obj.(*coordinationv1.Lease)
	operation := "renew"
	if lease.Spec.HolderIdentity == nil {
		operation = "release"
	}
	if operation == "renew" {
		if w.blockRenewal {
			<-ctx.Done()
			return ctx.Err()
		}
		if w.renewalError != nil {
			return w.renewalError
		}
	}
	if err := w.Writer.Update(ctx, obj, opts...); err != nil {
		return err
	}
	w.events <- operation
	return nil
}

func sessionFixture(t *testing.T) (*AdmissionLease, *sessionTestWriter) {
	t.Helper()
	store, writer, project, _ := admissionLeaseFixture(t)
	lease, err := store.Acquire(context.Background(), project, "worker")
	if err != nil {
		t.Fatal(err)
	}
	instrumented := &sessionTestWriter{Writer: writer, events: make(chan string, 4)}
	lease.store.Writer = instrumented
	return lease, instrumented
}

func receiveSession[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(3 * time.Second):
		t.Fatal("admission session did not make progress")
	}
	var zero T
	return zero
}

func TestAdmissionSessionRenewsAndReleasesAfterWork(t *testing.T) {
	t.Parallel()
	lease, writer := sessionFixture(t)
	ticks := make(chan time.Time)
	entered, finish := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- lease.runWithRenewals(context.Background(), time.Second, ticks, func(context.Context) error { close(entered); <-finish; return nil })
	}()
	receiveSession(t, entered)
	ticks <- time.Now()
	if got := receiveSession(t, writer.events); got != "renew" {
		t.Fatalf("expected renewal: %s", got)
	}
	close(finish)
	if err := receiveSession(t, done); err != nil {
		t.Fatal(err)
	}
	if got := receiveSession(t, writer.events); got != "release" {
		t.Fatalf("expected release: %s", got)
	}
	if err := lease.Check(context.Background()); !errors.Is(err, ErrAdmissionLeaseLost) {
		t.Fatal("completed session retained claim")
	}
}

// Work under the Lease runs in one read session.
func TestAdmissionSessionWorkReadsThroughOneSession(t *testing.T) {
	t.Parallel()
	lease, _ := sessionFixture(t)
	var work context.Context
	if err := lease.Run(context.Background(), func(ctx context.Context) error { work = ctx; return nil }); err != nil {
		t.Fatal(err)
	}
	if readSessionFrom(work) == nil {
		t.Fatal("admission work has no read session")
	}
	if nativePassFrom(work) == nil {
		t.Fatal("admission work has no native pass")
	}
}

// Lease-held work shares one native pass, and evidence that changes while it
// runs fails the work closed before the Lease is released.
func TestAdmissionSessionFencesItsNativePass(t *testing.T) {
	t.Parallel()
	lease, writer := sessionFixture(t)
	repo, h, name, _ := observationFixture(t)
	err := lease.Run(context.Background(), func(ctx context.Context) error {
		if _, err := observedBlob(ctx, repo, h); err != nil {
			return err
		}
		return repo.Storer.RemoveReference(name)
	})
	if !errors.Is(err, ErrNativeReferencesChanged) {
		t.Fatalf("changed evidence escaped the Lease-held pass: %v", err)
	}
	for got := receiveSession(t, writer.events); got != "release"; got = receiveSession(t, writer.events) {
	}
}

func TestAdmissionSessionCancelsOnRenewalFailureAndWaitsForWork(t *testing.T) {
	t.Parallel()
	lease, writer := sessionFixture(t)
	failed := errors.New("renewal unavailable")
	writer.renewalError = failed
	ticks := make(chan time.Time)
	entered, cancelled, finish := make(chan struct{}), make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- lease.runWithRenewals(context.Background(), time.Second, ticks, func(ctx context.Context) error { close(entered); <-ctx.Done(); close(cancelled); <-finish; return nil })
	}()
	receiveSession(t, entered)
	ticks <- time.Now()
	receiveSession(t, cancelled)
	select {
	case operation := <-writer.events:
		t.Fatalf("released before work stopped: %s", operation)
	default:
	}
	close(finish)
	if err := receiveSession(t, done); !errors.Is(err, failed) {
		t.Fatalf("renewal cause was hidden: %v", err)
	}
	if got := receiveSession(t, writer.events); got != "release" {
		t.Fatalf("cleanup did not release: %s", got)
	}
}

func TestAdmissionSessionBoundsRenewalRequests(t *testing.T) {
	t.Parallel()
	lease, writer := sessionFixture(t)
	writer.blockRenewal = true
	ticks := make(chan time.Time)
	entered := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- lease.runWithRenewals(context.Background(), 20*time.Millisecond, ticks, func(ctx context.Context) error { close(entered); <-ctx.Done(); return nil })
	}()
	receiveSession(t, entered)
	ticks <- time.Now()
	if err := receiveSession(t, done); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("stalled renewal did not cancel work: %v", err)
	}
	if got := receiveSession(t, writer.events); got != "release" {
		t.Fatalf("cleanup did not use independent context: %s", got)
	}
}

func TestAdmissionSessionCleansUpAfterCallerCancellation(t *testing.T) {
	t.Parallel()
	lease, writer := sessionFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	entered := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- lease.runWithRenewals(ctx, time.Second, nil, func(workCtx context.Context) error { close(entered); <-workCtx.Done(); return nil })
	}()
	receiveSession(t, entered)
	cancel()
	if err := receiveSession(t, done); !errors.Is(err, context.Canceled) {
		t.Fatalf("caller cancellation was hidden: %v", err)
	}
	if got := receiveSession(t, writer.events); got != "release" {
		t.Fatal("cancelled caller prevented cleanup")
	}
}

func TestAdmissionSessionPanicStopsRenewalAndReleases(t *testing.T) {
	t.Parallel()
	lease, writer := sessionFixture(t)
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("callback panic was swallowed")
			}
		}()
		_ = lease.runWithRenewals(context.Background(), time.Second, nil, func(context.Context) error { panic("work failed") })
	}()
	if got := receiveSession(t, writer.events); got != "release" {
		t.Fatal("panic leaked the claim")
	}
}

// Serial: it reads the process-wide Lease-held session histogram.
func TestAdmissionSessionPublicRunAndMissingCallback(t *testing.T) {
	lease, writer := sessionFixture(t)
	if err := lease.Run(context.Background(), nil); err == nil {
		t.Fatal("nil callback accepted")
	}
	sessions, held := admissionLeaseSessionSamples(t)
	if err := lease.Run(context.Background(), func(context.Context) error { time.Sleep(20 * time.Millisecond); return nil }); err != nil {
		t.Fatal(err)
	}
	if count, sum := admissionLeaseSessionSamples(t); count != sessions+1 || sum-held < 0.02 {
		t.Fatalf("Lease-held session time recorded %d sessions and %.3fs, want the session and its work's time", count-sessions, sum-held)
	}
	if got := receiveSession(t, writer.events); got != "renew" {
		t.Fatal("public session did not refresh before work")
	}
	if got := receiveSession(t, writer.events); got != "release" {
		t.Fatal("public session did not release")
	}
}

func TestAdmissionSessionDoesNotReleaseSuccessor(t *testing.T) {
	t.Parallel()
	store, _, project, now := admissionLeaseFixture(t)
	old, err := store.Acquire(context.Background(), project, "old-worker")
	if err != nil {
		t.Fatal(err)
	}
	ticks := make(chan time.Time)
	entered := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- old.runWithRenewals(context.Background(), time.Second, ticks, func(ctx context.Context) error { close(entered); <-ctx.Done(); return nil })
	}()
	receiveSession(t, entered)
	*now = now.Add(10 * time.Second)
	next, err := store.Acquire(context.Background(), project, "new-worker")
	if err != nil {
		t.Fatal(err)
	}
	ticks <- time.Now()
	if err := receiveSession(t, done); !errors.Is(err, ErrAdmissionLeaseLost) {
		t.Fatalf("successor claim did not stop old work: %v", err)
	}
	if err := next.Check(context.Background()); err != nil {
		t.Fatalf("old cleanup cleared successor: %v", err)
	}
}

func TestAdmissionSessionRefreshesRecoveredClaimBeforeWork(t *testing.T) {
	t.Parallel()
	store, _, project, now := admissionLeaseFixture(t)
	lease, err := store.Acquire(context.Background(), project, "worker")
	if err != nil {
		t.Fatal(err)
	}
	*now = now.Add(9 * time.Second)
	err = lease.Run(context.Background(), func(ctx context.Context) error {
		*now = now.Add(2 * time.Second)
		return lease.Check(ctx)
	})
	if err != nil {
		t.Fatalf("work started with nearly expired recovered claim: %v", err)
	}
}

// admissionLeaseSessionSamples sums the Lease-held session histogram over its
// sites.
func admissionLeaseSessionSamples(t *testing.T) (uint64, float64) {
	t.Helper()
	families, err := metrics.Registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	var count uint64
	var sum float64
	for _, family := range families {
		if family.GetName() != "tide_stage_admission_lease_session_seconds" {
			continue
		}
		for _, metric := range family.GetMetric() {
			count += metric.GetHistogram().GetSampleCount()
			sum += metric.GetHistogram().GetSampleSum()
		}
	}
	return count, sum
}
