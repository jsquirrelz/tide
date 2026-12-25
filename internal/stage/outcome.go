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
	"errors"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// An Outcome is an expected end of reconcile work that is not a failure. A
// waiting outcome polls after After; a parked outcome (After zero) is durably
// final until an operator or watched change acts. Reason is its status slug.
type Outcome struct {
	Reason string
	After  time.Duration
	err    error
}

func (o *Outcome) Error() string { return o.err.Error() }
func (o *Outcome) Unwrap() error { return o.err }

// Wait declares a hold that clears by itself and is polled after the given delay.
func Wait(reason string, after time.Duration, err error) error {
	return &Outcome{Reason: reason, After: after, err: err}
}

// Park declares a hold that time cannot clear: an exhausted window, attempt
// bound or budget. It never retries as a failure.
func Park(reason string, err error) error {
	return &Outcome{Reason: reason, err: err}
}

// ErrObservationChanged identifies an optimistic read race: an object an
// observation depends on moved to a new version between its reads. A fresh read
// resolves it, so it polls one second later instead of entering error backoff.
// A replaced or newly deleting object and unverifiable evidence are never races.
var ErrObservationChanged = errors.New("observation changed")

// ObservationChanged declares an optimistic read race under its own text.
func ObservationChanged(text string) error {
	return Wait("ObservationChanged", time.Second, observationChange(text))
}

type observationChange string

func (c observationChange) Error() string { return string(c) }

func (observationChange) Is(target error) bool { return target == ErrObservationChanged }

// FenceVersion compares a fresh read with an earlier read of the same object.
// A different UID or a deletion that began between the reads fails under text;
// a new resourceVersion of the same object is a race; otherwise consistent,
// the caller's remaining conditions, decides.
func FenceVersion(text string, observed, fresh metav1.Object, consistent bool) error {
	switch {
	case fresh.GetUID() != observed.GetUID() || fresh.GetDeletionTimestamp() != nil && observed.GetDeletionTimestamp() == nil:
		return errors.New(text)
	case fresh.GetResourceVersion() != observed.GetResourceVersion():
		return ObservationChanged(text)
	case !consistent:
		return errors.New(text)
	}
	return nil
}

// OutcomeOf returns the outcome an error consists of, through single-cause
// wraps and joins. An outcome joined with any other failure is a failure.
func OutcomeOf(err error) (*Outcome, bool) { return soleCause[*Outcome](err) }

// soleCause finds a T on the single-cause chain of err.
func soleCause[T error](err error) (T, bool) {
	var none T
	for err != nil {
		if found, ok := err.(T); ok { //nolint:errorlint // the walk below enforces single-cause chains
			return found, true
		}
		if joined, ok := err.(interface{ Unwrap() []error }); ok {
			causes := joined.Unwrap()
			if len(causes) != 1 {
				return none, false
			}
			err = causes[0]
			continue
		}
		err = errors.Unwrap(err)
	}
	return none, false
}
