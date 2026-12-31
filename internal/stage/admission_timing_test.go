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
	"strings"
	"sync"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	coordinationv1 "k8s.io/api/coordination/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type timingRecords struct {
	mu     sync.Mutex
	events []AdmissionTiming
}

func (r *timingRecords) add(e AdmissionTiming) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, e)
}
func (r *timingRecords) snapshot() []AdmissionTiming {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]AdmissionTiming(nil), r.events...)
}
func (r *timingRecords) require(t *testing.T, operation, status string) {
	t.Helper()
	for _, e := range r.snapshot() {
		if e.Operation == operation && e.Status == status && e.Seconds >= 0 {
			return
		}
	}
	t.Fatalf("missing %s/%s in %+v", operation, status, r.snapshot())
}

func TestAdmissionTimingParityAndPrivacy(t *testing.T) {
	t.Parallel()
	sentinel := errors.New("TOKEN_SECRET_ARGS_ENV_SENTINEL")
	for _, enabled := range []bool{false, true} {
		for _, failure := range []error{nil, sentinel, context.Canceled, context.DeadlineExceeded, ErrAdmissionLeaseBusy} {
			r := &timingRecords{}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			originalDeadline, _ := ctx.Deadline()
			if enabled {
				ctx = WithAdmissionTiming(ctx, r.add)
			}
			calls := 0
			value, err := MeasureAdmission(ctx, "prepare", func() (int, error) {
				calls++
				if d, _ := ctx.Deadline(); d != originalDeadline {
					t.Fatal("deadline changed")
				}
				return 17, failure
			})
			cancel()
			if calls != 1 || value != 17 || err != failure {
				t.Fatalf("callback/result/error parity lost: %d %d %v", calls, value, err)
			}
			events := r.snapshot()
			if !enabled && len(events) != 0 {
				t.Fatal("disabled observation emitted")
			}
			if enabled {
				status := "success"
				if failure == sentinel {
					status = "error"
				}
				if failure == context.Canceled || failure == context.DeadlineExceeded {
					status = "cancelled"
				}
				if failure == ErrAdmissionLeaseBusy {
					status = "busy"
				}
				r.require(t, "prepare", status)
				if len(events) != 1 {
					t.Fatal("duplicate completion")
				}
				if strings.Contains(events[0].Operation+events[0].Status, sentinel.Error()) {
					t.Fatal("error payload leaked")
				}
			}
		}
	}
	r := &timingRecords{}
	ctx := WithAdmissionTiming(context.Background(), r.add)
	calls := 0
	if err := MeasureAdmissionError(ctx, sentinel.Error(), func() error { calls++; return sentinel }); err != sentinel || calls != 1 || len(r.snapshot()) != 0 {
		t.Fatal("unsafe operation accepted or callback changed")
	}
}

func TestAdmissionTimingPreservesPanic(t *testing.T) {
	t.Parallel()
	for _, scope := range []bool{false, true} {
		r := &timingRecords{}
		ctx := WithAdmissionTiming(context.Background(), r.add)
		marker := new(int)
		func() {
			defer func() {
				if recover() != marker {
					t.Fatal("panic identity changed")
				}
			}()
			if scope {
				func() (err error) { defer BeginAdmission(ctx, "prepare")(&err); panic(marker) }()
			} else {
				MeasureAdmissionError(ctx, "prepare", func() error { panic(marker) })
			}
		}()
		r.require(t, "prepare", "panic")
	}
}

func TestAdmissionTimingNativeRemainsIndependent(t *testing.T) {
	t.Parallel()
	repo, h, _, dir := observationFixture(t)
	r := &timingRecords{}
	ctx := WithAdmissionTiming(context.Background(), r.add)
	calls := 0
	value, err := ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (string, error) { calls++; return observedBlob(ctx, view, h) })
	if err != nil || value != "original" || calls != 1 {
		t.Fatalf("read parity: %q %v %d", value, err, calls)
	}
	count := 0
	for _, e := range r.snapshot() {
		if e.Operation == "native-revalidation" {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("nested independent revalidation count %d", count)
	}
	r.require(t, "native-observation", "success")
	_, err = ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (string, error) {
		object, err := view.Storer.EncodedObject(plumbing.BlobObject, h)
		if err != nil {
			return "", err
		}
		raw, err := readObservedObject(object)
		overwriteObservedBlob(t, dir, h)
		return string(raw), err
	})
	if err == nil {
		t.Fatal("timing granted authority across mutation")
	}
	r.require(t, "native-revalidation", "error")
}

type timingFailureWriter struct {
	client.Writer
	failure     error
	releaseOnly bool
}

