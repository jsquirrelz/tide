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
	"fmt"
	"testing"
	"time"
)

func TestOutcomeOfReachesOnlyLoneOutcomes(t *testing.T) {
	wait := Wait("ExecutorCapacityFull", 10*time.Second, errors.New("executor worker capacity is full"))
	park := Park("VerificationLoopExhausted", errors.New("verification loop original budget is exhausted"))
	failure := errors.New("status write failed")
	for _, tc := range []struct {
		name   string
		err    error
		reason string
		after  time.Duration
	}{
		{"wait", wait, "ExecutorCapacityFull", 10 * time.Second},
		{"park", park, "VerificationLoopExhausted", 0},
		{"wrapped", fmt.Errorf("dispatch: %w", wait), "ExecutorCapacityFull", 10 * time.Second},
		{"joined alone", errors.Join(park, nil), "VerificationLoopExhausted", 0},
		{"lease contention", ErrAdmissionLeaseBusy, "LeaseContended", time.Second},
		{"execution hold", fmt.Errorf("%w: Project has VerifyHalt", ErrExecutionHeld), "ExecutionHeld", 30 * time.Second},
		{"prerequisite revision", ErrPrerequisiteRevisionChanged, "PrerequisiteRevisionChanged", 30 * time.Second},
		{"culled scope", ErrBlockedByCulledScope, "BlockedByCulledScope", 30 * time.Second},
		{"superseded Task revision", fmt.Errorf("%w: Stage left revision 1", ErrTaskRevisionSuperseded), "TaskRevisionSuperseded", 0},
		{"joined with a failure", errors.Join(wait, failure), "", 0},
		{"failure", failure, "", 0},
		{"lookalike text", errors.New(wait.Error()), "", 0},
		// An absent acceptance receipt is pending for a dependent and a failure elsewhere.
		{"acceptance receipt", ErrTaskAcceptanceMissing, "", 0},
		{"success", nil, "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, ok := OutcomeOf(tc.err)
			if ok != (tc.reason != "") {
				t.Fatalf("outcome %v for %v", ok, tc.err)
			}
			if ok && (o.Reason != tc.reason || o.After != tc.after) {
				t.Fatalf("got %s after %s", o.Reason, o.After)
			}
		})
	}
}

func TestOutcomeKeepsItsCauseAndText(t *testing.T) {
	cause := errors.New("inference endpoint capacity exhausted; dispatch held")
	err := Wait("EndpointCapacityExhausted", 10*time.Second, cause)
	if err.Error() != cause.Error() || !errors.Is(err, cause) {
		t.Fatalf("outcome changed its cause: %v", err)
	}
	if ErrAdmissionLeaseBusy.Error() != "project admission lease is held by another worker" || ErrExecutionHeld.Error() != "ExecutionHeld" {
		t.Fatal("sentinel text changed")
	}
}
