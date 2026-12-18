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

// OutcomeOf returns the outcome an error consists of, through single-cause
// wraps and joins. An outcome joined with any other failure is a failure.
func OutcomeOf(err error) (*Outcome, bool) {
	for err != nil {
		if o, ok := err.(*Outcome); ok { //nolint:errorlint // the walk below enforces single-cause chains
			return o, true
		}
		if joined, ok := err.(interface{ Unwrap() []error }); ok {
			causes := joined.Unwrap()
			if len(causes) != 1 {
				return nil, false
			}
			err = causes[0]
			continue
		}
		err = errors.Unwrap(err)
	}
	return nil, false
}