func (w timingFailureWriter) Update(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
	if !w.releaseOnly || obj.(*coordinationv1.Lease).Spec.HolderIdentity == nil {
		return w.failure
	}
	return w.Writer.Update(ctx, obj, opts...)
}
func TestAdmissionTimingSessionBoundaries(t *testing.T) {
	t.Parallel()
	t.Run("success", func(t *testing.T) {
		lease, _ := sessionFixture(t)
		r := &timingRecords{}
		calls := 0
		err := lease.Run(WithAdmissionTiming(context.Background(), r.add), func(context.Context) error { calls++; return nil })
		if err != nil || calls != 1 {
			t.Fatal(err, calls)
		}
		for _, op := range []string{"lease-initial-read", "lease-initial-refresh", "lease-work", "lease-release", "lease-session"} {
			r.require(t, op, "success")
		}
	})
	for _, releaseOnly := range []bool{false, true} {
		t.Run(map[bool]string{false: "refresh-error", true: "release-error"}[releaseOnly], func(t *testing.T) {
			t.Parallel()
			lease, _ := sessionFixture(t)
			sentinel := errors.New("TOKEN_SECRET_ARGS_ENV_SENTINEL")
			lease.store.Writer = timingFailureWriter{lease.store.Writer, sentinel, releaseOnly}
			r := &timingRecords{}
			calls := 0
			err := lease.Run(WithAdmissionTiming(context.Background(), r.add), func(context.Context) error { calls++; return nil })
			if !errors.Is(err, sentinel) {
				t.Fatal("error identity lost", err)
			}
			if releaseOnly {
				if calls != 1 {
					t.Fatal(calls)
				}
				r.require(t, "lease-release", "error")
			} else {
				if calls != 0 {
					t.Fatal("work started before refresh")
				}
				r.require(t, "lease-initial-refresh", "error")
			}
		})
	}
	t.Run("renew-cancel", func(t *testing.T) {
		lease, writer := sessionFixture(t)
		writer.renewalError = errors.New("TOKEN_SECRET_ARGS_ENV_SENTINEL")
		r := &timingRecords{}
		ticks := make(chan time.Time, 1)
		ticks <- time.Now()
		err := lease.runWithRenewals(WithAdmissionTiming(context.Background(), r.add), time.Second, ticks, func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
		if !errors.Is(err, writer.renewalError) {
			t.Fatal("renewal cause lost", err)
		}
		r.require(t, "lease-renew", "error")
		r.require(t, "lease-work", "cancelled")
		r.require(t, "lease-release", "success")
	})
}

func TestAdmissionTimingActualBusyAcquisition(t *testing.T) {
	t.Parallel()
	store, _, project, _ := admissionLeaseFixture(t)
	if _, err := store.Acquire(context.Background(), project, "first"); err != nil {
		t.Fatal(err)
	}
	r := &timingRecords{}
	ctx := WithAdmissionTiming(context.Background(), r.add)
	calls := 0
	_, err := MeasureAdmission(ctx, "lease-acquire", func() (*AdmissionLease, error) { calls++; return store.Acquire(ctx, project, "second") })
	if err != ErrAdmissionLeaseBusy || calls != 1 {
		t.Fatal("busy acquisition changed", err, calls)
	}
	r.require(t, "lease-acquire", "busy")
}

func TestAdmissionTimingInitialReadCancellation(t *testing.T) {
	t.Parallel()
	lease, _ := sessionFixture(t)
	r := &timingRecords{}
	ctx, cancel := context.WithCancel(WithAdmissionTiming(context.Background(), r.add))
	cancel()
	calls := 0
	err := lease.Run(ctx, func(context.Context) error { calls++; return nil })
	if err != context.Canceled || calls != 0 {
		t.Fatal("initial cancellation changed", err, calls)
	}
	r.require(t, "lease-initial-read", "cancelled")
	r.require(t, "lease-session", "cancelled")
}

func TestAdmissionTimingNativeCancellation(t *testing.T) {
	t.Parallel()
	repo, h, _, _ := observationFixture(t)
	r := &timingRecords{}
	ctx, cancel := context.WithCancel(WithAdmissionTiming(context.Background(), r.add))
	value, err := ObserveNativeRead(ctx, repo, func(view *gogit.Repository) (string, error) {
		obj, err := view.Storer.EncodedObject(plumbing.BlobObject, h)
		if err != nil {
			return "", err
		}
		cancel()
		raw, err := readObservedObject(obj)
		return string(raw), err
	})
	if err != context.Canceled || value != "" {
		t.Fatal("cancelled proof changed", value, err)
	}
	r.require(t, "native-revalidation", "cancelled")
	r.require(t, "native-observation", "cancelled")
}

func TestAdmissionTimingPreparationPhases(t *testing.T) {
	t.Parallel()
	for _, op := range []string{"capacity-preview", "preparation-input", "intent-persist", "loop-append", "task-proof-unbuffered", "task-proof-noncanonical", "task-proof-reuse", "task-proof-read"} {
		records := &timingRecords{}
		ctx := WithAdmissionTiming(context.Background(), records.add)
		failure := errors.New("fixture failure")
		if err := MeasureAdmissionError(ctx, op, func() error { return failure }); err != failure {
			t.Fatal("changed failure")
		}
		records.require(t, op, "error")
		func() {
			defer func() {
				if recover() != failure {
					t.Fatal("changed panic")
				}
			}()
			MeasureAdmissionError(ctx, op, func() error { panic(failure) })
		}()
		records.require(t, op, "panic")
	}
}
