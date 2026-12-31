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
	"time"
)

// AdmissionTiming contains no caller payloads or errors. Durations are inclusive,
// overlap across nested operations and concurrent renewal, and are non-additive.
type AdmissionTiming struct {
	Operation string
	Status    string
	Seconds   float64
}

type admissionTimingKey struct{}
type admissionTimingObserver func(AdmissionTiming)

const (
	admissionPanic     = "panic"
	admissionBusy      = "busy"
	admissionCancelled = "cancelled"
	admissionError     = "error"
	admissionSuccess   = "success"
)

// admissionStatus classifies how an admission scope returned.
func admissionStatus(err error) string {
	switch {
	case errors.Is(err, ErrAdmissionLeaseBusy):
		return admissionBusy
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return admissionCancelled
	case err != nil:
		return admissionError
	}
	return admissionSuccess
}

// WithAdmissionTiming opts this context into synchronous completion observations.
// The observer must be concurrency-safe and must not panic. No global sink exists.
func WithAdmissionTiming(ctx context.Context, observe func(AdmissionTiming)) context.Context {
	return context.WithValue(ctx, admissionTimingKey{}, admissionTimingObserver(observe))
}

func validAdmissionOperation(op string) bool {
	switch op {
	case "dispatch", "capacity-preview", "current-read", "ancestry-read", "lease-acquire", "lease-session", "lease-initial-read", "lease-initial-refresh", "lease-work", "lease-renew", "lease-release", "repository-open", "prepare", "input-read", "verify-input", "reservation-check", "reserve", "claim", "job-check", "job-build", "job-create", "job-bind", "activate", "native-observation", nativeRevalidation, "native-catalog", "preparation-input", "intent-persist", "loop-append", "task-proof-unbuffered", "task-proof-noncanonical", "task-proof-reuse", "task-proof-read", "verify-reuse":
		return true
	}
	return false
}

// MeasureAdmission calls work exactly once, forwarding its value/error unchanged.
// Completion observation also runs during panic unwinding without recovering it.
// Unknown operation text is never sent to the observer.
func MeasureAdmission[T any](ctx context.Context, operation string, work func() (T, error)) (value T, err error) {
	observe, _ := ctx.Value(admissionTimingKey{}).(admissionTimingObserver)
	if observe == nil || !validAdmissionOperation(operation) {
		return work()
	}
	start := time.Now()
	completed := false
	defer func() {
		status := admissionPanic
		if completed {
			status = admissionStatus(err)
		}
		observe(AdmissionTiming{Operation: operation, Status: status, Seconds: time.Since(start).Seconds()})
	}()
	value, err = work()
	completed = true
	return value, err
}

// MeasureAdmissionError is the error-only form of MeasureAdmission.
func MeasureAdmissionError(ctx context.Context, operation string, work func() error) error {
	_, err := MeasureAdmission(ctx, operation, func() (struct{}, error) { return struct{}{}, work() })
	return err
}

// BeginAdmission observes a scope on return or panic. Defer the returned closure
// directly; a recovered panic is immediately rethrown with its original value.
func BeginAdmission(ctx context.Context, operation string) func(*error) {
	observe, _ := ctx.Value(admissionTimingKey{}).(admissionTimingObserver)
	if observe == nil || !validAdmissionOperation(operation) {
		return func(*error) {}
	}
	start := time.Now()
	return func(err *error) {
		failure := recover()
		status := admissionSuccess
		if failure != nil {
			status = admissionPanic
		} else if err != nil {
			status = admissionStatus(*err)
		}
		observe(AdmissionTiming{Operation: operation, Status: status, Seconds: time.Since(start).Seconds()})
		if failure != nil {
			panic(failure)
		}
	}
}
